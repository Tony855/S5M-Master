#!/usr/bin/env bash

APP="S5M-Server"
UNIT="s5m-server"
ROOT="$(cd "$(dirname "$0")/.." && pwd)"

# 定位源码目录
if [[ -f "$ROOT/server/main.go" && -f "$ROOT/server/go.mod" ]]; then SRC="$ROOT/server"; elif [[ -f "$ROOT/main.go" && -f "$ROOT/go.mod" ]]; then SRC="$ROOT"; else echo "❌ 缺少 server/ 主控源码（main.go/go.mod）" >&2; exit 1; fi

# 全局路径与变量
ENV_FILE="/etc/s5m-master-server.env"
OLD_ENV_FILE="/etc/s5m-master-server/server.env"
DB_DIR="/var/lib/s5m-master-server"
: "${S5M_DOMAIN:=}"
: "${S5M_EMAIL:=}"
export S5M_DOMAIN S5M_EMAIL
REQUESTED_DOMAIN="$S5M_DOMAIN"
LEGACY_ENV_MIGRATION_CREATED=0
HTTPS_ALREADY_CONFIGURED=0
NGINX_SITE="/etc/nginx/sites-available/s5m-server"
NGINX_ENABLED="/etc/nginx/sites-enabled/s5m-server"
if [[ -n "${1:-}" && -z "$REQUESTED_DOMAIN" ]]; then
  REQUESTED_DOMAIN="$1"
  S5M_DOMAIN="$REQUESTED_DOMAIN"
fi

[[ $EUID -eq 0 ]] || { echo "请使用 sudo bash scripts/install.sh" >&2; exit 1; }

# 所有临时文件放入仅 root 可访问的私有目录，避免使用可预测的 /tmp 文件名。
umask 077
s5m_journal_set_phase preflight_mutating
PREFLIGHT_STATE_DIR="$S5M_INSTALLER_TRANSACTION_DIR/preflight"
install -d -m 0700 "$PREFLIGHT_STATE_DIR"

# Resolve the legacy environment file before PostgreSQL is inspected or changed.
# Keep the source file intact until the installation transaction has snapshotted it.
if [[ -L "$ENV_FILE" ]]; then
  echo "❌ 主控环境文件不能是符号链接：$ENV_FILE" >&2
  exit 1
fi
if [[ -L "$OLD_ENV_FILE" ]]; then
  echo "❌ 旧版主控环境文件不能是符号链接：$OLD_ENV_FILE" >&2
  exit 1
fi
if [[ -e "$ENV_FILE" && ( ! -f "$ENV_FILE" || ! -r "$ENV_FILE" ) ]]; then
  echo "❌ 主控环境文件存在但不是可读取的普通文件：$ENV_FILE" >&2
  exit 1
fi
if [[ -e "$OLD_ENV_FILE" && ( ! -f "$OLD_ENV_FILE" || ! -r "$OLD_ENV_FILE" ) ]]; then
  echo "❌ 旧版主控环境文件存在但不是可读取的普通文件：$OLD_ENV_FILE" >&2
  exit 1
fi
if [[ -e "$ENV_FILE" ]]; then
  cp -a -- "$ENV_FILE" "$PREFLIGHT_STATE_DIR/master-env.before"
  sync -f "$PREFLIGHT_STATE_DIR/master-env.before"
  : > "$PREFLIGHT_STATE_DIR/master-env.present"
else
  : > "$PREFLIGHT_STATE_DIR/master-env.absent"
fi
if [[ -e "$OLD_ENV_FILE" ]]; then
  cp -a -- "$OLD_ENV_FILE" "$PREFLIGHT_STATE_DIR/legacy-env.before"
  sync -f "$PREFLIGHT_STATE_DIR/legacy-env.before"
  : > "$PREFLIGHT_STATE_DIR/legacy-env.present"
else
  : > "$PREFLIGHT_STATE_DIR/legacy-env.absent"
fi
sync -f "$PREFLIGHT_STATE_DIR"
if [[ ! -e "$ENV_FILE" && -f "$OLD_ENV_FILE" ]]; then
  install -D -o root -g root -m 0600 "$OLD_ENV_FILE" "$ENV_FILE"
  LEGACY_ENV_MIGRATION_CREATED=1
  export LEGACY_ENV_MIGRATION_CREATED
  echo "ℹ️ 已在数据库预检前读取并复制旧版主控配置；原文件保留到安装事务完成。"
