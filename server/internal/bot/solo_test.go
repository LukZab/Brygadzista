package bot

import (
	"strings"
	"testing"
	"time"

	"brygadzista/internal/core"
)

// soloEnv — grupa z jedną oznaczoną osobą (Anna) i jej budową.
func soloEnv(t *testing.T) (*env, *core.Instance) {
	e := newEnv(t)
	st := e.setup()
	e.say(admin, "/wybierz_osoby")
	e.clickLast(admin, "Zmień wybór")
	e.clickLast(admin, "Anna")
	e.clickLast(admin, "✅ Gotowe (tylko Anna)")
	if st.U1ID != annaI || st.U2ID != 0 || st.Settling() || !st.HasPeople() {
		t.Fatalf("jedna osoba: %+v", st)
	}
	if !strings.Contains(e.api.lastText(), "Oznaczona osoba: Anna") {
		t.Fatalf("potwierdzenie: %q", e.api.lastText())
	}
	return e, st
}

func TestSoloEntryWithoutPartner(t *testing.T) {
	e, st := soloEnv(t)
	st.GetOrCreateSite(annaI, "Dom Anny")
	e.say(annaI, "/nowy_wpis")
	btn := e.api.buttons()
	if _, ok := btn["👥 Razem"]; ok {
		t.Fatal("bez pary nie ma „Razem”")
	}
	e.clickLast(annaI, "👤 Sam dla siebie")
	e.clickLast(annaI, "Dom Anny")
	if len(st.Entries) != 1 || st.Entries[0].Type != core.TypeSolo || st.Entries[0].Delta != 0 || st.Balance != 0 {
		t.Fatalf("wpis solo: %+v", st.Entries)
	}
	// osoba spoza oznaczonych nie dodaje wpisów
	e.say(bartI, "/nowy_wpis")
	if strings.Contains(e.api.lastText(), "Co wpisać") {
		t.Fatalf("Bartek nie jest oznaczony: %q", e.api.lastText())
	}
}

func TestSoloBalanceCommandsExplain(t *testing.T) {
	e, _ := soloEnv(t)
	for _, c := range []string{"/bilans", "/rozlicz"} {
		e.say(annaI, c)
		if !strings.Contains(e.api.lastText(), "Rozliczanie włączy się") {
			t.Fatalf("%s: %q", c, e.api.lastText())
		}
	}
	e.say(annaI, "/statystyki tydzień")
	if strings.Contains(e.api.lastText(), "Rozliczanie włączy się") {
		t.Fatalf("statystyki działają solo: %q", e.api.lastText())
	}
}

func TestSoloSiteWithoutKindQuestion(t *testing.T) {
	e, st := soloEnv(t)
	e.say(annaI, "/nowa_budowa")
	e.say(annaI, "Magazyn")
	if len(st.Reg.Sites) != 1 || st.Reg.Sites[0].Shared || st.Reg.Sites[0].OwnerID != annaI {
		t.Fatalf("budowa: %+v", st.Reg.Sites)
	}
}

func TestSoloScheduleAsksOnePerson(t *testing.T) {
	e, st := soloEnv(t)
	e.now = time.Date(2026, 12, 10, 20, 0, 0, 0, time.UTC)
	e.b.CheckSchedule()
	if !strings.Contains(e.api.lastText(), "jak minął dzień") {
		t.Fatalf("pytanie: %q", e.api.lastText())
	}
	e.now = time.Date(2026, 12, 10, 22, 0, 0, 0, time.UTC)
	e.b.CheckSchedule()
	if len(st.Entries) != 1 || st.Entries[0].ActorID != annaI {
		t.Fatalf("wpis automatyczny tylko dla jednej osoby: %+v", st.Entries)
	}
}

func TestSoloMenusByPeopleCount(t *testing.T) {
	has := func(cmds []string, name string) bool {
		for _, c := range cmds {
			if c == name {
				return true
			}
		}
		return false
	}
	names := func(people int) []string {
		var out []string
		for _, c := range commandsFor(scopeGroup, people, true) {
			out = append(out, c.Command)
		}
		return out
	}
	if has(names(0), "nowy_wpis") || !has(names(1), "nowy_wpis") || has(names(1), "bilans") || !has(names(2), "bilans") {
		t.Fatalf("menu: 0=%v 1=%v 2=%v", names(0), names(1), names(2))
	}
	st := core.NewInstance(1)
	st.U1ID = 5
	for _, row := range replyKb(st) {
		for _, b := range row {
			if b == "⚖️ Bilans" {
				t.Fatal("jedna osoba: bez przycisku Bilans")
			}
		}
	}
}

