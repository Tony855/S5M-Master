#!/usr/bin/env bash
# 快照前只读取状态；此阶段不创建用户、目录或改写系统配置。
# ===== 备份快照 =====
s5m_journal_set_phase application_snapshotting
STAMP="$(date +%Y%m%d-%H%M%S)"
install -d -m 0755 /var/backups
BACKUP="$(mktemp -d "/var/backups/s5m-server-install-${STAMP}.XXXXXX")"
chmod 0700 "$BACKUP"
if [[ "${DATABASE_EXISTED_BEFORE_INSTALL:-0}" == "1" ]]; then
  PGPASSWORD="$DB_PASSWORD" "$PG_DUMP_BIN" --host=127.0.0.1 --port="$PG_PORT" --username="$DATABASE_USER" --dbname="$DATABASE_NAME" --format=custom --no-owner --no-privileges --file="$BACKUP/s5m.dump"
  [[ -s "$BACKUP/s5m.dump" ]] || { echo "❌ PostgreSQL 备份未生成，停止安装。" >&2; exit 1; }
  "$PG_RESTORE_BIN" --list "$BACKUP/s5m.dump" >/dev/null || { echo "❌ PostgreSQL 备份归档校验失败，停止安装。" >&2; exit 1; }
else
  : > "$BACKUP/database-absent"
fi
# 快照系统账户、目录和 tmpfiles 配置；回滚必须区分原有资源与本次新建资源。
if getent passwd s5m-server >/dev/null; then : > "$BACKUP/server-user-present"; else : > "$BACKUP/server-user-absent"; fi
if getent group s5m-server >/dev/null; then : > "$BACKUP/server-group-present"; else : > "$BACKUP/server-group-absent"; fi
if [[ -d "$DB_DIR" ]]; then : > "$BACKUP/db-dir-present"; else : > "$BACKUP/db-dir-absent"; fi
if [[ -d "$DB_DIR/backups" ]]; then : > "$BACKUP/db-backups-dir-present"; else : > "$BACKUP/db-backups-dir-absent"; fi
# 标记文件区分“原本不存在”和“存在但为空”
if [[ "${LEGACY_ENV_MIGRATION_CREATED:-0}" == "1" ]]; then
  # The preflight copy is a temporary migration input, not pre-install state.
  : > "$BACKUP/env-file-absent"
elif [[ -e "$ENV_FILE" ]]; then
  cp -a "$ENV_FILE" "$BACKUP/s5m-server.env"
else
  : > "$BACKUP/env-file-absent"
fi
if [[ -e "$OLD_ENV_FILE" ]]; then cp -a "$OLD_ENV_FILE" "$BACKUP/legacy-server.env"; else : > "$BACKUP/legacy-env-absent"; fi
if [[ -e /root/S5M-Server-credentials.txt ]]; then cp -a /root/S5M-Server-credentials.txt "$BACKUP/S5M-Server-credentials.txt"; else : > "$BACKUP/credentials-file-absent"; fi
# Preserve pre-upgrade ownership, mode bits, and POSIX ACLs before recursive permission changes.
if [[ -d "$DB_DIR" ]]; then
  getfacl --recursive --physical --absolute-names --numeric "$DB_DIR" > "$BACKUP/db-dir.acl"
else
  : > "$BACKUP/db-dir-acl-absent"
fi
if [[ -f "$BIN" ]]; then cp -a "$BIN" "$BACKUP/S5M-Server.bin"; else : > "$BACKUP/server-bin-absent"; fi
if [[ -f /etc/systemd/system/s5m-server.service ]]; then
  cp -a /etc/systemd/system/s5m-server.service "$BACKUP/s5m-server.service"
else
  : > "$BACKUP/server-service-absent"
fi
if systemctl is-enabled --quiet "$UNIT" 2>/dev/null; then : > "$BACKUP/server-enabled"; else : > "$BACKUP/server-disabled"; fi
if systemctl is-active --quiet "$UNIT" 2>/dev/null; then : > "$BACKUP/server-active"; else : > "$BACKUP/server-inactive"; fi

