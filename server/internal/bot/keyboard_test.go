package bot

import (
	"brygadzista/internal/core"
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
	e.clickLast(admin, "Zmień wybór")
	e.clickLast(admin, "Anna")
	e.clickLast(admin, "Bartek")
	if st.KbHash == h1 {
		t.Fatal("układ klawiatury powinien się zmienić przy drugiej osobie")
	}
	if len(e.api.deleted) <= before {
		t.Fatal("poprzednia wiadomość odświeżająca powinna zostać skasowana")
	}
}

// Klawiatura jest płaska (bez podmenu): przycisk otwiera jedno pytanie inline z „Anuluj”, które bot kasuje po anulowaniu.
func TestFlatKeyboard(t *testing.T) {
	e, _ := soloEnv(t)
	before := len(e.api.deleted)
	e.say(annaI, "➕ Dodaj wpis") // pytanie bota zostaje inline (odpowiedź tuż pod pytaniem)
	if _, ok := e.api.last().markup.(tg.Inline); !ok {
		t.Fatalf("pytanie o wpis: %#v", e.api.last().markup)
	}
	if len(e.api.deleted) <= before {
		t.Fatal("naciśnięcie przycisku klawiatury powinno zostać skasowane")
	}
	qid := e.api.last().id
	e.clickLast(annaI, "Anuluj")
	if !wasDeleted(e, qid) {
		t.Fatal("anulowane pytanie powinno zostać skasowane")
	}
	// osoba spoza oznaczonych korzysta tylko z planu dni i notatnika
	e.say(bartI, "📅 Zaplanuj dzień")
	if !strings.Contains(e.api.lastText(), "Zaplanuj") && !strings.Contains(e.api.lastText(), "dzień") {
		t.Fatalf("plan dla osoby spoza pary: %q", e.api.lastText())
	}
	e.say(bartI, "➕ Dodaj wpis")
	if !strings.Contains(e.api.lastText(), "Tylko oznaczone osoby") {
		t.Fatalf("osoba spoza pary nie dodaje wpisów: %q", e.api.lastText())
	}
}

// „Dzień wolny” z klawiatury: na dziś oraz na wybrany dzień wstecz.
func TestDayOffFromKeyboard(t *testing.T) {
	e, st := soloEnv(t)
	e.say(annaI, "➕ Dodaj wpis")
	e.clickLast(annaI, "🚫 Dzień wolny")
	today := e.b.today()
	found := func(date string) bool {
		for _, en := range st.Entries {
			if en.Type == core.TypeOff && en.Date == date && en.ActorID == annaI {
				return true
			}
		}
		return false
	}
	if !found(today) {
		t.Fatalf("dzień wolny na dziś: %+v", st.Entries)
	}
	e.say(annaI, "➕ Dodaj wpis")
	e.clickLast(annaI, "📅 Inny dzień")
	y := e.b.Now().AddDate(0, 0, -2).Format("2006-01-02")
	for label := range e.api.buttons() {
		if strings.HasPrefix(label, y) {
			e.clickLast(annaI, label)
		}
	}
	e.clickLast(annaI, "🚫 Dzień wolny")
	if !found(y) {
		t.Fatalf("dzień wolny wstecz (%s): %+v", y, st.Entries)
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
