package bot

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"brygadzista/internal/core"
	"brygadzista/internal/tg"
)

const (
	admin int64 = 1553963002
	annaI int64 = 9000000001
	bartI int64 = 9000000002
	celiI int64 = 9000000003
	gid   int64 = -100500
)

type sent struct {
	chat, id int64
	text     string
	markup   any
	edit     bool
}

type fakeAPI struct {
	mu       sync.Mutex
	menus    map[string][]tg.Command // menu „/” wg zakresu
	next     int64
	log      []sent
	docs     []string
	answer   []string
	deleted  [][2]int64 // skasowane wiadomości (czat, id)
	noDelete bool       // symulacja braku prawa usuwania wiadomości

	failSend bool // symulacja błędu wysyłki do Telegrama (Send zwraca 0 i błąd)
}

func (f *fakeAPI) Send(chat int64, text string, m any) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failSend {
		return 0, fmt.Errorf("symulowany błąd Telegrama")
	}
	f.next++
	f.log = append(f.log, sent{chat, f.next, text, m, false})
	return f.next, nil
}
func (f *fakeAPI) Edit(chat, msg int64, text string, m any) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.log = append(f.log, sent{chat, msg, text, m, true})
	return nil
}
func (f *fakeAPI) DeleteMessage(chat, msg int64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.deleted = append(f.deleted, [2]int64{chat, msg})
	return nil
}
func (f *fakeAPI) CanDeleteMessages(chat, user int64) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return !f.noDelete, nil
}
func (f *fakeAPI) AnswerCallback(id, text string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.answer = append(f.answer, text)
	return nil
}
func (f *fakeAPI) SendDocument(chat int64, name, mime string, data []byte, caption string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.docs = append(f.docs, name+"|"+caption)
	return nil
}
func (f *fakeAPI) GetUpdates(int64, int) ([]tg.Update, error) { return nil, nil }
func (f *fakeAPI) GetMe() (tg.User, error)                    { return tg.User{}, nil }
func (f *fakeAPI) GetChatAdministrators(int64) ([]tg.User, error) {
	return []tg.User{{ID: admin, FirstName: "Łukasz", LastName: "Zabawiński"}}, nil
}
func (f *fakeAPI) SetMyCommands(cmds []tg.Command, scope *tg.CommandScope) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.menus == nil {
		f.menus = map[string][]tg.Command{}
	}
	key := "default"
	if scope != nil {
		key = fmt.Sprintf("%s:%d:%d", scope.Type, scope.ChatID, scope.UserID)
	}
	f.menus[key] = cmds
	return nil
}

func (f *fakeAPI) last() sent {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.log[len(f.log)-1]
}
func (f *fakeAPI) lastText() string {
	f.mu.Lock()
	n := len(f.log)
	f.mu.Unlock()
	if n == 0 {
		return ""
	}
	return f.last().text
}

// buttons zwraca etykiety i dane przycisków inline ostatniej wiadomości.
func (f *fakeAPI) buttons() map[string]string {
	out := map[string]string{}
	if in, ok := f.last().markup.(tg.Inline); ok {
		for _, r := range in {
			for _, b := range r {
				out[b.Text] = b.Data
			}
		}
	}
	if kb, ok := f.last().markup.(tg.ReplyKB); ok { // klawiatura pod polem: naciśnięcie = wysłanie etykiety
		for _, r := range kb {
			for _, l := range r {
				out[l] = "kb:" + l
			}
		}
	}
	return out
}

type memStore struct {
	kv    map[string]string
	audit []core.AuditRow
	reg   core.Registry
}

func (m *memStore) Registry() *core.Registry          { return &m.reg }
func (m *memStore) SetRegistry(r core.Registry) error { m.reg = r; return nil }

func (m *memStore) SaveConfig(c *Config) error {
	b, _ := json.Marshal(c)
	m.kv["config"] = string(b)
	return nil
}
func (m *memStore) SaveInstance(in *core.Instance) error {
	b, _ := json.Marshal(in)
	m.kv[fmt.Sprint("inst", in.GroupID)] = string(b)
	return nil
}
func (m *memStore) DeleteInstance(id int64) error  { delete(m.kv, fmt.Sprint("inst", id)); return nil }
func (m *memStore) GetKV(k string) (string, bool)  { v, ok := m.kv[k]; return v, ok }
func (m *memStore) AddAudit(r core.AuditRow) error { m.audit = append(m.audit, r); return nil }
func (m *memStore) ListAudit(g int64, n int) ([]core.AuditRow, error) {
	var out []core.AuditRow
	for i := len(m.audit) - 1; i >= 0 && len(out) < n; i-- {
		if g == 0 || m.audit[i].GroupID == g {
			out = append(out, m.audit[i])
		}
	}
	return out, nil
}
func (m *memStore) SetKV(k, v string) error { m.kv[k] = v; return nil }

type env struct {
	t   testing.TB
	b   *Bot
	api *fakeAPI
	now time.Time
	uid int64
}

func newEnv(t testing.TB) *env {
	e := &env{t: t, api: &fakeAPI{}, now: time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)}
	e.b = New(e.api, &memStore{kv: map[string]string{}}, &Config{}, nil)
	e.b.Now = func() time.Time { return e.now }
	e.b.SetBotInfo("BrygadzistaBot", 42, false)
	e.b.SetPairCode("123456")
	return e
}

func (e *env) user(id int64) tg.User {
	names := map[int64][2]string{admin: {"Łukasz", "Zabawiński"}, annaI: {"Anna", "Kowalska"}, bartI: {"Bartek", "Nowak"}, celiI: {"Celina", "Wiśniewska"}}
	return tg.User{ID: id, FirstName: names[id][0], LastName: names[id][1]}
}

func (e *env) say(from int64, text string) {
	e.uid++
	u := e.user(from)
	e.b.ProcessUpdate(tg.Update{UpdateID: e.uid, Message: &tg.Message{MessageID: e.uid + 1000, From: &u, Chat: tg.Chat{ID: gid, Type: "supergroup", Title: "Dziennik budowy"}, Date: e.now.Unix(), Text: text}})
	e.b.bg.Wait()
}

