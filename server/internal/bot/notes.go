package bot

import (
	"strconv"
	"strings"

	"brygadzista/internal/core"
	"brygadzista/internal/tg"
)

// Notatnik: notatki przypięte do budów (albo bez budowy). Zapisuje je każda znana osoba w grupie (także spoza pary),
// wszyscy je widzą i mogą oznaczać jako wykonane, zmieniać i usuwać. Logika i limity: core/notes.go (wspólne z panelem).
//
// Przyciski (callback „t:…”): t:s:<budowa> — wybór budowy nowej notatki (w toku), t:l:<budowa>:<strona> — lista,
// t:v/x/y/e:<id>:<budowa>:<strona> — wykonano / usuń (pytanie) / usuń (potwierdzenie) / edytuj, t:b — wybór budowy.
// <budowa> to id budowy, 0 (bez budowy) albo „a” (wszystkie).

const (
	notesPerPage    = 6
	noteListMaxLen  = 300 // dłuższa treść jest na liście skracana (całość w panelu i przy edycji)
	noteSiteButtons = 7
)

func (b *Bot) noteSiteName(st *core.Instance, id uint16) string {
	if id != 0 {
		if s := st.FindSite(id); s != nil {
			return s.Name
		}
	}
	return "bez budowy"
}

// strikeText przekreśla tekst (Telegram nie ma tu formatowania, więc znak łączący U+0336 po każdej literze).
func strikeText(s string) string {
	var sb strings.Builder
	for _, r := range s {
		sb.WriteRune(r)
		if r != ' ' && r != '\n' {
			sb.WriteRune('̶')
		}
	}
	return sb.String()
}

// noteDate — „14.12” z „2026-12-14 20:15”.
func noteDate(at string) string {
	if len(at) < 10 {
		return at
	}
	return at[8:10] + "." + at[5:7]
}

// noteLine — jedna notatka na liście: „1. 14.12 Jan: treść”; wykonana: „✅ 1. …” z przekreślonym tekstem.
func (b *Bot) noteLine(st *core.Instance, n *core.Note, num int, withSite bool) string {
	txt := n.Text
	if r := []rune(txt); len(r) > noteListMaxLen {
		txt = string(r[:noteListMaxLen]) + "…"
	}
	if n.Done {
		txt = strikeText(txt)
	}
	site := ""
	if withSite {
		site = "[" + b.noteSiteName(st, n.SiteID) + "] "
	}
	head := strconv.Itoa(num) + ". " + noteDate(n.At) + " " + b.name(n.By) + ": " + site
	if n.Done {
		head = "✅ " + head
	}
	if n.Edited != "" {
		txt += " (edytowano)"
	}
	return head + txt
}

// noteLogLine — krótki opis notatki do dziennika zmian i ogłoszeń.
func (b *Bot) noteLogLine(st *core.Instance, n *core.Note) string {
	return "(" + b.noteSiteName(st, n.SiteID) + ") " + core.TruncateName(strings.Join(strings.Fields(n.Text), " "), 60) + " — " + b.name(n.By)
}

func noteSiteArg(site int) string {
	if site == core.NoteFilterAll {
		return "a"
	}
	return strconv.Itoa(site)
}

