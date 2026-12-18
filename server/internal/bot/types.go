// Package bot zawiera logikę bota Telegrama: komendy, przepływ wpisu, zgody, harmonogram.
package bot

import (
	"context"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"brygadzista/internal/avatars"
	"brygadzista/internal/core"
	"brygadzista/internal/sysupdate"
	"brygadzista/internal/tg"
)

const MaxInstances = 20

// Config — konfiguracja globalna (zapisywana w bazie).
type Config struct {
	TgToken       string           `json:"tg_token"`
	AdminID       int64            `json:"admin_id"`
	PrivacyWarned bool             `json:"privacy_warned"`
	Users         map[int64]string `json:"users"`  // id → imię i nazwisko z Telegrama
	Groups        map[int64]string `json:"groups"` // grupy, do których należy bot: id → tytuł
	Backup        BackupConfig     `json:"backup"`
}

// Storage — to, czego bot potrzebuje od warstwy zapisu.
type Storage interface {
	SaveConfig(*Config) error
	SaveInstance(*core.Instance) error
	Registry() *core.Registry
	SetRegistry(core.Registry) error
	DeleteInstance(groupID int64) error
	GetKV(key string) (string, bool)
	SetKV(key, value string) error
	AddAudit(core.AuditRow) error
	ListAudit(groupID int64, limit int) ([]core.AuditRow, error)
}

// Kroki oczekiwania na odpowiedź użytkownika.
const (
	awNone = iota
	awType
	awDay
	awHost
	awForWhom // „Sam, dla …”: siebie (solo) czy druga osoba
	awWho     // „Wspólna budowa”: kto był — jedna osoba czy obie
	awCrew
	awNote
	awNewSite
	awNewSiteKind // nowa budowa: moja czy wspólna
	awSettleDays  // liczba dni do rozliczenia częściowego
	awEventDate   // „Zaplanuj dzień”: data wydarzenia
	awEventTitle  // „Zaplanuj dzień”: nazwa wydarzenia
	awEventWho    // „Zaplanuj dzień”: kogo dotyczy (osoba albo wszyscy)
	awEventSite   // „Zaplanuj dzień”: budowa (opcjonalnie)
	awNoteSite    // Notatnik: budowa nowej notatki
	awNoteText    // Notatnik: treść nowej notatki
	awNoteEdit    // Notatnik: nowa treść istniejącej notatki
	awAddrSite    // adres budowy: wybór budowy
	awAddrText    // adres budowy: wpisanie adresu
)

// await — stan wpisu w toku dla jednej osoby (tylko w pamięci).
type await struct {
	active          bool
	step            int
	typ             string
	actor, target   int64
	fixingYesterday bool
	customDate      bool
	targetDate      string
	targetEntryID   string
	promptMsg       int64
	suggested       []string
	pendingNewSite  string
	addrSite        uint16 // adres budowy: wybrana budowa
	crew, crewHost  uint8
	sharedOnly      bool   // tylko budowy wspólne (przycisk „Wspólna budowa”)
	crewSecond      bool   // joint: pytanie o pracowników drugiej osoby
	eventTitle      string // „Zaplanuj dzień”: nazwa wydarzenia w toku
	eventPerson     int64  // „Zaplanuj dzień”: kogo dotyczy (0 = wszyscy)
	noteSite        uint16 // Notatnik: budowa nowej notatki
	noteID          uint32 // Notatnik: edytowana notatka
}

type pendingAction struct {
	action               string // actZero | actPart | actClean
	days                 int    // actPart: liczba dni
	initiator            int64
	msg                  int64 // wiadomość z prośbą o zgodę (przyciski)
	confirmedA, confirm2 bool
	expires              time.Time
}

type awKey struct{ group, user int64 }

