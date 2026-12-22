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


# Install a binary APT keyring only after parsing and pinning the official
# PostgreSQL repository primary-key fingerprint.
s5m_install_pgdg_keyring() {
  local armored="${1:?armored key path required}"
  local destination="${2:?destination keyring path required}"
  local expected_fingerprint="${3:?expected fingerprint required}"
  local destination_dir staged actual_fingerprint

  destination_dir="$(dirname "$destination")"
  [[ -f "$armored" && ! -L "$armored" ]] || {
    echo "PGDG armored key must be a regular file: $armored" >&2
    return 1
  }
  [[ "$expected_fingerprint" =~ ^[A-Fa-f0-9]{40}$ ]] || {
    echo "Invalid expected PGDG fingerprint." >&2
    return 1
  }
  install -d -m 0755 "$destination_dir" || return 1
  [[ ! -L "$destination_dir" && -d "$destination_dir" ]] || return 1
  [[ ! -e "$destination" && ! -L "$destination" || -f "$destination" && ! -L "$destination" ]] || {
    echo "PGDG keyring destination is not a regular file: $destination" >&2
    return 1
  }

  staged="$(mktemp "$destination_dir/.pgdg-keyring.XXXXXX")" || return 1
  if ! gpg --batch --yes --dearmor --output "$staged" "$armored"; then
    rm -f -- "$staged"
    echo "Unable to decode PGDG armored public key." >&2
    return 1
  fi
  actual_fingerprint="$(gpg --batch --show-keys --with-colons "$staged" 2>/dev/null | awk -F: '$1 == "fpr" { print toupper($10); exit }')"
  if [[ "$actual_fingerprint" != "${expected_fingerprint^^}" ]]; then
    rm -f -- "$staged"
    echo "PGDG key fingerprint mismatch: expected ${expected_fingerprint^^}, got ${actual_fingerprint:-none}." >&2
    return 1
  fi
  chmod 0644 "$staged" || { rm -f -- "$staged"; return 1; }
  mv -f -- "$staged" "$destination" || { rm -f -- "$staged"; return 1; }
}
