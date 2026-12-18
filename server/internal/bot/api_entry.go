package bot

import (
	"net/http"
	"strings"

	"brygadzista/internal/core"
)

type entryIn struct {
	ID       string `json:"id"`
	Status   string `json:"-"` // źródło wpisu ustala serwer
	Date     string `json:"date"`
	Type     string `json:"type"`
	ActorID  *int64 `json:"actor_id"`
	TargetID int64  `json:"target_id"`
	Note     string `json:"note"`
	SiteID   uint16 `json:"site_id"`
	NewSite  string `json:"new_site"`
	// NewSiteShared — nowa budowa (new_site) ma być wspólna (wpis jednej osoby na budowie wspólnej).
	NewSiteShared bool `json:"new_site_shared"`
	Crew          int  `json:"crew"`
	CrewHost      int  `json:"crew_host"`
	Days          int  `json:"days"` // tylko dla rozliczenia częściowego (partial)
}

// announcePanelEntry ogłasza w grupie wpis dodany, zmieniony lub cofnięty z panelu i zapisuje to w dzienniku zmian.
func (b *Bot) announcePanelEntry(st *core.Instance, in entryIn, curID string, isNew, wasSettlement bool, beforeDesc, replacedOff string) {
	if in.Type == core.TypeSettlement && !wasSettlement {
		b.send(st.GroupID, "⚖️ W WebUI zapisano rozliczenie bilansu ("+in.Date+").\nBilans: "+b.balanceText(st)+"\nNowy cykl liczymy od "+st.CycleStartDate+".", nil)
		b.audit("panel", 0, st.GroupID, "rozliczenie", in.Date+", bilans po: "+b.balanceText(st))
	} else {
		cur := st.FindEntry(curID)
		var msg string
		switch {
		case isNew:
			msg = "🖥 WebUI: dodano wpis (" + in.Date + "): " + b.entryDesc(cur, st)
		default:
			msg = "🖥 WebUI: zmieniono wpis (" + in.Date + "): " + b.entryDesc(cur, st) + "\nByło: " + beforeDesc
		}
		if replacedOff != "" {
			msg += "\n(zastąpiono dzień wolny: " + replacedOff + ")"
		}
		b.send(st.GroupID, msg+b.balanceLine(st), nil)
		b.audit("panel", 0, st.GroupID, "wpis", strings.TrimPrefix(msg, "🖥 WebUI: ")+b.auditBalance(st))
	}
}

// resolveEntrySite wybiera (albo tworzy) budowę wpisu z panelu i zwraca notatkę (nazwa budowy), id budowy oraz kod i treść błędu.
func (b *Bot) resolveEntrySite(st *core.Instance, in entryIn, actor int64, note string) (string, uint16, int, string) {
	v := core.SiteViewForEntry(in.Type, actor, in.TargetID)
	var site *core.Site
	switch {
	case strings.TrimSpace(in.NewSite) != "" && in.NewSiteShared:
		site = st.GetOrCreateSharedSite(actor, in.NewSite)
	case strings.TrimSpace(in.NewSite) != "":
		site = st.GetOrCreateSiteIn(v, in.NewSite)
	case in.SiteID != 0:
		site = st.FindSite(in.SiteID)
	case note != "":
		site = st.GetOrCreateSiteIn(v, note)
	}
	if in.Type == core.TypeJoint && (site == nil || !site.Shared) {
		return note, 0, 409, "wpis „wspólna budowa” wymaga budowy wspólnej"
	}
	if in.SiteID != 0 && strings.TrimSpace(in.NewSite) == "" {
		if site == nil || !st.InView(v, site) {
			return note, 0, 400, "wybrana budowa nie pasuje do tego wpisu"
		}
	}
	if site == nil {
		return note, 0, 0, ""
	}
	st.TouchSite(site)
	return site.Name, site.ID, 0, ""
}

