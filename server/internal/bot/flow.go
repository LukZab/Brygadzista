package bot

import (
	"strconv"
	"strings"

	"brygadzista/internal/core"
	"brygadzista/internal/tg"
)

func inlineOf(pairs [][2]string) tg.Inline {
	var row []tg.Button
	for _, p := range pairs {
		row = append(row, tg.Button{Text: p[0], Data: p[1]})
	}
	return tg.Inline{row}
}

func (b *Bot) typeKb(st *core.Instance, date string) tg.Inline {
	if !st.Settling() { // jedna osoba: bez „Razem”, „Sam, dla …” i wspólnej budowy — od razu zwykły wpis
		return tg.Inline{{{Text: "👤 Sam dla siebie", Data: "e:i"}}}
	}
	if dayHasEntry(st, date) { // czyjś wpis z tego dnia wyklucza dzień wspólny („Razem”, wspólna budowa)
		return tg.Inline{{{Text: "🔧 Sam, dla …", Data: "e:o"}}}
	}
	return tg.Inline{
		{{Text: "👥 Razem", Data: "e:s"}, {Text: "🔧 Sam, dla …", Data: "e:o"}},
		{{Text: "🤝 Wspólna budowa", Data: "e:j"}},
	}
}

// dayHasEntry — czy ktoś ma już w tym dniu własny wpis (także dzień wolny; bez wpisów automatycznych).
func dayHasEntry(st *core.Instance, date string) bool {
	for i := range st.Entries {
		e := &st.Entries[i]
		if e.Date == date && e.Status != core.StatusAuto && e.Type != core.TypeSettlement && e.Type != core.TypePartial {
			return true
		}
	}
	return false
}

// refreshReminder — po zapisaniu wpisu przycisk wspólnych dni znika z pytania wieczornego, jeśli to już niemożliwe.
func (b *Bot) refreshReminder(st *core.Instance) {
	mid, txt := b.remind[st.GroupID], b.remindTxt[st.GroupID]
	if mid <= 0 || txt == "" || b.missingToday(st, b.today()) == "" {
		return
	}
	b.edit(st.GroupID, mid, txt, b.reminderKb(st))
}

// menuKb — wybór typu wpisu za dziś oraz przycisk wyboru innej daty.
func (b *Bot) menuKb(st *core.Instance) tg.Inline {
	return withCancel(append(b.typeKb(st, b.today()),
		[]tg.Button{{Text: "🔁 Jak ostatnio", Data: "e:r"}, {Text: "📅 Inna data", Data: "e:d"}},
		[]tg.Button{{Text: "🚫 Dzień wolny", Data: "e:x"}}))
}

// todayKb — pytanie wyłącznie o dziś (przypomnienie wieczorne): jak menuKb, ale bez wyboru innej daty.
func (b *Bot) todayKb(st *core.Instance) tg.Inline {
	return withCancel(append(b.typeKb(st, b.today()),
		[]tg.Button{{Text: "🔁 Jak ostatnio", Data: "e:r"}},
		[]tg.Button{{Text: "🚫 Dzień wolny", Data: "e:x"}}))
}

// dayLabel — „dziś” albo „dnia RRRR-MM-DD” dla wpisu za inną datę (teksty pytań).
func dayLabel(a *await) string {
	if a.customDate || a.fixingYesterday {
		return "dnia " + a.targetDate
	}
	return "dziś"
}

// maxBackDays — jak daleko wstecz można dopisać wpis z poziomu bota.
const maxBackDays = 7

// dayPickerKb — przyciski z ostatnimi dniami (od wczoraj), bez dat sprzed rozliczenia.
func (b *Bot) dayPickerKb(st *core.Instance) tg.Inline {
	wd := [...]string{"niedz.", "pon.", "wt.", "śr.", "czw.", "pt.", "sob."}
	ls := core.LastSettlementDate(st)
	var kb tg.Inline
	for i := 1; i <= maxBackDays; i++ {
		d := b.Now().AddDate(0, 0, -i)
		ds := d.Format("2006-01-02")
		if ls != "" && ds < ls {
			break
		}
		kb = append(kb, []tg.Button{{Text: ds + " (" + wd[d.Weekday()] + ")", Data: "d:" + ds}})
	}
	return append(kb, []tg.Button{{Text: "Anuluj", Data: "c"}})
}

