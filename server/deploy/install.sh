#!/usr/bin/env bash
# Instalator Brygadzisty — uruchamiany w terminalu hosta Proxmox (jako root).
#
#   Nowa instalacja:    bash install.sh
#   Aktualizacja:       bash install.sh --update <CTID>
#
# Tworzy nieuprzywilejowany kontener LXC z Alpine Linux, instaluje w nim bota
# (statyczny plik Go), usługę OpenRC i wąską regułę doas dla `apk update/upgrade`.
# Skrypt leży w paczce razem z plikami: brygadzista (binarka), index.html, brygadzista.initd.
set -euo pipefail

DIR=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)

CTID="" HOSTNAME_CT="brygadzista" TPL_STORE="local" ROOT_STORE="local-lvm" BRIDGE="vmbr0"
IPCFG="dhcp" GW="" PORT="8080" MEM="128" DISK="2" TZ_NAME="Europe/Warsaw" TOKEN="" UPDATE_ID="" ASSUME_YES=0

say()  { printf '\033[1;32m==>\033[0m %s\n' "$*"; }
warn() { printf '\033[1;33m!!\033[0m %s\n' "$*" >&2; }
die()  { printf '\033[1;31mBŁĄD:\033[0m %s\n' "$*" >&2; exit 1; }

usage() {
	cat <<USG
Użycie: bash install.sh [opcje]
  --ctid N               numer kontenera (domyślnie: pierwszy wolny)
  --hostname NAZWA       nazwa hosta (domyślnie: brygadzista)
  --storage NAZWA        magazyn na dysk kontenera (domyślnie: local-lvm)
  --template-storage N   magazyn szablonów (domyślnie: local)
  --bridge NAZWA         mostek sieciowy (domyślnie: vmbr0)
  --ip CIDR|dhcp         adres IP, np. 192.168.1.50/24 (domyślnie: dhcp)
  --gw ADRES             brama (tylko przy statycznym IP)
  --port N               port panelu WWW (domyślnie: 8080)
  --mem MB               pamięć kontenera (domyślnie: 128)
  --disk GB              dysk kontenera (domyślnie: 2)
  --tz STREFA            strefa czasowa (domyślnie: Europe/Warsaw)
  --token TOKEN          token bota z @BotFather (bez tego skrypt zapyta)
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
		--update) UPDATE_ID="$2"; shift 2;;
		-y|--yes) ASSUME_YES=1; shift;;
		-h|--help) usage; exit 0;;
		*) usage; die "nieznana opcja: $1";;
	esac
done

[ "$(id -u)" -eq 0 ] || die "uruchom jako root na hoście Proxmox"
command -v pct >/dev/null || die "brak polecenia pct — to nie jest host Proxmox"
for f in brygadzista index.html brygadzista.initd; do
	[ -f "$DIR/$f" ] || die "w paczce brakuje pliku: $f"
done

push_app() { # $1 = CTID
	pct push "$1" "$DIR/brygadzista" /usr/local/bin/brygadzista.new --perms 0755
	pct exec "$1" -- mv /usr/local/bin/brygadzista.new /usr/local/bin/brygadzista
	pct push "$1" "$DIR/index.html" /usr/share/brygadzista/index.html --perms 0644
}

# ---------------------------------------------------------------- aktualizacja
if [ -n "$UPDATE_ID" ]; then
	pct status "$UPDATE_ID" | grep -q running || die "kontener $UPDATE_ID nie działa"
	say "Zatrzymuję usługę w kontenerze $UPDATE_ID"
	pct exec "$UPDATE_ID" -- rc-service brygadzista stop || true
	push_app "$UPDATE_ID"
	pct push "$UPDATE_ID" "$DIR/brygadzista.initd" /etc/init.d/brygadzista --perms 0755
	pct exec "$UPDATE_ID" -- rc-service brygadzista start
	say "Zaktualizowano. Dane (baza SQLite) nie zostały naruszone."
	exit 0
fi

# ------------------------------------------------------------- nowa instalacja
[ "$(dpkg --print-architecture 2>/dev/null || echo amd64)" = "amd64" ] || die "paczka zawiera binarkę amd64 — zbuduj paczkę dla architektury tego hosta"
[ -n "$CTID" ] || CTID=$(pvesh get /cluster/nextid)
pct status "$CTID" >/dev/null 2>&1 && die "kontener $CTID już istnieje (do aktualizacji użyj --update $CTID)"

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

