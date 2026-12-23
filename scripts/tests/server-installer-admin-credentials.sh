#!/usr/bin/env bash
set -Eeuo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
HELPER="$ROOT/scripts/lib/admin-credentials.sh"
TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT

bash -n "$HELPER"
source "$HELPER"

set_env_value() {
  local key="$1" value="$2"
  if grep -qE "^$key=" "$ENV_FILE"; then
    sed -i "s#^$key=.*#$key=$value#" "$ENV_FILE"
  else
    printf '%s=%s\n' "$key" "$value" >>"$ENV_FILE"
  fi
}

# Legacy environment with an empty password must receive a new secret once.
ENV_FILE="$TMP/legacy.env"
CREDENTIALS="$TMP/credentials.txt"
cat >"$ENV_FILE" <<'EOF'
S5M_ADMIN_USER=admin
S5M_ADMIN_PASSWORD=
EOF
chmod 0600 "$ENV_FILE"
ensure_admin_credentials "$ENV_FILE" "$CREDENTIALS"
password="$(sed -n 's/^S5M_ADMIN_PASSWORD=//p' "$ENV_FILE" | tail -n1)"
[[ "$password" == "Hcd@1008610086" ]]
grep -Fxq '用户名: admin' "$CREDENTIALS"
grep -Fxq "密码: $password" "$CREDENTIALS"
[[ "$(stat -c '%a' "$CREDENTIALS")" == "600" ]]
[[ "$(stat -c '%a' "$ENV_FILE")" == "600" ]]

# Re-running the installer must preserve the existing admin password.
ensure_admin_credentials "$ENV_FILE" "$CREDENTIALS"
password_after="$(sed -n 's/^S5M_ADMIN_PASSWORD=//p' "$ENV_FILE" | tail -n1)"
[[ "$password_after" == "$password" ]]
grep -Fxq "密码: $password" "$CREDENTIALS"

# A missing credential file is reconstructed from the existing environment,
# without rotating the password or changing a custom administrator username.
ENV_FILE="$TMP/custom.env"
CREDENTIALS="$TMP/recovered.txt"
cat >"$ENV_FILE" <<'EOF'
S5M_ADMIN_USER=operator
S5M_ADMIN_PASSWORD=existing-secret-unchanged
EOF
ensure_admin_credentials "$ENV_FILE" "$CREDENTIALS"
grep -Fxq '用户名: operator' "$CREDENTIALS"
grep -Fxq '密码: existing-secret-unchanged' "$CREDENTIALS"
[[ "$(stat -c '%a' "$CREDENTIALS")" == "600" ]]

echo "Server installer admin credential generation and recovery tests passed."
