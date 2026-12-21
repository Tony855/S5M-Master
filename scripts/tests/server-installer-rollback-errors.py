#!/usr/bin/env python3
"""Regression contract for installer rollback failure aggregation."""
from pathlib import Path

source = Path("scripts/server-installer/20-transaction.sh").read_text(encoding="utf-8")
rollback = source[source.index("rollback_install() {"):source.index("on_install_error() {")]

assert 'local -a ROLLBACK_ERRORS=()' in rollback
assert '_rollback_systemctl() {' in rollback
assert '_rollback_fs() {' in rollback
assert 'if ! "$@"; then' in rollback
assert '_record_rollback_error "$description"' in rollback
for operation in (
    '清理本次新建的 S5M-Server 二进制文件',
    '清理本次新建的 S5M-Server systemd 单元',
    '清理本次新建的主控环境配置',
    '准备旧版环境配置目录',
    '恢复旧版环境配置',
    '清理迁移产生的旧版环境配置副本',
    '清理本次新建的主控凭据文件',
    '清理本次新建的 PostgreSQL 数据库',
    '创建 PostgreSQL 回滚隔离数据库',
    '移除待恢复的 Certbot 资源：$target',
    '准备 Certbot 资源父目录：$target',
    '恢复 Certbot 资源：$target',
    '清理本次新建的 Certbot 资源：$target',
    '移除待恢复的 Nginx 站点配置',
    '清理本次新建的 Nginx 站点配置',
    '移除待恢复的 Nginx 站点启用链接',
    '清理本次新建的 Nginx 站点启用链接',
):
    assert operation in rollback, f"missing filesystem error accounting: {operation}"
assert 'if ! systemctl "$@"; then' in rollback
assert '_record_rollback_error "$description"' in rollback
for operation in (
    '重新加载 systemd 单元（Nginx 恢复）',
    '恢复 Nginx 开机启用状态',
    '恢复 Nginx 运行状态',
    '恢复 Certbot timer 开机启用状态',
    '恢复 Certbot timer 运行状态',
    '重新加载 systemd 单元',
    '恢复 S5M-Server 开机启用状态',
    '恢复旧版 S5M-Server 运行状态',
    '删除本次创建的 s5m-server 用户',
    '删除本次创建的 s5m-server 用户组',
):
    assert operation in rollback, f"missing rollback error accounting: {operation}"
assert 'ROLLBACK_ERRORS+=("$1")' in rollback
assert '_record_rollback_error "恢复 S5M-Server 二进制文件"' in rollback
assert '_record_rollback_error "将 PostgreSQL 备份恢复到隔离数据库"' in rollback
assert 'ROLLBACK_OLD_DATABASE_NAME="${DATABASE_NAME}_failed_${STAMP//-/}_$"' in rollback
assert 'ALTER DATABASE \\"$DATABASE_NAME\\" WITH ALLOW_CONNECTIONS false' in rollback
assert 'SELECT pg_terminate_backend(pid)' in rollback
assert 'ALTER DATABASE \\"$DATABASE_NAME\\" RENAME TO \\"$ROLLBACK_OLD_DATABASE_NAME\\"' in rollback
rename_sql = 'ALTER DATABASE \\"$ROLLBACK_DATABASE_NAME\\" RENAME TO \\"$DATABASE_NAME\\"'
assert rollback.count(rename_sql) == 2, "restored snapshot rename must get one bounded retry"
assert 'ALTER DATABASE \\"$ROLLBACK_OLD_DATABASE_NAME\\" RENAME TO \\"$DATABASE_NAME\\"' in rollback
assert 'DROP DATABASE \\"$ROLLBACK_OLD_DATABASE_NAME\\" WITH (FORCE)' in rollback
assert '预安装快照切换失败且原数据库名称补偿恢复失败' in rollback
assert '_record_rollback_error "恢复数据目录元数据/ACL：$DB_DIR"' in rollback
assert '_rollback_fs "恢复 Certbot 资源：$target" cp -a "$BACKUP/$name" "$target"' in rollback
assert 'cp -a "$BACKUP/nginx-s5m-server.conf" "$NGINX_SITE" || _record_rollback_error "恢复 S5M Nginx 站点配置"' in rollback
assert 'printf \'%s\\\\n\' "${ROLLBACK_ERRORS[@]}" > "$error_tmp"' in rollback
assert 'mv -f -- "$error_tmp" "$BACKUP/rollback-errors.txt"' in rollback
assert '错误报告写入失败' in rollback
assert ': > "$complete_tmp"' in rollback
assert 'mv -f -- "$complete_tmp" "$BACKUP/rollback-complete"' in rollback
assert 'rollback-complete 标记写入失败' in rollback
assert '文件与关键系统资源回滚步骤均已成功执行。' in rollback
assert '共 ${#ROLLBACK_ERRORS[@]} 个关键步骤失败' in rollback
assert rollback.index('ROLLBACK_ERRORS+=("$1")') < rollback.index('rollback-errors.txt')
# Preserve best-effort rollback: error collection must not turn set -e back on.
assert 'set +e' in rollback
assert 'trap - ERR INT TERM HUP' in rollback
print("Installer rollback failure aggregation contract verified.")
