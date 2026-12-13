package bot

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPanelPassword(t *testing.T) {
	e := newEnv(t)
	e.setup()
	h := e.b.Handler()
	call := func(method, path, body, remote string, cookie *http.Cookie) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		if remote != "" {
			req.RemoteAddr = remote
		}
		if cookie != nil {
			req.AddCookie(cookie)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	want := func(rec *httptest.ResponseRecorder, code int, what string) {
		t.Helper()
		if rec.Code != code {
			t.Fatalf("%s: %d %s", what, rec.Code, rec.Body.String())
		}
	}

	want(call("GET", "/api/state", "", "", nil), 200, "bez hasła")
	want(call("POST", "/api/password", `{"new":"123"}`, "", nil), 400, "za krótkie")
	rec := call("POST", "/api/password", `{"new":"tajne123"}`, "", nil)
	want(rec, 200, "ustawienie")
	cookie := rec.Result().Cookies()[0]

	want(call("GET", "/api/state", "", "", nil), 401, "bez sesji")
	want(call("GET", "/api/backup.zip", "", "", nil), 401, "kopia bez sesji")
	want(call("GET", "/api/state", "", "", cookie), 200, "z sesją")
	want(call("GET", "/api/state", "", "127.0.0.1:5000", nil), 200, "sprawdzenie z kontenera")
	want(call("GET", "/api/backup.zip", "", "127.0.0.1:5000", nil), 401, "kopia z kontenera")
	want(call("POST", "/api/login", `{"password":"zle"}`, "", nil), 401, "błędne hasło")
	want(call("POST", "/api/login", `{"password":"tajne123"}`, "", nil), 200, "logowanie")
	want(call("POST", "/api/password", `{"old":"zle","new":""}`, "", cookie), 403, "usuwanie bez starego")

	want(call("POST", "/api/password", `{"old":"tajne123","new":"nowe-haslo"}`, "", cookie), 200, "zmiana")
	want(call("GET", "/api/state", "", "", cookie), 401, "stara sesja po zmianie")

	e.b.mu.Lock()
	e.b.removePanelPassword()
	e.b.mu.Unlock()
	want(call("GET", "/api/state", "", "", nil), 200, "po usunięciu przez bota")
}
