package bot

import (
	"net/http"

	"brygadzista/internal/core"
)

// Notatnik w panelu: te same funkcje i limity co w bocie (core/notes.go). Zapis jest ogłaszany w grupie jednym wierszem
// i trafia do dziennika zmian, jak wpisy i wydarzenia.

type noteIn struct {
	GroupID int64  `json:"group_id"`
	ID      uint32 `json:"id"` // 0 = nowa notatka
	SiteID  uint16 `json:"site_id"`
	Text    string `json:"text"`
	Person  int64  `json:"person_id"` // autor (tylko przy nowej notatce)
}

func (b *Bot) apiPostNote(w http.ResponseWriter, r *http.Request) {
	var in noteIn
	if !readBody(w, r, &in) {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	st := b.inst[in.GroupID]
	if st == nil {
		fail(w, 404, "nieznana grupa")
		return
	}
	var n *core.Note
	if in.ID == 0 {
		var msg string
		if n, msg = st.AddNote(in.SiteID, in.Text, in.Person, b.Now()); n == nil {
			fail(w, 400, msg)
			return
		}
		b.send(st.GroupID, "🖥 Panel WWW — notatka "+b.noteLogLine(st, n), nil)
		b.audit("panel", 0, st.GroupID, "notatnik", "dodano: "+b.noteLogLine(st, n))
	} else {
		old := st.FindNote(in.ID)
		if old == nil {
			fail(w, 404, "nie ma takiej notatki")
			return
		}
		if msg := st.UpdateNote(in.ID, in.SiteID, in.Text, b.Now()); msg != "" {
			fail(w, 400, msg)
			return
		}
		n = st.FindNote(in.ID)
		b.send(st.GroupID, "🖥 Panel WWW — zmieniono notatkę "+b.noteLogLine(st, n), nil)
		b.audit("panel", 0, st.GroupID, "notatnik", "zmieniono: "+b.noteLogLine(st, n))
	}
	b.save(st)
	writeJSON(w, 200, map[string]any{"ok": true, "id": n.ID})
}

// apiNoteDone oznacza notatkę jako wykonaną albo cofa oznaczenie.
func (b *Bot) apiNoteDone(w http.ResponseWriter, r *http.Request) {
	var in struct {
		GroupID int64  `json:"group_id"`
		ID      uint32 `json:"id"`
		Done    bool   `json:"done"`
		Person  int64  `json:"person_id"` // kto oznacza (0 = nie podano)
	}
	if !readBody(w, r, &in) {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	st := b.inst[in.GroupID]
	if st == nil {
		fail(w, 404, "nieznana grupa")
		return
	}
	if in.Person != 0 && !st.KnowsPerson(in.Person) {
		fail(w, 400, "nieznana osoba")
		return
	}
	if msg := st.SetNoteDone(in.ID, in.Done, in.Person, b.Now()); msg != "" {
		fail(w, 404, msg)
		return
	}
	n := st.FindNote(in.ID)
	act := "wykonano"
	if !in.Done {
		act = "cofnięto wykonanie"
	}
	b.save(st)
	b.send(st.GroupID, "🖥 Panel WWW — "+act+" notatki "+b.noteLogLine(st, n), nil)
	b.audit("panel", 0, st.GroupID, "notatnik", act+": "+b.noteLogLine(st, n))
	writeJSON(w, 200, map[string]any{"ok": true})
}

func (b *Bot) apiDeleteNote(w http.ResponseWriter, r *http.Request) {
	var in struct {
		GroupID int64  `json:"group_id"`
		ID      uint32 `json:"id"`
	}
	if !readBody(w, r, &in) {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	st := b.inst[in.GroupID]
	if st == nil {
		fail(w, 404, "nieznana grupa")
		return
	}
	n := st.FindNote(in.ID)
	if n == nil {
		fail(w, 404, "nie ma takiej notatki")
		return
	}
	line := b.noteLogLine(st, n)
	st.DeleteNote(in.ID)
	b.save(st)
	b.send(st.GroupID, "🖥 Panel WWW — usunięto notatkę "+line, nil)
	b.audit("panel", 0, st.GroupID, "notatnik", "usunięto: "+line)
	writeJSON(w, 200, map[string]any{"ok": true})
}