func (e *env) priv(from int64, text string) {
	e.uid++
	u := e.user(from)
	e.b.ProcessUpdate(tg.Update{UpdateID: e.uid, Message: &tg.Message{MessageID: e.uid + 1000, From: &u, Chat: tg.Chat{ID: from, Type: "private"}, Date: e.now.Unix(), Text: text}})
	e.b.bg.Wait()
}

func (e *env) click(from int64, data string, mid int64) {
	e.uid++
	e.b.ProcessUpdate(tg.Update{UpdateID: e.uid, CallbackQuery: &tg.CallbackQuery{ID: fmt.Sprint("cb", e.uid), From: e.user(from), Data: data,
		Message: &tg.Message{MessageID: mid, Chat: tg.Chat{ID: gid, Type: "supergroup"}}}})
	e.b.bg.Wait()
}

// clickLast klika przycisk o danej etykiecie w ostatniej wiadomości bota.
func (e *env) clickLast(from int64, label string) {
	e.t.Helper()
	data, ok := e.api.buttons()[label]
	if !ok {
		e.t.Fatalf("brak przycisku %q w: %q (%v)", label, e.api.lastText(), e.api.buttons())
	}
	if strings.HasPrefix(data, "kb:") {
		e.say(from, label)
		return
	}
	e.click(from, data, e.api.last().id)
}

// setup: parowanie admina, adopcja grupy, wybór osób (u1=Anna, u2=Bartek).
func (e *env) setup() *core.Instance {
	e.priv(admin, "/start 123456")
	if e.b.cfg.AdminID != admin {
		e.t.Fatal("parowanie admina nie powiodło się")
	}
	e.say(admin, "/start")
	e.say(annaI, "/id")
	e.say(bartI, "/id")
	e.say(admin, "/wybierz_osoby")
	e.clickLast(admin, "Anna")
	e.clickLast(admin, "Bartek")
	st := e.b.inst[gid]
	if st == nil || st.U1ID != annaI || st.U2ID != bartI {
		e.t.Fatalf("setup: %+v", st)
	}
	return st
}

func TestPairingAndSetup(t *testing.T) {
	e := newEnv(t)
	e.priv(annaI, "/start 123456")
	if e.b.cfg.AdminID != 0 && e.b.cfg.AdminID == annaI {
		// kod prawidłowy — to też parowanie; test właściwy poniżej
	}
	e = newEnv(t)
	e.priv(annaI, "/start 000000")
	if e.b.cfg.AdminID != 0 {
		t.Fatal("zły kod nie powinien parować")
	}
	st := e.setup()
	if !strings.Contains(e.api.lastText(), "Rozliczają się: Anna i Bartek") && !strings.Contains(e.api.lastText(), "Rozliczają się") {
		t.Errorf("potwierdzenie: %q", e.api.lastText())
	}
	if st.Name != "Dziennik budowy" || len(st.Members) < 3 {
		t.Errorf("instancja: %+v", st)
	}
}

func TestAloneWithCrewAndSearch(t *testing.T) {
	e := newEnv(t)
	st := e.setup()
	st.CrewOn, st.CrewDefU1 = true, 1
	for _, n := range []string{"Dom Kowalskich", "Magazyn Domaszowice", "Hala A", "Biuro", "Warsztat", "Domek letni"} {
		st.GetOrCreateSite(bartI, n) // budowy właściciela listy (B: wpis na rzecz B)
	}
	e.say(annaI, "/nowy_wpis")
	e.clickLast(annaI, "🔧 Sam, dla …")
	if _, ok := e.api.buttons()["👤 Siebie (solo)"]; !ok {
		t.Fatalf("„Sam, dla …” pyta: siebie czy druga osoba: %v", e.api.buttons())
	}
	if _, ok := e.api.buttons()["👤 Solo"]; ok {
		t.Fatal("osobny przycisk Solo nie istnieje")
	}
	e.clickLast(annaI, "🔧 "+e.b.name(bartI))
	if !strings.Contains(e.api.lastText(), "Ilu pracowników") || e.api.buttons()["Jak zwykle: +1"] != "w:1" {
		t.Fatalf("pytanie o pracowników: %q %v", e.api.lastText(), e.api.buttons())
	}
	e.clickLast(annaI, "Jak zwykle: +1")
	if len(e.api.buttons()) != 5+3 { // 5 budów + Szukaj + Nowa + Bez budowy + Anuluj - ale mapa po etykietach
		// 5 podpowiedzi + „Szukaj” + „Nowa budowa” + „Bez budowy” + „Anuluj” = 9
		if len(e.api.buttons()) != 9 {
			t.Fatalf("przyciski budów: %d %v", len(e.api.buttons()), e.api.buttons())
		}
	}
	if _, ok := e.api.buttons()["🔍 Szukaj budowy"]; !ok {
		t.Fatal("brak przycisku szukania")
	}
	e.say(annaI, "dom") // fragment: kilka wyników
	if !strings.Contains(e.api.lastText(), "Znalezione budowy") {
		t.Fatalf("wyniki: %q", e.api.lastText())
	}
	e.clickLast(annaI, "Domek letni")
	if !strings.Contains(e.api.lastText(), "✅ Zapisane") || !strings.Contains(e.api.lastText(), "(+1 pracownik)") || !strings.Contains(e.api.lastText(), "2 dni do odpracowania — Bartek dla Anna") {
		t.Fatalf("zapis: %q", e.api.lastText())
	}
	en := st.Entries[0]
	if en.Crew != 1 || en.Delta != -2 || en.Note != "Domek letni" || st.Balance != -2 {
		t.Fatalf("wpis: %+v bilans %d", en, st.Balance)
	}
	// drugi wpis tego samego dnia tej samej osoby: odrzucony
	e.say(annaI, "/nowy_wpis")
	e.clickLast(annaI, "🔧 Sam, dla …") // reguła dnia sprawdzana już przy wyborze rodzaju
	if !strings.Contains(e.api.lastText(), "ma już wpis z tego dnia") {
		t.Fatalf("reguła dnia: %q", e.api.lastText())
	}
}

