#!/usr/bin/env bash
# Ensure APT can read the official PGDG signing key as its unprivileged _apt user.
# The installer runs as root; only files/directories owned by the caller are changed.
s5m_prepare_pgdg_keyring_read_access() {
  local keyring="${1:-/usr/share/postgresql-common/pgdg/apt.postgresql.org.asc}"
  local keyring_dir owner dir_owner
  [[ -n "$keyring" ]] || keyring="/usr/share/postgresql-common/pgdg/apt.postgresql.org.asc"
  keyring_dir="$(dirname "$keyring")"

  if [[ -L "$keyring_dir" ]]; then
    echo "PGDG keyring directory must not be a symlink: $keyring_dir" >&2
    return 1
  fi
  if [[ -e "$keyring_dir" ]]; then
    [[ -d "$keyring_dir" ]] || {
      echo "PGDG keyring path is not a directory: $keyring_dir" >&2
      return 1
    }
    dir_owner="$(stat -c '%u' -- "$keyring_dir")" || return 1
    [[ "$dir_owner" == "$(id -u)" ]] || {
      echo "PGDG keyring directory must be owned by the installer user." >&2
      return 1
    }
    chmod 0755 -- "$keyring_dir" || {
      echo "Cannot make the PGDG keyring directory traversable by APT." >&2
      return 1
    }
  elif [[ -e "$keyring" || -L "$keyring" ]]; then
    echo "PGDG keyring exists but its parent directory is missing." >&2
    return 1
  else
    return 0
  fi

  [[ -e "$keyring" || -L "$keyring" ]] || return 0
  [[ -f "$keyring" && ! -L "$keyring" ]] || {
    echo "PGDG keyring must be a regular non-symlink file: $keyring" >&2
    return 1
  }
  owner="$(stat -c '%u' -- "$keyring")" || return 1
  [[ "$owner" == "$(id -u)" ]] || {
    echo "PGDG keyring file must be owned by the installer user." >&2
    return 1
  }
  chmod 0644 -- "$keyring" || {
    echo "Cannot make the PGDG keyring readable by APT." >&2
    return 1
  }
}
