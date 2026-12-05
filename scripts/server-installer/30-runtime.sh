#!/usr/bin/env bash
# 现在已有可用快照和 ERR 回滚；可安全修改现有数据目录及安装 Mihomo。
install -d -o s5m-server -g s5m-server -m 0750 "$DB_DIR" "$DB_DIR/backups"
chown -R s5m-server:s5m-server "$DB_DIR"
chmod -R go-rwx "$DB_DIR"
install -d -m 0755 /opt/S5M-Server
ensure_mihomo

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
S5M_CONFIG=$DB_DIR/config.yaml
S5M_BACKUP=$DB_DIR/backups
S5M_ADMIN_USER=admin
S5M_ADMIN_PASSWORD=$ADMIN_PASS
S5M_JWT_SECRET=$(openssl rand -hex 32)
MIHOMO_API=http://127.0.0.1:8088
MIHOMO_SECRET=$(openssl rand -hex 24)
MIHOMO_CONFIG_PATH=$DB_DIR/config.yaml
ENVEOF
  chmod 0600 "$ENV_FILE"
  printf '用户名: admin\n密码: %s\n' "$ADMIN_PASS" > /root/S5M-Server-credentials.txt
  chmod 0600 /root/S5M-Server-credentials.txt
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
  "S5M_CONFIG=$DB_DIR/config.yaml" \
  "S5M_BACKUP=$DB_DIR/backups" \
  "S5M_ADMIN_USER=admin"; do
  key="${entry%%=*}"
  if ! grep -qE "^${key}=" "$ENV_FILE"; then
    printf '%s\n' "$entry" >> "$ENV_FILE"
  fi
done
set_env_value() {
  local key="$1" value="$2"
  if grep -qE "^$key=" "$ENV_FILE"; then
    sed -i "s#^$key=.*#$key=$value#" "$ENV_FILE"
  else
    printf '%s=%s\n' "$key" "$value" >> "$ENV_FILE"
  fi
}
set_env_value S5M_DATABASE_PASSWORD "$S5M_DATABASE_PASSWORD"
set_env_value S5M_DATABASE_ADMIN_PASSWORD "$S5M_DATABASE_ADMIN_PASSWORD"
set_env_value S5M_DATABASE_URL "$S5M_DATABASE_URL"
set_env_value S5M_DATABASE_ADMIN_URL "$S5M_DATABASE_ADMIN_URL"
chmod 0600 "$ENV_FILE"

# Generate a first-install password if absent, and keep the root-only recovery
# file synchronized on upgrades without rotating an existing password.
source "$ROOT/scripts/lib/admin-credentials.sh"
ensure_admin_credentials "$ENV_FILE" "/root/S5M-Server-credentials.txt"

# 保留旧 config 里的 secret / external-controller，避免升级破坏 API
EXISTING_MIHOMO_SECRET=""
EXISTING_MIHOMO_CONTROLLER=""
if [[ -s "$DB_DIR/config.yaml" ]]; then
  EXISTING_MIHOMO_SECRET="$(sed -nE 's/^secret:[[:space:]]*["'\''"]?([^"'\''"[:space:]]+)["'\''"]?[[:space:]]*$/\1/p' "$DB_DIR/config.yaml" | head -n1)"
  EXISTING_MIHOMO_CONTROLLER="$(sed -nE 's/^external-controller:[[:space:]]*["'\''"]?([^"'\''"[:space:]]+)["'\''"]?[[:space:]]*$/\1/p' "$DB_DIR/config.yaml" | head -n1)"
fi
if ! grep -qE '^MIHOMO_API=' "$ENV_FILE"; then
  if [[ -n "$EXISTING_MIHOMO_CONTROLLER" ]]; then
    case "$EXISTING_MIHOMO_CONTROLLER" in
      http://*|https://*) API_DEFAULT="$EXISTING_MIHOMO_CONTROLLER" ;;
      *) API_DEFAULT="http://$EXISTING_MIHOMO_CONTROLLER" ;;
    esac
  else
    API_DEFAULT="http://127.0.0.1:8088"
  fi
  printf '\nMIHOMO_API=%s\n' "$API_DEFAULT" >> "$ENV_FILE"
