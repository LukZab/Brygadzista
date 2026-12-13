package core

import (
	"strings"
	"testing"
	"time"
)

const (
	A int64 = 9000000001 // u1
	B int64 = 9000000002 // u2
	C int64 = 9000000003 // osoba spoza pary
)

var now = time.Date(2026, 12, 10, 12, 0, 0, 0, time.Local)

func name(id int64) string {
	switch id {
	case A:
		return "Anna Kowalska"
	case B:
		return "Bartek Nowak"
	case C:
		return "Celina Wiśniewska"
	}
	return "ID " + string(rune('0'+id%10))
}

func inst() *Instance {
	st := NewInstance(-100)
	st.U1ID, st.U2ID = A, B
	return st
}

func add(st *Instance, e Entry) {
	if e.Status == "" {
		e.Status = StatusTelegram
	}
	if e.ID == "" {
		e.ID = NewEntryID(now, e.ActorID)
	}
	st.Entries = append(st.Entries, e)
}

func TestDeltaConvention(t *testing.T) {
	st := inst()
	cases := []struct {
		name string
		e    Entry
		want int
	}{
		{"together u gospodarza u1", Entry{Type: TypeTogether, ActorID: A, TargetID: A}, 1},
		{"together u gospodarza u2", Entry{Type: TypeTogether, ActorID: A, TargetID: B}, -1},
		{"alone na rzecz u2", Entry{Type: TypeAlone, ActorID: A, TargetID: B}, -1},
		{"alone na rzecz u1", Entry{Type: TypeAlone, ActorID: B, TargetID: A}, 1},
		{"alone spoza pary", Entry{Type: TypeAlone, ActorID: C, TargetID: A}, 0},
		{"alone sam dla siebie", Entry{Type: TypeAlone, ActorID: A, TargetID: A}, 0},
		{"solo", Entry{Type: TypeSolo, ActorID: A}, 0},
		{"user1+1 na rzecz user2 = -2", Entry{Type: TypeAlone, ActorID: A, TargetID: B, Crew: 1}, -2},
		{"together: ekipa gościa liczy się", Entry{Type: TypeTogether, ActorID: A, TargetID: A, Crew: 2, CrewHost: 5}, 3},
	}
	for _, c := range cases {
		if got := CalcDelta(&c.e, st); got != c.want {
			t.Errorf("%s: got %d want %d", c.name, got, c.want)
		}
	}
}

func TestRecalculateAndSettlement(t *testing.T) {
	st := inst()
	st.InitialBalance = 3
	add(st, Entry{Date: "2026-12-01", Type: TypeAlone, ActorID: A, TargetID: B, Crew: 1})    // -2 → 1
	add(st, Entry{Date: "2026-12-02", Type: TypeTogether, ActorID: A, TargetID: A, Crew: 2}) // +3 → 4
	Recalculate(st, now)
	if st.Balance != 4 {
		t.Fatalf("bilans %d, oczekiwano 4", st.Balance)
	}
	add(st, Entry{Date: "2026-12-04", Type: TypeSettlement})
	add(st, Entry{Date: "2026-12-05", Type: TypeAlone, ActorID: B, TargetID: A})
	Recalculate(st, now)
	if st.Balance != 1 || st.CycleStartDate != "2026-12-04" {
		t.Fatalf("po rozliczeniu: bilans %d cykl %s", st.Balance, st.CycleStartDate)
	}
}

func TestOldEntryWithoutCrewUnchanged(t *testing.T) {
	st := inst()
	add(st, Entry{Date: "2026-12-01", Type: TypeAlone, ActorID: B, TargetID: A})
	Recalculate(st, now)
	if st.Balance != 1 {
		t.Fatalf("bilans %d", st.Balance)
	}
}

func TestPairChangeAddsSettlement(t *testing.T) {
	st := inst()
	add(st, Entry{Date: "2026-12-01", Type: TypeAlone, ActorID: A, TargetID: B})
	Recalculate(st, now)
	if st.Balance != -1 {
		t.Fatalf("bilans %d", st.Balance)
	}
	// zamiana kolejności tej samej pary: bez rozliczenia, znak bilansu zgodny z ID
	st.U1ID, st.U2ID = B, A
	Recalculate(st, now)
	if len(st.Entries) != 1 || st.Balance != 1 {
		t.Fatalf("zamiana kolejności: wpisów %d, bilans %d", len(st.Entries), st.Balance)
	}
	// inna para: automatyczne rozliczenie
	st.U1ID, st.U2ID = A, C
	Recalculate(st, now)
	if len(st.Entries) != 2 || st.Entries[1].Type != TypeSettlement || st.Balance != 0 {
		t.Fatalf("zmiana pary: %+v bilans %d", st.Entries, st.Balance)
	}
}