// Bot — stan i obsługa.
type Bot struct {
	promptAge map[awKey]promptSeen // od kiedy trwa dane pytanie (do wygaszania starych pytań)
	closeChat int64                // grupa, w której trwa obsługa komendy (odpowiedzi bez przycisków dostają „Zamknij”)
	mu        sync.Mutex
	bg        sync.WaitGroup // krótkie zadania w tle (synchronizacja menu „/”); testy czekają na nie, by uniknąć wyścigów
	api       tg.API
	store     Storage
	cfg       *Config
	inst      map[int64]*core.Instance
	aw        map[awKey]*await
	pending   map[int64]*pendingAction
	kbSent    map[int64]bool
	canDel    sync.Map            // grupa → czy bot ma prawo usuwania wiadomości (bool; brak wpisu = nieznane)
	kbMsg     map[int64]int64     // ostatnia wiadomość odświeżająca klawiaturę w grupie (kasowana przy kolejnym odświeżeniu)
	temp      map[int64][]tempMsg // wiadomości przejściowe grup (kasowane przy następnej interakcji)
	remindTxt map[int64]string    // tekst tego pytania (do odświeżenia przycisków po cudzym wpisie)
	remind    map[int64]int64     // ostatnie pytanie wieczorne/przypomnienie w grupie (zastępowane kolejnym)
	fullNames bool                // chwilowo: b.name zwraca pełne imię i nazwisko (pliki pobierane z panelu)
	debt      map[int64]bool      // czy bilans grupy jest niezerowy (ostatnio zsynchronizowane menu „/”)

	Now      func() time.Time
	PanelURL string

	botUsername string
	botSeesAll  bool
	pairCode    string
	pairFail    int

	Updater    sysupdate.Runner
	AppUpdater AppUpdater // aktualizacja programu z GitHuba (nil = niedostępna)
	upd        *updState

	// WebUI / odświeżanie.
	Avatars       *avatars.Store
	Photos        tg.Photos
	WebIndex      string       // ścieżka do index.html
	OnTokenChange func(string) // wywoływane po zmianie tokenu w panelu (main restartuje usługę)
	started       time.Time
	Version       string
	lastOK        time.Time
	botID         int64
	refreshing    bool
	Restart       func() // restart usługi po aktualizacji (ustawiane w main)
	BackupDir     string // katalog kopii lokalnych (ustawiane w main)
	DBPath        string // ścieżka bazy (diagnostyka)
	LogPath       string // plik logu usługi (diagnostyka)
	SchemaVersion func() int
	tgDownSince   time.Time
}

// New tworzy bota. instances — wczytane z bazy.
func New(api tg.API, store Storage, cfg *Config, instances []*core.Instance) *Bot {
	if cfg.Users == nil {
		cfg.Users = map[int64]string{}
	}
	if cfg.Groups == nil {
		cfg.Groups = map[int64]string{}
	}
	b := &Bot{api: api, store: store, cfg: cfg, inst: map[int64]*core.Instance{}, aw: map[awKey]*await{},
		pending: map[int64]*pendingAction{}, kbSent: map[int64]bool{}, kbMsg: map[int64]int64{}, temp: map[int64][]tempMsg{}, remind: map[int64]int64{}, remindTxt: map[int64]string{}, debt: map[int64]bool{}, Now: time.Now, PanelURL: "http://brygadzista.local", started: time.Now(), upd: &updState{}}
	for _, in := range instances {
		in.Reg = store.Registry()
		b.inst[in.GroupID] = in
	}
	return b
}

// SetPairCode ustawia kod parowania administratora (gdy brak admina).
func (b *Bot) SetPairCode(code string) { b.pairCode = code }

// SetBotInfo zapisuje nazwę bota (do rozpoznawania komend /cmd@bot).
func (b *Bot) SetBotInfo(username string, id int64, canReadAll bool) {
	b.botUsername, b.botID, b.botSeesAll = username, id, canReadAll
}

// ---- pomocnicze ----

// fullName — imię i nazwisko z Telegrama (WebUI, dziennik zmian, pliki z panelu).
func (b *Bot) fullName(uid int64) string {
	if n := b.cfg.Users[uid]; n != "" {
		return n
	}
	return fmt.Sprintf("ID %d", uid)
}

