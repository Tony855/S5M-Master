#!/usr/bin/env python3
"""Regression contract for read-only PostgreSQL preflight and credential safety."""
from pathlib import Path

preflight = Path("scripts/server-installer/00-preflight.sh").read_text(encoding="utf-8")
transaction = Path("scripts/server-installer/20-transaction.sh").read_text(encoding="utf-8")

legacy_copy = preflight.index('install -D -o root -g root -m 0600 "$OLD_ENV_FILE" "$ENV_FILE"')
first_pg_inspection = preflight.index('runuser -u postgres -- "$PSQL_BIN" -p "$PG_PORT" -tAc')
assert legacy_copy < first_pg_inspection, "legacy environment must be copied before PostgreSQL inspection"

# A preflight-created copy is migration input, not original installation state.
migration_flag = preflight.index("LEGACY_ENV_MIGRATION_CREATED=0")
flag_set = preflight.index("LEGACY_ENV_MIGRATION_CREATED=1")
assert migration_flag < legacy_copy < flag_set < first_pg_inspection
assert 'export LEGACY_ENV_MIGRATION_CREATED' in preflight
exit_trap = preflight[preflight.index("_s5m_preflight_exit() {"):preflight.index("trap _s5m_preflight_exit EXIT")]
assert 'if [[ "${S5M_INSTALL_COMMITTED:-0}" != "1" && "${LEGACY_ENV_MIGRATION_CREATED:-0}" == "1" ]]' in exit_trap
assert 'rm -f -- "$ENV_FILE"' in exit_trap
assert transaction.index('if [[ "${LEGACY_ENV_MIGRATION_CREATED:-0}" == "1" ]]') < transaction.index('cp -a "$ENV_FILE" "$BACKUP/s5m-server.env"')
assert ': > "$BACKUP/env-file-absent"' in transaction
assert 'elif [[ -f "$BACKUP/env-file-absent" ]]; then _rollback_fs "清理本次新建的主控环境配置" rm -f "$ENV_FILE"' in transaction

# Preflight may inspect but must not create roles/databases or change ownership/membership.
assert "CREATE ROLE" not in preflight
assert "CREATE DATABASE" not in preflight
assert "ALTER DATABASE" not in preflight
assert "GRANT " not in preflight
assert "ALTER ROLE" not in preflight
assert "ADMIN_HAS_APP_MEMBERSHIP" in preflight
assert "ADMIN_HAS_APP_MEMBERSHIP=0" in preflight
assert "FROM pg_auth_members" in preflight
assert "ADMIN_HAS_APP_MEMBERSHIP=1" in preflight
assert "凭据与现有 PostgreSQL 角色不匹配" in preflight
assert "未修改角色密码" in preflight
assert 'PG_CLUSTER_UNIT="postgresql@17-main"' in preflight
assert 'systemctl enable --now "$PG_CLUSTER_UNIT"' in preflight
assert 'systemctl enable --now postgresql' not in preflight, "preflight must not start unrelated PostgreSQL clusters"
assert "s5m_restore_postgresql_cluster_state" in preflight
assert preflight.index('PG_CLUSTER_ACTIVE_BEFORE=') < preflight.index('apt-get install -y -qq'), "PostgreSQL service state must be captured before apt can start/create clusters"
assert "urlencode_pg_uri_component" in preflight
assert "urllib.parse import quote" in preflight
assert "read_env_value() {" in preflight
assert "unterminated double-quoted EnvironmentFile value" in preflight
runtime = Path("scripts/server-installer/30-runtime.sh").read_text(encoding="utf-8")
assert 'value.replace("\\\\", "\\\\\\\\").replace(\'"\', \'\\\\"\')' in runtime
assert 'if key in {"S5M_DATABASE_PASSWORD", "S5M_DATABASE_ADMIN_PASSWORD", "S5M_DATABASE_URL", "S5M_DATABASE_ADMIN_URL"}:' in runtime
assert "sed -n 's/^S5M_DATABASE_PASSWORD=" not in preflight
assert "sed -i \"s#$key=.*#$key=$value#\"" not in Path("scripts/server-installer/30-runtime.sh").read_text(encoding="utf-8")

