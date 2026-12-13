package core

import (
	"testing"
	"time"
)

func TestSitesFollowPeopleAndPairs(t *testing.T) {
	reg := &Registry{}
	g1 := NewInstance(-1)
	g1.Reg, g1.U1ID, g1.U2ID = reg, 1, 2
	g2 := NewInstance(-2)
	g2.Reg, g2.U1ID, g2.U2ID = reg, 1, 3 // osoba 1 w innej grupie, z inną parą

	priv := g1.GetOrCreateSite(1, "Dom")
	sh := g1.GetOrCreateSharedSite(1, "Hala")
	if priv == nil || sh == nil || sh.Pair != "1_2" {
		t.Fatalf("budowy: %+v %+v", priv, sh)
	}
	// prywatna idzie za osobą
	if got := g2.GetOrCreateSite(1, "dom"); got == nil || got.ID != priv.ID {
		t.Fatalf("prywatna budowa powinna być ta sama w drugiej grupie: %+v", got)
	}
	if len(g2.VisibleSites()) != 1 {
		t.Fatalf("w drugiej grupie widać tylko budowę osoby: %+v", g2.VisibleSites())
	}
	// wspólna idzie za parą, nie za grupą
	g3 := NewInstance(-3)
	g3.Reg, g3.U1ID, g3.U2ID = reg, 2, 1 // ta sama para w nowej grupie (kolejność bez znaczenia)
	if got := g3.GetOrCreateSharedSite(2, "HALA"); got == nil || got.ID != sh.ID {
		t.Fatalf("wspólna budowa pary: %+v", got)
	}
	if len(g2.VisibleSites()) != 1 || len(g3.VisibleSites()) != 2 {
		t.Fatalf("widoczność: %d %d", len(g2.VisibleSites()), len(g3.VisibleSites()))
	}
	// notatki: do budowy tylko właściciel, bez budowy tylko autor
	now := time.Date(2026, 12, 14, 10, 30, 0, 0, time.UTC)
	if n, msg := g1.AddNote(priv.ID, "x", 2, now); n != nil || msg == "" {
		t.Fatal("nie-właściciel nie dodaje notatki do budowy")
	}
	g1.Members = []int64{3}
	n, _ := g1.AddNote(priv.ID, "beton", 1, now)
	own, _ := g1.AddNote(0, "moje", 1, now)
	if n == nil || own == nil {
		t.Fatal("notatki właściciela")
	}
	if len(g2.NotesOf(NoteFilterAll, 1)) != 2 || len(g2.NotesOf(NoteFilterAll, 3)) != 1 {
		t.Fatalf("w drugiej grupie: właściciel widzi 2, inny tylko notatkę budowy: %d %d", len(g2.NotesOf(NoteFilterAll, 1)), len(g2.NotesOf(NoteFilterAll, 3)))
	}
	if len(g1.NotesOf(NoteFilterAll, 2)) != 1 {
		t.Fatal("druga osoba pary widzi notatkę budowy, ale nie cudzą prywatną")
	}
	if g1.CanEditNote(n, 2) || !g1.CanEditNote(n, 1) {
		t.Fatal("zmienia tylko właściciel")
	}
}

func TestMigrateLegacy(t *testing.T) {
	mk := func(gid int64, u1, u2 int64) *Instance {
		in := NewInstance(gid)
		in.U1ID, in.U2ID = u1, u2
		return in
	}
	a, b := mk(-1, 1, 2), mk(-2, 1, 3)
	a.LegacySites = []Site{{ID: 1, Name: "Dom", Norm: "dom", OwnerID: 1, LastSeq: 5}, {ID: 2, Name: "Hala", Norm: "hala", OwnerID: 1, Shared: true}}
	b.LegacySites = []Site{{ID: 1, Name: "Dom", Norm: "dom", OwnerID: 1, LastSeq: 9}, {ID: 2, Name: "Hala", Norm: "hala", OwnerID: 1, Shared: true}}
	a.Entries = []Entry{{ID: "e1", SiteID: 1}, {ID: "e2", SiteID: 2}}
	b.Entries = []Entry{{ID: "e3", SiteID: 1}}
	a.LegacyNotes = []Note{{ID: 1, SiteID: 1, Text: "n1", By: 1}, {ID: 2, Text: "bez", By: 2}}
	b.LegacyNotes = []Note{{ID: 1, SiteID: 1, Text: "n2", By: 1}}
	reg := &Registry{}
	if reg.MigrateLegacy([]*Instance{b, a}) != 2 {
		t.Fatal("dwie grupy do przeniesienia")
	}
	if len(reg.Sites) != 3 { // Dom (scalona), Hala pary 1_2, Hala pary 1_3
		t.Fatalf("budowy: %+v", reg.Sites)
	}
	if a.Entries[0].SiteID != b.Entries[0].SiteID {
		t.Fatal("wpisy obu grup wskazują scaloną budowę")
	}
	if a.Entries[1].SiteID == 0 || reg.findSite(a.Entries[1].SiteID).Pair != "1_2" {
		t.Fatalf("wspólna budowa pary: %+v", reg.Sites)
	}
	if reg.findSite(a.Entries[0].SiteID).LastSeq != 9 {
		t.Fatal("ostatnie użycie = największe")
	}
	if len(reg.Notes) != 3 || a.LegacySites != nil || a.LegacyNotes != nil {
		t.Fatalf("notatki: %+v", reg.Notes)
	}
	ids := map[uint32]bool{}
	for _, n := range reg.Notes {
		ids[n.ID] = true
	}
	if len(ids) != 3 {
		t.Fatal("numery notatek są unikalne")
	}
	if reg.MigrateLegacy([]*Instance{a, b}) != 0 {
		t.Fatal("drugie uruchomienie nic nie zmienia")
	}
}