func TestDayRules(t *testing.T) {
	st := inst()
	d := "2026-12-10"
	if c := EntryConflict(st, d, TypeTogether, A, "", name); c != "" {
		t.Fatalf("pusty dzień: %s", c)
	}
	add(st, Entry{ID: "s1", Date: d, Type: TypeSolo, ActorID: A})
	if c := EntryConflict(st, d, TypeSolo, B, "", name); c != "" {
		t.Errorf("solo+solo powinno być dozwolone: %s", c)
	}
	if c := EntryConflict(st, d, TypeAlone, B, "", name); c != "" {
		t.Errorf("solo + sam na rzecz drugiego powinno być dozwolone: %s", c)
	}
	if c := EntryConflict(st, d, TypeSolo, A, "", name); c == "" {
		t.Error("ta sama osoba nie może mieć dwóch wpisów")
	}
	if c := EntryConflict(st, d, TypeTogether, B, "", name); c == "" {
		t.Error("wspólny po istniejącym wpisie powinien być odrzucony")
	}
	if c := EntryConflict(st, d, TypeSolo, A, "s1", name); c != "" {
		t.Errorf("edycja własnego wpisu (excludeID) nie jest konfliktem: %s", c)
	}
	// wpis wspólny wyklucza wszystko
	st2 := inst()
	add(st2, Entry{ID: "t1", Date: d, Type: TypeTogether, ActorID: A, TargetID: A})
	if c := EntryConflict(st2, d, TypeSolo, B, "", name); !strings.Contains(c, "wpis wspólny") {
		t.Errorf("wspólny wyklucza inne: %q", c)
	}
	// wpisy auto i cofnięte nie liczą się
	st3 := inst()
	add(st3, Entry{Date: d, Type: TypeSolo, ActorID: A, Status: StatusAuto})
	if c := EntryConflict(st3, d, TypeTogether, A, "", name); c != "" {
		t.Errorf("auto/cofnięte nie powinny blokować: %s", c)
	}
}

func TestSites(t *testing.T) {
	st := inst()
	if NormalizeName("  Dolnych   MŁYNÓW  10 ") != "dolnych mlynow 10" {
		t.Fatalf("normalizacja: %q", NormalizeName("  Dolnych   MŁYNÓW  10 "))
	}
	s1 := st.GetOrCreateSite(A, "Dolnych Młynów 10")
	s2 := st.GetOrCreateSite(A, "dolnych mlynow 10")
	if s1 == nil || s2 == nil || s1.ID != s2.ID {
		t.Fatal("duplikat po normalizacji powinien zwrócić tę samą budowę")
	}
	if st.GetOrCreateSite(A, "   ") != nil || st.GetOrCreateSite(0, "X") != nil {
		t.Fatal("pusta nazwa / brak właściciela")
	}
	for _, n := range []string{"Dom Kowalskich", "Magazyn Domaszowice", "Hala A", "Biuro", "Warsztat", "Domek letni"} {
		st.GetOrCreateSite(A, n)
	}
	st.GetOrCreateSite(B, "Budowa B")
	if len(st.SuggestSites(A)) != 5 {
		t.Fatalf("podpowiedzi: %d", len(st.SuggestSites(A)))
	}
	if st.SuggestSites(A)[0].Name != "Domek letni" {
		t.Errorf("najnowsza pierwsza: %s", st.SuggestSites(A)[0].Name)
	}
	st.TouchSite(st.GetOrCreateSite(A, "Dolnych Młynów 10")) // staje się najnowsza
	if st.SuggestSites(A)[0].Name != "Dolnych Młynów 10" {
		t.Errorf("po użyciu powinna być pierwsza: %s", st.SuggestSites(A)[0].Name)
	}
	res := st.SearchSites(A, "DOM")
	if len(res) != 3 { // Dom Kowalskich, Magazyn Domaszowice, Domek letni
		t.Fatalf("szukanie 'DOM': %d wyników", len(res))
	}
	if r := st.SearchSites(A, "mlynow"); len(r) != 1 {
		t.Errorf("szukanie bez polskich znaków: %d", len(r))
	}
	if len(st.SearchSites(B, "dom")) != 0 || st.SiteCount(B) != 1 {
		t.Error("budowy należą do właściciela")
	}
	for i := 0; i < 80; i++ {
		st.GetOrCreateSite(A, "Limit "+strings.Repeat("x", i%7)+string(rune('a'+i%26))+string(rune('a'+i/26)))
	}
	if st.SiteCount(A) > MaxSitesPerOwner {
		t.Errorf("limit budów: %d", st.SiteCount(A))
	}
}

