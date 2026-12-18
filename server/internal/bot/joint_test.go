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
	if !strings.Contains(e.api.lastText(), "z: Anna") {
		t.Fatalf("najpierw ekipa autora: %q", e.api.lastText())
	}
	e.clickLast(annaI, "+1")
	if !strings.Contains(e.api.lastText(), "z: Bartek") {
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
	if _, ok := e.api.buttons()["👥 Razem"]; ok {
		t.Fatal("po wpisie wspólnym „Razem” nie powinno być w menu")
	}
	if _, ok := e.api.buttons()["🤝 Wspólna budowa"]; ok {
		t.Fatal("po wpisie wspólnym wspólna budowa nie powinna być w menu")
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
	e.clickLast(annaI, "👤 Bartek") // Anna zapisuje dzień Bartka
	if !strings.Contains(e.api.lastText(), "Bartek — sam(a) na wspólnej budowie") {
		t.Fatalf("tytuł: %q", e.api.lastText())
	}
	e.clickLast(annaI, "➕ Nowa wspólna budowa")
	e.say(annaI, "Szkoła")
	if len(st.Entries) != 1 || len(st.Reg.Sites) != 1 || !st.Reg.Sites[0].Shared {
		t.Fatalf("wpis i budowa wspólna: %+v %+v", st.Entries, st.Reg.Sites)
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

func TestNewSiteKind(t *testing.T) {
	e := newEnv(t)
	st := e.setup()
	e.say(bartI, "/nowa_budowa")
	e.say(bartI, "Garaż")
	if !strings.Contains(e.api.lastText(), "czyja?") {
		t.Fatalf("pytanie moja/wspólna: %q", e.api.lastText())
	}
	e.clickLast(bartI, "👤 Moja (Bartek)")
	if len(st.Reg.Sites) != 1 || st.Reg.Sites[0].Shared || st.Reg.Sites[0].OwnerID != bartI {
		t.Fatalf("budowa prywatna: %+v", st.Reg.Sites)
	}
	e.say(annaI, "/nowa_budowa")
	e.say(annaI, "Hala")
	e.clickLast(annaI, "🤝 Wspólna")
	if len(st.Reg.Sites) != 2 || !st.Reg.Sites[1].Shared {
		t.Fatalf("budowa wspólna: %+v", st.Reg.Sites)
	}
	e.say(annaI, "/lista_budow")
	if !strings.Contains(e.api.lastText(), "🤝 Wspólne:\n• Hala") || !strings.Contains(e.api.lastText(), "Bartek:\n• Garaż") {
		t.Errorf("lista budów: %q", e.api.lastText())
	}
}

func TestAPIJointAndSiteMoves(t *testing.T) {
	e := newEnv(t)
	st := e.setup()
	post := func(path string, body map[string]any) (int, map[string]any) {
		body["group_id"] = gid
		c, m, _ := e.http("POST", path, body)
		return c, m
	}
	if c, m := post("/api/site", map[string]any{"name": "Hala", "shared": true}); c != 200 {
		t.Fatalf("nowa wspólna: %d %v", c, m)
	}
	priv := st.GetOrCreateSite(annaI, "Dom")
	// joint na prywatnej budowie — odrzucony
	if c, _ := post("/api/entry", map[string]any{"entry": map[string]any{"date": "2026-12-09", "type": "joint", "actor_id": annaI, "site_id": priv.ID}}); c != 409 {
		t.Fatalf("joint wymaga budowy wspólnej: %d", c)
	}
	sh := st.Reg.Sites[0]
	c, m := post("/api/entry", map[string]any{"entry": map[string]any{"date": "2026-12-09", "type": "joint", "actor_id": annaI, "target_id": bartI, "site_id": sh.ID, "crew": 1, "crew_host": 3}})
	if c != 200 || m["balance"].(float64) != 0 {
		t.Fatalf("joint: %d %v", c, m)
	}
	en := st.Entries[len(st.Entries)-1]
	if en.Type != core.TypeJoint || en.TargetID != 0 || en.CrewHost != 3 {
		t.Fatalf("zapis joint: %+v", en)
	}
	// wpis jednej osoby z nową wspólną budową
	if c, m := post("/api/entry", map[string]any{"entry": map[string]any{"date": "2026-12-08", "type": "solo", "actor_id": bartI, "new_site": "Szkoła", "new_site_shared": true}}); c != 200 {
		t.Fatalf("solo na nowej wspólnej: %d %v", c, m)
	}
	if s := st.FindSite(st.Entries[len(st.Entries)-1].SiteID); s == nil || !s.Shared {
		t.Fatalf("nowa budowa wspólna: %+v", s)
	}
	// przesuwanie: prywatna A → B → wspólne; wspólna z wpisami joint nie wraca do prywatnych
	if c, m := post("/api/site", map[string]any{"id": priv.ID, "name": "Dom", "owner_id": bartI, "shared": false}); c != 200 || st.FindSite(priv.ID).OwnerID != bartI {
		t.Fatalf("A → B: %d %v", c, m)
	}
	if c, _ := post("/api/site", map[string]any{"id": priv.ID, "name": "Dom", "owner_id": 0, "shared": true}); c != 200 || !st.FindSite(priv.ID).Shared {
		t.Fatalf("→ wspólne: %d", c)
	}
	if c, _ := post("/api/site", map[string]any{"id": sh.ID, "name": "Hala", "owner_id": annaI, "shared": false}); c != 409 {
		t.Fatalf("wspólna z wpisami joint: %d", c)
	}
}
