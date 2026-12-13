// Package core zawiera logikę domenową Brygadzisty: wpisy, bilans, reguły dnia, budowy i statystyki.
// Jest niezależny od Telegrama, HTTP i bazy danych (łatwy do testowania).
package core

// Typy wpisów.
const (
	TypeTogether   = "together"   // obie osoby razem u gospodarza TargetID
	TypeAlone      = "alone"      // ActorID sam na rzecz TargetID
	TypeSolo       = "solo"       // osobno, bez wpływu na bilans
	TypeSettlement = "settlement" // rozliczenie: zeruje bilans
	TypePartial    = "partial"    // rozliczenie częściowe: ActorID (dłużnik) rozlicza Days dni na rzecz TargetID
	TypeOff        = "off"        // dzień wolny osoby ActorID: bez budowy, bez wpływu na bilans i statystyki
	TypeJoint      = "joint"      // obie osoby razem na budowie wspólnej: bez wpływu na bilans, TargetID = 0
)

// IsJointDay — wpis obejmujący obie osoby naraz (razem u gospodarza albo razem na budowie wspólnej).
func IsJointDay(typ string) bool { return typ == TypeTogether || typ == TypeJoint }

// Status wpisu to jego źródło: dodany z panelu WWW, z Telegrama albo automatycznie (brak zgłoszenia).
const (
	StatusWeb      = "webui"
	StatusTelegram = "telegram"
	StatusAuto     = "auto"
)

// MigrateStatuses porządkuje stare statusy: „active” (i pusty) → „telegram”, a wpisy „cancelled” są usuwane.
// Zwraca liczbę usuniętych wpisów.
func (st *Instance) MigrateStatuses() int {
	out := st.Entries[:0]
	removed := 0
	for _, e := range st.Entries {
		switch e.Status {
		case "cancelled":
			removed++
			continue
		case "", "active":
			e.Status = StatusTelegram
		}
		out = append(out, e)
	}
	st.Entries = out
	return removed
}

// RemoveEntry usuwa wpis o danym id; false, gdy go nie ma.
func (st *Instance) RemoveEntry(id string) bool {
	for i := range st.Entries {
		if st.Entries[i].ID == id {
			st.Entries = append(st.Entries[:i], st.Entries[i+1:]...)
			return true
		}
	}
	return false
}

// Entry — wpis w dzienniku. Nazwy pól JSON są zgodne z formatem firmware ESP32 (WebUI używa tych samych nazw).
type Entry struct {
	ID          string `json:"id"`
	Date        string `json:"date"` // RRRR-MM-DD
	Time        string `json:"time"` // GG:MM
	Type        string `json:"type"`
	ActorID     int64  `json:"actor_id"`
	TargetID    int64  `json:"target_id"`
	Note        string `json:"note"` // nazwa budowy (kopia)
	SiteID      uint16 `json:"site_id"`
	Status      string `json:"status"`
	AutoPending bool   `json:"auto_pending"`
	// Pracownicy: Crew — osoby wykonującej (alone/solo: wykonawca; together: gość; joint: autor wpisu), liczy się do bilansu i statystyk.
	// CrewHost — gospodarza przy together albo drugiej osoby przy joint, tylko statystyki.
	Crew     uint8 `json:"crew"`
	CrewHost uint8 `json:"crew_host"`
	Delta    int   `json:"delta"`
	Days     int   `json:"days,omitempty"` // liczba dni rozliczenia częściowego (TypePartial)
}

// Site — budowa należąca do osoby albo (Shared) wspólna dla obu osób pary.
type Site struct {
	ID      uint16 `json:"id"`
	Name    string `json:"name"`
	Norm    string `json:"norm"`
	OwnerID int64  `json:"owner"`          // właściciel; przy budowie wspólnej: osoba, która ją założyła
	Shared  bool   `json:"shared"`         // budowa wspólna: widoczna u obu osób, praca na niej nie tworzy długu
	Pair    string `json:"pair,omitempty"` // klucz pary (numery obu osób) przy budowie wspólnej — idzie za parą między grupami
	Addr    string `json:"addr,omitempty"` // adres (tekst, współrzędne albo link Google Maps); opcjonalny
	LastSeq uint32 `json:"seq"`            // ostatnie użycie (sortowanie podpowiedzi)
}

