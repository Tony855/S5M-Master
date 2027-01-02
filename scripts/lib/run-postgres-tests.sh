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
S5M_TEST_RACE="${S5M_TEST_RACE:-0}"
PG_BIN="/usr/lib/postgresql/17/bin"

if [[ "$S5M_TEST_RACE" != "0" && "$S5M_TEST_RACE" != "1" ]]; then
  echo "❌ S5M_TEST_RACE 只能设置为 0 或 1。" >&2
  exit 1
fi

for value in "$GO_JOBS" "$GO_PROCS" "$GO_GC"; do
  if [[ ! "$value" =~ ^[1-9][0-9]*$ ]]; then
    echo "❌ Go 测试资源参数必须为正整数。" >&2
    exit 1
  fi
done

# External mode is reserved for disposable CI PostgreSQL services. Restrict both
# URLs to known CI hosts and the dedicated s5m_test database; never accept an
# arbitrary hostname or database name from the environment.
if [[ "${S5M_INSTALL_TEST_USE_EXTERNAL_DATABASE:-0}" == "1" ]]; then
  if [[ "${S5M_TEST_DATABASE_IS_DISPOSABLE:-0}" != "1" ]]; then
    echo "❌ 外部数据库模式必须显式确认目标为一次性测试数据库（S5M_TEST_DATABASE_IS_DISPOSABLE=1）。" >&2
    exit 1
  fi
  if [[ -z "${S5M_TEST_DATABASE_URL:-}" || -z "${S5M_TEST_APP_DATABASE_URL:-}" ]]; then
    echo "❌ CI 外部测试模式必须同时提供 S5M_TEST_DATABASE_URL 和 S5M_TEST_APP_DATABASE_URL。" >&2
    exit 1
  fi
  if ! python3 - "${S5M_TEST_DATABASE_URL}" "${S5M_TEST_APP_DATABASE_URL}" <<'PY'
import sys
from urllib.parse import parse_qsl, urlsplit

allowed_hosts = {"localhost", "127.0.0.1", "::1", "postgres"}
for raw in sys.argv[1:]:
    try:
        parsed = urlsplit(raw)
        database = parsed.path.lstrip("/")
        if parsed.scheme not in {"postgres", "postgresql"}:
            raise ValueError("unsupported scheme")
        if parsed.hostname not in allowed_hosts:
            raise ValueError("host is not an approved disposable CI endpoint")
        if database != "s5m_test":
            raise ValueError("database must be s5m_test")
        # PostgreSQL URI query parameters can override authority/path values.
        # Reject all connection-routing/database overrides, including encoded keys.
        query = parse_qsl(parsed.query, keep_blank_values=True)
        forbidden = {"host", "hostaddr", "service", "dbname", "database"}
        if any(key.lower() in forbidden for key, _ in query):
            raise ValueError("URI query must not override host or database")
        if any(key.lower() not in {"sslmode", "connect_timeout", "application_name"} for key, _ in query):
            raise ValueError("unsupported PostgreSQL URI query parameter")
        if parsed.fragment:
            raise ValueError("URL fragments are not allowed")
    except (TypeError, ValueError) as exc:
        print(f"❌ 拒绝不安全的 CI PostgreSQL URL：{exc}", file=sys.stderr)
        sys.exit(1)
PY
  then
    exit 1
  fi
  GO_TEST_FLAGS=()
  if [[ "$S5M_TEST_RACE" == "1" ]]; then
    if [[ "${CGO_ENABLED:-0}" != "1" ]]; then
      echo "❌ Race 模式必须显式设置 CGO_ENABLED=1。" >&2
      exit 1
    fi
    GO_TEST_FLAGS=(-race)
  fi
  command -v go >/dev/null 2>&1 || { echo "❌ 外部 PostgreSQL 测试模式缺少 go。" >&2; exit 1; }
  [[ -d "$BUILD_DIR" ]] || { echo "❌ Go 构建目录不存在：$BUILD_DIR" >&2; exit 1; }
  cd "$BUILD_DIR"
  exec env \
    GOTOOLCHAIN=local \
    GOMAXPROCS="$GO_PROCS" \
    GOGC="$GO_GC" \
    S5M_DATABASE_URL="$S5M_TEST_APP_DATABASE_URL" \
    S5M_TEST_DATABASE_URL="$S5M_TEST_DATABASE_URL" \
    S5M_TEST_APP_DATABASE_URL="$S5M_TEST_APP_DATABASE_URL" \
    go test "${GO_TEST_FLAGS[@]}" -p "$GO_JOBS" ./...
