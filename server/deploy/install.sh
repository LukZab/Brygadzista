#!/usr/bin/env bash
# Instalator Brygadzisty — uruchamiany w terminalu hosta Proxmox (jako root).
#
#   Prosto z GitHuba (konsola hosta Proxmox):
#     bash -c "$(curl -fsSL https://raw.githubusercontent.com/LukZab/Brygadzista/main/server/deploy/install.sh)"
#   (repozytorium prywatne lub limit API: ustaw GITHUB_TOKEN=<token z prawem odczytu>)
#   Z rozpakowanej paczki:   bash install.sh
#   Aktualizacja programu:   bash install.sh --update <CTID>
#
# Wersję z Releases pobiera automatycznie, gdy obok skryptu nie ma pliku `brygadzista`.
# Tworzy nieuprzywilejowany kontener LXC z Alpine Linux, instaluje w nim bota
# (statyczny plik Go), usługę OpenRC i wąską regułę doas dla `apk update/upgrade`.
# Adres panelu: http://<hostname>.local (mDNS przez avahi) oraz http://<IP>.
set -euo pipefail

# katalog skryptu (puste przy `bash -c "$(curl …)"` — wtedy paczka jest pobierana z GitHuba)
if [ -n "${BASH_SOURCE[0]:-}" ] && [ -f "${BASH_SOURCE[0]}" ]; then DIR=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd); else DIR=/nonexistent; fi
REPO="${BRYGADZISTA_REPO:-LukZab/Brygadzista}"
VERSION="${BRYGADZISTA_VERSION:-latest}"
WORK=$(mktemp -d)
trap 'rm -rf "$WORK"' EXIT

CTID="" HOSTNAME_CT="brygadzista" TPL_STORE="" ROOT_STORE="" BRIDGE="vmbr0"
IPCFG="dhcp" GW="" PORT="80" MEM="128" DISK="2" TZ_NAME="Europe/Warsaw" TOKEN="" ROOT_PASS="" UPDATE_ID="" ASSUME_YES=0

say()  { printf '\033[1;32m==>\033[0m %s\n' "$*"; }
warn() { printf '\033[1;33m!!\033[0m %s\n' "$*" >&2; }
die()  { printf '\033[1;31mBŁĄD:\033[0m %s\n' "$*" >&2; exit 1; }

usage() {
	cat <<USG
Użycie: bash install.sh [opcje]
  --ctid N               numer kontenera (domyślnie: pierwszy wolny)
  --hostname NAZWA       nazwa hosta (domyślnie: brygadzista)
  --storage NAZWA        magazyn na dysk kontenera (domyślnie: wykrywany — local-lvm, local-zfs lub pierwszy dostępny)
  --template-storage N   magazyn szablonów (domyślnie: local lub pierwszy dostępny)
  --bridge NAZWA         mostek sieciowy (domyślnie: vmbr0)
  --ip CIDR|dhcp         adres IP, np. 192.168.1.50/24 (domyślnie: dhcp)
  --gw ADRES             brama (tylko przy statycznym IP)
  --port N               port panelu WWW (domyślnie: 80; gdy nie da się go użyć — 8080)
  --mem MB               pamięć kontenera (domyślnie: 128)
  --disk GB              dysk kontenera (domyślnie: 2)
  --tz STREFA            strefa czasowa (domyślnie: Europe/Warsaw)
  --token TOKEN          token bota z @BotFather (bez tego skrypt zapyta)
  --password HASŁO       hasło roota w kontenerze (domyślnie: losowe; zapisywane w Notes kontenera)
  --update CTID          tylko podmień plik programu i panel w istniejącym kontenerze
  -y, --yes              nie pytaj o potwierdzenie
USG
}

