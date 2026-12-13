package bot

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"brygadzista/internal/core"
	"brygadzista/internal/tg"
)

// Operacje wymagające zgody obu osób rozliczanych.
const (
	actZero  = "zero"  // rozliczenie bilansu na 0
	actPart  = "part"  // rozliczenie części dni
	actClean = "clean" // usunięcie całej historii
)

func (b *Bot) actionText(act string, days int) string {
	switch act {
	case actZero:
		return "Rozliczenie bilansu na 0"
	case actPart:
		return "Rozliczenie " + core.PlDays(days)
	}
	return "Usunięcie całej historii wpisów"
}

// cmdSettle: /rozlicz bez liczby pyta o rozliczenie na 0; /rozlicz X rozlicza X dni.
func (b *Bot) cmdSettle(st *core.Instance, uid int64, arg string, participant bool) {
	if !participant {
		b.sendTemp(st.GroupID, "Rozliczenie zatwierdzają tylko osoby rozliczane ("+b.peopleText(st)+").", nil)
		return
	}
	if st.Balance == 0 {
		b.sendTemp(st.GroupID, "Bilans jest wyrównany — nie ma czego rozliczać.", nil)
		return
	}
	arg = strings.TrimSpace(arg)
	if arg == "" {
		b.send(st.GroupID, "Rozliczyć bilans na 0?\nTeraz: "+b.balanceText(st),
			tg.Inline{{{Text: "✅ Tak, rozlicz na 0", Data: "z:0"}, {Text: "Anuluj", Data: "z:n"}}})
		return
	}
	n, err := strconv.Atoi(strings.Fields(arg)[0])
	if lim := abs(st.Balance); err != nil || n < 1 || n > lim {
		b.sendTemp(st.GroupID, fmt.Sprintf("Podaj liczbę dni od 1 do %d, np. /rozlicz %d.\nTeraz: %s", lim, min(2, lim), b.balanceText(st)), nil)
		return
	}
	b.startTwoPerson(st, uid, actPart, n, participant)
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// askSettleDays — przycisk „Rozlicz”: bot pyta, ile dni rozliczyć (odpowiedź tekstem).
func (b *Bot) askSettleDays(st *core.Instance, uid int64) {
	a := b.awFor(st, uid)
	if a == nil {
		b.sendTemp(st.GroupID, "Rozliczenie zatwierdzają tylko osoby rozliczane w tej grupie.", nil)
		return
	}
	if st.Balance == 0 {
		b.sendTemp(st.GroupID, "Bilans jest wyrównany — nie ma czego rozliczać.", nil)
		return
	}
	*a = await{active: true, step: awSettleDays, actor: uid}
	a.promptMsg = b.send(st.GroupID, fmt.Sprintf("%s, ile dni rozliczyć? Napisz liczbę od 1 do %d%s\nTeraz: %s",
		b.name(uid), abs(st.Balance), b.replyHint(), b.balanceText(st)), tg.Inline{{{Text: "Anuluj", Data: "c"}}})
}

// startTwoPerson zbiera zgody obu osób; druga osoba potwierdza przyciskiem albo tą samą komendą.
func (b *Bot) startTwoPerson(st *core.Instance, uid int64, act string, days int, participant bool) {
	if !participant {
		b.sendTemp(st.GroupID, "Tę operację zatwierdzają tylko oznaczone osoby ("+b.peopleText(st)+").", nil)
		return
	}
	now := b.Now()
	if !st.Settling() { // jedna oznaczona osoba: zgoda tylko jej, potwierdzana przyciskiem
		p := &pendingAction{action: act, days: days, initiator: uid, expires: now.Add(15 * time.Minute)}
		b.pending[st.GroupID] = p
		p.msg = b.send(st.GroupID, b.actionText(act, days)+" — potwierdź przyciskiem. (masz 15 minut)",
			tg.Inline{{{Text: "✅ Zgoda", Data: "q:y"}, {Text: "Odmowa", Data: "q:n"}}})
		return
	}
	p := b.pending[st.GroupID]
	if p == nil || p.action != act || p.days != days || now.After(p.expires) {
		p = &pendingAction{action: act, days: days, initiator: uid, expires: now.Add(15 * time.Minute)}
		p.confirmedA = uid == st.U1ID
		p.confirm2 = uid == st.U2ID
		b.pending[st.GroupID] = p
		other := st.OtherUser(uid)
		p.msg = b.send(st.GroupID, b.actionText(act, days)+" wymaga zgody obu osób. Zgoda od: "+b.name(uid)+".\n"+b.name(other)+", zgadzasz się? (masz 15 minut)",
			tg.Inline{{{Text: "✅ Zgoda", Data: "q:y"}, {Text: "Odmowa", Data: "q:n"}}})
		return
	}
	b.confirmTwoPerson(st, uid)
}

// confirmTwoPerson dopisuje zgodę uid; gdy są obie, wykonuje operację.
func (b *Bot) confirmTwoPerson(st *core.Instance, uid int64) {
	p := b.pending[st.GroupID]
	if uid == st.U1ID {
		p.confirmedA = true
	}
	if uid == st.U2ID {
		p.confirm2 = true
	}
	if !st.Settling() { // jedna osoba: jej zgoda wystarcza
		p.confirmedA, p.confirm2 = true, true
	}
	if !(p.confirmedA && p.confirm2) {
		b.send(st.GroupID, "Zgoda od "+b.name(uid)+" odnotowana. Czekam jeszcze na "+b.name(st.OtherUser(uid))+".", nil)
		return
	}
	delete(b.pending, st.GroupID)
	if p.msg > 0 {
		b.edit(st.GroupID, p.msg, b.actionText(p.action, p.days)+" — zgoda odnotowana.", nil)
	}
	now := b.Now()
	switch p.action {
	case actZero:
		st.Entries = append(st.Entries, core.Entry{ID: "z_" + core.NewEntryID(now, uid)[2:], Date: b.today(), Time: now.Format("15:04"), Type: core.TypeSettlement,
			ActorID: uid, Note: "Rozliczenie — bilans wyzerowany za zgodą obu osób", Status: core.StatusTelegram})
		b.recalc(st)
		b.audit("telegram", uid, st.GroupID, "rozliczenie", "bilans wyzerowany za zgodą obu osób")
		b.send(st.GroupID, "✅ Bilans rozliczony na 0. Nowy cykl liczymy od "+st.CycleStartDate+".", nil)
	case actPart:
		if st.Balance == 0 || p.days > abs(st.Balance) {
			b.sendTemp(st.GroupID, "Bilans zmienił się w międzyczasie ("+b.balanceText(st)+"). Rozliczenie nie zostało zapisane — spróbuj ponownie.", nil)
			return
		}
		debtor, creditor := st.U1ID, st.U2ID // bilans > 0 ⇒ osoba 1 ma do odpracowania
		if st.Balance < 0 {
			debtor, creditor = st.U2ID, st.U1ID
		}
		st.Entries = append(st.Entries, core.Entry{ID: "z_" + core.NewEntryID(now, uid)[2:], Date: b.today(), Time: now.Format("15:04"), Type: core.TypePartial,
			ActorID: debtor, TargetID: creditor, Days: p.days, Note: "Rozliczenie częściowe za zgodą obu osób", Status: core.StatusTelegram})
		b.recalc(st)
		b.audit("telegram", uid, st.GroupID, "rozliczenie częściowe", fmt.Sprintf("%s: %s dla %s", core.PlDays(p.days), b.name(debtor), b.name(creditor)))
		b.send(st.GroupID, "✅ Rozliczono "+core.PlDays(p.days)+": "+b.name(debtor)+" dla "+b.name(creditor)+".\nBilans: "+b.balanceText(st), nil)
	default:
		_, ev, nt := st.ClearHistory(b.today())
		b.audit("telegram", uid, st.GroupID, "wyczyszczenie historii", "za zgodą osób oznaczonych, wydarzeń: "+itoa(ev)+", notatek: "+itoa(nt))
		b.send(st.GroupID, "🧹 Historia usunięta. Zaczynamy od nowa, od "+st.CycleStartDate+".", nil)
	}
	b.save(st)
}

// handleSettleCallback: "z:0"/"z:n" (pytanie o rozliczenie na 0) i "q:y"/"q:n" (zgoda drugiej osoby).
func (b *Bot) handleSettleCallback(st *core.Instance, cq *tg.CallbackQuery) {
	chat, mid, from := cq.Message.Chat.ID, cq.Message.MessageID, cq.From.ID
	if !st.IsParticipant(from) {
		b.answer(cq.ID, "Rozliczenie zatwierdzają tylko osoby rozliczane.")
		return
	}
	switch cq.Data {
	case "z:n":
		b.answer(cq.ID, "")
		b.edit(chat, mid, "Anulowane — bilans bez zmian.", nil)
	case "z:0":
		b.answer(cq.ID, "")
		if st.Balance == 0 {
			b.edit(chat, mid, "Bilans jest już wyrównany.", nil)
			return
		}
		b.edit(chat, mid, "Rozliczenie bilansu na 0 — czekam na zgodę obu osób.", nil)
		b.startTwoPerson(st, from, actZero, 0, true)
	case "q:y", "q:n":
		p := b.pending[st.GroupID]
		if p == nil || p.msg != mid || b.Now().After(p.expires) {
			b.answer(cq.ID, "Ta prośba o zgodę jest nieaktualna.")
			return
		}
		if (from == st.U1ID && p.confirmedA) || (from == st.U2ID && p.confirm2) {
			b.answer(cq.ID, "Twoja zgoda jest już odnotowana.")
			return
		}
		b.answer(cq.ID, "")
		if cq.Data == "q:n" {
			delete(b.pending, st.GroupID)
			b.edit(chat, mid, b.actionText(p.action, p.days)+" — "+b.name(from)+" nie wyraził(a) zgody. Nic nie zmieniam.", nil)
			return
		}
		b.confirmTwoPerson(st, from)
	}
}
