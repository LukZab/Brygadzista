package bot

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"brygadzista/internal/core"
	"brygadzista/internal/sysupdate"
	"brygadzista/internal/tg"
)

func (b *Bot) handleGroupCommand(st *core.Instance, uid int64, cmd, arg string) {
	// Każda odpowiedź na komendę bez własnych przycisków dostaje „✖ Zamknij” (kasuje wiadomość z czatu).
	prev := b.closeChat
	b.closeChat = st.GroupID
	defer func() { b.closeChat = prev }()
	participant := st.IsParticipant(uid)
	admin := uid == b.cfg.AdminID

	switch cmd {
	case "/pomoc", "/start":
		b.sendHelp(st)
		return
	case "/menu":
		b.sendWithReplyKb(st, "📋 Menu Brygadzisty")
		return
	case "/nowa_budowa":
		a := b.awFor(st, uid)
		if a == nil {
			b.sendTemp(st.GroupID, "Tylko oznaczone osoby.", nil)
			return
		}
		*a = await{active: true, step: awNewSite, actor: uid}
		a.promptMsg = b.send(st.GroupID, "Nazwa nowej budowy?"+b.replyHint(), tg.Inline{{{Text: "Anuluj", Data: "c"}}})
		return
	case "/odswiez_dane":
		if !admin {
			b.sendTemp(st.GroupID, "Odświeżanie danych zleca administrator.", nil)
			return
		}
		b.sendTemp(st.GroupID, "Odświeżam grupy, osoby i zdjęcia z Telegramu…", nil)
		go b.RefreshAll()
		return
	case "/wyczysc_czat":
		if !admin {
			b.sendTemp(st.GroupID, "Czat czyści administrator.", nil)
			return
		}
		n := len(b.chatClearIDs(st))
		if n == 0 {
			b.sendTemp(st.GroupID, "Nie pamiętam żadnych wiadomości bota do skasowania.", nil)
			return
		}
		b.send(st.GroupID, "🗑 Skasować "+strconv.Itoa(n)+" wiadomości?",
			tg.Inline{{{Text: "🗑 Skasuj (" + strconv.Itoa(n) + ")", Data: "x:y"}}, {{Text: "Anuluj", Data: "c"}}})
		return
	case "/wybierz_osoby":
		if !admin {
			b.sendTemp(st.GroupID, "Uczestników rozliczenia wybiera administrator.", nil)
			return
		}
		if len(st.Members) < 1 {
			b.sendTemp(st.GroupID, "Nie widzę jeszcze nikogo. Niech każda osoba z tej grupy napisze tu cokolwiek (np. /id), żebym ją poznał, i spróbuj ponownie.", nil)
			return
		}
		if st.HasPeople() { // nic nie zmieniamy, dopóki administrator nie wybierze pierwszej osoby
			cur := b.name(st.U1ID)
			if st.Settling() {
				cur += " i " + b.name(st.U2ID)
			}
			b.send(st.GroupID, "Oznaczone: "+cur+".", tg.Inline{{{Text: "Zmień wybór", Data: "p:r"}}, closeRow()})
			return
		}
		b.send(st.GroupID, pickPeopleText, b.pickPeopleKb(st, "p:"))
		return
	}

	if !st.HasPeople() {
		switch cmd {
		case "/bilans", "/rozlicz", "/nowy_wpis", "/ostatni_wpis", "/cofnij_wpis", "/usun_historie", "/eksport_wpisow", "/statystyki", "/menu_bilans", "/menu_statystyki", "/menu_budowy":
			b.sendTemp(st.GroupID, "Nie wiem jeszcze, kogo oznaczyć. Widzę tu: "+b.membersText(st)+".\nAdministrator może oznaczyć jedną lub dwie osoby komendą /wybierz_osoby albo w panelu: "+b.PanelURL, nil)
			return
		}
	}
	if !st.Settling() {
		switch cmd {
		case "/bilans", "/rozlicz", "/bilans_poczatkowy", "/menu_bilans":
			b.sendTemp(st.GroupID, "Rozliczanie włączy się, gdy administrator oznaczy drugą osobę (/wybierz_osoby albo panel: "+b.PanelURL+"). Do tego czasu działają wpisy, budowy i statystyki bez bilansu.", nil)
			return
		}
	}

	switch cmd {
	case "/nowy_wpis":
		if !participant {
			b.sendTemp(st.GroupID, "Tylko oznaczone osoby.", nil)
			return
		}
		b.sendMenu(st, "Co wpisać za dziś?")
	case "/zaplanuj_dzien":
		b.cmdPlanStart(st, uid)
	case "/plan_dni":
		b.cmdPlanList(st)
	case "/nawiguj":
		b.cmdNavigate(st)
	case "/edytuj_adres":
		b.cmdAddrStart(st, uid)
	case "/nowa_notatka":
		b.cmdNoteStart(st, uid)
	case "/notatnik":
		b.cmdNotebook(st, uid)
	case "/menu_bilans": // przycisk „📊 Bilans”: stan i czynności w jednej wiadomości inline
		if !participant {
			b.sendTemp(st.GroupID, "Tylko oznaczone osoby.", nil)
			return
		}
		var kb tg.Inline
		if st.Balance != 0 { // bilans wyrównany: nie ma czego rozliczać
			kb = append(kb, []tg.Button{{Text: "💸 Rozlicz dni", Data: "m:rozlicz_dni"}, {Text: "0️⃣ Wyzeruj bilans", Data: "m:rozlicz"}})
		}
		b.sendTemp(st.GroupID, "📊 "+b.groupLabel(st)+"\nBilans: "+b.balanceText(st)+"\nLiczony od: "+st.CycleStartDate+b.lastSettleLine(st), append(kb, closeRow()))
	case "/menu_statystyki":
		b.sendTemp(st.GroupID, "Za jaki okres pokazać statystyki?", statsPeriodKb())
	case "/menu_budowy":
		text, kb := sitesPanel()
		b.sendTemp(st.GroupID, text, kb)
	case "/wiecej":
		text, kb := morePanel(st)
		b.sendTemp(st.GroupID, text, kb)
	case "/bilans":
		b.send(st.GroupID, "📊 "+b.groupLabel(st)+"\nBilans: "+b.balanceText(st)+"\nLiczony od: "+st.CycleStartDate+b.lastSettleLine(st), nil)
	case "/statystyki":
		var from, label string
		if days, err := strconv.Atoi(strings.TrimSpace(arg)); err == nil && days > 0 && days <= 3660 {
			from, label = b.Now().AddDate(0, 0, -days).Format("2006-01-02"), "ostatnie "+core.PlDays(days)
		} else if code := statsPeriodCode(arg); code != "" {
			from, label = b.statsPeriod(code)
		} else {
			b.sendTemp(st.GroupID, "Za jaki okres pokazać statystyki?", statsPeriodKb())
			return
		}
		b.send(st.GroupID, b.statsText(st, from, b.today(), label), nil)
	case "/bilans_poczatkowy":
		if !admin {
			b.sendTemp(st.GroupID, "Bilans początkowy ustawia administrator.", nil)
			return
		}
		a := strings.TrimSpace(arg)
		n, err := strconv.Atoi(strings.TrimPrefix(a, "+"))
		if err != nil {
			b.send(st.GroupID, fmt.Sprintf("Bilans początkowy: %d (aktualny bilans: %s).\nUstaw: /bilans_poczatkowy LICZBA — dodatnia: %s ma do odpracowania tyle dni dla %s, ujemna: odwrotnie.",
				st.InitialBalance, b.balanceText(st), b.name(st.U1ID), b.name(st.U2ID)), nil)
			return
		}
		st.InitialBalance = max(-999, min(999, n))
		b.recalc(st)
		b.save(st)
		b.send(st.GroupID, fmt.Sprintf("Ustawiono bilans początkowy: %d.\nBilans: %s", st.InitialBalance, b.balanceText(st)), nil)
	case "/lista_budow":
		t := "🏗 Budowy"
		owners := []int64{0} // 0 = budowy wspólne; osoby tylko wybrane (gdy ich nie ma, nie powtarzamy sekcji wspólnych)
		for _, o := range st.Participants() {
			owners = append(owners, o)
		}
		if st.HasPeople() && !st.Settling() { // jedna osoba: jedna lista, bez podziału na właścicieli i budowy wspólne
			owners = []int64{-1}
		}
		for _, o := range owners {
			switch {
			case o == -1:
				t += "\n"
			case o == 0:
				t += "\n\n🤝 Wspólne:"
			default:
				t += "\n\n" + b.name(o) + ":"
			}
			any := false
			for _, s := range st.VisibleSites() {
				if o == -1 || (o == 0 && s.Shared) || (o > 0 && !s.Shared && s.OwnerID == o) {
					t += "\n• " + s.Name + noteSiteSuffix(st, s.ID)
					any = true
				}
			}
			if !any {
				t += "\n(brak)"
			}
		}
		if !st.HasPeople() {
			t += "\n\n(Budowy poszczególnych osób pojawią się po oznaczeniu osoby: /wybierz_osoby.)"
		}
		b.send(st.GroupID, t, nil)
	case "/ostatni_wpis":
		if len(st.Entries) == 0 {
			b.sendTemp(st.GroupID, "Nie ma jeszcze żadnych wpisów.", nil)
			return
		}
		e := &st.Entries[len(st.Entries)-1]
		stat := ""
		if e.Status == core.StatusAuto {
			stat = " [automatyczny]"
		}
		b.send(st.GroupID, "Ostatni wpis: "+e.Date+" "+e.Time+"\n"+b.entryDesc(e, st)+stat+"\nDodał(a): "+b.name(e.ActorID), nil)
	case "/cofnij_wpis":
		b.cmdUndo(st, uid, participant, admin)
	case "/eksport_wpisow":
		b.cmdReport(st, arg)
	case "/rozlicz":
		b.cmdSettle(st, uid, arg, participant)
	case "/usun_historie":
		b.startTwoPerson(st, uid, actClean, 0, participant)
	case "/anuluj":
		a := b.awAny(st, uid)
		var pid int64
		had := false
		if a != nil {
			pid = a.promptMsg
			had = a.active
			*a = await{}
		}
		if p := b.pending[st.GroupID]; p != nil && p.initiator == uid {
			delete(b.pending, st.GroupID)
			had = true
		}
		switch {
		case pid > 0:
			b.deleteMsg(st.GroupID, pid) // anulowane pytanie znika
		case had:
			b.sendTemp(st.GroupID, "Anulowane.", nil)
		default:
			b.sendTemp(st.GroupID, "Nic nie było w toku.", nil)
		}
	}
}

