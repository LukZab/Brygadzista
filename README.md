# Brygadzista — rachmistrz dniówek (wersja serwerowa)

Bot Telegrama w **Go**, działający jako jedna statyczna binarka w kontenerze **LXC z Alpine Linux** na Proxmoxie. Zapisuje w dzienniku, kto i gdzie pracował, rozlicza *dni robocze* między **dwiema osobami** w każdej grupie Telegrama, pilnuje codziennego wpisu, liczy statystyki dni roboczych na budowach i ma lokalny panel WWW z kalendarzem. Dane trzyma w SQLite.

Projekt powstał najpierw jako firmware na ESP32; tamta wersja została wycofana (ostatni stan: tag `esp32-final`, wersje 1.0.0 i 1.1.0 w historii git). Dane z ESP32 nie są importowane.

> **Status:** bot nie ma jeszcze użytkowników ani trwających rozliczeń — **zgodność wstecz formatu danych nie jest na razie wymagana** (rozdz. 8); po zmianie modelu można zacząć od nowej bazy. Panel WWW działa **bez hasła, tylko w sieci lokalnej** — nie wystawiaj go do internetu.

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

(`<CTID>` — numer kontenera z `pct list`.) Ta sama komenda działa zawsze, gdy panel jest niedostępny. Konkretna wersja (np. powrót do poprzedniej): `BRYGADZISTA_VERSION=v2.0.0 bash -c "$(curl …)" _ --update <CTID>`; powrót do starszej wersji jest bezpieczny tylko, gdy nie zmienił się format danych — w razie wątpliwości `pct rollback <CTID> przed-aktualizacja`. Dane z nowszych wersji wczytują się automatycznie (migracje schematu bazy uruchamiają się przy starcie); zgodność wsteczna formatu danych nie jest gwarantowana (rozdz. 8), więc przed cofnięciem wersji zrób kopię.

**Ręcznie w kontenerze** (gdy nic innego nie działa): `pct exec <CTID> -- sh -c 'apk update && apk upgrade'`, restart usługi: `pct exec <CTID> -- rc-service brygadzista restart`. Log: `pct exec <CTID> -- tail -n 30 /var/log/brygadzista.log`.

**Kto publikuje wydania:** po wypchnięciu tagu `vX.Y.Z` GitHub Actions buduje paczkę (z plikiem sum `.sha256`) i tworzy wydanie (rozdz. 11). Zwykłe `git push` bez tagu nie zmienia tego, co instaluje i aktualizuje panel.


---

## 2. Pierwsze uruchomienie

1. **Parowanie administratora.** Napisz do bota **prywatnie**: `/start 123456` (kod z końca instalacji, z zakładki *System* w panelu albo z logu `/var/log/brygadzista.log`). Po 5 nieudanych próbach parowanie blokuje się do restartu usługi.
2. **Dodaj bota do grupy** z osobami, które się rozliczają, i napisz tam `/start` (adopcja grupy przez admina). Grupa pojawi się w panelu.
3. Niech obie osoby napiszą w grupie cokolwiek (np. `/id`) — bot pozna ich imiona i nazwiska.
4. Admin oznacza jedną osobę (praca bez rozliczania) albo dwie (z rozliczaniem): komendą `/wybierz_osoby` w grupie (przycisk „Gotowe” po pierwszej osobie) albo w panelu (*Konfiguracja → Grupy i rozliczenia*).
5. Gotowe — od tej chwili bot pyta o dzień o ustawionej godzinie (domyślnie 20:00, pn–pt).
6. Opcjonalnie: bilans początkowy (`/bilans_poczatkowy N` lub panel) i **pracownicy** (włącz `crew_on` w karcie instancji).

> **Tryb prywatności bota** (domyślnie włączony w BotFather): w grupie bot widzi tylko komendy, odpowiedzi na swoje wiadomości i przyciski. Wolny tekst (np. nazwa nowej budowy) musi być **odpowiedzią** na wiadomość bota. Chcesz pisać zwykłym tekstem: @BotFather → `/setprivacy` → *Disable*, potem usuń bota z grupy i dodaj ponownie. Bot ostrzeże o tym admina raz.

---

## 3. Idea i pojęcia

- **Instancja** — jedna grupa Telegrama z jedną parą rozliczanych osób (do 20 instancji). Nazwa instancji = nazwa grupy.
- **Oznaczone osoby** — jedna albo dwie (`u1`, `u2`; jedyna osoba jest zawsze `u1`). Dodają wpisy i są pytane o dzień; inni członkowie grupy są ignorowani (poza planem dni i notatnikiem). **Jedna osoba**: wpisy, budowy, statystyki, eksport, wieczorne pytanie, plan dni i notatnik działają bez rozliczania. **Dwie osoby** (osoby rozliczane): dodatkowo bilans, rozliczanie, „Razem”, „Sam, dla …” i wspólna budowa.
- **Administrator** — jedna osoba na całą usługę: dodaje bota do grup, wybiera osoby, ustawia bilans początkowy, może cofać wszystko, aktualizuje system.
- **Bilans** — dni, które jedna osoba ma do odpracowania dla drugiej. Konwencja: **bilans > 0 ⇒ u1 ma do odpracowania dni dla u2**, bilans < 0 ⇒ odwrotnie. Wyświetlany jako „2 dni do odpracowania — A dla B”.
- **Budowa** — nazwa miejsca pracy przypisana do osoby; wybiera się ją przy wpisie, służy do statystyk.
- **Wspólna budowa** — budowa należąca do obu osób naraz (wspólne zlecenie pary). Widzą ją obie osoby, a praca na niej **nigdy nie tworzy długu** — liczy się tylko do statystyk (ile dni roboczych włożyła każda osoba).
- **Cykl** — okres od ostatniego zera bilansu (rozliczenia).
- **Pracownicy** — osoba może mieć ze sobą pracowników; ich dni liczą się do bilansu jak dni tej osoby.

Teksty nie odmieniają imion, więc mają postać „A dla B”, „razem, dla B”, „Dni robocze: 3 (A: 2, B: 1)”. Liczby są odmieniane („1 dzień”, „2 dni”).

---

## 4. Zasady rozliczania

**Typy wpisów** (związane z konkretnymi osobami, nie ze slotami u1/u2):

| Typ | Znaczenie | Wpływ na bilans |
|---|---|---|
| `together` | obie osoby pracowały razem **u gospodarza** | gospodarz = u1 ⇒ **+(1 + pracownicy gościa)**, gospodarz = u2 ⇒ **−(1 + …)** |
| `alone` | jedna osoba sama pracowała **dla** drugiej | odbiorca = u1 ⇒ **+(1 + pracownicy)**, odbiorca = u2 ⇒ **−(1 + …)** |
| `solo` | każdy osobno u siebie (albo jedna osoba na wspólnej budowie) | 0 |
| `joint` | obie osoby razem na **wspólnej budowie** (`target_id` = 0) | 0 |
| `settlement` | rozliczenie — zeruje bilans, otwiera nowy cykl | reset do 0 |
| `partial` | rozliczenie częściowe: dłużnik (`actor_id`) rozlicza `days` dni dla `target_id` | dłużnik = u1 ⇒ **−days**, dłużnik = u2 ⇒ **+days** |

Przykład: „user1 + 1 pracownik” pracuje dla user2 ⇒ 2 dni robocze ⇒ bilans −2. Przy `together` do bilansu liczą się pracownicy gościa; ekipa gospodarza (pracuje u siebie) wchodzi tylko do statystyk. Przy `joint` pracownicy obu osób (`crew` — autora wpisu, `crew_host` — drugiej osoby) liczą się tylko do statystyk.

