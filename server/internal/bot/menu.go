package bot

import (
	"crypto/sha256"
	"encoding/hex"
	"log"
	"strings"
	"time"

	"brygadzista/internal/core"
	"brygadzista/internal/tg"
)

// Grupy komend w kolejności menu (wg użyteczności).
const (
	grpBilans = "Bilans"
	grpWpisy  = "Wpisy"
	grpStat   = "Statystyki"
	grpBudowy = "Budowy"
	grpPomoc  = "Pomoc"
	grpPlan   = "Plan"
	grpNotes  = "Notatnik"
	grpAdmin  = "Administracja"
)

// cmdScope — gdzie i dla kogo komenda jest widoczna w menu „/” Telegrama.
type cmdScope uint8

const (
	scopeGroup        cmdScope = 1 << iota // wszyscy uprawnieni w grupach
	scopeAdminGroup                        // tylko administrator, w grupach
	scopeAdminPrivate                      // tylko administrator, czat prywatny
	scopeMember                            // także osoby spoza pary w grupie (planowanie dnia)
)

// cmdDef — jedna komenda bota. Tabela commandTable jest jedynym źródłem menu „/”, tekstu /pomoc i README.
type cmdDef struct {
	Group string
	Name  string // bez „/”
	Desc  string // opis w menu Telegrama
	Args  string // argumenty w /pomoc
	Help  string // opis w /pomoc
	Scope cmdScope
	Need  int // ile osób musi być oznaczonych, by komenda działała: 0 — żadnej, 1 — przynajmniej jedna (solo), 2 — dwie (rozliczanie)
}

