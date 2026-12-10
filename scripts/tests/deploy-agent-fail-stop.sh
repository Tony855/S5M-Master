#!/usr/bin/env bash
set -euo pipefail
ROOT="$(git rev-parse --show-toplevel)"
DEPLOY="$ROOT/scripts/deploy-agent.sh"
grep -Fq '部署已停止，不会自动恢复旧容器或旧配置。' "$DEPLOY"
grep -Fq 'docker logs --tail 100 "$CONTAINER_NAME"' "$DEPLOY"
grep -Fq 'BACKUP_DATA_DIR="${DATA_DIR}.backup.' "$DEPLOY"
grep -Fq 'docker rm "$CONTAINER_NAME"' "$DEPLOY"
if grep -Eq 'restore_previous|ROLLBACK_ARMED|BACKUP_NAME|rollback_on_exit|restore_data_dir|rollback_recreate|docker start "\$name"' "$DEPLOY"; then
  echo "automatic deployment rollback path remains" >&2
  exit 1
fi
echo "Master Agent deployment fail-stop contract passed"