// name — nazwa osoby w wiadomościach bota: samo imię; przy tym samym imieniu dwóch osób „Jan K.”.
// Podczas generowania pliku dla panelu (fullNames) pełne imię i nazwisko.
func (b *Bot) name(uid int64) string {
	full := b.cfg.Users[uid]
	if full == "" || b.fullNames || strings.HasPrefix(full, "@") {
		return b.fullName(uid)
	}
	parts := strings.Fields(full)
	first := parts[0]
	if len(parts) > 1 {
		for u, o := range b.cfg.Users {
			if f := strings.Fields(o); u != uid && len(f) > 0 && strings.EqualFold(f[0], first) {
				return first + " " + string([]rune(parts[len(parts)-1])[:1]) + "."
			}
		}
	}
	return first
}

func (b *Bot) today() string { return b.Now().Format("2006-01-02") }

func (b *Bot) save(st *core.Instance) {
	if err := b.store.SaveInstance(st); err != nil {
		fmt.Println("błąd zapisu instancji:", err)
	}
}

func (b *Bot) saveCfg() {
	if err := b.store.SaveConfig(b.cfg); err != nil {
		fmt.Println("błąd zapisu konfiguracji:", err)
	}
}

// goBg uruchamia krótkie zadanie w tle.
func (b *Bot) goBg(f func()) {
	b.bg.Add(1)
	go func() {
		defer b.bg.Done()
		f()
	}()
}

func (b *Bot) recalc(st *core.Instance) {
	core.Recalculate(st, b.Now())
	b.checkBalanceAlert(st)
	// menu „/” pokazuje „Rozlicz” tylko przy niezerowym bilansie — odśwież je, gdy bilans przechodzi przez zero
	debt := st.Balance != 0
	if prev, known := b.debt[st.GroupID]; !known || prev != debt {
		b.debt[st.GroupID] = debt
		b.goBg(b.SyncCommands)
	}
}

// checkBalanceAlert powiadamia grupę, gdy |bilans| osiągnie ustawiony próg (raz; ponownie dopiero po spadku poniżej progu).
// Wywoływać z zablokowanym b.mu.
func (b *Bot) checkBalanceAlert(st *core.Instance) {
	if st.BalanceAlert <= 0 {
		st.AlertSent = false
		return
	}
	abs := st.Balance
	if abs < 0 {
		abs = -abs
	}
	switch {
	case abs < st.BalanceAlert:
		st.AlertSent = false
	case !st.AlertSent:
		st.AlertSent = true
		b.send(st.GroupID, fmt.Sprintf("⚖️ Bilans osiągnął próg %s: %s.\nMoże czas się rozliczyć?", core.PlDays(st.BalanceAlert), b.balanceText(st)), nil)
	}
}

func (b *Bot) send(chat int64, text string, markup any) int64 {
	if markup == nil && chat == b.closeChat && chat != 0 {
		markup = tg.Inline{closeRow()}
	}
	id, err := b.api.Send(chat, text, markup)
	if err != nil {
		fmt.Println("send:", err)
	}
	if st := b.inst[chat]; st != nil {
		st.NoteBotMsg(id)
	}
	return id
}

func (b *Bot) edit(chat, msg int64, text string, markup any) {
	if msg <= 0 {
		b.send(chat, text, markup)
		return
	}
	if err := b.api.Edit(chat, msg, text, markup); err != nil {
		fmt.Println("edit:", err)
	}
}

func (b *Bot) answer(id, text string) { _ = b.api.AnswerCallback(id, text) }

func (b *Bot) nameFn() core.Namer { return b.name }

func (b *Bot) groupLabel(st *core.Instance) string {
	if st.Name != "" {
		return st.Name
	}
	return fmt.Sprintf("grupa %d", st.GroupID)
}

func (b *Bot) membersText(st *core.Instance) string {
	var p []string
	for _, m := range st.Members {
		p = append(p, b.name(m))
	}
	if len(p) == 0 {
		return "nikogo jeszcze nie widzę"
	}
	return strings.Join(p, ", ")
}

// peopleText — imiona oznaczonych osób („A i B”, „A” albo pusty tekst).
func (b *Bot) peopleText(st *core.Instance) string {
	var n []string
	for _, u := range st.Participants() {
		n = append(n, b.name(u))
	}
	return strings.Join(n, " i ")
}

