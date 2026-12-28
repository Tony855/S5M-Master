#!/usr/bin/env bash
set -Eeuo pipefail

ROOT="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../.." && pwd)"
MIHOMO_VERSION="v1.19.35"
MIHOMO_SHA256="798912cbd19709af3851cfa774870c60750f6475d78dbf3379b56c68cd81ed6f"
GEOSITE_URL="https://github.com/MetaCubeX/meta-rules-dat/releases/download/latest/geosite.dat"
GEOSITE_CHECKSUM_URL="${GEOSITE_URL}.sha256sum"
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
printf '%s  %s\n' "$MIHOMO_SHA256" "$TMP/mihomo.gz" | sha256sum --check
gzip --decompress --stdout "$TMP/mihomo.gz" > "$TMP/mihomo"
chmod 0755 "$TMP/mihomo"

curl --fail --location --retry 3 --retry-all-errors "$GEOSITE_URL" --output "$TMP/geosite.dat"
curl --fail --location --retry 3 --retry-all-errors "$GEOSITE_CHECKSUM_URL" --output "$TMP/geosite.dat.sha256sum"
(
  cd "$TMP"
  sha256sum --check geosite.dat.sha256sum
)

"$TMP/mihomo" -v | grep -Fq "$MIHOMO_VERSION"
(
  cd "$ROOT/server"
  GO_BIN="$(command -v go)"
  if [[ "${S5M_REQUIRE_TUN:-0}" == "1" ]]; then
    [[ -c /dev/net/tun ]] || { echo "S5M_REQUIRE_TUN=1 but /dev/net/tun is unavailable" >&2; exit 2; }
    if [[ $EUID -eq 0 ]]; then
      S5M_TEST_TUN=1 S5M_MIHOMO_BIN="$TMP/mihomo" S5M_GEOSITE_DAT="$TMP/geosite.dat" \
        "$GO_BIN" test ./internal/app -run '^TestMihomoDNSCoreIntegration$' -count=1 -v
    else
      sudo -n env "PATH=$PATH" "GOROOT=$(go env GOROOT)" "GOPATH=$(go env GOPATH)" "GOMODCACHE=$(go env GOMODCACHE)" \
        S5M_TEST_TUN=1 S5M_MIHOMO_BIN="$TMP/mihomo" S5M_GEOSITE_DAT="$TMP/geosite.dat" \
        "$GO_BIN" test ./internal/app -run '^TestMihomoDNSCoreIntegration$' -count=1 -v
    fi
  else
    S5M_MIHOMO_BIN="$TMP/mihomo" S5M_GEOSITE_DAT="$TMP/geosite.dat" \
      "$GO_BIN" test ./internal/app -run '^TestMihomoDNSCoreIntegration$' -count=1 -v
  fi
)
