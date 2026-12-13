package core

import (
	"strings"
	"testing"
)

func TestJointEntryNoDebtAndStats(t *testing.T) {
	st := inst()
	sh := st.GetOrCreateSharedSite(A, "Wspólna Werów")
	add(st, Entry{Date: "2026-12-01", Type: TypeJoint, ActorID: A, SiteID: sh.ID, Crew: 2, CrewHost: 1})
	add(st, Entry{Date: "2026-12-02", Type: TypeSolo, ActorID: B, SiteID: sh.ID, Crew: 1})
	Recalculate(st, now)
	if st.Balance != 0 {
		t.Fatalf("wspólna budowa nie tworzy długu: bilans %d", st.Balance)
	}
	s := Stats(st, "")
	if len(s) != 1 || s[0].P1 != 3 || s[0].P2 != 4 || s[0].Total != 7 {
		t.Fatalf("statystyki: %+v", s)
	}
	if !UserCovered(st, "2026-12-01", B) {
		t.Error("joint pokrywa obie osoby")
	}
	if d := EntryDesc(&st.Entries[0], st, name); !strings.Contains(d, "razem na wspólnej budowie") || !strings.Contains(d, "Bartek Nowak (+1 pracownik)") {
		t.Errorf("opis: %s", d)
	}
}

func TestJointDayRules(t *testing.T) {
	st := inst()
	add(st, Entry{Date: "2026-12-01", Type: TypeJoint, ActorID: A})
	if EntryConflict(st, "2026-12-01", TypeSolo, B, "", name) == "" {
		t.Error("joint wyklucza inne wpisy dnia")
	}
	add(st, Entry{Date: "2026-12-02", Type: TypeSolo, ActorID: B})
	if EntryConflict(st, "2026-12-02", TypeJoint, A, "", name) == "" {
		t.Error("nie można dodać joint, gdy jest inny wpis")
	}
}

func TestSharedSiteViews(t *testing.T) {
	st := inst()
	pa := st.GetOrCreateSite(A, "Dom A")
	st.GetOrCreateSite(B, "Dom B")
	sh := st.GetOrCreateSharedSite(B, "Hala")
	if !sh.Shared || pa.Shared {
		t.Fatal("flaga shared")
	}
	solo := SiteViewForEntry(TypeSolo, A, 0)
	if n := st.SiteCountIn(solo); n != 2 {
		t.Errorf("solo A widzi własne i wspólne: %d", n)
	}
	if n := st.SiteCountIn(SiteViewForEntry(TypeAlone, B, A)); n != 1 {
		t.Errorf("praca dla A: tylko budowy A: %d", n)
	}
	joint := SiteViewForEntry(TypeJoint, A, 0)
	if r := st.SearchSitesIn(joint, "hal"); len(r) != 1 || r[0].ID != sh.ID {
		t.Errorf("joint widzi tylko wspólne: %v", r)
	}
	if st.GetOrCreateSiteIn(solo, "hala") != sh {
		t.Error("solo z nazwą wspólnej budowy trafia na wspólną")
	}
	if st.GetOrCreateSharedSite(A, "HALA") != sh {
		t.Error("nazwa wspólnej budowy unikalna")
	}
}

func TestMoveSite(t *testing.T) {
	st := inst()
	pa := st.GetOrCreateSite(A, "Dom")
	st.GetOrCreateSite(B, "Dom")
	if msg := st.MoveSite(pa.ID, B, false, st.SharedSiteUsed(pa.ID)); msg == "" {
		t.Error("kolizja nazwy u B")
	}
	if msg := st.MoveSite(pa.ID, 0, true, st.SharedSiteUsed(pa.ID)); msg != "" || !st.FindSite(pa.ID).Shared {
		t.Fatalf("do wspólnych: %q", msg)
	}
	add(st, Entry{Date: "2026-12-01", Type: TypeJoint, ActorID: A, SiteID: pa.ID})
	if msg := st.MoveSite(pa.ID, A, false, st.SharedSiteUsed(pa.ID)); msg == "" {
		t.Error("budowa z wpisami joint zostaje wspólna")
	}
	if msg := st.MoveSite(pa.ID, C, false, st.SharedSiteUsed(pa.ID)); msg == "" {
		t.Error("osoba spoza pary")
	}
}
