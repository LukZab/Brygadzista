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
	n, ev, _ := st.ClearHistory(b.today())
	b.recalc(st)
	b.save(st)
	b.audit("panel", 0, st.GroupID, "wyczyszczenie historii", "usunięto wpisów: "+itoa(n)+", wydarzeń: "+itoa(ev))
	b.send(st.GroupID, "🖥 WebUI: 🧹 historia usunięta (wpisy: "+itoa(n)+", wydarzenia: "+itoa(ev)+"). Zaczynamy od nowa, od "+st.CycleStartDate+".", nil)
	writeJSON(w, 200, map[string]any{"ok": true, "removed": n, "removed_events": ev})
}

// apiClearChat — jak /wyczysc_czat (bez pytania; panel pyta sam): kasuje zapamiętane wiadomości bota w grupie.
func (b *Bot) apiClearChat(w http.ResponseWriter, r *http.Request) {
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
	n := b.clearChat(st)
	b.audit("panel", 0, st.GroupID, "wyczyszczenie czatu", "wiadomości: "+itoa(n))
	writeJSON(w, 200, map[string]any{"ok": true, "removed": n})
}
