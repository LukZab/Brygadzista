package bot

import (
	"net/http"
	"strconv"

	"brygadzista/internal/core"
)

const pairNeededMsg = "najpierw wybierz dwie osoby rozliczane (przypomnienia wysyła bot tylko dla grup z wybraną parą)"

type eventIn struct {
	GroupID int64  `json:"group_id"`
	ID      uint32 `json:"id"` // 0 = nowe wydarzenie
	Date    string `json:"date"`
	Title   string `json:"title"`
	SiteID  uint16 `json:"site_id"`
	Person  int64  `json:"person_id"` // czyj dzień (0 = cała grupa)
}

// apiPostEvent dodaje albo zmienia wydarzenie z panelu („Zaplanuj dzień”) i ogłasza to w grupie jak w przypadku wpisów.
func (b *Bot) apiPostEvent(w http.ResponseWriter, r *http.Request) {
	var in eventIn
	if !readBody(w, r, &in) {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	st := b.inst[in.GroupID]
	if st == nil {
		fail(w, 404, "nieznana instancja")
		return
	}
	if !dateRe.MatchString(in.Date) {
		fail(w, 400, "niepoprawna data")
		return
	}
	if in.ID == 0 && (st.U1ID == 0 || st.U2ID == 0) {
		fail(w, 409, pairNeededMsg)
		return
	}
	if in.Person != 0 && !st.KnowsPerson(in.Person) {
		fail(w, 400, "nieznana osoba")
		return
	}
	var e *core.Event
	if in.ID == 0 {
		var msg string
		if e, msg = st.AddEvent(in.Date, in.Title, in.SiteID, in.Person, b.Now()); msg != "" {
			fail(w, 400, msg)
			return
		}
		b.send(st.GroupID, "🖥 Panel WWW — zaplanowano: "+b.eventLine(st, e)+"\n"+core.ReminderPlanText(st, e, b.today()), nil)
		b.audit("panel", 0, st.GroupID, "plan dnia", "dodano: "+b.eventLine(st, e))
	} else {
		before := ""
		if old := st.FindEvent(in.ID); old != nil {
			before = b.eventLine(st, old)
		}
		if msg := st.UpdateEvent(in.ID, in.Date, in.Title, in.SiteID, in.Person, b.Now()); msg != "" {
			fail(w, 400, msg)
			return
		}
		e = st.FindEvent(in.ID)
		b.send(st.GroupID, "🖥 Panel WWW — zmieniono wydarzenie: "+b.eventLine(st, e)+"\nByło: "+before+"\n"+core.ReminderPlanText(st, e, b.today()), nil)
		b.audit("panel", 0, st.GroupID, "plan dnia", "zmieniono: "+b.eventLine(st, e)+" (było: "+before+")")
	}
	b.save(st)
	writeJSON(w, 200, map[string]any{"ok": true, "id": e.ID})
}

// apiDeleteEvent usuwa wydarzenie z panelu.
func (b *Bot) apiDeleteEvent(w http.ResponseWriter, r *http.Request) {
	var in struct {
		GroupID int64  `json:"group_id"`
		ID      uint32 `json:"id"`
	}
	if !readBody(w, r, &in) {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	st := b.inst[in.GroupID]
	if st == nil {
		fail(w, 404, "nieznana instancja")
		return
	}
	e := st.FindEvent(in.ID)
	if e == nil {
		fail(w, 404, "nie ma takiego wydarzenia")
		return
	}
	line := b.eventLine(st, e)
	st.DeleteEvent(in.ID)
	b.save(st)
	b.send(st.GroupID, "🖥 Panel WWW — usunięto z planu: "+line, nil)
	b.audit("panel", 0, st.GroupID, "plan dnia", "usunięto: "+line)
	writeJSON(w, 200, map[string]any{"ok": true})
}

// apiEventPreview zwraca daty przypomnień dla podanej daty wydarzenia (liczone na serwerze, tak jak w bocie).
func (b *Bot) apiEventPreview(w http.ResponseWriter, r *http.Request) {
	gid, _ := strconv.ParseInt(r.URL.Query().Get("group_id"), 10, 64)
	date := r.URL.Query().Get("date")
	b.mu.Lock()
	defer b.mu.Unlock()
	st := b.inst[gid]
	if st == nil || !dateRe.MatchString(date) {
		fail(w, 400, "podaj group_id i date")
		return
	}
	if st.U1ID == 0 || st.U2ID == 0 {
		fail(w, 409, pairNeededMsg)
		return
	}
	if msg := core.ValidateEventDate(date, b.today()); msg != "" {
		fail(w, 400, msg)
		return
	}
	d3, d1 := core.ReminderDates(st, date)
	cp := *st // kopia robocza: AddEvent ustala, które przypomnienia jeszcze zdążą wyjść, bez zmiany prawdziwych danych
	cp.Events = nil
	tmp, msg := cp.AddEvent(date, "x", 0, 0, b.Now())
	if tmp == nil {
		fail(w, 400, msg)
		return
	}
	text := core.ReminderPlanText(st, tmp, b.today())
	writeJSON(w, 200, map[string]any{"ok": true, "remind3": d3, "remind1": d1, "text": text})
}
