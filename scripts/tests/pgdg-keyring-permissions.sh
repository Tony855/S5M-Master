#!/usr/bin/env bash
set -Eeuo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
# shellcheck source=../lib/pgdg-keyring.sh
source "$ROOT/scripts/lib/pgdg-keyring.sh"

tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
keyring_dir="$tmp/pgdg"
mkdir -m 0700 "$keyring_dir"
keyring="$keyring_dir/apt.postgresql.org.asc"
(umask 077; printf '%s\n' '-----BEGIN PGP PUBLIC KEY BLOCK-----' 'fixture' > "$keyring")

s5m_prepare_pgdg_keyring_read_access "$keyring"
[[ "$(stat -c '%a' "$keyring_dir")" == "755" ]]
[[ "$(stat -c '%a' "$keyring")" == "644" ]]
[[ "$(stat -c '%u' "$keyring")" == "$(id -u)" ]]

# Missing keyring is a no-op: first-time installation will download it later.
s5m_prepare_pgdg_keyring_read_access "$tmp/not-created.asc"

# Refuse symlink keyrings instead of chmod-following an arbitrary target.
ln -s "$keyring" "$tmp/linked.asc"
if s5m_prepare_pgdg_keyring_read_access "$tmp/linked.asc"; then
  echo "Expected symlink keyring rejection" >&2
  exit 1
fi

ln -s "$keyring_dir" "$tmp/linked-dir"
if s5m_prepare_pgdg_keyring_read_access "$tmp/linked-dir/new-key.asc"; then
  echo "Expected symlink directory rejection" >&2
  exit 1
fi

echo "PGDG keyring permission repair tests passed."
