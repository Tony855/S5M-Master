#!/usr/bin/env sh
set -eu
ROOT="$(CDPATH= cd -- "$(dirname "$0")/../.." && pwd)"
TMP="$(mktemp -d)"
SUPERVISOR_PID=
cleanup() {
  if [ -n "$SUPERVISOR_PID" ]; then kill -TERM "$SUPERVISOR_PID" 2>/dev/null || true; wait "$SUPERVISOR_PID" 2>/dev/null || true; fi
  rm -rf "$TMP"
}
trap cleanup EXIT HUP INT TERM
cat > "$TMP/s5m-agent-stub" <<'STUB'
#!/usr/bin/env sh
case "$1" in
  --validate-data-plane-before-service|--validate-data-plane-live)
    state="$(cat "$S5M_TEST_STATE")"
    case "$state" in managed|bootstrap_direct) exit 0 ;; *) exit 1 ;; esac
    ;;
  *) echo "unexpected Agent supervisor argument: $1" >&2; exit 2 ;;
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
  expected="$1"; event="$2"; attempt=0
  while [ "$attempt" -lt 12 ]; do
    actual="$(grep -c "^\${event}$" "$S5M_TEST_EVENTS" 2>/dev/null || true)"
    [ "$actual" -ge "$expected" ] && return 0
    sleep 1; attempt=$((attempt + 1))
  done
  echo "timed out waiting for \${expected} \${event} event(s); got \${actual}" >&2
  return 1
}
run_supervisor_case() {
  name="$1"; source="$2"
  mkdir -p "$TMP/$name/data/bin"
  : > "$TMP/$name/events"
  printf 'pending\n' > "$TMP/$name/state"
  if [ "$name" = standard ]; then
    sed "s|/usr/local/bin/mihomo|$TMP/$name/mihomo|g; s|/app/s5m-agent|$TMP/s5m-agent-stub|g" "$source" > "$TMP/$name/run"
  else
    sed "s|/app/s5m-agent|$TMP/s5m-agent-stub|g" "$source" > "$TMP/$name/run"
    cp "$TMP/mihomo" "$TMP/$name/data/bin/mihomo"
  fi
  chmod 0755 "$TMP/$name/run"
  (
    MIHOMO_HOME="$TMP/$name/data" S5M_TEST_STATE="$TMP/$name/state" S5M_TEST_EVENTS="$TMP/$name/events" sh "$TMP/$name/run"
  ) &
  SUPERVISOR_PID=$!
  sleep 3
  if grep -q '^start$' "$TMP/$name/events"; then echo "$name supervisor started Mihomo while Pending" >&2; return 1; fi
  printf 'managed\n' > "$TMP/$name/state"
  S5M_TEST_STATE="$TMP/$name/state" S5M_TEST_EVENTS="$TMP/$name/events" wait_for_count 1 start
  printf 'locked\n' > "$TMP/$name/state"
  S5M_TEST_STATE="$TMP/$name/state" S5M_TEST_EVENTS="$TMP/$name/events" wait_for_count 1 stop
  sleep 3
  starts="$(grep -c '^start$' "$TMP/$name/events" 2>/dev/null || true)"
  stops="$(grep -c '^stop$' "$TMP/$name/events" 2>/dev/null || true)"
  if [ "$starts" -ne 1 ] || [ "$stops" -ne 1 ]; then echo "$name supervisor did not remain stopped after Locked: starts=$starts stops=$stops" >&2; return 1; fi
  kill -TERM "$SUPERVISOR_PID" 2>/dev/null || true
  wait "$SUPERVISOR_PID" 2>/dev/null || true
  SUPERVISOR_PID=
}
run_supervisor_case standard "$ROOT/agent/services/mihomo/run"
run_supervisor_case routeros "$ROOT/agent/routeros/services/mihomo/run"
echo "Standard and RouterOS Mihomo supervisor fail-stop integration tests passed."
