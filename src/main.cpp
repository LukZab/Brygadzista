#include <Arduino.h>
#include <WiFi.h>
#include <WiFiClientSecure.h>
#include <HTTPClient.h>
#include <functional>
#include <algorithm>
#include <WebServer.h>
#include <DNSServer.h>
#include <ESPmDNS.h>
#include <LittleFS.h>
#include <ArduinoJson.h>
#include <time.h>
#include <stdlib.h>
#include <vector>

// ============================================================================
// 1. STAŁE I STRUKTURY DANYCH
// ============================================================================
static const char* AP_SSID = "Brygadzista-Setup";
static const char* AP_PASS = "brygadzista123";
static const char* FW_VERSION = "1.1.0";   // wersja firmware (diagnostyka WebUI, backup_info.json)
static const char* CONFIG_PATH = "/config.json";
static const byte DNS_PORT = 53;
static const size_t MAX_INSTANCES = 3;
static const size_t MAX_USERS = 12;     // pula osób rozpoznanych przez bota (id + imię)
static const size_t MAX_MEMBERS = 12;   // osoby widziane w jednej grupie

static const char* TG_OFFSET_PATH = "/tg_offset.txt";
static const int64_t SIM_GROUP_MAX = -1009000000000LL;  // grupy testowe symulatora (tylko ENABLE_SIM)

enum AwaitStep : uint8_t { AW_NONE = 0, AW_TYPE = 1, AW_HOST = 2, AW_NOTE = 3, AW_NEWSITE = 4, AW_CREW = 5 };

struct UserSlot {
  int64_t user_id = 0;
  String label;      // ręczna nazwa (opcjonalna, ma pierwszeństwo)
  String tg_name;    // imię i nazwisko pobrane z Telegrama
};

struct KnownGroup {
  int64_t id = 0;
  String title;
};

struct FtpConfig {
  String host;
  uint16_t port = 21;
  String user;
  String password;
  String dir = "/Brygadzista/backups";
  bool on_change = true;
  String last_status = "brak";
};

struct EntryItem {
  String id;
  String date;            // YYYY-MM-DD
  String time_str;        // HH:MM
  String type;            // "together" (target_id = gospodarz), "alone" (actor pracuje na rzecz target_id), "solo", "settlement"
  int64_t actor_id = 0;
  int64_t target_id = 0;
  String note;            // nazwa budowy (kopia z listy budów)
  uint16_t site_id = 0;   // budowa przypisana do wpisu (0 = brak)
  String status = "active"; // "active", "auto", "cancelled"
  bool auto_pending = false;
  uint8_t crew = 0;       // pracownicy osoby wykonującej (alone/solo: actor; together: gość) — liczą się do bilansu i statystyk
  uint8_t crew_host = 0;  // pracownicy gospodarza przy together (tylko statystyki budowy)
  int delta = 0;
};

struct Site {
  uint16_t id = 0;
  String name;
  String norm;            // nazwa znormalizowana (do wykrywania duplikatów)
  int64_t owner_id = 0;   // osoba, do której należy budowa
  uint32_t last_seq = 0;  // ostatnie użycie (do sortowania)
};

struct PendingTwoPersonAction {
  bool active = false;
  String action; // "zero" lub "clean"
  int64_t initiator_id = 0;
  bool confirmed_u1 = false;
  bool confirmed_u2 = false;
  time_t expires_at = 0;
};

struct AwaitingNoteState {
  bool active = false;
  uint8_t step = AW_NONE;
  String type;
  int64_t actor_id = 0;
  int64_t target_id = 0;
  bool fixing_yesterday_auto = false;
  String target_date;
  String target_entry_id;
  int64_t prompt_msg_id = 0;     // wiadomość z pytaniem (do edycji po wyborze)
  uint8_t crew = 0;
  uint8_t crew_host = 0;
  std::vector<String> suggested_notes;
  String pending_new_site;       // nazwa wpisana podczas wyszukiwania (przycisk „Dodaj nową”)
};

struct InstanceState {
  int64_t group_id = 0;
  String name;                   // tytuł grupy z Telegrama
  std::vector<int64_t> members;  // osoby widziane w tej grupie (kandydaci na u1/u2)

  int64_t u1_id = 0;
  int64_t u2_id = 0;
  uint8_t active_days_mask = 0b00111110; // Pn=1..Nd=7
  String prompt_time = "20:00";

  int balance = 0;
  bool crew_on = false;      // czy bot pyta o pracowników przy wpisie
  uint8_t crew_def_u1 = 0;   // domyślna liczba pracowników osoby 1 / 2 (podpowiedź)
  uint8_t crew_def_u2 = 0;
  int initial_balance = 0;   // bilans początkowy ustawiany przez admina (liczony, dopóki nie ma rozliczenia)
  String cycle_start_date = "1970-01-01";
  uint32_t seq_counter = 0;

  bool reminded_t = false;
  bool reminded_t1 = false;
  bool auto_t2_done = false;
  bool yesterday_prompted = false;
  String last_sched_date;

  PendingTwoPersonAction pending;
  AwaitingNoteState await_u1;
  AwaitingNoteState await_u2;

  std::vector<EntryItem> entries;
  std::vector<Site> sites;
  uint16_t next_site_id = 1;
  bool kb_sent = false;  // czy wysłano już klawiaturę-menu (tylko w pamięci)
  int64_t pair_a = 0;   // para, do której należy obecny bilans (zmiana pary = nowy cykl)
  int64_t pair_b = 0;
};

struct GlobalConfig {
  String wifi_ssid;
  String wifi_pass;
  String mdns_name = "brygadzista";
  String tg_token;
  int64_t admin_id = 0;
  bool privacy_warned = false;
  UserSlot users[MAX_USERS];
  FtpConfig ftp;
};

GlobalConfig g_cfg;
std::vector<KnownGroup> g_groups;   // grupy, do których należy bot
static const size_t MAX_GROUPS = 12;
InstanceState g_inst[MAX_INSTANCES];
WebServer g_server(80);
DNSServer g_dnsServer;

bool g_ap_mode = false;
bool g_pending_restart = false;
unsigned long g_restart_at_ms = 0;

int64_t g_tg_update_offset = 0;
bool g_offset_known = false;
bool g_commands_registered = false;
bool g_users_dirty = false;
String g_pair_code;
unsigned long g_last_poll_ms = 0;
unsigned long g_last_sched_ms = 0;

// ============================================================================
// 2. CZAS, IDENTYFIKATORY I NORMALIZACJA
// ============================================================================
// Czy zegar został zsynchronizowany z NTP (bez tego nie zapisujemy wpisów ani nie uruchamiamy harmonogramu).
bool timeValid() {
  return time(nullptr) > 1700000000L;
}

// Odczyt liczby 64-bitowej z JSON. UWAGA: `v | 0` zwraca int i dla ID > 2^31 daje 0 (ID grup/użytkowników Telegrama).
static inline int64_t jI64(JsonVariantConst v, int64_t def = 0) {
  return v.is<int64_t>() ? v.as<int64_t>() : def;
}

String currentDateStr() {
  struct tm ti;
  if (!getLocalTime(&ti, 200)) return "1970-01-01";
  char buf[16];
  strftime(buf, sizeof(buf), "%Y-%m-%d", &ti);
  return String(buf);
}

String currentTimeStr() {
  struct tm ti;
  if (!getLocalTime(&ti, 200)) return "08:00";
  char buf[8];
  strftime(buf, sizeof(buf), "%H:%M", &ti);
  return String(buf);
}

String currentDateTimeStr() {
  struct tm ti;
  if (!getLocalTime(&ti, 200)) return currentDateStr() + " " + currentTimeStr();
  char buf[24];
  strftime(buf, sizeof(buf), "%Y-%m-%d %H:%M:%S", &ti);
  return String(buf);
}

String dateDaysAgoStr(int daysBack) {
  if (daysBack < 0) daysBack = 0;
  time_t now;
  time(&now);
  if (now <= 100000) return "1970-01-01";
  time_t target = now - (time_t)daysBack * 86400L;
  struct tm ti;
  localtime_r(&target, &ti);
  char buf[16];
  strftime(buf, sizeof(buf), "%Y-%m-%d", &ti);
  return String(buf);
}

int currentMinutesOfDay() {
  struct tm ti;
  if (!getLocalTime(&ti, 200)) return 8 * 60;
  return ti.tm_hour * 60 + ti.tm_min;
}

int currentDayOfWeekMon1() {
  struct tm ti;
  if (!getLocalTime(&ti, 200)) return 3;
  return (ti.tm_wday == 0) ? 7 : ti.tm_wday;
}

int parseTimeToMinutes(const String& hhmm) {
  int colon = hhmm.indexOf(':');
  if (colon < 0) return 20 * 60;
  return hhmm.substring(0, colon).toInt() * 60 + hhmm.substring(colon + 1).toInt();
}

time_t nowEpoch() {
  time_t now;
  time(&now);
  return now;
}

String makeGeneratedEntryId(const String& prefix, int64_t suffixNum) {
  return prefix + String((long)nowEpoch()) + "_" + String((long)suffixNum) + "_" + String((long)random(100, 999));
}

