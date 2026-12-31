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
command -v s6-supervise >/dev/null
command -v s6-svc >/dev/null
command -v s6-svwait >/dev/null
command -v s6-svstat >/dev/null

TMP="$(mktemp -d)"
SUPERVISOR_PID=
SERVICE_DIR=
cleanup() {
  if [ -n "$SERVICE_DIR" ]; then
    s6-svc -d "$SERVICE_DIR" 2>/dev/null || true
  fi
  if [ -n "$SUPERVISOR_PID" ]; then
    kill -TERM "$SUPERVISOR_PID" 2>/dev/null || true
    wait "$SUPERVISOR_PID" 2>/dev/null || true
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

# RouterOS data-plane startup retries MMDB bootstrap before the Agent gate.
# Provide a deterministic success stub so this lifecycle test exercises s6
# supervision rather than the image's external MMDB bootstrap implementation.
cat > "$TMP/mmdb-bootstrap-stub" <<'MMDB'
#!/usr/bin/env sh
exit 0
MMDB
chmod 0755 "$TMP/mmdb-bootstrap-stub"

cat > "$TMP/mihomo" <<'MIHOMO'
#!/usr/bin/env sh
echo "$$" > "$S5M_TEST_MIHOMO_PID"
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
  mkdir -p "$TMP/$name/data/bin" "$TMP/$name/service"
  : > "$TMP/$name/events"
  printf 'pending\n' > "$TMP/$name/state"

  if [ "$name" = standard ]; then
    sed "s|/usr/local/bin/mihomo|$TMP/mihomo|g; s|/app/s5m-agent|$TMP/s5m-agent-stub|g; s|^#!/command/with-contenv sh$|#!/bin/sh|" "$source" > "$TMP/$name/service/run"
  else
    sed "s|/app/s5m-agent|$TMP/s5m-agent-stub|g; s|/usr/local/bin/s5m-mmdb-bootstrap|$TMP/mmdb-bootstrap-stub|g; s|^#!/command/with-contenv sh$|#!/bin/sh|" "$source" > "$TMP/$name/service/run"
    cp "$TMP/mihomo" "$TMP/$name/data/bin/mihomo"
  fi
  chmod 0755 "$TMP/$name/service/run"

  SERVICE_DIR="$TMP/$name/service"
  MIHOMO_HOME="$TMP/$name/data" S5M_TEST_STATE="$TMP/$name/state" S5M_TEST_EVENTS="$TMP/$name/events" S5M_TEST_MIHOMO_PID="$TMP/$name/mihomo.pid" s6-supervise "$SERVICE_DIR" &
  SUPERVISOR_PID=$!
  # s6-supervise creates supervise/status asynchronously. s6-svwait treats
  # a missing status file as fatal, so wait for the control directory before
  # asking s6 to wait for the service state.
  attempt=0
  while [ ! -e "$SERVICE_DIR/supervise/status" ]; do
    if ! kill -0 "$SUPERVISOR_PID" 2>/dev/null; then
      echo "$name s6-supervise exited before creating supervise/status" >&2
      return 1
    fi
    if [ "$attempt" -ge 100 ]; then
      echo "$name s6-supervise did not create supervise/status" >&2
      find "$SERVICE_DIR" -maxdepth 2 -print >&2 2>/dev/null || true
      return 1
    fi
    sleep 0.1
    attempt=$((attempt + 1))
  done
  s6-svwait -u -t 10000 "$SERVICE_DIR"
  sleep 2
  if grep -q '^start$' "$TMP/$name/events"; then
    echo "$name s6 service started Mihomo while Pending" >&2
    return 1
  fi

  printf 'managed\n' > "$TMP/$name/state"
  S5M_TEST_STATE="$TMP/$name/state" S5M_TEST_EVENTS="$TMP/$name/events" wait_for_count 1 start
  supervised_pid="$(s6-svstat -o pid "$SERVICE_DIR")"
  mihomo_pid="$(cat "$TMP/$name/mihomo.pid")"
  [ "$supervised_pid" = "$mihomo_pid" ] || {
    echo "$name s6 supervises PID $supervised_pid, but Mihomo PID is $mihomo_pid" >&2
    return 1
  }

  # s6-svc -d must stop the actual Mihomo process, not a shell-owned child.
  s6-svc -d "$SERVICE_DIR"
  s6-svwait -D -t 10000 "$SERVICE_DIR"
  S5M_TEST_STATE="$TMP/$name/state" S5M_TEST_EVENTS="$TMP/$name/events" wait_for_count 1 stop

  # Restart while Locked stays gated; an authorized transition starts Mihomo.
  printf 'locked\n' > "$TMP/$name/state"
  s6-svc -u "$SERVICE_DIR"
  s6-svwait -u -t 10000 "$SERVICE_DIR"
  sleep 3
  starts="$(grep -c '^start$' "$TMP/$name/events" 2>/dev/null || true)"
  [ "$starts" -eq 1 ] || { echo "$name service restarted Mihomo while Locked" >&2; return 1; }

  printf 'managed\n' > "$TMP/$name/state"
  S5M_TEST_STATE="$TMP/$name/state" S5M_TEST_EVENTS="$TMP/$name/events" wait_for_count 2 start
  supervised_pid="$(s6-svstat -o pid "$SERVICE_DIR")"
  mihomo_pid="$(cat "$TMP/$name/mihomo.pid")"
  [ "$supervised_pid" = "$mihomo_pid" ] || {
    echo "$name restarted s6 PID $supervised_pid does not match Mihomo PID $mihomo_pid" >&2
    return 1
  }
  s6-svc -d "$SERVICE_DIR"
  s6-svwait -D -t 10000 "$SERVICE_DIR"
  S5M_TEST_STATE="$TMP/$name/state" S5M_TEST_EVENTS="$TMP/$name/events" wait_for_count 2 stop

  kill -TERM "$SUPERVISOR_PID" 2>/dev/null || true
  wait "$SUPERVISOR_PID" 2>/dev/null || true
  SUPERVISOR_PID=
  SERVICE_DIR=
}

run_service_case standard "$ROOT/agent/services/mihomo/run"
run_service_case routeros "$ROOT/agent/routeros/services/mihomo/run"
echo "Standard and RouterOS s6 Mihomo service lifecycle tests passed."
