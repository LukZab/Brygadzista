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

// Stała klawiatura pod polem wpisywania = menu bota (etykieta → komenda).
var kbItems = [][2]string{
	{"➕ Wpis", "/wpis"}, {"📊 Status", "/status"}, {"📈 Statystyki", "/statystyki"}, {"🏗 Budowy", "/budowy"},
	{"🆕 Nowa budowa", "/nowabudowa"}, {"🕘 Ostatni wpis", "/ostatni"}, {"↩️ Cofnij", "/cofnij"}, {"📄 Eksport", "/eksport"},
	{"⚖️ Zeruj bilans", "/zeruj"}, {"❓ Pomoc", "/pomoc"},
}

func replyKb() tg.ReplyKB {
	var kb tg.ReplyKB
	for i := 0; i < len(kbItems); i += 2 {
		row := []string{kbItems[i][0]}
		if i+1 < len(kbItems) {
			row = append(row, kbItems[i+1][0])
		}
		kb = append(kb, row)
	}
	return kb
}

func commandForLabel(text string) string {
	for _, it := range kbItems {
		if it[0] == text {
			return it[1]
		}
	}
	if text == "📄 Raport" { // stara etykieta z klawiatur zapamiętanych w Telegramie
		return "/eksport"
	}
	return ""
}

// BotCommands — lista komend w menu Telegrama.
func BotCommands() []tg.Command {
	return []tg.Command{
		{Command: "menu", Description: "Pokaż menu pod polem wpisywania"},
		{Command: "wpis", Description: "Dodaj wpis za dziś"},
		{Command: "status", Description: "Aktualny bilans"},
		{Command: "statystyki", Description: "Ile roboczodni spędziliśmy na budowach"},
		{Command: "budowy", Description: "Lista budów"},
		{Command: "nowabudowa", Description: "Dodaj nową budowę"},
		{Command: "bilans", Description: "Bilans początkowy (admin)"},
		{Command: "ostatni", Description: "Ostatni wpis"},
		{Command: "cofnij", Description: "Cofnij ostatni wpis"},
		{Command: "eksport", Description: "Eksport wpisów z wybranego okresu"},
		{Command: "zeruj", Description: "Wyzeruj bilans (zgoda obu osób)"},
		{Command: "wyczysc", Description: "Wyczyść historię (zgoda obu osób)"},
		{Command: "uczestnicy", Description: "Wybór osób rozliczanych (admin)"},
		{Command: "odswiez", Description: "Odśwież dane z Telegramu (admin)"},
		{Command: "anuluj", Description: "Przerwij bieżący krok"},
		{Command: "id", Description: "Pokaż ID czatu i znanych osób"},
		{Command: "pomoc", Description: "Jak korzystać z bota"},
	}
}

func (b *Bot) sendWithReplyKb(st *core.Instance, text string) {
	b.send(st.GroupID, text, replyKb())
	b.kbSent[st.GroupID] = true
}

func (b *Bot) sendHelp(st *core.Instance) {
	if !b.kbSent[st.GroupID] {
		b.sendWithReplyKb(st, "📋 Menu Brygadzisty")
	}
	b.send(st.GroupID, "Brygadzista — jestem Waszym rachmistrzem 👷\n"+
		"Zapisuję w dzienniku, gdzie pracowaliście, i rozliczam Wasze dniówki: pilnuję, ile dni każdy z Was ma jeszcze do odpracowania. Mogę też przygotować raporty.\n\n"+
		"Codziennie o "+st.PromptTime+" zapytam, jak minął dzień. Wpis możesz też dodać sam w każdej chwili. Wystarczy klikać przyciski pod polem wpisywania — komendy są dla zaawansowanych:\n\n"+
		"/menu — pokaż menu pod polem wpisywania\n"+
		"/wpis — dodaj wpis za dziś lub do 7 dni wstecz (razem / sam dla drugiego / solo)\n"+
		"/status — aktualny bilans\n"+
		"/podsumowanie — podsumowanie poprzedniego miesiąca (wysyłam je też sam 1. dnia miesiąca)\n"+
		"/budowy — lista budów\n"+
		"/statystyki [miesiąc] — ile roboczodni na której budowie\n"+
		"/ostatni — ostatni wpis\n"+
		"/cofnij — cofnij ostatni wpis\n"+
		"/eksport [dni] [txt] — plik z zestawieniem (domyślnie 14 dni)\n"+
		"/zeruj — wyzeruj bilans, np. po rozliczeniu gotówką (zgoda obu osób)\n"+
		"/wyczysc — wyczyść całą historię (zgoda obu osób)\n"+
		"/anuluj — przerwij bieżący krok\n"+
		"/uczestnicy — wybór osób rozliczanych (admin)\n"+
		"/bilans [liczba] — bilans początkowy (admin)\n"+
		"/nowabudowa — dodaj budowę (należy do Ciebie)\n"+
		"/id — pokaż ID czatu i wszystkich znanych osób", nil)
}