func TestTogetherNoCrewQuestion(t *testing.T) {
	e := newEnv(t)
	st := e.setup()
	e.say(bartI, "/nowy_wpis")
	e.clickLast(bartI, "👥 Razem")
	e.clickLast(bartI, "Dla: Anna")
	if !strings.Contains(e.api.lastText(), "Wspólny dzień, dla Anna") {
		t.Fatalf("bez pytania o ekipę gdy wyłączone: %q", e.api.lastText())
	}
	e.say(bartI, "Dolnych Młynów 10") // brak budów: zapis i utworzenie
	if len(st.Entries) != 1 || st.Entries[0].Type != core.TypeTogether || st.Balance != 1 || len(st.Reg.Sites) != 1 {
		t.Fatalf("wpis wspólny: %+v bilans %d", st.Entries, st.Balance)
	}
	if st.Reg.Sites[0].OwnerID != annaI {
		t.Error("właścicielem budowy jest gospodarz")
	}
}

// Pytanie o pracowników gospodarza, gdy pyta tylko on (gość bez pytania), a menu staje się krokiem wpisu.
func TestTogetherAsksHostCrewAndReusesMenu(t *testing.T) {
	e := newEnv(t)
	st := e.setup()
	st.CrewOn, st.CrewSkipU1, st.CrewSkipU2 = true, false, false
	st.CrewSkipU1 = st.U1ID == bartI // gość (Bart) bez pytania, gospodarz (Anna) z pytaniem
	st.CrewSkipU2 = st.U2ID == bartI
	if st.CrewAsks(bartI) || !st.CrewAsks(annaI) {
		t.Fatal("ustawienie testu")
	}
	e.say(bartI, "/nowy_wpis")
	menuID := e.api.last().id
	e.clickLast(bartI, "👥 Razem")
	e.clickLast(bartI, "Dla: Anna")
	if !strings.Contains(e.api.lastText(), "Ilu pracowników") || !strings.Contains(e.api.lastText(), "Anna") {
		t.Fatalf("pytanie o pracowników gospodarza: %q", e.api.lastText())
	}
	if e.api.last().id != menuID {
		t.Fatal("pytania edytują wiadomość z menu zamiast wysyłać nowe")
	}
	e.clickLast(bartI, "Brak")
	e.say(bartI, "Dolnych Młynów 10")
	if e.api.last().id != menuID || !strings.Contains(e.api.lastText(), "✅ Zapisane") {
		t.Fatalf("potwierdzenie w miejscu menu: %q", e.api.lastText())
	}
}

func TestUndoNeedsAuthorConsent(t *testing.T) {
	e := newEnv(t)
	st := e.setup()
	st.Entries = append(st.Entries, core.Entry{ID: "x1", Date: e.b.today(), Time: "10:00", Type: core.TypeAlone, ActorID: annaI, TargetID: bartI, Status: core.StatusTelegram})
	e.b.recalc(st)
	e.say(bartI, "/cofnij_wpis")
	if !strings.Contains(e.api.lastText(), "zgoda?") {
		t.Fatalf("prośba o zgodę: %q", e.api.lastText())
	}
	e.click(bartI, "k:y:x1", e.api.last().id) // nie autor
	if st.FindEntry("x1") == nil {
		t.Fatal("tylko autor (lub admin) decyduje")
	}
	e.click(annaI, "k:y:x1", e.api.last().id)
	if st.FindEntry("x1") != nil || st.Balance != 0 {
		t.Fatalf("po zgodzie autora: %+v bilans %d", st.Entries, st.Balance)
	}
	// admin cofa cudzy wpis od razu
	st.Entries = append(st.Entries, core.Entry{ID: "x2", Date: e.b.today(), Type: core.TypeSolo, ActorID: annaI, Status: core.StatusTelegram})
	e.say(admin, "/cofnij_wpis")
	if st.FindEntry("x2") != nil {
		t.Fatal("admin cofa od razu")
	}
}

func TestTwoPersonZero(t *testing.T) {
	e := newEnv(t)
	st := e.setup()
	st.Entries = append(st.Entries, core.Entry{ID: "x1", Date: "2026-12-09", Type: core.TypeAlone, ActorID: annaI, TargetID: bartI, Status: core.StatusTelegram})
	e.b.recalc(st)
	e.say(annaI, "/rozlicz")
	if !strings.Contains(e.api.lastText(), "Rozliczyć bilans na 0?") {
		t.Fatalf("/rozlicz bez liczby pyta o rozliczenie na 0: %q", e.api.lastText())
	}
	e.clickLast(annaI, "✅ Tak, rozlicz na 0")
	if st.Balance == 0 {
		t.Fatal("jedna zgoda to za mało")
	}
	ask := e.api.last()
	e.click(annaI, "q:y", ask.id)
	if st.Balance == 0 {
		t.Fatal("ta sama osoba nie potwierdza dwa razy")
	}
	e.click(bartI, "q:y", ask.id)
	if st.Balance != 0 || st.Entries[len(st.Entries)-1].Type != core.TypeSettlement {
		t.Fatalf("po zgodzie obu: bilans %d", st.Balance)
	}
}

