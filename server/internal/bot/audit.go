package bot

import (
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"brygadzista/internal/core"
)

// auditAll — tyle wierszy czytamy przy filtrowaniu i eksporcie (nie mniej niż przechowuje baza).
const auditAll = 5000

// audit dopisuje zmianę do dziennika. Wolno wołać z zablokowanym b.mu; błędy zapisu są pomijane.
func (b *Bot) audit(source string, actor int64, gid int64, action, detail string) {
	name := ""
	if actor != 0 {
		name = b.name(actor)
	}
	_ = b.store.AddAudit(core.AuditRow{TS: b.Now().Format("2006-01-02 15:04:05"), Source: source, Actor: name, GroupID: gid, Action: action, Detail: detail})
}

// ---- zmiany ustawień instancji ----

// cfgValues — ustawienia instancji w postaci do porównania „przed i po”. Puste U1/U2 = nie wybrano.
type cfgValues struct {
	U1, U2       string
	Time         string
	Days         uint8
	Initial      int
	Crew1, Crew2 bool
	Def1, Def2   int
	Holidays     bool
	DaysOff      string
	Alert        int
	Monthly      bool
}

func (b *Bot) cfgValuesOf(st *core.Instance) cfgValues {
	person := func(id int64) string {
		if id == 0 {
			return ""
		}
		return b.name(id)
	}
	return cfgValues{
		U1: person(st.U1ID), U2: person(st.U2ID), Time: st.PromptTime, Days: st.ActiveDaysMask, Initial: st.InitialBalance,
		Crew1: st.CrewAsks(st.U1ID), Crew2: st.CrewAsks(st.U2ID), Def1: int(st.CrewDefU1), Def2: int(st.CrewDefU2),
		Holidays: st.AskOnHolidays, DaysOff: strings.Join(st.DaysOff, ", "), Alert: st.BalanceAlert, Monthly: !st.MonthlyOff,
	}
}

var shortDays = [...]string{"", "pn", "wt", "śr", "cz", "pt", "so", "nd"}

// daysText opisuje maskę dni (bit 1 = poniedziałek … bit 7 = niedziela), np. „pn–pt, nd”.
func daysText(mask uint8) string {
	var parts []string
	for d := 1; d <= 7; d++ {
		if mask&(1<<uint(d)) == 0 {
			continue
		}
		end := d
		for end < 7 && mask&(1<<uint(end+1)) != 0 {
			end++
		}
		switch {
		case end == d:
			parts = append(parts, shortDays[d])
		case end == d+1:
			parts = append(parts, shortDays[d], shortDays[end])
		default:
			parts = append(parts, shortDays[d]+"–"+shortDays[end])
		}
		d = end
	}
	if len(parts) == 0 {
		return "żaden"
	}
	return strings.Join(parts, ", ")
}

// cfgDiff wymienia po polsku tylko to, co się zmieniło ("" = nic).
func cfgDiff(a, c cfgValues) string {
	var out []string
	add := func(label, from, to string) {
		if from != to {
			out = append(out, label+": "+from+" → "+to)
		}
	}
	or := func(s, empty string) string {
		if s == "" {
			return empty
		}
		return s
	}
	onOff := func(v bool) string {
		if v {
			return "tak"
		}
		return "nie"
	}
	num := strconv.Itoa
	alert := func(n int) string {
		if n == 0 {
			return "wyłączone"
		}
		return num(n)
	}
	add("Osoba rozliczana nr 1", or(a.U1, "nie wybrano"), or(c.U1, "nie wybrano"))
	add("Osoba rozliczana nr 2", or(a.U2, "nie wybrano"), or(c.U2, "nie wybrano"))
	add("Godzina pytania", a.Time, c.Time)
	add("Dni pytania", daysText(a.Days), daysText(c.Days))
	add("Bilans początkowy", num(a.Initial), num(c.Initial))
	// pracownicy należą do osoby: bez wybranej osoby nie ma czego pokazywać
	if c.U1 != "" {
		add("Pytanie o pracowników ("+c.U1+")", onOff(a.Crew1), onOff(c.Crew1))
		add("Domyślnie pracowników ("+c.U1+")", num(a.Def1), num(c.Def1))
	}
	if c.U2 != "" {
		add("Pytanie o pracowników ("+c.U2+")", onOff(a.Crew2), onOff(c.Crew2))
		add("Domyślnie pracowników ("+c.U2+")", num(a.Def2), num(c.Def2))
	}
	add("Pytanie w święta", onOff(a.Holidays), onOff(c.Holidays))
	add("Dodatkowe dni wolne", or(a.DaysOff, "brak"), or(c.DaysOff, "brak"))
	add("Powiadomienie przy bilansie", alert(a.Alert), alert(c.Alert))
	add("Podsumowanie miesięczne", onOff(a.Monthly), onOff(c.Monthly))
	return strings.Join(out, "; ")
}

// Format wpisów „ustawienia” sprzed 2.5.0: „było: <zdjęcie> → jest: <zdjęcie>”.
var oldSnapRe = regexp.MustCompile(`^osoby (.*)/(.*), godz\. (\S*), dni (\d+), bilans pocz\. (-?\d+), pracownicy (true|false)/(true|false) \(dom\. (\d+)/(\d+)\), święta (true|false), wolne \[([^\]]*)\], próg (\d+), miesięczne (true|false)$`)

