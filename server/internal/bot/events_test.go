package bot

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"brygadzista/internal/core"
)

func TestPlanDayFlowAndReminders(t *testing.T) {
	e := newEnv(t) // czwartek 2026-12-10, 12:00
	st := e.setup()
	st.EventTime = "20:00" // mechanika przypomnień o ustalonej godzinie
	e.say(annaI, "📝 Wpisy")
	e.clickLast(annaI, "📅 Zaplanuj dzień")
	if !strings.Contains(e.api.lastText(), "na który dzień") {
		t.Fatalf("pytanie o dzień: %q", e.api.lastText())
	}
	e.say(annaI, "jutro-ish")
	if !strings.Contains(e.api.lastText(), "Nie rozumiem daty") {
		t.Fatalf("zła data: %q", e.api.lastText())
	}
	e.say(annaI, "17.12")
	if !strings.Contains(e.api.lastText(), "czw. 17.12.2026") || !strings.Contains(e.api.lastText(), "pon. 14.12.2026") {
		t.Fatalf("pytanie o nazwę: %q", e.api.lastText())
	}
	e.say(annaI, "Odbiór u Kowalskich")
	if !strings.Contains(e.api.lastText(), "czyj to dzień") {
		t.Fatalf("pytanie o osobę: %q", e.api.lastText())
	}
	e.clickLast(annaI, "👥 Wszyscy")
	if len(st.Events) != 1 || st.Events[0].Title != "Odbiór u Kowalskich" || st.Events[0].Date != "2026-12-17" || st.Events[0].CreatedBy != 0 {
		t.Fatalf("wydarzenie: %+v", st.Events)
	}
	if !strings.Contains(e.api.lastText(), "Zaplanowano") {
		t.Fatalf("potwierdzenie: %q", e.api.lastText())
	}

	// przypomnienia: pon 14.12 (3 dni robocze) i śr 16.12 (1 dzień), o 20:00, każde raz
	n := len(e.api.log)
	e.now = time.Date(2026, 12, 14, 19, 59, 0, 0, time.UTC)
	e.b.CheckSchedule()
	for _, l := range e.api.log[n:] {
		if strings.Contains(l.text, "Przypomnienie — za 3 dni robocze") {
			t.Fatal("za wcześnie")
		}
	}
	e.now = time.Date(2026, 12, 14, 20, 0, 0, 0, time.UTC)
	e.b.CheckSchedule()
	e.b.CheckSchedule()
	cnt := 0
	for _, l := range e.api.log[n:] {
		if strings.Contains(l.text, "Przypomnienie — za 3 dni robocze:\nczw. 17.12.2026 — Odbiór u Kowalskich — dotyczy: wszystkich") {
			cnt++
		}
	}
	if cnt != 1 {
		t.Fatalf("przypomnienie 3 dni robocze: %d razy", cnt)
	}
	e.now = time.Date(2026, 12, 16, 20, 0, 0, 0, time.UTC)
	e.b.CheckSchedule()
	found := false
	for _, l := range e.api.log {
		if strings.Contains(l.text, "Przypomnienie — jutro:\nczw. 17.12.2026") {
			found = true
		}
	}
	if !found {
		t.Fatal("brak przypomnienia „jutro”")
	}
}

func TestPlanDayReminderOnDayOff(t *testing.T) {
	e := newEnv(t)
	st := e.setup()
	e.now = time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	st.AddEvent("2026-12-21", "Start budowy", 0, annaI, e.now) // poniedziałek; 1 dzień wcześniej = niedziela 20.12
	e.now = time.Date(2026, 12, 20, 20, 0, 0, 0, time.UTC)
	e.b.CheckSchedule()
	if !strings.Contains(e.api.lastText(), "Przypomnienie — jutro:\npon. 21.12.2026 — Start budowy — dotyczy: Anna Kowalska") {
		t.Fatalf("niedzielne przypomnienie: %q", e.api.lastText())
	}
	for _, l := range e.api.log {
		if strings.Contains(l.text, "Jak minął") {
			t.Fatal("w niedzielę bot nie pyta o wpis")
		}
	}
}

func TestPlanDayButtonsSiteAndDelete(t *testing.T) {
	e := newEnv(t)
	st := e.setup()
	st.GetOrCreateSite(annaI, "Hala X")
	e.say(bartI, "/zaplanuj_dzien")
	e.clickLast(bartI, "pt. 11.12")
	e.say(bartI, "Dostawa")
	e.clickLast(bartI, "👤 Anna Kowalska") // dzień Anny, zaplanowany przez Bartka
	e.clickLast(bartI, "Hala X")
	if len(st.Events) != 1 || st.Events[0].CreatedBy != annaI || st.Events[0].SiteID == 0 || !strings.Contains(e.api.lastText(), "budowa: Hala X") {
		t.Fatalf("wydarzenie z budową: %+v / %q", st.Events, e.api.lastText())
	}
	e.say(annaI, "/plan_dni")
	if !strings.Contains(e.api.lastText(), "Dostawa") {
		t.Fatalf("lista: %q", e.api.lastText())
	}
	for label := range e.api.buttons() {
		e.clickLast(annaI, label)
		break
	}
	if len(st.Events) != 0 {
		t.Fatal("wydarzenie nie zostało usunięte")
	}
	e.say(annaI, "/plan_dni")
	if !strings.Contains(e.api.lastText(), "pusty") {
		t.Fatalf("pusta lista: %q", e.api.lastText())
	}
}

