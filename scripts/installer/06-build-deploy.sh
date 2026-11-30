# shellcheck shell=bash
# S5M-Master installer phase 6: 06-build-deploy.sh
# Sourced by scripts/install.sh in a single strict-mode shell.
# 只在临时构建目录准备源码；/opt/S5M-Server 仅保留运行所需的主控二进制。
# source/main.go 使用 go:embed 将 web 资源编入二进制，运行时不需要源码或前端文件。
BUILD_DIR="$(mktemp -d /tmp/s5m-server-build.XXXXXX)"
cp -a "$SRC/." "$BUILD_DIR/"

# 拉依赖、完整测试并编译；任何一步失败都不触碰现有主控二进制。
cd "$BUILD_DIR"
if ! go mod download; then
  echo "❌ go mod download 失败，正在恢复安装前状态；备份在 $BACKUP" >&2
  rollback_install "go mod download 失败"
  exit 1
fi
if [[ "${SKIP_TEST:-0}" != "1" ]]; then
  if ! go test ./...; then
    echo "❌ go test 失败，正在恢复安装前状态；备份在 $BACKUP" >&2
    echo "   如需跳过测试重新安装，可使用：SKIP_TEST=1 sudo -E bash scripts/install.sh" >&2
    rollback_install "go test 失败"
    exit 1
  fi
fi
if ! go build -trimpath -ldflags='-s -w' -o "$BUILD_DIR/S5M-Server.new" .; then
  echo "❌ go build 失败，正在恢复安装前状态；备份在 $BACKUP" >&2
  rollback_install "go build 失败"
  exit 1
fi
install -o root -g root -m 0755 "$BUILD_DIR/S5M-Server.new" "$BIN"
setcap cap_net_bind_service=+ep "$BIN" || true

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
