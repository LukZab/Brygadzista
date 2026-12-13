package bot

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"brygadzista/internal/core"
	"brygadzista/web"
)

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
	mux.Handle("GET /app.css", webAsset("app.css", "text/css; charset=utf-8"))
	mux.Handle("GET /app.js", webAsset("app.js", "text/javascript; charset=utf-8"))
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

// webAsset — pliki panelu wbudowane w program (aktualizują się razem z binarką).
func webAsset(name, mime string) http.Handler {
	data, err := web.Files.ReadFile(name)
	if err != nil {
		panic(err)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", mime)
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(data)
	})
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
