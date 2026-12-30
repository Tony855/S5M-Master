#!/usr/bin/env bash
set -Eeuo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
# Direct invocations are locked too; an inherited FD 9 reuses install.sh's lock.
# shellcheck source=lib/installer-lock.sh
source "$ROOT/scripts/lib/installer-lock.sh"
s5m_acquire_installer_lock

# Persist a transaction identity before the first preflight system mutation.
# shellcheck source=lib/installer-transaction-journal.sh
source "$ROOT/scripts/lib/installer-transaction-journal.sh"
s5m_journal_begin
s5m_journal_set_phase installer_running

PHASE_DIR="$ROOT/scripts/server-installer"

# The installer is an ordered set of sourceable phases. All phases execute in
# this process so shared state, ERR/EXIT traps, and rollback flags remain valid.
phases=(
  00-preflight.sh
  20-transaction.sh
  30-runtime.sh
  40-https.sh
  50-finalize.sh
)

for phase in "${phases[@]}"; do
  phase_file="$PHASE_DIR/$phase"
  if [[ ! -s "$phase_file" ]]; then
    printf '❌ 缺少安装阶段文件：%s\n' "$phase_file" >&2
    exit 1
  fi
  # shellcheck disable=SC1090
  source "$phase_file"
done
