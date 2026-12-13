package bot

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"brygadzista/internal/core"
	"brygadzista/internal/tg"
)

// periodCutoff zamienia kod okresu ("7","14","30","90","m","a") na datę graniczną i opis.
func (b *Bot) periodCutoff(code string) (cutoff, label string) {
	switch code {
	case "a":
		return "", "cały okres"
	case "m":
		return b.Now().Format("2006-01")[:7] + "-01", "ten miesiąc"
	}
	n, _ := strconv.Atoi(code)
	if n <= 0 {
		n = 30
	}
	return b.Now().AddDate(0, 0, -n).Format("2006-01-02"), fmt.Sprintf("ostatnie %d dni", n)
}

func periodKb(prefix string, withShort bool) tg.Inline {
	var first []tg.Button
	if withShort {
		first = []tg.Button{{Text: "7 dni", Data: prefix + "7"}, {Text: "14 dni", Data: prefix + "14"}, {Text: "30 dni", Data: prefix + "30"}}
	} else {
		first = []tg.Button{{Text: "7 dni", Data: prefix + "7"}, {Text: "30 dni", Data: prefix + "30"}, {Text: "90 dni", Data: prefix + "90"}}
	}
	return tg.Inline{first, {{Text: "Ten miesiąc", Data: prefix + "m"}, {Text: "Cały okres", Data: prefix + "a"}}, {{Text: "Anuluj", Data: "c"}}}
}

// statsPeriodCode zamienia argument /statystyki na kod okresu: w (tydzień), m (miesiąc), q (kwartał), y (rok); "" = nieznany.
func statsPeriodCode(arg string) string {
	a := core.NormalizeName(strings.TrimSpace(arg))
	switch {
	case a == "w" || strings.HasPrefix(a, "tydz") || strings.HasPrefix(a, "tyg"):
		return "w"
	case a == "m" || strings.HasPrefix(a, "mies"):
		return "m"
	case a == "q" || strings.HasPrefix(a, "kwart"):
		return "q"
	case a == "y" || strings.HasPrefix(a, "rok"):
		return "y"
	}
	return ""
}

func statsPeriodKb() tg.Inline {
	return tg.Inline{
		{{Text: "Tydzień", Data: "s:w"}, {Text: "Miesiąc", Data: "s:m"}, {Text: "Kwartał", Data: "s:q"}, {Text: "Rok", Data: "s:y"}},
		{{Text: "📄 Eksportuj wpisy do pliku", Data: "m:eksport_wpisow"}},
		{{Text: "Anuluj", Data: "c"}},
	}
}

// statsPeriod zwraca początek bieżącego okresu kalendarzowego (tydzień od poniedziałku) i jego opis.
func (b *Bot) statsPeriod(code string) (from, label string) {
	n := b.Now()
	y, m, d := n.Date()
	day := func(t time.Time) string { return t.Format("2006-01-02") }
	switch code {
	case "w":
		off := (int(n.Weekday()) + 6) % 7 // poniedziałek = 0
		start := time.Date(y, m, d, 0, 0, 0, 0, n.Location()).AddDate(0, 0, -off)
		return day(start), "ten tydzień, od " + start.Format("02.01")
	case "q":
		qm := time.Month((int(m)-1)/3*3 + 1)
		return day(time.Date(y, qm, 1, 0, 0, 0, 0, n.Location())), fmt.Sprintf("%d kwartał %d", (int(m)-1)/3+1, y)
	case "y":
		return fmt.Sprintf("%d-01-01", y), fmt.Sprintf("rok %d", y)
	}
	return day(time.Date(y, m, 1, 0, 0, 0, 0, n.Location())), fmt.Sprintf("%s %d", monthNames[m-1], y)
}

func (b *Bot) statsText(st *core.Instance, from, to, label string) string {
	t := "📈 Statystyki — " + b.groupLabel(st) + " (" + label + ")"
	body, ok := b.periodSummary(st, from, to)
	if !ok {
		return t + "\nBrak wpisów w tym okresie."
	}
	return t + "\n" + body
}

