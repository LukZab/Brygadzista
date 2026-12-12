package core

import (
	"sort"
	"strings"
	"unicode"
)

var diacritics = strings.NewReplacer(
	"ą", "a", "ć", "c", "ę", "e", "ł", "l", "ń", "n", "ó", "o", "ś", "s", "ź", "z", "ż", "z",
)

// NormalizeName — nazwa do porównań: małe litery, bez polskich znaków diakrytycznych, pojedyncze spacje.
func NormalizeName(raw string) string {
	s := diacritics.Replace(strings.ToLower(strings.TrimSpace(raw)))
	return strings.Join(strings.FieldsFunc(s, unicode.IsSpace), " ")
}

// TruncateName obcina nazwę do n znaków (runów).
func TruncateName(s string, n int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) > n {
		r = r[:n]
	}
	return strings.TrimSpace(string(r))
}

// SiteOwnerForEntry — właściciel listy budów: gospodarz (together/alone) albo wykonawca (solo, joint).
func SiteOwnerForEntry(typ string, actor, target int64) int64 {
	if (typ == TypeTogether || typ == TypeAlone) && target != 0 {
		return target
	}
	return actor
}

// SiteView — które budowy widać przy wpisie: prywatne właściciela i/lub wspólne pary.
type SiteView struct {
	Owner   int64
	Private bool
	Shared  bool
}

// SiteViewForEntry — together/alone: tylko budowy gospodarza; solo: własne i wspólne; joint: tylko wspólne.
func SiteViewForEntry(typ string, actor, target int64) SiteView {
	owner := SiteOwnerForEntry(typ, actor, target)
	switch typ {
	case TypeJoint:
		return SiteView{Owner: owner, Shared: true}
	case TypeSolo:
		return SiteView{Owner: owner, Private: true, Shared: true}
	}
	return SiteView{Owner: owner, Private: true}
}

// Has — czy budowa należy do widoku.
func (v SiteView) Has(s *Site) bool {
	if s.Shared {
		return v.Shared
	}
	return v.Private && s.OwnerID == v.Owner
}

// FindSite zwraca budowę o danym id.
func (st *Instance) FindSite(id uint16) *Site {
	if id == 0 {
		return nil
	}
	for i := range st.Sites {
		if st.Sites[i].ID == id {
			return &st.Sites[i]
		}
	}
	return nil
}

// GetOrCreateSite znajduje prywatną budowę właściciela po znormalizowanej nazwie albo ją tworzy. Nil: pusta nazwa, brak właściciela lub limit.
func (st *Instance) GetOrCreateSite(owner int64, rawName string) *Site {
	return st.GetOrCreateSiteIn(SiteView{Owner: owner, Private: true}, rawName)
}

// GetOrCreateSharedSite znajduje budowę wspólną po nazwie albo ją tworzy (creator = osoba zakładająca).
func (st *Instance) GetOrCreateSharedSite(creator int64, rawName string) *Site {
	return st.GetOrCreateSiteIn(SiteView{Owner: creator, Shared: true}, rawName)
}

// GetOrCreateSiteIn szuka budowy o tej nazwie w widoku v (najpierw wspólne, potem prywatne właściciela),
// a gdy jej nie ma, tworzy nową: wspólną, gdy widok obejmuje wyłącznie wspólne, w przeciwnym razie prywatną.
func (st *Instance) GetOrCreateSiteIn(v SiteView, rawName string) *Site {
	name := TruncateName(rawName, 60)
	norm := NormalizeName(name)
	if norm == "" || v.Owner == 0 || (!v.Private && !v.Shared) {
		return nil
	}
	for _, sharedFirst := range []bool{true, false} {
		for i := range st.Sites {
			s := &st.Sites[i]
			if s.Shared == sharedFirst && s.Norm == norm && v.Has(s) {
				return s
			}
		}
	}
	if len(st.Sites) >= MaxSitesPerInstance {
		return nil
	}
	if st.NextSiteID == 0 {
		st.NextSiteID = 1
	}
	st.SeqCounter++
	st.Sites = append(st.Sites, Site{ID: st.NextSiteID, Name: name, Norm: norm, OwnerID: v.Owner, Shared: !v.Private, LastSeq: st.SeqCounter})
	st.NextSiteID++
	return &st.Sites[len(st.Sites)-1]
}