func (b *Bot) cmdUndo(st *core.Instance, uid int64, participant, admin bool) {
	// Cofamy ostatni wpis tej osoby (wspólny też, nie rozliczenia); gdy jej wpisu nie ma — ostatni wpis grupy za zgodą autora.
	idx := len(st.Entries) - 1
	if participant && !admin {
		for j := len(st.Entries) - 1; j >= 0; j-- {
			e := &st.Entries[j]
			if e.Type != core.TypeSettlement && e.Type != core.TypePartial && (e.ActorID == uid || core.IsJointDay(e.Type)) {
				idx = j
				break
			}
		}
	}
	for i := idx; i >= 0 && i == idx; i-- {
		le := &st.Entries[i]
		what := b.entryDesc(le, st)
		var allowed bool
		if core.IsJointDay(le.Type) {
			allowed = admin || participant
		} else {
			allowed = admin || le.ActorID == uid || (le.Status == core.StatusAuto && participant)
		}
		if !allowed {
			if !participant {
				b.sendTemp(st.GroupID, "Cofać mogą tylko oznaczone osoby.", nil)
				return
			}
			b.sendTemp(st.GroupID, "↩️ "+b.name(uid)+" cofa: "+what+"\n"+b.name(le.ActorID)+", zgoda?",
				tg.Inline{{{Text: "✅ Zgoda", Data: "k:y:" + le.ID}, {Text: "❌ Odmowa", Data: "k:n:" + le.ID}}})
			return
		}
		st.RemoveEntry(le.ID)
		b.recalc(st)
		b.save(st)
		b.audit("telegram", uid, st.GroupID, "cofnięcie wpisu", what)
		b.send(st.GroupID, "↩️ Cofnięte: "+what+b.balanceLine(st), nil)
		return
	}
	b.sendTemp(st.GroupID, "Nie mam czego cofać — lista wpisów jest pusta.", nil)
}