var commandTable = []cmdDef{
	{grpBilans, "bilans", "Pokaż aktualny bilans", "", "aktualny bilans i początek cyklu", scopeGroup, 2},
	{grpBilans, "rozlicz", "Rozlicz bilans: na 0 albo podaną liczbę dni", "[X]", "bez liczby pyta, czy rozliczyć bilans na 0; z liczbą X rozlicza X dni (za zgodą)", scopeGroup, 2},
	{grpWpisy, "nowy_wpis", "Dodaj nowy wpis", "", "dodaj wpis za dziś lub do 7 dni wstecz (przy dwóch oznaczonych osobach także: razem, sam dla drugiej osoby, 🤝 wspólna budowa)", scopeGroup, 1},
	{grpWpisy, "ostatni_wpis", "Pokaż ostatni wpis", "", "pokaż ostatni wpis", scopeGroup, 1},
	{grpWpisy, "cofnij_wpis", "Cofnij ostatni wpis", "", "cofnij ostatni wpis", scopeGroup, 1},
	{grpWpisy, "zaplanuj_dzien", "Zaplanuj wydarzenie na wybrany dzień", "", "dodaj wydarzenie z wyprzedzeniem; przypomnę o nim 3 dni robocze i 1 dzień przed, o godzinie wieczornego pytania", scopeGroup | scopeMember, 0},
	{grpWpisy, "plan_dni", "Pokaż zaplanowane wydarzenia", "", "lista nadchodzących wydarzeń z możliwością usunięcia", scopeGroup | scopeMember, 0},
	{grpWpisy, "usun_historie", "Usuń wpisy, wydarzenia i notatki grupy (za zgodą)", "", "usuń wpisy, wydarzenia i notatki grupy (zgoda oznaczonych osób)", scopeGroup, 1},
	{grpStat, "statystyki", "Pokaż statystyki: tydzień, miesiąc, kwartał, rok lub X dni", "[tydzień|miesiąc|kwartał|rok|X]", "dni robocze na budowach i podział wpisów w bieżącym okresie albo w ostatnich X dniach", scopeGroup, 1},
	{grpStat, "eksport_wpisow", "Eksportuj wpisy do pliku CSV lub TXT", "[dni] [txt]", "plik z zestawieniem wpisów (domyślnie 14 dni)", scopeGroup, 1},
	{grpBudowy, "lista_budow", "Pokaż listę budów", "", "lista nazw budów (widzi każda osoba w grupie); nawigacja: /nawiguj", scopeGroup | scopeMember, 1},
	{grpBudowy, "nowa_budowa", "Dodaj nową budowę", "", "dodaj budowę: Twoją albo 🤝 wspólną", scopeGroup, 1},
	{grpBudowy, "adres_budowy", "Ustaw adres budowy (nawigacja)", "", "ustaw adres budowy; do adresu bot dołącza link do nawigacji w Google Maps (zmienia tylko właściciel)", scopeGroup, 1},
	{grpBudowy, "nawiguj", "Nawiguj do budowy (Google Maps)", "", "przyciski z nawigacją w Google Maps do budów z adresem (każda osoba w grupie)", scopeGroup | scopeMember, 1},
	{grpBudowy, "nowa_notatka", "Dodaj notatkę do budowy", "", "dodaj notatkę do budowy (może każda osoba w grupie)", scopeGroup | scopeMember, 0},
	{grpBudowy, "notatnik", "Pokaż notatki budów", "", "notatki budów: oznaczanie jako wykonane, edycja, usuwanie", scopeGroup | scopeMember, 0},
	{grpPomoc, "pomoc", "Pokaż opis bota i wszystkich komend", "", "ten opis", scopeGroup, 0},
	{grpPomoc, "menu", "Pokaż przyciski pod polem wpisywania", "", "pokaż przyciski pod polem wpisywania", scopeGroup, 0},
	{grpPomoc, "anuluj", "Przerwij bieżący krok", "", "przerwij bieżący krok", scopeGroup | scopeMember, 0},
	{grpPomoc, "id", "Pokaż ID czatu i znanych osób", "", "pokaż ID czatu i wszystkich znanych osób", scopeGroup | scopeMember, 0},
	{grpAdmin, "wybierz_osoby", "Wybierz jedną lub dwie osoby", "", "wybór jednej osoby (bez rozliczania) lub dwóch (z rozliczaniem)", scopeAdminGroup, 0},
	{grpAdmin, "bilans_poczatkowy", "Ustaw bilans początkowy", "[liczba]", "pokaż / ustaw bilans początkowy", scopeAdminGroup, 0},
	{grpAdmin, "odswiez_dane", "Odśwież grupy, osoby i zdjęcia z Telegrama", "", "odśwież grupy, osoby i zdjęcia z Telegrama", scopeAdminGroup | scopeAdminPrivate, 0},
	{grpAdmin, "przeglad_grup", "Pokaż przegląd wszystkich grup", "", "przegląd wszystkich grup (czat prywatny)", scopeAdminPrivate, 0},
	{grpAdmin, "aktualizuj", "Zaktualizuj Brygadzistę i Alpine", "", "aktualizacja Brygadzisty i Alpine (czat prywatny)", scopeAdminPrivate, 0},
}

// commandNeedsDebt — komenda ma sens tylko przy niezerowym bilansie; menu ukrywa ją, gdy bilans wynosi 0.
const commandNeedsDebt = "rozlicz"

// commandsFor zwraca komendy (w kolejności tabeli) widoczne w którymkolwiek z zakresów mask.
// people to liczba oznaczonych osób (0–2): komendy wymagające większej liczby są pomijane; debt=false — komendy
// wymagające niezerowego bilansu.
func commandsFor(mask cmdScope, people int, debt bool) []tg.Command {
	var out []tg.Command
	for _, c := range commandTable {
		if c.Scope&mask != 0 && people >= c.Need && (debt || c.Name != commandNeedsDebt) {
			out = append(out, tg.Command{Command: c.Name, Description: c.Desc})
		}
	}
	return out
}

