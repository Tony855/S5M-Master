#!/usr/bin/env bash
# 现在已有可用快照和 ERR 回滚；可安全配置 S5M-Server 运行环境。
s5m_journal_set_phase runtime_mutating
install -d -o s5m-server -g s5m-server -m 0750 "$DB_DIR" "$DB_DIR/backups"
chown -R s5m-server:s5m-server "$DB_DIR"
chmod -R go-rwx "$DB_DIR"
install -d -m 0755 /opt/S5M-Server

# 迁移旧路径 env 文件
if [[ -f "$OLD_ENV_FILE" && ! -f "$ENV_FILE" ]]; then mv "$OLD_ENV_FILE" "$ENV_FILE"
elif [[ -f "$OLD_ENV_FILE" && -f "$ENV_FILE" ]]; then mv "$OLD_ENV_FILE" "$OLD_ENV_FILE.unused.$STAMP"; fi

# [修复 P0-2] 新 env 的 S5M_ADDR 必须与 PORT_TO_USE 一致
if [[ ! -f "$ENV_FILE" ]]; then
  if [[ -n "$S5M_DOMAIN" ]]; then
    S5M_ADDR_DEFAULT="127.0.0.1:${PORT_TO_USE}"
  else
    S5M_ADDR_DEFAULT=":${PORT_TO_USE}"
  fi
  cat > "$ENV_FILE" <<ENVEOF
S5M_ADDR=$S5M_ADDR_DEFAULT
S5M_DATABASE_PASSWORD=$S5M_DATABASE_PASSWORD
S5M_DATABASE_ADMIN_PASSWORD=$S5M_DATABASE_ADMIN_PASSWORD
S5M_DATABASE_URL=$S5M_DATABASE_URL
S5M_DATABASE_ADMIN_URL=$S5M_DATABASE_ADMIN_URL
S5M_BACKUP=$DB_DIR/backups
S5M_ADMIN_USER=admin
S5M_JWT_SECRET=$(openssl rand -hex 32)
ENVEOF
  chmod 0600 "$ENV_FILE"
fi

# 旧 env 补齐字段；HTTPS 模式下强制 S5M_ADDR 指向本地后端端口
if [[ -n "$S5M_DOMAIN" ]]; then
  if grep -qE '^S5M_ADDR=' "$ENV_FILE"; then
    sed -i "s#^S5M_ADDR=.*#S5M_ADDR=127.0.0.1:${PORT_TO_USE}#" "$ENV_FILE"
  else
    printf '\nS5M_ADDR=127.0.0.1:%s\n' "$PORT_TO_USE" >> "$ENV_FILE"
  fi
fi
for entry in \
  "S5M_ADDR=:${PORT_TO_USE}" \
  "S5M_BACKUP=$DB_DIR/backups" \
  "S5M_ADMIN_USER=admin"; do
  key="${entry%%=*}"
  if ! grep -qE "^${key}=" "$ENV_FILE"; then
    printf '%s\n' "$entry" >> "$ENV_FILE"
  fi
done
set_env_value() {
  local key="$1" value="$2"
  S5M_ENV_KEY="$key" S5M_ENV_VALUE="$value" python3 - "$ENV_FILE" <<'PY'
import os
import pathlib
import sys
import tempfile

path = pathlib.Path(sys.argv[1])
key = os.environ["S5M_ENV_KEY"]
value = os.environ["S5M_ENV_VALUE"]
if not key or any(ch in key for ch in "=\r\n") or any(ch in value for ch in "\r\n"):
    raise SystemExit("invalid environment key/value")
lines = path.read_text(encoding="utf-8").splitlines() if path.exists() else []
escaped_value = value.replace("\\", "\\\\").replace('"', '\\"')
if key in {"S5M_DATABASE_PASSWORD", "S5M_DATABASE_ADMIN_PASSWORD", "S5M_DATABASE_URL", "S5M_DATABASE_ADMIN_URL"}:
    serialized_value = '"' + escaped_value + '"'
else:
    serialized_value = value
updated = []
written = False
for line in lines:
    if line.startswith(key + "="):
        if not written:
            updated.append(key + "=" + serialized_value)
            written = True
    else:
        updated.append(line)
if not written:
    updated.append(key + "=" + serialized_value)
fd, temp_name = tempfile.mkstemp(prefix="." + path.name + ".", dir=str(path.parent))
try:
    with os.fdopen(fd, "w", encoding="utf-8", newline="\n") as stream:
        stream.write("\n".join(updated) + "\n")
        stream.flush()
        os.fsync(stream.fileno())
    os.chmod(temp_name, 0o600)
    os.replace(temp_name, path)
    os.chmod(path, 0o600)
finally:
    if os.path.exists(temp_name):
        os.unlink(temp_name)
PY
}
set_env_value S5M_DATABASE_PASSWORD "$S5M_DATABASE_PASSWORD"
set_env_value S5M_DATABASE_ADMIN_PASSWORD "$S5M_DATABASE_ADMIN_PASSWORD"
set_env_value S5M_DATABASE_URL "$S5M_DATABASE_URL"
set_env_value S5M_DATABASE_ADMIN_URL "$S5M_DATABASE_ADMIN_URL"
chmod 0600 "$ENV_FILE"

# Bootstrap credentials only for a database without users. Existing databases
# keep their authentication state and initial credential files are never rewritten.
source "$ROOT/scripts/lib/admin-credentials.sh"
ensure_admin_credentials "$ENV_FILE" "/root/S5M-Server-credentials.txt" "$S5M_DATABASE_URL"

# 主控只部署控制平面；现存历史配置保留，不在升级时改写。

