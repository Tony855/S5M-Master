#!/usr/bin/env bash
# Regression contract for fail-stop offline deployment.
set -euo pipefail
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
DEPLOY_SCRIPT="$(cd "$SCRIPT_DIR/.." && pwd)/s5m-deploy.sh"

require() {
  grep -Fq -- "$1" "$DEPLOY_SCRIPT" || {
    echo "missing fail-stop deployment contract: $1" >&2
    exit 1
  }
}
reject() {
  if grep -Eiq -- "$1" "$DEPLOY_SCRIPT"; then
    echo "forbidden automatic recovery path remains: $1" >&2
    exit 1
  fi
}
require 'docker stop "$CONTAINER"'
require 'docker rm "$CONTAINER"'
require '保留候选容器/日志用于诊断，不恢复旧容器'
reject 'rollback|restore_previous|BACKUP_NAME|HAD_OLD|DEPLOY_OK|docker rename'
echo "offline deployment fail-stop contract passed"
