package bot

import (
	"fmt"
	"time"
)

// RefreshAll odświeża z Telegramu tytuły grup, imiona i nazwiska osób oraz zdjęcia profilowe. Bezpieczne do wywołania z gorutyny.
func (b *Bot) RefreshAll() {
	b.mu.Lock()
	if b.refreshing {
		b.mu.Unlock()
		return
	}
	b.refreshing = true
	groups := map[int64]bool{}
	for g := range b.cfg.Groups {
		groups[g] = true
	}
	members := map[int64][]int64{}
	people := map[int64]bool{}
	for g, st := range b.inst {
		groups[g] = true
		members[g] = append([]int64(nil), st.Members...)
		for _, m := range st.Members {
			people[m] = true
		}
	}
	if b.cfg.AdminID != 0 {
		people[b.cfg.AdminID] = true
	}
	botID := b.botID
	b.mu.Unlock()
	defer func() { b.mu.Lock(); b.refreshing = false; b.mu.Unlock() }()

	titles := map[int64]string{}
	for g := range groups {
		if ch, err := b.api.GetChat(g); err == nil && ch.Title != "" {
			titles[g] = ch.Title
		}
	}
	if botID != 0 {
		for g := range members {
			if ok, err := b.api.CanDeleteMessages(g, botID); err == nil {
				b.canDel.Store(g, ok)
			}
		}
	}
	names := map[int64]string{}
	for g, ms := range members {
		for _, m := range ms {
			if u, err := b.api.GetChatMember(g, m); err == nil && u.FullName() != "" {
				names[m] = u.FullName()
			}
		}
	}
	b.mu.Lock()
	for g, t := range titles {
		if _, ok := b.cfg.Groups[g]; ok {
			b.cfg.Groups[g] = t
		}
		if st := b.inst[g]; st != nil && st.Name != t {
			st.Name = t
			b.save(st)
		}
	}
	for u, n := range names {
		b.cfg.Users[u] = n
	}
	b.saveCfg()
	b.mu.Unlock()

	if b.Photos == nil || b.Avatars == nil {
		return
	}
	var ids []int64
	if botID != 0 {
		ids = append(ids, botID)
	}
	for p := range people {
		ids = append(ids, p)
	}
	for g := range groups {
		ids = append(ids, g)
	}
	for _, id := range ids {
		if err := b.Avatars.Fetch(b.Photos, id); err != nil {
			fmt.Println("zdjęcie", id, ":", err)
		}
		time.Sleep(300 * time.Millisecond)
	}
}