- Bilans jest **przeliczany od zera** po każdej zmianie: start od bilansu początkowego, potem wpisy po kolei; 
- **Jedna oznaczona osoba**: bilans nie jest liczony (wpisy `together`/`alone`/`joint`, `/bilans`, `/rozlicz`, `/bilans_poczatkowy` i panelowe rozliczenia są wyłączone); wpisy solo, budowy, statystyki i harmonogram działają. `/usun_historie` wymaga zgody tej jednej osoby.
- **Zmiana pary osób** automatycznie dopisuje rozliczenie („Zmiana osób rozliczanych — nowy cykl”). Sama zamiana kolejności u1/u2 nie zeruje bilansu.
- **Reguły dnia** (bot i panel działają tak samo, panel dostaje HTTP 409): wpis wspólny (`together` i `joint`) wyklucza inne wpisy tego dnia i pokrywa obie osoby w harmonogramie; każda osoba ma najwyżej jeden wpis dziennie; dozwolone zestawy: wspólny, solo+solo, solo + „sam dla drugiego”. Wpisy automatyczne nie liczą się do konfliktów.
- `/rozlicz` (na 0 albo X dni) i `/usun_historie` wymagają **zgody obu osób** (15 minut): druga osoba klika „✅ Zgoda” albo wpisuje tę samą komendę.
- Statystyki: dni robocze = `together` i `joint` 2 + pracownicy obu osób, `alone`/`solo` 1 + pracownicy. Nie liczą się wpisy automatyczne, rozliczenia (pełne i częściowe) i wpisy **bez budowy**.

---

## 5. Bot Telegrama

**Klawiatura pod polem wpisywania** jest płaska (od 2.17.0 bez podmenu) i zmienia się tylko z liczbą oznaczonych osób. Dwie osoby: `➕ Dodaj wpis` · `📊 Bilans` / `🏗 Budowy` · `📍 Nawiguj do budowy` / `📅 Zaplanuj dzień` · `📋 Pokaż plan dni` / `➕ Dodaj notatkę` · `🗒 Pokaż notatki` / `⋯ Więcej`; jedna osoba — bez Bilansu; bez oznaczonych osób — plan dni, notatki i „⋯ Więcej”. Przyciski od razu wykonują czynność albo zadają jedno pytanie inline, które zawsze ma „Anuluj” (albo „✖ Zamknij” pod wynikiem) i po kliknięciu znika z czatu. Naciśnięcia przycisków bot kasuje (w grupie musi mieć prawo usuwania wiadomości).

| Przycisk | Co otwiera (wiadomość inline) |
|---|---|
| ➕ Dodaj wpis | rodzaj wpisu · 📅 Inna data (tylko tu; wieczorne przypomnienie dotyczy wyłącznie dziś, więc jej nie ma) · 🚫 Dzień wolny (na dziś, a po „Inna data” także na wybrany dzień wstecz) |
| 📊 Bilans | stan bilansu · 💸 Rozlicz dni · 0️⃣ Wyzeruj bilans |
| 🏗 Budowy | 📋 Pokaż listę budów · ➕ Dodaj budowę · ✏️ Edytuj adres budowy |
| ⋯ Więcej | 📈 Statystyki (okres, 📄 eksport) · 🕘 Pokaż ostatni wpis · ↩️ Cofnij ostatni wpis · 🧹 Usuń historię grupy · ❓ Pomoc |

**Czat prywatny administratora** ma własną klawiaturę: `🛠 Administracja` · `❓ Pomoc` (wysyłaną przy `/start`, `/pomoc` i `/menu`). `🛠 Administracja` otwiera podmenu (klawiatura pod polem, `⬅️ Wróć`): 📋 Przegląd grup · 🔄 Odśwież dane · ⬆️ Aktualizuj · 🆔 Moje ID; `❓ Pomoc` pokazuje przegląd grup i listę komend czatu prywatnego. Wybór osób i bilans początkowy ustawia się w grupie (komendy z tabeli niżej) albo w panelu.

**Komendy** (kolejność jak w menu „/” Telegrama i w `/pomoc`; jedna tabela `commandTable` w `server/internal/bot/menu.go` jest źródłem menu, pomocy i tej listy — test pilnuje, żeby README wymieniało każdą komendę):

| Grupa | Komenda | Kto | Działanie |
|---|---|---|---|
| Bilans | `/bilans` | uprawnieni | bilans, kto komu, początek cyklu |
| Bilans | `/rozlicz [X]` | rozliczani | bez liczby: pytanie „Rozliczyć bilans na 0?”, po potwierdzeniu — rozliczenie (zeruje bilans, nowy cykl); z liczbą X: rozliczenie częściowe X dni (1…\|bilans\|). Zawsze za zgodą obu osób |
| Wpisy | `/nowy_wpis` | rozliczani | dodaj wpis za dziś: „👥 Razem”, „🔧 Sam, dla …” (potem „👤 Siebie (solo)” albo imię drugiej osoby) albo „🤝 Wspólna budowa” (potem „kto był”: jedna z osób albo „👥 Obaj”; lista pokazuje tylko budowy wspólne, bilans się nie zmienia); przycisk „📅 Inna data” pozwala dopisać wpis do 7 dni wstecz (nie wcześniej niż data ostatniego rozliczenia, nigdy w przyszłość; obowiązuje reguła „jeden wpis na osobę dziennie”) |
| Wpisy | `/ostatni_wpis` | uprawnieni | ostatni wpis |
| Wpisy | `/cofnij_wpis` | uprawnieni | cofnięcie ostatniego wpisu |
| Wpisy | `/zaplanuj_dzien` | rozliczani | wydarzenie wpisane z wyprzedzeniem (do ok. 4 lat naprzód; działa także w grupie bez wybranej pary — plan dni i jego przypomnienia nie zależą od wyboru osób rozliczanych): data (przycisk najbliższych dni albo wpisana: `18.12`, `18.12.2026`, `2026-12-18`) → nazwa → *(gdy są budowy)* opcjonalna budowa. Bot pyta, czyj to dzień (ja, dowolna znana osoba albo wszyscy), a przypomnienie mówi, kogo dotyczy. Przypomina w grupie **3 dni robocze** i **1 dzień (kalendarzowy)** przed, o godzinie wieczornego pytania; przypomnienie „1 dzień przed” wychodzi też w dzień wolny (np. w niedzielę przed poniedziałkowym wydarzeniem). Dni robocze liczy serwer tak jak pytanie dzienne: dni tygodnia instancji, święta ustawowe i własne dni wolne. W dniu wydarzenia pytanie wieczorne dopisuje „Dziś w planie” |
| Wpisy | `/plan_dni` | uprawnieni | nadchodzące wydarzenia z przyciskiem 🗑 (usuwa wydarzenie); to samo jest w panelu |
| Wpisy | `/usun_historie` | rozliczani | usunięcie całej historii — zgoda obu |
| Statystyki | `/statystyki [okres]` | uprawnieni | bieżący tydzień (od poniedziałku), miesiąc, kwartał lub rok, albo `/statystyki X` — ostatnie X dni: podział wpisów (razem / sam / solo), zmiana bilansu i dni robocze na budowach. Bez argumentu — przyciski okresu. Podsumowanie poprzedniego miesiąca bot nadal wysyła sam 1. dnia miesiąca od 9:00 (wyłączane per instancja) |
| Statystyki | `/eksport_wpisow [dni] [txt]` | uprawnieni | czytelne zestawienie: CSV do Excela (`;`, BOM, polskie nagłówki: data, dzień tygodnia, rodzaj, kto, dla kogo, budowa, pracownicy, zmiana i bilans po wpisie) albo `txt` do czytania |
| Budowy | `/lista_budow` | uprawnieni (także spoza pary) | lista budów: 🤝 wspólne i prywatne każdej osoby, (same nazwy; nawigacja: `/nawiguj`) |
| Budowy | `/nowa_budowa` | rozliczani | dodanie budowy; po nazwie pytanie „👤 Moja” albo „🤝 Wspólna” |
| Budowy | `/nawiguj` | uprawnieni (także spoza pary) | przyciski z linkami Google Maps do budów z adresem; przycisk „📍 Nawiguj do budowy” w menu Budowy |
| Budowy | `/edytuj_adres` | właściciel budowy | adres budowy (tekst, współrzędne, link Google Maps lub wysłana lokalizacja; „-” usuwa) → bot dołącza link do nawigacji w Google Maps |
| Budowy | `/nowa_notatka` | uprawnieni (także spoza pary) | notatka do budowy: wybór budowy (lub „Bez budowy”) → treść (do 1000 znaków) |
| Budowy | `/notatnik` | uprawnieni (także spoza pary) | notatki wybranej budowy (lub wszystkich), po 6 na stronę; przyciski: ✅ wykonano (ponowne kliknięcie cofa), ✏️ edytuj, 🗑 usuń (z potwierdzeniem) |
| Pomoc | `/pomoc` | uprawnieni | opis i lista komend (też `/start` w znanej grupie) |
| Pomoc | `/menu` | uprawnieni | klawiatura pod polem wpisywania |
| Pomoc | `/anuluj` | rozliczani | przerwij bieżący krok (w każdej części menu) |
| Pomoc | `/id` | wszyscy | ID czatu i znane osoby |
| Administracja | `/wybierz_osoby` | admin | oznaczenie jednej albo dwóch osób |
| Administracja | `/bilans_poczatkowy [N]` | admin | pokaż / ustaw bilans początkowy |
| Administracja | `/wyczysc_czat` | admin | po potwierdzeniu kasuje z czatu grupy wiadomości wysłane przez bota (zapamiętane ostatnie 3000; Telegram może nie pozwolić usunąć starszych niż 48 h; w panelu: „Wyczyść czat”) |
| Administracja | `/odswiez_dane` | admin | odśwież grupy, osoby, zdjęcia z Telegrama (w grupie i prywatnie) |
| Administracja | `/przeglad_grup` | admin, czat prywatny | przegląd wszystkich grup i bilansów (`/pomoc` prywatnie dodaje listę komend) |
| Administracja | `/aktualizuj` | admin, czat prywatny | aktualizacja Brygadzisty i Alpine (rozdz. 8) |

