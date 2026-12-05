#!/usr/bin/env bash
# Ensure APT's unprivileged _apt user can read the official PGDG signing key.
# The caller must own the keyring and directory (the installer runs as root).
s5m_prepare_pgdg_keyring_read_access() {
  local keyring="${1:-/usr/share/postgresql-common/pgdg/apt.postgresql.org.asc}"
  local keyring_dir owner dir_owner

  [[ -e "$keyring" || -L "$keyring" ]] || return 0
  [[ -f "$keyring" && ! -L "$keyring" ]] || {
    echo "❌ PGDG keyring must be a regular non-symlink file: $keyring" >&2
    return 1
  }

  keyring_dir="$(dirname "$keyring")"
  [[ -d "$keyring_dir" && ! -L "$keyring_dir" ]] || {
    echo "❌ PGDG keyring directory is missing or is a symlink: $keyring_dir" >&2
    return 1
  }

  owner="$(stat -c '%u' -- "$keyring")" || return 1
  dir_owner="$(stat -c '%u' -- "$keyring_dir")" || return 1
  [[ "$owner" == "$(id -u)" && "$dir_owner" == "$(id -u)" ]] || {
    echo "❌ PGDG keyring and its directory must be owned by the installer user; refusing unsafe permission changes." >&2
    return 1
  }

  chmod 0755 -- "$keyring_dir" &&
    chmod 0644 -- "$keyring" || {
      echo "❌ Cannot make the PGDG keyring readable by APT's _apt user." >&2
      return 1
    }
}
