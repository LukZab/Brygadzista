package bot

import (
	"net/http"
	"strconv"
	"strings"

	"brygadzista/internal/core"
)

func itoa(n int) string { return strconv.Itoa(n) }

// Czynności dostępne w bocie, które panel WWW też udostępnia (bez zgody drugiej osoby — panel działa w sieci
// lokalnej; każda jest ogłaszana w grupie i zapisywana w dzienniku zmian, jak rozliczenia z panelu).

type groupOnly struct {
	GroupID int64 `json:"group_id"`
}

// apiClearHistory — jak /usun_historie: usuwa wszystkie wpisy i zaczyna nowy cykl od dziś.
func (b *Bot) apiClearHistory(w http.ResponseWriter, r *http.Request) {
	var in groupOnly
	if !readBody(w, r, &in) {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	st := b.inst[in.GroupID]
	if st == nil {
		fail(w, 404, "nieznana instancja")
		return
	}
	n, ev, nt := st.ClearHistory(b.today())
	b.recalc(st)
	b.save(st)
	b.audit("panel", 0, st.GroupID, "wyczyszczenie historii", "usunięto wpisów: "+itoa(n)+", wydarzeń: "+itoa(ev)+", notatek: "+itoa(nt))
	b.send(st.GroupID, "🖥 Panel WWW — 🧹 historia usunięta (wpisy: "+itoa(n)+", wydarzenia: "+itoa(ev)+", notatki: "+itoa(nt)+"). Zaczynamy od nowa, od "+st.CycleStartDate+".", nil)
	writeJSON(w, 200, map[string]any{"ok": true, "removed": n, "removed_events": ev, "removed_notes": nt})
}

// apiSkipToday — „🚫 Dzień wolny” z panelu: wpis „dzień wolny” na dziś dla każdej oznaczonej osoby, która nie ma jeszcze wpisu.
func (b *Bot) apiSkipToday(w http.ResponseWriter, r *http.Request) {
	var in groupOnly
	if !readBody(w, r, &in) {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	st := b.inst[in.GroupID]
	if st == nil {
		fail(w, 404, "nieznana instancja")
		return
	}
	if !st.HasPeople() {
		fail(w, 409, "najpierw oznacz przynajmniej jedną osobę")
		return
	}
	today := b.today()
	var names []string
	for _, uid := range []int64{st.U1ID, st.U2ID} {
		if auto := core.FindAutoEntry(st, today, uid); uid != 0 && auto != nil {
			auto.Status, auto.AutoPending = core.StatusCancelled, false
		}
		if core.AddOff(st, today, b.Now().Format("15:04"), uid, core.NewEntryID(b.Now(), uid)) {
			names = append(names, b.name(uid))
		}
	}
	if len(names) == 0 {
		fail(w, 409, "wszystkie oznaczone osoby mają już wpis z dzisiaj")
		return
	}
	b.save(st)
	b.audit("panel", 0, st.GroupID, "dzień wolny", today)
	b.send(st.GroupID, "🖥 Panel WWW — 🚫 dzień wolny: "+strings.Join(names, " i ")+".", nil)
	writeJSON(w, 200, map[string]any{"ok": true})
}
