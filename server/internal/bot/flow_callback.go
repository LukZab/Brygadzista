package bot

// Obsługa przycisków pod wiadomościami.

import (
	"strconv"
	"strings"

	"brygadzista/internal/core"
	"brygadzista/internal/tg"
)

// handleCallback obsługuje naciśnięcia przycisków inline.
func (b *Bot) handleCallback(cq *tg.CallbackQuery) {
	if cq.Message == nil {
		b.answer(cq.ID, "")
		return
	}
	chat, mid, from, data := cq.Message.Chat.ID, cq.Message.MessageID, cq.From.ID, cq.Data
	st := b.inst[chat]
	if st == nil || !b.authorized(st, from) {
		b.answer(cq.ID, "")
		return
	}
	b.upsertUser(from, cq.From.FullName())
	b.noteMember(st, from)

	if data == "e:d" { // wpis za inny dzień
		a := b.awFor(st, from)
		if a == nil || st.U1ID == 0 || st.U2ID == 0 {
			b.answer(cq.ID, "Wpisy dodają tylko osoby rozliczane w tej grupie.")
			return
		}
		kb := b.dayPickerKb(st)
		if len(kb) == 1 {
			b.answer(cq.ID, "Wszystkie dni z ostatniego tygodnia są sprzed rozliczenia.")
			return
		}
		*a = await{active: true, step: awDay, actor: from, promptMsg: mid}
		b.answer(cq.ID, "")
		b.edit(chat, mid, b.name(from)+", za który dzień dopisać wpis? (do "+strconv.Itoa(maxBackDays)+" dni wstecz)", kb)
		return
	}
	if data == "e:x" { // dziś bez pracy: koniec przypomnień i bez wpisu automatycznego
		if st.U1ID == 0 || st.U2ID == 0 || !st.IsParticipant(from) {
			b.answer(cq.ID, "Tylko osoby rozliczane w tej grupie.")
			return
		}
		st.RemindedT, st.RemindedT1, st.AutoT2Done = true, true, true
		b.save(st)
		b.answer(cq.ID, "Ok, dziś bez przypomnień.")
		b.edit(chat, mid, "🚫 "+b.name(from)+": dziś bez pracy — nie przypominam i nie dopisuję wpisu automatycznego. Jeśli jednak pracowaliście, dodaj wpis z menu /menu.", nil)
		return
	}
	if data == "e:r" { // powtórz własny ostatni wpis na dziś
		b.repeatLastEntry(st, from, cq.ID, mid)
		return
	}
	if len(data) == 3 && strings.HasPrefix(data, "e:") {
		b.handleMenuChoice(st, from, data[2], cq.ID)
		return
	}
	if strings.HasPrefix(data, "m:") { // przycisk czynności z menu grupy
		b.answer(cq.ID, "")
		if data == "m:rozlicz_dni" {
			b.askSettleDays(st, from)
			return
		}
		b.handleGroupCommand(st, from, "/"+data[2:], "")
		return
	}
	if strings.HasPrefix(data, "z:") || strings.HasPrefix(data, "q:") {
		b.handleSettleCallback(st, cq)
		return
	}
	if len(data) > 2 && strings.HasPrefix(data, "s:") {
		b.answer(cq.ID, "")
		b.handleGroupCommand(st, from, "/statystyki", data[2:])
		return
	}
	if len(data) > 2 && strings.HasPrefix(data, "r:") {
		b.answer(cq.ID, "")
		b.edit(chat, mid, "Eksport — przygotowuję…", nil)
		arg := data[2:]
		switch arg {
		case "m":
			arg = "miesiąc"
		case "a":
			arg = "całość"
		}
		b.handleGroupCommand(st, from, "/eksport_wpisow", arg)
		return
	}
	if strings.HasPrefix(data, "k:") && len(data) > 4 { // zgoda autora na cofnięcie jego wpisu
		self := data[2] == 'u' // przycisk „↩️ Cofnij” pod zapisanym wpisem (autor cofa własny wpis)
		yes := data[2] == 'y' || self
		eid := data[4:]
		te := st.FindEntry(eid)
		if te == nil || te.Status == core.StatusCancelled {
			b.answer(cq.ID, "Ten wpis jest już cofnięty.")
			b.edit(chat, mid, "Ten wpis jest już cofnięty.", nil)
			return
		}
		if from != te.ActorID && from != b.cfg.AdminID {
			if self {
				b.answer(cq.ID, "Wpis cofa jego autor (albo administrator).")
			} else {
				b.answer(cq.ID, "O zgodzie decyduje autor wpisu.")
			}
			return
		}
		b.answer(cq.ID, "")
		if !yes {
			b.edit(chat, mid, "Autor nie wyraził zgody — wpis zostaje.", nil)
			return
		}
		what := b.entryDesc(te, st)
		te.Status, te.AutoPending = core.StatusCancelled, false
		b.recalc(st)
		b.save(st)
		if self {
			b.audit("telegram", from, st.GroupID, "cofnięcie wpisu", what+" (przyciskiem pod wpisem)")
			b.edit(chat, mid, "↩️ Cofnięte: "+what+"\nBilans: "+b.balanceText(st), nil)
			return
		}
		b.audit("telegram", from, st.GroupID, "cofnięcie wpisu", what+" (za zgodą autora)")
		b.edit(chat, mid, "↩️ Cofnięte za zgodą autora: "+what+"\nBilans: "+b.balanceText(st), nil)
		return
	}
	if strings.HasPrefix(data, "p:") { // wybór uczestników rozliczenia przez admina
		if from != b.cfg.AdminID {
			b.answer(cq.ID, "Tylko administrator wybiera uczestników.")
			return
		}
		arg := data[2:]
		if arg == "r" {
			st.U1ID, st.U2ID = 0, 0
		} else if pick, err := strconv.ParseInt(arg, 10, 64); err == nil && pick != 0 && pick != st.U1ID && pick != st.U2ID {
			if st.U1ID == 0 {
				st.U1ID = pick
			} else if st.U2ID == 0 {
				st.U2ID = pick
			}
		}
		if st.U1ID != 0 && st.U2ID != 0 {
			b.recalc(st)
		}
		b.save(st)
		var txt string
		var kb tg.Inline
		if st.U1ID != 0 && st.U2ID != 0 {
			txt = "✅ Rozliczają się: " + b.name(st.U1ID) + " i " + b.name(st.U2ID) + ".\nPrzypomnienia przychodzą o " + st.PromptTime + " w dni robocze — godzinę i dni zmienisz w panelu: " + b.PanelURL
			kb = tg.Inline{{{Text: "Zmień wybór", Data: "p:r"}}}
		} else {
			txt = "Kto się rozlicza? Wybierz dwie osoby (najpierw pierwszą, potem drugą)."
			if st.U1ID != 0 {
				txt += "\nPierwsza: " + b.name(st.U1ID)
			}
			for _, m := range st.Members {
				if m != st.U1ID {
					kb = append(kb, []tg.Button{{Text: b.name(m), Data: "p:" + strconv.FormatInt(m, 10)}})
				}
			}
		}
		b.answer(cq.ID, "")
		b.edit(chat, mid, txt, kb)
		return
	}
	if strings.HasPrefix(data, "f:") { // poprawa / zatwierdzenie wczorajszego automatu
		a := b.awFor(st, from)
		if a == nil {
			b.answer(cq.ID, "To pytanie dotyczy osób rozliczanych w grupie.")
			return
		}
		today := b.today()
		if data == "f:n" {
			core.ApprovePendingAutos(st, today)
			b.save(st)
			b.answer(cq.ID, "")
			b.edit(chat, mid, "Zatwierdziłem wczorajsze wpisy automatyczne. Co wpisać za dziś?", b.menuKb())
			return
		}
		var pe *core.Entry
		for i := range st.Entries {
			e := &st.Entries[i]
			if e.AutoPending && e.Status == core.StatusAuto && e.ActorID == from && e.Date != today {
				pe = e
				break
			}
		}
		if pe == nil {
			b.answer(cq.ID, "Nie widzę Twojego wpisu automatycznego do poprawy.")
			return
		}
		*a = await{active: true, step: awType, fixingYesterday: true, actor: from, targetEntryID: pe.ID, targetDate: pe.Date, promptMsg: mid}
		b.answer(cq.ID, "")
		b.edit(chat, mid, "Poprawiamy wpis z dnia "+pe.Date+" ("+b.name(from)+"). Co wtedy było?", b.typeKb())
		return
	}

	a := b.awFor(st, from)
	if a == nil || !a.active || a.promptMsg != mid {
		b.answer(cq.ID, "To pytanie jest nieaktualne albo dotyczy kogoś innego. Użyj /nowy_wpis.")
		return
	}
	if data == "c" {
		step := a.step
		*a = await{}
		b.answer(cq.ID, "")
		switch step {
		case awSettleDays, awNewSite, awNewSiteKind:
			b.edit(chat, mid, "Anulowane.", nil)
		default:
			b.edit(chat, mid, "Anulowane. Gdy będziesz gotowy, wpisz /nowy_wpis.", nil)
		}
		return
	}
	switch {
	case strings.HasPrefix(data, "d:") && a.step == awDay:
		d := data[2:]
		ok := false
		for _, row := range b.dayPickerKb(st) {
			if row[0].Data == data {
				ok = true
			}
		}
		if !ok {
			b.answer(cq.ID, "Tego dnia nie można wybrać.")
			return
		}
		a.targetDate, a.customDate, a.step = d, true, awType
		b.answer(cq.ID, "")
		b.edit(chat, mid, "Wpis za dzień "+d+" ("+b.name(from)+"). Co wtedy było?", b.typeKb())
		return
	case strings.HasPrefix(data, "o:") && a.step == awForWhom:
		if data == "o:o" {
			a.typ, a.target = core.TypeAlone, st.OtherUser(a.actor)
		} else {
			a.typ, a.target = core.TypeSolo, 0
		}
		b.answer(cq.ID, "")
		b.afterTypeChosen(st, a)
	case strings.HasPrefix(data, "u:") && a.step == awWho:
		actor, typ := from, core.TypeJoint
		switch data {
		case "u:1":
			actor, typ = st.U1ID, core.TypeSolo
		case "u:2":
			actor, typ = st.U2ID, core.TypeSolo
		}
		if a.fixingYesterday && actor != from {
			b.answer(cq.ID, "Poprawiasz swój wpis — wybierz siebie albo „Obaj”.")
			return
		}
		date := a.targetDate
		if date == "" {
			date = b.today()
		}
		if r := core.EntryConflict(st, date, typ, actor, a.targetEntryID, b.name); r != "" {
			b.answer(cq.ID, "")
			b.send(chat, r+"\nJeśli to pomyłka, użyj /cofnij_wpis.", nil)
			return
		}
		a.typ, a.actor, a.target, a.sharedOnly = typ, actor, 0, true
		b.answer(cq.ID, "")
		b.afterTypeChosen(st, a)
	case strings.HasPrefix(data, "b:") && a.step == awNewSiteKind:
		b.answer(cq.ID, "")
		var s *core.Site
		if data == "b:w" {
			s = st.GetOrCreateSharedSite(a.actor, a.pendingNewSite)
		} else {
			s = st.GetOrCreateSite(a.actor, a.pendingNewSite)
		}
		*a = await{}
		if s == nil {
			b.edit(chat, mid, "Nie udało się dodać budowy (pusta nazwa albo osiągnięto limit).", nil)
			return
		}
		b.save(st)
		whose := "Właściciel: " + b.name(s.OwnerID)
		if s.Shared {
			whose = "🤝 Budowa wspólna — widzą ją obie osoby"
		}
		b.edit(chat, mid, "✅ Dodano budowę: "+s.Name+"\n"+whose+". Będzie dostępna przy kolejnych wpisach.", nil)
	case strings.HasPrefix(data, "h:") && a.step == awHost:
		a.typ = core.TypeTogether
		if data == "h:1" {
			a.target = st.U1ID
		} else {
			a.target = st.U2ID
		}
		b.answer(cq.ID, "")
		b.afterTypeChosen(st, a)
	case strings.HasPrefix(data, "w:") && a.step == awCrew:
		n, _ := strconv.Atoi(data[2:])
		c := uint8(max(0, min(n, core.MaxCrew)))
		b.answer(cq.ID, "")
		if a.typ == core.TypeJoint && a.crewSecond {
			a.crewHost = c
		} else {
			a.crew = c
			if a.typ == core.TypeJoint && st.CrewAsks(st.OtherUser(a.actor)) {
				a.crewSecond = true
				b.showCrewPrompt(st, a)
				return
			}
		}
		b.showNotePrompt(st, a)
	case strings.HasPrefix(data, "n:") && a.step == awNote:
		b.answer(cq.ID, "")
		switch data {
		case "n:+":
			what := "nowej budowy"
			if a.sharedOnly {
				what = "nowej wspólnej budowy"
			}
			b.prompt(st, a, "Napisz nazwę "+what+b.replyHint(), tg.Inline{noSiteRow(siteView(a))})
		case "n:s":
			b.prompt(st, a, "Napisz fragment nazwy budowy, której szukasz"+b.replyHint(), tg.Inline{noSiteRow(siteView(a))})
		case "n:=":
			b.finalizeEntry(st, a, a.pendingNewSite)
		case "n:-":
			b.finalizeEntry(st, a, "")
		default:
			i, _ := strconv.Atoi(data[2:])
			note := ""
			if i >= 0 && i < len(a.suggested) {
				note = a.suggested[i]
			}
			b.finalizeEntry(st, a, note)
		}
	default:
		b.answer(cq.ID, "")
	}
}
