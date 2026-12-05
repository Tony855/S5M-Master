#!/usr/bin/env bash
# Run the complete S5M-Server test suite against a disposable PostgreSQL 17
# cluster. Never point installer tests at the live application database.
set -Eeuo pipefail

if [[ "$EUID" -ne 0 && "${S5M_INSTALL_TEST_USE_EXTERNAL_DATABASE:-0}" != "1" ]]; then
  echo "❌ PostgreSQL 测试集群必须由 root 启动，以便安全切换到 postgres 系统用户。" >&2
  exit 1
fi

BUILD_DIR="${1:?missing Go build directory}"
GO_JOBS="${2:-1}"
GO_PROCS="${3:-1}"
GO_GC="${4:-50}"
PG_BIN="/usr/lib/postgresql/17/bin"

for value in "$GO_JOBS" "$GO_PROCS" "$GO_GC"; do
  if [[ ! "$value" =~ ^[1-9][0-9]*$ ]]; then
    echo "❌ Go 测试资源参数必须为正整数。" >&2
    exit 1
  fi
done

# CI may explicitly reuse its disposable PostgreSQL service container. This
# switch is never set by the production installer; the default path below
# always creates and destroys a private local PostgreSQL 17 cluster.
if [[ "${S5M_INSTALL_TEST_USE_EXTERNAL_DATABASE:-0}" == "1" ]]; then
  if [[ -z "${S5M_TEST_DATABASE_URL:-}" || -z "${S5M_TEST_APP_DATABASE_URL:-}" ]]; then
    echo "❌ CI 外部测试模式必须同时提供 S5M_TEST_DATABASE_URL 和 S5M_TEST_APP_DATABASE_URL。" >&2
    exit 1
  fi
  cd "$BUILD_DIR"
  env \
    GOTOOLCHAIN=local \
    GOMAXPROCS="$GO_PROCS" \
    GOGC="$GO_GC" \
    S5M_DATABASE_URL="$S5M_TEST_APP_DATABASE_URL" \
    S5M_TEST_DATABASE_URL="$S5M_TEST_DATABASE_URL" \
    S5M_TEST_APP_DATABASE_URL="$S5M_TEST_APP_DATABASE_URL" \
    go test -p "$GO_JOBS" ./...
  exit $?
fi

for binary in initdb pg_ctl postgres; do
  if [[ ! -x "$PG_BIN/$binary" ]]; then
    echo "❌ 缺少 PostgreSQL 17 测试组件：$PG_BIN/$binary" >&2
    exit 1
  fi
done

if [[ ! -d /var/lib/postgresql ]]; then
  echo "❌ PostgreSQL 数据目录不存在，无法创建隔离测试集群。" >&2
  exit 1
fi

TEST_ROOT="$(mktemp -d /var/lib/postgresql/s5m-installer-test.XXXXXX)"
PGDATA="$TEST_ROOT/data"
SOCKET_DIR="$TEST_ROOT/socket"

cleanup_test_cluster() {
  local status=$?
  local postmaster_pid=""

  # Never remove a data directory while its postmaster may still be alive.
  if [[ -s "$PGDATA/postmaster.pid" ]]; then
    if ! runuser -u postgres -- "$PG_BIN/pg_ctl" -D "$PGDATA" -m fast -w stop >/dev/null 2>&1; then
      if runuser -u postgres -- "$PG_BIN/pg_ctl" -D "$PGDATA" status >/dev/null 2>&1; then
        echo "❌ 无法停止一次性 PostgreSQL 测试集群；为避免破坏运行中的数据库，保留目录：$TEST_ROOT" >&2
        trap - EXIT
        exit 1
      fi

      # pg_ctl status can fail for a damaged/stale PID file. Check the PID
      # directly as a second guard; if it is alive, retain the data directory.
      IFS= read -r postmaster_pid < "$PGDATA/postmaster.pid" || true
      if [[ "$postmaster_pid" =~ ^[1-9][0-9]*$ ]] && kill -0 "$postmaster_pid" 2>/dev/null; then
        echo "❌ PostgreSQL postmaster PID $postmaster_pid 仍然存活；为避免删除活动数据目录，保留：$TEST_ROOT" >&2
        trap - EXIT
        exit 1
      fi
    fi
  fi

  if runuser -u postgres -- "$PG_BIN/pg_ctl" -D "$PGDATA" status >/dev/null 2>&1; then
    echo "❌ 一次性 PostgreSQL 测试集群仍在运行；为避免破坏数据目录，保留目录：$TEST_ROOT" >&2
    trap - EXIT
    exit 1
  fi
  rm -rf -- "$TEST_ROOT"
  return "$status"
}
trap cleanup_test_cluster EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
trap 'exit 129' HUP

