package core

// EntryConflict sprawdza reguły dnia i zwraca komunikat (pusty = brak konfliktu).
// Wpis wspólny wyklucza inne wpisy tego dnia; każda osoba ma najwyżej jeden wpis dziennie
// (dozwolone: wspólny, solo+solo, solo + „sam na rzecz drugiego”). Wpisy auto, cofnięte i rozliczenia (pełne i częściowe) nie liczą się.
func EntryConflict(st *Instance, date, typ string, actor int64, excludeID string, name Namer) string {
	for i := range st.Entries {
		e := &st.Entries[i]
		if e.ID == excludeID || e.Date != date {
			continue
		}
		if e.Status == StatusCancelled || e.Status == StatusAuto || e.Type == TypeSettlement || e.Type == TypePartial {
			continue
		}
		if e.Type == TypeTogether {
			return "Na ten dzień jest już wpis wspólny: " + EntryDesc(e, st, name) + ". Wpis wspólny wyklucza inne wpisy z tego samego dnia."
		}
		if typ == TypeTogether {
			return "Nie można dodać wpisu wspólnego — " + name(e.ActorID) + " ma już wpis z tego dnia: " + EntryDesc(e, st, name) + "."
		}
		if e.ActorID == actor {
			return name(actor) + " ma już wpis z tego dnia: " + EntryDesc(e, st, name) + "."
		}
	}
	return ""
}

// FindAutoEntry — wpis automatyczny danej osoby z danego dnia.
func FindAutoEntry(st *Instance, date string, actor int64) *Entry {
	for i := range st.Entries {
		e := &st.Entries[i]
		if e.Status == StatusAuto && e.Date == date && e.ActorID == actor {
			return e
		}
	}
	return nil
}

// ApprovePendingAutos zatwierdza wpisy automatyczne z dni wcześniejszych niż today.
func ApprovePendingAutos(st *Instance, today string) {
	for i := range st.Entries {
		e := &st.Entries[i]
		if e.AutoPending && e.Date != today {
			e.AutoPending = false
			if e.Status == StatusAuto {
				e.Status = StatusActive
			}
		}
	}
}

// UserCovered — czy osoba ma wpis (lub wpis wspólny) w danym dniu.
func UserCovered(st *Instance, date string, uid int64) bool {
	for i := range st.Entries {
		e := &st.Entries[i]
		if e.Date != date || e.Status == StatusCancelled {
			continue
		}
		if e.ActorID == uid || e.Type == TypeTogether {
			return true
		}
	}
	return false
}

// LastSettlementDate zwraca datę ostatniego aktywnego rozliczenia ("" gdy brak).
// Wpisy liczą się w kolejności dopisywania, więc wpis z datą wcześniejszą
// trafiłby do bieżącego cyklu — dlatego takich dat nie przyjmujemy.
func LastSettlementDate(st *Instance) string {
	d := ""
	for i := range st.Entries {
		e := &st.Entries[i]
		if e.Type == TypeSettlement && e.Status != StatusCancelled {
			d = e.Date
		}
	}
	return d
}

// CrewAsks — czy bot pyta o pracowników osoby uid.
func (st *Instance) CrewAsks(uid int64) bool {
	if !st.CrewOn {
		return false
	}
	switch uid {
	case st.U1ID:
		return !st.CrewSkipU1
	case st.U2ID:
		return !st.CrewSkipU2
	}
	return true
}
