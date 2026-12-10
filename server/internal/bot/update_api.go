package bot

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"time"

	"brygadzista/internal/selfupdate"
	"brygadzista/internal/sysupdate"
)

// AppUpdater — aktualizacja samego programu (wydania z GitHuba).
type AppUpdater interface {
	Latest(ctx context.Context) (selfupdate.Release, error)
	Download(ctx context.Context, r selfupdate.Release) error
	Install(ctx context.Context) (string, error)
}

// updState — wyniki sprawdzania i stan jedynego dozwolonego naraz zadania aktualizacji z panelu.
type updState struct {
	mu        sync.Mutex
	running   bool
	kind      string
	log       []string
	ok        *bool
	latest    *selfupdate.Release
	latestErr string
	appAt     time.Time
	packages  []string
	apkErr    string
	apkAt     time.Time
}

func (u *updState) logf(s string) {
	u.mu.Lock()
	u.log = append(u.log, s)
	u.mu.Unlock()
}

// beginBusy rezerwuje jedyne dozwolone naraz zadanie aktualizacji (panel i bot dzielą blokadę).
func (b *Bot) beginBusy(kind string) bool {
	u := b.upd
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.running {
		return false
	}
	u.running, u.kind, u.log, u.ok = true, kind, nil, nil
	return true
}

func (b *Bot) endBusy() {
	b.upd.mu.Lock()
	b.upd.running = false
	b.upd.mu.Unlock()
}

// updateSummary — ostatnio sprawdzone: pakiety Alpine, nowsze wydanie programu (nil = brak) i błędy.
func (b *Bot) updateSummary() (pkgs []string, app *selfupdate.Release, appErr, apkErr string) {
	u := b.upd
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.latest != nil && selfupdate.Newer(b.Version, u.latest.Tag) {
		r := *u.latest
		app = &r
	}
	return append([]string(nil), u.packages...), app, u.latestErr, u.apkErr
}

// start uruchamia zadanie w tle; false, gdy inne już trwa.
func (b *Bot) startJob(kind string, fn func(logf func(string)) error) bool {
	u := b.upd
	if !b.beginBusy(kind) {
		return false
	}
	go func() {
		err := fn(u.logf)
		u.mu.Lock()
		ok := err == nil
		if err != nil {
			u.log = append(u.log, "Błąd: "+err.Error())
		}
		u.ok, u.running = &ok, false
		u.mu.Unlock()
	}()
	return true
}

func (b *Bot) checkAll(logf func(string)) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	u := b.upd
	if b.AppUpdater != nil {
		logf("Sprawdzam wydania Brygadzisty na GitHubie…")
		rel, err := b.AppUpdater.Latest(ctx)
		u.mu.Lock()
		u.appAt = time.Now()
		if err != nil {
			u.latest, u.latestErr = nil, err.Error()
		} else {
			u.latest, u.latestErr = &rel, ""
		}
		u.mu.Unlock()
		if err != nil {
			logf("GitHub: " + err.Error())
		}
	}
	if b.Updater != nil {
		logf("Sprawdzam pakiety Alpine (apk update)…")
		out, err := b.Updater.Check(ctx)
		u.mu.Lock()
		u.apkAt = time.Now()
		u.packages, u.apkErr = nil, ""
		if err != nil {
			u.apkErr = sysupdate.Tail(out+"\n"+err.Error(), 600)
		} else {
			for _, l := range strings.Split(out, "\n") {
				if l = strings.TrimSpace(l); l != "" {
					u.packages = append(u.packages, l)
				}
			}
		}
		u.mu.Unlock()
		if err != nil {
			logf("apk: " + err.Error())
		}
	}
	logf("Sprawdzanie zakończone.")
}