fi
# Read values using the same quote/backslash rules used by systemd EnvironmentFile.
# This preserves legacy passwords containing spaces, quotes, ampersands or backslashes.
read_env_value() {
  local key="$1"
  python3 - "$ENV_FILE" "$key" <<'PY'
import pathlib
import sys

path = pathlib.Path(sys.argv[1])
key = sys.argv[2]
if not path.exists():
    raise SystemExit(0)

def parse_value(raw):
    raw = raw.lstrip()
    if raw.startswith('"'):
        out = []
        escaped = False
        for char in raw[1:]:
            if escaped:
                out.append({"n": "\n", "r": "\r", "t": "\t"}.get(char, char))
                escaped = False
            elif char == "\\":
                escaped = True
            elif char == '"':
                return "".join(out)
            else:
                out.append(char)
        raise SystemExit("unterminated double-quoted EnvironmentFile value")
    if raw.startswith("'"):
        end = raw.find("'", 1)
        if end < 0:
            raise SystemExit("unterminated single-quoted EnvironmentFile value")
        return raw[1:end]
    out = []
    escaped = False
    for char in raw:
        if escaped:
            out.append(char)
            escaped = False
        elif char == "\\":
            escaped = True
        else:
            out.append(char)
    if escaped:
        raise SystemExit("trailing backslash in EnvironmentFile value")
    return "".join(out).rstrip()

result = ""
for line in path.read_text(encoding="utf-8").splitlines():
    if line.startswith(key + "="):
        result = parse_value(line.split("=", 1)[1])
sys.stdout.write(result)
PY
}

# Keep preflight scratch and a precise snapshot before changing PGDG-owned files.
INSTALL_TMP_DIR="$(mktemp -d /tmp/s5m-server-install.XXXXXX)"
PGDG_KEYRING_DIR="/usr/share/keyrings"
PGDG_KEYRING="$PGDG_KEYRING_DIR/s5m-pgdg.gpg"
PGDG_SOURCE_FILE="/etc/apt/sources.list.d/pgdg.sources"
PGDG_STATE_DIR="$PREFLIGHT_STATE_DIR/pgdg-state"
PGDG_STATE_READY=0
BOOTSTRAP_APT_SOURCE_DIR=""
S5M_INSTALL_COMMITTED=0

