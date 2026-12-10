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

// monthlyText buduje podsumowanie miesiąca ym ("RRRR-MM"); ok=false, gdy w miesiącu nie było wpisów.
func (b *Bot) monthlyText(st *core.Instance, ym string) (text string, ok bool) {
	t, err := time.Parse("2006-01", ym)
	if err != nil {
		return "", false
	}
	from, to := ym+"-01", ym+"-31"
	var total, together, alone, solo, delta int
	for i := range st.Entries {
		e := &st.Entries[i]
		if e.Date < from || e.Date > to || e.Status == core.StatusCancelled {
			continue
		}
		delta += e.Delta
		if e.Status == core.StatusAuto || e.Type == core.TypeSettlement {
			continue
		}
		total++
		switch e.Type {
		case core.TypeTogether:
			together++
		case core.TypeAlone:
			alone++
		default:
			solo++
		}
	}
	if total == 0 {
		return "", false
	}
	txt := fmt.Sprintf("📅 Podsumowanie: %s %d — %s\nWpisów: %d (razem: %d, sam dla drugiego: %d, solo: %d)\nZmiana bilansu w miesiącu: %s\nBilans teraz: %s",
		monthNames[t.Month()-1], t.Year(), b.groupLabel(st), total, together, alone, solo, plusMinus(delta), b.balanceText(st))
	if rows := core.StatsRange(st, from, to); len(rows) > 0 {
		txt += "\n\n🏗 Roboczodni na budowach:"
		all := 0
		for _, r := range rows {
			all += r.Total
			name := "(usunięta budowa)"
			if s := st.FindSite(r.SiteID); s != nil {
				name = s.Name
			}
			txt += fmt.Sprintf("\n• %s — %d (%s: %d, %s: %d)", name, r.Total, b.name(st.U1ID), r.P1, b.name(st.U2ID), r.P2)
		}
		txt += fmt.Sprintf("\nRazem: %d", all)
	}
	return txt, true
}

// sendMonthly wysyła podsumowanie na żądanie (/podsumowanie).
func (b *Bot) sendMonthly(st *core.Instance, ym string) {
	if txt, ok := b.monthlyText(st, ym); ok {
		b.send(st.GroupID, txt, nil)
		return
	}
	b.send(st.GroupID, "W poprzednim miesiącu nie było wpisów.", nil)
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