fi
# Validate every executable before creating any temporary resources.
require_command() {
  if ! command -v "$1" >/dev/null 2>&1; then
    echo "❌ 缺少 PostgreSQL 测试运行依赖：$1" >&2
    exit 1
  fi
}
for binary in initdb pg_ctl postgres; do
  if [[ ! -x "$PG_BIN/$binary" ]]; then
    echo "❌ 缺少 PostgreSQL 17 测试组件：$PG_BIN/$binary" >&2
    exit 1
  fi
done
for binary in bash python3 runuser openssl psql go mktemp chown chmod install rm id grep env dirname; do
  require_command "$binary"
done
if [[ "$(id -u)" -ne 0 ]]; then
  echo "❌ 本地隔离 PostgreSQL 测试集群必须由 root 启动。" >&2
  exit 1
fi
if ! id postgres >/dev/null 2>&1; then
  echo "❌ 系统用户 postgres 不存在。" >&2
  exit 1
fi
PG_VERSION="$("$PG_BIN/postgres" --version)"
if [[ ! "$PG_VERSION" =~ PostgreSQL\)\ 17([.]|$) ]]; then
  echo "❌ PostgreSQL 测试二进制版本必须为 17，实际：$PG_VERSION" >&2
  exit 1
fi
if [[ ! -d /var/lib/postgresql ]]; then
  echo "❌ PostgreSQL 数据目录不存在，无法创建隔离测试集群。" >&2
  exit 1
fi
# Refuse to create a temporary cluster when the target filesystem lacks
# a conservative space/inode reserve. The guard runs before mktemp/initdb.
RUNNER_DIR="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
python3 "$RUNNER_DIR/postgres-test-capacity.py" /var/lib/postgresql

TEST_ROOT="$(mktemp -d /var/lib/postgresql/s5m-installer-test.XXXXXX)"
PGDATA="$TEST_ROOT/data"
SOCKET_DIR="$TEST_ROOT/socket"

PG_START_ATTEMPTED=0
CAPACITY_MONITOR_PID=""
CAPACITY_REPORT="$TEST_ROOT/capacity-peak.json"

# pg_ctl relies on postmaster.pid. Independently inspect /proc so a missing or
# damaged PID file cannot make a still-running server look safely stopped.
postgres_process_running_for_data_dir() {
  python3 - "$PGDATA" <<'PY'
import os
import sys

data_dir = os.path.realpath(sys.argv[1])
try:
    entries = os.scandir("/proc")
except OSError as exc:
    print(f"cannot inspect /proc: {exc}", file=sys.stderr)
    sys.exit(2)

for entry in entries:
    if not entry.name.isdigit():
        continue
    base = os.path.join("/proc", entry.name)
    try:
        executable = os.path.basename(os.readlink(os.path.join(base, "exe")))
        cwd = os.path.realpath(os.readlink(os.path.join(base, "cwd")))
    except FileNotFoundError:
        continue
    except PermissionError:
        continue
    except OSError:
        continue
    if executable == "postgres" and cwd == data_dir:
        sys.exit(0)
sys.exit(1)
PY
}

