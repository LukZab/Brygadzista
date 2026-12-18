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
	Pair    string // klucz pary dla budów wspólnych (uzupełnia grupa)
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

// InView — czy budowa należy do widoku (z kluczem pary grupy dla budów wspólnych).
func (st *Instance) InView(v SiteView, s *Site) bool { return st.withPair(v).Has(s) }

// Has — czy budowa należy do widoku.
func (v SiteView) Has(s *Site) bool {
	if s.Shared {
		return v.Shared && v.Pair != "" && s.Pair == v.Pair
	}
	return v.Private && s.OwnerID == v.Owner
}

// FindSite zwraca budowę o danym id (z dowolnej grupy: wpisy zachowują budowy także po zmianie grupy pary).
func (st *Instance) FindSite(id uint16) *Site {
	if id == 0 {
		return nil
	}
	return st.reg().findSite(id)
}

// withPair uzupełnia widok o klucz pary tej grupy.
func (st *Instance) withPair(v SiteView) SiteView {
	if v.Shared {
		v.Pair = st.PairKey()
	}
	return v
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
	v = st.withPair(v)
	name := TruncateName(rawName, 60)
	norm := NormalizeName(name)
	if norm == "" || v.Owner == 0 || (!v.Private && !v.Shared) || (!v.Private && v.Pair == "") {
		return nil
	}
	r := st.reg()
	for _, sharedFirst := range []bool{true, false} {
		for i := range r.Sites {
			s := &r.Sites[i]
			if s.Shared == sharedFirst && s.Norm == norm && v.Has(s) {
				return s
			}
		}
	}
	if st.SiteCountIn(v) >= MaxSitesPerOwner || len(r.Sites) >= 60000 {
		return nil
	}
	if r.NextSiteID == 0 {
		r.NextSiteID = 1
	}
	r.Seq++
	ns := Site{ID: r.NextSiteID, Name: name, Norm: norm, OwnerID: v.Owner, Shared: !v.Private, LastSeq: r.Seq}
	if ns.Shared {
		ns.Pair = v.Pair
	}
	r.Sites = append(r.Sites, ns)
	r.NextSiteID++
	return &r.Sites[len(r.Sites)-1]
}

// IsSiteOwner — czy osoba może dodawać notatki do budowy: właściciel budowy prywatnej albo osoba z pary budowy wspólnej.
func (st *Instance) IsSiteOwner(s *Site, uid int64) bool {
	if s == nil || uid == 0 {
		return false
	}
	if s.Shared {
		return s.Pair != "" && s.Pair == st.PairKey() && st.IsParticipant(uid)
	}
	return s.OwnerID == uid
}

// VisibleSites — budowy widoczne w grupie: prywatne obu oznaczonych osób i wspólne pary.
func (st *Instance) VisibleSites() []Site {
	out := []Site{}
	pair := st.PairKey()
	for _, s := range st.reg().Sites {
		if s.Shared {
			if pair != "" && s.Pair == pair {
				out = append(out, s)
			}
		} else if st.IsParticipant(s.OwnerID) {
			out = append(out, s)
		}
	}
	return out
}

// SharedSiteUsed — czy budowa ma aktywne wpisy „razem na wspólnej budowie” w tej grupie.
func (st *Instance) SharedSiteUsed(id uint16) bool {
	for i := range st.Entries {
		e := &st.Entries[i]
		if e.SiteID == id && e.Type == TypeJoint {
			return true
		}
	}
	return false
}

// MoveSite przenosi budowę do osoby owner (prywatna) albo do wspólnych pary tej grupy (shared). jointUsed — czy budowa
// ma wpisy „razem na wspólnej budowie” w jakiejkolwiek grupie. Zwraca komunikat błędu albo "".
func (st *Instance) MoveSite(id uint16, owner int64, shared, jointUsed bool) string {
	s := st.FindSite(id)
	if s == nil {
		return "Nie ma takiej budowy."
	}
	if !shared && !st.IsParticipant(owner) {
		return "Wybierz jedną z dwóch osób rozliczanych albo budowę wspólną."
	}
	if shared && st.PairKey() == "" {
		return "Budowa wspólna wymaga dwóch oznaczonych osób."
	}
	if s.Shared && !shared && jointUsed {
		return "Budowa ma wpisy „razem na wspólnej budowie” — nie może przestać być wspólna."
	}
	pair := ""
	if shared {
		pair = st.PairKey()
	}
	for i := range st.reg().Sites {
		o := &st.reg().Sites[i]
		if o.ID == id || o.Norm != s.Norm || o.Shared != shared {
			continue
		}
		if (shared && o.Pair == pair) || (!shared && o.OwnerID == owner) {
			return "Jest już budowa o tej nazwie w tym miejscu: " + o.Name + "."
		}
	}
	s.Shared, s.Pair = shared, pair
	if !shared || s.OwnerID == 0 {
		s.OwnerID = owner
	}
	return ""
}

// TouchSite oznacza budowę jako ostatnio użytą.
func (st *Instance) TouchSite(s *Site) {
	st.reg().Seq++
	s.LastSeq = st.reg().Seq
}

func (st *Instance) viewSites(v SiteView) []*Site {
	v = st.withPair(v)
	var out []*Site
	r := st.reg()
	for i := range r.Sites {
		if v.Has(&r.Sites[i]) {
			out = append(out, &r.Sites[i])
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

// HasSiteNamed — czy w widoku jest budowa o znormalizowanej nazwie norm.
func (st *Instance) HasSiteNamed(v SiteView, norm string) bool {
	for _, s := range st.viewSites(v) {
		if s.Norm == norm {
			return true
		}
	}
	return false
}

// SearchSitesIn — budowy w widoku zawierające fragment nazwy (bez wielkości liter i polskich znaków), do 8 wyników.
func (st *Instance) SearchSitesIn(v SiteView, query string) []*Site {
	q := NormalizeName(query)
	if q == "" {
		return nil
	}
	var out []*Site
	for _, s := range st.viewSites(v) {
		if strings.Contains(s.Norm, q) || (s.Addr != "" && !IsAddrLink(s.Addr) && strings.Contains(NormalizeName(s.Addr), q)) {
			out = append(out, s)
			if len(out) == SearchSitesMax {
				break
			}
		}
	}
	return out
}