while [ $# -gt 0 ]; do
	case "$1" in
		--ctid) CTID="$2"; shift 2;;
		--hostname) HOSTNAME_CT="$2"; shift 2;;
		--storage) ROOT_STORE="$2"; shift 2;;
		--template-storage) TPL_STORE="$2"; shift 2;;
		--bridge) BRIDGE="$2"; shift 2;;
		--ip) IPCFG="$2"; shift 2;;
		--gw) GW="$2"; shift 2;;
		--port) PORT="$2"; shift 2;;
		--mem) MEM="$2"; shift 2;;
		--disk) DISK="$2"; shift 2;;
		--tz) TZ_NAME="$2"; shift 2;;
		--token) TOKEN="$2"; shift 2;;
		--password) ROOT_PASS="$2"; shift 2;;
		--update) UPDATE_ID="$2"; shift 2;;
		-y|--yes) ASSUME_YES=1; shift;;
		-h|--help) usage; exit 0;;
		*) usage; die "nieznana opcja: $1";;
	esac
done

[ "$(id -u)" -eq 0 ] || die "uruchom jako root na hoście Proxmox"
command -v pct >/dev/null || die "brak polecenia pct — to nie jest host Proxmox"
# Pobiera paczkę ze strony wydania (github.com, bez limitu API) i sprawdza sumę SHA-256, jeśli wydanie ją zawiera.
download_release() { # $1 = tag
	local base="https://github.com/$REPO/releases/download/$1" want got
	say "Pobieram wydanie $1"
	curl -fsSL -o "$WORK/bundle.tar.gz" "$base/brygadzista-bundle.tar.gz" || die "pobieranie paczki nie powiodło się"
	if want=$(curl -fsSL "$base/brygadzista-bundle.tar.gz.sha256" 2>/dev/null | awk '{print tolower($1); exit}') && [ -n "$want" ]; then
		got=$(sha256sum "$WORK/bundle.tar.gz" | awk '{print $1}')
		[ "$want" = "$got" ] || die "suma SHA-256 paczki się nie zgadza"
	fi
	tar -xzf "$WORK/bundle.tar.gz" -C "$WORK"
	DIR="$WORK/brygadzista-bundle"
}

fetch_bundle() {
	command -v curl >/dev/null || die "brak curl"
	local api auth=() tag="" info
	api="https://api.github.com/repos/$REPO/releases/latest"
	[ "$VERSION" = "latest" ] || api="https://api.github.com/repos/$REPO/releases/tags/$VERSION"
	[ -n "${GITHUB_TOKEN:-}" ] && auth=(-H "Authorization: Bearer $GITHUB_TOKEN")
	say "Szukam wydania na GitHubie ($REPO, wersja: $VERSION)"
	# parametr t= omija 60-sekundową pamięć podręczną API tuż po opublikowaniu wydania
	if info=$(curl -fsSL "${auth[@]}" -H "Accept: application/vnd.github+json" "$api?t=$(date +%s)" 2>/dev/null); then
		tag=$(printf '%s' "$info" | perl -MJSON::PP -e 'local $/; my $j = decode_json(<STDIN>); for (@{$j->{assets}}) { if ($_->{name} eq "brygadzista-bundle.tar.gz") { print $j->{tag_name}; exit } }' 2>/dev/null) || tag=""
	fi
	if [ -z "$tag" ]; then
		# API odmawia (najczęściej limit 60 zapytań/h z jednego IP) — ustalamy tag ze strony github.com
		warn "API GitHuba niedostępne (limit zapytań?) — sprawdzam wydanie przez github.com"
		if [ "$VERSION" = "latest" ]; then
			tag=$(curl -fsSI "https://github.com/$REPO/releases/latest" | tr -d '\r' | awk 'tolower($1)=="location:" {n=split($2, p, "/"); print p[n]}')
		else
			tag="$VERSION"
		fi
		[ -n "$tag" ] || die "nie udało się ustalić wydania (brak wydania lub brak dostępu do github.com)"
	fi
	download_release "$tag"
}

[ -f "$DIR/brygadzista" ] || fetch_bundle
for f in brygadzista index.html brygadzista.initd brygadzista-update; do
	[ -f "$DIR/$f" ] || die "w paczce brakuje pliku: $f"
done