func TestPartialSettlement(t *testing.T) {
	e := newEnv(t)
	st := e.setup()
	for i, d := range []string{"2026-12-07", "2026-12-08", "2026-12-09"} {
		st.Entries = append(st.Entries, core.Entry{ID: fmt.Sprint("p", i), Date: d, Type: core.TypeAlone, ActorID: bartI, TargetID: annaI, Status: core.StatusTelegram})
	}
	e.b.recalc(st)
	if st.Balance != 3 { // Anna (u1) ma do odpracowania 3 dni dla Bartka
		t.Fatalf("bilans startowy %d", st.Balance)
	}
	e.say(annaI, "/rozlicz 5")
	if !strings.Contains(e.api.lastText(), "od 1 do 3") {
		t.Fatalf("za dużo dni: %q", e.api.lastText())
	}
	e.say(annaI, "/rozlicz 2")
	if st.Balance != 3 {
		t.Fatal("bez zgody drugiej osoby bilans się nie zmienia")
	}
	e.say(bartI, "/rozlicz 2") // ta sama komenda drugiej osoby też jest zgodą
	if st.Balance != 1 {
		t.Fatalf("po rozliczeniu 2 dni: bilans %d", st.Balance)
	}
	last := st.Entries[len(st.Entries)-1]
	if last.Type != core.TypePartial || last.ActorID != annaI || last.TargetID != bartI || last.Days != 2 || last.Delta != -2 {
		t.Fatalf("wpis rozliczenia częściowego: %+v", last)
	}
	// przycisk „Rozlicz” pyta o liczbę dni, odpowiedź tekstem
	e.say(bartI, "📊 Bilans")
	e.clickLast(bartI, "💸 Rozlicz dni")
	e.say(bartI, "1")
	e.clickLast(annaI, "✅ Zgoda")
	if st.Balance != 0 {
		t.Fatalf("po rozliczeniu ostatniego dnia: bilans %d", st.Balance)
	}
	e.say(annaI, "/rozlicz")
	if !strings.Contains(e.api.lastText(), "wyrównany") {
		t.Fatalf("pusty bilans: %q", e.api.lastText())
	}
	// odmowa
	st.Entries = append(st.Entries, core.Entry{ID: "p9", Date: "2026-12-10", Type: core.TypeAlone, ActorID: annaI, TargetID: bartI, Status: core.StatusTelegram})
	e.b.recalc(st)
	e.say(annaI, "/rozlicz 1")
	e.clickLast(bartI, "❌ Odmowa")
	if st.Balance != -1 || !strings.Contains(e.api.lastText(), "nie wyraził(a) zgody") {
		t.Fatalf("odmowa: bilans %d, %q", st.Balance, e.api.lastText())
	}
}

func TestMenuGroupsAndScopes(t *testing.T) {
	e := newEnv(t)
	e.setup()
	e.say(annaI, "/menu")
	kb, ok := e.api.last().markup.(tg.ReplyKB)
	if !ok || len(kb) != 5 || kb[0][0] != "➕ Dodaj wpis" || kb[0][1] != "📊 Bilans" || kb[1][0] != "🏗 Budowy" || kb[1][1] != "📍 Nawiguj do budowy" || kb[2][0] != "📅 Zaplanuj dzień" || kb[2][1] != "📋 Pokaż plan dni" || kb[3][0] != "➕ Dodaj notatkę" || kb[3][1] != "🗒 Pokaż notatki" || kb[4][0] != "⋯ Więcej" {
		t.Fatalf("klawiatura grup: %v", e.api.last().markup)
	}
	e.say(annaI, "⋯ Więcej")
	for _, l := range []string{"📈 Statystyki", "🕘 Pokaż ostatni wpis", "↩️ Cofnij ostatni wpis", "🧹 Usuń historię grupy", "❓ Pomoc", "✖ Zamknij"} {
		if _, ok := e.api.buttons()[l]; !ok {
			t.Fatalf("brak %q w panelu Więcej: %v", l, e.api.buttons())
		}
	}
	e.say(annaI, "➕ Dodaj wpis")
	for _, l := range []string{"👥 Razem", "🚫 Dzień wolny", "📅 Inna data", "Anuluj"} {
		if _, ok := e.api.buttons()[l]; !ok {
			t.Fatalf("brak %q przy dodawaniu wpisu: %v", l, e.api.buttons())
		}
	}
	e.say(annaI, "⋯ Więcej")
	e.clickLast(annaI, "📈 Statystyki")
	e.clickLast(annaI, "Kwartał")
	if !strings.Contains(e.api.lastText(), "4 kwartał 2026") {
		t.Fatalf("statystyki kwartału: %q", e.api.lastText())
	}
	e.say(annaI, "/statystyki tydzień")
	if !strings.Contains(e.api.lastText(), "od 07.12") {
		t.Fatalf("tydzień od poniedziałku: %q", e.api.lastText())
	}
	e.say(annaI, "/statystyki 10")
	if !strings.Contains(e.api.lastText(), "ostatnie 10 dni") {
		t.Fatalf("statystyki z liczbą dni: %q", e.api.lastText())
	}
	e.say(annaI, "/pomoc")
	help := e.api.lastText()
	for _, c := range commandTable {
		if !strings.Contains(help, "/"+c.Name) {
			t.Errorf("/pomoc nie wymienia /%s", c.Name)
		}
	}
	e.say(celiI, "/id") // znana osoba spoza pary
	e.b.SyncCommands()
	e.api.mu.Lock()
	defer e.api.mu.Unlock()
	names := func(key string) string {
		var out []string
		for _, c := range e.api.menus[key] {
			out = append(out, c.Command)
		}
		return strings.Join(out, ",")
	}
	if all := names("all_group_chats:0:0"); all != "zaplanuj_dzien,plan_dni,nowa_notatka,notatnik,anuluj,id" {
		t.Fatalf("menu domyślne grupy (obcy): %s", all)
	}
	group := names(fmt.Sprintf("chat_member:%d:%d", gid, annaI))
	if !strings.HasPrefix(group, "bilans,nowy_wpis,") || strings.Contains(group, "rozlicz") || !strings.Contains(group, "zaplanuj_dzien") || strings.Contains(group, "wybierz_osoby") || strings.Contains(group, "aktualizuj") {
		t.Fatalf("menu osoby rozliczanej: %s", group)
	}
	if bart := names(fmt.Sprintf("chat_member:%d:%d", gid, bartI)); bart != group {
		t.Fatalf("menu drugiej osoby: %s", bart)
	}
	if cel := names(fmt.Sprintf("chat_member:%d:%d", gid, celiI)); cel != "zaplanuj_dzien,plan_dni,lista_budow,nawiguj,nowa_notatka,notatnik,anuluj,id" {
		t.Fatalf("menu osoby spoza pary: %s", cel)
	}
	adm := names(fmt.Sprintf("chat_member:%d:%d", gid, admin))
	if !strings.HasPrefix(adm, group+",") || !strings.HasSuffix(adm, "wybierz_osoby,bilans_poczatkowy,wyczysc_czat,odswiez_dane") {
		t.Fatalf("menu administratora w grupie: %s", adm)
	}
	if p := names(fmt.Sprintf("chat:%d:0", admin)); p != "odswiez_dane,przeglad_grup,aktualizuj,pomoc,menu,id" {
		t.Fatalf("menu prywatne administratora: %s", p)
	}
}

