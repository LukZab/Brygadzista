package core

import (
	"fmt"
	"regexp"
)

var entryDateRe = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

// EntryRequest — dane wpisu przysłane do zapisu (nowego albo poprawianego).
type EntryRequest struct {
	ID, Date, Type, Status string
	ActorID                *int64 // nil = osoba 1
	TargetID               int64
	Days, Crew, CrewHost   int
}

// CheckedEntry — dane po sprawdzeniu i uzupełnieniu wartościami domyślnymi.
type CheckedEntry struct {
	Date, Type, Status string
	Actor, Target      int64
	Days               int
	Crew, CrewHost     uint8
	Special            bool // rozliczenie pełne albo częściowe: bez budowy i pracowników
}

// EntryError — powód odrzucenia wpisu; Conflict odróżnia kolizję z innym wpisem od błędnych danych.
type EntryError struct {
	Msg      string
	Conflict bool
}

func (e *EntryError) Error() string { return e.Msg }

func badEntry(msg string) *EntryError { return &EntryError{Msg: msg} }

// CheckEntry sprawdza reguły wpisu niezależne od budowy. Nie zmienia instancji.
func CheckEntry(st *Instance, in EntryRequest, today string, name Namer) (CheckedEntry, *EntryError) {
	c := CheckedEntry{Date: in.Date, Type: in.Type, Status: in.Status, Actor: st.U1ID, Target: in.TargetID}
	if c.Date == "" {
		c.Date = today
	}
	if !entryDateRe.MatchString(c.Date) {
		return c, badEntry("niepoprawna data")
	}
	if c.Type == "" {
		c.Type = TypeSolo
	}
	switch c.Type {
	case TypeTogether, TypeAlone, TypeSolo, TypeSettlement:
	case TypeJoint:
		c.Target = 0
	case TypePartial: // „Rozlicz X dni” — jak /rozlicz X w bocie
		c.Days = in.Days
		if old := st.FindEntry(in.ID); old != nil && old.Type == TypePartial {
			if c.Days == 0 {
				c.Days = old.Days
			}
			if c.Days < 1 || c.Days > 3660 {
				return c, badEntry("liczba dni do rozliczenia musi być od 1 do 3660")
			}
			break
		}
		lim := st.Balance
		if lim < 0 {
			lim = -lim
		}
		if lim == 0 {
			return c, badEntry("bilans wynosi 0 — nie ma czego rozliczać")
		}
		if c.Days < 1 || c.Days > lim {
			return c, badEntry(fmt.Sprintf("liczba dni do rozliczenia musi być od 1 do %d", lim))
		}
	default:
		return c, badEntry("nieznany typ wpisu")
	}
	c.Special = c.Type == TypeSettlement || c.Type == TypePartial
	if c.Status == "" {
		c.Status = StatusActive
	}
	if c.Status != StatusActive && c.Status != StatusAuto && c.Status != StatusCancelled {
		return c, badEntry("nieznany status")
	}
	if in.ActorID != nil {
		c.Actor = *in.ActorID
	}
	if c.Status == StatusActive && !c.Special {
		if msg := EntryConflict(st, c.Date, c.Type, c.Actor, in.ID, name); msg != "" {
			return c, &EntryError{Msg: msg, Conflict: true}
		}
	}
	if !c.Special {
		c.Crew = uint8(max(0, min(MaxCrew, in.Crew)))
		if IsJointDay(c.Type) {
			c.CrewHost = uint8(max(0, min(MaxCrew, in.CrewHost)))
		}
	}
	if !c.Special && c.Status != StatusCancelled {
		if old := st.FindEntry(in.ID); old == nil || old.Date != c.Date {
			if ls := LastSettlementDate(st); ls != "" && c.Date < ls {
				return c, badEntry("data wpisu jest sprzed ostatniego rozliczenia (" + ls + ")")
			}
		}
	}
	return c, nil
}