func TestStats(t *testing.T) {
	st := inst()
	s := st.GetOrCreateSite(A, "Budowa A")
	add(st, Entry{Date: "2026-12-01", Type: TypeTogether, ActorID: A, TargetID: A, SiteID: s.ID, Crew: 1, CrewHost: 2}) // A:3, B:2 = 5
	add(st, Entry{Date: "2026-12-02", Type: TypeAlone, ActorID: B, TargetID: A, SiteID: s.ID, Crew: 1})                 // B:2
	add(st, Entry{Date: "2026-12-03", Type: TypeSolo, ActorID: A, SiteID: s.ID})                                        // A:1
	add(st, Entry{Date: "2026-12-04", Type: TypeSolo, ActorID: A})                                                      // bez budowy
	add(st, Entry{Date: "2026-12-05", Type: TypeSolo, ActorID: A, SiteID: s.ID, Status: StatusAuto})
	r := Stats(st, "")
	if len(r) != 1 || r[0].Total != 8 || r[0].P1 != 4 || r[0].P2 != 4 || r[0].Entries != 3 {
		t.Fatalf("statystyki: %+v", r)
	}
	if r := Stats(st, "2026-12-03"); len(r) != 1 || r[0].Total != 1 {
		t.Errorf("okres: %+v", r)
	}
}

func TestAutoEntries(t *testing.T) {
	st := inst()
	add(st, Entry{ID: "auto_x", Date: "2026-12-09", Type: TypeSolo, ActorID: A, Status: StatusAuto, AutoPending: true})
	if FindAutoEntry(st, "2026-12-09", A) == nil || FindAutoEntry(st, "2026-12-09", B) != nil {
		t.Fatal("FindAutoEntry")
	}
	ApprovePendingAutos(st, "2026-12-09")
	if st.Entries[0].Status != StatusAuto {
		t.Fatal("dziś jeszcze nie zatwierdzamy")
	}
	ApprovePendingAutos(st, "2026-12-10")
	if st.Entries[0].Status != StatusTelegram || st.Entries[0].AutoPending {
		t.Fatalf("po dniu: %+v", st.Entries[0])
	}
	if !UserCovered(st, "2026-12-09", A) || UserCovered(st, "2026-12-09", B) {
		t.Fatal("UserCovered")
	}
}

func TestTexts(t *testing.T) {
	if PlDays(1) != "1 dzień" || PlDays(-2) != "2 dni" || PlDays(5) != "5 dni" {
		t.Fatal("PlDays")
	}
	if PlWorkers(1) != "1 pracownik" || PlWorkers(3) != "3 pracowników" {
		t.Fatal("PlWorkers")
	}
	st := inst()
	if BalanceText(st, name) != "saldo wyrównane — brak dni roboczych do odpracowania" {
		t.Fatal("saldo 0")
	}
	st.Balance = 2
	if got := BalanceText(st, name); got != "2 dni do odpracowania — Anna Kowalska dla Bartek Nowak" {
		t.Fatal(got)
	}
	st.Balance = -1
	if got := BalanceText(st, name); got != "1 dzień do odpracowania — Bartek Nowak dla Anna Kowalska" {
		t.Fatal(got)
	}
	e := Entry{Type: TypeAlone, ActorID: A, TargetID: B, Crew: 1, Note: "Budowa B"}
	if got := EntryDesc(&e, st, name); got != "Anna Kowalska (+1 pracownik) sam dla Bartek Nowak — „Budowa B”" {
		t.Fatal(got)
	}
	e = Entry{Type: TypeTogether, ActorID: A, TargetID: A, Crew: 2, CrewHost: 1}
	if got := EntryDesc(&e, st, name); got != "razem, dla Anna Kowalska; Bartek Nowak (+2 pracowników); Anna Kowalska (+1 pracownik)" {
		t.Fatal(got)
	}
}

