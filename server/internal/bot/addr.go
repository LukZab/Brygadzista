package bot

import (
	"strconv"
	"strings"

	"brygadzista/internal/core"
	"brygadzista/internal/tg"
)

const addrSiteButtons = 12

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

// cmdAddrStart rozpoczyna ustawianie adresu (/edytuj_adres): wybór budowy własnej, potem adres.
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

// navAnswer — odpowiedź na „Nawiguj”: nazwa, adres i link do trasy w Google Maps (zostaje w czacie, bez przycisków).
func navAnswer(s *core.Site) string {
	t := "📍 " + s.Name
	if !core.IsAddrLink(s.Addr) {
		t += "\n" + s.Addr
	}
	return t + "\n" + core.MapsNavURL(s.Addr)
}

// cmdNavigate (/nawiguj) — pytanie „Dokąd?” z budowami, które mają adres; wybór zamienia pytanie w odpowiedź z linkiem.
// Przy jednej budowie z adresem od razu odpowiedź.
func (b *Bot) cmdNavigate(st *core.Instance) {
	var sites []core.Site
	for _, s := range recentSites(st, 0) {
		if s.Addr != "" {
			sites = append(sites, s)
		}
	}
	switch len(sites) {
	case 0:
		b.sendTemp(st.GroupID, "Żadna budowa nie ma adresu. Ustaw go: /edytuj_adres.", nil)
		return
	case 1:
		b.send(st.GroupID, navAnswer(&sites[0]), nil)
		return
	}
	var kb tg.Inline
	for i, s := range sites {
		if i >= addrSiteButtons*2 {
			break
		}
		kb = append(kb, []tg.Button{{Text: "📍 " + s.Name, Data: "g:" + strconv.Itoa(int(s.ID))}})
	}
	b.send(st.GroupID, "📍 Dokąd nawigować?", append(kb, []tg.Button{{Text: "Anuluj", Data: "c"}}))
}

// handleNavCallback — wybór budowy w pytaniu „Dokąd nawigować?”: pytanie zostaje odpowiedzią (edycja wiadomości).
func (b *Bot) handleNavCallback(st *core.Instance, cq *tg.CallbackQuery) {
	id, _ := strconv.Atoi(strings.TrimPrefix(cq.Data, "g:"))
	s := st.FindSite(uint16(id))
	if s == nil || s.Addr == "" {
		b.answer(cq.ID, "Ta budowa nie ma adresu.")
		return
	}
	b.answer(cq.ID, "")
	b.edit(cq.Message.Chat.ID, cq.Message.MessageID, navAnswer(s), nil)
}
