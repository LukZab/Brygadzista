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

// promptTTL — po jakim czasie bez ruchu pytanie bota (krok wpisu, notatki, adresu itd.) samo znika.
const promptTTL = 10 * time.Minute

type promptSeen struct {
	mid   int64
	step  int
	since time.Time
}

// sweepPrompts kasuje stare pytania i kończy ich kroki: pytanie, przy którym od promptTTL nic się nie zmieniło
// (ta sama wiadomość i ten sam krok), znika z czatu, a następna wiadomość osoby nie jest już brana za odpowiedź.
func (b *Bot) sweepPrompts() {
	if b.promptAge == nil {
		b.promptAge = map[awKey]promptSeen{}
	}
	for k, a := range b.aw {
		if a == nil || !a.active || a.promptMsg <= 0 {
			delete(b.promptAge, k)
			continue
		}
		seen, ok := b.promptAge[k]
		if !ok || seen.mid != a.promptMsg || seen.step != a.step {
			b.promptAge[k] = promptSeen{a.promptMsg, a.step, b.Now()}
			continue
		}
		if b.Now().Sub(seen.since) >= promptTTL {
			b.deleteMsg(k.group, a.promptMsg)
			*a = await{}
			delete(b.promptAge, k)
		}
	}
	for k := range b.promptAge {
		if _, ok := b.aw[k]; !ok {
			delete(b.promptAge, k)
		}
	}
}

// sweepAllTemp — sprzątanie po czasie, z harmonogramu.
func (b *Bot) sweepAllTemp() {
	b.sweepPrompts()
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
