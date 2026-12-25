#!/usr/bin/env sh
set -eu
ROOT="$(CDPATH= cd -- "$(dirname "$0")/../.." && pwd)"
for variant in standard routeros; do
  case "$variant" in
    standard) services="$ROOT/agent/services" ;;
    routeros) services="$ROOT/agent/routeros/services" ;;
  esac
  test -f "$services/mihomo/dependencies.d/agent"
  test ! -e "$services/agent/dependencies.d/mihomo"
done
TMP="$(mktemp -d)"
SERVICE_PID=
cleanup() {
  if [ -n "$SERVICE_PID" ]; then
    kill -TERM "$SERVICE_PID" 2>/dev/null || true
    wait "$SERVICE_PID" 2>/dev/null || true
  fi
  rm -rf "$TMP"
}
trap cleanup EXIT HUP INT TERM

cat > "$TMP/s5m-agent-stub" <<'STUB'
#!/usr/bin/env sh
[ "$#" -eq 1 ] && [ "$1" = "--validate-data-plane-before-service" ] || {
  echo "unexpected Agent service-gate argument: $*" >&2
  exit 2
}
state="$(cat "$S5M_TEST_STATE")"
case "$state" in
  managed|bootstrap_direct) exit 0 ;;
  *) exit 1 ;;
esac
STUB
chmod 0755 "$TMP/s5m-agent-stub"

cat > "$TMP/mihomo" <<'MIHOMO'
#!/usr/bin/env sh
echo start >> "$S5M_TEST_EVENTS"
trap 'echo stop >> "$S5M_TEST_EVENTS"; exit 0' TERM INT
while :; do sleep 1 & wait "$!" || true; done
MIHOMO
chmod 0755 "$TMP/mihomo"

wait_for_count() {
  expected="$1"
  event="$2"
  attempt=0
  while [ "$attempt" -lt 12 ]; do
    actual="$(grep -c "^$event$" "$S5M_TEST_EVENTS" 2>/dev/null || true)"
    [ "$actual" -ge "$expected" ] && return 0
    sleep 1
    attempt=$((attempt + 1))
  done
  echo "timed out waiting for $expected $event event(s); got $actual" >&2
  return 1
}

run_service_case() {
  name="$1"
  source="$2"
  mkdir -p "$TMP/$name/data/bin"
  : > "$TMP/$name/events"
  printf 'pending\n' > "$TMP/$name/state"

  if [ "$name" = standard ]; then
    sed "s|/usr/local/bin/mihomo|$TMP/mihomo|g; s|/app/s5m-agent|$TMP/s5m-agent-stub|g" "$source" > "$TMP/$name/run"
  else
    sed "s|/app/s5m-agent|$TMP/s5m-agent-stub|g" "$source" > "$TMP/$name/run"
    cp "$TMP/mihomo" "$TMP/$name/data/bin/mihomo"
  fi
  chmod 0755 "$TMP/$name/run"

  MIHOMO_HOME="$TMP/$name/data" S5M_TEST_STATE="$TMP/$name/state" S5M_TEST_EVENTS="$TMP/$name/events" sh "$TMP/$name/run" &
  SERVICE_PID=$!
  sleep 3
  if grep -q '^start$' "$TMP/$name/events"; then
    echo "$name s6 service started Mihomo while Pending" >&2
    return 1
  fi

  printf 'managed\n' > "$TMP/$name/state"
  S5M_TEST_STATE="$TMP/$name/state" S5M_TEST_EVENTS="$TMP/$name/events" wait_for_count 1 start
  cmdline="$(tr '\000' ' ' < "/proc/$SERVICE_PID/cmdline")"
  case "$cmdline" in
    *mihomo*) ;;
    *) echo "$name service did not exec into Mihomo; supervised command: $cmdline" >&2; return 1 ;;
  esac

  # s6-svc -d signals the supervised PID directly; after exec this is Mihomo,
  # not a shell-owned child process.
  kill -TERM "$SERVICE_PID"
  wait "$SERVICE_PID" 2>/dev/null || true
  SERVICE_PID=
  S5M_TEST_STATE="$TMP/$name/state" S5M_TEST_EVENTS="$TMP/$name/events" wait_for_count 1 stop

  # A fresh s6 service start while Locked remains gated. A later authorized
  # start passes the same gate and execs the actual Mihomo binary.
  printf 'locked\n' > "$TMP/$name/state"
  MIHOMO_HOME="$TMP/$name/data" S5M_TEST_STATE="$TMP/$name/state" S5M_TEST_EVENTS="$TMP/$name/events" sh "$TMP/$name/run" &
  SERVICE_PID=$!
  sleep 3
  starts="$(grep -c '^start$' "$TMP/$name/events" 2>/dev/null || true)"
  [ "$starts" -eq 1 ] || { echo "$name service restarted Mihomo while Locked" >&2; return 1; }

  printf 'managed\n' > "$TMP/$name/state"
  S5M_TEST_STATE="$TMP/$name/state" S5M_TEST_EVENTS="$TMP/$name/events" wait_for_count 2 start
  kill -TERM "$SERVICE_PID"
  wait "$SERVICE_PID" 2>/dev/null || true
  SERVICE_PID=
  S5M_TEST_STATE="$TMP/$name/state" S5M_TEST_EVENTS="$TMP/$name/events" wait_for_count 2 stop
}

run_service_case standard "$ROOT/agent/services/mihomo/run"
run_service_case routeros "$ROOT/agent/routeros/services/mihomo/run"
echo "Standard and RouterOS s6 Mihomo service lifecycle tests passed."
