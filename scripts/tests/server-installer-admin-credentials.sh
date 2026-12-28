#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
source "$ROOT/scripts/lib/admin-credentials.sh"
TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT
mkdir -p "$TMP/bin"
export PATH="$TMP/bin:$PATH"
export S5M_TEST_REAL_PYTHON3="$(command -v python3)"
export S5M_TEST_PYTHON_ARGV_TRACE="$TMP/python-argv-leaks.log"
cat >"$TMP/bin/python3" <<'PYTHON'
#!/usr/bin/env bash
set -euo pipefail
for argument in "$@"; do
  if [[ "$argument" == "${S5M_TEST_ADMIN_PASSWORD_CANARY:-}" && -n "${S5M_TEST_ADMIN_PASSWORD_CANARY:-}" ]]; then
    printf '%s\\n' "administrator password appeared in Python argv" >>"$S5M_TEST_PYTHON_ARGV_TRACE"
  fi
done
exec "$S5M_TEST_REAL_PYTHON3" "$@"
PYTHON
chmod 0755 "$TMP/bin/python3"

cat >"$TMP/bin/psql" <<'PSQL'
#!/usr/bin/env bash
set -euo pipefail
if [[ -n "${S5M_TEST_PSQL_TRACE:-}" ]]; then
  printf '%s\n' "$*" >>"$S5M_TEST_PSQL_TRACE"
  if [[ -n "${PGPASSFILE:-}" ]]; then
    [[ "$(stat -c '%a' "$PGPASSFILE")" == "600" ]]
    printf '%s\n' "$PGPASSFILE" >>"$S5M_TEST_PGPASS_PATH_TRACE"
    cat "$PGPASSFILE" >>"$S5M_TEST_PGPASS_TRACE"
  fi
fi
if [[ "${S5M_TEST_PSQL_FAIL:-0}" == "1" ]]; then
  exit 2
fi
sql=""
while (($#)); do
  if [[ "$1" == "-c" ]]; then
    sql="$2"
    shift 2
  else
    shift
  fi
done
case "$sql" in
  *to_regclass*) printf '%s\n' "${S5M_TEST_USERS_TABLE:-false}" ;;
  *EXISTS*) printf '%s\n' "${S5M_TEST_ADMIN_EXISTS:-false}" ;;
  *) exit 3 ;;
esac
if [[ "${S5M_TEST_PSQL_EXTRA_OUTPUT:-0}" == "1" ]]; then
  printf '%s\n' "unexpected-extra-row"
fi
PSQL
chmod 0755 "$TMP/bin/psql"

cat >"$TMP/bin/openssl" <<'OPENSSL'
#!/usr/bin/env bash
set -euo pipefail
if [[ "$*" == "rand -hex 32" ]]; then
  printf '%064d\n' 0
  exit 0
fi
exit 2
OPENSSL
chmod 0755 "$TMP/bin/openssl"

set_env_value() {
  local key="$1" value="$2"
  python3 - "$ENV_FILE" "$key" "$value" <<'PY'
import pathlib, sys
path, key, value = pathlib.Path(sys.argv[1]), sys.argv[2], sys.argv[3]
lines = path.read_text(encoding="utf-8").splitlines()
updated, written = [], False
for line in lines:
    if line.startswith(key + "="):
        if not written:
            updated.append(key + "=" + value)
            written = True
    else:
        updated.append(line)
if not written:
    updated.append(key + "=" + value)
path.write_text("\n".join(updated) + "\n", encoding="utf-8")
PY
}

