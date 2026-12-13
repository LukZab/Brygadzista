package bot

// Wpisy dodawane, poprawiane i usuwane z panelu.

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
	ce, cerr := core.CheckEntry(st, core.EntryRequest{
		ID: in.ID, Date: in.Date, Type: in.Type, Status: in.Status, ActorID: in.ActorID, TargetID: in.TargetID,
		Days: in.Days, Crew: in.Crew, CrewHost: in.CrewHost,
	}, b.today(), b.name)
	if cerr != nil {
		code := 400
		if cerr.Conflict {
			code = 409
		}
		fail(w, code, cerr.Msg)
		return
	}
	in.Date, in.Type, in.Status, in.TargetID, in.Days = ce.Date, ce.Type, ce.Status, ce.Target, ce.Days
	actor, special, crew, crewHost := ce.Actor, ce.Special, ce.Crew, ce.CrewHost
	note := strings.TrimSpace(in.Note)
	var siteID uint16
	if !special {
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
			fail(w, 409, "wpis „wspólna budowa” wymaga budowy wspólnej")
			return
		}
		if site != nil {
			note = site.Name
			siteID = site.ID
			st.TouchSite(site)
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
	days := in.Days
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
	b.save(st)
	writeJSON(w, 200, map[string]any{"ok": true, "balance": st.Balance})
}

func (b *Bot) apiDeleteEntry(w http.ResponseWriter, r *http.Request) {
	var body struct {
		GroupID int64  `json:"group_id"`
		ID      string `json:"id"`
	}
	if !readBody(w, r, &body) {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	st := b.inst[body.GroupID]
	if st == nil {
		fail(w, 404, "nieznana instancja")
		return
	}
	if body.ID == "" {
		fail(w, 400, "brak id wpisu")
		return
	}
	for i := range st.Entries {
		if st.Entries[i].ID != body.ID {
			continue
		}
		e := st.Entries[i]
		desc := b.entryDesc(&e, st)
		st.Entries = append(st.Entries[:i], st.Entries[i+1:]...)
		b.recalc(st)
		if e.Status != core.StatusCancelled {
			b.send(st.GroupID, "🖥 Panel WWW — usunięto wpis ("+e.Date+"): "+desc+"\nBilans: "+b.balanceText(st), nil)
		}
		b.audit("panel", 0, st.GroupID, "usunięcie wpisu", e.Date+": "+desc)
		b.save(st)
		writeJSON(w, 200, map[string]any{"ok": true, "balance": st.Balance, "cycle_start_date": st.CycleStartDate})
		return
	}
	fail(w, 404, "nie znaleziono wpisu")
}
