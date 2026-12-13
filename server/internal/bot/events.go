package bot

import (
	"log"
	"sort"
	"strconv"
	"strings"

	"brygadzista/internal/core"
	"brygadzista/internal/tg"
)

// „Zaplanuj dzień”: wydarzenia wpisane z wyprzedzeniem; bot przypomina o nich 3 dni robocze i 1 dzień przed,
// o godzinie wieczornego pytania. Daty przypomnień liczy core.ReminderDates (to samo źródło dla bota i panelu).

const planDayButtons = 7 // tyle najbliższych dni jako przyciski przy wyborze daty

func (b *Bot) eventSiteName(st *core.Instance, e *core.Event) string {
	if e.SiteID == 0 {
		return ""
	}
	if s := st.FindSite(e.SiteID); s != nil {
		return s.Name
	}
	return ""
}

// eventWho — kogo dotyczy wydarzenie.
func (b *Bot) eventWho(e *core.Event) string {
	if e.CreatedBy == 0 {
		return "wszystkich"
	}
	return b.name(e.CreatedBy)
}

// eventLine — jedna linia opisu wydarzenia: „pon. 14.12.2026 — odbiór (budowa Hala X)”.
func (b *Bot) eventLine(st *core.Instance, e *core.Event) string {
	t := core.PlDate(e.Date) + " — " + e.Title
	if s := b.eventSiteName(st, e); s != "" {
		t += " (budowa: " + s + ")"
	}
	return t + " — dotyczy: " + b.eventWho(e)
}

// cmdPlanStart rozpoczyna dodawanie wydarzenia (/zaplanuj_dzien).
func (b *Bot) cmdPlanStart(st *core.Instance, uid int64) {
	a := b.awAny(st, uid)
	if a == nil {
		return
	}
	*a = await{active: true, step: awEventDate, actor: uid}
	var kb tg.Inline
	wd := [...]string{"niedz.", "pon.", "wt.", "śr.", "czw.", "pt.", "sob."}
	var row []tg.Button
	for i := 1; i <= planDayButtons; i++ {
		d := b.Now().AddDate(0, 0, i)
		ds := d.Format("2006-01-02")
		row = append(row, tg.Button{Text: wd[d.Weekday()] + " " + d.Format("02.01"), Data: "v:d:" + ds})
		if len(row) == 2 {
			kb = append(kb, row)
			row = nil
		}
	}
	if len(row) > 0 {
		kb = append(kb, row)
	}
	kb = append(kb, []tg.Button{{Text: "Anuluj", Data: "c"}})
	a.promptMsg = b.send(st.GroupID, "📅 "+b.name(uid)+", na który dzień planujemy? Wybierz dzień albo napisz datę (np. 18.12 lub 18.12.2026)"+b.replyHint(), kb)
}

// planTitlePrompt — pytanie o nazwę wydarzenia po wybraniu daty.
func (b *Bot) planTitlePrompt(st *core.Instance, a *await) {
	a.step = awEventTitle
	d3, d1 := core.ReminderDates(st, a.targetDate)
	txt := "📅 " + core.PlDate(a.targetDate) + ".\nNapisz, co planujecie (np. odbiór budowy u Kowalskich)."
	if d3 != "" || d1 != "" {
		var days []string
		for _, d := range []string{d3, d1} {
			if d != "" {
				days = append(days, core.PlDate(d))
			}
		}
		txt += "\nPrzypomnę o " + st.EventHM() + ": " + strings.Join(days, " i ") + "."
	}
	b.prompt(st, a, txt, tg.Inline{{{Text: "Anuluj", Data: "c"}}})
}

// planWhoPrompt — czyj dzień: ja, druga osoba z pary (jeśli to osoba rozliczana), dowolna znana osoba albo wszyscy.
func (b *Bot) planWhoPrompt(st *core.Instance, a *await) {
	a.step = awEventWho
	kb := tg.Inline{{{Text: "👤 Ja (" + b.name(a.actor) + ")", Data: "v:w:" + strconv.FormatInt(a.actor, 10)}}}
	seen := map[int64]bool{a.actor: true}
	for _, u := range append([]int64{st.U1ID, st.U2ID}, st.Members...) {
		if u == 0 || u == b.botID || seen[u] || len(seen) >= 7 {
			continue
		}
		seen[u] = true
		kb = append(kb, []tg.Button{{Text: "👤 " + b.name(u), Data: "v:w:" + strconv.FormatInt(u, 10)}})
	}
	kb = append(kb, []tg.Button{{Text: "👥 Wszyscy", Data: "v:w:0"}}, []tg.Button{{Text: "Anuluj", Data: "c"}})
	b.prompt(st, a, "„"+a.eventTitle+"” ("+core.PlDate(a.targetDate)+") — czyj to dzień? Przypomnienie powie, kogo dotyczy.", kb)
}

