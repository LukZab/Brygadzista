# Brygadzista — rachmistrz dniówek (wersja serwerowa)

Bot Telegrama w **Go**, działający jako jedna statyczna binarka w kontenerze **LXC z Alpine Linux** na Proxmoxie. Zapisuje w dzienniku, kto i gdzie pracował, rozlicza *dniówki* (dni pracy) między **dwiema osobami** w każdej grupie Telegrama, pilnuje codziennego wpisu, liczy statystyki roboczodni na budowach i ma lokalny panel WWW z kalendarzem. Dane trzyma w SQLite.

Projekt powstał najpierw jako firmware na ESP32; tamta wersja została wycofana (ostatni stan: tag `esp32-final`, wersje 1.0.0 i 1.1.0 w historii git). Dane z ESP32 nie są importowane.

> **Status:** wersja serwerowa jest w użyciu produkcyjnym — **zmiany formatu danych muszą być wstecznie zgodne** (rozdz. 8). Panel WWW działa **bez hasła, tylko w sieci lokalnej** — nie wystawiaj go do internetu.

---

## Spis treści

1. [Instalacja i aktualizacja w Proxmoxie](#1-instalacja-i-aktualizacja-w-proxmoxie)
2. [Pierwsze uruchomienie](#2-pierwsze-uruchomienie)
3. [Idea i pojęcia](#3-idea-i-pojęcia)
4. [Zasady rozliczania](#4-zasady-rozliczania)
5. [Bot Telegrama](#5-bot-telegrama)
6. [Harmonogram dnia](#6-harmonogram-dnia)
7. [Panel WWW i API](#7-panel-www-i-api)
8. [Dane, backup, aktualizacje](#8-dane-backup-aktualizacje)
9. [Konfiguracja usługi](#9-konfiguracja-usługi)
10. [Bezpieczeństwo](#10-bezpieczeństwo)
11. [Rozwój: struktura, testy, wydania](#11-rozwój-struktura-testy-wydania)
12. [Limity i znane ograniczenia](#12-limity-i-znane-ograniczenia)
13. [Historia wersji](#13-historia-wersji)

---

## 1. Instalacja i aktualizacja w Proxmoxie

Przed startem: wejdź w @BotFather, utwórz bota i skopiuj jego **token**. Zrób też snapshot/kopię Proxmoxa, jeśli to nie pierwsza instalacja na hoście.

W konsoli **hosta Proxmox** (jako root):

```
bash -c "$(curl -fsSL https://raw.githubusercontent.com/LukZab/Brygadzista/main/server/deploy/install.sh)"
```

Skrypt:

- pobiera gotową paczkę (`brygadzista-bundle.tar.gz`) z **najnowszego wydania** repozytorium (Releases),
- pyta o token bota (wpisywany ukryty),
- tworzy **nieuprzywilejowany** kontener LXC z Alpine (najnowszy szablon z `pveam`; domyślnie 128 MB RAM, 2 GB dysku, autostart),
- instaluje pakiety `doas`, `tzdata`, `ca-certificates`, `libcap-utils`, `avahi`, `dbus`,
- zakłada użytkownika `brygadzista` (bez powłoki) i usługę **OpenRC** (`supervise-daemon` — proces podnosi się sam po zakończeniu),
- ustawia wąską regułę `doas`: użytkownik może wykonać wyłącznie `apk update`, `apk upgrade --no-progress` i pomocnika aktualizacji programu (skrypt sprawdza to testem),
- włącza **mDNS** (`avahi`), więc panel jest pod **`http://brygadzista.local`** (nazwa = `--hostname`) oraz pod adresem IP,
- ustawia **losowe hasło roota** w kontenerze (do konsoli Proxmoxa) i zapisuje je w **Notes** kontenera razem z adresem panelu (hasło wypisuje też na końcu; własne: `--password`). Alpine z szablonu Proxmoxa nie ma domyślnego hasła roota; bez niego wejdziesz tylko przez `pct enter <CTID>`; ssh w kontenerze nie jest instalowany,
- uruchamia usługę i wypisuje adres panelu oraz polecenie parowania `/start KOD`.

Panel działa na porcie **80** (zwykły użytkownik dostaje to prawo przez `setcap`). Jeśli kontener na to nie pozwoli, instalator sam przełącza na **8080** i podaje właściwy adres.

Opcje (`bash install.sh --help`): `--ctid`, `--hostname`, `--storage` (dysk kontenera; domyślnie wykrywany: `local-lvm`, `local-zfs` lub pierwszy dostępny), `--template-storage`, `--bridge`, `--ip 192.168.1.50/24 --gw …` (domyślnie DHCP), `--port`, `--mem`, `--disk`, `--tz`, `--token`, `-y`. Zmienne środowiskowe: `BRYGADZISTA_REPO=wlasciciel/repo`, `BRYGADZISTA_VERSION=v2.0.0` (domyślnie najnowsze wydanie), `GITHUB_TOKEN` (opcjonalny; potrzebny tylko dla repozytorium prywatnego). Gdy API GitHuba odmawia (limit 60 zapytań/h z jednego IP, HTTP 403), instalator i panel same przechodzą na pobieranie ze strony github.com (z weryfikacją SHA-256) — bez opisu zmian.

Aktualizacja: patrz [niżej](#aktualizacja-brygadzisty).

**Instalacja offline:** na PC `bash server/deploy/make-bundle.sh` (wymaga Go) buduje paczkę; `scp` na Proxmox, `tar xzf brygadzista-bundle.tar.gz && bash brygadzista-bundle/install.sh`.

### Aktualizacja Brygadzisty

Są dwie niezależne aktualizacje: **programu** (bot + panel WWW, z wydań GitHuba) i **systemu Alpine** (pakiety `apk`). Obie można wykonać **z panelu WWW**: *System → Aktualizacje*.

**Z panelu WWW (zalecane):**

1. Zrób backup (*System → Pobierz backup (ZIP)*) lub snapshot kontenera w Proxmoxie (`pct snapshot <CTID> przed-aktualizacja`).
2. *System → Aktualizacje → Sprawdź aktualizacje*. Panel pokazuje zainstalowaną wersję, najnowsze wydanie na GitHubie (z opisem zmian) i listę pakietów Alpine do aktualizacji.
3. **Zainstaluj nową wersję** — usługa pobiera paczkę z wydania (weryfikuje sumę SHA-256), instaluje ją i sama się restartuje; panel czeka na powrót usługi (kilka sekund) i odświeża stronę. **Zainstaluj aktualizacje systemu** uruchamia `apk upgrade`; postęp widać w oknie logu. Nic nie jest instalowane bez kliknięcia i potwierdzenia, a naraz działa tylko jedno zadanie.
4. *Zrestartuj usługę* — ręczny restart, gdyby był potrzebny.

Aktualizacja programu nie rusza bazy (`/var/lib/brygadzista`), awatarów, tokena ani `/etc/conf.d/brygadzista`. Wszystko (program i Alpine) można też zaktualizować komendą `/aktualizuj` w bocie (tylko admin, czat prywatny, z przyciskiem zgody).

**Jak to działa (bezpieczeństwo):** usługa działa jako zwykły użytkownik, więc sama nie może podmienić programu w `/usr/local/bin`. Paczkę zapisuje w `/var/lib/brygadzista/update/`, a instalację wykonuje pomocniczy skrypt roota `/usr/local/sbin/brygadzista-update`, wywoływany przez `doas` (osobna reguła tylko dla tego skryptu, obok `apk update` i `apk upgrade --no-progress`). Skrypt czyta wyłącznie `bundle.tar.gz` z tego katalogu, wypakowuje z niego cztery znane pliki, odrzuca dowiązania symboliczne i pliki inne niż ELF/zwykłe, po czym podmienia program, panel i plik usługi oraz nadaje programowi prawo do portu 80. Restart robi usługa (kończy proces, `supervise-daemon` uruchamia nową wersję).

**Pierwszy raz na kontenerze zainstalowanym wersją 2.0.0/2.0.1** (bez pomocnika) trzeba wykonać aktualizację z konsoli Proxmoxa — instalator doinstaluje pomocnika i regułę `doas`; kolejne aktualizacje robisz już z panelu:

```
bash -c "$(curl -fsSL https://raw.githubusercontent.com/LukZab/Brygadzista/main/server/deploy/install.sh)" _ --update <CTID>
```

(`<CTID>` — numer kontenera z `pct list`.) Ta sama komenda działa zawsze, gdy panel jest niedostępny. Konkretna wersja (np. powrót do poprzedniej): `BRYGADZISTA_VERSION=v2.0.0 bash -c "$(curl …)" _ --update <CTID>`; powrót do starszej wersji jest bezpieczny tylko, gdy nie zmienił się format danych — w razie wątpliwości `pct rollback <CTID> przed-aktualizacja`. Dane z nowszych wersji wczytują się automatycznie (format jest wstecznie zgodny, w razie potrzeby migracja odbywa się przy wczytaniu).

**Ręcznie w kontenerze** (gdy nic innego nie działa): `pct exec <CTID> -- sh -c 'apk update && apk upgrade'`, restart usługi: `pct exec <CTID> -- rc-service brygadzista restart`. Log: `pct exec <CTID> -- tail -n 30 /var/log/brygadzista.log`.

**Kto publikuje wydania:** po wypchnięciu tagu `vX.Y.Z` GitHub Actions buduje paczkę (z plikiem sum `.sha256`) i tworzy wydanie (rozdz. 11). Zwykłe `git push` bez tagu nie zmienia tego, co instaluje i aktualizuje panel.


---

## 2. Pierwsze uruchomienie

1. **Parowanie administratora.** Napisz do bota **prywatnie**: `/start 123456` (kod z końca instalacji, z zakładki *System* w panelu albo z logu `/var/log/brygadzista.log`). Po 5 nieudanych próbach parowanie blokuje się do restartu usługi.
2. **Dodaj bota do grupy** z osobami, które się rozliczają, i napisz tam `/start` (adopcja grupy przez admina). Grupa pojawi się w panelu.
3. Niech obie osoby napiszą w grupie cokolwiek (np. `/id`) — bot pozna ich imiona i nazwiska.
4. Admin wybiera dwie osoby rozliczane: komendą `/uczestnicy` w grupie albo w panelu (*Konfiguracja → Grupy i rozliczenia*).
5. Gotowe — od tej chwili bot pyta o dzień o ustawionej godzinie (domyślnie 20:00, pn–pt).
6. Opcjonalnie: bilans początkowy (`/bilans N` lub panel) i **pracownicy** (włącz `crew_on` w karcie instancji).

> **Tryb prywatności bota** (domyślnie włączony w BotFather): w grupie bot widzi tylko komendy, odpowiedzi na swoje wiadomości i przyciski. Wolny tekst (np. nazwa nowej budowy) musi być **odpowiedzią** na wiadomość bota. Chcesz pisać zwykłym tekstem: @BotFather → `/setprivacy` → *Disable*, potem usuń bota z grupy i dodaj ponownie. Bot ostrzeże o tym admina raz.

---

## 3. Idea i pojęcia

- **Instancja** — jedna grupa Telegrama z jedną parą rozliczanych osób (do 20 instancji). Nazwa instancji = nazwa grupy.
- **Osoby rozliczane** — dokładnie dwie (`u1`, `u2`). One dodają wpisy i są pytane o dzień. Inni członkowie grupy są ignorowani.
- **Administrator** — jedna osoba na całą usługę: dodaje bota do grup, wybiera osoby, ustawia bilans początkowy, może cofać wszystko, aktualizuje system.
- **Bilans** — dni, które jedna osoba ma do odpracowania dla drugiej. Konwencja: **bilans > 0 ⇒ u1 ma do odpracowania dni dla u2**, bilans < 0 ⇒ odwrotnie. Wyświetlany jako „2 dni do odpracowania — A dla B”.
- **Budowa** — nazwa miejsca pracy przypisana do osoby; wybiera się ją przy wpisie, służy do statystyk.
- **Cykl** — okres od ostatniego zera bilansu (rozliczenia).
- **Pracownicy** — osoba może mieć ze sobą pracowników; ich dni liczą się do bilansu jak dni tej osoby.

Teksty nie odmieniają imion, więc mają postać „A dla B”, „razem, dla B”, „Roboczodni: 3 (A: 2, B: 1)”. Liczby są odmieniane („1 dzień”, „2 dni”).

---

## 4. Zasady rozliczania

**Typy wpisów** (związane z konkretnymi osobami, nie ze slotami u1/u2):

| Typ | Znaczenie | Wpływ na bilans |
|---|---|---|
| `together` | obie osoby pracowały razem **u gospodarza** | gospodarz = u1 ⇒ **+(1 + pracownicy gościa)**, gospodarz = u2 ⇒ **−(1 + …)** |
| `alone` | jedna osoba sama pracowała **dla** drugiej | odbiorca = u1 ⇒ **+(1 + pracownicy)**, odbiorca = u2 ⇒ **−(1 + …)** |
| `solo` | każdy osobno u siebie | 0 |
| `settlement` | rozliczenie — zeruje bilans, otwiera nowy cykl | reset do 0 |

Przykład: „user1 + 1 pracownik” pracuje dla user2 ⇒ 2 osobodni ⇒ bilans −2. Przy `together` do bilansu liczą się pracownicy gościa; ekipa gospodarza (pracuje u siebie) wchodzi tylko do statystyk.

- Bilans jest **przeliczany od zera** po każdej zmianie: start od bilansu początkowego, potem wpisy po kolei; cofnięte wpisy nie liczą się.
- **Zmiana pary osób** automatycznie dopisuje rozliczenie („Zmiana osób rozliczanych — nowy cykl”). Sama zamiana kolejności u1/u2 nie zeruje bilansu.
- **Reguły dnia** (bot i panel działają tak samo, panel dostaje HTTP 409): wpis wspólny wyklucza inne wpisy tego dnia; każda osoba ma najwyżej jeden wpis dziennie; dozwolone zestawy: wspólny, solo+solo, solo + „sam dla drugiego”. Wpisy automatyczne i cofnięte nie liczą się do konfliktów.
- `/zeruj` i `/wyczysc` wymagają **zgody obu osób** (15 minut).
- Statystyki: roboczodni = `together` 2 + pracownicy (gość i gospodarz), `alone`/`solo` 1 + pracownicy. Nie liczą się wpisy cofnięte, automatyczne, rozliczenia i wpisy **bez budowy**.

---

## 5. Bot Telegrama

Menu pod polem wpisywania: `➕ Wpis` · `📊 Status` · `📈 Statystyki` · `🏗 Budowy` · `🆕 Nowa budowa` · `🕘 Ostatni wpis` · `↩️ Cofnij` · `📄 Eksport` · `⚖️ Zeruj bilans` · `❓ Pomoc`.

| Komenda | Kto | Działanie |
|---|---|---|
| `/start` | admin / wszyscy | w nowej grupie: adopcja (admin); w znanej: pomoc + menu; prywatnie: `/start KOD` paruje admina |
| `/menu`, `/pomoc` | uprawnieni | klawiatura-menu, opis |
| `/wpis` | rozliczani | dodaj wpis za dziś (razem / sam dla drugiego / solo); przycisk „📅 Inny dzień” pozwala dopisać wpis do 7 dni wstecz (nie wcześniej niż data ostatniego rozliczenia, nigdy w przyszłość; obowiązuje reguła „jeden wpis na osobę dziennie”) |
| `/podsumowanie` | uprawnieni | podsumowanie poprzedniego miesiąca (to samo bot wysyła sam 1. dnia miesiąca od 9:00; wyłączane per instancja) |
| `/status` | uprawnieni | bilans, kto komu, początek cyklu |
| `/statystyki [okres]` | uprawnieni | roboczodni na budowach (7/30/90 dni, miesiąc, całość) |
| `/budowy`, `/nowabudowa` | uprawnieni / rozliczani | lista budów, dodanie budowy |
| `/ostatni`, `/cofnij` | uprawnieni | ostatni wpis, cofnięcie ostatniego |
| `/eksport [dni] [txt]` | uprawnieni | czytelne zestawienie: CSV do Excela (`;`, BOM, polskie nagłówki: data, dzień tygodnia, rodzaj, kto, dla kogo, budowa, pracownicy, zmiana i bilans po wpisie; cofnięte wpisy pominięte) albo `txt` do czytania |
| `/zeruj`, `/wyczysc` | rozliczani | zerowanie bilansu / czyszczenie historii — zgoda obu |
| `/anuluj` | rozliczani | przerwij bieżący krok |
| `/uczestnicy` | admin | wybór dwóch osób rozliczanych |
| `/bilans [N]` | admin | pokaż / ustaw bilans początkowy |
| `/odswiez` | admin | odśwież grupy, osoby, zdjęcia z Telegrama |
| `/aktualizuj` | admin, czat prywatny | aktualizacja Brygadzisty i Alpine (rozdz. 8) |
| `/id` | wszyscy | ID czatu i znane osoby |

„Uprawnieni” = dwie osoby rozliczane i admin; reszta grupy jest ignorowana. Komendy w czacie prywatnym obsługuje tylko admin.

**Przepływ wpisu:** typ (razem / sam dla drugiego / solo) → przy „razem”: „dla kogo dziś pracowaliście?” → *(gdy włączono pracowników)* „ilu pracowników?” (`Brak`, `+1`…`+5`, `Jak zwykle: +N`) → budowa → zapis „✅ Zapisane (data): … Bilans: …”. Lista budowy: 5 ostatnio użytych budów właściciela, `🔍 Szukaj budowy`, `➕ Nowa budowa`, `Bez budowy`. Wyszukiwanie po fragmencie nazwy ignoruje wielkość liter i polskie znaki („mlynow” znajdzie „Młynów”), do 8 wyników.

**Cofanie** (`/cofnij`): swój wpis cofa autor; wspólny — każda z dwóch osób; cudzy — admin od razu, osoba rozliczana tylko **za zgodą autora** (przyciski Zgoda / Odmowa).

**Ogłoszenia z panelu:** każda zmiana wpisu w panelu trafia do grupy: „🖥 Panel WWW — dodano / zmieniono / cofnięto / usunięto wpis (data): …” + bilans. Zmiany budów nie są ogłaszane.

**Autonomia:** grupy, osoby, imiona, nazwy grup i zdjęcia bot bierze z Telegrama; odświeża je co 6 godzin i na żądanie (`/odswiez`, przycisk w panelu). Ręcznie podaje się tylko token i wybiera dwie osoby.

---

## 6. Harmonogram dnia

Sprawdzany co 15 s. Dla każdej skonfigurowanej instancji, przy domyślnych 20:00 (T) i dniach pn–pt:

| Moment | Zdarzenie |
|---|---|
| **T** | pytanie „Jak minął dzisiejszy dzień?” z przyciskami typu wpisu (tylko osobom bez wpisu) |
| **T + 1 h** | przypomnienie z ostrzeżeniem o automacie |
| **T + 2 h** | bot dopisuje `solo` ze statusem `auto` (bez wpływu na bilans i statystyki) i informuje grupę |
| **następny dzień, od 8:00** | „Wczoraj nikt nie zgłosił dnia…” + `✏️ Popraw wczorajszy wpis` / `➕ Nowy wpis na dziś` |

Dni ustawowo wolne (14 świąt w Polsce, z Wigilią od 2025) są pomijane, chyba że w instancji włączono „pytaj także w święta”; osobno można zadać własną listę dni wolnych (`days_off`). Wpis wspólny pokrywa obie osoby. Po restarcie usługi bot nadrabia zaległe etapy, każdy tylko raz dziennie. Godzinę T i dni tygodnia ustawia się per instancja w panelu.

---

## 7. Panel WWW i API

`http://brygadzista.local` — jeden plik HTML (`server/web/index.html`, bez zewnętrznych bibliotek). Trzy zakładki:

- **Kalendarz** — wybór instancji, bilans cyklu, uczestnicy z awatarami, kalendarz miesiąca z wpisami, okno dnia (dodawanie/edycja/usuwanie wpisów, w tym pracownicy), karta „Budowy i roboczodni” ze statystykami.
- **Konfiguracja** — token bota, administrator (tylko odczyt), **Grupy i rozliczenia** (grupa, dwie osoby, bilans początkowy, godzina pytania, dni tygodnia, pracownicy włączani osobno dla każdej osoby i domyślne ekipy, święta, dni wolne, próg bilansu, podsumowanie miesięczne), przycisk „Odśwież z Telegramu”, lista rozpoznanych użytkowników.
- **System** — wersja, adres IP, pamięć procesu, czas, stan bota, kod parowania, **aktualizacje programu i Alpine**, kopie dzienne, diagnostyka, **dziennik zmian**, backup ZIP (pobranie i przywracanie), eksport CSV. Panel jest responsywny (telefon: pasek zakładek na całą szerokość, większe pola i przyciski, okna jako arkusz od dołu, przewijane tabele).

Zmiana tokena w panelu zapisuje go w bazie i restartuje usługę (kilka sekund przerwy).

**API HTTP** (bez uwierzytelniania; JSON): `GET /api/state`, `/api/avatar?id=`, `/api/export.csv?group_id=&days=`, `/api/backup.zip`, `/api/audit?group_id=&limit=`, `/api/diag`, `/api/backup/*`; `GET /api/system/update`; `POST /api/system/update/check`, `/api/system/update/apply` (`{target:"app"|"alpine"}`), `/api/system/restart`; `POST /api/refresh`, `/api/config`, `/api/entry`, `/api/entry/delete`, `/api/site`, `/api/site/delete`, `/api/config/restore`, `/api/restore?group_id=`. Wpis: `{group_id, entry:{id?, date, type, actor_id, target_id, status, site_id, new_site, crew, crew_host}}`; naruszenie reguł dnia daje 409 z `{err}`, usunięcie budowy z aktywnymi wpisami też 409. Szczegółowe pola — w rozdz. 8 (Format danych).

---

## 8. Dane, backup, aktualizacje

- **Baza:** SQLite (`/var/lib/brygadzista/brygadzista.db`, czysty Go — bez CGO). Tabela `kv` (konfiguracja JSON, offset Telegrama) i `instances` (jedna instancja = jeden JSON). Format opisany niżej.
- **Awatary:** `/var/lib/brygadzista/avatars/` (`u_<id>.jpg`, `g_<id>.jpg`).
- **Backup z panelu:** *System → Pobierz backup (ZIP)* — `brygadzista_backup_RRRR-MM-DD.zip` z `config.json`, `inst_<gid>.json` i `backup_info.json` (**zawiera token bota**); „Przywróć z ZIP” odtwarza konfigurację i instancje. Dodatkowo **kopia dzienna**: co noc po 03:15 bot zapisuje taki ZIP w `/var/lib/brygadzista/backups/` (katalog: `BRYGADZISTA_BACKUPS`), trzymając domyślnie 60 dni; ustawienia, lista i pobieranie są w panelu (*System → Kopie dzienne*), ręczne uruchomienie też. Błąd kopii kończy się powiadomieniem admina. Kopia nie opuszcza kontenera — pełną ochronę zapewnia snapshot/`vzdump` w Proxmoxie.\n- **Dziennik zmian:** tabela `audit` w SQLite (ostatnie 5000 pozycji; nie wchodzi do ZIP-a). Zapisuje, kto i skąd (panel / Telegram) dodał, zmienił, cofnął lub usunął wpis, rozliczył bilans, wyczyścił historię, zmienił ustawienia instancji, usunął instancję lub przywrócił dane z kopii. Widok: *System → Dziennik zmian*.
- **Diagnostyka i alarmy:** panel (*System → Diagnostyka*) pokazuje ogon logu (bez tokena), rozmiar bazy, wersję schematu, wolne miejsce. Admin dostaje w prywatnym czacie alarmy: niska ilość miejsca na dysku, przywrócenie łączności z Telegramem po przerwie > 10 min, nowe wydanie programu (raz na tag). Dzienniki: `BRYGADZISTA_LOG`.
- **`/aktualizuj`** (tylko admin, tylko czat prywatny): bot sprawdza naraz nowe wydanie Brygadzisty na GitHubie (`aktualizacja programu`, z opisem zmian) i pakiety Alpine (`doas apk update`, `apk list -u`), pokazuje podsumowanie i pyta o zgodę (przyciski „Zainstaluj / Anuluj”). Po zgodzie najpierw instaluje pakiety (`doas apk upgrade --no-progress`), potem nową wersję programu, odsyła wynik i **sam restartuje usługę** (`supervise-daemon` podnosi nową wersję; bot znów odpowiada po kilku sekundach). Polecenia są stałe — żadnych dowolnych komend. To samo, co w panelu: *System → Aktualizacje*.
- **Aktualizacja programu:** `install.sh --update <CTID>` (rozdz. 1).

### Format danych (JSON)

Konfiguracja (`kv["config"]`): `tg_token`, `admin_id`, `privacy_warned`, `users` (id → imię i nazwisko z Telegrama), `groups` (id → tytuł). Instancja (`instances`, JSON `core.Instance`, ten sam układ w `inst_<group_id>.json` w backupie ZIP):

| Pole | Znaczenie |
|---|---|
| `group_id`, `name` | id grupy Telegrama (ujemne), nazwa z Telegrama |
| `u1_id`, `u2_id` | osoby rozliczane |
| `members` | osoby widziane w grupie |
| `active_days_mask` | bit `d` = dzień tygodnia `d` (1=pn … 7=nd); domyślnie pn–pt |
| `prompt_time` | godzina pierwszego pytania (domyślnie `20:00`) |
| `crew_on`, `crew_skip_u1`, `crew_skip_u2`, `crew_def_u1`, `crew_def_u2` | pracownicy: czy bot pyta o nich (`crew_skip_*` wyłącza pytanie dla jednej osoby); domyślne liczby |
| `balance`, `initial_balance`, `cycle_start_date` | bilans, bilans początkowy, początek cyklu |
| `pair_a`, `pair_b` | para, do której należy bieżący bilans (zmiana pary ⇒ nowy cykl) |
| `entries[]`, `sites[]`, `next_site_id`, `seq_counter` | wpisy, budowy |
| `ask_on_holidays`, `days_off` | czy bot pyta także w święta (domyślnie nie); własne dni wolne `RRRR-MM-DD` |\n| `monthly_off`, `last_monthly` | wyłączenie podsumowania miesięcznego (domyślnie włączone); ostatni miesiąc, za który je wysłano |
| `balance_alert`, `alert_sent` | próg bilansu (0 = wyłączony): po przekroczeniu bot ostrzega grupę raz |\n| `reminded_t`, `reminded_t1`, `auto_t2_done`, `yesterday_prompted`, `last_sched_date` | stan harmonogramu dnia |

Wpis (`entries[]`): `id`, `date` (`RRRR-MM-DD`), `time`, `type` (`together`/`alone`/`solo`/`settlement`), `actor_id`, `target_id` (gospodarz / odbiorca), `site_id`, `note` (kopia nazwy budowy), `status` (`active`/`auto`/`cancelled`), `auto_pending`, `crew` (pracownicy wykonawcy lub gościa), `crew_host` (pracownicy gospodarza, tylko statystyki), `delta`. Budowa (`sites[]`): `id`, `name` (≤ 60 znaków), `norm`, `owner_id`, `last_seq`. Przykład wpisu: `{"id":"e_1796917260_1553963002_186","date":"2026-12-14","time":"20:41","type":"together","actor_id":1553963002,"target_id":1784502463,"note":"Budowa Werów","site_id":3,"status":"active","auto_pending":false,"delta":-1}`.

**Zasady zgodności danych:** nowe pola dodawaj z wartością domyślną (brak pola przy odczycie = zero/false — dobieraj nazwy tak, żeby ta wartość była właściwym domyślnym zachowaniem); nie zmieniaj znaczenia ani nazw istniejących pól i wartości; zmiany schematu bazy robi się migracją (`PRAGMA user_version`); wersję formatu ZIP niesie `backup_info.json` (`format`).

---

## 9. Konfiguracja usługi

Plik `/etc/conf.d/brygadzista` w kontenerze (po zmianie: `rc-service brygadzista restart`):

| Zmienna | Domyślnie | Znaczenie |
|---|---|---|
| `BRYGADZISTA_TOKEN` | — | token bota; **tylko wartość początkowa** (gdy baza nie ma tokena), późniejsze zmiany z panelu zapisuje baza |
| `BRYGADZISTA_DB` | `brygadzista.db` (po instalacji: `/var/lib/brygadzista/brygadzista.db`) | ścieżka bazy |
| `BRYGADZISTA_TZ` | `Europe/Warsaw` | strefa czasowa (harmonogram) |
| `BRYGADZISTA_ADDR` | `:8080` (instalator ustawia `:80`) | adres nasłuchu panelu |
| `BRYGADZISTA_WEB` | `/usr/share/brygadzista/index.html` | plik panelu |
| `BRYGADZISTA_AVATARS` | `avatars/` obok bazy | katalog awatarów |
| `BRYGADZISTA_REPO` | `LukZab/Brygadzista` | repozytorium GitHub, z którego panel pobiera wydania |
| `BRYGADZISTA_UPDATE_DIR` | `update/` obok bazy | katalog na pobraną paczkę aktualizacji |
| `BRYGADZISTA_UPDATE_HELPER` | `/usr/local/sbin/brygadzista-update` | skrypt roota instalujący paczkę (przez `doas`) |
| `BRYGADZISTA_PANEL_URL` | `http://brygadzista.local` | adres panelu podawany w tekstach bota |

Log: `/var/log/brygadzista.log` (zerowany przy starcie, gdy przekroczy 5 MB). Wersja programu widoczna w panelu (*System*).

---

## 10. Bezpieczeństwo

- Panel i API **bez logowania** — tylko zaufana sieć lokalna. Token bota jest widoczny w panelu, a backup ZIP go zawiera.
- Bot reaguje wyłącznie na dwie osoby rozliczane i admina danej instancji; w nieznanych grupach tylko `/start` admina; w czatach prywatnych tylko admin.
- Usługa działa jako zwykły użytkownik w kontenerze nieuprzywilejowanym. `doas` pozwala tylko na `apk update` i `apk upgrade --no-progress`.
- Parowanie: kod 6 cyfr, 5 prób. Zgoda dwuosobowa (15 min) dla `/zeruj` i `/wyczysc`.
- Sekretów nie ma w repozytorium — token jest w `/etc/conf.d/brygadzista` (tryb 0640) i w bazie.

---

## 11. Rozwój: struktura, testy, wydania

```
server/
  cmd/brygadzista/    # main: konfiguracja z env, serwer HTTP, bot
  internal/core/      # logika: bilans, reguły dnia, budowy, statystyki, teksty
  internal/bot/       # komendy, przepływ wpisu, harmonogram, raporty, API HTTP (api.go)
  internal/tg/        # klient Telegram Bot API (long-polling), interfejsy
  internal/store/     # SQLite (kv + instances)
  internal/avatars/   # zdjęcia profilowe
  internal/sysupdate/ # aktualizacje Alpine (doas apk …)
  deploy/             # install.sh, make-bundle.sh, usługa OpenRC
server/web/index.html  # panel WWW (jeden plik HTML+CSS+JS)
.github/workflows/release.yml

```

- **Testy:** `cd server && go test ./...` (bot testowany na atrapie API Telegrama i magazynu w pamięci; API HTTP przez `httptest`). `-race` niedostępne bez CGO.
- **Uruchomienie lokalne:** `BRYGADZISTA_TOKEN=<token> BRYGADZISTA_WEB=web/index.html go run ./cmd/brygadzista` w katalogu `server/` (panel na `:8080`).
- **Build dla Alpine:** `GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -o brygadzista ./cmd/brygadzista` (statyczny plik ok. 17 MB). Wersję wstawia `-ldflags "-X main.version=…"`.
- **Wydanie:** `git tag vX.Y.Z && git push origin vX.Y.Z` — GitHub Actions uruchamia testy, buduje paczkę i dołącza ją do wydania; instalator pobiera najnowsze wydanie.
- Edycja `server/web/index.html`: po zmianach sprawdź składnię JS (wyciągnij `<script>` do pliku i `node --check`); plik musi zaczynać się od `<!DOCTYPE html>`.
- Pliki powłoki w `server/deploy` muszą mieć końce linii LF (`.gitattributes`).

---

## 12. Limity i znane ograniczenia

- Instancje: do 20 (slotów w panelu: min. 3); budowy: 60 na instancję; pracownicy: 0–9 na wpis; bilans początkowy −999…999.
- Telegram nie pozwala botowi pobrać pełnej listy członków grupy — osoby poznaje się po aktywności.
- Tylko dwie osoby rozliczane na grupę; para zmienia się nowym cyklem.
- Instalator i usługa działają na produkcyjnym Proxmoxie; `avahi` (adres `.local`) zależy od multicastu w sieci i bywa niedostępny — wtedy używaj adresu IP.
- Jeden token bota obsługuje jedną instancję usługi naraz.

---

## 13. Historia wersji

### 2.1.1\nPytanie o pracowników włączane osobno dla każdej osoby; wyraźniejsze pola wyboru w panelu.\n\n### 2.2.0\nPodsumowanie miesięczne w grupie (`/podsumowanie`), dziennik zmian (panel i Telegram, migracja schematu do wersji 2), responsywny panel na telefon.\n\n### 2.1.0\nUsunięcie ESP32 z repozytorium, migracje schematu (`PRAGMA user_version`), kopie dzienne ZIP, diagnostyka i alarmy admina, powiadomienie o nowym wydaniu, święta i dni wolne, próg bilansu, wpisy z datą wstecz w bocie (do 7 dni), walidacja daty względem ostatniego rozliczenia (bot i panel), przyciski „Dla: …”.\n\n### 2.0.0 (serwerowa)
Przepisanie na Go: bot, harmonogram, SQLite, panel WWW, awatary, instalator LXC/Alpine z mDNS, aktualizacje programu i Alpine z panelu i bota, teksty „A dla B”, pracownicy osób rozliczanych. Bez importu danych z ESP32.

### Wersje ESP32 (1.0.0, 1.1.0)
Firmware na mikrokontroler, wycofany; patrz tag `esp32-final`.
