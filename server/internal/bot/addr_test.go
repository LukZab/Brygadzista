package bot

import (
	"strings"
	"testing"

	"brygadzista/internal/tg"
)

func TestSiteAddressFlow(t *testing.T) {
	e := newEnv(t)
	st := e.setup()
	e.b.mu.Lock()
	site := st.GetOrCreateSite(annaI, "Hala X")
	e.b.mu.Unlock()

	e.say(annaI, "/adres_budowy")
	if !strings.Contains(e.api.lastText(), "Adres której budowy?") {
		t.Fatalf("pytanie o budowę: %q", e.api.lastText())
	}
	e.clickLast(annaI, "Hala X")
	if !strings.Contains(e.api.lastText(), "Podaj adres") {
		t.Fatalf("pytanie o adres: %q", e.api.lastText())
	}
	e.say(annaI, "ul. Długa 5, Kraków")
	if site.Addr != "ul. Długa 5, Kraków" {
		t.Fatalf("adres: %q", site.Addr)
	}
	if !strings.Contains(e.api.lastText(), "https://www.google.com/maps/dir/?api=1&destination=") {
		t.Fatalf("link nawigacji: %q", e.api.lastText())
	}

	// lista budów to same nazwy
	e.say(annaI, "/lista_budow")
	if txt := e.api.lastText(); !strings.Contains(txt, "• Hala X") || strings.Contains(txt, "Długa") || strings.Contains(txt, "maps") {
		t.Fatalf("lista: %q", txt)
	}

	// lokalizacja z Telegrama
	e.say(annaI, "/adres_budowy")
	e.clickLast(annaI, "Hala X 📍")
	if !e.b.handleLocation(st, annaI, 50.06, 19.94) || site.Addr != "50.06000,19.94000" {
		t.Fatalf("lokalizacja: %q", site.Addr)
	}

	// „-” usuwa adres
	e.say(annaI, "/adres_budowy")
	e.clickLast(annaI, "Hala X 📍")
	e.say(annaI, "-")
	if site.Addr != "" {
		t.Fatalf("usunięcie: %q", site.Addr)
	}

	// cudzy link jest odrzucany, krok trwa
	e.say(annaI, "/adres_budowy")
	e.clickLast(annaI, "Hala X")
	e.say(annaI, "https://evil.example/x")
	if site.Addr != "" || !strings.Contains(e.api.lastText(), "Google Maps") {
		t.Fatalf("cudzy link: %q %q", site.Addr, e.api.lastText())
	}

	// nie-właściciel nie widzi budowy Anny
	e.say(bartI, "/adres_budowy")
	if strings.Contains(e.api.lastText(), "Adres której budowy?") {
		t.Fatalf("Bart nie jest właścicielem: %q", e.api.lastText())
	}

	// nawigację ma każda osoba w grupie, także spoza pary; tylko budowy z adresem
	e.b.mu.Lock()
	site.Addr = "ul. Długa 5, Kraków"
	st.GetOrCreateSite(annaI, "Bez adresu")
	e.b.mu.Unlock()
	e.say(celiI, "/nawiguj")
	kb, ok := e.api.last().markup.(tg.Inline)
	if !ok || len(kb) != 1 || kb[0][0].Text != "🧭 Hala X" || !strings.Contains(kb[0][0].URL, "maps/dir/?api=1&destination=") {
		t.Fatalf("nawiguj: %q %+v", e.api.lastText(), kb)
	}
}
