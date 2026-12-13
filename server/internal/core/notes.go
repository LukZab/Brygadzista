package core

import (
	"sort"
	"strings"
	"time"
)

// Notatnik: krótkie notatki przypięte do budowy (albo bez budowy). Zapisuje je każda znana osoba w grupie,
// widzą wszyscy. Nie wpływają na bilans ani statystyki i nie wysyłają przypomnień.

const (
	MaxNotesPerInstance = 500
	MaxNoteText         = 1000
	noteTimeLayout      = "2006-01-02 15:04"
)

// Note — notatka w notatniku grupy.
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

// AddNote dodaje notatkę. Zwraca notatkę i komunikat błędu ("" gdy dodano).
func (st *Instance) AddNote(siteID uint16, text string, by int64, now time.Time) (*Note, string) {
	t, msg := cleanNoteText(text)
	if msg != "" {
		return nil, msg
	}
	if by == 0 || !st.KnowsPerson(by) {
		return nil, "Nie znam tej osoby."
	}
	if len(st.Notes) >= MaxNotesPerInstance {
		return nil, "Notatnik jest pełny — usuń stare notatki."
	}
	if siteID != 0 && st.FindSite(siteID) == nil {
		siteID = 0
	}
	st.NextNoteID++
	st.Notes = append(st.Notes, Note{ID: st.NextNoteID, SiteID: siteID, Text: t, By: by, At: now.Format(noteTimeLayout)})
	return &st.Notes[len(st.Notes)-1], ""
}

// FindNote zwraca notatkę o danym id (lub nil).
func (st *Instance) FindNote(id uint32) *Note {
	for i := range st.Notes {
		if st.Notes[i].ID == id {
			return &st.Notes[i]
		}
	}
	return nil
}

// UpdateNote zmienia treść i budowę notatki (autor zostaje ten sam).
func (st *Instance) UpdateNote(id uint32, siteID uint16, text string, now time.Time) string {
	n := st.FindNote(id)
	if n == nil {
		return "Nie ma takiej notatki."
	}
	t, msg := cleanNoteText(text)
	if msg != "" {
		return msg
	}
	if siteID != 0 && st.FindSite(siteID) == nil {
		siteID = 0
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
	for i := range st.Notes {
		if st.Notes[i].ID == id {
			st.Notes = append(st.Notes[:i], st.Notes[i+1:]...)
			return true
		}
	}
	return false
}

// NoteFilterAll — filtr „wszystkie budowy” w NotesOf i NoteCount.
const NoteFilterAll = -1

// NotesOf zwraca notatki wybranej budowy (site = 0: bez budowy; NoteFilterAll: wszystkie): najpierw niewykonane,
// w obrębie grup od najnowszej.
func (st *Instance) NotesOf(site int) []Note {
	var out []Note
	for _, n := range st.Notes {
		if site == NoteFilterAll || int(n.SiteID) == site {
			out = append(out, n)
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

// NoteCount — liczba notatek budowy (jak w NotesOf).
func (st *Instance) NoteCount(site int) int {
	n := 0
	for _, x := range st.Notes {
		if site == NoteFilterAll || int(x.SiteID) == site {
			n++
		}
	}
	return n
}

// DetachSiteNotes przenosi notatki usuwanej budowy do „Bez budowy”, dopisując jej nazwę na początku treści
// (nic nie ginie). Zwraca liczbę przeniesionych notatek.
func (st *Instance) DetachSiteNotes(siteID uint16, siteName string) int {
	moved := 0
	for i := range st.Notes {
		n := &st.Notes[i]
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