# Fresh database: an empty password produces a 256-bit random bootstrap secret.
# The connection password must be absent from psql argv and present only in a
# mode-0600 PGPASSFILE that is removed as soon as the helper returns.
export S5M_TEST_PSQL_TRACE="$TMP/psql-argv.log"
export S5M_TEST_PGPASS_TRACE="$TMP/pgpass-content.log"
export S5M_TEST_PGPASS_PATH_TRACE="$TMP/pgpass-paths.log"
: >"$S5M_TEST_PSQL_TRACE"
: >"$S5M_TEST_PGPASS_TRACE"
: >"$S5M_TEST_PGPASS_PATH_TRACE"
DB_URL='postgresql://test%40user:secret%3Awith%5Cchars@db.example:5433/s5m_test?sslmode=disable'
ENV_FILE="$TMP/fresh.env"
CREDENTIALS="$TMP/fresh-credentials.txt"
cat >"$ENV_FILE" <<'EOF'
S5M_ADMIN_USER=admin
S5M_ADMIN_PASSWORD=
EOF
chmod 0600 "$ENV_FILE"
export S5M_TEST_USERS_TABLE=false S5M_TEST_ADMIN_EXISTS=false
ensure_admin_credentials "$ENV_FILE" "$CREDENTIALS" "$DB_URL"
! grep -Fq 'secret' "$S5M_TEST_PSQL_TRACE"
grep -Fq 'postgresql://test%40user@db.example:5433/s5m_test?sslmode=disable' "$S5M_TEST_PSQL_TRACE"
grep -Fq 'db.example:5433:s5m_test:test@user:secret\:with\\chars' "$S5M_TEST_PGPASS_TRACE"
while IFS= read -r pgpass_path; do
  [[ ! -e "$pgpass_path" ]]
done <"$S5M_TEST_PGPASS_PATH_TRACE"
password="$(sed -n 's/^S5M_ADMIN_PASSWORD=//p' "$ENV_FILE" | tail -n1)"
[[ "$password" =~ ^[0-9a-f]{64}$ ]]
grep -Fxq '用户名: admin' "$CREDENTIALS"
grep -Fxq "密码: $password" "$CREDENTIALS"
grep -Fq '首次安装管理员初始凭据' "$CREDENTIALS"
[[ "$(stat -c '%a' "$CREDENTIALS")" == "600" ]]
[[ "$(stat -c '%a' "$ENV_FILE")" == "600" ]]
cp "$CREDENTIALS" "$TMP/credentials-before-upgrade.txt"

# Existing users: preserve the database as source of truth and do not rewrite
# an initial-credential file that may be stale after a password change.
export S5M_TEST_USERS_TABLE=true S5M_TEST_ADMIN_EXISTS=true
ensure_admin_credentials "$ENV_FILE" "$CREDENTIALS" "postgresql://test/test"
cmp -s "$TMP/credentials-before-upgrade.txt" "$CREDENTIALS"
[[ "$(sed -n 's/^S5M_ADMIN_PASSWORD=//p' "$ENV_FILE" | tail -n1)" == "$password" ]]

# Existing database with an empty environment password: do not create a
# misleading recovery file or synthesize a password that is not in the DB.
ENV_FILE="$TMP/existing-empty.env"
CREDENTIALS="$TMP/existing-empty-credentials.txt"
cat >"$ENV_FILE" <<'EOF'
S5M_ADMIN_USER=admin
S5M_ADMIN_PASSWORD=
EOF
chmod 0600 "$ENV_FILE"
ensure_admin_credentials "$ENV_FILE" "$CREDENTIALS" "postgresql://test/test"
[[ -z "$(sed -n 's/^S5M_ADMIN_PASSWORD=//p' "$ENV_FILE" | tail -n1)" ]]
[[ ! -e "$CREDENTIALS" ]]

# Existing database with a stale environment value: never rewrite the recovery file.
ENV_FILE="$TMP/existing-stale.env"
CREDENTIALS="$TMP/existing-stale-credentials.txt"
cat >"$ENV_FILE" <<'EOF'
S5M_ADMIN_USER=operator
S5M_ADMIN_PASSWORD=stale-initial-secret
EOF
printf 'initial credentials may be stale\n' >"$CREDENTIALS"
before="$(sha256sum "$CREDENTIALS")"
ensure_admin_credentials "$ENV_FILE" "$CREDENTIALS" "postgresql://test/test"
[[ "$(sed -n 's/^S5M_ADMIN_PASSWORD=//p' "$ENV_FILE" | tail -n1)" == "stale-initial-secret" ]]
[[ "$(sha256sum "$CREDENTIALS")" == "$before" ]]

# A database with a users table but no users is a bootstrap case.
ENV_FILE="$TMP/empty-users.env"
CREDENTIALS="$TMP/empty-users-credentials.txt"
cat >"$ENV_FILE" <<'EOF'
S5M_ADMIN_USER=admin
S5M_ADMIN_PASSWORD=
EOF
export S5M_TEST_USERS_TABLE=true S5M_TEST_ADMIN_EXISTS=false
ensure_admin_credentials "$ENV_FILE" "$CREDENTIALS" "postgresql://test/test"
[[ "$(sed -n 's/^S5M_ADMIN_PASSWORD=//p' "$ENV_FILE" | tail -n1)" =~ ^[0-9a-f]{64}$ ]]

