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

#!/usr/bin/env bash
set -Eeuo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
source "$ROOT/scripts/lib/pgdg-keyring.sh"

tmp="$(mktemp -d)"
trap 'rm -rf -- "$tmp"' EXIT
key_home="$tmp/gnupg"
mkdir -m 0700 "$key_home"
export GNUPGHOME="$key_home"

# Generate a disposable key so the test exercises real dearmor + fingerprint
# parsing without network access or dependence on a live repository key.
gpg --batch --passphrase '' --quick-generate-key "PGDG fixture <fixture@example.invalid>" rsa2048 sign 0 >/dev/null 2>&1
fingerprint="$(gpg --batch --with-colons --list-keys | awk -F: '$1 == "fpr" {print toupper($10); exit}')"
[[ "$fingerprint" =~ ^[A-F0-9]{40}$ ]]
gpg --batch --armor --export "$fingerprint" > "$tmp/key.asc"

destination="$tmp/apt/keyrings/postgresql.gpg"
s5m_install_pgdg_keyring "$tmp/key.asc" "$destination" "$fingerprint"
[[ -s "$destination" ]]
[[ "$(stat -c '%a' "$destination")" == "644" ]]
[[ "$(gpg --batch --show-keys --with-colons "$destination" | awk -F: '$1 == "fpr" {print toupper($10); exit}')" == "$fingerprint" ]]

# A mismatched fingerprint must fail and leave the previous keyring untouched.
if s5m_install_pgdg_keyring "$tmp/key.asc" "$destination" "0000000000000000000000000000000000000000"; then
  echo "Expected PGDG fingerprint mismatch rejection." >&2
  exit 1
fi
[[ "$(gpg --batch --show-keys --with-colons "$destination" | awk -F: '$1 == "fpr" {print toupper($10); exit}')" == "$fingerprint" ]]

echo "PGDG binary keyring and fingerprint tests passed."