`/start`: w nowej grupie adopcja (admin), w znanej pomoc + menu, prywatnie `/start KOD` paruje admina.

**Menu „/” Telegrama** jest ustawiane przy starcie usługi, po sparowaniu admina i po dodaniu grupy, osobno dla zakresów: wszystkie grupy (komendy bez Administracji), administrator w każdej znanej grupie (`chat_member` — komplet), czat prywatny administratora (Administracja z czatu prywatnego + `/pomoc`, `/menu`, `/id`). Komendy administracji widzi więc tylko administrator.

**Menu dopasowane do użytkownika:** każdy widzi w menu „/” i na klawiaturze tylko to, z czego może skorzystać. Osoba spoza pary w grupie (bot ją ignoruje) widzi tylko `/id`, `/anuluj`, planowanie dnia (`/zaplanuj_dzien`, `/plan_dni` — każda osoba w grupie może zaplanować wydarzenie i je usunąć) oraz notatnik (`/nowa_notatka`, `/notatnik`); osoby rozliczane — komendy grupy; administrator — komplet z Administracją. Dopóki administrator nie wybierze pary osób, komendy wymagające pary (bilans, wpisy, statystyki, budowy…) są w menu ukryte, a klawiatura pod polem wpisywania ma tylko `📅 Plan dni`, `🗒 Notatnik` i `❓ Pomoc`. `/rozlicz` oraz przyciski „Rozlicz” i „Wyzeruj” są ukryte, gdy bilans wynosi 0 (menu odświeża się samo, gdy bilans przechodzi przez zero). Po wyborze pary menu i klawiatura rozszerzają się same.

„Uprawnieni” = dwie osoby rozliczane i admin; reszta grupy jest ignorowana. Komendy w czacie prywatnym obsługuje tylko admin.

**Przepływ wpisu:** typ (`👥 Razem` / `🔧 Sam, dla …`) → przy „Sam, dla …”: `👤 Siebie (solo)` albo imię drugiej osoby (sam dla drugiego) → przy „razem”: „dla kogo dziś pracowaliście?” → *(gdy włączono pracowników)* „ilu pracowników?” (`Brak`, `+1`…`+5`, `Jak zwykle: +N`) → budowa → zapis „✅ Zapisane (data): … Bilans: …”. Lista budowy: 5 ostatnio użytych budów właściciela, `🔍 Szukaj budowy`, `➕ Nowa budowa`, `Bez budowy`. Wyszukiwanie po fragmencie nazwy ignoruje wielkość liter i polskie znaki („mlynow” znajdzie „Młynów”), do 8 wyników.

**Cofanie** (`/cofnij_wpis`): swój wpis cofa autor; wspólny — każda z dwóch osób; cudzy — admin od razu, osoba rozliczana tylko **za zgodą autora** (przyciski Zgoda / Odmowa).

**Notatnik:** notatki przypięte do budowy (albo „Bez budowy”); do budowy dodaje je i zmienia tylko jej właściciel (widzą wszyscy w grupie, gdzie budowa jest widoczna), a notatki bez budowy należą do autora i widzi je tylko on; notatki idą za budowami i osobami między grupami (ślad w dzienniku zmian: kto i co). Notatka ma autora, datę, znacznik „(edytowano)” i oznaczenie „wykonano” (✅, tekst skreślony; wykonane są na liście po niewykonanych). Limity: 1000 znaków na notatkę, 500 notatek na budowę albo autora, bez automatycznego czyszczenia. Notatki nie wpływają na bilans ani statystyki i niczego nie przypominają. Usunięcie budowy przenosi jej notatki do „Bez budowy” z nazwą budowy na początku treści; „Usuń historię grupy” nie kasuje notatek. Zapis z panelu jest ogłaszany w grupie jednym wierszem, notatka z bota ma tylko potwierdzenie dla piszącego. Panel: karta „🗒 Notatnik” w zakładce Budowy (filtr budowy i „Niewykonane”, zielony ptaszek, edycja, usuwanie, „➕ Nowa notatka”) oraz licznik 🗒 przy budowie; API: `POST /api/note`, `/api/note/done`, `/api/note/delete`, notatki są w `GET /api/state`. Zdjęcia przy notatkach: opcja rozwoju.

**Plan dni:** wydarzenie widzą wszyscy w grupie (dodać lub usunąć może każda osoba w grupie, także spoza pary — w bocie i w panelu). Przypomnienie jest wysyłane raz (flagi `remind3_sent` / `remind1_sent` przeżywają restart); gdy termin jest za blisko, wychodzą tylko te przypomnienia, których pora jeszcze nie minęła, a bot mówi przy dodaniu, kiedy przyjdą. Zmiana daty w panelu przelicza przypomnienia. Wydarzenia nie wpływają na bilans ani statystyki; wydarzenia starsze niż 30 dni po terminie są usuwane. Powtarzanie wydarzeń: opcja rozbudowy na później.

**Ogłoszenia z panelu:** każda zmiana wpisu w panelu trafia do grupy: „🖥 Panel WWW — dodano / zmieniono / usunięto wpis (data): …” + bilans. Zmiany budów nie są ogłaszane. Wydarzenia z planu dni są ogłaszane („🖥 Panel WWW — zaplanowano / zmieniono / usunięto …”).

**Autonomia:** grupy, osoby, imiona, nazwy grup i zdjęcia bot bierze z Telegrama; odświeża je co 6 godzin i na żądanie (`/odswiez_dane`, przycisk w panelu). Ręcznie podaje się tylko token i wybiera dwie osoby.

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

- **Kalendarz** — wybór instancji, bilans cyklu, uczestnicy z awatarami, kalendarz miesiąca z wpisami, okno dnia (dodawanie/edycja/usuwanie wpisów, w tym pracownicy), wydarzenia („📅 Wydarzenie” w oknie „Nowy wpis”, obok „📝 Wpis pracy”: data, nazwa, „Kogo dotyczy?” — dowolna osoba z grupy albo wszyscy — i opcjonalna budowa; podgląd „Przypomnę: …” liczony na serwerze) widoczne w kalendarzu i w oknie dnia jak wpisy, z edycją i usuwaniem, karta „Budowy i dni robocze”: budowy w trzech kolumnach (osoba 1, osoba 2, 🤝 Wspólne), przenoszone między nimi listą „Przenieś do”, oraz statystyki. Panel używa tych samych pojęć co bot: przyciski „➕ Nowy wpis” i „📄 Eksport wpisów (CSV)”; rodzaj wpisu „👥 Razem” (dla kogo), „🔧 Sam, dla …” (👤 siebie, czyli solo, albo druga osoba), „🤝 Wspólna budowa” (kto był: obaj albo jedna osoba; tylko budowy wspólne), a także „⚖️ Rozlicz na 0” i „💸 Rozlicz X dni” (X od 1 do |bilans|; odrabia osoba z długiem, strony ustawia serwer). Pozostałe czynności bota też są w panelu: rodzaj wpisu „🚫 Dzień wolny” w oknie „Nowy wpis” (osoba i data; bez budowy, jak odpowiedź „Dzień wolny” na pytanie wieczorne w bocie), „🧹 Usuń historię” (jak `/usun_historie`, z potwierdzeniem; w panelu bez zgody drugiej osoby, ogłaszane w grupie i w dzienniku zmian); ostatni wpis i cofnięcie (usunięcie wpisu) to lista wpisów dnia ze statusem będącym źródłem wpisu (webui, telegram, automat), wybór osób, bilans początkowy, odświeżanie danych i aktualizacje są w Konfiguracji i Systemie. Statystyki: tydzień (od poniedziałku), miesiąc, kwartał, rok, ostatnie X dni albo cały okres — jak `/statystyki`. Rozliczenia z panelu nie wymagają zgody drugiej osoby (panel działa tylko w sieci lokalnej), ale są ogłaszane w grupie.
- **Konfiguracja** — token bota, administrator (tylko odczyt), **Grupy i rozliczenia** (grupa, lista wszystkich znanych osób grupy z oznaczeniem najwyżej dwóch, bilans początkowy, godzina pytania, dni tygodnia, pracownicy włączani osobno dla każdej osoby i domyślne ekipy, święta, dni wolne, próg bilansu, podsumowanie miesięczne), przycisk „Odśwież z Telegramu”, lista rozpoznanych użytkowników.
- **System** — wersja, adres IP, pamięć procesu, czas, stan bota, kod parowania, **aktualizacje programu i Alpine**, kopie dzienne, diagnostyka, **dziennik zmian**, backup ZIP (pobranie i przywracanie), eksport CSV. Panel jest responsywny (telefon: pasek zakładek na całą szerokość, większe pola i przyciski, okna jako arkusz od dołu, przewijane tabele).