func csvField(s string) string { return `"` + strings.ReplaceAll(s, `"`, `""`) + `"` }

var dayNames = [...]string{"niedziela", "poniedziałek", "wtorek", "środa", "czwartek", "piątek", "sobota"}

// exportRow — jeden wiersz eksportu w postaci czytelnej dla człowieka.
type exportRow struct {
	Date, Day, Time, Kind, Who, For, Site, Crew, Delta, Balance, Note string
}

// exportRows zamienia wpisy od daty cutoff na wiersze. Cofnięte wpisy są pomijane; bilans po wpisie liczony od początku historii.
func (b *Bot) exportRows(st *core.Instance, cutoff string) []exportRow {
	var out []exportRow
	bal := st.InitialBalance
	for i := range st.Entries {
		e := &st.Entries[i]
		if e.Type == core.TypeSettlement {
			bal = 0
		} else {
			bal += e.Delta
		}
		if cutoff != "" && e.Date < cutoff {
			continue
		}
		r := exportRow{Date: e.Date, Time: e.Time, Balance: fmt.Sprint(bal), Delta: plusMinus(e.Delta)}
		if t, err := time.Parse("2006-01-02", e.Date); err == nil {
			r.Day = dayNames[t.Weekday()]
		}
		if e.Type == core.TypeSettlement {
			r.Delta = "0"
		}
		special := e.Type == core.TypeSettlement || e.Type == core.TypePartial
		var crew []string
		switch e.Type {
		case core.TypeTogether:
			r.Kind = "Razem"
			r.Who = b.name(e.TargetID) + " i " + b.name(st.GuestOf(e))
			r.For = b.name(e.TargetID)
			if e.CrewHost > 0 {
				crew = append(crew, b.name(e.TargetID)+": +"+fmt.Sprint(e.CrewHost))
			}
			if e.Crew > 0 {
				crew = append(crew, b.name(st.GuestOf(e))+": +"+fmt.Sprint(e.Crew))
			}
		case core.TypeJoint:
			r.Kind = "Wspólna budowa"
			other := st.OtherUser(e.ActorID)
			r.Who = b.name(e.ActorID) + " i " + b.name(other)
			if e.Crew > 0 {
				crew = append(crew, b.name(e.ActorID)+": +"+fmt.Sprint(e.Crew))
			}
			if e.CrewHost > 0 {
				crew = append(crew, b.name(other)+": +"+fmt.Sprint(e.CrewHost))
			}
		case core.TypeAlone:
			r.Kind = "Sam, dla drugiego"
			r.Who, r.For = b.name(e.ActorID), b.name(e.TargetID)
			if e.Crew > 0 {
				crew = append(crew, b.name(e.ActorID)+": +"+fmt.Sprint(e.Crew))
			}
		case core.TypeSolo:
			r.Kind = "Solo"
			r.Who = b.name(e.ActorID)
			if e.Crew > 0 {
				crew = append(crew, b.name(e.ActorID)+": +"+fmt.Sprint(e.Crew))
			}
		case core.TypeOff:
			r.Kind = "Dzień wolny"
			r.Who = b.name(e.ActorID)
		case core.TypeSettlement:
			r.Kind = "Rozliczenie (bilans wyzerowany)"
		case core.TypePartial:
			r.Kind = "Rozliczenie częściowe (" + core.PlDays(e.Days) + ")"
			r.Who, r.For = b.name(e.ActorID), b.name(e.TargetID)
		default:
			r.Kind = e.Type
		}
		r.Crew = strings.Join(crew, "; ")
		if !special {
			r.Site = e.Note
			if s := st.FindSite(e.SiteID); s != nil {
				r.Site = s.Name
			}
		}
		if special {
			r.Note = e.Note
		}
		if e.Status == core.StatusAuto {
			r.Note = "wpis automatyczny" + noBalanceNote(st)
			r.Site = ""
		}
		out = append(out, r)
	}
	return out
}