push_app() { # $1 = CTID
	pct push "$1" "$DIR/brygadzista" /usr/local/bin/brygadzista.new --perms 0755
	pct exec "$1" -- mv /usr/local/bin/brygadzista.new /usr/local/bin/brygadzista
	# zezwolenie na port < 1024 dla zwykłego użytkownika (utrata przy podmianie pliku, więc przy każdym wgraniu)
	pct exec "$1" -- sh -c 'command -v setcap >/dev/null || apk add --no-progress libcap-utils >/dev/null; setcap cap_net_bind_service=+ep /usr/local/bin/brygadzista' || warn "setcap nie powiódł się — port 80 może być niedostępny"
	pct push "$1" "$DIR/index.html" /usr/share/brygadzista/index.html --perms 0644
	push_update_helper "$1"
}

# Pomocnik aktualizacji z panelu WWW: skrypt roota + reguła doas tylko dla niego + katalog na pobraną paczkę.
push_update_helper() { # $1 = CTID
	pct exec "$1" -- mkdir -p /usr/local/sbin /var/lib/brygadzista/update /etc/doas.d
	pct push "$1" "$DIR/brygadzista-update" /usr/local/sbin/brygadzista-update --perms 0755
	pct exec "$1" -- chown brygadzista:brygadzista /var/lib/brygadzista/update
	pct exec "$1" -- sh -eu -c '
		rule="permit nopass brygadzista as root cmd /usr/local/sbin/brygadzista-update"
		grep -qs "brygadzista-update" /etc/doas.d/brygadzista.conf /etc/doas.conf && exit 0
		for f in /etc/doas.d/brygadzista.conf /etc/doas.conf; do
			if grep -qs "brygadzista as root" "$f"; then echo "$rule" >> "$f"; exit 0; fi
		done
		echo "$rule" >> /etc/doas.d/brygadzista.conf; chmod 0400 /etc/doas.d/brygadzista.conf
	'
}

# ---------------------------------------------------------------- aktualizacja
if [ -n "$UPDATE_ID" ]; then
	pct status "$UPDATE_ID" | grep -q running || die "kontener $UPDATE_ID nie działa"
	say "Zatrzymuję usługę w kontenerze $UPDATE_ID"
	pct exec "$UPDATE_ID" -- rc-service brygadzista stop || true
	# poczekaj, aż stary proces naprawdę zniknie (inaczej nowy nie zajmie portu 80); po 20 s zabij
	for _ in $(seq 1 20); do pct exec "$UPDATE_ID" -- pidof brygadzista >/dev/null 2>&1 || break; sleep 1; done
	pct exec "$UPDATE_ID" -- pkill -x brygadzista >/dev/null 2>&1 || true
	push_app "$UPDATE_ID"
	pct push "$UPDATE_ID" "$DIR/brygadzista.initd" /etc/init.d/brygadzista --perms 0755
	pct exec "$UPDATE_ID" -- rc-service brygadzista start
	sleep 4
	pct exec "$UPDATE_ID" -- pidof brygadzista >/dev/null 2>&1 || warn "usługa nie działa — sprawdź: pct exec $UPDATE_ID -- tail -n 30 /var/log/brygadzista.log"
	say "Zaktualizowano. Dane (baza SQLite) nie zostały naruszone."
	exit 0
fi

# ------------------------------------------------------------- nowa instalacja
[ "$(dpkg --print-architecture 2>/dev/null || echo amd64)" = "amd64" ] || die "paczka zawiera binarkę amd64 — zbuduj paczkę dla architektury tego hosta"
[ -n "$CTID" ] || CTID=$(pvesh get /cluster/nextid)
pct status "$CTID" >/dev/null 2>&1 && die "kontener $CTID już istnieje (do aktualizacji użyj --update $CTID)"