func (b *Bot) cmdReport(st *core.Instance, arg string) {
	if arg == "" {
		b.sendTemp(st.GroupID, "Za jaki okres przygotować eksport?", periodKb("r:", true))
		return
	}
	la := strings.ToLower(arg)
	wantsTxt := strings.Contains(la, "txt")
	code := "14"
	switch {
	case strings.HasPrefix(la, "mie"):
		code = "m"
	case strings.HasPrefix(la, "ca"), strings.HasPrefix(la, "wsz"):
		code = "a"
	default:
		if n, _ := strconv.Atoi(strings.Fields(la)[0]); n > 0 {
			code = strconv.Itoa(n)
		}
	}
	cutoff, label := b.periodCutoff(code)
	ext, mime := "csv", "text/csv; charset=utf-8"
	if wantsTxt {
		ext, mime = "txt", "text/plain; charset=utf-8"
	}
	name := fmt.Sprintf("eksport_%d_%s.%s", st.GroupID, code, ext)
	report := b.csvReport(st, cutoff, label)
	if wantsTxt {
		report = b.txtReport(st, cutoff, label)
	}
	if err := b.api.SendDocument(st.GroupID, name, mime, []byte(report), "Zestawienie: "+label+b.balanceDot(st)); err != nil {
		b.send(st.GroupID, "Nie udało się wysłać pliku. Spróbuj za chwilę albo pobierz CSV z panelu: "+b.PanelURL, nil)
	}
}