func (b *Bot) handleGroupCommand(st *core.Instance, uid int64, cmd, arg string) {
	participant := st.IsParticipant(uid)
	admin := uid == b.cfg.AdminID

	switch cmd {
	case "/pomoc", "/start":
		b.sendHelp(st)
		return
	case "/menu":
		b.sendWithReplyKb(st, "📋 Menu Brygadzisty")
		return
	case "/nowabudowa":
		a := b.awFor(st, uid)
		if a == nil {
			b.send(st.GroupID, "Budowy dodają tylko osoby rozliczane w tej grupie.", nil)
			return
		}
		*a = await{active: true, step: awNewSite, actor: uid}
		a.promptMsg = b.send(st.GroupID, b.name(uid)+", napisz nazwę nowej budowy"+b.replyHint(), tg.Inline{{{Text: "Anuluj", Data: "c"}}})
		return
	case "/odswiez":
		if !admin {
			b.send(st.GroupID, "Odświeżanie danych zleca administrator.", nil)
			return
		}
		b.send(st.GroupID, "Odświeżam grupy, osoby i zdjęcia z Telegramu…", nil)
		go b.RefreshAll()
		return
	case "/uczestnicy":
		if !admin {
			b.send(st.GroupID, "Uczestników rozliczenia wybiera administrator.", nil)
			return
		}
		if len(st.Members) < 2 {
			b.send(st.GroupID, "Widzę na razie: "+b.membersText(st)+". Niech każda osoba z tej grupy napisze tu cokolwiek (np. /id), żebym ją poznał, i spróbuj ponownie.", nil)
			return
		}
		st.U1ID, st.U2ID = 0, 0
		var kb tg.Inline
		for _, m := range st.Members {
			kb = append(kb, []tg.Button{{Text: b.name(m), Data: "p:" + strconv.FormatInt(m, 10)}})
		}
		b.send(st.GroupID, "Kto się rozlicza? Wybierz dwie osoby (najpierw pierwszą, potem drugą).", kb)
		return
	}

	if st.U1ID == 0 || st.U2ID == 0 {
		switch cmd {
		case "/status", "/wpis", "/ostatni", "/cofnij", "/zeruj", "/wyczysc", "/eksport", "/raport":
			b.send(st.GroupID, "Nie wiem jeszcze, które dwie osoby się rozliczają. Widzę tu: "+b.membersText(st)+".\nAdministrator może to ustawić komendą /uczestnicy albo w panelu: "+b.PanelURL, nil)
			return
		}
	}

	switch cmd {
	case "/wpis":
		if !participant {
			b.send(st.GroupID, "Wpisy dodają tylko osoby rozliczane w tej grupie ("+b.name(st.U1ID)+" i "+b.name(st.U2ID)+").", nil)
			return
		}
		b.sendMenu(st, b.name(uid)+", co wpisać za dzisiaj?")
	case "/podsumowanie":
		n := b.Now()
		b.sendMonthly(st, time.Date(n.Year(), n.Month(), 1, 0, 0, 0, 0, n.Location()).AddDate(0, -1, 0).Format("2006-01"))
	case "/status":
		b.send(st.GroupID, "📊 "+b.groupLabel(st)+"\nBilans: "+b.balanceText(st)+"\nLiczony od: "+st.CycleStartDate, nil)
	case "/statystyki":
		if arg == "" {
			b.send(st.GroupID, "Za jaki okres pokazać statystyki?", periodKb("s:", false))
			return
		}
		a := strings.ToLower(arg)
		code := "30"
		switch {
		case strings.HasPrefix(a, "mie"):
			code = "m"
		case strings.HasPrefix(a, "ca"), strings.HasPrefix(a, "wsz"), a == "all":
			code = "a"
		default:
			if n, _ := strconv.Atoi(a); n > 0 {
				code = strconv.Itoa(n)
			}
		}
		cutoff, label := b.periodCutoff(code)
		b.send(st.GroupID, b.statsText(st, cutoff, label), nil)
	case "/bilans":
		if !admin {
			b.send(st.GroupID, "Bilans początkowy ustawia administrator.", nil)
			return
		}
		a := strings.TrimSpace(arg)
		n, err := strconv.Atoi(strings.TrimPrefix(a, "+"))
		if err != nil {
			b.send(st.GroupID, fmt.Sprintf("Bilans początkowy: %d (aktualny bilans: %s).\nUstaw: /bilans LICZBA — dodatnia: %s ma do odpracowania tyle dni dla %s, ujemna: odwrotnie.",
				st.InitialBalance, b.balanceText(st), b.name(st.U1ID), b.name(st.U2ID)), nil)
			return
		}
		st.InitialBalance = max(-999, min(999, n))
		b.recalc(st)
		b.save(st)
		b.send(st.GroupID, fmt.Sprintf("Ustawiono bilans początkowy: %d.\nBilans: %s", st.InitialBalance, b.balanceText(st)), nil)
	case "/budowy":
		t := "🏗 Budowy"
		for _, o := range []int64{st.U1ID, st.U2ID} {
			t += "\n\n" + b.name(o) + ":"
			any := false
			for _, s := range st.Sites {
				if s.OwnerID == o {
					t += "\n• " + s.Name
					any = true
				}
			}
			if !any {
				t += "\n(brak)"
			}
		}
		b.send(st.GroupID, t+"\n\nNową budowę dodasz przyciskiem „Nowa budowa” w menu (/menu) albo przy dodawaniu wpisu.", nil)
	case "/ostatni":
		if len(st.Entries) == 0 {
			b.send(st.GroupID, "Nie ma jeszcze żadnych wpisów.", nil)
			return
		}
		e := &st.Entries[len(st.Entries)-1]
		stat := ""
		if e.Status == core.StatusCancelled {
			stat = " [cofnięty]"
		} else if e.Status == core.StatusAuto {
			stat = " [automatyczny]"
		}
		b.send(st.GroupID, "Ostatni wpis: "+e.Date+" "+e.Time+"\n"+b.entryDesc(e, st)+stat+"\nDodał(a): "+b.name(e.ActorID), nil)
	case "/cofnij":
		b.cmdUndo(st, uid, participant, admin)
	case "/eksport", "/raport": // /raport — stara nazwa
		b.cmdReport(st, arg)
	case "/zeruj", "/wyczysc":
		b.cmdTwoPerson(st, uid, cmd, participant)
	case "/anuluj":
		a := b.awFor(st, uid)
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
			b.edit(st.GroupID, pid, "Anulowane.", nil)
		case had:
			b.send(st.GroupID, "Anulowane.", nil)
		default:
			b.send(st.GroupID, "Nic nie było w toku.", nil)
		}
	}
}