say "Tworzę kontener $CTID"
NET="name=eth0,bridge=$BRIDGE,ip=$IPCFG"
[ -n "$GW" ] && NET="$NET,gw=$GW"
pct create "$CTID" "$TPL_STORE:vztmpl/$TPL" \
	--hostname "$HOSTNAME_CT" --ostype alpine --unprivileged 1 \
	--cores 1 --memory "$MEM" --swap 0 --rootfs "$ROOT_STORE:$DISK" \
	--net0 "$NET" --onboot 1 --description "Brygadzista — bot Telegrama do rozliczania dniówek"
pct start "$CTID"

say "Czekam na sieć w kontenerze"
ok=0
for _ in $(seq 1 40); do
	if pct exec "$CTID" -- sh -c 'apk update >/dev/null 2>&1'; then ok=1; break; fi
	sleep 3
done
[ "$ok" -eq 1 ] || die "kontener nie ma dostępu do repozytoriów Alpine (sprawdź sieć/DNS/bramę)"

say "Instaluję pakiety (doas, tzdata, ca-certificates)"
pct exec "$CTID" -- apk add --no-progress doas tzdata ca-certificates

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

say "Reguła doas: tylko 'apk update' i 'apk upgrade --no-progress'"
RULES=$(mktemp)
CONF=$(mktemp)
trap 'rm -f "$RULES" "$CONF"' EXIT
cat > "$RULES" <<'DOAS'
permit nopass brygadzista as root cmd apk args update
permit nopass brygadzista as root cmd apk args upgrade --no-progress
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

say "Zapisuję konfigurację usługi (/etc/conf.d/brygadzista)"
cat > "$CONF" <<CONFD
# Konfiguracja usługi Brygadzista. Po zmianie: rc-service brygadzista restart
# Token działa tylko jako wartość początkowa — późniejsze zmiany tokena z panelu WWW zapisuje baza.
export BRYGADZISTA_TOKEN='$TOKEN'
export BRYGADZISTA_DB='/var/lib/brygadzista/brygadzista.db'
export BRYGADZISTA_TZ='$TZ_NAME'
export BRYGADZISTA_ADDR=':$PORT'
export BRYGADZISTA_WEB='/usr/share/brygadzista/index.html'
export BRYGADZISTA_PANEL_URL='http://$IP:$PORT'
CONFD
pct push "$CTID" "$CONF" /etc/conf.d/brygadzista --perms 0640
pct exec "$CTID" -- chown root:brygadzista /etc/conf.d/brygadzista

say "Włączam i uruchamiam usługę"
pct exec "$CTID" -- rc-update add brygadzista default
pct exec "$CTID" -- rc-service brygadzista start

say "Sprawdzam panel WWW"
up=0
for _ in $(seq 1 20); do
	if pct exec "$CTID" -- wget -qO- "http://127.0.0.1:$PORT/api/state" >/dev/null 2>&1; then up=1; break; fi
	sleep 2
done
if [ "$up" -ne 1 ]; then
	warn "panel nie odpowiada — log usługi:"
	pct exec "$CTID" -- tail -n 20 /var/log/brygadzista.log || true
	die "instalacja zakończona z błędem (kontener $CTID zostaje do diagnozy)"
fi

PAIR=$(pct exec "$CTID" -- sh -c "grep -o '/start [0-9]\{6\}' /var/log/brygadzista.log | tail -1" 2>/dev/null | tr -d '\r' || true)
cat <<DONE

$(printf '\033[1;32m')Gotowe.$(printf '\033[0m')
  Panel WWW:   http://$IP:$PORT   (tylko sieć lokalna, bez hasła)
  Kontener:    pct enter $CTID     log: /var/log/brygadzista.log
  Parowanie:   napisz do bota PRYWATNIE: ${PAIR:-/start KOD   (kod widać w panelu, zakładka System, i w logu)}
  Dalej:       dodaj bota do grupy i napisz tam /start
  Aktualizacja programu: bash install.sh --update $CTID   |   Alpine: komenda /aktualizuj w bocie
DONE