String sanitizeMdnsHost(const String& raw) {
  String m = raw;
  m.trim();
  m.toLowerCase();
  String out;
  for (size_t i = 0; i < m.length(); ++i) {
    char c = m[i];
    if ((c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '-') out += c;
  }
  return out.isEmpty() ? String("brygadzista") : out;
}

String nameForUserId(int64_t uid) {
  for (size_t i = 0; i < MAX_USERS; ++i) {
    if (g_cfg.users[i].user_id == uid && uid != 0) {
      if (g_cfg.users[i].label.length() > 0) {
        return g_cfg.users[i].label + " (" + String((long long)uid) + ")";
      }
      return "ID " + String((long long)uid);
    }
  }
  return uid == 0 ? "-" : ("ID " + String((long long)uid));
}

// Krótka nazwa do komunikatów bota (bez ID).
// Nazwa do komunikatów: ręczna etykieta, a gdy jej brak — imię i nazwisko z Telegrama.
String shortName(int64_t uid) {
  for (size_t i = 0; i < MAX_USERS; ++i) {
    if (g_cfg.users[i].user_id == uid && uid != 0) {
      if (g_cfg.users[i].label.length() > 0) return g_cfg.users[i].label;
      if (g_cfg.users[i].tg_name.length() > 0) return g_cfg.users[i].tg_name;
    }
  }
  return uid == 0 ? String("-") : ("ID " + String((long long)uid));
}

// Dodaje/aktualizuje osobę w puli rozpoznanych użytkowników (imię i nazwisko z Telegrama są zawsze odświeżane).
void upsertUser(int64_t uid, const String& tgName) {
  if (uid == 0) return;
  for (size_t i = 0; i < MAX_USERS; ++i) {
    if (g_cfg.users[i].user_id == uid) {
      if (!tgName.isEmpty() && g_cfg.users[i].tg_name != tgName) { g_cfg.users[i].tg_name = tgName; g_users_dirty = true; }
      return;
    }
  }
  for (size_t i = 0; i < MAX_USERS; ++i) {
    if (g_cfg.users[i].user_id == 0) {
      g_cfg.users[i].user_id = uid;
      g_cfg.users[i].label = "";
      g_cfg.users[i].tg_name = tgName;
      g_users_dirty = true;
      return;
    }
  }
  Serial.printf("[USERS] pula pelna (%u) - pomijam %lld\n", (unsigned)MAX_USERS, (long long)uid);
}

// Imię i nazwisko z obiektu "from"/"user" Telegrama (w ostateczności @username).
String tgFullName(JsonObjectConst u) {
  String fn = u["first_name"] | "";
  String ln = u["last_name"] | "";
  String name = fn;
  if (ln.length()) name += (name.length() ? " " : "") + ln;
  if (name.isEmpty()) name = u["username"] | "";
  return name;
}

void rememberGroup(int64_t id, const String& title) {
  if (id == 0) return;
  for (auto& g : g_groups) {
    if (g.id == id) {
      if (!title.isEmpty() && g.title != title) { g.title = title; g_users_dirty = true; }
      return;
    }
  }
  if (g_groups.size() >= MAX_GROUPS) return;
  KnownGroup g; g.id = id; g.title = title;
  g_groups.push_back(g);
  g_users_dirty = true;
}

void forgetGroup(int64_t id) {
  for (size_t i = 0; i < g_groups.size(); ++i) {
    if (g_groups[i].id == id) { g_groups.erase(g_groups.begin() + i); g_users_dirty = true; return; }
  }
}

String groupTitleFor(int64_t id) {
  for (const auto& g : g_groups) if (g.id == id) return g.title;
  return "";
}

bool instanceHasMember(const InstanceState& st, int64_t uid) {
  return std::find(st.members.begin(), st.members.end(), uid) != st.members.end();
}

void noteMember(InstanceState& st, int64_t uid) {
  if (uid == 0 || instanceHasMember(st, uid) || st.members.size() >= MAX_MEMBERS) return;
  st.members.push_back(uid);
  g_users_dirty = true;
}

String normalizeComment(const String& raw) {
  String s = raw;
  s.trim();
  s.toLowerCase();
  String out;
  bool prev_space = false;
  for (size_t i = 0; i < s.length(); ++i) {
    char c = s[i];
    if (c == ' ' || c == '\t' || c == '\n' || c == '\r') {
      if (!prev_space) { out += ' '; prev_space = true; }
    } else {
      out += c;
      prev_space = false;
    }
  }
  out.trim();
  return out;
}

int findInstanceIndex(int64_t group_id) {
  for (size_t i = 0; i < MAX_INSTANCES; ++i) {
    if (g_inst[i].group_id == group_id && group_id != 0) return (int)i;
  }
  return -1;
}

bool isAuthorizedInInstance(const InstanceState& inst, int64_t uid) {
  return (uid != 0) && (uid == inst.u1_id || uid == inst.u2_id || uid == g_cfg.admin_id);
}

bool isScheduledDay(const InstanceState& st, int dowMon1) {
  if (dowMon1 < 1 || dowMon1 > 7) return false;
  return (st.active_days_mask & (1U << dowMon1)) != 0;
}

// ============================================================================
// 3. BILANS OD OSTATNIEGO ZERA I WAGI KOMENTARZY
// ============================================================================
// Konwencja znaku: balance > 0  =>  user1 ma do odpracowania dni u user2; balance < 0  =>  odwrotnie.
//  together: wspólna dniówka u gospodarza target_id; alone: actor sam na rzecz target_id.
//  Gospodarz = user1 => +1 (user1 jest "do tyłu"), gospodarz = user2 => -1. Znak zależy od ID osób, nie od slotów,
//  więc zamiana kolejności lub osób rozliczanych nie przekłamuje starych wpisów (wpisy spoza pary dają 0).
int calcDeltaForEntry(const EntryItem& e, const InstanceState& st) {
  if (e.type != "together" && e.type != "alone") return 0;
  if (st.u1_id == 0 || st.u2_id == 0) return 0;
  if (e.type == "alone" && (e.actor_id == e.target_id || (e.actor_id != st.u1_id && e.actor_id != st.u2_id))) return 0;
  int m = 1 + (int)e.crew;   // dzień osoby + jej pracownicy
  if (e.target_id == st.u1_id) return m;
  if (e.target_id == st.u2_id) return -m;
  return 0;
}

bool isSharedType(const String& t) { return t == "together"; }

void applyBalanceDelta(InstanceState& st, int delta, const String& dateStr) {
  int prev = st.balance;
  st.balance += delta;
  if (st.balance == 0 && prev != 0) st.cycle_start_date = dateStr;
}

void recalculateInstanceBalance(InstanceState& st) {
  if (st.u1_id && st.u2_id) {
    bool same = (st.pair_a == st.u1_id && st.pair_b == st.u2_id) || (st.pair_a == st.u2_id && st.pair_b == st.u1_id);
    if (!same) {
      if (st.pair_a && st.pair_b && !st.entries.empty() && timeValid()) {   // inna para = nowe rozliczenie od zera
        EntryItem ev;
        ev.id = makeGeneratedEntryId("e_", 0);
        ev.date = currentDateStr(); ev.time_str = currentTimeStr();
        ev.type = "settlement";
        ev.note = "Zmiana osób rozliczanych — nowy cykl";
        st.entries.push_back(ev);
      }
      st.pair_a = st.u1_id; st.pair_b = st.u2_id;
    }
  }
  st.balance = st.initial_balance;
  st.cycle_start_date = st.entries.empty() ? currentDateStr() : st.entries.front().date;
  for (auto& e : st.entries) {
    if (e.status == "cancelled") {
      e.delta = 0;
      continue;
    }
    if (e.type == "settlement") {   // rozliczenie gotówkowe: bilans wraca do 0 niezależnie od historii
      e.delta = 0;
      st.balance = 0;
      st.cycle_start_date = e.date;
      continue;
    }
    e.delta = calcDeltaForEntry(e, st);
    int prev = st.balance;
    st.balance += e.delta;
    if (st.balance == 0 && prev != 0) st.cycle_start_date = e.date;
  }
}

// ---- Budowy (miejsca pracy) należące do osób ----
Site* findSiteById(InstanceState& st, uint16_t id) {
  if (id == 0) return nullptr;
  for (auto& s : st.sites) if (s.id == id) return &s;
  return nullptr;
}

// Właściciel budowy zależy od typu wpisu: dla "razem/sam na rzecz X" jest to X, dla solo – wykonawca.
int64_t siteOwnerForEntry(const String& type, int64_t actor, int64_t target) {
  return ((type == "together" || type == "alone") && target) ? target : actor;
}

Site* getOrCreateSite(InstanceState& st, int64_t owner, const String& rawName) {
  String name = rawName; name.trim();
  String norm = normalizeComment(name);
  if (norm.isEmpty() || owner == 0) return nullptr;
  for (auto& s : st.sites) if (s.owner_id == owner && s.norm == norm) return &s;
  if (st.sites.size() >= 60) return nullptr;
  Site s;
  s.id = st.next_site_id++;
  s.name = name; s.norm = norm; s.owner_id = owner; s.last_seq = ++st.seq_counter;
  st.sites.push_back(s);
  return &st.sites.back();
}

// Podpowiedzi: 5 budów osoby ostatnio użytych we wpisach (najnowsza pierwsza). Pozostałe — przez wyszukiwanie.
static const size_t SITE_SUGGEST_MAX = 5;

static size_t siteCountFor(const InstanceState& st, int64_t owner) {
  size_t n = 0;
  for (const auto& s : st.sites) if (s.owner_id == owner) ++n;
  return n;
}

std::vector<String> siteNamesFor(const InstanceState& st, int64_t owner) {
  std::vector<const Site*> v;
  for (const auto& s : st.sites) if (s.owner_id == owner) v.push_back(&s);
  std::sort(v.begin(), v.end(), [](const Site* a, const Site* b) { return a->last_seq > b->last_seq; });
  std::vector<String> out;
  for (size_t i = 0; i < v.size() && i < SITE_SUGGEST_MAX; ++i) out.push_back(v[i]->name);
  return out;
}

// Wyszukiwanie budów osoby po fragmencie nazwy (bez rozróżniania wielkości liter i polskich znaków), ostatnio używane najpierw.
static std::vector<String> siteSearchFor(const InstanceState& st, int64_t owner, const String& query, size_t maxResults = 8) {
  String q = normalizeComment(query);
  std::vector<const Site*> v;
  if (q.isEmpty()) return {};
  for (const auto& s : st.sites) if (s.owner_id == owner && s.norm.indexOf(q) >= 0) v.push_back(&s);
  std::sort(v.begin(), v.end(), [](const Site* a, const Site* b) { return a->last_seq > b->last_seq; });
  std::vector<String> out;
  for (size_t i = 0; i < v.size() && i < maxResults; ++i) out.push_back(v[i]->name);
  return out;
}

// ============================================================================
// 4. LITTLEFS I FTP
// ============================================================================
String instanceFilePath(int64_t group_id) {
  return "/inst_" + String((long long)group_id) + ".json";
}

void writeSitesJson(JsonArray arr, const std::vector<Site>& v) {
  for (const auto& s : v) {
    JsonObject o = arr.add<JsonObject>();
    o["id"] = s.id; o["name"] = s.name; o["owner"] = s.owner_id; o["seq"] = s.last_seq;
  }
}

void readSitesJson(JsonArray arr, std::vector<Site>& v, uint16_t& nextId) {
  v.clear();
  uint16_t mx = 0;
  for (JsonObject o : arr) {
    Site s;
    s.id = o["id"] | 0;
    s.name = o["name"] | "";
    s.norm = normalizeComment(s.name);
    s.owner_id = jI64(o["owner"]);
    s.last_seq = o["seq"] | 0;
    if (s.id == 0 || s.norm.isEmpty()) continue;
    if (s.id > mx) mx = s.id;
    v.push_back(s);
  }
  if (nextId <= mx) nextId = mx + 1;
}

bool saveConfigToLittleFS() {
  JsonDocument doc;
  doc["wifi_ssid"] = g_cfg.wifi_ssid;
  doc["wifi_pass"] = g_cfg.wifi_pass;
  doc["mdns_name"] = g_cfg.mdns_name;
  doc["tg_token"] = g_cfg.tg_token;
  doc["admin_id"] = g_cfg.admin_id;
  doc["privacy_warned"] = g_cfg.privacy_warned;
  JsonArray gArr = doc["groups"].to<JsonArray>();
  for (const auto& g : g_groups) {
    JsonObject go = gArr.add<JsonObject>();
    go["id"] = g.id;
    go["title"] = g.title;
  }

  JsonArray uArr = doc["users"].to<JsonArray>();
  for (size_t i = 0; i < MAX_USERS; ++i) {
    JsonObject uo = uArr.add<JsonObject>();
    uo["slot"] = "user" + String(i + 1);
    uo["user_id"] = g_cfg.users[i].user_id;
    uo["label"] = g_cfg.users[i].label;
    uo["tg_name"] = g_cfg.users[i].tg_name;
  }

  JsonObject ftp = doc["ftp"].to<JsonObject>();
  ftp["host"] = g_cfg.ftp.host;
  ftp["port"] = g_cfg.ftp.port;
  ftp["user"] = g_cfg.ftp.user;
  ftp["password"] = g_cfg.ftp.password;
  ftp["dir"] = g_cfg.ftp.dir;
  ftp["on_change"] = g_cfg.ftp.on_change;

  JsonArray iArr = doc["instances"].to<JsonArray>();
  for (size_t i = 0; i < MAX_INSTANCES; ++i) {
    JsonObject io = iArr.add<JsonObject>();
    io["group_id"] = g_inst[i].group_id;
    io["name"] = g_inst[i].name;
    io["u1_id"] = g_inst[i].u1_id;
    io["u2_id"] = g_inst[i].u2_id;
    io["active_days_mask"] = g_inst[i].active_days_mask;
    io["prompt_time"] = g_inst[i].prompt_time;
    JsonArray mArr = io["members"].to<JsonArray>();
    for (int64_t m : g_inst[i].members) mArr.add(m);
  }

  File f = LittleFS.open(CONFIG_PATH, "w");
  if (!f) return false;
  serializeJson(doc, f);
  f.close();
  return true;
}

bool saveInstanceState(int idx) {
  if (idx < 0 || idx >= (int)MAX_INSTANCES || g_inst[idx].group_id == 0) return false;
  InstanceState& st = g_inst[idx];
  JsonDocument doc;
  doc["group_id"] = st.group_id;
  doc["u1_id"] = st.u1_id;
  doc["u2_id"] = st.u2_id;
  doc["balance"] = st.balance;
  doc["initial_balance"] = st.initial_balance;
  doc["crew_on"] = st.crew_on;
  doc["crew_def_u1"] = st.crew_def_u1;
  doc["crew_def_u2"] = st.crew_def_u2;
  doc["cycle_start_date"] = st.cycle_start_date;
  doc["seq_counter"] = st.seq_counter;
  doc["pair_a"] = st.pair_a;
  doc["pair_b"] = st.pair_b;
  doc["next_site_id"] = st.next_site_id;
  doc["reminded_t"] = st.reminded_t;
  doc["reminded_t1"] = st.reminded_t1;
  doc["auto_t2_done"] = st.auto_t2_done;
  doc["yesterday_prompted"] = st.yesterday_prompted;
  doc["last_sched_date"] = st.last_sched_date;

  JsonArray eArr = doc["entries"].to<JsonArray>();
  for (const auto& e : st.entries) {
    JsonObject eo = eArr.add<JsonObject>();
    eo["id"] = e.id;
    eo["date"] = e.date;
    eo["time"] = e.time_str;
    eo["type"] = e.type;
    eo["actor_id"] = e.actor_id;
    eo["target_id"] = e.target_id;
    eo["note"] = e.note;
    eo["site_id"] = e.site_id;
    eo["status"] = e.status;
    eo["auto_pending"] = e.auto_pending;
    if (e.crew) eo["crew"] = e.crew;
    if (e.crew_host) eo["crew_host"] = e.crew_host;
    eo["delta"] = e.delta;
  }

  writeSitesJson(doc["sites"].to<JsonArray>(), st.sites);

  File f = LittleFS.open(instanceFilePath(st.group_id), "w");
  if (!f) return false;
  serializeJson(doc, f);
  f.close();
  return true;
}

void loadInstanceState(int idx) {
  if (idx < 0 || idx >= (int)MAX_INSTANCES || g_inst[idx].group_id == 0) return;
  String path = instanceFilePath(g_inst[idx].group_id);
  if (!LittleFS.exists(path)) {
    g_inst[idx].cycle_start_date = currentDateStr();
    saveInstanceState(idx);
    return;
  }
  File f = LittleFS.open(path, "r");
  if (!f) return;
  JsonDocument doc;
  if (deserializeJson(doc, f) == DeserializationError::Ok) {
    InstanceState& st = g_inst[idx];
    String defDate = currentDateStr();
    st.balance = doc["balance"] | 0;
    st.initial_balance = doc["initial_balance"] | 0;
    st.crew_on = doc["crew_on"] | false;
    st.crew_def_u1 = doc["crew_def_u1"] | 0;
    st.crew_def_u2 = doc["crew_def_u2"] | 0;
    st.cycle_start_date = doc["cycle_start_date"] | defDate.c_str();
    st.seq_counter = doc["seq_counter"] | 0;
    st.pair_a = jI64(doc["pair_a"]);
    st.pair_b = jI64(doc["pair_b"]);
    st.next_site_id = doc["next_site_id"] | 1;
    st.reminded_t = doc["reminded_t"] | false;
    st.reminded_t1 = doc["reminded_t1"] | false;
    st.auto_t2_done = doc["auto_t2_done"] | false;
    st.yesterday_prompted = doc["yesterday_prompted"] | false;
    st.last_sched_date = doc["last_sched_date"] | "";
    st.entries.clear();
    for (JsonObject eo : doc["entries"].as<JsonArray>()) {
      EntryItem e;
      e.id = eo["id"] | "";
      e.date = eo["date"] | "";
      e.time_str = eo["time"] | "";
      e.type = eo["type"] | "solo";
      e.actor_id = jI64(eo["actor_id"]);
      e.target_id = jI64(eo["target_id"]);
      e.note = eo["note"] | "";
      e.site_id = eo["site_id"] | 0;
      e.status = eo["status"] | "active";
      e.auto_pending = eo["auto_pending"] | false;
      e.crew = (uint8_t)constrain((int)(eo["crew"] | 0), 0, 9);
      e.crew_host = (uint8_t)constrain((int)(eo["crew_host"] | 0), 0, 9);
      e.delta = eo["delta"] | 0;
      st.entries.push_back(e);
    }
    readSitesJson(doc["sites"].as<JsonArray>(), st.sites, st.next_site_id);
  }
  f.close();
}

void loadConfigFromLittleFS() {
  if (!LittleFS.exists(CONFIG_PATH)) {
    saveConfigToLittleFS();
    return;
  }
  File f = LittleFS.open(CONFIG_PATH, "r");
  if (!f) return;
  JsonDocument doc;
  if (deserializeJson(doc, f) == DeserializationError::Ok) {
    g_cfg.wifi_ssid = doc["wifi_ssid"] | "";
    g_cfg.wifi_pass = doc["wifi_pass"] | "";
    g_cfg.mdns_name = sanitizeMdnsHost(doc["mdns_name"] | "brygadzista");
    g_cfg.tg_token = doc["tg_token"] | "";
    g_cfg.admin_id = jI64(doc["admin_id"]);
    g_cfg.privacy_warned = doc["privacy_warned"] | false;
    g_groups.clear();
    for (JsonObject go : doc["groups"].as<JsonArray>()) {
      KnownGroup g; g.id = jI64(go["id"]); g.title = go["title"] | "";
      if (g.id != 0 && g_groups.size() < MAX_GROUPS) g_groups.push_back(g);
    }

    size_t uIdx = 0;
    for (JsonObject uo : doc["users"].as<JsonArray>()) {
      if (uIdx < MAX_USERS) {
        int64_t uid = jI64(uo["user_id"]);
        String lbl = uo["label"] | "";
        // atrapy z pierwszych wersji firmware (100000001/2) traktujemy jako puste sloty
        if (uid == 100000001LL || uid == 100000002LL) { uid = 0; lbl = ""; }
        g_cfg.users[uIdx].user_id = uid;
        g_cfg.users[uIdx].label = lbl;
        g_cfg.users[uIdx].tg_name = (uid == 0) ? String("") : String(uo["tg_name"] | "");
        ++uIdx;
      }
    }

    JsonObject ftp = doc["ftp"];
    g_cfg.ftp.host = ftp["host"] | "";
    g_cfg.ftp.port = ftp["port"] | 21;
    g_cfg.ftp.user = ftp["user"] | "";
    g_cfg.ftp.password = ftp["password"] | "";
    g_cfg.ftp.dir = ftp["dir"] | "/Brygadzista/backups";
    g_cfg.ftp.on_change = ftp["on_change"] | true;

    size_t iIdx = 0;
    for (JsonObject io : doc["instances"].as<JsonArray>()) {
      if (iIdx < MAX_INSTANCES) {
        g_inst[iIdx].group_id = jI64(io["group_id"]);
        g_inst[iIdx].name = io["name"] | "";
        g_inst[iIdx].u1_id = jI64(io["u1_id"]);
        g_inst[iIdx].u2_id = jI64(io["u2_id"]);
        g_inst[iIdx].active_days_mask = io["active_days_mask"] | 0b00111110;
        g_inst[iIdx].prompt_time = io["prompt_time"] | "20:00";
        g_inst[iIdx].members.clear();
        for (JsonVariant mv : io["members"].as<JsonArray>()) {
          int64_t m = jI64(mv);
          if (m != 0) g_inst[iIdx].members.push_back(m);
        }
        loadInstanceState((int)iIdx);
        ++iIdx;
      }
    }
  }
  f.close();
}

bool ftpTestConnection() {
  if (g_cfg.ftp.host.isEmpty() || g_cfg.ftp.user.isEmpty()) {
    g_cfg.ftp.last_status = "test: brak hosta lub użytkownika FTP";
    return false;
  }
  WiFiClient ctrl;
  ctrl.setTimeout(5000);
  if (!ctrl.connect(g_cfg.ftp.host.c_str(), g_cfg.ftp.port)) {
    g_cfg.ftp.last_status = "test: błąd połączenia (" + g_cfg.ftp.host + ":" + String(g_cfg.ftp.port) + ")";
    return false;
  }
  String banner = ctrl.readStringUntil('\n'); banner.trim();
  if (!banner.startsWith("220")) {
    ctrl.stop();
    g_cfg.ftp.last_status = "test: niepoprawny banner FTP (" + banner + ")";
    return false;
  }
  ctrl.print("USER " + g_cfg.ftp.user + "\r\n");
  ctrl.readStringUntil('\n');
  ctrl.print("PASS " + g_cfg.ftp.password + "\r\n");
  String passResp = ctrl.readStringUntil('\n'); passResp.trim();
  if (!passResp.startsWith("230")) {
    ctrl.stop();
    g_cfg.ftp.last_status = "test: błąd logowania FTP (" + passResp + ")";
    return false;
  }
  if (g_cfg.ftp.dir.length() > 0) {
    ctrl.print("CWD " + g_cfg.ftp.dir + "\r\n");
    String cwdResp = ctrl.readStringUntil('\n'); cwdResp.trim();
    if (!cwdResp.startsWith("250")) {
      ctrl.print("QUIT\r\n");
      ctrl.stop();
      g_cfg.ftp.last_status = "test: brak katalogu " + g_cfg.ftp.dir + " (" + cwdResp + ")";
      return false;
    }
  }
  ctrl.print("QUIT\r\n");
  ctrl.stop();
  g_cfg.ftp.last_status = "TEST OK (" + currentDateTimeStr() + ")";
  return true;
}

// Wspólna sesja FTP: logowanie, PASV, STOR; zawartość pliku dostarcza `writer` (strumieniowo, bez buforowania w RAM).
bool ftpUploadWith(const String& remoteName, const std::function<bool(WiFiClient&)>& writer) {
  if (g_cfg.ftp.host.isEmpty() || g_cfg.ftp.user.isEmpty()) {
    g_cfg.ftp.last_status = "brak konfiguracji FTP";
    return false;
  }
  WiFiClient ctrl, data;
  if (!ctrl.connect(g_cfg.ftp.host.c_str(), g_cfg.ftp.port)) {
    g_cfg.ftp.last_status = "błąd połączenia FTP";
    return false;
  }
  ctrl.readStringUntil('\n');
  ctrl.print("USER " + g_cfg.ftp.user + "\r\n");
  ctrl.readStringUntil('\n');
  ctrl.print("PASS " + g_cfg.ftp.password + "\r\n");
  String passResp = ctrl.readStringUntil('\n'); passResp.trim();
  if (!passResp.startsWith("230")) {
    ctrl.stop();
    g_cfg.ftp.last_status = "błąd logowania FTP (" + passResp + ")";
    return false;
  }
  ctrl.print("TYPE I\r\n");
  ctrl.readStringUntil('\n');
  if (g_cfg.ftp.dir.length() > 0) {
    ctrl.print("CWD " + g_cfg.ftp.dir + "\r\n");
    ctrl.readStringUntil('\n');
  }
  ctrl.print("PASV\r\n");
  String pasvResp = ctrl.readStringUntil('\n');
  int p1 = pasvResp.indexOf('(');
  int p2 = pasvResp.indexOf(')', p1 + 1);
  if (p1 < 0 || p2 < 0) {
    ctrl.stop();
    g_cfg.ftp.last_status = "błąd PASV";
    return false;
  }
  int v[6];
  sscanf(pasvResp.substring(p1 + 1, p2).c_str(), "%d,%d,%d,%d,%d,%d", &v[0], &v[1], &v[2], &v[3], &v[4], &v[5]);
  String dataIp = String(v[0]) + "." + v[1] + "." + v[2] + "." + v[3];
  uint16_t dataPort = (uint16_t)(v[4] * 256 + v[5]);
  if (!data.connect(dataIp.c_str(), dataPort)) {
    ctrl.stop();
    g_cfg.ftp.last_status = "błąd kanału danych FTP";
    return false;
  }
  ctrl.print("STOR " + remoteName + "\r\n");
  ctrl.readStringUntil('\n');
  bool ok = writer(data);
  data.stop();
  String done = ctrl.readStringUntil('\n'); done.trim();   // 226 Transfer complete
  ctrl.print("QUIT\r\n");
  ctrl.stop();
  if (ok && !done.startsWith("5") && !done.startsWith("4")) g_cfg.ftp.last_status = "OK (" + currentDateTimeStr() + ")";
  else { ok = false; g_cfg.ftp.last_status = "błąd wysyłania na FTP (" + done + ")"; }
  return ok;
}

// ---- Backup jako archiwum ZIP (bez kompresji): config.json + inst_<id>.json każdej grupy + backup_info.json ----
static uint32_t crc32Update(uint32_t crc, const uint8_t* p, size_t n) {
  crc = ~crc;
  while (n--) {
    crc ^= *p++;
    for (int k = 0; k < 8; ++k) crc = (crc >> 1) ^ (0xEDB88320UL & (0U - (crc & 1U)));
  }
  return ~crc;
}

static bool wifiWriteAll(WiFiClient& c, const uint8_t* p, size_t n) {
  unsigned long t0 = millis();
  while (n > 0) {
    size_t w = c.write(p, n);
    if (w == 0) { if (!c.connected() || millis() - t0 > 10000) return false; delay(2); continue; }
    p += w; n -= w; t0 = millis();
  }
  return true;
}

struct ZipEntry { String name; String path; String content; bool inMemory = false; uint32_t crc = 0; uint32_t size = 0; uint32_t offset = 0; };
typedef std::function<bool(const uint8_t*, size_t)> ZipSink;

static void put16(std::vector<uint8_t>& b, uint16_t v) { b.push_back(v & 0xFF); b.push_back(v >> 8); }
static void put32(std::vector<uint8_t>& b, uint32_t v) { put16(b, v & 0xFFFF); put16(b, v >> 16); }

// Zapisuje cały ZIP (store) do `sink`: nagłówki lokalne + dane, potem katalog centralny.
static bool zipWriteAll(std::vector<ZipEntry>& entries, uint16_t dosTime, uint16_t dosDate, const ZipSink& sink) {
  uint32_t offset = 0;
  uint8_t buf[512];
  for (auto& e : entries) {
    e.offset = offset;
    std::vector<uint8_t> h;
    put32(h, 0x04034b50); put16(h, 20); put16(h, 0); put16(h, 0); put16(h, dosTime); put16(h, dosDate);
    put32(h, e.crc); put32(h, e.size); put32(h, e.size); put16(h, e.name.length()); put16(h, 0);
    for (size_t i = 0; i < e.name.length(); ++i) h.push_back((uint8_t)e.name[i]);
    if (!sink(h.data(), h.size())) return false;
    offset += h.size();
    if (e.inMemory) {
      if (!sink((const uint8_t*)e.content.c_str(), e.size)) return false;
    } else {
      File f = LittleFS.open(e.path, "r");
      if (!f) return false;
      while (f.available()) {
        size_t n = f.read(buf, sizeof(buf));
        if (n == 0 || !sink(buf, n)) { f.close(); return false; }
      }
      f.close();
    }
    offset += e.size;
  }
  uint32_t cdStart = offset;
  std::vector<uint8_t> cd;
  for (const auto& e : entries) {
    put32(cd, 0x02014b50); put16(cd, 20); put16(cd, 20); put16(cd, 0); put16(cd, 0); put16(cd, dosTime); put16(cd, dosDate);
    put32(cd, e.crc); put32(cd, e.size); put32(cd, e.size); put16(cd, e.name.length()); put16(cd, 0); put16(cd, 0);
    put16(cd, 0); put16(cd, 0); put32(cd, 0); put32(cd, e.offset);
    for (size_t i = 0; i < e.name.length(); ++i) cd.push_back((uint8_t)e.name[i]);
  }
  uint32_t cdSize = cd.size();
  put32(cd, 0x06054b50); put16(cd, 0); put16(cd, 0); put16(cd, entries.size()); put16(cd, entries.size());
  put32(cd, cdSize); put32(cd, cdStart); put16(cd, 0);
  return sink(cd.data(), cd.size());
}

static size_t zipTotalSize(const std::vector<ZipEntry>& entries) {
  size_t t = 22;
  for (const auto& e : entries) t += 30 + e.name.length() + e.size + 46 + e.name.length();
  return t;
}

// Przygotowuje pełny backup: config.json + inst_<id>.json każdej instancji + backup_info.json (z CRC i rozmiarami).
// `dateStamp` = RRRR-MM-DD (lub "nieznana-data" gdy brak czasu).
static bool zipPrepare(std::vector<ZipEntry>& entries, uint16_t& dosTime, uint16_t& dosDate, String& dateStamp, String& err) {
  saveConfigToLittleFS();
  ZipEntry c; c.name = "config.json"; c.path = CONFIG_PATH; entries.push_back(c);
  for (size_t i = 0; i < MAX_INSTANCES; ++i) {
    if (g_inst[i].group_id == 0) continue;
    saveInstanceState((int)i);
    ZipEntry e; e.name = "inst_" + String((long long)g_inst[i].group_id) + ".json"; e.path = instanceFilePath(g_inst[i].group_id);
    entries.push_back(e);
  }
  ZipEntry info; info.name = "backup_info.json"; info.inMemory = true;
  info.content = "{\"app\":\"Brygadzista\",\"firmware\":\"" + String(FW_VERSION) + "\",\"created\":\"" + currentDateTimeStr() + "\",\"instances\":" + String((unsigned)entries.size() - 1) + ",\"format\":1}";
  entries.push_back(info);

  uint8_t buf[512];
  for (auto& e : entries) {
    if (e.inMemory) { e.size = e.content.length(); e.crc = crc32Update(0, (const uint8_t*)e.content.c_str(), e.size); continue; }
    File f = LittleFS.open(e.path, "r");
    if (!f) { err = "brak pliku " + e.path; return false; }
    uint32_t crc = 0, size = 0;
    while (f.available()) { size_t n = f.read(buf, sizeof(buf)); crc = crc32Update(crc, buf, n); size += n; }
    f.close();
    e.crc = crc; e.size = size;
  }
  dosTime = 0; dosDate = (1 << 5) | 1;
  dateStamp = "nieznana-data";
  if (timeValid()) {
    time_t now; time(&now);
    struct tm ti; localtime_r(&now, &ti);
    dosTime = (ti.tm_hour << 11) | (ti.tm_min << 5) | (ti.tm_sec / 2);
    dosDate = ((ti.tm_year - 80) << 9) | ((ti.tm_mon + 1) << 5) | ti.tm_mday;
    char sb[16]; snprintf(sb, sizeof(sb), "%04d-%02d-%02d", ti.tm_year + 1900, ti.tm_mon + 1, ti.tm_mday);
    dateStamp = sb;
  }
  return true;
}

// Usuwa z serwera FTP kopie starsze niż 60 dni (pliki brygadzista_backup_RRRR-MM-DD.zip) oraz pozostałości po starszych formatach.
static void ftpPruneOld() {
  if (!timeValid()) return;
  time_t now; time(&now);
  time_t cut = now - (time_t)60 * 86400;
  struct tm ti; localtime_r(&cut, &ti);
  char cs[16]; snprintf(cs, sizeof(cs), "%04d-%02d-%02d", ti.tm_year + 1900, ti.tm_mon + 1, ti.tm_mday);
  String cutoff = cs;

  WiFiClient ctrl, data;
  ctrl.setTimeout(5000);
  if (!ctrl.connect(g_cfg.ftp.host.c_str(), g_cfg.ftp.port)) return;
  ctrl.readStringUntil('\n');
  ctrl.print("USER " + g_cfg.ftp.user + "\r\n"); ctrl.readStringUntil('\n');
  ctrl.print("PASS " + g_cfg.ftp.password + "\r\n");
  String pr = ctrl.readStringUntil('\n');
  if (!pr.startsWith("230")) { ctrl.stop(); return; }
  if (g_cfg.ftp.dir.length() > 0) { ctrl.print("CWD " + g_cfg.ftp.dir + "\r\n"); ctrl.readStringUntil('\n'); }
  ctrl.print("PASV\r\n");
  String pasv = ctrl.readStringUntil('\n');
  int p1 = pasv.indexOf('('), p2 = pasv.indexOf(')', p1 + 1);
  if (p1 < 0 || p2 < 0) { ctrl.stop(); return; }
  int v[6];
  sscanf(pasv.substring(p1 + 1, p2).c_str(), "%d,%d,%d,%d,%d,%d", &v[0], &v[1], &v[2], &v[3], &v[4], &v[5]);
  String ip = String(v[0]) + "." + v[1] + "." + v[2] + "." + v[3];
  if (!data.connect(ip.c_str(), (uint16_t)(v[4] * 256 + v[5]))) { ctrl.stop(); return; }
  ctrl.print("NLST\r\n");
  ctrl.readStringUntil('\n');   // 150
  std::vector<String> victims;
  data.setTimeout(3000);
  while (data.connected() || data.available()) {
    String line = data.readStringUntil('\n');
    line.trim();
    if (line.isEmpty()) { if (!data.connected()) break; continue; }
    int sl = line.lastIndexOf('/');
    String name = sl >= 0 ? line.substring(sl + 1) : line;
    if (!name.startsWith("brygadzista_backup_") || !name.endsWith(".zip")) continue;
    String mid = name.substring(19, name.length() - 4);   // po prefiksie
    bool dated = mid.length() >= 10 && mid[4] == '-' && mid[7] == '-';
    if (!dated || mid.substring(0, 10) < cutoff) victims.push_back(name);
  }
  data.stop();
  ctrl.readStringUntil('\n');   // 226
  for (const auto& n : victims) { ctrl.print("DELE " + n + "\r\n"); ctrl.readStringUntil('\n'); }
  ctrl.print("QUIT\r\n");
  ctrl.stop();
}

// Pełny backup do jednego pliku ZIP: brygadzista_backup_RRRR-MM-DD.zip (w ciągu dnia nadpisywany).
// Po udanej wysyłce (raz dziennie) usuwa kopie starsze niż 60 dni.
bool ftpBackupZip() {
  if (g_cfg.ftp.host.isEmpty() || g_cfg.ftp.user.isEmpty()) { g_cfg.ftp.last_status = "brak konfiguracji FTP"; return false; }
  std::vector<ZipEntry> entries;
  uint16_t dosTime, dosDate; String stamp, err;
  if (!zipPrepare(entries, dosTime, dosDate, stamp, err)) { g_cfg.ftp.last_status = err; return false; }
  bool ok = ftpUploadWith("brygadzista_backup_" + stamp + ".zip", [&](WiFiClient& data) -> bool {
    return zipWriteAll(entries, dosTime, dosDate, [&](const uint8_t* p, size_t n) { return wifiWriteAll(data, p, n); });
  });
  static String s_pruneDay;
  if (ok && stamp != "nieznana-data" && stamp != s_pruneDay) { ftpPruneOld(); s_pruneDay = stamp; }
  return ok;
}


void runBackupIfEnabled(int instIdx) {
  if (instIdx >= 0 && instIdx < (int)MAX_INSTANCES && g_inst[instIdx].group_id != 0) {
    saveInstanceState(instIdx);
    if (g_cfg.ftp.on_change) ftpBackupZip();
  }
}

// ============================================================================
// 5. TELEGRAM BOT API (jedno trwałe połączenie TLS, przyciski inline, komendy)
// ============================================================================
struct TgButton { String text; String data; };
typedef std::vector<std::vector<TgButton>> TgKeyboard;

static WiFiClientSecure g_tls;
static HTTPClient g_http;
static bool g_tls_init = false;
static uint16_t g_tg_fail = 0;
static unsigned long g_tg_last_ok_ms = 0;
static uint8_t g_pair_fail = 0;
bool g_dry_run = false;     // tryb testowy: nic nie jest wysyłane do Telegrama (tylko log na Serial)
bool g_sim_mode = false;    // tryb testowy: harmonogram obsługuje tylko grupy symulatora
String g_bot_username;
int64_t g_bot_id = 0;
bool g_bot_info_ok = false;
bool g_bot_sees_all = true;
bool g_titles_refreshed = false;

int tgApi(const char* method, const String& body, String* out = nullptr, int timeoutMs = 10000) {
  if (g_cfg.tg_token.isEmpty()) return -1;
  if (g_dry_run) {
    Serial.printf("[TG-DRY] %s %s\n", method, body.c_str());
    if (out) *out = "{\"ok\":true,\"result\":{\"message_id\":1}}";
    return 200;
  }
  if (!g_tls_init) { g_tls.setInsecure(); g_tls_init = true; }
  g_http.setReuse(true);
  g_http.setConnectTimeout(8000);
  g_http.setTimeout(timeoutMs);
  String url = String("https://api.telegram.org/bot") + g_cfg.tg_token + "/" + method;
  if (!g_http.begin(g_tls, url)) return -1;
  g_http.addHeader("Content-Type", "application/json");
  int code = g_http.POST(body);
  String payload;
  if (code > 0) payload = g_http.getString();
  g_http.end();
  if (code <= 0) {
    g_tg_fail++;
    g_tls.stop();
    Serial.printf("[TG] %s: blad polaczenia %d (%s), kolejna proba za chwile\n", method, code, HTTPClient::errorToString(code).c_str());
  } else {
    g_tg_fail = 0;
    g_tg_last_ok_ms = millis();
    if (code != 200) Serial.printf("[TG] %s: HTTP %d %s\n", method, code, payload.substring(0, 200).c_str());
  }
  if (out) *out = payload;
  return code;
}

void fillInline(JsonObject mk, const TgKeyboard& kb) {
  JsonArray rows = mk["inline_keyboard"].to<JsonArray>();
  for (const auto& r : kb) {
    JsonArray row = rows.add<JsonArray>();
    for (const auto& b : r) {
      JsonObject o = row.add<JsonObject>();
      o["text"] = b.text;
      o["callback_data"] = b.data;
    }
  }
}

// Zwraca message_id (>0) albo 0 przy błędzie.
int64_t tgSend(int64_t chat_id, const String& text, const TgKeyboard* kb = nullptr) {
  if (chat_id == 0) return 0;
  JsonDocument doc;
  doc["chat_id"] = chat_id;
  doc["text"] = text;
  if (kb && !kb->empty()) fillInline(doc["reply_markup"].to<JsonObject>(), *kb);
  String body, resp;
  serializeJson(doc, body);
  if (tgApi("sendMessage", body, &resp) != 200) return 0;
  JsonDocument r;
  if (deserializeJson(r, resp) == DeserializationError::Ok) {
    int64_t id = jI64(r["result"]["message_id"]);
    if (id > 0) return id;
  }
  return 1;
}

bool tgEdit(int64_t chat_id, int64_t msg_id, const String& text, const TgKeyboard* kb = nullptr) {
  if (msg_id <= 0) return tgSend(chat_id, text, kb) > 0;
  JsonDocument doc;
  doc["chat_id"] = chat_id;
  doc["message_id"] = msg_id;
  doc["text"] = text;
  if (kb && !kb->empty()) fillInline(doc["reply_markup"].to<JsonObject>(), *kb);
  String body;
  serializeJson(doc, body);
  return tgApi("editMessageText", body) == 200;
}

void tgAnswerCb(const String& cbId, const String& text = "") {
  if (cbId.isEmpty()) return;
  JsonDocument doc;
  doc["callback_query_id"] = cbId;
  if (text.length()) doc["text"] = text;
  String body;
  serializeJson(doc, body);
  tgApi("answerCallbackQuery", body);
}

bool tgGetMe() {
  String resp;
  if (tgApi("getMe", "{}", &resp) != 200) return false;
  JsonDocument doc;
  if (deserializeJson(doc, resp) != DeserializationError::Ok) return false;
  g_bot_username = doc["result"]["username"] | "";
  g_bot_id = jI64(doc["result"]["id"]);
  g_bot_sees_all = doc["result"]["can_read_all_group_messages"] | false;
  g_bot_info_ok = true;
  Serial.printf("[TG] bot @%s, widzi wszystkie wiadomosci w grupach: %s\n", g_bot_username.c_str(), g_bot_sees_all ? "tak" : "nie (tryb prywatnosci)");
  return true;
}

// Tytuł grupy z Telegrama (getChat); pusty string przy błędzie.
String tgGetChatTitle(int64_t chat_id) {
  JsonDocument req;
  req["chat_id"] = chat_id;
  String body, resp;
  serializeJson(req, body);
  if (tgApi("getChat", body, &resp) != 200) return "";
  JsonDocument doc;
  if (deserializeJson(doc, resp) != DeserializationError::Ok) return "";
  String t = doc["result"]["title"] | "";
  if (t.length()) rememberGroup(chat_id, t);
  return t;
}

// Po starcie: odświeża nazwy grup przypisanych do instancji i dopisuje je do listy znanych grup.
void tgRefreshGroupTitles() {
  for (size_t i = 0; i < MAX_INSTANCES; ++i) {
    if (g_inst[i].group_id == 0) continue;
    String t = tgGetChatTitle(g_inst[i].group_id);
    if (t.length() && g_inst[i].name != t) { g_inst[i].name = t; g_users_dirty = true; }
  }
  if (g_users_dirty) { g_users_dirty = false; saveConfigToLittleFS(); }
  g_titles_refreshed = true;
}

// ---- Zdjęcia profilowe osób i grup: pobierane z Telegramu (małe, ok. 160 px) i trzymane w LittleFS ----
std::vector<int64_t> g_av_tried;
bool g_refresh_request = false;
int64_t g_refresh_notify = 0;
unsigned long g_last_refresh_ms = 0;

String avatarPath(int64_t id) {
  return id < 0 ? "/avg_" + String((long long)(-id)) + ".jpg" : "/av_" + String((long long)id) + ".jpg";
}

bool tgDownloadFile(const String& fileId, const String& dest) {
  JsonDocument r2;
  r2["file_id"] = fileId;
  String body, resp;
  serializeJson(r2, body);
  if (tgApi("getFile", body, &resp) != 200) return false;
  JsonDocument d2;
  if (deserializeJson(d2, resp) != DeserializationError::Ok) return false;
  String fp = d2["result"]["file_path"] | "";
  if (fp.isEmpty()) return false;

  HTTPClient h;
  h.setConnectTimeout(8000);
  h.setTimeout(10000);
  String url = String("https://api.telegram.org/file/bot") + g_cfg.tg_token + "/" + fp;
  if (!h.begin(g_tls, url)) return false;
  int code = h.GET();
  bool ok = false;
  if (code == 200) {
    int len = h.getSize();
    if (len > 0 && len <= 40000) {
      String tmp = "/av_tmp.jpg";
      File f = LittleFS.open(tmp, "w");
      if (f) {
        int written = h.writeToStream(&f);
        f.close();
        if (written == len) {
          LittleFS.remove(dest);
          ok = LittleFS.rename(tmp, dest);
        } else LittleFS.remove(tmp);
      }
    }
  }
  h.end();
  g_tls.stop();
  return ok;
}

// id > 0: użytkownik, id < 0: grupa. Zwraca false tylko przy błędzie sieci (brak zdjęcia to "sukces").
bool tgFetchAvatar(int64_t id) {
  JsonDocument req;
  String body, resp, fileId;
  if (id > 0) {
    req["user_id"] = id;
    req["limit"] = 1;
    serializeJson(req, body);
    if (tgApi("getUserProfilePhotos", body, &resp) != 200) return false;
    JsonDocument doc;
    if (deserializeJson(doc, resp) != DeserializationError::Ok) return false;
    JsonArray sizes = doc["result"]["photos"][0];
    if (!sizes.isNull() && sizes.size() > 0) fileId = sizes[0]["file_id"] | "";
  } else {
    req["chat_id"] = id;
    serializeJson(req, body);
    if (tgApi("getChat", body, &resp) != 200) return false;
    JsonDocument doc;
    if (deserializeJson(doc, resp) != DeserializationError::Ok) return false;
    fileId = doc["result"]["photo"]["small_file_id"] | "";
  }
  if (fileId.isEmpty()) { LittleFS.remove(avatarPath(id)); return true; }  // brak zdjęcia
  bool ok = tgDownloadFile(fileId, avatarPath(id));
  Serial.printf("[TG] avatar %lld: %s\n", (long long)id, ok ? "zapisany" : "blad");
  return ok;
}

// Wołane z loop(): co ~20 s próbuje pobrać zdjęcie jednej osoby lub grupy (raz na uruchomienie).
void avatarTick() {
  static unsigned long last = 0;
  std::vector<int64_t>& tried = g_av_tried;
  if (g_dry_run || g_cfg.tg_token.isEmpty() || !g_bot_info_ok) return;
  if (millis() - last < 20000) return;
  auto attempt = [&](int64_t id) {
    if (std::find(tried.begin(), tried.end(), id) != tried.end()) return false;
    last = millis();
    tried.push_back(id);
    tgFetchAvatar(id);
    return true;
  };
  if (g_bot_id > 0 && attempt(g_bot_id)) return;
  for (size_t i = 0; i < MAX_USERS; ++i) {
    int64_t uid = g_cfg.users[i].user_id;
    if (uid <= 0 || uid >= 9000000000LL) continue;
    if (attempt(uid)) return;
  }
  for (const auto& g : g_groups) {
    if (g.id >= 0 || g.id < SIM_GROUP_MAX) continue;
    if (attempt(g.id)) return;
  }
}

// Odświeża dane z Telegramu: nazwy grup, imiona osób (getChatMember) i – przez wyczyszczenie listy prób – zdjęcia.
void tgRefreshAll() {
  Serial.println("[TG] odswiezanie grup i uzytkownikow");
  std::vector<int64_t> gids;
  for (const auto& g : g_groups) if (g.id < 0 && g.id > SIM_GROUP_MAX) gids.push_back(g.id);
  int groups = 0, people = 0;
  for (int64_t gid : gids) {
    String t = tgGetChatTitle(gid);
    if (t.isEmpty()) continue;
    ++groups;
    for (size_t i = 0; i < MAX_INSTANCES; ++i) {
      if (g_inst[i].group_id == gid && g_inst[i].name != t) { g_inst[i].name = t; g_users_dirty = true; }
    }
  }
  for (size_t i = 0; i < MAX_INSTANCES; ++i) {
    if (g_inst[i].group_id == 0 || g_inst[i].group_id <= SIM_GROUP_MAX) continue;
    std::vector<int64_t> mem = g_inst[i].members;
    for (int64_t uid : mem) {
      if (uid <= 0 || uid >= 9000000000LL) continue;
      JsonDocument req;
      req["chat_id"] = g_inst[i].group_id;
      req["user_id"] = uid;
      String body, resp;
      serializeJson(req, body);
      if (tgApi("getChatMember", body, &resp) != 200) continue;
      JsonDocument doc;
      if (deserializeJson(doc, resp) != DeserializationError::Ok) continue;
      JsonObjectConst u = doc["result"]["user"];
      if (u.isNull()) continue;
      upsertUser(uid, tgFullName(u));
      ++people;
    }
  }
  g_av_tried.clear();   // avatarTick pobierze zdjęcia ponownie
  g_users_dirty = false;
  saveConfigToLittleFS();
  g_last_refresh_ms = millis();
  Serial.printf("[TG] odswiezono: grupy=%d osoby=%d\n", groups, people);
  if (g_refresh_notify) {
    tgSend(g_refresh_notify, "Odświeżone dane z Telegramu: grupy " + String(groups) + ", osoby " + String(people) + ". Zdjęcia profilowe pobiorę w ciągu kilku minut.");
    g_refresh_notify = 0;
  }
}

void handleAvatar() {
  int64_t id = (int64_t)g_server.arg("id").toDouble();
  String p = avatarPath(id);
  if (id == 0 || !LittleFS.exists(p)) { g_server.send(404, "text/plain", "brak"); return; }
  File f = LittleFS.open(p, "r");
  g_server.sendHeader("Cache-Control", "max-age=3600");
  g_server.streamFile(f, "image/jpeg");
  f.close();
}

bool tgRegisterCommands() {
  if (g_cfg.tg_token.isEmpty()) return false;
  JsonDocument doc;
  JsonArray cmds = doc["commands"].to<JsonArray>();
  auto addCmd = [&](const char* cmd, const char* desc) {
    JsonObject o = cmds.add<JsonObject>();
    o["command"] = cmd;
    o["description"] = desc;
  };
  addCmd("menu", "Pokaz przyciski (wpis, status, raport...)");
  addCmd("wpis", "Dodaj wpis za dzisiaj");
  addCmd("status", "Aktualny bilans i stan dzisiejszego dnia");
  addCmd("budowy", "Lista budow (nazwy wspolne dla wpisow)");
  addCmd("bilans", "Ustaw bilans poczatkowy (admin)");
  addCmd("nowabudowa", "Dodaj nowa budowe");
  addCmd("statystyki", "Ile roboczodni spedzilismy na budowach");
  addCmd("ostatni", "Ostatni wpis w tej grupie");
  addCmd("cofnij", "Cofnij ostatni wpis");
  addCmd("raport", "Zestawienie z ostatnich dni jako plik");
  addCmd("zeruj", "Wyzeruj bilans (zgoda obu osob)");
  addCmd("wyczysc", "Wyczysc historie (zgoda obu osob)");
  addCmd("uczestnicy", "Wybierz, kto sie rozlicza (admin)");
  addCmd("odswiez", "Odswiez grupy, osoby i zdjecia (admin)");
  addCmd("anuluj", "Przerwij biezacy krok");
  addCmd("id", "Pokaz ID czatu i znane osoby");
  addCmd("pomoc", "Jak korzystac z bota");
  String body;
  serializeJson(doc, body);
  bool ok = tgApi("setMyCommands", body) == 200;

  // Opis widoczny w profilu bota (limity Telegrama: krótki 120, pełny 512 znaków)
  JsonDocument d1;
  d1["short_description"] = "Wasz rachmistrz: zapisuje w dzienniku, gdzie pracowaliście, i rozlicza dniówki. Robi też raporty.";
  String b1; serializeJson(d1, b1);
  tgApi("setMyShortDescription", b1);
  JsonDocument d2;
  d2["description"] = "Brygadzista — jestem waszym rachmistrzem. Zapisuję w dzienniku gdzie pracowaliście i rozliczam wasze dniówki. Mogę też przygotować dla Was raporty.";
  String b2; serializeJson(d2, b2);
  tgApi("setMyDescription", b2);
  tgApi("setChatMenuButton", "{\"menu_button\":{\"type\":\"commands\"}}");
  return ok;
}

// ---------------------------------------------------------------------------
// Teksty i pomocnicze opisy
// ---------------------------------------------------------------------------
String plDays(int n) {
  if (n < 0) n = -n;
  return n == 1 ? String("1 dzień") : (String(n) + " dni");
}

String minToHHMM(int m) {
  char b[8];
  snprintf(b, sizeof(b), "%02d:%02d", m / 60, m % 60);
  return String(b);
}

String balanceText(const InstanceState& st) {
  if (st.balance == 0) return "saldo wyrównane — brak dniówek do odpracowania";
  String a = shortName(st.u1_id), b = shortName(st.u2_id);
  if (st.balance > 0) return plDays(st.balance) + " do odpracowania — " + a + " na rzecz: " + b;
  return plDays(st.balance) + " do odpracowania — " + b + " na rzecz: " + a;
}

String plWorkers(int n) { return n == 1 ? String("1 pracownik") : (String(n) + " pracowników"); }

// Drugi uczestnik pary (gość przy together = ten, kto nie jest gospodarzem).
int64_t guestOf(const EntryItem& e, const InstanceState& st) { return e.target_id == st.u1_id ? st.u2_id : st.u1_id; }

String entryDesc(const EntryItem& e, const InstanceState& st) {
  String d;
  String w = e.crew ? " (+" + plWorkers(e.crew) + ")" : String("");
  if (e.type == "together") {
    d = "razem, na rzecz: " + shortName(e.target_id);
    if (e.crew) d += "; " + shortName(guestOf(e, st)) + w;
    if (e.crew_host) d += "; " + shortName(e.target_id) + " (+" + plWorkers(e.crew_host) + ")";
  }
  else if (e.type == "alone") d = shortName(e.actor_id) + w + " sam, na rzecz: " + shortName(e.target_id);
  else if (e.type == "solo") d = shortName(e.actor_id) + w + " solo";
  else if (e.type == "settlement") d = "rozliczenie (bilans wyzerowany)";
  else d = e.type;
  if (e.note.length()) d += " — „" + e.note + "”";
  return d;
}

bool userCovered(const InstanceState& st, const String& date, int64_t uid) {
  for (const auto& e : st.entries) {
    if (e.date != date || e.status == "cancelled") continue;
    if (e.actor_id == uid || isSharedType(e.type)) return true;
  }
  return false;
}

String groupLabel(const InstanceState& st) {
  return st.name.length() ? st.name : ("grupa " + String((long long)st.group_id));
}

String membersText(const InstanceState& st) {
  String s;
  for (int64_t m : st.members) {
    if (s.length()) s += ", ";
    s += shortName(m);
  }
  return s.length() ? s : String("nikogo jeszcze nie widzę");
}

String panelUrl() { return "http://" + g_cfg.mdns_name + ".local"; }

TgKeyboard menuKb() {
  return TgKeyboard{
    { {"👥 Razem", "e:s"}, {"🔧 Sam, na rzecz drugiego", "e:o"} },
    { {"👤 Solo", "e:x"} }
  };
}

// Menu zgłoszenia wpisu: pojawia się, gdy BOT pyta osoby rozliczane (przypomnienia) lub po /wpis.
void sendMenu(const InstanceState& st, const String& text) {
  TgKeyboard kb = menuKb();
  tgSend(st.group_id, text, &kb);
}

void sendIdInfo(int64_t chat_id, const String& title, int idx, int64_t from_id, const String& fname) {
  String t = "🆔 " + (title.length() ? title : String("Ten czat")) + "\nID czatu: " + String((long long)chat_id) + "\n\nOsoby, które widzę:";
  bool any = false;
  if (idx >= 0) {
    for (int64_t m : g_inst[idx].members) {
      t += "\n• " + shortName(m) + " — " + String((long long)m);
      if (m == g_inst[idx].u1_id || m == g_inst[idx].u2_id) t += " (rozliczany)";
      if (m == g_cfg.admin_id) t += " (admin)";
      any = true;
    }
  }
  if (!any || (idx >= 0 && !instanceHasMember(g_inst[idx], from_id)))
    t += "\n• " + (fname.length() ? fname : String("Ty")) + " — " + String((long long)from_id) + " (to Ty)";
  t += "\n\nPoznaję osoby, gdy się odezwą (komenda lub przycisk) albo dołączą do grupy.";
  tgSend(chat_id, t);
}

// ---------------------------------------------------------------------------
// Pomocnicze: stany użytkowników, wpisy
// ---------------------------------------------------------------------------
// Kody okresów w przyciskach: "7", "14", "30", "90" (dni wstecz), "m" (ten miesiąc), "a" (cały okres).
String periodCutoff(const String& code, String& label) {
  if (code == "a") { label = "cały okres"; return ""; }
  if (code == "m") {
    label = "ten miesiąc";
    return timeValid() ? currentDateStr().substring(0, 8) + "01" : String("");
  }
  int n = code.toInt();
  if (n <= 0) n = 30;
  label = "ostatnie " + String(n) + " dni";
  return dateDaysAgoStr(n);
}

TgKeyboard periodKb(const char* prefix, bool withShort) {
  String p = prefix;
  TgKeyboard kb;
  if (withShort) kb.push_back({ { "7 dni", p + "7" }, { "14 dni", p + "14" }, { "30 dni", p + "30" } });
  else kb.push_back({ { "7 dni", p + "7" }, { "30 dni", p + "30" }, { "90 dni", p + "90" } });
  kb.push_back({ { "Ten miesiąc", p + "m" }, { "Cały okres", p + "a" } });
  return kb;
}

String statsText(const InstanceState& st, const String& cutoff, const String& label) {
  struct Row { uint16_t site; int total; int p1; int p2; };
  std::vector<Row> rows;
  int all = 0;
  for (const auto& e : st.entries) {
    if (e.status == "cancelled" || e.status == "auto" || e.type == "settlement" || e.site_id == 0) continue;   // bez budowy nie liczymy
    if (cutoff.length() && e.date < cutoff) continue;
    Row* r = nullptr;
    for (auto& x : rows) if (x.site == e.site_id) { r = &x; break; }
    if (!r) { rows.push_back({ e.site_id, 0, 0, 0 }); r = &rows.back(); }
    auto add = [&](int64_t who, int n) { r->total += n; all += n; if (who == st.u1_id) r->p1 += n; else if (who == st.u2_id) r->p2 += n; };
    if (e.type == "together") { add(e.target_id, 1 + e.crew_host); add(guestOf(e, st), 1 + e.crew); } else add(e.actor_id, 1 + e.crew);
  }
  std::sort(rows.begin(), rows.end(), [](const Row& a, const Row& b) { return a.total > b.total; });
  String t = "📈 Statystyki — " + groupLabel(st) + " (" + label + ")";
  if (rows.empty()) return t + "\nBrak wpisów w tym okresie.";
  for (const auto& r : rows) {
    const Site* s = nullptr;
    for (const auto& x : st.sites) if (x.id == r.site && r.site != 0) { s = &x; break; }
    t += "\n\n🏗 " + (s ? s->name : String("(usunięta budowa)"));
    if (s) t += "\nWłaściciel: " + shortName(s->owner_id);
    t += "\nRoboczodni: " + String(r.total) + " (" + shortName(st.u1_id) + ": " + String(r.p1) + ", " + shortName(st.u2_id) + ": " + String(r.p2) + ")";
  }
  return t + "\n\nRazem: " + String(all) + " roboczodni.";
}

bool isParticipant(const InstanceState& st, int64_t uid) {
  return uid != 0 && (uid == st.u1_id || uid == st.u2_id);
}

int64_t otherUser(const InstanceState& st, int64_t uid) {
  return uid == st.u1_id ? st.u2_id : st.u1_id;
}

AwaitingNoteState* awFor(InstanceState& st, int64_t uid) {
  if (uid != 0 && uid == st.u1_id) return &st.await_u1;
  if (uid != 0 && uid == st.u2_id) return &st.await_u2;
  return nullptr;
}

EntryItem* findEntryById(InstanceState& st, const String& id) {
  for (auto& e : st.entries) if (e.id == id) return &e;
  return nullptr;
}

EntryItem* findAutoEntry(InstanceState& st, const String& date, int64_t actor) {
  for (auto& e : st.entries) {
    if (e.status == "auto" && e.date == date && e.actor_id == actor) return &e;
  }
  return nullptr;
}

void approvePendingAutos(InstanceState& st, const String& today) {
  for (auto& e : st.entries) {
    if (e.auto_pending && e.date != today) {
      e.auto_pending = false;
      if (e.status == "auto") e.status = "active";
    }
  }
}

// Zasady dnia: wpis wspólny wyklucza inne wpisy tego dnia; każda osoba ma najwyżej jeden wpis dziennie
// (dozwolone zestawy: wspólny, solo+solo, solo+"sam na rzecz drugiego"). Wpisy automatyczne i cofnięte się nie liczą.
String entryConflict(const InstanceState& st, const String& date, const String& type, int64_t actor, const String& excludeId) {
  for (const auto& e : st.entries) {
    if (e.id == excludeId || e.date != date) continue;
    if (e.status == "cancelled" || e.status == "auto" || e.type == "settlement") continue;
    if (e.type == "together")
      return "Na ten dzień jest już wpis wspólny: " + entryDesc(e, st) + ". Wpis wspólny wyklucza inne wpisy z tego samego dnia.";
    if (type == "together")
      return "Nie można dodać wpisu wspólnego — " + shortName(e.actor_id) + " ma już wpis z tego dnia: " + entryDesc(e, st) + ".";
    if (e.actor_id == actor)
      return shortName(actor) + " ma już wpis z tego dnia: " + entryDesc(e, st) + ".";
  }
  return "";
}

String duplicateReason(const InstanceState& st, const String& date, int64_t actor, char kind) {
  String type = kind == 's' ? "together" : (kind == 'o' ? "alone" : "solo");
  String r = entryConflict(st, date, type, actor, "");
  return r.length() ? r + "\nJeśli to pomyłka, użyj /cofnij." : r;
}

void resetAw(AwaitingNoteState& aw) { aw = AwaitingNoteState(); }

String truncateUtf8(const String& s, size_t maxBytes) {
  if (s.length() <= maxBytes) return s;
  size_t cut = maxBytes;
  while (cut > 0 && (((uint8_t)s[cut]) & 0xC0) == 0x80) --cut;  // nie tnij w środku znaku UTF-8
  return s.substring(0, cut);
}

// ---------------------------------------------------------------------------
// Raport CSV / plik przez sendDocument
// ---------------------------------------------------------------------------
String escapeCsvField(const String& in) {
  String out = in;
  out.replace("\"", "\"\"");
  out.replace("\r", " ");
  out.replace("\n", " ");
  return "\"" + out + "\"";
}

String buildCsvReportFrom(const InstanceState& st, const String& cutoff) {   // cutoff "" = cały okres
  String csv = "\xEF\xBB\xBF";  // BOM, żeby Excel poprawnie czytał polskie znaki
  csv += "# Brygadzista;group_id=" + String((long long)st.group_id) +
         ";balance=" + String(st.balance) +
         ";cycle_start_date=" + st.cycle_start_date + "\r\n";
  csv += "group_id;date;time;type;status;auto_pending;delta;actor_id;actor_name;target_id;target_name;note;crew;crew_host\r\n";

  for (const auto& e : st.entries) {
    if (cutoff.length() && e.date < cutoff) continue;
    csv += String((long long)st.group_id) + ";" +
           escapeCsvField(e.date) + ";" +
           escapeCsvField(e.time_str) + ";" +
           escapeCsvField(e.type) + ";" +
           escapeCsvField(e.status) + ";" +
           String(e.auto_pending ? 1 : 0) + ";" +
           String(e.delta) + ";" +
           String((long long)e.actor_id) + ";" +
           escapeCsvField(nameForUserId(e.actor_id)) + ";" +
           String((long long)e.target_id) + ";" +
           escapeCsvField(nameForUserId(e.target_id)) + ";" +
           escapeCsvField(e.note) + ";" + String(e.crew) + ";" + String(e.crew_host) + "\r\n";
  }
  return csv;
}

String buildCsvReportForDays(const InstanceState& st, int daysBack) {
  return buildCsvReportFrom(st, daysBack > 0 ? dateDaysAgoStr(daysBack) : String(""));
}

bool tgSendDocumentMultipart(int64_t chat_id, const String& fileName, const String& mimeType, const String& fileContent, const String& caption) {
  if (g_cfg.tg_token.isEmpty() || chat_id == 0) return false;
  if (g_dry_run) { Serial.printf("[TG-DRY] sendDocument %s (%u B)\n", fileName.c_str(), (unsigned)fileContent.length()); return true; }
  g_tls.stop();  // zwalniamy pamięć trwałego połączenia na czas osobnej sesji TLS
  WiFiClientSecure client;
  client.setInsecure();
  client.setTimeout(15);
  if (!client.connect("api.telegram.org", 443)) return false;

  const String boundary = "----BrygadzistaBoundary7MA4YWxkTrZu0gW";
  String partChatId = "--" + boundary + "\r\nContent-Disposition: form-data; name=\"chat_id\"\r\n\r\n" + String((long long)chat_id) + "\r\n";
  String partCaption = caption.length() ? ("--" + boundary + "\r\nContent-Disposition: form-data; name=\"caption\"\r\n\r\n" + caption + "\r\n") : "";
  String partFileHead = "--" + boundary + "\r\nContent-Disposition: form-data; name=\"document\"; filename=\"" + fileName + "\"\r\nContent-Type: " + mimeType + "\r\n\r\n";
  String partFileTail = "\r\n--" + boundary + "--\r\n";

  size_t totalLen = partChatId.length() + partCaption.length() + partFileHead.length() + fileContent.length() + partFileTail.length();
  client.print("POST /bot" + g_cfg.tg_token + "/sendDocument HTTP/1.1\r\nHost: api.telegram.org\r\nConnection: close\r\nContent-Type: multipart/form-data; boundary=" + boundary + "\r\nContent-Length: " + String(totalLen) + "\r\n\r\n");
  client.print(partChatId);
  if (partCaption.length()) client.print(partCaption);
  client.print(partFileHead);

  for (size_t pos = 0; pos < fileContent.length(); pos += 512) {
    size_t len = std::min<size_t>(512, fileContent.length() - pos);
    client.write((const uint8_t*)(fileContent.c_str() + pos), len);
  }
  client.print(partFileTail);

  unsigned long t0 = millis();
  while (!client.available() && millis() - t0 < 10000) delay(20);
  String statusLine = client.readStringUntil('\n');
  client.stop();
  return statusLine.indexOf("200") > 0;
}

// ---------------------------------------------------------------------------
// Przepływ dodawania wpisu: menu -> (na rzecz kogo?) -> budowa -> zapis
// ---------------------------------------------------------------------------
void showNotePrompt(InstanceState& st, AwaitingNoteState& aw) {
  aw.step = AW_NOTE;
  int64_t siteOwner = siteOwnerForEntry(aw.type, aw.actor_id, aw.target_id);
  aw.suggested_notes = siteNamesFor(st, siteOwner);

  String title;
  if (aw.type == "solo") title = "👤 " + shortName(aw.actor_id) + " — dzień solo";
  else if (isSharedType(aw.type)) title = "👥 Wspólny dzień, na rzecz: " + shortName(aw.target_id);
  else title = "🔧 " + shortName(aw.actor_id) + " — dzień sam, na rzecz: " + shortName(aw.target_id);
  String txt = title + ".\nWybierz budowę (lista należy do: " + shortName(siteOwner) + ")";
  bool more = siteCountFor(st, siteOwner) > aw.suggested_notes.size();
  txt += aw.suggested_notes.empty() ? ". Nie ma jeszcze żadnej — dodaj pierwszą przyciskiem poniżej." : (more ? " — ostatnio używane. Pozostałe znajdziesz przyciskiem „Szukaj”." : ".");

  TgKeyboard kb;
  for (size_t i = 0; i < aw.suggested_notes.size(); ++i) kb.push_back({ { aw.suggested_notes[i], "n:" + String((unsigned)i) } });
  if (more) kb.push_back({ { "🔍 Szukaj budowy", "n:s" } });
  kb.push_back({ { "➕ Nowa budowa", "n:+" } });
  kb.push_back({ { "Bez budowy", "n:-" }, { "Anuluj", "c" } });

  if (aw.prompt_msg_id > 0) tgEdit(st.group_id, aw.prompt_msg_id, txt, &kb);
  else aw.prompt_msg_id = tgSend(st.group_id, txt, &kb);
}

static uint8_t crewDefaultFor(const InstanceState& st, int64_t uid) {
  return uid == st.u1_id ? st.crew_def_u1 : (uid == st.u2_id ? st.crew_def_u2 : 0);
}

// Osoba, której pracownicy liczą się do bilansu: przy together — gość (nie gospodarz), w pozostałych — wykonawca.
static int64_t crewOwnerFor(const InstanceState& st, const AwaitingNoteState& aw) {
  return aw.type == "together" ? otherUser(st, aw.target_id) : aw.actor_id;
}

void showCrewPrompt(InstanceState& st, AwaitingNoteState& aw) {
  aw.step = AW_CREW;
  int64_t who = crewOwnerFor(st, aw);
  uint8_t def = crewDefaultFor(st, who);
  String txt = "👷 Ilu pracowników dodatkowo pracowało dziś z: " + shortName(who) + "?";
  TgKeyboard kb;
  std::vector<TgButton> row1, row2;
  if (def > 0) kb.push_back({ { "Jak zwykle: +" + String(def), "w:" + String(def) } });
  row1.push_back({ "Brak", "w:0" });
  for (int n = 1; n <= 3; ++n) row1.push_back({ "+" + String(n), "w:" + String(n) });
  row2.push_back({ "+4", "w:4" }); row2.push_back({ "+5", "w:5" }); row2.push_back({ "Anuluj", "c" });
  kb.push_back(row1); kb.push_back(row2);
  if (aw.prompt_msg_id > 0) tgEdit(st.group_id, aw.prompt_msg_id, txt, &kb);
  else aw.prompt_msg_id = tgSend(st.group_id, txt, &kb);
}

// Po wyborze typu (i gospodarza): pytanie o pracowników (gdy włączone w instancji), potem wybór budowy.
void afterTypeChosen(InstanceState& st, AwaitingNoteState& aw) {
  aw.crew = 0; aw.crew_host = 0;
  if (st.crew_on) {
    if (aw.type == "together") aw.crew_host = crewDefaultFor(st, aw.target_id);   // ekipa gospodarza: tylko statystyki
    showCrewPrompt(st, aw);
  } else showNotePrompt(st, aw);
}

void showHostPrompt(InstanceState& st, AwaitingNoteState& aw) {
  aw.step = AW_HOST;
  String txt = shortName(aw.actor_id) + ", na rzecz kogo dziś pracowaliście?";
  TgKeyboard kb = {
    { { "Na rzecz: " + shortName(st.u1_id), "h:1" } },
    { { "Na rzecz: " + shortName(st.u2_id), "h:2" } },
    { { "Anuluj", "c" } }
  };
  if (aw.prompt_msg_id > 0) tgEdit(st.group_id, aw.prompt_msg_id, txt, &kb);
  else aw.prompt_msg_id = tgSend(st.group_id, txt, &kb);
}

void finalizeEntry(int idx, AwaitingNoteState& aw, const String& rawNote) {
  InstanceState& st = g_inst[idx];
  String note = rawNote;
  note.trim();
  note = truncateUtf8(note, 160);
  String date = aw.target_date.length() ? aw.target_date : currentDateStr();
  int64_t actor = aw.actor_id;

  EntryItem* e = nullptr;
  if (aw.fixing_yesterday_auto && aw.target_entry_id.length()) e = findEntryById(st, aw.target_entry_id);
  if (!e) e = findAutoEntry(st, date, actor);   // wpis ręczny zastępuje własny wpis automatyczny z tego dnia

  Site* site = note.length() ? getOrCreateSite(st, siteOwnerForEntry(aw.type, actor, aw.target_id), note) : nullptr;
  if (site) { note = site->name; site->last_seq = ++st.seq_counter; }
  EntryItem fresh;
  bool isNew = (e == nullptr);
  if (isNew) {
    fresh.id = makeGeneratedEntryId("e_", actor);
    fresh.date = date;
    fresh.time_str = currentTimeStr();
    e = &fresh;
  }
  e->type = aw.type;
  e->actor_id = actor;
  e->target_id = aw.target_id;
  e->note = note;
  e->site_id = site ? site->id : 0;
  e->crew = aw.crew;
  e->crew_host = aw.crew_host;
  e->status = "active";
  e->auto_pending = false;
  if (isNew) st.entries.push_back(fresh);

  if (isSharedType(aw.type)) {     // wspólny dzień pokrywa obie osoby: automat drugiej osoby z tego dnia jest zbędny
    EntryItem* other = findAutoEntry(st, date, otherUser(st, actor));
    if (other) { other->status = "cancelled"; other->auto_pending = false; }
  }
  recalculateInstanceBalance(st);

  EntryItem desc;
  desc.type = aw.type; desc.actor_id = actor; desc.target_id = aw.target_id; desc.note = note;
  String done = "✅ Zapisane (" + date + "): " + entryDesc(desc, st) + "\nBilans: " + balanceText(st);
  int64_t promptId = aw.prompt_msg_id;
  resetAw(aw);
  runBackupIfEnabled(idx);
  tgEdit(st.group_id, promptId, done);
}

void handleMenuChoice(int idx, int64_t from, char kind, const String& cbId) {
  InstanceState& st = g_inst[idx];
  AwaitingNoteState* aw = awFor(st, from);
  if (!aw) { tgAnswerCb(cbId, "Wpisy dodają tylko osoby rozliczane w tej grupie."); return; }
  if (st.u1_id == 0 || st.u2_id == 0) { tgAnswerCb(cbId, "Najpierw trzeba wskazać dwie osoby rozliczane."); return; }
  if (!timeValid()) { tgAnswerCb(cbId, "Nie znam jeszcze aktualnej godziny — spróbuj za chwilę."); return; }

  String today = currentDateStr();
  bool fixing = aw->active && aw->step == AW_TYPE && aw->fixing_yesterday_auto;
  if (!fixing) {
    String dup = duplicateReason(st, today, from, kind);
    if (dup.length()) { tgAnswerCb(cbId); tgSend(st.group_id, dup); return; }
    resetAw(*aw);
    approvePendingAutos(st, today);   // nowy wpis bez poprawki zatwierdza wczorajsze wpisy automatyczne
    aw->target_date = today;
  }
  aw->active = true;
  aw->actor_id = from;
  tgAnswerCb(cbId);

  if (kind == 's') {
    aw->type = "together";
    showHostPrompt(st, *aw);
  } else if (kind == 'o') {
    aw->type = "alone";
    aw->target_id = otherUser(st, from);
    afterTypeChosen(st, *aw);
  } else {
    aw->type = "solo";
    aw->target_id = 0;
    afterTypeChosen(st, *aw);
  }
}

void handleGroupCommand(int idx, int64_t uid, const String& cmd, const String& arg);
void sendHelp(InstanceState& st);

void handleCallback(JsonObject cq) {
  String cbId = cq["id"] | "";
  String data = cq["data"] | "";
  int64_t from = jI64(cq["from"]["id"]);
  JsonObject msg = cq["message"];
  int64_t chat = jI64(msg["chat"]["id"]);
  int64_t mid = jI64(msg["message_id"]);
  int idx = findInstanceIndex(chat);
  if (idx < 0 || !isAuthorizedInInstance(g_inst[idx], from)) { tgAnswerCb(cbId); return; }
  InstanceState& st = g_inst[idx];

  { upsertUser(from, tgFullName(cq["from"])); noteMember(st, from); }

  if (data.startsWith("e:") && data.length() == 3) { handleMenuChoice(idx, from, data[2], cbId); return; }

  if (data.length() > 2 && (data.startsWith("s:") || data.startsWith("r:"))) {   // wybór okresu dla /statystyki i /raport
    tgAnswerCb(cbId);
    String code = data.substring(2);
    tgEdit(chat, mid, data[0] == 's' ? "Statystyki — przygotowuję…" : "Raport — przygotowuję…");
    handleGroupCommand(idx, from, data[0] == 's' ? "/statystyki" : "/raport", code == "m" ? String("miesiąc") : (code == "a" ? String("całość") : code));
    return;
  }

  if (data.startsWith("k:") && data.length() > 4) {   // zgoda autora na cofnięcie jego wpisu przez drugą osobę
    bool yes = data[2] == 'y';
    String eid = data.substring(4);
    EntryItem* te = findEntryById(st, eid);
    if (!te || te->status == "cancelled") { tgAnswerCb(cbId, "Ten wpis jest już cofnięty."); tgEdit(chat, mid, "Ten wpis jest już cofnięty."); return; }
    if (from != te->actor_id && from != g_cfg.admin_id) { tgAnswerCb(cbId, "O zgodzie decyduje autor wpisu."); return; }
    tgAnswerCb(cbId);
    if (!yes) { tgEdit(chat, mid, "Autor nie wyraził zgody — wpis zostaje."); return; }
    String what = entryDesc(*te, st);
    te->status = "cancelled"; te->auto_pending = false;
    recalculateInstanceBalance(st);
    runBackupIfEnabled(idx);
    tgEdit(chat, mid, "↩️ Cofnięte za zgodą autora: " + what + "\nBilans: " + balanceText(st));
    return;
  }

  if (data.startsWith("p:")) {   // wybór uczestników rozliczenia przez admina
    if (from != g_cfg.admin_id) { tgAnswerCb(cbId, "Tylko administrator wybiera uczestników."); return; }
    String arg = data.substring(2);
    if (arg == "r") { st.u1_id = 0; st.u2_id = 0; }
    else {
      int64_t pick = strtoll(arg.c_str(), nullptr, 10);
      if (pick != 0 && pick != st.u1_id && pick != st.u2_id) {
        if (st.u1_id == 0) st.u1_id = pick; else if (st.u2_id == 0) st.u2_id = pick;
      }
    }
    if (st.u1_id && st.u2_id) { recalculateInstanceBalance(st); saveInstanceState(idx); }
    saveConfigToLittleFS();
    String txt;
    TgKeyboard kb;
    if (st.u1_id && st.u2_id) {
      txt = "✅ Rozliczają się: " + shortName(st.u1_id) + " i " + shortName(st.u2_id) + ".\nPrzypomnienia przychodzą o " + st.prompt_time + " w dni robocze — godzinę i dni zmienisz w panelu: " + panelUrl();
      kb.push_back({ { "Zmień wybór", "p:r" } });
    } else {
      txt = String("Kto się rozlicza? Wybierz dwie osoby (najpierw pierwszą, potem drugą).") + (st.u1_id ? ("\nPierwsza: " + shortName(st.u1_id)) : "");
      for (int64_t m : st.members) if (m != st.u1_id) kb.push_back({ { shortName(m), "p:" + String((long long)m) } });
    }
    tgAnswerCb(cbId);
    tgEdit(chat, mid, txt, &kb);
    return;
  }

  if (data.startsWith("f:")) {   // poprawa / zatwierdzenie wczorajszego wpisu automatycznego
    AwaitingNoteState* aw = awFor(st, from);
    if (!aw) { tgAnswerCb(cbId, "To pytanie dotyczy osób rozliczanych w grupie."); return; }
    String today = currentDateStr();
    if (data == "f:n") {
      approvePendingAutos(st, today);
      saveInstanceState(idx);
      tgAnswerCb(cbId);
      TgKeyboard kb = menuKb();
      tgEdit(chat, mid, "Zatwierdziłem wczorajsze wpisy automatyczne. Co wpisać za dziś?", &kb);
      return;
    }
    EntryItem* pe = nullptr;
    for (auto& e : st.entries) if (e.auto_pending && e.status == "auto" && e.actor_id == from && e.date != today) { pe = &e; break; }
    if (!pe) { tgAnswerCb(cbId, "Nie widzę Twojego wpisu automatycznego do poprawy."); return; }
    resetAw(*aw);
    aw->active = true; aw->step = AW_TYPE; aw->fixing_yesterday_auto = true;
    aw->actor_id = from; aw->target_entry_id = pe->id; aw->target_date = pe->date; aw->prompt_msg_id = mid;
    tgAnswerCb(cbId);
    TgKeyboard kb = menuKb();
    tgEdit(chat, mid, "Poprawiamy wpis z dnia " + pe->date + " (" + shortName(from) + "). Co wtedy było?", &kb);
    return;
  }

  AwaitingNoteState* aw = awFor(st, from);
  if (!aw || !aw->active || aw->prompt_msg_id != mid) {
    tgAnswerCb(cbId, "To pytanie jest nieaktualne albo dotyczy kogoś innego. Użyj /wpis.");
    return;
  }
  if (data == "c") {
    resetAw(*aw);
    tgAnswerCb(cbId);
    tgEdit(chat, mid, "Anulowane. Gdy będziesz gotowy, wpisz /wpis.");
    return;
  }
  if (data.startsWith("h:") && aw->step == AW_HOST) {
    aw->type = "together";
    aw->target_id = (data == "h:1") ? st.u1_id : st.u2_id;
    tgAnswerCb(cbId);
    afterTypeChosen(st, *aw);
    return;
  }
  if (data.startsWith("w:") && aw->step == AW_CREW) {
    aw->crew = (uint8_t)constrain(data.substring(2).toInt(), 0, 9);
    tgAnswerCb(cbId);
    showNotePrompt(st, *aw);
    return;
  }
  if (data.startsWith("n:") && aw->step == AW_NOTE) {
    if (data == "n:+") {
      tgAnswerCb(cbId);
      TgKeyboard kb = { { { "Bez budowy", "n:-" }, { "Anuluj", "c" } } };
      String t = "Napisz nazwę nowej budowy" + String(g_bot_sees_all ? "." : " (jako odpowiedź na tę wiadomość).");
      if (aw->prompt_msg_id > 0) tgEdit(st.group_id, aw->prompt_msg_id, t, &kb);
      else aw->prompt_msg_id = tgSend(st.group_id, t, &kb);
      return;
    }
    if (data == "n:s") {
      tgAnswerCb(cbId);
      TgKeyboard kb = { { { "Bez budowy", "n:-" }, { "Anuluj", "c" } } };
      String t = "Napisz fragment nazwy budowy, której szukasz" + String(g_bot_sees_all ? "." : " (jako odpowiedź na tę wiadomość).");
      if (aw->prompt_msg_id > 0) tgEdit(st.group_id, aw->prompt_msg_id, t, &kb);
      else aw->prompt_msg_id = tgSend(st.group_id, t, &kb);
      return;
    }
    String note;
    if (data == "n:=") note = aw->pending_new_site;
    else if (data != "n:-") {
      size_t i = (size_t)data.substring(2).toInt();
      if (i < aw->suggested_notes.size()) note = aw->suggested_notes[i];
    }
    tgAnswerCb(cbId);
    finalizeEntry(idx, *aw, note);
    return;
  }
  tgAnswerCb(cbId);
}

// ---------------------------------------------------------------------------
// Komendy tekstowe
// ---------------------------------------------------------------------------
String adminOverview() {
  String s = "Cześć! Jestem Brygadzista 👷\nPanel WWW: " + panelUrl() + "\n\n";
  bool any = false;
  for (size_t i = 0; i < MAX_INSTANCES; ++i) {
    const InstanceState& st = g_inst[i];
    if (st.group_id == 0) continue;
    any = true;
    s += "• " + groupLabel(st) + "\n";
    if (st.u1_id && st.u2_id) s += "  rozliczają się: " + shortName(st.u1_id) + " i " + shortName(st.u2_id) + ", bilans: " + balanceText(st) + "\n";
    else s += "  nie wybrano jeszcze osób rozliczanych (w grupie: /uczestnicy)\n";
  }
  if (!any) s += "Nie mam jeszcze żadnej grupy. Dodaj mnie do grupy na Telegramie i napisz tam /start.";
  return s;
}

// Stała klawiatura pod polem wpisywania = menu bota. W grupie Telegram wysyła naciśnięcie przycisku jako odpowiedź
// na wiadomość bota z klawiaturą, więc bot je widzi nawet w trybie prywatności (stąd krótka, czytelna treść tej wiadomości).
struct KbItem { const char* label; const char* cmd; };
static const KbItem KB_ITEMS[] = {
  {"➕ Wpis", "/wpis"}, {"📊 Status", "/status"}, {"📈 Statystyki", "/statystyki"}, {"🏗 Budowy", "/budowy"},
  {"🆕 Nowa budowa", "/nowabudowa"}, {"🕘 Ostatni wpis", "/ostatni"}, {"↩️ Cofnij", "/cofnij"}, {"📄 Raport", "/raport"},
  {"⚖️ Zeruj bilans", "/zeruj"}, {"❓ Pomoc", "/pomoc"}
};

void addReplyKeyboard(JsonDocument& d) {
  JsonObject rm = d["reply_markup"].to<JsonObject>();
  JsonArray kbd = rm["keyboard"].to<JsonArray>();
  const size_t n = sizeof(KB_ITEMS) / sizeof(KB_ITEMS[0]);
  for (size_t i = 0; i < n; i += 2) {
    JsonArray row = kbd.add<JsonArray>();
    for (size_t j = i; j < i + 2 && j < n; ++j) {
      JsonObject b = row.add<JsonObject>();
      b["text"] = KB_ITEMS[j].label;
    }
  }
  rm["resize_keyboard"] = true;
  rm["is_persistent"] = true;
}

// Wysyła wiadomość razem z klawiaturą-menu (klawiatura zostaje w czacie, dopóki jej nie podmienimy).
void sendWithReplyKb(InstanceState& st, const String& text) {
  JsonDocument d;
  d["chat_id"] = st.group_id;
  d["text"] = text;
  addReplyKeyboard(d);
  String body;
  serializeJson(d, body);
  tgApi("sendMessage", body);
  st.kb_sent = true;
}

// Komenda odpowiadająca etykiecie przycisku (gdy bot widzi zwykły tekst), albo "".
String commandForLabel(const String& text) {
  for (const auto& it : KB_ITEMS) if (text == it.label) return it.cmd;
  return "";
}

void sendHelp(InstanceState& st) {
  String helpText =
    "Brygadzista — jestem Waszym rachmistrzem 👷\n"
    "Zapisuję w dzienniku, gdzie pracowaliście, i rozliczam Wasze dniówki: pilnuję, ile dni każdy z Was ma jeszcze do odpracowania. Mogę też przygotować raporty.\n\n"
    "Codziennie o " + st.prompt_time + " zapytam, jak minął dzień. Wpis możesz też dodać sam w każdej chwili. Wystarczy klikać przyciski pod polem wpisywania — komendy są dla zaawansowanych:\n\n"
    "/menu — pokaż menu pod polem wpisywania\n"
    "/wpis — dodaj wpis za dziś (razem / sam na rzecz drugiego / solo)\n"
    "/status — aktualny bilans\n"
    "/budowy — lista budów\n"
    "/statystyki [miesiąc] — ile roboczodni na której budowie\n"
    "/ostatni — ostatni wpis\n"
    "/cofnij — cofnij ostatni wpis\n"
    "/raport [dni] [txt] — plik z zestawieniem (domyślnie 14 dni)\n"
    "/zeruj — wyzeruj bilans, np. po rozliczeniu gotówką (zgoda obu osób)\n"
    "/wyczysc — wyczyść całą historię (zgoda obu osób)\n"
    "/anuluj — przerwij bieżący krok\n"
    "/uczestnicy — wybór osób rozliczanych (admin)\n"
    "/bilans [liczba] — bilans początkowy (admin)\n"
    "/nowabudowa — dodaj budowę (należy do Ciebie)\n"
    "/id — pokaż ID czatu i wszystkich znanych osób";
  if (!st.kb_sent) sendWithReplyKb(st, "📋 Menu Brygadzisty");
  tgSend(st.group_id, helpText);
}

void handleGroupCommand(int idx, int64_t uid, const String& cmd, const String& arg) {
  InstanceState& st = g_inst[idx];
  bool participant = isParticipant(st, uid);

  if (cmd == "/pomoc" || cmd == "/start") { sendHelp(st); return; }
  if (cmd == "/menu") {
    sendWithReplyKb(st, "📋 Menu Brygadzisty");
    return;
  }

  if (cmd == "/nowabudowa") {
    AwaitingNoteState* na = awFor(st, uid);
    if (!na) { tgSend(st.group_id, "Budowy dodają tylko osoby rozliczane w tej grupie."); return; }
    resetAw(*na);
    na->active = true; na->step = AW_NEWSITE; na->actor_id = uid;
    TgKeyboard kb = { { { "Anuluj", "c" } } };
    na->prompt_msg_id = tgSend(st.group_id, shortName(uid) + ", napisz nazwę nowej budowy" + String(g_bot_sees_all ? "." : " (jako odpowiedź na tę wiadomość)."), &kb);
    return;
  }

  if (cmd == "/odswiez") {
    if (uid != g_cfg.admin_id) { tgSend(st.group_id, "Odświeżanie danych zleca administrator."); return; }
    g_refresh_request = true; g_refresh_notify = st.group_id;
    tgSend(st.group_id, "Odświeżam grupy i osoby z Telegramu…");
    return;
  }
  if (cmd == "/uczestnicy") {
    if (uid != g_cfg.admin_id) { tgSend(st.group_id, "Uczestników rozliczenia wybiera administrator."); return; }
    if (st.members.size() < 2) {
      tgSend(st.group_id, "Widzę na razie: " + membersText(st) + ". Niech każda osoba z tej grupy napisze tu cokolwiek (np. /id), żebym ją poznał, i spróbuj ponownie.");
      return;
    }
    st.u1_id = 0; st.u2_id = 0;
    TgKeyboard kb;
    for (int64_t m : st.members) kb.push_back({ { shortName(m), "p:" + String((long long)m) } });
    tgSend(st.group_id, "Kto się rozlicza? Wybierz dwie osoby (najpierw pierwszą, potem drugą).", &kb);
    return;
  }

  if (st.u1_id == 0 || st.u2_id == 0) {
    if (cmd == "/status" || cmd == "/wpis" || cmd == "/ostatni" || cmd == "/cofnij" || cmd == "/zeruj" || cmd == "/wyczysc" || cmd == "/raport") {
      tgSend(st.group_id, "Nie wiem jeszcze, które dwie osoby się rozliczają. Widzę tu: " + membersText(st) + ".\nAdministrator może to ustawić komendą /uczestnicy albo w panelu: " + panelUrl());
      return;
    }
  }

  if (cmd == "/wpis") {
    if (!participant) { tgSend(st.group_id, "Wpisy dodają tylko osoby rozliczane w tej grupie (" + shortName(st.u1_id) + " i " + shortName(st.u2_id) + ")."); return; }
    sendMenu(st, shortName(uid) + ", co wpisać za dzisiaj?");
  } else if (cmd == "/status") {
    String t = "📊 " + groupLabel(st) + "\nBilans: " + balanceText(st) + "\nLiczony od: " + st.cycle_start_date;
    tgSend(st.group_id, t);
  } else if (cmd == "/statystyki") {
    if (arg.length() == 0) { TgKeyboard kb = periodKb("s:", false); tgSend(st.group_id, "Za jaki okres pokazać statystyki?", &kb); return; }
    String a = arg; a.toLowerCase();
    String code = a.startsWith("mie") ? "m" : (a.startsWith("ca") || a.startsWith("wsz") || a == "all" ? "a" : String(a.toInt() > 0 ? a.toInt() : 30));
    String label; String cutoff = periodCutoff(code, label);
    tgSend(st.group_id, statsText(st, cutoff, label));
  } else if (cmd == "/bilans") {
    if (uid != g_cfg.admin_id) { tgSend(st.group_id, "Bilans początkowy ustawia administrator."); return; }
    if (st.u1_id == 0 || st.u2_id == 0) { tgSend(st.group_id, "Najpierw trzeba wskazać dwie osoby rozliczane (/uczestnicy)."); return; }
    String a = arg; a.trim();
    bool numeric = a.length() > 0 && (isDigit(a[0]) || ((a[0] == '-' || a[0] == '+') && a.length() > 1));
    if (!numeric) {
      tgSend(st.group_id, "Bilans początkowy: " + String(st.initial_balance) + " (aktualny bilans: " + balanceText(st) + ").\nUstaw: /bilans LICZBA — dodatnia: " + shortName(st.u1_id) + " ma do odpracowania tyle dni na rzecz: " + shortName(st.u2_id) + ", ujemna: odwrotnie.");
      return;
    }
    st.initial_balance = constrain(a.toInt(), -999, 999);
    recalculateInstanceBalance(st);
    saveInstanceState(idx);
    runBackupIfEnabled(idx);
    tgSend(st.group_id, "Ustawiono bilans początkowy: " + String(st.initial_balance) + ".\nBilans: " + balanceText(st));
  } else if (cmd == "/budowy") {
    String t = "🏗 Budowy";
    for (int64_t o : { st.u1_id, st.u2_id }) {
      t += "\n\n" + shortName(o) + ":";
      bool any = false;
      for (const auto& x : st.sites) if (x.owner_id == o) { t += "\n• " + x.name; any = true; }
      if (!any) t += "\n(brak)";
    }
    t += "\n\nNową budowę dodasz przyciskiem „Nowa budowa” w menu (/menu) albo przy dodawaniu wpisu.";
    tgSend(st.group_id, t);
  } else if (cmd == "/ostatni") {
    if (st.entries.empty()) { tgSend(st.group_id, "Nie ma jeszcze żadnych wpisów."); return; }
    const EntryItem& e = st.entries.back();
    String stat = e.status == "cancelled" ? " [cofnięty]" : (e.status == "auto" ? " [automatyczny]" : "");
    tgSend(st.group_id, "Ostatni wpis: " + e.date + " " + e.time_str + "\n" + entryDesc(e, st) + stat + "\nDodał(a): " + shortName(e.actor_id));
  } else if (cmd == "/cofnij") {
    for (int i = (int)st.entries.size() - 1; i >= 0; --i) {
      if (st.entries[i].status != "cancelled") {
        String what = entryDesc(st.entries[i], st);
        {
          const EntryItem& le = st.entries[i];
          bool allowed = (uid == g_cfg.admin_id) || (le.type == "together" ? participant : (le.actor_id == uid || (le.status == "auto" && participant)));
          if (!allowed) {
            if (!participant) { tgSend(st.group_id, "Wpisy cofają tylko osoby rozliczane w tej grupie albo administrator."); return; }
            String author = shortName(le.actor_id);
            TgKeyboard kb = { { { "Zgoda", "k:y:" + le.id }, { "Odmowa", "k:n:" + le.id } } };
            tgSend(st.group_id, shortName(uid) + " chce cofnąć wpis: " + what + "\nAutor wpisu: " + author + ". " + author + ", czy się zgadzasz?", &kb);
            return;
          }
        }
        st.entries[i].status = "cancelled";
        st.entries[i].auto_pending = false;
        recalculateInstanceBalance(st);
        runBackupIfEnabled(idx);
        tgSend(st.group_id, "↩️ Cofnięte: " + what + "\nBilans: " + balanceText(st));
        return;
      }
    }
    tgSend(st.group_id, "Nie mam czego cofać — wszystkie wpisy są już cofnięte albo lista jest pusta.");
  } else if (cmd == "/raport") {
    String lowerArg = arg; lowerArg.toLowerCase();
    bool wantsTxt = lowerArg.indexOf("txt") >= 0;
    if (arg.length() == 0) { TgKeyboard kb = periodKb("r:", true); tgSend(st.group_id, "Za jaki okres przygotować raport?", &kb); return; }
    String code = lowerArg.startsWith("mie") ? "m" : (lowerArg.startsWith("ca") || lowerArg.startsWith("wsz") ? "a" : String(arg.toInt() > 0 ? arg.toInt() : 14));
    String label; String cutoff = periodCutoff(code, label);
    String content = buildCsvReportFrom(st, cutoff);
    String fname = "raport_" + String((long long)st.group_id) + "_" + code + "." + (wantsTxt ? "txt" : "csv");
    String mime = wantsTxt ? "text/plain; charset=utf-8" : "text/csv; charset=utf-8";
    String cap = "Zestawienie: " + label + ". Bilans: " + balanceText(st);
    if (!tgSendDocumentMultipart(st.group_id, fname, mime, content, cap)) {
      tgSend(st.group_id, "Nie udało się wysłać pliku. Spróbuj za chwilę albo pobierz CSV z panelu: " + panelUrl());
    }
  } else if (cmd == "/zeruj" || cmd == "/wyczysc") {
    if (!participant) { tgSend(st.group_id, "Tę operację zatwierdzają tylko osoby rozliczane (" + shortName(st.u1_id) + " i " + shortName(st.u2_id) + ")."); return; }
    String act = (cmd == "/zeruj") ? "zero" : "clean";
    String what = (cmd == "/zeruj") ? "Wyzerowanie bilansu" : "Wyczyszczenie całej historii";
    if (!timeValid()) { tgSend(st.group_id, "Nie znam jeszcze aktualnej godziny — spróbuj za chwilę."); return; }
    if (!st.pending.active || st.pending.action != act || nowEpoch() > st.pending.expires_at) {
      st.pending.active = true;
      st.pending.action = act;
      st.pending.initiator_id = uid;
      st.pending.confirmed_u1 = (uid == st.u1_id);
      st.pending.confirmed_u2 = (uid == st.u2_id);
      st.pending.expires_at = nowEpoch() + 900;
      tgSend(st.group_id, what + " wymaga zgody obu osób. Zgoda od: " + shortName(uid) + ".\n" + shortName(otherUser(st, uid)) + ", napisz " + cmd + ", żeby potwierdzić (masz 15 minut).");
      return;
    }
    if (uid == st.u1_id) st.pending.confirmed_u1 = true;
    if (uid == st.u2_id) st.pending.confirmed_u2 = true;
    if (st.pending.confirmed_u1 && st.pending.confirmed_u2) {
      if (act == "zero") {
        EntryItem ev;
        ev.id = makeGeneratedEntryId("z_", uid);
        ev.date = currentDateStr();
        ev.time_str = currentTimeStr();
        ev.type = "settlement";
        ev.actor_id = uid;
        ev.note = "Rozliczenie — bilans wyzerowany za zgodą obu osób";
        ev.status = "active";
        st.entries.push_back(ev);
        recalculateInstanceBalance(st);
        tgSend(st.group_id, "✅ Bilans wyzerowany. Nowy cykl liczymy od " + st.cycle_start_date + ".");
      } else {
        st.entries.clear();
        st.balance = 0;
        st.cycle_start_date = currentDateStr();
        tgSend(st.group_id, "🧹 Historia wyczyszczona. Zaczynamy od nowa, od " + st.cycle_start_date + ".");
      }
      st.pending.active = false;
      runBackupIfEnabled(idx);
    } else {
      tgSend(st.group_id, "Zgoda od " + shortName(uid) + " odnotowana. Czekam jeszcze na " + shortName(otherUser(st, uid)) + ".");
    }
  } else if (cmd == "/anuluj") {
    AwaitingNoteState* aw = awFor(st, uid);
    int64_t pid = aw ? aw->prompt_msg_id : 0;
    bool had = (aw && aw->active) || (st.pending.active && st.pending.initiator_id == uid);
    if (aw) resetAw(*aw);
    if (st.pending.active && st.pending.initiator_id == uid) st.pending.active = false;
    if (pid > 0) tgEdit(st.group_id, pid, "Anulowane.");
    else tgSend(st.group_id, had ? "Anulowane." : "Nic nie było w toku.");
  }
}

// Zwykły tekst w grupie: komentarz do wpisu, jeśli ta osoba właśnie go podaje.
void handleFreeText(int idx, int64_t from, const String& text) {
  InstanceState& st = g_inst[idx];
  AwaitingNoteState* aw = awFor(st, from);
  if (!aw || !aw->active) return;
  if (aw->step == AW_NOTE) {
    // Wpisany tekst = wyszukiwanie wśród budów właściciela. Dokładna nazwa lub brak podobnych → zapis (nowa budowa powstaje automatycznie).
    int64_t owner = siteOwnerForEntry(aw->type, aw->actor_id, aw->target_id);
    String q = text; q.trim();
    std::vector<String> found = siteSearchFor(st, owner, q);
    bool exact = false;
    String qn = normalizeComment(q);
    for (const auto& s : st.sites) if (s.owner_id == owner && s.norm == qn) exact = true;
    if (found.empty() || exact) { finalizeEntry(idx, *aw, text); return; }
    aw->suggested_notes = found;
    aw->pending_new_site = truncateUtf8(q, 60);
    TgKeyboard kb;
    for (size_t i = 0; i < found.size(); ++i) kb.push_back({ { found[i], "n:" + String((unsigned)i) } });
    kb.push_back({ { "➕ Dodaj nową: " + aw->pending_new_site, "n:=" } });
    kb.push_back({ { "Bez budowy", "n:-" }, { "Anuluj", "c" } });
    String t = "Znalezione budowy dla „" + q + "” (lista należy do: " + shortName(owner) + "):";
    if (aw->prompt_msg_id > 0) tgEdit(st.group_id, aw->prompt_msg_id, t, &kb);
    else aw->prompt_msg_id = tgSend(st.group_id, t, &kb);
  }
  else if (aw->step == AW_NEWSITE) {
    String name = truncateUtf8(text, 60); name.trim();
    Site* s = getOrCreateSite(st, aw->actor_id, name);
    int64_t pid = aw->prompt_msg_id;
    resetAw(*aw);
    if (!s) { tgSend(st.group_id, "Nie udało się dodać budowy (pusta nazwa albo osiągnięto limit)."); return; }
    saveInstanceState(idx);
    tgEdit(st.group_id, pid, "✅ Dodano budowę: " + s->name + "\nWłaściciel: " + shortName(s->owner_id) + ". Będzie dostępna przy kolejnych wpisach.");
  }
}

// ---------------------------------------------------------------------------
// Grupy, parowanie administratora, aktualizacje z Telegrama
// ---------------------------------------------------------------------------
void tgSeedAdmins(int idx) {
  InstanceState& st = g_inst[idx];
  JsonDocument req;
  req["chat_id"] = st.group_id;
  String body, resp;
  serializeJson(req, body);
  if (tgApi("getChatAdministrators", body, &resp) != 200) return;
  JsonDocument doc;
  if (deserializeJson(doc, resp) != DeserializationError::Ok) return;
  for (JsonObject m : doc["result"].as<JsonArray>()) {
    JsonObject u = m["user"];
    if (u["is_bot"] | false) continue;
    upsertUser(jI64(u["id"]), tgFullName(u));
    noteMember(st, jI64(u["id"]));
  }
}

int adoptGroup(int64_t chat_id, const String& title) {
  int idx = findInstanceIndex(chat_id);
  if (idx >= 0) { if (title.length()) g_inst[idx].name = title; return idx; }
  for (size_t i = 0; i < MAX_INSTANCES; ++i) {
    if (g_inst[i].group_id == 0) {
      g_inst[i].group_id = chat_id;
      g_inst[i].name = title;
      g_inst[i].u1_id = 0;
      g_inst[i].u2_id = 0;
      g_inst[i].members.clear();
      loadInstanceState((int)i);
      saveConfigToLittleFS();
      Serial.printf("[GRUPA] dodano grupe %lld (%s) jako instancje %u\n", (long long)chat_id, title.c_str(), (unsigned)i);
      return (int)i;
    }
  }
  return -1;
}

void greetNewGroup(int idx) {
  InstanceState& st = g_inst[idx];
  tgSeedAdmins(idx);
  String t = "Cześć! Brygadzista, Wasz rachmistrz 👷. Zapisuję w dzienniku, gdzie pracowaliście, i rozliczam Wasze dniówki.\n\n"
             "Zapamiętuję osoby, które się tu odzywają. Widzę już: " + membersText(st) + ".\n"
             "Gdy będą tu wszyscy, administrator wybiera osoby rozliczane komendą /uczestnicy (albo w panelu " + panelUrl() + ").\n"
             "Wszystkie komendy: /pomoc";
  tgSend(st.group_id, t);
}

void handleMigration(int64_t oldId, int64_t newId) {
  int idx = findInstanceIndex(oldId);
  if (idx < 0 || oldId == newId) return;
  String oldPath = instanceFilePath(oldId);
  g_inst[idx].group_id = newId;
  String newPath = instanceFilePath(newId);
  if (LittleFS.exists(oldPath)) { LittleFS.remove(newPath); LittleFS.rename(oldPath, newPath); }
  saveConfigToLittleFS();
  saveInstanceState(idx);
  Serial.printf("[GRUPA] migracja grupy %lld -> %lld\n", (long long)oldId, (long long)newId);
}

// Czy to polecenie dla nas? Zwraca: 0 = nie komenda, 1 = komenda dla tego bota, 2 = komenda dla innego bota.
int parseCommand(const String& text, String& cmd, String& arg) {
  if (!text.startsWith("/")) return 0;
  cmd = text;
  arg = "";
  int sp = cmd.indexOf(' ');
  if (sp > 0) { arg = cmd.substring(sp + 1); arg.trim(); cmd = cmd.substring(0, sp); }
  int nl = cmd.indexOf('\n');
  if (nl > 0) cmd = cmd.substring(0, nl);
  int at = cmd.indexOf('@');
  if (at > 0) {
    String target = cmd.substring(at + 1);
    cmd = cmd.substring(0, at);
    if (g_bot_username.length() && !target.equalsIgnoreCase(g_bot_username)) return 2;
  }
  cmd.toLowerCase();
  return 1;
}

void handlePrivateMessage(int64_t from, const String& label, const String& cmd, const String& arg) {
  if (cmd == "/id") { tgSend(from, "Twoje ID: " + String((long long)from)); return; }
  if (cmd == "/start") {
    if (g_cfg.admin_id == 0) {
      if (g_pair_code.length() && g_pair_fail < 5 && arg == g_pair_code) {
        g_cfg.admin_id = from;
        g_pair_code = "";
        upsertUser(from, label);
        saveConfigToLittleFS();
        g_users_dirty = false;
        Serial.printf("[ADMIN] sparowano administratora %lld\n", (long long)from);
        tgSend(from, "Dziękuję, " + label + ". Od teraz jesteś administratorem Brygadzisty.\n\nCo dalej:\n1. Dodaj mnie do grupy na Telegramie (z osobami, które się rozliczają).\n2. Napisz w tej grupie /start.\n3. Gdy wszyscy się odezwą, wybierz osoby rozliczane komendą /uczestnicy.\n\nPanel WWW: " + panelUrl());
      } else {
        if (arg.length()) g_pair_fail++;
        tgSend(from, "Cześć! Jestem Brygadzista 👷. Żeby mnie sparować, wyślij /start KOD — kod znajdziesz w panelu WWW (" + panelUrl() + ") albo w logu portu szeregowego urządzenia.");
      }
    } else if (from == g_cfg.admin_id) {
      tgSend(from, adminOverview());
    } else {
      tgSend(from, "Cześć! Działam w grupach — poproś administratora, żeby dodał mnie do Waszej grupy.");
    }
    return;
  }
  if (from == g_cfg.admin_id && cmd == "/odswiez") { g_refresh_request = true; g_refresh_notify = from; tgSend(from, "Odświeżam grupy i osoby z Telegramu…"); return; }
  if (from == g_cfg.admin_id && (cmd == "/status" || cmd == "/pomoc")) tgSend(from, adminOverview());
}

void sendPrivacyWarningIfNeeded() {
  if (g_cfg.admin_id == 0 || g_cfg.privacy_warned || !g_bot_info_ok || g_bot_sees_all) return;
  tgSend(g_cfg.admin_id,
    "Uwaga: w grupach mam włączony tryb prywatności, więc widzę tylko komendy, przyciski i odpowiedzi na moje wiadomości. "
    "Komentarze do wpisów działają wtedy tylko jako odpowiedź na moje pytanie. "
    "Jeśli chcesz pisać je zwykłym tekstem: @BotFather → /setprivacy → wybierz bota → Disable (potem usuń mnie z grupy i dodaj ponownie).");
  g_cfg.privacy_warned = true;
  saveConfigToLittleFS();
}

void processMessage(JsonObject msg) {
  JsonObject chatObj = msg["chat"];
  int64_t chat_id = jI64(chatObj["id"]);
  String chatType = chatObj["type"] | "";
  JsonObject fromObj = msg["from"];
  int64_t from_id = jI64(fromObj["id"]);
  bool fromBot = fromObj["is_bot"] | false;
  String fname = tgFullName(fromObj);

  if (!msg["migrate_to_chat_id"].isNull()) { handleMigration(chat_id, jI64(msg["migrate_to_chat_id"])); return; }

  // zbieranie osób z grupy: autor wiadomości oraz nowi członkowie
  int idx = findInstanceIndex(chat_id);
  String chatTitle = chatObj["title"] | "";
  if (chatType != "private") {
    rememberGroup(chat_id, chatTitle);   // lista grup, do których należy bot (wybór w WebUI)
    if (idx >= 0) {
      if (chatTitle.length() && g_inst[idx].name != chatTitle) { g_inst[idx].name = chatTitle; g_users_dirty = true; }
      if (!fromBot) { upsertUser(from_id, fname); noteMember(g_inst[idx], from_id); }
      for (JsonObject nm : msg["new_chat_members"].as<JsonArray>()) {
        if (nm["is_bot"] | false) continue;
        upsertUser(jI64(nm["id"]), tgFullName(nm));
        noteMember(g_inst[idx], jI64(nm["id"]));
      }
    }
  }

  String text = msg["text"] | "";
  text.trim();
  if (text.isEmpty() || fromBot) return;

  int64_t msgDate = jI64(msg["date"]);
  if (timeValid() && msgDate > 0 && (int64_t)time(nullptr) - msgDate > 900) {
    Serial.println("[TG] pomijam stara wiadomosc (>15 min)");
    return;
  }

  String cmd, arg;
  int isCmd = parseCommand(text, cmd, arg);
  if (isCmd == 2) return;

  if (chatType == "private") { if (isCmd == 1) handlePrivateMessage(from_id, fname, cmd, arg); return; }

  if (isCmd == 1 && cmd == "/id") { sendIdInfo(chat_id, chatTitle, idx, from_id, fname); return; }

  if (idx < 0) {   // grupa jeszcze nieznana
    if (isCmd == 1 && cmd == "/start") {
      if (g_cfg.admin_id == 0) {
        tgSend(chat_id, "Najpierw trzeba mnie sparować: administrator niech napisze do mnie prywatnie /start KOD (kod jest w panelu WWW lub w logu urządzenia).");
      } else if (from_id == g_cfg.admin_id) {
        int ni = adoptGroup(chat_id, chatObj["title"] | "");
        if (ni < 0) tgSend(chat_id, "Obsługuję już maksymalną liczbę grup (" + String((unsigned)MAX_INSTANCES) + ").");
        else { upsertUser(from_id, fname); noteMember(g_inst[ni], from_id); greetNewGroup(ni); }
      } else {
        tgSend(chat_id, "Tę grupę może dodać tylko administrator bota.");
      }
    }
    return;
  }

  if (!isAuthorizedInInstance(g_inst[idx], from_id)) return;   // osoby spoza pary ani admin: bot milczy
  if (isCmd == 1) handleGroupCommand(idx, from_id, cmd, arg);
  else {
    String lc = commandForLabel(text);
    if (lc.length()) handleGroupCommand(idx, from_id, lc, "");
    else handleFreeText(idx, from_id, text);
  }
}

void processMyChatMember(JsonObject mcm) {
  JsonObject chatObj = mcm["chat"];
  String chatType = chatObj["type"] | "";
  if (chatType == "private" || chatType == "channel") return;
  String status = mcm["new_chat_member"]["status"] | "";
  int64_t chat_id = jI64(chatObj["id"]);
  if (status == "left" || status == "kicked") { forgetGroup(chat_id); return; }
  if (status != "member" && status != "administrator") return;
  rememberGroup(chat_id, chatObj["title"] | "");
  int64_t from_id = jI64(mcm["from"]["id"]);
  String fname = tgFullName(mcm["from"]);
  if (g_cfg.admin_id == 0) {
    tgSend(chat_id, "Cześć! Jestem Brygadzista 👷. Zanim zacznę, administrator musi mnie sparować: prywatnie /start KOD (kod w panelu WWW lub w logu urządzenia). Potem niech napisze tu /start.");
    return;
  }
  if (from_id != g_cfg.admin_id) return;
  int ni = adoptGroup(chat_id, chatObj["title"] | "");
  if (ni < 0) { tgSend(chat_id, "Obsługuję już maksymalną liczbę grup (" + String((unsigned)MAX_INSTANCES) + ")."); return; }
  upsertUser(from_id, fname);
  noteMember(g_inst[ni], from_id);
  greetNewGroup(ni);
}

void processUpdate(JsonObject upd) {
  if (!upd["message"].isNull()) processMessage(upd["message"]);
  else if (!upd["callback_query"].isNull()) handleCallback(upd["callback_query"]);
  else if (!upd["my_chat_member"].isNull()) processMyChatMember(upd["my_chat_member"]);
  if (g_users_dirty) { g_users_dirty = false; saveConfigToLittleFS(); }
}

void saveTgOffset() {
  File f = LittleFS.open(TG_OFFSET_PATH, "w");
  if (!f) return;
  f.print((long long)g_tg_update_offset);
  f.close();
}

void loadTgOffset() {
  if (!LittleFS.exists(TG_OFFSET_PATH)) { g_offset_known = false; return; }
  File f = LittleFS.open(TG_OFFSET_PATH, "r");
  if (!f) return;
  String s = f.readString();
  f.close();
  g_tg_update_offset = strtoll(s.c_str(), nullptr, 10);
  g_offset_known = g_tg_update_offset > 0;
}

void pollTelegram() {
  if (g_dry_run || g_cfg.tg_token.isEmpty() || WiFi.status() != WL_CONNECTED) return;
  JsonDocument req;
  if (!g_offset_known) { req["offset"] = -1; req["limit"] = 1; }   // pierwsze uruchomienie: pomijamy zaległe wiadomości
  else { req["offset"] = g_tg_update_offset; req["limit"] = 8; }
  req["timeout"] = 0;
  JsonArray au = req["allowed_updates"].to<JsonArray>();
  au.add("message");
  au.add("callback_query");
  au.add("my_chat_member");
  String body, resp;
  serializeJson(req, body);
  int code = tgApi("getUpdates", body, &resp);
  if (code != 200) {
    if (g_tg_fail >= 400) { Serial.println("[TG] zbyt wiele bledow, restart"); ESP.restart(); }
    return;
  }
  JsonDocument doc;
  if (deserializeJson(doc, resp) != DeserializationError::Ok || !(doc["ok"] | false)) return;

  bool offsetChanged = false;
  bool wasKnown = g_offset_known;
  for (JsonObject upd : doc["result"].as<JsonArray>()) {
    int64_t upd_id = jI64(upd["update_id"]);
    if (upd_id >= g_tg_update_offset) { g_tg_update_offset = upd_id + 1; offsetChanged = true; }
    if (!wasKnown) continue;   // zaległe aktualizacje z czasu przed pierwszym startem ignorujemy
    processUpdate(upd);
  }
  g_offset_known = true;
  if (offsetChanged) saveTgOffset();
}

// ============================================================================
// 6. HARMONOGRAM T, T+1h, T+2h I KOLEJNY DZIEŃ
// ============================================================================
void addAutoSoloForUser(InstanceState& st, const String& dateStr, int64_t uid) {
  if (uid == 0 || userCovered(st, dateStr, uid)) return;
  EntryItem e;
  e.id = "auto_" + dateStr + "_" + String((long long)uid);
  e.date = dateStr;
  e.time_str = currentTimeStr();
  e.type = "solo";
  e.actor_id = uid;
  e.note = "Wpis automatyczny (brak zgłoszenia)";
  e.status = "auto";
  e.auto_pending = true;
  e.delta = 0;
  st.entries.push_back(e);
}

String missingNames(const InstanceState& st, bool m1, bool m2) {
  if (m1 && m2) return shortName(st.u1_id) + " i " + shortName(st.u2_id);
  return m1 ? shortName(st.u1_id) : shortName(st.u2_id);
}

void checkSchedule() {
  if (!timeValid()) return;
  String today = currentDateStr();
  int nowMin = currentMinutesOfDay();
  int dow = currentDayOfWeekMon1();

  for (size_t i = 0; i < MAX_INSTANCES; ++i) {
    InstanceState& st = g_inst[i];
    if (st.group_id == 0) continue;
    if (g_sim_mode && st.group_id > SIM_GROUP_MAX) continue;   // w trybie testowym ruszamy tylko grupy symulatora
    if (st.u1_id == 0 || st.u2_id == 0) continue;

    if (st.last_sched_date != today) {
      st.last_sched_date = today;
      st.reminded_t = false;
      st.reminded_t1 = false;
      st.auto_t2_done = false;
      st.yesterday_prompted = false;
      saveInstanceState((int)i);
    }

    if (!st.yesterday_prompted && nowMin >= 8 * 60) {   // pytanie o wczorajszy automat dopiero rano, nie o północy
      bool a1 = false, a2 = false;
      for (const auto& e : st.entries) {
        if (e.auto_pending && e.status == "auto" && e.date != today) {
          if (e.actor_id == st.u1_id) a1 = true;
          if (e.actor_id == st.u2_id) a2 = true;
        }
      }
      st.yesterday_prompted = true;
      if (a1 || a2) {
        TgKeyboard kb = { { { "✏️ Popraw wczorajszy wpis", "f:y" }, { "➕ Nowy wpis na dziś", "f:n" } } };
        tgSend(st.group_id,
          "Wczoraj nikt nie zgłosił dnia, więc dopisałem wpis solo dla: " + missingNames(st, a1, a2) + " (bez wpływu na bilans).\n"
          "Chcesz go poprawić? Jeśli zaczniesz nowy wpis, wczorajszy automat zostanie zatwierdzony bez zmian.", &kb);
      }
      saveInstanceState((int)i);
    }

    if (!isScheduledDay(st, dow)) continue;
    int tMin = parseTimeToMinutes(st.prompt_time);
    int t1Min = std::min(tMin + 60, 1437);
    int tAuto = std::min(tMin + 120, 1439);
    bool m1 = !userCovered(st, today, st.u1_id);
    bool m2 = !userCovered(st, today, st.u2_id);

    if (!st.auto_t2_done && nowMin >= tAuto) {
      st.auto_t2_done = st.reminded_t1 = st.reminded_t = true;
      if (m1 || m2) {
        if (m1) addAutoSoloForUser(st, today, st.u1_id);
        if (m2) addAutoSoloForUser(st, today, st.u2_id);
        runBackupIfEnabled((int)i);
        tgSend(st.group_id, "Minęły dwie godziny bez wpisu, więc dopisałem dzień solo dla: " + missingNames(st, m1, m2) + " (bez wpływu na bilans). Jutro zapytam, czy chcecie to poprawić.");
      }
      saveInstanceState((int)i);
    } else if (!st.reminded_t1 && nowMin >= t1Min) {
      st.reminded_t1 = st.reminded_t = true;
      if (m1 || m2) sendMenu(st, "Przypominam jeszcze raz — brak wpisu za dziś: " + missingNames(st, m1, m2) + ".\nJeśli do " + minToHHMM(tAuto) + " nic nie zgłosicie, dopiszę dzień solo automatycznie.");
      saveInstanceState((int)i);
    } else if (!st.reminded_t && nowMin >= tMin) {
      st.reminded_t = true;
      if (m1 && m2) sendMenu(st, "Cześć " + shortName(st.u1_id) + " i " + shortName(st.u2_id) + "! 👷 Jak minął dzisiejszy dzień? Zgłoście wpis poniżej.");
      else if (m1 || m2) sendMenu(st, missingNames(st, m1, m2) + ", jak minął Twój dzień? Brakuje dzisiejszego wpisu.");
      saveInstanceState((int)i);
    }
  }
}

// ============================================================================
// 7. CAPTIVE PORTAL I ENDPOINTY WEBUI
// ============================================================================
static const char CAPTIVE_PORTAL_HTML[] PROGMEM = R"rawliteral(
<!DOCTYPE html>
<html lang="pl">
<head>
  <meta charset="UTF-8" />
  <meta name="viewport" content="width=device-width, initial-scale=1.0" />
  <title>Brygadzista-Setup — Konfiguracja Wi-Fi</title>
  <style>
    body { font-family: system-ui, sans-serif; background: #0f172a; color: #f8fafc; margin: 0; padding: 20px; }
    .box { max-width: 440px; margin: 0 auto; background: #1e293b; border: 1px solid #334155; border-radius: 12px; padding: 20px; }
    h1 { font-size: 1.2rem; margin: 0 0 8px; }
    p { color: #94a3b8; font-size: 0.85rem; margin: 0 0 16px; }
    label { display: block; font-size: 0.8rem; color: #cbd5e1; margin: 10px 0 4px; }
    input { width: 100%; padding: 9px 10px; border-radius: 8px; border: 1px solid #334155; background: #0b1220; color: #f8fafc; box-sizing: border-box; }
    button { margin-top: 16px; width: 100%; padding: 10px; border-radius: 8px; border: 0; background: #38bdf8; color: #061320; font-weight: 700; cursor: pointer; }
  </style>
</head>
<body>
  <div class="box">
    <h1>Brygadzista-Setup</h1>
    <p>Wpisz dane sieci Wi-Fi (LAN) oraz opcjonalnie token bota Telegram. Po zapisie ESP32 uruchomi się ponownie.</p>
    <form method="POST" action="/setup">
      <label for="ssid">Nazwa sieci Wi-Fi (SSID)</label>
      <input id="ssid" name="ssid" type="text" required placeholder="np. MojaSiecLAN" />
      <label for="pass">Hasło Wi-Fi</label>
      <input id="pass" name="pass" type="password" placeholder="Hasło sieci" />
      <label for="tg_token">Token Telegram Bot API (opcjonalnie)</label>
      <input id="tg_token" name="tg_token" type="text" placeholder="123456789:AA..." />
      <button type="submit">Zapisz i połącz z Wi-Fi</button>
    </form>
  </div>
</body>
</html>
)rawliteral";

void handleCaptiveRoot() {
  if (g_ap_mode) {
    g_server.send(200, "text/html", CAPTIVE_PORTAL_HTML);
    return;
  }
  if (LittleFS.exists("/index.html")) {
    File f = LittleFS.open("/index.html", "r");
    g_server.streamFile(f, "text/html");
    f.close();
  } else {
    g_server.send(200, "text/html", "<h1>Brygadzista</h1><p>Wgraj data/index.html (pio run -t uploadfs).</p>");
  }
}

void handlePostSetup() {
  String ssid = g_server.arg("ssid");
  String pass = g_server.arg("pass");
  String tgToken = g_server.arg("tg_token");
  ssid.trim();
  tgToken.trim();
  if (ssid.isEmpty()) {
    g_server.send(400, "text/plain; charset=utf-8", "Podaj nazwę sieci Wi-Fi (SSID).");
    return;
  }
  g_cfg.wifi_ssid = ssid;
  g_cfg.wifi_pass = pass;
  if (!tgToken.isEmpty()) g_cfg.tg_token = tgToken;
  saveConfigToLittleFS();
  g_server.send(200, "text/html; charset=utf-8",
    "<h2>Zapisano konfigurację</h2><p>ESP32 łączy się z siecią <b>" + ssid +
    "</b>. Otwórz <b>http://" + g_cfg.mdns_name + ".local</b>.</p>");
  g_pending_restart = true;
  g_restart_at_ms = millis() + 1000;
}

void handleGetState() {
  JsonDocument doc;
  doc["wifi_ssid"] = g_cfg.wifi_ssid;
  doc["mdns_name"] = g_cfg.mdns_name;
  doc["admin_id"] = g_cfg.admin_id;
  doc["tg_token"] = g_cfg.tg_token;   // panel działa tylko w sieci lokalnej; w UI token jest domyślnie zamaskowany
  doc["ftp_last_status"] = g_cfg.ftp.last_status;
  JsonArray grpArr = doc["groups"].to<JsonArray>();
  for (const auto& g : g_groups) {
    JsonObject go = grpArr.add<JsonObject>();
    go["id"] = g.id;
    go["title"] = g.title;
  }

  JsonObject diag = doc["diag"].to<JsonObject>();
  diag["ip"] = g_ap_mode ? WiFi.softAPIP().toString() : WiFi.localIP().toString();
  diag["mode"] = g_ap_mode ? "AP (Brygadzista-Setup)" : "STA (LAN)";
  diag["free_heap"] = (uint32_t)ESP.getFreeHeap();
  diag["ntp_time"] = currentDateTimeStr();
  diag["ftp_last_status"] = g_cfg.ftp.last_status;
  diag["fw"] = FW_VERSION;
  diag["uptime_s"] = (uint32_t)(millis() / 1000);
  diag["rssi"] = WiFi.status() == WL_CONNECTED ? WiFi.RSSI() : 0;
  diag["tg_bot"] = g_bot_username;
  diag["tg_bot_id"] = (long long)g_bot_id;
  diag["tg_ok_ago_s"] = g_tg_last_ok_ms ? (int32_t)((millis() - g_tg_last_ok_ms) / 1000) : -1;
  diag["tg_sees_all"] = g_bot_sees_all;
  if (g_cfg.admin_id == 0) diag["pair_code"] = g_pair_code;   // kod parowania admina (tylko gdy admin nie jest jeszcze ustawiony)

  JsonArray uArr = doc["users"].to<JsonArray>();
  for (size_t i = 0; i < MAX_USERS; ++i) {
    JsonObject uo = uArr.add<JsonObject>();
    uo["slot"] = "user" + String(i + 1);
    uo["user_id"] = g_cfg.users[i].user_id;
    uo["label"] = g_cfg.users[i].label;
    uo["tg_name"] = g_cfg.users[i].tg_name;
  }

  JsonObject ftpObj = doc["ftp"].to<JsonObject>();
  ftpObj["host"] = g_cfg.ftp.host;
  ftpObj["port"] = g_cfg.ftp.port;
  ftpObj["user"] = g_cfg.ftp.user;
  ftpObj["dir"] = g_cfg.ftp.dir;
  ftpObj["on_change"] = g_cfg.ftp.on_change;

  JsonArray iArr = doc["instances"].to<JsonArray>();
  for (size_t i = 0; i < MAX_INSTANCES; ++i) {
    JsonObject io = iArr.add<JsonObject>();
    io["group_id"] = g_inst[i].group_id;
    io["name"] = g_inst[i].name;
    io["u1_id"] = g_inst[i].u1_id;
    io["u2_id"] = g_inst[i].u2_id;
    JsonArray memArr = io["members"].to<JsonArray>();
    for (int64_t m : g_inst[i].members) memArr.add(m);
    io["active_days_mask"] = g_inst[i].active_days_mask;
    io["prompt_time"] = g_inst[i].prompt_time;
    io["balance"] = g_inst[i].balance;
    io["cycle_start_date"] = g_inst[i].cycle_start_date;
    io["initial_balance"] = g_inst[i].initial_balance;
    io["crew_on"] = g_inst[i].crew_on;
    io["crew_def_u1"] = g_inst[i].crew_def_u1;
    io["crew_def_u2"] = g_inst[i].crew_def_u2;
    { JsonArray sa = io["sites"].to<JsonArray>(); writeSitesJson(sa, g_inst[i].sites); }

    JsonArray eArr = io["entries"].to<JsonArray>();
    for (const auto& e : g_inst[i].entries) {
      JsonObject eo = eArr.add<JsonObject>();
      eo["id"] = e.id;
      eo["date"] = e.date;
      eo["time"] = e.time_str;
      eo["type"] = e.type;
      eo["actor_id"] = e.actor_id;
      eo["target_id"] = e.target_id;
      eo["note"] = e.note;
      eo["site_id"] = e.site_id;
      eo["status"] = e.status;
      eo["auto_pending"] = e.auto_pending;
      eo["crew"] = e.crew;
      eo["crew_host"] = e.crew_host;
      eo["delta"] = e.delta;
    }
  }

  String out;
  serializeJson(doc, out);
  g_server.send(200, "application/json", out);
}

void handlePostConfig() {
  if (!g_server.hasArg("plain")) { g_server.send(400, "application/json", "{\"ok\":false}"); return; }
  JsonDocument doc;
  if (deserializeJson(doc, g_server.arg("plain")) != DeserializationError::Ok) { g_server.send(400, "application/json", "{\"ok\":false}"); return; }

  bool netOrMdnsChanged = false;
  if (!doc["wifi_ssid"].isNull()) {
    String s = doc["wifi_ssid"].as<String>(); s.trim();
    if (!s.isEmpty() && s != g_cfg.wifi_ssid) { g_cfg.wifi_ssid = s; netOrMdnsChanged = true; }
  }
  if (!doc["wifi_pass"].isNull() && doc["wifi_pass"].as<String>().length() > 0) {
    g_cfg.wifi_pass = doc["wifi_pass"].as<String>();
    netOrMdnsChanged = true;
  }
  if (!doc["mdns_name"].isNull()) {
    String m = sanitizeMdnsHost(doc["mdns_name"].as<String>());
    if (m != g_cfg.mdns_name) { g_cfg.mdns_name = m; netOrMdnsChanged = true; }
  }
  if (!doc["tg_token"].isNull() && doc["tg_token"].as<String>().length() > 0) {
    String tok = doc["tg_token"].as<String>(); tok.trim();
    if (!tok.isEmpty() && tok != g_cfg.tg_token) {
      g_cfg.tg_token = tok;
      g_commands_registered = false;
      g_bot_info_ok = false;
      g_titles_refreshed = false;
      g_tls.stop();
    }
  }
  if (!doc["admin_id"].isNull()) g_cfg.admin_id = doc["admin_id"].as<int64_t>();

  if (doc["users"].is<JsonArray>()) {
    size_t idx = 0;
    for (JsonObject uo : doc["users"].as<JsonArray>()) {
      if (idx >= MAX_USERS) break;
      if (!uo["user_id"].isNull()) g_cfg.users[idx].user_id = uo["user_id"].as<int64_t>();
      if (!uo["label"].isNull()) { String lbl = uo["label"].as<String>(); lbl.trim(); g_cfg.users[idx].label = lbl; }
      ++idx;
    }
  }

  if (doc["ftp"].is<JsonObject>()) {
    JsonObject ftp = doc["ftp"];
    if (!ftp["host"].isNull()) g_cfg.ftp.host = ftp["host"].as<String>();
    if (!ftp["port"].isNull()) g_cfg.ftp.port = ftp["port"].as<uint16_t>();
    if (!ftp["user"].isNull()) g_cfg.ftp.user = ftp["user"].as<String>();
    if (!ftp["password"].isNull() && ftp["password"].as<String>().length() > 0) g_cfg.ftp.password = ftp["password"].as<String>();
    if (!ftp["dir"].isNull()) g_cfg.ftp.dir = ftp["dir"].as<String>();
    if (!ftp["on_change"].isNull()) g_cfg.ftp.on_change = ftp["on_change"].as<bool>();
  }

  if (doc["instances"].is<JsonArray>()) {
    size_t i = 0;
    for (JsonObject io : doc["instances"].as<JsonArray>()) {
      if (i >= MAX_INSTANCES) break;
      int64_t new_gid = io["group_id"] | g_inst[i].group_id;
      int64_t old_gid = g_inst[i].group_id;
      g_inst[i].group_id = new_gid;
      g_inst[i].u1_id = io["u1_id"] | g_inst[i].u1_id;
      g_inst[i].u2_id = io["u2_id"] | g_inst[i].u2_id;
      if (!io["prompt_time"].isNull()) g_inst[i].prompt_time = io["prompt_time"].as<String>();
      if (io["active_days"].is<JsonArray>()) {
        uint8_t mask = 0;
        for (int d : io["active_days"].as<JsonArray>()) if (d >= 1 && d <= 7) mask |= (1U << d);
        g_inst[i].active_days_mask = mask;
      } else if (!io["active_days_mask"].isNull()) {
        g_inst[i].active_days_mask = io["active_days_mask"].as<uint8_t>();
      }
      if (new_gid != old_gid) {
        // slot dostaje nową grupę: czysty stan (bez wpisów poprzedniej grupy), ale zachowujemy ustawienia z formularza
        int64_t keepU1 = g_inst[i].u1_id, keepU2 = g_inst[i].u2_id;
        String keepTime = g_inst[i].prompt_time;
        uint8_t keepMask = g_inst[i].active_days_mask;
        g_inst[i] = InstanceState();
        g_inst[i].group_id = new_gid;
        g_inst[i].u1_id = keepU1; g_inst[i].u2_id = keepU2;
        g_inst[i].prompt_time = keepTime; g_inst[i].active_days_mask = keepMask;
        if (new_gid != 0) {
          String t = groupTitleFor(new_gid);
          if (t.isEmpty()) t = tgGetChatTitle(new_gid);
          g_inst[i].name = t;
          loadInstanceState((int)i);
        }
      }
      if (g_inst[i].u2_id == g_inst[i].u1_id) g_inst[i].u2_id = 0;
      if (g_inst[i].group_id) {
        if (!io["crew_on"].isNull()) g_inst[i].crew_on = io["crew_on"].as<bool>();
        if (!io["crew_def_u1"].isNull()) g_inst[i].crew_def_u1 = (uint8_t)constrain(io["crew_def_u1"].as<int>(), 0, 9);
        if (!io["crew_def_u2"].isNull()) g_inst[i].crew_def_u2 = (uint8_t)constrain(io["crew_def_u2"].as<int>(), 0, 9);
      }
      int prevInitial = g_inst[i].initial_balance;
      if (g_inst[i].group_id && !io["initial_balance"].isNull()) g_inst[i].initial_balance = constrain(io["initial_balance"].as<int>(), -999, 999);
      if (g_inst[i].group_id) { recalculateInstanceBalance(g_inst[i]); saveInstanceState((int)i); }
      if (g_inst[i].group_id && new_gid == old_gid && g_inst[i].initial_balance != prevInitial)
        tgSend(g_inst[i].group_id, "🖥 Panel WWW — ustawiono bilans początkowy: " + String(g_inst[i].initial_balance) + ".\nBilans: " + balanceText(g_inst[i]));
      ++i;
    }
  }

  if (!saveConfigToLittleFS()) {
    g_server.send(500, "application/json", "{\"ok\":false,\"err\":\"blad zapisu config.json\"}");
    return;
  }
  if (g_cfg.ftp.on_change) ftpBackupZip();

  if (netOrMdnsChanged) {
    g_pending_restart = true;
    g_restart_at_ms = millis() + 800;
    g_server.send(200, "application/json", "{\"ok\":true,\"restarting\":true}");
  } else {
    g_server.send(200, "application/json", "{\"ok\":true,\"restarting\":false}");
  }
}

// Pobranie pełnego backupu jako ZIP z bieżącą datą w nazwie (ten sam format co na FTP).
void handleGetBackupZip() {
  std::vector<ZipEntry> entries;
  uint16_t dosTime, dosDate; String stamp, err;
  if (!zipPrepare(entries, dosTime, dosDate, stamp, err)) {
    g_server.send(500, "application/json", "{\"ok\":false,\"err\":\"" + err + "\"}");
    return;
  }
  g_server.setContentLength(zipTotalSize(entries));
  g_server.sendHeader("Content-Disposition", "attachment; filename=\"brygadzista_backup_" + stamp + ".zip\"");
  g_server.sendHeader("Cache-Control", "no-store");
  g_server.send(200, "application/zip", "");
  WiFiClient cl = g_server.client();
  zipWriteAll(entries, dosTime, dosDate, [&](const uint8_t* p, size_t n) { return wifiWriteAll(cl, p, n); });
}

void handlePostConfigRestore() {
  if (!g_server.hasArg("plain")) { g_server.send(400, "application/json", "{\"ok\":false,\"err\":\"brak body\"}"); return; }
  JsonDocument doc;
  if (deserializeJson(doc, g_server.arg("plain")) != DeserializationError::Ok || !doc.is<JsonObject>()) {
    g_server.send(400, "application/json", "{\"ok\":false,\"err\":\"niepoprawny JSON\"}");
    return;
  }
  String oldSsid = g_cfg.wifi_ssid;
  String oldPass = g_cfg.wifi_pass;
  String oldMdns = g_cfg.mdns_name;

  File f = LittleFS.open(CONFIG_PATH, "w");
  if (!f) { g_server.send(500, "application/json", "{\"ok\":false,\"err\":\"blad zapisu\"}"); return; }
  serializeJson(doc, f);
  f.close();

  loadConfigFromLittleFS();
  g_commands_registered = false;
  if (g_cfg.ftp.on_change) ftpBackupZip();

  bool needRestart = (g_cfg.wifi_ssid != oldSsid) || (g_cfg.wifi_pass != oldPass) || (g_cfg.mdns_name != oldMdns);
  if (needRestart) { g_pending_restart = true; g_restart_at_ms = millis() + 800; }

  g_server.send(200, "application/json", String("{\"ok\":true,\"restarting\":") + (needRestart ? "true" : "false") + "}");
}

void handlePostEntry() {
  if (!g_server.hasArg("plain")) { g_server.send(400, "application/json", "{\"ok\":false}"); return; }
  JsonDocument doc;
  if (deserializeJson(doc, g_server.arg("plain")) != DeserializationError::Ok) { g_server.send(400, "application/json", "{\"ok\":false}"); return; }

  int64_t gid = jI64(doc["group_id"]);
  int idx = findInstanceIndex(gid);
  if (idx < 0) { g_server.send(404, "application/json", "{\"ok\":false,\"err\":\"nieznany group_id\"}"); return; }

  JsonObject eo = doc["entry"].is<JsonObject>() ? doc["entry"].as<JsonObject>() : doc.as<JsonObject>();
  String entryId = eo["id"] | "";
  InstanceState& st = g_inst[idx];
  EntryItem* target = nullptr;
  if (!entryId.isEmpty()) {
    for (auto& e : st.entries) if (e.id == entryId) { target = &e; break; }
  }
  String defDate = currentDateStr();
  String dateStr = eo["date"] | defDate.c_str();
  String typeStr = eo["type"] | "solo";
  String statusStr = eo["status"] | "active";
  int64_t actorId = eo["actor_id"] | st.u1_id;
  int64_t targetId = jI64(eo["target_id"]);
  String noteStr = eo["note"] | ""; noteStr.trim();
  if (statusStr == "active" && typeStr != "settlement") {
    String conflict = entryConflict(st, dateStr, typeStr, actorId, entryId);
    if (conflict.length()) {
      JsonDocument er; er["ok"] = false; er["err"] = conflict;
      String eb; serializeJson(er, eb);
      g_server.send(409, "application/json", eb);
      return;
    }
  }
  uint8_t crewN = (uint8_t)constrain((int)(eo["crew"] | 0), 0, 9);
  uint8_t crewHostN = (uint8_t)constrain((int)(eo["crew_host"] | 0), 0, 9);
  if (typeStr == "settlement") { crewN = 0; crewHostN = 0; }
  if (typeStr != "together") crewHostN = 0;
  uint16_t siteId = eo["site_id"] | 0;
  String newSite = eo["new_site"] | ""; newSite.trim();
  Site* site = nullptr;
  if (typeStr != "settlement") {
    int64_t owner = siteOwnerForEntry(typeStr, actorId, targetId);
    if (newSite.length()) site = getOrCreateSite(st, owner, newSite);
    else if (siteId) site = findSiteById(st, siteId);
    else if (noteStr.length()) site = getOrCreateSite(st, owner, noteStr);
    if (site) { noteStr = site->name; site->last_seq = ++st.seq_counter; }
  }
  uint16_t entrySite = site ? site->id : 0;

  bool wasSettlement = target && target->type == "settlement" && target->status != "cancelled";
  String beforeDesc = target ? entryDesc(*target, st) : String("");
  String beforeStatus = target ? target->status : String("");
  if (target) {
    target->date = dateStr; target->type = typeStr; target->status = statusStr;
    target->actor_id = actorId; target->target_id = targetId; target->note = noteStr; target->site_id = entrySite;
    target->crew = crewN; target->crew_host = crewHostN;
    if (statusStr != "auto") target->auto_pending = false;
  } else {
    EntryItem fresh;
    fresh.id = entryId.isEmpty() ? makeGeneratedEntryId("e_", actorId) : entryId;
    fresh.date = dateStr; fresh.time_str = currentTimeStr(); fresh.type = typeStr;
    fresh.status = statusStr; fresh.actor_id = actorId; fresh.target_id = targetId; fresh.note = noteStr; fresh.site_id = entrySite;
    fresh.crew = crewN; fresh.crew_host = crewHostN;
    fresh.auto_pending = (statusStr == "auto");
    st.entries.push_back(fresh);
  }
  recalculateInstanceBalance(st);
  if (typeStr == "settlement" && statusStr != "cancelled" && !wasSettlement) {
    tgSend(st.group_id, "⚖️ W panelu WWW zapisano rozliczenie bilansu (" + dateStr + ").\nBilans: " + balanceText(st) + "\nNowy cykl liczymy od " + st.cycle_start_date + ".");
  } else {
    const EntryItem& cur = target ? *target : st.entries.back();
    String msg;
    if (!target) msg = "🖥 Panel WWW — dodano wpis (" + dateStr + "): " + entryDesc(cur, st);
    else if (statusStr == "cancelled" && beforeStatus != "cancelled") msg = "🖥 Panel WWW — cofnięto wpis (" + dateStr + "): " + beforeDesc;
    else msg = "🖥 Panel WWW — zmieniono wpis (" + dateStr + "): " + entryDesc(cur, st) + "\nByło: " + beforeDesc;
    tgSend(st.group_id, msg + "\nBilans: " + balanceText(st));
  }
  runBackupIfEnabled(idx);
  g_server.send(200, "application/json", "{\"ok\":true,\"balance\":" + String(st.balance) + "}");
}

// Budowy: dodawanie / zmiana nazwy (POST /api/site) i usuwanie (POST /api/site/delete).
void handlePostSite() {
  JsonDocument doc;
  if (!g_server.hasArg("plain") || deserializeJson(doc, g_server.arg("plain")) != DeserializationError::Ok) { g_server.send(400, "application/json", "{\"ok\":false}"); return; }
  int idx = findInstanceIndex(jI64(doc["group_id"]));
  if (idx < 0) { g_server.send(404, "application/json", "{\"ok\":false,\"err\":\"nieznana instancja\"}"); return; }
  InstanceState& st = g_inst[idx];
  String name = doc["name"] | ""; name.trim(); name = truncateUtf8(name, 60);
  int64_t owner = jI64(doc["owner_id"]);
  uint16_t id = doc["id"] | 0;
  if (name.isEmpty()) { g_server.send(400, "application/json", "{\"ok\":false,\"err\":\"pusta nazwa\"}"); return; }
  if (id) {
    Site* s = findSiteById(st, id);
    if (!s) { g_server.send(404, "application/json", "{\"ok\":false,\"err\":\"nie ma takiej budowy\"}"); return; }
    s->name = name; s->norm = normalizeComment(name);
    for (auto& e : st.entries) if (e.site_id == id) e.note = name;
  } else {
    if (owner != st.u1_id && owner != st.u2_id) { g_server.send(400, "application/json", "{\"ok\":false,\"err\":\"wskaż właściciela\"}"); return; }
    if (!getOrCreateSite(st, owner, name)) { g_server.send(400, "application/json", "{\"ok\":false,\"err\":\"limit budów albo pusta nazwa\"}"); return; }
  }
  saveInstanceState(idx);
  runBackupIfEnabled(idx);
  g_server.send(200, "application/json", "{\"ok\":true}");
}

void handlePostSiteDelete() {
  JsonDocument doc;
  if (!g_server.hasArg("plain") || deserializeJson(doc, g_server.arg("plain")) != DeserializationError::Ok) { g_server.send(400, "application/json", "{\"ok\":false}"); return; }
  int idx = findInstanceIndex(jI64(doc["group_id"]));
  if (idx < 0) { g_server.send(404, "application/json", "{\"ok\":false,\"err\":\"nieznana instancja\"}"); return; }
  InstanceState& st = g_inst[idx];
  uint16_t id = doc["id"] | 0;
  for (const auto& e : st.entries) {
    if (e.site_id == id && e.status != "cancelled") { g_server.send(409, "application/json", "{\"ok\":false,\"err\":\"budowa ma wpisy\"}"); return; }
  }
  st.sites.erase(std::remove_if(st.sites.begin(), st.sites.end(), [id](const Site& s) { return s.id == id; }), st.sites.end());
  saveInstanceState(idx);
  runBackupIfEnabled(idx);
  g_server.send(200, "application/json", "{\"ok\":true}");
}

void handlePostEntryDelete() {
  if (!g_server.hasArg("plain")) { g_server.send(400, "application/json", "{\"ok\":false,\"err\":\"brak body\"}"); return; }
  JsonDocument doc;
  if (deserializeJson(doc, g_server.arg("plain")) != DeserializationError::Ok) {
    g_server.send(400, "application/json", "{\"ok\":false,\"err\":\"niepoprawny JSON\"}");
    return;
  }

  int64_t gid = jI64(doc["group_id"]);
  if (gid == 0 && g_server.hasArg("group_id")) gid = strtoll(g_server.arg("group_id").c_str(), nullptr, 10);

  String entryId = doc["id"] | "";
  if (entryId.isEmpty() && doc["entry"].is<JsonObject>()) entryId = doc["entry"]["id"] | "";
  if (entryId.isEmpty() && g_server.hasArg("id")) entryId = g_server.arg("id");

  int idx = findInstanceIndex(gid);
  if (idx < 0) { g_server.send(404, "application/json", "{\"ok\":false,\"err\":\"nieznana instancja\"}"); return; }
  if (entryId.isEmpty()) { g_server.send(400, "application/json", "{\"ok\":false,\"err\":\"brak id wpisu\"}"); return; }

  InstanceState& st = g_inst[idx];
  auto it = std::find_if(st.entries.begin(), st.entries.end(), [&entryId](const EntryItem& e) {
    return e.id == entryId;
  });
  if (it == st.entries.end()) {
    g_server.send(404, "application/json", "{\"ok\":false,\"err\":\"nie znaleziono wpisu\"}");
    return;
  }

  String delDesc = entryDesc(*it, st);
  String delDate = it->date;
  bool wasCancelled = it->status == "cancelled";
  st.entries.erase(it);
  recalculateInstanceBalance(st);
  if (!wasCancelled) tgSend(st.group_id, "🖥 Panel WWW — usunięto wpis (" + delDate + "): " + delDesc + "\nBilans: " + balanceText(st));
  runBackupIfEnabled(idx);

  JsonDocument resp;
  resp["ok"] = true;
  resp["balance"] = st.balance;
  resp["cycle_start_date"] = st.cycle_start_date;
  String out;
  serializeJson(resp, out);
  g_server.send(200, "application/json", out);
}

void handleGetExportCsv() {
  if (!g_server.hasArg("group_id")) {
    g_server.send(400, "text/plain; charset=utf-8", "Brak parametru group_id");
    return;
  }
  int64_t gid = strtoll(g_server.arg("group_id").c_str(), nullptr, 10);
  int idx = findInstanceIndex(gid);
  if (idx < 0) {
    g_server.send(404, "text/plain; charset=utf-8", "Nie znaleziono instancji");
    return;
  }
  int days = g_server.hasArg("days") ? g_server.arg("days").toInt() : 0;
  if (days < 0) days = 0;
  if (days > 3650) days = 3650;

  String csv = buildCsvReportForDays(g_inst[idx], days);
  String fname = "brygadzista_" + String((long long)gid) + (days > 0 ? ("_" + String(days) + "d") : "_pelny") + ".csv";
  g_server.sendHeader("Content-Disposition", "attachment; filename=\"" + fname + "\"");
  g_server.sendHeader("Cache-Control", "no-store");
  g_server.send(200, "text/csv; charset=utf-8", csv);
}

void handlePostRestore() {
  if (!g_server.hasArg("plain")) { g_server.send(400, "application/json", "{\"ok\":false,\"err\":\"brak body\"}"); return; }
  JsonDocument doc;
  if (deserializeJson(doc, g_server.arg("plain")) != DeserializationError::Ok) {
    g_server.send(400, "application/json", "{\"ok\":false,\"err\":\"niepoprawny JSON\"}");
    return;
  }
  int64_t gid = 0;
  if (g_server.hasArg("group_id")) gid = strtoll(g_server.arg("group_id").c_str(), nullptr, 10);
  if (gid == 0 && !doc["group_id"].isNull()) gid = doc["group_id"].as<int64_t>();

  int idx = findInstanceIndex(gid);
  if (idx < 0) { g_server.send(404, "application/json", "{\"ok\":false,\"err\":\"nieznana instancja\"}"); return; }

  InstanceState& st = g_inst[idx];
  st.entries.clear();
  String defDate = currentDateStr();
  String defTime = currentTimeStr();

  for (JsonObject eo : doc["entries"].as<JsonArray>()) {
    EntryItem e;
    e.id = eo["id"] | makeGeneratedEntryId("e_", gid).c_str();
    e.date = eo["date"] | defDate.c_str();
    e.time_str = eo["time"] | defTime.c_str();
    e.type = eo["type"] | "solo";
    e.actor_id = jI64(eo["actor_id"]);
    e.target_id = jI64(eo["target_id"]);
    e.note = eo["note"] | "";
    e.site_id = eo["site_id"] | 0;
    e.status = eo["status"] | "active";
    e.auto_pending = eo["auto_pending"] | false;
    e.crew = (uint8_t)constrain((int)(eo["crew"] | 0), 0, 9);
    e.crew_host = (uint8_t)constrain((int)(eo["crew_host"] | 0), 0, 9);
    e.delta = eo["delta"] | 0;
    st.entries.push_back(e);
  }
  readSitesJson(doc["sites"].as<JsonArray>(), st.sites, st.next_site_id);
  st.seq_counter = doc["seq_counter"] | st.seq_counter;
  if (!doc["initial_balance"].isNull()) st.initial_balance = doc["initial_balance"].as<int>();
  st.crew_on = doc["crew_on"] | st.crew_on;
  st.crew_def_u1 = (uint8_t)constrain((int)(doc["crew_def_u1"] | (int)st.crew_def_u1), 0, 9);
  st.crew_def_u2 = (uint8_t)constrain((int)(doc["crew_def_u2"] | (int)st.crew_def_u2), 0, 9);

  recalculateInstanceBalance(st);
  if (!doc["cycle_start_date"].isNull() && String(doc["cycle_start_date"].as<const char*>()).length() >= 10) {
    st.cycle_start_date = doc["cycle_start_date"].as<String>();
  }
  if (!doc["balance"].isNull() && st.entries.empty()) {
    st.balance = doc["balance"].as<int>();
  }

  if (!saveInstanceState(idx)) {
    g_server.send(500, "application/json", "{\"ok\":false,\"err\":\"blad zapisu do LittleFS\"}");
    return;
  }
  if (g_cfg.ftp.on_change) ftpBackupZip();
  g_server.send(200, "application/json", "{\"ok\":true,\"entries_count\":" + String(st.entries.size()) + "}");
}

void handlePostFtpTest() {
  FtpConfig backupCfg = g_cfg.ftp;
  if (g_server.hasArg("plain") && g_server.arg("plain").length() > 0) {
    JsonDocument doc;
    if (deserializeJson(doc, g_server.arg("plain")) == DeserializationError::Ok) {
      if (!doc["host"].isNull()) g_cfg.ftp.host = doc["host"].as<String>();
      if (!doc["port"].isNull() && doc["port"].as<uint16_t>() > 0) g_cfg.ftp.port = doc["port"].as<uint16_t>();
      if (!doc["user"].isNull()) g_cfg.ftp.user = doc["user"].as<String>();
      if (!doc["password"].isNull() && doc["password"].as<String>().length() > 0) g_cfg.ftp.password = doc["password"].as<String>();
      if (!doc["dir"].isNull()) g_cfg.ftp.dir = doc["dir"].as<String>();
    }
  }
  bool ok = ftpTestConnection();
  String statusMsg = g_cfg.ftp.last_status;
  g_cfg.ftp = backupCfg;
  g_cfg.ftp.last_status = statusMsg;

  JsonDocument resp;
  resp["ok"] = ok;
  resp["status"] = statusMsg;
  String out;
  serializeJson(resp, out);
  g_server.send(ok ? 200 : 500, "application/json", out);
}

void handlePostFtpBackup() {
  bool ok = ftpBackupZip();
  g_server.send(ok ? 200 : 500, "application/json", "{\"ok\":" + String(ok ? "true" : "false") + "}");
}

// Reset fabryczny: kasuje konfigurację, stany grup i znane osoby (poza plikami WebUI). Opcjonalnie zachowuje Wi-Fi.
void handlePostFactoryReset() {
  JsonDocument doc;
  if (!g_server.hasArg("plain") || deserializeJson(doc, g_server.arg("plain")) != DeserializationError::Ok ||
      String(doc["confirm"] | "") != "RESET") {
    g_server.send(400, "application/json", "{\"ok\":false,\"err\":\"wymagane potwierdzenie: confirm=RESET\"}");
    return;
  }
  bool keepWifi = doc["keep_wifi"] | false;
  String ssid = g_cfg.wifi_ssid, pass = g_cfg.wifi_pass, mdns = g_cfg.mdns_name;

  std::vector<String> toRemove;
  File root = LittleFS.open("/");
  for (File f = root.openNextFile(); f; f = root.openNextFile()) {
    String n = String(f.name());
    if (!n.startsWith("/")) n = "/" + n;
    if (n != "/index.html") toRemove.push_back(n);
  }
  root.close();
  for (const auto& n : toRemove) LittleFS.remove(n);

  g_cfg = GlobalConfig();
  g_groups.clear();
  for (size_t i = 0; i < MAX_INSTANCES; ++i) g_inst[i] = InstanceState();
  g_tg_update_offset = 0;
  g_offset_known = false;
  if (keepWifi) { g_cfg.wifi_ssid = ssid; g_cfg.wifi_pass = pass; g_cfg.mdns_name = mdns; }
  saveConfigToLittleFS();
  Serial.printf("[RESET] reset fabryczny (usunieto %u plikow, wifi %s)\n", (unsigned)toRemove.size(), keepWifi ? "zachowane" : "skasowane");

  g_server.send(200, "application/json", String("{\"ok\":true,\"removed\":") + toRemove.size() + ",\"keep_wifi\":" + (keepWifi ? "true" : "false") + "}");
  g_pending_restart = true;
  g_restart_at_ms = millis() + 1200;
}

void setupWebServer() {
  g_server.on("/", HTTP_GET, handleCaptiveRoot);
  g_server.on("/setup", HTTP_POST, handlePostSetup);
  g_server.on("/generate_204", HTTP_GET, handleCaptiveRoot);
  g_server.on("/hotspot-detect.html", HTTP_GET, handleCaptiveRoot);
  g_server.on("/ncsi.txt", HTTP_GET, handleCaptiveRoot);
  g_server.on("/connecttest.txt", HTTP_GET, handleCaptiveRoot);

  g_server.on("/api/state", HTTP_GET, handleGetState);
  g_server.on("/api/avatar", HTTP_GET, handleAvatar);
  g_server.on("/api/refresh", HTTP_POST, []() { g_refresh_request = true; g_server.send(200, "application/json", "{\"ok\":true}"); });
  g_server.on("/api/config", HTTP_POST, handlePostConfig);
  g_server.on("/api/backup.zip", HTTP_GET, handleGetBackupZip);
  g_server.on("/api/config/restore", HTTP_POST, handlePostConfigRestore);
  g_server.on("/api/entry", HTTP_POST, handlePostEntry);
  g_server.on("/api/entry/delete", HTTP_POST, handlePostEntryDelete);
  g_server.on("/api/site", HTTP_POST, handlePostSite);
  g_server.on("/api/site/delete", HTTP_POST, handlePostSiteDelete);
  g_server.on("/api/export.csv", HTTP_GET, handleGetExportCsv);
  g_server.on("/api/restore", HTTP_POST, handlePostRestore);
  g_server.on("/api/factory_reset", HTTP_POST, handlePostFactoryReset);
  g_server.on("/api/ftp/test", HTTP_POST, handlePostFtpTest);
  g_server.on("/api/ftp/backup", HTTP_POST, handlePostFtpBackup);

#ifdef ENABLE_SIM
  // --- Symulator (tylko build testowy): wstrzykiwanie aktualizacji Telegrama bez wysyłania czegokolwiek do sieci ---
  g_server.on("/api/sim/update", HTTP_POST, []() {
    g_dry_run = true; g_sim_mode = true;
    JsonDocument doc;
    if (deserializeJson(doc, g_server.arg("plain")) != DeserializationError::Ok) { g_server.send(400, "text/plain", "bad json"); return; }
    processUpdate(doc.as<JsonObject>());
    g_server.send(200, "application/json", "{\"ok\":true,\"heap\":" + String((uint32_t)ESP.getFreeHeap()) + "}");
  });
  g_server.on("/api/sim/time", HTTP_POST, []() {
    struct timeval tv; tv.tv_sec = (time_t)strtoll(g_server.arg("epoch").c_str(), nullptr, 10); tv.tv_usec = 0;
    settimeofday(&tv, nullptr);
    g_server.send(200, "text/plain", currentDateTimeStr());
  });
  g_server.on("/api/sim/putfile", HTTP_POST, []() {   // podmiana pojedynczego pliku (np. /index.html) bez kasowania reszty LittleFS
    String path = g_server.arg("path");
    if (path != "/index.html") { g_server.send(400, "text/plain", "tylko /index.html"); return; }
    File f = LittleFS.open(path, g_server.arg("append") == "1" ? "a" : "w");
    if (!f) { g_server.send(500, "text/plain", "open"); return; }
    String body = g_server.arg("plain");
    f.print(body);
    f.close();
    g_server.send(200, "text/plain", "zapisano " + String((unsigned)body.length()) + " B");
  });
  g_server.on("/api/sim/tick", HTTP_POST, []() {
    g_dry_run = true; g_sim_mode = true;
    checkSchedule();
    g_server.send(200, "text/plain", "ok");
  });
  g_server.on("/api/sim/reset", HTTP_POST, []() {
    for (size_t i = 0; i < MAX_INSTANCES; ++i) {
      if (g_inst[i].group_id != 0 && g_inst[i].group_id < SIM_GROUP_MAX) {
        LittleFS.remove(instanceFilePath(g_inst[i].group_id));
        g_inst[i] = InstanceState();
      }
    }
    for (size_t i = 0; i < MAX_USERS; ++i) {
      if (g_cfg.users[i].user_id >= 9000000000LL) { g_cfg.users[i].user_id = 0; g_cfg.users[i].label = ""; g_cfg.users[i].tg_name = ""; }
    }
    for (size_t i = 0; i < MAX_INSTANCES; ++i) {
      auto& m = g_inst[i].members;
      size_t before = m.size();
      m.erase(std::remove_if(m.begin(), m.end(), [](int64_t v) { return v >= 9000000000LL; }), m.end());
      if (g_inst[i].u1_id >= 9000000000LL) g_inst[i].u1_id = 0;
      if (g_inst[i].u2_id >= 9000000000LL) g_inst[i].u2_id = 0;
      if (m.size() != before && g_inst[i].group_id != 0) saveInstanceState(i);
    }
    for (int k = (int)g_groups.size() - 1; k >= 0; --k) if (g_groups[k].id < SIM_GROUP_MAX) g_groups.erase(g_groups.begin() + k);
    saveConfigToLittleFS();
    g_server.send(200, "text/plain", "reset");
  });
#endif

  g_server.onNotFound([]() {
    if (g_ap_mode) g_server.send(200, "text/html", CAPTIVE_PORTAL_HTML);
    else g_server.send(404, "text/plain", "Nie znaleziono");
  });

  g_server.begin();
}

// ============================================================================
// 8. SETUP I LOOP
// ============================================================================
void setup() {
  Serial.begin(115200);
  LittleFS.begin(true);
  loadConfigFromLittleFS();
  loadTgOffset();
  if (g_cfg.admin_id == 0) {
    g_pair_code = String(100000 + (esp_random() % 900000));
    Serial.printf("[PAROWANIE] administrator nie jest ustawiony. Napisz do bota prywatnie: /start %s\n", g_pair_code.c_str());
  }
  Serial.printf("[START] admin=%lld, grupy:", (long long)g_cfg.admin_id);
  for (size_t i = 0; i < MAX_INSTANCES; ++i)
    if (g_inst[i].group_id) Serial.printf(" [%lld u1=%lld u2=%lld]", (long long)g_inst[i].group_id, (long long)g_inst[i].u1_id, (long long)g_inst[i].u2_id);
  Serial.println();

  if (!g_cfg.wifi_ssid.isEmpty()) {
    WiFi.mode(WIFI_STA);
    WiFi.begin(g_cfg.wifi_ssid.c_str(), g_cfg.wifi_pass.c_str());
    unsigned long t0 = millis();
    while (WiFi.status() != WL_CONNECTED && millis() - t0 < 15000) delay(250);
  }

  if (WiFi.status() != WL_CONNECTED) {
    g_ap_mode = true;
    WiFi.mode(WIFI_AP);
    WiFi.softAP(AP_SSID, AP_PASS);
    delay(200);
    g_dnsServer.start(DNS_PORT, "*", WiFi.softAPIP());
  } else {
    g_ap_mode = false;
    configTzTime("CET-1CEST,M3.5.0,M10.5.0/3", "pool.ntp.org", "time.nist.gov");
    if (MDNS.begin(g_cfg.mdns_name.c_str())) {
      MDNS.addService("http", "tcp", 80);
    }
  }

  setupWebServer();
}

void loop() {
  if (g_ap_mode) g_dnsServer.processNextRequest();
  g_server.handleClient();

  if (WiFi.status() == WL_CONNECTED && !g_ap_mode) {
    static unsigned long lastSetupTry = 0;
    if (!g_dry_run && !g_cfg.tg_token.isEmpty() && (!g_bot_info_ok || !g_commands_registered || !g_titles_refreshed) && millis() - lastSetupTry >= 15000) {
      lastSetupTry = millis();
      if (!g_bot_info_ok && tgGetMe()) sendPrivacyWarningIfNeeded();
      if (g_bot_info_ok && !g_titles_refreshed) tgRefreshGroupTitles();
      if (!g_commands_registered) g_commands_registered = tgRegisterCommands();
    }
    if (millis() - g_last_poll_ms >= 1000) { g_last_poll_ms = millis(); pollTelegram(); }
    if (millis() - g_last_sched_ms >= 15000) { g_last_sched_ms = millis(); checkSchedule(); }
    if (!g_dry_run && g_bot_info_ok && (g_refresh_request || millis() - g_last_refresh_ms >= 6UL * 3600UL * 1000UL) && millis() > 60000) { g_refresh_request = false; tgRefreshAll(); }
    avatarTick();
  }

  if (g_pending_restart && millis() >= g_restart_at_ms) ESP.restart();
}