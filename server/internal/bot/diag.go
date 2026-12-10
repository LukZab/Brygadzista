package bot

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"brygadzista/internal/selfupdate"
)

var tokenInLog = regexp.MustCompile(`bot\d+:[A-Za-z0-9_-]+`)

// redact ukrywa token bota w tekście (błędy net/http zawierają pełny adres z tokenem).
func (b *Bot) redact(s string) string {
	s = tokenInLog.ReplaceAllString(s, "bot<token ukryty>")
	b.mu.Lock()
	tok := b.cfg.TgToken
	b.mu.Unlock()
	if tok != "" {
		s = strings.ReplaceAll(s, tok, "<token ukryty>")
	}
	return s
}

func tailFile(path string, maxBytes int64) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return "", err
	}
	off := int64(0)
	if fi.Size() > maxBytes {
		off = fi.Size() - maxBytes
	}
	buf := make([]byte, fi.Size()-off)
	if _, err := f.ReadAt(buf, off); err != nil && len(buf) > 0 {
		return "", err
	}
	s := string(buf)
	if off > 0 { // pierwsza (ucięta) linia
		if i := strings.Index(s, "\n"); i >= 0 {
			s = s[i+1:]
		}
	}
	return s, nil
}

func fileSize(path string) int64 {
	if fi, err := os.Stat(path); err == nil {
		return fi.Size()
	}
	return 0
}

func (b *Bot) apiDiag(w http.ResponseWriter, r *http.Request) {
	out := map[string]any{}
	if b.LogPath != "" {
		if s, err := tailFile(b.LogPath, 24<<10); err == nil {
			lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
			if len(lines) > 200 {
				lines = lines[len(lines)-200:]
			}
			out["log"] = b.redact(strings.Join(lines, "\n"))
		} else {
			out["log_error"] = err.Error()
		}
	}
	if b.DBPath != "" {
		out["db_size"] = fileSize(b.DBPath) + fileSize(b.DBPath+"-wal")
		if b.SchemaVersion != nil {
			out["schema"] = b.SchemaVersion()
		}
		if free, total, err := diskFree(filepath.Dir(b.DBPath)); err == nil {
			out["disk_free"], out["disk_total"] = free, total
		}
	}
	if v, err := os.ReadFile("/etc/alpine-release"); err == nil {
		out["alpine"] = strings.TrimSpace(string(v))
	}
	writeJSON(w, 200, out)
}

// watchdog — wywoływany co 15 s z tickera (bez blokady b.mu): niskie miejsce na dysku, powrót łączności z Telegramem,
// dobowe sprawdzenie nowego wydania.
func (b *Bot) watchdog() {
	b.mu.Lock()
	now := b.Now()
	lastOK := b.lastOK
	started := b.started
	b.mu.Unlock()

	// utrata i odzyskanie łączności z Telegramem (powiadomienie możliwe dopiero po powrocie)
	real := time.Now()
	ref := lastOK
	if ref.IsZero() {
		ref = started
	}
	down := real.Sub(ref)
	if down > 10*time.Minute {
		b.mu.Lock()
		if b.tgDownSince.IsZero() {
			b.tgDownSince = ref
		}
		b.mu.Unlock()
	} else {
		b.mu.Lock()
		since := b.tgDownSince
		b.tgDownSince = time.Time{}
		b.mu.Unlock()
		if !since.IsZero() && !lastOK.IsZero() {
			b.notifyAdmin("tg_recovered", fmt.Sprintf("ℹ️ Bot nie miał łączności z Telegramem przez około %d min (od %s). Połączenie jest już przywrócone.",
				int(lastOK.Sub(since).Minutes()), since.Format("15:04")), time.Hour)
		}
	}

	// miejsce na dysku (raz na ~minutę wystarczy, cooldown 24 h na powiadomienie)
	if b.DBPath != "" && now.Second() < 15 {
		if free, total, err := diskFree(filepath.Dir(b.DBPath)); err == nil && total > 0 && (free < 200<<20 || free*10 < total) {
			b.notifyAdmin("disk_low", fmt.Sprintf("⚠️ Mało miejsca na dysku kontenera: wolne %d MB z %d MB. Zwiększ dysk w Proxmoxie lub usuń stare kopie.", free>>20, total>>20), 24*time.Hour)
		}
	}

	// nowe wydanie: raz na dobę po 10:00
	if b.AppUpdater != nil && now.Hour() >= 10 {
		if v, _ := b.store.GetKV("release_check"); v != b.today() {
			_ = b.store.SetKV("release_check", b.today())
			go b.checkReleaseAndNotify()
		}
	}
}

func (b *Bot) checkReleaseAndNotify() {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	rel, err := b.AppUpdater.Latest(ctx)
	if err != nil || !selfupdate.Newer(b.Version, rel.Tag) {
		return
	}
	if v, _ := b.store.GetKV("announced_tag"); v == rel.Tag {
		return
	}
	_ = b.store.SetKV("announced_tag", rel.Tag)
	b.notifyAdmin("release", fmt.Sprintf("🆕 Dostępna nowa wersja Brygadzisty: %s (zainstalowana %s).\nZainstaluj komendą /aktualizuj lub w panelu (System → Aktualizacje).", rel.Tag, b.Version), time.Hour)
}
