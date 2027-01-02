#!/bin/sh
set -eu

IP_BIN="${S5M_ROUTEROS_IP_BIN:-ip}"
LAN_IFACE="${S5M_ROUTEROS_LAN_IFACE:-veth-s5m-lan}"
TUN_IFACE="${S5M_ROUTEROS_TUN_IFACE:-mihomo-tun}"
ROUTE_TABLE="${S5M_ROUTEROS_ROUTE_TABLE:-2022}"
POLICY_PRIORITY="${S5M_ROUTEROS_POLICY_PRIORITY:-10000}"
FAILSAFE_PRIORITY="${S5M_ROUTEROS_FAILSAFE_PRIORITY:-10001}"
SYSCTL_ROOT="${S5M_ROUTEROS_SYSCTL_ROOT:-/proc/sys}"
IPV6_TUN_ADDRESS="${S5M_ROUTEROS_IPV6_TUN_ADDRESS:-fdfe:dcba:9876:1::1/126}"

ip() {
  # Bypass this wrapper function when IP_BIN resolves to the default command name.
  command "$IP_BIN" "$@"
}

fail_closed_v4() {
  ip -4 route replace unreachable default table "$ROUTE_TABLE" >/dev/null 2>&1
}

fail_closed_v6() {
  ip -6 route replace unreachable default table "$ROUTE_TABLE" >/dev/null 2>&1
}

ensure_policy_rules_v4() {
  rules="$(ip -4 rule show)"
  current="$(printf '%s\n' "$rules" | awk -v p="${POLICY_PRIORITY}:" '$1 == p { $1=""; sub(/^ /, ""); print }')"
  if [ -n "$current" ]; then
    [ "$current" = "from all iif $LAN_IFACE lookup $ROUTE_TABLE" ] || {
      echo "RouterOS IPv4 policy rule priority $POLICY_PRIORITY is owned by another rule: $current" >&2
      return 1
    }
  else
    ip -4 rule add priority "$POLICY_PRIORITY" iif "$LAN_IFACE" lookup "$ROUTE_TABLE"
  fi

  rules="$(ip -4 rule show)"
  current="$(printf '%s\n' "$rules" | awk -v p="${FAILSAFE_PRIORITY}:" '$1 == p { $1=""; sub(/^ /, ""); print }')"
  if [ -n "$current" ]; then
    [ "$current" = "from all iif $LAN_IFACE unreachable" ] || {
      echo "RouterOS IPv4 fail-safe rule priority $FAILSAFE_PRIORITY is owned by another rule: $current" >&2
      return 1
    }
  else
    ip -4 rule add priority "$FAILSAFE_PRIORITY" iif "$LAN_IFACE" unreachable
  fi
}

ensure_policy_rules_v6() {
  rules="$(ip -6 rule show)"
  current="$(printf '%s\n' "$rules" | awk -v p="${POLICY_PRIORITY}:" '$1 == p { $1=""; sub(/^ /, ""); print }')"
  if [ -n "$current" ]; then
    [ "$current" = "from all iif $LAN_IFACE lookup $ROUTE_TABLE" ] || {
      echo "RouterOS IPv6 policy rule priority $POLICY_PRIORITY is owned by another rule: $current" >&2
      return 1
    }
  else
    ip -6 rule add priority "$POLICY_PRIORITY" iif "$LAN_IFACE" lookup "$ROUTE_TABLE"
  fi

  rules="$(ip -6 rule show)"
  current="$(printf '%s\n' "$rules" | awk -v p="${FAILSAFE_PRIORITY}:" '$1 == p { $1=""; sub(/^ /, ""); print }')"
  if [ -n "$current" ]; then
    [ "$current" = "from all iif $LAN_IFACE unreachable" ] || {
      echo "RouterOS IPv6 fail-safe rule priority $FAILSAFE_PRIORITY is owned by another rule: $current" >&2
      return 1
    }
  else
    ip -6 rule add priority "$FAILSAFE_PRIORITY" iif "$LAN_IFACE" unreachable
  fi
}

set_forwarding_v4() {
  value="$1"
  file="$SYSCTL_ROOT/net/ipv4/ip_forward"
  [ -f "$file" ] || { echo "IPv4 forwarding sysctl is unavailable in the Agent container" >&2; return 1; }
  printf '%s\n' "$value" > "$file"
}

set_forwarding_v6() {
  value="$1"
  file="$SYSCTL_ROOT/net/ipv6/conf/all/forwarding"
  [ -f "$file" ] || { echo "IPv6 forwarding sysctl is unavailable in the Agent container" >&2; return 1; }
  printf '%s\n' "$value" > "$file"
}

ipv6_lan_ready() {
  ip -o -6 addr show dev "$LAN_IFACE" 2>/dev/null | awk '$3 == "inet6" && $4 ~ /^fd[0-9a-f:]+\/64$/ { found=1 } END { exit !found }'
}

ipv6_tun_ready() {
  ip -o -6 addr show dev "$TUN_IFACE" 2>/dev/null | grep -Fq "$IPV6_TUN_ADDRESS"
}

