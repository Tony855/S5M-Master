#!/bin/sh
set -eu

IP_BIN="${S5M_ROUTEROS_IP_BIN:-ip}"
LAN_IFACE="${S5M_ROUTEROS_LAN_IFACE:-veth-s5m-lan}"
TUN_IFACE="${S5M_ROUTEROS_TUN_IFACE:-mihomo-tun}"
ROUTE_TABLE="${S5M_ROUTEROS_ROUTE_TABLE:-2022}"
POLICY_PRIORITY="${S5M_ROUTEROS_POLICY_PRIORITY:-10000}"
FAILSAFE_PRIORITY="${S5M_ROUTEROS_FAILSAFE_PRIORITY:-10001}"
SYSCTL_ROOT="${S5M_ROUTEROS_SYSCTL_ROOT:-/proc/sys}"

ip() {
  "$IP_BIN" "$@"
}

fail_closed() {
  ip -4 route replace unreachable default table "$ROUTE_TABLE" >/dev/null 2>&1
}

ensure_policy_rules() {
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

set_forwarding() {
  value="$1"
  ipv4_file="$SYSCTL_ROOT/net/ipv4/ip_forward"
  [ -f "$ipv4_file" ] || { echo "IPv4 forwarding sysctl is unavailable in the Agent container" >&2; return 1; }
  printf '%s\n' "$value" > "$ipv4_file"
}

initialize() {
  if ! ip link show dev "$LAN_IFACE" >/dev/null 2>&1; then
    echo "RouterOS LAN VETH $LAN_IFACE is not attached yet; forwarding remains disabled and the control plane may start" >&2
    return 0
  fi
  # Install an unreachable default before adding policy rules or enabling forwarding.
  fail_closed || {
    echo "Unable to install unreachable IPv4 policy route; refusing forwarding" >&2
    return 1
  }
  ensure_policy_rules
  set_forwarding 1
  echo "RouterOS F-scheme IPv4 forwarding initialized fail-closed: LAN=$LAN_IFACE table=$ROUTE_TABLE"
}

monitor() {
  initialized=0
  trap 'fail_closed || true; set_forwarding 0 >/dev/null 2>&1 || true' EXIT
  trap 'fail_closed || true; set_forwarding 0 >/dev/null 2>&1 || true; exit 0' HUP INT TERM
  while :; do
    if ! ip link show dev "$LAN_IFACE" >/dev/null 2>&1; then
      if [ "$initialized" = "1" ]; then
        echo "RouterOS LAN VETH $LAN_IFACE disappeared; disabling IPv4 forwarding" >&2
        fail_closed || true
        set_forwarding 0 || return 1
        initialized=0
      fi
      sleep 1
      continue
    fi
    if [ "$initialized" != "1" ]; then
      initialize
      initialized=1
    fi
    ensure_policy_rules
    if ip link show dev "$TUN_IFACE" >/dev/null 2>&1; then
      if ! ip -4 route replace default dev "$TUN_IFACE" table "$ROUTE_TABLE"; then
        echo "Failed to steer IPv4 LAN traffic to Mihomo TUN" >&2
        fail_closed || true
        set_forwarding 0 || true
        return 1
      fi
    else
      fail_closed || {
        echo "Unable to restore unreachable IPv4 policy route" >&2
        set_forwarding 0 || true
        return 1
      }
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
