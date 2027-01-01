#!/bin/sh
set -eu

MIHOMO_BIN="/usr/local/bin/mihomo.initial"
DEVICE="s5m-ci-tun"
TMP_DIR="$(mktemp -d /tmp/s5m-routeros-tun-smoke.XXXXXX)"
PID=""

cleanup() {
  if [ -n "$PID" ]; then
    kill -TERM "$PID" 2>/dev/null || true
    wait "$PID" 2>/dev/null || true
  fi
  ip link show "$DEVICE" >/dev/null 2>&1 && {
    echo "TUN device remained after Mihomo exit" >&2
    exit 1
  }
  rm -rf "$TMP_DIR"
}
trap cleanup EXIT HUP INT TERM

[ -c /dev/net/tun ] || { echo "/dev/net/tun is unavailable" >&2; exit 1; }
command -v ip >/dev/null 2>&1 || { echo "iproute2 is unavailable" >&2; exit 1; }
[ -x "$MIHOMO_BIN" ] || { echo "Mihomo binary is unavailable" >&2; exit 1; }

cat > "$TMP_DIR/config.yaml" <<EOF
log-level: info
mode: rule
ipv6: true
dns:
  enable: true
  ipv6: true
  fake-ip-range6: fdfe:dcba:9876::1/64
tun:
  enable: true
  device: $DEVICE
  stack: gvisor
  inet6-address:
    - fdfe:dcba:9876:1::1/126
  auto-route: false
  auto-redirect: false
  auto-detect-interface: false
  strict-route: false
rules:
  - MATCH,REJECT
EOF

"$MIHOMO_BIN" -t -d "$TMP_DIR" -f "$TMP_DIR/config.yaml"
"$MIHOMO_BIN" -d "$TMP_DIR" -f "$TMP_DIR/config.yaml" > "$TMP_DIR/run.log" 2>&1 &
PID="$!"

attempt=0
while [ "$attempt" -lt 50 ]; do
  if ip link show "$DEVICE" >/dev/null 2>&1 \
    && ip -4 addr show "$DEVICE" | grep -Fq "198.18.0.1/30" \
    && ip -6 addr show "$DEVICE" | grep -Fq "fdfe:dcba:9876:1::1/126"; then
    break
  fi
  if ! kill -0 "$PID" 2>/dev/null; then
    cat "$TMP_DIR/run.log" >&2
    echo "Mihomo exited before creating its TUN device" >&2
    exit 1
  fi
  attempt=$((attempt + 1))
  sleep 0.1
done

ip -details link show "$DEVICE"
ip -4 addr show "$DEVICE" | grep -F "198.18.0.1/30"
ip -6 addr show "$DEVICE" | grep -F "fdfe:dcba:9876:1::1/126"
grep -F "[TUN] Tun adapter listening at:" "$TMP_DIR/run.log"

kill -TERM "$PID"
wait "$PID"
PID=""
if ip link show "$DEVICE" >/dev/null 2>&1; then
  echo "Mihomo did not clean up its TUN device on exit" >&2
  exit 1
fi
echo "RouterOS managed gVisor TUN runtime smoke test passed."