func TestPlanDayPanelAPI(t *testing.T) {
	e := newEnv(t)
	st := e.setup()
	code, m, _ := e.http("GET", "/api/event/preview?group_id="+strconv.FormatInt(gid, 10)+"&date=2026-12-17", nil)
	if code != 200 || m["remind3"] != "2026-12-14" || m["remind1"] != "2026-12-16" {
		t.Fatalf("podgląd: %d %v", code, m)
	}
	if code, _, _ = e.http("POST", "/api/event", map[string]any{"group_id": gid, "date": "2026-12-17", "title": "X", "person_id": 777}); code != 400 {
		t.Fatalf("nieznana osoba: %d", code)
	}
	code, m, _ = e.http("POST", "/api/event", map[string]any{"group_id": gid, "date": "2026-12-17", "title": "Odbiór", "person_id": bartI})
	if code != 200 || m["ok"] != true || len(st.Events) != 1 || st.Events[0].CreatedBy != bartI {
		t.Fatalf("dodanie: %d %v", code, m)
	}
	id := st.Events[0].ID
	code, _, _ = e.http("POST", "/api/event", map[string]any{"group_id": gid, "id": id, "date": "2026-12-18", "title": "Odbiór 2"})
	if code != 200 || st.Events[0].Date != "2026-12-18" || st.Events[0].Title != "Odbiór 2" {
		t.Fatalf("zmiana: %d %+v", code, st.Events)
	}
	if code, _, _ = e.http("POST", "/api/event", map[string]any{"group_id": gid, "date": "2026-12-01", "title": "Stare"}); code != 400 {
		t.Fatalf("data z przeszłości: %d", code)
	}
	_, state, _ := e.http("GET", "/api/state", nil)
	found := false
	for _, in := range state["instances"].([]any) {
		if ev, ok := in.(map[string]any)["events"].([]any); ok && len(ev) == 1 {
			found = true
		}
	}
	if !found {
		t.Fatal("/api/state bez wydarzeń")
	}
	if code, _, _ = e.http("POST", "/api/event/delete", map[string]any{"group_id": gid, "id": id}); code != 200 || len(st.Events) != 0 {
		t.Fatalf("usunięcie: %d", code)
	}
}

func TestPlanDayReminderRetriedAfterFailedSend(t *testing.T) {
	e := newEnv(t)
	st := e.setup()
	e.now = time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	st.AddEvent("2026-12-17", "Odbiór", 0, annaI, e.now)
	e.now = time.Date(2026, 12, 14, 20, 0, 0, 0, time.UTC)
	e.api.failSend = true
	e.b.CheckSchedule()
	if st.Events[0].Remind3Sent {
		t.Fatal("nieudana wysyłka nie może zużyć przypomnienia")
	}
	e.api.failSend = false
	e.b.CheckSchedule()
	if !st.Events[0].Remind3Sent || !strings.Contains(e.api.lastText(), "Przypomnienie — za 3 dni robocze") {
		t.Fatalf("ponowna próba: %+v", st.Events[0])
	}
}

func TestPlanDayWorksWithoutPair(t *testing.T) {
	e := newEnv(t)
	e.priv(admin, "/start 123456")
	e.say(admin, "/start")
	st := e.b.inst[gid]
	if st.U1ID != 0 || st.U2ID != 0 {
		t.Fatal("grupa bez pary")
	}
	// panel: dodanie i podgląd bez wybranej pary
	if code, _, _ := e.http("GET", "/api/event/preview?group_id="+strconv.FormatInt(gid, 10)+"&date=2026-12-17", nil); code != 200 {
		t.Fatalf("podgląd bez pary: %d", code)
	}
	if code, _, _ := e.http("POST", "/api/event", map[string]any{"group_id": gid, "date": "2026-12-17", "title": "Odbiór"}); code != 200 || len(st.Events) != 1 {
		t.Fatalf("dodanie bez pary: %d", code)
	}
	// bot: przypomnienie wychodzi mimo braku pary, a pytania o wpis nie ma
	e.now = time.Date(2026, 12, 14, 20, 0, 0, 0, time.UTC)
	e.b.CheckSchedule()
	found := false
	for _, l := range e.api.log {
		if strings.Contains(l.text, "Przypomnienie — za 3 dni robocze") {
			found = true
		}
		if strings.Contains(l.text, "Jak minął") {
			t.Fatal("bez pary bot nie pyta o wpis")
		}
	}
	if !found {
		t.Fatal("brak przypomnienia o wydarzeniu w grupie bez pary")
	}
	// komendy planu dni działają bez pary
	e.say(admin, "/plan_dni")
	if !strings.Contains(e.api.lastText(), "Odbiór") {
		t.Fatalf("/plan_dni bez pary: %q", e.api.lastText())
	}
}