func (b *Bot) apiUpdateState(w http.ResponseWriter, r *http.Request) {
	u := b.upd
	u.mu.Lock()
	defer u.mu.Unlock()
	app := map[string]any{"available": false, "supported": b.AppUpdater != nil}
	if u.latest != nil {
		app["latest"] = u.latest
		app["available"] = selfupdate.Newer(b.Version, u.latest.Tag)
	}
	if u.latestErr != "" {
		app["error"] = u.latestErr
	}
	if !u.appAt.IsZero() {
		app["checked_at"] = u.appAt.Format("2006-01-02 15:04:05")
	}
	apk := map[string]any{"supported": b.Updater != nil, "packages": u.packages}
	if u.apkErr != "" {
		apk["error"] = u.apkErr
	}
	if !u.apkAt.IsZero() {
		apk["checked_at"] = u.apkAt.Format("2006-01-02 15:04:05")
	}
	job := map[string]any{"running": u.running, "kind": u.kind, "log": strings.Join(u.log, "\n")}
	if u.ok != nil {
		job["ok"] = *u.ok
	}
	writeJSON(w, 200, map[string]any{"version": b.Version, "app": app, "alpine": apk, "job": job})
}

func (b *Bot) apiUpdateCheck(w http.ResponseWriter, r *http.Request) {
	if !b.startJob("check", func(logf func(string)) error { b.checkAll(logf); return nil }) {
		fail(w, 409, "trwa inne zadanie aktualizacji")
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true})
}

func (b *Bot) apiUpdateApply(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Target string `json:"target"`
	}
	if !readBody(w, r, &body) {
		return
	}
	var fn func(logf func(string)) error
	switch body.Target {
	case "app":
		if b.AppUpdater == nil {
			fail(w, 501, "aktualizacja programu jest niedostępna w tej instalacji")
			return
		}
		fn = b.updateApp
	case "alpine":
		if b.Updater == nil {
			fail(w, 501, "aktualizacja systemu jest niedostępna w tej instalacji")
			return
		}
		fn = b.updateAlpine
	default:
		fail(w, 400, "nieznany cel aktualizacji")
		return
	}
	if !b.startJob(body.Target, fn) {
		fail(w, 409, "trwa inne zadanie aktualizacji")
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true})
}

// installApp pobiera i instaluje najnowsze wydanie (bez restartu). installed=false, gdy wersja jest już aktualna.
func (b *Bot) installApp(logf func(string)) (tag string, installed bool, err error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	logf("Pobieram informacje o najnowszym wydaniu…")
	rel, err := b.AppUpdater.Latest(ctx)
	if err != nil {
		return "", false, err
	}
	if !selfupdate.Newer(b.Version, rel.Tag) {
		logf("Zainstalowana wersja (" + b.Version + ") jest aktualna.")
		return rel.Tag, false, nil
	}
	logf("Pobieram " + rel.Tag + "…")
	if err := b.AppUpdater.Download(ctx, rel); err != nil {
		return "", false, err
	}
	logf("Instaluję…")
	out, err := b.AppUpdater.Install(ctx)
	if out != "" {
		logf(out)
	}
	if err != nil {
		return "", false, err
	}
	return rel.Tag, true, nil
}

func (b *Bot) updateApp(logf func(string)) error {
	tag, installed, err := b.installApp(logf)
	if err != nil || !installed {
		return err
	}
	logf("Zainstalowano " + tag + ". Usługa uruchamia się ponownie…")
	if b.Restart != nil {
		go b.Restart()
	}
	return nil
}

func (b *Bot) updateAlpine(logf func(string)) error {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()
	logf("Instaluję aktualizacje pakietów Alpine (apk upgrade)…")
	out, err := b.Updater.Upgrade(ctx)
	if out != "" {
		logf(out)
	}
	if err != nil {
		return err
	}
	b.upd.mu.Lock()
	b.upd.packages = nil
	b.upd.apkAt = time.Now()
	b.upd.mu.Unlock()
	logf("Gotowe. Jeśli zaktualizowano jądro lub biblioteki systemowe, rozważ restart usługi.")
	return nil
}

func (b *Bot) apiRestart(w http.ResponseWriter, r *http.Request) {
	if b.Restart == nil {
		fail(w, 501, "restart niedostępny")
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true})
	go b.Restart()
}
