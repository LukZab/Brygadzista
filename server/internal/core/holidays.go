package core

import (
	"sort"
	"strings"
	"time"
)

// Easter zwraca niedzielę wielkanocną (kalendarz gregoriański, algorytm Meeusa/Jonesa/Butchera).
func Easter(year int) time.Time {
	a := year % 19
	b := year / 100
	c := year % 100
	d, e := b/4, b%4
	f := (b + 8) / 25
	g := (b - f + 1) / 3
	h := (19*a + b - d - g + 15) % 30
	i, k := c/4, c%4
	l := (32 + 2*e + 2*i - h - k) % 7
	m := (a + 11*h + 22*l) / 451
	month := (h + l - 7*m + 114) / 31
	day := (h+l-7*m+114)%31 + 1
	return time.Date(year, time.Month(month), day, 0, 0, 0, 0, time.UTC)
}

// Holidays zwraca polskie dni ustawowo wolne od pracy w danym roku: data (RRRR-MM-DD) → nazwa.
// Wigilia (24.12) jest dniem wolnym od 2025 roku.
func Holidays(year int) map[string]string {
	h := map[string]string{}
	add := func(t time.Time, name string) { h[t.Format("2006-01-02")] = name }
	fixed := func(m time.Month, d int, name string) { add(time.Date(year, m, d, 0, 0, 0, 0, time.UTC), name) }
	fixed(time.January, 1, "Nowy Rok")
	fixed(time.January, 6, "Święto Trzech Króli")
	fixed(time.May, 1, "Święto Pracy")
	fixed(time.May, 3, "Święto Konstytucji 3 Maja")
	fixed(time.August, 15, "Wniebowzięcie NMP")
	fixed(time.November, 1, "Wszystkich Świętych")
	fixed(time.November, 11, "Święto Niepodległości")
	if year >= 2025 {
		fixed(time.December, 24, "Wigilia")
	}
	fixed(time.December, 25, "Boże Narodzenie")
	fixed(time.December, 26, "Drugi dzień Bożego Narodzenia")
	e := Easter(year)
	add(e, "Wielkanoc")
	add(e.AddDate(0, 0, 1), "Poniedziałek Wielkanocny")
	add(e.AddDate(0, 0, 49), "Zielone Świątki")
	add(e.AddDate(0, 0, 60), "Boże Ciało")
	return h
}

// HolidayName zwraca nazwę święta dla daty RRRR-MM-DD ("" gdy to nie święto).
func HolidayName(date string) string {
	t, err := time.Parse("2006-01-02", date)
	if err != nil {
		return ""
	}
	return Holidays(t.Year())[date]
}

// NormalizeDaysOff porządkuje listę dni wolnych: poprawne daty, bez duplikatów, rosnąco.
func NormalizeDaysOff(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, d := range in {
		d = strings.TrimSpace(d)
		if _, err := time.Parse("2006-01-02", d); err != nil || seen[d] {
			continue
		}
		seen[d] = true
		out = append(out, d)
	}
	sort.Strings(out)
	return out
}

// IsWorkday — czy bot ma pytać o wpis w danym dniu: dzień tygodnia jest aktywny, to nie święto (chyba że
// AskOnHolidays) i nie ręcznie wskazany dzień wolny instancji.
func IsWorkday(st *Instance, date string) bool {
	t, err := time.Parse("2006-01-02", date)
	if err != nil {
		return false
	}
	dow := int(t.Weekday()) // 0=nd
	if dow == 0 {
		dow = 7
	}
	if st.ActiveDaysMask&(1<<uint(dow)) == 0 {
		return false
	}
	if !st.AskOnHolidays && HolidayName(date) != "" {
		return false
	}
	for _, d := range st.DaysOff {
		if d == date {
			return false
		}
	}
	return true
}