fi
if ! grep -qE '^MIHOMO_SECRET=' "$ENV_FILE"; then
  if [[ -n "$EXISTING_MIHOMO_SECRET" ]]; then
    SECRET_DEFAULT="$EXISTING_MIHOMO_SECRET"
  else
    SECRET_DEFAULT="$(openssl rand -hex 24)"
  fi
  printf '\nMIHOMO_SECRET=%s\n' "$SECRET_DEFAULT" >> "$ENV_FILE"
fi
chmod 0600 "$ENV_FILE"
MIHOMO_API_URL="$(awk -F= '/^MIHOMO_API=/ { sub(/^[^=]*=/, ""); value=$0 } END { print value }' "$ENV_FILE")"
MIHOMO_PORT="$(printf '%s' "$MIHOMO_API_URL" | sed -nE 's#^https?://[^/:]+:([0-9]+)(/.*)?$#\1#p')"
MIHOMO_PORT="${MIHOMO_PORT:-8088}"
MIHOMO_SECRET_VALUE="$(awk -F= '/^MIHOMO_SECRET=/ { sub(/^[^=]*=/, ""); value=$0 } END { print value }' "$ENV_FILE")"

# [修复 P0-1] 默认 mixed-port 改为 7890，避免与 S5M 的 127.0.0.1:8080 冲突
if [[ ! -s "$DB_DIR/config.yaml" ]]; then
  cat > "$DB_DIR/config.yaml" <<MIHOMO_CONFIG_EOF
mode: rule
mixed-port: 7890
log-level: info
allow-lan: true
find-process-mode: "off"
proxies: []
rules:
  - MATCH,DIRECT
MIHOMO_CONFIG_EOF
fi

# Mihomo 的 mixed-port 仅供主控本机使用；禁止作为 LAN/公网代理入口。
if grep -qE '^allow-lan[[:space:]]*:' "$DB_DIR/config.yaml"; then
  sed -i -E 's/^allow-lan[[:space:]]*:.*/allow-lan: false/' "$DB_DIR/config.yaml"
else
  printf '\nallow-lan: false\n' >> "$DB_DIR/config.yaml"
fi

# 给旧 config 补 external-controller / secret，绑定到回环地址
if ! grep -qE '^external-controller[[:space:]]*:' "$DB_DIR/config.yaml"; then
  printf '\nexternal-controller: "127.0.0.1:%s"\n' "$MIHOMO_PORT" >> "$DB_DIR/config.yaml"
fi
if ! grep -qE '^secret[[:space:]]*:' "$DB_DIR/config.yaml"; then
  printf 'secret: "%s"\n' "$MIHOMO_SECRET_VALUE" >> "$DB_DIR/config.yaml"
fi

# config.yaml 权限收紧
chown s5m-server:s5m-server "$DB_DIR/config.yaml"
chmod 0600 "$DB_DIR/config.yaml"

# 安装崩溃恢复钩子：更新进程异常退出后，在 Mihomo 启动前恢复并验证上一个已知版本。
install -o root -g root -m 0755 "$ROOT/scripts/recover-mihomo-update.sh" /opt/S5M-Server/recover-mihomo-update.sh

# 写入 mihomo.service
cat > /etc/systemd/system/mihomo.service <<MIHOMO_SERVICE_EOF
[Unit]
Description=Mihomo Proxy Core (S5M main controller)
After=network-online.target
Wants=network-online.target
# Do not gate ExecStartPre recovery on the binary existing: recovery must be able to restore a missing binary.
ConditionPathExists=$DB_DIR/config.yaml

[Service]
Type=simple
User=root
Group=root
ExecStartPre=/opt/S5M-Server/recover-mihomo-update.sh
ExecStart=$MIHOMO_BIN -d $DB_DIR -f $DB_DIR/config.yaml
Restart=on-failure
RestartSec=3
LimitNOFILE=1048576
NoNewPrivileges=true
PrivateTmp=true
ProtectSystem=full
ProtectHome=true
ReadWritePaths=$DB_DIR
CapabilityBoundingSet=CAP_NET_ADMIN CAP_NET_RAW CAP_NET_BIND_SERVICE CAP_DAC_OVERRIDE
AmbientCapabilities=CAP_NET_ADMIN CAP_NET_RAW CAP_NET_BIND_SERVICE CAP_DAC_OVERRIDE
LockPersonality=true
RestrictSUIDSGID=true

[Install]
WantedBy=multi-user.target
MIHOMO_SERVICE_EOF

