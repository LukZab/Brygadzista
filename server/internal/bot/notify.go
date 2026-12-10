package bot

import (
	"time"
)

// notifyAdmin wysyła wiadomość do administratora (czat prywatny), nie częściej niż raz na cooldown dla danego klucza.
// Nie wolno wywoływać z trzymanym b.mu (bierze go na chwilę); w sekcjach z blokadą użyj `go b.notifyAdmin(...)`.
func (b *Bot) notifyAdmin(key, text string, cooldown time.Duration) {
	b.mu.Lock()
	admin := b.cfg.AdminID
	b.mu.Unlock()
	if admin == 0 {
		return
	}
	kvKey := "notify_" + key
	if v, ok := b.store.GetKV(kvKey); ok {
		if t, err := time.Parse(time.RFC3339, v); err == nil && b.Now().Sub(t) < cooldown {
			return
		}
	}
	_ = b.store.SetKV(kvKey, b.Now().Format(time.RFC3339))
	b.send(admin, text, nil)
}
