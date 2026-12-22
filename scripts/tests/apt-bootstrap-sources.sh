#!/usr/bin/env bash
set -Eeuo pipefail
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
source "$ROOT/scripts/lib/apt-bootstrap.sh"
tmp="$(mktemp -d)"
trap 'rm -rf -- "$tmp"' EXIT
mkdir -p "$tmp/etc/apt/sources.list.d"
cat > "$tmp/etc/apt/sources.list" <<'SOURCES'
deb http://archive.ubuntu.com/ubuntu noble main
deb https://apt.postgresql.org/pub/repos/apt noble-pgdg main
SOURCES
cat > "$tmp/etc/apt/sources.list.d/mixed.sources" <<'SOURCES'
Types: deb
URIs: http://archive.ubuntu.com/ubuntu
Suites: noble
Components: main

Types: deb
URIs: https://apt.postgresql.org/pub/repos/apt
Suites: noble-pgdg
Components: main
SOURCES
cat > "$tmp/etc/apt/sources.list.d/thirdparty.list" <<'SOURCES'
deb https://packages.example.invalid/debian stable main
SOURCES
s5m_create_bootstrap_apt_sources "$tmp/etc/apt/sources.list" "$tmp/etc/apt/sources.list.d" "$tmp/bootstrap"
[[ "$(stat -c %a "$tmp/bootstrap")" == "755" ]]
[[ "$(stat -c %a "$tmp/bootstrap/sources.list")" == "644" ]]
[[ "$(stat -c %a "$tmp/bootstrap/sources.list.d")" == "755" ]]
grep -q 'archive.ubuntu.com' "$tmp/bootstrap/sources.list"
! grep -qi 'apt.postgresql.org' "$tmp/bootstrap/sources.list"
grep -q 'archive.ubuntu.com' "$tmp/bootstrap/sources.list.d/mixed.sources"
! grep -qi 'apt.postgresql.org' "$tmp/bootstrap/sources.list.d/mixed.sources"
grep -q 'packages.example.invalid' "$tmp/bootstrap/sources.list.d/thirdparty.list"
# Source files on the host must remain byte-for-byte unchanged.
grep -q 'apt.postgresql.org' "$tmp/etc/apt/sources.list"
grep -q 'apt.postgresql.org' "$tmp/etc/apt/sources.list.d/mixed.sources"
# Symlink source files are rejected rather than followed.
ln -s "$tmp/etc/apt/sources.list" "$tmp/etc/apt/sources.list.d/unsafe.list"
if s5m_create_bootstrap_apt_sources "$tmp/etc/apt/sources.list" "$tmp/etc/apt/sources.list.d" "$tmp/rejected"; then
  echo 'Expected symlink source rejection' >&2
  exit 1
fi
mkdir -p "$tmp/pgdg-only.d"
printf '%s\n' 'deb https://apt.postgresql.org/pub/repos/apt noble-pgdg main' > "$tmp/pgdg-only.list"
if s5m_create_bootstrap_apt_sources "$tmp/pgdg-only.list" "$tmp/pgdg-only.d" "$tmp/no-base-sources"; then
  echo 'Expected empty non-PGDG source rejection' >&2
  exit 1
fi
echo 'APT bootstrap source isolation tests passed.'
