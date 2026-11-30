#!/usr/bin/env bash
set -Eeuo pipefail
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
mkdir -p "$tmp/bin"
cat > "$tmp/bin/systemctl" <<'MOCK'
#!/usr/bin/env bash
printf '%s\n' "$*" >> "$SYSTEMCTL_LOG"
case "$1 $2" in
  "is-active nginx") printf '%s\n' "${MOCK_NGINX_ACTIVE:-inactive}"; exit 0 ;;
  "is-active certbot.service") printf '%s\n' "${MOCK_CERTBOT_ACTIVE:-inactive}"; exit 0 ;;
  "is-active certbot.timer") printf '%s\n' "${MOCK_TIMER_ACTIVE:-inactive}"; exit 0 ;;
  "is-active s5m-server") printf '%s\n' "${MOCK_S5M_ACTIVE:-inactive}"; exit 0 ;;
  "is-active mihomo") printf '%s\n' "${MOCK_MIHOMO_ACTIVE:-inactive}"; exit 0 ;;
esac
exit 0
MOCK
cat > "$tmp/bin/apt-get" <<'MOCK'
#!/usr/bin/env bash
# Simulate a package maintainer script having started/enabled nginx before
# apt exits with its original failure code.
printf '%s\n' "$*" >> "$APT_LOG"
exit "${MOCK_APT_STATUS:-42}"
MOCK
chmod +x "$tmp/bin/systemctl" "$tmp/bin/apt-get"
export PATH="$tmp/bin:$PATH" SYSTEMCTL_LOG="$tmp/systemctl.log" APT_LOG="$tmp/apt.log"
source "$ROOT/scripts/installer-service-state.sh"

declare -A PRE_INSTALL_ENABLED PRE_INSTALL_ACTIVE
PRE_INSTALL_ENABLED=( [nginx]=disabled [certbot.service]=not-found [certbot.timer]=enabled [s5m-server]=enabled [mihomo]=masked )
PRE_INSTALL_ACTIVE=( [nginx]=inactive [certbot.service]=inactive [certbot.timer]=active [s5m-server]=active [mihomo]=inactive )
export MOCK_NGINX_ACTIVE=active MOCK_CERTBOT_ACTIVE=active MOCK_TIMER_ACTIVE=inactive
export MOCK_S5M_ACTIVE=inactive MOCK_MIHOMO_ACTIVE=inactive MOCK_APT_STATUS=42

set +e
installer_apt_with_service_rollback nginx certbot.service certbot.timer s5m-server mihomo apt-get install -y nginx
status=$?
set -e
[[ "$status" -eq 42 ]] || { echo "expected original apt exit 42, got $status" >&2; exit 1; }

grep -Fxq 'disable nginx' "$SYSTEMCTL_LOG"
grep -Fxq 'stop nginx' "$SYSTEMCTL_LOG"
grep -Fxq 'disable certbot.service' "$SYSTEMCTL_LOG"
grep -Fxq 'start certbot.timer' "$SYSTEMCTL_LOG"
grep -Fxq 'start s5m-server' "$SYSTEMCTL_LOG"
grep -Fxq 'mask mihomo' "$SYSTEMCTL_LOG"
! grep -Eq 'purge|remove' "$APT_LOG"
! grep -Eq 'purge|remove' "$SYSTEMCTL_LOG"

# apt update failure follows the same safe path and preserves its exit status.
: > "$SYSTEMCTL_LOG"
export MOCK_APT_STATUS=23
set +e
installer_apt_with_service_rollback nginx apt-get update -qq
status=$?
set -e
[[ "$status" -eq 23 ]] || { echo "expected apt update exit 23, got $status" >&2; exit 1; }
grep -Fxq 'daemon-reload' "$SYSTEMCTL_LOG"

echo "APT partial-failure service rollback tests passed."