func TestEasterAndHolidays(t *testing.T) {
	for y, want := range map[int]string{2024: "2024-03-31", 2025: "2025-04-20", 2026: "2026-04-05", 2027: "2027-03-28", 2030: "2030-04-21"} {
		if got := Easter(y).Format("2006-01-02"); got != want {
			t.Errorf("Wielkanoc %d: %s, chciano %s", y, got, want)
		}
	}
	h := Holidays(2026)
	for _, d := range []string{"2026-01-01", "2026-01-06", "2026-04-05", "2026-04-06", "2026-05-01", "2026-05-03", "2026-05-24", "2026-06-04", "2026-08-15", "2026-11-01", "2026-11-11", "2026-12-24", "2026-12-25", "2026-12-26"} {
		if h[d] == "" {
			t.Errorf("brak święta %s", d)
		}
	}
	if len(h) != 14 {
		t.Errorf("liczba świąt 2026: %d", len(h))
	}
	if _, ok := Holidays(2024)["2024-12-24"]; ok {
		t.Error("Wigilia 2024 nie była dniem wolnym")
	}
	if HolidayName("2026-06-04") != "Boże Ciało" || HolidayName("2026-06-05") != "" || HolidayName("śmieć") != "" {
		t.Error("HolidayName")
	}
}

func TestIsWorkday(t *testing.T) {
	st := NewInstance(1) // pn–pt
	cases := []struct {
		date string
		want bool
	}{
		{"2026-12-10", true},  // czwartek
		{"2026-12-12", false}, // sobota
		{"2026-12-25", false}, // Boże Narodzenie (piątek)
		{"2026-04-06", false}, // Poniedziałek Wielkanocny
		{"2026-06-04", false}, // Boże Ciało (czwartek)
	}
	for _, c := range cases {
		if got := IsWorkday(st, c.date); got != c.want {
			t.Errorf("%s: %v", c.date, got)
		}
	}
	st.AskOnHolidays = true
	if !IsWorkday(st, "2026-12-25") || IsWorkday(st, "2026-12-26") { // sobota nadal nieaktywna
		t.Error("AskOnHolidays")
	}
	st.DaysOff = NormalizeDaysOff([]string{"2026-12-11", "zle", " 2026-12-11 ", "2026-12-30"})
	if len(st.DaysOff) != 2 || IsWorkday(st, "2026-12-11") || !IsWorkday(st, "2026-12-14") {
		t.Errorf("dni wolne: %v", st.DaysOff)
	}
}

func TestPartialSettlementDelta(t *testing.T) {
	st := NewInstance(1)
	st.U1ID, st.U2ID = 10, 20
	st.Entries = []Entry{
		{ID: "a", Date: "2026-12-01", Type: TypeAlone, ActorID: 20, TargetID: 10, Status: StatusTelegram},
		{ID: "b", Date: "2026-12-02", Type: TypeAlone, ActorID: 20, TargetID: 10, Crew: 2, Status: StatusTelegram},
		{ID: "c", Date: "2026-12-03", Type: TypePartial, ActorID: 10, TargetID: 20, Days: 3, Status: StatusTelegram},
	}
	Recalculate(st, time.Time{})
	if st.Balance != 1 || st.Entries[2].Delta != -3 {
		t.Fatalf("bilans %d, delta %d", st.Balance, st.Entries[2].Delta)
	}
	if c := EntryConflict(st, "2026-12-03", TypeSolo, 10, "", func(int64) string { return "x" }); c != "" {
		t.Fatalf("rozliczenie częściowe nie blokuje wpisów dnia: %s", c)
	}
	st.RemoveEntry(st.Entries[2].ID)
	Recalculate(st, time.Time{})
	if st.Balance != 4 {
		t.Fatalf("po cofnięciu: %d", st.Balance)
	}
}

func TestConvertLegacySettingsDetail(t *testing.T) {
	old := "było: osoby Łukasz Zabawiński/ID 0, godz. 18:30, dni 62, bilans pocz. -5, pracownicy false/false (dom. 0/0), święta false, wolne [], próg 0, miesięczne true → jest: osoby Łukasz Zabawiński/ID 0, godz. 17:30, dni 62, bilans pocz. -5, pracownicy true/false (dom. 0/0), święta false, wolne [], próg 0, miesięczne true"
	got, ok := ConvertLegacySettingsDetail(old)
	if !ok {
		t.Fatal("powinno się rozpoznać")
	}
	want := "Godzina pytania: 18:30 → 17:30; Pytanie o pracowników (Łukasz Zabawiński): nie → tak"
	if got != want {
		t.Fatalf("got %q", got)
	}
	if _, ok := ConvertLegacySettingsDetail("coś innego"); ok {
		t.Fatal("nierozpoznany tekst zostaje")
	}
	if DaysMaskText(62) != "pn–pt" || DaysMaskText(0b11111110) != "codziennie" || DaysMaskText(0b10100) != "wt, cz" {
		t.Fatalf("dni: %s %s %s", DaysMaskText(62), DaysMaskText(0b11111110), DaysMaskText(0b10100))
	}
}

