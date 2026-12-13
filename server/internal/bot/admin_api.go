package bot

import (
	"net/http"
	"strconv"

	"brygadzista/internal/core"
)

// POST /api/token/reveal — token bota na żądanie (panel nie trzyma go w stanie strony).
func (b *Bot) apiRevealToken(w http.ResponseWriter, r *http.Request) {
	b.mu.Lock()
	t := b.cfg.TgToken
	b.mu.Unlock()
	writeJSON(w, 200, map[string]any{"token": t})
}

// POST /api/admin/change {user_id} — zmiana administratora na jedną ze znanych osób.
// Nowy administrator dostaje wiadomość prywatną; gdy Telegram jej nie dostarczy (brak czatu z botem), zmiany nie ma.
func (b *Bot) apiChangeAdmin(w http.ResponseWriter, r *http.Request) {
	var in struct {
		UserID int64 `json:"user_id"`
	}
	if !readBody(w, r, &in) {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if in.UserID <= 0 {
		fail(w, 400, "wybierz osobę")
		return
	}
	if _, known := b.cfg.Users[in.UserID]; !known {
		fail(w, 400, "nieznana osoba")
		return
	}
	old := b.cfg.AdminID
	if in.UserID == old {
		fail(w, 400, "ta osoba jest już administratorem")
		return
	}
	if _, err := b.api.Send(in.UserID, "Zostajesz administratorem Brygadzisty. Panel WWW: "+b.PanelURL+"\nPrzyciski administracji pojawią się pod polem wpisywania w tym czacie.", privateKb()); err != nil {
		fail(w, 409, "Telegram nie dostarczył wiadomości do tej osoby — niech otworzy prywatny czat z botem i wyśle /start, potem spróbuj ponownie")
		return
	}
	b.cfg.AdminID = in.UserID
	b.saveCfg()
	go b.SyncCommands()
	if old != 0 {
		b.send(old, "Administratorem Brygadzisty jest teraz "+b.name(in.UserID)+" (zmiana z panelu WWW). Nie masz już menu administracji.", nil)
	}
	b.audit("panel", 0, 0, "zmiana administratora", b.name(old)+" → "+b.name(in.UserID)+" (ID "+strconv.FormatInt(in.UserID, 10)+")")
	writeJSON(w, 200, map[string]any{"ok": true, "admin_id": in.UserID})
}

// GET /api/holidays?year=RRRR — polskie święta ustawowe (data → nazwa), do oznaczania w kalendarzu panelu.
func apiHolidays(w http.ResponseWriter, r *http.Request) {
	y, err := strconv.Atoi(r.URL.Query().Get("year"))
	if err != nil || y < 2000 || y > 2100 {
		fail(w, 400, "zły rok")
		return
	}
	writeJSON(w, 200, map[string]any{"year": y, "holidays": core.Holidays(y)})
}