# Install the cleanup trap before changing ownership or creating PGDATA so
# every failure after mktemp removes only this uniquely-created test directory.
chown postgres:postgres "$TEST_ROOT"
chmod 0700 "$TEST_ROOT"
install -o postgres -g postgres -m 0700 -d "$PGDATA" "$SOCKET_DIR"

# Keep the assignment in this shell. With errexit enabled, a failed
# probe exits through the EXIT cleanup trap; preserve its original status.
TEST_PORT=""
TEST_PORT="$(python3 -c 'import socket; s=socket.socket(); s.bind(("127.0.0.1", 0)); print(s.getsockname()[1]); s.close()')" || {
  port_probe_status=$?
  echo "❌ 无法为隔离 PostgreSQL 测试集群分配 TCP 端口（端口探测命令失败，状态码：$port_probe_status）。" >&2
  exit "$port_probe_status"
}
if [[ ! "$TEST_PORT" =~ ^[1-9][0-9]*$ ]]; then
  echo "❌ 无法为隔离 PostgreSQL 测试集群分配 TCP 端口（返回值无效）。" >&2
  exit 1
fi

echo "ℹ️ 启动一次性 PostgreSQL 17 测试集群（127.0.0.1:$TEST_PORT）..."
runuser -u postgres -- "$PG_BIN/initdb" -D "$PGDATA" --no-locale --encoding=UTF8 --auth-local=trust --auth-host=trust -U postgres >/dev/null
runuser -u postgres -- "$PG_BIN/pg_ctl" -D "$PGDATA" \
  -l "$TEST_ROOT/postgresql.log" \
  -o "-h 127.0.0.1 -p $TEST_PORT -k $SOCKET_DIR -c listen_addresses=127.0.0.1 -c unix_socket_directories=$SOCKET_DIR -c max_connections=100" \
  -w start >/dev/null

TEST_APP_PASSWORD="$(openssl rand -hex 24)"
PGHOST=127.0.0.1 PGPORT="$TEST_PORT" PGUSER=postgres psql --no-password --dbname=postgres --set=ON_ERROR_STOP=1 \
  --set=app_password="$TEST_APP_PASSWORD" <<'PGSQL'
CREATE ROLE s5m_test_app
  LOGIN
  NOSUPERUSER
  NOCREATEDB
  NOCREATEROLE
  NOREPLICATION
  NOBYPASSRLS
  PASSWORD :'app_password';
CREATE DATABASE s5m_test OWNER s5m_test_app;
PGSQL

ADMIN_URL="postgres://postgres@127.0.0.1:$TEST_PORT/postgres?sslmode=disable"
APP_URL="postgres://s5m_test_app:$TEST_APP_PASSWORD@127.0.0.1:$TEST_PORT/s5m_test?sslmode=disable"

echo "ℹ️ [Go 3/4] 在隔离 PostgreSQL 数据库中运行完整测试..."
cd "$BUILD_DIR"
env \
  GOTOOLCHAIN=local \
  GOMAXPROCS="$GO_PROCS" \
  GOGC="$GO_GC" \
  S5M_DATABASE_URL="$APP_URL" \
  S5M_TEST_DATABASE_URL="$ADMIN_URL" \
  S5M_TEST_APP_DATABASE_URL="$APP_URL" \
  go test -p "$GO_JOBS" ./...
