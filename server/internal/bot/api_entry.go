package bot

import (
	"net/http"
	"strings"

	"brygadzista/internal/core"
)

type entryIn struct {
	ID       string `json:"id"`
	Date     string `json:"date"`
	Type     string `json:"type"`
	Status   string `json:"status"`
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
func (b *Bot) announcePanelEntry(st *core.Instance, in entryIn, curID string, isNew, wasSettlement bool, beforeDesc, beforeStatus string) {
	if in.Type == core.TypeSettlement && in.Status != core.StatusCancelled && !wasSettlement {
		b.send(st.GroupID, "⚖️ W panelu WWW zapisano rozliczenie bilansu ("+in.Date+").\nBilans: "+b.balanceText(st)+"\nNowy cykl liczymy od "+st.CycleStartDate+".", nil)
		b.audit("panel", 0, st.GroupID, "rozliczenie", in.Date+", bilans po: "+b.balanceText(st))
	} else {
		cur := st.FindEntry(curID)
		var msg string
		switch {
		case isNew:
			msg = "🖥 Panel WWW — dodano wpis (" + in.Date + "): " + b.entryDesc(cur, st)
		case in.Status == core.StatusCancelled && beforeStatus != core.StatusCancelled:
			msg = "🖥 Panel WWW — cofnięto wpis (" + in.Date + "): " + beforeDesc
		default:
			msg = "🖥 Panel WWW — zmieniono wpis (" + in.Date + "): " + b.entryDesc(cur, st) + "\nByło: " + beforeDesc
		}
		b.send(st.GroupID, msg+"\nBilans: "+b.balanceText(st), nil)
		b.audit("panel", 0, st.GroupID, "wpis", strings.TrimPrefix(msg, "🖥 Panel WWW — ")+" | bilans: "+b.balanceText(st))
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
	if in.Type == core.TypeJoint && in.Status != core.StatusCancelled && (site == nil || !site.Shared) {
		return note, 0, 409, "wpis „wspólna budowa” wymaga budowy wspólnej"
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
	if in.Status == "" {
		in.Status = core.StatusActive
	}
	if in.Status != core.StatusActive && in.Status != core.StatusAuto && in.Status != core.StatusCancelled {
		fail(w, 400, "nieznany status")
		return
	}
	actor := st.U1ID
	if in.ActorID != nil {
		actor = *in.ActorID
	}
	if in.Status == core.StatusActive && (!special || in.Type == core.TypeOff) {
		if c := core.EntryConflict(st, in.Date, in.Type, actor, in.ID, b.name); c != "" {
			fail(w, 409, c)
			return
		}
	}
	crew, crewHost := core.NormalizeCrew(in.Type, in.Crew, in.CrewHost)
	if !special && in.Status != core.StatusCancelled {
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

	if in.Status == core.StatusActive && in.Type != core.TypeOff { // zwykły wpis zastępuje dzień wolny tej osoby
		if core.IsJointDay(in.Type) {
			core.DropOff(st, in.Date, st.U1ID, st.U2ID)
		} else {
			core.DropOff(st, in.Date, actor)
		}
	}
	target := st.FindEntry(in.ID)
	isNew := target == nil
	var curID string
	wasSettlement := target != nil && target.Type == core.TypeSettlement && target.Status != core.StatusCancelled
	var beforeDesc, beforeStatus string
	if in.Type == core.TypePartial {
		if target != nil && target.Type == core.TypePartial { // strony i opis zostają jak przy utworzeniu
			actor, in.TargetID, note = target.ActorID, target.TargetID, target.Note
		} else { // nowe: odrabia dłużnik na rzecz drugiej osoby (bilans > 0 ⇒ osoba 1 ma do odpracowania)
			actor, in.TargetID = st.U1ID, st.U2ID
			if st.Balance < 0 {
				actor, in.TargetID = st.U2ID, st.U1ID
			}
			if note == "" {
				note = "Rozliczenie częściowe z panelu WWW"
			}
		}
	}
	days := 0
	if in.Type == core.TypePartial {
		days = in.Days
	}
	if target != nil {
		beforeDesc, beforeStatus = b.entryDesc(target, st), target.Status
		curID = target.ID
		target.Date, target.Type, target.Status = in.Date, in.Type, in.Status
		target.ActorID, target.TargetID, target.Note, target.SiteID = actor, in.TargetID, note, siteID
		target.Crew, target.CrewHost, target.Days = crew, crewHost, days
		if in.Status != core.StatusAuto {
			target.AutoPending = false
		}
	} else {
		id := in.ID
		if id == "" {
			id = core.NewEntryID(b.Now(), actor)
		}
		st.Entries = append(st.Entries, core.Entry{ID: id, Date: in.Date, Time: b.Now().Format("15:04"), Type: in.Type, Status: in.Status,
			ActorID: actor, TargetID: in.TargetID, Note: note, SiteID: siteID, Crew: crew, CrewHost: crewHost, Days: days, AutoPending: in.Status == core.StatusAuto})
		curID = st.Entries[len(st.Entries)-1].ID
	}
	b.recalc(st)
	b.announcePanelEntry(st, in, curID, isNew, wasSettlement, beforeDesc, beforeStatus)
	b.save(st)
	writeJSON(w, 200, map[string]any{"ok": true, "balance": st.Balance})
}
