package store

import (
	"database/sql"
	"fmt"
	"os"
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
	in.Reg = s.Registry()
	in.Name = "Dziennik budowy"
	in.U1ID, in.U2ID = 1, 2
	in.Entries = append(in.Entries, core.Entry{ID: "e1", Date: "2026-12-10", Type: core.TypeAlone, ActorID: 1, TargetID: 2, Crew: 1, Status: "telegram"})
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
	if g.Name != "Dziennik budowy" || len(g.Entries) != 1 || g.Entries[0].Crew != 1 || len(g.Reg.Sites) != 1 || g.Reg.Sites[0].Name != "Młynów 10" {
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

func TestMigrationConvertsLegacyAudit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "old.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	legacy := "było: osoby A/B, godz. 18:30, dni 62, bilans pocz. 0, pracownicy false/false (dom. 0/0), święta false, wolne [], próg 0, miesięczne true → jest: osoby A/B, godz. 17:30, dni 62, bilans pocz. 0, pracownicy false/false (dom. 0/0), święta false, wolne [], próg 0, miesięczne true"
	_ = s.AddAudit(core.AuditRow{TS: "t1", Source: "panel", Action: "ustawienia", Detail: legacy})
	_ = s.AddAudit(core.AuditRow{TS: "t2", Source: "panel", Action: "ustawienia", Detail: "było: coś nieznanego"})
	s.Close()
	d, _ := sql.Open("sqlite", "file:"+path)
	d.Exec(`PRAGMA user_version = 2`) // jak baza z wydania 2.4.x
	d.Close()
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	rows, _ := s.ListAudit(0, 10)
	got := map[string]string{}
	for _, r := range rows {
		got[r.TS] = r.Detail
	}
	if got["t1"] != "Godzina pytania: 18:30 → 17:30" {
		t.Errorf("przekształcony: %q", got["t1"])
	}
	if got["t2"] != "było: coś nieznanego" {
		t.Errorf("nierozpoznany zostaje: %q", got["t2"])
	}
	if _, err := os.Stat(path + ".przed-v3"); err != nil {
		t.Errorf("kopia przed migracją: %v", err)
	}
}

// BenchmarkSaveInstance mierzy zapis całej instancji (JSON) przy rosnącej liczbie wpisów — podstawa decyzji o tabeli wpisów.
func BenchmarkSaveInstance(b *testing.B) {
	for _, n := range []int{500, 5000, 20000} {
		b.Run(fmt.Sprint(n, "_wpisow"), func(b *testing.B) {
			s, err := Open(filepath.Join(b.TempDir(), "b.db"))
			if err != nil {
				b.Fatal(err)
			}
			defer s.Close()
			in := core.NewInstance(-1)
			in.U1ID, in.U2ID = 1, 2
			for i := 0; i < n; i++ {
				in.Entries = append(in.Entries, core.Entry{ID: fmt.Sprintf("e%06d", i), Date: "2026-12-10", Time: "20:00", Type: core.TypeAlone, ActorID: 1, TargetID: 2, SiteID: 1, Status: "telegram", Note: "notatka"})
			}
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if err := s.SaveInstance(in); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func TestMigrationSitesToRegistry(t *testing.T) {
	path := filepath.Join(t.TempDir(), "v3.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	s.Close()
	d, _ := sql.Open("sqlite", "file:"+path)
	// grupy w starym formacie (budowy i notatki w grupie), baza w wersji 3
	d.Exec(`INSERT INTO instances VALUES(-1, '{"group_id":-1,"u1_id":1,"u2_id":2,"sites":[{"id":1,"name":"Dom","norm":"dom","owner":1,"shared":false,"seq":3}],"entries":[{"id":"e1","site_id":1,"type":"solo","actor_id":1}],"notes":[{"id":1,"site_id":1,"text":"n","by":1}]}')`)
	d.Exec(`INSERT INTO instances VALUES(-2, '{"group_id":-2,"u1_id":1,"u2_id":3,"sites":[{"id":1,"name":"Dom","norm":"dom","owner":1,"shared":false,"seq":7}],"entries":[{"id":"e2","site_id":1,"type":"solo","actor_id":1}]}')`)
	d.Exec(`PRAGMA user_version = 3`)
	d.Close()

	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err := os.Stat(path + ".przed-v4"); err != nil {
		t.Errorf("brak kopii bazy przed migracją: %v", err)
	}
	got, err := s.LoadInstances()
	if err != nil || len(got) != 2 {
		t.Fatalf("%v %v", got, err)
	}
	reg := s.Registry()
	if len(reg.Sites) != 1 || len(reg.Notes) != 1 || reg.Sites[0].LastSeq != 7 {
		t.Fatalf("rejestr: %+v", reg)
	}
	if got[0].Entries[0].SiteID != got[1].Entries[0].SiteID || got[0].Entries[0].SiteID != reg.Sites[0].ID {
		t.Fatal("wpisy wskazują scaloną budowę")
	}
	if got[0].Reg != reg || len(got[0].LegacySites) != 0 {
		t.Fatal("instancje używają wspólnego rejestru")
	}
	// zmiana w rejestrze zapisuje się razem z instancją i przeżywa restart
	got[1].GetOrCreateSite(3, "Garaż")
	if err := s.SaveInstance(got[1]); err != nil {
		t.Fatal(err)
	}
	s.Close()
	s2, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s2.Close()
	if len(s2.Registry().Sites) != 2 {
		t.Fatalf("po restarcie: %+v", s2.Registry().Sites)
	}
}
