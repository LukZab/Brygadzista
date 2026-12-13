package bot

import (
	"strconv"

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

func (b *Bot) typeKb() tg.Inline {
	return tg.Inline{
		{{Text: "👥 Razem", Data: "e:s"}, {Text: "🔧 Sam, dla …", Data: "e:o"}},
		{{Text: "🤝 Wspólna budowa", Data: "e:j"}},
	}
}

// menuKb — wybór typu wpisu za dziś oraz przycisk wyboru innego dnia.
func (b *Bot) menuKb() tg.Inline {
	return append(b.typeKb(), []tg.Button{{Text: "🔁 Jak ostatnio", Data: "e:r"}, {Text: "📅 Inny dzień", Data: "e:d"}})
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

// reminderKb — menu z przypomnienia: jak zwykłe menu plus „Dziś bez pracy” (wyłącza dalsze przypomnienia i wpis automatyczny na dziś).
func (b *Bot) reminderKb() tg.Inline {
	return append(b.menuKb(), []tg.Button{{Text: "🚫 Dziś bez pracy", Data: "e:x"}})
}

func (b *Bot) sendReminder(st *core.Instance, text string) {
	b.send(st.GroupID, text, b.reminderKb())
}

func (b *Bot) sendMenu(st *core.Instance, text string) {
	b.send(st.GroupID, text, b.menuKb())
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
	if a.typ == core.TypeTogether {
		return st.OtherUser(a.target)
	}
	if a.typ == core.TypeJoint && a.crewSecond {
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
	b.prompt(st, a, b.name(a.actor)+", dla kogo dziś pracowaliście?", kb)
}

// showForWhomPrompt — „Sam, dla …”: dla siebie (solo) albo dla drugiej osoby.
func (b *Bot) showForWhomPrompt(st *core.Instance, a *await) {
	a.step = awForWhom
	other := st.OtherUser(a.actor)
	kb := tg.Inline{
		{{Text: "👤 Siebie (solo)", Data: "o:s"}, {Text: "🔧 " + b.name(other), Data: "o:o"}},
		{{Text: "Anuluj", Data: "c"}},
	}
	b.prompt(st, a, b.name(a.actor)+", dla kogo pracowałeś(-aś) sam(a)?", kb)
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
	if a.typ == core.TypeJoint && !st.CrewAsks(a.actor) && st.CrewAsks(st.OtherUser(a.actor)) {
		a.crewSecond = true // autor bez pytania o ekipę — od razu druga osoba
	}
	if st.CrewAsks(crewOwner(st, a)) {
		if a.typ == core.TypeTogether {
			a.crewHost = b.crewDefault(st, a.target) // ekipa gospodarza: tylko statystyki
		}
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
	b.prompt(st, a, "👷 Ilu pracowników dodatkowo pracowało dziś z: "+b.name(who)+"?", kb)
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
	return " (jako odpowiedź na tę wiadomość)."
}