cleanup_test_cluster() {
  local test_status=$?

  if [[ -n "$CAPACITY_MONITOR_PID" ]]; then
    kill -TERM "$CAPACITY_MONITOR_PID" 2>/dev/null || true
    wait "$CAPACITY_MONITOR_PID" 2>/dev/null || true
    CAPACITY_MONITOR_PID=""
  fi
  if [[ -s "$CAPACITY_REPORT" ]]; then
    echo "ℹ️ PostgreSQL 测试期间文件系统容量峰值采样："
    cat "$CAPACITY_REPORT"
  fi
  local pg_status=0
  local stop_status=0
  local postmaster_pid=""

  # A start attempt changes the cleanup contract: only a positively confirmed
  # stopped state permits deletion. Unknown status, missing PID metadata with
  # an unconfirmed server state, or a failed stop retains the whole directory.
  if [[ "$PG_START_ATTEMPTED" == "1" ]]; then
    if runuser -u postgres -- "$PG_BIN/pg_ctl" -D "$PGDATA" status >/dev/null 2>&1; then
      pg_status=0
    else
      pg_status=$?
    fi
    if [[ "$pg_status" -eq 0 ]]; then
      if runuser -u postgres -- "$PG_BIN/pg_ctl" -D "$PGDATA" -m fast -w stop >/dev/null 2>&1; then
        stop_status=0
      else
        stop_status=$?
      fi
      if runuser -u postgres -- "$PG_BIN/pg_ctl" -D "$PGDATA" status >/dev/null 2>&1; then
        pg_status=0
      else
        pg_status=$?
      fi
      if [[ "$pg_status" -eq 0 ]]; then
        echo "❌ 无法停止 PostgreSQL 测试集群（stop=$stop_status）；保留目录：$TEST_ROOT" >&2
        trap - EXIT
        exit 1
      fi
    fi

    # pg_ctl status=3 means not running. Other non-zero statuses are not
    # proof of shutdown; use the PID as an additional guard, then fail closed.
    if [[ -s "$PGDATA/postmaster.pid" ]]; then
      IFS= read -r postmaster_pid < "$PGDATA/postmaster.pid" || true
    fi
    if [[ "$postmaster_pid" =~ ^[1-9][0-9]*$ ]] && kill -0 "$postmaster_pid" 2>/dev/null; then
      echo "❌ PostgreSQL postmaster PID $postmaster_pid 仍存活；保留目录：$TEST_ROOT" >&2
      trap - EXIT
      exit 1
    fi
    if [[ "$pg_status" -ne 3 ]]; then
      echo "❌ 无法确认 PostgreSQL 已停止（pg_ctl status=$pg_status）；保留目录：$TEST_ROOT" >&2
      trap - EXIT
      exit 1
    fi
    if postgres_process_running_for_data_dir; then
      echo "❌ PostgreSQL 进程仍使用该数据目录；保留目录：$TEST_ROOT" >&2
      trap - EXIT
      exit 1
    else
      process_status=$?
    fi
    if [[ "$process_status" -ne 1 ]]; then
      echo "❌ 无法独立确认 PostgreSQL 进程状态（检查码=$process_status）；保留目录：$TEST_ROOT" >&2
      trap - EXIT
      exit 1
    fi
  fi

  if ! rm -rf -- "$TEST_ROOT"; then
    echo "❌ PostgreSQL 测试目录清理失败（Go 测试退出码=$test_status）：$TEST_ROOT" >&2
    trap - EXIT
    exit 1
  fi
  return "$test_status"
}
trap cleanup_test_cluster EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
trap 'exit 129' HUP
# Sample the filesystem throughout initdb and the complete Go test run. This
# measurement establishes an evidence-based minimum before enforcing a limit.
python3 - /var/lib/postgresql "$CAPACITY_REPORT" <<'PY' &
import json
import os
import signal
import sys
import time

path, report = sys.argv[1:]
minimum_bytes = None
minimum_inodes = None
samples = 0
stopped = False

def stop(_signum, _frame):
    global stopped
    stopped = True

signal.signal(signal.SIGTERM, stop)
while not stopped:
    stat = os.statvfs(path)
    available_bytes = stat.f_bavail * stat.f_frsize
    available_inodes = stat.f_favail
    minimum_bytes = available_bytes if minimum_bytes is None else min(minimum_bytes, available_bytes)
    if available_inodes >= 0:
        minimum_inodes = available_inodes if minimum_inodes is None else min(minimum_inodes, available_inodes)
    samples += 1
    time.sleep(0.5)
