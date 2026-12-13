package core

import (
	"testing"
	"time"
)

func evInst() *Instance {
	st := NewInstance(1)
	st.U1ID, st.U2ID = 1, 2
	return st
}

func TestReminderDates(t *testing.T) {
	st := evInst() // pn–pt
	cases := []struct{ date, d3, d1 string }{
		{"2026-12-17", "2026-12-14", "2026-12-16"}, // czwartek → poniedziałek
		{"2026-12-14", "2026-12-09", "2026-12-13"}, // poniedziałek → śr., a „1 dzień” to niedziela
		{"2026-12-15", "2026-12-10", "2026-12-14"},
		{"2026-12-28", "2026-12-21", "2026-12-27"}, // święta 25–26.12 i weekend pomijane (Wigilia wolna od 2025)
		{"2026-01-05", "2025-12-30", "2026-01-04"}, // przełom roku: 1.01 wolne, 6.01 jeszcze nie ma w zakresie
	}
	for _, c := range cases {
		d3, d1 := ReminderDates(st, c.date)
		if d3 != c.d3 || d1 != c.d1 {
			t.Errorf("%s: d3=%s d1=%s, chciałem %s %s", c.date, d3, d1, c.d3, c.d1)
		}
	}
	st.DaysOff = []string{"2026-12-16"}
	if d3, _ := ReminderDates(st, "2026-12-17"); d3 != "2026-12-11" {
		t.Errorf("dzień wolny pomijany: %s", d3)
	}
	st.ActiveDaysMask = 0
	if d3, d1 := ReminderDates(st, "2026-12-17"); d3 != "" || d1 != "2026-12-16" {
		t.Errorf("brak dni roboczych: %q %q", d3, d1)
	}
}

