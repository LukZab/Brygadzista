package bot

import (
	"net/http"
	"strconv"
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

// apiSkipToday — jak przycisk „🚫 Dziś bez pracy”: koniec przypomnień i wpisu automatycznego na dziś.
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
	if st.U1ID == 0 || st.U2ID == 0 {
		fail(w, 409, "najpierw wybierz dwie osoby rozliczane")
		return
	}
	st.RemindedT, st.RemindedT1, st.AutoT2Done = true, true, true
	b.save(st)
	b.audit("panel", 0, st.GroupID, "dzień bez pracy", b.today())
	b.send(st.GroupID, "🖥 Panel WWW — 🚫 dziś bez pracy: nie przypominam i nie dopisuję wpisu automatycznego.", nil)
	writeJSON(w, 200, map[string]any{"ok": true})
}
