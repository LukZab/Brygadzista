package core

// AuditRow — wpis dziennika zmian (kto, skąd, co).
type AuditRow struct {
	ID      int64  `json:"id"`
	TS      string `json:"ts"`
	Source  string `json:"source"` // "panel" albo "telegram"
	Actor   string `json:"actor"`  // imię i nazwisko (telegram) lub pusty (panel)
	GroupID int64  `json:"group_id"`
	Action  string `json:"action"`
	Detail  string `json:"detail"`
}