// reminderKb — przypomnienie dotyczy tylko dziś, więc bez „Inna data”.
func (b *Bot) reminderKb(st *core.Instance) tg.Inline {
	return b.todayKb(st)
}

func (b *Bot) sendReminder(st *core.Instance, text string) {
	b.replaceReminder(st.GroupID, b.send(st.GroupID, text, b.reminderKb(st)))
	b.remindTxt[st.GroupID] = text
}

func (b *Bot) sendMenu(st *core.Instance, text string) {
	b.send(st.GroupID, text, b.menuKb(st))
}

func (b *Bot) crewDefault(st *core.Instance, uid int64) uint8 {
	switch uid {
	case st.U1ID:
		return st.CrewDefU1
	case st.U2ID:
		return st.CrewDefU2
	}
	return 0
}

// crewOwner — osoba, o której pracowników bot właśnie pyta (together: gość; joint: autor, potem druga osoba).
func crewOwner(st *core.Instance, a *await) int64 {
	if (a.typ == core.TypeTogether || a.typ == core.TypeJoint) && a.crewSecond {
		return st.OtherUser(a.actor)
	}
	return a.actor
}

// siteView — które budowy pokazać w bieżącym wpisie.
func siteView(a *await) core.SiteView {
	if a.sharedOnly {
		return core.SiteView{Owner: a.actor, Shared: true}
	}
	return core.SiteViewForEntry(a.typ, a.actor, a.target)
}

// showWhoPrompt — „Wspólna budowa”: kto dziś był na budowie wspólnej.
func (b *Bot) showWhoPrompt(st *core.Instance, a *await) {
	a.step = awWho
	kb := tg.Inline{
		{{Text: "👤 " + b.name(st.U1ID), Data: "u:1"}, {Text: "👤 " + b.name(st.U2ID), Data: "u:2"}},
		{{Text: "👥 Obaj", Data: "u:b"}},
		{{Text: "Anuluj", Data: "c"}},
	}
	b.prompt(st, a, "🤝 Kto był na wspólnej budowie?", kb)
}

func (b *Bot) showHostPrompt(st *core.Instance, a *await) {
	a.step = awHost
	kb := tg.Inline{
		{{Text: "Dla: " + b.name(st.U1ID), Data: "h:1"}},
		{{Text: "Dla: " + b.name(st.U2ID), Data: "h:2"}},
		{{Text: "Anuluj", Data: "c"}},
	}
	b.prompt(st, a, "Dla kogo pracowaliście "+dayLabel(a)+"?", kb)
}

// showForWhomPrompt — „Sam, dla …”: dla siebie (solo) albo dla drugiej osoby.
func (b *Bot) showForWhomPrompt(st *core.Instance, a *await) {
	a.step = awForWhom
	other := st.OtherUser(a.actor)
	kb := tg.Inline{
		{{Text: "👤 Siebie (solo)", Data: "o:s"}, {Text: "🔧 " + b.name(other), Data: "o:o"}},
		{{Text: "Anuluj", Data: "c"}},
	}
	b.prompt(st, a, "Dla kogo sam(a)?", kb)
}

// prompt edytuje wiadomość z pytaniem (albo wysyła nową i zapamiętuje jej id).
func (b *Bot) prompt(st *core.Instance, a *await, text string, kb tg.Inline) {
	if a.promptMsg > 0 {
		b.edit(st.GroupID, a.promptMsg, text, kb)
		return
	}
	a.promptMsg = b.send(st.GroupID, text, kb)
}

