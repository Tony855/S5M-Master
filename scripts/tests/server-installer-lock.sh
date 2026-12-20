#!/usr/bin/env bash
set -Eeuo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
# shellcheck source=../lib/installer-lock.sh
source "$ROOT/scripts/lib/installer-lock.sh"

tmp="$(mktemp -d)"
trap 'rm -rf -- "$tmp"' EXIT
lock_file="$tmp/installer.lock"

# First acquisition succeeds.
s5m_acquire_installer_lock "$lock_file"

# An independently opened descriptor must not acquire the same lock.
if LOCK_HELPER="$ROOT/scripts/lib/installer-lock.sh" LOCK_PATH="$lock_file" bash -c '
  set -Eeuo pipefail
  source "$LOCK_HELPER"
  s5m_acquire_installer_lock "$LOCK_PATH"
' 9>&-; then
  echo "Expected a concurrent installer to be rejected." >&2
  exit 1
fi

# The inherited descriptor is the same open file description and is reusable
# across the install.sh -> install-server.sh exec chain.
LOCK_HELPER="$ROOT/scripts/lib/installer-lock.sh" LOCK_PATH="$lock_file" bash -c '
  set -Eeuo pipefail
  source "$LOCK_HELPER"
  s5m_acquire_installer_lock "$LOCK_PATH"
'

# Symlink lock paths are rejected without following them.
ln -s "$lock_file" "$tmp/linked.lock"
if s5m_acquire_installer_lock "$tmp/linked.lock"; then
  echo "Expected a symlink lock path to be rejected." >&2
  exit 1
fi

echo "Native installer lock tests passed."