// planSitePrompt — opcjonalny wybór budowy (ostatnio używane); bez żadnej budowy pytanie jest pomijane.
func (b *Bot) planSitePrompt(st *core.Instance, a *await) {
	sites := append([]core.Site(nil), st.Sites...)
	if len(sites) == 0 {
		b.finishEvent(st, a, 0)
		return
	}
	sort.SliceStable(sites, func(i, j int) bool { return sites[i].LastSeq > sites[j].LastSeq })
	a.step = awEventSite
	kb := tg.Inline{{{Text: "Bez budowy", Data: "v:s:0"}}}
	for i, s := range sites {
		if i >= 6 {
			break
		}
		label := s.Name
		if s.Shared {
			label = "🤝 " + label
		}
		kb = append(kb, []tg.Button{{Text: label, Data: "v:s:" + strconv.Itoa(int(s.ID))}})
	}
	kb = append(kb, []tg.Button{{Text: "Anuluj", Data: "c"}})
	b.prompt(st, a, "„"+a.eventTitle+"” ("+core.PlDate(a.targetDate)+") — przypiąć do budowy?", kb)
}

// finishEvent zapisuje wydarzenie i potwierdza w grupie.
func (b *Bot) finishEvent(st *core.Instance, a *await, siteID uint16) {
	date, title, who, person, pid := a.targetDate, a.eventTitle, a.actor, a.eventPerson, a.promptMsg
	*a = await{}
	e, msg := st.AddEvent(date, title, siteID, person, b.Now())
	if msg != "" {
		b.edit(st.GroupID, pid, msg, nil)
		return
	}
	b.save(st)
	b.audit("telegram", who, st.GroupID, "plan dnia", "dodano: "+b.eventLine(st, e))
	b.edit(st.GroupID, pid, "✅ Zaplanowano: "+b.eventLine(st, e)+" (dodał(a): "+b.name(who)+")\n"+core.ReminderPlanText(st, e, b.today())+"\nListę zobaczysz i zmienisz w /plan_dni oraz w panelu.", nil)
}

// handlePlanText obsługuje tekst wpisany w krokach „Zaplanuj dzień”; zwraca true, gdy tekst został zużyty.
func (b *Bot) handlePlanText(st *core.Instance, a *await, text string) bool {
	switch a.step {
	case awEventDate:
		d, err := core.ParsePlanDate(text, b.today())
		if err != nil {
			b.sendTemp(st.GroupID, "Nie rozumiem daty „"+strings.TrimSpace(text)+"”. Napisz np. 18.12 albo 18.12.2026 (albo /anuluj).", nil)
			return true
		}
		if msg := core.ValidateEventDate(d, b.today()); msg != "" {
			b.sendTemp(st.GroupID, msg+" Napisz inną datę albo /anuluj.", nil)
			return true
		}
		a.targetDate = d
		b.planTitlePrompt(st, a)
		return true
	case awEventTitle:
		t := core.TruncateName(strings.TrimSpace(text), core.MaxEventTitle)
		if core.NormalizeName(t) == "" {
			b.sendTemp(st.GroupID, "Napisz nazwę wydarzenia albo /anuluj.", nil)
			return true
		}
		a.eventTitle = t
		b.planWhoPrompt(st, a)
		return true
	}
	return false
}

// handlePlanCallback obsługuje przyciski „Zaplanuj dzień” w toku (v:d:, v:s:) — gdy a jest aktywne dla tej wiadomości.
func (b *Bot) handlePlanCallback(st *core.Instance, a *await, cq *tg.CallbackQuery) {
	data := cq.Data
	switch {
	case strings.HasPrefix(data, "v:d:") && a.step == awEventDate:
		d := data[4:]
		if msg := core.ValidateEventDate(d, b.today()); msg != "" {
			b.answer(cq.ID, msg)
			return
		}
		a.targetDate = d
		b.answer(cq.ID, "")
		b.planTitlePrompt(st, a)
	case strings.HasPrefix(data, "v:w:") && a.step == awEventWho:
		who, _ := strconv.ParseInt(data[4:], 10, 64)
		if who != 0 && !st.KnowsPerson(who) && who != a.actor {
			b.answer(cq.ID, "Nie znam tej osoby.")
			return
		}
		a.eventPerson = who
		b.answer(cq.ID, "")
		b.planSitePrompt(st, a)
	case strings.HasPrefix(data, "v:s:") && a.step == awEventSite:
		n, _ := strconv.Atoi(data[4:])
		b.answer(cq.ID, "")
		b.finishEvent(st, a, uint16(max(0, min(n, 65535))))
	default:
		b.answer(cq.ID, "")
	}
}

