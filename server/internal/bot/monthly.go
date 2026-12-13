package bot

import (
	"fmt"
	"time"

	"brygadzista/internal/core"
)

var monthNames = [...]string{"styczeń", "luty", "marzec", "kwiecień", "maj", "czerwiec", "lipiec", "sierpień", "wrzesień", "październik", "listopad", "grudzień"}

func plusMinus(n int) string {
	if n > 0 {
		return fmt.Sprintf("+%d", n)
	}
	return fmt.Sprint(n)
}

// periodSummary opisuje wpisy z okresu [from, to] (daty RRRR-MM-DD): podział wpisów, zmianę bilansu i dni robocze na budowach.
// ok=false, gdy w okresie nie było wpisów.
func (b *Bot) periodSummary(st *core.Instance, from, to string) (text string, ok bool) {
	var total, together, joint, alone, solo, delta int
	for i := range st.Entries {
		e := &st.Entries[i]
		if e.Date < from || e.Date > to || e.Status == core.StatusCancelled {
			continue
		}
		delta += e.Delta
		if e.Status == core.StatusAuto || e.Type == core.TypeSettlement || e.Type == core.TypePartial {
			continue
		}
		total++
		switch e.Type {
		case core.TypeTogether:
			together++
		case core.TypeJoint:
			joint++
		case core.TypeAlone:
			alone++
		default:
			solo++
		}
	}
	if total == 0 {
		return "", false
	}
	var txt string
	if st.Settling() {
		txt = fmt.Sprintf("Wpisów: %d (razem: %d, wspólna budowa: %d, sam dla drugiego: %d, solo: %d)\nZmiana bilansu w okresie: %s\nBilans teraz: %s",
			total, together, joint, alone, solo, plusMinus(delta), b.balanceText(st))
	} else {
		txt = fmt.Sprintf("Wpisów: %d", total)
	}
	if rows := core.StatsRange(st, from, to); len(rows) > 0 {
		txt += "\n\n🏗 Dni robocze na budowach:"
		all := 0
		for _, r := range rows {
			all += r.Total
			name := "(usunięta budowa)"
			if s := st.FindSite(r.SiteID); s != nil {
				name = s.Name
			}
			if st.Settling() {
				txt += fmt.Sprintf("\n• %s — %d (%s: %d, %s: %d)", name, r.Total, b.name(st.U1ID), r.P1, b.name(st.U2ID), r.P2)
			} else {
				txt += fmt.Sprintf("\n• %s — %d", name, r.Total)
			}
		}
		txt += fmt.Sprintf("\nRazem: %d", all)
	}
	return txt, true
}

// monthlyText buduje podsumowanie miesiąca ym ("RRRR-MM"); ok=false, gdy w miesiącu nie było wpisów.
func (b *Bot) monthlyText(st *core.Instance, ym string) (text string, ok bool) {
	t, err := time.Parse("2006-01", ym)
	if err != nil {
		return "", false
	}
	body, ok := b.periodSummary(st, ym+"-01", ym+"-31")
	if !ok {
		return "", false
	}
	return fmt.Sprintf("📅 Podsumowanie: %s %d — %s\n", monthNames[t.Month()-1], t.Year(), b.groupLabel(st)) + body, true
}

// checkMonthly — 1. dnia miesiąca od 9:00 wysyła podsumowanie poprzedniego miesiąca (raz). Wołać z zablokowanym b.mu.
func (b *Bot) checkMonthly(st *core.Instance, now time.Time, nowMin int) {
	if st.MonthlyOff || now.Day() != 1 || nowMin < 9*60 {
		return
	}
	cur := now.Format("2006-01")
	if st.LastMonthly == cur {
		return
	}
	st.LastMonthly = cur
	if txt, ok := b.monthlyText(st, now.AddDate(0, -1, 0).Format("2006-01")); ok {
		b.send(st.GroupID, txt, nil)
	}
	b.save(st)
}
