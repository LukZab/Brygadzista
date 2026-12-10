package bot

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func (e *env) http(method, path string, body any) (int, map[string]any, []byte) {
	e.t.Helper()
	var rd io.Reader
	if body != nil {
		j, _ := json.Marshal(body)
		rd = bytes.NewReader(j)
	}
	req := httptest.NewRequest(method, path, rd)
	rec := httptest.NewRecorder()
	e.b.Handler().ServeHTTP(rec, req)
	raw := rec.Body.Bytes()
	var m map[string]any
	_ = json.Unmarshal(raw, &m)
	return rec.Code, m, raw
}

func TestAPIStateAndEntries(t *testing.T) {
	e := newEnv(t)
	e.setup()
	e.b.Version = "test"
	code, m, _ := e.http("GET", "/api/state", nil)
	if code != 200 || m["diag"].(map[string]any)["platform"] != "server" {
		t.Fatalf("state: %d %v", code, m)
	}
	if n := len(m["instances"].([]any)); n < 3 {
		t.Fatalf("sloty instancji: %d", n)
	}

	entry := map[string]any{"date": "2026-12-09", "type": "alone", "actor_id": annaI, "target_id": bartI, "crew": 1}
	code, m, _ = e.http("POST", "/api/entry", map[string]any{"group_id": gid, "entry": entry})
	if code != 200 || m["ok"] != true {
		t.Fatalf("wpis: %d %v", code, m)
	}
	if m["balance"].(float64) != -2 {
		t.Errorf("bilans po wpisie z pracownikiem: %v", m["balance"])
	}
	if !strings.Contains(e.api.lastText(), "Panel WWW") {
		t.Errorf("brak ogłoszenia: %q", e.api.lastText())
	}
	// konflikt tego samego dnia
	code, _, _ = e.http("POST", "/api/entry", map[string]any{"group_id": gid, "entry": entry})
	if code != 409 {
		t.Errorf("oczekiwano 409, jest %d", code)
	}
	// usunięcie
	id := e.b.inst[gid].Entries[0].ID
	code, m, _ = e.http("POST", "/api/entry/delete", map[string]any{"group_id": gid, "id": id})
	if code != 200 || m["balance"].(float64) != 0 {
		t.Errorf("usuwanie: %d %v", code, m)
	}
	code, _, _ = e.http("POST", "/api/entry/delete", map[string]any{"group_id": gid, "id": id})
	if code != 404 {
		t.Errorf("ponowne usunięcie: %d", code)
	}
	code, _, _ = e.http("POST", "/api/entry", map[string]any{"group_id": 1, "entry": entry})
	if code != 404 {
		t.Errorf("nieznana grupa: %d", code)
	}
}

func TestAPISitesCSVBackup(t *testing.T) {
	e := newEnv(t)
	e.setup()
	code, m, _ := e.http("POST", "/api/site", map[string]any{"group_id": gid, "name": "Dom Kowalskich", "owner_id": bartI})
	if code != 200 {
		t.Fatalf("budowa: %d %v", code, m)
	}
	st := e.b.inst[gid]
	if len(st.Sites) != 1 {
		t.Fatalf("budowy: %+v", st.Sites)
	}
	sid := st.Sites[0].ID
	e.http("POST", "/api/entry", map[string]any{"group_id": gid, "entry": map[string]any{"date": "2026-12-09", "type": "alone", "actor_id": annaI, "target_id": bartI, "site_id": sid}})
	code, _, _ = e.http("POST", "/api/site/delete", map[string]any{"group_id": gid, "id": sid})
	if code != 409 {
		t.Errorf("budowa z wpisami: %d", code)
	}

	code, _, raw := e.http("GET", "/api/export.csv?group_id="+"-100500", nil)
	if code != 200 || !strings.Contains(string(raw), "crew") {
		t.Errorf("csv: %d %q", code, raw)
	}

	code, _, raw = e.http("GET", "/api/backup.zip", nil)
	if code != 200 {
		t.Fatalf("zip: %d", code)
	}
	zr, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		t.Fatal(err)
	}
	var inst []byte
	for _, f := range zr.File {
		if strings.HasPrefix(f.Name, "inst_") {
			rc, _ := f.Open()
			inst, _ = io.ReadAll(rc)
			rc.Close()
		}
	}
	if inst == nil {
		t.Fatal("brak inst_ w zip")
	}
	// przywrócenie do nowej grupy
	req := httptest.NewRequest("POST", "/api/restore?group_id=-100777", bytes.NewReader(inst))
	rec := httptest.NewRecorder()
	e.b.Handler().ServeHTTP(rec, req)
	if rec.Code != 200 || e.b.inst[-100777] == nil || len(e.b.inst[-100777].Entries) != 1 {
		t.Errorf("restore: %d %s", rec.Code, rec.Body.String())
	}

	if rec := httptest.NewRecorder(); true {
		e.b.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/api/avatar?id=5", nil))
		if rec.Code != http.StatusNotFound {
			t.Errorf("avatar: %d", rec.Code)
		}
	}
}