# shellcheck source=../lib/pgdg-state.sh
source "$ROOT/scripts/lib/pgdg-state.sh"
PG_CLUSTER_UNIT="postgresql@17-main"
PG_CLUSTER_STATE_CAPTURED=0
PG_CLUSTER_ACTIVE_BEFORE=""
PG_CLUSTER_ENABLED_BEFORE=""
s5m_restore_postgresql_cluster_state() {
  [[ "${PG_CLUSTER_STATE_CAPTURED:-0}" == "1" ]] || return 0
  local failed=0
  case "${PG_CLUSTER_ENABLED_BEFORE:-}" in
    enabled)
      systemctl enable "$PG_CLUSTER_UNIT" >/dev/null 2>&1 || failed=1
      ;;
    enabled-runtime)
      systemctl disable "$PG_CLUSTER_UNIT" >/dev/null 2>&1 || failed=1
      systemctl enable --runtime "$PG_CLUSTER_UNIT" >/dev/null 2>&1 || failed=1
      ;;
    masked|masked-runtime)
      : # Preserve the pre-existing mask; enable --now would not have succeeded.
      ;;
    *)
      systemctl disable "$PG_CLUSTER_UNIT" >/dev/null 2>&1 || {
        [[ "$(systemctl is-enabled "$PG_CLUSTER_UNIT" 2>/dev/null || true)" == "enabled" ]] && failed=1
      }
      ;;
  esac
  if [[ "${PG_CLUSTER_ACTIVE_BEFORE:-}" == "active" ]]; then
    systemctl start "$PG_CLUSTER_UNIT" >/dev/null 2>&1 || failed=1
  else
    systemctl stop "$PG_CLUSTER_UNIT" >/dev/null 2>&1 || {
      # A cluster unit may not exist on a first-install failure.
      systemctl is-active --quiet "$PG_CLUSTER_UNIT" 2>/dev/null && failed=1
    }
  fi
  return "$failed"
}
# Capture before apt can install/start PostgreSQL packages or create a new cluster.
PG_CLUSTER_ENABLED_BEFORE="$(systemctl is-enabled "$PG_CLUSTER_UNIT" 2>/dev/null || true)"
PG_CLUSTER_ACTIVE_BEFORE="$(systemctl is-active "$PG_CLUSTER_UNIT" 2>/dev/null || true)"
PG_CLUSTER_STATE_CAPTURED=1
s5m_journal_write_snapshot pg-cluster-enabled-before "$PG_CLUSTER_ENABLED_BEFORE"
s5m_journal_write_snapshot pg-cluster-active-before "$PG_CLUSTER_ACTIVE_BEFORE"
_s5m_preflight_cleanup_failed=0
_s5m_preflight_exit() {
  local exit_status=$?
  trap - EXIT
  if [[ "${S5M_INSTALL_COMMITTED:-0}" != "1" && "${LEGACY_ENV_MIGRATION_CREATED:-0}" == "1" ]]; then
    if ! rm -f -- "$ENV_FILE"; then
      echo "❌ 无法清理本次迁移创建的主控环境文件：$ENV_FILE" >&2
      _s5m_preflight_cleanup_failed=1
      [[ "$exit_status" -ne 0 ]] || exit_status=1
    fi
  fi
  if [[ "${S5M_INSTALL_COMMITTED:-0}" != "1" && "${PG_CLUSTER_STATE_CAPTURED:-0}" == "1" ]]; then
    if ! s5m_restore_postgresql_cluster_state; then
      echo "❌ PostgreSQL 17 main cluster 服务状态未能恢复到安装前状态：$PG_CLUSTER_UNIT" >&2
      _s5m_preflight_cleanup_failed=1
      [[ "$exit_status" -ne 0 ]] || exit_status=1
    fi
  fi
  if [[ "${S5M_INSTALL_COMMITTED:-0}" != "1" && "${PGDG_STATE_READY:-0}" == "1" ]]; then
    if ! s5m_restore_pgdg_state "$PGDG_STATE_DIR" "$PGDG_KEYRING_DIR" "$PGDG_KEYRING" "$PGDG_SOURCE_FILE"; then
      echo "❌ PGDG 源/keyring 回滚未能完整恢复；请检查安装输出并人工核对：$PGDG_KEYRING_DIR 与 $PGDG_SOURCE_FILE" >&2
      _s5m_preflight_cleanup_failed=1
      [[ "$exit_status" -ne 0 ]] || exit_status=1
    fi
  fi
  rm -rf -- "$INSTALL_TMP_DIR" || true
  if [[ -n "${BOOTSTRAP_APT_SOURCE_DIR:-}" ]]; then rm -rf -- "$BOOTSTRAP_APT_SOURCE_DIR" || true; fi
  _journal_status="$(s5m_journal_get_status 2>/dev/null || true)"
  if [[ "$_s5m_preflight_cleanup_failed" == "1" && ( "$_journal_status" == "active" || "$_journal_status" == "rolled_back" ) ]]; then
    s5m_journal_set_status manual_intervention_required || true
  elif [[ "$_journal_status" == "active" ]]; then
    s5m_journal_set_status rolled_back || true
  fi
  unset _journal_status
  exit "$exit_status"
}
trap _s5m_preflight_exit EXIT

if ! s5m_snapshot_pgdg_state "$PGDG_STATE_DIR" "$PGDG_KEYRING_DIR" "$PGDG_KEYRING" "$PGDG_SOURCE_FILE"; then
  echo "❌ 无法安全快照 PGDG 源/keyring，停止安装。" >&2
  exit 1
fi
PGDG_STATE_READY=1
s5m_journal_write_snapshot preflight_snapshot_complete yes

# curl 在 umask 077 下创建的文件默认为 0600，APT 的 _apt 用户无法读取。
# Repair legacy permissions only after the original state is saved.
# shellcheck source=../lib/pgdg-keyring.sh
source "$ROOT/scripts/lib/pgdg-keyring.sh"
# Bootstrap dependency updates use an isolated source view so a stale PGDG
# entry cannot block installation before the pinned keyring is prepared.
# The host's APT source files are never edited by this bootstrap step.
# shellcheck source=../lib/apt-bootstrap.sh
source "$ROOT/scripts/lib/apt-bootstrap.sh"
if ! s5m_prepare_pgdg_keyring_read_access "$PGDG_KEYRING"; then
  exit 1
