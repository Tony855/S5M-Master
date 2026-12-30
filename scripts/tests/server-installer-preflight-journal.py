#!/usr/bin/env python3
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
preflight = (ROOT / "scripts/server-installer/00-preflight.sh").read_text(encoding="utf-8")
journal = (ROOT / "scripts/lib/installer-transaction-journal.sh").read_text(encoding="utf-8")
pgdg = (ROOT / "scripts/lib/pgdg-state.sh").read_text(encoding="utf-8")

# Snapshot both current and legacy EnvironmentFile state before migration copies.
assert 'PREFLIGHT_STATE_DIR="$S5M_INSTALLER_TRANSACTION_DIR/preflight"' in preflight
assert preflight.index('cp -a -- "$OLD_ENV_FILE" "$PREFLIGHT_STATE_DIR/legacy-env.before"') < preflight.index('install -D -o root -g root -m 0600 "$OLD_ENV_FILE" "$ENV_FILE"')
assert all(marker in preflight for marker in ("master-env.present", "master-env.absent", "legacy-env.present", "legacy-env.absent"))

# PGDG and PostgreSQL cluster snapshots are durable and tied to the transaction.
assert 'PGDG_STATE_DIR="$PREFLIGHT_STATE_DIR/pgdg-state"' in preflight
assert '$INSTALL_TMP_DIR/pgdg-state' not in preflight
assert 's5m_journal_write_snapshot pg-cluster-enabled-before' in preflight
assert 's5m_journal_write_snapshot pg-cluster-active-before' in preflight
assert 's5m_journal_write_snapshot preflight_snapshot_complete yes' in preflight
assert preflight.index('s5m_journal_write_snapshot preflight_snapshot_complete yes') < preflight.index('s5m_prepare_pgdg_keyring_read_access')

# Snapshot helper restricts names and stores metadata below the transaction directory.
assert 's5m_journal_write_snapshot()' in journal
assert 'snapshot_dir="$S5M_INSTALLER_TRANSACTION_DIR/preflight"' in journal

# Snapshot file contents are synced before the snapshot call returns.
assert r'find "$snapshot_dir" -type f -exec sync -f {} \;' in pgdg

print("Native installer preflight snapshots are transaction-persistent and ordered before PGDG mutation.")
