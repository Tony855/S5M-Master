#!/usr/bin/env bash
set -Eeuo pipefail

ROOT="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../.." && pwd)"
MIHOMO_VERSION="v1.19.31"
MIHOMO_SHA256="04cf9f09671704f839ddbee2e93069dc831a4123a75281e725d1d96ab9ac1afc"
GEOSITE_URL="https://github.com/MetaCubeX/meta-rules-dat/releases/download/latest/geosite.dat"
GEOSITE_SHA256="1539862baf6ba6116a7021f47cc1966da4df3f8422f38fb7d17791e81b7a2cd6"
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

curl --fail --location --retry 3 --retry-all-errors "$GEOSITE_URL" --output "$TMP/geosite.dat"
printf '%s  %s\n' "$GEOSITE_SHA256" "$TMP/geosite.dat" | sha256sum --check --status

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