func (b *Bot) afterTypeChosen(st *core.Instance, a *await) {
	a.crew, a.crewHost, a.crewSecond = 0, 0, false
	two := a.typ == core.TypeJoint || a.typ == core.TypeTogether
	if two && !st.CrewAsks(a.actor) && st.CrewAsks(st.OtherUser(a.actor)) {
		a.crewSecond = true // autor bez pytania o ekipę — od razu druga osoba
	}
	if a.typ == core.TypeTogether && !st.CrewAsks(a.target) {
		a.crewHost = b.crewDefault(st, a.target) // gospodarz bez pytania: ekipa domyślna, tylko statystyki
	}
	if st.CrewAsks(crewOwner(st, a)) {
		b.showCrewPrompt(st, a)
		return
	}
	b.showNotePrompt(st, a)
}

func (b *Bot) showCrewPrompt(st *core.Instance, a *await) {
	a.step = awCrew
	who := crewOwner(st, a)
	def := b.crewDefault(st, who)
	var kb tg.Inline
	if def > 0 {
		kb = append(kb, []tg.Button{{Text: "Jak zwykle: +" + strconv.Itoa(int(def)), Data: "w:" + strconv.Itoa(int(def))}})
	}
	kb = append(kb,
		[]tg.Button{{Text: "Brak", Data: "w:0"}, {Text: "+1", Data: "w:1"}, {Text: "+2", Data: "w:2"}, {Text: "+3", Data: "w:3"}},
		[]tg.Button{{Text: "+4", Data: "w:4"}, {Text: "+5", Data: "w:5"}, {Text: "Anuluj", Data: "c"}})
	b.prompt(st, a, "👷 Ilu pracowników dodatkowo pracowało "+dayLabel(a)+" z: "+b.name(who)+"?", kb)
}

func (b *Bot) showNotePrompt(st *core.Instance, a *await) {
	a.step = awNote
	v := siteView(a)
	sugg := st.SuggestSitesIn(v)
	a.suggested = a.suggested[:0]
	for _, s := range sugg {
		a.suggested = append(a.suggested, s.Name)
	}
	var title string
	switch {
	case a.typ == core.TypeJoint:
		title = "🤝 Obaj na wspólnej budowie"
	case a.sharedOnly:
		title = "🤝 " + b.name(a.actor) + " — sam(a) na wspólnej budowie"
	case a.typ == core.TypeSolo:
		title = "👤 " + b.name(a.actor) + " — dzień solo"
		if !st.Settling() {
			title = "👤 " + b.name(a.actor) + " — wpis na " + strings.TrimPrefix(dayLabel(a), "dnia ")
		}
	case a.typ == core.TypeTogether:
		title = "👥 Wspólny dzień, dla " + b.name(a.target)
	default:
		title = "🔧 " + b.name(a.actor) + " — dzień sam dla " + b.name(a.target)
	}
	txt := title + ".\n" + b.siteListLabel(v)
	more := st.SiteCountIn(v) > len(a.suggested)
	switch {
	case len(a.suggested) == 0:
		txt += ". Nie ma jeszcze żadnej — dodaj pierwszą przyciskiem poniżej."
	case more:
		txt += " — ostatnio używane. Pozostałe znajdziesz przyciskiem „Szukaj”."
	default:
		txt += "."
	}
	var kb tg.Inline
	for i, s := range sugg {
		kb = append(kb, []tg.Button{{Text: siteButton(s, v), Data: "n:" + strconv.Itoa(i)}})
	}
	if more {
		kb = append(kb, []tg.Button{{Text: "🔍 Szukaj budowy", Data: "n:s"}})
	}
	newLabel := "➕ Nowa budowa"
	if !v.Private {
		newLabel = "➕ Nowa wspólna budowa"
	}
	kb = append(kb, []tg.Button{{Text: newLabel, Data: "n:+"}}, noSiteRow(v))
	b.prompt(st, a, txt, kb)
}

// siteListLabel — skąd pochodzi lista budów w pytaniu o budowę.
func (b *Bot) siteListLabel(v core.SiteView) string {
	switch {
	case !v.Private:
		return "Wybierz wspólną budowę"
	case v.Shared:
		return "Wybierz budowę (budowy: " + b.name(v.Owner) + " i 🤝 wspólne)"
	}
	return "Wybierz budowę (lista należy do: " + b.name(v.Owner) + ")"
}

