package bot

import "time"

// Wiadomości przejściowe: podpowiedzi, odmowy, błędy i /pomoc nie zostają w czacie grupy. Znikają przy następnej
// interakcji w tej grupie (komenda, przycisk, odpowiedź na pytanie) albo po tempTTL. Zostają potwierdzenia efektu,
// wyniki zapytań (statystyki, bilans, listy), powiadomienia i aktualne pytania.
const tempTTL = 10 * time.Minute

type tempMsg struct {
	id int64
	at time.Time
}

// sendTemp wysyła wiadomość przejściową. W czacie prywatnym działa jak zwykłe send (tam nie sprzątamy).
func (b *Bot) sendTemp(chat int64, text string, markup any) int64 {
	id := b.send(chat, text, markup)
	if id > 0 {
		if _, group := b.inst[chat]; group {
			b.temp[chat] = append(b.temp[chat], tempMsg{id, b.Now()})
		}
	}
	return id
}

// sweepTemp kasuje wiadomości przejściowe grupy (maxAge 0 = wszystkie, inaczej tylko starsze).
func (b *Bot) sweepTemp(chat int64, maxAge time.Duration) {
	list := b.temp[chat]
	if len(list) == 0 {
		return
	}
	var keep []tempMsg
	for _, m := range list {
		if maxAge > 0 && b.Now().Sub(m.at) < maxAge {
			keep = append(keep, m)
			continue
		}
		b.deleteMsg(chat, m.id)
	}
	if len(keep) == 0 {
		delete(b.temp, chat)
	} else {
		b.temp[chat] = keep
	}
}

// sweepAllTemp — sprzątanie po czasie, z harmonogramu.
func (b *Bot) sweepAllTemp() {
	for chat := range b.temp {
		b.sweepTemp(chat, tempTTL)
	}
}

// forgetTemp zdejmuje wiadomość z listy przejściowych (np. gdy stała się aktywnym pytaniem).
func (b *Bot) forgetTemp(chat, mid int64) {
	list := b.temp[chat]
	for i, m := range list {
		if m.id == mid {
			b.temp[chat] = append(list[:i:i], list[i+1:]...)
			return
		}
	}
}

// replaceReminder zapamiętuje przypomnienie wieczorne i kasuje poprzednie (nieodpowiedziane) z tej grupy.
func (b *Bot) replaceReminder(chat, mid int64) {
	if mid == 0 {
		return
	}
	b.deleteMsg(chat, b.remind[chat])
	b.remind[chat] = mid
}

// dropReminder kasuje bieżące przypomnienie grupy (np. gdy wszyscy już zgłosili dzień).
func (b *Bot) dropReminder(chat int64) {
	b.deleteMsg(chat, b.remind[chat])
	delete(b.remind, chat)
}
