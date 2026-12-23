#!/usr/bin/env bash
# 首次配置 HTTPS：使用独立 webroot 完成 ACME HTTP-01 验证。
# 不调用 Certbot Nginx 插件，避免插件解析/改写其他虚拟主机。
if [[ -n "$S5M_DOMAIN" && "$HTTPS_ALREADY_CONFIGURED" -eq 0 ]]; then
  ACME_WEBROOT="/var/www/s5m-server-acme"
  ACME_WELL_KNOWN="$ACME_WEBROOT/.well-known"
  ACME_CHALLENGE_DIR="$ACME_WELL_KNOWN/acme-challenge"

  # Set every path component explicitly. A single install -d invocation can
  # leave pre-existing parent directories with unsafe ownership or mode bits.
  install -d -o root -g root -m 0755 /var/www
  install -d -o root -g root -m 0755 "$ACME_WEBROOT"
  install -d -o root -g root -m 0755 "$ACME_WELL_KNOWN"
  install -d -o root -g root -m 0755 "$ACME_CHALLENGE_DIR"
  chown root:root "$ACME_WEBROOT" "$ACME_WELL_KNOWN" "$ACME_CHALLENGE_DIR"
  chmod 0755 "$ACME_WEBROOT" "$ACME_WELL_KNOWN" "$ACME_CHALLENGE_DIR"

  cat > "$NGINX_SITE" <<NGINXEOF
