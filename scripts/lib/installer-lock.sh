#!/usr/bin/env bash
# Serialize Native Server installation entrypoints. FD 9 is intentionally kept
# open across exec so install.sh and install-server.sh share one lock owner.
s5m_acquire_installer_lock() {
  local lock_file="${1:-/run/lock/s5m-master-installer.lock}"
  local inherited_fd=""

  if [[ "$EUID" -ne 0 ]]; then
    echo "❌ Native S5M-Server installation requires root." >&2
    return 1
  fi
  if ! command -v flock >/dev/null 2>&1; then
    echo "❌ Missing flock (install util-linux before running the installer)." >&2
    return 1
  fi
  if [[ -L "$lock_file" ]]; then
    echo "❌ Installer lock path must not be a symlink: $lock_file" >&2
    return 1
  fi

  if [[ -e "/proc/$$/fd/9" ]]; then
    inherited_fd="$(readlink -- "/proc/$$/fd/9" 2>/dev/null || true)"
  fi
  if [[ "$inherited_fd" != "$lock_file" ]]; then
    # Do not accidentally reuse an unrelated descriptor supplied by the caller.
    exec 9>&-
    if ! (umask 077; : >>"$lock_file"); then
      echo "❌ Cannot open Native installer lock: $lock_file" >&2
      return 1
    fi
    exec 9>>"$lock_file"
    chmod 0600 "$lock_file"
  fi

  if ! flock -n 9; then
    echo "❌ Another Native S5M-Server installation is already running; refusing concurrent execution." >&2
    return 1
  fi
}
