package bot

import (
	"testing"
	"time"
)

func wasDeleted(e *env, mid int64) bool {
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
