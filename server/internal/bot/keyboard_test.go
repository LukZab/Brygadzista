package bot

import (
	"strings"
	"testing"

	"brygadzista/internal/tg"
)

// Zmiana liczby oznaczonych osób odświeża klawiaturę pod polem (jedna wiadomość, poprzednia kasowana),
// a naciśnięcie przycisku klawiatury jest kasowane.
func TestKeyboardRefreshAndButtonDelete(t *testing.T) {
	e, st := soloEnv(t)
	h1 := st.KbHash
	if h1 == "" {
		t.Fatal("po oznaczeniu osoby powinien zostać zapisany skrót klawiatury")
	}
	n := 0
	for _, s := range e.api.log {
		if strings.Contains(s.text, "Menu zaktualizowane") {
			n++
		}
	}
	if n == 0 {
		t.Fatalf("odświeżeń klawiatury: %d", n)
	}
	// przycisk klawiatury: wiadomość z naciśnięciem jest kasowana
	e.say(annaI, "📝 Wpisy")
	if len(e.api.deleted) == 0 {
		t.Fatal("naciśnięcie przycisku powinno zostać skasowane")
	}
	// druga osoba → układ się zmienia → kolejne odświeżenie kasuje poprzednią wiadomość
	before := len(e.api.deleted)
	e.say(admin, "/wybierz_osoby")
	e.clickLast(admin, "Anna Kowalska")
	e.clickLast(admin, "Bartek Nowak")
	if st.KbHash == h1 {
		t.Fatal("układ klawiatury powinien się zmienić przy drugiej osobie")
	}
	if len(e.api.deleted) <= before {
		t.Fatal("poprzednia wiadomość odświeżająca powinna zostać skasowana")
	}
}

// Podmenu grup to klawiatura pod polem: przycisk grupy otwiera podmenu (poprzednie menu i naciśnięcia są kasowane),
// czynność działa jak dawny przycisk inline, a „Wróć” przywraca główną klawiaturę.
func TestNestedKeyboard(t *testing.T) {
	e, _ := soloEnv(t)
	before := len(e.api.deleted)
	e.say(annaI, "📝 Wpisy")
	if kb, ok := e.api.last().markup.(tg.ReplyKB); !ok || kb[len(kb)-1][0] != kbBack {
		t.Fatalf("podmenu Wpisy: %#v", e.api.last().markup)
	}
	if len(e.api.deleted) <= before {
		t.Fatal("naciśnięcie przycisku grupy powinno zostać skasowane")
	}
	e.say(annaI, "➕ Nowy wpis") // pytanie bota zostaje inline (odpowiedź tuż pod pytaniem)
	if _, ok := e.api.last().markup.(tg.Inline); !ok {
		t.Fatalf("pytanie o wpis: %#v", e.api.last().markup)
	}
	e.say(annaI, kbBack)
	if kb, ok := e.api.last().markup.(tg.ReplyKB); !ok || kb[0][0] == kbBack {
		t.Fatalf("po powrocie klawiatura główna: %#v", e.api.last().markup)
	}
	// osoba spoza oznaczonych korzysta tylko z planu dni i notatnika
	e.say(bartI, "📅 Plan dni")
	e.say(bartI, "📅 Zaplanuj dzień")
	if !strings.Contains(e.api.lastText(), "Zaplanuj") && !strings.Contains(e.api.lastText(), "dzień") {
		t.Fatalf("plan dla osoby spoza pary: %q", e.api.lastText())
	}
	e.say(bartI, "➕ Nowy wpis")
	if !strings.Contains(e.api.lastText(), "tylko oznaczone osoby") {
		t.Fatalf("osoba spoza pary nie dodaje wpisów: %q", e.api.lastText())
	}
}

// Panel ostrzega, gdy bot nie ma w grupie prawa usuwania wiadomości (po odświeżeniu danych albo nieudanym kasowaniu).
func TestBotCanDeleteWarning(t *testing.T) {
	e, _ := soloEnv(t)
	e.b.RefreshAll()
	if _, _, body := e.http("GET", "/api/state", nil); !strings.Contains(string(body), `"bot_can_delete":true`) {
		t.Fatalf("bot z prawem usuwania: %s", body)
	}
	e.api.noDelete = true
	e.b.RefreshAll()
	if _, _, body := e.http("GET", "/api/state", nil); !strings.Contains(string(body), `"bot_can_delete":false`) {
		t.Fatalf("bot bez prawa usuwania: %s", body)
	}
}
