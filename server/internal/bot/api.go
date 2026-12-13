package bot

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"brygadzista/internal/core"
)

var dateRe = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]any{"ok": false, "err": msg})
}

// Handler zwraca obsługę HTTP panelu WWW (API zgodne z firmware ESP32).
func (b *Bot) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/", b.serveIndex)
	mux.HandleFunc("GET /api/state", b.apiState)
	mux.HandleFunc("GET /api/avatar", b.apiAvatar)
	mux.HandleFunc("POST /api/refresh", func(w http.ResponseWriter, r *http.Request) {
		go b.RefreshAll()
		writeJSON(w, 200, map[string]any{"ok": true})
	})
	mux.HandleFunc("POST /api/config", b.apiPostConfig)
	mux.HandleFunc("GET /api/holidays", apiHolidays)
	mux.HandleFunc("GET /api/charts", b.apiCharts)
	mux.HandleFunc("POST /api/token/reveal", b.apiRevealToken)
	mux.HandleFunc("POST /api/admin/change", b.apiChangeAdmin)
	mux.HandleFunc("GET /api/audit.csv", b.apiAuditExport)
	mux.HandleFunc("POST /api/entry", b.apiPostEntry)
	mux.HandleFunc("POST /api/entry/delete", b.apiDeleteEntry)
	mux.HandleFunc("POST /api/site", b.apiPostSite)
	mux.HandleFunc("POST /api/site/delete", b.apiDeleteSite)
	mux.HandleFunc("GET /api/export.csv", b.apiExportCSV)
	mux.HandleFunc("GET /api/backup.zip", b.apiBackupZip)
	mux.HandleFunc("GET /api/audit", b.apiAudit)
	mux.HandleFunc("POST /api/config/restore", b.apiRestoreConfig)
	mux.HandleFunc("POST /api/restore", b.apiRestoreInstance)
	mux.HandleFunc("GET /api/diag", b.apiDiag)
	mux.HandleFunc("GET /api/backup/status", b.apiBackupStatus)
	mux.HandleFunc("POST /api/backup/config", b.apiBackupConfig)
	mux.HandleFunc("POST /api/backup/run", b.apiBackupRun)
	mux.HandleFunc("GET /api/backup/file", b.apiBackupFile)
	mux.HandleFunc("GET /api/system/update", b.apiUpdateState)
	mux.HandleFunc("POST /api/system/update/check", b.apiUpdateCheck)
	mux.HandleFunc("POST /api/system/update/apply", b.apiUpdateApply)
	mux.HandleFunc("POST /api/system/restart", b.apiRestart)
	return mux
}

func (b *Bot) serveIndex(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" && r.URL.Path != "/index.html" {
		http.NotFound(w, r)
		return
	}
	data, err := os.ReadFile(b.WebIndex)
	if err != nil {
		http.Error(w, "Brak pliku panelu WWW: "+b.WebIndex, 500)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(data)
}

func localIPs() string {
	var ips []string
	addrs, _ := net.InterfaceAddrs()
	for _, a := range addrs {
		if ipn, ok := a.(*net.IPNet); ok && !ipn.IP.IsLoopback() && ipn.IP.To4() != nil {
			ips = append(ips, ipn.IP.String())
		}
	}
	return strings.Join(ips, ", ")
}

// instanceView — instancja w formacie oczekiwanym przez panel (puste tablice zamiast null).
func instanceView(st *core.Instance) map[string]any {
	members := st.Members
	if members == nil {
		members = []int64{}
	}
	entries := st.Entries
	if entries == nil {
		entries = []core.Entry{}
	}
	daysOff := st.DaysOff
	if daysOff == nil {
		daysOff = []string{}
	}
	sites := st.Sites
	if sites == nil {
		sites = []core.Site{}
	}
	return map[string]any{
		"group_id": st.GroupID, "name": st.Name, "u1_id": st.U1ID, "u2_id": st.U2ID, "members": members,
		"active_days_mask": st.ActiveDaysMask, "prompt_time": st.PromptTime, "balance": st.Balance,
		"cycle_start_date": st.CycleStartDate, "initial_balance": st.InitialBalance,
		"crew_on": st.CrewOn, "crew_on_u1": st.CrewAsks(st.U1ID), "crew_on_u2": st.CrewAsks(st.U2ID), "crew_def_u1": st.CrewDefU1, "crew_def_u2": st.CrewDefU2,
		"ask_on_holidays": st.AskOnHolidays, "days_off": daysOff, "balance_alert": st.BalanceAlert, "monthly_on": !st.MonthlyOff,
		"sites": sites, "entries": entries,
	}
}