// siteButton — nazwa budowy na przycisku; wspólne oznaczone 🤝, gdy lista jest mieszana.
func siteButton(s *core.Site, v core.SiteView) string {
	if s.Shared && v.Private {
		return "🤝 " + s.Name
	}
	return s.Name
}

// noSiteRow — „Bez budowy” i „Anuluj”; na liście tylko wspólnych budów bez „Bez budowy”.
func noSiteRow(v core.SiteView) []tg.Button {
	if !v.Private {
		return []tg.Button{{Text: "Anuluj", Data: "c"}}
	}
	return []tg.Button{{Text: "Bez budowy", Data: "n:-"}, {Text: "Anuluj", Data: "c"}}
}

func (b *Bot) replyHint() string {
	if b.botSeesAll {
		return "."
	}
	return " (odpowiedz na tę wiadomość)."
}

// finalizeEntry zapisuje wpis z przebiegu w Telegramie.
func (b *Bot) finalizeEntry(st *core.Instance, a *await, rawNote string) {
	note := core.TruncateName(rawNote, 160)
	date := a.targetDate
	if date == "" {
		date = b.today()
	}
	actor := a.actor
	if r := core.EntryConflict(st, date, a.typ, actor, a.targetEntryID, b.name); r != "" { // w trakcie pytań mógł pojawić się inny wpis
		pid := a.promptMsg
		*a = await{}
		b.edit(st.GroupID, pid, "Nie zapisałem: "+r, tg.Inline{closeRow()})
		return
	}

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
	eid := ""
	if e != nil {
		eid = e.ID
	}
	var replacedOff string // zwykły wpis zastępuje dzień wolny (usuwanie przesuwa wpisy, więc wpis szukamy po id)
	if core.IsJointDay(a.typ) {
		replacedOff = b.dropOffExcept(st, date, "", st.U1ID, st.U2ID)
	} else {
		replacedOff = b.dropOffExcept(st, date, "", actor)
	}
	if eid != "" {
		e = st.FindEntry(eid)
	}
	if e == nil {
		st.Entries = append(st.Entries, core.Entry{ID: core.NewEntryID(b.Now(), actor), Date: date, Time: b.Now().Format("15:04")})
		e = &st.Entries[len(st.Entries)-1]
	}
	eid = e.ID
	e.Type, e.ActorID, e.TargetID, e.Note = a.typ, actor, a.target, note
	e.SiteID = 0
	if site != nil {
		e.SiteID = site.ID
	}
	e.Crew, e.CrewHost = a.crew, a.crewHost
	e.Status, e.AutoPending = core.StatusTelegram, false

	if core.IsJointDay(a.typ) { // wspólny dzień pokrywa obie osoby
		if other := core.FindAutoEntry(st, date, st.OtherUser(actor)); other != nil {
			st.RemoveEntry(other.ID)
		}
	}
	b.recalc(st)
	desc := core.Entry{Type: a.typ, ActorID: actor, TargetID: a.target, Note: note, Crew: a.crew, CrewHost: a.crewHost}
	done := "✅ Zapisane (" + date + "): " + b.entryDesc(&desc, st) + b.balanceLine(st)
	if replacedOff != "" {
		done += "\n(zastąpiono dzień wolny: " + replacedOff + ")"
	}
	pid := a.promptMsg
	*a = await{}
	b.save(st)
	b.refreshReminder(st)
	b.audit("telegram", actor, st.GroupID, "wpis", date+": "+b.entryDesc(&desc, st)+b.auditBalance(st))
	b.edit(st.GroupID, pid, done, nil) // bez przycisku „Cofnij” pod wpisem (łatwo kliknąć przez pomyłkę); cofanie: „⋯ Więcej” albo /cofnij_wpis
}

