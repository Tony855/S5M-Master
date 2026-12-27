#!/usr/bin/env bash
set -Eeuo pipefail

ROOT="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../.." && pwd)"
MIHOMO_VERSION="v1.19.31"
MIHOMO_SHA256="04cf9f09671704f839ddbee2e93069dc831a4123a75281e725d1d96ab9ac1afc"
TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT HUP INT TERM

case "$(uname -m)" in
  x86_64|amd64)
    ASSET="mihomo-linux-amd64-compatible-${MIHOMO_VERSION}.gz"
    ;;
  *)
    echo "Pinned Mihomo DNS integration runner currently supports Linux AMD64 only." >&2
    exit 2
    ;;
esac

curl --fail --location --retry 3 --retry-all-errors \
  "https://github.com/MetaCubeX/mihomo/releases/download/${MIHOMO_VERSION}/${ASSET}" \
  --output "$TMP/mihomo.gz"
printf '%s  %s\n' "$MIHOMO_SHA256" "$TMP/mihomo.gz" | sha256sum --check --status
gzip --decompress --stdout "$TMP/mihomo.gz" > "$TMP/mihomo"
chmod 0755 "$TMP/mihomo"

"$TMP/mihomo" -v | grep -Fq "$MIHOMO_VERSION"
(
  cd "$ROOT/server"
  S5M_MIHOMO_BIN="$TMP/mihomo" go test ./internal/app \
    -run '^TestMihomoDNSCoreIntegration$' -count=1 -v
)
