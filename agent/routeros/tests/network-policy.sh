#!/bin/sh
set -eu

ROOT="$(CDPATH= cd -- "$(dirname -- "$0")/../../.." && pwd)"
POLICY="$ROOT/agent/routeros/network-policy.sh"
TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT HUP INT TERM

mkdir -p "$TMP/bin" "$TMP/sys/net/ipv4" "$TMP/sys/net/ipv6/conf/all"
: > "$TMP/sys/net/ipv4/ip_forward"
: > "$TMP/sys/net/ipv6/conf/all/forwarding"
: > "$TMP/v4.rules"
: > "$TMP/v6.rules"
: > "$TMP/ip.log"

cat > "$TMP/bin/ip" <<'FAKE_IP'
#!/bin/sh
set -eu
printf '%s\n' "$*" >> "$FAKE_IP_LOG"
case "$*" in
  "link show dev veth-s5m-lan")
    [ "${FAKE_MISSING_LAN:-0}" != "1" ]
    ;;
  "link show dev mihomo-tun")
    [ "${FAKE_TUN_PRESENT:-0}" = "1" ]
    ;;
  "-4 rule show")
    cat "$FAKE_V4_RULES"
    ;;
  "-6 rule show")
    cat "$FAKE_V6_RULES"
    ;;
  "-4 rule add priority "*)
    printf '%s\n' "${*:4}" | awk '{printf "10000: from all iif %s lookup %s\n", $2, $4}' >> "$FAKE_V4_RULES"
    ;;
  "-6 rule add priority "*)
    if printf '%s\n' "$*" | grep -q 'unreachable$'; then
      printf '%s\n' "$*" | awk '{printf "10001: from all iif %s unreachable\n", $8}' >> "$FAKE_V6_RULES"
    else
      printf '%s\n' "$*" | awk '{printf "10000: from all iif %s lookup %s\n", $8, $10}' >> "$FAKE_V6_RULES"
    fi
    ;;
  "-4 route replace "*|"-6 route replace "*)
    exit 0
    ;;
  "-4 rule add priority 10000 iif "*)
    printf '%s\n' "$*" | awk '{printf "10000: from all iif %s lookup %s\n", $8, $10}' >> "$FAKE_V4_RULES"
    ;;
  "-4 rule add priority 10001 iif "*)
    printf '%s\n' "$*" | awk '{printf "10001: from all iif %s unreachable\n", $8}' >> "$FAKE_V4_RULES"
    ;;
  "-6 rule add priority 10000 iif "*)
    printf '%s\n' "$*" | awk '{printf "10000: from all iif %s lookup %s\n", $8, $10}' >> "$FAKE_V6_RULES"
    ;;
  "-6 rule add priority 10001 iif "*)
    printf '%s\n' "$*" | awk '{printf "10001: from all iif %s unreachable\n", $8}' >> "$FAKE_V6_RULES"
    ;;
  *)
    echo "unexpected fake ip call: $*" >&2
    exit 90
    ;;
esac
FAKE_IP
chmod 0755 "$TMP/bin/ip"

export S5M_ROUTEROS_IP_BIN="$TMP/bin/ip"
export S5M_ROUTEROS_SYSCTL_ROOT="$TMP/sys"
export FAKE_IP_LOG="$TMP/ip.log"
export FAKE_V4_RULES="$TMP/v4.rules"
export FAKE_V6_RULES="$TMP/v6.rules"

sh "$POLICY" init
[ "$(cat "$TMP/sys/net/ipv4/ip_forward")" = "1" ]
[ "$(cat "$TMP/sys/net/ipv6/conf/all/forwarding")" = "1" ]
grep -Fq -- "-4 route replace unreachable default table 2022" "$TMP/ip.log"
grep -Fq -- "-6 route replace unreachable default table 2022" "$TMP/ip.log"
grep -Fq "10000: from all iif veth-s5m-lan lookup 2022" "$TMP/v4.rules"
grep -Fq "10001: from all iif veth-s5m-lan unreachable" "$TMP/v4.rules"
grep -Fq "10000: from all iif veth-s5m-lan lookup 2022" "$TMP/v6.rules"
grep -Fq "10001: from all iif veth-s5m-lan unreachable" "$TMP/v6.rules"

: > "$TMP/ip.log"
FAKE_TUN_PRESENT=1 S5M_ROUTEROS_MONITOR_ONCE=1 sh "$POLICY" monitor
grep -Fq -- "-4 route replace default dev mihomo-tun table 2022" "$TMP/ip.log"
grep -Fq -- "-6 route replace default dev mihomo-tun table 2022" "$TMP/ip.log"
# The monitor's exit trap must restore the unreachable defaults.
grep -Fq -- "-4 route replace unreachable default table 2022" "$TMP/ip.log"
grep -Fq -- "-6 route replace unreachable default table 2022" "$TMP/ip.log"

if FAKE_MISSING_LAN=1 sh "$POLICY" init >/dev/null 2>&1; then
  echo "missing LAN VETH must fail closed" >&2
  exit 1
fi

echo "RouterOS F-scheme policy-routing tests passed."