// handleFreeText — zwykły tekst w grupie: nazwa budowy / wyszukiwanie, jeśli osoba właśnie wpisuje.
func (b *Bot) handleFreeText(st *core.Instance, from int64, text string, msgID int64) {
	a := b.awAny(st, from)
	if a == nil || !a.active {
		return
	}
	b.sweepTemp(st.GroupID, 0)
	switch a.step {
	case awNote, awSettleDays, awNewSite, awEventDate, awEventTitle, awNoteText, awNoteEdit, awAddrText:
		b.deleteMsg(st.GroupID, msgID) // odpowiedź na pytanie bota nie zostaje w czacie
	}
	if b.handlePlanText(st, a, text) || b.handleNoteText(st, a, text) || b.handleAddrText(st, a, text) {
		return
	}
	switch a.step {
	case awNote:
		v := siteView(a)
		q := strings.TrimSpace(text)
		found := st.SearchSitesIn(v, q)
		qn := core.NormalizeName(q)
		exact := st.HasSiteNamed(v, qn)
		if len(found) == 0 || exact {
			b.finalizeEntry(st, a, text)
			return
		}
		a.suggested = a.suggested[:0]
		var kb tg.Inline
		for i, s := range found {
			a.suggested = append(a.suggested, s.Name)
			kb = append(kb, []tg.Button{{Text: siteButton(s, v), Data: "n:" + strconv.Itoa(i)}})
		}
		a.pendingNewSite = core.TruncateName(q, 60)
		kb = append(kb, []tg.Button{{Text: "➕ Dodaj nową: " + a.pendingNewSite, Data: "n:="}}, noSiteRow(v))
		b.prompt(st, a, "Znalezione budowy dla „"+q+"”. "+b.siteListLabel(v)+":", kb)
	case awSettleDays:
		n, err := strconv.Atoi(strings.TrimSpace(text))
		if err != nil || n < 1 || n > abs(st.Balance) {
			b.sendTemp(st.GroupID, fmt.Sprintf("Liczba od 1 do %d.", abs(st.Balance)), nil)
			return
		}
		pid := a.promptMsg
		*a = await{}
		b.deleteMsg(st.GroupID, pid) // zastąpione pytaniem o zgodę
		b.startTwoPerson(st, from, actPart, n, true)
	case awNewSite:
		name := core.TruncateName(text, 60)
		if core.NormalizeName(name) == "" {
			b.sendTemp(st.GroupID, "Podaj nazwę budowy.", nil)
			return
		}
		if !st.Settling() { // jedna osoba: budowa zawsze jej, bez pytania „czyja”
			s := st.GetOrCreateSite(a.actor, name)
			pid := a.promptMsg
			*a = await{}
			b.deleteMsg(st.GroupID, pid)
			if s == nil {
				b.sendTemp(st.GroupID, "Nie udało się dodać budowy (pusta nazwa albo osiągnięto limit).", nil)
				return
			}
			b.save(st)
			b.send(st.GroupID, "✅ Dodano budowę: "+s.Name+".", tg.Inline{closeRow()})
			return
		}
		a.pendingNewSite, a.step = name, awNewSiteKind
		b.prompt(st, a, "Budowa „"+name+"” — czyja?", tg.Inline{
			{{Text: "👤 Moja (" + b.name(a.actor) + ")", Data: "b:m"}, {Text: "🤝 Wspólna", Data: "b:w"}},
			{{Text: "Anuluj", Data: "c"}},
		})
	}
}

