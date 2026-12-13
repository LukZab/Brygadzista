package core

import (
	"strings"
	"testing"
	"time"
)

func TestNotes(t *testing.T) {
	st := evInst()
	now := time.Date(2026, 12, 14, 10, 30, 0, 0, time.UTC)
	site := st.GetOrCreateSite(1, "Hala X")

	if n, msg := st.AddNote(site.ID, "  ", 1, now); n != nil || msg == "" {
		t.Fatal("pusta notatka odrzucona")
	}
	if n, msg := st.AddNote(site.ID, strings.Repeat("ą", MaxNoteText+1), 1, now); n != nil || msg == "" {
		t.Fatal("za długa notatka odrzucona")
	}
	if n, msg := st.AddNote(site.ID, "x", 99, now); n != nil || msg == "" {
		t.Fatal("autor spoza grupy odrzucony")
	}
	if n, msg := st.AddNote(site.ID, "x", 0, now); n != nil || msg == "" {
		t.Fatal("brak autora odrzucony")
	}
	n1, msg := st.AddNote(site.ID, " Zamówić beton ", 1, now)
	if n1 == nil || msg != "" || n1.Text != "Zamówić beton" || n1.At != "2026-12-14 10:30" || n1.SiteID != site.ID {
		t.Fatalf("dodanie: %+v %q", n1, msg)
	}
	n2, _ := st.AddNote(999, "Bez budowy", 2, now) // nieznana budowa = bez budowy
	if n2.SiteID != 0 {
		t.Fatalf("nieznana budowa: %+v", n2)
	}
	st.Members = append(st.Members, 3)
	if n, _ := st.AddNote(0, "Od osoby spoza pary", 3, now); n == nil {
		t.Fatal("osoba spoza pary może pisać")
	}

	// lista: niewykonane najpierw, od najnowszej; wykonane na końcu
	st.SetNoteDone(n1.ID, true, 2, now)
	got := st.NotesOf(NoteFilterAll, 0)
	if len(got) != 3 || got[0].Text != "Od osoby spoza pary" || got[2].ID != n1.ID || !got[2].Done || got[2].DoneBy != 2 {
		t.Fatalf("kolejność: %+v", got)
	}
	st.SetNoteDone(n1.ID, false, 2, now)
	if f := st.FindNote(n1.ID); f.Done || f.DoneBy != 0 || f.DoneAt != "" {
		t.Fatalf("cofnięcie: %+v", f)
	}
	if st.NoteCount(int(site.ID), 0) != 1 || st.NoteCount(0, 0) != 2 || st.NoteCount(NoteFilterAll, 0) != 3 {
		t.Fatal("liczniki")
	}

	// edycja: autor zostaje, ślad zmiany
	later := now.Add(time.Hour)
	if msg := st.UpdateNote(n1.ID, 0, "Beton B25", later); msg != "" {
		t.Fatal(msg)
	}
	if f := st.FindNote(n1.ID); f.Text != "Beton B25" || f.By != 1 || f.Edited != "2026-12-14 11:30" || f.SiteID != 0 {
		t.Fatalf("edycja: %+v", f)
	}
	if msg := st.UpdateNote(12345, 0, "x", later); msg == "" {
		t.Fatal("edycja nieistniejącej")
	}

	// usunięcie budowy: notatki do „Bez budowy” z nazwą budowy
	n3, _ := st.AddNote(site.ID, "Klucze u kierownika", 1, now)
	if moved := st.DetachSiteNotes(site.ID, "Hala X"); moved != 1 {
		t.Fatalf("przeniesiono %d", moved)
	}
	if f := st.FindNote(n3.ID); f.SiteID != 0 || f.Text != "[Hala X] Klucze u kierownika" {
		t.Fatalf("przeniesiona: %+v", f)
	}

	if !st.DeleteNote(n3.ID) || st.DeleteNote(n3.ID) {
		t.Fatal("usuwanie")
	}

	// limit
	st.Reg.Notes = make([]Note, MaxNotesPerBucket)
	for i := range st.Reg.Notes {
		st.Reg.Notes[i].By = 1
	}
	if n, msg := st.AddNote(0, "x", 1, now); n != nil || !strings.Contains(msg, "pełny") {
		t.Fatalf("limit: %q", msg)
	}

	// usunięcie historii nie kasuje notatek: idą za budowami i osobami
	st.Reg.Notes = []Note{{ID: 1}, {ID: 2}}
	st.ClearHistory("2026-12-14")
	if len(st.Reg.Notes) != 2 {
		t.Fatalf("ClearHistory: %+v", st.Reg.Notes)
	}
}
