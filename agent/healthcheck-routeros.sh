#!/bin/sh
set -eu

fail() {
  printf 'RouterOS Agent healthcheck failed: %s\n' "$*" >&2
  exit 1
}

# This is a liveness probe, not a data-plane readiness probe. The Agent API
# must remain available while an unbound device waits for registration and
# while Mihomo/GeoIP/DNS are being initialized. Data-plane readiness is
# reported separately by the Agent and must never prevent the registration UI
# from becoming reachable.
agent_state="$(wget -q -T 3 -O - http://127.0.0.1:80/api/config)" \
  || fail "Agent API is not responding"

if [ -z "$agent_state" ]; then
  fail "Agent API returned an empty response"
fi

if printf '%s' "$agent_state" | grep -Eq '"config_exists"[[:space:]]*:[[:space:]]*false' &&
   printf '%s' "$agent_state" | grep -Eq '"config_readable"[[:space:]]*:[[:space:]]*true' &&
   printf '%s' "$agent_state" | grep -Eq '"config_valid"[[:space:]]*:[[:space:]]*true' &&
   printf '%s' "$agent_state" | grep -Eq '"has_token"[[:space:]]*:[[:space:]]*false'; then
  printf 'Registration pending: Agent API is alive; data-plane initialization is pending\n'
fi

exit 0