// SyncCommands ustawia menu „/” Telegrama tak, by każdy widział tylko to, z czego może skorzystać:
//   - wszyscy w grupie (domyślnie) i znane osoby spoza pary: /id oraz planowanie dnia (gdy wybrano parę);
//   - osoby rozliczane w danej grupie: komendy grupy (bez wymagających pary, gdy pary jeszcze nie wybrano,
//     i bez /rozlicz przy bilansie 0);
//   - administrator w każdej znanej grupie: komplet, z komendami administracji;
//   - czat prywatny administratora: komendy administracji z czatu prywatnego.
func (b *Bot) SyncCommands() {
	b.mu.Lock()
	adminID := b.cfg.AdminID
	type grp struct {
		id      int64
		members []int64
		u1, u2  int64
		debt    bool
	}
	var groups []grp
	for id, st := range b.inst {
		b.debt[id] = st.Balance != 0
		groups = append(groups, grp{id, append([]int64(nil), st.Members...), st.U1ID, st.U2ID, st.Balance != 0})
	}
	b.mu.Unlock()
	set := func(cmds []tg.Command, scope *tg.CommandScope) {
		if err := b.api.SetMyCommands(cmds, scope); err != nil {
			log.Println("setMyCommands:", err)
		}
	}
	set([]tg.Command{{Command: "start", Description: "Rozpocznij"}}, nil)
	set(commandsFor(scopeMember, 0, true), &tg.CommandScope{Type: "all_group_chats"})
	set(memberPrivate, &tg.CommandScope{Type: "all_private_chats"}) // osoba inna niż administrator: tylko /id i /pomoc
	for _, g := range groups {
		people := 0
		for _, u := range []int64{g.u1, g.u2} {
			if u != 0 {
				people++
			}
		}
		seen := map[int64]bool{}
		for _, u := range append([]int64{g.u1, g.u2}, g.members...) {
			if u == 0 || u == adminID || seen[u] {
				continue
			}
			seen[u] = true
			cmds := commandsFor(scopeMember, people, true) // osoba spoza pary: planowanie dnia i /id
			if u == g.u1 || u == g.u2 {
				cmds = commandsFor(scopeGroup, people, g.debt)
			}
			set(cmds, &tg.CommandScope{Type: "chat_member", ChatID: g.id, UserID: u})
		}
		if adminID != 0 {
			set(commandsFor(scopeGroup|scopeAdminGroup, people, g.debt), &tg.CommandScope{Type: "chat_member", ChatID: g.id, UserID: adminID})
		}
	}
	if adminID != 0 {
		set(append(commandsFor(scopeAdminPrivate, 2, true), privateExtra...), &tg.CommandScope{Type: "chat", ChatID: adminID})
	}
}

// kbLayoutHash — skrót układu klawiatury pod polem (zmienia się razem z układem, więc nie trzeba go podbijać ręcznie).
func kbLayoutHash(kb tg.ReplyKB) string {
	h := sha256.New()
	for _, row := range kb {
		h.Write([]byte(strings.Join(row, "\x1f") + "\x1e"))
	}
	return hex.EncodeToString(h.Sum(nil))[:12]
}

// deleteMsg kasuje wiadomość, jeśli się da (błąd — np. brak prawa usuwania w grupie — jest bez znaczenia).
// Kasowanie idzie w tle, żeby nie opóźniać obsługi kolejnych zdarzeń.
func (b *Bot) deleteMsg(chat, msg int64) {
	b.deleteMsgAfter(chat, msg, 0)
}

// kbDeleteDelay — po jakim czasie kasujemy wiadomość, która tylko ustawiła klawiaturę pod polem. Skasowana od razu,
// bywa, że znika, zanim aplikacja ją odbierze, i wtedy klawiatura się nie zmienia (pierwsze kliknięcie „nic nie robi”).
var kbDeleteDelay = 1500 * time.Millisecond

// deleteMsgAfter kasuje wiadomość po opóźnieniu d (w tle).
func (b *Bot) deleteMsgAfter(chat, msg int64, d time.Duration) {
	if msg <= 0 {
		return
	}
	_, group := b.inst[chat]
	b.bg.Add(1)
	go func() {
		defer b.bg.Done()
		if d > 0 {
			time.Sleep(d)
		}
		if err := b.api.DeleteMessage(chat, msg); err != nil {
			if group {
				b.canDel.Store(chat, false) // brak prawa (albo wiadomość za stara): panel ostrzeże
			}
		} else {
			b.canDel.Store(chat, true)
		}
	}()
}