with open(report, "w", encoding="utf-8") as stream:
    json.dump({"filesystem_path": path, "samples": samples,
               "minimum_available_bytes": minimum_bytes,
               "minimum_available_inodes": minimum_inodes}, stream, ensure_ascii=False)
    stream.write("\n")
PY
CAPACITY_MONITOR_PID=$!
# Install the cleanup trap before changing ownership or creating PGDATA so
# every failure after mktemp removes only this uniquely-created test directory.
chown postgres:postgres "$TEST_ROOT"
chmod 0700 "$TEST_ROOT"
install -o postgres -g postgres -m 0700 -d "$PGDATA" "$SOCKET_DIR"
runuser -u postgres -- "$PG_BIN/initdb" -D "$PGDATA" --no-locale --encoding=UTF8 --auth-local=trust --auth-host=trust -U postgres >/dev/null

# The ephemeral-port probe has a small TOCTOU window. Retry only when
# PostgreSQL explicitly reports an address-in-use bind failure; surface every
# unrelated startup error immediately with its server log.
port_started=0
for attempt in 1 2 3 4 5; do
  TEST_PORT="$(python3 -c 'import socket; s=socket.socket(); s.bind(("127.0.0.1", 0)); print(s.getsockname()[1]); s.close()')"
  if [[ ! "$TEST_PORT" =~ ^[1-9][0-9]{0,4}$ ]] || (( TEST_PORT > 65535 )); then
    echo "❌ 无法为隔离 PostgreSQL 测试集群分配有效 TCP 端口。" >&2
    exit 1
  fi

  printf 'ℹ️ 启动一次性 PostgreSQL 17 测试集群（127.0.0.1:%s，尝试 %s/5）...\n' "${TEST_PORT}" "${attempt}"
  rm -f -- "$TEST_ROOT/postgresql.log"
  PG_START_ATTEMPTED=1
  if runuser -u postgres -- "$PG_BIN/pg_ctl" -D "$PGDATA" \
    -l "$TEST_ROOT/postgresql.log" \
    -o "-h 127.0.0.1 -p $TEST_PORT -k $SOCKET_DIR -c listen_addresses=127.0.0.1 -c unix_socket_directories=$SOCKET_DIR -c max_connections=100" \
    -w start >/dev/null; then
    port_started=1
    break
  fi

  if runuser -u postgres -- "$PG_BIN/pg_ctl" -D "$PGDATA" status >/dev/null 2>&1; then
    pg_status=0
  else
    pg_status=$?
  fi
  if [[ "$pg_status" -eq 0 ]]; then
    echo "❌ PostgreSQL 启动命令失败，但服务实际仍在运行；停止并保留诊断信息。" >&2
    exit 1
  fi
  if [[ "$pg_status" -ne 3 ]]; then
    echo "❌ PostgreSQL 启动失败且无法确认服务状态；保留目录：$TEST_ROOT" >&2
    exit 1
  fi
  if postgres_process_running_for_data_dir; then
    echo "❌ PostgreSQL 启动命令失败，但进程仍使用该数据目录；保留目录：$TEST_ROOT" >&2
    exit 1
  else
    process_status=$?
  fi
  if [[ "$process_status" -ne 1 ]]; then
    echo "❌ 无法独立确认 PostgreSQL 进程状态；保留目录：$TEST_ROOT" >&2
    exit 1
  fi
  if ! grep -Eiq 'address already in use|could not bind .*address|could not create listen socket' "$TEST_ROOT/postgresql.log"; then
    echo "❌ PostgreSQL 启动失败（非端口冲突），日志：$TEST_ROOT/postgresql.log" >&2
    exit 1
  fi
  if [[ "$attempt" -lt 5 ]]; then
    rm -f -- "$PGDATA/postmaster.pid"
  fi
done
if [[ "$port_started" != "1" ]]; then
  echo "❌ PostgreSQL 测试端口连续 5 次冲突；日志：$TEST_ROOT/postgresql.log" >&2
  exit 1
fi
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