func parseOldSnap(s string) (cfgValues, bool) {
	m := oldSnapRe.FindStringSubmatch(s)
	if m == nil {
		return cfgValues{}, false
	}
	num := func(s string) int { n, _ := strconv.Atoi(s); return n }
	person := func(s string) string {
		if s == "ID 0" {
			return ""
		}
		return s
	}
	return cfgValues{
		U1: person(m[1]), U2: person(m[2]), Time: m[3], Days: uint8(num(m[4])), Initial: num(m[5]),
		Crew1: m[6] == "true", Crew2: m[7] == "true", Def1: num(m[8]), Def2: num(m[9]), Holidays: m[10] == "true",
		DaysOff: strings.Join(strings.Fields(m[11]), ", "), Alert: num(m[12]), Monthly: m[13] == "true",
	}, true
}

// readableDetail przerabia stary wpis o ustawieniach na listę zmian; inne treści zostawia bez zmian.
// Dane w bazie nie są nadpisywane.
func readableDetail(action, detail string) string {
	if action != "ustawienia" {
		return detail
	}
	rest, ok := strings.CutPrefix(detail, "było: ")
	if !ok {
		return detail
	}
	before, after, ok := strings.Cut(rest, " → jest: ")
	if !ok {
		return detail
	}
	a, ok1 := parseOldSnap(before)
	c, ok2 := parseOldSnap(after)
	if !ok1 || !ok2 {
		return detail
	}
	if d := cfgDiff(a, c); d != "" {
		return d
	}
	return "bez widocznych zmian"
}

// ---- odczyt i eksport ----

type auditFilter struct {
	group  int64
	source string // "" | panel | telegram
	query  string
}

func auditFilterOf(r *http.Request) auditFilter {
	q := r.URL.Query()
	gid, _ := strconv.ParseInt(q.Get("group_id"), 10, 64)
	return auditFilter{group: gid, source: q.Get("source"), query: strings.ToLower(strings.TrimSpace(q.Get("q")))}
}

// auditRows zwraca pasujące wiersze (od najnowszego) z treścią w czytelnej postaci.
func (b *Bot) auditRows(f auditFilter) ([]core.AuditRow, error) {
	rows, err := b.store.ListAudit(f.group, auditAll)
	if err != nil {
		return nil, err
	}
	for i := range rows {
		rows[i].Detail = readableDetail(rows[i].Action, rows[i].Detail)
	}
	return slices.DeleteFunc(rows, func(r core.AuditRow) bool {
		if f.source != "" && r.Source != f.source {
			return true
		}
		return f.query != "" && !strings.Contains(strings.ToLower(r.TS+" "+r.Actor+" "+r.Action+" "+r.Detail), f.query)
	}), nil
}

// GET /api/audit?group_id=&source=&q=&limit=&before= — najnowsze zmiany (domyślnie 200, max 1000);
// before = id najstarszego już pokazanego wiersza, more = są jeszcze starsze.
func (b *Bot) apiAudit(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 {
		limit = 200
	}
	limit = min(limit, 1000)
	before, _ := strconv.ParseInt(r.URL.Query().Get("before"), 10, 64)
	rows, err := b.auditRows(auditFilterOf(r))
	if err != nil {
		fail(w, 500, "nie można odczytać dziennika")
		return
	}
	if before > 0 {
		rows = slices.DeleteFunc(rows, func(x core.AuditRow) bool { return x.ID >= before })
	}
	more := len(rows) > limit
	if more {
		rows = rows[:limit]
	}
	if rows == nil {
		rows = []core.AuditRow{}
	}
	writeJSON(w, 200, map[string]any{"rows": rows, "more": more})
}

func sourceText(s string) string {
	if s == "panel" {
		return "panel"
	}
	return "Telegram"
}

// auditCell chroni przed potraktowaniem treści przez arkusz jako formuły.
func auditCell(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		s = "'" + s
	}
	return csvField(s)
}

// auditExport buduje plik z dziennikiem; format: "csv" (UTF-8 z BOM, średniki) albo "txt".
func (b *Bot) auditExport(rows []core.AuditRow, format string) string {
	b.mu.Lock()
	names := map[int64]string{}
	for g, title := range b.cfg.Groups {
		names[g] = title
	}
	for g, st := range b.inst {
		names[g] = b.groupLabel(st)
	}
	b.mu.Unlock()
	group := func(g int64) string {
		if g == 0 {
			return ""
		}
		if n := names[g]; n != "" {
			return n
		}
		return "grupa " + strconv.FormatInt(g, 10)
	}
	var sb strings.Builder
	if format == "csv" {
		sb.WriteString("\ufeff")
		sb.WriteString(`"Czas";"Źródło";"Kto";"Grupa";"Czynność";"Szczegóły"` + "\r\n")
	}
	for _, r := range rows {
		if format == "csv" {
			cells := []string{r.TS, sourceText(r.Source), r.Actor, group(r.GroupID), r.Action, r.Detail}
			for i := range cells {
				cells[i] = auditCell(cells[i])
			}
			sb.WriteString(strings.Join(cells, ";") + "\r\n")
			continue
		}
		head := r.TS + " · " + sourceText(r.Source)
		for _, p := range []string{r.Actor, group(r.GroupID), r.Action} {
			if p != "" {
				head += " · " + p
			}
		}
		sb.WriteString(head + "\r\n  " + r.Detail + "\r\n\r\n")
	}
	return sb.String()
}

// GET /api/audit.csv i /api/audit.txt — cały dziennik z tymi samymi filtrami co /api/audit.
func (b *Bot) apiAuditExport(format string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		rows, err := b.auditRows(auditFilterOf(r))
		if err != nil {
			fail(w, 500, "nie można odczytać dziennika")
			return
		}
		ct := "text/plain; charset=utf-8"
		if format == "csv" {
			ct = "text/csv; charset=utf-8"
		}
		w.Header().Set("Content-Type", ct)
		w.Header().Set("Content-Disposition", `attachment; filename="brygadzista_dziennik_`+b.Now().Format("2006-01-02")+"."+format+`"`)
		_, _ = w.Write([]byte(b.auditExport(rows, format)))
	}
}
