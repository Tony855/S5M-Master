#!/usr/bin/env bash
set -Eeuo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
PHASE_DIR="$ROOT/scripts/server-installer"

# Acquire both the legacy lock (when present) and the new root-owned lock
# with O_NOFOLLOW before any installer phase can modify runtime state.
if [[ "${S5M_INSTALL_LOCKS_HELD:-0}" != "1" ]]; then
  exec python3 "$PHASE_DIR/with-mihomo-update-lock.py" -- bash "$0" "$@"
fi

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