# wybór magazynów: istniejących i obsługujących odpowiednią zawartość (rootdir / vztmpl)
storages() { pvesm status --content "$1" 2>/dev/null | awk 'NR>1 && $3=="active" {print $1}'; }
pick_storage() { # $1 = zawartość, $2 = wybrany (może być pusty), $3... = preferowane
	local content="$1" chosen="$2" list p; shift 2
	list=$(storages "$content")
	[ -n "$list" ] || die "brak magazynu obsługującego '$content' (sprawdź: pvesm status --content $content)"
	if [ -n "$chosen" ]; then
		echo "$list" | grep -qx "$chosen" || die "magazyn '$chosen' nie istnieje lub nie obsługuje '$content'. Dostępne: $(echo $list)"
		echo "$chosen"; return
	fi
	for p in "$@"; do echo "$list" | grep -qx "$p" && { echo "$p"; return; }; done
	echo "$list" | head -1
}
ROOT_STORE=$(pick_storage rootdir "$ROOT_STORE" local-lvm local-zfs local)
TPL_STORE=$(pick_storage vztmpl "$TPL_STORE" local)
say "Magazyn kontenera: $ROOT_STORE, magazyn szablonów: $TPL_STORE"

if [ -z "$TOKEN" ]; then
	read -rsp "Token bota (od @BotFather): " TOKEN; echo
fi
[[ "$TOKEN" =~ ^[0-9]+:[A-Za-z0-9_-]{20,}$ ]] || die "to nie wygląda na token bota (format 123456789:AA...)"

cat <<INFO

Zostanie utworzony kontener LXC (Alpine Linux):
  CTID: $CTID   nazwa: $HOSTNAME_CT   pamięć: ${MEM} MB   dysk: ${DISK} GB na '$ROOT_STORE'
  sieć: most $BRIDGE, IP: $IPCFG${GW:+, brama $GW}
  panel WWW: port $PORT (tylko LAN, bez hasła)   strefa: $TZ_NAME
INFO
if [ "$ASSUME_YES" -ne 1 ]; then
	read -rp "Kontynuować? [t/N] " a
	[[ "$a" =~ ^[tTyY]$ ]] || die "przerwano"
fi

say "Szukam szablonu Alpine"
pveam update >/dev/null || warn "pveam update nie powiodło się — używam listy lokalnej"
TPL=$(pveam available --section system | awk '{print $2}' | grep -E '^alpine-[0-9.]+-default_[0-9_]+_amd64\.tar\.(xz|zst)$' | sort -V | tail -1 || true)
[ -n "$TPL" ] || die "nie znaleziono szablonu Alpine na liście pveam"
if ! pveam list "$TPL_STORE" | awk '{print $1}' | grep -q "/$TPL\$"; then
	say "Pobieram $TPL"
	pveam download "$TPL_STORE" "$TPL"
fi

if [ -z "$ROOT_PASS" ]; then
	ROOT_PASS=$({ head -c 48 /dev/urandom | base64 | tr -dc 'A-Za-z0-9' | head -c 16; } || true)
fi
[ "${#ROOT_PASS}" -ge 8 ] || die "hasło roota musi mieć co najmniej 8 znaków"
# Notes kontenera w Proxmoxie (Markdown): adresy i dane logowania do konsoli
make_notes() { # $1 = adres panelu (może być pusty)
	printf '**Brygadzista** — bot Telegrama do rozliczania dniówek\n\n'
	[ -z "$1" ] || printf -- '- Panel WWW: %s\n' "$1"
	printf -- '- Konsola kontenera (Proxmox → Konsola): użytkownik `root`, hasło `%s`\n' "$ROOT_PASS"
	printf -- '- Usługa działa jako użytkownik `brygadzista` (bez logowania), log: `/var/log/brygadzista.log`\n'
	printf -- '- Aktualizacje: panel WWW → System → Aktualizacje\n'
}

say "Tworzę kontener $CTID"
NET="name=eth0,bridge=$BRIDGE,ip=$IPCFG"
[ -n "$GW" ] && NET="$NET,gw=$GW"
pct create "$CTID" "$TPL_STORE:vztmpl/$TPL" \
	--hostname "$HOSTNAME_CT" --ostype alpine --unprivileged 1 \
	--cores 1 --memory "$MEM" --swap 0 --rootfs "$ROOT_STORE:$DISK" \
	--net0 "$NET" --onboot 1 --password "$ROOT_PASS" --description "$(make_notes "")"
