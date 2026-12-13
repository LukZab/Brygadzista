package core

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Wydarzenia „Zaplanuj dzień”: wpisane z wyprzedzeniem, z przypomnieniem 3 dni robocze i 1 dzień (kalendarzowy)
// przed, o godzinie wieczornego pytania. Nie są wpisami dziennika, więc nie wpływają na bilans ani statystyki.

const (
	MaxEventsPerInstance = 200
	MaxEventTitle        = 100
	MaxEventAheadDays    = 1470 // ok. 4 lat: pozwala zaplanować 29.02 najbliższego roku przestępnego
	eventKeepDays        = 30   // tyle dni po terminie wydarzenie zostaje na liście (potem jest usuwane)
	dateLayout           = "2006-01-02"
)

// Event — wydarzenie w planie dnia grupy; widzą je wszyscy w grupie.
type Event struct {
	ID          uint32 `json:"id"`
	Date        string `json:"date"` // RRRR-MM-DD
	Title       string `json:"title"`
	SiteID      uint16 `json:"site_id"`      // opcjonalna budowa (0 = brak)
	CreatedBy   int64  `json:"created_by"`   // czyj to dzień (osoba, która zaplanowała; 0 = cała grupa)
	Remind3Sent bool   `json:"remind3_sent"` // przypomnienie „3 dni robocze przed” już wysłane (lub pominięte)
	Remind1Sent bool   `json:"remind1_sent"` // przypomnienie „1 dzień przed” już wysłane (lub pominięte)
}

// ReminderDates zwraca daty przypomnień dla wydarzenia w dniu date: 3 dni robocze przed (cofając się po dniach
// roboczych instancji: IsWorkday — dni tygodnia, święta, dni wolne) oraz 1 dzień kalendarzowy przed.
// Pusty napis = brak takiej daty (np. żaden dzień tygodnia nie jest aktywny).
func ReminderDates(st *Instance, date string) (d3, d1 string) {
	t, err := time.Parse(dateLayout, date)
	if err != nil {
		return "", ""
	}
	d1 = t.AddDate(0, 0, -1).Format(dateLayout)
	left := 3
	for i := 1; i <= 60; i++ {
		d := t.AddDate(0, 0, -i).Format(dateLayout)
		if IsWorkday(st, d) {
			left--
			if left == 0 {
				return d, d1
			}
		}
	}
	return "", d1
}

// ParsePlanDate rozumie datę wydarzenia wpisaną przez człowieka: RRRR-MM-DD, DD.MM.RRRR, DD.MM (najbliższe takie
// wystąpienie nie wcześniej niż today) i DD.MM.RR. Zwraca RRRR-MM-DD albo błąd.
func ParsePlanDate(raw, today string) (string, error) {
	s := strings.TrimSpace(raw)
	now, err := time.Parse(dateLayout, today)
	if err != nil {
		return "", err
	}
	if t, err := time.Parse(dateLayout, s); err == nil {
		return t.Format(dateLayout), nil
	}
	s = strings.NewReplacer("/", ".", "-", ".", " ", ".").Replace(strings.TrimSuffix(s, "."))
	parts := strings.Split(s, ".")
	nums := make([]int, len(parts))
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n <= 0 || len(p) > 4 {
			return "", fmt.Errorf("nie rozumiem daty")
		}
		nums[i] = n
	}
	switch len(nums) {
	case 2: // DD.MM: najbliższe takie wystąpienie nie wcześniej niż dziś (29.02 — najbliższy rok przestępny)
		for y := now.Year(); y <= now.Year()+8; y++ {
			t := time.Date(y, time.Month(nums[1]), nums[0], 0, 0, 0, 0, time.UTC)
			if t.Day() != nums[0] || int(t.Month()) != nums[1] {
				if nums[1] == 2 && nums[0] == 29 {
					continue
				}
				return "", fmt.Errorf("taka data nie istnieje")
			}
			if !t.Before(now) {
				return t.Format(dateLayout), nil
			}
		}
	case 3:
		y := nums[2]
		if y < 100 {
			y += 2000
		}
		return checkCal(time.Date(y, time.Month(nums[1]), nums[0], 0, 0, 0, 0, time.UTC), nums[0], nums[1])
	}
	return "", fmt.Errorf("nie rozumiem daty")
}

func checkCal(t time.Time, d, m int) (string, error) {
	if t.Day() != d || int(t.Month()) != m {
		return "", fmt.Errorf("taka data nie istnieje")
	}
	return t.Format(dateLayout), nil
}

