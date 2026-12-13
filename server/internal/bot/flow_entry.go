package bot

// Zapisanie wpisu z rozmowy i wybory z menu.

import (
	"brygadzista/internal/core"
	"brygadzista/internal/tg"
)

// finalizeEntry zapisuje wpis z przebiegu w Telegramie.
func (b *Bot) finalizeEntry(st *core.Instance, a *await, rawNote string) {
	note := core.TruncateName(rawNote, 160)
	date := a.targetDate
	if date == "" {
		date = b.today()
	}
	actor := a.actor

	var e *core.Entry
	if a.fixingYesterday && a.targetEntryID != "" {
		e = st.FindEntry(a.targetEntryID)
	}
	if e == nil {
		e = core.FindAutoEntry(st, date, actor) // wpis ręczny zastępuje własny automat z tego dnia
	}
	var site *core.Site
	if note != "" {
		site = st.GetOrCreateSiteIn(siteView(a), note)
	}
	if site != nil {
		note = site.Name
		st.TouchSite(site)
	}
	if e == nil {
		st.Entries = append(st.Entries, core.Entry{ID: core.NewEntryID(b.Now(), actor), Date: date, Time: b.Now().Format("15:04")})
		e = &st.Entries[len(st.Entries)-1]
	}
	e.Type, e.ActorID, e.TargetID, e.Note = a.typ, actor, a.target, note
	e.SiteID = 0
	if site != nil {
		e.SiteID = site.ID
	}
	e.Crew, e.CrewHost = a.crew, a.crewHost
	e.Status, e.AutoPending = core.StatusActive, false

	if core.IsJointDay(a.typ) { // wspólny dzień pokrywa obie osoby
		if other := core.FindAutoEntry(st, date, st.OtherUser(actor)); other != nil {
			other.Status, other.AutoPending = core.StatusCancelled, false
		}
	}
	b.recalc(st)
	desc := core.Entry{Type: a.typ, ActorID: actor, TargetID: a.target, Note: note, Crew: a.crew, CrewHost: a.crewHost}
	done := "✅ Zapisane (" + date + "): " + b.entryDesc(&desc, st) + "\nBilans: " + b.balanceText(st)
	pid := a.promptMsg
	*a = await{}
	b.save(st)
	b.audit("telegram", actor, st.GroupID, "wpis", date+": "+b.entryDesc(&desc, st)+" | bilans: "+b.balanceText(st))
	b.edit(st.GroupID, pid, done, tg.Inline{{{Text: "↩️ Cofnij", Data: "k:u:" + e.ID}}})
}

func (b *Bot) handleMenuChoice(st *core.Instance, from int64, kind byte, cbID string) {
	a := b.awFor(st, from)
	if a == nil {
		b.answer(cbID, "Wpisy dodają tylko osoby rozliczane w tej grupie.")
		return
	}
	if st.U1ID == 0 || st.U2ID == 0 {
		b.answer(cbID, "Najpierw trzeba wskazać dwie osoby rozliczane.")
		return
	}
	today := b.today()
	fixing := a.active && a.step == awType && (a.fixingYesterday || a.customDate)
	if fixing && a.customDate {
		if dup := b.duplicateReason(st, a.targetDate, from, kind); dup != "" {
			b.answer(cbID, "")
			b.send(st.GroupID, dup, nil)
			return
		}
	}
	if !fixing {
		if dup := b.duplicateReason(st, today, from, kind); kind != 'j' && dup != "" {
			b.answer(cbID, "")
			b.send(st.GroupID, dup, nil)
			return
		}
		*a = await{}
		core.ApprovePendingAutos(st, today) // nowy wpis bez poprawki zatwierdza wczorajsze automaty
		a.targetDate = today
	}
	a.active = true
	a.actor = from
	b.answer(cbID, "")
	switch kind {
	case 's':
		a.typ = core.TypeTogether
		b.showHostPrompt(st, a)
	case 'o':
		b.showForWhomPrompt(st, a)
	case 'j':
		b.showWhoPrompt(st, a)
	default: // 'x' — solo (przycisk ze starszych wiadomości)
		a.typ = core.TypeSolo
		a.target = 0
		b.afterTypeChosen(st, a)
	}
}

// repeatLastEntry — „Jak ostatnio”: zapisuje na dziś wpis o tych samych parametrach co ostatni wpis osoby
// (typ, osoba, budowa, pracownicy), bez dalszych pytań.
func (b *Bot) repeatLastEntry(st *core.Instance, from int64, cbID string, mid int64) {
	a := b.awFor(st, from)
	if a == nil || st.U1ID == 0 || st.U2ID == 0 {
		b.answer(cbID, "Wpisy dodają tylko osoby rozliczane w tej grupie.")
		return
	}
	if a.active && (a.fixingYesterday || a.customDate) { // trwa poprawka wpisu z innego dnia — nie nadpisuj jej
		b.answer(cbID, "Najpierw dokończ albo anuluj bieżący wpis za inny dzień.")
		return
	}
	var last *core.Entry
	for i := len(st.Entries) - 1; i >= 0; i-- {
		e := &st.Entries[i]
		if e.ActorID == from && e.Status == core.StatusActive && !e.AutoPending &&
			(e.Type == core.TypeTogether || e.Type == core.TypeAlone || e.Type == core.TypeSolo || e.Type == core.TypeJoint) {
			last = e
			break
		}
	}
	if last == nil {
		b.answer(cbID, "Nie masz jeszcze żadnego wpisu do powtórzenia.")
		return
	}
	today := b.today()
	if r := core.EntryConflict(st, today, last.Type, from, "", b.name); r != "" {
		b.answer(cbID, "")
		b.send(st.GroupID, r+"\nJeśli to pomyłka, użyj /cofnij_wpis.", nil)
		return
	}
	*a = await{}
	core.ApprovePendingAutos(st, today)
	a.active, a.actor, a.targetDate, a.promptMsg = true, from, today, mid
	a.typ, a.target, a.crew, a.crewHost = last.Type, last.TargetID, last.Crew, last.CrewHost
	if s := st.FindSite(last.SiteID); s != nil && s.Shared {
		a.sharedOnly = true
	}
	b.answer(cbID, "")
	b.finalizeEntry(st, a, last.Note)
}

func (b *Bot) duplicateReason(st *core.Instance, date string, actor int64, kind byte) string {
	typ := map[byte]string{'s': core.TypeTogether, 'o': core.TypeAlone}[kind]
	if typ == "" {
		typ = core.TypeSolo
	}
	if r := core.EntryConflict(st, date, typ, actor, "", b.name); r != "" {
		return r + "\nJeśli to pomyłka, użyj /cofnij_wpis."
	}
	return ""
}
