package core

import "fmt"

// ClampCrew ogranicza liczbę pracowników do 0..MaxCrew.
func ClampCrew(n int) uint8 { return uint8(max(0, min(MaxCrew, n))) }

// NormalizeCrew zwraca pracowników wykonawcy i gospodarza dla wpisu: rozliczenia ich nie mają,
// a pracownicy gospodarza występują tylko we wpisach wspólnych (razem / wspólna budowa).
func NormalizeCrew(typ string, crew, crewHost int) (uint8, uint8) {
	if typ == TypeSettlement || typ == TypePartial || typ == TypeOff {
		return 0, 0
	}
	c, h := ClampCrew(crew), ClampCrew(crewHost)
	if !IsJointDay(typ) {
		h = 0
	}
	return c, h
}

// CheckPartialDays sprawdza liczbę dni rozliczenia częściowego. existing = istniejący wpis edytowany (może być nil):
// przy edycji rozliczenia częściowego 0 oznacza „bez zmiany”, a limitem jest 3660; nowe rozliczenie nie może przekroczyć
// bieżącego bilansu (wartość bezwzględna). Zwraca (dni, komunikat błędu); pusty komunikat = poprawnie.
func CheckPartialDays(st *Instance, existing *Entry, days int) (int, string) {
	if existing != nil && existing.Type == TypePartial {
		if days == 0 {
			days = existing.Days
		}
		if days < 1 || days > 3660 {
			return days, "liczba dni do rozliczenia musi być od 1 do 3660"
		}
		return days, ""
	}
	lim := st.Balance
	if lim < 0 {
		lim = -lim
	}
	if lim == 0 {
		return days, "bilans wynosi 0 — nie ma czego rozliczać"
	}
	if days < 1 || days > lim {
		return days, fmt.Sprintf("liczba dni do rozliczenia musi być od 1 do %d", lim)
	}
	return days, ""
}

// CheckBeforeSettlement odrzuca datę sprzed ostatniego rozliczenia (dla nowego wpisu lub zmiany daty istniejącego).
func CheckBeforeSettlement(st *Instance, existing *Entry, date string) string {
	if existing != nil && existing.Date == date {
		return ""
	}
	if ls := LastSettlementDate(st); ls != "" && date < ls {
		return "data wpisu jest sprzed ostatniego rozliczenia (" + ls + ")"
	}
	return ""
}
