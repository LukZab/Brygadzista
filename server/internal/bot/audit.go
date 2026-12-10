package bot

import (
	"net/http"
	"strconv"

	"brygadzista/internal/core"
)

// audit dopisuje zmianę do dziennika. Wolno wołać z zablokowanym b.mu; błędy zapisu są pomijane.
func (b *Bot) audit(source string, actor int64, gid int64, action, detail string) {
	name := ""
	if actor != 0 {
		name = b.name(actor)
	}
	_ = b.store.AddAudit(core.AuditRow{TS: b.Now().Format("2006-01-02 15:04:05"), Source: source, Actor: name, GroupID: gid, Action: action, Detail: detail})
}

// GET /api/audit?group_id=&limit= — najnowsze zmiany (domyślnie 200, max 1000).
func (b *Bot) apiAudit(w http.ResponseWriter, r *http.Request) {
	gid, _ := strconv.ParseInt(r.URL.Query().Get("group_id"), 10, 64)
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 {
		limit = 200
	}
	limit = min(limit, 1000)
	rows, err := b.store.ListAudit(gid, limit)
	if err != nil {
		fail(w, 500, "nie można odczytać dziennika")
		return
	}
	if rows == nil {
		rows = []core.AuditRow{}
	}
	writeJSON(w, 200, map[string]any{"rows": rows})
}