func parseNoteSite(s string) int {
	if s == "a" {
		return core.NoteFilterAll
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < 0 || n > 65535 {
		return 0
	}
	return n
}

// cmdNoteStart rozpoczyna dodawanie notatki (/nowa_notatka): wybór budowy, potem treść.
func (b *Bot) cmdNoteStart(st *core.Instance, uid int64) {
	a := b.awAny(st, uid)
	if a == nil {
		return
	}
	*a = await{active: true, step: awNoteSite, actor: uid}
	sites := recentSites(st, uid) // do budowy notatkę dodaje tylko jej właściciel
	if len(sites) == 0 {
		a.step, a.noteSite = awNoteText, 0
		a.promptMsg = b.send(st.GroupID, "🗒 Napisz notatkę"+b.replyHint(), tg.Inline{{{Text: "Anuluj", Data: "c"}}})
		return
	}
	kb := tg.Inline{{{Text: "Bez budowy", Data: "t:s:0"}}}
	for i, s := range sites {
		if i >= noteSiteButtons {
			break
		}
		label := s.Name
		if s.Shared {
			label = "🤝 " + label
		}
		kb = append(kb, []tg.Button{{Text: label, Data: "t:s:" + strconv.Itoa(int(s.ID))}})
	}
	kb = append(kb, []tg.Button{{Text: "Anuluj", Data: "c"}})
	a.promptMsg = b.send(st.GroupID, "🗒 Do której budowy?", kb)
}

// recentSites — budowy widoczne w grupie od ostatnio używanej; owner ≠ 0: tylko budowy tej osoby (do których dodaje notatki).
func recentSites(st *core.Instance, owner int64) []core.Site {
	var sites []core.Site
	for _, s := range st.VisibleSites() {
		if owner == 0 || st.IsSiteOwner(&s, owner) {
			sites = append(sites, s)
		}
	}
	for i := 1; i < len(sites); i++ { // sortowanie przez wstawianie: stabilne, listy są krótkie
		for j := i; j > 0 && sites[j].LastSeq > sites[j-1].LastSeq; j-- {
			sites[j], sites[j-1] = sites[j-1], sites[j]
		}
	}
	return sites
}

// handleNoteText obsługuje tekst wpisany w krokach notatnika; zwraca true, gdy tekst został zużyty.
func (b *Bot) handleNoteText(st *core.Instance, a *await, text string) bool {
	switch a.step {
	case awNoteText:
		actor, site, pid := a.actor, a.noteSite, a.promptMsg
		n, msg := st.AddNote(site, text, actor, b.Now())
		if n == nil {
			if strings.Contains(msg, "pełny") || strings.Contains(msg, "Nie znam") {
				*a = await{}
				b.send(st.GroupID, msg, nil)
				return true
			}
			b.sendTemp(st.GroupID, msg+" Spróbuj jeszcze raz.", nil)
			return true
		}
		*a = await{}
		b.save(st)
		b.audit("telegram", actor, st.GroupID, "notatnik", "dodano: "+b.noteLogLine(st, n))
		b.edit(st.GroupID, pid, "✅ Zapisano notatkę (budowa: "+b.noteSiteName(st, n.SiteID)+"):\n"+n.Text, nil)
		return true
	case awNoteEdit:
		actor, id, pid := a.actor, a.noteID, a.promptMsg
		old := st.FindNote(id)
		if old == nil {
			*a = await{}
			b.sendTemp(st.GroupID, "Ta notatka już nie istnieje.", nil)
			return true
		}
		if !st.CanEditNote(old, actor) {
			*a = await{}
			b.sendTemp(st.GroupID, "Notatkę zmienia tylko właściciel budowy.", nil)
			return true
		}
		if msg := st.UpdateNote(id, old.SiteID, text, b.Now()); msg != "" {
			b.sendTemp(st.GroupID, msg+" Napisz jeszcze raz albo /anuluj.", nil)
			return true
		}
		*a = await{}
		b.save(st)
		b.audit("telegram", actor, st.GroupID, "notatnik", "zmieniono: "+b.noteLogLine(st, st.FindNote(id)))
		b.edit(st.GroupID, pid, "✅ Zmieniono notatkę (budowa: "+b.noteSiteName(st, old.SiteID)+"):\n"+st.FindNote(id).Text, nil)
		return true
	}
	return false
}

// handleNoteSiteCallback — wybór budowy przy dodawaniu notatki (t:s:<budowa>, krok w toku).
func (b *Bot) handleNoteSiteCallback(st *core.Instance, a *await, cq *tg.CallbackQuery) {
	if !strings.HasPrefix(cq.Data, "t:s:") || a.step != awNoteSite {
		b.answer(cq.ID, "")
		return
	}
	site := parseNoteSite(cq.Data[4:])
	if site != 0 && st.FindSite(uint16(site)) == nil {
		b.answer(cq.ID, "Nie ma takiej budowy.")
		return
	}
	if site != 0 && !st.IsSiteOwner(st.FindSite(uint16(site)), cq.From.ID) {
		b.answer(cq.ID, "Notatki do budowy dodaje tylko jej właściciel.")
		return
	}
	a.noteSite, a.step = uint16(site), awNoteText
	b.answer(cq.ID, "")
	b.prompt(st, a, "🗒 Budowa: "+b.noteSiteName(st, a.noteSite)+".\nNapisz notatkę"+b.replyHint(), tg.Inline{{{Text: "Anuluj", Data: "c"}}})
}

// cmdNotebook pokazuje od razu notatki ze wszystkich budów (/notatnik).
func (b *Bot) cmdNotebook(st *core.Instance, viewer int64) {
	text, kb := b.notebookList(st, core.NoteFilterAll, 0, viewer)
	b.send(st.GroupID, text, kb)
}

func (b *Bot) notebookChooser(st *core.Instance, viewer int64) (string, tg.Inline) {
	total := st.NoteCount(core.NoteFilterAll, viewer)
	if total == 0 {
		return "🗒 Notatnik jest pusty. Dodasz notatkę przyciskiem 🏗 Budowy → ➕ Dodaj notatkę albo komendą /nowa_notatka.", nil
	}
	kb := tg.Inline{{{Text: "Wszystkie (" + strconv.Itoa(total) + ")", Data: "t:l:a:0"}}}
	if n := st.NoteCount(0, viewer); n > 0 {
		kb = append(kb, []tg.Button{{Text: "Bez budowy (" + strconv.Itoa(n) + ")", Data: "t:l:0:0"}})
	}
	for _, s := range recentSites(st, 0) {
		if n := st.NoteCount(int(s.ID), viewer); n > 0 {
			kb = append(kb, []tg.Button{{Text: s.Name + " (" + strconv.Itoa(n) + ")", Data: "t:l:" + strconv.Itoa(int(s.ID)) + ":0"}})
		}
	}
	return "🗒 Notatnik — której budowy?", kb
}

// notebookList składa listę notatek budowy (strona od 0) z przyciskami czynności.
func (b *Bot) notebookList(st *core.Instance, site, page int, viewer int64) (string, tg.Inline) {
	notes := st.NotesOf(site, viewer)
	if len(notes) == 0 {
		text, kb := b.notebookChooser(st, viewer)
		return text, kb
	}
	pages := (len(notes) + notesPerPage - 1) / notesPerPage
	page = max(0, min(page, pages-1))
	title := "wszystkie budowy"
	if site != core.NoteFilterAll {
		title = b.noteSiteName(st, uint16(site))
	}
	t := "🗒 Notatnik — " + title + " (" + strconv.Itoa(len(notes)) + ")"
	if pages > 1 {
		t += ", strona " + strconv.Itoa(page+1) + "/" + strconv.Itoa(pages)
	}
	var kb tg.Inline
	arg := noteSiteArg(site)
	for i := page * notesPerPage; i < len(notes) && i < (page+1)*notesPerPage; i++ {
		n := &notes[i]
		num := i - page*notesPerPage + 1
		t += "\n" + b.noteLine(st, n, num, site == core.NoteFilterAll)
		id := strconv.Itoa(int(n.ID))
		tail := ":" + arg + ":" + strconv.Itoa(page)
		doneLabel := "✅ " + strconv.Itoa(num)
		if n.Done {
			doneLabel = "↩️ " + strconv.Itoa(num)
		}
		kb = append(kb, []tg.Button{
			{Text: doneLabel, Data: "t:v:" + id + tail},
			{Text: "✏️ " + strconv.Itoa(num), Data: "t:e:" + id + tail},
			{Text: "🗑 " + strconv.Itoa(num), Data: "t:x:" + id + tail},
		})
	}
	var nav []tg.Button
	if page > 0 {
		nav = append(nav, tg.Button{Text: "◀ Nowsze", Data: "t:l:" + arg + ":" + strconv.Itoa(page-1)})
	}
	if page < pages-1 {
		nav = append(nav, tg.Button{Text: "Starsze ▶", Data: "t:l:" + arg + ":" + strconv.Itoa(page+1)})
	}
	if len(nav) > 0 {
		kb = append(kb, nav)
	}
	kb = append(kb, []tg.Button{{Text: "🔎 Wybierz budowę", Data: "t:b"}})
	return t + "\n\n✅ wykonano / cofnij · ✏️ edytuj · 🗑 usuń", kb
}

// handleNoteCallback obsługuje przyciski listy notatek (t:l, t:v, t:x, t:y, t:e, t:b); dostępne dla każdej osoby w grupie.
func (b *Bot) handleNoteCallback(st *core.Instance, cq *tg.CallbackQuery) {
	chat, mid, from := cq.Message.Chat.ID, cq.Message.MessageID, cq.From.ID
	parts := strings.Split(cq.Data, ":") // t, akcja, [id], budowa, strona  albo  t, l, budowa, strona
	if len(parts) < 2 {
		b.answer(cq.ID, "")
		return
	}
	show := func(site, page int) {
		text, kb := b.notebookList(st, site, page, from)
		b.edit(chat, mid, text, kb)
	}
	switch parts[1] {
	case "b":
		text, kb := b.notebookChooser(st, from)
		b.edit(chat, mid, text, kb)
		b.answer(cq.ID, "")
	case "l":
		if len(parts) < 4 {
			b.answer(cq.ID, "")
			return
		}
		page, _ := strconv.Atoi(parts[3])
		show(parseNoteSite(parts[2]), page)
		b.answer(cq.ID, "")
	case "v", "x", "y", "e":
		if len(parts) < 5 {
			b.answer(cq.ID, "")
			return
		}
		id, _ := strconv.Atoi(parts[2])
		site, page := parseNoteSite(parts[3]), 0
		page, _ = strconv.Atoi(parts[4])
		n := st.FindNote(uint32(id))
		if n == nil {
			b.answer(cq.ID, "Ta notatka już nie istnieje.")
			show(site, page)
			return
		}
		if !st.CanEditNote(n, from) {
			b.answer(cq.ID, "Notatkę zmienia tylko właściciel budowy.")
			return
		}
		tail := ":" + parts[3] + ":" + parts[4]
		switch parts[1] {
		case "v":
			done := !n.Done
			st.SetNoteDone(n.ID, done, from, b.Now())
			b.save(st)
			act := "wykonano: "
			if !done {
				act = "cofnięto wykonanie: "
			}
			b.audit("telegram", from, st.GroupID, "notatnik", act+b.noteLogLine(st, n))
			b.answer(cq.ID, "")
			show(site, page)
		case "x":
			b.answer(cq.ID, "")
			txt := n.Text
			if r := []rune(txt); len(r) > noteListMaxLen {
				txt = string(r[:noteListMaxLen]) + "…"
			}
			b.edit(chat, mid, "🗑 Usunąć notatkę?\n"+b.noteSiteName(st, n.SiteID)+" — "+b.name(n.By)+": "+txt,
				tg.Inline{{{Text: "🗑 Usuń", Data: "t:y:" + parts[2] + tail}, {Text: "Anuluj", Data: "t:l:" + parts[3] + ":" + parts[4]}}})
		case "y":
			line := b.noteLogLine(st, n)
			st.DeleteNote(n.ID)
			b.save(st)
			b.audit("telegram", from, st.GroupID, "notatnik", "usunięto: "+line)
			b.answer(cq.ID, "Usunięto.")
			show(site, page)
		case "e":
			a := b.awAny(st, from)
			if a == nil {
				b.answer(cq.ID, "")
				return
			}
			*a = await{active: true, step: awNoteEdit, actor: from, noteID: n.ID}
			b.answer(cq.ID, "")
			a.promptMsg = b.send(st.GroupID, "✏️ Nowa treść notatki"+b.replyHint()+"\nObecna: "+n.Text, tg.Inline{{{Text: "Anuluj", Data: "c"}}})
		}
	default:
		b.answer(cq.ID, "")
	}
}

// noteSiteSuffix — dopisek „🗒 3” przy budowie na liście budów (pusty, gdy nie ma notatek).
func noteSiteSuffix(st *core.Instance, id uint16) string {
	if n := st.NoteCount(int(id), 0); n > 0 {
		return " 🗒 " + strconv.Itoa(n)
	}
	return ""
}