# 只在临时构建目录准备源码；/opt/S5M-Server 仅保留运行所需的主控二进制。
# source/main.go 使用 go:embed 将 web 资源编入二进制，运行时不需要源码或前端文件。
BUILD_DIR="$(mktemp -d "$INSTALL_TMP_DIR/build.XXXXXX")"
cp -a "$SRC/." "$BUILD_DIR/"
# Use function positional parameters for every Go build setting. The installer
# sources phases into one Bash process and enables strict nounset; positional
# parameters cannot be invalidated by ambient variables or shell startup hooks.
_s5m_build_server() {
  local actual_go_version
  actual_go_version="$(GOTOOLCHAIN=local go env GOVERSION 2>/dev/null)" || rollback_install "读取 Go 工具链版本失败"
  if [[ "$actual_go_version" != "go1.27.5" ]]; then
    rollback_install "Go 工具链版本不匹配（需要 go1.27.5，当前为 ${actual_go_version:-未知}）"
  fi
  if [[ ! "$3" =~ ^[1-9][0-9]*$ || ! "$4" =~ ^[1-9][0-9]*$ || ! "$5" =~ ^[1-9][0-9]*$ ]]; then
    echo "❌ Go 资源参数必须为正整数（S5M_GO_PARALLELISM / S5M_GO_MAX_PROCS / S5M_GO_GC）。" >&2
    rollback_install "Go 资源参数无效"
    exit 1
  fi

  # 拉依赖、完整测试并编译；任何一步失败都不触碰现有主控二进制。
  cd "$1"
  # Use the reviewed go.mod/go.sum as committed. Production installation must
  # not rewrite module manifests or perform an implicit dependency tidy.
  echo "ℹ️ [Go 1/3] 下载已锁定的依赖..."
  if ! GOTOOLCHAIN=local GOMAXPROCS="$4" GOGC="$5" go mod download; then
    rollback_install "Go 依赖下载失败"
    echo "❌ go mod download 失败，已尝试恢复安装前状态；备份在 $BACKUP" >&2
    exit 1
  fi

  if [[ "${SKIP_TEST:-0}" != "1" ]]; then
    if ! env -u S5M_INSTALL_TEST_USE_EXTERNAL_DATABASE bash "$ROOT/scripts/lib/run-postgres-tests.sh" "$1" "$3" "$4" "$5"; then
      rollback_install "Go 单元测试失败"
      echo "❌ Go 完整测试失败，已尝试恢复安装前状态；备份在 $BACKUP" >&2
      echo "   测试使用独立的一次性 PostgreSQL 17 集群，不会连接或修改生产数据库。" >&2
      exit 1
    fi
  else
    echo "⚠️ [Go 2/3] 按显式设置跳过测试（SKIP_TEST=1）。"
  fi

  echo "ℹ️ [Go 3/3] 编译 S5M-Server（包并行度=$3，GOMAXPROCS=$4，GOGC=$5）..."
  if ! GOTOOLCHAIN=local GOMAXPROCS="$4" GOGC="$5" go build -p "$3" -trimpath -ldflags='-s -w' -o "$1/S5M-Server.new" .; then
    rollback_install "S5M-Server 编译失败"
    echo "❌ go build 失败，已尝试恢复安装前状态；备份在 $BACKUP" >&2
    exit 1
  fi
  install -o root -g root -m 0755 "$1/S5M-Server.new" "$2"
  setcap cap_net_bind_service=+ep "$2" || true
}
_s5m_build_server "$BUILD_DIR" "$BIN" "${S5M_GO_PARALLELISM:-1}" "${S5M_GO_MAX_PROCS:-1}" "${S5M_GO_GC:-50}"
unset -f _s5m_build_server

# 写入 s5m-server.service
cat > /etc/systemd/system/s5m-server.service <<SERVICEEOF
[Unit]
Description=S5M-Server Control Panel
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
User=s5m-server
Group=s5m-server
SupplementaryGroups=systemd-journal
EnvironmentFile=$ENV_FILE
ExecStart=$BIN
Restart=on-failure
RestartSec=3
NoNewPrivileges=true
PrivateTmp=true
ProtectSystem=strict
ProtectHome=true
ReadWritePaths=$DB_DIR
AmbientCapabilities=CAP_NET_BIND_SERVICE
CapabilityBoundingSet=CAP_NET_BIND_SERVICE
LockPersonality=true
RestrictSUIDSGID=true

[Install]
WantedBy=multi-user.target
SERVICEEOF

systemctl daemon-reload
systemctl enable "$UNIT"
if ! systemctl restart "$UNIT"; then
  echo "❌ S5M-Server 服务启动失败。请检查：journalctl -u $UNIT -n 100 --no-pager" >&2
  systemctl status "$UNIT" --no-pager -l >&2 || true
  rollback_install "S5M-Server 启动失败"
  exit 1
fi

# 解析端口并做健康检查（最多 20 秒）
ADDR="$(grep -E '^S5M_ADDR=' "$ENV_FILE" | cut -d= -f2-)"
PORT="${ADDR##*:}"
[[ -z "$PORT" ]] && PORT=80

HEALTH_OK=0
for _ in $(seq 1 20); do
  if curl -fsS --max-time 2 "http://127.0.0.1:${PORT}/api/v1/health" >"$INSTALL_TMP_DIR/server-health.json" 2>/dev/null; then HEALTH_OK=1; break; fi
  sleep 1
done

if [[ "$HEALTH_OK" -ne 1 ]] || ! grep -Eq '"status"[[:space:]]*:[[:space:]]*"ok"' "$INSTALL_TMP_DIR/server-health.json" 2>/dev/null; then
  echo "❌ 健康检查失败（端口 ${PORT}），正在恢复安装前状态..." >&2
  rollback_install "健康检查失败（端口 ${PORT}）"
  exit 1
fi