func (b *Bot) exportHeader(st *core.Instance, label string) []string {
	h := []string{
		"Brygadzista — zestawienie dni roboczych",
		"Grupa: " + b.groupLabel(st),
		"Okres: " + label + " (wygenerowano " + b.Now().Format("2006-01-02 15:04") + ")",
	}
	if st.Settling() {
		h = append(h, "Bilans: "+b.balanceText(st)+" (liczony od "+st.CycleStartDate+")")
	}
	return h
}

// csvReport — zestawienie do Excela (separator „;”, BOM, polskie nagłówki).
func (b *Bot) csvReport(st *core.Instance, cutoff, label string) string {
	var sb strings.Builder
	sb.WriteString("\ufeff")
	for _, l := range b.exportHeader(st, label) {
		sb.WriteString(csvField(l) + "\r\n")
	}
	sb.WriteString("\r\n")
	cols := []string{"Data", "Dzień tygodnia", "Godzina zapisu", "Rodzaj", "Kto pracował", "Dla kogo", "Budowa", "Dodatkowi pracownicy", "Zmiana bilansu", "Bilans po wpisie", "Uwagi"}
	if !st.Settling() { // jedna osoba: bez kolumn bilansu i „Dla kogo”
		cols = []string{"Data", "Dzień tygodnia", "Godzina zapisu", "Rodzaj", "Kto pracował", "Budowa", "Dodatkowi pracownicy", "Uwagi"}
	}
	for i, c := range cols {
		if i > 0 {
			sb.WriteString(";")
		}
		sb.WriteString(csvField(c))
	}
	sb.WriteString("\r\n")
	for _, r := range b.exportRows(st, cutoff) {
		f := []string{r.Date, r.Day, r.Time, r.Kind, r.Who, r.For, r.Site, r.Crew, r.Delta, r.Balance, r.Note}
		if !st.Settling() {
			f = []string{r.Date, r.Day, r.Time, r.Kind, r.Who, r.Site, r.Crew, r.Note}
		}
		for i, v := range f {
			if i > 0 {
				sb.WriteString(";")
			}
			sb.WriteString(csvField(v))
		}
		sb.WriteString("\r\n")
	}
	return sb.String()
}

// txtReport — to samo jako zwykły tekst do czytania (jeden wpis = kilka linii).
func (b *Bot) txtReport(st *core.Instance, cutoff, label string) string {
	var sb strings.Builder
	for _, l := range b.exportHeader(st, label) {
		sb.WriteString(l + "\r\n")
	}
	rows := b.exportRows(st, cutoff)
	if len(rows) == 0 {
		sb.WriteString("\r\nBrak wpisów w tym okresie.\r\n")
	}
	for _, r := range rows {
		fmt.Fprintf(&sb, "\r\n%s (%s) %s\r\n  %s", r.Date, r.Day, r.Time, r.Kind)
		if r.Who != "" {
			sb.WriteString(": " + r.Who)
		}
		if r.For != "" && r.For != r.Who {
			sb.WriteString(" — dla " + r.For)
		}
		sb.WriteString("\r\n")
		if r.Site != "" {
			sb.WriteString("  Budowa: " + r.Site + "\r\n")
		}
		if r.Crew != "" {
			sb.WriteString("  Dodatkowi pracownicy: " + r.Crew + "\r\n")
		}
		if r.Note != "" {
			sb.WriteString("  Uwagi: " + r.Note + "\r\n")
		}
		if st.Settling() {
			fmt.Fprintf(&sb, "  Zmiana bilansu: %s, bilans po wpisie: %s\r\n", r.Delta, r.Balance)
		}
	}
	return sb.String()
}

func parseHM(s string) int {
	var h, m int
	if _, err := fmt.Sscanf(s, "%d:%d", &h, &m); err != nil || h < 0 || h > 23 || m < 0 || m > 59 {
		return 20 * 60
	}
	return h*60 + m
}

func minToHHMM(m int) string { return fmt.Sprintf("%02d:%02d", m/60, m%60) }

func nowMinutes(t time.Time) int { return t.Hour()*60 + t.Minute() }

// dowMon1 — dzień tygodnia 1=pn … 7=nd.
func dowMon1(t time.Time) int {
	d := int(t.Weekday())
	if d == 0 {
		return 7
	}
	return d
}