// refreshKeyboards wysyła do grup, w których klawiatura pod polem ma nieaktualny układ (zmiana liczby oznaczonych
// osób albo wersji bota), krótką wiadomość z nową klawiaturą. Telegram nie pozwala podmienić klawiatury bez
// wiadomości; poprzednia wiadomość odświeżająca jest kasowana, więc w czacie zostaje najwyżej jedna.
//
// Grupy, którym bot nigdy nie wysłał klawiatury (pusty skrót), dostają ją tylko przy includeNew — po starcie bota,
// czyli po aktualizacji.
//
// Wywoływane z b.mu zajętym (handlery) — zaraz po zmianie stanu, przed wysłaniem komunikatu o niej.
func (b *Bot) refreshKeyboards(includeNew bool) {
	for id, st := range b.inst {
		kb := replyKb(st)
		h := kbLayoutHash(kb)
		if st.KbHash == h || (st.KbHash == "" && !includeNew) {
			continue
		}
		mid := b.send(id, "🔄 Menu zaktualizowane", kb)
		if mid == 0 {
			continue // brak możliwości wysyłki: spróbujemy przy następnej synchronizacji
		}
		b.swapMenuMsg(id, mid)
		b.kbSent[id] = true
		st.KbHash = h
		b.save(st)
	}
}

// memberPrivate — menu „/” w czacie prywatnym osoby innej niż administrator (praca odbywa się w grupie).
var memberPrivate = []tg.Command{
	{Command: "id", Description: "Pokaż moje ID"},
	{Command: "pomoc", Description: "Gdzie korzystać z bota"},
}

// privateExtra — komendy czatu prywatnego administratora spoza grupy Administracja (menu „/” i /pomoc).
var privateExtra = []tg.Command{
	{Command: "pomoc", Description: "Pokaż przegląd grup i opis komend"},
	{Command: "menu", Description: "Pokaż przyciski pod polem wpisywania"},
	{Command: "id", Description: "Pokaż moje ID"},
}

// Klawiatura pod polem wpisywania: przyciski grup; każdy (poza Pomocą) otwiera przyciski czynności tej grupy.
var kbGroups = [][2]string{
	{"⚖️ Bilans", grpBilans}, {"📝 Wpisy", grpWpisy},
	{"📈 Statystyki", grpStat}, {"🏗 Budowy", grpBudowy},
	{"❓ Pomoc", grpPomoc},
}

// kbPlan — przycisk planowania dnia dla osób bez wybranej pary (przy parze plan jest w grupie „Wpisy”).
const kbPlan = "📅 Plan dni"

// kbNotes — przycisk notatnika dla osób bez wybranej pary (przy parze notatnik jest w grupie „Budowy”).
const kbNotes = "🗒 Notatnik"

// planMenu — przyciski planowania dnia (dostępne dla każdej osoby w grupie).
func planMenu() (string, tg.Inline) {
	return "📅 Plan dni — co zrobić?", tg.Inline{{{Text: "📅 Zaplanuj dzień", Data: "m:zaplanuj_dzien"}, {Text: "📋 Plan dni", Data: "m:plan_dni"}}}
}

// replyKb — klawiatura grupy: bez oznaczonych osób większość przycisków nie miałaby co robić (plan, notatnik, pomoc);
// przy jednej osobie brakuje tylko Bilansu, bo rozliczanie wymaga dwóch.
func replyKb(st *core.Instance) tg.ReplyKB {
	items := kbGroups
	switch {
	case !st.HasPeople():
		items = [][2]string{{kbPlan, grpPlan}, {kbNotes, grpNotes}, kbGroups[len(kbGroups)-1]}
	case !st.Settling():
		items = kbGroups[1:]
	}
	var kb tg.ReplyKB
	for i := 0; i < len(items); i += 2 {
		row := []string{items[i][0]}
		if i+1 < len(items) {
			row = append(row, items[i+1][0])
		}
		kb = append(kb, row)
	}
	return kb
}

