package bot

import (
	"encoding/csv"
	"net/http"
	"strconv"
	"strings"

	"brygadzista/internal/core"
)

// audit dopisuje zmianę do dziennika. Wolno wołać z zablokowanym b.mu; błędy zapisu są pomijane.
func (b *Bot) audit(source string, actor int64, gid int64, action, detail string) {
	name := ""
	if actor != 0 {
		name = b.fullName(actor)
	}
	_ = b.store.AddAudit(core.AuditRow{TS: b.Now().Format("2006-01-02 15:04:05"), Source: source, Actor: name, GroupID: gid, Action: action, Detail: detail})
}

// GET /api/audit?group_id=&limit= — najnowsze zmiany (domyślnie 200, max 5000).
func (b *Bot) apiAudit(w http.ResponseWriter, r *http.Request) {
	gid, _ := strconv.ParseInt(r.URL.Query().Get("group_id"), 10, 64)
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 {
		limit = 200
	}
	limit = min(limit, 5000)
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

// GET /api/audit.csv?group_id=&format=csv|txt — eksport dziennika (do 5000 pozycji, od najnowszej).
func (b *Bot) apiAuditExport(w http.ResponseWriter, r *http.Request) {
	gid, _ := strconv.ParseInt(r.URL.Query().Get("group_id"), 10, 64)
	rows, err := b.store.ListAudit(gid, 5000)
	if err != nil {
		fail(w, 500, "nie można odczytać dziennika")
		return
	}
	day := b.Now().Format("2006-01-02")
	src := func(s string) string {
		if s == "panel" {
			return "panel"
		}
		return "Telegram"
	}
	if r.URL.Query().Get("format") == "txt" {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="dziennik_zmian_`+day+`.txt"`)
		var sb strings.Builder
		for _, x := range rows {
			sb.WriteString(x.TS + " · " + src(x.Source))
			if x.Actor != "" {
				sb.WriteString(" · " + x.Actor)
			}
			sb.WriteString(" · " + b.groupTitleFor(x.GroupID) + " · " + x.Action + "\n    " + x.Detail + "\n")
		}
		_, _ = w.Write([]byte(sb.String()))
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="dziennik_zmian_`+day+`.csv"`)
	_, _ = w.Write([]byte("\ufeff")) // BOM: Excel poprawnie czyta polskie znaki
	cw := csv.NewWriter(w)
	cw.Comma = ';'
	_ = cw.Write([]string{"Data i godzina", "Źródło", "Kto", "Grupa", "Akcja", "Szczegóły"})
	for _, x := range rows {
		_ = cw.Write([]string{x.TS, src(x.Source), csvSafe(x.Actor), csvSafe(b.groupTitleFor(x.GroupID)), x.Action, csvSafe(x.Detail)})
	}
	cw.Flush()
}

// groupTitleFor — nazwa grupy do eksportu (0 = „wszystkie”/ogólne).
func (b *Bot) groupTitleFor(gid int64) string {
	if gid == 0 {
		return "—"
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if in := b.inst[gid]; in != nil && in.Name != "" {
		return in.Name
	}
	if t := b.cfg.Groups[gid]; t != "" {
		return t
	}
	return strconv.FormatInt(gid, 10)
}

// csvSafe — komórka zaczynająca się od = + - @ (lub tabulatora/CR) bywa w Excelu wykonana jako formuła; dopisujemy apostrof.
func csvSafe(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}