Panel nie wyświetla zapisanego tokena (pokazuje tylko końcówkę, np. `••••ab12`); pole zostaw puste, aby go nie zmieniać. Zmiana tokena w panelu zapisuje go w bazie i restartuje usługę (kilka sekund przerwy).

**API HTTP** (bez uwierzytelniania; JSON): `GET /api/state`, `/api/avatar?id=`, `/api/export.csv?group_id=&days=`, `/api/backup.zip`, `/api/audit?group_id=&limit=`, `/api/diag`, `/api/backup/*`; `GET /api/system/update`; `POST /api/system/update/check`, `/api/system/update/apply` (`{target:"app"|"alpine"}`), `/api/system/restart`; `POST /api/refresh`, `/api/config`, `/api/event` (`{group_id, id?, date, title, site_id?, person_id?}`), `/api/event/delete`, `/api/history/clear`, `/api/day/skip` (`{group_id}`), `GET /api/event/preview?group_id=&date=` (daty przypomnień), `/api/entry`, `/api/entry/delete`, `/api/site`, `/api/site/delete`, `/api/config/restore`, `/api/restore?group_id=`. Wpis: `{group_id, entry:{id?, date, type, actor_id, target_id, status, site_id, new_site, new_site_shared, crew, crew_host}}`; naruszenie reguł dnia daje 409 z `{err}`, usunięcie budowy z aktywnymi wpisami też 409, wpis `joint` bez budowy wspólnej też 409. Budowa: `POST /api/site {group_id, id?, name, owner_id, shared?}` — nowa (prywatna osoby `owner_id` albo wspólna), zmiana nazwy albo przeniesienie (`shared` + `owner_id`); wspólna budowa z wpisami `joint` nie wraca do prywatnych (409). Szczegółowe pola — w rozdz. 8 (Format danych).

---

## 8. Dane, backup, aktualizacje

- **Baza:** SQLite (`/var/lib/brygadzista/brygadzista.db`, czysty Go — bez CGO). Tabela `kv` (konfiguracja JSON, offset Telegrama) i `instances` (jedna instancja = jeden JSON). Format opisany niżej.
- **Awatary:** `/var/lib/brygadzista/avatars/` (`u_<id>.jpg`, `g_<id>.jpg`).
- **Backup z panelu:** *System → Kopie zapasowe → Pobierz kopię (ZIP)* — `brygadzista_backup_RRRR-MM-DD.zip` z `config.json`, `inst_<gid>.json` i `backup_info.json` (**zawiera token bota**); „Przywróć z ZIP” odtwarza konfigurację i instancje. Dodatkowo **kopia dzienna**: co noc po 03:15 bot zapisuje taki ZIP w `/var/lib/brygadzista/backups/` (katalog: `BRYGADZISTA_BACKUPS`), trzymając domyślnie 60 dni; ustawienia, lista i pobieranie są w panelu (*System → Kopie zapasowe*), ręczne uruchomienie też. Błąd kopii kończy się powiadomieniem admina. Kopia nie opuszcza kontenera — pełną ochronę zapewnia snapshot/`vzdump` w Proxmoxie.
- **Dziennik zmian:** tabela `audit` w SQLite (ostatnie 5000 pozycji; nie wchodzi do ZIP-a). Zapisuje, kto i skąd (panel / Telegram) dodał, zmienił, cofnął lub usunął wpis, rozliczył bilans, wyczyścił historię, zmienił ustawienia instancji, usunął instancję lub przywrócił dane z kopii. Widok: *System → Dziennik zmian* (okno z przewijaniem, filtry, „Wczytaj starsze”, eksport CSV/TXT). Wpisy „ustawienia” pokazują tylko różnice, np. „Godzina pytania: 18:30 → 17:30”.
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
| `entries[]`, `seq_counter` | wpisy (numery budów `site_id` wskazują rejestr budów, nie grupę) |
| klucz `registry` (tabela `kv`) | **rejestr budów i notatek** wspólny dla wszystkich grup: `sites[]` `{id, name, norm, owner, shared, pair, seq}`, `notes[]`, `next_site_id`, `next_note_id`, `seq`. Budowa prywatna należy do osoby (`owner`), wspólna do pary (`pair` = numery obu osób „mniejszy_większy”), więc idą za nimi do każdej grupy |
| `events[]`, `next_event_id` | plan dni: wydarzenia `{id, date, title, site_id, created_by (kogo dotyczy; 0 = wszyscy), remind3_sent, remind1_sent}` |
| `ask_on_holidays`, `days_off` | czy bot pyta także w święta (domyślnie nie); własne dni wolne `RRRR-MM-DD` |
| `monthly_off`, `last_monthly` | wyłączenie podsumowania miesięcznego (domyślnie włączone); ostatni miesiąc, za który je wysłano |
| `balance_alert`, `alert_sent` | próg bilansu (0 = wyłączony): po przekroczeniu bot ostrzega grupę raz |
| `reminded_t`, `reminded_t1`, `auto_t2_done`, `yesterday_prompted`, `last_sched_date` | stan harmonogramu dnia |

Wpis (`entries[]`): `id`, `date` (`RRRR-MM-DD`), `time`, `type` (`together`/`alone`/`solo`/`joint`/`settlement`/`partial`), `actor_id`, `target_id` (gospodarz / odbiorca; przy `partial` dłużnik / wierzyciel), `site_id`, `note` (kopia nazwy budowy), `status` (`active`/`auto`/`cancelled`), `auto_pending`, `crew` (pracownicy wykonawcy, gościa albo — przy `joint` — autora), `crew_host` (pracownicy gospodarza albo — przy `joint` — drugiej osoby; tylko statystyki), `delta`, `days` (tylko `partial`: liczba rozliczonych dni). Budowa (`sites[]`): `id`, `name` (≤ 60 znaków), `norm`, `owner` (właściciel; przy wspólnej — kto ją założył), `shared` (budowa wspólna), `seq` (ostatnie użycie). Przykład wpisu: `{"id":"e_1796917260_1553963002_186","date":"2026-12-14","time":"20:41","type":"together","actor_id":1553963002,"target_id":1784502463,"note":"Budowa Werów","site_id":3,"status":"active","auto_pending":false,"delta":-1}`.

**Zasady zgodności danych:** dopóki bot nie ma użytkowników, zgodność wstecz nie jest wymagana — model danych można zmieniać, a po zmianie zacząć od nowej bazy. Gdy pojawią się trwające rozliczenia: nowe pola dodawaj z wartością domyślną (brak pola przy odczycie = zero/false — dobieraj nazwy tak, żeby ta wartość była właściwym domyślnym zachowaniem); nie zmieniaj znaczenia ani nazw istniejących pól i wartości; zmiany schematu bazy robi się migracją (`PRAGMA user_version`); wersję formatu ZIP niesie `backup_info.json` (`format`).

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
- Parowanie: kod 6 cyfr, 5 prób. Zgoda dwuosobowa (15 min) dla `/rozlicz` i `/usun_historie`.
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
server/web/index.html  # panel WWW (jeden plik HTML+CSS+JS, wdrażany jako pojedynczy plik)
server/web/src/        # źródła panelu: index.html, app.css, app.js; złożenie: `cd server && go run ./cmd/buildpanel` (test pilnuje zgodności)
.github/workflows/release.yml