// ---- czat prywatny (administrator) ----

func (b *Bot) adminOverview() string {
	s := "Cześć! Jestem Brygadzista 👷\nWebUI: " + b.PanelURL + "\n\n"
	any := false
	for _, st := range b.sortedInstances() {
		any = true
		s += "• " + b.groupLabel(st) + "\n"
		switch {
		case st.Settling():
			s += "  rozliczają się: " + b.name(st.U1ID) + " i " + b.name(st.U2ID) + ", bilans: " + b.balanceText(st) + "\n"
		case st.HasPeople():
			s += "  oznaczona osoba: " + b.name(st.U1ID) + " (bez rozliczania)\n"
		default:
			s += "  nie oznaczono jeszcze osób (w grupie: /wybierz_osoby)\n"
		}
	}
	if !any {
		s += "Nie mam jeszcze żadnej grupy. Dodaj mnie do grupy na Telegramie i napisz tam /start."
	}
	return s
}

func (b *Bot) handlePrivate(from int64, label, cmd, arg string) {
	// Odpowiedzi bez własnych przycisków mają „✖ Zamknij” (jak w grupach).
	prev := b.closeChat
	b.closeChat = from
	defer func() { b.closeChat = prev }()
	switch cmd {
	case "/id":
		b.send(from, fmt.Sprintf("Twoje ID: %d", from), nil)
		return
	case "/start":
		switch {
		case b.cfg.AdminID == 0:
			if b.pairCode != "" && b.pairFail < 5 && arg == b.pairCode {
				b.cfg.AdminID = from
				b.pairCode = ""
				b.upsertUser(from, label)
				b.saveCfg()
				b.goBg(b.SyncCommands)
				b.send(from, "Dziękuję, "+label+". Od teraz jesteś administratorem Brygadzisty.\n\nCo dalej:\n1. Dodaj mnie do grupy na Telegramie (z osobami, które się rozliczają).\n2. Napisz w tej grupie /start.\n3. Gdy wszyscy się odezwą, wybierz osoby rozliczane komendą /wybierz_osoby.\n\nWebUI: "+b.PanelURL+"\n\nTutaj, w czacie prywatnym, przyciski pod polem wpisywania wykonują czynności administracji.", privateKb())
			} else {
				if arg != "" {
					b.pairFail++
				}
				b.send(from, "Cześć! Jestem Brygadzista 👷. Żeby mnie sparować, wyślij /start KOD — kod znajdziesz w WebUI ("+b.PanelURL+") albo w logu usługi.", nil)
			}
		case from == b.cfg.AdminID:
			b.send(from, b.adminOverview(), privateKb())
		default:
			b.send(from, "Cześć! Działam w grupach — poproś administratora, żeby dodał mnie do Waszej grupy.", nil)
		}
		return
	}
	if from != b.cfg.AdminID {
		if cmd == "/pomoc" {
			b.send(from, "Działam w grupach: wpisy, budowy i rozliczenia obsługuję w Waszej grupie, przyciskami pod polem wpisywania. Tutaj mogę tylko pokazać Twoje ID (/id).", nil)
		}
		return
	}
	switch cmd {
	case "/przeglad_grup":
		b.send(from, b.adminOverview(), nil)
	case "/pomoc":
		b.send(from, b.adminOverview()+"\n\n"+privateHelp(), privateKb())
	case "/menu":
		b.swapMenuMsg(from, b.send(from, "📋 Menu administratora", privateKb()))
	case "/odswiez_dane":
		b.sendTemp(from, "Odświeżam grupy, osoby i zdjęcia z Telegramu…", nil)
		go b.RefreshAll()
	case "/aktualizuj":
		b.cmdUpdate(from)
	}
}