// groupForLabel zwraca grupę dla etykiety przycisku klawiatury ("" = to nie przycisk menu).
func groupForLabel(text string) string {
	if text == kbPlan {
		return grpPlan
	}
	if text == kbNotes {
		return grpNotes
	}
	for _, it := range kbGroups {
		if it[0] == text {
			return it[1]
		}
	}
	return ""
}

// groupMenu — przyciski czynności grupy (callback "m:<komenda>", statystyki: "s:<okres>").
func groupMenu(group string, st *core.Instance) (string, tg.Inline) {
	btn := func(text, data string) tg.Button { return tg.Button{Text: text, Data: data} }
	switch group {
	case grpBilans:
		if st != nil && st.Balance == 0 { // bilans wyrównany: nie ma czego rozliczać
			return "⚖️ Bilans — co zrobić?", tg.Inline{{btn("📊 Pokaż bilans", "m:bilans")}}
		}
		return "⚖️ Bilans — co zrobić?", tg.Inline{{btn("📊 Pokaż bilans", "m:bilans"), btn("💸 Rozlicz", "m:rozlicz_dni"), btn("0️⃣ Wyzeruj", "m:rozlicz")}}
	case grpWpisy:
		return "📝 Wpisy — co zrobić?", tg.Inline{
			{btn("➕ Nowy wpis", "m:nowy_wpis"), btn("🕘 Ostatni wpis", "m:ostatni_wpis")},
			{btn("↩️ Cofnij wpis", "m:cofnij_wpis"), btn("🧹 Usuń historię", "m:usun_historie")},
			{btn("📅 Zaplanuj dzień", "m:zaplanuj_dzien"), btn("📋 Plan dni", "m:plan_dni")},
		}
	case grpStat:
		return "📈 Statystyki — za jaki okres?", tg.Inline{
			{btn("📈 Tydzień", "s:w"), btn("📈 Miesiąc", "s:m"), btn("📈 Kwartał", "s:q"), btn("📈 Rok", "s:y")},
			{btn("📄 Eksport do pliku", "m:eksport_wpisow")},
		}
	case grpBudowy:
		return "🏗 Budowy — co zrobić?", tg.Inline{
			{btn("📋 Lista budów", "m:lista_budow"), btn("➕ Nowa budowa", "m:nowa_budowa")},
			{btn("📍 Nawiguj", "m:nawiguj"), btn("✏️ Edytuj adres", "m:adres_budowy")},
			{btn("🗒 Notatnik", "m:notatnik"), btn("➕ Nowa notatka", "m:nowa_notatka")},
		}
	case grpNotes:
		return "🗒 Notatnik — co zrobić?", tg.Inline{{btn("📋 Pokaż notatki", "m:notatnik"), btn("➕ Nowa notatka", "m:nowa_notatka")}, {btn("🏗 Lista budów", "m:lista_budow"), btn("📍 Nawiguj", "m:nawiguj")}}
	}
	return "", nil
}

// Czat prywatny administratora: klawiatura z przyciskiem Administracji (otwiera przyciski czynności) i Pomocy.
const (
	kbPrivAdmin = "🛠 Administracja"
	kbPrivHelp  = "❓ Pomoc"
)

func privateKb() tg.ReplyKB { return tg.ReplyKB{{kbPrivAdmin, kbPrivHelp}} }

// adminMenu — przyciski czynności administracji w czacie prywatnym (callback "a:<komenda>").
func adminMenu() (string, tg.Inline) {
	btn := func(text, data string) tg.Button { return tg.Button{Text: text, Data: data} }
	return "🛠 Administracja — co zrobić?", tg.Inline{
		{btn("📋 Przegląd grup", "a:przeglad_grup"), btn("🔄 Odśwież dane", "a:odswiez_dane")},
		{btn("⬆️ Aktualizuj", "a:aktualizuj"), btn("🆔 Moje ID", "a:id")},
	}
}

