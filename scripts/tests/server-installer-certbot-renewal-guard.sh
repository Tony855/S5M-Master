#!/usr/bin/env bash
set -Eeuo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
source "$ROOT/scripts/lib/certbot-renewal-guard.sh"

TMP="$(mktemp -d)"
trap 'rm -rf -- "$TMP"' EXIT
mkdir -p "$TMP/bin"
export CALL_LOG="$TMP/calls"
export SERVICE_STATE_SEQUENCE="$TMP/service-states"
export STOP_FAIL=0 TIMER_REMAINS_ACTIVE=0 SERVICE_STUCK=0
cat > "$TMP/bin/systemctl" <<'MOCK'
#!/usr/bin/env bash
set -Eeuo pipefail
printf '%s\n' "$*" >> "$CALL_LOG"
case "$*" in
  "stop certbot.timer")
    [[ "$STOP_FAIL" == 0 ]] || exit 1
    ;;
  "is-active --quiet certbot.timer")
    [[ "$TIMER_REMAINS_ACTIVE" == 1 ]] && exit 0
    exit 3
    ;;
  "show --property=ActiveState --value certbot.service")
    if [[ "$SERVICE_STUCK" == 1 ]]; then
      printf 'active\n'
    elif [[ ! -s "$SERVICE_STATE_SEQUENCE" ]]; then
      printf 'active\n' > "$SERVICE_STATE_SEQUENCE"
      printf 'active\n'
    else
      printf 'inactive\n'
    fi
    ;;
  *)
    echo "unexpected systemctl invocation: $*" >&2
    exit 99
    ;;
esac
MOCK
cat > "$TMP/bin/sleep" <<'MOCK'
#!/usr/bin/env bash
exit 0
MOCK
chmod 0755 "$TMP/bin/systemctl" "$TMP/bin/sleep"
PATH="$TMP/bin:$PATH"

# An in-flight renewal must finish after the timer is stopped, before success.
s5m_pause_certbot_renewal 3
[[ "$(sed -n '1p' "$CALL_LOG")" == "stop certbot.timer" ]]
[[ "$(sed -n '2p' "$CALL_LOG")" == "is-active --quiet certbot.timer" ]]
[[ "$(sed -n '3p' "$CALL_LOG")" == "show --property=ActiveState --value certbot.service" ]]
[[ "$(sed -n '4p' "$CALL_LOG")" == "show --property=ActiveState --value certbot.service" ]]

# A timer that cannot be stopped is a hard failure.
: > "$CALL_LOG"
STOP_FAIL=1
if s5m_pause_certbot_renewal 2; then
  echo "Expected timer stop failure." >&2
  exit 1
fi
STOP_FAIL=0

# Do not mutate certificate assets while the timer remains active.
: > "$CALL_LOG"
TIMER_REMAINS_ACTIVE=1
if s5m_pause_certbot_renewal 2; then
  echo "Expected active timer verification failure." >&2
  exit 1
fi
TIMER_REMAINS_ACTIVE=0

# Never kill a stuck renewal; fail after the bounded wait.
: > "$CALL_LOG"
: > "$SERVICE_STATE_SEQUENCE"
SERVICE_STUCK=1
if s5m_pause_certbot_renewal 2; then
  echo "Expected active Certbot service timeout." >&2
  exit 1
fi

# Reject invalid timeout values before invoking systemctl.
: > "$CALL_LOG"
if s5m_pause_certbot_renewal 0; then
  echo "Expected invalid timeout to be rejected." >&2
  exit 1
fi
[[ ! -s "$CALL_LOG" ]]

echo "Certbot renewal quiescence guard tests passed."
