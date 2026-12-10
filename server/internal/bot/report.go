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
	return tg.Inline{first, {{Text: "Ten miesiąc", Data: prefix + "m"}, {Text: "Cały okres", Data: prefix + "a"}}}
}

func (b *Bot) statsText(st *core.Instance, cutoff, label string) string {
	rows := core.Stats(st, cutoff)
	t := "📈 Statystyki — " + b.groupLabel(st) + " (" + label + ")"
	if len(rows) == 0 {
		return t + "\nBrak wpisów w tym okresie."
	}
	all := 0
	for _, r := range rows {
		all += r.Total
		name := "(usunięta budowa)"
		owner := ""
		if s := st.FindSite(r.SiteID); s != nil {
			name = s.Name
			owner = "\nWłaściciel: " + b.name(s.OwnerID)
		}
		t += fmt.Sprintf("\n\n🏗 %s%s\nRoboczodni: %d (%s: %d, %s: %d)", name, owner, r.Total, b.name(st.U1ID), r.P1, b.name(st.U2ID), r.P2)
	}
	return t + fmt.Sprintf("\n\nRazem: %d roboczodni.", all)
}

func csvField(s string) string { return `"` + strings.ReplaceAll(s, `"`, `""`) + `"` }

// csvReport buduje CSV (z BOM) z wpisami od daty cutoff.
func (b *Bot) csvReport(st *core.Instance, cutoff string) string {
	var sb strings.Builder
	sb.WriteString("\ufeff")
	fmt.Fprintf(&sb, "# Brygadzista;group_id=%d;balance=%d;cycle_start_date=%s\r\n", st.GroupID, st.Balance, st.CycleStartDate)
	sb.WriteString("group_id;date;time;type;status;auto_pending;delta;actor_id;actor_name;target_id;target_name;note;crew;crew_host\r\n")
	for i := range st.Entries {
		e := &st.Entries[i]
		if cutoff != "" && e.Date < cutoff {
			continue
		}
		ap := 0
		if e.AutoPending {
			ap = 1
		}
		fmt.Fprintf(&sb, "%d;%s;%s;%s;%s;%d;%d;%d;%s;%d;%s;%s;%d;%d\r\n", st.GroupID, csvField(e.Date), csvField(e.Time), csvField(e.Type),
			csvField(e.Status), ap, e.Delta, e.ActorID, csvField(b.name(e.ActorID)), e.TargetID, csvField(b.name(e.TargetID)), csvField(e.Note), e.Crew, e.CrewHost)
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
