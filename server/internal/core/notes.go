package core

import (
	"sort"
	"strings"
	"time"
)

// Notatnik: krótkie notatki przypięte do budowy (albo bez budowy). Notatka z budową idzie za budową (dodaje ją i zmienia
// tylko właściciel budowy, widzą wszyscy w grupach, gdzie budowa jest widoczna); notatka bez budowy idzie za autorem
// i widzi ją tylko on. Nie wpływają na bilans ani statystyki i nie wysyłają przypomnień.

const (
	MaxNotesPerBucket = 500 // notatek jednej budowy albo jednego autora bez budowy
	MaxNoteText       = 1000
	noteTimeLayout    = "2006-01-02 15:04"
)

// Note — notatka z notatnika.
type Note struct {
	ID     uint32 `json:"id"`
	SiteID uint16 `json:"site_id"` // budowa (0 = bez budowy)
	Text   string `json:"text"`
	By     int64  `json:"by"`               // autor
	At     string `json:"at"`               // czas dodania, „RRRR-MM-DD GG:MM”
	Edited string `json:"edited,omitempty"` // czas ostatniej zmiany treści albo budowy (pusty = bez zmian)
	Done   bool   `json:"done,omitempty"`   // wykonano
	DoneBy int64  `json:"done_by,omitempty"`
	DoneAt string `json:"done_at,omitempty"`
}

// cleanNoteText przycina białe znaki i sprawdza długość; zwraca tekst i komunikat błędu.
func cleanNoteText(raw string) (string, string) {
	t := strings.TrimSpace(raw)
	if t == "" {
		return "", "Napisz treść notatki."
	}
	if len([]rune(t)) > MaxNoteText {
		return "", "Notatka jest za długa (najwyżej 1000 znaków)."
	}
	return t, ""
}

// siteVisibleHere — czy budowa jest widoczna w grupie (prywatna oznaczonej osoby albo wspólna pary).
func (st *Instance) siteVisibleHere(s *Site) bool {
	if s.Shared {
		return s.Pair != "" && s.Pair == st.PairKey()
	}
	return st.IsParticipant(s.OwnerID)
}

// NoteVisible — czy viewer widzi notatkę w tej grupie. viewer = 0: panel (widzi notatki bez budowy osób znanych w grupie).
func (st *Instance) NoteVisible(n *Note, viewer int64) bool {
	if n.SiteID != 0 {
		s := st.FindSite(n.SiteID)
		return s != nil && st.siteVisibleHere(s)
	}
	if viewer == 0 {
		return st.KnowsPerson(n.By)
	}
	return n.By == viewer
}

// CanEditNote — czy who może zmienić, oznaczyć albo usunąć notatkę: właściciel budowy (przy wspólnej — obie osoby pary),
// a przy notatce bez budowy jej autor. who = 0: panel (bez ograniczeń).
func (st *Instance) CanEditNote(n *Note, who int64) bool {
	if who == 0 {
		return true
	}
	if n.SiteID != 0 {
		return st.IsSiteOwner(st.FindSite(n.SiteID), who)
	}
	return n.By == who
}

func (st *Instance) bucketCount(siteID uint16, by int64) int {
	c := 0
	for _, n := range st.reg().Notes {
		if n.SiteID == siteID && (siteID != 0 || n.By == by) {
			c++
		}
	}
	return c
}

// AddNote dodaje notatkę. Do budowy notatkę dodaje tylko jej właściciel. Zwraca notatkę i komunikat błędu ("" gdy dodano).
func (st *Instance) AddNote(siteID uint16, text string, by int64, now time.Time) (*Note, string) {
	t, msg := cleanNoteText(text)
	if msg != "" {
		return nil, msg
	}
	if by == 0 || !st.KnowsPerson(by) {
		return nil, "Nie znam tej osoby."
	}
	if siteID != 0 {
		s := st.FindSite(siteID)
		if s == nil {
			siteID = 0
		} else if !st.IsSiteOwner(s, by) {
			return nil, "Notatki do budowy dodaje tylko jej właściciel."
		}
	}
	if st.bucketCount(siteID, by) >= MaxNotesPerBucket {
		return nil, "Notatnik jest pełny — usuń stare notatki."
	}
	r := st.reg()
	r.NextNoteID++
	r.Notes = append(r.Notes, Note{ID: r.NextNoteID, SiteID: siteID, Text: t, By: by, At: now.Format(noteTimeLayout)})
	return &r.Notes[len(r.Notes)-1], ""
}