// cmdUpdate: /aktualizuj — tylko administrator, tylko czat prywatny. Sprawdza aktualizacje Alpine i samego Brygadzisty
// i pyta o zgodę na instalację wszystkiego, co jest dostępne.
func (b *Bot) cmdUpdate(from int64) {
	if b.Updater == nil && b.AppUpdater == nil {
		b.send(from, "Aktualizacja nie jest tu dostępna.", nil)
		return
	}
	if !b.beginBusy("bot") {
		b.send(from, "Aktualizacja już trwa — poczekaj na wynik.", nil)
		return
	}
	b.send(from, "Sprawdzam dostępne aktualizacje (Brygadzista na GitHubie i pakiety Alpine)…", nil)
	go func() { // sprawdzanie działa w tle — nie blokujemy obsługi wiadomości
		b.checkAll(func(string) {})
		b.endBusy()
		pkgs, app, appErr, apkErr := b.updateSummary()
		var parts []string
		avail := false
		switch {
		case b.AppUpdater == nil:
		case appErr != "":
			parts = append(parts, "Brygadzista: nie udało się sprawdzić wydań ("+appErr+")")
		case app != nil:
			s := "Brygadzista: zainstalowana " + b.Version + ", dostępna nowsza " + app.Tag
			if app.Notes != "" {
				s += "\n" + sysupdate.Tail(app.Notes, 500)
			}
			parts = append(parts, s)
			avail = true
		default:
			parts = append(parts, "Brygadzista: wersja "+b.Version+" jest aktualna.")
		}
		switch {
		case b.Updater == nil:
		case apkErr != "":
			parts = append(parts, "Alpine: nie udało się sprawdzić aktualizacji:\n"+apkErr)
		case len(pkgs) > 0:
			parts = append(parts, fmt.Sprintf("Alpine: dostępne aktualizacje systemu (%d):\n%s", len(pkgs), sysupdate.Tail(strings.Join(pkgs, "\n"), 2000)))
			avail = true
		default:
			parts = append(parts, "Alpine: system jest aktualny.")
		}
		msg := strings.Join(parts, "\n\n")
		if !avail {
			b.send(from, msg, nil)
			return
		}
		b.send(from, msg+"\n\nPrzed instalacją warto zrobić snapshot kontenera w Proxmoxie. Zainstalować wszystko? (usługa uruchomi się ponownie)",
			tg.Inline{{{Text: "✅ Zainstaluj", Data: "u:go"}, {Text: "Anuluj", Data: "u:no"}}})
	}()
}

// handlePrivateText obsługuje przyciski klawiatury w czacie prywatnym administratora.
// Zwraca true, gdy tekst był przyciskiem klawiatury (wiadomość z jego naciśnięciem można skasować).
func (b *Bot) handlePrivateText(from int64, text string) bool {
	if from != b.cfg.AdminID {
		return false
	}
	if text == kbPrivHelp {
		b.handlePrivate(from, "", "/pomoc", "")
		return true
	}
	for _, row := range adminButtons() {
		for _, bt := range row {
			if bt.Text == text {
				b.handlePrivate(from, "", "/"+bt.Data[2:], "")
				return true
			}
		}
	}
	return false
}

// handleAdminCallback obsługuje przyciski w czacie prywatnym: menu administracji ("a:<komenda>") i aktualizację ("u:…").
func (b *Bot) handleAdminCallback(cq *tg.CallbackQuery) {
	if cq.From.ID != b.cfg.AdminID || cq.Message == nil {
		b.answer(cq.ID, "")
		return
	}
	if cq.Data == "c" { // „Zamknij” pod odpowiedzią w czacie prywatnym
		b.answer(cq.ID, "")
		b.deleteMsg(cq.Message.Chat.ID, cq.Message.MessageID)
		return
	}
	if strings.HasPrefix(cq.Data, "a:") {
		b.answer(cq.ID, "")
		b.deleteMsg(cq.Message.Chat.ID, cq.Message.MessageID) // menu znika po wyborze, zostaje odpowiedź
		b.handlePrivate(cq.From.ID, "", "/"+cq.Data[2:], "")
		return
	}
	if b.Updater == nil && b.AppUpdater == nil {
		b.answer(cq.ID, "")
		return
	}
	chat, mid := cq.Message.Chat.ID, cq.Message.MessageID
	switch cq.Data {
	case "u:no":
		b.answer(cq.ID, "")
		b.edit(chat, mid, "Aktualizacja anulowana.", nil)
	case "u:go":
		b.answer(cq.ID, "")
		if !b.beginBusy("bot") {
			return
		}
		b.edit(chat, mid, "Instaluję aktualizacje… to może potrwać kilka minut.", nil)
		go b.runBotUpdate(chat)
	case "u:rs":
		b.answer(cq.ID, "")
		b.edit(chat, mid, "Restartuję usługę…", nil)
		if b.Restart != nil {
			go b.Restart()
		}
	}
}