# Database uncertainty must fail closed without modifying credentials.
ENV_FILE="$TMP/unknown.env"
CREDENTIALS="$TMP/unknown-credentials.txt"
cat >"$ENV_FILE" <<'EOF'
S5M_ADMIN_USER=admin
S5M_ADMIN_PASSWORD=
EOF
export S5M_TEST_PSQL_FAIL=1
if ensure_admin_credentials "$ENV_FILE" "$CREDENTIALS" "postgresql://test/test"; then
  echo "expected database inspection failure" >&2
  exit 1
fi
[[ -z "$(sed -n 's/^S5M_ADMIN_PASSWORD=//p' "$ENV_FILE" | tail -n1)" ]]
[[ ! -e "$CREDENTIALS" ]]
unset S5M_TEST_PSQL_FAIL

# Unexpected extra database output must not be interpreted as a valid bootstrap
# state or permit credential generation.
ENV_FILE="$TMP/extra-output.env"
CREDENTIALS="$TMP/extra-output-credentials.txt"
cat >"$ENV_FILE" <<'EOF'
S5M_ADMIN_USER=admin
S5M_ADMIN_PASSWORD=
EOF
export S5M_TEST_PSQL_EXTRA_OUTPUT=1 S5M_TEST_USERS_TABLE=false
if ensure_admin_credentials "$ENV_FILE" "$CREDENTIALS" "postgresql://test/test"; then
  echo "expected malformed database state output to fail closed" >&2
  exit 1
fi
[[ ! -e "$CREDENTIALS" ]]
unset S5M_TEST_PSQL_EXTRA_OUTPUT

# Explicit operator-supplied passwords are preserved exactly, including shell
# metacharacters when quoted in the environment file.
ENV_FILE="$TMP/explicit.env"
CREDENTIALS="$TMP/explicit-credentials.txt"
cat >"$ENV_FILE" <<'EOF'
S5M_ADMIN_USER=operator
S5M_ADMIN_PASSWORD='Strong "password" $with # symbols'
EOF
export S5M_TEST_USERS_TABLE=false S5M_TEST_ADMIN_EXISTS=false
ensure_admin_credentials "$ENV_FILE" "$CREDENTIALS" "postgresql://test/test"
grep -Fxq '用户名: operator' "$CREDENTIALS"
grep -Fxq '密码: Strong "password" $with # symbols' "$CREDENTIALS"

# Weak explicit passwords are rejected rather than silently accepted.
ENV_FILE="$TMP/weak.env"
CREDENTIALS="$TMP/weak-credentials.txt"
cat >"$ENV_FILE" <<'EOF'
S5M_ADMIN_USER=admin
S5M_ADMIN_PASSWORD=short
EOF
if ensure_admin_credentials "$ENV_FILE" "$CREDENTIALS" "postgresql://test/test"; then
  echo "expected weak explicit password to be rejected" >&2
  exit 1
fi
[[ ! -e "$CREDENTIALS" ]]

# Explicit administrator passwords must never be passed in a child process argv.
ENV_FILE="$TMP/argv-canary.env"
CREDENTIALS="$TMP/argv-canary-credentials.txt"
S5M_TEST_ADMIN_PASSWORD_CANARY="argv-canary-admin-password-2026"
export S5M_TEST_ADMIN_PASSWORD_CANARY
cat >"$ENV_FILE" <<EOF
S5M_ADMIN_USER=admin
S5M_ADMIN_PASSWORD=$S5M_TEST_ADMIN_PASSWORD_CANARY
EOF
export S5M_TEST_USERS_TABLE=false S5M_TEST_ADMIN_EXISTS=false
ensure_admin_credentials "$ENV_FILE" "$CREDENTIALS" "postgresql://test/test"
if [[ -s "$S5M_TEST_PYTHON_ARGV_TRACE" ]]; then
  cat "$S5M_TEST_PYTHON_ARGV_TRACE" >&2
  echo "administrator password was exposed in a Python process argv" >&2
  exit 1
fi
unset S5M_TEST_ADMIN_PASSWORD_CANARY

echo "Server installer admin credential bootstrap and upgrade safety tests passed."
