package bot

import (
	"strconv"
	"strings"

	"brygadzista/internal/core"
	"brygadzista/internal/tg"
)

const (
	addrSiteButtons = 12
	navSiteButtons  = 100 // limit przycisków jednej klawiatury Telegrama
)

// cmdNavigate (/nawiguj) — po jednym przycisku nawigacji na każdą budowę z adresem.
func (b *Bot) cmdNavigate(st *core.Instance) {
	var sites []core.Site
	names := map[string]int{}
	for _, s := range st.VisibleSites() {
		if s.Addr != "" && len(sites) < navSiteButtons {
			sites = append(sites, s)
			names[s.Name]++
		}
	}
	if len(sites) == 0 {
		b.sendTemp(st.GroupID, "Żadna budowa nie ma jeszcze adresu. Ustawisz go komendą /adres_budowy.", nil)
		return
	}
	var kb tg.Inline
	for _, s := range sites {
		label := s.Name
		if s.Shared && st.Settling() {
			label = "🤝 " + label
		} else if !s.Shared && names[s.Name] > 1 { // ta sama nazwa u dwóch osób
			label += " (" + b.name(s.OwnerID) + ")"
		}
		kb = append(kb, []tg.Button{{Text: "🧭 " + label, URL: core.MapsNavURL(s.Addr)}})
	}
	b.send(st.GroupID, "🧭 Dokąd nawigować?", kb)
}

// siteAddrLines — „📍 adres” i link do nawigacji (puste, gdy budowa nie ma adresu).
func siteAddrLines(s *core.Site) string {
	if s == nil || s.Addr == "" {
		return ""
	}
	t := "\n📍 "
	if !core.IsAddrLink(s.Addr) {
		t += s.Addr + "\n"
	}
	return t + core.MapsNavURL(s.Addr)
}

// eventAddrLines — adres i nawigacja budowy wydarzenia do przypomnienia.
func (b *Bot) eventAddrLines(st *core.Instance, e *core.Event) string {
	if e.SiteID == 0 {
		return ""
	}
	return siteAddrLines(st.FindSite(e.SiteID))
}

// cmdAddrStart rozpoczyna ustawianie adresu (/adres_budowy): wybór budowy własnej, potem adres.
func (b *Bot) cmdAddrStart(st *core.Instance, uid int64) {
	a := b.awFor(st, uid)
	if a == nil {
		b.sendTemp(st.GroupID, "Tylko oznaczone osoby.", nil)
		return
	}
	sites := recentSites(st, uid) // adres zmienia tylko właściciel budowy
	if len(sites) == 0 {
		b.sendTemp(st.GroupID, "Nie masz budów. Dodaj ją: /nowa_budowa.", nil)
		return
	}
	*a = await{active: true, step: awAddrSite, actor: uid}
	var kb tg.Inline
	for i, s := range sites {
		if i >= addrSiteButtons {
			break
		}
		label := s.Name
		if s.Shared {
			label = "🤝 " + label
		}
		if s.Addr != "" {
			label += " 📍"
		}
		kb = append(kb, []tg.Button{{Text: label, Data: "a:" + strconv.Itoa(int(s.ID))}})
	}
	kb = append(kb, []tg.Button{{Text: "Anuluj", Data: "c"}})
	a.promptMsg = b.send(st.GroupID, "📍 Adres której budowy?", kb)
}

// handleAddrCallback — wybór budowy przy ustawianiu adresu (a:<budowa>).
func (b *Bot) handleAddrCallback(st *core.Instance, a *await, cq *tg.CallbackQuery) {
	id, _ := strconv.Atoi(strings.TrimPrefix(cq.Data, "a:"))
	s := st.FindSite(uint16(id))
	if a.step != awAddrSite || s == nil {
		b.answer(cq.ID, "")
		return
	}
	if !st.IsSiteOwner(s, cq.From.ID) {
		b.answer(cq.ID, "Adres zmienia tylko właściciel budowy.")
		return
	}
	a.addrSite, a.step = s.ID, awAddrText
	b.answer(cq.ID, "")
	t := "📍 " + s.Name
	if s.Addr != "" {
		t += "\nTeraz: " + core.AddrLabel(s.Addr)
	}
	b.prompt(st, a, t+"\nPodaj adres, współrzędne, link z Google Maps albo wyślij lokalizację. „-” usuwa adres."+b.replyHint(), tg.Inline{{{Text: "Anuluj", Data: "c"}}})
}

// handleAddrText obsługuje adres wpisany tekstem; zwraca true, gdy tekst został zużyty.
func (b *Bot) handleAddrText(st *core.Instance, a *await, text string) bool {
	if a.step != awAddrText {
		return false
	}
	if t := strings.TrimSpace(text); t == "-" {
		text = ""
	}
	b.saveAddr(st, a, text, "telegram")
	return true
}

// handleLocation — lokalizacja wysłana z Telegrama w kroku adresu.
func (b *Bot) handleLocation(st *core.Instance, from int64, lat, lng float64) bool {
	a := b.aw[awKey{st.GroupID, from}]
	if a == nil || !a.active || a.step != awAddrText {
		return false
	}
	b.saveAddr(st, a, core.FormatCoords(lat, lng), "telegram")
	return true
}

func (b *Bot) saveAddr(st *core.Instance, a *await, raw, src string) {
	s := st.FindSite(a.addrSite)
	pid, actor := a.promptMsg, a.actor
	if s == nil || !st.IsSiteOwner(s, actor) {
		*a = await{}
		b.sendTemp(st.GroupID, "Adres zmienia tylko właściciel budowy.", nil)
		return
	}
	if msg := s.SetAddr(raw); msg != "" {
		b.sendTemp(st.GroupID, msg+" Spróbuj jeszcze raz.", nil)
		return
	}
	*a = await{}
	b.save(st)
	if s.Addr == "" {
		b.audit(src, actor, st.GroupID, "adres budowy", s.Name+": usunięto")
		b.edit(st.GroupID, pid, "✅ Usunięto adres budowy: "+s.Name, nil)
		return
	}
	b.audit(src, actor, st.GroupID, "adres budowy", s.Name+": "+core.AddrLabel(s.Addr))
	b.edit(st.GroupID, pid, "✅ "+s.Name+siteAddrLines(s), nil)
}
