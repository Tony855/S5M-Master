#!/usr/bin/env bash
set -euo pipefail
ROOT="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../.." && pwd)"
SCRIPT="$ROOT/scripts/deploy-agent.sh"
TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT

awk '/^confirm_data_wipe\(\)/ { copy=1 } copy { print } copy && /^}$/ { exit }' "$SCRIPT" > "$TMP/functions.sh"
awk '/^prepare_agent_data_dir\(\)/ { copy=1 } copy { print } copy && /^}$/ { exit }' "$SCRIPT" >> "$TMP/functions.sh"
[[ -s "$TMP/functions.sh" ]]
# shellcheck disable=SC1090
source "$TMP/functions.sh"

log() { :; }
DATA_DIR="$TMP/data"
BACKUP_DATA_DIR="$TMP/data.backup.test"
mkdir -p "$DATA_DIR"
chmod 0750 "$DATA_DIR"
printf 'bound-master-config\n' > "$DATA_DIR/config.yaml"
WIPE_DATA=0
DATA_RESET=0
prepare_agent_data_dir
grep -Fxq 'bound-master-config' "$DATA_DIR/config.yaml"
[[ "$(stat -c %a "$DATA_DIR")" == "750" ]]
[[ "$DATA_RESET" == "0" && ! -e "$BACKUP_DATA_DIR" ]]

WIPE_DATA=1
CONFIRM_DATA_WIPE="DELETE:$DATA_DIR"
confirm_data_wipe
prepare_agent_data_dir
[[ "$DATA_RESET" == "1" ]]
grep -Fxq 'bound-master-config' "$BACKUP_DATA_DIR/config.yaml"
[[ -d "$BACKUP_DATA_DIR" && ! -L "$BACKUP_DATA_DIR" ]]
[[ "$(stat -c %a "$DATA_DIR")" == "700" ]]
[[ "$(stat -c %a "$BACKUP_DATA_DIR")" == "750" ]]
[[ ! -e "$DATA_DIR/config.yaml" ]]
# Fail-stop reset keeps the old snapshot permanently; no code restores or removes it.
[[ -f "$BACKUP_DATA_DIR/config.yaml" ]]

# A reset without the exact path-bound confirmation is rejected before data moves.
rm -rf "$DATA_DIR" "$BACKUP_DATA_DIR"
mkdir -p "$DATA_DIR"
printf 'must-survive\n' > "$DATA_DIR/config.yaml"
CONFIRM_DATA_WIPE="DELETE:/wrong/path"
if confirm_data_wipe; then
  echo "wrong data-wipe confirmation unexpectedly accepted" >&2
  exit 1
fi
grep -Fxq 'must-survive' "$DATA_DIR/config.yaml"
[[ ! -e "$BACKUP_DATA_DIR" ]]

grep -Fq 'WIPE_DATA="${WIPE_DATA:-0}"' "$SCRIPT"
grep -Fq 'if [[ "$FULL_RESET" == "true" ]]; then WIPE_DATA=1; fi' "$SCRIPT"
grep -Fq 'confirm_data_wipe || die' "$SCRIPT"
grep -Fq 'prepare_agent_data_dir || deployment_failed' "$SCRIPT"
grep -Fq '普通安装 / 更新：保留现有 Agent 数据、目录权限和主控绑定配置。' "$SCRIPT"
grep -Fq 'if [[ ! -d "$DATA_DIR" ]]; then install -d -m 0700 "$DATA_DIR"' "$SCRIPT"
echo "Agent normal-update data preservation and explicit full-reset tests passed"
