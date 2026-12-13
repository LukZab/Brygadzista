package core

import "strconv"

// PlDays — „1 dzień”, „2 dni”, „5 dni” (wartość bezwzględna).
func PlDays(n int) string {
	if n < 0 {
		n = -n
	}
	if n == 1 {
		return "1 dzień"
	}
	return strconv.Itoa(n) + " dni"
}

// PlWorkers — „1 pracownik”, „2 pracowników”.
func PlWorkers(n int) string {
	if n == 1 {
		return "1 pracownik"
	}
	return strconv.Itoa(n) + " pracowników"
}

// BalanceText — opis bilansu bez odmiany imion i nazwisk.
func BalanceText(st *Instance, name Namer) string {
	if st.Balance == 0 {
		return "saldo wyrównane — brak dni roboczych do odpracowania"
	}
	a, b := name(st.U1ID), name(st.U2ID)
	if st.Balance > 0 {
		return PlDays(st.Balance) + " do odpracowania — " + a + " dla " + b
	}
	return PlDays(st.Balance) + " do odpracowania — " + b + " dla " + a
}

// EntryDesc — krótki opis wpisu („razem, na rzecz: B; A (+1 pracownik) — „Budowa””).
func EntryDesc(e *Entry, st *Instance, name Namer) string {
	w := ""
	if e.Crew > 0 {
		w = " (+" + PlWorkers(int(e.Crew)) + ")"
	}
	var d string
	switch e.Type {
	case TypeTogether:
		d = "razem, dla " + name(e.TargetID)
		if e.Crew > 0 {
			d += "; " + name(st.GuestOf(e)) + w
		}
		if e.CrewHost > 0 {
			d += "; " + name(e.TargetID) + " (+" + PlWorkers(int(e.CrewHost)) + ")"
		}
	case TypeJoint:
		d = "razem na wspólnej budowie"
		if e.Crew > 0 {
			d += "; " + name(e.ActorID) + w
		}
		if e.CrewHost > 0 {
			d += "; " + name(st.OtherUser(e.ActorID)) + " (+" + PlWorkers(int(e.CrewHost)) + ")"
		}
	case TypeAlone:
		d = name(e.ActorID) + w + " sam dla " + name(e.TargetID)
	case TypeSolo:
		d = name(e.ActorID) + w + " solo"
	case TypeOff:
		d = name(e.ActorID) + ": dzień wolny"
	case TypeSettlement:
		d = "rozliczenie (bilans wyzerowany)"
	case TypePartial:
		d = "rozliczenie częściowe: " + name(e.ActorID) + " rozliczył(a) " + PlDays(e.Days) + " dla " + name(e.TargetID)
	default:
		d = e.Type
	}
	if e.Note != "" {
		d += " — „" + e.Note + "”"
	}
	return d
}
