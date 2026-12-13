package bot

import (
	"brygadzista/internal/tg"
	"strings"
	"testing"
	"time"
)

func wasDeleted(e *env, mid int64) bool {
	e.b.bg.Wait()
	for _, d := range e.api.deleted {
		if d == [2]int64{gid, mid} {
			return true
		}
	}
	return false
}

// Odmowa/podpowiedź znika przy następnej interakcji; po czasie znika też bez niej.
func TestTempMessagesSwept(t *testing.T) {
	e, _ := soloEnv(t)
	e.say(bartI, "/nowa_budowa") // osoba nieoznaczona: odmowa
	e.say(annaI, "/cofnij_wpis") // „Nie mam czego cofać”
	hint := e.api.last().id
	if wasDeleted(e, hint) {
		t.Fatal("podpowiedź nie może zniknąć od razu")
	}
	e.say(annaI, "/statystyki 7")
	if !wasDeleted(e, hint) {
		t.Fatal("podpowiedź powinna zniknąć przy następnej interakcji")
	}
	e.say(annaI, "/cofnij_wpis")
	hint2 := e.api.last().id
	e.now = e.now.Add(tempTTL + time.Minute)
	e.b.CheckSchedule()
	if !wasDeleted(e, hint2) {
		t.Fatal("podpowiedź powinna zniknąć po czasie")
	}
}

// Kolejne przypomnienie zastępuje poprzednie.
func TestReminderReplaced(t *testing.T) {
	e, _ := soloEnv(t)
	e.b.sendReminder(e.b.inst[gid], "pierwsze")
	first := e.api.last().id
	e.b.sendReminder(e.b.inst[gid], "drugie")
	if !wasDeleted(e, first) {
		t.Fatal("poprzednie przypomnienie powinno zniknąć")
	}
}

// Tekstowa odpowiedź na pytanie bota (np. nazwa budowy) jest kasowana; zwykła rozmowa nie.
func TestAnswerTextDeleted(t *testing.T) {
	e, _ := soloEnv(t)
	e.say(annaI, "zwykła rozmowa")
	if len(e.api.deleted) > 0 && wasDeleted(e, e.uid+1000) {
		t.Fatal("zwykła rozmowa nie może być kasowana")
	}
	e.say(annaI, "/nowa_budowa")
	e.say(annaI, "Dom Anny")
	if !wasDeleted(e, e.uid+1000) {
		t.Fatal("odpowiedź na pytanie powinna zniknąć")
	}
}

// Bot pokazuje samo imię; przy tym samym imieniu dodaje inicjał; panel dostaje pełne imię i nazwisko.
func TestShortNames(t *testing.T) {
	e, _ := soloEnv(t)
	if n := e.b.name(annaI); n != "Anna" {
		t.Fatalf("imię: %q", n)
	}
	if n := e.b.fullName(annaI); n != "Anna Kowalska" {
		t.Fatalf("pełne: %q", n)
	}
	e.b.cfg.Users[777] = "Anna Zielińska"
	if n := e.b.name(annaI); n != "Anna K." {
		t.Fatalf("inicjał: %q", n)
	}
	delete(e.b.cfg.Users, 777)
}

// Wpis automatyczny to dzień wolny.
func TestAutoEntryIsDayOff(t *testing.T) {
	e, st := soloEnv(t)
	e.b.addAutoSolo(st, "2026-12-10", annaI)
	en := st.Entries[len(st.Entries)-1]
	if en.Type != "off" || en.Status != "auto" || en.Delta != 0 {
		t.Fatalf("auto: %+v", en)
	}
}

// Panel „⋯ Więcej” to wiadomość tymczasowa: „Zamknij” ją kasuje.
func TestMorePanelClosed(t *testing.T) {
	e, _ := soloEnv(t)
	e.say(annaI, "⋯ Więcej")
	id := e.api.last().id
	e.clickLast(annaI, "✖ Zamknij")
	if !wasDeleted(e, id) {
		t.Fatal("zamknięty panel powinien zostać skasowany")
	}
}

// Wpisana ręcznie komenda znika po wykonaniu.
func TestTypedCommandDeleted(t *testing.T) {
	e, _ := soloEnv(t)
	e.say(annaI, "/lista_budow")
	if !wasDeleted(e, e.uid+1000) {
		t.Fatal("komenda powinna zostać skasowana po wykonaniu")
	}
}

// Wiadomość niosąca klawiaturę (/menu) nie jest kasowana — skasowana mogła zabrać klawiaturę; kasowana jest dopiero poprzednia.
func TestMenuMessageKept(t *testing.T) {
	e, _ := soloEnv(t)
	e.say(annaI, "/menu")
	first := e.api.last().id
	if wasDeleted(e, first) {
		t.Fatal("wiadomość z klawiaturą nie powinna zostać skasowana")
	}
	e.say(annaI, "/menu")
	if !wasDeleted(e, first) {
		t.Fatal("poprzednia wiadomość z klawiaturą powinna zostać skasowana po wysłaniu nowej")
	}
}

// Każda odpowiedź na komendę bez własnych przycisków ma „Zamknij”, który kasuje wiadomość.
func TestCommandReplyHasClose(t *testing.T) {
	e, _ := soloEnv(t)
	e.say(annaI, "/lista_budow")
	id := e.api.last().id
	e.clickLast(annaI, "✖ Zamknij")
	if !wasDeleted(e, id) {
		t.Fatal("lista budów powinna mieć działające „Zamknij”")
	}
}