initialize() {
  if ! ip link show dev "$LAN_IFACE" >/dev/null 2>&1; then
    fail_closed_v4 || true
    fail_closed_v6 || true
    set_forwarding_v4 0 >/dev/null 2>&1 || return 1
    set_forwarding_v6 0 >/dev/null 2>&1 || true
    echo "RouterOS LAN VETH $LAN_IFACE is not attached yet; forwarding remains disabled and the control plane may start" >&2
    return 0
  fi
  fail_closed_v4 || {
    set_forwarding_v4 0 >/dev/null 2>&1 || true
    set_forwarding_v6 0 >/dev/null 2>&1 || true
    echo "Unable to install unreachable IPv4 policy route; refusing forwarding" >&2
    return 1
  }
  if ! ensure_policy_rules_v4; then
    fail_closed_v4 || true
    set_forwarding_v4 0 >/dev/null 2>&1 || true
    set_forwarding_v6 0 >/dev/null 2>&1 || true
    echo "Unable to install IPv4 policy rules; forwarding remains disabled" >&2
    return 1
  fi
  if ! set_forwarding_v4 1; then
    fail_closed_v4 || true
    set_forwarding_v4 0 >/dev/null 2>&1 || true
    echo "Unable to enable IPv4 forwarding; refusing traffic steering" >&2
    return 1
  fi
  if ipv6_lan_ready; then
    fail_closed_v6 || {
      set_forwarding_v6 0 >/dev/null 2>&1 || true
      echo "Unable to install unreachable IPv6 policy route; IPv6 remains disabled" >&2
      return 0
    }
    if ensure_policy_rules_v6 && set_forwarding_v6 1; then
      echo "RouterOS F-scheme IPv6 forwarding initialized fail-closed: LAN=$LAN_IFACE table=$ROUTE_TABLE"
    else
      fail_closed_v6 || true
      set_forwarding_v6 0 >/dev/null 2>&1 || true
      echo "RouterOS F-scheme IPv6 prerequisites are incomplete; IPv6 forwarding remains disabled" >&2
    fi
  else
    set_forwarding_v6 0 >/dev/null 2>&1 || true
    echo "RouterOS F-scheme IPv6 VETH address is absent; IPv6 forwarding remains disabled" >&2
  fi
  echo "RouterOS F-scheme IPv4 forwarding initialized fail-closed: LAN=$LAN_IFACE table=$ROUTE_TABLE"
}

monitor() {
  initialized=0
  trap 'fail_closed_v4 || true; fail_closed_v6 || true; set_forwarding_v4 0 >/dev/null 2>&1 || true; set_forwarding_v6 0 >/dev/null 2>&1 || true' EXIT
  trap 'fail_closed_v4 || true; fail_closed_v6 || true; set_forwarding_v4 0 >/dev/null 2>&1 || true; set_forwarding_v6 0 >/dev/null 2>&1 || true; exit 0' HUP INT TERM
  while :; do
    if ! ip link show dev "$LAN_IFACE" >/dev/null 2>&1; then
      if [ "$initialized" = "1" ]; then
        echo "RouterOS LAN VETH $LAN_IFACE disappeared; disabling IPv4/IPv6 forwarding" >&2
        fail_closed_v4 || true
        fail_closed_v6 || true
        set_forwarding_v4 0 || return 1
        set_forwarding_v6 0 >/dev/null 2>&1 || true
        initialized=0
      fi
      sleep 1
      continue
    fi
    if [ "$initialized" != "1" ]; then
      initialize
      initialized=1
    fi
    ensure_policy_rules_v4
    if ip link show dev "$TUN_IFACE" >/dev/null 2>&1; then
      if ! ip -4 route replace default dev "$TUN_IFACE" table "$ROUTE_TABLE"; then
        echo "Failed to steer IPv4 LAN traffic to Mihomo TUN" >&2
        fail_closed_v4 || true
        set_forwarding_v4 0 || true
        return 1
      fi
    else
      fail_closed_v4 || {
        echo "Unable to restore unreachable IPv4 policy route" >&2
        set_forwarding_v4 0 || true
        return 1
      }
    fi

    if ipv6_lan_ready; then
      if ensure_policy_rules_v6 && set_forwarding_v6 1; then
        if ipv6_tun_ready; then
          if ! ip -6 route replace default dev "$TUN_IFACE" table "$ROUTE_TABLE"; then
            echo "Failed to steer IPv6 LAN traffic to Mihomo TUN; IPv6 remains fail-closed" >&2
            fail_closed_v6 || true
            set_forwarding_v6 0 >/dev/null 2>&1 || true
          fi
        else
          fail_closed_v6 || true
        fi
      else
        fail_closed_v6 || true
        set_forwarding_v6 0 >/dev/null 2>&1 || true
      fi
    else
      fail_closed_v6 >/dev/null 2>&1 || true
      set_forwarding_v6 0 >/dev/null 2>&1 || true
    fi

    if [ "${S5M_ROUTEROS_MONITOR_ONCE:-0}" = "1" ]; then
      return 0
    fi
    sleep 1
  done
}

case "${1:-}" in
  init) initialize ;;
  monitor) monitor ;;
  *)
    echo "Usage: $0 {init|monitor}" >&2
    exit 2
    ;;
esac
