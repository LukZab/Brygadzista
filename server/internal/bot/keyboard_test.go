package bot

import (
	"strings"
	"testing"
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