func (b *Bot) balanceText(st *core.Instance) string { return core.BalanceText(st, b.name) }

// balanceLine — wiersz „Bilans: …” do dopisania pod komunikatem; bez rozliczania (jedna osoba) pusty.
// balanceDot — dopisek „. Bilans: …” do podpisu pliku (tylko przy rozliczaniu).
func (b *Bot) balanceDot(st *core.Instance) string {
	if !st.Settling() {
		return ""
	}
	return ". Bilans: " + b.balanceText(st)
}

// auditBalance — dopisek do dziennika zmian: bilans po zmianie (tylko przy rozliczaniu).
func (b *Bot) auditBalance(st *core.Instance) string {
	if !st.Settling() {
		return ""
	}
	return " | bilans: " + b.balanceText(st)
}

func (b *Bot) balanceLine(st *core.Instance) string {
	if !st.Settling() {
		return ""
	}
	return "\nBilans: " + b.balanceText(st)
}

// noBalanceNote — dopisek „bez wpływu na bilans” (tylko tam, gdzie bilans w ogóle istnieje).
func noBalanceNote(st *core.Instance) string {
	if !st.Settling() {
		return ""
	}
	return " (bez wpływu na bilans)"
}
func (b *Bot) entryDesc(e *core.Entry, st *core.Instance) string {
	return core.EntryDesc(e, st, b.name)
}

func (b *Bot) authorized(st *core.Instance, uid int64) bool {
	return uid != 0 && (uid == st.U1ID || uid == st.U2ID || uid == b.cfg.AdminID)
}

// awAny — jak awFor, ale także dla osób spoza pary (planowanie dni jest dla każdej osoby w grupie).
func (b *Bot) awAny(st *core.Instance, uid int64) *await {
	if uid == 0 {
		return nil
	}
	k := awKey{st.GroupID, uid}
	a := b.aw[k]
	if a == nil {
		a = &await{}
		b.aw[k] = a
	}
	return a
}

func (b *Bot) awFor(st *core.Instance, uid int64) *await {
	if !st.IsParticipant(uid) {
		return nil
	}
	k := awKey{st.GroupID, uid}
	a := b.aw[k]
	if a == nil {
		a = &await{}
		b.aw[k] = a
	}
	return a
}

func (b *Bot) noteMember(st *core.Instance, uid int64) {
	if uid == 0 {
		return
	}
	for _, m := range st.Members {
		if m == uid {
			return
		}
	}
	st.Members = append(st.Members, uid)
	b.save(st)
}

func (b *Bot) upsertUser(uid int64, name string) {
	if uid == 0 || name == "" {
		return
	}
	if old, known := b.cfg.Users[uid]; !known || old != name {
		b.cfg.Users[uid] = name
		b.saveCfg()
	}
	b.fetchAvatarAsync(uid)
}

// fetchAvatarAsync pobiera w tle zdjęcie profilowe (osoby, bota lub grupy), jeśli jeszcze go nie mamy.
func (b *Bot) fetchAvatarAsync(id int64) {
	if b.Avatars == nil || b.Photos == nil || id == 0 {
		return
	}
	if _, ok := b.Avatars.Read(id); ok {
		return
	}
	go func() {
		if err := b.Avatars.Fetch(b.Photos, id); err != nil {
			log.Println("zdjęcie", id, ":", err)
		}
	}()
}

// RunWithContext uruchamia pętlę odbioru aktualizacji i harmonogram aż do anulowania ctx.
func (b *Bot) Run(ctx context.Context) {
	go func() {
		t := time.NewTicker(15 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				b.mu.Lock()
				b.CheckSchedule()
				b.mu.Unlock()
				go b.maybeBackup()
				go b.watchdog()
			}
		}
	}()
	go func() { // odświeżanie nazw i zdjęć: po starcie i co 6 godzin
		select {
		case <-ctx.Done():
			return
		case <-time.After(5 * time.Second):
		}
		t := time.NewTicker(6 * time.Hour)
		defer t.Stop()
		for {
			b.RefreshAll()
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
		}
	}()
	b.pollLoop(ctx)
}