func TestBuildCharts(t *testing.T) {
	st := NewInstance(1)
	st.U1ID, st.U2ID = 10, 20
	st.Entries = []Entry{
		{ID: "a", Date: "2026-12-07", Type: TypeTogether, ActorID: 10, TargetID: 10, SiteID: 1, Crew: 1},
		{ID: "b", Date: "2026-12-09", Type: TypeSolo, ActorID: 20, SiteID: 1},
		{ID: "c", Date: "2026-12-14", Type: TypeJoint, ActorID: 10, SiteID: 2},
	}
	Recalculate(st, time.Time{})
	c := BuildCharts(st, "", "", "week")
	if len(c.Buckets) != 2 || c.Buckets[0].Start != "2026-12-07" || c.Buckets[1].Start != "2026-12-14" {
		t.Fatalf("tygodnie: %+v", c.Buckets)
	}
	// together: gospodarz 10 (1) + gość 20 z 1 pracownikiem (2); solo 20 (1)
	if b := c.Buckets[0]; b.P1 != 1 || b.P2 != 3 || b.Wpisow != 2 {
		t.Errorf("tydzień 1: %+v", b)
	}
	if b := c.Buckets[1]; b.P1 != 1 || b.P2 != 1 || b.Joint != 2 {
		t.Errorf("tydzień 2: %+v", b)
	}
	if c.Kinds.Together != 1 || c.Kinds.Solo != 1 || c.Kinds.Joint != 1 || c.Kinds.Alone != 0 {
		t.Errorf("rodzaje: %+v", c.Kinds)
	}
	if m := BuildCharts(st, "", "", "month"); len(m.Buckets) != 1 || m.Buckets[0].Start != "2026-12-01" {
		t.Errorf("miesiąc: %+v", m.Buckets)
	}
	if n := len(c.Balance); n != 3 { // cofnięty wpis pominięty
		t.Errorf("punkty bilansu: %d", n)
	}
}

func TestValidateHelpers(t *testing.T) {
	if c, h := NormalizeCrew(TypeAlone, 9, 9); c != MaxCrew || h != 0 {
		t.Errorf("alone: %d %d", c, h)
	}
	if c, h := NormalizeCrew(TypeTogether, -3, 2); c != 0 || h != 2 {
		t.Errorf("together: %d %d", c, h)
	}
	if c, h := NormalizeCrew(TypePartial, 2, 2); c != 0 || h != 0 {
		t.Errorf("partial: %d %d", c, h)
	}
	st := NewInstance(1)
	st.Balance = -3
	if d, msg := CheckPartialDays(st, nil, 3); d != 3 || msg != "" {
		t.Errorf("3 z 3: %d %q", d, msg)
	}
	if _, msg := CheckPartialDays(st, nil, 4); msg == "" {
		t.Error("ponad bilans powinno być odrzucone")
	}
	st.Balance = 0
	if _, msg := CheckPartialDays(st, nil, 1); msg == "" {
		t.Error("zerowy bilans: nie ma czego rozliczać")
	}
	old := &Entry{Type: TypePartial, Days: 5}
	if d, msg := CheckPartialDays(st, old, 0); d != 5 || msg != "" {
		t.Errorf("edycja bez zmiany: %d %q", d, msg)
	}
	st.Entries = []Entry{{ID: "s", Date: "2026-12-05", Type: TypeSettlement, Status: StatusTelegram}}
	if CheckBeforeSettlement(st, nil, "2026-12-04") == "" {
		t.Error("data sprzed rozliczenia")
	}
	if CheckBeforeSettlement(st, &Entry{Date: "2026-12-04"}, "2026-12-04") != "" {
		t.Error("bez zmiany daty — bez błędu")
	}
	if CheckBeforeSettlement(st, nil, "2026-12-05") != "" {
		t.Error("dzień rozliczenia jest dozwolony")
	}
}

func TestMigrateStatuses(t *testing.T) {
	st := inst()
	st.Entries = []Entry{
		{ID: "a", Status: "active"}, {ID: "b", Status: "cancelled"}, {ID: "c"}, {ID: "d", Status: StatusAuto}, {ID: "e", Status: StatusWeb},
	}
	if n := st.MigrateStatuses(); n != 1 || len(st.Entries) != 4 {
		t.Fatalf("usunięte %d, wpisów %d", n, len(st.Entries))
	}
	want := []string{StatusTelegram, StatusTelegram, StatusAuto, StatusWeb}
	for i, e := range st.Entries {
		if e.Status != want[i] {
			t.Errorf("wpis %s: status %q, oczekiwano %q", e.ID, e.Status, want[i])
		}
	}
}