func (b *Bot) apiPostEntry(w http.ResponseWriter, r *http.Request) {
	var body struct {
		GroupID int64   `json:"group_id"`
		Entry   entryIn `json:"entry"`
	}
	if !readBody(w, r, &body) {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	st := b.inst[body.GroupID]
	if st == nil {
		fail(w, 404, "nieznany group_id")
		return
	}
	in := body.Entry
	if in.Date == "" {
		in.Date = b.today()
	}
	if !dateRe.MatchString(in.Date) {
		fail(w, 400, "niepoprawna data")
		return
	}
	if in.Date > b.today() {
		fail(w, 400, "data wpisu jest z przyszłości — planuj dni przez wydarzenia („Zaplanuj dzień”)")
		return
	}
	if in.Type == "" {
		in.Type = core.TypeSolo
	}
	switch in.Type {
	case core.TypeTogether, core.TypeAlone, core.TypeSolo, core.TypeSettlement, core.TypeOff:
	case core.TypeJoint:
		in.TargetID = 0
	case core.TypePartial: // „Rozlicz X dni” — jak /rozlicz X w bocie
		days, msg := core.CheckPartialDays(st, st.FindEntry(in.ID), in.Days)
		if msg != "" {
			fail(w, 400, msg)
			return
		}
		in.Days = days
	default:
		fail(w, 400, "nieznany typ wpisu")
		return
	}
	if !st.Settling() && in.Type != core.TypeSolo && in.Type != core.TypeOff { // jedna osoba: tylko zwykłe wpisy; edycja starych wpisów pary dozwolona
		if old := st.FindEntry(in.ID); in.ID == "" || old == nil || old.Type != in.Type {
			fail(w, 409, "to działa dopiero, gdy oznaczone są dwie osoby")
			return
		}
	}
	special := in.Type == core.TypeSettlement || in.Type == core.TypePartial || in.Type == core.TypeOff // bez budowy
	// Status to źródło wpisu: nowy z panelu = webui, edycja wpisu automatycznego też daje webui, inny wpis zachowuje swoje źródło.
	in.Status = core.StatusWeb
	if old := st.FindEntry(in.ID); old != nil && old.Status != core.StatusAuto {
		in.Status = old.Status
	}
	actor := st.U1ID
	if in.ActorID != nil {
		actor = *in.ActorID
	}
	if !special || in.Type == core.TypeOff {
		if !st.IsParticipant(actor) {
			fail(w, 400, "autor wpisu musi być jedną z oznaczonych osób")
			return
		}
		switch in.Type {
		case core.TypeTogether:
			if !st.IsParticipant(in.TargetID) {
				fail(w, 400, "gospodarz musi być jedną z oznaczonych osób")
				return
			}
		case core.TypeAlone:
			if in.TargetID != st.OtherUser(actor) || in.TargetID == 0 {
				fail(w, 400, "„sam dla” dotyczy drugiej oznaczonej osoby")
				return
			}
		default:
			in.TargetID = 0
		}
		if c := core.EntryConflict(st, in.Date, in.Type, actor, in.ID, b.fullName); c != "" {
			fail(w, 409, c)
			return
		}
	}
	crew, crewHost := core.NormalizeCrew(in.Type, in.Crew, in.CrewHost)
	if !special {
		if msg := core.CheckBeforeSettlement(st, st.FindEntry(in.ID), in.Date); msg != "" {
			fail(w, 400, msg)
			return
		}
	}
	note := strings.TrimSpace(in.Note)
	var siteID uint16
	if !special {
		var code int
		var msg string
		note, siteID, code, msg = b.resolveEntrySite(st, in, actor, note)
		if msg != "" {
			fail(w, code, msg)
			return
		}
	}

	target := st.FindEntry(in.ID)
	var replacedOff string
	if in.Type != core.TypeOff { // zwykły wpis zastępuje dzień wolny tej osoby (poza edytowanym wpisem)
		keep := ""
		if target != nil {
			keep = target.ID
		}
		var who []int64
		if core.IsJointDay(in.Type) {
			who = []int64{st.U1ID, st.U2ID}
		} else {
			who = []int64{actor}
		}
		replacedOff = b.dropOffExcept(st, in.Date, keep, who...)
		target = st.FindEntry(in.ID)
	}
	isNew := target == nil
	var curID string
	wasSettlement := target != nil && target.Type == core.TypeSettlement
	var beforeDesc string
	if in.Type == core.TypePartial {
		if target != nil && target.Type == core.TypePartial { // strony i opis zostają jak przy utworzeniu
			actor, in.TargetID, note = target.ActorID, target.TargetID, target.Note
		} else { // nowe: odrabia dłużnik na rzecz drugiej osoby (bilans > 0 ⇒ osoba 1 ma do odpracowania)
			actor, in.TargetID = st.U1ID, st.U2ID
			if st.Balance < 0 {
				actor, in.TargetID = st.U2ID, st.U1ID
			}
			if note == "" {
				note = "Rozliczenie częściowe z WebUI"
			}
		}
	}
	days := 0
	if in.Type == core.TypePartial {
		days = in.Days
	}
	if target != nil {
		beforeDesc = b.entryDesc(target, st)
		curID = target.ID
		target.Date, target.Type, target.Status = in.Date, in.Type, in.Status
		target.ActorID, target.TargetID, target.Note, target.SiteID = actor, in.TargetID, note, siteID
		target.Crew, target.CrewHost, target.Days = crew, crewHost, days
		target.AutoPending = false
	} else {
		id := in.ID
		if id == "" {
			id = core.NewEntryID(b.Now(), actor)
		}
		st.Entries = append(st.Entries, core.Entry{ID: id, Date: in.Date, Time: b.Now().Format("15:04"), Type: in.Type, Status: in.Status,
			ActorID: actor, TargetID: in.TargetID, Note: note, SiteID: siteID, Crew: crew, CrewHost: crewHost, Days: days})
		curID = st.Entries[len(st.Entries)-1].ID
	}
	b.recalc(st)
	b.announcePanelEntry(st, in, curID, isNew, wasSettlement, beforeDesc, replacedOff)
	b.save(st)
	writeJSON(w, 200, map[string]any{"ok": true, "balance": st.Balance})
}

// dropOffExcept usuwa „dzień wolny” podanych osób z danego dnia (poza wpisem keepID) i zwraca opis usuniętych (pusty = nic).
func (b *Bot) dropOffExcept(st *core.Instance, date, keepID string, actors ...int64) string {
	var names []string
	out := st.Entries[:0]
	for _, e := range st.Entries {
		drop := false
		if e.Type == core.TypeOff && e.Date == date && e.ID != keepID {
			for _, a := range actors {
				drop = drop || e.ActorID == a
			}
		}
		if drop {
			if e.Status != core.StatusAuto {
				names = append(names, b.name(e.ActorID))
			}
			continue
		}
		out = append(out, e)
	}
	st.Entries = out
	return strings.Join(names, ", ")
}
