package bot

import (
	"fmt"
	"mime"
	"net/http"

	"brygadzista/internal/tg"
)

// requireJSON odrzuca żądania, które obca strona mogłaby wysłać z przeglądarki bez zgody serwera (CSRF).
func requireJSON(w http.ResponseWriter, r *http.Request) bool {
	if mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mt != "application/json" {
		fail(w, http.StatusUnsupportedMediaType, "wymagany Content-Type: application/json")
		return false
	}
	return true
}

// POST /api/token/reveal — pełny token bota, tylko na wyraźne żądanie (Pokaż / Kopiuj w panelu).
func (b *Bot) apiRevealToken(w http.ResponseWriter, r *http.Request) {
	if !requireJSON(w, r) {
		return
	}
	b.mu.Lock()
	token := b.cfg.TgToken
	b.mu.Unlock()
	writeJSON(w, 200, map[string]any{"ok": true, "token": token})
}

// POST /api/admin {admin_id} — przekazuje rolę administratora rozpoznanej osobie. Zmiana następuje dopiero,
// gdy bot zdoła napisać do niej prywatnie.
func (b *Bot) apiSetAdmin(w http.ResponseWriter, r *http.Request) {
	if !requireJSON(w, r) {
		return
	}
	var in struct {
		AdminID int64 `json:"admin_id"`
	}
	if !readBody(w, r, &in) {
		return
	}
	b.mu.Lock()
	_, known := b.cfg.Users[in.AdminID]
	current := b.cfg.AdminID
	name := b.name(in.AdminID)
	panel := b.PanelURL
	b.mu.Unlock()
	switch {
	case in.AdminID <= 0 || !known:
		fail(w, 400, "wybierz osobę z listy rozpoznanych")
		return
	case in.AdminID == current:
		fail(w, 409, name+" jest już administratorem")
		return
	}
	// wysyłka poza blokadą: nieudana oznacza brak prywatnego czatu z botem
	welcome := "👷 Od teraz jesteś administratorem Brygadzisty (zmiana w panelu WWW).\nPrzyciski administracji są pod polem wpisywania, a /pomoc pokazuje komendy.\n\nPanel WWW: " + panel
	if _, err := b.api.Send(in.AdminID, welcome, privateKb()); err != nil {
		fail(w, 409, fmt.Sprintf("bot nie może napisać do tej osoby (%s). Niech otworzy prywatny czat z botem, wyśle /start i spróbuj ponownie", name))
		return
	}
	b.mu.Lock()
	old := b.cfg.AdminID
	oldName := "brak"
	if old != 0 {
		oldName = b.name(old)
	}
	b.cfg.AdminID = in.AdminID
	b.pairCode = ""
	b.saveCfg()
	b.audit("panel", 0, 0, "zmiana administratora", oldName+" → "+name)
	var groups []int64
	for g := range b.inst {
		groups = append(groups, g)
	}
	b.mu.Unlock()

	if old != 0 && old != in.AdminID {
		b.send(old, "Administratorem Brygadzisty jest teraz "+name+" (zmiana w panelu WWW). Nie masz już uprawnień administratora.", tg.RemoveKB{})
		// menu „/” poprzedniego administratora wraca do zwykłego
		set := func(cmds []tg.Command, scope *tg.CommandScope) {
			if err := b.api.SetMyCommands(cmds, scope); err != nil {
				fmt.Println("setMyCommands:", err)
			}
		}
		set([]tg.Command{{Command: "start", Description: "Rozpocznij"}}, &tg.CommandScope{Type: "chat", ChatID: old})
		for _, g := range groups {
			set(commandsFor(scopeGroup), &tg.CommandScope{Type: "chat_member", ChatID: g, UserID: old})
		}
	}
	b.SyncCommands()
	writeJSON(w, 200, map[string]any{"ok": true, "admin_id": in.AdminID})
}
