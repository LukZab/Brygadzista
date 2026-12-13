package bot

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"brygadzista/internal/core"
	"brygadzista/internal/tg"
)

const kvOffset = "tg_offset"

// parseCommand: 0 = nie komenda, 1 = komenda dla tego bota, 2 = komenda dla innego bota.
func (b *Bot) parseCommand(text string) (kind int, cmd, arg string) {
	if !strings.HasPrefix(text, "/") {
		return 0, "", ""
	}
	first := text
	if i := strings.IndexAny(text, " \n"); i > 0 {
		first, arg = text[:i], strings.TrimSpace(text[i+1:])
	}
	if at := strings.Index(first, "@"); at > 0 {
		target := first[at+1:]
		first = first[:at]
		if b.botUsername != "" && !strings.EqualFold(target, b.botUsername) {
			return 2, "", ""
		}
	}
	return 1, strings.ToLower(first), arg
}

func (b *Bot) rememberGroup(id int64, title string) {
	if title != "" && b.cfg.Groups[id] != title {
		b.cfg.Groups[id] = title
		b.saveCfg()
	} else if _, ok := b.cfg.Groups[id]; !ok {
		b.cfg.Groups[id] = title
		b.saveCfg()
	}
}

func (b *Bot) forgetGroup(id int64) {
	delete(b.cfg.Groups, id)
	b.saveCfg()
}

func (b *Bot) adoptGroup(id int64, title string) *core.Instance {
	b.fetchAvatarAsync(id)
	if st := b.inst[id]; st != nil {
		if title != "" {
			st.Name = title
		}
		return st
	}
	if len(b.inst) >= MaxInstances {
		return nil
	}
	st := core.NewInstance(id)
	st.Reg = b.store.Registry()
	st.Name = title
	st.CycleStartDate = b.today()
	b.inst[id] = st
	b.save(st)
	b.goBg(b.SyncCommands) // menu administratora w nowej grupie
	return st
}

func (b *Bot) seedAdmins(st *core.Instance) {
	users, err := b.api.GetChatAdministrators(st.GroupID)
	if err != nil {
		return
	}
	for _, u := range users {
		if u.IsBot {
			continue
		}
		b.upsertUser(u.ID, u.FullName())
		b.noteMember(st, u.ID)
	}
}

func (b *Bot) greetNewGroup(st *core.Instance) {
	b.seedAdmins(st)
	b.send(st.GroupID, "Cześć! Jestem Brygadzista 👷. Zapisuję w dzienniku, gdzie pracujecie, i liczę dni robocze na budowach.\n\n"+
		"Zapamiętuję osoby, które się tu odzywają. Widzę już: "+b.membersText(st)+".\n"+
		"Gdy będą tu wszyscy, administrator wybiera jedną lub dwie osoby komendą /wybierz_osoby (albo w panelu "+b.PanelURL+").\n"+
		"Wszystkie komendy: /pomoc", nil)
}

func (b *Bot) handleMigration(oldID, newID int64) {
	st := b.inst[oldID]
	if st == nil || oldID == newID {
		return
	}
	delete(b.inst, oldID)
	_ = b.store.DeleteInstance(oldID)
	st.GroupID = newID
	b.inst[newID] = st
	delete(b.cfg.Groups, oldID)
	b.saveCfg()
	b.save(st)
}

func (b *Bot) sendIDInfo(chat int64, title string, st *core.Instance, from int64, fname string) {
	t := "🆔 " + map[bool]string{true: title, false: "Ten czat"}[title != ""] + fmt.Sprintf("\nID czatu: %d\n\nOsoby, które widzę:", chat)
	any := false
	if st != nil {
		for _, m := range st.Members {
			t += fmt.Sprintf("\n• %s — %d", b.name(m), m)
			if m == st.U1ID || m == st.U2ID {
				t += " (rozliczany)"
			}
			if m == b.cfg.AdminID {
				t += " (admin)"
			}
			any = true
		}
	}
	known := false
	if st != nil {
		for _, m := range st.Members {
			known = known || m == from
		}
	}
	if !any || (st != nil && !known) {
		if fname == "" {
			fname = "Ty"
		}
		t += fmt.Sprintf("\n• %s — %d (to Ty)", fname, from)
	}
	b.send(chat, t+"\n\nPoznaję osoby, gdy się odezwą (komenda lub przycisk) albo dołączą do grupy.", nil)
}