fi

# [修复 P1-7] 先补齐基础依赖，再检测现有 HTTPS
# 原因：原脚本在 apt 安装前就用 python3/openssl，最小化系统会漏检现有证书
export DEBIAN_FRONTEND=noninteractive
_bootstrap_deps=()
for c in curl python3 openssl gpg; do
  command -v "$c" >/dev/null 2>&1 || _bootstrap_deps+=("$c")
done
[[ -d /etc/ssl/certs ]] || _bootstrap_deps+=(ca-certificates)
if [[ ${#_bootstrap_deps[@]} -gt 0 ]]; then
  echo "ℹ️ 缺少基础依赖：${_bootstrap_deps[*]}，正在安装..."
  BOOTSTRAP_APT_SOURCE_DIR="$(mktemp -d /run/s5m-apt-bootstrap.XXXXXX)" || { echo "❌ 无法创建临时 APT 引导目录。" >&2; exit 1; }
  chmod 0755 "$BOOTSTRAP_APT_SOURCE_DIR" || { echo "❌ 无法设置临时 APT 引导目录权限。" >&2; exit 1; }
  if ! s5m_create_bootstrap_apt_sources /etc/apt/sources.list /etc/apt/sources.list.d "$BOOTSTRAP_APT_SOURCE_DIR"; then
    echo "❌ 无法安全生成临时 APT 引导源；未修改系统 APT 源。" >&2
    exit 1
  fi
  if ! s5m_apt_get_update_without_pgdg "$BOOTSTRAP_APT_SOURCE_DIR"; then
    echo "❌ 基础 APT 源更新失败；PGDG 条目已在临时引导视图中隔离，系统源文件未修改。" >&2
    exit 1
  fi
  if ! apt-get -o "Dir::Etc::sourcelist=$BOOTSTRAP_APT_SOURCE_DIR/sources.list" -o "Dir::Etc::sourceparts=$BOOTSTRAP_APT_SOURCE_DIR/sources.list.d" install -y -qq "${_bootstrap_deps[@]}" >/dev/null; then
    echo "❌ 基础依赖安装失败：${_bootstrap_deps[*]}" >&2
    exit 1
  fi
fi

# 解析 nginx -T 输出，查找已存在的 S5M HTTPS 虚拟主机
# 只复用 443+ssl+proxy_pass 127.0.0.1:8080 且证书有效的 server 块
if command -v nginx >/dev/null 2>&1; then
  while IFS=$'\t' read -r detected_domain cert_path key_path source_file; do
    [[ -n "$detected_domain" && -n "$cert_path" && -n "$key_path" ]] || continue
    [[ "$detected_domain" != "_" && "$detected_domain" != *'*'* ]] || continue
    [[ -z "$REQUESTED_DOMAIN" || "$REQUESTED_DOMAIN" == "$detected_domain" ]] || continue
    [[ -s "$cert_path" && -s "$key_path" ]] || continue
    command -v openssl >/dev/null 2>&1 || continue
    # 校验证书是否匹配域名且未过期
    openssl x509 -in "$cert_path" -noout -checkhost "$detected_domain" >/dev/null 2>&1 || continue
    openssl x509 -in "$cert_path" -noout -checkend 0 >/dev/null 2>&1 || continue
    if nginx -t >/dev/null 2>&1; then
      S5M_DOMAIN="$detected_domain"
      HTTPS_ALREADY_CONFIGURED=1
      printf '🔐 检测到现有 S5M HTTPS 配置：%s（%s），复用现有证书，不重新询问域名或签发证书。\n' "${S5M_DOMAIN:-}" "${source_file:-}"
      break
    fi
  done < <(nginx -T 2>/dev/null | python3 -c '
import re, sys
text = re.sub(r"(?m)^\s*#.*$", "", sys.stdin.read())
# 按大括号切分 server 块
for match in re.finditer(r"(?m)^\s*server\s*\{", text):
    start = match.end()
    depth = 1
    i = start
    while i < len(text) and depth:
        if text[i] == "{": depth += 1
        elif text[i] == "}": depth -= 1
        i += 1
    block = text[start:i-1]
    listen = re.search(r"(?m)^\s*listen\s+(?:\[::\]:)?443\s+[^;]*\bssl\b[^;]*;", block)
    proxy = re.search(r"(?m)^\s*proxy_pass\s+http://127\.0\.0\.1:8080(?:[/;\s]|$)", block)
    cert = re.search(r"(?m)^\s*ssl_certificate\s+([^;]+);", block)
    key = re.search(r"(?m)^\s*ssl_certificate_key\s+([^;]+);", block)
    names = re.search(r"(?m)^\s*server_name\s+([^;]+);", block)
    if not (listen and proxy and cert and key and names): continue
    cert_path, key_path = cert.group(1).strip(), key.group(1).strip()
    for domain in names.group(1).split():
        if domain != "_" and "*" not in domain and not domain.startswith("$"):
            print("\t".join((domain, cert_path, key_path, "nginx -T server block")))
')
fi

# 未检测到现有 HTTPS 且是交互终端时，才询问域名
if [[ -z "$S5M_DOMAIN" && "$HTTPS_ALREADY_CONFIGURED" -eq 0 && -t 0 ]]; then
  echo "尚未检测到可复用的 S5M HTTPS 配置。"
  read -r -p "请输入面板域名（留空则暂不配置 HTTPS）: " S5M_DOMAIN
  if [[ -n "$S5M_DOMAIN" ]]; then
    read -r -p "Let's Encrypt 邮箱 [v2wallid@gmail.com]: " S5M_EMAIL
    S5M_EMAIL="${S5M_EMAIL:-v2wallid@gmail.com}"
  fi
fi

# 域名格式校验
if [[ -n "$S5M_DOMAIN" && ! "$S5M_DOMAIN" =~ ^([A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?\.)+[A-Za-z]{2,63}$ ]]; then
  echo "❌ S5M_DOMAIN 格式无效：$S5M_DOMAIN" >&2
  exit 1
fi
if [[ -n "$S5M_DOMAIN" && "$HTTPS_ALREADY_CONFIGURED" -eq 0 && -z "$S5M_EMAIL" ]]; then
  S5M_EMAIL="v2wallid@gmail.com"
fi
BIN="/opt/S5M-Server/S5M-Server"

# 检测是否已存在 S5M Next，避免覆盖
if systemctl is-active --quiet s5m-next 2>/dev/null || [[ -x /opt/s5m-next/bin/s5m-next ]]; then
  echo "检测到现有 S5M Next 部署。为防止覆盖数据库/服务，安装器已停止。" >&2
  exit 2
fi

# 检查前端资源是否完整
for f in web/index.html web/app.js web/admin-telemetry.js web/admin-proxy-import.js web/admin-agent-snapshot.js web/admin-ws-rpc.js web/vendor/vue.global.prod.js web/vendor/element-plus.full.js web/vendor/element-plus.css; do
  if [[ ! -s "$SRC/$f" ]]; then echo "❌ 缺少前端资源: $SRC/$f" >&2; exit 1; fi
done

# 安装系统依赖（含可选的 nginx/certbot）
apt_packages=(ca-certificates curl git build-essential postgresql-17 postgresql-client-17 libcap2-bin openssl python3 gzip iproute2 util-linux acl)
if [[ -n "$S5M_DOMAIN" ]]; then apt_packages+=(nginx certbot python3-certbot-nginx); fi
# PostgreSQL 17 is the only supported application database.
# Use the official PGDG repository so Ubuntu's older distribution snapshot cannot silently install PostgreSQL 16.
. /etc/os-release
if [[ "${ID:-}" != "debian" && "${ID:-}" != "ubuntu" ]] || [[ -z "${VERSION_CODENAME:-}" ]]; then
  echo "❌ PostgreSQL 17 安装仅支持具有 VERSION_CODENAME 的 Debian/Ubuntu 系统。" >&2
  exit 1
fi
install -d -m 0755 "$PGDG_KEYRING_DIR"
if ! s5m_prepare_pgdg_keyring_read_access "$PGDG_KEYRING"; then
  exit 1
fi
PGDG_KEY_ASC="$(mktemp "$INSTALL_TMP_DIR/pgdg-key.XXXXXX.asc")"
if ! curl -fsSL https://www.postgresql.org/media/keys/ACCC4CF8.asc -o "$PGDG_KEY_ASC"; then
  echo "❌ 下载 PostgreSQL 官方 PGDG 签名密钥失败。" >&2
  exit 1
fi
if ! s5m_install_pgdg_keyring "$PGDG_KEY_ASC" "$PGDG_KEYRING" "B97B0AFCAA1A47F044F244A07FCC7D46ACCC4CF8"; then
  echo "❌ PGDG 公钥格式或完整指纹校验失败，拒绝配置 APT 源。" >&2
  exit 1
fi
if ! s5m_prepare_pgdg_keyring_read_access "$PGDG_KEYRING"; then
  exit 1
fi
cat > "$PGDG_SOURCE_FILE" <<PGDGEOF
Types: deb
URIs: https://apt.postgresql.org/pub/repos/apt
Suites: ${VERSION_CODENAME}-pgdg
Architectures: $(dpkg --print-architecture)
Components: main
Signed-By: /usr/share/keyrings/s5m-pgdg.gpg
PGDGEOF

# [修复 P2-8] apt 失败时给出明确提示
if ! apt-get update -qq; then
  echo "❌ apt-get update 失败，请检查网络或 apt 源配置" >&2
  exit 1
fi
if ! apt-get install -y -qq "${apt_packages[@]}" > /dev/null; then
  echo "❌ apt-get install 失败：${apt_packages[*]}" >&2
  exit 1
fi

# Use the pinned, checksum-verified Go toolchain instead of the distribution package.
# shellcheck source=../lib/go-toolchain.sh
source "$ROOT/scripts/lib/go-toolchain.sh"
s5m_install_go_toolchain || exit 1

# shellcheck source=../lib/postgres-command-paths.sh
source "$ROOT/scripts/lib/postgres-command-paths.sh"
s5m_resolve_postgres_commands || exit 1

# Do not start the PostgreSQL meta-unit: it can start unrelated installed clusters.
# Start/enable only the supported PostgreSQL 17 main cluster.
systemctl enable --now "$PG_CLUSTER_UNIT"
PG_PORT="$("$PG_LSCLUSTERS_BIN" 2>/dev/null | awk '$1 == "17" && $2 == "main" && $4 == "online" { print $3; exit }')"
if [[ -z "$PG_PORT" ]]; then
  echo "❌ PostgreSQL 17 main cluster 未运行；请检查 pg_lsclusters 与 journalctl -u postgresql。" >&2
  exit 1
fi
for _ in $(seq 1 30); do
  "$PG_ISREADY_BIN" -h 127.0.0.1 -p "$PG_PORT" -U postgres -d postgres >/dev/null 2>&1 && break
  sleep 1
done
"$PG_ISREADY_BIN" -h 127.0.0.1 -p "$PG_PORT" -U postgres -d postgres >/dev/null 2>&1 || {
  echo "❌ PostgreSQL 17 未能在 127.0.0.1:$PG_PORT 就绪。" >&2
  exit 1
}

DATABASE_NAME="s5m_master"
DATABASE_USER="s5m_master_app"
DATABASE_ADMIN_USER="s5m_master_maintenance"
DATABASE_EXISTED_BEFORE_INSTALL=0
if runuser -u postgres -- "$PSQL_BIN" -p "$PG_PORT" -tAc "SELECT 1 FROM pg_database WHERE datname='$DATABASE_NAME'" | grep -qx 1; then
  DATABASE_EXISTED_BEFORE_INSTALL=1
fi
# 首次安装时环境文件尚不存在；不要在 set -euo pipefail 下对缺失文件执行 sed。
DB_PASSWORD=""
DB_ADMIN_PASSWORD=""
if [[ -e "$ENV_FILE" || -L "$ENV_FILE" ]]; then
  if [[ ! -f "$ENV_FILE" || ! -r "$ENV_FILE" ]]; then
    echo "❌ 数据库环境文件存在但不是可读取的普通文件：$ENV_FILE" >&2
    exit 1
  fi
  DB_PASSWORD="$(read_env_value S5M_DATABASE_PASSWORD)"
  DB_ADMIN_PASSWORD="$(read_env_value S5M_DATABASE_ADMIN_PASSWORD)"
fi
DB_PASSWORD="${DB_PASSWORD:-$(openssl rand -hex 32)}"
DB_ADMIN_PASSWORD="${DB_ADMIN_PASSWORD:-$(openssl rand -hex 32)}"

# Preflight is read-only with respect to application roles and database.
# Record exactly which resources already exist; creation is deferred until the
# transaction snapshot and rollback traps are active in 20-transaction.sh.
APP_ROLE_EXISTED_BEFORE_INSTALL=0
ADMIN_ROLE_EXISTED_BEFORE_INSTALL=0
if runuser -u postgres -- "$PSQL_BIN" -p "$PG_PORT" -tAc "SELECT 1 FROM pg_roles WHERE rolname='$DATABASE_USER'" | grep -qx 1; then
  APP_ROLE_EXISTED_BEFORE_INSTALL=1
fi
if runuser -u postgres -- "$PSQL_BIN" -p "$PG_PORT" -tAc "SELECT 1 FROM pg_roles WHERE rolname='$DATABASE_ADMIN_USER'" | grep -qx 1; then
  ADMIN_ROLE_EXISTED_BEFORE_INSTALL=1
fi
if [[ "$DATABASE_EXISTED_BEFORE_INSTALL" == "1" && ( "$APP_ROLE_EXISTED_BEFORE_INSTALL" != "1" || "$ADMIN_ROLE_EXISTED_BEFORE_INSTALL" != "1" ) ]]; then
  echo "❌ 已存在 s5m_master 数据库，但应用角色或维护角色缺失；为避免接管/修改现有数据库，安装器停止。" >&2
  exit 1
fi

# Existing role passwords are immutable. Validate any pre-existing role using
# the configured credentials; a fresh role will be created only after snapshot.
# Membership is inspected read-only here; the transaction grants it only after
# its rollback snapshot and traps are armed.
ADMIN_HAS_APP_MEMBERSHIP=0
if [[ "$APP_ROLE_EXISTED_BEFORE_INSTALL" == "1" && "$ADMIN_ROLE_EXISTED_BEFORE_INSTALL" == "1" ]]; then
  if runuser -u postgres -- "$PSQL_BIN" -p "$PG_PORT" -tAc \
    "SELECT 1 FROM pg_auth_members
     WHERE roleid = (SELECT oid FROM pg_roles WHERE rolname='$DATABASE_USER')
       AND member = (SELECT oid FROM pg_roles WHERE rolname='$DATABASE_ADMIN_USER')" | grep -qx 1; then
    ADMIN_HAS_APP_MEMBERSHIP=1
  fi
fi
if [[ "$APP_ROLE_EXISTED_BEFORE_INSTALL" == "1" ]]; then
  APP_CHECK_DATABASE="postgres"
  if [[ "$DATABASE_EXISTED_BEFORE_INSTALL" == "1" ]]; then APP_CHECK_DATABASE="$DATABASE_NAME"; fi
  if ! PGPASSWORD="$DB_PASSWORD" "$PSQL_BIN" -X -h 127.0.0.1 -p "$PG_PORT" -U "$DATABASE_USER" -d "$APP_CHECK_DATABASE" -v ON_ERROR_STOP=1 -tAc 'SELECT 1' >/dev/null; then
    echo "❌ s5m_master_app 凭据与现有 PostgreSQL 角色不匹配；未修改角色密码。请恢复正确的环境文件后重试。" >&2
    exit 1
  fi
fi
if [[ "$ADMIN_ROLE_EXISTED_BEFORE_INSTALL" == "1" ]]; then
  if ! PGPASSWORD="$DB_ADMIN_PASSWORD" "$PSQL_BIN" -X -h 127.0.0.1 -p "$PG_PORT" -U "$DATABASE_ADMIN_USER" -d postgres -v ON_ERROR_STOP=1 -tAc 'SELECT 1' >/dev/null; then
    echo "❌ s5m_master_maintenance 凭据与现有 PostgreSQL 角色不匹配；未修改角色密码。请恢复正确的环境文件后重试。" >&2
    exit 1
  fi
fi

S5M_DATABASE_PASSWORD="$DB_PASSWORD"
S5M_DATABASE_ADMIN_PASSWORD="$DB_ADMIN_PASSWORD"
urlencode_pg_uri_component() {
  python3 -c 'import sys; from urllib.parse import quote; print(quote(sys.argv[1], safe=""))' "$1"
}
DATABASE_USER_URI="$(urlencode_pg_uri_component "$DATABASE_USER")"
DATABASE_ADMIN_USER_URI="$(urlencode_pg_uri_component "$DATABASE_ADMIN_USER")"
DB_PASSWORD_URI="$(urlencode_pg_uri_component "$DB_PASSWORD")"
DB_ADMIN_PASSWORD_URI="$(urlencode_pg_uri_component "$DB_ADMIN_PASSWORD")"
S5M_DATABASE_URL="postgresql://$DATABASE_USER_URI:$DB_PASSWORD_URI@127.0.0.1:$PG_PORT/$DATABASE_NAME?sslmode=disable"
S5M_DATABASE_ADMIN_URL="postgresql://$DATABASE_ADMIN_USER_URI:$DB_ADMIN_PASSWORD_URI@127.0.0.1:$PG_PORT/postgres?sslmode=disable"
export DATABASE_NAME DATABASE_USER DATABASE_ADMIN_USER DATABASE_EXISTED_BEFORE_INSTALL APP_ROLE_EXISTED_BEFORE_INSTALL ADMIN_ROLE_EXISTED_BEFORE_INSTALL ADMIN_HAS_APP_MEMBERSHIP
export S5M_DATABASE_PASSWORD S5M_DATABASE_ADMIN_PASSWORD S5M_DATABASE_URL S5M_DATABASE_ADMIN_URL

# 判断 S5M 后端监听端口
PORT_TO_USE=""
if [[ -n "$S5M_DOMAIN" ]]; then
  # HTTPS 模式下固定走 127.0.0.1:8080
  PORT_TO_USE=8080
elif [[ -r "$ENV_FILE" ]]; then
  # 无域名但已有 env：沿用原 S5M_ADDR 端口
  EXISTING_ADDR="$(read_env_value S5M_ADDR)"
  if [[ "$EXISTING_ADDR" =~ :([0-9]+)$ ]]; then PORT_TO_USE="${BASH_REMATCH[1]}"; fi
fi
if [[ -z "$PORT_TO_USE" ]]; then
  if command -v nginx >/dev/null 2>&1 && systemctl is-active --quiet nginx 2>/dev/null; then
    PORT_TO_USE=8080
  else
    PORT_TO_USE=80
  fi
fi

if [[ ! "$PORT_TO_USE" =~ ^[0-9]{1,5}$ ]] || (( PORT_TO_USE < 1 || PORT_TO_USE > 65535 )); then
  echo "❌ 后端端口配置无效：${PORT_TO_USE:-空值}；必须是 1–65535 的整数。" >&2
  exit 1
fi

# 端口冲突检测，识别占用进程
if ss -lntp 2>/dev/null | grep -Eq "[:.]${PORT_TO_USE}[[:space:]]"; then
    echo "⚠️ S5M 后端端口 ${PORT_TO_USE} 已被占用，正在识别进程..."
    OLD_PID="$(ss -lntp 2>/dev/null | grep -E "[:.]${PORT_TO_USE}[[:space:]]" | grep -oP 'pid=\K[0-9]+' | head -n1 || true)"
    OLD_CMD="$(ps -p "$OLD_PID" -o comm= 2>/dev/null || true)"
    if [[ "$OLD_CMD" == *"S5M-Server"* ]]; then
        echo "ℹ️ 检测到现有 S5M-Server（PID: ${OLD_PID}），保留进程，不强制停止。"
    elif [[ "$OLD_CMD" == *"nginx"* && "$PORT_TO_USE" == "80" ]]; then
        echo "ℹ️ 端口 80 是现有 Nginx 的公共入口；不将其误判为 S5M 后端冲突。"
    else
        echo "❌ S5M 后端端口 ${PORT_TO_USE} 被其他程序 ($OLD_CMD, PID: ${OLD_PID:-未知}) 占用！" >&2
        echo "为避免中断现有服务，安装器停止操作；请先确认后端端口配置。" >&2
        exit 1
    fi
fi