func (b *Bot) cmdUndo(st *core.Instance, uid int64, participant, admin bool) {
	for i := len(st.Entries) - 1; i >= 0; i-- {
		le := &st.Entries[i]
		if le.Status == core.StatusCancelled {
			continue
		}
		what := b.entryDesc(le, st)
		var allowed bool
		if le.Type == core.TypeTogether {
			allowed = admin || participant
		} else {
			allowed = admin || le.ActorID == uid || (le.Status == core.StatusAuto && participant)
		}
		if !allowed {
			if !participant {
				b.send(st.GroupID, "Wpisy cofają tylko osoby rozliczane w tej grupie albo administrator.", nil)
				return
			}
			author := b.name(le.ActorID)
			b.send(st.GroupID, b.name(uid)+" chce cofnąć wpis: "+what+"\nAutor wpisu: "+author+". "+author+", czy się zgadzasz?",
				tg.Inline{{{Text: "Zgoda", Data: "k:y:" + le.ID}, {Text: "Odmowa", Data: "k:n:" + le.ID}}})
			return
		}
		le.Status, le.AutoPending = core.StatusCancelled, false
		b.recalc(st)
		b.save(st)
		b.audit("telegram", uid, st.GroupID, "cofnięcie wpisu", what)
		b.send(st.GroupID, "↩️ Cofnięte: "+what+"\nBilans: "+b.balanceText(st), nil)
		return
	}
	b.send(st.GroupID, "Nie mam czego cofać — wszystkie wpisy są już cofnięte albo lista jest pusta.", nil)
}

