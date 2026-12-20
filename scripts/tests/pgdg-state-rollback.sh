#!/usr/bin/env bash
set -Eeuo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
# shellcheck source=../lib/pgdg-state.sh
source "$ROOT/scripts/lib/pgdg-state.sh"

tmp="$(mktemp -d)"
trap 'rm -rf -- "$tmp"' EXIT
keyring_dir="$tmp/usr/share/postgresql-common/pgdg"
source_dir="$tmp/etc/apt/sources.list.d"
mkdir -p "$keyring_dir" "$source_dir"
keyring="$keyring_dir/apt.postgresql.org.asc"
source_file="$source_dir/pgdg.sources"
printf 'original key\n' > "$keyring"
printf 'original source\n' > "$source_file"
chmod 0600 "$keyring" "$source_file"
chmod 0700 "$keyring_dir"

state="$tmp/state"
s5m_snapshot_pgdg_state "$state" "$keyring_dir" "$keyring" "$source_file"

# Model permission repair and source replacement performed by preflight.
chmod 0644 "$keyring"
chmod 0755 "$keyring_dir"
printf 'replacement source\n' > "$source_file"
s5m_restore_pgdg_state "$state" "$keyring_dir" "$keyring" "$source_file"

[[ "$(cat "$keyring")" == "original key" ]]
[[ "$(cat "$source_file")" == "original source" ]]
[[ "$(stat -c '%a' "$keyring")" == "600" ]]
[[ "$(stat -c '%a' "$source_file")" == "600" ]]
[[ "$(stat -c '%a' "$keyring_dir")" == "700" ]]

# A file and directory created by a failed first install are removed safely.
new_dir="$tmp/new-pgdg"
new_key="$new_dir/apt.postgresql.org.asc"
new_source="$tmp/new-pgdg.sources"
state2="$tmp/state2"
s5m_snapshot_pgdg_state "$state2" "$new_dir" "$new_key" "$new_source"
mkdir -p "$new_dir"
printf 'new key\n' > "$new_key"
printf 'new source\n' > "$new_source"
s5m_restore_pgdg_state "$state2" "$new_dir" "$new_key" "$new_source"
[[ ! -e "$new_key" && ! -e "$new_source" && ! -e "$new_dir" ]]

# Symlink paths are rejected before any preflight mutation.
ln -s "$keyring" "$tmp/linked.asc"
if s5m_snapshot_pgdg_state "$tmp/state3" "$keyring_dir" "$tmp/linked.asc" "$source_file"; then
  echo "Expected symlink PGDG keyring rejection." >&2
  exit 1
fi

echo "PGDG preflight state rollback tests passed."
