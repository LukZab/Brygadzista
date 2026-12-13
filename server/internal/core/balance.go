package core

import "time"

// CalcDelta liczy wpływ wpisu na bilans. Konwencja: bilans > 0 ⇒ osoba 1 ma do odpracowania dni na rzecz osoby 2.
// Znak zależy od ID osób (nie od slotów), więc zamiana kolejności osób nie przekłamuje historii.
// Wartość bezwzględna = 1 + pracownicy wykonawcy (gościa przy together).
func CalcDelta(e *Entry, st *Instance) int {
	if !st.Settling() { // jedna osoba: bez rozliczania, wpisy nie zmieniają bilansu
		return 0
	}
	if e.Type == TypePartial { // dłużnik oddaje Days dni: bilans zbliża się do zera
		switch e.ActorID {
		case st.U1ID:
			return -e.Days
		case st.U2ID:
			return e.Days
		}
		return 0
	}
	if e.Type != TypeTogether && e.Type != TypeAlone { // solo i joint (budowa wspólna) nie zmieniają bilansu
		return 0
	}
	if e.Type == TypeAlone && (e.ActorID == e.TargetID || (e.ActorID != st.U1ID && e.ActorID != st.U2ID)) {
		return 0
	}
	m := 1 + int(e.Crew)
	switch e.TargetID {
	case st.U1ID:
		return m
	case st.U2ID:
		return -m
	}
	return 0
}

// Recalculate przelicza bilans od zera: start od InitialBalance, rozliczenie zeruje i otwiera nowy cykl.
// Zmiana pary osób (jako zbioru) dopisuje wpis rozliczenia „nowy cykl” — tylko gdy były już wpisy i `now` jest ważne.
func Recalculate(st *Instance, now time.Time) {
	if st.U1ID != 0 && st.U2ID != 0 {
		same := (st.PairA == st.U1ID && st.PairB == st.U2ID) || (st.PairA == st.U2ID && st.PairB == st.U1ID)
		if !same {
			if st.PairA != 0 && st.PairB != 0 && len(st.Entries) > 0 && !now.IsZero() {
				st.Entries = append(st.Entries, Entry{
					ID: NewEntryID(now, 0), Date: now.Format("2006-01-02"), Time: now.Format("15:04"),
					Type: TypeSettlement, Status: StatusActive, Note: "Zmiana osób rozliczanych — nowy cykl",
				})
			}
			st.PairA, st.PairB = st.U1ID, st.U2ID
		}
	}
	st.Balance = st.InitialBalance
	switch {
	case len(st.Entries) > 0:
		st.CycleStartDate = st.Entries[0].Date
	case !now.IsZero():
		st.CycleStartDate = now.Format("2006-01-02")
	}
	for i := range st.Entries {
		e := &st.Entries[i]
		if e.Status == StatusCancelled {
			e.Delta = 0
			continue
		}
		if e.Type == TypeSettlement {
			e.Delta = 0
			st.Balance = 0
			st.CycleStartDate = e.Date
			continue
		}
		e.Delta = CalcDelta(e, st)
		prev := st.Balance
		st.Balance += e.Delta
		if st.Balance == 0 && prev != 0 {
			st.CycleStartDate = e.Date
		}
	}
	if !st.Settling() { // bilans istnieje tylko przy dwóch osobach; wpisy zostają i wrócą do rachunku po oznaczeniu pary
		st.Balance = 0
	}
}
