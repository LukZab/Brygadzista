package bot

import "brygadzista/internal/core"

// pickYou wybiera formę mnogą (zwrot do dwóch osób) albo pojedynczą.
func pickYou(plural bool, many, one string) string {
	if plural {
		return many
	}
	return one
}

func (b *Bot) missingNames(st *core.Instance, m1, m2 bool) string {
	if m1 && m2 {
		return b.name(st.U1ID) + " i " + b.name(st.U2ID)
	}
	if m1 {
		return b.name(st.U1ID)
	}
	return b.name(st.U2ID)
}

// missingToday zwraca imiona oznaczonych osób bez wpisu (także „dzień wolny”) z danego dnia; pusty = wszystkie zgłosiły.
func (b *Bot) missingToday(st *core.Instance, date string) string {
	m1 := st.U1ID != 0 && !core.UserCovered(st, date, st.U1ID)
	m2 := st.U2ID != 0 && !core.UserCovered(st, date, st.U2ID)
	if !m1 && !m2 {
		return ""
	}
	return b.missingNames(st, m1, m2)
}

func (b *Bot) addAutoSolo(st *core.Instance, date string, uid int64) {
	if uid == 0 || core.UserCovered(st, date, uid) {
		return
	}
	st.Entries = append(st.Entries, core.Entry{
		ID: core.AutoEntryID(date, uid), Date: date, Time: b.Now().Format("15:04"), Type: core.TypeSolo, ActorID: uid,
		Note: "Wpis automatyczny (brak zgłoszenia)", Status: core.StatusAuto, AutoPending: true,
	})
}

// CheckSchedule realizuje harmonogram: T (pytanie), T+1h (przypomnienie), T+2h (wpis automatyczny) oraz poranne pytanie o wczorajszy automat.
// Wywoływać z zablokowanym b.mu.
func (b *Bot) CheckSchedule() {
	now := b.Now()
	today := b.today()
	nowMin := nowMinutes(now)

	b.sweepAllTemp()
	for _, st := range b.inst {
		// Wydarzenia z planu dni nie zależą od wybranej pary: przypomnienia idą o godzinie pytania wieczornego
		// do każdej znanej grupy, także w dzień wolny (1 dzień kalendarzowy przed).
		if st.PruneEvents(today) {
			b.save(st)
		}
		if nowMin >= parseHM(st.EventHM()) {
			b.sendEventReminders(st, today)
		}
		if !st.HasPeople() { // wystarczy jedna oznaczona osoba; rozliczanie nie jest potrzebne do pytania o dzień
			continue
		}
		if st.LastSchedDate != today {
			st.LastSchedDate = today
			st.RemindedT, st.RemindedT1, st.AutoT2Done, st.YesterdayPrompted = false, false, false, false
			b.save(st)
		}

		if !st.YesterdayPrompted && nowMin >= 8*60 {
			a1, a2 := false, false
			for i := range st.Entries {
				e := &st.Entries[i]
				if e.AutoPending && e.Status == core.StatusAuto && e.Date != today {
					if e.ActorID == st.U1ID {
						a1 = true
					}
					if e.ActorID == st.U2ID {
						a2 = true
					}
				}
			}
			st.YesterdayPrompted = true
			if a1 || a2 {
				b.send(st.GroupID, "Wczoraj brakowało wpisu: "+b.missingNames(st, a1, a2)+" — dopisałem wpis automatyczny"+noBalanceNote(st)+".\n"+
					pickYou(a1 && a2, "Chcecie go poprawić? Jeśli zaczniecie nowy wpis, wczorajszy automat zostanie zatwierdzony bez zmian.",
						"Chcesz go poprawić? Jeśli zaczniesz nowy wpis, wczorajszy automat zostanie zatwierdzony bez zmian."),
					inlineOf([][2]string{{"✏️ Popraw wczorajszy wpis", "f:y"}, {"➕ Nowy wpis na dziś", "f:n"}}))
			}
			b.save(st)
		}

		b.checkMonthly(st, now, nowMin)

		if !core.IsWorkday(st, today) {
			continue
		}
		tMin := parseHM(st.PromptTime)
		t1 := min(tMin+60, 1437)
		tAuto := min(tMin+120, 1439)
		m1 := !core.UserCovered(st, today, st.U1ID)
		m2 := st.U2ID != 0 && !core.UserCovered(st, today, st.U2ID)

		switch {
		case !st.AutoT2Done && nowMin >= tAuto:
			st.AutoT2Done, st.RemindedT1, st.RemindedT = true, true, true
			if m1 || m2 {
				if m1 {
					b.addAutoSolo(st, today, st.U1ID)
				}
				if m2 {
					b.addAutoSolo(st, today, st.U2ID)
				}
				b.dropReminder(st.GroupID)
				b.send(st.GroupID, "Minęły dwie godziny bez wpisu, więc dopisałem wpis automatyczny: "+b.missingNames(st, m1, m2)+noBalanceNote(st)+". "+
					pickYou(m1 && m2, "Jutro zapytam, czy chcecie go poprawić.", "Jutro zapytam, czy chcesz go poprawić."), nil)
			}
			b.save(st)
		case !st.RemindedT1 && nowMin >= t1:
			st.RemindedT1, st.RemindedT = true, true
			if m1 || m2 {
				b.sendReminder(st, "Przypominam jeszcze raz — brak wpisu za dziś: "+b.missingNames(st, m1, m2)+".\n"+
					pickYou(m1 && m2, "Jeśli do "+minToHHMM(tAuto)+" nic nie zgłosicie, dopiszę wpis automatyczny.", "Jeśli do "+minToHHMM(tAuto)+" nic nie zgłosisz, dopiszę wpis automatyczny."))
			}
			b.save(st)
		case !st.RemindedT && nowMin >= tMin:
			st.RemindedT = true
			if m1 && m2 {
				b.sendReminder(st, "Cześć "+b.name(st.U1ID)+" i "+b.name(st.U2ID)+"! 👷 Jak minął dzisiejszy dzień? Zgłoście wpis poniżej."+b.eventsDayNote(st, today))
			} else if m1 || m2 {
				b.sendReminder(st, b.missingNames(st, m1, m2)+", jak minął Twój dzień? Brakuje dzisiejszego wpisu."+b.eventsDayNote(st, today))
			}
			b.save(st)
		}
	}
}
