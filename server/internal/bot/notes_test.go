package bot

import (
	"strings"
	"testing"

	"brygadzista/internal/core"
)

func TestNotebookFlow(t *testing.T) {
	e := newEnv(t)
	st := e.setup()
	e.b.mu.Lock()
	st.GetOrCreateSite(annaI, "Hala X")
	e.b.mu.Unlock()

	// dodanie notatki do budowy (właściciel budowy)
	e.say(annaI, "/nowa_notatka")
	if !strings.Contains(e.api.lastText(), "Do której budowy?") {
		t.Fatalf("pytanie o budowę: %q", e.api.lastText())
	}
	e.clickLast(annaI, "Hala X")
	if !strings.Contains(e.api.lastText(), "Napisz notatkę") {
		t.Fatalf("pytanie o treść: %q", e.api.lastText())
	}
	e.say(annaI, "Zamówić beton")
	if len(st.Reg.Notes) != 1 || st.Reg.Notes[0].Text != "Zamówić beton" || st.Reg.Notes[0].By != annaI || st.Reg.Notes[0].SiteID == 0 {
		t.Fatalf("notatka: %+v", st.Reg.Notes)
	}
	if !strings.Contains(e.api.lastText(), "Zapisano notatkę (budowa: Hala X)") || !strings.Contains(e.api.lastText(), "Zamówić beton") {
		t.Fatalf("potwierdzenie: %q", e.api.lastText())
	}

	// osoba spoza pary nie ma budów, więc od razu pisze notatkę bez budowy
	e.say(celiI, "/nowa_notatka")
	if !strings.Contains(e.api.lastText(), "Napisz notatkę") {
		t.Fatalf("osoba bez budów: %q", e.api.lastText())
	}
	e.say(celiI, "Klucze u kierownika")
	if len(st.Reg.Notes) != 2 || st.Reg.Notes[1].By != celiI || st.Reg.Notes[1].SiteID != 0 {
		t.Fatalf("notatka osoby spoza pary: %+v", st.Reg.Notes)
	}
	// zwykły tekst bez kroku jest ignorowany
	n := len(e.api.log)
	e.say(celiI, "Hala X")
	if len(e.api.log) != n {
		t.Fatal("zwykły tekst osoby spoza pary jest ignorowany")
	}

	// notatki bez budowy widzi tylko autor; notatki budowy — wszyscy
	e.say(bartI, "/notatnik")
	if _, ok := e.api.buttons()["Wszystkie (1)"]; !ok {
		t.Fatalf("Bart widzi tylko notatkę budowy: %q %v", e.api.lastText(), e.api.buttons())
	}
	e.say(celiI, "/notatnik")
	if _, ok := e.api.buttons()["Wszystkie (2)"]; !ok {
		t.Fatalf("Celina widzi swoją i notatkę budowy: %q %v", e.api.lastText(), e.api.buttons())
	}

	// edytować i oznaczać może tylko właściciel budowy
	e.say(bartI, "/notatnik")
	e.clickLast(bartI, "Wszystkie (1)")
	e.clickLast(bartI, "✅ 1")
	if st.Reg.Notes[0].Done {
		t.Fatal("Bart nie jest właścicielem budowy Anny")
	}
	e.say(annaI, "/notatnik")
	e.clickLast(annaI, "Wszystkie (1)")
	e.clickLast(annaI, "✅ 1")
	if !st.Reg.Notes[0].Done || !strings.Contains(e.api.lastText(), "Z̶a̶m̶ó̶w̶i̶ć̶") {
		t.Fatalf("wykonano: %q %+v", e.api.lastText(), st.Reg.Notes)
	}
	e.clickLast(annaI, "↩️ 1")
	if st.Reg.Notes[0].Done {
		t.Fatal("cofnięcie")
	}

	// edycja przez właściciela
	e.clickLast(annaI, "✏️ 1")
	if !strings.Contains(e.api.lastText(), "Nowa treść") {
		t.Fatalf("edycja: %q", e.api.lastText())
	}
	e.say(annaI, "Zamówić beton B25")
	if st.Reg.Notes[0].Text != "Zamówić beton B25" || st.Reg.Notes[0].Edited == "" || st.Reg.Notes[0].By != annaI {
		t.Fatalf("po edycji: %+v", st.Reg.Notes[0])
	}

	// usuwanie z potwierdzeniem
	e.say(annaI, "/notatnik")
	e.clickLast(annaI, "Wszystkie (1)")
	e.clickLast(annaI, "🗑 1")
	if !strings.Contains(e.api.lastText(), "Usunąć notatkę?") || len(st.Reg.Notes) != 2 {
		t.Fatalf("pytanie o usunięcie: %q", e.api.lastText())
	}
	e.clickLast(annaI, "🗑 Usuń")
	if len(st.Reg.Notes) != 1 || st.Reg.Notes[0].Text != "Klucze u kierownika" {
		t.Fatalf("po usunięciu: %+v", st.Reg.Notes)
	}
	// anulowanie w trakcie dodawania
	e.say(annaI, "/nowa_notatka")
	qid := e.api.last().id
	e.clickLast(annaI, "Anuluj")
	if n := len(e.api.deleted); n == 0 || e.api.deleted[n-1] != [2]int64{gid, qid} {
		t.Fatalf("anulowane pytanie powinno zniknąć: %v", e.api.deleted)
	}

	// za długa treść: pytanie zostaje
	e.say(annaI, "/nowa_notatka")
	e.clickLast(annaI, "Bez budowy")
	e.say(annaI, strings.Repeat("a", 1001))
	if !strings.Contains(e.api.lastText(), "za długa") || len(st.Reg.Notes) != 1 {
		t.Fatalf("za długa: %q", e.api.lastText())
	}
	e.say(annaI, "/anuluj")
}

