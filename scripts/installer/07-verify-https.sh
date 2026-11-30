# shellcheck shell=bash
# S5M-Master installer phase 7: 07-verify-https.sh
# Sourced by scripts/install.sh in a single strict-mode shell.
# 解析端口并做健康检查（最多 20 秒）
ADDR="$(grep -E '^S5M_ADDR=' "$ENV_FILE" | cut -d= -f2-)"
PORT="${ADDR##*:}"
[[ -z "$PORT" ]] && PORT=80

HEALTH_OK=0
for _ in $(seq 1 20); do
  if curl -fsS --max-time 2 "http://127.0.0.1:${PORT}/api/v1/health" >/tmp/s5m-server-health.json 2>/dev/null; then HEALTH_OK=1; break; fi
  sleep 1
done

if [[ "$HEALTH_OK" -ne 1 ]] || ! grep -q '"status":"ok"' /tmp/s5m-server-health.json 2>/dev/null; then
  echo "❌ 健康检查失败（端口 $PORT），正在恢复安装前状态..." >&2
  rollback_install "健康检查失败（端口 $PORT）"
  exit 1
fi

# 首次配置 HTTPS：写 nginx 站点 + certbot 签发
if [[ -n "$S5M_DOMAIN" && "$HTTPS_ALREADY_CONFIGURED" -eq 0 ]]; then

  cat > "$NGINX_SITE" <<NGINXEOF
server {
    listen 80;
    listen [::]:80;
    server_name $S5M_DOMAIN;

    location / {
        proxy_pass http://127.0.0.1:${PORT_TO_USE};
        proxy_http_version 1.1;
        proxy_set_header Host \$host;
        proxy_set_header X-Real-IP \$remote_addr;
        proxy_set_header X-Forwarded-For \$proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto \$scheme;
        proxy_set_header Upgrade \$http_upgrade;
        proxy_set_header Connection "upgrade";
        proxy_read_timeout 3600s;
    }
}
NGINXEOF
  ln -sfn "$NGINX_SITE" "$NGINX_ENABLED"
  # 保留默认站点，S5M 按 server_name 匹配
  if ! nginx -t || ! systemctl enable --now nginx; then
    rollback_install "Nginx HTTPS 反向代理配置失败"
    exit 1
  fi
  if ! certbot --nginx --non-interactive --agree-tos --redirect --email "$S5M_EMAIL" -d "$S5M_DOMAIN"; then
    echo "❌ Let's Encrypt 证书签发失败。请确认域名 DNS 已指向本机，且 TCP 80/443 可从公网访问。" >&2
    rollback_install "HTTPS 证书签发失败"
    exit 1
  fi
  # 显式启用并校验自动续期
  if ! systemctl enable --now certbot.timer || ! systemctl is-active --quiet certbot.timer; then
    echo "❌ HTTPS 证书已签发，但 certbot.timer 未能启动，无法确认自动续期已启用。" >&2
    rollback_install "Certbot 自动续期服务启动失败"
    exit 1
  fi
  if ! certbot certificates 2>/dev/null | grep -Fq "Domains: $S5M_DOMAIN"; then
    echo "❌ Certbot 未列出 $S5M_DOMAIN 的有效证书。" >&2
    rollback_install "HTTPS 证书登记校验失败"
    exit 1
  fi
  if ! curl -fsS --max-time 10 "https://$S5M_DOMAIN/api/v1/health" >/tmp/s5m-server-https-health.json; then
    rollback_install "HTTPS 端点健康检查失败"
    exit 1
  fi
  echo "🔐 HTTPS 证书已签发并配置自动续期： https://$S5M_DOMAIN"
elif [[ -n "$S5M_DOMAIN" && "$HTTPS_ALREADY_CONFIGURED" -eq 1 ]]; then
  # 已有 HTTPS：只做健康检查，不改配置
  if ! curl -fsS --max-time 10 "https://$S5M_DOMAIN/api/v1/health" >/tmp/s5m-server-https-health.json; then
    echo "❌ 检测到现有 HTTPS 配置，但 HTTPS 健康检查失败；为避免覆盖现有配置，安装器停止。请检查 Nginx/证书/服务状态。" >&2
    exit 1
  fi
  echo "✅ 复用现有 HTTPS 配置，不重新签发证书： https://$S5M_DOMAIN"
fi

# 成功输出
echo "✅ S5M-Server 安装成功"
echo "   服务: $UNIT（端口 $PORT）"
echo "   健康: $(cat /tmp/s5m-server-health.json)"
if [[ -n "$S5M_DOMAIN" ]]; then echo "   HTTPS: https://$S5M_DOMAIN"; else echo "   HTTPS: 未配置（设置 S5M_DOMAIN 与 S5M_EMAIL 可启用 Let's Encrypt）"; fi