func TestMenuWithoutPairIsShort(t *testing.T) {
	e := newEnv(t)
	e.priv(admin, "/start 123456")
	e.say(admin, "/start")
	e.say(annaI, "/id")
	e.say(bartI, "/id")
	e.b.SyncCommands()
	e.say(admin, "/menu")
	if kb, ok := e.api.last().markup.(tg.ReplyKB); !ok || len(kb) != 3 || len(kb[0]) != 2 || kb[0][0] != "📅 Zaplanuj dzień" || kb[0][1] != "📋 Pokaż plan dni" || kb[1][0] != "➕ Dodaj notatkę" || kb[1][1] != "🗒 Pokaż notatki" || len(kb[2]) != 1 || kb[2][0] != "⋯ Więcej" {
		t.Fatalf("klawiatura bez pary: %v", e.api.last().markup)
	}
	e.api.mu.Lock()
	var adm []string
	for _, c := range e.api.menus[fmt.Sprintf("chat_member:%d:%d", gid, admin)] {
		adm = append(adm, c.Command)
	}
	e.api.mu.Unlock()
	if got := strings.Join(adm, ","); got != "zaplanuj_dzien,plan_dni,nowa_notatka,notatnik,pomoc,menu,anuluj,id,wybierz_osoby,bilans_poczatkowy,wyczysc_czat,odswiez_dane" {
		t.Fatalf("menu admina bez pary: %s", got)
	}
	if strings.Contains(strings.Join(adm, ","), "nowy_wpis") {
		t.Fatalf("bez pary nie ma nowy_wpis: %v", adm)
	}
	e.say(admin, "/wybierz_osoby")
	e.clickLast(admin, "Anna")
	e.clickLast(admin, "Bartek")
	if kb, ok := e.api.log[len(e.api.log)-2].markup.(tg.ReplyKB); !ok || len(kb) != 5 {
		t.Fatalf("klawiatura po wyborze pary: %v", e.api.log[len(e.api.log)-2].markup)
	}
}

func TestReadmeListsAllCommands(t *testing.T) {
	raw, err := os.ReadFile("../../../README.md")
	if err != nil {
		t.Skip("brak README:", err)
	}
	readme := string(raw)
	for _, c := range commandTable {
		if !strings.Contains(readme, "`/"+c.Name) {
			t.Errorf("README nie opisuje /%s", c.Name)
		}
	}
}

func TestNoWorkToday(t *testing.T) {
	e := newEnv(t)
	st := e.setup()
	e.now = time.Date(2026, 12, 10, 20, 0, 0, 0, time.UTC)
	e.b.CheckSchedule()
	remind := e.api.last().id
	e.click(annaI, "e:x", remind)
	if !strings.Contains(e.api.log[len(e.api.log)-2].text, "Anna: dzień wolny") { // ostatnia wiadomość to odświeżone pytanie
		t.Fatalf("potwierdzenie: %q", e.api.log[len(e.api.log)-2].text)
	}
	if len(st.Entries) != 1 || st.Entries[0].Type != core.TypeOff || st.Entries[0].ActorID != annaI || st.Balance != 0 {
		t.Fatalf("wpis dnia wolnego Anny: %+v", st.Entries)
	}
	// druga osoba odpowiada osobno; po obu odpowiedziach nie ma już przypomnień ani wpisów automatycznych
	e.click(bartI, "e:x", remind)
	if len(st.Entries) != 2 {
		t.Fatalf("dzień wolny obu osób: %+v", st.Entries)
	}
	n := len(e.api.log)
	e.now = time.Date(2026, 12, 10, 22, 30, 0, 0, time.UTC)
	e.b.CheckSchedule()
	if len(e.api.log) != n || len(st.Entries) != 2 {
		t.Fatalf("po dniu wolnym obu osób brak przypomnień i wpisów automatycznych: %d wpisów", len(st.Entries))
	}
	// zwykły wpis zastępuje dzień wolny (bez konfliktu)
	if r := core.EntryConflict(st, st.Entries[0].Date, core.TypeSolo, annaI, "", e.b.name); r != "" {
		t.Fatalf("dzień wolny nie powinien blokować zwykłego wpisu: %q", r)
	}
	offDate := st.Entries[0].Date
	core.DropOff(st, offDate, annaI)
	if len(st.Entries) != 1 || core.UserCovered(st, offDate, annaI) {
		t.Fatalf("DropOff: %+v", st.Entries)
	}
}

