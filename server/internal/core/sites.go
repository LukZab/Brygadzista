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

// SiteOwnerForEntry — właściciel listy budów: gospodarz (together/alone) albo wykonawca (solo).
func SiteOwnerForEntry(typ string, actor, target int64) int64 {
	if (typ == TypeTogether || typ == TypeAlone) && target != 0 {
		return target
	}
	return actor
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

// GetOrCreateSite znajduje budowę właściciela po znormalizowanej nazwie albo ją tworzy. Nil: pusta nazwa, brak właściciela lub limit.
func (st *Instance) GetOrCreateSite(owner int64, rawName string) *Site {
	name := TruncateName(rawName, 60)
	norm := NormalizeName(name)
	if norm == "" || owner == 0 {
		return nil
	}
	for i := range st.Sites {
		if st.Sites[i].OwnerID == owner && st.Sites[i].Norm == norm {
			return &st.Sites[i]
		}
	}
	if len(st.Sites) >= MaxSitesPerInstance {
		return nil
	}
	if st.NextSiteID == 0 {
		st.NextSiteID = 1
	}
	st.SeqCounter++
	st.Sites = append(st.Sites, Site{ID: st.NextSiteID, Name: name, Norm: norm, OwnerID: owner, LastSeq: st.SeqCounter})
	st.NextSiteID++
	return &st.Sites[len(st.Sites)-1]
}

// TouchSite oznacza budowę jako ostatnio użytą.
func (st *Instance) TouchSite(s *Site) {
	st.SeqCounter++
	s.LastSeq = st.SeqCounter
}

func (st *Instance) ownerSites(owner int64) []*Site {
	var v []*Site
	for i := range st.Sites {
		if st.Sites[i].OwnerID == owner {
			v = append(v, &st.Sites[i])
		}
	}
	sort.SliceStable(v, func(i, j int) bool { return v[i].LastSeq > v[j].LastSeq })
	return v
}

// SiteCount — liczba budów właściciela.
func (st *Instance) SiteCount(owner int64) int { return len(st.ownerSites(owner)) }

// SuggestSites — 5 ostatnio użytych budów właściciela (najnowsza pierwsza).
func (st *Instance) SuggestSites(owner int64) []*Site {
	v := st.ownerSites(owner)
	if len(v) > SuggestSitesMax {
		v = v[:SuggestSitesMax]
	}
	return v
}

// SearchSites — budowy właściciela zawierające fragment nazwy (bez wielkości liter i polskich znaków), do 8 wyników.
func (st *Instance) SearchSites(owner int64, query string) []*Site {
	q := NormalizeName(query)
	if q == "" {
		return nil
	}
	var out []*Site
	for _, s := range st.ownerSites(owner) {
		if strings.Contains(s.Norm, q) {
			out = append(out, s)
			if len(out) == SearchSitesMax {
				break
			}
		}
	}
	return out
}