// maskToken zwraca podpowiedź tokenu bez ujawniania go (np. „••••ab12”); pusty token → „”.
func maskToken(t string) string {
	if len(t) < 8 {
		return ""
	}
	return "••••" + t[len(t)-4:]
}

// apiState zwraca stan panelu. ?part=data — tylko dane (grupy, osoby, instancje; z ETag, więc niezmieniony stan to 304),
// ?part=diag — tylko lekka diagnostyka do odpytywania; bez parametru — całość.
func (b *Bot) apiState(w http.ResponseWriter, r *http.Request) {
	b.mu.Lock()
	defer b.mu.Unlock()
	part := r.URL.Query().Get("part")
	groups := []map[string]any{}
	gids := make([]int64, 0, len(b.cfg.Groups))
	for g := range b.cfg.Groups {
		gids = append(gids, g)
	}
	sort.Slice(gids, func(i, j int) bool { return gids[i] < gids[j] })
	for _, g := range gids {
		groups = append(groups, map[string]any{"id": g, "title": b.cfg.Groups[g]})
	}
	uids := make([]int64, 0, len(b.cfg.Users))
	for u := range b.cfg.Users {
		uids = append(uids, u)
	}
	sort.Slice(uids, func(i, j int) bool { return uids[i] < uids[j] })
	users := []map[string]any{}
	for i, u := range uids {
		users = append(users, map[string]any{"slot": "user" + strconv.Itoa(i+1), "user_id": u, "label": "", "tg_name": b.cfg.Users[u]})
	}
	insts := []map[string]any{}
	for _, st := range b.sortedInstances() {
		insts = append(insts, instanceView(st))
	}
	for len(insts) < 3 || (len(insts) < MaxInstances && insts[len(insts)-1]["group_id"].(int64) != 0) {
		insts = append(insts, instanceView(core.NewInstance(0)))
	}
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	okAgo := -1
	if !b.lastOK.IsZero() {
		okAgo = int(time.Since(b.lastOK).Seconds())
	}
	diag := map[string]any{
		"platform": "server", "ip": localIPs(), "mode": "Serwer (Alpine/LXC)", "free_heap": ms.HeapAlloc,
		"ntp_time": b.Now().Format("2006-01-02 15:04:05"), "uptime_s": int(time.Since(b.started).Seconds()),
		"fw": b.Version, "tg_bot": b.botUsername, "tg_bot_id": b.botID, "tg_ok_ago_s": okAgo, "tg_sees_all": b.botSeesAll,
	}
	if b.cfg.AdminID == 0 {
		diag["pair_code"] = b.pairCode
	}
	out := map[string]any{"admin_id": b.cfg.AdminID, "tg_token_hint": maskToken(b.cfg.TgToken)}
	switch part {
	case "diag":
		out["diag"] = diag
	case "data":
		out["groups"], out["users"], out["instances"] = groups, users, insts
		body, err := json.Marshal(out)
		if err != nil {
			fail(w, 500, "błąd serializacji")
			return
		}
		sum := sha256.Sum256(body)
		etag := `"` + hex.EncodeToString(sum[:8]) + `"`
		w.Header().Set("ETag", etag)
		w.Header().Set("Cache-Control", "no-cache")
		if r.Header.Get("If-None-Match") == etag {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_, _ = w.Write(body)
		return
	default:
		out["groups"], out["diag"], out["users"], out["instances"] = groups, diag, users, insts
	}
	writeJSON(w, 200, out)
}

// apiCharts — agregaty do wykresów: ?group_id=&bucket=week|month&from=&to= (daty RRRR-MM-DD, puste = bez granicy).
func (b *Bot) apiCharts(w http.ResponseWriter, r *http.Request) {
	gid, err := strconv.ParseInt(r.URL.Query().Get("group_id"), 10, 64)
	if err != nil {
		fail(w, 400, "brak group_id")
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	st := b.inst[gid]
	if st == nil {
		fail(w, 404, "nieznana instancja")
		return
	}
	from, to := r.URL.Query().Get("from"), r.URL.Query().Get("to")
	for _, d := range []string{from, to} {
		if d != "" {
			if _, err := time.Parse("2006-01-02", d); err != nil {
				fail(w, 400, "data w formacie RRRR-MM-DD")
				return
			}
		}
	}
	writeJSON(w, 200, core.BuildCharts(st, from, to, r.URL.Query().Get("bucket")))
}

func (b *Bot) apiAvatar(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.URL.Query().Get("id"), 10, 64)
	if b.Avatars == nil {
		http.NotFound(w, r)
		return
	}
	data, ok := b.Avatars.Read(id)
	if !ok {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "max-age=3600")
	_, _ = w.Write(data)
}

func readBody(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(io.LimitReader(r.Body, 8<<20)).Decode(v); err != nil {
		fail(w, 400, "niepoprawny JSON")
		return false
	}
	return true
}

type instCfg struct {
	GroupID        int64     `json:"group_id"`
	U1ID           int64     `json:"u1_id"`
	U2ID           int64     `json:"u2_id"`
	PromptTime     string    `json:"prompt_time"`
	ActiveDays     []int     `json:"active_days"`
	ActiveDaysMask *int      `json:"active_days_mask"`
	InitialBalance *int      `json:"initial_balance"`
	CrewOn         *bool     `json:"crew_on"`
	CrewOnU1       *bool     `json:"crew_on_u1"`
	CrewOnU2       *bool     `json:"crew_on_u2"`
	CrewDefU1      *int      `json:"crew_def_u1"`
	CrewDefU2      *int      `json:"crew_def_u2"`
	AskOnHolidays  *bool     `json:"ask_on_holidays"`
	DaysOff        *[]string `json:"days_off"`
	BalanceAlert   *int      `json:"balance_alert"`
	MonthlyOn      *bool     `json:"monthly_on"`
}

func (b *Bot) apiPostConfig(w http.ResponseWriter, r *http.Request) {
	var body struct {
		TgToken   string     `json:"tg_token"`
		Instances *[]instCfg `json:"instances"`
	}
	if !readBody(w, r, &body) {
		return
	}
	b.mu.Lock()
	restart := false
	if t := strings.TrimSpace(body.TgToken); t != "" && t != b.cfg.TgToken {
		b.cfg.TgToken = t
		b.saveCfg()
		restart = true
	}
	if body.Instances != nil {
		keep := map[int64]bool{}
		for _, ic := range *body.Instances {
			if ic.GroupID == 0 {
				continue
			}
			keep[ic.GroupID] = true
			st := b.inst[ic.GroupID]
			if st == nil {
				title, known := b.cfg.Groups[ic.GroupID]
				if !known || len(b.inst) >= MaxInstances {
					continue
				}
				st = b.adoptGroup(ic.GroupID, title)
			}
			prevInitial := st.InitialBalance
			prevSnap := b.cfgFields(st)
			st.U1ID, st.U2ID = ic.U1ID, ic.U2ID
			if st.U2ID == st.U1ID {
				st.U2ID = 0
			}
			if ic.PromptTime != "" {
				st.PromptTime = ic.PromptTime
			}
			if ic.ActiveDays != nil {
				var mask uint8
				for _, d := range ic.ActiveDays {
					if d >= 1 && d <= 7 {
						mask |= 1 << uint(d)
					}
				}
				st.ActiveDaysMask = mask
			} else if ic.ActiveDaysMask != nil {
				st.ActiveDaysMask = uint8(*ic.ActiveDaysMask)
			}
			if ic.InitialBalance != nil {
				st.InitialBalance = max(-999, min(999, *ic.InitialBalance))
			}
			if ic.CrewOn != nil {
				st.CrewOn = *ic.CrewOn
				st.CrewSkipU1, st.CrewSkipU2 = false, false
			}
			if ic.CrewOnU1 != nil || ic.CrewOnU2 != nil {
				on1, on2 := st.CrewAsks(st.U1ID), st.CrewAsks(st.U2ID)
				if ic.CrewOnU1 != nil {
					on1 = *ic.CrewOnU1
				}
				if ic.CrewOnU2 != nil {
					on2 = *ic.CrewOnU2
				}
				st.CrewOn, st.CrewSkipU1, st.CrewSkipU2 = on1 || on2, !on1, !on2
			}
			if ic.CrewDefU1 != nil {
				st.CrewDefU1 = uint8(max(0, min(core.MaxCrew, *ic.CrewDefU1)))
			}
			if ic.CrewDefU2 != nil {
				st.CrewDefU2 = uint8(max(0, min(core.MaxCrew, *ic.CrewDefU2)))
			}
			if ic.AskOnHolidays != nil {
				st.AskOnHolidays = *ic.AskOnHolidays
			}
			if ic.DaysOff != nil {
				st.DaysOff = core.NormalizeDaysOff(*ic.DaysOff)
				if len(st.DaysOff) > 400 {
					st.DaysOff = st.DaysOff[len(st.DaysOff)-400:]
				}
			}
			if ic.MonthlyOn != nil {
				st.MonthlyOff = !*ic.MonthlyOn
			}
			if ic.BalanceAlert != nil {
				st.BalanceAlert = max(0, min(999, *ic.BalanceAlert))
				st.AlertSent = false
			}
			b.recalc(st)
			b.save(st)
			if diff := core.DiffFields(prevSnap, b.cfgFields(st)); diff != "" {
				b.audit("panel", 0, st.GroupID, "ustawienia", diff)
			}
			if st.InitialBalance != prevInitial {
				b.send(st.GroupID, fmt.Sprintf("🖥 Panel WWW — ustawiono bilans początkowy: %d.\nBilans: %s", st.InitialBalance, b.balanceText(st)), nil)
			}
		}
		for g := range b.inst {
			if !keep[g] {
				b.audit("panel", 0, g, "usunięcie instancji", b.inst[g].Name)
				delete(b.inst, g)
				_ = b.store.DeleteInstance(g)
			}
		}
	}
	cb := b.OnTokenChange
	b.mu.Unlock()
	if restart && cb != nil {
		cb(body.TgToken)
	}
	writeJSON(w, 200, map[string]any{"ok": true, "restarting": restart && cb != nil})
}

type entryIn struct {
	ID       string `json:"id"`
	Date     string `json:"date"`
	Type     string `json:"type"`
	Status   string `json:"status"`
	ActorID  *int64 `json:"actor_id"`
	TargetID int64  `json:"target_id"`
	Note     string `json:"note"`
	SiteID   uint16 `json:"site_id"`
	NewSite  string `json:"new_site"`
	// NewSiteShared — nowa budowa (new_site) ma być wspólna (wpis jednej osoby na budowie wspólnej).
	NewSiteShared bool `json:"new_site_shared"`
	Crew          int  `json:"crew"`
	CrewHost      int  `json:"crew_host"`
	Days          int  `json:"days"` // tylko dla rozliczenia częściowego (partial)
}

func (b *Bot) apiPostEntry(w http.ResponseWriter, r *http.Request) {
	var body struct {
		GroupID int64   `json:"group_id"`
		Entry   entryIn `json:"entry"`
	}
	if !readBody(w, r, &body) {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	st := b.inst[body.GroupID]
	if st == nil {
		fail(w, 404, "nieznany group_id")
		return
	}
	in := body.Entry
	if in.Date == "" {
		in.Date = b.today()
	}
	if !dateRe.MatchString(in.Date) {
		fail(w, 400, "niepoprawna data")
		return
	}
	if in.Type == "" {
		in.Type = core.TypeSolo
	}
	switch in.Type {
	case core.TypeTogether, core.TypeAlone, core.TypeSolo, core.TypeSettlement:
	case core.TypeJoint:
		in.TargetID = 0
	case core.TypePartial: // „Rozlicz X dni” — jak /rozlicz X w bocie
		if old := st.FindEntry(in.ID); old != nil && old.Type == core.TypePartial {
			if in.Days == 0 {
				in.Days = old.Days
			}
			if in.Days < 1 || in.Days > 3660 {
				fail(w, 400, "liczba dni do rozliczenia musi być od 1 do 3660")
				return
			}
			break
		}
		lim := st.Balance
		if lim < 0 {
			lim = -lim
		}
		if lim == 0 {
			fail(w, 400, "bilans wynosi 0 — nie ma czego rozliczać")
			return
		}
		if in.Days < 1 || in.Days > lim {
			fail(w, 400, fmt.Sprintf("liczba dni do rozliczenia musi być od 1 do %d", lim))
			return
		}
	default:
		fail(w, 400, "nieznany typ wpisu")
		return
	}
	special := in.Type == core.TypeSettlement || in.Type == core.TypePartial
	if in.Status == "" {
		in.Status = core.StatusActive
	}
	if in.Status != core.StatusActive && in.Status != core.StatusAuto && in.Status != core.StatusCancelled {
		fail(w, 400, "nieznany status")
		return
	}
	actor := st.U1ID
	if in.ActorID != nil {
		actor = *in.ActorID
	}
	if in.Status == core.StatusActive && !special {
		if c := core.EntryConflict(st, in.Date, in.Type, actor, in.ID, b.name); c != "" {
			fail(w, 409, c)
			return
		}
	}
	crew := uint8(max(0, min(core.MaxCrew, in.Crew)))
	crewHost := uint8(max(0, min(core.MaxCrew, in.CrewHost)))
	if special {
		crew, crewHost = 0, 0
	}
	if !core.IsJointDay(in.Type) {
		crewHost = 0
	}
	if !special && in.Status != core.StatusCancelled {
		if old := st.FindEntry(in.ID); old == nil || old.Date != in.Date {
			if ls := core.LastSettlementDate(st); ls != "" && in.Date < ls {
				fail(w, 400, "data wpisu jest sprzed ostatniego rozliczenia ("+ls+")")
				return
			}
		}
	}
	note := strings.TrimSpace(in.Note)
	var siteID uint16
	if !special {
		v := core.SiteViewForEntry(in.Type, actor, in.TargetID)
		var site *core.Site
		switch {
		case strings.TrimSpace(in.NewSite) != "" && in.NewSiteShared:
			site = st.GetOrCreateSharedSite(actor, in.NewSite)
		case strings.TrimSpace(in.NewSite) != "":
			site = st.GetOrCreateSiteIn(v, in.NewSite)
		case in.SiteID != 0:
			site = st.FindSite(in.SiteID)
		case note != "":
			site = st.GetOrCreateSiteIn(v, note)
		}
		if in.Type == core.TypeJoint && in.Status != core.StatusCancelled && (site == nil || !site.Shared) {
			fail(w, 409, "wpis „wspólna budowa” wymaga budowy wspólnej")
			return
		}
		if site != nil {
			note = site.Name
			siteID = site.ID
			st.TouchSite(site)
		}
	}

	target := st.FindEntry(in.ID)
	isNew := target == nil
	var curID string
	wasSettlement := target != nil && target.Type == core.TypeSettlement && target.Status != core.StatusCancelled
	var beforeDesc, beforeStatus string
	if in.Type == core.TypePartial {
		if target != nil && target.Type == core.TypePartial { // strony i opis zostają jak przy utworzeniu
			actor, in.TargetID, note = target.ActorID, target.TargetID, target.Note
		} else { // nowe: odrabia dłużnik na rzecz drugiej osoby (bilans > 0 ⇒ osoba 1 ma do odpracowania)
			actor, in.TargetID = st.U1ID, st.U2ID
			if st.Balance < 0 {
				actor, in.TargetID = st.U2ID, st.U1ID
			}
			if note == "" {
				note = "Rozliczenie częściowe z panelu WWW"
			}
		}
	}
	days := 0
	if in.Type == core.TypePartial {
		days = in.Days
	}
	if target != nil {
		beforeDesc, beforeStatus = b.entryDesc(target, st), target.Status
		curID = target.ID
		target.Date, target.Type, target.Status = in.Date, in.Type, in.Status
		target.ActorID, target.TargetID, target.Note, target.SiteID = actor, in.TargetID, note, siteID
		target.Crew, target.CrewHost, target.Days = crew, crewHost, days
		if in.Status != core.StatusAuto {
			target.AutoPending = false
		}
	} else {
		id := in.ID
		if id == "" {
			id = core.NewEntryID(b.Now(), actor)
		}
		st.Entries = append(st.Entries, core.Entry{ID: id, Date: in.Date, Time: b.Now().Format("15:04"), Type: in.Type, Status: in.Status,
			ActorID: actor, TargetID: in.TargetID, Note: note, SiteID: siteID, Crew: crew, CrewHost: crewHost, Days: days, AutoPending: in.Status == core.StatusAuto})
		curID = st.Entries[len(st.Entries)-1].ID
	}
	b.recalc(st)
	if in.Type == core.TypeSettlement && in.Status != core.StatusCancelled && !wasSettlement {
		b.send(st.GroupID, "⚖️ W panelu WWW zapisano rozliczenie bilansu ("+in.Date+").\nBilans: "+b.balanceText(st)+"\nNowy cykl liczymy od "+st.CycleStartDate+".", nil)
		b.audit("panel", 0, st.GroupID, "rozliczenie", in.Date+", bilans po: "+b.balanceText(st))
	} else {
		cur := st.FindEntry(curID)
		var msg string
		switch {
		case isNew:
			msg = "🖥 Panel WWW — dodano wpis (" + in.Date + "): " + b.entryDesc(cur, st)
		case in.Status == core.StatusCancelled && beforeStatus != core.StatusCancelled:
			msg = "🖥 Panel WWW — cofnięto wpis (" + in.Date + "): " + beforeDesc
		default:
			msg = "🖥 Panel WWW — zmieniono wpis (" + in.Date + "): " + b.entryDesc(cur, st) + "\nByło: " + beforeDesc
		}
		b.send(st.GroupID, msg+"\nBilans: "+b.balanceText(st), nil)
		b.audit("panel", 0, st.GroupID, "wpis", strings.TrimPrefix(msg, "🖥 Panel WWW — ")+" | bilans: "+b.balanceText(st))
	}
	b.save(st)
	writeJSON(w, 200, map[string]any{"ok": true, "balance": st.Balance})
}

func (b *Bot) apiDeleteEntry(w http.ResponseWriter, r *http.Request) {
	var body struct {
		GroupID int64  `json:"group_id"`
		ID      string `json:"id"`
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
	if body.ID == "" {
		fail(w, 400, "brak id wpisu")
		return
	}
	for i := range st.Entries {
		if st.Entries[i].ID != body.ID {
			continue
		}
		e := st.Entries[i]
		desc := b.entryDesc(&e, st)
		st.Entries = append(st.Entries[:i], st.Entries[i+1:]...)
		b.recalc(st)
		if e.Status != core.StatusCancelled {
			b.send(st.GroupID, "🖥 Panel WWW — usunięto wpis ("+e.Date+"): "+desc+"\nBilans: "+b.balanceText(st), nil)
		}
		b.audit("panel", 0, st.GroupID, "usunięcie wpisu", e.Date+": "+desc)
		b.save(st)
		writeJSON(w, 200, map[string]any{"ok": true, "balance": st.Balance, "cycle_start_date": st.CycleStartDate})
		return
	}
	fail(w, 404, "nie znaleziono wpisu")
}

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

// cfgFields — ustawienia instancji w czytelnej postaci (do dziennika zmian).
func (b *Bot) cfgFields(st *core.Instance) []core.Field {
	nm := func(id int64) string {
		if id == 0 {
			return ""
		}
		return b.name(id)
	}
	return core.SettingsFields(nm(st.U1ID), nm(st.U2ID), st.PromptTime, st.ActiveDaysMask, st.InitialBalance,
		st.CrewAsks(st.U1ID), st.CrewAsks(st.U2ID), st.CrewDefU1, st.CrewDefU2, st.AskOnHolidays, st.DaysOff, st.BalanceAlert, !st.MonthlyOff)
}