// runBotUpdate: najpierw pakiety Alpine, na końcu program (jego instalacja kończy się restartem usługi).
func (b *Bot) runBotUpdate(chat int64) {
	defer b.endBusy()
	pkgs, app, _, _ := b.updateSummary()
	var done []string
	if b.Updater != nil && len(pkgs) > 0 {
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Minute)
		out, err := b.Updater.Upgrade(ctx)
		cancel()
		if err != nil {
			b.send(chat, "❌ Aktualizacja pakietów Alpine nie powiodła się:\n"+out, nil)
			return
		}
		done = append(done, "✅ Alpine zaktualizowany:\n"+out)
	}
	restart := false
	if b.AppUpdater != nil && app != nil {
		tag, installed, err := b.installApp(func(string) {})
		if err != nil {
			b.send(chat, strings.Join(append(done, "❌ Aktualizacja Brygadzisty nie powiodła się: "+err.Error()), "\n\n"), nil)
			return
		}
		if installed {
			done = append(done, "✅ Brygadzista zaktualizowany do "+tag+". Usługa uruchamia się ponownie — za chwilę bot znów odpowie.")
			restart = b.Restart != nil
		}
	}
	if len(done) == 0 {
		b.send(chat, "Nie było nic do zainstalowania.", nil)
		return
	}
	var kb any
	if !restart && b.Restart != nil {
		kb = tg.Inline{{{Text: "🔄 Zrestartuj usługę", Data: "u:rs"}}}
	}
	b.send(chat, strings.Join(done, "\n\n")+"\n\nAktualizacja zakończona. Jeśli zaktualizowano jądro lub libc, zrestartuj kontener z poziomu Proxmoxa.", kb)
	if restart {
		go b.Restart()
	}
}

func (b *Bot) sortedInstances() []*core.Instance {
	var out []*core.Instance
	for _, st := range b.inst {
		out = append(out, st)
	}
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && out[j].GroupID < out[j-1].GroupID; j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}

// lastSettleLine — dopisek pod /bilans: data ostatniego rozliczenia.
func (b *Bot) lastSettleLine(st *core.Instance) string {
	line := ""
	if ls := core.LastSettlementDate(st); ls != "" {
		line = "\nOstatnie rozliczenie: " + ls
	}
	return line
}

const pickPeopleText = "Kogo oznaczyć? Wybierz jedną osobę (praca bez rozliczania) albo dwie (z rozliczaniem; najpierw pierwszą, potem drugą)."

// pickPeopleKb — przyciski wyboru osoby (prefix „p:” albo „p:f:” przy zmianie wyboru) z „Anuluj”.
func (b *Bot) pickPeopleKb(st *core.Instance, prefix string) tg.Inline {
	var kb tg.Inline
	for _, m := range st.Members {
		kb = append(kb, []tg.Button{{Text: b.name(m), Data: prefix + strconv.FormatInt(m, 10)}})
	}
	return append(kb, []tg.Button{{Text: "Anuluj", Data: "c"}})
}

// chatClearIDs — wiadomości bota do skasowania w grupie (bez tej, która niesie klawiaturę pod polem).
func (b *Bot) chatClearIDs(st *core.Instance) []int64 {
	keep := b.kbMsg[st.GroupID]
	var out []int64
	for _, id := range st.BotMsgs {
		if id != keep {
			out = append(out, id)
		}
	}
	return out
}

// clearChat kasuje zapamiętane wiadomości bota w grupie i zwraca ich liczbę.
func (b *Bot) clearChat(st *core.Instance) int {
	ids := b.chatClearIDs(st)
	for _, id := range ids {
		b.deleteMsg(st.GroupID, id)
	}
	st.BotMsgs = nil
	if k := b.kbMsg[st.GroupID]; k != 0 {
		st.BotMsgs = []int64{k}
	}
	b.save(st)
	return len(ids)
}
