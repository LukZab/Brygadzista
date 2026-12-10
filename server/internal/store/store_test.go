package store

import (
	"path/filepath"
	"testing"

	"brygadzista/internal/core"
)

func TestRoundTrip(t *testing.T) {
	p := filepath.Join(t.TempDir(), "t.db")
	s, err := Open(p)
	if err != nil {
		t.Fatal(err)
	}
	in := core.NewInstance(-42)
	in.Name = "Dziennik budowy"
	in.U1ID, in.U2ID = 1, 2
	in.Entries = append(in.Entries, core.Entry{ID: "e1", Date: "2026-12-10", Type: core.TypeAlone, ActorID: 1, TargetID: 2, Crew: 1, Status: "active"})
	in.GetOrCreateSite(2, "Młynów 10")
	if err := s.SaveInstance(in); err != nil {
		t.Fatal(err)
	}
	_ = s.SetKV("tg_offset", "77")
	s.Close()

	s, err = Open(p) // ponowne otwarcie = restart usługi
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	got, err := s.LoadInstances()
	if err != nil || len(got) != 1 {
		t.Fatalf("%v %v", got, err)
	}
	g := got[0]
	if g.Name != "Dziennik budowy" || len(g.Entries) != 1 || g.Entries[0].Crew != 1 || len(g.Sites) != 1 || g.Sites[0].Name != "Młynów 10" {
		t.Fatalf("%+v", g)
	}
	if v, ok := s.GetKV("tg_offset"); !ok || v != "77" {
		t.Fatal("kv")
	}
	_ = s.DeleteInstance(-42)
	if got, _ := s.LoadInstances(); len(got) != 0 {
		t.Fatal("usuwanie")
	}
}