func TestParsePlanDate(t *testing.T) {
	ok := map[string]string{"2026-12-20": "2026-12-20", "20.12": "2026-12-20", "20.12.2026": "2026-12-20", "5.1": "2027-01-05", "05-01-27": "2027-01-05", "10.12": "2026-12-10", "29.02": "2028-02-29"}
	for in, want := range ok {
		if got, err := ParsePlanDate(in, "2026-12-10"); err != nil || got != want {
			t.Errorf("%q → %q %v, chciałem %s", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "jutro", "31.02", "32.1", "1.2.3.4", "20.12 abc", "20.12.2026x", "0.1"} {
		if _, err := ParsePlanDate(bad, "2026-12-10"); err == nil {
			t.Errorf("%q powinno być błędem", bad)
		}
	}
}

func TestEventLifecycleAndDue(t *testing.T) {
	st := evInst()
	st.EventTime = "20:00"                                // mechanika przypomnień o ustalonej godzinie
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC) // czwartek
	if _, msg := st.AddEvent("2026-12-09", "x", 0, 1, now); msg == "" {
		t.Fatal("data z przeszłości")
	}
	if _, msg := st.AddEvent("2026-12-17", "  ", 0, 1, now); msg == "" {
		t.Fatal("pusta nazwa")
	}
	e, msg := st.AddEvent("2026-12-17", "Odbiór u Kowalskich", 0, 1, now)
	if msg != "" || e.Remind3Sent || e.Remind1Sent {
		t.Fatalf("dodanie: %q %+v", msg, e)
	}
	if got := st.DueReminders("2026-12-13"); len(got) != 0 {
		t.Fatal("za wcześnie")
	}
	got := st.DueReminders("2026-12-14")
	if len(got) != 1 || got[0].Days != 3 {
		t.Fatalf("3 dni robocze: %+v", got)
	}
	if len(st.DueReminders("2026-12-14")) != 1 {
		t.Fatal("bez oznaczenia (nieudana wysyłka) przypomnienie ma wrócić")
	}
	got[0].MarkReminded()
	if got := st.DueReminders("2026-12-14"); len(got) != 0 {
		t.Fatal("tylko raz")
	}
	got = st.DueReminders("2026-12-16")
	if len(got) != 1 || got[0].Days != 1 {
		t.Fatalf("1 dzień: %+v", got)
	}
	got[0].MarkReminded()
	if got := st.DueReminders("2026-12-17"); len(got) != 0 {
		t.Fatal("w dniu wydarzenia nic")
	}
	// termin za blisko: wydarzenie jutro, dziś po godzinie pytania → przypomnienie „jutro” już nie wyjdzie
	late := time.Date(2026, 12, 10, 21, 0, 0, 0, time.UTC)
	e2, _ := st.AddEvent("2026-12-11", "Jutro", 0, 1, late)
	if !e2.Remind3Sent || !e2.Remind1Sent {
		t.Fatalf("pominięte przypomnienia: %+v", e2)
	}
	e3, _ := st.AddEvent("2026-12-11", "Jutro wcześnie", 0, 1, now)
	if !e3.Remind3Sent || e3.Remind1Sent {
		t.Fatalf("jutro, przed godziną pytania: %+v", e3)
	}
	// zmiana daty przelicza flagi
	id3, id2 := e3.ID, e2.ID
	if msg := st.UpdateEvent(id3, "2026-12-30", "Później", 0, 2, now); msg != "" || st.FindEvent(id3).Remind1Sent {
		t.Fatalf("zmiana daty: %q %+v", msg, st.FindEvent(id3))
	}
	if !st.DeleteEvent(id2) || st.DeleteEvent(id2) {
		t.Fatal("usuwanie")
	}
	if !st.PruneEvents("2027-03-01") || len(st.Events) != 0 {
		t.Fatalf("porządkowanie: %+v", st.Events)
	}
}

func TestDueRemindersSameDay(t *testing.T) {
	st := evInst()
	st.ActiveDaysMask = 0b0000010 // tylko poniedziałek
	// wydarzenie we wtorek: 3 dni robocze przed = poniedziałek sprzed 2 tygodni, więc nie zbiega się z 1 dniem
	if d3, d1 := ReminderDates(st, "2026-12-15"); d3 == d1 {
		t.Fatalf("d3=%s d1=%s", d3, d1)
	}
	st.ActiveDaysMask = 0b0000100 // tylko wtorek; wydarzenie w środę: d1 = wtorek, d3 = wtorek 3 tyg. wcześniej
	st.Events = []Event{{ID: 1, Date: "2026-12-16"}}
	if got := st.DueReminders("2026-12-15"); len(got) != 1 || got[0].Days != 1 {
		t.Fatalf("%+v", got)
	} else if got[0].MarkReminded(); !st.Events[0].Remind3Sent || len(st.DueReminders("2026-12-15")) != 0 {
		t.Fatal("jedna wiadomość zamyka oba przypomnienia")
	}
}

func TestValidateEventDateLeapDay(t *testing.T) {
	if msg := ValidateEventDate("2028-02-29", "2026-12-13"); msg != "" {
		t.Fatalf("29.02 najbliższego roku przestępnego powinno dać się zaplanować: %q", msg)
	}
	if msg := ValidateEventDate("2032-01-01", "2026-12-13"); msg == "" {
		t.Fatal("zbyt odległa data powinna być odrzucona")
	}
}

// Przypomnienia o wydarzeniach mają własną godzinę (domyślnie 07:00), niezależną od godziny pytania wieczornego.
func TestEventTimeSeparateFromPrompt(t *testing.T) {
	st := evInst()
	if st.EventHM() != "07:00" || st.PromptTime == st.EventHM() {
		t.Fatalf("domyślna godzina: %q (pytanie %q)", st.EventHM(), st.PromptTime)
	}
	// wydarzenie jutro, dziś 08:00: przypomnienie „1 dzień przed” (dziś o 07:00) już minęło
	now := time.Date(2026, 12, 10, 8, 0, 0, 0, time.UTC)
	e, _ := st.AddEvent("2026-12-11", "Jutro", 0, 1, now)
	if !e.Remind1Sent {
		t.Fatalf("po godzinie przypomnień: %+v", e)
	}
	// dziś 06:00: przypomnienie jeszcze wyjdzie, choć pytanie wieczorne jest dopiero o 20:00
	early := time.Date(2026, 12, 10, 6, 0, 0, 0, time.UTC)
	e2, _ := st.AddEvent("2026-12-11", "Jutro 2", 0, 1, early)
	if e2.Remind1Sent {
		t.Fatalf("przed godziną przypomnień: %+v", e2)
	}
	st.EventTime = "21:00"
	if st.EventHM() != "21:00" {
		t.Fatal("własna godzina")
	}
}

func TestValidateEventDateFromTomorrow(t *testing.T) {
	if msg := ValidateEventDate("2026-12-13", "2026-12-13"); msg == "" {
		t.Error("dzisiejsza data nie powinna przejść")
	}
	if msg := ValidateEventDate("2026-12-12", "2026-12-13"); msg == "" {
		t.Error("data z przeszłości nie powinna przejść")
	}
	if msg := ValidateEventDate("2026-12-14", "2026-12-13"); msg != "" {
		t.Errorf("jutro powinno przejść: %s", msg)
	}
}
