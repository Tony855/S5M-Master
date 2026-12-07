#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
BOOTSTRAP="$ROOT/s5m-agent/cont-init.d/18-mmdb-bootstrap"
EXPECTED=4d6e48b9e08fc4e7c5caa7dcda5f12d56648e515dcfc9303954b27c28963dfd9
OLD_SHA=1111111111111111111111111111111111111111111111111111111111111111
BAD_SHA=0000000000000000000000000000000000000000000000000000000000000000
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
mkdir -p "$tmp/bin"
source_file="$tmp/source.mmdb"
printf 'new-db\n' >"$source_file"

cat >"$tmp/bin/sha256sum" <<'SH'
#!/bin/sh
content="$(cat "$1")"
case "$content" in
  new-db|invalid-db) digest="${MOCK_NEW_SHA:-4d6e48b9e08fc4e7c5caa7dcda5f12d56648e515dcfc9303954b27c28963dfd9}" ;;
  old-db) digest=1111111111111111111111111111111111111111111111111111111111111111 ;;
  *) digest=0000000000000000000000000000000000000000000000000000000000000000 ;;
esac
printf '%s  %s\n' "$digest" "$1"
SH
cat >"$tmp/bin/cp" <<'SH'
#!/bin/sh
case "${MOCK_CP_FAIL_STAGING:-0}:$2" in
  1:*/.Country.mmdb.tmp.*) exit 1 ;;
esac
exec /usr/bin/cp "$@"
SH
cat >"$tmp/bin/mmdb-verify" <<'SH'
#!/bin/sh
[ "$(cat "$1")" = "new-db" ]
SH
cat >"$tmp/bin/mihomo" <<'SH'
#!/bin/sh
if [ -n "${MOCK_MIHOMO_OBSERVED:-}" ]; then
  grep '^state=' "$MIHOMO_HOME/mmdb-bootstrap.status" >"$MOCK_MIHOMO_OBSERVED" || true
fi
if [ -n "${MOCK_MIHOMO_LOCK:-}" ]; then
  if ! mkdir "$MOCK_MIHOMO_LOCK" 2>/dev/null; then
    printf 'pid=%s event=overlap\n' "$" >>"${MOCK_MIHOMO_TRACE:-/dev/stderr}"
    touch "$MOCK_MIHOMO_OVERLAP"
    exit 99
  fi
  printf 'pid=%s event=enter\n' "$" >>"${MOCK_MIHOMO_TRACE:-/dev/stderr}"
  sleep 1
  printf 'pid=%s event=leave\n' "$" >>"${MOCK_MIHOMO_TRACE:-/dev/stderr}"
  rmdir "$MOCK_MIHOMO_LOCK"
fi
exit "${MOCK_MIHOMO_EXIT:-0}"
SH
chmod +x "$tmp/bin/sha256sum" "$tmp/bin/cp" "$tmp/bin/mihomo" "$tmp/bin/mmdb-verify"

run_bootstrap() {
  home="$1"
  mihomo_exit="$2"
  cp_fail="$3"
  new_sha="${4:-$EXPECTED}"
  observed="${5:-}"
  env PATH="$tmp/bin:$PATH" \
    MIHOMO_HOME="$home" \
    S5M_MMDB_SOURCE="$source_file" \
    MIHOMO_BIN="$tmp/bin/mihomo" \
    MMDB_VERIFY_BIN="$tmp/bin/mmdb-verify" \
    MOCK_MIHOMO_EXIT="$mihomo_exit" \
    MOCK_CP_FAIL_STAGING="$cp_fail" \
    MOCK_NEW_SHA="$new_sha" \
    MOCK_MIHOMO_OBSERVED="$observed" \
    MOCK_MIHOMO_LOCK="${MOCK_MIHOMO_LOCK:-}" \
    MOCK_MIHOMO_OVERLAP="${MOCK_MIHOMO_OVERLAP:-}" \
    MOCK_MIHOMO_TRACE="${MOCK_MIHOMO_TRACE:-}" \
    sh "$BOOTSTRAP"
}

assert_state() {
  grep -Fxq "state=$2" "$1/mmdb-bootstrap.status" || {
    echo "expected MMDB state $2 in $1" >&2
    cat "$1/mmdb-bootstrap.status" >&2 || true
    exit 1
  }
}

# Empty-volume cold start records the transient missing state, installs the
# pinned bytes, validates Mihomo, then commits ready.
fresh="$tmp/fresh"
mkdir -p "$fresh"
run_bootstrap "$fresh" 0 0 "$EXPECTED" "$tmp/fresh-observed"
assert_state "$fresh" ready
grep -Fxq 'previous_state=missing' "$fresh/mmdb-bootstrap.status"
grep -Fxq 'state=missing' "$tmp/fresh-observed"
[[ "$(cat "$fresh/Country.mmdb")" == new-db ]]

# A known previous digest is stale; it is replaced only after validation.
stale="$tmp/stale"
mkdir -p "$stale"
printf 'old-db\n' >"$stale/Country.mmdb"
printf '%s\n' "$OLD_SHA" >"$stale/Country.mmdb.sha256"
run_bootstrap "$stale" 0 0 "$EXPECTED" "$tmp/stale-observed"
assert_state "$stale" ready
grep -Fxq 'previous_state=stale' "$stale/mmdb-bootstrap.status"
grep -Fxq 'state=stale' "$tmp/stale-observed"
[[ "$(cat "$stale/Country.mmdb")" == new-db ]]