```

- **Testy:** `cd server && go test -race ./...` (bot testowany na atrapie API Telegrama i magazynu w pamięci; API HTTP i klient Telegrama przez `httptest`; benchmarki: `go test ./internal/store ./internal/bot -run x -bench .`). CI (`.github/workflows/ci.yml`) na każdym PR sprawdza `gofmt`, `go vet` i `go test -race` oraz wypisuje pokrycie testami.
- **Uruchomienie lokalne:** `BRYGADZISTA_TOKEN=<token> BRYGADZISTA_WEB=web/index.html go run ./cmd/brygadzista` w katalogu `server/` (panel na `:8080`).
- **Build dla Alpine:** `GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -o brygadzista ./cmd/brygadzista` (statyczny plik ok. 17 MB). Wersję wstawia `-ldflags "-X main.version=…"`.
- **Wydanie:** dopisz wpis „### X.Y.Z” w historii wersji (rozdz. 13), zmerguj PR do `main`, potem `git tag vX.Y.Z && git push origin vX.Y.Z` — GitHub Actions uruchamia testy, buduje paczkę i dołącza ją do wydania; instalator i panel pobierają najnowsze wydanie. Tag trzeba wypchnąć z komputera z dostępem do repozytorium (sesja w chmurze nie może wypychać tagów).
- Edycja panelu: zmieniaj pliki w `server/web/src/`, potem `cd server && go run ./cmd/buildpanel` (składa `web/index.html`; test `TestPanelUpToDate` w CI pilnuje, by plik był aktualny). Sprawdź składnię JS (`node --check web/src/app.js`).
- **Ochrona panelu:** brak hasła (panel tylko w LAN); żądania POST z innym nagłówkiem `Origin` niż adres panelu są odrzucane (HTTP 403), co chroni przed wysłaniem formularza z cudzej strony otwartej w przeglądarce.
- Pliki powłoki w `server/deploy` muszą mieć końce linii LF (`.gitattributes`).

---

## 12. Limity i znane ograniczenia

- Instancje: do 20 (slotów w panelu: min. 3); budowy: 60 na instancję; pracownicy: 0–9 na wpis; bilans początkowy −999…999.
- Telegram nie pozwala botowi pobrać pełnej listy członków grupy — osoby poznaje się po aktywności.
- Najwyżej dwie oznaczone osoby na grupę; zmiana pary zmienia się nowym cyklem. Przy jednej osobie bilans jest ukryty (dane pary zostają i wracają po ponownym oznaczeniu tej samej pary bez nowego cyklu).
- Instalator i usługa działają na produkcyjnym Proxmoxie; `avahi` (adres `.local`) zależy od multicastu w sieci i bywa niedostępny — wtedy używaj adresu IP.
- Jeden token bota obsługuje jedną instancję usługi naraz.

---

## 13. Historia wersji

### 2.18.2
Poranne pytanie „Wczoraj brak wpisu…” dotyczy tylko wczorajszego dnia. Niepoprawiony wpis automatyczny starszy niż wczoraj jest po prostu zatwierdzany, więc po dniach wolnych (np. po 23.12) pytanie nie wraca każdego kolejnego ranka.

### 2.18.1
Pytanie o dzień: osoba, która ma już dziś wpis, nie odpowiada na pytanie przeznaczone dla drugiej, a po czyimś wpisie z danego dnia (także dniu wolnym) znikają „Razem” i „Wspólna budowa” w menu i w pytaniu wieczornym; wpis wspólny nie zastępuje cudzego dnia wolnego. Usunięto przycisk „Jak ostatnio” z bota i z panelu.

### 2.18.0
Wpisy: „Inny dzień” → „Inna data”; wieczorne przypomnienie („jak minął dzień?”) dotyczy tylko dziś i nie ma już tego przycisku, a pytania przy wpisie za inną datę mówią „dnia RRRR-MM-DD” zamiast „dziś”. Bot sprawdza regułę „jeden wpis na osobę dziennie” jeszcze raz przy zapisie (gdy w trakcie pytań partner albo WebUI dopisał wpis, zapis jest odrzucany z komunikatem). `/cofnij_wpis` cofa ostatni wpis tej osoby (także wspólny; bez rozliczeń), a gdy jej wpisu nie ma, pyta autora ostatniego wpisu grupy o zgodę. Wpis zastępujący „dzień wolny” dopisuje „(zastąpiono dzień wolny: …)”. „Jak ostatnio” widzi też wspólne wpisy partnera i nie tworzy od nowa usuniętej budowy. WebUI: serwer odrzuca daty z przyszłości, autora spoza oznaczonych osób, złego gospodarza (razem / sam dla) i budowę niepasującą do wpisu; edycja dnia wolnego jest „zmianą”, nie nowym wpisem; edytowany wpis osoby już nieoznaczonej nie zmienia autora.

### 2.17.4
Poprawki: „Razem” pyta o pracowników każdą osobę, która ma włączone „Pytaj o pracowników” (także gospodarza, gdy gość nie ma pytania). Menu „Co wpisać za dziś?” staje się krokiem wpisu i na końcu potwierdzeniem, więc nie zostaje w czacie. „Nawiguj do budowy” pokazuje przyciski, które od razu otwierają Google Maps (bez linku w czacie). Sprzątanie czatu: znikają anulowane i zastąpione pytania rozliczeń („Anulowane”, „czekam na zgodę”), lista planu dni po usunięciu wydarzenia oraz „Eksport — przygotowuję…” po wysłaniu pliku.

### 2.17.3
Czat prywatny administratora: odpowiedzi na komendy mają „✖ Zamknij”, menu „🛠 Administracja” znika po wyborze czynności i też ma „Zamknij”. Tekst „panel WWW” → „WebUI”. Klawiatura administratora w czacie prywatnym jest płaska (Przegląd grup, Odśwież dane, Aktualizuj, Moje ID, Pomoc), bez podmenu. `/wybierz_osoby` nie zeruje już wyboru od razu: przy istniejącym wyborze pokazuje go z „Zmień wybór” i „Zamknij”, a pytanie „Kogo oznaczyć?” ma „Anuluj”. Przypomnienie wieczorne wygasa, gdy przyjdzie kolejne (przypomnienie o pełnej godzinie, poranne pytanie o wczorajszy automat), po dopisaniu wpisu automatycznego i z początkiem nowego dnia. Pytania bota, przy których przez 10 minut nic się nie zmieniło, same znikają z czatu, a ich krok się kończy (zwykła wiadomość nie jest już brana za odpowiedź). Nowa komenda administratora `/wyczysc_czat` (i przycisk w panelu) kasuje z czatu grupy wiadomości bota; bot zapamiętuje je od tej wersji, starszych nie zna. Osoba spoza pary dostaje „Tylko oznaczone osoby.” po kliknięciu przycisku tylko dla pary.

### 2.17.2
Każda odpowiedź bota na komendę, która nie ma własnych przycisków (lista budów, bilans, wyniki, komunikaty), ma „✖ Zamknij”, który kasuje wiadomość z czatu.

### 2.17.1
Menu: przyciski w „⋯ Więcej” i „🏗 Budowy” są w osobnych wierszach (tekst się nie obcina); wiadomość z klawiaturą (`/menu`) nie jest już kasowana (skasowana mogła zabrać klawiaturę — kasowana jest dopiero poprzednia); „📍 Nawiguj do budowy” zadaje pytanie „Dokąd nawigować?” z „Anuluj”, a po wyborze edytuje je w odpowiedź z adresem i linkiem, która zostaje w czacie (przy jednej budowie z adresem od razu odpowiedź); pod zapisanym wpisem nie ma już przycisku „↩️ Cofnij” (cofanie: „⋯ Więcej” albo `/cofnij_wpis`). Teksty bota nie podpowiadają już komend tam, gdzie są przyciski (puste listy, błędy kroków, zduplikowany wpis, dzień wolny, próg bilansu).

### 2.17.0
Menu bota: płaska klawiatura zamiast podmenu (koniec z przełączaniem klawiatury, które gubiło pierwsze kliknięcie i kasowało pytania). Rzadkie czynności są w „⋯ Więcej”, reszta w jednej wiadomości inline pod przyciskiem. Każde pytanie ma „Anuluj”, który kasuje wiadomość bota i kończy krok; wyniki i listy mają „✖ Zamknij”. „Dzień wolny” jest w pytaniu o rodzaj wpisu: na dziś i, po „Inna data”, na wybrany dzień wstecz. Czat prywatny administratora bez zmian.

### 2.16.2
Komenda `/adres_budowy` nazywa się teraz `/edytuj_adres`. Klawiatura grupy (przy jednej i dwóch oznaczonych osobach) ma przycisk „📍 Nawiguj do budowy”, dostępny też dla osób spoza pary.
Menu: nazwy przycisków mówią wprost, co robią („➕ Dodaj wpis”, „🕘 Pokaż ostatni wpis”, „↩️ Cofnij ostatni wpis”, „🧹 Usuń historię grupy”, „💸 Rozlicz dni”, „0️⃣ Wyzeruj bilans”, „📋 Pokaż listę budów”, „➕ Dodaj budowę”, „📍 Nawiguj do budowy”, „✏️ Edytuj adres budowy”, „➕ Dodaj notatkę”, „🗒 Pokaż notatki”, „📋 Pokaż plan dni”, „📄 Eksportuj wpisy do pliku”). Znikły podmenu „Notatnik” i „Plan dni”: klawiatura bez oznaczonych osób ma od razu przyciski Zaplanuj dzień, Pokaż plan dni, Dodaj notatkę, Pokaż notatki i Pomoc.
Bot: przycisk „✏️ Edytuj adres” (dawniej „📍 Adres budowy”); wiadomość ustawiająca klawiaturę podmenu jest kasowana z opóźnieniem 1,5 s (kasowana natychmiast mogła zniknąć, zanim aplikacja zmieniła klawiaturę, i pierwsze kliknięcie przycisku grupy „nic nie robiło”). Panel: ołówek przy budowie otwiera jedno okno z nazwą i adresem (zamiast dwóch kroków); pod nazwą budowy zostaje sam adres, bez napisu „link do mapy · Nawiguj” (nawiguje pinezka).

### 2.16.1
Nawigacja: `/nawiguj` i przycisk „📍 Nawiguj” na klawiaturze Budowy (także w Notatniku dla osób spoza pary) wysyłają przyciski otwierające Google Maps z trasą do budowy z adresem. Panel: ołówek przy budowie zmienia nazwę i adres, pinezka otwiera nawigację do adresu (nieaktywna bez adresu).

### 2.16.0
Adresy budów (opcjonalne). Budowa zachowuje krótką nazwę i może mieć adres: tekst, współrzędne albo link Google Maps. Bot: `/edytuj_adres` (wybór budowy → adres, współrzędne, link albo wysłana lokalizacja Telegrama; „-” usuwa), tylko właściciel budowy; po zapisie bot dołącza link do nawigacji w Google Maps (`maps/dir`, startuje trasę); `/lista_budow` (dostępna dla każdej osoby w grupie, także spoza pary) pokazuje same nazwy budów (nawigacja tylko pod `/nawiguj`), a przypomnienia o wydarzeniach budowy z adresem zawierają „📍 adres” i link. Panel: adres i „Nawiguj” przy budowie, przycisk 📍 do zmiany oraz szukajka po nazwie i adresie (bez znaków diakrytycznych); wyszukiwanie budowy w bocie też uwzględnia adres. Bez geokodowania i zewnętrznych kluczy; migracja niepotrzebna (nowe pole `addr`).

### 2.15.0
Budowy należą do osób i par, a nie do grup. Budowa prywatna idzie za osobą do każdej grupy, w której jest oznaczona; budowa wspólna idzie za parą (klucz z numerów obu osób), także gdy para zmieni grupę. Grupy nie mają już własnych list budów (rejestr w bazie, klucz `registry`). Migracja przy starcie: kopia bazy `…przed-v4`, scalenie prywatnych budów tej samej osoby o tej samej nazwie z różnych grup i wspólnych w obrębie pary, przepięcie numerów budów we wpisach, wydarzeniach i notatkach. Notatki: notatkę do budowy dodaje, zmienia, oznacza i usuwa tylko właściciel budowy (przy wspólnej obie osoby pary), a widzą ją wszyscy w grupach, gdzie budowa jest widoczna; notatka bez budowy należy do autora, idzie za nim między grupami i widzi ją tylko on (panel pokazuje notatki bez budowy osób znanych w grupie). Limit 500 notatek na budowę albo autora. „Usuń historię grupy” nie kasuje już notatek. Kopia ZIP zawiera `registry.json` (przywracanie: `POST /api/registry/restore`, potem grupy). Przy jednej oznaczonej osobie przycisk wpisu nazywa się „👤 Sam dla siebie”.

### 2.14.3
WebUI: kafelek Harmonogram w dwóch wierszach („pytam o …” i „powiadamiam o …”). WebUI (System → Aktualizacje): „zainstalowana vX — to najnowsza wersja” bez powtarzania numeru. Wpisana ręcznie komenda znika po wykonaniu (w grupie i w czacie prywatnym). Przycisk „Odmowa” pod pytaniem o zgodę ma ikonę ❌ (jak „✅ Zgoda”). Potwierdzenie zapisania i zmiany notatki pokazuje jej treść. Wiadomość pokazująca bieżącą pozycję w menu (przy przechodzeniu po podmenu klawiatury, po `/menu` i po odświeżeniu klawiatury) jest kasowana od razu po wysłaniu; klawiatura pod polem zostaje. Wymaga prawa usuwania wiadomości w grupie (bez niego wiadomość zostaje do następnej zamiany menu).

### 2.14.2
Krótsze wiadomości bota. Bot pokazuje tylko imię użytkownika (przy dwóch osobach o tym samym imieniu z inicjałem nazwiska, np. „Jan K.”); imię i nazwisko zostają w WebUI, dzienniku zmian i plikach pobieranych z panelu. „Panel WWW” w tekstach bota to teraz „WebUI”. Wpis automatyczny (brak zgłoszenia o 22:00) jest teraz wpisem „Dzień wolny” (bez budowy, bez wpływu na bilans i statystyki); zwykły wpis go zastępuje. Krótsze pytania kreatorów (bez powtarzania imienia i tego, co mówią przyciski), przypomnienia („👷 Anna, jak minął dzień?”, „Brak wpisu: Anna. O 22:00 dopiszę dzień wolny.”), odmowy („Tylko oznaczone osoby.”), prośby o zgodę i potwierdzenia; plan przypomnień o wydarzeniu bez dopisków „3 dni robocze przed”.

### 2.14.1
Wydarzenia (plan dni) można planować najwcześniej na jutro, w bocie i w panelu (serwer odrzuca dzisiejszą i wcześniejszą datę, a w oknie dnia w panelu opcja „Wydarzenie” jest wyłączona dla dzisiaj i dni wcześniejszych; edycja istniejącego wydarzenia bez zmiany daty dalej działa). Ujednolicone opisy: pytanie i pole „Kogo dotyczy?” zamiast „czyj to dzień” / „Czyj dzień (kogo dotyczy)”.

### 2.14.0
Status wpisu to teraz **źródło wpisu**: `webui` (dodany w panelu), `telegram` albo `auto` (wpis automatyczny); w panelu widać go na liście wpisów dnia, a pole „Status wpisu” zniknęło z formularza. Edycja wpisu automatycznego w panelu robi z niego wpis ręczny (`webui`), edycja innego wpisu zachowuje jego źródło. Cofnięcie wpisu (`/cofnij_wpis`, przycisk „↩️ Cofnij”, zgoda autora) **usuwa** go, a ślad zostaje w dzienniku zmian; stary status „cofnięty” nie istnieje, a przy starcie takie wpisy są usuwane i dawne „aktywne” stają się `telegram`. Dzień wolny zastępujący wpis automatyczny lub inny dzień wolny też go usuwa. Panel: przyciski miesiąca wyśrodkowane, w kafelku Harmonogram „pytam o … , powiadamiam o …”, formularz wpisu ma pola „Kto wpisuje” (administrator, tylko do odczytu) i „Kogo dotyczy?”, rodzaj „👤 Sam dla siebie (solo)” przy jednej osobie.

### 2.13.0
Czat grupy bez śmieci po interakcji: bot kasuje swoje pośrednie wiadomości oraz Twoje tekstowe odpowiedzi na jego pytania (nazwa budowy, data, notatka, liczba dni). Anulowane pytanie (przycisk „Anuluj” albo `/anuluj`) znika zamiast zamieniać się w „Anulowane”. Podpowiedzi, odmowy i komunikaty o błędach (np. „Nie rozumiem daty”, „Wpisy dodają tylko oznaczone osoby”) oraz `/pomoc` znikają przy następnej interakcji w grupie albo po 10 minutach. Kolejne przypomnienie wieczorne zastępuje poprzednie, a pytanie znika, gdy wszystkie oznaczone osoby zgłosiły dzień albo gdy bot dopisał wpis automatyczny. Zostają: potwierdzenia efektu (zapisany wpis, notatka, rozliczenie, dzień wolny), wyniki zapytań (statystyki, bilans, listy, eksport), ogłoszenia z panelu i aktywne pytania. Wymaga prawa usuwania wiadomości w grupie (panel ostrzega, gdy go brak).

### 2.12.2
Komunikaty bota dopasowane do liczby oznaczonych osób: przypomnienia, wpis automatyczny i poranne pytanie w liczbie pojedynczej przy jednej osobie („wpis automatyczny” zamiast „dzień solo”), wiersz „Bilans” (potwierdzenia, cofnięcia, ogłoszenia z panelu, dziennik zmian, eksport CSV/TXT) tylko przy dwóch osobach, `/pomoc` bez `/bilans` i `/rozlicz` przy jednej osobie, neutralne powitanie nowej grupy. „Dniówki” zastąpiono określeniem „dni robocze”.

### 2.12.1
Panel ostrzega w karcie grupy (Konfiguracja), gdy bot nie ma w niej prawa usuwania wiadomości (sprawdzane przy odświeżaniu danych i po nieudanym kasowaniu). Panel: „Dzień wolny” jest rodzajem wpisu w oknie „Nowy wpis” (zamiast osobnego przycisku w pasku). Klawiatura pod polem jest teraz zagnieżdżona: przycisk grupy (Bilans, Wpisy, Statystyki, Budowy, Plan dni, Notatnik; w czacie prywatnym Administracja) zamienia klawiaturę na podmenu z czynnościami i `⬅️ Wróć`, zamiast wysyłać wiadomość z przyciskami; poprzednie menu i naciśnięcia są kasowane. Przyciski inline zostają przy pytaniach bota. Przypomnienia o wydarzeniach z planu dni mają własną godzinę (panel, Konfiguracja → Harmonogram → „Przypominam o wydarzeniach o”; domyślnie 07:00), niezależną od godziny wieczornego pytania. Zmiana dotyczy obu przypomnień (3 dni robocze i 1 dzień przed), podglądu „Przypomnę …” i oceny, które przypomnienia już nie zdążą wyjść.

### 2.12.0
Klawiatura pod polem bez śmiecenia czatu: naciśnięcie przycisku klawiatury jest kasowane (w grupie bot potrzebuje prawa usuwania wiadomości), a klawiatura grupy odświeża się sama, gdy zmienia się jej układ (jedna wiadomość „🔄 Menu zaktualizowane”, poprzednia kasowana). Czat prywatny osoby innej niż administrator ma menu „/” z `/id` i `/pomoc`. „Dziś bez pracy” zastąpiono wpisem „Dzień wolny” (typ `off`): przycisk pod pytaniem wieczornym i w panelu dopisuje zwykły wpis osoby, która kliknęła (każda odpowiada osobno), bez budowy i bez wpływu na bilans i statystyki; zwykły wpis z tego dnia go zastępuje.

### 2.11.0
Tryb jednej osoby: grupa z jedną oznaczoną osobą działa bez rozliczania (wpisy, budowy, statystyki, eksport, wieczorne pytanie i wpis automatyczny, plan dni, notatnik); bilans i rozliczanie włączają się przy dwóch oznaczonych osobach. Bot: `/wybierz_osoby` dopuszcza jedną osobę (przycisk „Gotowe”), menu „/” i klawiatura w trzech stanach (0, 1, 2 osoby), `/nowy_wpis` i `/nowa_budowa` bez pytań o rozliczanie. Panel: w Konfiguracji lista wszystkich znanych osób grupy z oznaczeniem najwyżej dwóch (kolejność osób 1 i 2, przycisk „Zamień”); przy jednej osobie ukryte są bilans, wykres bilansu, wspólne budowy i druga kolumna statystyk, a formularz wpisu ma tylko zwykły wpis. Przejście z 2 na 1 osobę zachowuje dane bilansu (po powrocie tej samej pary bez nowego cyklu).

### 2.10.0
Notatnik: notatki przypięte do budów (dodaje właściciel budowy) albo prywatne notatki bez budowy (każda znana osoba, widzi je tylko autor). Bot: `/nowa_notatka` i `/notatnik` (przyciski: wykonano, edytuj, usuń; w grupie bez pary przycisk „🗒 Notatnik” na klawiaturze), panel: karta „Notatnik” w zakładce Budowy. „Usuń historię grupy” nie kasuje notatek; usunięcie budowy przenosi jej notatki do „Bez budowy”.

### 2.9.6
„Usuń historię grupy” usuwa teraz wszystko z grupy: wpisy pracy i wydarzenia z planu dni (bilans wraca do 0, nowy cykl od dziś); działa tak samo w panelu i w bocie (`/usun_historie`). W panelu grupę wybiera się z listy obok przycisku w nowej karcie „Strefa ryzyka” (Konfiguracja). Style inline panelu przeniesione do klas CSS; z nagłówka panelu usunięto podtytuł.

### 2.9.5
Porządki w panelu WWW: jedno nazewnictwo („grupa” zamiast „instancja”, „dni robocze”, „kopia zapasowa”), czytelniejsze komunikaty błędów, krótsza informacja o przypomnieniach przy planowaniu wydarzenia. Układ: „Usuń historię” w nowej karcie „Strefa ryzyka” w Konfiguracji, eksport CSV w Statystykach, zwijane karty Kopie zapasowe / Diagnostyka / Dziennik zmian w System, okienko zamiast `prompt()` przy zmianie nazwy budowy, lepszy widok na telefonie (zakładki, kafelki, kalendarz). Test `TestPanelTexts` pilnuje zakazanych określeń w tekstach panelu.

### 2.9.4
Plan dni: wydarzenie można ustawić do ok. 4 lat naprzód (wcześniej limit 366 dni uniemożliwiał wpisanie 29.02 najbliższego roku przestępnego).

### 2.9.3
Klawiatura pod polem wpisywania w grupie bez wybranej pary ma teraz przyciski planu, notatnika i „❓ Pomoc” (od 2.16.2 bezpośrednio, bez podmenu); przyciski działają też dla osób spoza pary.

### 2.9.2
Przypomnienia o wydarzeniach z planu dni nie zależą od wybranej pary osób: bot wysyła je o godzinie pytania wieczornego w każdej znanej grupie, a panel i bot pozwalają dodawać wydarzenia także w grupie bez pary (komendy `/zaplanuj_dzien` i `/plan_dni` są w menu zawsze).

### 2.9.1
Poprawki planu dni: data `DD.MM` jest ścisła (tekst za datą daje błąd zamiast cichego wyboru innego dnia) i rozumie 29.02 (najbliższy rok przestępny); przypomnienie o wydarzeniu uznawane jest za wysłane dopiero po udanej wysyłce do Telegrama (przy błędzie bot ponawia); podgląd przypomnień w panelu zgłasza błąd zamiast awarii; menu „/” i klawiatura dopasowane do użytkownika (osoba spoza pary: `/id` i planowanie dnia; bez wybranej pary tylko komendy niewymagające pary; „Rozlicz” ukryte przy bilansie 0); panel: „Dziś bez pracy”, „Usuń historię” (komplet czynności bota); panel: usunięcie wydarzenia otwartego w formularzu resetuje formularz, zmiana instancji odświeża plan dni, spóźniony błąd podglądu nie kasuje nowszego; dodanie wydarzenia z panelu (i podgląd przypomnień) wymaga wybranej pary osób, bo bez niej bot nie wysyła przypomnień (edycja istniejących działa); nieudana wysyłka przypomnienia jest logowana i ponawiana.

### 2.9.0
„Zaplanuj dzień”: wydarzenia wpisane z wyprzedzeniem w kalendarzu (bot: `/zaplanuj_dzien`, `/plan_dni`; panel: karta „📅 Plan dni” i znaczniki w kalendarzu — to samo API i te same reguły). Bot przypomina o wydarzeniu 3 dni robocze i 1 dzień (kalendarzowy) przed, o godzinie wieczornego pytania; dni robocze, święta i dni wolne bierze z jednego źródła na serwerze (`core.ReminderDates`, `core.IsWorkday`). Wydarzenie można przypiąć do budowy; widzą je wszyscy w grupie. Pytanie wieczorne dopisuje „Dziś w planie”.

### 2.8.0
Ochrona przed CSRF: POST z obcym nagłówkiem `Origin` jest odrzucany. Panel: nowe zakładki „🏗 Budowy” i „📈 Statystyki” (wybór instancji i „➕ Nowy wpis” nad wszystkimi zakładkami poza Konfiguracją i System; na telefonie pływający przycisk ＋ do szybkiego wpisu); wykresy w Statystykach (słupki dni roboczych w tygodniach lub miesiącach, udział rodzajów wpisów, trend bilansu) rysowane jako SVG z danych serwera (`GET /api/charts?group_id=&bucket=week|month&from=&to=`). Lżejsze odświeżanie: `GET /api/state?part=data` (z ETag, bez diagnostyki) po zapisach i `?part=diag` do odpytywania diagnostyki. Kod: źródła panelu w `web/src` (HTML, CSS, JS osobno) składane do jednego `index.html` poleceniem `go run ./cmd/buildpanel` (wdrożenie bez zmian); walidacja wpisu z panelu (pracownicy, rozliczenie częściowe, data sprzed rozliczenia) wydzielona do `core/validate.go`, obsługa wpisów w `api_entry.go`; testy klienta Telegrama (`httptest`) i benchmarki zapisu stanu (5000 wpisów: ok. 5 ms zapisu, ok. 5 ms odpowiedzi `/api/state`), więc przebudowa zapisu stanu na tabelę wpisów nie jest potrzebna. Bot: przypomnienia mają przycisk „🚫 Dzień wolny” — zwykły wpis (typ `off`, bez budowy, bez wpływu na bilans i statystyki) osoby, która kliknęła; każda osoba odpowiada osobno, a zwykły wpis z tego dnia zastępuje dzień wolny. Klawiatura pod polem w grupie odświeża się sama, gdy zmienia się jej układ, a naciśnięcia przycisków klawiatury są kasowane (potrzebne prawo usuwania wiadomości).

### 2.7.1
Panel: Dziennik zmian przewija się do dołu jak log (najnowsze wpisy na dole, widok zostaje na końcu, „Wczytaj starsze” nad listą); własne okienko potwierdzenia zamiast `confirm()`. Bot: pod zapisanym wpisem przycisk „↩️ Cofnij” (autor lub administrator).

### 2.7.0
Panel: soboty w kalendarzu mają własny kolor (niebieski, inny niż niedziele i święta); „Osoby i administrator” pod „Bot Telegram”; zakładka System w kolejności Stan serwera (z Alpine, bazą i dyskiem), Aktualizacje, Kopie zapasowe (kopia do pobrania z listy rozwijanej), Diagnostyka, Dziennik zmian; święta w kalendarzu z serwera (`GET /api/holidays`) i dni wolne z konfiguracji grupy; przycisk „Sprawdź aktualizacje” w kolorze głównych przycisków; budowy wspólne nad kolumnami osób.

### 2.6.0
Kalendarz w panelu: niedziele i święta mają osobny kolor, a święta także nazwę.

### 2.5.1
Panel: grupy w „Grupy i rozliczenia” układają się jedna pod drugą (a nie w dwóch kolumnach).

### 2.5.0
Naprawa: `/lista_budow` bez wybranych osób rozliczanych nie powtarza już sekcji „Wspólne” trzy razy i podpowiada `/wybierz_osoby`. Panel: przyciski „Pokaż” i „Kopiuj” token pobierają go z serwera na żądanie (naprawa po 2.4.0; kopiowanie działa też po zwykłym HTTP), sekcja „Bot Telegram”; log usługi przewija się na koniec i odświeża co 10 s; zakładka System: Aktualizacje na górze, jedna karta „Kopie zapasowe”; Dziennik zmian w oknie z filtrami, wczytywaniem starszych i eksportem CSV/TXT, wpisy „ustawienia” jako różnice po polsku; karta „Osoby i administrator” ze zmianą administratora z listy (nowy administrator musi mieć otwarty czat prywatny z botem; bot najpierw wysyła mu wiadomość). Migracja bazy do schematu v3 przekształca stare wpisy „ustawienia” w dzienniku (przed nią kopia pliku bazy obok: `*.przed-v3`; nierozpoznanych wpisów nie rusza).

### 2.4.0
Przycisk „🔁 Jak ostatnio” przy nowym wpisie (powtórzenie własnego ostatniego wpisu na dziś jednym kliknięciem); `/bilans` pokazuje datę ostatniego rozliczenia i podpowiedź, jak rozliczyć; panel nie zwraca już zapisanego tokena bota (tylko końcówkę); CI na każdym PR (gofmt, `go vet`, `go test -race`) i naprawione wyścigi w testach.

### 2.3.1
Przyciski menu w czacie prywatnym administratora: `🛠 Administracja` (przegląd grup, odświeżenie danych, aktualizacja, ID) i `❓ Pomoc`; `/menu` i `/pomoc` w menu „/” czatu prywatnego.

### 2.3.0
Uporządkowane menu bota: nowe nazwy komend (np. `/nowy_wpis`, `/rozlicz`, `/lista_budow`), klawiatura z przyciskami grup, menu „/” z komendami administracji widocznymi tylko dla administratora, `/rozlicz X` (rozliczenie częściowe, typ wpisu `partial`), `/statystyki` za tydzień / miesiąc / kwartał / rok lub ostatnie X dni zamiast `/podsumowanie`, zgoda drugiej osoby przyciskiem; panel WWW z tymi samymi nazwami, rodzajami wpisów („Razem”, „Sam, dla …”, „Rozlicz na 0”, „Rozlicz X dni”) i okresami statystyk. Stare nazwy komend nie działają (bot nie miał jeszcze użytkowników). Powrót do starszej wersji po użyciu `/rozlicz X` jest odradzany: starsza wersja nie zna typu `partial` i pominie go w bilansie.

**Wspólna budowa:** budowy wspólne obu osób (pole `shared`), przycisk „🤝 Wspólna budowa” przy wpisie z pytaniem „kto był” (obaj ⇒ nowy typ wpisu `joint`, jedna osoba ⇒ `solo` na budowie wspólnej), praca na wspólnej budowie nigdy nie tworzy długu; `/nowa_budowa` pyta „Moja / Wspólna”; statystyki, eksport i podsumowanie pokazują wpisy wspólne; panel: rodzaj wpisu „🤝 Wspólna budowa” i budowy w kolumnach A / B / Wspólne z przenoszeniem. Dług za pracę jednej osoby na wspólnej budowie (np. pół dnia) i budowa wspólna kilku grup to opcje rozbudowy na przyszłość.

### 2.1.1
Pytanie o pracowników włączane osobno dla każdej osoby; wyraźniejsze pola wyboru w panelu.

### 2.2.0
Podsumowanie miesięczne w grupie (`/podsumowanie`), dziennik zmian (panel i Telegram, migracja schematu do wersji 2), responsywny panel na telefon.

### 2.1.0
Usunięcie ESP32 z repozytorium, migracje schematu (`PRAGMA user_version`), kopie dzienne ZIP, diagnostyka i alarmy admina, powiadomienie o nowym wydaniu, święta i dni wolne, próg bilansu, wpisy z datą wstecz w bocie (do 7 dni), walidacja daty względem ostatniego rozliczenia (bot i panel), przyciski „Dla: …”.

### 2.0.0 (serwerowa)
Przepisanie na Go: bot, harmonogram, SQLite, panel WWW, awatary, instalator LXC/Alpine z mDNS, aktualizacje programu i Alpine z panelu i bota, teksty „A dla B”, pracownicy osób rozliczanych. Bez importu danych z ESP32.

### Wersje ESP32 (1.0.0, 1.1.0)
Firmware na mikrokontroler, wycofany; patrz tag `esp32-final`.
