package bot

import (
	"brygadzista/internal/tg"
	"strings"
	"testing"
)

func TestSiteAddressFlow(t *testing.T) {
	e := newEnv(t)
	st := e.setup()
	e.b.mu.Lock()
	site := st.GetOrCreateSite(annaI, "Hala X")
	e.b.mu.Unlock()

	e.say(annaI, "/edytuj_adres")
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

	// lista budów to same nazwy, bez adresu
	e.say(annaI, "/lista_budow")
	if !strings.Contains(e.api.lastText(), "Hala X") || strings.Contains(e.api.lastText(), "📍") {
		t.Fatalf("lista: %q", e.api.lastText())
	}

	// lokalizacja z Telegrama
	e.say(annaI, "/edytuj_adres")
	e.clickLast(annaI, "Hala X 📍")
	if !e.b.handleLocation(st, annaI, 50.06, 19.94) || site.Addr != "50.06000,19.94000" {
		t.Fatalf("lokalizacja: %q", site.Addr)
	}

	// „-” usuwa adres
	e.say(annaI, "/edytuj_adres")
	e.clickLast(annaI, "Hala X 📍")
	e.say(annaI, "-")
	if site.Addr != "" {
		t.Fatalf("usunięcie: %q", site.Addr)
	}

	// cudzy link jest odrzucany, krok trwa
	e.say(annaI, "/edytuj_adres")
	e.clickLast(annaI, "Hala X")
	e.say(annaI, "https://evil.example/x")
	if site.Addr != "" || !strings.Contains(e.api.lastText(), "Google Maps") {
		t.Fatalf("cudzy link: %q %q", site.Addr, e.api.lastText())
	}

	// nie-właściciel nie widzi budowy Anny
	e.say(bartI, "/edytuj_adres")
	if strings.Contains(e.api.lastText(), "Adres której budowy?") {
		t.Fatalf("Bart nie jest właścicielem: %q", e.api.lastText())
	}

	// adresy i nawigację widzi każda osoba w grupie, także spoza pary
	site.Addr = "ul. Długa 5, Kraków"
	e.say(celiI, "/lista_budow")
	if !strings.Contains(e.api.lastText(), "Hala X") || strings.Contains(e.api.lastText(), "Długa") || strings.Contains(e.api.lastText(), "maps/dir") {
		t.Fatalf("lista dla osoby spoza pary (adres bez linku): %q", e.api.lastText())
	}

	// /nawiguj: przyciski URL otwierają Google Maps od razu, bez linku w czacie
	navURLs := func() map[string]string {
		out := map[string]string{}
		if in, ok := e.api.last().markup.(tg.Inline); ok {
			for _, r := range in {
				for _, b := range r {
					out[b.Text] = b.URL
				}
			}
		}
		return out
	}
	e.say(celiI, "/nawiguj")
	if u := navURLs()["📍 Hala X"]; !strings.Contains(u, "maps/dir/?api=1&destination=") || strings.Contains(e.api.lastText(), "maps/dir") {
		t.Fatalf("nawiguj (jedna): %q %v", e.api.lastText(), navURLs())
	}
	e.b.mu.Lock()
	s2 := st.GetOrCreateSite(bartI, "Dom Y")
	s2.Addr = "ul. Krótka 1, Łódź"
	e.b.mu.Unlock()
	e.say(celiI, "/nawiguj")
	if !strings.Contains(e.api.lastText(), "Dokąd nawigować?") || !strings.Contains(navURLs()["📍 Dom Y"], "maps/dir") || strings.Contains(e.api.lastText(), "maps/dir") {
		t.Fatalf("nawiguj (kilka): %q %v", e.api.lastText(), navURLs())
	}
}