armed = transaction.index("ROLLBACK_READY=1")
app_create = transaction.index("CREATE ROLE %I LOGIN")
admin_create = transaction.index("CREATE ROLE %I LOGIN", app_create + 1)
db_create = transaction.index("CREATE DATABASE %I OWNER %I")
assert armed < app_create < admin_create < db_create, "PostgreSQL writes must follow rollback arming"
assert transaction.index(': > "$BACKUP/app-role-created"') > app_create
assert transaction.index(': > "$BACKUP/maintenance-role-created"') > admin_create
assert transaction.index(': > "$BACKUP/database-created"') > db_create
assert ': > "$BACKUP/app-role-membership-granted"' in transaction

rollback = transaction[transaction.index("rollback_install() {"):transaction.index("on_install_error() {")]
db_drop = rollback.index('DROP DATABASE IF EXISTS')
revoke = rollback.index('REVOKE \\"$DATABASE_USER\\" FROM \\"$DATABASE_ADMIN_USER\\"')
maintenance_drop = rollback.index('DROP ROLE IF EXISTS \\"$DATABASE_ADMIN_USER\\"')
app_drop = rollback.index('DROP ROLE IF EXISTS \\"$DATABASE_USER\\"')
assert db_drop < revoke < maintenance_drop < app_drop, "rollback order must be database, membership, then roles"
assert '[[ -f "$BACKUP/maintenance-role-created" ]]' in rollback
assert '[[ -f "$BACKUP/app-role-created" ]]' in rollback
assert '[[ -f "$BACKUP/app-role-membership-granted" && ! -f "$BACKUP/maintenance-role-created" ]]' in rollback

print("PostgreSQL preflight immutability and transactional resource rollback verified.")

paths = Path("scripts/lib/postgres-command-paths.sh").read_text(encoding="utf-8")
assert "type -P" in paths and '! -x "$resolved"' in paths
assert '/usr/lib/postgresql/17/bin/$command_name' in paths, "runuser must bypass root-only pg_wrapper directory"
assert "pg_wrapper" in paths and "root-only" in paths
assert all(name in paths for name in ("PSQL_BIN", "PG_DUMP_BIN", "PG_RESTORE_BIN", "PG_ISREADY_BIN", "PG_LSCLUSTERS_BIN"))
assert 'runuser -u postgres -- "$PSQL_BIN" --version' in paths
assert 'namei -l "$PSQL_BIN"' in paths
assert 'source "$ROOT/scripts/lib/postgres-command-paths.sh"' in preflight
assert '"$PG_LSCLUSTERS_BIN" 2>/dev/null' in preflight
assert '"$PG_ISREADY_BIN" -h 127.0.0.1' in preflight
assert 'runuser -u postgres -- "$PSQL_BIN"' in preflight and transaction
assert 'PGPASSWORD="$DB_PASSWORD" "$PG_DUMP_BIN"' in transaction
assert '"$PG_RESTORE_BIN" --list' in transaction
fresh_drop = transaction[transaction.index("# If this was a first install"):transaction.index('if (( SERVER_STOPPED )) && [[ -f "$BACKUP/app-role-membership-granted"')]
assert 'runuser -u postgres -- "$PSQL_BIN"' in fresh_drop
assert 'PGPASSWORD="$DB_ADMIN_PASSWORD" "$PSQL_BIN"' not in fresh_drop

assert 'PGPASSWORD="$DB_PASSWORD" psql' not in transaction
assert 'PGPASSWORD="$DB_ADMIN_PASSWORD" psql' not in transaction
assert "runuser -u postgres -- psql" not in preflight + transaction
assert " pg_dump " not in transaction and " pg_restore " not in transaction
