package core

import (
	"fmt"
	"sort"
)

// Registry — budowy i notatki wspólne dla wszystkich grup. Budowa prywatna należy do osoby (OwnerID), wspólna do pary
// (Pair, klucz z numerów obu osób), więc idą za nimi między grupami. Notatka z budową idzie za budową, notatka bez
// budowy — za autorem.
type Registry struct {
	Sites      []Site `json:"sites"`
	NextSiteID uint16 `json:"next_site_id"`
	Seq        uint32 `json:"seq"` // licznik ostatniego użycia budów (sortowanie podpowiedzi)
	Notes      []Note `json:"notes"`
	NextNoteID uint32 `json:"next_note_id"`
}

// PairKey — klucz pary z numerów dwóch osób (mniejszy_większy); pusty, gdy brak drugiej osoby.
func PairKey(a, b int64) string {
	if a == 0 || b == 0 || a == b {
		return ""
	}
	if a > b {
		a, b = b, a
	}
	return fmt.Sprintf("%d_%d", a, b)
}

// PairKey — klucz pary rozliczanej w tej grupie (pusty, gdy oznaczono mniej niż dwie osoby).
func (st *Instance) PairKey() string { return PairKey(st.U1ID, st.U2ID) }

func (st *Instance) reg() *Registry {
	if st.Reg == nil {
		st.Reg = &Registry{}
	}
	return st.Reg
}

// MigrateLegacy przenosi budowy i notatki zapisane w grupach (stary format) do rejestru. Prywatne budowy tej samej osoby
// o tej samej nazwie z różnych grup scala w jedną, wspólne — w obrębie tej samej pary. Przepina numery budów we wpisach,
// wydarzeniach i notatkach. Zwraca liczbę grup, w których coś przeniesiono.
func (r *Registry) MigrateLegacy(insts []*Instance) int {
	type key struct {
		owner int64
		pair  string
		norm  string
	}
	ids := map[key]uint16{}
	for i := range r.Sites {
		s := r.Sites[i]
		ids[key{s.OwnerIDOrZero(), s.Pair, s.Norm}] = s.ID
	}
	sort.SliceStable(insts, func(i, j int) bool { return insts[i].GroupID < insts[j].GroupID })
	changed := 0
	for _, in := range insts {
		in.Reg = r
		if len(in.LegacySites) == 0 && len(in.LegacyNotes) == 0 {
			continue
		}
		changed++
		remap := map[uint16]uint16{}
		for _, old := range in.LegacySites {
			k := key{norm: old.Norm}
			if old.Shared {
				k.pair = PairKey(in.U1ID, in.U2ID)
				if k.pair == "" {
					k.pair = fmt.Sprintf("g%d", in.GroupID) // para niepełna: budowa zostaje przy grupie
				}
			} else {
				k.owner = old.OwnerID
			}
			id, ok := ids[k]
			if !ok {
				if r.NextSiteID == 0 {
					r.NextSiteID = 1
				}
				id = r.NextSiteID
				r.NextSiteID++
				ns := Site{ID: id, Name: old.Name, Norm: old.Norm, OwnerID: old.OwnerID, Shared: old.Shared, LastSeq: old.LastSeq}
				if old.Shared {
					ns.Pair = k.pair
				}
				r.Sites = append(r.Sites, ns)
				ids[k] = id
			}
			remap[old.ID] = id
			if s := r.findSite(id); s != nil && old.LastSeq > s.LastSeq {
				s.LastSeq = old.LastSeq
			}
			if old.LastSeq > r.Seq {
				r.Seq = old.LastSeq
			}
		}
		for i := range in.Entries {
			if n, ok := remap[in.Entries[i].SiteID]; ok {
				in.Entries[i].SiteID = n
			}
		}
		for i := range in.Events {
			if n, ok := remap[in.Events[i].SiteID]; ok {
				in.Events[i].SiteID = n
			}
		}
		for _, n := range in.LegacyNotes {
			if m, ok := remap[n.SiteID]; ok {
				n.SiteID = m
			} else {
				n.SiteID = 0
			}
			r.NextNoteID++
			n.ID = r.NextNoteID
			r.Notes = append(r.Notes, n)
		}
		in.LegacySites, in.LegacyNotes, in.LegacyNextSiteID, in.LegacyNextNoteID = nil, nil, 0, 0
	}
	return changed
}

// OwnerIDOrZero — właściciel budowy prywatnej (0 przy wspólnej), do kluczy scalania.
func (s Site) OwnerIDOrZero() int64 {
	if s.Shared {
		return 0
	}
	return s.OwnerID
}

func (r *Registry) findSite(id uint16) *Site {
	for i := range r.Sites {
		if r.Sites[i].ID == id {
			return &r.Sites[i]
		}
	}
	return nil
}