// privateHelp — opis przycisków i komend czatu prywatnego administratora.
func privateHelp() string {
	var sb strings.Builder
	sb.WriteString("Przyciski pod polem wpisywania: „" + kbPrivAdmin + "” otwiera przyciski czynności, „" + kbPrivHelp + "” pokazuje ten opis.\n\nKomendy w czacie prywatnym:\n")
	var group []string
	for _, c := range commandTable {
		if c.Group != grpAdmin {
			continue
		}
		if c.Scope&scopeAdminPrivate == 0 {
			group = append(group, "/"+c.Name)
			continue
		}
		sb.WriteString("/" + c.Name)
		if c.Args != "" {
			sb.WriteString(" " + c.Args)
		}
		sb.WriteString(" — " + strings.TrimSuffix(c.Help, " (czat prywatny)") + "\n")
	}
	for _, c := range privateExtra {
		sb.WriteString("/" + c.Command + " — " + strings.ToLower(c.Description[:1]) + c.Description[1:] + "\n")
	}
	sb.WriteString("\nW grupie (tylko administrator): " + strings.Join(group, ", "))
	return sb.String()
}

// kbBack — przycisk powrotu z podmenu do głównej klawiatury.
const kbBack = "⬅️ Wróć"

// menuGroups — grupy z podmenu (kolejność wyszukiwania etykiet).
var menuGroups = []string{grpBilans, grpWpisy, grpStat, grpBudowy, grpNotes, grpPlan}

// menuOf zwraca tytuł i przyciski czynności grupy (st == nil: komplet przycisków, do rozpoznawania etykiet).
func menuOf(group string, st *core.Instance) (string, tg.Inline) {
	if group == grpPlan {
		return planMenu()
	}
	return groupMenu(group, st)
}

// subKb — klawiatura podmenu grupy: przyciski czynności (po dwa w rzędzie, statystyki po cztery) i „Wróć”.
func subKb(group string, st *core.Instance) (string, tg.ReplyKB) {
	title, inline := menuOf(group, st)
	var kb tg.ReplyKB
	for _, row := range inline {
		var r []string
		for _, bt := range row {
			r = append(r, bt.Text)
		}
		kb = append(kb, r)
	}
	return title, append(kb, []string{kbBack})
}

// menuItemForLabel — czynność podmenu o danej etykiecie przycisku klawiatury (nil = to nie przycisk podmenu).
func menuItemForLabel(text string) *tg.Button {
	for _, g := range menuGroups {
		_, inline := menuOf(g, nil)
		for _, row := range inline {
			for i := range row {
				if row[i].Text == text {
					return &row[i]
				}
			}
		}
	}
	return nil
}

// swapMenuMsg zapamiętuje wiadomość niosącą bieżącą klawiaturę grupy i kasuje poprzednią, żeby w czacie nie zostawało menu.
func (b *Bot) swapMenuMsg(chat, mid int64) {
	if mid == 0 {
		return
	}
	b.deleteMsg(chat, b.kbMsg[chat])
	delete(b.kbMsg, chat)
	// Klawiatura pod polem zostaje po skasowaniu wiadomości, która ją ustawiła, więc wiadomość znika
	// (Telegram nie pozwala zmienić klawiatury bez wiadomości) — z krótkim opóźnieniem, żeby klawiatura zdążyła dotrzeć.
	b.deleteMsgAfter(chat, mid, kbDeleteDelay)
}

// menuAction wykonuje czynność z menu grupy: dane jak w przyciskach „m:<komenda>” i „s:<okres>”.
func (b *Bot) menuAction(st *core.Instance, from int64, data string) {
	switch {
	case data == "m:rozlicz_dni":
		b.askSettleDays(st, from)
	case strings.HasPrefix(data, "m:"):
		b.handleGroupCommand(st, from, "/"+data[2:], "")
	case strings.HasPrefix(data, "s:") && len(data) > 2:
		b.handleGroupCommand(st, from, "/statystyki", data[2:])
	}
}

