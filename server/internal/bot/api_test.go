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
	"strconv"
	"strings"
	"testing"
	"time"

	"brygadzista/internal/core"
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
	e.b.bg.Wait()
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
	if !strings.Contains(e.api.lastText(), "WebUI") {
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
	if len(st.Reg.Sites) != 1 {
		t.Fatalf("budowy: %+v", st.Reg.Sites)
	}
	sid := st.Reg.Sites[0].ID
	e.http("POST", "/api/entry", map[string]any{"group_id": gid, "entry": map[string]any{"date": "2026-12-09", "type": "alone", "actor_id": annaI, "target_id": bartI, "site_id": sid}})
	code, _, _ = e.http("POST", "/api/site/delete", map[string]any{"group_id": gid, "id": sid})
	if code != 409 {
		t.Errorf("budowa z wpisami: %d", code)
	}

	code, _, raw := e.http("GET", "/api/export.csv?group_id="+"-100500", nil)
	if code != 200 || !strings.Contains(string(raw), "Bilans po wpisie") {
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
		"group_id": gid, "u1_id": annaI, "u2_id": bartI, "initial_balance": 3, "crew_on": true, "crew_def_u1": 2,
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

func TestAPIHolidaysAndBalanceAlert(t *testing.T) {
	e := newEnv(t)
	e.setup()
	cfg := map[string]any{"instances": []any{map[string]any{
		"group_id": gid, "u1_id": annaI, "u2_id": bartI, "ask_on_holidays": true,
		"days_off": []any{"2026-12-30", "bzdura", "2026-12-29"}, "balance_alert": 2,
	}}}
	if code, m, _ := e.http("POST", "/api/config", cfg); code != 200 {
		t.Fatalf("config: %d %v", code, m)
	}
	st := e.b.inst[gid]
	if !st.AskOnHolidays || len(st.DaysOff) != 2 || st.DaysOff[0] != "2026-12-29" || st.BalanceAlert != 2 {
		t.Fatalf("instancja: %+v", st)
	}
	_, m, _ := e.http("GET", "/api/state", nil)
	var found bool
	for _, i := range m["instances"].([]any) {
		in := i.(map[string]any)
		if in["group_id"].(float64) == float64(gid) && in["ask_on_holidays"] == true && in["balance_alert"].(float64) == 2 && len(in["days_off"].([]any)) == 2 {
			found = true
		}
	}
	if !found {
		t.Error("stan nie zawiera nowych pól")
	}

	count := func() (n int) {
		for _, l := range e.api.log {
			if strings.Contains(l.text, "Bilans osiągnął próg") {
				n++
			}
		}
		return
	}
	add := func(date string) {
		e.http("POST", "/api/entry", map[string]any{"group_id": gid, "entry": map[string]any{"date": date, "type": "alone", "actor_id": annaI, "target_id": bartI}})
	}
	add("2026-12-07") // bilans -1: poniżej progu
	if count() != 0 {
		t.Fatal("za wcześnie")
	}
	add("2026-12-08") // -2: próg
	if count() != 1 {
		t.Fatalf("próg: %d", count())
	}
	add("2026-12-09") // -3: bez powtórki
	if count() != 1 {
		t.Errorf("powtórka powiadomienia: %d", count())
	}
	// spadek poniżej progu i ponowne przekroczenie → znów powiadomienie
	for _, en := range e.b.inst[gid].Entries {
		if en.Date != "2026-12-07" {
			e.http("POST", "/api/entry/delete", map[string]any{"group_id": gid, "id": en.ID})
		}
	}
	add("2026-12-10")
	if count() != 2 {
		t.Errorf("ponowne przekroczenie: %d", count())
	}
}

func TestAPIRejectsDateBeforeSettlement(t *testing.T) {
	e := newEnv(t)
	st := e.setup()
	post := func(entry map[string]any) int {
		code, _, _ := e.http("POST", "/api/entry", map[string]any{"group_id": st.GroupID, "entry": entry})
		return code
	}
	if c := post(map[string]any{"type": "settlement", "date": "2026-03-10"}); c != 200 {
		t.Fatalf("rozliczenie: %d", c)
	}
	if c := post(map[string]any{"type": "solo", "date": "2026-03-09", "actor_id": st.U1ID}); c != 400 {
		t.Fatalf("data przed rozliczeniem: %d", c)
	}
	if c := post(map[string]any{"type": "solo", "date": "2026-03-10", "actor_id": st.U1ID}); c != 200 {
		t.Fatalf("data w dniu rozliczenia: %d", c)
	}
}

func TestAPICrewPerPerson(t *testing.T) {
	e := newEnv(t)
	e.setup()
	cfg := map[string]any{"instances": []any{map[string]any{
		"group_id": gid, "u1_id": annaI, "u2_id": bartI, "crew_on_u1": true, "crew_on_u2": false,
	}}}
	if code, m, _ := e.http("POST", "/api/config", cfg); code != 200 {
		t.Fatalf("config: %d %v", code, m)
	}
	st := e.b.inst[gid]
	if !st.CrewAsks(annaI) || st.CrewAsks(bartI) || !st.CrewOn {
		t.Fatalf("pytania o pracowników: %+v", st)
	}
	cfg["instances"].([]any)[0].(map[string]any)["crew_on_u1"] = false
	e.http("POST", "/api/config", cfg)
	if st.CrewOn || st.CrewAsks(annaI) {
		t.Fatalf("obie wyłączone: %+v", st)
	}
}

func TestMonthlySummary(t *testing.T) {
	e := newEnv(t)
	st := e.setup()
	e.now = time.Date(2026, 12, 1, 10, 0, 0, 0, e.now.Location())
	st.Entries = append(st.Entries,
		core.Entry{ID: "m1", Date: "2026-11-10", Type: core.TypeSolo, ActorID: annaI, Status: core.StatusTelegram},
		core.Entry{ID: "m2", Date: "2026-11-11", Type: core.TypeAlone, ActorID: annaI, TargetID: bartI, Status: core.StatusTelegram})
	e.b.recalc(st)
	txt, ok := e.b.monthlyText(st, "2026-11")
	if !ok || !strings.Contains(txt, "listopad 2026") || !strings.Contains(txt, "Wpisów: 2") {
		t.Fatalf("podsumowanie: %v %q", ok, txt)
	}
	if _, ok := e.b.monthlyText(st, "2026-10"); ok {
		t.Error("pusty miesiąc nie ma podsumowania")
	}
	n := len(e.api.log)
	e.b.mu.Lock()
	e.b.checkMonthly(st, e.now, 10*60)
	e.b.checkMonthly(st, e.now, 10*60)
	e.b.mu.Unlock()
	if len(e.api.log) != n+1 {
		t.Fatalf("podsumowanie raz: %d", len(e.api.log)-n)
	}
	st.LastMonthly = ""
	st.MonthlyOff = true
	e.b.mu.Lock()
	e.b.checkMonthly(st, e.now, 10*60)
	e.b.mu.Unlock()
	if len(e.api.log) != n+1 {
		t.Fatal("wyłączone podsumowanie")
	}
}

func TestAuditLog(t *testing.T) {
	e := newEnv(t)
	st := e.setup()
	e.http("POST", "/api/entry", map[string]any{"group_id": st.GroupID, "entry": map[string]any{"type": "solo", "actor_id": st.U1ID}})
	code, m, _ := e.http("GET", "/api/audit?group_id="+strconv.FormatInt(st.GroupID, 10), nil)
	rows, _ := m["rows"].([]any)
	if code != 200 || len(rows) != 1 || !strings.Contains(rows[0].(map[string]any)["detail"].(string), "dodano wpis") {
		t.Fatalf("dziennik: %d %v", code, m)
	}
	e.say(bartI, "/nowy_wpis")
	e.clickLast(bartI, "🔧 Sam, dla …")
	e.clickLast(bartI, "👤 Siebie (solo)")
	e.say(bartI, "Dolnych Młynów 10")
	_, m, _ = e.http("GET", "/api/audit", nil)
	rows, _ = m["rows"].([]any)
	if len(rows) != 2 || rows[0].(map[string]any)["source"] != "telegram" {
		t.Fatalf("wpis z Telegramu w dzienniku: %v", m)
	}
}

func TestExportReadable(t *testing.T) {
	e := newEnv(t)
	st := e.setup()
	st.Entries = append(st.Entries,
		core.Entry{ID: "x1", Date: "2026-12-08", Time: "20:10", Type: core.TypeAlone, ActorID: annaI, TargetID: bartI, Crew: 1, Status: core.StatusTelegram, Note: "Domek"})
	e.b.recalc(st)
	csv := e.b.csvReport(st, "", "cały okres")
	for _, want := range []string{"zestawienie dni roboczych", "Dzień tygodnia", "wtorek", "Sam, dla drugiego", "Dla kogo", "Domek"} {
		if !strings.Contains(csv, want) {
			t.Errorf("brak %q w CSV:\n%s", want, csv)
		}
	}
	if strings.Contains(csv, "2026-12-09") || strings.Contains(csv, "group_id") {
		t.Errorf("cofnięty wpis i pola techniczne nie powinny być w eksporcie:\n%s", csv)
	}
	txt := e.b.txtReport(st, "", "cały okres")
	if !strings.Contains(txt, "Budowa: Domek") || !strings.Contains(txt, "bilans po wpisie") {
		t.Errorf("txt:\n%s", txt)
	}
}

func TestAPIPartialSettlement(t *testing.T) {
	e := newEnv(t)
	st := e.setup()
	code, _, _ := e.http("POST", "/api/entry", map[string]any{"group_id": gid, "entry": map[string]any{"date": "2026-12-10", "type": "partial", "actor_id": annaI, "target_id": bartI}})
	if code != 400 {
		t.Fatalf("przy bilansie 0 nie ma czego rozliczać: %d", code)
	}
	st.Entries = append(st.Entries,
		core.Entry{ID: "a1", Date: "2026-12-08", Type: core.TypeAlone, ActorID: bartI, TargetID: annaI, Crew: 2, Status: core.StatusTelegram},
		core.Entry{ID: "p1", Date: "2026-12-09", Type: core.TypePartial, ActorID: annaI, TargetID: bartI, Days: 2, Status: core.StatusTelegram})
	e.b.recalc(st)
	if st.Balance != 1 {
		t.Fatalf("bilans %d", st.Balance)
	}
	// usunięcie rozliczenia częściowego z panelu cofa jego wpływ na bilans
	code, _, _ = e.http("POST", "/api/entry/delete", map[string]any{"group_id": gid, "id": "p1"})
	if code != 200 || st.Balance != 3 || st.FindEntry("p1") != nil {
		t.Fatalf("usunięcie rozliczenia częściowego: %d, bilans %d", code, st.Balance)
	}
	// „Rozlicz X dni” z panelu: limit to |bilans|, strony ustawia serwer (dłużnik dla wierzyciela)
	code, _, _ = e.http("POST", "/api/entry", map[string]any{"group_id": gid, "entry": map[string]any{"date": "2026-12-10", "type": "partial", "days": 4, "actor_id": bartI}})
	if code != 400 {
		t.Fatalf("rozliczenie ponad bilans: %d", code)
	}
	code, _, _ = e.http("POST", "/api/entry", map[string]any{"group_id": gid, "entry": map[string]any{"date": "2026-12-10", "type": "partial", "days": 2, "actor_id": bartI}})
	if code != 200 || st.Balance != 1 {
		t.Fatalf("rozliczenie 2 dni z panelu: %d, bilans %d", code, st.Balance)
	}
	last := st.Entries[len(st.Entries)-1]
	if last.Type != core.TypePartial || last.ActorID != annaI || last.TargetID != bartI || last.Days != 2 {
		t.Fatalf("nowe rozliczenie częściowe: %+v", last)
	}
}

func TestStateHidesToken(t *testing.T) {
	if got := maskToken("123456789:AAEhBP0abcd"); got != "••••abcd" {
		t.Fatalf("maska: %q", got)
	}
	if maskToken("abc") != "" || maskToken("") != "" {
		t.Fatal("krótki token nie ma podpowiedzi")
	}
}

func TestRevealTokenAndHint(t *testing.T) {
	e := newEnv(t)
	e.setup()
	e.b.cfg.TgToken = "123456789:AAEhBP0abcd"
	_, m, raw := e.http("GET", "/api/state", nil)
	if strings.Contains(string(raw), "AAEhBP0abcd") && m["tg_token"] != nil {
		t.Fatal("stan nie może zawierać tokena")
	}
	if m["tg_token_hint"] != "••••abcd" {
		t.Fatalf("podpowiedź: %v", m["tg_token_hint"])
	}
	code, m, _ := e.http("POST", "/api/token/reveal", map[string]any{})
	if code != 200 || m["token"] != "123456789:AAEhBP0abcd" {
		t.Fatalf("reveal: %d %v", code, m)
	}
}

func TestChangeAdmin(t *testing.T) {
	e := newEnv(t)
	e.setup()
	if code, _, _ := e.http("POST", "/api/admin/change", map[string]any{"user_id": admin}); code != 400 {
		t.Fatalf("ten sam admin: %d", code)
	}
	if code, _, _ := e.http("POST", "/api/admin/change", map[string]any{"user_id": 123}); code != 400 {
		t.Fatalf("nieznana osoba: %d", code)
	}
	code, m, _ := e.http("POST", "/api/admin/change", map[string]any{"user_id": annaI})
	if code != 200 || m["ok"] != true || e.b.cfg.AdminID != annaI {
		t.Fatalf("zmiana: %d %v admin=%d", code, m, e.b.cfg.AdminID)
	}
	rows, _ := e.b.store.ListAudit(0, 10)
	if len(rows) == 0 || rows[0].Action != "zmiana administratora" {
		t.Fatalf("dziennik: %+v", rows)
	}
}

func TestAuditSettingsDiffAndExport(t *testing.T) {
	e := newEnv(t)
	st := e.setup()
	_ = st
	code, _, _ := e.http("POST", "/api/config", map[string]any{"instances": []map[string]any{{"group_id": gid, "u1_id": annaI, "u2_id": bartI, "prompt_time": "17:30"}}})
	if code != 200 {
		t.Fatalf("config: %d", code)
	}
	rows, _ := e.b.store.ListAudit(0, 10)
	var found bool
	for _, r := range rows {
		if r.Action == "ustawienia" {
			found = true
			if !strings.Contains(r.Detail, "Godzina pytania: ") || !strings.Contains(r.Detail, "→ 17:30") || strings.Contains(r.Detail, "było:") {
				t.Fatalf("różnice: %q", r.Detail)
			}
		}
	}
	if !found {
		t.Fatal("brak wpisu ustawień")
	}
	_, _, csv := e.http("GET", "/api/audit.csv?group_id=0", nil)
	if !strings.HasPrefix(string(csv), "\ufeffData i godzina;") || !strings.Contains(string(csv), "ustawienia") {
		t.Fatalf("csv: %q", string(csv))
	}
	_, _, txt := e.http("GET", "/api/audit.csv?format=txt", nil)
	if !strings.Contains(string(txt), "ustawienia") {
		t.Fatalf("txt: %q", string(txt))
	}
}

func TestCSVSafe(t *testing.T) {
	for in, want := range map[string]string{"=1+1": "'=1+1", "+x": "'+x", "-x": "'-x", "@a": "'@a", "zwykły": "zwykły", "": ""} {
		if got := csvSafe(in); got != want {
			t.Errorf("%q → %q", in, got)
		}
	}
}

func TestAPIHolidays(t *testing.T) {
	e := newEnv(t)
	code, m, _ := e.http("GET", "/api/holidays?year=2026", nil)
	h, _ := m["holidays"].(map[string]any)
	if code != 200 || h["2026-12-25"] != "Boże Narodzenie" || h["2026-04-06"] != "Poniedziałek Wielkanocny" {
		t.Fatalf("święta: %d %v", code, m)
	}
	if code, _, _ := e.http("GET", "/api/holidays?year=abc", nil); code != 400 {
		t.Fatalf("zły rok: %d", code)
	}
}

func TestStatePartsAndCharts(t *testing.T) {
	e := newEnv(t)
	e.setup()
	code, m, _ := e.http("GET", "/api/state?part=diag", nil)
	if code != 200 || m["diag"] == nil || m["instances"] != nil {
		t.Fatalf("part=diag: %d %v", code, m)
	}
	rec := httptest.NewRecorder()
	e.b.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/api/state?part=data", nil))
	etag := rec.Header().Get("ETag")
	if rec.Code != 200 || etag == "" || strings.Contains(rec.Body.String(), `"diag"`) {
		t.Fatalf("part=data: %d etag=%q", rec.Code, etag)
	}
	req := httptest.NewRequest("GET", "/api/state?part=data", nil)
	req.Header.Set("If-None-Match", etag)
	rec = httptest.NewRecorder()
	e.b.Handler().ServeHTTP(rec, req)
	if rec.Code != 304 {
		t.Errorf("niezmieniony stan: %d, oczekiwano 304", rec.Code)
	}

	e.http("POST", "/api/site", map[string]any{"group_id": gid, "name": "Dom", "owner_id": bartI})
	sid := e.b.inst[gid].Reg.Sites[0].ID
	e.http("POST", "/api/entry", map[string]any{"group_id": gid, "entry": map[string]any{"date": "2026-12-09", "type": "alone", "actor_id": annaI, "target_id": bartI, "site_id": sid}})
	code, m, _ = e.http("GET", "/api/charts?group_id="+strconv.FormatInt(gid, 10)+"&bucket=month", nil)
	if code != 200 || len(m["buckets"].([]any)) != 1 || m["bucket"] != "month" {
		t.Fatalf("charts: %d %v", code, m)
	}
	if code, _, _ = e.http("GET", "/api/charts?group_id="+strconv.FormatInt(gid, 10)+"&from=wczoraj", nil); code != 400 {
		t.Errorf("zła data: %d", code)
	}
	if code, _, _ = e.http("GET", "/api/charts?group_id=1", nil); code != 404 {
		t.Errorf("nieznana instancja: %d", code)
	}
}

// BenchmarkAPIState — czas odpowiedzi /api/state przy dużej liczbie wpisów (serializacja pod blokadą b.mu).
func BenchmarkAPIState(b *testing.B) {
	for _, n := range []int{500, 5000} {
		b.Run(strconv.Itoa(n)+"_wpisow", func(b *testing.B) {
			e := newEnv(b)
			st := e.setup()
			for i := 0; i < n; i++ {
				st.Entries = append(st.Entries, core.Entry{ID: "e" + strconv.Itoa(i), Date: "2026-12-10", Type: core.TypeAlone, ActorID: annaI, TargetID: bartI, Status: core.StatusTelegram, Note: "notatka"})
			}
			h := e.b.Handler()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				rec := httptest.NewRecorder()
				h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/state?part=data", nil))
				if rec.Code != 200 {
					b.Fatal(rec.Code)
				}
			}
		})
	}
}

func TestRejectsForeignOrigin(t *testing.T) {
	e := newEnv(t)
	e.setup()
	do := func(method, origin string) int {
		req := httptest.NewRequest(method, "/api/entry/delete", strings.NewReader(`{"group_id":1,"id":"x"}`))
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		rec := httptest.NewRecorder()
		e.b.Handler().ServeHTTP(rec, req)
		return rec.Code
	}
	if c := do("POST", "http://zlosliwa.example"); c != 403 {
		t.Errorf("obcy Origin: %d, oczekiwano 403", c)
	}
	if c := do("POST", "http://example.com"); c == 403 { // httptest.NewRequest używa Host example.com
		t.Errorf("własny Origin odrzucony: %d", c)
	}
	if c := do("POST", ""); c == 403 {
		t.Errorf("brak Origin (curl) odrzucony: %d", c)
	}
	if c := do("GET", "http://zlosliwa.example"); c == 403 {
		t.Errorf("GET nie jest blokowany: %d", c)
	}
}

func TestPanelEntryStatusIsSource(t *testing.T) {
	e := newEnv(t)
	st := e.setup()
	st.Entries = append(st.Entries,
		core.Entry{ID: "t1", Date: "2026-12-08", Type: core.TypeSolo, ActorID: annaI, Status: core.StatusTelegram},
		core.Entry{ID: "au", Date: "2026-12-09", Type: core.TypeSolo, ActorID: annaI, Status: core.StatusAuto, AutoPending: true})
	e.b.recalc(st)
	post := func(id, date string) {
		code, _, raw := e.http("POST", "/api/entry", map[string]any{"group_id": gid, "entry": map[string]any{"id": id, "date": date, "type": "solo", "status": "cancelled", "actor_id": annaI}})
		if code != 200 {
			t.Fatalf("zapis %s: %d %s", id, code, raw)
		}
	}
	post("t1", "2026-12-08") // edycja wpisu z Telegrama zachowuje źródło; status z żądania jest ignorowany
	post("au", "2026-12-09") // edycja wpisu automatycznego daje wpis ręczny z panelu
	post("", "2026-12-10")
	if s := st.FindEntry("t1").Status; s != core.StatusTelegram {
		t.Errorf("t1: %q", s)
	}
	if a := st.FindEntry("au"); a.Status != core.StatusWeb || a.AutoPending {
		t.Errorf("au: %+v", a)
	}
	if last := st.Entries[len(st.Entries)-1]; last.Status != core.StatusWeb {
		t.Errorf("nowy wpis: %+v", last)
	}
}

func TestAPIEntryValidation(t *testing.T) {
	e := newEnv(t)
	st := e.setup()
	post := func(entry map[string]any) int {
		code, _, _ := e.http("POST", "/api/entry", map[string]any{"group_id": gid, "entry": entry})
		return code
	}
	future := e.b.Now().AddDate(0, 0, 3).Format("2006-01-02")
	if c := post(map[string]any{"date": future, "type": "solo", "actor_id": annaI}); c != 400 {
		t.Errorf("data z przyszłości: %d", c)
	}
	if c := post(map[string]any{"date": "2026-12-09", "type": "solo", "actor_id": 999}); c != 400 {
		t.Errorf("autor spoza oznaczonych: %d", c)
	}
	if c := post(map[string]any{"date": "2026-12-09", "type": "together", "actor_id": annaI, "target_id": 999}); c != 400 {
		t.Errorf("zły gospodarz: %d", c)
	}
	if c := post(map[string]any{"date": "2026-12-09", "type": "alone", "actor_id": annaI, "target_id": annaI}); c != 400 {
		t.Errorf("sam dla siebie jako alone: %d", c)
	}
	if c := post(map[string]any{"date": "2026-12-09", "type": "solo", "actor_id": annaI, "site_id": 777}); c != 400 {
		t.Errorf("nieistniejąca budowa: %d", c)
	}
	if len(st.Entries) != 0 {
		t.Fatalf("żaden z odrzuconych wpisów nie powinien się zapisać: %+v", st.Entries)
	}
	// edycja dnia wolnego: „zmieniono”, nie „dodano”
	day := "2026-12-09"
	if c := post(map[string]any{"date": day, "type": "off", "actor_id": annaI}); c != 200 {
		t.Fatalf("dzień wolny: %d", c)
	}
	id := st.Entries[0].ID
	if c := post(map[string]any{"id": id, "date": day, "type": "solo", "actor_id": annaI}); c != 200 {
		t.Fatalf("edycja dnia wolnego: %d", c)
	}
	if len(st.Entries) != 1 || st.Entries[0].ID != id || !strings.Contains(e.api.lastText(), "zmieniono") {
		t.Errorf("edycja: %+v %q", st.Entries, e.api.lastText())
	}
}

func TestTodayQuestionHasNoOtherDate(t *testing.T) {
	e := newEnv(t)
	st := e.setup()
	for _, row := range e.b.reminderKb(st) {
		for _, bt := range row {
			if bt.Data == "e:d" {
				t.Fatal("pytanie wieczorne dotyczy tylko dziś — bez „Inna data”")
			}
		}
	}
}

func TestFinalizeRechecksConflict(t *testing.T) {
	e := newEnv(t)
	st := e.setup()
	e.say(annaI, "/nowy_wpis")
	e.clickLast(annaI, "🔧 Sam, dla …")
	e.clickLast(annaI, "👤 Siebie (solo)")
	// w trakcie pytań partner dopisuje wpis wspólny
	st.Entries = append(st.Entries, core.Entry{ID: "j1", Date: e.b.today(), Type: core.TypeTogether, ActorID: bartI, TargetID: bartI, Status: core.StatusTelegram})
	e.say(annaI, "Dolnych Młynów 10")
	if len(st.Entries) != 1 || !strings.Contains(e.api.lastText(), "Nie zapisałem") {
		t.Fatalf("konflikt przy zapisie: %+v %q", st.Entries, e.api.lastText())
	}
}
