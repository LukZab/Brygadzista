    const DAY_LABELS = [
      { d: 1, name: "Pn" },
      { d: 2, name: "Wt" },
      { d: 3, name: "Śr" },
      { d: 4, name: "Cz" },
      { d: 5, name: "Pt" },
      { d: 6, name: "So" },
      { d: 7, name: "Nd" }
    ];

    let appState = {
      admin_id: 0,
      users: Array.from({ length: 12 }, (_, i) => ({ slot: `user${i + 1}`, user_id: 0, label: "" })),
      diag: { ip: "-", mode: "-", free_heap: 0, ntp_time: "-" },
      instances: [
        { group_id: 0, u1_id: 0, u2_id: 0, active_days_mask: 0b00111110, prompt_time: "20:00", balance: 0, cycle_start_date: "-", entries: [] },
        { group_id: 0, u1_id: 0, u2_id: 0, active_days_mask: 0b00111110, prompt_time: "20:00", balance: 0, cycle_start_date: "-", entries: [] },
        { group_id: 0, u1_id: 0, u2_id: 0, active_days_mask: 0b00111110, prompt_time: "20:00", balance: 0, cycle_start_date: "-", entries: [] }
      ]
    };

    let currentYear = new Date().getFullYear();
    let currentMonth = new Date().getMonth();
    let selectedDateStr = formatDateYMD(new Date());
    let diagTimerId = null;

    function formatDateYMD(dt) {
      const y = dt.getFullYear();
      const m = String(dt.getMonth() + 1).padStart(2, "0");
      const d = String(dt.getDate()).padStart(2, "0");
      return `${y}-${m}-${d}`;
    }

    function escapeHtml(str) {
      return String(str ?? "")
        .replace(/&/g, "&amp;")
        .replace(/</g, "&lt;")
        .replace(/>/g, "&gt;")
        .replace(/"/g, "&quot;");
    }

    function showToast(msg) {
      const el = document.getElementById("toast");
      el.textContent = msg;
      el.classList.remove("hidden");
      clearTimeout(showToast._t);
      showToast._t = setTimeout(() => el.classList.add("hidden"), 3200);
    }

    function ensureSixUsers(rawUsers) {
      const arr = Array.isArray(rawUsers) ? rawUsers : [];
      return Array.from({ length: 12 }, (_, i) => {
        const u = arr[i] || {};
        return {
          slot: `user${i + 1}`,
          user_id: u.user_id !== undefined && u.user_id !== null ? Number(u.user_id) : 0,
          label: u.label ? String(u.label) : "",
          tg_name: u.tg_name ? String(u.tg_name) : ""
        };
      });
    }

    function userLabelById(uid) {
      const num = Number(uid || 0);
      if (!num) return "-";
      const found = (appState.users || []).find((u) => Number(u.user_id) === num);
      const nm = found ? (found.label || found.tg_name) : ""; return nm || `ID ${num}`;
    }

    function getActiveInstance() {
      const sel = document.getElementById("instanceSelect");
      const targetGid = sel ? Number(sel.value) : 0;
      const list = appState.instances || [];
      return list.find((x) => Number(x.group_id) === targetGid) || list.find((x) => Number(x.group_id) !== 0) || list[0];
    }

    // Jedno miejsce pobierania stanu: part = "data" (dane, z ETag), "diag" (lekka diagnostyka) albo pusty (całość).
    async function loadState(part, opts) {
      const res = await fetch("/api/state" + (part ? "?part=" + part : ""), opts);
      if (!res.ok) throw new Error("state " + res.status);
      appState = { ...appState, ...(await res.json()) };
      return appState;
    }

    function switchTab(tab) {
      for (const t of ["calendar", "sites", "stats", "config", "system"]) {
        const view = document.getElementById("view" + t.charAt(0).toUpperCase() + t.slice(1));
        const btn = document.getElementById("tab" + t.charAt(0).toUpperCase() + t.slice(1));
        if (view) view.classList.toggle("hidden", tab !== t);
        if (btn) btn.classList.toggle("active", tab === t);
      }

      if (tab === "config" || tab === "system") {
        renderConfigForm();
      }
      if (tab === "system") {
        refreshDiagnostics(true);
        loadDiag(true);
        loadAudit(true);
        startDiagnosticsAutoRefresh();
      } else {
        stopDiagnosticsAutoRefresh();
      }
      const bar = document.getElementById("instBar");
      if (bar) bar.classList.toggle("hidden", tab === "config" || tab === "system");
      const fab = document.getElementById("fab");
      if (fab) fab.classList.toggle("hidden", tab === "config" || tab === "system");
      if (tab === "calendar") renderAll();
      if (tab === "sites") renderSitesCard();
      if (tab === "stats") { renderStats(); renderCharts(); }
    }

    function isConfigTabVisible() {
      const sec = document.getElementById("viewSystem");
      return sec && !sec.classList.contains("hidden");
    }

    let tokenHideTimer = null;

    async function fetchToken() {
      const { res, data } = await postJson("/api/token/reveal");
      return res.ok ? (data.token || "") : "";
    }

    function hideToken() {
      const inp = document.getElementById("tgToken");
      if (!inp) return;
      inp.type = "password";
      document.getElementById("tgTokenToggle").textContent = "Pokaż";
      if (inp.dataset.revealed === "1") { inp.value = ""; inp.dataset.revealed = ""; }
    }

    async function toggleToken() {
      const inp = document.getElementById("tgToken");
      if (inp.type === "text") { hideToken(); return; }
      if (!inp.value.trim()) {
        const t = await fetchToken();
        if (!t) { showToast("Brak zapisanego tokena"); return; }
        inp.value = t; inp.dataset.revealed = "1";
      }
      inp.type = "text";
      document.getElementById("tgTokenToggle").textContent = "Ukryj";
      clearTimeout(tokenHideTimer);
      tokenHideTimer = setTimeout(hideToken, 30000); // po 30 s znów ukryty
    }

    async function copyText(text) {
      try { await navigator.clipboard.writeText(text); return true; } catch {}
      try { // zapasowo: schowek bywa zablokowany na zwykłym HTTP
        const ta = document.createElement("textarea");
        ta.value = text; ta.setAttribute("readonly", ""); ta.style.cssText = "position:fixed;left:-9999px;top:0;";
        document.body.appendChild(ta); ta.select();
        const ok = document.execCommand("copy");
        ta.remove();
        return ok;
      } catch { return false; }
    }

    async function copyToken() {
      const inp = document.getElementById("tgToken");
      const v = inp.value.trim() || await fetchToken();
      if (!v) { showToast("Brak zapisanego tokena"); return; }
      if (await copyText(v)) showToast("Token skopiowany do schowka");
      else { inp.value = v; inp.dataset.revealed = "1"; inp.type = "text"; inp.select(); document.getElementById("tgTokenToggle").textContent = "Ukryj"; showToast("Zaznaczono token — skopiuj ręcznie (Ctrl+C)"); clearTimeout(tokenHideTimer); tokenHideTimer = setTimeout(hideToken, 30000); }
    }

    function startDiagnosticsAutoRefresh() {
      stopDiagnosticsAutoRefresh();
      diagTimerId = setInterval(() => {
        if (!isConfigTabVisible()) {
          stopDiagnosticsAutoRefresh();
          return;
        }
        refreshDiagnostics(true);
        loadDiag();
      }, 10000);
    }

    function stopDiagnosticsAutoRefresh() {
      if (diagTimerId !== null) {
        clearInterval(diagTimerId);
        diagTimerId = null;
      }
    }

    document.addEventListener("visibilitychange", () => {
      if (document.hidden) stopDiagnosticsAutoRefresh();
      else if (isConfigTabVisible()) {
        refreshDiagnostics(true);
        startDiagnosticsAutoRefresh();
      }
    });

    async function loadInitialState() {
      try {
        await loadState("");
        appState.users = ensureSixUsers(appState.users);
        renderDiagnostics();
      } catch {}
      renderAll();
    }

    function renderAll() {
      renderInstanceSelector();
      renderCalendar();
    }

    // ---- Wydarzenia („Zaplanuj dzień”): dodawane w oknie „Nowy wpis” (rodzaj „Wydarzenie”), te same co w bocie ----
    function planSiteName(inst, id) {
      const s = (inst.sites || []).find((x) => Number(x.id) === Number(id));
      return s ? s.name : "";
    }

    function eventsOfDay(inst, ymd) { return (inst.events || []).filter((e) => e.date === ymd); }

    // Listy „Kogo dotyczy?” i „Budowa” w formularzu wydarzenia (dla aktywnej grupy).
    function fillEventSelects() {
      const inst = getActiveInstance() || {};
      const psel = document.getElementById("planPerson"), ssel = document.getElementById("planSite");
      const pkeep = psel.value, skeep = ssel.value;
      const people = [...new Set([inst.u1_id, inst.u2_id, ...(inst.members || [])].filter(Boolean).map(Number))];
      psel.innerHTML = `<option value="0">👥 Wszyscy</option>` + people.map((u) => `<option value="${u}">${escapeHtml(userLabelById(u))}</option>`).join("");
      ssel.innerHTML = `<option value="0">— bez budowy —</option>` + (inst.sites || []).map((s) => `<option value="${s.id}">${s.shared ? "🤝 " : ""}${escapeHtml(s.name)}</option>`).join("");
      if (pkeep) psel.value = pkeep;
      if (skeep) ssel.value = skeep;
    }

    let planPreviewSeq = 0;
    let planFormGroup = null;
    async function previewPlan() {
      const inst = getActiveInstance();
      const date = document.getElementById("entryDate").value;
      const out = document.getElementById("planPreview");
      if (!inst || !date || document.getElementById("entryMode").value !== "event") { planPreviewSeq++; out.textContent = ""; return; }
      const seq = ++planPreviewSeq;
      try {
        const r = await fetch(`/api/event/preview?group_id=${encodeURIComponent(inst.group_id)}&date=${encodeURIComponent(date)}`);
        const d = await r.json();
        if (seq !== planPreviewSeq) return;
        out.textContent = d.ok ? d.text : (d.err || "");
      } catch { if (seq === planPreviewSeq) out.textContent = ""; }
    }

    // Wydarzenia planuje się najwcześniej na jutro: dla dzisiaj i dni wcześniejszych opcja „Wydarzenie” jest wyłączona (serwer też to sprawdza).
    function refreshEventOption() {
      const sel = document.getElementById("entryMode");
      const opt = sel.querySelector('option[value="event"]');
      const date = document.getElementById("entryDate").value;
      const blocked = !!date && date <= formatDateYMD(new Date());
      opt.disabled = blocked;
      opt.title = blocked ? "Wydarzenia można planować najwcześniej na jutro" : "";
      if (blocked && sel.value === "event" && !document.getElementById("editEventId").value) setEntryMode("work");
    }

    // Przełącznik „Wpis pracy” / „Wydarzenie”: pola wpisu pracy są ukryte dla wydarzenia i odwrotnie.
    function onEntryModeChange() {
      const ev = document.getElementById("entryMode").value === "event";
      document.getElementById("workBlock").classList.toggle("hidden", ev);
      document.getElementById("workActorField").classList.toggle("hidden", ev);
      document.getElementById("workWriterField").classList.toggle("hidden", ev);
      document.getElementById("eventBlock").classList.toggle("hidden", !ev);
      document.getElementById("repeatLastBtn").classList.toggle("hidden", ev);
      document.getElementById("formEntryHeading").textContent = ev ? (document.getElementById("editEventId").value ? "Edycja wydarzenia" : "Nowe wydarzenie") : (document.getElementById("editEntryId").value ? document.getElementById("formEntryHeading").textContent : "Nowy wpis");
      if (ev) fillEventSelects();
      previewPlan();
    }

    function setEntryMode(mode) {
      document.getElementById("entryMode").value = mode;
      onEntryModeChange();
    }

    function resetEventForm() {
      document.getElementById("editEventId").value = "";
      document.getElementById("planTitle").value = "";
      document.getElementById("planPerson").value = "0";
      document.getElementById("planSite").value = "0";
      planPreviewSeq++;
      document.getElementById("planPreview").textContent = "";
    }

    function startEditEvent(id) {
      const inst = getActiveInstance() || {};
      const e = (inst.events || []).find((x) => Number(x.id) === Number(id));
      if (!e) return;
      document.getElementById("editEntryId").value = "";
      document.getElementById("entryDate").value = e.date;
      setEntryMode("event");
      document.getElementById("editEventId").value = String(e.id);
      document.getElementById("planTitle").value = e.title;
      document.getElementById("planPerson").value = String(e.created_by || 0);
      document.getElementById("planSite").value = String(e.site_id || 0);
      document.getElementById("formEntryHeading").textContent = "Edycja wydarzenia";
      previewPlan();
    }

    async function submitEventForm() {
      const inst = getActiveInstance();
      if (!inst) return;
      const body = {
        group_id: Number(inst.group_id), id: Number(document.getElementById("editEventId").value || 0),
        date: document.getElementById("entryDate").value,
        title: document.getElementById("planTitle").value,
        site_id: Number(document.getElementById("planSite").value || 0),
        person_id: Number(document.getElementById("planPerson").value || 0),
      };
      if (!body.date || !body.title.trim()) { showToast("Podaj datę i nazwę wydarzenia"); return; }
      try {
        const res = await fetch("/api/event", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) });
        const data = await res.json();
        if (!res.ok || !data.ok) throw new Error(data.err || "Nie udało się zapisać wydarzenia");
        await loadState("data").catch(() => {});
        renderAll();
        renderModalDayEntries(body.date);
        resetEntryForm();
        showToast("Zapisano wydarzenie");
      } catch (err) { showToast(err.message || "Nie udało się zapisać wydarzenia"); }
    }

    async function deleteEvent(id, ymd) {
      const inst = getActiveInstance();
      if (!inst) return;
      try {
        const res = await fetch("/api/event/delete", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ group_id: Number(inst.group_id), id: Number(id) }) });
        const data = await res.json();
        if (!res.ok || !data.ok) throw new Error(data.err || "Błąd usuwania");
        await loadState("data").catch(() => {});
        if (document.getElementById("editEventId").value === String(id)) resetEntryForm(); // usunięto wydarzenie otwarte w formularzu
        renderAll();
        renderModalDayEntries(ymd);
        showToast("Usunięto wydarzenie");
      } catch (err) { showToast(err.message || "Nie udało się usunąć wydarzenia"); }
    }

    // ---- Notatnik: notatki przypięte do budów (albo bez budowy), te same co w bocie (/nowa_notatka, /notatnik) ----
    let noteFilter = "all"; // "all" | "0" (bez budowy) | id budowy
    let noteAuthorLast = 0;

    function noteSiteLabel(inst, id) {
      return Number(id) ? (planSiteName(inst, id) || "usunięta budowa") : "Bez budowy";
    }

    function noteCountFor(inst, siteId) {
      return (inst.notes || []).filter((n) => Number(n.site_id) === Number(siteId)).length;
    }

    function noteWhen(at) {
      return at && at.length >= 16 ? `${at.slice(8, 10)}.${at.slice(5, 7)}.${at.slice(0, 4)} ${at.slice(11, 16)}` : (at || "");
    }

    function onNoteFilterChanged() {
      noteFilter = document.getElementById("noteSiteFilter").value || "all";
      renderNotesCard();
    }

    function filterNotesBySite(id) {
      noteFilter = String(id);
      renderNotesCard();
      document.getElementById("notesCard").scrollIntoView({ behavior: "smooth", block: "start" });
    }

    function renderNotesCard() {
      const box = document.getElementById("notesBox");
      if (!box) return;
      const inst = getActiveInstance() || {};
      const sel = document.getElementById("noteSiteFilter");
      if (!inst.group_id) { sel.innerHTML = ""; box.innerHTML = `<div class="hint">Wybierz grupę.</div>`; return; }
      const all = inst.notes || [];
      const opts = [[`all`, `Wszystkie budowy (${all.length})`], [`0`, `Bez budowy (${noteCountFor(inst, 0)})`]]
        .concat((inst.sites || []).map((s) => [String(s.id), `${s.shared ? "🤝 " : ""}${s.name} (${noteCountFor(inst, s.id)})`]));
      if (!opts.some((o) => o[0] === noteFilter)) noteFilter = "all";
      sel.innerHTML = opts.map((o) => `<option value="${escapeHtml(o[0])}">${escapeHtml(o[1])}</option>`).join("");
      sel.value = noteFilter;
      const onlyOpen = document.getElementById("noteOnlyOpen").checked;
      const list = all
        .filter((n) => (noteFilter === "all" || String(n.site_id || 0) === noteFilter) && !(onlyOpen && n.done))
        .sort((a, b) => (a.done === b.done ? b.id - a.id : (a.done ? 1 : -1)));
      if (!list.length) { box.innerHTML = `<div class="hint">${all.length ? "Brak notatek w tym widoku." : "Notatnik jest pusty."}</div>`; return; }
      box.innerHTML = list.map((n) => `
        <div class="note-row${n.done ? " done" : ""}">
          <button type="button" class="note-check${n.done ? " done" : ""}" title="${n.done ? "Cofnij oznaczenie „wykonano”" : "Oznacz jako wykonane"}" onclick="toggleNoteDone(${n.id}, ${!n.done})">✔</button>
          <div class="note-body">
            <div class="note-text">${escapeHtml(n.text)}</div>
            <div class="note-meta">${escapeHtml(noteWhen(n.at))} · ${escapeHtml(userLabelById(n.by))} · ${escapeHtml(noteSiteLabel(inst, n.site_id))}${n.edited ? " · edytowano" : ""}${n.done ? ` · wykonano${n.done_by ? " (" + escapeHtml(userLabelById(n.done_by)) + ")" : ""}` : ""}</div>
          </div>
          <div class="note-actions">
            <button type="button" onclick="openNoteModal(${n.id})">Edytuj</button>
            <button type="button" class="danger" onclick="deleteNote(${n.id})">Usuń</button>
          </div>
        </div>`).join("");
    }

    function updateNoteCounter() {
      const len = [...document.getElementById("noteText").value].length;
      document.getElementById("noteCounter").textContent = `${len} / 1000`;
    }

    function openNoteModal(id) {
      const inst = getActiveInstance();
      if (!inst || !inst.group_id) { showToast("Najpierw dodaj grupę w zakładce Konfiguracja"); return; }
      const n = id ? (inst.notes || []).find((x) => Number(x.id) === Number(id)) : null;
      if (id && !n) { showToast("Tej notatki już nie ma. Odśwież stronę."); return; }
      document.getElementById("noteEditId").value = n ? String(n.id) : "";
      document.getElementById("noteModalTitle").textContent = n ? "Edycja notatki" : "Nowa notatka";
      const ssel = document.getElementById("noteSite");
      ssel.innerHTML = `<option value="0">— bez budowy —</option>` + (inst.sites || []).map((s) => `<option value="${s.id}">${s.shared ? "🤝 " : ""}${escapeHtml(s.name)}</option>`).join("");
      ssel.value = n ? String(n.site_id || 0) : (/^\d+$/.test(noteFilter) ? noteFilter : "0");
      const people = [...new Set([inst.u1_id, inst.u2_id, ...(inst.members || [])].filter(Boolean).map(Number))];
      const asel = document.getElementById("noteAuthor");
      asel.innerHTML = people.map((u) => `<option value="${u}">${escapeHtml(userLabelById(u))}</option>`).join("");
      if (people.includes(noteAuthorLast)) asel.value = String(noteAuthorLast);
      document.getElementById("noteAuthorField").classList.toggle("hidden", !!n); // autora nie zmienia się przy edycji
      document.getElementById("noteText").value = n ? n.text : "";
      updateNoteCounter();
      document.getElementById("noteModalBackdrop").classList.remove("hidden");
      document.getElementById("noteText").focus();
    }

    function closeNoteModal() {
      document.getElementById("noteModalBackdrop").classList.add("hidden");
    }

    // Wspólne wysyłanie zmian notatnika: odświeża dane i kartę; zwraca true, gdy się udało.
    async function notePost(path, body, okMsg, failMsg) {
      const inst = getActiveInstance();
      try {
        const { res, data } = await postJson(path, { group_id: Number(inst.group_id), ...body });
        if (!res.ok || !data.ok) { showToast(`${failMsg}${data.err ? " (" + data.err + ")" : ""}. Spróbuj ponownie.`); return false; }
        await loadState("data").catch(() => {});
        renderSitesCard();
        showToast(okMsg);
        return true;
      } catch { showToast(`${failMsg}. Sprawdź połączenie z urządzeniem i spróbuj ponownie.`); return false; }
    }

    async function submitNote() {
      const text = document.getElementById("noteText").value;
      if (!text.trim()) { showToast("Napisz treść notatki."); return; }
      const id = Number(document.getElementById("noteEditId").value || 0);
      const person = Number(document.getElementById("noteAuthor").value || 0);
      if (!id && person) noteAuthorLast = person;
      const ok = await notePost("/api/note", { id, site_id: Number(document.getElementById("noteSite").value || 0), text, person_id: person }, id ? "Zmieniono notatkę" : "Zapisano notatkę", "Nie udało się zapisać notatki");
      if (ok) closeNoteModal();
    }

    function toggleNoteDone(id, done) {
      return notePost("/api/note/done", { id: Number(id), done: !!done, person_id: noteAuthorLast }, done ? "Oznaczono jako wykonane" : "Cofnięto oznaczenie", "Nie udało się zmienić notatki");
    }

    async function deleteNote(id) {
      if (!(await askConfirm("Usunąć tę notatkę?", "Usuń", true))) return;
      await notePost("/api/note/delete", { id: Number(id) }, "Usunięto notatkę", "Nie udało się usunąć notatki");
    }

    function renderInstanceSelector() {
      const sel = document.getElementById("instanceSelect");
      const prev = sel.value;
      const insts = appState.instances || [];
      const configured = insts.filter((inst) => Number(inst.group_id || 0) !== 0);
      sel.innerHTML = configured.length
        ? configured.map((inst) => {
            const gid = Number(inst.group_id);
            const gtitle = inst.name || (typeof groupTitleById === "function" ? groupTitleById(gid) : "");
            return `<option value="${gid}">${escapeHtml(gtitle || `Grupa ${gid}`)}</option>`;
          }).join("")
        : `<option value="0">Brak grup — dodaj w zakładce Konfiguracja</option>`;
      if (prev && Array.from(sel.options).some((o) => o.value === prev)) {
        sel.value = prev;
      } else {
        const firstValid = insts.find((x) => Number(x.group_id) !== 0);
        if (firstValid) sel.value = String(firstValid.group_id);
      }
      onInstanceChanged();
    }

    function onInstanceChanged() {
      const inst = getActiveInstance() || {};
      if (planFormGroup !== inst.group_id) { planFormGroup = inst.group_id; resetEventForm(); } // formularz wydarzenia dotyczył poprzedniej grupy
      fillEventSelects();
      {
        const settling = isSettling(inst);
        for (const id of ["kpiBalance", "kpiCycleStart"]) { const k = document.getElementById(id)?.closest(".kpi"); if (k) k.style.display = settling ? "" : "none"; } // bez pary nie ma bilansu
        const bal = Number(inst.balance ?? 0);
        document.getElementById("kpiBalance").textContent = String(Math.abs(bal));
        const dir = document.getElementById("kpiBalanceDir");
        if (bal === 0) dir.textContent = "saldo wyrównane";
        else {
          const from = bal > 0 ? inst.u1_id : inst.u2_id, to = bal > 0 ? inst.u2_id : inst.u1_id;
          dir.innerHTML = `${escapeHtml(userLabelById(from))} → ${escapeHtml(userLabelById(to))}`;
        }
      }
      document.getElementById("kpiCycleStart").textContent = inst.cycle_start_date || "-";
      document.getElementById("kpiUsers").innerHTML = [inst.u1_id, inst.u2_id].filter(Boolean).map((u) => `<span style="display:inline-flex;align-items:center;gap:6px;margin-right:12px;">${avImg(u, 24)}${escapeHtml(userLabelById(u))}</span>`).join("");
      renderSitesCard();
      refreshTypeOptions();
      const ia = document.getElementById("instAvatar"); if (ia) ia.innerHTML = avImg(inst.group_id, 30, false);
      document.getElementById("kpiSchedule").innerHTML =
        `pytam o ${escapeHtml(inst.prompt_time || "20:00")}<br>powiadamiam o ${escapeHtml(inst.event_time || "07:00")}`;
      renderCalendar();
    }

    function changeMonth(delta) {
      currentMonth += delta;
      if (currentMonth < 0) { currentMonth = 11; currentYear -= 1; }
      else if (currentMonth > 11) { currentMonth = 0; currentYear += 1; }
      renderCalendar();
      renderSitesCard();
    }

    // Święta ustawowe pochodzą z serwera (jedno źródło: core.Holidays) — GET /api/holidays?year=
    const holidaysByYear = {};

    function ensureHolidays(year) {
      if (holidaysByYear[year] !== undefined) return holidaysByYear[year];
      holidaysByYear[year] = {}; // na czas pobierania (bez ponownych zapytań)
      const retryLater = () => { delete holidaysByYear[year]; }; // błąd: następne rysowanie spróbuje ponownie
      fetch(`/api/holidays?year=${year}`).then((r) => r.ok ? r.json() : null).then((d) => {
        if (d && d.holidays) { holidaysByYear[year] = d.holidays; if (currentYear === year) renderCalendar(); }
        else retryLater();
      }).catch(retryLater);
      return holidaysByYear[year];
    }

    function renderCalendar() {
      const monthNames = [
        "Styczeń", "Luty", "Marzec", "Kwiecień", "Maj", "Czerwiec",
        "Lipiec", "Sierpień", "Wrzesień", "Październik", "Listopad", "Grudzień"
      ];
      document.getElementById("monthLabel").textContent = `${monthNames[currentMonth]} ${currentYear}`;

      const inst = getActiveInstance() || { entries: [] };
      const entries = Array.isArray(inst.entries) ? inst.entries : [];
      const byDate = {};
      for (const e of entries) {
        if (!byDate[e.date]) byDate[e.date] = [];
        byDate[e.date].push(e);
      }

      const firstDay = new Date(currentYear, currentMonth, 1);
      const startOffset = (firstDay.getDay() + 6) % 7;
      const daysInMonth = new Date(currentYear, currentMonth + 1, 0).getDate();
      const todayStr = formatDateYMD(new Date());
      const holidayNames = ensureHolidays(currentYear);
      const daysOff = new Set((inst.days_off || []).map(String)); // dni wolne wpisane w konfiguracji grupy

      const grid = document.getElementById("calendarGrid");
      let html = "";
      for (let i = 0; i < startOffset; i++) html += `<div class="day-cell empty"></div>`;

      for (let d = 1; d <= daysInMonth; d++) {
        const ymd = `${currentYear}-${String(currentMonth + 1).padStart(2, "0")}-${String(d).padStart(2, "0")}`;
        const dayItems = byDate[ymd] || [];
        const isToday = ymd === todayStr ? "today" : "";
        const holiday = holidayNames[ymd] || (daysOff.has(ymd) ? "Dzień wolny" : "");
        const wd = new Date(currentYear, currentMonth, d).getDay();
        const isFree = holiday || wd === 0 ? "free" : (wd === 6 ? "sat" : ""); // niedziela i święta: czerwone, sobota: niebieska

        const chips = dayItems.map((item) => {
          const cls = [
            "entry-chip",
            item.type === "solo" ? "solo" : "",
            item.status === "auto" || item.auto_pending ? "auto" : ""
          ].filter(Boolean).join(" ");
          const shortType = typeShortLabel(item);
          return `<div class="${cls}"><div style="font-weight:700;">${escapeHtml(item.note || "(bez nazwy budowy)")}</div><div style="font-size:0.72rem;opacity:0.8;">${escapeHtml(shortType)}</div></div>`;
        }).join("");

        const dayEvents = eventsOfDay(inst, ymd);
        const planCount = dayEvents.length;
        const planChips = dayEvents.map((e) => `<div class="entry-chip plan"><div style="font-weight:700;">📅 ${escapeHtml(e.title)}</div><div style="font-size:0.72rem;opacity:0.8;">Wydarzenie${e.created_by ? " · " + escapeHtml(userLabelById(e.created_by)) : ""}</div></div>`).join("");

        html += `
          <div class="day-cell ${isToday} ${isFree}" title="${holiday}" onclick="openDayModal('${ymd}')">
            <div class="day-head">
              <span>${d}</span>
              <span style="font-size:0.7rem; color:var(--muted);">${dayItems.length + planCount ? dayItems.length + planCount : ""}</span>
            </div>
            ${holiday ? `<div class="day-holiday">${holiday}</div>` : ""}
            ${planChips}
            ${chips}
          </div>
        `;
      }
      grid.innerHTML = html;
    }

    async function refreshFromTelegram() {
      try {
        const r = await fetch("/api/refresh", { method: "POST" });
        if (!r.ok) throw new Error();
        showToast("Odświeżam dane z Telegramu — to potrwa kilkanaście sekund");
        setTimeout(async () => {
          if (await loadState("data").then(() => true, () => false)) { renderConfigForm(); renderInstanceSelector(); }
        }, 20000);
      } catch { showToast("Nie udało się zlecić odświeżenia"); }
    }

    // Rodzaj wpisu jak w bocie: Razem (dla kogo) / Sam, dla … (siebie = solo, albo druga osoba) / rozliczenia.
    function otherUser(uid) {
      const inst = getActiveInstance() || {};
      return Number(uid) === Number(inst.u1_id) ? Number(inst.u2_id) : Number(inst.u1_id);
    }

    function crewTag(n) { n = Number(n); return `(+${n} ${n === 1 ? "pracownik" : "pracowników"})`; }

    function typeShortLabel(item) {
      switch (item.type) {
        case "together": {
          const inst = getActiveInstance() || {};
          const guest = Number(item.target_id) === Number(inst.u1_id) ? inst.u2_id : inst.u1_id;
          return `Razem${forW("k")}${userLabelById(item.target_id)}` + (Number(item.crew) ? `; ${userLabelById(guest)} ${crewTag(item.crew)}` : "") + (Number(item.crew_host) ? `; ${userLabelById(item.target_id)} ${crewTag(item.crew_host)}` : "");
        }
        case "joint": {
          const other = otherUser(item.actor_id);
          return `Wspólna budowa: obaj` + (Number(item.crew) ? `; ${userLabelById(item.actor_id)} ${crewTag(item.crew)}` : "") + (Number(item.crew_host) ? `; ${userLabelById(other)} ${crewTag(item.crew_host)}` : "");
        }
        case "alone": return `${userLabelById(item.actor_id)}${Number(item.crew) ? " " + crewTag(item.crew) : ""} sam${forW("s")}${userLabelById(item.target_id)}`;
        case "solo": return `${userLabelById(item.actor_id)} sam, dla siebie (solo)`;
        case "off": return `${userLabelById(item.actor_id)}: dzień wolny`;
        case "settlement": return "Rozliczenie na 0";
        case "partial": return `Rozliczenie częściowe: ${userLabelById(item.actor_id)} — ${Number(item.days || 0)} ${Number(item.days) === 1 ? "dzień" : "dni"}${forW("s")}${userLabelById(item.target_id)}`;
        default: return item.type || "?";
      }
    }

    // Rozliczanie (bilans, „Razem”, wspólna budowa) działa dopiero przy dwóch oznaczonych osobach; przy jednej zostaje zwykły wpis.
    const isSettling = (inst) => !!(inst && Number(inst.u1_id) && Number(inst.u2_id));
    const ENTRY_KINDS_PAIR = [["together", "👥 Razem"], ["alone", "🔧 Sam, dla …"], ["shared", "🤝 Wspólna budowa"], ["off", "🚫 Dzień wolny"], ["settlement", "⚖️ Rozlicz na 0"], ["partial", "💸 Rozlicz X dni"]];
    const ENTRY_KINDS_SOLO = [["solo", "👤 Sam dla siebie (solo)"], ["off", "🚫 Dzień wolny"]];
    // Rodzaje bez budowy i pracowników (rozliczenia i dzień wolny).
    const noSiteType = (t) => t === "settlement" || t === "partial" || t === "off";
    const entryKinds = () => (isSettling(getActiveInstance()) ? ENTRY_KINDS_PAIR : ENTRY_KINDS_SOLO);

    function refreshTypeOptions() {
      const sel = document.getElementById("entryKind");
      const cur = sel.value;
      const kinds = entryKinds();
      sel.innerHTML = kinds.map(([v, t]) => `<option value="${v}">${escapeHtml(t)}</option>`).join("");
      if (cur && kinds.some((o) => o[0] === cur)) sel.value = cur;
      refreshForOptions();
    }

    // Drugi krok jak w bocie: „Razem” → dla kogo pracowaliście; „Sam, dla …” → siebie (solo) albo druga osoba.
    function refreshForOptions(selected) {
      const inst = getActiveInstance() || {};
      const kind = document.getElementById("entryKind").value;
      const actor = Number(document.getElementById("entryActor").value || 0);
      const sel = document.getElementById("entryFor");
      // Zmiana rodzaju wpisu zaczyna od pierwszej opcji (np. „Obaj”), żeby nie przenosić wyboru z innego rodzaju.
      const keep = selected !== undefined ? String(selected) : (sel.dataset.kind === kind ? sel.value : "");
      sel.dataset.kind = kind;
      const forField = document.getElementById("entryForField");
      document.getElementById("entryDaysField").style.display = kind === "partial" ? "" : "none";
      let opts = [];
      if (kind === "together") {
        document.getElementById("entryForLabel").textContent = "Dla kogo pracowaliście";
        opts = [inst.u1_id, inst.u2_id].filter(Boolean).map((u) => [String(u), `Dla: ${userLabelById(u)}`]);
      } else if (kind === "alone") {
        document.getElementById("entryForLabel").textContent = "Dla kogo";
        opts = [["self", "👤 Siebie (solo)"], ["other", `🔧 ${userLabelById(otherUser(actor))}`]];
      } else if (kind === "shared") {
        document.getElementById("entryForLabel").textContent = "Kto był";
        opts = [["both", "👥 Obaj"], ...[inst.u1_id, inst.u2_id].filter(Boolean).map((u) => [String(u), `👤 ${userLabelById(u)}`])];
      }
      forField.style.display = opts.length ? "" : "none";
      sel.innerHTML = opts.map(([v, t]) => `<option value="${v}">${escapeHtml(t)}</option>`).join("");
      if (opts.some((o) => o[0] === keep)) sel.value = keep;
      renderSiteSelect();
    }

    // Formularz -> {type, actor, target}
    function parseTypeValue() {
      const kind = document.getElementById("entryKind").value;
      const actor = Number(document.getElementById("entryActor").value || 0);
      const forV = document.getElementById("entryFor").value;
      if (kind === "together") return { type: "together", actor, target: Number(forV) };
      if (kind === "alone") return forV === "other" ? { type: "alone", actor, target: otherUser(actor) } : { type: "solo", actor, target: 0 };
      if (kind === "shared") return forV === "both" ? { type: "joint", actor, target: 0, sharedOnly: true } : { type: "solo", actor: Number(forV) || actor, target: 0, sharedOnly: true };
      return { type: kind, actor, target: 0 };
    }

    // Pracownicy: wykonawca (alone/solo: osoba pracująca; together: gość, czyli nie gospodarz) i gospodarz (tylko statystyki).
    function crewOwnerOf(item, inst) {
      if (item.type === "together") return Number(item.target) === Number(inst.u1_id) ? inst.u2_id : inst.u1_id;
      return item.actor;
    }
    function updateCrewRow() {
      const inst = getActiveInstance() || {};
      const t = parseTypeValue();
      const row = document.getElementById("crewRow");
      if (noSiteType(t.type)) { row.style.display = "none"; return; }
      row.style.display = "";
      document.getElementById("crewOwnerLabel").textContent = userLabelById(crewOwnerOf(t, inst));
      const together = t.type === "together", joint = t.type === "joint";
      document.getElementById("crewOwnerNote").textContent = (joint || t.type === "solo") ? "(tylko statystyki)" : "(liczą się do bilansu)";
      document.getElementById("crewHostField").style.display = (together || joint) ? "" : "none";
      document.getElementById("crewHostTitle").textContent = joint ? "Pracownicy drugiej osoby" : "Pracownicy gospodarza";
      if (together) document.getElementById("crewHostLabel").textContent = userLabelById(t.target);
      if (joint) document.getElementById("crewHostLabel").textContent = userLabelById(otherUser(t.actor));
    }

    function renderSiteSelect(selectedId) {
      const sel = document.getElementById("entrySite");
      const inst = getActiveInstance() || {};
      const t = parseTypeValue();
      const row = document.getElementById("siteRow");
      updateCrewRow();
      if (noSiteType(t.type)) { row.style.display = "none"; return; }
      row.style.display = "";
      const owner = (t.type === "together" || t.type === "alone") ? t.target : t.actor;
      const keep = selectedId !== undefined ? String(selectedId) : sel.value;
      // Jak w bocie: razem / sam dla drugiego — budowy gospodarza; solo — własne i wspólne; wspólna budowa — tylko wspólne.
      const sharedOnly = !!t.sharedOnly, withShared = sharedOnly || t.type === "solo";
      const list = (inst.sites || []).filter((s) => s.shared ? withShared : (!sharedOnly && Number(s.owner) === Number(owner)));
      document.getElementById("siteOwnerLabel").textContent = sharedOnly ? "🤝 tylko wspólne" : (withShared ? `budowy: ${userLabelById(owner)} i 🤝 wspólne` : `właściciel: ${userLabelById(owner)}`);
      sel.innerHTML = (sharedOnly ? "" : `<option value="0">— bez budowy —</option>`) +
        list.map((s) => `<option value="${s.id}">${s.shared && !sharedOnly ? "🤝 " : ""}${escapeHtml(s.name)}</option>`).join("") +
        `<option value="new">${sharedOnly ? "➕ Nowa wspólna budowa…" : "➕ Nowa budowa…"}</option>`;
      if (Array.from(sel.options).some((o) => o.value === keep)) sel.value = keep;
      onSiteChange();
    }

    function onSiteChange() {
      document.getElementById("entryNewSite").style.display = document.getElementById("entrySite").value === "new" ? "" : "none";
    }

    // Okresy statystyk — te same co w bocie (/statystyki tydzień|miesiąc|kwartał|rok|X).
    const STATS_PERIODS = [["week", "Tydzień"], ["month", "Miesiąc"], ["quarter", "Kwartał"], ["year", "Rok"], ["days", "Ostatnie X dni"], ["all", "Cały okres"]];
    const MONTHS_PL = ["styczeń", "luty", "marzec", "kwiecień", "maj", "czerwiec", "lipiec", "sierpień", "wrzesień", "październik", "listopad", "grudzień"];
    function isoDate(d) { return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}-${String(d.getDate()).padStart(2, "0")}`; }
    function statsPeriodBounds(range, lastDays) {
      const now = new Date();
      const today = new Date(now.getFullYear(), now.getMonth(), now.getDate());
      switch (range) {
        case "week": { const d = new Date(today); d.setDate(d.getDate() - ((d.getDay() + 6) % 7)); return { from: isoDate(d), to: isoDate(today) }; }
        case "month": return { from: isoDate(new Date(today.getFullYear(), today.getMonth(), 1)), to: isoDate(today) };
        case "quarter": return { from: isoDate(new Date(today.getFullYear(), Math.floor(today.getMonth() / 3) * 3, 1)), to: isoDate(today) };
        case "year": return { from: isoDate(new Date(today.getFullYear(), 0, 1)), to: isoDate(today) };
        case "days": { const d = new Date(today); d.setDate(d.getDate() - lastDays); return { from: isoDate(d), to: isoDate(today) }; }
        default: return { from: "", to: "" };
      }
    }
    function statsPeriodLabel(range, lastDays, from, to) {
      const now = new Date();
      switch (range) {
        case "week": return `ten tydzień, od ${from.slice(8, 10)}.${from.slice(5, 7)}`;
        case "month": return `${MONTHS_PL[now.getMonth()]} ${now.getFullYear()}`;
        case "quarter": return `${Math.floor(now.getMonth() / 3) + 1} kwartał ${now.getFullYear()}`;
        case "year": return `rok ${now.getFullYear()}`;
        case "days": return `ostatnie ${lastDays} dni (od ${from})`;
        default: return "cały okres";
      }
    }

    function renderSitesCard() {
      const box = document.getElementById("sitesBox");
      if (!box) return;
      const inst = getActiveInstance() || {};
      if (!inst.group_id) { box.innerHTML = `<div class="hint">Wybierz grupę.</div>`; return; }
      // Trzy kolumny: budowy osoby 1, osoby 2 i 🤝 wspólne (uid 0); budowę przenosi się listą „Przenieś do”.
      const people = [inst.u1_id, inst.u2_id].filter(Boolean);
      const settling = isSettling(inst);
      const moveSelect = (s, col) => `<select title="Przenieś do" style="width:auto;" onchange="moveSite(${s.id}, this.value)">
          ${[...people, ...(settling ? [0] : [])].map((u) => `<option value="${u}" ${Number(u) === Number(col) ? "selected" : ""}>${u ? escapeHtml(userLabelById(u)) : "🤝 Wspólne"}</option>`).join("")}</select>`;
      const q = normSearch(document.getElementById("siteFilter")?.value || "");
      const siteMatch = (s) => !q || normSearch(s.name).includes(q) || (s.addr && !/^https?:/i.test(s.addr) && normSearch(s.addr).includes(q));
      const mapsNav = (a) => /^https?:/i.test(a) ? a : "https://www.google.com/maps/dir/?api=1&destination=" + encodeURIComponent(a);
      const addrBlock = (s) => s.addr
        ? (/^https?:/i.test(s.addr) ? "" : `<div class="hint">${escapeHtml(s.addr)}</div>`)
        : "";
      const ownerBlock = (uid) => {
        // jedna osoba: wszystkie budowy w jednej liście (dawne wspólne też), bez kolumny „Wspólne”
        const list = (inst.sites || []).filter((s) => uid ? ((!settling && s.shared) || (!s.shared && Number(s.owner) === Number(uid))) : s.shared).filter(siteMatch);
        const head = uid ? `${avImg(uid, 26)}<b>${escapeHtml(userLabelById(uid))}</b>` : `<b>🤝 Wspólne</b><span class="hint">bez długu</span>`;
        return `<div style="margin-bottom:12px;">
          <div style="display:flex;align-items:center;gap:8px;margin-bottom:6px;">${head}</div>
          ${list.map((s) => `<div style="display:flex;gap:6px;align-items:center;margin:3px 0;"><span style="flex:1;">${escapeHtml(s.name)}${addrBlock(s)}${noteCountFor(inst, s.id) ? ` <button type="button" class="ghost note-badge" title="Pokaż notatki tej budowy" onclick="filterNotesBySite(${s.id})">🗒 ${noteCountFor(inst, s.id)}</button>` : ""}</span>
            ${moveSelect(s, uid)}${s.addr ? `<a class="btn-link" href="${escapeHtml(mapsNav(s.addr))}" target="_blank" rel="noopener" title="Nawiguj do adresu"><button type="button">📍</button></a>` : `<button type="button" disabled title="Brak adresu — ustaw go przyciskiem ✏️">📍</button>`}<button type="button" title="Zmień nazwę i adres" onclick="editSite(${s.id})">✏️</button><button type="button" class="danger" onclick="deleteSite(${s.id})">🗑</button></div>`).join("") || `<div class="hint">brak budów</div>`}
          <div style="display:flex;gap:6px;margin-top:6px;"><input type="text" id="newSite_${uid}" placeholder="${uid ? "Nowa budowa" : "Nowa wspólna budowa"}" style="flex:1;" /><button type="button" class="primary" onclick="addSite(${uid})">Dodaj</button></div>
        </div>`;
      };
      box.innerHTML = `
        ${settling ? `<div style="margin-bottom:6px;">${ownerBlock(0)}</div>` : ""}
        <div class="grid-2">${people.map(ownerBlock).join("")}</div>`;
      renderStats();
      if (isViewVisible("viewStats")) renderCharts();
      renderNotesCard();
    }

    function isViewVisible(id) {
      const v = document.getElementById(id);
      return !!v && !v.classList.contains("hidden");
    }

    // Wykresy: dane liczy serwer (GET /api/charts), tu tylko rysowanie SVG bez bibliotek.
    let chartSeq = 0;
    async function renderCharts() {
      const box = document.getElementById("chartsBox");
      const inst = getActiveInstance() || {};
      if (!box) return;
      if (!inst.group_id) { box.innerHTML = `<div class="hint">Wybierz grupę.</div>`; return; }
      const mode = document.getElementById("chartRange")?.value || "12w";
      const today = new Date(); today.setHours(0, 0, 0, 0);
      let bucket = "month", from = "";
      if (mode === "12w") { bucket = "week"; const d = new Date(today); d.setDate(d.getDate() - ((d.getDay() + 6) % 7) - 77); from = isoDate(d); }
      else if (mode === "12m") { from = isoDate(new Date(today.getFullYear(), today.getMonth() - 11, 1)); }
      const seq = ++chartSeq;
      try {
        const res = await fetch(`/api/charts?group_id=${Number(inst.group_id)}&bucket=${bucket}&from=${from}`);
        if (!res.ok) throw new Error();
        const c = await res.json();
        if (seq !== chartSeq) return;   // starsza odpowiedź nie nadpisuje nowszej
        box.innerHTML = chartBars(c, inst) + chartKinds(c) + (isSettling(inst) ? chartBalance(c, inst) : "");
      } catch { if (seq === chartSeq) box.innerHTML = `<div class="hint">Nie udało się wczytać wykresów.</div>`; }
    }

    const C1 = "var(--accent)", C2 = "#5ab0ff", CJ = "var(--ok)";
    function legend(items) {
      return `<div style="display:flex;gap:14px;flex-wrap:wrap;font-size:0.8rem;color:var(--muted);margin:4px 0 8px;">${items.map(([c, t]) => `<span><span style="display:inline-block;width:10px;height:10px;border-radius:2px;background:${c};margin-right:5px;"></span>${escapeHtml(t)}</span>`).join("")}</div>`;
    }
    function bucketLabel(start, bucket) {
      return bucket === "month" ? `${start.slice(5, 7)}.${start.slice(2, 4)}` : `${start.slice(8, 10)}.${start.slice(5, 7)}`;
    }
    function chartBars(c, inst) {
      const h = `<h3 style="margin:14px 0 2px;font-size:0.95rem;">Dni robocze w czasie (${c.bucket === "month" ? "miesiące" : "tygodnie, od poniedziałku"})</h3>`;
      if (!c.buckets.length) return h + `<div class="hint">Brak wpisów z budową w tym okresie.</div>`;
      const W = 640, H = 200, L = 30, B = 24, T = 8, n = c.buckets.length;
      const max = Math.max(1, ...c.buckets.map((b) => b.p1 + b.p2));
      const bw = (W - L) / n, gap = Math.min(10, bw * 0.25);
      const y = (v) => T + (H - T - B) * (1 - v / max);
      let svg = "";
      for (const t of [0, Math.ceil(max / 2), max]) svg += `<line x1="${L}" x2="${W}" y1="${y(t)}" y2="${y(t)}" stroke="var(--border)" /><text x="${L - 4}" y="${y(t) + 4}" text-anchor="end" fill="var(--muted)" font-size="10">${t}</text>`;
      c.buckets.forEach((b, i) => {
        const x = L + i * bw + gap / 2, w = bw - gap;
        const h1 = (H - T - B) * b.p1 / max, h2 = (H - T - B) * b.p2 / max;
        svg += `<g><title>${escapeHtml(bucketLabel(b.start, c.bucket))}: ${escapeHtml(userLabelById(inst.u1_id))} ${b.p1}, ${escapeHtml(userLabelById(inst.u2_id))} ${b.p2}${b.joint ? `, w tym na wspólnych ${b.joint}` : ""}</title>
          <rect x="${x}" y="${H - B - h1}" width="${w}" height="${h1}" fill="${C1}" rx="2" />
          <rect x="${x}" y="${H - B - h1 - h2}" width="${w}" height="${h2}" fill="${C2}" rx="2" /></g>`;
        if (n <= 14 || i % Math.ceil(n / 14) === 0) svg += `<text x="${x + w / 2}" y="${H - 8}" text-anchor="middle" fill="var(--muted)" font-size="10">${bucketLabel(b.start, c.bucket)}</text>`;
      });
      return h + (isSettling(inst) ? legend([[C1, userLabelById(inst.u1_id)], [C2, userLabelById(inst.u2_id)]]) : "") + `<svg viewBox="0 0 ${W} ${H}" style="width:100%;height:auto;max-height:260px;" role="img" aria-label="Dni robocze w czasie">${svg}</svg>`;
    }
    function chartKinds(c) {
      const k = c.kinds, total = k.together + k.alone + k.solo + k.joint;
      const h = `<h3 style="margin:18px 0 6px;font-size:0.95rem;">Rodzaje wpisów</h3>`;
      if (!total) return h + `<div class="hint">Brak wpisów z budową w tym okresie.</div>`;
      const parts = [[k.together, "var(--accent)", "Razem"], [k.alone, "#5ab0ff", "Sam, dla drugiej osoby"], [k.solo, "#9aa5b4", "Siebie (solo)"], [k.joint, CJ, "Wspólna budowa"]].filter((p) => p[0]);
      return h + `<div style="display:flex;height:22px;border-radius:6px;overflow:hidden;border:1px solid var(--border);">${parts.map(([v, col, t]) => `<div title="${escapeHtml(t)}: ${v}" style="width:${v / total * 100}%;background:${col};"></div>`).join("")}</div>`
        + legend(parts.map(([v, col, t]) => [col, `${t}: ${v} (${Math.round(v / total * 100)}%)`]));
    }
    function chartBalance(c, inst) {
      const h = `<h3 style="margin:18px 0 2px;font-size:0.95rem;">Bilans w czasie</h3><div class="hint" style="margin-bottom:6px;">Powyżej zera: ${escapeHtml(userLabelById(inst.u1_id))} ma do odpracowania dni na rzecz ${escapeHtml(userLabelById(inst.u2_id))}; poniżej: odwrotnie.</div>`;
      const pts = c.balance;
      if (pts.length < 2) return h + `<div class="hint">Za mało wpisów, by narysować trend.</div>`;
      const W = 640, H = 160, L = 30, T = 8, B = 20;
      const vals = pts.map((p) => p.balance);
      const lo = Math.min(0, ...vals), hi = Math.max(0, ...vals), span = Math.max(1, hi - lo);
      const x = (i) => L + (W - L - 6) * i / (pts.length - 1);
      const y = (v) => T + (H - T - B) * (1 - (v - lo) / span);
      const line = pts.map((p, i) => `${i ? "L" : "M"}${x(i).toFixed(1)},${y(p.balance).toFixed(1)}`).join(" ");
      const svg = `<line x1="${L}" x2="${W}" y1="${y(0)}" y2="${y(0)}" stroke="var(--border)" /><text x="${L - 4}" y="${y(0) + 4}" text-anchor="end" fill="var(--muted)" font-size="10">0</text>
        <text x="${L - 4}" y="${y(hi) + 4}" text-anchor="end" fill="var(--muted)" font-size="10">${hi}</text><text x="${L - 4}" y="${y(lo) + 4}" text-anchor="end" fill="var(--muted)" font-size="10">${lo}</text>
        <path d="${line}" fill="none" stroke="${C1}" stroke-width="2" stroke-linejoin="round" />
        ${pts.length <= 60 ? pts.map((p, i) => `<circle cx="${x(i)}" cy="${y(p.balance)}" r="3" fill="${C1}"><title>${p.date}: ${p.balance}</title></circle>`).join("") : ""}
        <text x="${L}" y="${H - 4}" fill="var(--muted)" font-size="10">${pts[0].date}</text><text x="${W - 6}" y="${H - 4}" text-anchor="end" fill="var(--muted)" font-size="10">${pts[pts.length - 1].date}</text>`;
      return h + `<svg viewBox="0 0 ${W} ${H}" style="width:100%;height:auto;max-height:220px;" role="img" aria-label="Bilans w czasie">${svg}</svg>`;
    }

    function renderStats() {
      const box = document.getElementById("statsBox");
      if (!box) return;
      const inst = getActiveInstance() || {};
      if (!inst.group_id) { box.innerHTML = `<div class="hint">Wybierz grupę.</div>`; return; }
      const range = document.getElementById("statsRange")?.value || "month";
      const daysInput = document.getElementById("statsDays");
      const lastDays = Math.min(3660, Math.max(1, parseInt(daysInput?.value || "30", 10) || 30));
      const { from, to } = statsPeriodBounds(range, lastDays);
      const stats = {};
      for (const e of (inst.entries || [])) {
        if (e.status === "auto" || e.type === "settlement" || e.type === "partial" || !Number(e.site_id || 0)) continue;   // wpisy bez budowy nie wchodzą do statystyk
        if ((from && String(e.date) < from) || (to && String(e.date) > to)) continue;
        const key = Number(e.site_id || 0);
        const s = stats[key] || (stats[key] = { total: 0, per: {}, entries: 0 });
        const guest = Number(e.target_id) === Number(inst.u1_id) ? inst.u2_id : inst.u1_id;
        const workers = e.type === "together" ? [[e.target_id, 1 + Number(e.crew_host || 0)], [guest, 1 + Number(e.crew || 0)]]
          : e.type === "joint" ? [[e.actor_id, 1 + Number(e.crew || 0)], [otherUser(e.actor_id), 1 + Number(e.crew_host || 0)]]
          : [[e.actor_id, 1 + Number(e.crew || 0)]];
        workers.forEach(([w, n]) => { s.per[w] = (s.per[w] || 0) + n; s.total += n; });
        s.entries += 1;
      }
      const siteName = (id) => { const s = (inst.sites || []).find((x) => Number(x.id) === Number(id)); return s ? s.name : "(bez budowy)"; };
      const siteOwner = (id) => { const s = (inst.sites || []).find((x) => Number(x.id) === Number(id)); return s ? (s.shared ? "🤝 wspólna" : userLabelById(s.owner)) : "—"; };
      const rows = Object.keys(stats).sort((a, b) => stats[b].total - stats[a].total).map((k) => `
        <tr><td>${escapeHtml(siteName(k))}</td><td>${escapeHtml(siteOwner(k))}</td>
        <td><b>${stats[k].total}</b></td>${isSettling(inst) ? `<td>${stats[k].per[inst.u1_id] || 0}</td><td>${stats[k].per[inst.u2_id] || 0}</td>` : ""}<td>${stats[k].entries}</td></tr>`).join("");
      const statsHtml = rows
        ? `<div class="table-wrap"><table style="width:100%;border-collapse:collapse;font-size:0.86rem;"><thead><tr style="text-align:left;color:var(--muted);"><th>Budowa</th><th>Właściciel</th><th>Dni robocze</th>${isSettling(inst) ? `<th>${escapeHtml(userLabelById(inst.u1_id))}</th><th>${escapeHtml(userLabelById(inst.u2_id))}</th>` : ""}<th>Wpisów</th></tr></thead><tbody>${rows}</tbody></table></div>`
        : `<div class="hint">Brak wpisów w wybranym okresie.</div>`;
      box.innerHTML = `<div style="display:flex;justify-content:space-between;align-items:center;gap:8px;flex-wrap:wrap;margin-bottom:8px;"><b>Dni robocze na budowach</b>
            <span style="display:flex;gap:6px;align-items:center;">
              <select id="statsRange" style="width:auto;" onchange="renderStats()">${STATS_PERIODS.map(([v, l]) => `<option value="${v}" ${range === v ? "selected" : ""}>${l}</option>`).join("")}</select>
              <input type="number" id="statsDays" min="1" max="3660" value="${lastDays}" style="width:80px;${range === "days" ? "" : "display:none;"}" onchange="renderStats()" />
            </span></div>
          <div class="hint" style="margin-bottom:6px;">${escapeHtml(statsPeriodLabel(range, lastDays, from, to))}</div>${statsHtml}`;
    }

    async function sitePost(path, body, okMsg) {
      const inst = getActiveInstance();
      try {
        const res = await fetch(path, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ group_id: Number(inst.group_id), ...body }) });
        const data = await res.json().catch(() => ({}));
        if (!res.ok || !data.ok) { showToast(data.err ? `Błąd: ${data.err}` : "Nie udało się zapisać budowy"); return; }
        await loadState("data").catch(() => {});
        renderCalendar(); renderSitesCard();
        showToast(okMsg);
      } catch { showToast("Brak połączenia z urządzeniem"); }
    }

    function addSite(uid) {
      const name = (document.getElementById(`newSite_${uid}`).value || "").trim();
      if (!name) return;
      sitePost("/api/site", uid ? { name, owner_id: uid } : { name, shared: true }, "Dodano budowę");
    }
    function moveSite(id, to) {
      const inst = getActiveInstance() || {};
      const s = (inst.sites || []).find((x) => Number(x.id) === Number(id));
      if (!s) return;
      const uid = Number(to);
      sitePost("/api/site", { id, name: s.name, owner_id: uid, shared: !uid }, uid ? `Przeniesiono do: ${userLabelById(uid)}` : "Budowa jest teraz wspólna");
    }
    function normSearch(t) {
      return String(t || "").toLowerCase().replace(/ł/g, "l").normalize("NFD").replace(/[\u0300-\u036f]/g, "").replace(/\s+/g, " ").trim();
    }
    function editSite(id) {
      const inst = getActiveInstance() || {};
      const s = (inst.sites || []).find((x) => Number(x.id) === Number(id));
      if (!s) return;
      document.getElementById("siteEditId").value = String(s.id);
      document.getElementById("siteEditName").value = s.name;
      document.getElementById("siteEditAddr").value = s.addr || "";
      document.getElementById("siteModalBackdrop").classList.remove("hidden");
      document.getElementById("siteEditName").focus();
    }
    function closeSiteModal() {
      document.getElementById("siteModalBackdrop").classList.add("hidden");
    }
    async function submitSite() {
      const id = Number(document.getElementById("siteEditId").value);
      const name = document.getElementById("siteEditName").value.trim();
      if (!name) { showToast("Podaj nazwę budowy"); return; }
      closeSiteModal();
      await sitePost("/api/site", { id, name, addr: document.getElementById("siteEditAddr").value.trim() }, "Zapisano budowę");
    }
    async function deleteSite(id) {
      if (await askConfirm("Usunąć budowę? (możliwe tylko, gdy nie ma przy niej wpisów)", "Usuń", true)) sitePost("/api/site/delete", { id }, "Usunięto budowę");
    }

    function populateActorSelect(selectedUid) {
      const sel = document.getElementById("entryActor");
      // W panelu wpisuje zawsze administrator; pole tylko informuje, kto jest autorem zapisu.
      document.getElementById("entryWriter").value = appState.admin_id ? userLabelById(appState.admin_id) : "Administrator";
      const inst = getActiveInstance() || {};
      const candidates = [inst.u1_id, inst.u2_id]
        .map((x) => Number(x || 0))
        .filter((v, idx, arr) => v !== 0 && arr.indexOf(v) === idx);

      if (!candidates.length) {
        sel.innerHTML = `<option value="0">Najpierw oznacz przynajmniej jedną osobę w konfiguracji</option>`;
        return;
      }
      // Edytowany wpis osoby, która nie jest już oznaczona: zostaje na liście, żeby edycja nie zmieniła autora.
      const shown = selectedUid && !candidates.includes(Number(selectedUid)) ? [...candidates, Number(selectedUid)] : candidates;
      sel.innerHTML = shown
        .map((uid) => `<option value="${uid}">${escapeHtml(userLabelById(uid))}${candidates.includes(uid) ? "" : " (nieoznaczona)"}</option>`)
        .join("");
      if (selectedUid && shown.includes(Number(selectedUid))) sel.value = String(selectedUid);
      refreshForOptions();
    }

    function openDayModal(ymd) {
      selectedDateStr = ymd;
      document.getElementById("modalTitle").textContent = `Wpisy dnia ${ymd}`;
      document.getElementById("entryDate").max = formatDateYMD(new Date());
      document.getElementById("entryDate").value = ymd;
      resetEntryForm();
      refreshEventOption();
      populateActorSelect();
      renderModalDayEntries(ymd);
      document.getElementById("entryModalBackdrop").classList.remove("hidden");
    }

    function openNewEntryModal() {
      openDayModal(selectedDateStr || formatDateYMD(new Date()));
    }

    function closeEntryModal() {
      document.getElementById("entryModalBackdrop").classList.add("hidden");
    }

    function renderModalDayEntries(ymd) {
      const inst = getActiveInstance() || { entries: [] };
      const items = (inst.entries || []).filter((e) => e.date === ymd);
      const events = eventsOfDay(inst, ymd);
      const box = document.getElementById("modalDayEntries");

      if (!items.length && !events.length) {
        box.innerHTML = `<div style="font-size:0.84rem; color:var(--muted);">Brak wpisów i wydarzeń w tym dniu.</div>`;
        return;
      }

      const evHtml = events.map((e) => {
        const site = planSiteName(inst, e.site_id);
        return `
        <div class="day-entry-row">
          <div>
            <div style="font-weight:700;">📅 ${escapeHtml(e.title)}</div>
            <div style="color:var(--muted);">Wydarzenie · ${e.created_by ? "dotyczy: " + escapeHtml(userLabelById(e.created_by)) : "dotyczy: wszystkich"}${site ? " · budowa: " + escapeHtml(site) : ""}</div>
          </div>
          <div style="display:flex; gap:6px; flex-shrink:0;">
            <button type="button" onclick='startEditEvent(${JSON.stringify(e.id)})'>Edytuj</button>
            <button type="button" onclick='deleteEvent(${JSON.stringify(e.id)}, ${JSON.stringify(ymd)})'>Usuń</button>
          </div>
        </div>`;
      }).join("");

      box.innerHTML = evHtml + items.map((e) => `
        <div class="day-entry-row">
          <div>
            <div style="font-weight:700;">${escapeHtml(e.note || "(bez nazwy budowy)")}</div>
            <div style="color:var(--muted);">${escapeHtml(typeShortLabel(e))} · dodał(a): ${escapeHtml(userLabelById(e.actor_id))} · ${escapeHtml(({ webui: "webui", telegram: "telegram", auto: "automat" })[e.status || "telegram"] || e.status)}</div>
          </div>
          <div style="display:flex; gap:6px; flex-shrink:0;">
            <button type="button" onclick='startEditEntry(${JSON.stringify(e)})'>Edytuj</button>
            <button type="button" onclick='deleteDayEntry(${JSON.stringify(e.id)}, ${JSON.stringify(ymd)})'>Usuń</button>
          </div>
        </div>
      `).join("");
    }

    async function postAction(path, okMsg, groupId) {
      const gid = groupId !== undefined ? Number(groupId) : Number((getActiveInstance() || {}).group_id || 0);
      if (!gid) return;
      try {
        const res = await fetch(path, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ group_id: gid }) });
        const data = await res.json();
        if (!res.ok || !data.ok) throw new Error(data.err || "Błąd");
        await loadState("data").catch(() => {});
        renderAll();
        showToast(okMsg);
      } catch (err) { showToast(err.message || "Nie udało się wykonać czynności"); }
    }

    // Jak w bocie: „/usun_historie” (w panelu bez zgody drugiej osoby; ogłaszane w grupie).
    // Lista grup przy przycisku „Usuń historię grupy”; domyślnie grupa wybrana wcześniej w pasku.
    function fillClearGroupSelect() {
      const sel = document.getElementById("clearGroup");
      if (!sel) return;
      const gi = (appState.instances || []).filter((i) => i.group_id);
      const keep = sel.value || String((getActiveInstance() || {}).group_id || "");
      sel.innerHTML = gi.map((i) => `<option value="${i.group_id}">${escapeHtml(groupTitleById(i.group_id) || i.name || String(i.group_id))}</option>`).join("");
      if (gi.some((i) => String(i.group_id) === keep)) sel.value = keep;
    }

    async function clearHistory() {
      const sel = document.getElementById("clearGroup");
      const gid = Number(sel.value || 0);
      if (!gid) { showToast("Wybierz grupę"); return; }
      const name = sel.options[sel.selectedIndex].text;
      if (await askConfirm(`Usunąć WSZYSTKO z grupy „${name}”: wpisy pracy i wydarzenia, bilans wróci do 0, a nowy cykl zacznie się od dziś? Tego nie da się cofnąć (kopię zapasową pobierzesz w zakładce System).`, "Usuń historię", true)) postAction("/api/history/clear", "Historia grupy usunięta", gid);
    }

    async function clearChat() {
      const sel = document.getElementById("clearGroup");
      const gid = Number(sel.value || 0);
      if (!gid) { showToast("Wybierz grupę"); return; }
      const name = sel.options[sel.selectedIndex].text;
      if (await askConfirm(`Skasować z czatu grupy „${name}” zapamiętane wiadomości bota (do 3000 ostatnich; starszych niż 48 h Telegram może nie pozwolić usunąć)? Dane w bocie zostają.`, "Wyczyść czat", true)) postAction("/api/chat/clear", "Czat wyczyszczony", gid);
    }

    // „🔁 Jak ostatnio”: wypełnia formularz nowego wpisu parametrami ostatniego aktywnego wpisu wybranej osoby (data bez zmian).
    function repeatLastEntry() {
      const inst = getActiveInstance() || {};
      const actor = Number(document.getElementById("entryActor").value || 0);
      const kinds = ["together", "alone", "solo", "joint"];
      const last = [...(inst.entries || [])].reverse().find((e) => Number(e.actor_id) === actor && e.status !== "auto" && !e.auto_pending && kinds.includes(e.type));
      if (!last) { showToast("Ta osoba nie ma jeszcze wpisu do powtórzenia"); return; }
      const date = document.getElementById("entryDate").value;
      startEditEntry(last);
      document.getElementById("editEntryId").value = "";
      document.getElementById("formEntryHeading").textContent = "Nowy wpis (jak ostatnio)";
      document.getElementById("entryDate").value = date;
    }

    function startEditEntry(entry) {
      resetEventForm();
      document.getElementById("entryMode").value = "work";
      onEntryModeChange();
      document.getElementById("formEntryHeading").textContent = `Edycja wpisu (${entry.id})`;
      document.getElementById("editEntryId").value = entry.id || "";
      document.getElementById("entryDate").value = entry.date || selectedDateStr;
      refreshTypeOptions();
      document.getElementById("entryKind").value = entry.type === "solo" ? (isSettling(getActiveInstance()) ? "alone" : "solo") : (entry.type === "joint" ? "shared" : (entry.type || "together"));
      populateActorSelect(entry.actor_id);
      document.getElementById("entryDays").value = Number(entry.days || 1);
      refreshForOptions(entry.type === "together" ? entry.target_id : (entry.type === "alone" ? "other" : (entry.type === "joint" ? "both" : "self")));
      renderSiteSelect(entry.site_id || 0);
      document.getElementById("entryCrew").value = Number(entry.crew || 0);
      document.getElementById("entryCrewHost").value = Number(entry.crew_host || 0);
    }

    function resetEntryForm() {
      resetEventForm();
      document.getElementById("entryMode").value = "work";
      document.getElementById("formEntryHeading").textContent = "Nowy wpis";
      document.getElementById("editEntryId").value = "";
      document.getElementById("entryDate").value = selectedDateStr;
      refreshTypeOptions();
      populateActorSelect();
      renderSiteSelect(0);
      const inst0 = getActiveInstance() || {};
      const t0 = parseTypeValue();
      const own0 = crewOwnerOf(t0, inst0);
      document.getElementById("entryCrew").value = own0 === inst0.u1_id ? Number(inst0.crew_def_u1 || 0) : (own0 === inst0.u2_id ? Number(inst0.crew_def_u2 || 0) : 0);
      document.getElementById("entryCrewHost").value = 0;
      onEntryModeChange();
    }

    async function submitEntryForm() {
      if (document.getElementById("entryMode").value === "event") return submitEventForm();
      const inst = getActiveInstance();
      const gid = inst ? Number(inst.group_id || 0) : 0;
      if (!gid) { showToast("Najpierw dodaj grupę w zakładce Konfiguracja"); return; }

      const tv = parseTypeValue();
      const siteSel = noSiteType(tv.type) ? "0" : document.getElementById("entrySite").value;
      const payload = {
        group_id: gid,
        entry: {
          id: document.getElementById("editEntryId").value.trim(),
          date: document.getElementById("entryDate").value,
          type: tv.type,
          actor_id: tv.actor,
          target_id: tv.target,
          crew: noSiteType(tv.type) ? 0 : Math.max(0, Math.min(9, Number(document.getElementById("entryCrew").value || 0))),
          days: tv.type === "partial" ? Math.max(1, Number(document.getElementById("entryDays").value || 1)) : 0,
          crew_host: (tv.type === "together" || tv.type === "joint") ? Math.max(0, Math.min(9, Number(document.getElementById("entryCrewHost").value || 0))) : 0,
          site_id: siteSel === "new" || siteSel === "0" ? 0 : Number(siteSel),
          new_site: siteSel === "new" ? document.getElementById("entryNewSite").value.trim() : "",
          new_site_shared: !!tv.sharedOnly
        }
      };

      try {
        const res = await fetch("/api/entry", {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify(payload)
        });
        if (!res.ok) {
          const er = await res.json().catch(() => ({}));
          showToast(er.err ? er.err : "Nie udało się zapisać wpisu");
          return;
        }
        await loadState("data").catch(() => {});
        renderAll();
        renderModalDayEntries(payload.entry.date);
        resetEntryForm();
        showToast("Zapisano wpis i przeliczono bilans");
      } catch {
        showToast("Nie udało się zapisać wpisu");
      }
    }

    async function deleteDayEntry(entryId, ymd) {
      const inst = getActiveInstance();
      const gid = inst ? Number(inst.group_id || 0) : 0;
      if (!gid || !entryId) return;

      try {
        const res = await fetch("/api/entry/delete", {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ group_id: gid, id: entryId })
        });
        const data = await res.json();
        if (!res.ok || !data.ok) throw new Error(data.err || "Błąd usuwania wpisu");

        await loadState("data").catch(() => {});
        if (document.getElementById("editEntryId").value === entryId) resetEntryForm();
        renderAll();
        renderModalDayEntries(ymd);
        showToast("Usunięto wpis, przeliczono bilans i zaktualizowano kopię");
      } catch (err) {
        showToast(err.message || "Nie udało się usunąć wpisu");
      }
    }

    async function exportSelectedInstanceCsv() {
      const groupId = document.getElementById("instanceSelect").value;
      if (!groupId || groupId === "0") { showToast("Wybierz grupę"); return; }
      try {
        const res = await fetch(`/api/export.csv?group_id=${encodeURIComponent(groupId)}`);
        if (!res.ok) throw new Error();
        downloadBlob(await res.text(), `brygadzista_${groupId}.csv`, "text/csv;charset=utf-8;");
        showToast(`Pobrano CSV dla grupy ${groupId}`);
      } catch {
        showToast("Nie udało się pobrać pliku CSV");
      }
    }

    function downloadBlob(content, filename, mime) {
      const blob = new Blob([content], { type: mime });
      const url = URL.createObjectURL(blob);
      const a = document.createElement("a");
      a.href = url;
      a.download = filename;
      document.body.appendChild(a);
      a.click();
      a.remove();
      URL.revokeObjectURL(url);
    }

    function renderConfigForm() {
      appState.users = ensureSixUsers(appState.users);
      document.getElementById("tgToken").value = "";
      document.getElementById("tgToken").placeholder = appState.tg_token_hint ? `${appState.tg_token_hint} (zapisany — wpisz nowy, aby zmienić)` : "123456789:AA...";
      renderAdminCard();
      fillClearGroupSelect();
      {
        const code = (appState.diag || {}).pair_code;
        const hint = document.getElementById("adminHint");
        hint.innerHTML = appState.admin_id
          ? `Administrator ${escapeHtml(userLabelById(appState.admin_id))} dodaje bota do grup i oznacza osoby w grupach. Nie musi być jedną z oznaczonych osób.`
          : `<b>Jak sparować administratora:</b><br>1. Otwórz na Telegramie czat prywatny z botem ${appState.diag && appState.diag.tg_bot ? "@" + escapeHtml(appState.diag.tg_bot) : "(najpierw wpisz token)"}.<br>2. Wyślij mu wiadomość: <b>/start ${code ? escapeHtml(code) : "KOD"}</b><br>Kod (6 cyfr) jest ważny do czasu sparowania ${code ? `— tym razem to: <b style="font-size:1.1rem;letter-spacing:0.1em;">${escapeHtml(code)}</b>` : "i pojawi się tu po uruchomieniu bota"}; widać go też w zakładce System i w logu portu szeregowego.`;
      }

      renderUsersPoolEditor();
      renderInstancesEditor();


      renderDiagnostics();
    }

    function groupTitleById(gid) {
      const g = (appState.groups || []).find((x) => Number(x.id) === Number(gid));
      return g ? g.title : "";
    }

    function avImg(id, size, round = true) {
      if (!Number(id)) return "";
      return `<img src="/api/avatar?id=${encodeURIComponent(id)}" alt="" width="${size}" height="${size}" style="border-radius:50%;object-fit:cover;background:#2a3140;flex:none;" onerror="this.style.visibility='hidden'" />`;
    }

    function userNameById(uid) {
      const u = (appState.users || []).find((x) => Number(x.user_id) === Number(uid));
      return u ? (u.label || u.tg_name || `ID ${uid}`) : (Number(uid) ? `ID ${uid}` : "");
    }

    function renderUsersPoolEditor() {
      const box = document.getElementById("usersPoolList");
      const list = (appState.users || []).filter((u) => Number(u.user_id) > 0);
      box.innerHTML = list.length ? list.map((u) => `
        <div class="person" style="display:flex;align-items:center;gap:10px;">
          ${avImg(u.user_id, 40)}
          <div><div style="font-weight:600;">${escapeHtml(u.label || u.tg_name || "(bez nazwy)")}${Number(u.user_id) === Number(appState.admin_id) ? ' <span class="hint" style="margin:0;font-weight:600;color:var(--accent);">· administrator</span>' : ""}</div><div class="uid">ID ${escapeHtml(u.user_id)}</div></div>
        </div>`).join("") : `<div class="hint">Bot nie poznał jeszcze nikogo. Dodaj go do grupy i napisz tam /start.</div>`;
    }

    function renderAdminCard() {
      const sel = document.getElementById("adminSelect");
      const people = (appState.users || []).filter((u) => Number(u.user_id) > 0 && Number(u.user_id) < 9000000000);
      sel.innerHTML = people.map((u) => `<option value="${u.user_id}" ${Number(u.user_id) === Number(appState.admin_id) ? "selected" : ""}>${escapeHtml(u.label || u.tg_name || "ID " + u.user_id)}${Number(u.user_id) === Number(appState.admin_id) ? " (obecny)" : ""}</option>`).join("");
      // zmiana ma sens dopiero, gdy jest już jakiś administrator (inaczej paruje się kodem /start KOD)
      document.getElementById("adminChangeRow").style.display = appState.admin_id && people.length > 1 ? "" : "none";
    }

    async function changeAdmin() {
      const uid = Number(document.getElementById("adminSelect").value || 0);
      if (!uid || uid === Number(appState.admin_id)) { showToast("Wybierz inną osobę niż obecny administrator"); return; }
      const who = userLabelById(uid);
      if (!(await askConfirm(`Ustawić ${who} jako administratora? Poprzedni administrator straci dostęp do menu administracji w Telegramie.`, "Ustaw administratora"))) return;
      const { res, data } = await postJson("/api/admin/change", { user_id: uid });
      if (res.ok && data.ok) {
        showToast("Zmieniono administratora");
        await refreshDiagnostics(true);
        renderConfigForm();
      } else {
        showToast(data.err || data.error || "Nie udało się zmienić administratora");
      }
    }

    function collectUsersPoolFromForm() {
      return (appState.users || []).map((u, idx) => ({ slot: `user${idx + 1}`, user_id: Number(u.user_id) || 0, label: u.label || "", tg_name: u.tg_name || "" }));
    }

    function onPoolUserChanged() { renderUsersPoolEditor(); renderInstancesEditor(); }

    // Tylko osoby widziane przez bota w danej grupie (plus aktualnie wybrana).
    function buildUserOptionsHtml(selectedUid, members) {
      const memberSet = new Set((members || []).map((m) => Number(m)));
      if (Number(selectedUid)) memberSet.add(Number(selectedUid));
      const all = (appState.users || []).filter((u) => Number(u.user_id) > 0 && Number(u.user_id) < 9000000000);
      const pool = (members || []).length ? all.filter((u) => memberSet.has(Number(u.user_id))) : all;
      let html = `<option value="0">— nie wybrano —</option>`;
      html += pool.map((u) => `<option value="${u.user_id}" ${Number(u.user_id) === Number(selectedUid) ? "selected" : ""}>${escapeHtml(u.label || u.tg_name || "ID " + u.user_id)}</option>`).join("");
      return html;
    }

    function onGroupPicked(idx) {
      { const o = appState.instances[idx] || (appState.instances[idx] = {}); if (o._orig === undefined) o._orig = o.group_id || 0; }
      const v = Number(document.getElementById(`inst_${idx}_gsel`).value);
      const inst = appState.instances[idx] || (appState.instances[idx] = {});
      inst.group_id = v;
      inst.name = groupTitleById(v);
      inst.u1_id = 0; inst.u2_id = 0;
      // Osoby pochodzą z wybranej grupy – członków znamy z wcześniejszej konfiguracji tej grupy, jeśli była użyta.
      const g = (appState.groups || []).find((x) => Number(x.id) === v);
      inst.members = (g && g.members) || inst.members || [];
      renderInstancesEditor();
    }

    function onInstToggle(idx, isOpen) {
      const inst = (appState.instances || [])[idx];
      if (inst) inst._open = isOpen;
    }

    // Osoby grupy: wszystkie znane (członkowie grupy i już oznaczone); oznaczyć można jedną albo dwie.
    function instPeople(inst) {
      const mem = new Set((inst.members || []).map(Number));
      const all = (appState.users || []).filter((u) => Number(u.user_id) > 0 && Number(u.user_id) < 9000000000);
      const ids = all.filter((u) => !mem.size || mem.has(Number(u.user_id))).map((u) => Number(u.user_id));
      for (const u of [inst.u1_id, inst.u2_id]) if (u && !ids.includes(Number(u))) ids.push(Number(u));
      return ids;
    }

    // Ustawienia pracowników są przypisane do miejsca 1/2 — zapisz je z formularza, zanim osoby zmienią miejsca.
    function syncCrewFromDom(idx) {
      const inst = appState.instances[idx];
      for (const n of [1, 2]) {
        const on = document.getElementById(`inst_${idx}_crewon${n}`), def = document.getElementById(`inst_${idx}_cd${n}`);
        if (on) inst[`crew_on_u${n}`] = on.checked;
        if (def) inst[`crew_def_u${n}`] = Number(def.value || 0);
      }
    }
    function swapCrewSlots(inst) {
      [inst.crew_on_u1, inst.crew_on_u2] = [inst.crew_on_u2, inst.crew_on_u1];
      [inst.crew_def_u1, inst.crew_def_u2] = [inst.crew_def_u2, inst.crew_def_u1];
    }

    function onInstPersonMarked(idx, uid, on) {
      const inst = appState.instances[idx];
      uid = Number(uid);
      syncCrewFromDom(idx);
      if (on) {
        if (!Number(inst.u1_id)) inst.u1_id = uid;
        else if (!Number(inst.u2_id)) inst.u2_id = uid;
        else showToast("Można oznaczyć najwyżej dwie osoby. Odznacz inną.");
      } else if (Number(inst.u1_id) === uid) {
        inst.u1_id = Number(inst.u2_id) || 0; inst.u2_id = 0; // jedyna osoba zawsze jest pierwsza
        swapCrewSlots(inst);
      } else if (Number(inst.u2_id) === uid) {
        inst.u2_id = 0;
      }
      renderInstancesEditor();
    }

    function onInstPeopleSwap(idx) {
      const inst = appState.instances[idx];
      syncCrewFromDom(idx);
      [inst.u1_id, inst.u2_id] = [inst.u2_id, inst.u1_id];
      swapCrewSlots(inst);
      renderInstancesEditor();
    }

    function buildGroupSelectHtml(idx, currentGid) {
      const groups = appState.groups || [];
      const usedElsewhere = new Set((appState.instances || []).filter((x, i) => i !== idx).map((x) => Number(x.group_id)).filter(Boolean));
      let html = `<option value="0">— wolny slot —</option>`;
      for (const g of groups) {
        if (Number(g.id) <= -1009000000000 && Number(g.id) !== Number(currentGid)) continue; // grupy symulatora
        const sel = Number(g.id) === Number(currentGid) ? "selected" : "";
        const dis = usedElsewhere.has(Number(g.id)) ? "disabled" : "";
        html += `<option value="${g.id}" ${sel} ${dis}>${escapeHtml(g.title || "Grupa bez nazwy")}${dis ? " — już użyta" : ""}</option>`;
      }
      return html;
    }

    function renderInstancesEditor() {
      const box = document.getElementById("instancesEditor");
      // zachowaj bieżące ustawienia pól, zanim przerysujemy
      (appState.instances || []).forEach((inst, idx) => {
        const t = document.getElementById(`inst_${idx}_time`);
        if (t) inst.prompt_time = t.value || inst.prompt_time;
        const evt = document.getElementById(`inst_${idx}_evtime`);
        if (evt) inst.event_time = evt.value || inst.event_time;
        const ib = document.getElementById(`inst_${idx}_init`); if (ib) inst.initial_balance = Number(ib.value || 0);
        const co1 = document.getElementById(`inst_${idx}_crewon1`); if (co1) inst.crew_on_u1 = co1.checked;
        const co2 = document.getElementById(`inst_${idx}_crewon2`); if (co2) inst.crew_on_u2 = co2.checked;
        const c1 = document.getElementById(`inst_${idx}_cd1`); if (c1) inst.crew_def_u1 = Number(c1.value || 0);
        const c2 = document.getElementById(`inst_${idx}_cd2`); if (c2) inst.crew_def_u2 = Number(c2.value || 0);
        const ah = document.getElementById(`inst_${idx}_ah`); if (ah) inst.ask_on_holidays = ah.checked;
        const mon = document.getElementById(`inst_${idx}_mon`); if (mon) inst.monthly_on = mon.checked;
        const doff = document.getElementById(`inst_${idx}_doff`); if (doff) inst.days_off = parseDaysOff(doff.value);
        const ba = document.getElementById(`inst_${idx}_ba`); if (ba) inst.balance_alert = Number(ba.value || 0);
        if (document.getElementById(`inst_${idx}_day_0`)) {
          inst.active_days_mask = DAY_LABELS.reduce((m, dl) => m | (document.getElementById(`inst_${idx}_day_${dl.d}`)?.checked ? (1 << dl.d) : 0), 0);
        }
      });
      const insts = appState.instances || [];
      {
        const usedIds = new Set(insts.filter((i) => i.group_id).map((i) => Number(i.group_id)));
        const free = (appState.groups || []).filter((g) => !usedIds.has(Number(g.id)));
        const hint = document.getElementById("instancesHint");
        if (hint) hint.innerHTML = `<b>Jak dodać kolejną grupę?</b> 1) Dodaj bota do nowej grupy na Telegramie. 2) Napisz w niej <b>/start</b>. 3) Naciśnij „🔄 Odśwież z Telegramu” — pojawi się tu nowa karta do skonfigurowania (wybierz grupę i oznacz osoby, potem „Zapisz”). Obecnie: ${usedIds.size} z ${Math.min(20, usedIds.size + free.length)} znanych grup skonfigurowanych` +
          (free.length ? `; czeka na konfigurację: ${free.map((g) => escapeHtml(g.title || String(g.id))).join(", ")}.` : ".") + ` Maksymalnie 20 grup.`;
      }
      if (instSlots() === 0) {
        box.innerHTML = '<div class="hint">Brak grup. Dodaj bota do grupy na Telegramie i napisz tam <b>/start</b> — grupa pojawi się tutaj.</div>';
        return;
      }
      box.innerHTML = Array.from({ length: instSlots() }, (_, idx) => {
        const inst = insts[idx] || { group_id: 0, u1_id: 0, u2_id: 0, active_days_mask: 0b00111110, prompt_time: "20:00" };
        const mask = Number(inst.active_days_mask || 0);
        const daysHtml = DAY_LABELS.map((dl) => {
          const checked = (mask & (1 << dl.d)) !== 0 ? "checked" : "";
          return `<label class="day-toggle"><input type="checkbox" id="inst_${idx}_day_${dl.d}" ${checked} />${dl.name}</label>`;
        }).join("");
        const title = inst.group_id ? (groupTitleById(inst.group_id) || inst.name || "Grupa") : "Nowa grupa";
        const ready = inst.group_id && inst.u1_id;
        const settling = isSettling(inst);
        const hint = !inst.group_id
          ? "Wybierz grupę, do której należy bot. Jeśli jej nie widać – dodaj bota do grupy i napisz tam /start."
          : (settling ? "Rozliczają się dwie osoby."
            : (ready ? "Oznaczona jedna osoba: wpisy, budowy i statystyki działają bez rozliczania."
                     : `Oznacz osobę z grupy (bot zna ich: ${(inst.members || []).length}). Kolejne pojawią się, gdy się odezwą.`));
        const dis = inst.group_id ? "" : "disabled";
        const open = inst._open === undefined ? !ready : inst._open;
        const pairTxt = ready ? `${[inst.u1_id, inst.u2_id].filter(Boolean).map((u) => escapeHtml(userLabelById(u) || "?")).join(" + ")} · ${escapeHtml(inst.prompt_time || "20:00")}` : "";
        const peopleRows = instPeople(inst).map((uid) => {
          const slot = Number(inst.u1_id) === uid ? 1 : (Number(inst.u2_id) === uid ? 2 : 0);
          const limit = !slot && settling; // dwie osoby już oznaczone: kolejnej nie da się zaznaczyć
          return `<label class="person-row ${slot ? "marked" : ""}">${avImg(uid, 30)}<span class="pr-name">${escapeHtml(userLabelById(uid) || "ID " + uid)}</span>${slot && settling ? `<span class="inst-badge ok">${slot}</span>` : ""}<input type="checkbox" ${slot ? "checked" : ""} ${limit || !inst.group_id ? "disabled" : ""} onchange="onInstPersonMarked(${idx}, ${uid}, this.checked)" /><span class="pr-mark">Oznacz</span></label>`;
        }).join("") || `<div class="hint">Bot nie zna jeszcze nikogo z tej grupy. Niech każdy napisze tam cokolwiek (np. /id).</div>`;
        const crewCol = (n, uid) => !uid ? "" : `
                  <div class="person-col">
                    <b>${avImg(uid, 24)} ${escapeHtml(userLabelById(uid))}</b>
                    <label class="check"><input type="checkbox" id="inst_${idx}_crewon${n}" ${inst[`crew_on_u${n}`] ? "checked" : ""} ${dis} /><span>Pytaj o pracowników przy wpisie</span></label>
                    <div class="field" style="margin:0;"><label for="inst_${idx}_cd${n}">Domyślnie pracowników</label><input type="number" min="0" max="9" step="1" id="inst_${idx}_cd${n}" value="${Number(inst[`crew_def_u${n}`] || 0)}" ${dis} /></div>
                  </div>`;
        return `
          <details class="instance-card" ${open ? "open" : ""} ontoggle="onInstToggle(${idx}, this.open)">
            <summary class="inst-sum">
              <span class="status-dot ${ready ? "ok" : ""}"></span>
              <span class="inst-num">#${idx + 1}</span>
              ${avImg(inst.group_id, 28, false)}
              <span class="inst-name">${escapeHtml(title)}${pairTxt ? `<small>${pairTxt}</small>` : ""}</span>
              <span class="inst-badge ${ready ? "ok" : ""}">${ready ? "gotowa" : "do skonfigurowania"}</span>
            </summary>
            <div class="inst-body">
              <div class="hint" style="margin:0 0 4px;">${hint}</div>
              ${inst.bot_can_delete === false ? `<div class="hint warn" style="margin:0 0 6px;">⚠️ Bot nie może usuwać wiadomości w tej grupie, więc naciśnięcia przycisków klawiatury zostają w czacie. Ustaw bota jako administratora grupy z prawem „Usuwanie wiadomości”.</div>` : ""}

              <section class="isec">
                <h4>Grupa</h4>
                <div class="field" style="margin:0;">
                  <label for="inst_${idx}_gsel">Grupa Telegram</label>
                  <select id="inst_${idx}_gsel" onchange="onGroupPicked(${idx})">${buildGroupSelectHtml(idx, inst.group_id)}</select>
                </div>
              </section>

              <section class="isec">
                <h4>Osoby w grupie</h4>
                <div class="hint" style="margin:0 0 8px;">Oznacz jedną osobę (wpisy i statystyki bez rozliczania) albo dwie (dodatkowo bilans i rozliczanie). Najwyżej dwie.</div>
                <input type="hidden" id="inst_${idx}_u1" value="${Number(inst.u1_id || 0)}" /><input type="hidden" id="inst_${idx}_u2" value="${Number(inst.u2_id || 0)}" />
                <div class="people-list">${peopleRows}</div>
                ${settling ? `<div style="margin-top:8px;"><button type="button" onclick="onInstPeopleSwap(${idx})" title="Zmienia znak bilansu: dodatni = osoba 1 ma do odpracowania">⇄ Zamień kolejność (osoba 1 ↔ 2)</button></div>` : ""}
                <div class="pair-cols" style="margin-top:10px;">${crewCol(1, inst.u1_id)}${crewCol(2, inst.u2_id)}</div>
              </section>

              <section class="isec">
                <h4>Rozliczenie</h4>
                <div class="row2">
                  <div class="field" style="margin:0;">
                    <label for="inst_${idx}_init">Bilans początkowy (dni)</label>
                    <input type="number" step="1" min="-999" max="999" id="inst_${idx}_init" value="${Number(inst.initial_balance || 0)}" ${dis || (settling ? "" : "disabled")} />
                  </div>
                  <div class="field" style="margin:0;">
                    <label for="inst_${idx}_ba">Powiadom grupę przy bilansie (dni)</label>
                    <input type="number" min="0" max="999" step="1" id="inst_${idx}_ba" value="${Number(inst.balance_alert || 0)}" ${dis || (settling ? "" : "disabled")} />
                  </div>
                </div>
                ${settling
                  ? `<div class="hint" style="margin:6px 0 0;">Bilans dodatni: ${escapeHtml(userLabelById(inst.u1_id) || "osoba 1")} odpracowuje${forW("o")}${escapeHtml(userLabelById(inst.u2_id) || "osoba 2")}. Powiadomienie: 0 = wyłączone.</div>`
                  : `<div class="hint" style="margin:6px 0 0;">Rozliczanie włączy się po oznaczeniu drugiej osoby. Do tego czasu bilansu nie ma, a wpisy, budowy i statystyki działają normalnie.</div>`}
              </section>

              <section class="isec">
                <h4>Harmonogram</h4>
                <div class="sched-row">
                  <div class="field" style="margin:0;">
                    <label for="inst_${idx}_time">Pytam o godzinie</label>
                    <input type="time" id="inst_${idx}_time" value="${escapeHtml(inst.prompt_time || "20:00")}" />
                  </div>
                  <div class="field" style="margin:0;">
                    <label for="inst_${idx}_evtime">Przypominam o wydarzeniach o</label>
                    <input type="time" id="inst_${idx}_evtime" value="${escapeHtml(inst.event_time || "07:00")}" />
                  </div>
                  <div class="field" style="margin:0;flex:1;min-width:0;">
                    <label>W dni</label>
                    <div class="days-row">${daysHtml}</div>
                  </div>
                </div>
                <label class="check" style="margin-top:12px;"><input type="checkbox" id="inst_${idx}_ah" ${inst.ask_on_holidays ? "checked" : ""} ${dis} /><span>Pytaj także w polskie święta<small class="hint">Domyślnie w święta bot nie pyta.</small></span></label>
                <div class="field" style="margin:12px 0 0;">
                  <label for="inst_${idx}_doff">Dodatkowe dni wolne</label>
                  <input type="text" id="inst_${idx}_doff" placeholder="RRRR-MM-DD, RRRR-MM-DD" value="${escapeHtml((inst.days_off || []).join(", "))}" ${dis} />
                </div>
              </section>

              <section class="isec">
                <h4>Powiadomienia</h4>
                <label class="check"><input type="checkbox" id="inst_${idx}_mon" ${inst.monthly_on !== false ? "checked" : ""} ${dis} /><span>Podsumowanie miesiąca w grupie<small class="hint">Wysyłane 1. dnia miesiąca, ok. 9:00.</small></span></label>
              </section>
            </div>
          </details>
        `;
      }).join("");
    }

    function parseDaysOff(text) {
      return String(text || "").split(/[\s,;]+/).filter((d) => /^\d{4}-\d{2}-\d{2}$/.test(d));
    }

    async function saveConfig() {
      const users = collectUsersPoolFromForm();
      const adminId = Number(appState.admin_id) || 0;

      const instances = Array.from({ length: instSlots() }, (_, idx) => {
        const gid = Number(document.getElementById(`inst_${idx}_gsel`)?.value || 0);
        const activeDays = DAY_LABELS
          .filter((dl) => document.getElementById(`inst_${idx}_day_${dl.d}`)?.checked)
          .map((dl) => dl.d);
        return {
          group_id: gid,
          u1_id: Number(document.getElementById(`inst_${idx}_u1`)?.value || 0),
          u2_id: Number(document.getElementById(`inst_${idx}_u2`)?.value || 0),
          prompt_time: document.getElementById(`inst_${idx}_time`)?.value || "20:00",
          event_time: document.getElementById(`inst_${idx}_evtime`)?.value || "07:00",
          initial_balance: Number(document.getElementById(`inst_${idx}_init`)?.value || 0),
          crew_on_u1: !!document.getElementById(`inst_${idx}_crewon1`)?.checked,
          crew_on_u2: !!document.getElementById(`inst_${idx}_crewon2`)?.checked,
          crew_def_u1: Number(document.getElementById(`inst_${idx}_cd1`)?.value || 0),
          crew_def_u2: Number(document.getElementById(`inst_${idx}_cd2`)?.value || 0),
          ask_on_holidays: !!document.getElementById(`inst_${idx}_ah`)?.checked,
          monthly_on: document.getElementById(`inst_${idx}_mon`) ? document.getElementById(`inst_${idx}_mon`).checked : true,
          days_off: parseDaysOff(document.getElementById(`inst_${idx}_doff`)?.value || ""),
          balance_alert: Number(document.getElementById(`inst_${idx}_ba`)?.value || 0),
          active_days: activeDays
        };
      });

      for (let i = 0; i < instances.length; i++) {
        const old = (appState.instances || [])[i] || {};
        const oldGid = old._orig !== undefined ? old._orig : old.group_id;
        if (Number(oldGid || 0) !== 0 && Number(oldGid) !== instances[i].group_id && (old.entries || []).length > 0) {
          if (!(await askConfirm(`Zmiana grupy nr ${i + 1} usunie wpisy poprzedniej grupy (${(old.entries || []).length}). Kontynuować?`, "Kontynuuj", true))) return;
        }
      }

      const payload = {
        tg_token: document.getElementById("tgToken").value.trim(),
        admin_id: adminId,
        users,
        instances
      };

      try {
        const res = await fetch("/api/config", {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify(payload)
        });
        const data = await res.json();
        if (!res.ok || !data.ok) throw new Error();
        if (data.restarting) {
          showToast("Zapisano konfigurację. Usługa uruchamia się ponownie…");
        } else {
          await loadState("data").catch(() => {});
          renderConfigForm();
          showToast("Zapisano konfigurację");
        }
      } catch {
        showToast("Nie udało się zapisać konfiguracji");
      }
    }

    function forW(k) {
      return k === "k" ? ", dla " : " dla ";
    }

    // ---- diagnostyka ----
    function fmtBytes(n) {
      if (typeof n !== "number") return "-";
      if (n > 1 << 30) return (n / (1 << 30)).toFixed(1) + " GB";
      if (n > 1 << 20) return (n / (1 << 20)).toFixed(1) + " MB";
      return Math.round(n / 1024) + " KB";
    }

    async function loadDiag(force = false) {
      try {
        const res = await fetch("/api/diag");
        if (!res.ok) return;
        const d = await res.json();
        const rows = [];
        if (d.alpine) rows.push(["Alpine Linux", d.alpine]);
        if (d.db_size !== undefined) rows.push(["Baza danych", `${fmtBytes(d.db_size)}${d.schema ? " (schemat v" + d.schema + ")" : ""}`]);
        if (d.disk_total) rows.push(["Dysk (wolne / całość)", `${fmtBytes(d.disk_free)} / ${fmtBytes(d.disk_total)}`]);
        document.getElementById("dgInfo").innerHTML = rows.map(([k, v]) => `<div><strong>${escapeHtml(k)}:</strong> ${escapeHtml(String(v))}</div>`).join("");
        const log = document.getElementById("dgLog");
        const atEnd = force || log.dataset.init !== "1" || (log.scrollHeight - log.scrollTop - log.clientHeight < 40);
        log.textContent = d.log || d.log_error || "(brak logu)";
        log.dataset.init = "1";
        if (atEnd) log.scrollTop = log.scrollHeight; // zostaje na dole, dopóki nie przewiniesz w górę
      } catch {}
    }

    // ---- dziennik zmian ----
    let auditLimit = 200;
    let auditSeq = 0;
    let auditRowsData = [];

    function auditGroupId() { return Number(document.getElementById("auditGroup").value || 0); }

    async function loadAudit(reset = false) {
      const sel = document.getElementById("auditGroup");
      if (reset === true) auditLimit = 200;
      const gi = (appState.instances || []).filter((i) => i.group_id);
      if (sel.options.length !== gi.length + 1) {
        const keep = sel.value;
        sel.innerHTML = `<option value="0">Wszystkie grupy</option>` + gi.map((i) =>
          `<option value="${i.group_id}">${escapeHtml(i.name || String(i.group_id))}</option>`).join("");
        sel.value = keep || "0";
      }
      const seq = ++auditSeq; // odpowiedzi mogą wracać w innej kolejności — liczy się tylko ostatnie zapytanie
      try {
        const res = await fetch(`/api/audit?limit=${auditLimit}&group_id=${encodeURIComponent(sel.value || 0)}`);
        if (!res.ok) return;
        const rowsNow = (await res.json()).rows || [];
        if (seq !== auditSeq) return;
        auditRowsData = rowsNow;
        renderAudit(reset === true);
      } catch {}
    }

    function loadAuditMore() { auditLimit = Math.min(5000, auditLimit + 400); loadAudit(); }

    function renderAudit(forceEnd = false) {
      const src = document.getElementById("auditSrc").value;
      const q = document.getElementById("auditQ").value.trim().toLowerCase();
      const rows = auditRowsData.filter((r) => (!src || r.source === src) &&
        (!q || `${r.ts} ${r.actor} ${r.action} ${r.detail}`.toLowerCase().includes(q)));
      const box = document.getElementById("auditRows");
      const atEnd = box.dataset.init !== "1" || (box.scrollHeight - box.scrollTop - box.clientHeight < 40);
      const prevFromBottom = box.scrollHeight - box.scrollTop;
      box.innerHTML = rows.slice().reverse().map((r) =>
        `<div style="background:var(--card);border:1px solid var(--border);border-radius:10px;padding:8px 10px;">` +
        `<div class="hint" style="margin:0 0 2px;">${escapeHtml(r.ts)} · ${r.source === "panel" ? "🖥 panel" : "💬 Telegram"}${r.actor ? " · " + escapeHtml(r.actor) : ""} · <b style="color:var(--text);">${escapeHtml(r.action)}</b></div>` +
        `<div style="overflow-wrap:anywhere;">${escapeHtml(r.detail)}</div></div>`).join("") || '<span class="hint">Brak pasujących zmian.</span>';
      box.dataset.init = "1";
      if (atEnd || forceEnd) box.scrollTop = box.scrollHeight; // jak log usługi: zostaje na dole, dopóki nie przewiniesz w górę
      else box.scrollTop = box.scrollHeight - prevFromBottom;
      document.getElementById("auditCount").textContent = `Pokazano ${rows.length} z ${auditRowsData.length} wczytanych`;
      document.getElementById("auditMore").style.display = auditRowsData.length >= auditLimit && auditLimit < 5000 ? "" : "none";
    }

    function exportAudit(fmt) {
      const a = document.createElement("a");
      a.href = `/api/audit.csv?group_id=${encodeURIComponent(auditGroupId())}&format=${fmt}`;
      a.download = "";
      document.body.appendChild(a); a.click(); a.remove();
      showToast("Pobieram dziennik (" + fmt.toUpperCase() + ")…");
    }

    // ---- kopie dzienne ----
    async function loadBackupStatus() {
      try {
        const res = await fetch("/api/backup/status");
        if (!res.ok) return;
        const d = await res.json();
        document.getElementById("bkDir").textContent = d.dir || "-";
        document.getElementById("bkDaily").checked = !!d.daily;
        document.getElementById("bkKeep").value = d.keep_days || 60;
        const last = d.last;
        document.getElementById("bkLast").textContent = last
          ? `Ostatnia kopia: ${last.at} (${last.reason}) — ${last.ok ? "OK" : "BŁĄD: " + last.local}`
          : "Jeszcze nie wykonano kopii.";
        const sel = document.getElementById("bkSelect");
        sel.innerHTML = (d.files || []).map((f) =>
          `<option value="${escapeHtml(f.name)}">${escapeHtml(f.name)} — ${Math.round(f.size / 1024)} KB · ${escapeHtml(f.modified)}</option>`).join("") || '<option value="">(brak kopii na serwerze)</option>';
      } catch {}
    }

    async function saveBackupConfig() {
      const { res, data } = await postJson("/api/backup/config", { daily: document.getElementById("bkDaily").checked, keep_days: Number(document.getElementById("bkKeep").value || 0) });
      showToast(res.ok ? "Zapisano ustawienia kopii zapasowej" : (data.err || "Nie udało się zapisać ustawień"));
      loadBackupStatus();
    }

    async function runBackupNow() {
      const { res, data } = await postJson("/api/backup/run");
      showToast(res.ok && data.ok ? "Kopia zapasowa gotowa" : (data.err || (data.result && data.result.local) || "Nie udało się wykonać kopii zapasowej"));
      loadBackupStatus();
    }

    // ---- aktualizacje ----
    let updTimer = null;
    let updLoaded = false;

    async function loadUpdateState() {
      try {
        const res = await fetch("/api/system/update");
        if (!res.ok) return null;
        const d = await res.json();
        renderUpdate(d);
        return d;
      } catch { return null; }
    }

    function renderUpdate(d) {
      const app = d.app || {}, apk = d.alpine || {}, job = d.job || {};
      const $ = (id) => document.getElementById(id);
      let t = `zainstalowana ${d.version || "?"}`;
      if (app.error) t += ` — nie udało się sprawdzić wydań (${app.error})`;
      else if (app.latest) t += app.available ? ` — dostępna nowsza: ${app.latest.tag}` : " — to najnowsza wersja";
      else t += " — kliknij „Sprawdź aktualizacje”";
      if (app.checked_at) t += ` (sprawdzono ${app.checked_at})`;
      if (!app.supported) t = `zainstalowana ${d.version || "?"} — aktualizacja programu niedostępna w tej instalacji`;
      $("updAppText").textContent = t;
      $("updNotes").textContent = app.available && app.latest && app.latest.notes ? app.latest.notes : "";
      $("updAppBtn").style.display = app.available && !job.running ? "" : "none";
      const n = (apk.packages || []).length;
      let a = "-";
      if (!apk.supported) a = "aktualizacja systemu niedostępna w tej instalacji";
      else if (apk.error) a = `błąd sprawdzania (${apk.error})`;
      else if (apk.checked_at) a = n ? `${n} pakiet(ów) do aktualizacji` : "system aktualny";
      else a = "kliknij „Sprawdź aktualizacje”";
      if (apk.checked_at && !apk.error) a += ` (sprawdzono ${apk.checked_at})`;
      $("updApkText").textContent = a;
      const lst = $("updApkList");
      lst.style.display = n ? "" : "none";
      lst.textContent = (apk.packages || []).join("\n");
      $("updApkBtn").style.display = n && !job.running ? "" : "none";
      const log = $("updLog");
      log.style.display = job.log ? "" : "none";
      log.textContent = job.log || "";
      log.scrollTop = log.scrollHeight;
      $("updCheckBtn").disabled = !!job.running;
    }

    function pollUpdate() {
      if (updTimer) clearInterval(updTimer);
      updTimer = setInterval(async () => {
        const d = await loadUpdateState();
        if (!d) return; // usługa mogła się właśnie restartować
        if (!d.job.running) {
          clearInterval(updTimer); updTimer = null;
          if (d.job.kind === "app" && d.job.ok === true && /uruchamia się ponownie/.test(d.job.log || "")) waitForRestart();
        }
      }, 1500);
    }

    async function waitForRestart() {
      showToast("Usługa uruchamia się ponownie…");
      await new Promise((r) => setTimeout(r, 3500));
      for (let i = 0; i < 60; i++) {
        try {
          const res = await fetch("/api/state", { cache: "no-store" });
          if (res.ok) { location.reload(); return; }
        } catch {}
        await new Promise((r) => setTimeout(r, 2000));
      }
      showToast("Usługa nie odpowiada. Sprawdź, czy serwer działa (kontener w Proxmoxie)");
    }

    // Własne okienko potwierdzenia zamiast confirm() (nie blokuje strony, pasuje do reszty panelu).
    let confirmResolve = null;

    function askConfirm(text, okLabel = "OK", danger = false) {
      return new Promise((resolve) => {
        if (confirmResolve) confirmResolve(false);
        confirmResolve = resolve;
        document.getElementById("confirmText").textContent = text;
        const ok = document.getElementById("confirmOk");
        ok.textContent = okLabel;
        ok.className = danger ? "danger" : "primary";
        document.getElementById("confirmBackdrop").classList.remove("hidden");
        ok.focus();
      });
    }

    // Własne okienko z polem tekstowym zamiast prompt(); zwraca wpisany tekst albo null po anulowaniu.
    async function askText(text, value = "", okLabel = "OK") {
      const input = document.getElementById("confirmInput");
      input.value = value;
      input.classList.remove("hidden");
      const p = askConfirm(text, okLabel);
      input.focus(); input.select();
      const ok = await p;
      const v = input.value;
      input.classList.add("hidden");
      return ok ? v : null;
    }

    function closeConfirm(result) {
      document.getElementById("confirmBackdrop").classList.add("hidden");
      const r = confirmResolve; confirmResolve = null;
      if (r) r(result);
    }

    document.addEventListener("keydown", (ev) => {
      if (ev.key === "Escape" && confirmResolve) closeConfirm(false);
      else if (ev.key === "Escape") { closeNoteModal(); closeSiteModal(); }
    });

    async function postJson(url, body) {
      const res = await fetch(url, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body || {}) });
      let data = {};
      try { data = await res.json(); } catch {}
      return { res, data };
    }

    async function checkUpdates() {
      const { res, data } = await postJson("/api/system/update/check");
      if (!res.ok) { showToast(data.err || "Nie udało się uruchomić sprawdzania"); return; }
      await loadUpdateState();
      pollUpdate();
    }

    async function applyUpdate(target) {
      const what = target === "app" ? "nową wersję Brygadzisty (usługa uruchomi się ponownie, przerwa kilka sekund)" : "aktualizacje systemu Alpine";
      if (!(await askConfirm(`Zainstalować ${what}?`, "Zainstaluj"))) return;
      const { res, data } = await postJson("/api/system/update/apply", { target });
      if (!res.ok) { showToast(data.err || "Nie udało się rozpocząć aktualizacji"); return; }
      await loadUpdateState();
      pollUpdate();
    }

    async function restartService() {
      if (!(await askConfirm("Zrestartować usługę Brygadzista? Przerwa potrwa kilka sekund.", "Zrestartuj"))) return;
      const { res, data } = await postJson("/api/system/restart");
      if (!res.ok) { showToast(data.err || "Restart niedostępny"); return; }
      waitForRestart();
    }

    function instSlots() {
      const used = new Set((appState.instances || []).filter((i) => i.group_id).map((i) => Number(i.group_id)));
      const unused = (appState.groups || []).filter((g) => !used.has(Number(g.id))).length;
      return Math.min(20, used.size + unused);
    }

    function renderDiagnostics() {
      const d = appState.diag || {};
      if (!updLoaded) { updLoaded = true; loadUpdateState(); loadBackupStatus(); loadDiag(); loadAudit(); }
      document.getElementById("diagIp").textContent = d.ip || "-";
      document.getElementById("diagFw").textContent = d.fw || "-";
      document.getElementById("diagMode").textContent = d.mode || "-";
      document.getElementById("diagHeap").textContent =
        typeof d.free_heap === "number" ? `${(d.free_heap / 1048576).toFixed(1)} MB` : "-";
      document.getElementById("diagNtp").textContent = d.ntp_time || "-";
      const tgTxt = d.tg_bot ? `@${d.tg_bot}, ostatnia udana wymiana: ${d.tg_ok_ago_s >= 0 ? d.tg_ok_ago_s + " s temu" : "brak"}${d.tg_sees_all === false ? " (tryb prywatności: widzi tylko komendy i odpowiedzi)" : ""}` : "brak połączenia z Telegramem";
      document.getElementById("diagTg").textContent = tgTxt;
      document.getElementById("diagPairRow").style.display = d.pair_code ? "" : "none";
      document.getElementById("diagPair").textContent = d.pair_code || "-";
      const logo = document.getElementById("brandLogo");
      if (logo && d.tg_bot_id && logo.dataset.bot !== String(d.tg_bot_id)) {
        const img = new Image();
        img.onload = () => { logo.dataset.bot = String(d.tg_bot_id); logo.innerHTML = ""; img.style.cssText = "width:100%;height:100%;border-radius:50%;object-fit:cover;"; logo.appendChild(img); };
        img.src = `/api/avatar?id=${d.tg_bot_id}`;
      }
      const badge = document.getElementById("brandBot");
      if (badge) badge.textContent = d.tg_bot ? `@${d.tg_bot} • online` : "bot offline";
    }

    async function refreshDiagnostics(silent = false) {
      try {
        await loadState("diag");
        renderDiagnostics();
        if (!silent) showToast("Zaktualizowano diagnostykę");
      } catch {
        renderDiagnostics();
        if (!silent) showToast("Brak połączenia z urządzeniem");
      }
    }

    function downloadSelectedBackup() {
      const name = document.getElementById("bkSelect").value;
      if (!name) { showToast("Brak kopii na serwerze"); return; }
      const a = document.createElement("a");
      a.href = `/api/backup/file?name=${encodeURIComponent(name)}`;
      a.download = name;
      document.body.appendChild(a); a.click(); a.remove();
    }

    function downloadBackupZip() {
      const a = document.createElement("a");
      a.href = "/api/backup.zip";
      a.download = "";
      document.body.appendChild(a); a.click(); a.remove();
      showToast("Pobieram kopię zapasową…");
    }

    // Odczyt archiwum ZIP bez kompresji (metoda 0) — taki format tworzy serwer.
    function readZipStore(buf) {
      const dv = new DataView(buf);
      let eocd = -1;
      for (let i = buf.byteLength - 22; i >= Math.max(0, buf.byteLength - 70000); i--) { if (dv.getUint32(i, true) === 0x06054b50) { eocd = i; break; } }
      if (eocd < 0) throw new Error("To nie jest poprawny plik ZIP");
      const count = dv.getUint16(eocd + 10, true);
      let p = dv.getUint32(eocd + 16, true);
      const out = {};
      for (let n = 0; n < count; n++) {
        if (dv.getUint32(p, true) !== 0x02014b50) throw new Error("Uszkodzone archiwum");
        const method = dv.getUint16(p + 10, true);
        const csize = dv.getUint32(p + 20, true);
        const nlen = dv.getUint16(p + 28, true), elen = dv.getUint16(p + 30, true), clen = dv.getUint16(p + 32, true);
        const lho = dv.getUint32(p + 42, true);
        const name = new TextDecoder().decode(new Uint8Array(buf, p + 46, nlen));
        if (method !== 0) throw new Error("Obsługiwane są tylko archiwa utworzone przez Brygadzistę (bez kompresji)");
        const lnlen = dv.getUint16(lho + 26, true), lelen = dv.getUint16(lho + 28, true);
        out[name] = new TextDecoder().decode(new Uint8Array(buf, lho + 30 + lnlen + lelen, csize));
        p += 46 + nlen + elen + clen;
      }
      return out;
    }

    async function restoreFromZip() {
      const file = document.getElementById("restoreZipFile")?.files?.[0];
      if (!file) { showToast("Wybierz plik ZIP z kopią zapasową"); return; }
      if (!(await askConfirm("Przywrócić konfigurację i wszystkie grupy z archiwum? Obecne dane zostaną nadpisane.", "Przywróć", true))) return;
      try {
        const files = readZipStore(await file.arrayBuffer());
        if (!files["config.json"]) throw new Error("W archiwum brak config.json");
        const post = async (url, body) => {
          const r = await fetch(url, { method: "POST", headers: { "Content-Type": "application/json" }, body });
          const d = await r.json().catch(() => ({}));
          if (!r.ok || d.ok === false) throw new Error(d.err || "Błąd przywracania");
          return d;
        };
        const cfg = await post("/api/config/restore", files["config.json"]);
        if (cfg.restarting) { showToast("Przywrócono konfigurację. Urządzenie się restartuje, wpisy wczytam za chwilę…"); await new Promise((r) => setTimeout(r, 15000)); }
        let n = 0;
        for (const name of Object.keys(files)) {
          const m = name.match(/^inst_(-?\d+)\.json$/);
          if (!m) continue;
          await post(`/api/restore?group_id=${m[1]}`, files[name]);
          n++;
        }
        await loadInitialState();
        renderAll();
        showToast(`Przywrócono konfigurację i grupy: ${n}`);
      } catch (e) {
        showToast(e.message || "Błąd przywracania z ZIP");
      }
    }


    loadInitialState();
