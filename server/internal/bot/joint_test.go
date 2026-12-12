package bot

import (
	"strings"
	"testing"

	"brygadzista/internal/core"
)

func TestJointBothWithCrew(t *testing.T) {
	e := newEnv(t)
	st := e.setup()
	st.CrewOn, st.CrewDefU2 = true, 2
	st.GetOrCreateSite(annaI, "Dom Anny") // prywatna — nie pojawia się przy wspólnej budowie
	sh := st.GetOrCreateSharedSite(bartI, "Hala Werów")
	e.say(annaI, "/nowy_wpis")
	e.clickLast(annaI, "🤝 Wspólna budowa")
	if !strings.Contains(e.api.lastText(), "Kto był na wspólnej budowie") {
		t.Fatalf("pytanie kto był: %q", e.api.lastText())
	}
	e.clickLast(annaI, "👥 Obaj")
	if !strings.Contains(e.api.lastText(), "z: Anna Kowalska") {
		t.Fatalf("najpierw ekipa autora: %q", e.api.lastText())
	}
	e.clickLast(annaI, "+1")
	if !strings.Contains(e.api.lastText(), "z: Bartek Nowak") {
		t.Fatalf("potem ekipa drugiej osoby: %q", e.api.lastText())
	}
	e.clickLast(annaI, "Jak zwykle: +2")
	btn := e.api.buttons()
	if _, ok := btn["Dom Anny"]; ok {
		t.Fatal("prywatna budowa na liście wspólnych")
	}
	if _, ok := btn["Bez budowy"]; ok {
		t.Fatal("wspólna budowa wymaga budowy")
	}
	e.clickLast(annaI, "Hala Werów")
	if len(st.Entries) != 1 {
		t.Fatalf("wpisy: %+v", st.Entries)
	}
	en := st.Entries[0]
	if en.Type != core.TypeJoint || en.SiteID != sh.ID || en.Crew != 1 || en.CrewHost != 2 || en.Delta != 0 || st.Balance != 0 {
		t.Fatalf("wpis joint: %+v bilans %d", en, st.Balance)
	}
	if !strings.Contains(e.api.lastText(), "razem na wspólnej budowie") {
		t.Errorf("potwierdzenie: %q", e.api.lastText())
	}
	// dzień jest pokryty dla obu: druga osoba nie doda innego wpisu
	e.say(bartI, "/nowy_wpis")
	e.clickLast(bartI, "👥 Razem")
	if !strings.Contains(e.api.lastText(), "wpis wspólny") {
		t.Fatalf("reguła dnia: %q", e.api.lastText())
	}
	// cofnąć może druga osoba bez zgody autora
	e.say(bartI, "/cofnij_wpis")
	if !strings.Contains(e.api.lastText(), "Cofnięte") {
		t.Fatalf("cofnięcie: %q", e.api.lastText())
	}
}

func TestJointOnePersonNewSharedSite(t *testing.T) {
	e := newEnv(t)
	st := e.setup()
	e.say(annaI, "/nowy_wpis")
	e.clickLast(annaI, "🤝 Wspólna budowa")
	e.clickLast(annaI, "👤 Bartek Nowak") // Anna zapisuje dzień Bartka
	if !strings.Contains(e.api.lastText(), "Bartek Nowak — sam(a) na wspólnej budowie") {
		t.Fatalf("tytuł: %q", e.api.lastText())
	}
	e.clickLast(annaI, "➕ Nowa wspólna budowa")
	e.say(annaI, "Szkoła")
	if len(st.Entries) != 1 || len(st.Sites) != 1 || !st.Sites[0].Shared {
		t.Fatalf("wpis i budowa wspólna: %+v %+v", st.Entries, st.Sites)
	}
	en := st.Entries[0]
	if en.Type != core.TypeSolo || en.ActorID != bartI || st.Balance != 0 {
		t.Fatalf("wpis jednej osoby: %+v", en)
	}
	// solo przez „Sam, dla … → Siebie” widzi też budowy wspólne
	e.say(annaI, "/nowy_wpis")
	e.clickLast(annaI, "🔧 Sam, dla …")
	e.clickLast(annaI, "👤 Siebie (solo)")
	if _, ok := e.api.buttons()["🤝 Szkoła"]; !ok {
		t.Fatalf("wspólne na liście solo: %v", e.api.buttons())
	}
}

func TestNewSiteKindAndMarkShared(t *testing.T) {
	e := newEnv(t)
	st := e.setup()
	e.say(bartI, "/nowa_budowa")
	e.say(bartI, "Garaż")
	if !strings.Contains(e.api.lastText(), "czyja?") {
		t.Fatalf("pytanie moja/wspólna: %q", e.api.lastText())
	}
	e.clickLast(bartI, "👤 Moja (Bartek Nowak)")
	if len(st.Sites) != 1 || st.Sites[0].Shared || st.Sites[0].OwnerID != bartI {
		t.Fatalf("budowa prywatna: %+v", st.Sites)
	}
	e.say(annaI, "/wspolna_budowa")
	if !strings.Contains(e.api.lastText(), "Nie masz prywatnych budów") {
		t.Fatalf("cudza budowa niewidoczna: %q", e.api.lastText())
	}
	e.say(bartI, "/wspolna_budowa")
	e.clickLast(bartI, "Garaż (Bartek Nowak)")
	if !st.Sites[0].Shared {
		t.Fatal("oznaczenie jako wspólnej")
	}
	e.say(annaI, "/lista_budow")
	if !strings.Contains(e.api.lastText(), "🤝 Wspólne:\n• Garaż") {
		t.Errorf("lista budów: %q", e.api.lastText())
	}
}