func TestAPIConfigInstances(t *testing.T) {
	e := newEnv(t)
	e.setup()
	cfg := map[string]any{"instances": []any{map[string]any{
		"group_id": gid, "user1_id": annaI, "user2_id": bartI, "initial_balance": 3, "crew_on": true, "crew_def_u1": 2,
	}}}
	code, m, _ := e.http("POST", "/api/config", cfg)
	if code != 200 {
		t.Fatalf("config: %d %v", code, m)
	}
	st := e.b.inst[gid]
	if st.InitialBalance != 3 || !st.CrewOn || st.CrewDefU1 != 2 || st.Balance != 3 {
		t.Errorf("instancja: %+v", st)
	}
	// usunięcie instancji przez pustą listę
	code, _, _ = e.http("POST", "/api/config", map[string]any{"instances": []any{}})
	if code != 200 || e.b.inst[gid] != nil {
		t.Errorf("usuwanie instancji: %d", code)
	}
}

func TestBackupDailyAndAPI(t *testing.T) {
	e := newEnv(t)
	e.setup()
	e.b.BackupDir = t.TempDir()
	e.b.Version = "test"

	// przed 03:15 nic się nie dzieje
	e.now = time.Date(2026, 12, 10, 2, 0, 0, 0, time.UTC)
	e.b.maybeBackup()
	if len(e.b.localBackups()) != 0 {
		t.Fatal("kopia przed 03:15")
	}
	e.now = time.Date(2026, 12, 10, 3, 16, 0, 0, time.UTC)
	e.b.maybeBackup()
	files := e.b.localBackups()
	if len(files) != 1 || files[0]["name"] != "brygadzista_backup_2026-12-10.zip" {
		t.Fatalf("pliki: %v", files)
	}
	// drugi raz tego samego dnia — bez nowej kopii (znacznik w kv)
	os.Remove(filepath.Join(e.b.BackupDir, "brygadzista_backup_2026-12-10.zip"))
	e.b.maybeBackup()
	if len(e.b.localBackups()) != 0 {
		t.Error("kopia powinna być raz dziennie")
	}
	// retencja: stary plik znika, obcy zostaje
	os.WriteFile(filepath.Join(e.b.BackupDir, "brygadzista_backup_2026-09-01.zip"), []byte("x"), 0o640)
	os.WriteFile(filepath.Join(e.b.BackupDir, "inne.txt"), []byte("x"), 0o640)
	code, m, _ := e.http("POST", "/api/backup/run", nil)
	if code != 200 || m["ok"] != true {
		t.Fatalf("run: %d %v", code, m)
	}
	if _, err := os.Stat(filepath.Join(e.b.BackupDir, "brygadzista_backup_2026-09-01.zip")); err == nil {
		t.Error("stara kopia powinna zniknąć")
	}
	if _, err := os.Stat(filepath.Join(e.b.BackupDir, "inne.txt")); err != nil {
		t.Error("obcy plik nie może zniknąć")
	}
	// status, pobranie, ochrona przed ścieżkami
	code, m, _ = e.http("GET", "/api/backup/status", nil)
	if code != 200 || m["last"] == nil || len(m["files"].([]any)) != 1 {
		t.Errorf("status: %v", m)
	}
	code, _, raw := e.http("GET", "/api/backup/file?name=brygadzista_backup_2026-12-10.zip", nil)
	if code != 200 || len(raw) < 100 {
		t.Errorf("pobranie: %d", code)
	}
	if code, _, _ := e.http("GET", "/api/backup/file?name=../brygadzista.db", nil); code != 404 {
		t.Errorf("ścieżka powinna być odrzucona: %d", code)
	}
	// konfiguracja i wyłączenie
	if code, _, _ = e.http("POST", "/api/backup/config", map[string]any{"daily": false, "keep_days": 0}); code != 400 {
		t.Errorf("zła retencja: %d", code)
	}
	e.http("POST", "/api/backup/config", map[string]any{"daily": false, "keep_days": 30})
	e.now = e.now.AddDate(0, 0, 1)
	e.b.maybeBackup()
	if len(e.b.localBackups()) != 1 {
		t.Error("wyłączona kopia dzienna nie powinna działać")
	}
	// kopia nie zawiera ustawień kopii zapasowych ani nie psuje przywracania
	data, _ := e.b.buildBackupZip()
	if bytes.Contains(data, []byte(`"keep_days":30`)) {
		t.Error("ustawienia kopii nie powinny trafiać do ZIP")
	}
}
