#!/usr/bin/env bash
# PostgreSQL 17 is the only supported application database. Use its versioned
# server binaries directly: Debian/Ubuntu pg_wrapper lives below
# /usr/share/postgresql-common, which may intentionally be root-only (0700).
# Direct binaries avoid requiring the postgres service account to traverse
# that wrapper directory while explicit -p/-h arguments retain cluster choice.
s5m_resolve_postgres_command() {
  local command_name="$1" variable_name="$2" resolved=""
  resolved="/usr/lib/postgresql/17/bin/$command_name"
  if [[ ! -x "$resolved" ]]; then
    echo "❌ PostgreSQL 17 客户端不可用或不可执行：$resolved" >&2
    return 1
  fi
  printf -v "$variable_name" '%s' "$resolved"
  export "$variable_name"
}
s5m_resolve_postgres_commands() {
  s5m_resolve_postgres_command psql PSQL_BIN &&
    s5m_resolve_postgres_command pg_dump PG_DUMP_BIN &&
    s5m_resolve_postgres_command pg_restore PG_RESTORE_BIN &&
    s5m_resolve_postgres_command pg_isready PG_ISREADY_BIN || return 1
  PG_LSCLUSTERS_BIN="$(type -P pg_lsclusters 2>/dev/null || true)"
  if [[ -z "$PG_LSCLUSTERS_BIN" || ! -x "$PG_LSCLUSTERS_BIN" ]]; then
    echo "❌ PostgreSQL 集群检测命令 pg_lsclusters 不可用。" >&2
    return 1
  fi
  export PG_LSCLUSTERS_BIN
  if ! runuser -u postgres -- "$PSQL_BIN" --version >/dev/null 2>&1; then
    echo "❌ postgres 用户无法执行 PostgreSQL 17 原生 psql：$PSQL_BIN" >&2
    namei -l "$PSQL_BIN" >&2 || true
    ls -l "$PSQL_BIN" >&2 || true
    return 1
  fi
}
