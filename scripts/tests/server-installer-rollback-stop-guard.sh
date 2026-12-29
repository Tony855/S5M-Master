#!/usr/bin/env bash
# Execute the exact rollback stop-guard helper extracted from the installer.
# This exercises fail-closed service-state decisions without touching host units.
set -Eeuo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
SOURCE="$ROOT/scripts/server-installer/20-transaction.sh"
TMP="$(mktemp -d)"
trap 'rm -rf -- "$TMP"' EXIT
mkdir -p "$TMP/bin"

python3 - "$SOURCE" "$TMP/rollback-stop-guard.sh" <<'PY'
from pathlib import Path
import sys

source = Path(sys.argv[1]).read_text(encoding="utf-8")
start = source.index("  _rollback_stop_service() {")
end_marker = '\n  }\n  echo "❌ 安装失败'
end = source.index(end_marker, start)
helper = source[start + 2:end + 4]
if not helper.startswith("_rollback_stop_service() {") or not helper.rstrip().endswith("}"):
    raise SystemExit("could not isolate the exact _rollback_stop_service helper")
Path(sys.argv[2]).write_text(helper + "\n", encoding="utf-8")
PY

cat > "$TMP/bin/systemctl" <<'MOCK'
#!/usr/bin/env bash
set -Eeuo pipefail
case "${1:-}" in
  show)
    [[ "${SHOW_FAIL:-0}" != "1" ]] || exit 1
    cat "$STATE_FILE"
    ;;
  stop)
    printf 'stop %s\n' "${2:-}" >> "$CALL_LOG"
    [[ "${STOP_MODE:-stop}" != "fail" ]] || exit 1
    if [[ "${STOP_MODE:-stop}" == "stop" ]]; then
      printf 'inactive' > "$STATE_FILE"
    fi
    ;;
  *)
    echo "unexpected systemctl invocation: $*" >&2
    exit 90
    ;;
esac
MOCK
chmod 0755 "$TMP/bin/systemctl"

run_case() {
  local name="$1" initial_state="$2" stop_mode="$3" show_fail="$4"
  local expected_status="$5" expected_stops="$6" expected_errors="$7"
  printf '%s' "$initial_state" > "$TMP/state"
  : > "$TMP/calls"
  if ! env \
    PATH="$TMP/bin:$PATH" \
    STATE_FILE="$TMP/state" \
    CALL_LOG="$TMP/calls" \
    STOP_MODE="$stop_mode" \
    SHOW_FAIL="$show_fail" \
    HELPER_FILE="$TMP/rollback-stop-guard.sh" \
    EXPECTED_STATUS="$expected_status" \
    EXPECTED_STOPS="$expected_stops" \
    EXPECTED_ERRORS="$expected_errors" \
    bash -Eeuo pipefail -c '
      source "$HELPER_FILE"
      ROLLBACK_ERRORS=()
      _record_rollback_error() { ROLLBACK_ERRORS+=("$1"); }
      if _rollback_stop_service "stop S5M-Server before restore" "s5m-server"; then
        result=0
      else
        result=$?
      fi
      [[ "$result" -eq "$EXPECTED_STATUS" ]]
      [[ "${#ROLLBACK_ERRORS[@]}" -eq "$EXPECTED_ERRORS" ]]
      stop_calls="$(grep -c "^stop " "$CALL_LOG" || true)"
      [[ "$stop_calls" -eq "$EXPECTED_STOPS" ]]
    '; then
    echo "❌ rollback stop-guard case failed: $name" >&2
    exit 1
  fi
  printf '✓ %s\n' "$name"
}

run_case "inactive service is already safe; no stop attempted" inactive stop 0 0 0 0
run_case "failed service is treated as stopped; no stop attempted" failed stop 0 0 0 0
run_case "active service is stopped and rechecked" active stop 0 0 1 0
run_case "failed stop command blocks restoration" active fail 0 1 1 1
run_case "successful stop without inactive confirmation blocks restoration" active remain 0 1 1 1
run_case "activating state is ambiguous and blocks restoration" activating stop 0 1 0 1
run_case "unreadable service state blocks restoration" active stop 1 1 0 1

echo "Installer rollback service-stop guard runtime tests passed."
