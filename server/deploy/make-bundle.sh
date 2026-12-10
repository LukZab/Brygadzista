#!/usr/bin/env bash
# Buduje paczkę instalacyjną brygadzista-bundle.tar.gz (do skopiowania na host Proxmox).
# Wymaga: Go, tar. Uruchom z dowolnego miejsca w repozytorium (Git Bash / Linux / WSL).
set -euo pipefail
ROOT=$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)
OUT="${1:-$ROOT/brygadzista-bundle.tar.gz}"
STAGE=$(mktemp -d)
trap 'rm -rf "$STAGE"' EXIT
mkdir -p "$STAGE/brygadzista-bundle"
B="$STAGE/brygadzista-bundle"
( cd "$ROOT/server" && GOOS=linux GOARCH="${GOARCH:-amd64}" CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=${VERSION:-$(git -C "$ROOT" describe --tags --always 2>/dev/null || echo dev)}" -o "$B/brygadzista" ./cmd/brygadzista )
cp "$ROOT/server/web/index.html" "$B/index.html"
for f in install.sh brygadzista.initd brygadzista-update; do
	tr -d '\r' < "$ROOT/server/deploy/$f" > "$B/$f"   # pliki muszą mieć końce linii LF
done
chmod +x "$B/install.sh" "$B/brygadzista" "$B/brygadzista-update"
tar -C "$STAGE" -czf "$OUT" brygadzista-bundle
( cd "$(dirname "$OUT")" && sha256sum "$(basename "$OUT")" > "$OUT.sha256" )
echo "Gotowe: $OUT ($(du -h "$OUT" | cut -f1))"
cat <<NEXT

Na Proxmoxie (terminal hosta):
  scp $(basename "$OUT") root@<adres-proxmoxa>:/root/
  ssh root@<adres-proxmoxa>
  tar xzf brygadzista-bundle.tar.gz && bash brygadzista-bundle/install.sh
NEXT
