#!/usr/bin/env bash
set -euo pipefail
ROOT="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../.." && pwd)"
SCRIPT="$ROOT/scripts/deploy-s5m-agent.sh"
TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT
awk '/^normalize_data_wipe_flag\(\)/ { copy=1 } copy { print } copy && /^}$/ { exit }' "$SCRIPT" > "$TMP/normalize.sh"
[[ -s "$TMP/normalize.sh" ]]
# shellcheck disable=SC1090
source "$TMP/normalize.sh"
err() { :; }
for value in 1 true TRUE yes on; do [[ "$(normalize_data_wipe_flag "$value")" == true ]]; done
for value in 0 false FALSE no off ''; do [[ "$(normalize_data_wipe_flag "$value")" == false ]]; done
if normalize_data_wipe_flag maybe >/dev/null 2>&1; then
  echo "invalid WIPE_DATA value unexpectedly accepted" >&2
  exit 1
fi
grep -Fq 'WIPE_DATA="$(normalize_data_wipe_flag "$WIPE_DATA")" || exit 2' "$SCRIPT"
grep -Fq '[[ "$FULL_RESET" == "true" ]] && WIPE_DATA="true"' "$SCRIPT"
echo "Agent manager WIPE_DATA flag normalization tests passed"
