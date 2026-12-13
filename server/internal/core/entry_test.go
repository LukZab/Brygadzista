package core

import "testing"

func TestCheckEntry(t *testing.T) {
	st := NewInstance(1)
	st.U1ID, st.U2ID = 10, 20
	name := func(id int64) string { return "X" }

	c, err := CheckEntry(st, EntryRequest{Crew: 99, CrewHost: 3}, "2026-12-13", name)
	if err != nil || c.Date != "2026-12-13" || c.Type != TypeSolo || c.Status != StatusActive || c.Actor != 10 || int(c.Crew) != MaxCrew || c.CrewHost != 0 {
		t.Fatalf("domyślne: %+v %v", c, err)
	}
	for _, in := range []EntryRequest{
		{Date: "13.12.2026"},
		{Type: "bzdura"},
		{Status: "bzdura"},
		{Type: TypePartial, Days: 1}, // bilans 0
	} {
		if _, err := CheckEntry(st, in, "2026-12-13", name); err == nil || err.Conflict {
			t.Errorf("%+v: oczekiwany błąd danych, jest %v", in, err)
		}
	}

	st.Entries = []Entry{{ID: "a", Date: "2026-12-10", Type: TypeSolo, ActorID: 10, Status: StatusActive}}
	if _, err := CheckEntry(st, EntryRequest{Date: "2026-12-10"}, "2026-12-13", name); err == nil || !err.Conflict {
		t.Fatalf("oczekiwana kolizja, jest %v", err)
	}
	st.Entries = []Entry{{ID: "s", Date: "2026-12-10", Type: TypeSettlement, Status: StatusActive}}
	if _, err := CheckEntry(st, EntryRequest{Date: "2026-12-09"}, "2026-12-13", name); err == nil {
		t.Fatal("data sprzed rozliczenia przeszła")
	}
}