func TestNotebookMenuAndKeyboard(t *testing.T) {
	for _, c := range commandsFor(scopeMember, 0, true) {
		if c.Command == "nowa_notatka" {
			goto ok
		}
	}
	t.Fatal("osoba spoza pary ma /nowa_notatka w menu")
ok:
	found := false
	for _, row := range replyKb(core.NewInstance(1)) {
		for _, b := range row {
			found = found || b == lblNoteShow
		}
	}
	if !found {
		t.Fatal("klawiatura bez pary ma przycisk Notatnik")
	}
}

func TestPanelNotes(t *testing.T) {
	e := newEnv(t)
	st := e.setup()
	e.b.mu.Lock()
	site := st.GetOrCreateSite(annaI, "Hala X")
	e.b.mu.Unlock()

	if code, _, _ := e.http("POST", "/api/note", map[string]any{"group_id": gid, "text": "x", "person_id": 12345}); code != 400 {
		t.Fatalf("nieznana osoba: %d", code)
	}
	if code, _, _ := e.http("POST", "/api/note", map[string]any{"group_id": 777, "text": "x", "person_id": annaI}); code != 404 {
		t.Fatalf("nieznana grupa: %d", code)
	}
	code, m, _ := e.http("POST", "/api/note", map[string]any{"group_id": gid, "site_id": site.ID, "text": "Odebrać klucze", "person_id": annaI})
	if code != 200 || len(st.Reg.Notes) != 1 || st.Reg.Notes[0].SiteID != site.ID {
		t.Fatalf("dodanie: %d %v %+v", code, m, st.Reg.Notes)
	}
	if !strings.Contains(e.api.lastText(), "WebUI: notatka (Hala X) Odebrać klucze") {
		t.Fatalf("ogłoszenie: %q", e.api.lastText())
	}
	id := st.Reg.Notes[0].ID
	if code, _, _ := e.http("POST", "/api/note", map[string]any{"group_id": gid, "id": id, "site_id": 0, "text": "Odebrać klucze od Jana"}); code != 200 || st.Reg.Notes[0].Text != "Odebrać klucze od Jana" || st.Reg.Notes[0].Edited == "" {
		t.Fatalf("zmiana: %+v", st.Reg.Notes)
	}
	if code, _, _ := e.http("POST", "/api/note/done", map[string]any{"group_id": gid, "id": id, "done": true, "person_id": bartI}); code != 200 || !st.Reg.Notes[0].Done || st.Reg.Notes[0].DoneBy != bartI {
		t.Fatalf("wykonano: %+v", st.Reg.Notes)
	}
	if code, _, body := e.http("GET", "/api/state", nil); code != 200 || !strings.Contains(string(body), `"notes":[{`) {
		t.Fatalf("stan: %d", code)
	}

	// usunięcie budowy przenosi notatki do „Bez budowy”
	if code, _, _ := e.http("POST", "/api/note", map[string]any{"group_id": gid, "site_id": site.ID, "text": "Przy budowie", "person_id": annaI}); code != 200 {
		t.Fatal("dodanie 2")
	}
	if code, m, _ := e.http("POST", "/api/site/delete", map[string]any{"group_id": gid, "id": site.ID}); code != 200 || m["notes_moved"].(float64) != 1 {
		t.Fatalf("usunięcie budowy: %d %v", code, m)
	}
	if st.Reg.Notes[1].SiteID != 0 || st.Reg.Notes[1].Text != "[Hala X] Przy budowie" {
		t.Fatalf("przeniesiona: %+v", st.Reg.Notes[1])
	}

	if code, _, _ := e.http("POST", "/api/note/delete", map[string]any{"group_id": gid, "id": id}); code != 200 || len(st.Reg.Notes) != 1 {
		t.Fatalf("usunięcie: %+v", st.Reg.Notes)
	}
	if code, _, _ := e.http("POST", "/api/note/delete", map[string]any{"group_id": gid, "id": id}); code != 404 {
		t.Fatalf("podwójne usunięcie: %d", code)
	}
	// usunięcie historii grupy nie kasuje notatek: idą za budowami i osobami
	if code, _, _ := e.http("POST", "/api/history/clear", map[string]any{"group_id": gid}); code != 200 || len(st.Reg.Notes) != 1 {
		t.Fatalf("historia: %d %+v", code, st.Reg.Notes)
	}
}
