#!/usr/bin/env python3
"""Regression contract for pre-snapshot installer resource rollback."""
from pathlib import Path

source = Path("scripts/server-installer/20-transaction.sh").read_text(encoding="utf-8")
snapshot = source.index("# ===== 备份快照 =====")
armed = source.index("ROLLBACK_READY=1")
mutation = source.index('useradd --system --home-dir "$DB_DIR"')
pg_mutation = source.index("CREATE ROLE")
assert snapshot < armed < pg_mutation < mutation, "PostgreSQL and system resource creation must follow snapshot and rollback traps"
assert source.index('CREATE DATABASE %I OWNER %I') > armed
assert source.index(': > "$BACKUP/app-role-created"') > armed
assert source.index(': > "$BACKUP/maintenance-role-created"') > armed
assert source.index(': > "$BACKUP/database-created"') > armed
assert source.index('install -d -o s5m-server -g s5m-server -m 0750 "$DB_DIR/backups"') > armed
assert source.index('install -o root -g root -m 0644 "$ROOT/scripts/server-installer/s5m-server-tmpfiles.conf" "$TMPFILES_CONF"') > armed
assert 'server-user-absent' in source and 'server-group-absent' in source
assert 'db-dir-absent' in source and 'db-backups-dir-absent' in source
assert 'cp -a "$TMPFILES_CONF" "$BACKUP/s5m-server.tmpfiles.conf"' in source
assert 'runtime-lock.acl' in source
rollback = source[source.index("rollback_install() {"):source.index("on_install_error() {")]
assert 'setfacl --restore="$BACKUP/runtime-lock.acl"' in rollback
assert 'cp -a "$BACKUP/s5m-server.tmpfiles.conf" "$TMPFILES_CONF"' in rollback
assert 'userdel s5m-server' in rollback and 'groupdel s5m-server' in rollback
assert 'DROP ROLE IF EXISTS' in rollback
assert 'DROP DATABASE IF EXISTS' in rollback
assert 'REVOKE ' in rollback
assert 'rmdir "$DB_DIR/backups"' in rollback and 'rmdir "$DB_DIR"' in rollback
assert rollback.index('setfacl --restore="$BACKUP/runtime-lock.acl"') < rollback.index('userdel s5m-server')
assert 'rm -rf "$DB_DIR"' not in rollback
assert 'rm -f "$MIHOMO_UPDATE_LOCK"' not in rollback
print("Pre-snapshot PostgreSQL and system resource rollback contract verified.")