// FindNote zwraca notatkę o danym id (lub nil).
func (st *Instance) FindNote(id uint32) *Note {
	r := st.reg()
	for i := range r.Notes {
		if r.Notes[i].ID == id {
			return &r.Notes[i]
		}
	}
	return nil
}

// UpdateNote zmienia treść i budowę notatki (autor zostaje ten sam; nowa budowa musi należeć do autora).
func (st *Instance) UpdateNote(id uint32, siteID uint16, text string, now time.Time) string {
	n := st.FindNote(id)
	if n == nil {
		return "Nie ma takiej notatki."
	}
	t, msg := cleanNoteText(text)
	if msg != "" {
		return msg
	}
	if siteID != 0 {
		s := st.FindSite(siteID)
		if s == nil {
			siteID = 0
		} else if siteID != n.SiteID && !st.IsSiteOwner(s, n.By) {
			return "Notatki do budowy dodaje tylko jej właściciel."
		}
	}
	if t != n.Text || siteID != n.SiteID {
		n.Edited = now.Format(noteTimeLayout)
	}
	n.Text, n.SiteID = t, siteID
	return ""
}

// SetNoteDone oznacza notatkę jako wykonaną albo cofa oznaczenie.
func (st *Instance) SetNoteDone(id uint32, done bool, by int64, now time.Time) string {
	n := st.FindNote(id)
	if n == nil {
		return "Nie ma takiej notatki."
	}
	n.Done = done
	if done {
		n.DoneBy, n.DoneAt = by, now.Format(noteTimeLayout)
	} else {
		n.DoneBy, n.DoneAt = 0, ""
	}
	return ""
}

// DeleteNote usuwa notatkę; zwraca false, gdy jej nie ma.
func (st *Instance) DeleteNote(id uint32) bool {
	r := st.reg()
	for i := range r.Notes {
		if r.Notes[i].ID == id {
			r.Notes = append(r.Notes[:i], r.Notes[i+1:]...)
			return true
		}
	}
	return false
}

// NoteFilterAll — filtr „wszystkie budowy” w NotesOf i NoteCount.
const NoteFilterAll = -1

// NotesOf zwraca notatki widoczne dla viewera w tej grupie, wybranej budowy (site = 0: bez budowy; NoteFilterAll:
// wszystkie): najpierw niewykonane, w obrębie grup od najnowszej.
func (st *Instance) NotesOf(site int, viewer int64) []Note {
	var out []Note
	for i := range st.reg().Notes {
		n := &st.reg().Notes[i]
		if (site == NoteFilterAll || int(n.SiteID) == site) && st.NoteVisible(n, viewer) {
			out = append(out, *n)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Done != out[j].Done {
			return !out[i].Done
		}
		return out[i].ID > out[j].ID
	})
	return out
}

// NoteCount — liczba notatek budowy widocznych dla viewera (jak w NotesOf).
func (st *Instance) NoteCount(site int, viewer int64) int {
	return len(st.NotesOf(site, viewer))
}

// DetachSiteNotes przenosi notatki usuwanej budowy do „Bez budowy” (u autora), dopisując jej nazwę na początku treści
// (nic nie ginie). Zwraca liczbę przeniesionych notatek.
func (st *Instance) DetachSiteNotes(siteID uint16, siteName string) int {
	moved := 0
	r := st.reg()
	for i := range r.Notes {
		n := &r.Notes[i]
		if n.SiteID != siteID || siteID == 0 {
			continue
		}
		n.SiteID = 0
		if txt := "[" + siteName + "] " + n.Text; len([]rune(txt)) <= MaxNoteText {
			n.Text = txt
		} else {
			n.Text = string([]rune(txt)[:MaxNoteText])
		}
		moved++
	}
	return moved
}

// DeleteSite usuwa budowę z rejestru (notatki trafiają do „Bez budowy” u autorów). Zwraca liczbę przeniesionych notatek.
func (st *Instance) DeleteSite(id uint16) int {
	r := st.reg()
	for i := range r.Sites {
		if r.Sites[i].ID == id {
			moved := st.DetachSiteNotes(id, r.Sites[i].Name)
			r.Sites = append(r.Sites[:i], r.Sites[i+1:]...)
			return moved
		}
	}
	return 0
}

// PanelNotes — notatki widoczne w panelu grupy (budowy tej grupy oraz notatki bez budowy osób znanych w grupie).
func (st *Instance) PanelNotes() []Note {
	out := []Note{}
	for i := range st.reg().Notes {
		if n := st.reg().Notes[i]; st.NoteVisible(&n, 0) {
			out = append(out, n)
		}
	}
	return out
}
