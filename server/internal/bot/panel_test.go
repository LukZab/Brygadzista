package bot

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"brygadzista/internal/tg"
)

// postJSON wysyła żądanie z nagłówkiem, którego wymagają wrażliwe adresy.
func (e *env) postJSON(path, contentType, body string) (int, string) {
	req := httptest.NewRequest("POST", path, strings.NewReader(body))
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	rec := httptest.NewRecorder()
	e.b.Handler().ServeHTTP(rec, req)
	return rec.Code, rec.Body.String()
}

func TestRevealToken(t *testing.T) {
	e := newEnv(t)
	e.b.cfg.TgToken = "123456789:AAsecret"
	code, body := e.postJSON("/api/token/reveal", "application/json", "{}")
	if code != 200 || !strings.Contains(body, "123456789:AAsecret") {
		t.Fatalf("odsłonięcie: %d %s", code, body)
	}
	if code, body = e.postJSON("/api/token/reveal", "text/plain", "{}"); code != http.StatusUnsupportedMediaType || strings.Contains(body, "AAsecret") {
		t.Fatalf("bez JSON: %d %s", code, body)
	}
}

type blockedAPI struct{ *fakeAPI }

func (blockedAPI) Send(int64, string, any) (int64, error) {
	return 0, errors.New("Forbidden: bot can't initiate conversation with a user")
}

func TestSetAdmin(t *testing.T) {
	e := newEnv(t)
	e.setup()
	set := func(body string) (int, string) { return e.postJSON("/api/admin", "application/json", body) }
	if code, _ := set(`{"admin_id":111}`); code != 400 {
		t.Fatalf("nieznana osoba: %d", code)
	}
	e.b.api = blockedAPI{e.api}
	if code, body := set(`{"admin_id":9000000001}`); code != 409 || e.b.cfg.AdminID != admin {
		t.Fatalf("bez czatu prywatnego: %d %s", code, body)
	}
	e.b.api = e.api
	n := len(e.api.log)
	if code, body := set(`{"admin_id":9000000001}`); code != 200 || e.b.cfg.AdminID != annaI {
		t.Fatalf("zmiana: %d %s", code, body)
	}
	got := e.api.log[n:]
	if len(got) != 2 || got[0].chat != annaI || got[1].chat != admin {
		t.Fatalf("wiadomości: %+v", got)
	}
	if _, ok := got[1].markup.(tg.RemoveKB); !ok {
		t.Error("poprzedni administrator traci przyciski")
	}
	e.api.mu.Lock() // parowanie ustawia menu w osobnej gorutynie
	menu := e.api.menus["chat:1553963002:0"]
	e.api.mu.Unlock()
	if len(menu) != 1 {
		t.Errorf("menu poprzedniego administratora: %v", menu)
	}
	rows, _ := e.b.store.ListAudit(0, 1)
	if len(rows) != 1 || rows[0].Action != "zmiana administratora" || rows[0].Detail != "Łukasz Zabawiński → Anna Kowalska" {
		t.Fatalf("dziennik: %+v", rows)
	}
}

func TestSettingsDiff(t *testing.T) {
	old := "było: osoby Łukasz Zabawiński/ID 0, godz. 18:30, dni 62, bilans pocz. -5, pracownicy false/false (dom. 0/0), święta false, wolne [], próg 0, miesięczne true" +
		" → jest: osoby Łukasz Zabawiński/ID 0, godz. 17:30, dni 62, bilans pocz. -5, pracownicy true/false (dom. 0/0), święta false, wolne [], próg 0, miesięczne true"
	want := "Godzina pytania: 18:30 → 17:30; Pytanie o pracowników (Łukasz Zabawiński): nie → tak"
	if got := readableDetail("ustawienia", old); got != want {
		t.Fatalf("stary wpis:\n%s", got)
	}
	if got := readableDetail("wpis", old); got != old {
		t.Error("inne czynności bez zmian")
	}
	if got := readableDetail("ustawienia", "było: coś → jest: innego"); got != "było: coś → jest: innego" {
		t.Errorf("nierozpoznany format: %q", got)
	}
	for mask, text := range map[uint8]string{62: "pn–pt", 0: "żaden", 254: "pn–nd", 2 | 4 | 64: "pn, wt, so"} {
		if got := daysText(mask); got != text {
			t.Errorf("dni %d: %q, chcę %q", mask, got, text)
		}
	}
}

func TestAuditFiltersAndExport(t *testing.T) {
	e := newEnv(t)
	st := e.setup()
	e.b.audit("panel", 0, st.GroupID, "wpis", "pierwszy")
	e.b.audit("telegram", annaI, st.GroupID, "wpis", "drugi")
	e.b.audit("panel", 0, st.GroupID, "wpis", "=1+1")

	_, m, _ := e.http("GET", "/api/audit?limit=2", nil)
	rows := m["rows"].([]any)
	if len(rows) != 2 || m["more"] != true {
		t.Fatalf("strona 1: %v", m)
	}
	last := rows[1].(map[string]any)["id"].(float64)
	_, m, _ = e.http("GET", "/api/audit?limit=2&before="+strconv.FormatInt(int64(last), 10), nil)
	if rows = m["rows"].([]any); len(rows) != 1 || m["more"] != false {
		t.Fatalf("strona 2: %v", m)
	}
	_, m, _ = e.http("GET", "/api/audit?source=telegram&q=DRU", nil)
	if rows = m["rows"].([]any); len(rows) != 1 {
		t.Fatalf("filtry: %v", m)
	}

	_, _, raw := e.http("GET", "/api/audit.csv", nil)
	csv := string(raw)
	for _, want := range []string{"\ufeff\"Czas\";", `"Anna Kowalska"`, `"Dziennik budowy"`, `"'=1+1"`} {
		if !strings.Contains(csv, want) {
			t.Errorf("brak %q w CSV:\n%s", want, csv)
		}
	}
	_, _, raw = e.http("GET", "/api/audit.txt?source=telegram", nil)
	if txt := string(raw); !strings.Contains(txt, "drugi") || strings.Contains(txt, "pierwszy") {
		t.Errorf("txt:\n%s", txt)
	}
}
