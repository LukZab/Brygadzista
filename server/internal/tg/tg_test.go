package tg

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// newTestClient — klient wskazujący na lokalny serwer udający API Telegrama; handler dostaje metodę i treść żądania.
func newTestClient(t *testing.T, h func(method string, body map[string]any) (int, string)) *Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(raw, &body)
		if !strings.HasPrefix(r.URL.Path, "/botTOKEN123/") {
			t.Errorf("zła ścieżka: %s", r.URL.Path)
		}
		code, out := h(strings.TrimPrefix(r.URL.Path, "/botTOKEN123/"), body)
		w.WriteHeader(code)
		_, _ = io.WriteString(w, out)
	}))
	t.Cleanup(srv.Close)
	c := NewClient("TOKEN123")
	c.base = srv.URL
	return c
}

func TestSendWithInlineKeyboard(t *testing.T) {
	var got map[string]any
	c := newTestClient(t, func(m string, b map[string]any) (int, string) {
		if m != "sendMessage" {
			t.Errorf("metoda: %s", m)
		}
		got = b
		return 200, `{"ok":true,"result":{"message_id":77}}`
	})
	id, err := c.Send(-5, "Cześć", Inline{{{Text: "Tak", Data: "y"}, {Text: "Nie", Data: "n"}}})
	if err != nil || id != 77 {
		t.Fatalf("Send: %d %v", id, err)
	}
	rows := got["reply_markup"].(map[string]any)["inline_keyboard"].([]any)
	if len(rows) != 1 || len(rows[0].([]any)) != 2 || got["chat_id"].(float64) != -5 {
		t.Errorf("treść żądania: %v", got)
	}
}

func TestSendWithoutMarkupOmitsKeyboard(t *testing.T) {
	c := newTestClient(t, func(m string, b map[string]any) (int, string) {
		if _, ok := b["reply_markup"]; ok {
			t.Errorf("reply_markup nie powinno być wysłane: %v", b)
		}
		return 200, `{"ok":true,"result":{"message_id":1}}`
	})
	if _, err := c.Send(1, "x", nil); err != nil {
		t.Fatal(err)
	}
}

func TestAPIErrorDescription(t *testing.T) {
	c := newTestClient(t, func(string, map[string]any) (int, string) {
		return 400, `{"ok":false,"description":"Bad Request: chat not found"}`
	})
	_, err := c.Send(1, "x", nil)
	if err == nil || !strings.Contains(err.Error(), "chat not found") {
		t.Fatalf("błąd: %v", err)
	}
}

func TestBrokenJSON(t *testing.T) {
	c := newTestClient(t, func(string, map[string]any) (int, string) { return 502, "<html>bad gateway</html>" })
	if _, err := c.Send(1, "x", nil); err == nil {
		t.Fatal("oczekiwano błędu dla odpowiedzi niebędącej JSON")
	}
}

func TestErrorHidesToken(t *testing.T) {
	c := NewClient("TOKEN123")
	c.base = "http://127.0.0.1:1" // nic tu nie nasłuchuje
	c.http.Timeout = 2 * time.Second
	_, err := c.Send(1, "x", nil)
	if err == nil {
		t.Fatal("oczekiwano błędu połączenia")
	}
	if strings.Contains(err.Error(), "TOKEN123") {
		t.Errorf("token w komunikacie błędu: %v", err)
	}
}

func TestGetUpdatesOffsets(t *testing.T) {
	var last map[string]any
	c := newTestClient(t, func(m string, b map[string]any) (int, string) {
		last = b
		return 200, `{"ok":true,"result":[{"update_id":9,"callback_query":{"id":"c1","data":"e:s"}}]}`
	})
	ups, err := c.GetUpdates(-1, 0)
	if err != nil || len(ups) != 1 || ups[0].UpdateID != 9 || ups[0].CallbackQuery.Data != "e:s" {
		t.Fatalf("GetUpdates: %v %+v", err, ups)
	}
	if last["offset"].(float64) != -1 || last["limit"].(float64) != 1 {
		t.Errorf("offset -1 → limit 1, jest %v", last)
	}
	if _, err = c.GetUpdates(100, 0); err != nil {
		t.Fatal(err)
	}
	if last["offset"].(float64) != 100 || last["limit"].(float64) != 20 {
		t.Errorf("zwykłe pobranie: %v", last)
	}
}

func TestDownloadLimitsAndStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/getFile"):
			_, _ = io.WriteString(w, `{"ok":true,"result":{"file_path":"p/a.jpg"}}`)
		case strings.HasSuffix(r.URL.Path, "/p/a.jpg"):
			_, _ = w.Write([]byte("JPEG"))
		}
	}))
	defer srv.Close()
	c := NewClient("TOKEN123")
	c.base = srv.URL
	b, err := c.Download("f1")
	if err != nil || string(b) != "JPEG" {
		t.Fatalf("Download: %q %v", b, err)
	}
}