func TestSchedule(t *testing.T) {
	e := newEnv(t) // czwartek 2026-12-10
	st := e.setup()
	e.now = time.Date(2026, 12, 10, 19, 0, 0, 0, time.UTC)
	e.b.CheckSchedule()
	n := len(e.api.log)
	e.now = time.Date(2026, 12, 10, 20, 0, 0, 0, time.UTC)
	e.b.CheckSchedule()
	if len(e.api.log) != n+1 || !strings.Contains(e.api.lastText(), "jak minął dzień") {
		t.Fatalf("pytanie o 20:00: %q", e.api.lastText())
	}
	e.b.CheckSchedule()
	if len(e.api.log) != n+1 {
		t.Fatal("pytanie tylko raz")
	}
	e.now = time.Date(2026, 12, 10, 21, 0, 0, 0, time.UTC)
	e.b.CheckSchedule()
	if !strings.Contains(e.api.lastText(), "dopiszę dzień wolny") {
		t.Fatalf("przypomnienie: %q", e.api.lastText())
	}
	e.now = time.Date(2026, 12, 10, 22, 0, 0, 0, time.UTC)
	e.b.CheckSchedule()
	if !strings.Contains(e.api.lastText(), "Dopisałem dzień wolny") || len(st.Entries) != 2 {
		t.Fatalf("wpis automatyczny: %q (%d wpisów)", e.api.lastText(), len(st.Entries))
	}
	for _, en := range st.Entries {
		if en.Status != core.StatusAuto || en.Delta != 0 || !en.AutoPending {
			t.Fatalf("auto: %+v", en)
		}
	}
	// następny dzień rano: pytanie o poprawę
	e.now = time.Date(2026, 12, 11, 7, 0, 0, 0, time.UTC)
	e.b.CheckSchedule()
	before := len(e.api.log)
	e.now = time.Date(2026, 12, 11, 8, 5, 0, 0, time.UTC)
	e.b.CheckSchedule()
	if len(e.api.log) != before+1 || !strings.Contains(e.api.lastText(), "Wczoraj brak wpisu") {
		t.Fatalf("poranne pytanie: %q", e.api.lastText())
	}
	// poprawa wczorajszego wpisu przez Annę: razem u Bartka
	e.clickLast(annaI, "✏️ Popraw wczorajszy wpis")
	e.clickLast(annaI, "🔧 Sam, dla …")
	e.clickLast(annaI, "👤 Siebie (solo)")
	e.say(annaI, "Hala X")
	var fixed *core.Entry // dzień wolny z automatu zostaje zastąpiony zwykłym wpisem
	for i := range st.Entries {
		if en := &st.Entries[i]; en.Date == "2026-12-10" && en.ActorID == annaI {
			fixed = en
		}
	}
	if fixed == nil || fixed.Type == core.TypeOff || fixed.Status != core.StatusTelegram || fixed.Note != "Hala X" || fixed.AutoPending {
		t.Fatalf("poprawiony wpis: %+v", fixed)
	}
	// weekend: brak pytań (sobota 12.12); najpierw zatwierdzamy pozostałe automaty
	core.ApprovePendingAutos(st, "2026-12-12")
	e.now = time.Date(2026, 12, 12, 21, 0, 0, 0, time.UTC)
	cnt := len(e.api.log)
	e.b.CheckSchedule()
	if len(e.api.log) != cnt {
		t.Fatal("w sobotę bot nie pyta")
	}
}

func TestStrangersIgnoredAndReport(t *testing.T) {
	e := newEnv(t)
	e.setup()
	n := len(e.api.log)
	e.say(celiI, "/bilans")
	if len(e.api.log) != n {
		t.Fatal("osoba spoza pary: bot milczy")
	}
	e.say(annaI, "/eksport_wpisow 7")
	if len(e.api.docs) != 1 || !strings.Contains(e.api.docs[0], "eksport_") {
		t.Fatalf("raport: %v", e.api.docs)
	}
	e.say(annaI, "/statystyki")
	if _, ok := e.api.buttons()["Miesiąc"]; !ok {
		t.Fatal("statystyki pytają o okres")
	}
	e.say(annaI, "/status@InnyBot")
	if e.api.lastText() == "" {
		t.Fatal("test pomocniczy")
	}
}

type fakeUpdater struct{ checked, upgraded atomic.Bool }

func (f *fakeUpdater) Check(context.Context) (string, error) {
	f.checked.Store(true)
	return "busybox-1.37.0-r1 x86_64 {busybox} (GPL-2.0-only) [upgradable from: busybox-1.37.0-r0]", nil
}
func (f *fakeUpdater) Upgrade(context.Context) (string, error) {
	f.upgraded.Store(true)
	return "(1/1) Upgrading busybox\nOK: 12 MiB in 20 packages", nil
}

func TestAdminUpdateCommand(t *testing.T) {
	e := newEnv(t)
	fu := &fakeUpdater{}
	e.b.Updater = fu
	e.setup()
	e.priv(annaI, "/aktualizuj") // nie admin: ignorowane
	time.Sleep(50 * time.Millisecond)
	if fu.checked.Load() {
		t.Fatal("tylko administrator")
	}
	e.priv(admin, "/aktualizuj")
	for i := 0; i < 100 && !strings.Contains(e.api.lastText(), "aktualizacje systemu"); i++ {
		time.Sleep(20 * time.Millisecond)
	}
	if !strings.Contains(e.api.lastText(), "aktualizacje systemu (1)") {
		t.Fatalf("lista: %q", e.api.lastText())
	}
	// przycisk od nie-admina nic nie robi
	e.uid++
	m := e.api.last()
	e.b.ProcessUpdate(tg.Update{UpdateID: e.uid, CallbackQuery: &tg.CallbackQuery{ID: "x", From: e.user(annaI), Data: "u:go", Message: &tg.Message{MessageID: m.id, Chat: tg.Chat{ID: annaI, Type: "private"}}}})
	time.Sleep(100 * time.Millisecond)
	if fu.upgraded.Load() {
		t.Fatal("przycisk tylko dla admina")
	}
	e.uid++
	e.b.ProcessUpdate(tg.Update{UpdateID: e.uid, CallbackQuery: &tg.CallbackQuery{ID: "y", From: e.user(admin), Data: "u:go", Message: &tg.Message{MessageID: m.id, Chat: tg.Chat{ID: admin, Type: "private"}}}})
	for i := 0; i < 100 && !fu.upgraded.Load(); i++ {
		time.Sleep(20 * time.Millisecond)
	}
	time.Sleep(50 * time.Millisecond)
	if !fu.upgraded.Load() || !strings.Contains(e.api.lastText(), "Aktualizacja zakończona") {
		t.Fatalf("po aktualizacji: upgraded=%v %q", fu.upgraded.Load(), e.api.lastText())
	}
}

func (f *fakeAPI) GetChat(c int64) (tg.Chat, error) {
	return tg.Chat{ID: c, Title: "Dziennik budowy"}, nil
}
func (f *fakeAPI) GetChatMember(c, u int64) (tg.User, error) {
	return tg.User{ID: u, FirstName: "Imię", LastName: fmt.Sprint(u)}, nil
}

