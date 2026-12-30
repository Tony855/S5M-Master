#!/usr/bin/env python3
"""Regression contract for isolated Certbot webroot and Nginx rollback."""
from pathlib import Path

transaction = Path("scripts/server-installer/20-transaction.sh").read_text(encoding="utf-8")
https = Path("scripts/server-installer/40-https.sh").read_text(encoding="utf-8")

snapshot = transaction[transaction.index("# 首次配置 HTTPS 前也备份 nginx 站点文件"):transaction.index("# 回滚函数")]
rollback = transaction[transaction.index("rollback_install() {"):transaction.index("on_install_error() {")]

# ACME directory permissions and a real HTTP read must be verified before
# the external CA is contacted. This guards against Nginx worker EACCES (403/404).
for directory in (
    'install -d -o root -g root -m 0755 "$ACME_WEBROOT"',
    'install -d -o root -g root -m 0755 "$ACME_WELL_KNOWN"',
    'install -d -o root -g root -m 0755 "$ACME_CHALLENGE_DIR"',
    'chown root:root "$ACME_WEBROOT" "$ACME_WELL_KNOWN" "$ACME_CHALLENGE_DIR"',
    'chmod 0755 "$ACME_WEBROOT" "$ACME_WELL_KNOWN" "$ACME_CHALLENGE_DIR"',
):
    assert directory in https, f"missing explicit ACME directory permission: {directory}"
assert 'ACME_PROBE_TOKEN="s5m-acme-probe-' in https
assert 'chmod 0644 "$ACME_PROBE_FILE"' in https
assert '--resolve "$S5M_DOMAIN:80:127.0.0.1"' in https
assert 'cmp -s "$ACME_PROBE_FILE" "$ACME_PROBE_RESPONSE"' in https
assert 'rollback_install "ACME webroot 实际 HTTP 读取验证失败"' in https
assert https.index('cmp -s "$ACME_PROBE_FILE" "$ACME_PROBE_RESPONSE"') < https.index('certbot certonly --webroot')
assert 'rm -f -- "$ACME_PROBE_FILE" "$ACME_PROBE_RESPONSE"' in https

# Certbot must use webroot mode, never its Nginx installer plugin: the latter
# can parse and rewrite server blocks outside the S5M site file.
assert "certbot certonly --webroot" in https
assert "--webroot-path \"$ACME_WEBROOT\"" in https
assert '--cert-name "$S5M_DOMAIN" -d "$S5M_DOMAIN"' in https
assert "--deploy-hook" not in https
assert 'CERTBOT_DEPLOY_HOOK_DIR="/etc/letsencrypt/renewal-hooks/deploy"' in https
assert 'CERTBOT_DEPLOY_HOOK="$CERTBOT_DEPLOY_HOOK_DIR/s5m-server-nginx-reload"' in https
assert 'install -o root -g root -m 0755 "$INSTALL_TMP_DIR/s5m-server-nginx-reload" "$CERTBOT_DEPLOY_HOOK"' in https
assert "nginx -t" in https and "systemctl reload nginx" in https
assert "set -Eeuo pipefail" in https
guard = Path("scripts/lib/certbot-renewal-guard.sh").read_text(encoding="utf-8")
assert 'source "$ROOT/scripts/lib/certbot-renewal-guard.sh"' in transaction
assert 's5m_pause_certbot_renewal 120' in transaction
assert transaction.index("ROLLBACK_READY=1") < transaction.index("s5m_pause_certbot_renewal 120") < transaction.index("CREATE ROLE")
assert 'systemctl stop certbot.timer' in guard
assert 'systemctl show --property=ActiveState --value certbot.service' in guard
assert 'active|activating|deactivating' in guard
assert '在 ' in guard and '秒内未结束' in guard
assert "ACME_WEBROOT=\"/var/www/s5m-server-acme\"" in transaction
assert 'CERTBOT_DEPLOY_HOOK_DIR="/etc/letsencrypt/renewal-hooks/deploy"' in transaction
assert 'CERTBOT_DEPLOY_HOOK="$CERTBOT_DEPLOY_HOOK_DIR/s5m-server-nginx-reload"' in transaction
assert "certbot-deploy-hook-dir-absent" in transaction
assert "certbot-deploy-hook-absent" in transaction
assert 'cp -a "$CERTBOT_DEPLOY_HOOK" "$BACKUP/certbot-deploy-hook"' in transaction
assert "恢复 Certbot Nginx deploy hook" in transaction
assert 'if [[ -d "$ACME_WEBROOT" ]]; then' in snapshot
assert ': > "$BACKUP/acme-webroot-present"' in snapshot
assert 'getfacl --recursive --physical --absolute-names --numeric "$ACME_WEBROOT" > "$BACKUP/acme-webroot.acl"' in snapshot
assert ': > "$BACKUP/acme-webroot-absent"' in snapshot
for marker in ("acme-webroot-absent", "acme-well-known-absent", "acme-challenge-absent"):
    assert f'if [[ -f "$BACKUP/{marker}" ]]; then' in rollback
assert 'rmdir "$ACME_WEBROOT/.well-known/acme-challenge"' in rollback
assert 'rmdir "$ACME_WEBROOT/.well-known"' in rollback
assert 'rmdir "$ACME_WEBROOT"' in rollback
assert 'acme-well-known-present' in snapshot
assert 'getfacl --recursive --physical --absolute-names --numeric "$ACME_WEBROOT" > "$BACKUP/acme-webroot.acl"' in snapshot
assert 'setfacl --restore="$BACKUP/acme-webroot.acl"' in rollback
assert 'acme-challenge-present' in snapshot

# Keep domain-scoped Certbot lineage protection; preserve account data and
# never clean the global Let's Encrypt tree or unrelated domains.
for target in (
    'CERTBOT_LIVE_DIR="/etc/letsencrypt/live/$S5M_DOMAIN"',
    'CERTBOT_ARCHIVE_DIR="/etc/letsencrypt/archive/$S5M_DOMAIN"',
    'CERTBOT_RENEWAL_CONF="/etc/letsencrypt/renewal/$S5M_DOMAIN.conf"',
):
    assert target in snapshot, f"missing Certbot snapshot target: {target}"
assert "CERTBOT_SNAPSHOT_TARGETS=(" in snapshot
assert 'cp -a "$target" "$BACKUP/$name"' in snapshot
assert ': > "$BACKUP/$name-absent"' in snapshot
assert 'cp -a "$BACKUP/$name" "$target"' in rollback
assert 'elif [[ -f "$BACKUP/$name-absent" ]]; then' in rollback
assert "/etc/letsencrypt/accounts" not in rollback
assert "rm -rf /etc/letsencrypt" not in rollback
assert "rm -rf \"$CERTBOT_" not in rollback

# Nginx edits are confined to the dedicated S5M site file.
assert 'cat > "$NGINX_SITE"' in https
assert "ssl_certificate /etc/letsencrypt/live/$S5M_DOMAIN/fullchain.pem;" in https
assert "ssl_certificate_key /etc/letsencrypt/live/$S5M_DOMAIN/privkey.pem;" in https
# Both generated upstream blocks (initial HTTP and final HTTPS) must retain
# HTTP/1.1 WebSocket upgrade forwarding and a long idle-read timeout.
assert https.count("proxy_http_version 1.1;") == 2
assert https.count(r"proxy_set_header Upgrade \$http_upgrade;") == 2
assert https.count('proxy_set_header Connection "upgrade";') == 2
assert https.count("proxy_read_timeout 3600s;") == 2
print("Isolated ACME webroot and Certbot/Nginx rollback contract verified.")
