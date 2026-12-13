package bot

// Zapis konfiguracji z panelu.

import (
	"fmt"
	"net/http"
	"strings"

	"brygadzista/internal/core"
)

type instCfg struct {
	GroupID        int64     `json:"group_id"`
	U1ID           int64     `json:"u1_id"`
	U2ID           int64     `json:"u2_id"`
	PromptTime     string    `json:"prompt_time"`
	ActiveDays     []int     `json:"active_days"`
	ActiveDaysMask *int      `json:"active_days_mask"`
	InitialBalance *int      `json:"initial_balance"`
	CrewOn         *bool     `json:"crew_on"`
	CrewOnU1       *bool     `json:"crew_on_u1"`
	CrewOnU2       *bool     `json:"crew_on_u2"`
	CrewDefU1      *int      `json:"crew_def_u1"`
	CrewDefU2      *int      `json:"crew_def_u2"`
	AskOnHolidays  *bool     `json:"ask_on_holidays"`
	DaysOff        *[]string `json:"days_off"`
	BalanceAlert   *int      `json:"balance_alert"`
	MonthlyOn      *bool     `json:"monthly_on"`
}

func (b *Bot) apiPostConfig(w http.ResponseWriter, r *http.Request) {
	var body struct {
		TgToken   string     `json:"tg_token"`
		Instances *[]instCfg `json:"instances"`
	}
	if !readBody(w, r, &body) {
		return
	}
	b.mu.Lock()
	restart := false
	if t := strings.TrimSpace(body.TgToken); t != "" && t != b.cfg.TgToken {
		b.cfg.TgToken = t
		b.saveCfg()
		restart = true
	}
	if body.Instances != nil {
		keep := map[int64]bool{}
		for _, ic := range *body.Instances {
			if ic.GroupID == 0 {
				continue
			}
			keep[ic.GroupID] = true
			st := b.inst[ic.GroupID]
			if st == nil {
				title, known := b.cfg.Groups[ic.GroupID]
				if !known || len(b.inst) >= MaxInstances {
					continue
				}
				st = b.adoptGroup(ic.GroupID, title)
			}
			prevInitial := st.InitialBalance
			prevSnap := b.cfgFields(st)
			st.U1ID, st.U2ID = ic.U1ID, ic.U2ID
			if st.U2ID == st.U1ID {
				st.U2ID = 0
			}
			if ic.PromptTime != "" {
				st.PromptTime = ic.PromptTime
			}
			if ic.ActiveDays != nil {
				var mask uint8
				for _, d := range ic.ActiveDays {
					if d >= 1 && d <= 7 {
						mask |= 1 << uint(d)
					}
				}
				st.ActiveDaysMask = mask
			} else if ic.ActiveDaysMask != nil {
				st.ActiveDaysMask = uint8(*ic.ActiveDaysMask)
			}
			if ic.InitialBalance != nil {
				st.InitialBalance = max(-999, min(999, *ic.InitialBalance))
			}
			if ic.CrewOn != nil {
				st.CrewOn = *ic.CrewOn
				st.CrewSkipU1, st.CrewSkipU2 = false, false
			}
			if ic.CrewOnU1 != nil || ic.CrewOnU2 != nil {
				on1, on2 := st.CrewAsks(st.U1ID), st.CrewAsks(st.U2ID)
				if ic.CrewOnU1 != nil {
					on1 = *ic.CrewOnU1
				}
				if ic.CrewOnU2 != nil {
					on2 = *ic.CrewOnU2
				}
				st.CrewOn, st.CrewSkipU1, st.CrewSkipU2 = on1 || on2, !on1, !on2
			}
			if ic.CrewDefU1 != nil {
				st.CrewDefU1 = uint8(max(0, min(core.MaxCrew, *ic.CrewDefU1)))
			}
			if ic.CrewDefU2 != nil {
				st.CrewDefU2 = uint8(max(0, min(core.MaxCrew, *ic.CrewDefU2)))
			}
			if ic.AskOnHolidays != nil {
				st.AskOnHolidays = *ic.AskOnHolidays
			}
			if ic.DaysOff != nil {
				st.DaysOff = core.NormalizeDaysOff(*ic.DaysOff)
				if len(st.DaysOff) > 400 {
					st.DaysOff = st.DaysOff[len(st.DaysOff)-400:]
				}
			}
			if ic.MonthlyOn != nil {
				st.MonthlyOff = !*ic.MonthlyOn
			}
			if ic.BalanceAlert != nil {
				st.BalanceAlert = max(0, min(999, *ic.BalanceAlert))
				st.AlertSent = false
			}
			b.recalc(st)
			b.save(st)
			if diff := core.DiffFields(prevSnap, b.cfgFields(st)); diff != "" {
				b.audit("panel", 0, st.GroupID, "ustawienia", diff)
			}
			if st.InitialBalance != prevInitial {
				b.send(st.GroupID, fmt.Sprintf("🖥 Panel WWW — ustawiono bilans początkowy: %d.\nBilans: %s", st.InitialBalance, b.balanceText(st)), nil)
			}
		}
		for g := range b.inst {
			if !keep[g] {
				b.audit("panel", 0, g, "usunięcie instancji", b.inst[g].Name)
				delete(b.inst, g)
				_ = b.store.DeleteInstance(g)
			}
		}
	}
	cb := b.OnTokenChange
	b.mu.Unlock()
	if restart && cb != nil {
		cb(body.TgToken)
	}
	writeJSON(w, 200, map[string]any{"ok": true, "restarting": restart && cb != nil})
}

// cfgFields — ustawienia instancji w czytelnej postaci (do dziennika zmian).
func (b *Bot) cfgFields(st *core.Instance) []core.Field {
	nm := func(id int64) string {
		if id == 0 {
			return ""
		}
		return b.name(id)
	}
	return core.SettingsFields(nm(st.U1ID), nm(st.U2ID), st.PromptTime, st.ActiveDaysMask, st.InitialBalance,
		st.CrewAsks(st.U1ID), st.CrewAsks(st.U2ID), st.CrewDefU1, st.CrewDefU2, st.AskOnHolidays, st.DaysOff, st.BalanceAlert, !st.MonthlyOff)
}