// ValidateEventDate sprawdza, czy datę da się zaplanować: nie wcześniej niż dziś i nie dalej niż MaxEventAheadDays.
func ValidateEventDate(date, today string) string {
	d, err := time.Parse(dateLayout, date)
	if err != nil {
		return "Niepoprawna data."
	}
	t, _ := time.Parse(dateLayout, today)
	switch {
	case d.Before(t):
		return "Ta data już minęła — wydarzenie planuje się od dziś naprzód."
	case d.After(t.AddDate(0, 0, MaxEventAheadDays)):
		return "Planować można najwyżej ok. 4 lat naprzód."
	}
	return ""
}

// AddEvent dodaje wydarzenie. now to bieżąca chwila (do pominięcia przypomnień, których pora już minęła).
// Zwraca wydarzenie i komunikat błędu ("" gdy dodano).
func (st *Instance) AddEvent(date, title string, siteID uint16, by int64, now time.Time) (*Event, string) {
	title = TruncateName(strings.TrimSpace(title), MaxEventTitle)
	if title == "" {
		return nil, "Podaj nazwę wydarzenia."
	}
	today := now.Format(dateLayout)
	if msg := ValidateEventDate(date, today); msg != "" {
		return nil, msg
	}
	if len(st.Events) >= MaxEventsPerInstance {
		return nil, "Za dużo wydarzeń na liście — usuń zbędne."
	}
	if siteID != 0 && st.FindSite(siteID) == nil {
		siteID = 0
	}
	st.NextEventID++
	e := Event{ID: st.NextEventID, Date: date, Title: title, SiteID: siteID, CreatedBy: by}
	e.skipPast(st, now)
	st.Events = append(st.Events, e)
	sort.SliceStable(st.Events, func(i, j int) bool { return st.Events[i].Date < st.Events[j].Date })
	return st.FindEvent(e.ID), ""
}

// skipPast oznacza jako wysłane te przypomnienia, których dzień już minął albo których pora (godzina pytania) dziś już minęła.
func (e *Event) skipPast(st *Instance, now time.Time) {
	today := now.Format(dateLayout)
	passed := func(d string) bool {
		return d == "" || d < today || (d == today && minutesOf(now) >= hmToMin(st.PromptTime))
	}
	d3, d1 := ReminderDates(st, e.Date)
	e.Remind3Sent, e.Remind1Sent = passed(d3), passed(d1)
}

func minutesOf(t time.Time) int { return t.Hour()*60 + t.Minute() }

func hmToMin(s string) int {
	var h, m int
	if _, err := fmt.Sscanf(s, "%d:%d", &h, &m); err != nil {
		return 20 * 60
	}
	return h*60 + m
}

// FindEvent zwraca wydarzenie o danym id (lub nil).
func (st *Instance) FindEvent(id uint32) *Event {
	for i := range st.Events {
		if st.Events[i].ID == id {
			return &st.Events[i]
		}
	}
	return nil
}

// DeleteEvent usuwa wydarzenie; zwraca false, gdy go nie ma.
func (st *Instance) DeleteEvent(id uint32) bool {
	for i := range st.Events {
		if st.Events[i].ID == id {
			st.Events = append(st.Events[:i], st.Events[i+1:]...)
			return true
		}
	}
	return false
}

// UpdateEvent zmienia datę, nazwę, budowę i osobę wydarzenia; zmiana daty przelicza, które przypomnienia jeszcze przed nami.
func (st *Instance) UpdateEvent(id uint32, date, title string, siteID uint16, by int64, now time.Time) string {
	e := st.FindEvent(id)
	if e == nil {
		return "Nie ma takiego wydarzenia."
	}
	title = TruncateName(strings.TrimSpace(title), MaxEventTitle)
	if title == "" {
		return "Podaj nazwę wydarzenia."
	}
	if date != e.Date {
		if msg := ValidateEventDate(date, now.Format(dateLayout)); msg != "" {
			return msg
		}
		e.Date = date
		e.skipPast(st, now)
	}
	if siteID != 0 && st.FindSite(siteID) == nil {
		siteID = 0
	}
	e.Title, e.SiteID, e.CreatedBy = title, siteID, by
	sort.SliceStable(st.Events, func(i, j int) bool { return st.Events[i].Date < st.Events[j].Date })
	return ""
}

