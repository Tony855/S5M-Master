#!/usr/bin/env bash
# This phase runs only after service and HTTPS health checks have succeeded.
# Persist commit before disarming rollback; an interrupted process is now distinguishable.
s5m_journal_set_phase verifying
s5m_journal_set_status committed
S5M_INSTALL_COMMITTED=1
# Final reporting must never turn a successful installation into a failure.
ROLLBACK_READY=0
trap - ERR INT TERM HUP

_service_unit="${UNIT:-s5m-server}"
_service_port="${PORT:-unknown}"
_health_file=""
if [[ -n "${INSTALL_TMP_DIR:-}" ]]; then
  _health_file="${INSTALL_TMP_DIR}/server-health.json"
fi
_domain="${S5M_DOMAIN:-}"

printf '✅ S5M-Server 安装成功\n'
printf '   服务: %s（端口 %s）\n' "$_service_unit" "$_service_port"
printf '   管理员凭据: /root/S5M-Server-credentials.txt（权限 0600）\n'
if [[ -n "$_health_file" && -r "$_health_file" ]]; then
  printf '   健康: '
  cat -- "$_health_file"
  printf '\n'
else
  printf '   健康: 安装阶段已通过健康检查（结果文件不可用，跳过摘要输出）\n'
fi
if [[ -n "$_domain" ]]; then
  printf '   HTTPS: https://%s\n' "$_domain"
else
  printf "   HTTPS: 未配置（设置 S5M_DOMAIN 与 S5M_EMAIL 可启用 Let's Encrypt）\n"
fi

# Keep the newly installed PGDG source/keyring only after every health check succeeds.
unset _service_unit _service_port _health_file _domain
