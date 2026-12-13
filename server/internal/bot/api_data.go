package bot

// Budowy, eksport, kopie i przywracanie.

import (
	"fmt"
	"io"
	"net/http"
	"strconv"

	"brygadzista/internal/core"
)

func (b *Bot) apiPostSite(w http.ResponseWriter, r *http.Request) {
	var body struct {
		GroupID int64  `json:"group_id"`
		ID      uint16 `json:"id"`
		Name    string `json:"name"`
		OwnerID int64  `json:"owner_id"`
		Shared  *bool  `json:"shared"` // nil = bez zmiany; true = wspólna; false = prywatna osoby owner_id
	}
	if !readBody(w, r, &body) {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	st := b.inst[body.GroupID]
	if st == nil {
		fail(w, 404, "nieznana instancja")
		return
	}
	name := core.TruncateName(body.Name, 60)
	if name == "" {
		fail(w, 400, "pusta nazwa")
		return
	}
	if body.ID != 0 {
		s := st.FindSite(body.ID)
		if s == nil {
			fail(w, 404, "nie ma takiej budowy")
			return
		}
		moved := body.Shared != nil && (*body.Shared != s.Shared || (!*body.Shared && body.OwnerID != 0 && body.OwnerID != s.OwnerID))
		if moved {
			owner := body.OwnerID
			if owner == 0 {
				owner = s.OwnerID
			}
			if msg := st.MoveSite(s.ID, owner, *body.Shared); msg != "" {
				fail(w, 409, msg)
				return
			}
			where := "wspólne"
			if !s.Shared {
				where = b.name(s.OwnerID)
			}
			b.audit("panel", 0, st.GroupID, "przeniesienie budowy", s.Name+" → "+where)
		}
		s.Name, s.Norm = name, core.NormalizeName(name)
		for i := range st.Entries {
			if st.Entries[i].SiteID == body.ID {
				st.Entries[i].Note = name
			}
		}
	} else {
		shared := body.Shared != nil && *body.Shared
		if !shared && body.OwnerID != st.U1ID && body.OwnerID != st.U2ID {
			fail(w, 400, "wskaż właściciela")
			return
		}
		var s *core.Site
		if shared {
			creator := body.OwnerID
			if !st.IsParticipant(creator) {
				creator = st.U1ID
			}
			s = st.GetOrCreateSharedSite(creator, name)
		} else {
			s = st.GetOrCreateSite(body.OwnerID, name)
		}
		if s == nil {
			fail(w, 400, "limit budów, pusta nazwa albo brak osób rozliczanych")
			return
		}
	}
	b.save(st)
	writeJSON(w, 200, map[string]any{"ok": true})
}

func (b *Bot) apiDeleteSite(w http.ResponseWriter, r *http.Request) {
	var body struct {
		GroupID int64  `json:"group_id"`
		ID      uint16 `json:"id"`
	}
	if !readBody(w, r, &body) {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	st := b.inst[body.GroupID]
	if st == nil {
		fail(w, 404, "nieznana instancja")
		return
	}
	for _, e := range st.Entries {
		if e.SiteID == body.ID && e.Status != core.StatusCancelled {
			fail(w, 409, "budowa ma wpisy")
			return
		}
	}
	for i := range st.Sites {
		if st.Sites[i].ID == body.ID {
			st.Sites = append(st.Sites[:i], st.Sites[i+1:]...)
			break
		}
	}
	b.save(st)
	writeJSON(w, 200, map[string]any{"ok": true})
}

func (b *Bot) apiExportCSV(w http.ResponseWriter, r *http.Request) {
	gid, err := strconv.ParseInt(r.URL.Query().Get("group_id"), 10, 64)
	if err != nil {
		http.Error(w, "Brak parametru group_id", 400)
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	st := b.inst[gid]
	if st == nil {
		http.Error(w, "Nieznana instancja", 404)
		return
	}
	cutoff := ""
	if d, _ := strconv.Atoi(r.URL.Query().Get("days")); d > 0 {
		cutoff = b.Now().AddDate(0, 0, -d).Format("2006-01-02")
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="brygadzista_%d.csv"`, gid))
	_, _ = io.WriteString(w, b.csvReport(st, cutoff, "cały okres"))
}

// apiBackupZip — pełny backup: config.json + inst_<gid>.json + backup_info.json (ZIP bez kompresji).
func (b *Bot) apiBackupZip(w http.ResponseWriter, r *http.Request) {
	data, name := b.buildBackupZip()
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	_, _ = w.Write(data)
}

func (b *Bot) apiRestoreConfig(w http.ResponseWriter, r *http.Request) {
	var in Config
	if !readBody(w, r, &in) {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if in.Users != nil {
		b.cfg.Users = in.Users
	}
	if in.Groups != nil {
		b.cfg.Groups = in.Groups
	}
	if in.AdminID != 0 {
		b.cfg.AdminID = in.AdminID
	}
	b.saveCfg()
	b.audit("panel", 0, 0, "przywrócenie konfiguracji", "z pliku ZIP")
	writeJSON(w, 200, map[string]any{"ok": true, "restarting": false})
}

func (b *Bot) apiRestoreInstance(w http.ResponseWriter, r *http.Request) {
	gid, err := strconv.ParseInt(r.URL.Query().Get("group_id"), 10, 64)
	if err != nil || gid == 0 {
		fail(w, 400, "brak group_id")
		return
	}
	in := core.NewInstance(gid)
	if !readBody(w, r, in) {
		return
	}
	in.GroupID = gid
	b.mu.Lock()
	defer b.mu.Unlock()
	if in.Name == "" {
		in.Name = b.cfg.Groups[gid]
	}
	b.recalc(in)
	b.inst[gid] = in
	b.save(in)
	b.audit("panel", 0, gid, "przywrócenie instancji", strconv.Itoa(len(in.Entries))+" wpisów z pliku ZIP")
	writeJSON(w, 200, map[string]any{"ok": true})
}
