package core

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// Field — jedno ustawienie instancji w czytelnej postaci (do dziennika zmian).
type Field struct{ Label, Value string }

// SettingsFields opisuje ustawienia instancji; kolejność pól jest stała (porównywanie po pozycji).
func SettingsFields(nameA, nameB, prompt string, mask uint8, initial int, crewA, crewB bool, defA, defB uint8, holidays bool, daysOff []string, alert int, monthly bool) []Field {
	yn := func(b bool) string {
		if b {
			return "tak"
		}
		return "nie"
	}
	off := "brak"
	if len(daysOff) > 0 {
		off = strings.Join(daysOff, ", ")
	}
	return []Field{
		{"Osoba A", nameOrNone(nameA)},
		{"Osoba B", nameOrNone(nameB)},
		{"Godzina pytania", prompt},
		{"Dni tygodnia", DaysMaskText(mask)},
		{"Bilans początkowy", strconv.Itoa(initial)},
		{"Pytanie o pracowników (" + nameOrNone(nameA) + ")", yn(crewA)},
		{"Pytanie o pracowników (" + nameOrNone(nameB) + ")", yn(crewB)},
		{"Domyślna ekipa (" + nameOrNone(nameA) + ")", strconv.Itoa(int(defA))},
		{"Domyślna ekipa (" + nameOrNone(nameB) + ")", strconv.Itoa(int(defB))},
		{"Pytanie w święta", yn(holidays)},
		{"Dni wolne", off},
		{"Próg bilansu", strconv.Itoa(alert)},
		{"Podsumowanie miesięczne", yn(monthly)},
	}
}

func nameOrNone(n string) string {
	if n == "" || strings.HasSuffix(n, "ID 0") || n == "0" {
		return "nie wybrano"
	}
	return n
}

// DaysMaskText — maska dni (bit d = dzień 1..7, pn..nd) jako „pn–pt” albo lista.
func DaysMaskText(mask uint8) string {
	names := [...]string{"", "pn", "wt", "śr", "cz", "pt", "sb", "nd"}
	var on []int
	for d := 1; d <= 7; d++ {
		if mask&(1<<uint(d)) != 0 {
			on = append(on, d)
		}
	}
	if len(on) == 0 {
		return "żadne"
	}
	if len(on) == 7 {
		return "codziennie"
	}
	if on[len(on)-1]-on[0] == len(on)-1 && len(on) >= 3 { // ciągły zakres
		return names[on[0]] + "–" + names[on[len(on)-1]]
	}
	var parts []string
	for _, d := range on {
		parts = append(parts, names[d])
	}
	return strings.Join(parts, ", ")
}

// DiffFields zwraca „Etykieta: było → jest” dla pól, które się zmieniły (porównanie po pozycji).
func DiffFields(prev, cur []Field) string {
	var out []string
	for i := range cur {
		if i < len(prev) && prev[i].Value != cur[i].Value {
			out = append(out, cur[i].Label+": "+prev[i].Value+" → "+cur[i].Value)
		}
	}
	return strings.Join(out, "; ")
}

var legacySnap = regexp.MustCompile(`^osoby (.*?)/(.*?), godz\. (.*?), dni (\d+), bilans pocz\. (-?\d+), pracownicy (true|false)/(true|false) \(dom\. (\d+)/(\d+)\), święta (true|false), wolne \[(.*?)\], próg (\d+), miesięczne (true|false)$`)

func legacyFields(s string) ([]Field, bool) {
	m := legacySnap.FindStringSubmatch(s)
	if m == nil {
		return nil, false
	}
	mask, _ := strconv.Atoi(m[4])
	initial, _ := strconv.Atoi(m[5])
	defA, _ := strconv.Atoi(m[8])
	defB, _ := strconv.Atoi(m[9])
	alert, _ := strconv.Atoi(m[12])
	var off []string
	if strings.TrimSpace(m[11]) != "" {
		off = strings.Fields(m[11])
	}
	return SettingsFields(m[1], m[2], m[3], uint8(mask), initial, m[6] == "true", m[7] == "true", uint8(defA), uint8(defB), m[10] == "true", off, alert, m[13] == "true"), true
}

// ConvertLegacySettingsDetail zamienia stary wpis „było: … → jest: …” na listę różnic.
// Zwraca false, gdy tekstu nie da się rozpoznać (wtedy wpis zostaje bez zmian).
func ConvertLegacySettingsDetail(detail string) (string, bool) {
	rest, ok := strings.CutPrefix(detail, "było: ")
	if !ok {
		return "", false
	}
	before, after, ok := strings.Cut(rest, " → jest: ")
	if !ok {
		return "", false
	}
	a, ok1 := legacyFields(before)
	b, ok2 := legacyFields(after)
	if !ok1 || !ok2 {
		return "", false
	}
	if d := DiffFields(a, b); d != "" {
		return d, true
	}
	return fmt.Sprint("bez zmian w widocznych ustawieniach"), true
}
