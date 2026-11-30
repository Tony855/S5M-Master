# shellcheck shell=bash
# S5M-Master installer phase 4: 04-snapshot-rollback.sh
# Sourced by scripts/install.sh in a single strict-mode shell.
# 创建 s5m-server 系统用户和私有目录
if ! getent passwd s5m-server >/dev/null; then useradd --system --home-dir "$DB_DIR" --shell /usr/sbin/nologin s5m-server; fi
install -d -o s5m-server -g s5m-server -m 0750 "$DB_DIR" "$DB_DIR/backups"
install -d -m 0755 /opt/S5M-Server
chown -R s5m-server:s5m-server "$DB_DIR"
chmod -R go-rwx "$DB_DIR"

# ===== 备份快照 =====
STAMP="$(date +%Y%m%d-%H%M%S)"
BACKUP="/var/backups/s5m-server-install-$STAMP"
install -d -m 0700 "$BACKUP"
if [[ -f "$DB_DIR/s5m.db" ]]; then
  if ! sqlite3 "$DB_DIR/s5m.db" ".backup '$BACKUP/s5m.db'"; then
    echo "❌ SQLite 数据库备份失败，停止安装；未开始修改应用配置。" >&2
    exit 1
  fi
else
  : > "$BACKUP/database-absent"
fi
# 标记文件区分“原本不存在”和“存在但为空”
if [[ -e "$ENV_FILE" ]]; then cp -a "$ENV_FILE" "$BACKUP/s5m-server.env"; else : > "$BACKUP/env-file-absent"; fi
if [[ -e "$OLD_ENV_FILE" ]]; then cp -a "$OLD_ENV_FILE" "$BACKUP/legacy-server.env"; else : > "$BACKUP/legacy-env-absent"; fi
if [[ -e "$DB_DIR/config.yaml" ]]; then cp -a "$DB_DIR/config.yaml" "$BACKUP/config.yaml"; else : > "$BACKUP/config-file-absent"; fi
if [[ -f "$BIN" ]]; then cp -a "$BIN" "$BACKUP/S5M-Server.bin"; else : > "$BACKUP/server-bin-absent"; fi
if [[ -f /etc/systemd/system/s5m-server.service ]]; then
  cp -a /etc/systemd/system/s5m-server.service "$BACKUP/s5m-server.service"
else
  : > "$BACKUP/server-service-absent"
fi
if [[ -f /etc/systemd/system/mihomo.service ]]; then
  cp -a /etc/systemd/system/mihomo.service "$BACKUP/mihomo.service"
else
  : > "$BACKUP/mihomo-service-absent"
fi
# 记录升级前的 systemd 启用/运行状态；回滚时恢复状态而非一律 enable/restart。
for service_name in "$UNIT" mihomo nginx certbot.timer; do
  enabled_state="${PRE_INSTALL_ENABLED[$service_name]:-not-found}"
  active_state="${PRE_INSTALL_ACTIVE[$service_name]:-inactive}"
  printf '%s\n' "$enabled_state" > "$BACKUP/$service_name.enabled"
  printf '%s\n' "$active_state" > "$BACKUP/$service_name.active"
done
if [[ -f "$MIHOMO_BIN" ]]; then
  cp -a "$MIHOMO_BIN" "$BACKUP/mihomo.bin"
else
  : > "$BACKUP/mihomo-bin-absent"
fi

# 首次配置 HTTPS 前也备份 nginx 站点文件
if [[ -n "$S5M_DOMAIN" && "$HTTPS_ALREADY_CONFIGURED" -eq 0 ]]; then
  if [[ -e "$NGINX_SITE" || -L "$NGINX_SITE" ]]; then
    cp -a "$NGINX_SITE" "$BACKUP/nginx-s5m-server.conf"
  else
    : > "$BACKUP/nginx-site-absent"
  fi
  if [[ -e "$NGINX_ENABLED" || -L "$NGINX_ENABLED" ]]; then
    cp -a "$NGINX_ENABLED" "$BACKUP/nginx-s5m-server.enabled"
  else
    : > "$BACKUP/nginx-enabled-absent"
  fi