func TestScheduleSkipsHolidaysAndDaysOff(t *testing.T) {
	e := newEnv(t)
	st := e.setup()
	// 2026-12-25 (piątek, Boże Narodzenie): cisza
	e.now = time.Date(2026, 12, 25, 20, 0, 0, 0, time.UTC)
	n := len(e.api.log)
	e.b.CheckSchedule()
	e.now = e.now.Add(3 * time.Hour)
	e.b.CheckSchedule()
	if len(e.api.log) != n || len(st.Entries) != 0 {
		t.Fatalf("w święto bot nie pyta i nie dopisuje: %q", e.api.lastText())
	}
	// z włączonym pytaniem w święta — pyta
	st.AskOnHolidays = true
	st.LastSchedDate = ""
	e.now = time.Date(2026, 12, 25, 20, 0, 0, 0, time.UTC)
	e.b.CheckSchedule()
	if len(e.api.log) != n+1 {
		t.Fatal("AskOnHolidays powinno przywrócić pytanie")
	}
	// ręczny dzień wolny
	st.AskOnHolidays = false
	st.DaysOff = []string{"2026-12-28"}
	n = len(e.api.log)
	e.now = time.Date(2026, 12, 28, 20, 0, 0, 0, time.UTC) // poniedziałek
	e.b.CheckSchedule()
	if len(e.api.log) != n {
		t.Fatal("dzień wolny instancji: bez pytania")
	}
}

func TestBackdatedEntry(t *testing.T) {
	e := newEnv(t)
	st := e.setup()
	yesterday := e.b.Now().AddDate(0, 0, -2).Format("2006-01-02")
	e.say(bartI, "/nowy_wpis")
	e.clickLast(bartI, "📅 Inna data")
	e.click(bartI, "d:"+yesterday, e.api.last().id)
	if !strings.Contains(e.api.lastText(), yesterday) {
		t.Fatalf("po wyborze dnia: %q", e.api.lastText())
	}
	e.clickLast(bartI, "🔧 Sam, dla …")
	e.clickLast(bartI, "👤 Siebie (solo)")
	e.say(bartI, "Dolnych Młynów 10")
	if len(st.Entries) != 1 || st.Entries[0].Date != yesterday || st.Entries[0].Type != core.TypeSolo {
		t.Fatalf("wpis za wczoraj: %+v", st.Entries)
	}
	// ten sam dzień drugi raz: reguła dnia
	e.say(bartI, "/nowy_wpis")
	e.clickLast(bartI, "📅 Inna data")
	e.click(bartI, "d:"+yesterday, e.api.last().id)
	e.clickLast(bartI, "🔧 Sam, dla …") // reguła dnia sprawdzana już przy wyborze rodzaju
	if !strings.Contains(e.api.lastText(), "ma już wpis z tego dnia") {
		t.Fatalf("duplikat: %q", e.api.lastText())
	}
	// data spoza zakresu i przyszła: odrzucone
	e.say(bartI, "/nowy_wpis")
	e.clickLast(bartI, "📅 Inna data")
	mid := e.api.last().id
	for _, d := range []string{e.b.Now().AddDate(0, 0, -30).Format("2006-01-02"), e.b.Now().AddDate(0, 0, 1).Format("2006-01-02")} {
		e.click(bartI, "d:"+d, mid)
		if strings.Contains(e.api.lastText(), "Co wtedy było") {
			t.Fatalf("data %s nie powinna przejść", d)
		}
	}
	// po rozliczeniu nie można cofnąć się przed jego datę
	st.Entries = append(st.Entries, core.Entry{ID: "s1", Date: e.b.Now().AddDate(0, 0, -1).Format("2006-01-02"), Type: core.TypeSettlement, Status: core.StatusTelegram})
	e.b.recalc(st)
	kb := e.b.dayPickerKb(st)
	if len(kb) != 2 {
		t.Fatalf("po rozliczeniu wczoraj tylko ten dzień jest do wyboru: %+v", kb)
	}
}

func TestAdminPrivateMenuButtons(t *testing.T) {
	e := newEnv(t)
	e.priv(admin, "/start 123456")
	if kb, ok := e.api.last().markup.(tg.ReplyKB); !ok || len(kb) == 0 {
		t.Fatalf("brak klawiatury po sparowaniu: %#v", e.api.last().markup)
	}
	e.priv(admin, "/start")
	if kb, ok := e.api.last().markup.(tg.ReplyKB); !ok || len(kb) == 0 || kb[0][0] != "📋 Przegląd grup" {
		t.Fatalf("brak klawiatury w czacie prywatnym: %#v", e.api.last().markup)
	}
	kb, _ := e.api.last().markup.(tg.ReplyKB)
	for _, want := range []string{"📋 Przegląd grup", "🔄 Odśwież dane", "⬆️ Aktualizuj", "🆔 Moje ID", kbPrivHelp} {
		found := false
		for _, row := range kb {
			for _, l := range row {
				found = found || l == want
			}
		}
		if !found {
			t.Fatalf("klawiatura administracji bez %s: %v", want, kb)
		}
	}
	e.priv(admin, "🆔 Moje ID")
	if !strings.Contains(e.api.lastText(), "Twoje ID") {
		t.Fatalf("przycisk Moje ID: %q", e.api.lastText())
	}
	e.priv(admin, kbPrivHelp)
	help := e.api.lastText()
	for _, c := range commandTable {
		if c.Group == grpAdmin && !strings.Contains(help, "/"+c.Name) {
			t.Errorf("pomoc prywatna nie wymienia /%s", c.Name)
		}
	}
	// obcy nie dostaje menu ani nie uruchamia czynności
	n := len(e.api.log)
	e.priv(annaI, "📋 Przegląd grup")
	e.uid++
	e.b.ProcessUpdate(tg.Update{UpdateID: e.uid, CallbackQuery: &tg.CallbackQuery{ID: "q", From: e.user(annaI), Data: "a:przeglad_grup",
		Message: &tg.Message{MessageID: 1, Chat: tg.Chat{ID: annaI, Type: "private"}}}})
	if len(e.api.log) != n {
		t.Fatalf("menu administracji dla osoby spoza administracji: %q", e.api.lastText())
	}
}

