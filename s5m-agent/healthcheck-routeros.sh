#!/bin/sh
set -eu

fail() {
  printf 'RouterOS Agent healthcheck failed: %s\n' "$*" >&2
  exit 1
}

# RouterOS image intentionally excludes SmartDNS. Keep the registration
# page available while unbound, but do not report the container as ready.
agent_state="$(wget -q -T 3 -O - http://127.0.0.1:80/api/config)" \
  || fail "Agent API is not ready"
if printf '%s' "$agent_state" | grep -Eq '"config_exists"[[:space:]]*:[[:space:]]*false' &&
   printf '%s' "$agent_state" | grep -Eq '"config_readable"[[:space:]]*:[[:space:]]*true' &&
   printf '%s' "$agent_state" | grep -Eq '"config_valid"[[:space:]]*:[[:space:]]*true' &&
   printf '%s' "$agent_state" | grep -Eq '"has_token"[[:space:]]*:[[:space:]]*false'; then
  printf 'Registration pending: Agent is not bound; DNS is NOT ready\\n' >&2
  exit 1
fi
pidof mihomo >/dev/null 2>&1 \
  || fail "Mihomo process is not running"

exit 0
