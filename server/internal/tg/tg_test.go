package tg

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func testClient(t *testing.T, h http.HandlerFunc) (*Client, *httptest.Server) {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	c := NewClient("123:SEKRET")
	c.base = srv.URL
	return c, srv
}

func TestSendAndAPIError(t *testing.T) {
	var path, body string
	c, _ := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		raw, _ := io.ReadAll(r.Body)
		body = string(raw)
		if strings.HasSuffix(path, "/sendMessage") {
			_, _ = io.WriteString(w, `{"ok":true,"result":{"message_id":7}}`)
			return
		}
		_, _ = io.WriteString(w, `{"ok":false,"description":"Too Many Requests"}`)
	})
	id, err := c.Send(-5, "cześć", Inline{{{Text: "Tak", Data: "y"}}})
	if err != nil || id != 7 || path != "/bot123:SEKRET/sendMessage" || !strings.Contains(body, `"callback_data":"y"`) {
		t.Fatalf("send: id=%d err=%v path=%s body=%s", id, err, path, body)
	}
	if err := c.AnswerCallback("x", ""); err == nil || !strings.Contains(err.Error(), "Too Many Requests") {
		t.Fatalf("błąd API: %v", err)
	}
}

// Token nie może trafić do komunikatu błędu (a więc i do logu).
func TestErrorsHideToken(t *testing.T) {
	c, srv := testClient(t, func(http.ResponseWriter, *http.Request) {})
	srv.Close()
	_, err := c.Send(1, "x", nil)
	if err == nil || strings.Contains(err.Error(), "SEKRET") {
		t.Fatalf("błąd: %v", err)
	}
}