# 只在临时构建目录准备源码；/opt/S5M-Server 仅保留运行所需的主控二进制。
# source/main.go 使用 go:embed 将 web 资源编入二进制，运行时不需要源码或前端文件。
BUILD_DIR="$(mktemp -d "$INSTALL_TMP_DIR/build.XXXXXX")"
cp -a "$SRC/." "$BUILD_DIR/"
# Go regression tests read the Agent's canonical default YAML files using
# ../../../s5m-agent paths relative to server/internal/app. Recreate that
# repository-relative layout in the private installer scratch directory.
if [[ ! -d "$ROOT/s5m-agent" ]]; then
  echo "❌ 缺少完整测试所需的 s5m-agent 配置目录：$ROOT/s5m-agent" >&2
  rollback_install "Go 测试资源目录缺失"
  exit 1
fi
cp -a "$ROOT/s5m-agent" "$INSTALL_TMP_DIR/s5m-agent"

# Use function positional parameters for every Go build setting. The installer
# sources phases into one Bash process and enables strict nounset; positional
# parameters cannot be invalidated by ambient variables or shell startup hooks.
_s5m_build_server() {
  if [[ ! "$3" =~ ^[1-9][0-9]*$ || ! "$4" =~ ^[1-9][0-9]*$ || ! "$5" =~ ^[1-9][0-9]*$ ]]; then
    echo "❌ Go 资源参数必须为正整数（S5M_GO_PARALLELISM / S5M_GO_MAX_PROCS / S5M_GO_GC）。" >&2
    rollback_install "Go 资源参数无效"
    exit 1
  fi

  # 拉依赖、完整测试并编译；任何一步失败都不触碰现有主控二进制。
  cd "$1"
  echo "ℹ️ [Go 1/4] 整理 PostgreSQL 模块依赖（GOMAXPROCS=$4，GOGC=$5）..."
  if ! GOTOOLCHAIN=local GOMAXPROCS="$4" GOGC="$5" go mod tidy; then
    rollback_install "Go 模块整理失败"
    echo "❌ go mod tidy 失败，已尝试恢复安装前状态；备份在 $BACKUP" >&2
    exit 1
  fi

  echo "ℹ️ [Go 2/4] 下载依赖..."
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
    echo "⚠️ [Go 3/4] 按显式设置跳过测试（SKIP_TEST=1）。"
  fi

  echo "ℹ️ [Go 4/4] 编译 S5M-Server（包并行度=$3，GOMAXPROCS=$4，GOGC=$5）..."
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
systemctl enable mihomo
# [修复 P1-4] 只有 unit 或 config 变化（或服务未运行）才重启 mihomo，避免断线
MIHOMO_CONFIG_HASH="$(md5sum "$DB_DIR/config.yaml" 2>/dev/null | awk '{print $1}')"
MIHOMO_HASH_FILE="/opt/S5M-Server/.mihomo-config.md5"
MIHOMO_UNIT_CHANGED=0
if [[ ! -f "$BACKUP/mihomo.service" ]] || ! cmp -s /etc/systemd/system/mihomo.service "$BACKUP/mihomo.service"; then
  MIHOMO_UNIT_CHANGED=1
fi
if ! systemctl is-active --quiet mihomo \
   || [[ "$MIHOMO_UNIT_CHANGED" == "1" ]] \
   || [[ "$MIHOMO_CONFIG_HASH" != "$(cat "$MIHOMO_HASH_FILE" 2>/dev/null || true)" ]]; then
  if ! systemctl restart mihomo; then
    echo "❌ 主控 Mihomo 服务启动失败。请检查：journalctl -u mihomo -n 100 --no-pager" >&2
    systemctl status mihomo --no-pager -l >&2 || true
    rollback_install "主控 Mihomo 启动失败"
    exit 1
  fi
  printf '%s\n' "$MIHOMO_CONFIG_HASH" > "$MIHOMO_HASH_FILE"
  echo "ℹ️ 已重启主控 Mihomo（配置或服务单元有变化）。"
else
  echo "✅ 主控 Mihomo 配置未变化，跳过重启，保持现有代理连接。"
fi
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
  echo "❌ 健康检查失败（端口 $PORT），正在恢复安装前状态..." >&2
  rollback_install "健康检查失败（端口 $PORT）"
  exit 1
fi

