package bot

// Opcjonalne hasło panelu WWW. Bez hasła panel działa jak dotąd; po ustawieniu wszystkie wywołania /api/ wymagają
// zalogowania (ciasteczko sesji). Skrót hasła leży w bazie (nie w config.json), więc nie trafia do kopii ZIP.

import (
	"crypto/hmac"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	panelPassKey  = "panel_pass" // "sól$skrót" w hex; pusta wartość = bez hasła
	sessionCookie = "brygadzista_sesja"
	sessionTTL    = 30 * 24 * time.Hour
	minPassLen    = 6
)

// loginMu szereguje nieudane logowania — każde kosztuje sekundę, więc zgadywanie jest powolne.
var loginMu sync.Mutex

func hashPassword(pass string, salt []byte) string {
	key, err := pbkdf2.Key(sha256.New, pass, salt, 100_000, 32)
	if err != nil {
		return ""
	}
	return hex.EncodeToString(salt) + "$" + hex.EncodeToString(key)
}

func checkPassword(stored, pass string) bool {
	saltHex, _, ok := strings.Cut(stored, "$")
	if !ok {
		return false
	}
	salt, err := hex.DecodeString(saltHex)
	if err != nil {
		return false
	}
	return hmac.Equal([]byte(stored), []byte(hashPassword(pass, salt)))
}

func (b *Bot) panelPass() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	v, _ := b.store.GetKV(panelPassKey)
	return v
}

// sessionValue — "termin.podpis"; kluczem jest skrót hasła, więc zmiana hasła unieważnia wszystkie sesje.
func sessionValue(stored string, expires int64) string {
	e := strconv.FormatInt(expires, 10)
	mac := hmac.New(sha256.New, []byte(stored))
	mac.Write([]byte(e))
	return e + "." + hex.EncodeToString(mac.Sum(nil))
}

func (b *Bot) validSession(r *http.Request, stored string) bool {
	c, err := r.Cookie(sessionCookie)
	if err != nil {
		return false
	}
	e, _, ok := strings.Cut(c.Value, ".")
	if !ok {
		return false
	}
	expires, err := strconv.ParseInt(e, 10, 64)
	if err != nil || time.Now().Unix() > expires {
		return false
	}
	return hmac.Equal([]byte(c.Value), []byte(sessionValue(stored, expires)))
}

func startSession(w http.ResponseWriter, stored string) {
	expires := time.Now().Add(sessionTTL)
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: sessionValue(stored, expires.Unix()), Path: "/",
		Expires: expires, HttpOnly: true, SameSite: http.SameSiteStrictMode})
}

// localHealthCheck — instalator i skrypt aktualizacji sprawdzają z wnętrza kontenera, czy usługa wstała (GET /api/state).
func localHealthCheck(r *http.Request) bool {
	if r.Method != http.MethodGet || r.URL.Path != "/api/state" {
		return false
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return false
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// requirePassword przepuszcza stronę panelu i logowanie, a resztę /api/ tylko z ważną sesją (gdy hasło jest ustawione).
func (b *Bot) requirePassword(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") && r.URL.Path != "/api/login" && !localHealthCheck(r) {
			if stored := b.panelPass(); stored != "" && !b.validSession(r, stored) {
				fail(w, 401, "wymagane hasło panelu")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func (b *Bot) apiLogin(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Password string `json:"password"`
	}
	if !readBody(w, r, &body) {
		return
	}
	stored := b.panelPass()
	if stored == "" {
		writeJSON(w, 200, map[string]any{"ok": true})
		return
	}
	if !checkPassword(stored, body.Password) {
		loginMu.Lock()
		time.Sleep(time.Second)
		loginMu.Unlock()
		fail(w, 401, "błędne hasło")
		return
	}
	startSession(w, stored)
	writeJSON(w, 200, map[string]any{"ok": true})
}

func apiLogout(w http.ResponseWriter, _ *http.Request) {
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Path: "/", MaxAge: -1, HttpOnly: true, SameSite: http.SameSiteStrictMode})
	writeJSON(w, 200, map[string]any{"ok": true})
}

func (b *Bot) apiPasswordState(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, 200, map[string]any{"set": b.panelPass() != ""})
}

// apiSetPassword ustawia, zmienia albo (puste "new") usuwa hasło; przy istniejącym wymaga podania obecnego.
func (b *Bot) apiSetPassword(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Old string `json:"old"`
		New string `json:"new"`
	}
	if !readBody(w, r, &body) {
		return
	}
	if stored := b.panelPass(); stored != "" && !checkPassword(stored, body.Old) {
		fail(w, 403, "błędne obecne hasło")
		return
	}
	value := ""
	if body.New != "" {
		if utf8.RuneCountInString(body.New) < minPassLen {
			fail(w, 400, "hasło musi mieć co najmniej "+strconv.Itoa(minPassLen)+" znaków")
			return
		}
		salt := make([]byte, 16)
		if _, err := rand.Read(salt); err != nil {
			fail(w, 500, "nie udało się wylosować soli")
			return
		}
		if value = hashPassword(body.New, salt); value == "" {
			fail(w, 500, "nie udało się zapisać hasła")
			return
		}
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if err := b.store.SetKV(panelPassKey, value); err != nil {
		fail(w, 500, "nie udało się zapisać hasła")
		return
	}
	what := "ustawiono hasło panelu"
	if value == "" {
		what = "usunięto hasło panelu"
	} else {
		startSession(w, value)
	}
	b.audit("panel", 0, 0, "hasło panelu", what)
	writeJSON(w, 200, map[string]any{"ok": true, "set": value != ""})
}

// removePanelPassword — ratunek przy zapomnianym haśle (komenda administratora). Wywoływać z zablokowanym b.mu.
func (b *Bot) removePanelPassword() {
	if err := b.store.SetKV(panelPassKey, ""); err != nil {
		return
	}
	b.audit("telegram", b.cfg.AdminID, 0, "hasło panelu", "usunięto hasło panelu")
}
