package core

import "sort"

// SiteStat — dni robocze na budowie (liczone na osobę, z pracownikami).
type SiteStat struct {
	SiteID  uint16
	Total   int
	P1, P2  int // dni robocze osoby 1 i 2 (z ich pracownikami)
	Entries int
}

// Stats liczy dni robocze na budowach od daty cutoff (pusty = cały okres), malejąco po sumie.
// Pomija wpisy cofnięte, automatyczne, rozliczenia i wpisy bez budowy.
// together = (1 + CrewHost) gospodarza + (1 + Crew) gościa; joint = (1 + Crew) autora + (1 + CrewHost) drugiej osoby; alone/solo = 1 + Crew.
func Stats(st *Instance, cutoff string) []SiteStat { return StatsRange(st, cutoff, "") }

// StatsRange jak Stats, ale z górną granicą (włącznie; pusta = bez granicy).
func StatsRange(st *Instance, cutoff, to string) []SiteStat {
	idx := map[uint16]*SiteStat{}
	var order []uint16
	for i := range st.Entries {
		e := &st.Entries[i]
		if e.Status == StatusCancelled || e.Status == StatusAuto || e.Type == TypeSettlement || e.Type == TypePartial || e.SiteID == 0 {
			continue
		}
		if cutoff != "" && e.Date < cutoff || to != "" && e.Date > to {
			continue
		}
		r := idx[e.SiteID]
		if r == nil {
			r = &SiteStat{SiteID: e.SiteID}
			idx[e.SiteID] = r
			order = append(order, e.SiteID)
		}
		add := func(who int64, n int) {
			r.Total += n
			if who == st.U1ID {
				r.P1 += n
			} else if who == st.U2ID {
				r.P2 += n
			}
		}
		switch e.Type {
		case TypeTogether:
			add(e.TargetID, 1+int(e.CrewHost))
			add(st.GuestOf(e), 1+int(e.Crew))
		case TypeJoint:
			add(e.ActorID, 1+int(e.Crew))
			add(st.OtherUser(e.ActorID), 1+int(e.CrewHost))
		default:
			add(e.ActorID, 1+int(e.Crew))
		}
		r.Entries++
	}
	out := make([]SiteStat, 0, len(order))
	for _, id := range order {
		out = append(out, *idx[id])
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Total > out[j].Total })
	return out
}