func TestPlanDayForPersonOutsidePair(t *testing.T) {
	e := newEnv(t)
	st := e.setup()
	n := len(e.api.log)
	e.say(celiI, "/bilans")
	if len(e.api.log) != n {
		t.Fatal("osoba spoza pary nie dostaje bilansu")
	}
	// przycisk klawiatury „Plan dni” i jego przyciski działają dla osoby spoza pary
	e.say(celiI, "📅 Plan dni")
	if !strings.Contains(e.api.lastText(), "Plan dni — co zrobić") {
		t.Fatalf("menu planu dla osoby spoza pary: %q", e.api.lastText())
	}
	e.clickLast(celiI, "📅 Zaplanuj dzień")
	if !strings.Contains(e.api.lastText(), "na który dzień") {
		t.Fatalf("planowanie dla osoby spoza pary: %q", e.api.lastText())
	}
	e.clickLast(celiI, "pt. 11.12")
	e.say(celiI, "Wizyta geodety")
	e.clickLast(celiI, "👤 Ja (Celina Wiśniewska)")
	if len(st.Events) != 1 || st.Events[0].CreatedBy != celiI {
		t.Fatalf("wydarzenie osoby spoza pary: %+v", st.Events)
	}
	e.say(celiI, "/plan_dni")
	if !strings.Contains(e.api.lastText(), "Wizyta geodety") {
		t.Fatalf("lista: %q", e.api.lastText())
	}
	// tekst spoza kroku planowania jest ignorowany
	n = len(e.api.log)
	e.say(celiI, "Hala X")
	if len(e.api.log) != n {
		t.Fatal("zwykły tekst osoby spoza pary jest ignorowany")
	}
}

func TestMenuHidesSettleAtZeroBalance(t *testing.T) {
	e := newEnv(t)
	st := e.setup()
	e.say(annaI, "⚖️ Bilans")
	if _, ok := e.api.buttons()["💸 Rozlicz"]; ok {
		t.Fatalf("przy bilansie 0 nie ma „Rozlicz”: %v", e.api.buttons())
	}
	st.Entries = append(st.Entries, core.Entry{ID: "x", Date: "2026-12-09", Type: core.TypeAlone, Status: core.StatusTelegram, ActorID: annaI, TargetID: bartI})
	e.b.mu.Lock()
	e.b.recalc(st)
	e.b.mu.Unlock()
	e.say(annaI, "⚖️ Bilans")
	if _, ok := e.api.buttons()["💸 Rozlicz"]; !ok {
		t.Fatalf("przy niezerowym bilansie jest „Rozlicz”: %v (bilans %d)", e.api.buttons(), st.Balance)
	}
}

func TestPanelClearHistoryAndDayOff(t *testing.T) {
	e := newEnv(t)
	st := e.setup()
	e.http("POST", "/api/entry", map[string]any{"group_id": gid, "entry": map[string]any{"date": "2026-12-09", "type": "alone", "actor_id": annaI, "target_id": bartI}})
	if len(st.Entries) == 0 || st.Balance == 0 {
		t.Fatalf("przygotowanie: %+v", st)
	}
	e.http("POST", "/api/event", map[string]any{"group_id": gid, "date": "2026-12-20", "title": "Odbiór"})
	if len(st.Events) == 0 {
		t.Fatalf("przygotowanie wydarzenia: %+v", st.Events)
	}
	// „Dzień wolny” z okna „Nowy wpis” w panelu: zwykły wpis typu off, bez budowy i bez wpływu na bilans
	bal := st.Balance
	if code, _, _ := e.http("POST", "/api/entry", map[string]any{"group_id": gid, "entry": map[string]any{"date": "2026-12-10", "type": "off", "actor_id": annaI}}); code != 200 ||
		st.Entries[len(st.Entries)-1].Type != core.TypeOff || st.Entries[len(st.Entries)-1].SiteID != 0 || st.Balance != bal {
		t.Fatalf("dzień wolny z panelu: %+v", st.Entries)
	}
	if code, _, _ := e.http("POST", "/api/entry", map[string]any{"group_id": gid, "entry": map[string]any{"date": "2026-12-10", "type": "off", "actor_id": annaI}}); code != 409 {
		t.Fatalf("drugi dzień wolny tej osoby w tym dniu: %d", code)
	}
	if code, m, _ := e.http("POST", "/api/history/clear", map[string]any{"group_id": gid}); code != 200 || m["removed"].(float64) < 1 || len(st.Entries) != 0 || len(st.Events) != 0 || st.Balance != 0 {
		t.Fatalf("usunięcie historii: %d %v %+v", code, m, st)
	}
	if code, _, _ := e.http("POST", "/api/history/clear", map[string]any{"group_id": 12345}); code != 404 {
		t.Fatalf("nieznana grupa: %d", code)
	}
}