func (b *Bot) processMessage(msg *tg.Message) {
	chat := msg.Chat
	var fromID int64
	fromBot := false
	fname := ""
	if msg.From != nil {
		fromID, fromBot, fname = msg.From.ID, msg.From.IsBot, msg.From.FullName()
	}
	if msg.MigrateToChatID != 0 {
		b.handleMigration(chat.ID, msg.MigrateToChatID)
		return
	}
	st := b.inst[chat.ID]
	if chat.Type != "private" {
		b.rememberGroup(chat.ID, chat.Title)
		if st != nil {
			if chat.Title != "" && st.Name != chat.Title {
				st.Name = chat.Title
				b.save(st)
			}
			if !fromBot {
				b.upsertUser(fromID, fname)
				b.noteMember(st, fromID)
			}
			for _, nm := range msg.NewChatMembers {
				if !nm.IsBot {
					b.upsertUser(nm.ID, nm.FullName())
					b.noteMember(st, nm.ID)
				}
			}
		}
	}
	if msg.Location != nil && !fromBot && st != nil && chat.Type != "private" && b.authorized(st, fromID) {
		if b.handleLocation(st, fromID, msg.Location.Latitude, msg.Location.Longitude) {
			b.deleteMsg(chat.ID, msg.MessageID)
		}
		return
	}
	text := strings.TrimSpace(msg.Text)
	if text == "" || fromBot {
		return
	}
	if msg.Date > 0 && b.Now().Unix()-msg.Date > 900 {
		return // starsze niż 15 minut
	}
	kind, cmd, arg := b.parseCommand(text)
	if kind == 2 {
		return
	}
	if chat.Type == "private" {
		if kind == 1 {
			b.deleteMsg(chat.ID, msg.MessageID) // wpisana komenda znika od razu
			b.handlePrivate(fromID, fname, cmd, arg)
		} else {
			if b.handlePrivateText(fromID, text) {
				b.deleteMsg(chat.ID, msg.MessageID)
			}
		}
		return
	}
	if kind == 1 && cmd == "/id" {
		b.deleteMsg(chat.ID, msg.MessageID)
		b.sendIDInfo(chat.ID, chat.Title, st, fromID, fname)
		return
	}
	if st == nil { // grupa jeszcze nieznana
		if kind == 1 && cmd == "/start" {
			switch {
			case b.cfg.AdminID == 0:
				b.send(chat.ID, "Najpierw trzeba mnie sparować: administrator niech napisze do mnie prywatnie /start KOD (kod jest w WebUI lub w logu usługi).", nil)
			case fromID == b.cfg.AdminID:
				ni := b.adoptGroup(chat.ID, chat.Title)
				if ni == nil {
					b.send(chat.ID, "Obsługuję już maksymalną liczbę grup ("+strconv.Itoa(MaxInstances)+").", nil)
				} else {
					b.upsertUser(fromID, fname)
					b.noteMember(ni, fromID)
					b.greetNewGroup(ni)
				}
			default:
				b.send(chat.ID, "Tę grupę może dodać tylko administrator bota.", nil)
			}
		}
		return
	}
	if !b.authorized(st, fromID) {
		// osoby spoza pary i admina: bot milczy, poza planowaniem dnia (komendy /zaplanuj_dzien, /plan_dni, /anuluj
		// i kolejne kroki wpisywane tekstem)
		a := b.aw[awKey{st.GroupID, fromID}]
		inPlan := a != nil && a.active && (a.step == awEventDate || a.step == awEventTitle || a.step == awNoteText || a.step == awNoteEdit)
		item := menuItemForLabel(text)
		memberItem := text == kbBack || (item != nil && planOnly(0, "", item.Data, true))
		if !planOnly(kind, cmd, "", false) && !(kind == 0 && inPlan) && !(kind == 0 && (text == kbPlan || text == kbNotes || memberItem)) {
			return
		}
		b.upsertUser(fromID, fname)
		b.noteMember(st, fromID)
	}
	if kind == 1 || groupForLabel(text) != "" || text == kbBack || menuItemForLabel(text) != nil {
		b.sweepTemp(chat.ID, 0) // podpowiedzi i odmowy z poprzedniej interakcji znikają
	}
	if kind == 1 {
		b.deleteMsg(chat.ID, msg.MessageID) // wpisana komenda znika od razu
		b.handleGroupCommand(st, fromID, cmd, arg)
	} else if g := groupForLabel(text); g != "" {
		b.deleteMsg(chat.ID, msg.MessageID) // naciśnięcie przycisku klawiatury nie zaśmieca czatu
		b.sendGroupMenu(st, g)
	} else if text == kbBack {
		b.deleteMsg(chat.ID, msg.MessageID)
		b.sendMainKb(st)
	} else if item := menuItemForLabel(text); item != nil {
		b.deleteMsg(chat.ID, msg.MessageID)
		b.menuAction(st, fromID, item.Data)
	} else {
		b.handleFreeText(st, fromID, text, msg.MessageID)
	}
}