# An unrecognized or modified database is classified corrupt before repair.
corrupt="$tmp/corrupt"
mkdir -p "$corrupt"
printf 'modified-db\n' >"$corrupt/Country.mmdb"
printf '%s\n' "$OLD_SHA" >"$corrupt/Country.mmdb.sha256"
run_bootstrap "$corrupt" 0 0 "$EXPECTED" "$tmp/corrupt-observed"
assert_state "$corrupt" ready
grep -Fxq 'previous_state=corrupt' "$corrupt/mmdb-bootstrap.status"
grep -Fxq 'state=corrupt' "$tmp/corrupt-observed"
[[ "$(cat "$corrupt/Country.mmdb")" == new-db ]]

# A staging write failure must leave the previous database and marker intact.
write_failure="$tmp/write-failure"
mkdir -p "$write_failure"
printf 'old-db\n' >"$write_failure/Country.mmdb"
printf '%s\n' "$OLD_SHA" >"$write_failure/Country.mmdb.sha256"
if run_bootstrap "$write_failure" 0 1; then
  echo "staging write failure unexpectedly passed" >&2
  exit 1
fi
assert_state "$write_failure" bootstrap_failed
[[ "$(cat "$write_failure/Country.mmdb")" == old-db ]]
[[ "$(cat "$write_failure/Country.mmdb.sha256")" == "$OLD_SHA" ]]

# A Mihomo validation failure restores both the previous database and marker.
validation_failure="$tmp/validation-failure"
mkdir -p "$validation_failure"
printf 'old-db\n' >"$validation_failure/Country.mmdb"
printf '%s\n' "$OLD_SHA" >"$validation_failure/Country.mmdb.sha256"
if run_bootstrap "$validation_failure" 1 0 "$EXPECTED"; then
  echo "Mihomo validation failure unexpectedly passed" >&2
  exit 1
fi
assert_state "$validation_failure" mihomo_validation_failed
[[ "$(cat "$validation_failure/Country.mmdb")" == old-db ]]
[[ "$(cat "$validation_failure/Country.mmdb.sha256")" == "$OLD_SHA" ]]

# A bad embedded asset digest is rejected before touching an existing database.
bad_source="$tmp/bad-source"
mkdir -p "$bad_source"
printf 'old-db\n' >"$bad_source/Country.mmdb"
printf '%s\n' "$OLD_SHA" >"$bad_source/Country.mmdb.sha256"
if run_bootstrap "$bad_source" 0 0 "$BAD_SHA"; then
  echo "bad embedded MMDB digest unexpectedly passed" >&2
  exit 1
fi
assert_state "$bad_source" corrupt
[[ "$(cat "$bad_source/Country.mmdb")" == old-db ]]

# Two cold starts sharing an empty volume must both complete without a
# partial database or status record becoming visible.
concurrent="$tmp/concurrent"
mkdir -p "$concurrent"
mock_lock="$tmp/mock-mihomo.lock"
mock_overlap="$tmp/mock-mihomo.overlap"
mock_trace="$tmp/mock-mihomo.trace"
: >"$mock_trace"
MOCK_MIHOMO_LOCK="$mock_lock" MOCK_MIHOMO_OVERLAP="$mock_overlap" MOCK_MIHOMO_TRACE="$mock_trace" run_bootstrap "$concurrent" 0 0 &
pid1=$!
MOCK_MIHOMO_LOCK="$mock_lock" MOCK_MIHOMO_OVERLAP="$mock_overlap" MOCK_MIHOMO_TRACE="$mock_trace" run_bootstrap "$concurrent" 0 0 &
pid2=$!
set +e
wait "$pid1"
status1=$?
wait "$pid2"
status2=$?
set -e
if [ "$status1" -ne 0 ] || [ "$status2" -ne 0 ] || [ -e "$mock_overlap" ]; then
  echo "concurrent MMDB bootstrap failed: pid1=$pid1 status1=$status1 pid2=$pid2 status2=$status2" >&2
  cat "$mock_trace" >&2 || true
  find "$concurrent" -maxdepth 2 -type f -o -type d >&2 || true
  cat "$concurrent/mmdb-bootstrap.status" >&2 || true
  exit 1
fi
test ! -d "$concurrent/.mmdb-bootstrap.lock"
assert_state "$concurrent" ready
[[ "$(cat "$concurrent/Country.mmdb")" == new-db ]]
[[ "$(cat "$concurrent/Country.mmdb.sha256")" == "$EXPECTED" ]]

# Even a digest-matching byte stream must pass the MaxMind DB format
# verifier before it can replace the previous persistent database.
format_failure="$tmp/format-failure"
mkdir -p "$format_failure"
printf 'old-db\n' >"$format_failure/Country.mmdb"
printf '%s\n' "$OLD_SHA" >"$format_failure/Country.mmdb.sha256"
printf 'invalid-db\n' >"$source_file"
if run_bootstrap "$format_failure" 0 0 "$EXPECTED"; then
  echo "invalid MaxMind DB format unexpectedly passed" >&2
  exit 1
fi
assert_state "$format_failure" corrupt
[[ "$(cat "$format_failure/Country.mmdb")" == old-db ]]
[[ "$(cat "$format_failure/Country.mmdb.sha256")" == "$OLD_SHA" ]]
echo "MMDB bootstrap status, rollback and concurrent cold-start tests passed"
