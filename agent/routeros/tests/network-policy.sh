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
  "-4 rule add priority 10000 iif "*)
    printf '10000: from all iif %s lookup %s\n' "$7" "$9" >> "$FAKE_V4_RULES"
    ;;
  "-4 rule add priority 10001 iif "*)
    printf '10001: from all iif %s unreachable\n' "$7" >> "$FAKE_V4_RULES"
    ;;
  "-6 rule add priority 10000 iif "*)
    printf '10000: from all iif %s lookup %s\n' "$7" "$9" >> "$FAKE_V6_RULES"
    ;;
  "-6 rule add priority 10001 iif "*)
    printf '10001: from all iif %s unreachable\n' "$7" >> "$FAKE_V6_RULES"
    ;;
  "-o -6 addr show dev veth-s5m-lan")
    [ "${FAKE_IPV6_LAN:-0}" = "1" ] && printf '7: veth-s5m-lan inet6 fdab:1234:5678::254/64 scope global\n'
    ;;
  "-o -6 addr show dev mihomo-tun")
    [ "${FAKE_IPV6_TUN:-0}" = "1" ] && printf '8: mihomo-tun inet6 fdfe:dcba:9876:1::1/126 scope global\n'
    ;;
  "-4 route replace "*)
    exit 0
    ;;
  "-6 route replace "*)
    exit 0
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

FAKE_IPV6_LAN=1 sh "$POLICY" init
[ "$(cat "$TMP/sys/net/ipv4/ip_forward")" = "1" ]
[ "$(cat "$TMP/sys/net/ipv6/conf/all/forwarding")" = "1" ]
grep -Fq -- "-4 route replace unreachable default table 2022" "$TMP/ip.log"
grep -Fq -- "-6 route replace unreachable default table 2022" "$TMP/ip.log"
grep -Fq "10000: from all iif veth-s5m-lan lookup 2022" "$TMP/v4.rules"
grep -Fq "10001: from all iif veth-s5m-lan unreachable" "$TMP/v4.rules"
grep -Fq "10000: from all iif veth-s5m-lan lookup 2022" "$TMP/v6.rules"
grep -Fq "10001: from all iif veth-s5m-lan unreachable" "$TMP/v6.rules"

: > "$TMP/ip.log"
FAKE_TUN_PRESENT=1 FAKE_IPV6_LAN=1 FAKE_IPV6_TUN=1 S5M_ROUTEROS_MONITOR_ONCE=1 sh "$POLICY" monitor
grep -Fq -- "-4 route replace default dev mihomo-tun table 2022" "$TMP/ip.log"
grep -Fq -- "-6 route replace default dev mihomo-tun table 2022" "$TMP/ip.log"
grep -Fq -- "-4 route replace unreachable default table 2022" "$TMP/ip.log"
grep -Fq -- "-6 route replace unreachable default table 2022" "$TMP/ip.log"
[ "$(cat "$TMP/sys/net/ipv4/ip_forward")" = "0" ]
[ "$(cat "$TMP/sys/net/ipv6/conf/all/forwarding")" = "0" ]

: > "$TMP/ip.log"
: > "$TMP/sys/net/ipv4/ip_forward"
: > "$TMP/sys/net/ipv6/conf/all/forwarding"
FAKE_IPV6_LAN=1 FAKE_TUN_PRESENT=0 S5M_ROUTEROS_MONITOR_ONCE=1 sh "$POLICY" monitor
grep -Fq -- "-6 route replace unreachable default table 2022" "$TMP/ip.log"
! grep -Fq -- "-6 route replace default dev mihomo-tun table 2022" "$TMP/ip.log"
[ "$(cat "$TMP/sys/net/ipv6/conf/all/forwarding")" = "0" ]

: > "$TMP/sys/net/ipv4/ip_forward"
: > "$TMP/sys/net/ipv6/conf/all/forwarding"
FAKE_IPV6_LAN=0 sh "$POLICY" init
[ "$(cat "$TMP/sys/net/ipv4/ip_forward")" = "1" ]
[ "$(cat "$TMP/sys/net/ipv6/conf/all/forwarding")" = "0" ]

: > "$TMP/sys/net/ipv4/ip_forward"
FAKE_MISSING_LAN=1 sh "$POLICY" init >/dev/null 2>&1
[ "$(cat "$TMP/sys/net/ipv4/ip_forward")" = "0" ]
[ "$(cat "$TMP/sys/net/ipv6/conf/all/forwarding")" = "0" ]

# The default IP_BIN value is the command name "ip". Verify the wrapper
# dispatches to PATH's external binary instead of recursively calling itself.
unset S5M_ROUTEROS_IP_BIN
: > "$TMP/ip.log"
PATH="$TMP/bin:$PATH" sh "$POLICY" init
grep -Fq -- "link show dev veth-s5m-lan" "$TMP/ip.log"

# An explicit injected binary remains supported for deterministic tests.
S5M_ROUTEROS_IP_BIN="$TMP/bin/ip" sh "$POLICY" init

echo "RouterOS F-scheme IPv4/IPv6 policy-routing tests passed."
