package bot

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"sync/atomic"
	"time"
)

const (
	defaultKeepDays = 60
	backupHour      = 3
	backupMinute    = 15
)

var localBackupRe = regexp.MustCompile(`^brygadzista_backup_(\d{4}-\d{2}-\d{2})\.zip$`)

// BackupConfig — kopie zapasowe. Domyślnie (puste pole) kopia dzienna jest WŁĄCZONA, stąd „Disabled”.
type BackupConfig struct {
	Disabled bool `json:"disabled"`
	KeepDays int  `json:"keep_days"` // 0 = domyślnie 60
}

func (c BackupConfig) keepDays() int {
	if c.KeepDays <= 0 {
		return defaultKeepDays
	}
	return c.KeepDays
}

// BackupResult — wynik ostatniej kopii (kv "backup_last").
type BackupResult struct {
	At     string `json:"at"`
	Reason string `json:"reason"`
	OK     bool   `json:"ok"`
	File   string `json:"file"`
	Size   int    `json:"size"`
	Local  string `json:"local"` // "ok" lub błąd
}

// buildBackupZip buduje pełny backup (config.json, registry.json, inst_<gid>.json, backup_info.json; ZIP bez kompresji).
// Ustawienia kopii zapasowych nie trafiają do archiwum.
func (b *Bot) buildBackupZip() (data []byte, name string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	add := func(n string, d []byte) {
		f, _ := zw.CreateHeader(&zip.FileHeader{Name: n, Method: zip.Store, Modified: b.Now()})
		_, _ = f.Write(d)
	}
	cfg := *b.cfg
	cfg.Backup = BackupConfig{}
	cfgJSON, _ := json.Marshal(cfg)
	add("config.json", cfgJSON)
	regJSON, _ := json.Marshal(b.store.Registry())
	add("registry.json", regJSON) // budowy i notatki osób oraz par
	n := 0
	for _, st := range b.sortedInstances() {
		j, _ := json.Marshal(st)
		add(fmt.Sprintf("inst_%d.json", st.GroupID), j)
		n++
	}
	info, _ := json.Marshal(map[string]any{"app": "Brygadzista", "firmware": b.Version, "platform": "server", "created": b.Now().Format("2006-01-02 15:04:05"), "instances": n, "format": 1})
	add("backup_info.json", info)
	_ = zw.Close()
	return buf.Bytes(), "brygadzista_backup_" + b.today() + ".zip"
}

// runBackup wykonuje kopię do pliku lokalnego (w BackupDir). Nie wolno wołać z trzymanym b.mu.
func (b *Bot) runBackup(reason string) BackupResult {
	data, name := b.buildBackupZip()
	b.mu.Lock()
	bc := b.cfg.Backup
	b.mu.Unlock()
	res := BackupResult{At: b.Now().Format("2006-01-02 15:04:05"), Reason: reason, File: name, Size: len(data)}
	res.Local = "ok"
	if b.BackupDir == "" {
		res.Local = "katalog kopii nie jest ustawiony"
	} else if err := writeLocalBackup(b.BackupDir, name, data, bc.keepDays(), b.Now()); err != nil {
		res.Local = err.Error()
	}
	res.OK = res.Local == "ok"
	if j, err := json.Marshal(res); err == nil {
		_ = b.store.SetKV("backup_last", string(j))
	}
	if !res.OK {
		b.notifyAdmin("backup_fail", "⚠️ Kopia zapasowa nie powiodła się: "+res.Local, 20*time.Hour)
	}
	return res
}

func writeLocalBackup(dir, name string, data []byte, keepDays int, now time.Time) error {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}
	tmp := filepath.Join(dir, name+".tmp")
	if err := os.WriteFile(tmp, data, 0o640); err != nil {
		return err
	}
	if err := os.Rename(tmp, filepath.Join(dir, name)); err != nil {
		os.Remove(tmp)
		return err
	}
	cutoff := now.AddDate(0, 0, -keepDays).Format("2006-01-02")
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if m := localBackupRe.FindStringSubmatch(e.Name()); m != nil && m[1] < cutoff {
			os.Remove(filepath.Join(dir, e.Name()))
		}
	}
	return nil
}

// localBackups — lista plików kopii (najnowsze pierwsze).
func (b *Bot) localBackups() []map[string]any {
	out := []map[string]any{}
	if b.BackupDir == "" {
		return out
	}
	entries, _ := os.ReadDir(b.BackupDir)
	for _, e := range entries {
		if !localBackupRe.MatchString(e.Name()) {
			continue
		}
		if fi, err := e.Info(); err == nil {
			out = append(out, map[string]any{"name": e.Name(), "size": fi.Size(), "modified": fi.ModTime().Format("2006-01-02 15:04")})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i]["name"].(string) > out[j]["name"].(string) })
	return out
}

var backupBusy atomic.Bool

// maybeBackup uruchamiane z tickera: raz dziennie po 03:15 (z nadrabianiem po restarcie).
func (b *Bot) maybeBackup() {
	b.mu.Lock()
	disabled := b.cfg.Backup.Disabled
	now := b.Now()
	today := b.today()
	b.mu.Unlock()
	if disabled || now.Hour()*60+now.Minute() < backupHour*60+backupMinute {
		return
	}
	if v, _ := b.store.GetKV("backup_date"); v == today {
		return
	}
	if !backupBusy.CompareAndSwap(false, true) {
		return
	}
	defer backupBusy.Store(false)
	_ = b.store.SetKV("backup_date", today)
	b.runBackup("harmonogram")
}
