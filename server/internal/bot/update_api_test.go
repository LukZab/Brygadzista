package bot

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"brygadzista/internal/selfupdate"
	"brygadzista/internal/tg"
)

type fakeApk struct{ upgraded atomic.Bool }

func (f *fakeApk) Check(context.Context) (string, error) {
	return "busybox-1.37-r2 x86_64 {busybox}\n", nil
}
func (f *fakeApk) Upgrade(context.Context) (string, error) {
	f.upgraded.Store(true)
	return "OK: upgraded", nil
}

type fakeApp struct{ downloaded, installed atomic.Bool }

func (f *fakeApp) Latest(context.Context) (selfupdate.Release, error) {
	return selfupdate.Release{Tag: "v9.0.0", Notes: "nowości"}, nil
}
func (f *fakeApp) Download(context.Context, selfupdate.Release) error {
	f.downloaded.Store(true)
	return nil
}
func (f *fakeApp) Install(context.Context) (string, error) {
	f.installed.Store(true)
	return "zainstalowano", nil
}

func waitJob(t *testing.T, e *env) map[string]any {
	t.Helper()
	for i := 0; i < 200; i++ {
		_, m, _ := e.http("GET", "/api/system/update", nil)
		if job := m["job"].(map[string]any); job["running"] == false && job["ok"] != nil {
			return m
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("zadanie się nie zakończyło")
	return nil
}

func TestAPISystemUpdate(t *testing.T) {
	e := newEnv(t)
	e.b.Version = "v2.0.0"
	apk, app := &fakeApk{}, &fakeApp{}
	e.b.Updater, e.b.AppUpdater = apk, app
	var restarted atomic.Bool
	e.b.Restart = func() { restarted.Store(true) }

	if code, _, _ := e.http("POST", "/api/system/update/check", nil); code != 200 {
		t.Fatalf("check: %d", code)
	}
	m := waitJob(t, e)
	a := m["app"].(map[string]any)
	if a["available"] != true || a["latest"].(map[string]any)["tag"] != "v9.0.0" {
		t.Errorf("app: %v", a)
	}
	if p := m["alpine"].(map[string]any)["packages"].([]any); len(p) != 1 {
		t.Errorf("pakiety: %v", p)
	}

	if code, _, _ := e.http("POST", "/api/system/update/apply", map[string]any{"target": "bogus"}); code != 400 {
		t.Errorf("zły cel: %d", code)
	}
	e.http("POST", "/api/system/update/apply", map[string]any{"target": "alpine"})
	m = waitJob(t, e)
	if !apk.upgraded.Load() || m["job"].(map[string]any)["ok"] != true {
		t.Errorf("alpine: %v", m["job"])
	}

	e.http("POST", "/api/system/update/apply", map[string]any{"target": "app"})
	m = waitJob(t, e)
	if !app.downloaded.Load() || !app.installed.Load() || !strings.Contains(m["job"].(map[string]any)["log"].(string), "v9.0.0") {
		t.Errorf("app: %v", m["job"])
	}
	for i := 0; i < 100 && !restarted.Load(); i++ {
		time.Sleep(10 * time.Millisecond)
	}
	if !restarted.Load() {
		t.Error("brak restartu po aktualizacji programu")
	}

	// aktualna wersja nie instaluje się ponownie
	app.installed.Store(false)
	e.b.Version = "v9.0.0"
	e.http("POST", "/api/system/update/apply", map[string]any{"target": "app"})
	waitJob(t, e)
	if app.installed.Load() {
		t.Error("nie powinno instalować tej samej wersji")
	}
}

func TestBotUpdateBoth(t *testing.T) {
	e := newEnv(t)
	e.b.Version = "v2.0.0"
	apk, app := &fakeApk{}, &fakeApp{}
	e.b.Updater, e.b.AppUpdater = apk, app
	var restarted atomic.Bool
	e.b.Restart = func() { restarted.Store(true) }
	e.setup()

	e.priv(admin, "/aktualizuj")
	for i := 0; i < 200 && !strings.Contains(e.api.lastText(), "Zainstalować wszystko"); i++ {
		time.Sleep(10 * time.Millisecond)
	}
	txt := e.api.lastText()
	if !strings.Contains(txt, "dostępna nowsza v9.0.0") || !strings.Contains(txt, "aktualizacje systemu (1)") {
		t.Fatalf("podsumowanie: %q", txt)
	}
	e.uid++
	m := e.api.last()
	e.b.ProcessUpdate(tgCallback(e, e.uid, "u:go", m.id))
	for i := 0; i < 300 && !restarted.Load(); i++ {
		time.Sleep(10 * time.Millisecond)
	}
	if !apk.upgraded.Load() || !app.installed.Load() || !restarted.Load() {
		t.Fatalf("apk=%v app=%v restart=%v", apk.upgraded.Load(), app.installed.Load(), restarted.Load())
	}
	if !strings.Contains(e.api.lastText(), "zaktualizowany do v9.0.0") {
		t.Errorf("wynik: %q", e.api.lastText())
	}
}

func tgCallback(e *env, uid int64, data string, mid int64) tg.Update {
	return tg.Update{UpdateID: uid, CallbackQuery: &tg.CallbackQuery{ID: "cb", From: e.user(admin), Data: data, Message: &tg.Message{MessageID: mid, Chat: tg.Chat{ID: admin, Type: "private"}}}}
}