fi

# 只有完整备份完成后，错误处理器才允许恢复快照。
SNAPSHOT_READY=1
ROLLBACK_IN_PROGRESS=0
BUILD_DIR=""

# 回滚函数：快照存在后任何失败都调用它
rollback_install() {
  ROLLBACK_IN_PROGRESS=1
  trap - ERR
  set +e
  local reason="${1:-unknown failure}"
  echo "❌ 安装失败：${reason}，正在恢复安装前的文件和服务配置..." >&2
  systemctl stop "$UNIT" 2>/dev/null || true
  # 新版本可能已在启动时执行数据库迁移；失败回滚必须同时恢复数据库快照。
  if [[ -s "$BACKUP/s5m.db" ]]; then
    if [[ "$(sqlite3 "$BACKUP/s5m.db" 'PRAGMA integrity_check;' 2>/dev/null || true)" == "ok" ]]; then
      local db_restore="$DB_DIR/s5m.db.rollback"
      if sqlite3 "$BACKUP/s5m.db" ".backup '$db_restore'"         && chown s5m-server:s5m-server "$db_restore"         && chmod 0600 "$db_restore"         && mv -f "$db_restore" "$DB_DIR/s5m.db"; then
        rm -f "$DB_DIR/s5m.db-wal" "$DB_DIR/s5m.db-shm"
        echo "✅ 已恢复安装前 SQLite 数据库快照。"
      else
        rm -f "$db_restore"
        echo "❌ 数据库自动恢复失败；原始快照保留在 $BACKUP/s5m.db" >&2
      fi
    else
      echo "❌ 数据库快照完整性校验失败；原始文件保留在 $BACKUP/s5m.db" >&2
    fi
  elif [[ -f "$BACKUP/database-absent" ]]; then
    rm -f "$DB_DIR/s5m.db" "$DB_DIR/s5m.db-wal" "$DB_DIR/s5m.db-shm"
  fi
  if [[ -f "$BACKUP/S5M-Server.bin" ]]; then
    install -o root -g root -m 0755 "$BACKUP/S5M-Server.bin" "$BIN"
    setcap cap_net_bind_service=+ep "$BIN" 2>/dev/null || true
  elif [[ -f "$BACKUP/server-bin-absent" ]]; then
    rm -f "$BIN"
  fi
  if [[ -f "$BACKUP/s5m-server.service" ]]; then
    cp -a "$BACKUP/s5m-server.service" /etc/systemd/system/s5m-server.service
  elif [[ -f "$BACKUP/server-service-absent" ]]; then
    rm -f /etc/systemd/system/s5m-server.service
  fi
  if [[ -f "$BACKUP/mihomo.service" ]]; then
    cp -a "$BACKUP/mihomo.service" /etc/systemd/system/mihomo.service
  elif [[ -f "$BACKUP/mihomo-service-absent" ]]; then
    rm -f /etc/systemd/system/mihomo.service
  fi
  if [[ -f "$BACKUP/mihomo.bin" ]]; then
    install -o root -g root -m 0755 "$BACKUP/mihomo.bin" "$MIHOMO_BIN"
  elif [[ -f "$BACKUP/mihomo-bin-absent" ]]; then
    rm -f "$MIHOMO_BIN"
  fi
  if [[ -f "$BACKUP/s5m-server.env" ]]; then cp -a "$BACKUP/s5m-server.env" "$ENV_FILE"; elif [[ -f "$BACKUP/env-file-absent" ]]; then rm -f "$ENV_FILE"; fi
  if [[ -f "$BACKUP/legacy-server.env" ]]; then install -d -m 0750 "$(dirname "$OLD_ENV_FILE")"; cp -a "$BACKUP/legacy-server.env" "$OLD_ENV_FILE"; elif [[ -f "$BACKUP/legacy-env-absent" ]]; then rm -f "$OLD_ENV_FILE"; fi
  if [[ -f "$BACKUP/config.yaml" ]]; then cp -a "$BACKUP/config.yaml" "$DB_DIR/config.yaml"; elif [[ -f "$BACKUP/config-file-absent" ]]; then rm -f "$DB_DIR/config.yaml"; fi
  if [[ -n "$S5M_DOMAIN" ]]; then
    if [[ -f "$BACKUP/nginx-s5m-server.conf" ]]; then
      rm -f "$NGINX_SITE"
      cp -a "$BACKUP/nginx-s5m-server.conf" "$NGINX_SITE"
    elif [[ -f "$BACKUP/nginx-site-absent" ]]; then
      rm -f "$NGINX_SITE"
    fi
    if [[ -e "$BACKUP/nginx-s5m-server.enabled" || -L "$BACKUP/nginx-s5m-server.enabled" ]]; then
      rm -f "$NGINX_ENABLED"
      cp -a "$BACKUP/nginx-s5m-server.enabled" "$NGINX_ENABLED"
    elif [[ -f "$BACKUP/nginx-enabled-absent" ]]; then
      rm -f "$NGINX_ENABLED"
    fi
    if command -v nginx >/dev/null 2>&1 && nginx -t; then
      systemctl reload nginx 2>/dev/null || true
    fi
  fi
  systemctl daemon-reload
  restore_systemd_state() {
    local service_name="$1" enabled_state active_state
    enabled_state="$(cat "$BACKUP/$service_name.enabled" 2>/dev/null || printf 'not-found')"
    active_state="$(cat "$BACKUP/$service_name.active" 2>/dev/null || printf 'inactive')"
    case "$enabled_state" in
      enabled) systemctl unmask "$service_name" 2>/dev/null || true; systemctl enable "$service_name" 2>/dev/null || true ;;
      disabled) systemctl unmask "$service_name" 2>/dev/null || true; systemctl disable "$service_name" 2>/dev/null || true ;;
      masked) systemctl mask "$service_name" 2>/dev/null || true ;;
      masked-runtime) systemctl mask --runtime "$service_name" 2>/dev/null || true ;;
      not-found|static|indirect|generated|transient) systemctl disable "$service_name" 2>/dev/null || true ;;
      *) : ;;
    esac
    case "$active_state" in
      active) systemctl restart "$service_name" || echo "❌ $service_name 回滚启动失败，请检查 journalctl -u $service_name" >&2 ;;
      *) systemctl stop "$service_name" 2>/dev/null || true ;;
    esac
  }
  restore_systemd_state mihomo
  restore_systemd_state "$UNIT"
  if [[ -n "$S5M_DOMAIN" ]]; then
    restore_systemd_state nginx
    restore_systemd_state certbot.timer
  fi
  # 提示数据库备份位置，供人工恢复
  echo "ℹ️ 安装前数据库备份保留在：$BACKUP/s5m.db（若存在），供人工恢复使用。" >&2
}


# 捕获未被显式处理的命令失败，避免 set -e 直接退出而遗留半更新状态。
handle_install_error() {
  local status="${1:-1}" line="${2:-unknown}" command="${3:-unknown}"
  trap - ERR
  set +e
  echo "❌ 安装脚本在第 ${line} 行失败（退出码 ${status}）：${command}" >&2
  if [[ "${SNAPSHOT_READY:-0}" == "1" && "${ROLLBACK_IN_PROGRESS:-0}" == "0" ]]; then
    ROLLBACK_IN_PROGRESS=1
    rollback_install "未处理的命令失败（第 ${line} 行）"
  fi
  exit "$status"
}
trap 'handle_install_error "$?" "$LINENO" "$BASH_COMMAND"' ERR

cleanup_install() {
  if [[ -n "${BUILD_DIR:-}" && -d "$BUILD_DIR" ]]; then
    rm -rf -- "$BUILD_DIR"
  fi
}
trap cleanup_install EXIT

# Mihomo 必须在备份完成和回滚陷阱启用后安装，确保后续失败可恢复旧二进制。
ensure_mihomo
