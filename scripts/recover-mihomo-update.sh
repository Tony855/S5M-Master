#!/usr/bin/env bash
set -euo pipefail

LOCK_FILE="${MIHOMO_UPDATE_LOCK_FILE:-/run/lock/s5m-master-server/mihomo-update.lock}"
PENDING_FILE="${MIHOMO_UPDATE_PENDING_FILE:-/var/lib/s5m-master-server/.mihomo-update.pending}"
BACKUP_FILE="${MIHOMO_UPDATE_BACKUP_FILE:-/opt/mihomo/mihomo.bak}"
BINARY_FILE="${MIHOMO_UPDATE_BINARY_FILE:-/opt/mihomo/mihomo}"
MIHOMO_DIR="$(dirname "$BINARY_FILE")"
STATE_DIR="$(dirname "$PENDING_FILE")"

# A live updater or installer owns this lock while it intentionally starts
# Mihomo. Only a later, independent service start may consume the crash marker.
if [[ -L "$LOCK_FILE" || ! -f "$LOCK_FILE" ]]; then
  echo "Invalid Mihomo update lock file (missing, non-regular, or symlink): $LOCK_FILE" >&2
  exit 1
fi
exec 9<>"$LOCK_FILE"
if ! flock -n 9; then
  echo "Mihomo update lock is held; skipping crash recovery and temporary-file cleanup during an active transaction."
  exit 0
fi

# A process killed between CreateTemp and rename/defer cleanup can leave
# hidden update artifacts. With the shared lock held, no active updater or
# installer can own these files, so remove only known regular-file patterns.
if [[ -d "$MIHOMO_DIR" && ! -L "$MIHOMO_DIR" ]]; then
  if ! find "$MIHOMO_DIR" -mindepth 1 -maxdepth 1 -type f \
      \( -name '.mihomo-candidate-*' -o -name '.mihomo-copy-*' -o -name '.mihomo-recovery.*' \) -delete; then
    echo "Warning: unable to remove all stale Mihomo binary temporary files." >&2
  fi
fi
if [[ -d "$STATE_DIR" && ! -L "$STATE_DIR" ]]; then
  if ! find "$STATE_DIR" -mindepth 1 -maxdepth 1 -type f \
      -name '.mihomo-update-journal-*' -delete; then
    echo "Warning: unable to remove all stale Mihomo journal temporary files." >&2
  fi
fi

# Treat dangling and valid-target symlinks as invalid recovery state. A missing
# regular marker means there is no pending recovery transaction.
if [[ -L "$PENDING_FILE" ]]; then
  echo "Invalid Mihomo update recovery marker: symlinks are not allowed: $PENDING_FILE" >&2
  exit 1
fi
[[ -e "$PENDING_FILE" ]] || exit 0

if [[ ! -s "$PENDING_FILE" || ! -f "$PENDING_FILE" ]]; then
  echo "Invalid Mihomo update recovery marker: $PENDING_FILE" >&2
  exit 1
fi
mapfile -t JOURNAL_LINES < "$PENDING_FILE"
if [[ "${#JOURNAL_LINES[@]}" -lt 1 || "${#JOURNAL_LINES[@]}" -gt 2 ]]; then
  echo "Invalid Mihomo update recovery marker format." >&2
  exit 1
fi
EXPECTED_VERSION="${JOURNAL_LINES[0]}"
if [[ ! "$EXPECTED_VERSION" =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
  echo "Invalid previous Mihomo version in recovery marker." >&2
  exit 1
fi
EXPECTED_SHA256=""
if [[ "${#JOURNAL_LINES[@]}" -eq 2 ]]; then
  EXPECTED_SHA256="${JOURNAL_LINES[1]}"
  if [[ ! "$EXPECTED_SHA256" =~ ^[0-9a-f]{64}$ ]]; then
    echo "Invalid SHA-256 digest in Mihomo recovery marker." >&2
    exit 1
  fi
fi
if [[ ! -f "$BACKUP_FILE" || -L "$BACKUP_FILE" || ! -s "$BACKUP_FILE" ]]; then
  echo "Mihomo recovery backup is missing, a symlink, or empty; refusing to start an unverified binary." >&2
  exit 1
fi
if [[ -n "$EXPECTED_SHA256" ]]; then
  ACTUAL_BACKUP_SHA256="$(sha256sum "$BACKUP_FILE" | awk '{print $1}')"
  if [[ "$ACTUAL_BACKUP_SHA256" != "$EXPECTED_SHA256" ]]; then
    echo "Mihomo recovery backup SHA-256 mismatch; refusing to restore an unverified binary." >&2
    exit 1
  fi
else
  echo "Warning: legacy Mihomo recovery marker has no backup digest; validating restored version only." >&2
fi

TMP_FILE="$(mktemp "$MIHOMO_DIR/.mihomo-recovery.XXXXXX")"
trap 'rm -f "$TMP_FILE"' EXIT
install -m 0755 "$BACKUP_FILE" "$TMP_FILE"
if [[ -n "$EXPECTED_SHA256" ]]; then
  RESTORE_SHA256="$(sha256sum "$TMP_FILE" | awk '{print $1}')"
  if [[ "$RESTORE_SHA256" != "$EXPECTED_SHA256" ]]; then
    echo "Copied Mihomo recovery binary SHA-256 mismatch; refusing to replace the installed binary." >&2
    exit 1
  fi
fi
sync -f "$TMP_FILE"
mv -f "$TMP_FILE" "$BINARY_FILE"
sync -f "$MIHOMO_DIR"

ACTUAL_VERSION="$("$BINARY_FILE" -v 2>&1 | sed -nE 's/.*(v[0-9]+\.[0-9]+\.[0-9]+).*/\1/p' | head -n1 || true)"
if [[ "$ACTUAL_VERSION" != "$EXPECTED_VERSION" ]]; then
  echo "Restored Mihomo version mismatch: expected $EXPECTED_VERSION, got ${ACTUAL_VERSION:-unknown}." >&2
  exit 1
fi

rm -f "$PENDING_FILE"
sync -f "$STATE_DIR"
echo "Recovered Mihomo to verified previous version $EXPECTED_VERSION after an interrupted update."