func (b *Bot) processMyChatMember(m *tg.ChatMemberUpdated) {
	if m.Chat.Type == "private" || m.Chat.Type == "channel" {
		return
	}
	status := m.NewChatMember.Status
	if status == "left" || status == "kicked" {
		b.forgetGroup(m.Chat.ID)
		return
	}
	if status != "member" && status != "administrator" {
		return
	}
	b.rememberGroup(m.Chat.ID, m.Chat.Title)
	if b.cfg.AdminID == 0 {
		b.send(m.Chat.ID, "Cześć! Jestem Brygadzista 👷. Zanim zacznę, administrator musi mnie sparować: prywatnie /start KOD (kod w WebUI lub w logu usługi). Potem niech napisze tu /start.", nil)
		return
	}
	if m.From.ID != b.cfg.AdminID {
		return
	}
	ni := b.adoptGroup(m.Chat.ID, m.Chat.Title)
	if ni == nil {
		b.send(m.Chat.ID, "Obsługuję już maksymalną liczbę grup ("+strconv.Itoa(MaxInstances)+").", nil)
		return
	}
	b.upsertUser(m.From.ID, m.From.FullName())
	b.noteMember(ni, m.From.ID)
	b.greetNewGroup(ni)
}

// ProcessUpdate obsługuje jedną aktualizację (pod blokadą).
func (b *Bot) ProcessUpdate(u tg.Update) {
	b.mu.Lock()
	defer b.mu.Unlock()
	switch {
	case u.Message != nil:
		b.processMessage(u.Message)
	case u.CallbackQuery != nil:
		cq := u.CallbackQuery
		if cq.Message != nil && cq.Message.Chat.Type == "private" && (strings.HasPrefix(cq.Data, "u:") || strings.HasPrefix(cq.Data, "a:")) {
			b.handleAdminCallback(cq)
		} else {
			b.handleCallback(cq)
		}
	case u.MyChatMember != nil:
		b.processMyChatMember(u.MyChatMember)
	}
}

// pollLoop — long-polling Telegrama; offset zapisywany w bazie (przeżywa restart).
func (b *Bot) pollLoop(ctx context.Context) {
	offset := int64(-1)
	known := false
	if s, ok := b.store.GetKV(kvOffset); ok {
		if v, err := strconv.ParseInt(s, 10, 64); err == nil && v > 0 {
			offset, known = v, true
		}
	}
	fails := 0
	for ctx.Err() == nil {
		ups, err := b.api.GetUpdates(offset, 30)
		if err != nil {
			fails++
			fmt.Println("getUpdates:", err)
			select {
			case <-ctx.Done():
				return
			case <-time.After(time.Duration(min(fails, 10)) * 2 * time.Second):
			}
			continue
		}
		fails = 0
		b.mu.Lock()
		b.lastOK = time.Now()
		b.mu.Unlock()
		for _, u := range ups {
			offset = u.UpdateID + 1
			if known {
				b.ProcessUpdate(u) // zaległe sprzed pierwszego startu pomijamy
			}
		}
		if len(ups) > 0 {
			_ = b.store.SetKV(kvOffset, strconv.FormatInt(offset, 10))
		}
		if !known && len(ups) == 0 {
			known = true
			if offset == -1 {
				offset = 0
			}
		} else {
			known = true
		}
	}
}
