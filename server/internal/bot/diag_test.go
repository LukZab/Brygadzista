package bot

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDiagLogRedaction(t *testing.T) {
	e := newEnv(t)
	e.b.cfg.TgToken = "123456789:AAFakeTokenValue_abc-DEF"
	dir := t.TempDir()
	e.b.LogPath = filepath.Join(dir, "log")
	e.b.DBPath = filepath.Join(dir, "x.db")
	os.WriteFile(e.b.DBPath, []byte("1234"), 0o640)
	log := "start\ngetUpdates: Post \"https://api.telegram.org/bot123456789:AAFakeTokenValue_abc-DEF/getUpdates\": timeout\nkoniec\n"
	os.WriteFile(e.b.LogPath, []byte(log), 0o640)
	code, m, _ := e.http("GET", "/api/diag", nil)
	if code != 200 {
		t.Fatal(code)
	}
	got, _ := m["log"].(string)
	if strings.Contains(got, "AAFakeToken") || !strings.Contains(got, "token ukryty") || !strings.Contains(got, "koniec") {
		t.Errorf("log: %q", got)
	}
	if m["db_size"].(float64) != 4 {
		t.Errorf("db_size: %v", m["db_size"])
	}
}

func TestTailFileTrimsPartialLine(t *testing.T) {
	p := filepath.Join(t.TempDir(), "l")
	os.WriteFile(p, []byte("aaaaaaaaaa\nbbb\nccc\n"), 0o640)
	s, err := tailFile(p, 10)
	if err != nil || s != "bbb\nccc\n" {
		t.Errorf("tail: %q %v", s, err)
	}
}

func TestReleaseAnnouncedOnce(t *testing.T) {
	e := newEnv(t)
	e.b.Version = "v2.0.0"
	e.b.AppUpdater = &fakeApp{}
	e.setup()
	n0 := len(e.api.log)
	e.b.checkReleaseAndNotify()
	e.b.checkReleaseAndNotify()
	var found int
	for _, m := range e.api.log[n0:] {
		if strings.Contains(m.text, "Dostępna nowa wersja") {
			found++
		}
	}
	if found != 1 {
		t.Errorf("ogłoszenie nowej wersji: %d razy", found)
	}
}