// Dodanie budowy: pytanie o nazwę znika, odpowiedzią jest „Dodano budowę” z „Zamknij”.
func TestNewSiteReplacesPrompt(t *testing.T) {
	e, _ := soloEnv(t)
	e.say(annaI, "/nowa_budowa")
	pid := e.api.last().id
	e.say(annaI, "Testowa")
	if !wasDeleted(e, pid) {
		t.Fatal("pytanie o nazwę powinno zniknąć")
	}
	last := e.api.last()
	if !strings.Contains(last.text, "Dodano budowę: Testowa") {
		t.Fatalf("brak potwierdzenia: %q", last.text)
	}
	e.clickLast(annaI, "✖ Zamknij")
	if !wasDeleted(e, last.id) {
		t.Fatal("potwierdzenie powinno mieć działające „Zamknij”")
	}
}

// Czat prywatny administratora: odpowiedź na komendę ma „Zamknij”, który ją kasuje.
func TestPrivateReplyHasClose(t *testing.T) {
	e, _ := soloEnv(t)
	e.b.mu.Lock()
	e.b.handlePrivate(e.b.cfg.AdminID, "", "/id", "")
	e.b.mu.Unlock()
	last := e.api.last()
	kb, ok := last.markup.(tg.Inline)
	if !ok || len(kb) != 1 || kb[0][0].Data != "c" {
		t.Fatalf("brak przycisku Zamknij: %#v", last.markup)
	}
}

// /wybierz_osoby nie zmienia wyboru, dopóki administrator nie wskaże pierwszej osoby; „Anuluj” zostawia stan bez zmian.
func TestPickPeopleCancelKeepsChoice(t *testing.T) {
	e := newEnv(t)
	st := e.setup()
	e.say(admin, "/wybierz_osoby")
	if st.U1ID != annaI || st.U2ID != bartI {
		t.Fatal("samo wywołanie komendy nie może zerować wyboru")
	}
	e.clickLast(admin, "Zmień wybór")
	if st.U1ID != annaI || st.U2ID != bartI {
		t.Fatal("„Zmień wybór” nie może zerować wyboru przed wskazaniem osoby")
	}
	qid := e.api.last().id
	e.clickLast(admin, "Anuluj")
	if !wasDeleted(e, qid) || st.U1ID != annaI || st.U2ID != bartI {
		t.Fatal("anulowanie ma skasować pytanie i zostawić wybór")
	}
	e.say(admin, "/wybierz_osoby")
	e.clickLast(admin, "Zmień wybór")
	e.clickLast(admin, "Bartek")
	if st.U1ID != bartI || st.U2ID != 0 {
		t.Fatalf("nowy wybór: %d %d", st.U1ID, st.U2ID)
	}
}

// Osoba spoza pary dostaje odmowę po kliknięciu przycisku klawiatury, który jest tylko dla pary.
func TestOutsiderKeyboardRefusal(t *testing.T) {
	e := newEnv(t)
	e.setup()
	e.say(celiI, "/id")
	e.say(celiI, "➕ Dodaj wpis")
	if !strings.Contains(e.api.lastText(), "Tylko oznaczone osoby") {
		t.Fatalf("brak odmowy: %q", e.api.lastText())
	}
}

// /wyczysc_czat: administrator potwierdza, bot kasuje zapamiętane wiadomości; inni nie mogą.
func TestClearChat(t *testing.T) {
	e := newEnv(t)
	st := e.setup()
	e.say(annaI, "/bilans")
	old := e.api.last().id
	e.say(annaI, "/wyczysc_czat")
	if strings.Contains(e.api.lastText(), "Skasować") {
		t.Fatal("zwykła osoba nie czyści czatu")
	}
	e.say(admin, "/wyczysc_czat")
	if !strings.Contains(e.api.lastText(), "Skasować") {
		t.Fatalf("brak pytania: %q", e.api.lastText())
	}
	e.click(admin, "x:y", e.api.last().id)
	_ = st
	if !wasDeleted(e, old) {
		t.Fatal("zapamiętana wiadomość bota powinna zostać skasowana")
	}
	if !strings.Contains(e.api.lastText(), "Skasowano") {
		t.Fatalf("brak potwierdzenia: %q", e.api.lastText())
	}
}

// Stare pytanie bez ruchu znika po czasie, a krok się kończy: kolejna wiadomość nie jest odpowiedzią.
func TestStalePromptExpires(t *testing.T) {
	e, _ := soloEnv(t)
	e.say(annaI, "/nowa_budowa")
	pid := e.api.last().id
	e.b.mu.Lock()
	e.b.sweepPrompts()
	now := e.b.Now()
	e.b.Now = func() time.Time { return now.Add(promptTTL + time.Minute) }
	e.b.sweepPrompts()
	e.b.mu.Unlock()
	if !wasDeleted(e, pid) {
		t.Fatal("stare pytanie powinno zniknąć")
	}
	n := len(e.api.log)
	e.say(annaI, "idę na obiad")
	if len(e.api.log) != n {
		t.Fatalf("zwykła wiadomość nie może być odpowiedzią na wygasłe pytanie: %q", e.api.lastText())
	}
}
