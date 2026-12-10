package bot

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
)

func (b *Bot) apiBackupStatus(w http.ResponseWriter, r *http.Request) {
	b.mu.Lock()
	bc := b.cfg.Backup
	b.mu.Unlock()
	out := map[string]any{"daily": !bc.Disabled, "keep_days": bc.keepDays(), "dir": b.BackupDir, "files": b.localBackups(), "at": "03:15"}
	if v, ok := b.store.GetKV("backup_last"); ok {
		var last BackupResult
		if json.Unmarshal([]byte(v), &last) == nil {
			out["last"] = last
		}
	}
	writeJSON(w, 200, out)
}

func (b *Bot) apiBackupConfig(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Daily    bool `json:"daily"`
		KeepDays int  `json:"keep_days"`
	}
	if !readBody(w, r, &body) {
		return
	}
	if body.KeepDays < 1 || body.KeepDays > 3650 {
		fail(w, 400, "liczba dni przechowywania: 1–3650")
		return
	}
	b.mu.Lock()
	b.cfg.Backup.Disabled = !body.Daily
	b.cfg.Backup.KeepDays = body.KeepDays
	b.saveCfg()
	b.mu.Unlock()
	writeJSON(w, 200, map[string]any{"ok": true})
}

func (b *Bot) apiBackupRun(w http.ResponseWriter, r *http.Request) {
	if !backupBusy.CompareAndSwap(false, true) {
		fail(w, 409, "kopia już trwa")
		return
	}
	defer backupBusy.Store(false)
	res := b.runBackup("ręcznie")
	writeJSON(w, 200, map[string]any{"ok": res.OK, "result": res})
}

func (b *Bot) apiBackupFile(w http.ResponseWriter, r *http.Request) {
	name := r.URL.Query().Get("name")
	if b.BackupDir == "" || !localBackupRe.MatchString(name) { // tylko nazwy z wzorca — bez ścieżek
		http.NotFound(w, r)
		return
	}
	data, err := os.ReadFile(filepath.Join(b.BackupDir, name))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	_, _ = w.Write(data)
}