// sendGroupMenu otwiera podmenu grupy: klawiatura pod polem zamiast przycisków pod wiadomością.
func (b *Bot) sendGroupMenu(st *core.Instance, group string) {
	if group == grpPomoc {
		b.sendHelp(st)
		return
	}
	title, kb := subKb(group, st)
	b.swapMenuMsg(st.GroupID, b.send(st.GroupID, title, kb))
}

// sendMainKb wraca do głównej klawiatury grupy.
func (b *Bot) sendMainKb(st *core.Instance) {
	b.swapMenuMsg(st.GroupID, b.send(st.GroupID, "📋 Menu", replyKb(st)))
	b.kbSent[st.GroupID] = true
}

// RefreshKeyboards — po starcie bota (np. po aktualizacji) odświeża klawiatury grup, których układ się zmienił.
func (b *Bot) RefreshKeyboards() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.refreshKeyboards(true)
}

func (b *Bot) sendWithReplyKb(st *core.Instance, text string) {
	kb := replyKb(st)
	b.swapMenuMsg(st.GroupID, b.send(st.GroupID, text, kb))
	b.kbSent[st.GroupID] = true
	if h := kbLayoutHash(kb); st.KbHash != h {
		st.KbHash = h
		b.save(st)
	}
}

// helpCommands — lista komend do /pomoc, pogrupowana w kolejności tabeli.
func helpCommands(people int) string {
	var sb strings.Builder
	group, shown := "", ""
	var admin []string
	for _, c := range commandTable {
		if c.Group == grpAdmin {
			admin = append(admin, "/"+c.Name)
			continue
		}
		if c.Need > people { // np. rozliczanie i bilans przy jednej osobie
			continue
		}
		if c.Group != shown {
			if group != "" {
				sb.WriteString("\n")
			}
			group, shown = c.Group, c.Group
			sb.WriteString(group + ":\n")
		}
		sb.WriteString("/" + c.Name)
		if c.Args != "" {
			sb.WriteString(" " + c.Args)
		}
		sb.WriteString(" — " + c.Help + "\n")
	}
	sb.WriteString("\nAdministracja (tylko administrator; przyciski w czacie prywatnym z botem): " + strings.Join(admin, ", "))
	return sb.String()
}

func (b *Bot) sendHelp(st *core.Instance) {
	if !b.kbSent[st.GroupID] {
		b.sendWithReplyKb(st, "📋 Menu Brygadzisty")
	}
	var intro string
	switch len(st.Participants()) {
	case 2:
		intro = "Brygadzista — jestem Waszym rachmistrzem 👷\n" +
			"Zapisuję w dzienniku, gdzie pracowaliście, i rozliczam Wasze dni robocze: pilnuję, ile dni każdy z Was ma jeszcze do odpracowania. Mogę też przygotować raporty.\n\n" +
			"Codziennie o " + st.PromptTime + " zapytam, jak minął dzień. Wpis możesz też dodać w każdej chwili. Wystarczy klikać przyciski pod polem wpisywania — komendy są dla zaawansowanych:\n\n"
	case 1:
		intro = "Brygadzista — Twój dziennik budowy 👷\n" +
			"Zapisuję, gdzie pracowałeś(-aś), i liczę dni robocze na budowach. Mogę też przygotować raporty.\n\n" +
			"Codziennie o " + st.PromptTime + " zapytam, jak minął dzień. Wpis możesz też dodać w każdej chwili. Wystarczy klikać przyciski pod polem wpisywania — komendy są dla zaawansowanych:\n\n"
	default:
		intro = "Brygadzista 👷 — dziennik, gdzie pracujecie, i liczenie dni roboczych na budowach.\n" +
			"Zacznę działać, gdy administrator oznaczy osoby: /wybierz_osoby albo panel WWW.\n\n"
	}
	b.sendTemp(st.GroupID, intro+helpCommands(len(st.Participants())), nil)
}