pct start "$CTID"

say "Czekam na sieć w kontenerze"
ok=0
for _ in $(seq 1 40); do
	if pct exec "$CTID" -- sh -c 'apk update >/dev/null 2>&1'; then ok=1; break; fi
	sleep 3
done
[ "$ok" -eq 1 ] || die "kontener nie ma dostępu do repozytoriów Alpine (sprawdź sieć/DNS/bramę)"

say "Instaluję pakiety (doas, tzdata, ca-certificates, avahi do adresu .local)"
pct exec "$CTID" -- apk add --no-progress doas tzdata ca-certificates libcap-utils avahi dbus

say "Tworzę użytkownika i katalogi"
pct exec "$CTID" -- sh -eu -c '
	getent group brygadzista >/dev/null || addgroup -S brygadzista
	id brygadzista >/dev/null 2>&1 || adduser -S -D -H -h /var/lib/brygadzista -s /sbin/nologin -G brygadzista brygadzista
	mkdir -p /var/lib/brygadzista /usr/share/brygadzista
	chown brygadzista:brygadzista /var/lib/brygadzista && chmod 750 /var/lib/brygadzista
'

say "Instaluję program i panel WWW"
push_app "$CTID"
pct push "$CTID" "$DIR/brygadzista.initd" /etc/init.d/brygadzista --perms 0755

say "Reguła doas: tylko 'apk update', 'apk upgrade --no-progress' i pomocnik aktualizacji programu"
RULES="$WORK/rules"
CONF="$WORK/conf"
cat > "$RULES" <<'DOAS'
permit nopass brygadzista as root cmd apk args update
permit nopass brygadzista as root cmd apk args upgrade --no-progress
permit nopass brygadzista as root cmd /usr/local/sbin/brygadzista-update
DOAS
pct exec "$CTID" -- mkdir -p /etc/doas.d
pct push "$CTID" "$RULES" /etc/doas.d/brygadzista.conf --perms 0400
doas_check() {
	# dozwolone: apk update; zabronione: dowolne inne polecenie
	pct exec "$CTID" -- su -s /bin/sh brygadzista -c 'doas -n apk update >/dev/null 2>&1' || return 1
	pct exec "$CTID" -- su -s /bin/sh brygadzista -c 'doas -n apk add --simulate curl >/dev/null 2>&1' && return 2
	return 0
}
rc=0; doas_check || rc=$?
if [ "$rc" -eq 1 ]; then
	warn "doas nie czyta /etc/doas.d — dopisuję regułę do /etc/doas.conf"
	pct exec "$CTID" -- sh -eu -c "cat /etc/doas.d/brygadzista.conf >> /etc/doas.conf && chmod 0400 /etc/doas.conf"
	rc=0; doas_check || rc=$?
fi
case "$rc" in
	0) say "doas działa poprawnie (dozwolone tylko apk update/upgrade)";;
	2) warn "UWAGA: doas pozwala na więcej niż trzeba — sprawdź /etc/doas.conf i /etc/doas.d w kontenerze";;
	*) warn "reguła doas nie działa — komenda /aktualizuj w bocie nie zadziała (reszta bota tak)";;
esac

IP=$(pct exec "$CTID" -- sh -c "ip -4 -o addr show eth0 | awk '{print \$4}' | cut -d/ -f1" | head -1 | tr -d '\r')
[ -n "$IP" ] || IP="<adres-kontenera>"

panel_url() { if [ "$1" = 80 ]; then echo "http://$HOSTNAME_CT.local"; else echo "http://$HOSTNAME_CT.local:$1"; fi; }
PANEL_URL=$(panel_url "$PORT")

say "Włączam mDNS ($HOSTNAME_CT.local)"
pct exec "$CTID" -- sh -eu -c "
	sed -i 's/^#\?host-name=.*/host-name=$HOSTNAME_CT/; s/^#\?use-ipv6=.*/use-ipv6=no/' /etc/avahi/avahi-daemon.conf
	rc-update add dbus default >/dev/null; rc-update add avahi-daemon default >/dev/null
	rc-service dbus start >/dev/null; rc-service avahi-daemon start >/dev/null