# 首次配置 HTTPS 前也备份 nginx 站点文件
ACME_WEBROOT="/var/www/s5m-server-acme"
if [[ -n "$S5M_DOMAIN" && "$HTTPS_ALREADY_CONFIGURED" -eq 0 ]]; then
  : > "$BACKUP/https-service-state-snapshot"
  if [[ -d "$ACME_WEBROOT" ]]; then
    : > "$BACKUP/acme-webroot-present"
    getfacl --recursive --physical --absolute-names --numeric "$ACME_WEBROOT" > "$BACKUP/acme-webroot.acl"
  else
    : > "$BACKUP/acme-webroot-absent"
  fi
  if [[ -d "$ACME_WEBROOT/.well-known" ]]; then : > "$BACKUP/acme-well-known-present"; else : > "$BACKUP/acme-well-known-absent"; fi
  if [[ -d "$ACME_WEBROOT/.well-known/acme-challenge" ]]; then : > "$BACKUP/acme-challenge-present"; else : > "$BACKUP/acme-challenge-absent"; fi
  if systemctl is-enabled --quiet nginx 2>/dev/null; then : > "$BACKUP/nginx-enabled"; else : > "$BACKUP/nginx-disabled"; fi
  if systemctl is-active --quiet nginx 2>/dev/null; then : > "$BACKUP/nginx-active"; else : > "$BACKUP/nginx-inactive"; fi
  if systemctl is-enabled --quiet certbot.timer 2>/dev/null; then : > "$BACKUP/certbot-timer-enabled"; else : > "$BACKUP/certbot-timer-disabled"; fi
  if systemctl is-active --quiet certbot.timer 2>/dev/null; then : > "$BACKUP/certbot-timer-active"; else : > "$BACKUP/certbot-timer-inactive"; fi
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

  # Certbot may create or update a domain lineage and shared Nginx TLS assets.
  # Snapshot only the exact domain lineage plus shared files; keep account data intact.
  CERTBOT_LIVE_DIR="/etc/letsencrypt/live/$S5M_DOMAIN"
  CERTBOT_ARCHIVE_DIR="/etc/letsencrypt/archive/$S5M_DOMAIN"
  CERTBOT_RENEWAL_CONF="/etc/letsencrypt/renewal/$S5M_DOMAIN.conf"
  CERTBOT_OPTIONS_FILE="/etc/letsencrypt/options-ssl-nginx.conf"
  CERTBOT_DHPARAMS_FILE="/etc/letsencrypt/ssl-dhparams.pem"
  CERTBOT_DEPLOY_HOOK_DIR="/etc/letsencrypt/renewal-hooks/deploy"
  CERTBOT_DEPLOY_HOOK="$CERTBOT_DEPLOY_HOOK_DIR/s5m-server-nginx-reload"
  if [[ -d "$CERTBOT_DEPLOY_HOOK_DIR" ]]; then : > "$BACKUP/certbot-deploy-hook-dir-present"; else : > "$BACKUP/certbot-deploy-hook-dir-absent"; fi
  if [[ -e "$CERTBOT_DEPLOY_HOOK" || -L "$CERTBOT_DEPLOY_HOOK" ]]; then cp -a "$CERTBOT_DEPLOY_HOOK" "$BACKUP/certbot-deploy-hook"; else : > "$BACKUP/certbot-deploy-hook-absent"; fi
  CERTBOT_SNAPSHOT_TARGETS=(
    "$CERTBOT_LIVE_DIR"
    "$CERTBOT_ARCHIVE_DIR"
    "$CERTBOT_RENEWAL_CONF"
    "$CERTBOT_OPTIONS_FILE"
    "$CERTBOT_DHPARAMS_FILE"
  )
  CERTBOT_SNAPSHOT_NAMES=(
    certbot-live certbot-archive certbot-renewal
    certbot-options certbot-dhparams
  )
  for i in "${!CERTBOT_SNAPSHOT_TARGETS[@]}"; do
    target="${CERTBOT_SNAPSHOT_TARGETS[$i]}"
    name="${CERTBOT_SNAPSHOT_NAMES[$i]}"
    if [[ -e "$target" || -L "$target" ]]; then
      cp -a "$target" "$BACKUP/$name"
    else
      : > "$BACKUP/$name-absent"
    fi
  done
fi

