# shellcheck shell=bash
# S5M-Master installer phase 5: 05-configure.sh
# Sourced by scripts/install.sh in a single strict-mode shell.
# 迁移旧路径 env 文件
if [[ -f "$OLD_ENV_FILE" && ! -f "$ENV_FILE" ]]; then mv "$OLD_ENV_FILE" "$ENV_FILE"
elif [[ -f "$OLD_ENV_FILE" && -f "$ENV_FILE" ]]; then mv "$OLD_ENV_FILE" "$OLD_ENV_FILE.unused.$STAMP"; fi

# [修复 P0-2] 新 env 的 S5M_ADDR 必须与 PORT_TO_USE 一致
if [[ ! -f "$ENV_FILE" ]]; then
  ADMIN_PASS="$(openssl rand -hex 24)"
  if [[ -n "$S5M_DOMAIN" ]]; then
    S5M_ADDR_DEFAULT="127.0.0.1:${PORT_TO_USE}"
  else
    S5M_ADDR_DEFAULT=":${PORT_TO_USE}"
  fi
  cat > "$ENV_FILE" <<ENVEOF
S5M_ADDR=$S5M_ADDR_DEFAULT
S5M_DB=$DB_DIR/s5m.db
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
  "S5M_DB=$DB_DIR/s5m.db" \
  "S5M_CONFIG=$DB_DIR/config.yaml" \
  "S5M_BACKUP=$DB_DIR/backups" \
  "S5M_ADMIN_USER=admin"; do
  key="${entry%%=*}"
  if ! grep -qE "^${key}=" "$ENV_FILE"; then
    printf '%s\n' "$entry" >> "$ENV_FILE"
  fi
done
chmod 0600 "$ENV_FILE"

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

# 写入 mihomo.service
cat > /etc/systemd/system/mihomo.service <<MIHOMO_SERVICE_EOF
[Unit]
Description=Mihomo Proxy Core (S5M main controller)
After=network-online.target
Wants=network-online.target
ConditionPathExists=$MIHOMO_BIN
ConditionPathExists=$DB_DIR/config.yaml

[Service]
Type=simple
User=root
Group=root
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
