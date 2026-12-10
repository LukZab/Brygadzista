package store

import (
	"database/sql"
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

func TestMigrations(t *testing.T) {
	path := filepath.Join(t.TempDir(), "m.db")
	// „stara” baza z wydań 2.0.x: tabele są, user_version = 0
	old, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := old.Exec(`CREATE TABLE kv (key TEXT PRIMARY KEY, value TEXT NOT NULL); INSERT INTO kv VALUES('a','1');
		CREATE TABLE instances (group_id INTEGER PRIMARY KEY, data TEXT NOT NULL);`); err != nil {
		t.Fatal(err)
	}
	old.Close()
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if v, ok := s.GetKV("a"); !ok || v != "1" {
		t.Errorf("dane starej bazy zgubione: %q %v", v, ok)
	}
	if s.SchemaVersion() != len(migrations) {
		t.Errorf("wersja schematu %d", s.SchemaVersion())
	}
	s.Close()
	if s, err = Open(path); err != nil || s.SchemaVersion() != len(migrations) { // ponowne otwarcie nic nie psuje
		t.Fatalf("reopen: %v", err)
	}
	s.Close()
	// baza z nowszego programu
	d, _ := sql.Open("sqlite", "file:"+path)
	d.Exec(`PRAGMA user_version = 99`)
	d.Close()
	if _, err := Open(path); err == nil {
		t.Error("nowszy schemat powinien dać błąd")
	}
}

func TestAuditStore(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "a.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for i := 0; i < 3; i++ {
		if err := s.AddAudit(core.AuditRow{TS: "2026-12-10 10:00:0" + string(rune('0'+i)), Source: "panel", GroupID: int64(i % 2), Action: "wpis", Detail: "d"}); err != nil {
			t.Fatal(err)
		}
	}
	all, _ := s.ListAudit(0, 10)
	one, _ := s.ListAudit(0+1, 10)
	if len(all) != 3 || all[0].ID < all[1].ID || len(one) != 1 {
		t.Fatalf("audit: %+v / %+v", all, one)
	}
}