// UpcomingEvents zwraca wydarzenia od dziś naprzód (rosnąco po dacie).
func (st *Instance) UpcomingEvents(today string) []Event {
	var out []Event
	for _, e := range st.Events {
		if e.Date >= today {
			out = append(out, e)
		}
	}
	return out
}

// PruneEvents usuwa wydarzenia dawno po terminie. Zwraca true, gdy coś usunięto.
func (st *Instance) PruneEvents(today string) bool {
	t, err := time.Parse(dateLayout, today)
	if err != nil {
		return false
	}
	limit := t.AddDate(0, 0, -eventKeepDays).Format(dateLayout)
	kept := st.Events[:0]
	for _, e := range st.Events {
		if e.Date >= limit {
			kept = append(kept, e)
		}
	}
	changed := len(kept) != len(st.Events)
	st.Events = kept
	return changed
}

// EventReminder — przypomnienie do wysłania dziś.
type EventReminder struct {
	Event  *Event
	Days   int // 3 = „3 dni robocze przed”, 1 = „1 dzień przed”
	Kalend bool
}

// DueReminders zwraca przypomnienia przypadające na today (każde wydarzenie najwyżej raz; gdy oba wypadają tego
// samego dnia, wychodzi jedno — „jutro”). Niczego nie oznacza: po udanej wysyłce wywołaj MarkReminded.
func (st *Instance) DueReminders(today string) []EventReminder {
	var out []EventReminder
	for i := range st.Events {
		e := &st.Events[i]
		if e.Date <= today {
			continue
		}
		d3, d1 := ReminderDates(st, e.Date)
		switch {
		case !e.Remind1Sent && d1 == today:
			out = append(out, EventReminder{Event: e, Days: 1})
		case !e.Remind3Sent && d3 == today:
			out = append(out, EventReminder{Event: e, Days: 3})
		}
	}
	return out
}

// MarkReminded oznacza przypomnienie jako wysłane (przypomnienie „jutro” zamyka też „3 dni robocze przed”).
func (r EventReminder) MarkReminded() {
	r.Event.Remind1Sent = r.Event.Remind1Sent || r.Days == 1
	r.Event.Remind3Sent = true
}

// ReminderPlanText opisuje, kiedy przyjdą przypomnienia o wydarzeniu (dla potwierdzenia przy dodaniu); today to dziś.
func ReminderPlanText(st *Instance, e *Event, today string) string {
	d3, d1 := ReminderDates(st, e.Date)
	var parts []string
	if !e.Remind3Sent && d3 != "" {
		parts = append(parts, PlDate(d3)+" (3 dni robocze przed)")
	}
	if !e.Remind1Sent && d1 != "" {
		parts = append(parts, PlDate(d1)+" (1 dzień przed)")
	}
	if len(parts) == 0 {
		return "Przypomnienia już nie zdążą wyjść (termin za blisko)."
	}
	return "Przypomnę: " + strings.Join(parts, " i ") + " o " + st.PromptTime + "."
}

var plWeekdays = [...]string{"niedz.", "pon.", "wt.", "śr.", "czw.", "pt.", "sob."}

// PlDate zapisuje datę RRRR-MM-DD jako „pon. 15.12.2026”.
func PlDate(date string) string {
	t, err := time.Parse(dateLayout, date)
	if err != nil {
		return date
	}
	return plWeekdays[t.Weekday()] + " " + t.Format("02.01.2006")
}

// KnowsPerson — czy uid jest osobą rozliczaną albo znaną z grupy (do przypisania wydarzenia osobie).
func (st *Instance) KnowsPerson(uid int64) bool {
	if uid == st.U1ID || uid == st.U2ID {
		return true
	}
	for _, m := range st.Members {
		if m == uid {
			return true
		}
	}
	return false
}

// ClearHistory usuwa całą historię grupy: wpisy pracy, wydarzenia z planu dni i notatki; bilans wraca do 0,
// a nowy cykl zaczyna się od today. Zwraca liczbę usuniętych wpisów, wydarzeń i notatek. Nowe dane grupy dopisuj tutaj.
func (st *Instance) ClearHistory(today string) (entries, events, notes int) {
	entries, events, notes = len(st.Entries), len(st.Events), len(st.Notes)
	st.Entries = nil
	st.Events = nil
	st.Notes = nil
	st.Balance = 0
	st.CycleStartDate = today
	return entries, events, notes
}