// SharedSiteUsed — czy budowa ma aktywne wpisy „razem na wspólnej budowie”.
func (st *Instance) SharedSiteUsed(id uint16) bool {
	for i := range st.Entries {
		e := &st.Entries[i]
		if e.SiteID == id && e.Type == TypeJoint && e.Status != StatusCancelled {
			return true
		}
	}
	return false
}

// MoveSite przenosi budowę do osoby owner (prywatna) albo do wspólnych (shared). Zwraca komunikat błędu albo "".
func (st *Instance) MoveSite(id uint16, owner int64, shared bool) string {
	s := st.FindSite(id)
	if s == nil {
		return "Nie ma takiej budowy."
	}
	if !shared && !st.IsParticipant(owner) {
		return "Wybierz jedną z dwóch osób rozliczanych albo budowę wspólną."
	}
	if s.Shared && !shared && st.SharedSiteUsed(id) {
		return "Budowa ma wpisy „razem na wspólnej budowie” — nie może przestać być wspólna."
	}
	for i := range st.Sites {
		o := &st.Sites[i]
		if o.ID == id || o.Norm != s.Norm || o.Shared != shared {
			continue
		}
		if shared || o.OwnerID == owner {
			return "Jest już budowa o tej nazwie w tym miejscu: " + o.Name + "."
		}
	}
	s.Shared = shared
	if !shared {
		s.OwnerID = owner
	} else if s.OwnerID == 0 {
		s.OwnerID = owner
	}
	return ""
}

// TouchSite oznacza budowę jako ostatnio użytą.
func (st *Instance) TouchSite(s *Site) {
	st.SeqCounter++
	s.LastSeq = st.SeqCounter
}

func (st *Instance) viewSites(v SiteView) []*Site {
	var out []*Site
	for i := range st.Sites {
		if v.Has(&st.Sites[i]) {
			out = append(out, &st.Sites[i])
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].LastSeq > out[j].LastSeq })
	return out
}

func privateView(owner int64) SiteView { return SiteView{Owner: owner, Private: true} }

// SiteCount — liczba prywatnych budów właściciela.
func (st *Instance) SiteCount(owner int64) int { return st.SiteCountIn(privateView(owner)) }

// SiteCountIn — liczba budów w widoku.
func (st *Instance) SiteCountIn(v SiteView) int { return len(st.viewSites(v)) }

// SuggestSites — 5 ostatnio użytych prywatnych budów właściciela (najnowsza pierwsza).
func (st *Instance) SuggestSites(owner int64) []*Site { return st.SuggestSitesIn(privateView(owner)) }

// SuggestSitesIn — 5 ostatnio użytych budów w widoku (najnowsza pierwsza).
func (st *Instance) SuggestSitesIn(v SiteView) []*Site {
	out := st.viewSites(v)
	if len(out) > SuggestSitesMax {
		out = out[:SuggestSitesMax]
	}
	return out
}

// SearchSites — prywatne budowy właściciela zawierające fragment nazwy.
func (st *Instance) SearchSites(owner int64, query string) []*Site {
	return st.SearchSitesIn(privateView(owner), query)
}

// SearchSitesIn — budowy w widoku zawierające fragment nazwy (bez wielkości liter i polskich znaków), do 8 wyników.
func (st *Instance) SearchSitesIn(v SiteView, query string) []*Site {
	q := NormalizeName(query)
	if q == "" {
		return nil
	}
	var out []*Site
	for _, s := range st.viewSites(v) {
		if strings.Contains(s.Norm, q) {
			out = append(out, s)
			if len(out) == SearchSitesMax {
				break
			}
		}
	}
	return out
}
