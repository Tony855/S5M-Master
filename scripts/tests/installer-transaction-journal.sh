#!/usr/bin/env bash
set -Eeuxo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
tmp="$(mktemp -d)"
trap 'rm -rf -- "$tmp"' EXIT
export S5M_INSTALLER_STATE_DIR="$tmp/state/transactions"
# shellcheck source=../lib/installer-transaction-journal.sh
source "$ROOT/scripts/lib/installer-transaction-journal.sh"

s5m_journal_begin >/dev/null
first="$S5M_INSTALLER_TRANSACTION_DIR"
[[ "$(cat "$first/status")" == active ]]
[[ "$(cat "$first/phase")" == created ]]
[[ "$(stat -c '%a' "$first")" == 700 ]]
s5m_journal_set_phase preflight_mutating
[[ "$(cat "$first/phase")" == preflight_mutating ]]

if s5m_journal_begin 2>"$tmp/blocked.log"; then
  echo "Expected an active transaction to block a second installer." >&2
  exit 1
fi
grep -q '未完成或状态不可信' "$tmp/blocked.log"
grep -q "$first" "$tmp/blocked.log"

s5m_journal_set_status rolled_back
s5m_journal_begin >/dev/null
second="$S5M_INSTALLER_TRANSACTION_DIR"
s5m_journal_set_status committed
s5m_journal_begin >/dev/null
third="$S5M_INSTALLER_TRANSACTION_DIR"
s5m_journal_set_status rolled_back

mkdir -m 0700 "$S5M_INSTALLER_STATE_DIR/corrupt"
if s5m_journal_begin 2>"$tmp/corrupt.log"; then
  echo "Expected a corrupt journal to fail closed." >&2
  exit 1
fi
grep -q '缺失/损坏' "$tmp/corrupt.log"

rm -rf -- "$S5M_INSTALLER_STATE_DIR/corrupt"
printf 'manual_intervention_required\n' > "$second/status"
if s5m_journal_begin 2>"$tmp/manual.log"; then
  echo "Expected manual intervention to block new installations." >&2
  exit 1
fi
grep -q 'manual_intervention_required' "$tmp/manual.log"

echo "Native installer durable journal and fail-closed gate tests passed."
