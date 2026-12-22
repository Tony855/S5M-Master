#!/usr/bin/env bash
# Resolve PostgreSQL clients once after PGDG packages are installed; never rely on runuser PATH.
s5m_resolve_postgres_command() {
  local command_name="$1" variable_name="$2" resolved=""
  resolved="$(type -P "$command_name" 2>/dev/null || true)"
  if [[ -z "$resolved" || ! -x "$resolved" ]]; then
    echo "❌ PostgreSQL 客户端不可用或不可执行：$command_name (${resolved:-未找到})" >&2
    return 1
  fi
  printf -v "$variable_name" '%s' "$resolved"
  export "$variable_name"
}
s5m_resolve_postgres_commands() {
  s5m_resolve_postgres_command psql PSQL_BIN &&
    s5m_resolve_postgres_command pg_dump PG_DUMP_BIN &&
    s5m_resolve_postgres_command pg_restore PG_RESTORE_BIN &&
    s5m_resolve_postgres_command pg_isready PG_ISREADY_BIN &&
    s5m_resolve_postgres_command pg_lsclusters PG_LSCLUSTERS_BIN || return 1
  if ! runuser -u postgres -- "$PSQL_BIN" --version >/dev/null 2>&1; then
    echo "❌ postgres 用户无法执行已解析的 psql 客户端：$PSQL_BIN" >&2
    namei -l "$PSQL_BIN" >&2 || true
    ls -l "$PSQL_BIN" >&2 || true
    return 1
  fi
}