func (b *Bot) cmdReport(st *core.Instance, arg string) {
	if arg == "" {
		b.send(st.GroupID, "Za jaki okres przygotować eksport?", periodKb("r:", true))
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
	if err := b.api.SendDocument(st.GroupID, name, mime, []byte(b.csvReport(st, cutoff)), "Zestawienie: "+label+". Bilans: "+b.balanceText(st)); err != nil {
		b.send(st.GroupID, "Nie udało się wysłać pliku. Spróbuj za chwilę albo pobierz CSV z panelu: "+b.PanelURL, nil)
	}
}

func (b *Bot) cmdTwoPerson(st *core.Instance, uid int64, cmd string, participant bool) {
	if !participant {
		b.send(st.GroupID, "Tę operację zatwierdzają tylko osoby rozliczane ("+b.name(st.U1ID)+" i "+b.name(st.U2ID)+").", nil)
		return
	}
	act, what := "clean", "Wyczyszczenie całej historii"
	if cmd == "/zeruj" {
		act, what = "zero", "Wyzerowanie bilansu"
	}
	now := b.Now()
	p := b.pending[st.GroupID]
	if p == nil || p.action != act || now.After(p.expires) {
		p = &pendingAction{action: act, initiator: uid, expires: now.Add(15 * time.Minute)}
		p.confirmedA = uid == st.U1ID
		p.confirm2 = uid == st.U2ID
		b.pending[st.GroupID] = p
		b.send(st.GroupID, what+" wymaga zgody obu osób. Zgoda od: "+b.name(uid)+".\n"+b.name(st.OtherUser(uid))+", napisz "+cmd+", żeby potwierdzić (masz 15 minut).", nil)
		return
	}
	if uid == st.U1ID {
		p.confirmedA = true
	}
	if uid == st.U2ID {
		p.confirm2 = true
	}
	if !(p.confirmedA && p.confirm2) {
		b.send(st.GroupID, "Zgoda od "+b.name(uid)+" odnotowana. Czekam jeszcze na "+b.name(st.OtherUser(uid))+".", nil)
		return
	}
	if act == "zero" {
		st.Entries = append(st.Entries, core.Entry{ID: "z_" + core.NewEntryID(now, uid)[2:], Date: b.today(), Time: now.Format("15:04"), Type: core.TypeSettlement,
			ActorID: uid, Note: "Rozliczenie — bilans wyzerowany za zgodą obu osób", Status: core.StatusActive})
		b.recalc(st)
		b.audit("telegram", uid, st.GroupID, "rozliczenie", "bilans wyzerowany za zgodą obu osób")
		b.send(st.GroupID, "✅ Bilans wyzerowany. Nowy cykl liczymy od "+st.CycleStartDate+".", nil)
	} else {
		st.Entries = nil
		st.Balance = 0
		st.CycleStartDate = b.today()
		b.audit("telegram", uid, st.GroupID, "wyczyszczenie historii", "za zgodą obu osób")
		b.send(st.GroupID, "🧹 Historia wyczyszczona. Zaczynamy od nowa, od "+st.CycleStartDate+".", nil)
	}
	delete(b.pending, st.GroupID)
	b.save(st)
}

// handleFreeText — zwykły tekst w grupie: nazwa budowy / wyszukiwanie, jeśli osoba właśnie wpisuje.
func (b *Bot) handleFreeText(st *core.Instance, from int64, text string) {
	a := b.awFor(st, from)
	if a == nil || !a.active {
		return
	}
	switch a.step {
	case awNote:
		owner := core.SiteOwnerForEntry(a.typ, a.actor, a.target)
		q := strings.TrimSpace(text)
		found := st.SearchSites(owner, q)
		qn := core.NormalizeName(q)
		exact := false
		for _, s := range st.Sites {
			if s.OwnerID == owner && s.Norm == qn {
				exact = true
			}
		}
		if len(found) == 0 || exact {
			b.finalizeEntry(st, a, text)
			return
		}
		a.suggested = a.suggested[:0]
		var kb tg.Inline
		for i, s := range found {
			a.suggested = append(a.suggested, s.Name)
			kb = append(kb, []tg.Button{{Text: s.Name, Data: "n:" + strconv.Itoa(i)}})
		}
		a.pendingNewSite = core.TruncateName(q, 60)
		kb = append(kb, []tg.Button{{Text: "➕ Dodaj nową: " + a.pendingNewSite, Data: "n:="}},
			[]tg.Button{{Text: "Bez budowy", Data: "n:-"}, {Text: "Anuluj", Data: "c"}})
		b.prompt(st, a, "Znalezione budowy dla „"+q+"” (lista należy do: "+b.name(owner)+"):", kb)
	case awNewSite:
		s := st.GetOrCreateSite(a.actor, text)
		pid := a.promptMsg
		*a = await{}
		if s == nil {
			b.send(st.GroupID, "Nie udało się dodać budowy (pusta nazwa albo osiągnięto limit).", nil)
			return
		}
		b.save(st)
		b.edit(st.GroupID, pid, "✅ Dodano budowę: "+s.Name+"\nWłaściciel: "+b.name(s.OwnerID)+". Będzie dostępna przy kolejnych wpisach.", nil)
	}
}

// ---- czat prywatny (administrator) ----

func (b *Bot) adminOverview() string {
	s := "Cześć! Jestem Brygadzista 👷\nPanel WWW: " + b.PanelURL + "\n\n"
	any := false
	for _, st := range b.sortedInstances() {
		any = true
		s += "• " + b.groupLabel(st) + "\n"
		if st.U1ID != 0 && st.U2ID != 0 {
			s += "  rozliczają się: " + b.name(st.U1ID) + " i " + b.name(st.U2ID) + ", bilans: " + b.balanceText(st) + "\n"
		} else {
			s += "  nie wybrano jeszcze osób rozliczanych (w grupie: /uczestnicy)\n"
		}
	}
	if !any {
		s += "Nie mam jeszcze żadnej grupy. Dodaj mnie do grupy na Telegramie i napisz tam /start."
	}
	return s
}

func (b *Bot) handlePrivate(from int64, label, cmd, arg string) {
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
				b.send(from, "Dziękuję, "+label+". Od teraz jesteś administratorem Brygadzisty.\n\nCo dalej:\n1. Dodaj mnie do grupy na Telegramie (z osobami, które się rozliczają).\n2. Napisz w tej grupie /start.\n3. Gdy wszyscy się odezwą, wybierz osoby rozliczane komendą /uczestnicy.\n\nPanel WWW: "+b.PanelURL, nil)
			} else {
				if arg != "" {
					b.pairFail++
				}
				b.send(from, "Cześć! Jestem Brygadzista 👷. Żeby mnie sparować, wyślij /start KOD — kod znajdziesz w panelu WWW ("+b.PanelURL+") albo w logu usługi.", nil)
			}
		case from == b.cfg.AdminID:
			b.send(from, b.adminOverview(), nil)
		default:
			b.send(from, "Cześć! Działam w grupach — poproś administratora, żeby dodał mnie do Waszej grupy.", nil)
		}
		return
	}
	if from != b.cfg.AdminID {
		return
	}
	switch cmd {
	case "/status", "/pomoc":
		b.send(from, b.adminOverview(), nil)
	case "/odswiez":
		b.send(from, "Odświeżam grupy, osoby i zdjęcia z Telegramu…", nil)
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

// handleAdminCallback obsługuje przyciski aktualizacji w czacie prywatnym.
func (b *Bot) handleAdminCallback(cq *tg.CallbackQuery) {
	if cq.From.ID != b.cfg.AdminID || cq.Message == nil || (b.Updater == nil && b.AppUpdater == nil) {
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