# 回滚函数：快照存在后任何失败都调用它
ROLLBACK_READY=0
ROLLBACK_DONE=0
rollback_install() {
  [[ "$ROLLBACK_DONE" -eq 1 ]] && return 0
  ROLLBACK_DONE=1
  trap - ERR INT TERM HUP
  # A failed restore command must not abort the remaining best-effort recovery.
  set +e
  local reason="${1:-unknown failure}"
  local -a ROLLBACK_ERRORS=()
  _record_rollback_error() {
    ROLLBACK_ERRORS+=("$1")
    echo "❌ 回滚步骤失败：$1" >&2
  }
  _rollback_fs() {
    local description="$1"
    shift
    if ! "$@"; then
      _record_rollback_error "$description"
    fi
  }
  _rollback_systemctl() {
    local description="$1"
    shift
    if ! systemctl "$@"; then
      _record_rollback_error "$description"
    fi
  }
  # Never replace a binary or PostgreSQL database while its owning service may
  # still be running. A failed/ambiguous stop is recorded and restoration fails closed.
  _rollback_stop_service() {
    local description="$1"
    local unit="$2"
    local active_state
    if ! active_state="$(systemctl show --property=ActiveState --value "$unit" 2>/dev/null)"; then
      _record_rollback_error "${description}（无法确认服务状态：${unit}）"
      return 1
    fi
    case "$active_state" in
      inactive|failed) return 0 ;;
      active) ;;
      *)
        _record_rollback_error "${description}（服务状态不明确：$unit=${active_state}）"
        return 1
        ;;
    esac
    if ! systemctl stop "$unit" 2>/dev/null; then
      _record_rollback_error "${description}（停止命令失败：${unit}）"
      return 1
    fi
    if ! active_state="$(systemctl show --property=ActiveState --value "$unit" 2>/dev/null)" ||
       [[ "$active_state" != inactive && "$active_state" != failed ]]; then
      _record_rollback_error "${description}（停止后仍未确认服务已停止：$unit=${active_state:-unknown}）"
      return 1
    fi
    return 0
  }
  echo "❌ 安装失败：${reason}，正在恢复安装前的文件和服务配置..." >&2
  local SERVER_STOPPED=1
  _rollback_stop_service "停止 S5M-Server 以安全恢复程序和数据库" "$UNIT" || SERVER_STOPPED=0
  if (( SERVER_STOPPED )); then
    if [[ -f "$BACKUP/S5M-Server.bin" ]]; then
      install -o root -g root -m 0755 "$BACKUP/S5M-Server.bin" "$BIN" || _record_rollback_error "恢复 S5M-Server 二进制文件"
      setcap cap_net_bind_service=+ep "$BIN" 2>/dev/null || _record_rollback_error "恢复 S5M-Server 二进制文件 capabilities"
    elif [[ -f "$BACKUP/server-bin-absent" ]]; then
      _rollback_fs "清理本次新建的 S5M-Server 二进制文件" rm -f "$BIN"
    fi
  else
    echo "⚠️ S5M-Server 未能确认停止；跳过二进制和 PostgreSQL 数据库恢复，避免覆盖运行中服务的数据。" >&2
  fi
  if [[ -f "$BACKUP/s5m-server.service" ]]; then
    cp -a "$BACKUP/s5m-server.service" /etc/systemd/system/s5m-server.service || _record_rollback_error "恢复 S5M-Server systemd 单元"
  elif [[ -f "$BACKUP/server-service-absent" ]]; then
    _rollback_fs "清理本次新建的 S5M-Server systemd 单元" rm -f /etc/systemd/system/s5m-server.service
  fi
  if (( SERVER_STOPPED )); then
    if [[ -f "$BACKUP/s5m.dump" ]]; then
      ROLLBACK_DATABASE_NAME="${DATABASE_NAME}_rollback_${STAMP//-/}"
      ROLLBACK_OLD_DATABASE_NAME="${DATABASE_NAME}_failed_${STAMP//-/}_$$"
      if ! PGPASSWORD="$DB_ADMIN_PASSWORD" "$PSQL_BIN" --host=127.0.0.1 --port="$PG_PORT" --username="$DATABASE_ADMIN_USER" --dbname=postgres --set=ON_ERROR_STOP=1 --command="CREATE DATABASE \"$ROLLBACK_DATABASE_NAME\" OWNER \"$DATABASE_USER\""; then
        _record_rollback_error "创建 PostgreSQL 回滚隔离数据库"
      elif ! PGPASSWORD="$DB_PASSWORD" "$PG_RESTORE_BIN" --exit-on-error --single-transaction --no-owner --no-privileges --host=127.0.0.1 --port="$PG_PORT" --username="$DATABASE_USER" --dbname="$ROLLBACK_DATABASE_NAME" "$BACKUP/s5m.dump"; then
        _record_rollback_error "将 PostgreSQL 备份恢复到隔离数据库"
        PGPASSWORD="$DB_ADMIN_PASSWORD" "$PSQL_BIN" --host=127.0.0.1 --port="$PG_PORT" --username="$DATABASE_ADMIN_USER" --dbname=postgres --set=ON_ERROR_STOP=1 --command="DROP DATABASE IF EXISTS \"$ROLLBACK_DATABASE_NAME\" WITH (FORCE)" || _record_rollback_error "清理失败的 PostgreSQL 回滚隔离数据库"
      elif ! PGPASSWORD="$DB_ADMIN_PASSWORD" "$PSQL_BIN" --host=127.0.0.1 --port="$PG_PORT" --username="$DATABASE_ADMIN_USER" --dbname=postgres --set=ON_ERROR_STOP=1 --command="ALTER DATABASE \"$DATABASE_NAME\" WITH ALLOW_CONNECTIONS false"; then
        _record_rollback_error "禁止新连接以准备 PostgreSQL 数据库恢复切换"
      elif ! PGPASSWORD="$DB_ADMIN_PASSWORD" "$PSQL_BIN" --host=127.0.0.1 --port="$PG_PORT" --username="$DATABASE_ADMIN_USER" --dbname=postgres --set=ON_ERROR_STOP=1 --command="SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE datname = '$DATABASE_NAME' AND pid <> pg_backend_pid()"; then
        PGPASSWORD="$DB_ADMIN_PASSWORD" "$PSQL_BIN" --host=127.0.0.1 --port="$PG_PORT" --username="$DATABASE_ADMIN_USER" --dbname=postgres --set=ON_ERROR_STOP=1 --command="ALTER DATABASE \"$DATABASE_NAME\" WITH ALLOW_CONNECTIONS true" || _record_rollback_error "恢复 PostgreSQL 原数据库连接状态"
        _record_rollback_error "终止 PostgreSQL 原数据库活动连接"
      elif ! PGPASSWORD="$DB_ADMIN_PASSWORD" "$PSQL_BIN" --host=127.0.0.1 --port="$PG_PORT" --username="$DATABASE_ADMIN_USER" --dbname=postgres --set=ON_ERROR_STOP=1 --command="ALTER DATABASE \"$DATABASE_NAME\" RENAME TO \"$ROLLBACK_OLD_DATABASE_NAME\""; then
        PGPASSWORD="$DB_ADMIN_PASSWORD" "$PSQL_BIN" --host=127.0.0.1 --port="$PG_PORT" --username="$DATABASE_ADMIN_USER" --dbname=postgres --set=ON_ERROR_STOP=1 --command="ALTER DATABASE \"$DATABASE_NAME\" WITH ALLOW_CONNECTIONS true" || _record_rollback_error "恢复 PostgreSQL 原数据库连接状态"
        _record_rollback_error "将安装失败后的 PostgreSQL 数据库移入隔离名称"
      elif ! PGPASSWORD="$DB_ADMIN_PASSWORD" "$PSQL_BIN" --host=127.0.0.1 --port="$PG_PORT" --username="$DATABASE_ADMIN_USER" --dbname=postgres --set=ON_ERROR_STOP=1 --command="ALTER DATABASE \"$ROLLBACK_DATABASE_NAME\" RENAME TO \"$DATABASE_NAME\""; then
        echo "⚠️ 预安装快照切换失败，重试后仍失败时将恢复原数据库名称并保留隔离快照。" >&2
        if ! PGPASSWORD="$DB_ADMIN_PASSWORD" "$PSQL_BIN" --host=127.0.0.1 --port="$PG_PORT" --username="$DATABASE_ADMIN_USER" --dbname=postgres --set=ON_ERROR_STOP=1 --command="ALTER DATABASE \"$ROLLBACK_DATABASE_NAME\" RENAME TO \"$DATABASE_NAME\""; then
          if ! PGPASSWORD="$DB_ADMIN_PASSWORD" "$PSQL_BIN" --host=127.0.0.1 --port="$PG_PORT" --username="$DATABASE_ADMIN_USER" --dbname=postgres --set=ON_ERROR_STOP=1 --command="ALTER DATABASE \"$ROLLBACK_OLD_DATABASE_NAME\" RENAME TO \"$DATABASE_NAME\""; then
            _record_rollback_error "预安装快照切换失败且原数据库名称补偿恢复失败；保留隔离数据库与 dump 供人工恢复"
          else
            PGPASSWORD="$DB_ADMIN_PASSWORD" "$PSQL_BIN" --host=127.0.0.1 --port="$PG_PORT" --username="$DATABASE_ADMIN_USER" --dbname=postgres --set=ON_ERROR_STOP=1 --command="ALTER DATABASE \"$DATABASE_NAME\" WITH ALLOW_CONNECTIONS true" || _record_rollback_error "恢复 PostgreSQL 原数据库连接状态"
            _record_rollback_error "预安装快照改名失败；已恢复原数据库名称，隔离快照与 dump 保留"
          fi
        fi
      elif ! PGPASSWORD="$DB_ADMIN_PASSWORD" "$PSQL_BIN" --host=127.0.0.1 --port="$PG_PORT" --username="$DATABASE_ADMIN_USER" --dbname=postgres --set=ON_ERROR_STOP=1 --command="DROP DATABASE \"$ROLLBACK_OLD_DATABASE_NAME\" WITH (FORCE)"; then
        _record_rollback_error "清理替换后隔离保存的安装失败数据库"
      fi
    fi
  elif [[ -f "$BACKUP/s5m.dump" ]]; then
    echo "⚠️ S5M-Server 未停止；跳过 PostgreSQL 数据库恢复，备份保留在：$BACKUP/s5m.dump" >&2
  fi
  if [[ -f "$BACKUP/s5m-server.env" ]]; then cp -a "$BACKUP/s5m-server.env" "$ENV_FILE" || _record_rollback_error "恢复主控环境配置"; elif [[ -f "$BACKUP/env-file-absent" ]]; then _rollback_fs "清理本次新建的主控环境配置" rm -f "$ENV_FILE"; fi
  if [[ -f "$BACKUP/legacy-server.env" ]]; then _rollback_fs "准备旧版环境配置目录" install -d -m 0750 "$(dirname "$OLD_ENV_FILE")"; _rollback_fs "恢复旧版环境配置" cp -a "$BACKUP/legacy-server.env" "$OLD_ENV_FILE"; elif [[ -f "$BACKUP/legacy-env-absent" ]]; then _rollback_fs "清理本次新建的旧版环境配置" rm -f "$OLD_ENV_FILE"; fi
  # Remove the duplicate legacy file created by this migration attempt.
  _rollback_fs "清理迁移产生的旧版环境配置副本" rm -f "$OLD_ENV_FILE.unused.$STAMP"
  if [[ -f "$BACKUP/S5M-Server-credentials.txt" ]]; then cp -a "$BACKUP/S5M-Server-credentials.txt" /root/S5M-Server-credentials.txt || _record_rollback_error "恢复主控凭据文件"; elif [[ -f "$BACKUP/credentials-file-absent" ]]; then _rollback_fs "清理本次新建的主控凭据文件" rm -f /root/S5M-Server-credentials.txt; fi
  # Restore directory/file owner, group, mode, and POSIX ACL metadata after file recovery.
  if [[ -s "$BACKUP/db-dir.acl" ]]; then
    setfacl --restore="$BACKUP/db-dir.acl" || _record_rollback_error "恢复数据目录元数据/ACL：$DB_DIR"
  fi
    # If this was a first install, remove only the PostgreSQL database created by this attempt.
  if (( SERVER_STOPPED )) && [[ -f "$BACKUP/database-absent" ]]; then
    if ! runuser -u postgres -- "$PSQL_BIN" --port="$PG_PORT" --dbname=postgres --set=ON_ERROR_STOP=1 --command="DROP DATABASE IF EXISTS \"$DATABASE_NAME\" WITH (FORCE)"; then
      _record_rollback_error "清理本次新建的 PostgreSQL 数据库"
    fi
  fi
  if (( SERVER_STOPPED )) && [[ -f "$BACKUP/app-role-membership-granted" && ! -f "$BACKUP/maintenance-role-created" ]]; then
    if ! runuser -u postgres -- "$PSQL_BIN" -p "$PG_PORT" -v ON_ERROR_STOP=1 --command="REVOKE \"$DATABASE_USER\" FROM \"$DATABASE_ADMIN_USER\""; then
      _record_rollback_error "撤销本次安装新增的 PostgreSQL 角色成员授权"
    fi
  fi
  # Drop only roles created by this installation attempt, and only after its
  # newly-created database has been removed. Pre-existing roles are never dropped.
  if (( SERVER_STOPPED )) && [[ -f "$BACKUP/maintenance-role-created" ]]; then
    if ! runuser -u postgres -- "$PSQL_BIN" -p "$PG_PORT" -v ON_ERROR_STOP=1 --command="DROP ROLE IF EXISTS \"$DATABASE_ADMIN_USER\""; then
      _record_rollback_error "清理本次新建的 PostgreSQL maintenance 角色"
    fi
  fi
  if (( SERVER_STOPPED )) && [[ -f "$BACKUP/app-role-created" ]]; then
    if ! runuser -u postgres -- "$PSQL_BIN" -p "$PG_PORT" -v ON_ERROR_STOP=1 --command="DROP ROLE IF EXISTS \"$DATABASE_USER\""; then
      _record_rollback_error "清理本次新建的 PostgreSQL app 角色"
    fi
  fi
  if [[ -n "$S5M_DOMAIN" && -f "$BACKUP/https-service-state-snapshot" ]]; then
    # Restore only the snapshotted Certbot lineage/assets. Never remove shared
    # account registration data or certificates belonging to another domain.
    if [[ -e "$BACKUP/certbot-deploy-hook" || -L "$BACKUP/certbot-deploy-hook" ]]; then
      _rollback_fs "移除待恢复的 Certbot Nginx deploy hook" rm -f -- "$CERTBOT_DEPLOY_HOOK"
      _rollback_fs "准备 Certbot deploy hook 目录" mkdir -p "$CERTBOT_DEPLOY_HOOK_DIR"
      _rollback_fs "恢复 Certbot Nginx deploy hook" cp -a "$BACKUP/certbot-deploy-hook" "$CERTBOT_DEPLOY_HOOK"
    elif [[ -f "$BACKUP/certbot-deploy-hook-absent" ]]; then
      _rollback_fs "清理本次新建的 Certbot Nginx deploy hook" rm -f -- "$CERTBOT_DEPLOY_HOOK"
    fi
    if [[ -f "$BACKUP/certbot-deploy-hook-dir-absent" ]]; then
      rmdir "$CERTBOT_DEPLOY_HOOK_DIR" 2>/dev/null || true
    fi
    for i in "${!CERTBOT_SNAPSHOT_TARGETS[@]}"; do
      target="${CERTBOT_SNAPSHOT_TARGETS[$i]}"
      name="${CERTBOT_SNAPSHOT_NAMES[$i]}"
      if [[ -e "$BACKUP/$name" || -L "$BACKUP/$name" ]]; then
        _rollback_fs "移除待恢复的 Certbot 资源：$target" rm -rf -- "$target"
        _rollback_fs "准备 Certbot 资源父目录：$target" mkdir -p "$(dirname "$target")"
        _rollback_fs "恢复 Certbot 资源：$target" cp -a "$BACKUP/$name" "$target"
      elif [[ -f "$BACKUP/$name-absent" ]]; then
        _rollback_fs "清理本次新建的 Certbot 资源：$target" rm -rf -- "$target"
      fi
    done
    if [[ -f "$BACKUP/nginx-s5m-server.conf" ]]; then
      _rollback_fs "移除待恢复的 Nginx 站点配置" rm -f "$NGINX_SITE"
      cp -a "$BACKUP/nginx-s5m-server.conf" "$NGINX_SITE" || _record_rollback_error "恢复 S5M Nginx 站点配置"
    elif [[ -f "$BACKUP/nginx-site-absent" ]]; then
      _rollback_fs "清理本次新建的 Nginx 站点配置" rm -f "$NGINX_SITE"
    fi
    if [[ -f "$BACKUP/acme-challenge-absent" ]]; then
      rmdir "$ACME_WEBROOT/.well-known/acme-challenge" 2>/dev/null || true
    fi
    if [[ -f "$BACKUP/acme-well-known-absent" ]]; then
      rmdir "$ACME_WEBROOT/.well-known" 2>/dev/null || true
    fi
    if [[ -f "$BACKUP/acme-webroot-absent" ]]; then
      rmdir "$ACME_WEBROOT" 2>/dev/null || true
    fi
    if [[ -s "$BACKUP/acme-webroot.acl" ]]; then
      setfacl --restore="$BACKUP/acme-webroot.acl" || _record_rollback_error "恢复 ACME webroot 目录元数据/ACL"
    fi
    if [[ -e "$BACKUP/nginx-s5m-server.enabled" || -L "$BACKUP/nginx-s5m-server.enabled" ]]; then
      _rollback_fs "移除待恢复的 Nginx 站点启用链接" rm -f "$NGINX_ENABLED"
      cp -a "$BACKUP/nginx-s5m-server.enabled" "$NGINX_ENABLED" || _record_rollback_error "恢复 S5M Nginx 站点启用链接"
    elif [[ -f "$BACKUP/nginx-enabled-absent" ]]; then
      _rollback_fs "清理本次新建的 Nginx 站点启用链接" rm -f "$NGINX_ENABLED"
    fi
    if command -v nginx >/dev/null 2>&1 && nginx -t; then
      _rollback_systemctl "重新加载 systemd 单元（Nginx 恢复）" daemon-reload
      if [[ -f "$BACKUP/nginx-enabled" ]]; then _rollback_systemctl "恢复 Nginx 开机启用状态" enable nginx; else _rollback_systemctl "恢复 Nginx 开机禁用状态" disable nginx; fi
      if [[ -f "$BACKUP/nginx-active" ]]; then
        _rollback_systemctl "恢复 Nginx 运行状态" start nginx
      else
        systemctl stop nginx 2>/dev/null || true
      fi
    else
      _record_rollback_error "Nginx 配置恢复后校验失败或 nginx 命令不可用；未尝试启动服务"
    fi
  fi
  if [[ -f "$BACKUP/https-service-state-snapshot" ]]; then
    if [[ -f "$BACKUP/certbot-timer-enabled" ]]; then _rollback_systemctl "恢复 Certbot timer 开机启用状态" enable certbot.timer; else _rollback_systemctl "恢复 Certbot timer 开机禁用状态" disable certbot.timer; fi
    if [[ -f "$BACKUP/certbot-timer-active" ]]; then
      _rollback_systemctl "恢复 Certbot timer 运行状态" start certbot.timer
    else
      systemctl stop certbot.timer 2>/dev/null || true
    fi
  fi
  _rollback_systemctl "重新加载 systemd 单元" daemon-reload
  if [[ -f "$BACKUP/server-service-absent" ]]; then
    : # 首次安装前 unit 不存在；跳过对不存在 unit 的 disable 操作。
  elif [[ -f "$BACKUP/server-enabled" ]]; then
    _rollback_systemctl "恢复 S5M-Server 开机启用状态" enable "$UNIT"
  else
    _rollback_systemctl "恢复 S5M-Server 开机禁用状态" disable "$UNIT"
  fi
  if (( SERVER_STOPPED )); then
    if [[ -f "$BACKUP/server-active" && -f "$BACKUP/S5M-Server.bin" && -f "$BACKUP/s5m-server.service" ]]; then
      _rollback_systemctl "恢复旧版 S5M-Server 运行状态" start "$UNIT"
    fi
  else
    echo "⚠️ S5M-Server 未能确认停止；跳过主控服务重启。" >&2
  fi
  # 只清理本次创建且已空置的目录/账户；不递归删除任何持久化数据。
  if [[ -f "$BACKUP/db-backups-dir-absent" ]]; then rmdir "$DB_DIR/backups" 2>/dev/null || true; fi
  if [[ -f "$BACKUP/db-dir-absent" ]]; then rmdir "$DB_DIR" 2>/dev/null || true; fi
  if [[ -f "$BACKUP/server-user-absent" ]] && getent passwd s5m-server >/dev/null; then
    userdel s5m-server 2>/dev/null || _record_rollback_error "删除本次创建的 s5m-server 用户"
  fi
  if [[ -f "$BACKUP/server-group-absent" ]] && getent group s5m-server >/dev/null; then groupdel s5m-server 2>/dev/null || _record_rollback_error "删除本次创建的 s5m-server 用户组"; fi
  # 提示数据库备份位置，供人工恢复
  if (( ${#ROLLBACK_ERRORS[@]} > 0 )); then
    local error_tmp="$BACKUP/.rollback-errors.txt.tmp.$$"
    if printf '%s\\n' "${ROLLBACK_ERRORS[@]}" > "$error_tmp" &&
       mv -f -- "$error_tmp" "$BACKUP/rollback-errors.txt"; then
      echo "❌ 回滚未能完整恢复，共 ${#ROLLBACK_ERRORS[@]} 个关键步骤失败；详情保存在：$BACKUP/rollback-errors.txt" >&2
      s5m_journal_set_status manual_intervention_required || true
    else
      rm -f -- "$error_tmp" 2>/dev/null || true
      echo "❌ 回滚存在 ${#ROLLBACK_ERRORS[@]} 个关键步骤失败，且错误报告写入失败；请检查备份目录：$BACKUP" >&2
      s5m_journal_set_status manual_intervention_required || true
    fi
  else
    local complete_tmp="$BACKUP/.rollback-complete.tmp.$$"
    if : > "$complete_tmp" &&
       mv -f -- "$complete_tmp" "$BACKUP/rollback-complete"; then
      echo "✅ 文件与关键系统资源回滚步骤均已成功执行。" >&2
      s5m_journal_set_status rolled_back || true
    else
      rm -f -- "$complete_tmp" 2>/dev/null || true
      echo "❌ 回滚步骤未报告失败，但 rollback-complete 标记写入失败；回滚状态无法确认：$BACKUP" >&2
      s5m_journal_set_status manual_intervention_required || true
    fi
  fi
  echo "ℹ️ 安装前 PostgreSQL 备份保留在：$BACKUP/s5m.dump（若存在），供人工恢复使用。" >&2
}

on_install_error() {
  local status=$?
  local line="${BASH_LINENO[0]:-unknown}"
  if [[ "$ROLLBACK_READY" -eq 1 && "$ROLLBACK_DONE" -eq 0 ]]; then
    trap - ERR
    rollback_install "未处理的安装命令失败（退出码 ${status}，脚本行 ${line}）"
  fi
  exit "$status"
}

on_install_signal() {
  local signal="$1"
  local status="$2"
  trap - ERR INT TERM HUP
  if [[ "$ROLLBACK_READY" -eq 1 && "$ROLLBACK_DONE" -eq 0 ]]; then
    rollback_install "安装过程中收到 ${signal} 信号"
  fi
  exit "$status"
}

ROLLBACK_READY=1
trap on_install_error ERR
trap 'on_install_signal INT 130' INT
trap 'on_install_signal TERM 143' TERM
trap 'on_install_signal HUP 129' HUP
s5m_journal_set_phase application_mutating

# Pause automatic renewal before touching Certbot lineage/TLS assets. The
# original timer state is snapshotted above and restored by rollback_install.
if [[ -f "$BACKUP/https-service-state-snapshot" ]]; then
  # shellcheck source=../lib/certbot-renewal-guard.sh
  source "$ROOT/scripts/lib/certbot-renewal-guard.sh"
  if ! s5m_pause_certbot_renewal 120; then
    rollback_install "无法安全暂停 Certbot 自动续期；未继续修改证书资源"
    exit 1
  fi
fi


# Create PostgreSQL resources only after the database snapshot and rollback
# handlers are armed. Existing roles/passwords/database ownership are untouched.
if [[ "$APP_ROLE_EXISTED_BEFORE_INSTALL" != "1" ]]; then
  runuser -u postgres -- "$PSQL_BIN" -p "$PG_PORT" --set=ON_ERROR_STOP=1 \
    --set=app_user="$DATABASE_USER" --set=app_password="$DB_PASSWORD" <<'PGSQL'
SELECT format('CREATE ROLE %I LOGIN INHERIT NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS PASSWORD %L', :'app_user', :'app_password') \gexec
PGSQL
  : > "$BACKUP/app-role-created"
fi
if [[ "$ADMIN_ROLE_EXISTED_BEFORE_INSTALL" != "1" ]]; then
  runuser -u postgres -- "$PSQL_BIN" -p "$PG_PORT" --set=ON_ERROR_STOP=1 \
    --set=maintenance_user="$DATABASE_ADMIN_USER" --set=maintenance_password="$DB_ADMIN_PASSWORD" <<'PGSQL'
SELECT format('CREATE ROLE %I LOGIN INHERIT NOSUPERUSER CREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS PASSWORD %L', :'maintenance_user', :'maintenance_password') \gexec
PGSQL
  : > "$BACKUP/maintenance-role-created"
fi
if [[ "$ADMIN_HAS_APP_MEMBERSHIP" != "1" ]]; then
  runuser -u postgres -- "$PSQL_BIN" -p "$PG_PORT" --set=ON_ERROR_STOP=1 \
    --set=app_user="$DATABASE_USER" --set=maintenance_user="$DATABASE_ADMIN_USER" <<'PGSQL'
SELECT format('GRANT %I TO %I', :'app_user', :'maintenance_user') \gexec
PGSQL
  : > "$BACKUP/app-role-membership-granted"
fi
if [[ "$DATABASE_EXISTED_BEFORE_INSTALL" != "1" ]]; then
  runuser -u postgres -- "$PSQL_BIN" -p "$PG_PORT" --set=ON_ERROR_STOP=1 \
    --set=app_user="$DATABASE_USER" --set=app_database="$DATABASE_NAME" <<'PGSQL'
SELECT format('CREATE DATABASE %I OWNER %I', :'app_database', :'app_user') \gexec
PGSQL
  : > "$BACKUP/database-created"
fi

# Verify both credentials against the newly initialized database/cluster.
if ! PGPASSWORD="$DB_PASSWORD" "$PSQL_BIN" -X -h 127.0.0.1 -p "$PG_PORT" -U "$DATABASE_USER" -d "$DATABASE_NAME" -v ON_ERROR_STOP=1 -tAc 'SELECT 1' >/dev/null; then
  echo "❌ s5m_master_app 凭据验证失败；未修改已有角色密码。" >&2
  exit 1
fi
if ! PGPASSWORD="$DB_ADMIN_PASSWORD" "$PSQL_BIN" -X -h 127.0.0.1 -p "$PG_PORT" -U "$DATABASE_ADMIN_USER" -d postgres -v ON_ERROR_STOP=1 -tAc 'SELECT 1' >/dev/null; then
  echo "❌ s5m_master_maintenance 凭据验证失败；未修改已有角色密码。" >&2
  exit 1
fi

# 所有会改变系统状态的准备动作均在快照和回滚陷阱就绪后执行。
if ! getent passwd s5m-server >/dev/null; then useradd --system --home-dir "$DB_DIR" --shell /usr/sbin/nologin s5m-server; fi
install -d -o s5m-server -g s5m-server -m 0750 "$DB_DIR/backups"