func TestSoloDeleteHistoryNeedsOnlyOneConsent(t *testing.T) {
	e, st := soloEnv(t)
	st.Entries = append(st.Entries, core.Entry{ID: "e1", Date: "2026-12-09", Type: core.TypeSolo, ActorID: annaI, Status: core.StatusTelegram})
	e.say(annaI, "/usun_historie")
	e.clickLast(annaI, "✅ Zgoda")
	if len(st.Entries) != 0 {
		t.Fatalf("po zgodzie jednej osoby historia znika: %+v", st.Entries)
	}
}

func TestPairBalanceKeptAcrossSoloPeriod(t *testing.T) {
	e := newEnv(t)
	st := e.setup()
	e.b.mu.Lock() // SyncCommands działa w tle i czyta instancję
	defer e.b.mu.Unlock()
	st.Entries = append(st.Entries, core.Entry{ID: "t1", Date: "2026-12-09", Type: core.TypeTogether, ActorID: bartI, TargetID: annaI, Status: core.StatusTelegram})
	e.b.recalc(st)
	if st.Balance != 1 {
		t.Fatalf("bilans pary: %d", st.Balance)
	}
	st.U2ID = 0
	e.b.recalc(st)
	if st.Balance != 0 {
		t.Fatalf("jedna osoba: bilans ukryty, jest %d", st.Balance)
	}
	st.U2ID = bartI
	e.b.recalc(st)
	if st.Balance != 1 || len(st.Entries) != 1 {
		t.Fatalf("powrót tej samej pary przywraca bilans bez nowego cyklu: %d, %d wpisów", st.Balance, len(st.Entries))
	}
}

func TestSoloTextsHaveNoPartnerOrBalance(t *testing.T) {
	e, st := soloEnv(t)
	// przypomnienie o 21:00, automat o 22:00, pytanie następnego ranka — wszystko w liczbie pojedynczej i bez bilansu
	e.now = time.Date(2026, 12, 10, 21, 0, 0, 0, time.UTC)
	e.b.CheckSchedule()
	rem := e.api.lastText()
	if !strings.Contains(rem, "dopiszę dzień wolny") || strings.Contains(rem, "zgłosicie") || strings.Contains(rem, "solo") {
		t.Fatalf("przypomnienie: %q", rem)
	}
	e.now = time.Date(2026, 12, 10, 22, 0, 0, 0, time.UTC)
	e.b.CheckSchedule()
	auto := e.api.lastText()
	if !strings.Contains(auto, "Dopisałem dzień wolny") || strings.Contains(auto, "bilans") || strings.Contains(auto, "chcecie") {
		t.Fatalf("wpis automatyczny: %q", auto)
	}
	e.now = time.Date(2026, 12, 11, 8, 5, 0, 0, time.UTC)
	e.b.CheckSchedule()
	morning := e.api.lastText()
	if !strings.Contains(morning, "Poprawić?") || strings.Contains(morning, "bilans") || strings.Contains(morning, "Chcecie") {
		t.Fatalf("poranne pytanie: %q", morning)
	}
	// potwierdzenie wpisu i /pomoc
	st.GetOrCreateSite(annaI, "Dom Anny")
	e.say(annaI, "/nowy_wpis")
	e.clickLast(annaI, "👤 Sam dla siebie")
	e.clickLast(annaI, "Dom Anny")
	if got := e.api.lastText(); !strings.Contains(got, "Zapisane") || strings.Contains(got, "Bilans") {
		t.Fatalf("potwierdzenie: %q", got)
	}
	e.say(annaI, "/pomoc")
	help := e.api.lastText()
	if strings.Contains(help, "Waszym") || strings.Contains(help, "/rozlicz") || strings.Contains(help, "/bilans ") || strings.Contains(help, "Bilans:") || !strings.Contains(help, "/nowy_wpis") {
		t.Fatalf("pomoc: %q", help)
	}
	// eksport bez kolumn bilansu
	csv := e.b.csvReport(st, "", "cały okres")
	txt := e.b.txtReport(st, "", "cały okres")
	for _, s := range []string{csv, txt} {
		if strings.Contains(s, "ilans") {
			t.Fatalf("eksport z bilansem: %q", s)
		}
	}
}