func (b *Bot) handleMenuChoice(st *core.Instance, from int64, kind byte, cbID string, mid int64) {
	a := b.awFor(st, from)
	if a == nil {
		b.answer(cbID, "Wpisy dodają tylko oznaczone osoby w tej grupie.")
		return
	}
	if !st.HasPeople() {
		b.answer(cbID, "Najpierw oznacz przynajmniej jedną osobę.")
		return
	}
	if !st.Settling() && (kind == 's' || kind == 'o' || kind == 'j') {
		b.answer(cbID, "To działa dopiero, gdy oznaczone są dwie osoby.")
		return
	}
	today := b.today()
	fixing := a.active && a.step == awType && (a.fixingYesterday || a.customDate)
	if fixing && a.customDate {
		if dup := b.duplicateReason(st, a.targetDate, from, kind); kind != 'j' && dup != "" {
			b.answer(cbID, "")
			b.sendTemp(st.GroupID, dup, nil)
			return
		}
	}
	if !fixing {
		if dup := b.duplicateReason(st, today, from, kind); kind != 'j' && dup != "" {
			b.answer(cbID, "")
			b.sendTemp(st.GroupID, dup, nil)
			return
		}
		*a = await{}
		core.ApprovePendingAutos(st, today) // nowy wpis bez poprawki zatwierdza wczorajsze automaty
		a.targetDate = today
	}
	a.active = true
	a.actor = from
	if a.promptMsg <= 0 {
		a.promptMsg = mid // pytanie „Co wpisać za dziś?” staje się krokiem wpisu (edytowane, a na końcu zamienione w potwierdzenie)
	}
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
	if a == nil || !st.HasPeople() {
		b.answer(cbID, "Wpisy dodają tylko oznaczone osoby w tej grupie.")
		return
	}
	if a.active && (a.fixingYesterday || a.customDate) { // trwa poprawka wpisu z innego dnia — nie nadpisuj jej
		b.answer(cbID, "Najpierw dokończ albo anuluj bieżący wpis za inny dzień.")
		return
	}
	var last *core.Entry
	for i := len(st.Entries) - 1; i >= 0; i-- {
		e := &st.Entries[i]
		if (e.ActorID == from || (st.Settling() && e.Type == core.TypeJoint)) && e.Status != core.StatusAuto && !e.AutoPending &&
			(e.Type == core.TypeSolo || (st.Settling() && (e.Type == core.TypeTogether || e.Type == core.TypeAlone || e.Type == core.TypeJoint))) {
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
		b.sendTemp(st.GroupID, r, nil)
		return
	}
	*a = await{}
	core.ApprovePendingAutos(st, today)
	a.active, a.actor, a.targetDate, a.promptMsg = true, from, today, mid
	a.typ, a.target, a.crew, a.crewHost = last.Type, last.TargetID, last.Crew, last.CrewHost
	if s := st.FindSite(last.SiteID); s != nil && s.Shared {
		a.sharedOnly = true
	}
	if last.Type == core.TypeJoint && last.ActorID != from { // wspólny wpis partnera: jego pracownicy są „drugiej osoby”
		a.crew, a.crewHost = last.CrewHost, last.Crew
	}
	note := last.Note
	if last.SiteID != 0 && st.FindSite(last.SiteID) == nil {
		note = "" // budowę usunięto — nie tworzymy jej po cichu od nowa
	}
	b.answer(cbID, "")
	b.finalizeEntry(st, a, note)
}

func (b *Bot) duplicateReason(st *core.Instance, date string, actor int64, kind byte) string {
	typ := map[byte]string{'s': core.TypeTogether, 'o': core.TypeAlone}[kind]
	if typ == "" {
		typ = core.TypeSolo
	}
	if r := core.EntryConflict(st, date, typ, actor, "", b.name); r != "" {
		return r
	}
	return ""
}

// handleCallback obsługuje naciśnięcia przycisków inline.
func (b *Bot) handleCallback(cq *tg.CallbackQuery) {
	if cq.Message == nil {
		b.answer(cq.ID, "")
		return
	}
	chat, mid, from, data := cq.Message.Chat.ID, cq.Message.MessageID, cq.From.ID, cq.Data
	st := b.inst[chat]
	if st == nil || (!b.authorized(st, from) && !planOnly(0, "", data, true)) {
		b.answer(cq.ID, "")
		return
	}
	b.upsertUser(from, cq.From.FullName())
	b.noteMember(st, from)
	b.sweepTemp(chat, 0)
	if mid == b.remind[chat] && len(data) == 3 && strings.HasPrefix(data, "e:") && data != "e:x" && data != "e:d" &&
		core.UserCovered(st, b.today(), from) { // pytanie wieczorne dotyczy tych, którzy jeszcze nie odpowiedzieli
		b.answer(cq.ID, "To pytanie dotyczy: "+b.missingToday(st, b.today())+". Masz już dziś wpis.")
		return
	}
	if mid == b.remind[chat] && data != "e:x" {
		delete(b.remind, chat) // wiadomość z pytaniem stała się krokiem wpisu — nie kasujemy jej jako przypomnienia
	}

	if data == "e:d" { // wpis za inny dzień
		a := b.awFor(st, from)
		if a == nil || !st.HasPeople() {
			b.answer(cq.ID, "Wpisy dodają tylko oznaczone osoby w tej grupie.")
			return
		}
		kb := b.dayPickerKb(st)
		if len(kb) == 1 {
			b.answer(cq.ID, "Wszystkie dni z ostatniego tygodnia są sprzed rozliczenia.")
			return
		}
		*a = await{active: true, step: awDay, actor: from, promptMsg: mid}
		b.answer(cq.ID, "")
		b.edit(chat, mid, "Który dzień? (do "+strconv.Itoa(maxBackDays)+" dni wstecz)", kb)
		return
	}
	if data == "e:x" { // dzień wolny: zwykły wpis w kalendarzu osoby, która kliknęła (każda odpowiada osobno)
		if !st.HasPeople() || !st.IsParticipant(from) {
			b.answer(cq.ID, "Tylko oznaczone osoby w tej grupie.")
			return
		}
		date := b.today()
		custom := false // „Inna data” → wybrany dzień → „Dzień wolny”: wpis na ten dzień
		if a0 := b.aw[awKey{st.GroupID, from}]; a0 != nil && a0.active && a0.step == awType && a0.customDate && a0.promptMsg == mid {
			date, custom = a0.targetDate, true
		}
		if auto := core.FindAutoEntry(st, date, from); auto != nil { // dzień wolny zastępuje własny automat
			st.RemoveEntry(auto.ID)
		}
		if !core.AddOff(st, date, b.Now().Format("15:04"), from, core.NewEntryID(b.Now(), from)) {
			b.answer(cq.ID, "Masz już wpis z tego dnia.")
			return
		}
		b.save(st)
		b.answer(cq.ID, "Ok, dzień wolny.")
		defer b.refreshReminder(st)
		if custom {
			*b.aw[awKey{st.GroupID, from}] = await{}
			b.deleteMsg(chat, mid)
			b.send(chat, "🚫 "+b.name(from)+": dzień wolny ("+date+").", nil)
			return
		}
		b.send(chat, "🚫 "+b.name(from)+": dzień wolny.", nil)
		if mid != b.remind[chat] {
			b.deleteMsg(chat, mid) // pytanie z przycisku „Dodaj wpis” już niepotrzebne
		} else if left := b.missingToday(st, date); left == "" { // wszyscy odpowiedzieli: przyciski pod pytaniem już niepotrzebne
			b.dropReminder(chat)
		}
		return
	}
	if data == "e:r" { // powtórz własny ostatni wpis na dziś
		b.repeatLastEntry(st, from, cq.ID, mid)
		return
	}
	if len(data) == 3 && strings.HasPrefix(data, "e:") {
		b.handleMenuChoice(st, from, data[2], cq.ID, mid)
		return
	}
	if strings.HasPrefix(data, "g:") { // wybór budowy w pytaniu „Dokąd nawigować?”
		b.handleNavCallback(st, cq)
		return
	}
	if strings.HasPrefix(data, "m:") { // przycisk czynności z wiadomości menu: wiadomość znika, czynność zadaje własne pytanie
		b.answer(cq.ID, "")
		b.deleteMsg(chat, mid)
		b.menuAction(st, from, data)
		return
	}
	if strings.HasPrefix(data, "t:") && !strings.HasPrefix(data, "t:s:") { // lista notatek: wykonano, edycja, usuwanie
		b.handleNoteCallback(st, cq)
		return
	}
	if strings.HasPrefix(data, "v:x:") { // usunięcie wydarzenia z listy /plan_dni
		b.handlePlanDelete(st, cq)
		return
	}
	if strings.HasPrefix(data, "z:") || strings.HasPrefix(data, "q:") {
		b.handleSettleCallback(st, cq)
		return
	}
	if len(data) > 2 && strings.HasPrefix(data, "s:") {
		b.answer(cq.ID, "")
		b.deleteMsg(chat, mid) // pytanie o okres znika, zostaje wynik
		b.menuAction(st, from, data)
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
		b.deleteMsg(chat, mid) // „przygotowuję…” niepotrzebne, gdy plik już jest
		return
	}
	if strings.HasPrefix(data, "k:") && len(data) > 4 { // zgoda autora na cofnięcie jego wpisu
		self := data[2] == 'u' // przycisk „↩️ Cofnij” pod zapisanym wpisem (autor cofa własny wpis)
		yes := data[2] == 'y' || self
		eid := data[4:]
		te := st.FindEntry(eid)
		if te == nil {
			b.answer(cq.ID, "Tego wpisu już nie ma.")
			b.edit(chat, mid, "Tego wpisu już nie ma.", nil)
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
		st.RemoveEntry(te.ID)
		b.recalc(st)
		b.save(st)
		if self {
			b.audit("telegram", from, st.GroupID, "cofnięcie wpisu", what+" (przyciskiem pod wpisem)")
			b.edit(chat, mid, "↩️ Cofnięte: "+what+b.balanceLine(st), nil)
			return
		}
		b.audit("telegram", from, st.GroupID, "cofnięcie wpisu", what+" (za zgodą autora)")
		b.edit(chat, mid, "↩️ Cofnięte za zgodą autora: "+what+b.balanceLine(st), nil)
		return
	}
	if strings.HasPrefix(data, "p:") { // wybór uczestników rozliczenia przez admina
		if from != b.cfg.AdminID {
			b.answer(cq.ID, "Tylko administrator wybiera uczestników.")
			return
		}
		arg := data[2:]
		if arg == "r" { // zmiana wyboru: dotychczasowy zostaje, dopóki nie wybrano pierwszej osoby
			b.answer(cq.ID, "")
			b.edit(chat, mid, pickPeopleText, b.pickPeopleKb(st, "p:f:"))
			return
		}
		if strings.HasPrefix(arg, "f:") { // pierwsza osoba nowego wyboru
			st.U1ID, st.U2ID = 0, 0
			arg = arg[2:]
		}
		if pick, err := strconv.ParseInt(arg, 10, 64); err == nil && pick != 0 && pick != st.U1ID && pick != st.U2ID {
			if st.U1ID == 0 {
				st.U1ID = pick
			} else if st.U2ID == 0 {
				st.U2ID = pick
			}
		}
		done := st.U1ID != 0 && (st.U2ID != 0 || arg == "g") // jedna osoba wystarczy: przycisk „Gotowe”
		b.recalc(st)
		b.save(st)
		b.goBg(b.SyncCommands) // menu „/” zależy od liczby oznaczonych osób
		b.refreshKeyboards(false)
		var txt string
		var kb tg.Inline
		switch {
		case st.Settling():
			txt = "✅ Rozliczają się: " + b.name(st.U1ID) + " i " + b.name(st.U2ID) + ".\nPrzypomnienia przychodzą o " + st.PromptTime + " w dni robocze — godzinę i dni zmienisz w panelu: " + b.PanelURL
			kb = tg.Inline{{{Text: "Zmień wybór", Data: "p:r"}}}
		case done:
			txt = "✅ Oznaczona osoba: " + b.name(st.U1ID) + ". Wpisy, budowy i statystyki działają bez rozliczania; bilans włączy się, gdy oznaczysz drugą osobę.\nPrzypomnienia przychodzą o " + st.PromptTime + " w dni robocze — godzinę i dni zmienisz w panelu: " + b.PanelURL
			kb = tg.Inline{{{Text: "Zmień wybór", Data: "p:r"}}}
		default:
			txt = "Kogo oznaczyć? Wybierz jedną osobę (praca bez rozliczania) albo dwie (z rozliczaniem; najpierw pierwszą, potem drugą)."
			if st.U1ID != 0 {
				txt += "\nPierwsza: " + b.name(st.U1ID)
			}
			for _, m := range st.Members {
				if m != st.U1ID {
					kb = append(kb, []tg.Button{{Text: b.name(m), Data: "p:" + strconv.FormatInt(m, 10)}})
				}
			}
			if st.U1ID != 0 {
				kb = append(kb, []tg.Button{{Text: "✅ Gotowe (tylko " + b.name(st.U1ID) + ")", Data: "p:g"}})
			}
		}
		b.answer(cq.ID, "")
		if strings.HasPrefix(data, "p:f:") || done { // klawiatura pod polem wpisywania zależy od liczby oznaczonych osób
			b.sendWithReplyKb(st, "📋 Menu Brygadzisty zaktualizowane.")
		}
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
			b.edit(chat, mid, "Zatwierdziłem wczorajsze wpisy automatyczne. Co wpisać za dziś?", b.menuKb(st))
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
		b.edit(chat, mid, "Poprawiamy wpis z dnia "+pe.Date+" ("+b.name(from)+"). Co wtedy było?", withCancel(b.typeKb(st, pe.Date)))
		return
	}

	if data == "x:y" { // „Wyczyść czat” po potwierdzeniu (tylko administrator)
		if from != b.cfg.AdminID {
			b.answer(cq.ID, "Czat czyści administrator.")
			return
		}
		b.answer(cq.ID, "")
		n := b.clearChat(st)
		b.audit("telegram", from, st.GroupID, "wyczyszczenie czatu", "wiadomości: "+strconv.Itoa(n))
		b.sendTemp(st.GroupID, "🗑 Skasowano wiadomości bota: "+strconv.Itoa(n)+".", tg.Inline{closeRow()})
		return
	}
	if data == "c" { // „Anuluj” / „Zamknij”: wiadomość bota znika, a krok w toku (jeśli to jego pytanie) się kończy
		if a := b.aw[awKey{st.GroupID, from}]; a != nil && a.promptMsg == mid {
			*a = await{}
		}
		if mid == b.remind[chat] {
			delete(b.remind, chat)
		}
		b.answer(cq.ID, "")
		b.deleteMsg(chat, mid)
		return
	}
	a := b.awAny(st, from)
	if a == nil || !a.active || a.promptMsg != mid {
		b.answer(cq.ID, "To pytanie jest nieaktualne.")
		return
	}
	if strings.HasPrefix(data, "v:") {
		b.handlePlanCallback(st, a, cq)
		return
	}
	if strings.HasPrefix(data, "a:") {
		b.handleAddrCallback(st, a, cq)
		return
	}
	if strings.HasPrefix(data, "t:s:") {
		b.handleNoteSiteCallback(st, a, cq)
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
		b.edit(chat, mid, "Wpis za dzień "+d+" ("+b.name(from)+"). Co wtedy było?", withCancel(append(b.typeKb(st, d), []tg.Button{{Text: "🚫 Dzień wolny", Data: "e:x"}})))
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
			b.sendTemp(chat, r, nil)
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
		b.edit(chat, mid, "✅ Dodano budowę: "+s.Name+"\n"+whose+".", tg.Inline{closeRow()})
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
		two := a.typ == core.TypeJoint || a.typ == core.TypeTogether
		if two && a.crewSecond {
			a.crewHost = c
		} else {
			a.crew = c
			if two && st.CrewAsks(st.OtherUser(a.actor)) {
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