server {
    listen 80;
    listen [::]:80;
    server_name $S5M_DOMAIN;

    location ^~ /.well-known/acme-challenge/ {
        root $ACME_WEBROOT;
        default_type text/plain;
        try_files \$uri =404;
    }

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
  if ! nginx -t || ! systemctl enable --now nginx || ! systemctl reload nginx; then
    rollback_install "Nginx ACME webroot 配置失败"
    exit 1
  fi

  # Do not contact the ACME provider until the actual Nginx worker can serve
  # a root-owned challenge file over the configured virtual host.
  ACME_PROBE_TOKEN="s5m-acme-probe-$(date +%s)-$"
  ACME_PROBE_BODY="s5m-acme-webroot-readable-$ACME_PROBE_TOKEN"
  ACME_PROBE_FILE="$ACME_CHALLENGE_DIR/$ACME_PROBE_TOKEN"
  ACME_PROBE_RESPONSE="$INSTALL_TMP_DIR/acme-webroot-probe"
  printf '%s' "$ACME_PROBE_BODY" > "$ACME_PROBE_FILE"
  chown root:root "$ACME_PROBE_FILE"
  chmod 0644 "$ACME_PROBE_FILE"
  if ! curl --noproxy '*' --fail --silent --show-error --max-time 10 \
      --resolve "$S5M_DOMAIN:80:127.0.0.1" \
      "http://$S5M_DOMAIN/.well-known/acme-challenge/$ACME_PROBE_TOKEN" \
      --output "$ACME_PROBE_RESPONSE" ||
     ! cmp -s "$ACME_PROBE_FILE" "$ACME_PROBE_RESPONSE"; then
    rm -f -- "$ACME_PROBE_FILE" "$ACME_PROBE_RESPONSE"
    echo "❌ Nginx 无法通过 HTTP 正确读取 ACME 验证目录；已阻止 Certbot 申请。" >&2
    rollback_install "ACME webroot 实际 HTTP 读取验证失败"
    exit 1
  fi
  rm -f -- "$ACME_PROBE_FILE" "$ACME_PROBE_RESPONSE"

  # Certbot deploy hooks must be executable files, not inline shell snippets.
  # The standard deploy-hook directory is invoked after successful issuance/renewal.
  CERTBOT_DEPLOY_HOOK_DIR="/etc/letsencrypt/renewal-hooks/deploy"
  CERTBOT_DEPLOY_HOOK="$CERTBOT_DEPLOY_HOOK_DIR/s5m-server-nginx-reload"
  install -d -o root -g root -m 0755 "$CERTBOT_DEPLOY_HOOK_DIR"
  cat > "$INSTALL_TMP_DIR/s5m-server-nginx-reload" <<'HOOKEOF'
#!/usr/bin/env bash
set -Eeuo pipefail
nginx -t
systemctl reload nginx
HOOKEOF
  chmod 0755 "$INSTALL_TMP_DIR/s5m-server-nginx-reload"
  install -o root -g root -m 0755 "$INSTALL_TMP_DIR/s5m-server-nginx-reload" "$CERTBOT_DEPLOY_HOOK"

  if ! certbot certonly --webroot --webroot-path "$ACME_WEBROOT" --non-interactive --agree-tos --email "$S5M_EMAIL" --cert-name "$S5M_DOMAIN" -d "$S5M_DOMAIN"; then
    echo "❌ Let's Encrypt 证书签发失败。请确认域名 DNS 已指向本机，且公网 TCP 80 可访问。" >&2
    rollback_install "HTTPS 证书签发失败"
    exit 1
  fi

  # 证书签发后直接写入 S5M 自己的站点文件，不让 Certbot 改写 Nginx 配置。
  cat > "$NGINX_SITE" <<NGINXEOF
server {
    listen 80;
    listen [::]:80;
    server_name $S5M_DOMAIN;

    location ^~ /.well-known/acme-challenge/ {
        root $ACME_WEBROOT;
        default_type text/plain;
        try_files \$uri =404;
    }

    location / {
        return 301 https://\$host\$request_uri;
    }
}

server {
    listen 443 ssl;
    listen [::]:443 ssl;
    server_name $S5M_DOMAIN;

    ssl_certificate /etc/letsencrypt/live/$S5M_DOMAIN/fullchain.pem;
    ssl_certificate_key /etc/letsencrypt/live/$S5M_DOMAIN/privkey.pem;
    ssl_protocols TLSv1.2 TLSv1.3;
    ssl_session_cache shared:SSL:10m;
    ssl_session_timeout 10m;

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

  if ! nginx -t || ! systemctl reload nginx; then
    rollback_install "Nginx HTTPS 配置校验或重载失败"
    exit 1
  fi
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
  HTTPS_HEALTH_OK=0
  if curl -fsS --max-time 10 "https://$S5M_DOMAIN/api/v1/health" >"$INSTALL_TMP_DIR/server-https-health.json"; then
    if grep -Eq '"status"[[:space:]]*:[[:space:]]*"ok"' "$INSTALL_TMP_DIR/server-https-health.json" 2>/dev/null; then HTTPS_HEALTH_OK=1; fi
  fi
  if [[ "$HTTPS_HEALTH_OK" -ne 1 ]]; then
    rollback_install "HTTPS 端点健康检查失败"
    exit 1
  fi
  echo "🔐 HTTPS 证书已签发并配置自动续期：https://$S5M_DOMAIN"
elif [[ -n "$S5M_DOMAIN" && "$HTTPS_ALREADY_CONFIGURED" -eq 1 ]]; then
  HTTPS_HEALTH_OK=0
  if curl -fsS --max-time 10 "https://$S5M_DOMAIN/api/v1/health" >"$INSTALL_TMP_DIR/server-https-health.json"; then
    if grep -Eq '"status"[[:space:]]*:[[:space:]]*"ok"' "$INSTALL_TMP_DIR/server-https-health.json" 2>/dev/null; then HTTPS_HEALTH_OK=1; fi
  fi
  if [[ "$HTTPS_HEALTH_OK" -ne 1 ]]; then
    echo "❌ 检测到现有 HTTPS 配置，但 HTTPS 健康检查失败；正在回滚本次主控升级。请检查 Nginx/证书/服务状态。" >&2
    rollback_install "现有 HTTPS 端点健康检查失败"
    exit 1
  fi
  echo "✅ 复用现有 HTTPS 配置，不重新签发证书：https://$S5M_DOMAIN"
fi