// Instance — jedna grupa Telegrama z parą osób rozliczanych.
type Instance struct {
	GroupID        int64   `json:"group_id"`
	Name           string  `json:"name"`
	Members        []int64 `json:"members"`
	U1ID           int64   `json:"u1_id"`
	U2ID           int64   `json:"u2_id"`
	ActiveDaysMask uint8   `json:"active_days_mask"` // bit d = dzień tygodnia d (1=pn … 7=nd)
	PromptTime     string  `json:"prompt_time"`
	EventTime      string  `json:"event_time,omitempty"` // godzina przypomnień o wydarzeniach; pusta = DefaultEventTime
	// Święta i dni wolne: domyślnie (false / puste) bot NIE pyta w polskie święta ustawowe ani w dni z listy.
	AskOnHolidays bool     `json:"ask_on_holidays"`
	DaysOff       []string `json:"days_off"`
	// Próg bilansu: 0 = wyłączone; powiadomienie, gdy |bilans| osiągnie próg (AlertSent blokuje powtórki do spadku poniżej progu).
	BalanceAlert int    `json:"balance_alert"`
	MonthlyOff   bool   `json:"monthly_off"`  // wyłączone podsumowanie miesięczne (domyślnie włączone)
	LastMonthly  string `json:"last_monthly"` // miesiąc RRRR-MM, za który wysłano podsumowanie
	AlertSent    bool   `json:"alert_sent"`

	Balance        int    `json:"balance"`
	InitialBalance int    `json:"initial_balance"`
	CycleStartDate string `json:"cycle_start_date"`
	SeqCounter     uint32 `json:"seq_counter"`
	PairA          int64  `json:"pair_a"` // para, do której należy bieżący bilans
	PairB          int64  `json:"pair_b"`

	CrewOn bool `json:"crew_on"` // czy bot pyta o pracowników (ogólnie)
	// wyjątki per osoba: brak pola = pytamy zgodnie z crew_on
	CrewSkipU1 bool  `json:"crew_skip_u1"`
	CrewSkipU2 bool  `json:"crew_skip_u2"`
	CrewDefU1  uint8 `json:"crew_def_u1"`
	CrewDefU2  uint8 `json:"crew_def_u2"`

	Entries []Entry `json:"entries"`
	// Budowy i notatki żyją w Registry (wspólnym dla wszystkich grup); pola poniżej służą tylko do wczytania starego formatu.
	LegacySites      []Site `json:"sites,omitempty"`
	LegacyNextSiteID uint16 `json:"next_site_id,omitempty"`

	// Plan dnia: wydarzenia wpisane z wyprzedzeniem (przypomnienia 3 dni robocze i 1 dzień przed).
	Events      []Event `json:"events"`
	NextEventID uint32  `json:"next_event_id"`

	LegacyNotes      []Note `json:"notes,omitempty"`
	LegacyNextNoteID uint32 `json:"next_note_id,omitempty"`

	// Reg — budowy i notatki osób oraz par (nie zapisuje się w instancji).
	Reg *Registry `json:"-"`

	// Stan harmonogramu dnia.
	BotMsgs           []int64 `json:"bot_msgs,omitempty"` // id wiadomości bota w grupie (do „Wyczyść czat”), najnowsze na końcu
	KbHash            string  `json:"kb_hash,omitempty"`  // skrót układu klawiatury pod polem ostatnio wysłanej do grupy
	RemindedT         bool    `json:"reminded_t"`
	RemindedT1        bool    `json:"reminded_t1"`
	AutoT2Done        bool    `json:"auto_t2_done"`
	YesterdayPrompted bool    `json:"yesterday_prompted"`
	LastSchedDate     string  `json:"last_sched_date"`
}

// Namer zwraca czytelną nazwę osoby (imię i nazwisko z Telegrama).
type Namer func(userID int64) string

const (
	MaxSitesPerOwner = 60 // budów prywatnych osoby albo wspólnych pary
	MaxCrew          = 9
	SuggestSitesMax  = 5
	SearchSitesMax   = 8
)

// NewInstance tworzy pustą instancję.
func NewInstance(groupID int64) *Instance {
	return &Instance{GroupID: groupID, ActiveDaysMask: 0b00111110, PromptTime: "20:00", Reg: &Registry{}}
}

// OtherUser zwraca drugą osobę pary.
func (st *Instance) OtherUser(uid int64) int64 {
	if uid == st.U1ID {
		return st.U2ID
	}
	return st.U1ID
}

// Participants — oznaczone osoby grupy (0, 1 albo 2). Jedna osoba zawsze jest w U1ID.
func (st *Instance) Participants() []int64 {
	var out []int64
	for _, u := range []int64{st.U1ID, st.U2ID} {
		if u != 0 {
			out = append(out, u)
		}
	}
	return out
}

// HasPeople — czy oznaczono przynajmniej jedną osobę (wystarcza do wpisów, budów i statystyk solo).
func (st *Instance) HasPeople() bool { return st.U1ID != 0 || st.U2ID != 0 }

// Settling — czy oznaczono dwie osoby, czyli działa rozliczanie i bilans.
func (st *Instance) Settling() bool { return st.U1ID != 0 && st.U2ID != 0 }

// NormalizePeople porządkuje oznaczone osoby: jedyna osoba trafia do U1ID, duplikat znika.
func (st *Instance) NormalizePeople() {
	if st.U2ID == st.U1ID {
		st.U2ID = 0
	}
	if st.U1ID == 0 && st.U2ID != 0 {
		st.U1ID, st.U2ID = st.U2ID, 0
	}
}

// IsParticipant — czy uid jest oznaczoną osobą grupy (jedną z dwóch).
func (st *Instance) IsParticipant(uid int64) bool {
	return uid != 0 && (uid == st.U1ID || uid == st.U2ID)
}

// GuestOf — gość przy together (ten, kto nie jest gospodarzem).
func (st *Instance) GuestOf(e *Entry) int64 { return st.OtherUser(e.TargetID) }

// FindEntry zwraca wskaźnik na wpis o danym id (lub nil).
func (st *Instance) FindEntry(id string) *Entry {
	for i := range st.Entries {
		if st.Entries[i].ID == id {
			return &st.Entries[i]
		}
	}
	return nil
}

// DefaultEventTime — godzina przypomnień o wydarzeniach, gdy grupa nie ustawiła własnej (inna niż pytanie wieczorne).
const DefaultEventTime = "07:00"

// EventHM — godzina przypomnień o wydarzeniach z planu dni.
func (in *Instance) EventHM() string {
	if in.EventTime == "" {
		return DefaultEventTime
	}
	return in.EventTime
}

// MaxBotMsgs — ile ostatnich wiadomości bota w grupie zapamiętujemy do czyszczenia czatu.
const MaxBotMsgs = 3000

// NoteBotMsg zapamiętuje id wiadomości wysłanej przez bota do grupy.
func (st *Instance) NoteBotMsg(id int64) {
	if id <= 0 {
		return
	}
	st.BotMsgs = append(st.BotMsgs, id)
	if n := len(st.BotMsgs); n > MaxBotMsgs {
		st.BotMsgs = append([]int64(nil), st.BotMsgs[n-MaxBotMsgs:]...)
	}
}
