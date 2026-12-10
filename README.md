# Brygadzista — rachmistrz dniówek na ESP32

Bot Telegrama działający na mikrokontrolerze **ESP32 DevKit V1**. Zapisuje w dzienniku, kto i gdzie pracował, rozlicza *dniówki* (dni pracy) między **dwiema osobami** w każdej grupie Telegrama, pilnuje codziennego wpisu, liczy statystyki roboczodni na budowach i ma lokalny panel WWW (WebUI) z kalendarzem. Kopie zapasowe może wysyłać na dowolny serwer FTP.

Ten dokument jest pełną specyfikacją projektu: model danych, zachowanie bota, WebUI, API, budowanie, wgrywanie, testy i pułapki. Specyfikacja pierwotna (pomysł) jest w `BrygadzistaBot ESP32.pdf`; **w razie rozbieżności obowiązuje ten README i kod**.

**Wersja firmware: 1.1.0** (stała `FW_VERSION` na początku `src/main.cpp`; widoczna w WebUI: System → diagnostyka, oraz w `backup_info.json`). Historia zmian: [rozdz. 22](#22-historia-wersji).

> Status: od wersji 1.0.0 projekt jest w **fazie produkcyjnej** — urządzenie przechowuje rzeczywiste dane. **Każda zmiana formatu danych (`/config.json`, `/inst_<id>.json`, ZIP backupu) musi zachować zgodność wstecz lub zawierać migrację** (patrz rozdz. 14). Wyświetlacze (ePaper/OLED) zostały **świadomie wykluczone** z projektu.

---

## 1. Spis treści

1. [Spis treści](#1-spis-treści)
2. [Idea i pojęcia](#2-idea-i-pojęcia)
3. [Sprzęt i środowisko](#3-sprzęt-i-środowisko)
4. [Struktura repozytorium](#4-struktura-repozytorium)
5. [Budowanie, wgrywanie, pułapki](#5-budowanie-wgrywanie-pułapki)
6. [Pierwsze uruchomienie krok po kroku](#6-pierwsze-uruchomienie-krok-po-kroku)
7. [Model danych](#7-model-danych)
8. [Zasady rozliczania (bilans)](#8-zasady-rozliczania-bilans)
9. [Bot Telegrama](#9-bot-telegrama)
10. [Harmonogram, upomnienia, wpis automatyczny](#10-harmonogram-upomnienia-wpis-automatyczny)
11. [Budowy i statystyki](#11-budowy-i-statystyki)
12. [Panel WWW (WebUI)](#12-panel-www-webui)
13. [API HTTP](#13-api-http)
14. [Pliki w LittleFS i formaty JSON](#14-pliki-w-littlefs-i-formaty-json)
15. [Backup FTP](#15-backup-ftp)
16. [Autonomia: skąd bot zna grupy i osoby](#16-autonomia-skąd-bot-zna-grupy-i-osoby)
17. [Bezpieczeństwo i uprawnienia](#17-bezpieczeństwo-i-uprawnienia)
18. [Symulator i testy](#18-symulator-i-testy)
19. [Stałe, limity, parametry](#19-stałe-limity-parametry)
20. [Znane ograniczenia i pomysły](#20-znane-ograniczenia-i-pomysły)
21. [Decyzje projektowe (dlaczego tak)](#21-decyzje-projektowe-dlaczego-tak)
22. [Historia wersji](#22-historia-wersji)

---

## 2. Idea i pojęcia

- **Instancja** — jedna grupa Telegrama z jedną parą rozliczanych osób. Maksymalnie **3 instancje** (`MAX_INSTANCES`). Nazwa instancji = nazwa grupy z Telegrama.
- **Osoby rozliczane** — dokładnie dwie osoby w instancji (`u1_id`, `u2_id`). To one dodają wpisy i są pytane o dzień. W grupie mogą być też inne osoby (bot je „zna”, ale ich nie rozlicza).
- **Administrator** — jedna osoba (`admin_id`) na całe urządzenie. Dodaje bota do grup, wybiera osoby rozliczane, ustawia bilans początkowy, może wszystko cofać. Nie musi być osobą rozliczaną. Paruje się kodem 6-cyfrowym (rozdz. 6).
- **Dniówka / roboczodzień** — jeden dzień pracy jednej osoby.
- **Bilans** — liczba dni, które jedna osoba ma jeszcze do odpracowania na rzecz drugiej. Konwencja: **bilans > 0 ⇒ osoba 1 (u1) ma do odpracowania dni na rzecz osoby 2 (u2); bilans < 0 ⇒ odwrotnie**. Pokazywany jako „N dni do odpracowania — A na rzecz: B”.
- **Budowa** — nazwa miejsca pracy (np. adres). Należy do konkretnej osoby, wybiera się ją przy wpisie, służy do statystyk.
- **Cykl** — okres od ostatniego zera bilansu (rozliczenia). `cycle_start_date` to data tego zera.

---

## 3. Sprzęt i środowisko

| Element | Wartość |
|---|---|
| MCU | ESP32 DevKit V1 (płytka PlatformIO `esp32doit-devkit-v1`), 4 MB flash |
| Framework | Arduino, platforma **pioarduino** (`platform-espressif32` stable, link w `platformio.ini`) |
| System plików | LittleFS (partycja o etykiecie `spiffs`, 0x60000 = 384 KB) |
| Biblioteki | ArduinoJson (7.x, `bblanchon/ArduinoJson`) + standardowe: WiFi, WiFiClientSecure, HTTPClient, WebServer, DNSServer, ESPmDNS, LittleFS |
| Sieć | Wi-Fi STA (LAN), mDNS `http://brygadzista.local` (nazwa zmienialna), tryb AP do konfiguracji |
| Czas | NTP (`pool.ntp.org`, `time.nist.gov`), strefa `CET-1CEST,M3.5.0,M10.5.0/3`; bez zsynchronizowanego zegara bot nie zapisuje wpisów ani nie uruchamia harmonogramu |
| Telegram | Bot API przez HTTPS (jedno trwałe połączenie TLS, `setInsecure()`), long-polling z `timeout=0` co 1 s |
| Wyświetlacz | **brak** (zrezygnowano) |

Partycje (`partitions_custom.csv`): `nvs`, `otadata`, `app0`/`app1` po 0x1C0000, `spiffs` (LittleFS) 0x60000, `coredump`.

---

## 4. Struktura repozytorium

```
platformio.ini            # środowiska: esp32doit-devkit-v1 (produkcja) i sim (testy)
partitions_custom.csv     # tablica partycji
src/main.cpp              # CAŁY firmware (ok. 3000 linii, sekcje 1–8 poniżej)
data/index.html           # WebUI (jeden plik HTML+CSS+JS, ok. 70 KB), trafia do LittleFS jako /index.html
BrygadzistaBot ESP32.pdf  # pierwotna specyfikacja/pomysł
README.md                 # ten dokument
```

Układ `src/main.cpp` (sekcje oznaczone komentarzami `// N. ...`):

1. Struktury i stałe (`EntryItem`, `Site`, `InstanceState`, `GlobalConfig`, `AwaitingNoteState`, limity)
2. Czas, identyfikatory, pomocnicze (`jI64`, `timeValid`, `shortName`, `upsertUser`, `tgFullName`, grupy znane, członkowie)
3. Bilans i budowy (`calcDeltaForEntry`, `recalculateInstanceBalance`, `getOrCreateSite`)
4. LittleFS i FTP (zapis/odczyt config i instancji, backup)
5. Warstwa Telegrama (`tgApi`, `tgSend`, `tgEdit`, avatary, odświeżanie, klawiatury, przepływ wpisu, komendy, callbacki, polling)
6. Harmonogram (`checkSchedule`)
7. Captive portal i endpointy WebUI
8. `setup()` / `loop()`

---

## 5. Budowanie, wgrywanie, pułapki

Narzędzia: PlatformIO (`C:\Users\<user>\.platformio\penv\Scripts\pio.exe` w Windows).

```
pio run -e esp32doit-devkit-v1 -t upload        # firmware produkcyjny
pio run -e sim -t upload                        # firmware testowy z symulatorem (NIE zostawiać na urządzeniu!)
```

**Windows — ważne:** ustaw `PYTHONUTF8=1` i `PYTHONIOENCODING=utf-8` przed `upload`, inaczej esptool kończy się `UnicodeEncodeError` (wygląda jak zawieszenie). Port COM musi być wolny (zamknij monitor portu szeregowego / procesy czytające COM).

### Pułapki (przeczytaj zanim cokolwiek wgrasz)

- **NIE używaj `pio run -t uploadfs`** — nadpisuje całą partycję LittleFS i **kasuje konfigurację, token, wpisy** urządzenia. Plik `data/index.html` aktualizuj inaczej (poniżej).
- Wgranie samego firmware (`upload`) **nie rusza** LittleFS — config i dane przeżywają.
- **Aktualizacja `index.html` bez kasowania danych:** wgraj firmware `sim`, wyślij plik endpointem `POST /api/sim/putfile?path=/index.html` (kawałki po ≤15000 B, kolejne z `&append=1`, serwer WWW ma limit ciała ~20–32 KB), potem wgraj z powrotem firmware produkcyjny. (W produkcji endpointu `putfile` nie ma celowo.)
- Plik `index.html` musi zaczynać się od `<!DOCTYPE html>` — przy edycji skryptami łatwo go uszkodzić; po zmianie sprawdź składnię JS (np. wyciągnij `<script>` do pliku i `node --check`).
- `.gitignore` pomija `.pio` i część `.vscode`. Token bota i hasła są tylko w `/config.json` na urządzeniu — **nie ma ich w repozytorium**.

---

## 6. Pierwsze uruchomienie krok po kroku

1. Wgraj firmware produkcyjny. Przy braku konfiguracji urządzenie startuje jako **punkt dostępu** `Brygadzista-Setup` (hasło `brygadzista123`) z captive portalem (adres `192.168.4.1`).
2. W portalu wpisz SSID i hasło Wi-Fi oraz (opcjonalnie) token bota od **@BotFather**. Zapis → restart → urządzenie łączy się z LAN, startuje mDNS (`http://brygadzista.local`).
3. W WebUI (zakładka **Konfiguracja**) wpisz token bota, jeśli go jeszcze nie ma. Bot od razu się łączy (`getMe`), rejestruje komendy i opis.
4. **Parowanie administratora (`/start KOD`):**
   - Dopóki `admin_id` = 0, urządzenie generuje **6-cyfrowy kod parowania** przy starcie.
   - Gdzie go znaleźć: zakładka **Konfiguracja → Administrator** (pokazany wprost z instrukcją), zakładka **System → Stan urządzenia**, oraz w logu portu szeregowego (`[START]`/kod).
   - Otwórz na Telegramie **prywatny czat z botem** (`@NazwaBota`) i wyślij: `/start 123456` (swój kod). Bot odpowiada, że jesteś administratorem. Po 5 nieudanych próbach parowanie jest blokowane do restartu.
5. **Dodaj bota do grupy** Telegrama (z osobami, które się rozliczają) i napisz w grupie `/start` (albo samo dodanie bota przez admina uruchamia adopcję). Grupa pojawia się w WebUI.
6. Niech każda z dwóch osób napisze w grupie cokolwiek (np. `/id`) — bot „pozna” je i ich imiona/nazwiska.
7. Admin wybiera dwie osoby: komendą `/uczestnicy` w grupie (przyciski) **albo** w WebUI (Konfiguracja → Grupy i rozliczenia).
8. Gotowe: od teraz bot pyta o dzień o ustawionej godzinie.

> **Tryb prywatności bota** (domyślnie włączony w BotFather): w grupie bot widzi tylko komendy, odpowiedzi na swoje wiadomości i naciśnięcia przycisków. Wystarcza to do pracy, ale wolny tekst (np. nazwa nowej budowy) musi być **odpowiedzią** na wiadomość bota. Jeśli chcesz pisać zwykłym tekstem: @BotFather → `/setprivacy` → bot → *Disable*, potem usuń bota z grupy i dodaj ponownie. Bot ostrzega o tym admina raz (`privacy_warned`).

---

## 7. Model danych

### 7.1 Konfiguracja globalna (`GlobalConfig`)

`wifi_ssid`, `wifi_pass`, `mdns_name`, `tg_token`, `admin_id`, `privacy_warned`, pula **12 użytkowników** (`UserSlot`: `user_id`, `label` (zawsze pusty — ręczne nazwy usunięto), `tg_name` = imię i nazwisko z Telegrama), lista **znanych grup** (`KnownGroup`: `id`, `title`, max 12), konfiguracja FTP.

### 7.2 Instancja (`InstanceState`) — jeden plik `/inst_<group_id>.json`

| Pole | Znaczenie |
|---|---|
| `group_id`, `name` | id grupy Telegrama (ujemne), nazwa z Telegrama |
| `u1_id`, `u2_id` | osoby rozliczane |
| `members` | osoby widziane w tej grupie (max 12) |
| `active_days_mask` | maska dni, w których bot pyta o wpis: bit `d` = dzień tygodnia `d` (1=pn … 7=nd), domyślnie 0b00111110 = pn–pt |
| `prompt_time` | godzina pierwszego pytania (domyślnie `20:00`) |
| `crew_on`, `crew_def_u1`, `crew_def_u2` | pracownicy: czy bot pyta o nich przy wpisie; domyślna liczba pracowników osoby 1 / 2 (podpowiedź) |
| `balance`, `initial_balance`, `cycle_start_date` | bilans, bilans początkowy ustawiany przez admina, początek bieżącego cyklu |
| `pair_a`, `pair_b` | para, do której należy bieżący bilans (zmiana pary ⇒ nowy cykl, rozdz. 8) |
| `entries[]` | wpisy |
| `sites[]`, `next_site_id` | budowy |
| `seq_counter` | licznik do sortowania „ostatnio używane” |
| `reminded_t/_t1`, `auto_t2_done`, `yesterday_prompted`, `last_sched_date` | stan harmonogramu dnia |

Stan tylko w pamięci (nie zapisywany): oczekiwanie na komentarz/budowę każdego użytkownika (`AwaitingNoteState`), oczekująca zgoda dwuosobowa (`PendingTwoPersonAction`), flaga wysłanej klawiatury (`kb_sent`).

### 7.3 Wpis (`EntryItem`)

| Pole | Znaczenie |
|---|---|
| `id` | np. `e_<epoch>_<uid>_<rand>`, automatyczne: `auto_<data>_<uid>` |
| `date`, `time` | data `YYYY-MM-DD`, godzina `HH:MM` zapisu |
| `type` | `together`, `alone`, `solo`, `settlement` (patrz niżej) |
| `actor_id` | kto wykonał pracę / kto dodał (zależnie od typu) |
| `target_id` | gospodarz (u kogo / na rzecz kogo) dla `together` i `alone` |
| `site_id`, `note` | budowa (id) i kopia jej nazwy |
| `status` | `active`, `auto` (wpis automatyczny), `cancelled` (cofnięty) |
| `auto_pending` | wpis automatyczny jeszcze niezatwierdzony |
| `crew` | pracownicy osoby wykonującej (0–9): `alone`/`solo` — wykonawca, `together` — **gość** (ten, kto nie jest gospodarzem). Liczą się do bilansu i statystyk. Brak pola = 0 |
| `crew_host` | pracownicy gospodarza przy `together` (0–9) — tylko statystyki budowy |
| `delta` | wpływ na bilans (liczony przy przeliczeniu) |

**Typy wpisów** (związane z **konkretnymi osobami**, nie ze slotami — dzięki temu podmiana osób nie przekłamuje historii):

| Typ | Znaczenie | Wpływ na bilans |
|---|---|---|
| `together` | obie osoby pracowały razem **u gospodarza** `target_id` | gospodarz = u1 ⇒ **+(1 + `crew`)**, gospodarz = u2 ⇒ **−(1 + `crew`)** (`crew` = pracownicy gościa) |
| `alone` | `actor_id` pracował **sam na rzecz** `target_id` | `target` = u1 ⇒ **+(1 + `crew`)**, `target` = u2 ⇒ **−(1 + `crew`)** (tylko gdy actor jest w parze) |
| `solo` | osoba pracowała osobno u siebie | 0 |
| `settlement` | rozliczenie — zeruje bilans, otwiera nowy cykl | resetuje do 0 |

### 7.4 Budowa (`Site`)

`id` (u16), `name` (do 60 znaków), `norm` (nazwa znormalizowana do wykrywania duplikatów), `owner_id`, `last_seq`. Maks. 60 budów na instancję. Unikalność: (właściciel, znormalizowana nazwa).

---

## 8. Zasady rozliczania (bilans)

- Bilans jest **przeliczany od zera** po każdej zmianie (`recalculateInstanceBalance`): start od `initial_balance`, potem kolejne wpisy w kolejności; `settlement` zeruje bilans i ustawia `cycle_start_date`; cofnięte wpisy mają `delta = 0`.
- **Zmiana pary osób** (zamiana kolejności nie liczy się): przy pierwszym przeliczeniu po zmianie bot sam dopisuje wpis `settlement` z notatką „Zmiana osób rozliczanych — nowy cykl” (tylko jeśli były już wpisy i zegar jest ważny). Sama zamiana kolejności u1/u2 nie powoduje zerowania, a znak bilansu odwraca się poprawnie, bo liczony jest po ID osób.
- **Bilans początkowy** — admin ustawia dowolną liczbę całkowitą (−999…999) w WebUI (karta instancji) lub komendą `/bilans N` (N>0: u1 ma do odpracowania N dni na rzecz u2). Obowiązuje do pierwszego rozliczenia/zerowania.
- **Rozliczenie bilansu przez bota:** `/zeruj` wymaga **zgody obu osób** (15 minut); dopisuje wpis `settlement`. `/wyczysc` (kasuje całą historię) — też zgoda obu osób.

### Pracownicy osób rozliczanych (od 1.1.0)

Osoba może mieć ze sobą pracowników; ich dni liczą się do bilansu jak dni tej osoby. Przykład: „user1 + 1 pracownik” pracuje na rzecz user2 ⇒ 2 osobodni ⇒ bilans zmniejsza się o 2 (`delta = −2`). Przy `together` do bilansu liczą się pracownicy **gościa**; ekipa gospodarza (pracuje u siebie) wchodzi tylko do statystyk. `solo` i `settlement` nie zmieniają bilansu. Wpis automatyczny ma 0 pracowników. Zasady dnia (jeden wpis na osobę) bez zmian. Starsze wpisy bez pola `crew` liczą się jak dotąd (0).

Bot pyta o pracowników tylko gdy w instancji włączono `crew_on` (WebUI: Konfiguracja → karta instancji). Pytanie „👷 Ilu pracowników dodatkowo pracowało dziś z: Imię Nazwisko?” (przyciski `Brak`, `+1`…`+5`, oraz `Jak zwykle: +N` z domyślnej ekipy osoby) pojawia się po wyborze typu/gospodarza, przed wyborem budowy. Przy `together` pytanie dotyczy gościa, a pracownicy gospodarza przyjmują jego domyślną ekipę. W WebUI pola „Pracownicy” są w formularzu wpisu zawsze (domyślnie podpowiada ekipę domyślną).

### Reguły dnia (ile wpisów jednego dnia)

Sprawdzane identycznie w bocie i w WebUI (`entryConflict`, API zwraca HTTP 409 z komunikatem):

- Wpis **wspólny** (`together`) wyklucza jakiekolwiek inne wpisy tego dnia (poza rozliczeniem).
- Każda osoba ma **najwyżej jeden** wpis dziennie. Dozwolone zestawy: **wspólny**, **solo+solo**, **solo + „sam na rzecz drugiego”**.
- Wpis wspólny nie przejdzie, jeśli ktoś już coś tego dnia wpisał.
- Wpisy automatyczne (`auto`) i cofnięte nie liczą się do konfliktów; ręczny wpis zastępuje własny automat z tego dnia, a wpis wspólny anuluje automat drugiej osoby.

---

## 9. Bot Telegrama

### 9.1 Opis bota (ustawiany automatycznie)

Pełny opis: „Brygadzista — jestem waszym rachmistrzem. Zapisuję w dzienniku gdzie pracowaliście i rozliczam wasze dniówki. Mogę też przygotować dla Was raporty.” Krótki opis i lista komend rejestrowane przy starcie (`setMyDescription`, `setMyShortDescription`, `setMyCommands`, `setChatMenuButton`).

### 9.2 Menu pod polem wpisywania

Stała klawiatura (ikona czterech kwadratów obok pola tekstowego), wysyłana raz na uruchomienie przy pierwszym `/menu`, `/start` lub `/pomoc` w grupie (wiadomość „📋 Menu Brygadzisty”):

`➕ Wpis` · `📊 Status` · `📈 Statystyki` · `🏗 Budowy` · `🆕 Nowa budowa` · `🕘 Ostatni wpis` · `↩️ Cofnij` · `📄 Raport` · `⚖️ Zeruj bilans` · `❓ Pomoc`

Przyciski wysyłają tekst etykiety; bot mapuje go na komendę (`commandForLabel`). W grupie Telegram wysyła naciśnięcie jako odpowiedź na wiadomość bota z klawiaturą, więc bot widzi je nawet w trybie prywatności. Pytania bota do osób rozliczanych (przypomnienia) mają osobne przyciski inline: `👥 Razem`, `🔧 Sam, na rzecz drugiego`, `👤 Solo`.

### 9.3 Komendy

| Komenda | Kto | Działanie |
|---|---|---|
| `/start` | admin / wszyscy | w nowej grupie: adopcja (admin); w znanej: pomoc + klawiatura |
| `/menu` | uprawnieni | wysyła klawiaturę-menu |
| `/pomoc` | uprawnieni | opis i lista komend |
| `/wpis` | rozliczani | dodaj wpis za dziś (przyciski: razem / sam na rzecz drugiego / solo) |
| `/status` | uprawnieni | bilans, kto na rzecz kogo, początek cyklu |
| `/statystyki [okres]` | uprawnieni | roboczodni na budowach; bez argumentu pytanie o okres (7/30/90 dni, ten miesiąc, cały okres); argument: liczba dni, `miesiąc`, `całość` |
| `/budowy` | uprawnieni | lista budów obu osób |
| `/nowabudowa` | rozliczani | dodaj budowę (własność wywołującego); nazwa jako odpowiedź na wiadomość bota |
| `/ostatni` | uprawnieni | ostatni wpis |
| `/cofnij` | patrz rozdz. 17 | cofnij ostatni nieanulowany wpis |
| `/raport [dni] [txt]` | uprawnieni | CSV (z BOM) z wpisami; bez argumentu pytanie o okres (7/14/30 dni, miesiąc, całość); `txt` = plik `.txt` |
| `/zeruj` | rozliczani | zerowanie bilansu — zgoda obu osób |
| `/wyczysc` | rozliczani | czyszczenie historii — zgoda obu osób |
| `/anuluj` | rozliczani | przerwij bieżący krok |
| `/uczestnicy` | admin | wybór dwóch osób rozliczanych (przyciski) |
| `/bilans [N]` | admin | pokaż / ustaw bilans początkowy |
| `/odswiez` | admin | odśwież grupy, osoby, zdjęcia z Telegrama (też czat prywatny) |
| `/id` | wszyscy | ID czatu i lista wszystkich znanych osób z rolami (w prywatnym: własne ID) |

„Uprawnieni” = dwie osoby rozliczane i admin; reszta grupy jest ignorowana (bot milczy). Komendy w czacie prywatnym obsługuje tylko admin (`/start KOD`, `/status`, `/pomoc`, `/odswiez`, `/id`).

### 9.4 Przepływ dodawania wpisu

1. Przycisk typu (razem / sam na rzecz drugiego / solo). Przy „razem” bot pyta **„na rzecz kogo dziś pracowaliście?”** (dwa przyciski `Na rzecz: <imię nazwisko>`), przy „sam” gospodarzem jest druga osoba.
2. Wybór **budowy**: przyciski z **5 ostatnio użytymi** budowami właściciela (najnowsza pierwsza), `🔍 Szukaj budowy` (gdy budów jest więcej niż 5), `➕ Nowa budowa`, `Bez budowy`, `Anuluj`. Właścicielem jest gospodarz (dla `together`/`alone`) albo wykonawca (dla `solo`).
3. **Wyszukiwanie:** wpisanie fragmentu nazwy (jako odpowiedź na wiadomość bota) przeszukuje wszystkie budowy właściciela (bez rozróżniania wielkości liter i polskich znaków; do 8 wyników, ostatnio używane pierwsze). Dokładna nazwa albo brak dopasowań zapisuje wpis od razu (nowa nazwa tworzy budowę, dedup po znormalizowanej nazwie); przy kilku wynikach bot pokazuje przyciski z wynikami i `➕ Dodaj nową: …`. „Nowa budowa” → bot prosi o nazwę (odpowiedź na jego wiadomość).
4. Zapis; bot edytuje wiadomość na „✅ Zapisane (data): … Bilans: …”.

Kroki mają stan per użytkownik (`AwaitingNoteState`: typ, gospodarz, budowa, `prompt_msg_id`); przyciski działają tylko na wiadomości, do której przypisano stan.

### 9.5 Teksty i odmiana

Bot nie odmienia imion i nazwisk, więc teksty są ułożone tak, by nie wymagały odmiany: `A na rzecz: B`, `razem, na rzecz: B`, `Właściciel: A`, `Roboczodni: 3 (A: 2, B: 1)`. Liczby odmieniane przez `plDays` („1 dzień”, „2 dni”). Imiona/nazwiska: `shortName()` = `tg_name` (imię + nazwisko z Telegrama), potem „ID n”.

### 9.6 Komunikaty o zmianach z panelu WWW

Każda zmiana wpisu w WebUI jest ogłaszana w grupie: „🖥 Panel WWW — dodano / zmieniono (z linią „Było: …”) / cofnięto / usunięto wpis (data): …” + aktualny bilans; osobno rozliczenie bilansu („⚖️ W panelu WWW zapisano rozliczenie…”) i ustawienie bilansu początkowego. Usunięcie już cofniętego wpisu jest ciche. Zmiany budów w panelu nie są ogłaszane.

### 9.7 Polling i niezawodność

- `getUpdates` co 1 s, `timeout=0`, `allowed_updates = [message, callback_query, my_chat_member]`; `offset` zapisywany w `/tg_offset.txt` (przeżywa restart).
- Przy pierwszym starcie `offset=-1` (pomija zaległości). Wiadomości starsze niż 15 minut są ignorowane.
- Identyfikatory Telegrama są **64-bitowe** — w ArduinoJson 7 `v | 0` zwraca `int`; używaj helpera `jI64()` (`is<int64_t>() ? as<int64_t>() : domyślna`). To była krytyczna usterka z początku projektu.
- Migracja grupy na supergrupę (`migrate_to_chat_id`) przenosi instancję na nowy id.
- Błędy sieci: `g_tls.stop()` + ponowna próba przy następnym pollu; co 15 s ponawiane `getMe`, tytuły grup, rejestracja komend.

---

## 10. Harmonogram, upomnienia, wpis automatyczny

`checkSchedule()` uruchamiane co 15 s (wymaga ważnego zegara). Dla każdej skonfigurowanej instancji (obie osoby ustawione). Przy domyślnych 20:00 (T) i dniach pn–pt:

| Moment | Zdarzenie |
|---|---|
| **T** (np. 20:00) | Pytanie: „Cześć A i B! 👷 Jak minął dzisiejszy dzień? Zgłoście wpis poniżej.” (gdy brakuje obu) lub „B, jak minął Twój dzień? Brakuje dzisiejszego wpisu.” (gdy brakuje jednej osoby) + przyciski Razem / Sam, na rzecz drugiego / Solo |
| **T+1 h** | Jeśli nadal ktoś nie wpisał: „Przypominam jeszcze raz — brak wpisu za dziś: … Jeśli do T+2h nic nie zgłosicie, dopiszę dzień solo automatycznie.” |
| **T+2 h** | Bot sam dopisuje `solo` ze statusem `auto` (komentarz „Wpis automatyczny (brak zgłoszenia)”, bez wpływu na bilans) każdej osobie bez wpisu i informuje grupę |
| **następny dzień, od 8:00** | „Wczoraj nikt nie zgłosił dnia, więc dopisałem wpis solo dla: … Chcesz go poprawić?” + `✏️ Popraw wczorajszy wpis` / `➕ Nowy wpis na dziś` |

- Pyta się tylko tych, którzy nie mają wpisu; wpis wspólny pokrywa obie osoby (`userCovered`).
- Godziny T+1/T+2 są obcinane do końca doby (maks. 23:57/23:59). Jeśli urządzenie było wyłączone, nadrabia zaległe etapy (catch-up), ale każdy etap tylko raz dziennie.
- **Poprawa wczorajszego automatu** (`f:y`): bot pyta „Poprawiamy wpis z dnia … Co wtedy było?”, osoba wybiera typ i budowę jak zwykle; wpis automatyczny zamienia się w prawdziwy (bilans liczony od nowa; wybór „razem” anuluje automat drugiej osoby z tego dnia). **`f:n` / dowolny nowy wpis** zatwierdza wczorajsze automaty bez zmian.
- Wpis automatyczny nie ma budowy, dlatego **nie wchodzi do statystyk**.

---

## 11. Budowy i statystyki

- Budowa należy do osoby; dodaje się ją **raz** (przycisk „Nowa budowa”, komenda `/nowabudowa`, WebUI: karta „Budowy i roboczodni”), potem wybiera przyciskiem/listą. Dzięki temu nazwy są jednolite.
- Wpis zawiera `site_id` oraz kopię nazwy (`note`) — zmiana nazwy budowy aktualizuje `note` we wszystkich jej wpisach; usunięcie budowy jest możliwe tylko, gdy nie ma przy niej aktywnych wpisów.
- **Roboczodni:** `together` = 2 + `crew` + `crew_host`, `alone` = 1 + `crew`, `solo` = 1 + `crew` (pracownicy liczą się jako osobodni danej osoby). Statystyka grupuje po budowie, pokazuje sumę i podział na osoby.
- **Do statystyk nie wchodzą:** wpisy cofnięte, automatyczne, rozliczenia oraz **wpisy bez budowy**.
- Bot: `/statystyki` (okresy: 7/30/90 dni, ten miesiąc, cały okres). WebUI: tabela pod listą budów, zakres „cały okres / miesiąc z kalendarza”.

---

## 12. Panel WWW (WebUI)

Jeden plik `data/index.html`, ciemny motyw, bez zewnętrznych bibliotek. Nagłówek (okrągły awatar bota, nazwa, znaczek „@bot • online”) i trzy zakładki o tej samej szerokości (1240 px).

- **Kalendarz** — wybór instancji (z awatarem grupy), kafelki: **Bilans cyklu** (duża liczba + „A → B” lub „saldo wyrównane”), start cyklu, uczestnicy z awatarami, harmonogram („pytam o 20:00”); kalendarz miesiąca z wpisami (pierwsza linia = nazwa budowy, pod nią typ), okno dnia z listą wpisów (edycja/usuwanie) i formularzem (data, typ z imionami, osoba, status, budowa z listy lub „➕ Nowa budowa…”); karta „Budowy i roboczodni” (budowy obu osób z dodawaniem/zmianą nazwy/usuwaniem, pod spodem statystyki).
- **Konfiguracja** — Wi-Fi i mDNS, token bota (zasłonięty, przyciski pokaż/kopiuj), administrator (tylko do odczytu; instrukcja parowania z kodem), **Grupy i rozliczenia** (3 karty: wybór grupy spośród tych, do których należy bot — bez ręcznego wpisywania ID; wybór dwóch osób z tej grupy z awatarami; bilans początkowy; godzina pytania; dni tygodnia), przycisk **🔄 Odśwież z Telegramu**, lista **Rozpoznani użytkownicy** (tylko do odczytu: awatar, imię i nazwisko, ID).
- **System** — diagnostyka (IP, tryb, pamięć, NTP, FTP, Telegram, kod parowania), konfiguracja i test FTP, backup ZIP (pobranie z bieżącą datą i przywracanie), eksport CSV, **przywracanie ustawień fabrycznych** (wymaga wpisania `RESET`, opcja zachowania Wi-Fi).

Zasady: ID osób i grup nie są edytowalne ani dodawalne ręcznie; wszystko pochodzi z Telegrama. Zmiana grupy w slocie z istniejącymi wpisami pyta o potwierdzenie i czyści stan slotu.

---

## 13. API HTTP

Serwer `WebServer` na porcie 80, **bez uwierzytelniania** (zakłada zaufaną sieć lokalną). Treść JSON w body.

| Metoda | Ścieżka | Działanie |
|---|---|---|
| GET | `/` | WebUI (w trybie AP: captive portal) |
| POST | `/setup` | zapis Wi-Fi/tokenu z captive portalu, restart |
| GET | `/api/state` | pełny stan: config, `users`, `groups`, `instances` (wpisy, budowy, bilans, `members`, `initial_balance`), `diag` (`fw` (wersja firmware), `ip`, `rssi`, `uptime_s`, `free_heap`, `ntp_time`, `tg_bot`, `tg_bot_id`, `tg_ok_ago_s`, `tg_sees_all`, `pair_code` gdy brak admina), token, `ftp` |
| GET | `/api/avatar?id=` | zdjęcie profilowe z pamięci urządzenia (id>0: osoba/bot, id<0: grupa); 404 gdy brak |
| POST | `/api/refresh` | zlecenie odświeżenia danych z Telegrama |
| POST | `/api/config` | zapis konfiguracji (Wi-Fi, mDNS, token, admin, FTP, instancje: `group_id`, `u1_id`, `u2_id`, `prompt_time`, `active_days`, `initial_balance`); zmiana Wi-Fi/mDNS powoduje restart |
| GET | `/api/backup.zip` | pobranie pełnego backupu ZIP (nazwa z bieżącą datą) |
| POST | `/api/config/restore` | przywrócenie konfiguracji (używane przez „Przywróć z ZIP”) |
| POST | `/api/entry` | dodaj/edytuj wpis: `{group_id, entry:{id?, date, type, actor_id, target_id, status, site_id, new_site}}`; 409 `{err}` przy naruszeniu reguł dnia |
| POST | `/api/entry/delete` | usuń wpis `{group_id, id}` |
| POST | `/api/site` | dodaj budowę `{group_id, name, owner_id}` lub zmień nazwę `{group_id, id, name}` |
| POST | `/api/site/delete` | usuń budowę `{group_id, id}` (409 gdy ma wpisy) |
| GET | `/api/export.csv?group_id=&days=` | eksport CSV |
| POST | `/api/restore?group_id=` | przywrócenie jednej instancji (używane przez „Przywróć z ZIP”) |
| POST | `/api/factory_reset` | `{confirm:"RESET", keep_wifi}` — kasuje wszystko poza `/index.html`, restart |
| POST | `/api/ftp/test`, `/api/ftp/backup` | test połączenia / pełny backup ZIP na FTP |

Tylko w buildzie `sim`: `/api/sim/update|time|tick|reset|putfile` (rozdz. 18).

---

## 14. Pliki w LittleFS i formaty JSON

| Plik | Zawartość |
|---|---|
| `/config.json` | konfiguracja globalna (Wi-Fi, token, admin, `users`, `groups`, `instances` [slot: `group_id`, `name`, `u1_id`, `u2_id`, `members`, `prompt_time`, `active_days_mask`], `ftp`, `privacy_warned`) |
| `/inst_<group_id>.json` | stan jednej instancji (rozdz. 7.2): `entries`, `sites`, `balance`, `initial_balance`, `pair_a/b`, `next_site_id`, `seq_counter`, flagi harmonogramu |
| `/tg_offset.txt` | ostatni offset `getUpdates` |
| `/av_<user_id>.jpg`, `/avg_<abs(group_id)>.jpg` | zdjęcia profilowe osób/bota i grup (ok. 160 px, ≤40 KB) |
| `/index.html` | WebUI |


Przykład wpisu w `entries`: `{"id":"e_1796917260_1553963002_186","date":"2026-12-14","time":"20:41","type":"together","actor_id":1553963002,"target_id":1784502463,"note":"Budowa Werów","site_id":3,"status":"active","auto_pending":false,"delta":-1}`.

**Zasady zgodności danych (od 1.0.0):**
- Format 1.0.0 jest bazowy. Nowe pola dodawaj z **wartością domyślną** przy odczycie (`v | domyślna`), tak by pliki z poprzednich wersji wczytywały się bez zmian.
- Nie zmieniaj znaczenia ani nazw istniejących pól i wartości (`type`, `status`, `active_days_mask` itd.); gdy to konieczne — dodaj migrację przy wczytywaniu (`loadInstanceState` / `loadConfigFromLittleFS`) i zapisz plik w nowym formacie.
- Wersję formatu niesie `backup_info.json` (`format`); przy zmianie formatu podnieś ją i obsłuż starsze wersje przy przywracaniu z ZIP.
- Przed wgraniem nowego firmware zrób backup (ZIP z WebUI). Nie używaj `uploadfs` (kasuje dane).
- Typy `together_at_u1` itp. z wersji przedprodukcyjnych nie są rozpoznawane (nie występują w danych 1.0.0).

---

## 15. Backup FTP

Zwykły **FTP** (bez TLS, tryb pasywny `PASV`) — dowolny serwer FTP. Konfiguracja w zakładce System: host, port, użytkownik, hasło, katalog zdalny, opcja „wysyłaj po każdej zmianie”.

**Format: jeden plik ZIP** (bez kompresji, tryb *store*, budowany strumieniowo — najpierw przebieg liczący CRC32, potem wysyłka), zawierający pełny backup:

| Plik w ZIP | Zawartość |
|---|---|
| `config.json` | cała konfiguracja ESP32: Wi-Fi (SSID i hasło), mDNS, token bota, `admin_id`, użytkownicy, znane grupy, FTP (z hasłem), sloty instancji (osoby, godzina, dni aktywne) |
| `inst_<group_id>.json` | po jednym pliku na każdą instancję: wpisy, budowy, bilans początkowy, pozostałe ustawienia |
| `backup_info.json` | metadane: aplikacja, data utworzenia, liczba instancji, wersja firmware, wersja formatu |

Uwaga: ZIP zawiera sekrety (hasło Wi-Fi, token bota, hasło FTP) — serwer FTP musi być zaufany.

Nazwy plików na serwerze:
- `brygadzista_backup_RRRR-MM-DD.zip` — jeden plik na dzień, w ciągu dnia nadpisywany (po każdej zmianie i przy ręcznym backupie).
- **Retencja 60 dni:** po udanej wysyłce (raz dziennie) bot listuje katalog (`NLST`) i kasuje (`DELE`) pliki `brygadzista_backup_*.zip` starsze niż 60 dni oraz pozostałości po dawnych formatach (np. `_latest`). Inne pliki w katalogu nie są ruszane.

Przycisk „Test FTP” sprawdza połączenie. Status ostatniej operacji widoczny w diagnostyce. **Przywracanie:** w WebUI „Przywróć z ZIP” — przeglądarka rozpakowuje archiwum, wysyła `config.json` na `/api/config/restore` (urządzenie może się zrestartować), a następnie każdy `inst_<gid>.json` na `/api/restore?group_id=`.

---

## 16. Autonomia: skąd bot zna grupy i osoby

Cel: minimum danych wpisywanych ręcznie (Wi-Fi i token — reszta z Telegrama).

- **Grupy:** adopcja przy `my_chat_member` (dodanie bota przez admina) albo `/start` admina; lista znanych grup (`g_groups`, max 12) z tytułami z `getChat`; wyjście/usunięcie bota (`left`/`kicked`) usuwa grupę z listy. Nazwa instancji = tytuł grupy (aktualizowany przy zmianie).
- **Osoby:** z każdego komunikatu (wiadomość, przycisk, `new_chat_members`) bot zapisuje `id` + **imię i nazwisko** (fallback: username) i dopisuje do `members` grupy; administratorzy grupy pobierani przez `getChatAdministrators` przy adopcji. Telegram nie udostępnia botowi pełnej listy członków — osoba „pojawia się”, gdy się odezwie lub kliknie.
- **Zdjęcia:** `getUserProfilePhotos` (osoby, bot) i `getChat → photo.small_file_id` (grupy), pobierane przez `getFile` i trzymane w LittleFS; jedna próba co ~20 s raz na uruchomienie (+ po odświeżeniu).
- **Odświeżanie danych:** automatycznie co **6 godzin**, ręcznie: przycisk w WebUI, komenda admina `/odswiez`. Odświeża tytuły grup, imiona i nazwiska (`getChatMember` dla członków instancji) i zdjęcia.
- Pula `users` ma 12 miejsc; testowe ID ≥ 9 000 000 000 i grupy < −1 009 000 000 000 są zarezerwowane dla symulatora.

---

## 17. Bezpieczeństwo i uprawnienia

- WebUI i API **bez logowania** — udostępniaj tylko w zaufanej sieci LAN. Token bota jest widoczny w WebUI i w `/api/state` (świadoma decyzja użytkownika).
- Bot reaguje wyłącznie na: dwie osoby rozliczane i admina danej instancji; w nieznanych grupach tylko `/start` admina; komendy z czatów prywatnych tylko od admina.
- **Cofanie wpisów** (`/cofnij`): swój wpis cofa autor; wspólny (`together`) — każda z dwóch osób; automatyczny — rozliczana osoba; **cudzy wpis** cofa admin od razu, a osoba rozliczana tylko **za zgodą autora** (bot wysyła przyciski `Zgoda` / `Odmowa`, decyduje autor lub admin).
- Dwuosobowa zgoda (15 min) dla `/zeruj` i `/wyczysc`.
- Przyciski i wolny tekst obsługiwane tylko dla osoby, której dotyczy dany krok.
- Kod parowania: 6 cyfr, 5 prób, po sparowaniu kasowany.

---

## 18. Symulator i testy

Build `sim` (`-DENABLE_SIM=1`) udostępnia endpointy, które **wstrzykują aktualizacje Telegrama** zamiast łączyć się z siecią (tryb `g_dry_run`: wszystkie wywołania API są tylko logowane na Serial jako `[TG-DRY] …`):

- `POST /api/sim/update` — body = obiekt `update` Telegrama (`message`, `callback_query`, `my_chat_member`); przetwarza się jak prawdziwy.
- `POST /api/sim/time?epoch=` — ustawia zegar; `POST /api/sim/tick` — uruchamia `checkSchedule()` dla grup testowych; `POST /api/sim/reset` — usuwa dane symulatora (grupy < −1 009 000 000 000, osoby ≥ 9e9, ślady w prawdziwych instancjach); `POST /api/sim/putfile?path=&append=` — podmiana pliku (używane do wgrania `index.html`).
- Testowe osoby: ADMIN = prawdziwe ID admina, A/B/C = 9000000001/2/3; grupa testowa `-1009999999991`.
- Ważne: wiadomości w testach muszą mieć `date` zgodny z zegarem **urządzenia** (inaczej odrzucone jako starsze niż 15 min).
- Logi bota czyta się przez port szeregowy (115200). Użyteczny wzorzec: w tle czytać `COM3` do pliku, wysyłać scenariusz (PowerShell `Invoke-RestMethod`), potem przejrzeć `[TG-DRY]`.
- **Po testach zawsze:** `POST /api/sim/reset` i wgrać z powrotem firmware produkcyjny.

Zweryfikowane na urządzeniu (symulator): adopcja grupy, odkrywanie członków, wybór uczestników, przepływ wpisów (razem/sam/solo, budowy), reguły dnia, cofanie z zgodą autora, `/zeruj` ze zgodą, harmonogram T/T+1/T+2 z automatem i poprawą, migracja grupy, bilans początkowy, zmiana pary osób, statystyki i raporty z okresami, powiadomienia z panelu.

---

## 19. Stałe, limity, parametry

| Parametr | Wartość |
|---|---|
| Instancje | 3 |
| Pula osób / członkowie grupy / znane grupy | 12 / 12 / 12 |
| Budowy na instancję | 60 (nazwa ≤ 60 znaków); podpowiedzi w Telegramie: 5 ostatnich, wyszukiwanie do 8 wyników |
| Backup FTP | 1 plik ZIP dziennie, retencja 60 dni |
| Bilans początkowy | −999…999 |
| Polling Telegrama | 1 s; wiadomości starsze niż 15 min ignorowane |
| Harmonogram | sprawdzany co 15 s; T / T+60 min / T+120 min |
| Pytanie o wczorajszy automat | od 8:00 następnego dnia |
| Odświeżanie danych Telegrama | co 6 h + ręcznie |
| Zgoda dwuosobowa | 15 min |
| Parowanie admina | kod 6 cyfr, 5 prób |
| AP konfiguracyjny | SSID `Brygadzista-Setup`, hasło `brygadzista123` |
| mDNS | `brygadzista.local` (zmienialny) |
| Przycisk menu | stała klawiatura, 10 przycisków |

---

## 20. Znane ograniczenia i pomysły

- Telegram nie pozwala botowi pobrać pełnej listy członków grupy — osoby poznaje się po aktywności.
- Brak uwierzytelniania WebUI/API (tylko LAN); komunikacja z Telegramem bez weryfikacji certyfikatu (`setInsecure`).
- Aktualizacja `index.html` bez kasowania danych wymaga budowy `sim` (rozdz. 5) — dobry kandydat na usprawnienie: endpoint wgrywania pliku chroniony hasłem w buildzie produkcyjnym albo OTA.
- Zmiany budów w panelu nie są ogłaszane w grupie.
- Tylko dwie osoby rozliczane na grupę; para zmienia się nowym cyklem (zerowaniem).
- Pomysły: statystyki per osoba w WebUI z wykresem, eksport statystyk do CSV, przypomnienia w dni wolne wg kalendarza, uwierzytelnienie WebUI.
- **Wyświetlacz — porzucony** (rozważano ePaper Waveshare 4,2" i OLED 0,96").

---

## 21. Decyzje projektowe (dlaczego tak)

- **Wpisy z konkretnymi osobami zamiast slotów u1/u2** — admin może podmienić osoby rozliczane; stare wpisy muszą zachować sens. Znak bilansu wynika z ID gospodarza.
- **Zmiana pary = automatyczne rozliczenie** — bilans między inną parą nie ma sensu; zero i nowy cykl jest czytelne i widoczne w historii.
- **Brak odmiany imion** — teksty konstruowane tak, by nie trzeba było odmieniać (`na rzecz: Imię Nazwisko`).
- **Budowy zamiast wolnych komentarzy** — jednolite nazwy, przypisanie do osoby i statystyki roboczodni (zastąpiły podpowiedzi „3 ostatnich komentarzy” ze specyfikacji PDF).
- **Zgoda autora przy cofaniu cudzego wpisu** — ochrona przed przypadkowym lub złośliwym kasowaniem; admin ma pełne uprawnienia.
- **Menu jako klawiatura pod polem** zamiast wiadomości z przyciskami — nie zaśmieca rozmowy; etykiety z ikonami i opisami (odpowiedź na wiadomość bota omija tryb prywatności).
- **Bot „samodzielny”** — grupy, osoby, imiona, nazwy grup i zdjęcia z Telegrama; ręcznie tylko Wi-Fi, token i wskazanie dwóch osób.
- **Jeden plik firmware i jeden plik WebUI** — prostota wgrywania i kopii; kosztem długości `main.cpp`.
- **Zgodność wsteczna danych** — od 1.0.0 (faza produkcyjna) formaty plików się nie łamią: nowe pola z wartościami domyślnymi, w razie potrzeby migracja przy wczytywaniu. W fazie testowej (przed 1.0.0) migracji nie było.


---

## 22. Historia wersji

### 1.1.0
- **Pracownicy osób rozliczanych:** pola `crew`/`crew_host` we wpisie, `crew_on`/`crew_def_u1`/`crew_def_u2` w instancji; bilans = ±(1 + pracownicy wykonawcy), statystyki budów liczą osobodni z pracownikami, krok „ilu pracowników” w Telegramie (opcjonalny), pola w WebUI, kolumny `crew`, `crew_host` w CSV. Zmiana tylko dodająca — pliki z 1.0.0 wczytują się bez migracji (brak pola = 0).

### 1.0.0
Pierwsze wydanie kompletne funkcjonalnie:
- bot Telegrama z instancjami grup, wpisami `together`/`alone`/`solo`/`settlement`, regułami dnia i bilansem (z bilansem początkowym i automatycznym nowym cyklem po zmianie pary osób),
- budowy należące do osób, statystyki roboczodni; w Telegramie 5 ostatnio użytych budów + wyszukiwanie po fragmencie nazwy,
- harmonogram T / T+1h / T+2h, wpis automatyczny i jego poprawa,
- cofanie cudzych wpisów za zgodą autora, zgoda dwuosobowa dla `/zeruj` i `/wyczysc`,
- autonomiczne pobieranie grup, osób, nazw i zdjęć z Telegrama (odświeżanie co 6 h i ręcznie),
- WebUI (kalendarz, konfiguracja, system), ogłaszanie zmian z panelu w grupie,
- **backup wyłącznie jako ZIP**: wysyłka na FTP (`brygadzista_backup_RRRR-MM-DD.zip`, retencja 60 dni) i pobieranie z WebUI z bieżącą datą; przywracanie z ZIP,
- wyświetlacze świadomie wykluczone z projektu.

---

## 23. Wersja serwerowa (Go, Alpine/Proxmox) — w budowie

Katalog `server/` zawiera przepisanie projektu na aplikację w **Go** (jeden statyczny plik wykonywalny) do uruchomienia w kontenerze **LXC Alpine** na Proxmoxie. Dane w SQLite, dostęp tylko z LAN, bez hasła, bez importu danych z ESP32 (dane przepisywane ręcznie). Administrator ma aktualizować Alpine komendą bota (`/aktualizuj`, tylko czat prywatny, wąska reguła `doas` dla `apk`). Firmware ESP32 (katalog główny) zostaje jako rezerwa.

Etapy: **1. rdzeń logiki (`server/internal/core`) z testami — gotowy** · **2. bot Telegrama (`server/internal/bot`, `tg`, `store`, `cmd/brygadzista`) — gotowy** · **3. API HTTP zgodne z `data/index.html` + awatary — gotowy** · **4. instalator Alpine dla terminala Proxmoxa (`server/deploy`) — gotowy** · 5. test na osobnym tokenie, przełączenie bota.

Etap 1 (`go test ./...` w `server/`): bilans i pracownicy, rozliczenia i zmiana pary, reguły dnia, budowy (5 ostatnich + wyszukiwanie), statystyki, teksty (odmiana dni/pracowników). Różnica względem ESP32: normalizacja nazw budów składa także polskie znaki (`ł→l`, `ó→o`…) i małe litery Unicode — wyszukiwanie „mlynow” znajdzie „Młynów” (firmware ESP32 normalizuje tylko ASCII).

### Etap 2 — bot w Go (gotowy)

Pakiety w `server/`: `internal/core` (logika), `internal/tg` (klient Bot API, long-polling `timeout=30`), `internal/store` (SQLite, czysty Go — `modernc.org/sqlite`, bez CGO; tabele `kv` i `instances`, instancja jako JSON), `internal/bot` (komendy, przepływ wpisu z pracownikami i wyszukiwaniem budów, zgody dwuosobowe i autora, harmonogram T/T+1h/T+2h, poranne pytanie o wczorajszy automat, parowanie admina kodem, adopcja grup, migracja grupy), `internal/sysupdate` (aktualizacje Alpine), `cmd/brygadzista` (uruchomienie). Testy: `cd server && go test ./...` (bot testowany na atrapie API: parowanie, wybór osób, wpisy z ekipą, wyszukiwanie budów, reguły dnia, cofanie za zgodą, `/zeruj`, harmonogram, `/aktualizuj`).

Uruchomienie (do testów): `BRYGADZISTA_TOKEN=<token> BRYGADZISTA_DB=./brygadzista.db go run ./cmd/brygadzista` — przy braku administratora w logu pojawia się kod do `/start KOD`. Zmienne: `BRYGADZISTA_TOKEN` (tylko wartość początkowa — gdy baza nie ma jeszcze tokena), `BRYGADZISTA_DB` (domyślnie `brygadzista.db`), `BRYGADZISTA_TZ` (domyślnie `Europe/Warsaw`), `BRYGADZISTA_PANEL_URL`. Kompilacja dla Alpine: `GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -o brygadzista ./cmd/brygadzista` (statyczny plik ok. 17 MB).

**`/aktualizuj`** (tylko administrator, tylko czat prywatny): bot wykonuje `doas apk update` i `apk list -u`, pokazuje listę pakietów i pyta o zgodę (przyciski „Zainstaluj / Anuluj”); po zgodzie uruchamia `doas apk upgrade` (w tle, wynik wraca na czat) i oferuje restart usługi (proces kończy się, OpenRC go podnosi). Polecenia są stałe — żadnych dowolnych komend; wymagana reguła `doas` tylko dla `apk update` i `apk upgrade` (etap 4).

### Etap 3 — panel WWW na serwerze (gotowy)

Serwer HTTP (`BRYGADZISTA_ADDR`, domyślnie `:8080`) serwuje ten sam `data/index.html` (`BRYGADZISTA_WEB`, domyślnie `/usr/share/brygadzista/index.html`) i API zgodne z firmware: `GET /api/state`, `/api/avatar`, `/api/export.csv`, `/api/backup.zip`; `POST /api/refresh`, `/api/config`, `/api/entry`, `/api/entry/delete`, `/api/site`, `/api/site/delete`, `/api/config/restore`, `/api/restore?group_id=`. Wszystkie zmiany wpisów z panelu są ogłaszane w grupie („🖥 Panel WWW — …”), konflikt dnia daje HTTP 409. Panel wykrywa tryb serwerowy po `diag.platform == "server"`: ukrywa Wi-Fi/mDNS, backup FTP i reset fabryczny (klasa `esp-only`), liczba slotów instancji do 20. Zmiana tokena w panelu zapisuje go i restartuje usługę. Backup ZIP ma ten sam układ co na ESP32 (`config.json`, `inst_<gid>.json`, `backup_info.json`). Awatary w `BRYGADZISTA_AVATARS` (domyślnie `avatars/` obok bazy). Testy: `server/internal/bot/api_test.go`.

### Etap 4 — instalacja w Proxmoxie (gotowy)

Instalator pobiera się z GitHuba i uruchamia w konsoli hosta Proxmox:

```
bash -c "$(curl -fsSL https://raw.githubusercontent.com/LukZab/Brygadzista/main/server/deploy/install.sh)"
```

Skrypt sam ściąga gotową paczkę (`brygadzista-bundle.tar.gz`: statyczna binarka linux/amd64, `index.html`, usługa OpenRC) z **najnowszego wydania (Releases)** repozytorium. Paczkę buduje GitHub Actions (`.github/workflows/release.yml`) po wypchnięciu tagu: `git tag v2.0.0 && git push origin v2.0.0`. Bez wydania instalator nie ma czego pobrać — pierwsze wydanie trzeba więc utworzyć. Repozytorium jest **prywatne**, więc przed `bash` dodaj token z prawem odczytu (fine-grained PAT: tylko to repozytorium, „Contents: read”): `GITHUB_TOKEN=github_pat_… bash -c "$(curl -fsSL -H "Authorization: Bearer $GITHUB_TOKEN" https://raw.githubusercontent.com/LukZab/Brygadzista/main/server/deploy/install.sh)"` (token ustaw wcześniej: `export GITHUB_TOKEN=…`). Po upublicznieniu repozytorium token nie jest potrzebny. Inne źródło: `BRYGADZISTA_REPO=wlasciciel/repo`, `BRYGADZISTA_VERSION=v2.0.0`. Wersja offline: `bash server/deploy/make-bundle.sh` na PC, `scp` paczki na Proxmox, `tar xzf … && bash brygadzista-bundle/install.sh`.

Adres panelu: **`http://brygadzista.local`** (mDNS przez `avahi` w kontenerze; nazwa = `--hostname`) oraz `http://IP`. Panel działa na porcie 80 (zwykły użytkownik dostaje to prawo przez `setcap`); jeśli kontener na to nie pozwoli, instalator sam przełącza na 8080 i sprawdza dostępność.

Skrypt pyta o token bota (ukryty), tworzy nieuprzywilejowany kontener LXC z Alpine (najnowszy szablon z `pveam`, 128 MB RAM, 2 GB dysku, autostart), doinstalowuje `doas`, `tzdata`, `ca-certificates`, zakłada użytkownika `brygadzista` (bez powłoki), instaluje program w `/usr/local/bin`, panel w `/usr/share/brygadzista`, dane w `/var/lib/brygadzista` (SQLite) i usługę OpenRC z `supervise-daemon` (restart po zakończeniu procesu). Reguła `doas` zezwala użytkownikowi wyłącznie na `apk update` i `apk upgrade --no-progress` — skrypt sprawdza to testem (dozwolone polecenie działa, inne jest odrzucane). Na końcu wypisuje adres panelu i polecenie parowania `/start KOD` do bota (kod także w zakładce System). Opcje: `--ctid`, `--ip 192.168.1.50/24 --gw …`, `--storage`, `--bridge`, `--port`, `--mem`, `--disk`, `--tz`, `--token`, `-y` (`bash install.sh --help`).

Aktualizacja programu bez dotykania danych: uruchom instalator z opcją `--update <CTID>` (pobierze najnowsze wydanie). Aktualizacja Alpine: komenda `/aktualizuj` w bocie. Konfiguracja usługi: `/etc/conf.d/brygadzista` w kontenerze (token tam jest tylko wartością początkową). Przed pierwszą instalacją warto zrobić snapshot Proxmoxa; panel jest bez hasła — nie wystawiaj portu poza LAN.

Teksty wersji serwerowej używają zwrotu „A dla B” zamiast „A na rzecz: B” (Telegram i panel; firmware ESP32 zostaje przy starych).

Brak jeszcze: test na osobnym tokenie (etap 5) — instalator nie był dotąd uruchomiony na prawdziwym Proxmoxie, tylko sprawdzony składniowo (`bash -n`); avahi i `setcap` w kontenerze nieuprzywilejowanym wymagają sprawdzenia na żywo.