// cmdPlanList pokazuje nadchodzące wydarzenia z przyciskami usuwania (/plan_dni).
func (b *Bot) cmdPlanList(st *core.Instance) {
	ev := st.UpcomingEvents(b.today())
	if len(ev) == 0 {
		b.send(st.GroupID, "📅 Plan dni jest pusty. Dodasz wydarzenie komendą /zaplanuj_dzien (przycisk 📝 Wpisy → 📅 Zaplanuj dzień).", nil)
		return
	}
	t := "📅 Plan dni — nadchodzące wydarzenia:"
	var kb tg.Inline
	for i := range ev {
		if i >= 15 {
			t += "\n…i " + strconv.Itoa(len(ev)-i) + " kolejnych (całość w panelu)."
			break
		}
		e := &ev[i]
		t += "\n• " + b.eventLine(st, e)
		label := "🗑 " + e.Date[8:] + "." + e.Date[5:7] + " " + core.TruncateName(e.Title, 30)
		kb = append(kb, []tg.Button{{Text: label, Data: "v:x:" + strconv.Itoa(int(e.ID))}})
	}
	b.send(st.GroupID, t+"\n\nPrzycisk 🗑 usuwa wydarzenie.", kb)
}

// handlePlanDelete — przycisk „🗑” z listy wydarzeń (dostępny dla osób uprawnionych w grupie).
func (b *Bot) handlePlanDelete(st *core.Instance, cq *tg.CallbackQuery) {
	id, _ := strconv.Atoi(cq.Data[4:])
	e := st.FindEvent(uint32(id))
	if e == nil {
		b.answer(cq.ID, "To wydarzenie już nie istnieje.")
		return
	}
	line := b.eventLine(st, e)
	st.DeleteEvent(e.ID)
	b.save(st)
	b.audit("telegram", cq.From.ID, st.GroupID, "plan dnia", "usunięto: "+line)
	b.answer(cq.ID, "Usunięto.")
	b.send(st.GroupID, "🗑 "+b.name(cq.From.ID)+" usunął(-ęła) z planu: "+line, nil)
}

// sendEventReminders wysyła przypomnienia o wydarzeniach przypadające na dziś. Wywoływać z zablokowanym b.mu,
// po godzinie pytania wieczornego, także w dni wolne (przypomnienie „1 dzień przed” bywa w niedzielę lub święto).
func (b *Bot) sendEventReminders(st *core.Instance, today string) {
	due := st.DueReminders(today)
	if len(due) == 0 {
		return
	}
	changed := false
	for _, r := range due {
		when := "za 3 dni robocze"
		if r.Days == 1 {
			when = "jutro"
		}
		// Przypomnienie uznajemy za wysłane dopiero po udanej wysyłce — przy błędzie Telegrama próbujemy przy następnym sprawdzeniu.
		if b.send(st.GroupID, "📅 Przypomnienie — "+when+":\n"+b.eventLine(st, r.Event), nil) > 0 {
			r.MarkReminded()
			changed = true
		} else {
			log.Println("plan dni: nie udało się wysłać przypomnienia o wydarzeniu", r.Event.ID, "— ponowię przy następnym sprawdzeniu")
		}
	}
	if changed {
		b.save(st)
	}
}

// eventsDayNote — wiersz „Dziś w planie” do wieczornego pytania (pusty, gdy nic nie zaplanowano na dziś).
func (b *Bot) eventsDayNote(st *core.Instance, today string) string {
	var lines []string
	for i := range st.Events {
		if st.Events[i].Date == today {
			lines = append(lines, "• "+st.Events[i].Title)
		}
	}
	if len(lines) == 0 {
		return ""
	}
	return "\n📅 Dziś w planie:\n" + strings.Join(lines, "\n")
}

// planOnly — czy osoba spoza pary i administratora może to wysłać: planowanie dnia i notatnik są dla każdej osoby w grupie.
func planOnly(kind int, cmd, data string, callback bool) bool {
	if callback {
		return data == "c" || strings.HasPrefix(data, "v:") || strings.HasPrefix(data, "t:") ||
			data == "m:zaplanuj_dzien" || data == "m:plan_dni" || data == "m:notatnik" || data == "m:nowa_notatka"
	}
	return kind == 1 && (cmd == "/zaplanuj_dzien" || cmd == "/plan_dni" || cmd == "/nowa_notatka" || cmd == "/notatnik" || cmd == "/anuluj")
}