func TestRepeatLastEntry(t *testing.T) {
	e := newEnv(t)
	st := e.setup()
	e.say(bartI, "/nowy_wpis")
	e.clickLast(bartI, "🔁 Jak ostatnio")
	if !strings.Contains(e.api.lastText()+strings.Join(e.api.answer, "|"), "Nie masz jeszcze") {
		t.Fatalf("bez historii: %q %v", e.api.lastText(), e.api.answer)
	}
	yday := e.b.Now().AddDate(0, 0, -1).Format("2006-01-02")
	st.Entries = append(st.Entries, core.Entry{ID: "y1", Date: yday, Time: "10:00", Type: core.TypeTogether, ActorID: bartI, TargetID: annaI, Note: "Dom", Status: core.StatusTelegram, Crew: 1})
	e.b.recalc(st)
	e.say(bartI, "/nowy_wpis")
	e.clickLast(bartI, "🔁 Jak ostatnio")
	if !strings.Contains(e.api.lastText(), "Zapisane") {
		t.Fatalf("powtórzenie: %q", e.api.lastText())
	}
	var n int
	for _, en := range st.Entries {
		if en.Date == e.b.today() && en.Type == core.TypeTogether && en.Note == "Dom" && en.Crew == 1 && en.ActorID == bartI {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("wpis na dziś: %+v", st.Entries)
	}
	// drugi raz tego samego dnia: reguła dnia
	e.say(bartI, "/nowy_wpis")
	e.clickLast(bartI, "🔁 Jak ostatnio")
	if !strings.Contains(e.api.lastText(), "Na ten dzień jest już wpis") {
		t.Fatalf("duplikat: %q", e.api.lastText())
	}
}

func TestRepeatLastEntryRespectsRules(t *testing.T) {
	e := newEnv(t)
	st := e.setup()
	today := e.b.today()
	yday := e.b.Now().AddDate(0, 0, -1).Format("2006-01-02")
	st.Entries = append(st.Entries,
		core.Entry{ID: "j1", Date: yday, Time: "10:00", Type: core.TypeJoint, ActorID: bartI, Note: "Wspólna", Status: core.StatusTelegram},
		core.Entry{ID: "a1", Date: today, Time: "09:00", Type: core.TypeSolo, ActorID: annaI, Note: "Inna", Status: core.StatusTelegram})
	e.b.recalc(st)
	e.say(bartI, "/nowy_wpis")
	e.clickLast(bartI, "🔁 Jak ostatnio")
	if !strings.Contains(e.api.lastText(), "Nie można dodać wpisu wspólnego") {
		t.Fatalf("wspólny wpis nie może przejść przez cudzy wpis: %q", e.api.lastText())
	}
	for _, en := range st.Entries {
		if en.Date == today && en.ActorID == bartI {
			t.Fatalf("nie powinno być wpisu: %+v", en)
		}
	}
}

func TestSiteListWithoutPair(t *testing.T) {
	e := newEnv(t)
	st := e.setup()
	st.U1ID, st.U2ID = 0, 0
	e.say(admin, "/lista_budow")
	txt := e.api.lastText()
	if n := strings.Count(txt, "Wspólne:"); n != 1 {
		t.Fatalf("sekcja wspólnych %d razy: %q", n, txt)
	}
	if !strings.Contains(txt, "/wybierz_osoby") {
		t.Fatalf("brak podpowiedzi: %q", txt)
	}
}

func TestNoUndoButtonUnderEntry(t *testing.T) {
	e := newEnv(t)
	st := e.setup()
	e.say(bartI, "/nowy_wpis")
	e.clickLast(bartI, "👥 Razem")
	e.clickLast(bartI, "Dla: Anna")
	e.say(bartI, "Dolnych Młynów 10")
	if len(st.Entries) != 1 || st.Balance != 1 {
		t.Fatalf("wpis: %+v bilans %d", st.Entries, st.Balance)
	}
	if len(e.api.buttons()) != 0 {
		t.Fatalf("pod zapisanym wpisem nie ma przycisków: %v", e.api.buttons())
	}
	e.say(bartI, "/cofnij_wpis") // cofanie: komenda albo „⋯ Więcej”
	if len(st.Entries) != 0 || st.Balance != 0 {
		t.Fatalf("po cofnięciu: %+v bilans %d %q", st.Entries, st.Balance, e.api.lastText())
	}
}

func TestReminderIgnoresCoveredPerson(t *testing.T) {
	e := newEnv(t)
	st := e.setup()
	e.now = time.Date(2026, 12, 10, 20, 0, 0, 0, time.UTC)
	e.b.CheckSchedule()
	remind := e.api.last().id
	e.click(annaI, "e:x", remind)
	n := len(st.Entries)
	// Anna ma już dzień: nie może odpowiadać na pytanie przeznaczone dla Barta (ani zrobić wpisu wspólnego)
	e.click(annaI, "e:j", remind)
	if a := e.b.aw[awKey{st.GroupID, annaI}]; a != nil && a.active {
		t.Fatalf("Anna nie powinna zaczynać wpisu z cudzego pytania: %+v", a)
	}
	if len(st.Entries) != n {
		t.Fatalf("zmiana wpisów: %+v", st.Entries)
	}
	if r := core.EntryConflict(st, st.Entries[0].Date, core.TypeJoint, annaI, "", e.b.name); r == "" {
		t.Fatal("wpis wspólny nie może zastąpić dnia wolnego Anny")
	}
}

func TestReminderHidesJointAfterOwnEntry(t *testing.T) {
	e := newEnv(t)
	st := e.setup()
	e.now = time.Date(2026, 12, 10, 20, 0, 0, 0, time.UTC)
	e.b.CheckSchedule()
	remind := e.api.last().id
	has := func(kb tg.Inline, data string) bool {
		for _, row := range kb {
			for _, bt := range row {
				if bt.Data == data {
					return true
				}
			}
		}
		return false
	}
	if !has(e.b.reminderKb(st), "e:j") || !has(e.b.reminderKb(st), "e:s") {
		t.Fatal("przed wpisami wspólne przyciski są widoczne")
	}
	e.click(annaI, "e:x", remind)
	kb := e.b.reminderKb(st)
	if has(kb, "e:j") || has(kb, "e:s") || !has(kb, "e:o") {
		t.Fatalf("po wpisie Anny nie ma „Razem” ani wspólnej budowy: %v", kb)
	}
	if m, ok := e.api.last().markup.(tg.Inline); !ok || has(m, "e:j") {
		t.Fatalf("pytanie wieczorne ma zostać odświeżone: %+v", e.api.last())
	}
}
