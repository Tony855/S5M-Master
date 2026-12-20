#!/usr/bin/env python3
"""Regression contract for legacy environment migration and PostgreSQL credential safety."""
from pathlib import Path

source = Path("scripts/server-installer/00-preflight.sh").read_text(encoding="utf-8")

legacy_copy = source.index('install -D -o root -g root -m 0600 "$OLD_ENV_FILE" "$ENV_FILE"')
pg_role_mutation = source.index("runuser -u postgres -- psql -p \"$PG_PORT\" --set=ON_ERROR_STOP=1")
assert legacy_copy < pg_role_mutation, "legacy environment must be copied before PostgreSQL role operations"

role_sql = source[source.index("runuser -u postgres -- psql -p \"$PG_PORT\" --set=ON_ERROR_STOP=1"):source.index("\nPGSQL", source.index("runuser -u postgres -- psql -p \"$PG_PORT\" --set=ON_ERROR_STOP=1"))]
assert "CREATE ROLE" in role_sql
assert "ALTER ROLE" not in role_sql, "installer must never rotate existing PostgreSQL role passwords"

app_check = source.index('PGPASSWORD="$DB_PASSWORD" psql -X -h 127.0.0.1 -p "$PG_PORT" -U "$DATABASE_USER"')
maintenance_check = source.index('PGPASSWORD="$DB_ADMIN_PASSWORD" psql -X -h 127.0.0.1 -p "$PG_PORT" -U "$DATABASE_ADMIN_USER"')
assert app_check > pg_role_mutation
assert maintenance_check > app_check
assert "未修改角色密码" in source
assert "请恢复正确的环境文件后重试" in source

print("Legacy environment ordering and PostgreSQL credential immutability verified.")