" || warn "avahi się nie uruchomiło — panel będzie dostępny pod adresem IP"

say "Zapisuję konfigurację usługi (/etc/conf.d/brygadzista)"
cat > "$CONF" <<CONFD
# Konfiguracja usługi Brygadzista. Po zmianie: rc-service brygadzista restart
# Token działa tylko jako wartość początkowa — późniejsze zmiany tokena z panelu WWW zapisuje baza.
export BRYGADZISTA_TOKEN='$TOKEN'
export BRYGADZISTA_DB='/var/lib/brygadzista/brygadzista.db'
export BRYGADZISTA_TZ='$TZ_NAME'
export BRYGADZISTA_ADDR=':$PORT'
export BRYGADZISTA_WEB='/usr/share/brygadzista/index.html'
export BRYGADZISTA_PANEL_URL='$PANEL_URL'
CONFD
pct push "$CTID" "$CONF" /etc/conf.d/brygadzista --perms 0640
pct exec "$CTID" -- chown root:brygadzista /etc/conf.d/brygadzista

say "Włączam i uruchamiam usługę"
pct exec "$CTID" -- rc-update add brygadzista default
pct exec "$CTID" -- rc-service brygadzista start

say "Sprawdzam panel WWW"
wait_panel() {
	local i
	for i in $(seq 1 15); do
		pct exec "$CTID" -- wget -qO- "http://127.0.0.1:$PORT/api/state" >/dev/null 2>&1 && return 0
		sleep 2
	done
	return 1
}
up=0
wait_panel && up=1
if [ "$up" -ne 1 ] && [ "$PORT" = 80 ]; then
	warn "port 80 niedostępny dla zwykłego użytkownika w tym kontenerze — przełączam na 8080"
	PORT=8080; PANEL_URL=$(panel_url "$PORT")
	pct exec "$CTID" -- sed -i "s|^export BRYGADZISTA_ADDR=.*|export BRYGADZISTA_ADDR=':$PORT'|; s|^export BRYGADZISTA_PANEL_URL=.*|export BRYGADZISTA_PANEL_URL='$PANEL_URL'|" /etc/conf.d/brygadzista
	pct exec "$CTID" -- rc-service brygadzista restart
	wait_panel && up=1
fi
if [ "$up" -ne 1 ]; then
	warn "panel nie odpowiada — log usługi:"
	pct exec "$CTID" -- tail -n 20 /var/log/brygadzista.log || true
	die "instalacja zakończona z błędem (kontener $CTID zostaje do diagnozy)"
fi

PAIR=$(pct exec "$CTID" -- sh -c "grep -o '/start [0-9]\{6\}' /var/log/brygadzista.log | tail -1" 2>/dev/null | tr -d '\r' || true)
pct set "$CTID" --description "$(make_notes "$PANEL_URL (lub http://$IP$([ "$PORT" = 80 ] || echo ":$PORT"))")" || warn "nie udało się zapisać Notes kontenera"
cat <<DONE

$(printf '\033[1;32m')Gotowe.$(printf '\033[0m')
  Panel WWW:   $PANEL_URL  lub  http://$IP$([ "$PORT" = 80 ] || echo ":$PORT")   (tylko sieć lokalna, bez hasła)
  Kontener:    pct enter $CTID     log: /var/log/brygadzista.log
  Hasło roota: $ROOT_PASS   (zapisane też w Notes kontenera w Proxmoxie; służy do logowania w konsoli)
  Parowanie:   napisz do bota PRYWATNIE: ${PAIR:-/start KOD   (kod widać w panelu, zakładka System, i w logu)}
  Dalej:       dodaj bota do grupy i napisz tam /start
  Aktualizacja programu: bash install.sh --update $CTID   |   Alpine: komenda /aktualizuj w bocie
DONE
