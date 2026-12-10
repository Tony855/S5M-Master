#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../.." && pwd)"
DEPLOY="$ROOT/scripts/deploy-s5m-agent.sh"
IMAGE_TEST="$ROOT/scripts/tests/deploy-s5m-agent-image-selection.sh"

bash -n "$DEPLOY"
bash -n "$IMAGE_TEST"

if grep -Eq 'restore_previous_container|restore_wiped_data|rollback_recreate|validate_wipe_archive|docker rename|docker start' "$DEPLOY"; then
  echo "automatic Agent manager rollback path remains" >&2
  grep -nE 'restore_previous_container|restore_wiped_data|rollback_recreate|validate_wipe_archive|docker rename|docker start' "$DEPLOY" >&2 || true
  exit 1
fi

grep -Fq 'stop_container_checked "${CONTAINER_NAME}"' "$DEPLOY"
grep -Fq 'docker rm "${CONTAINER_NAME}"' "$DEPLOY"
grep -Fq 'docker run -d' "$DEPLOY"
grep -Fq '候选容器启动命令失败；保留现场，不恢复旧容器' "$DEPLOY"
grep -Fq '候选容器健康检查未通过；保留容器和日志，不恢复旧容器' "$DEPLOY"
grep -Fq 'per-client ingress provisioning 未完成；保留候选容器和诊断现场，不恢复旧容器' "$DEPLOY"
grep -Fq 'docker logs --tail=100 "${CONTAINER_NAME}"' "$DEPLOY"

grep -Fq 'mktemp --suffix=.tar.gz "${DATA_DIR}.backup.' "$DEPLOY"
grep -Fq 'chmod 0600 -- "${wipe_backup_path}"' "$DEPLOY"
grep -Fq 'tar -tzf "${wipe_backup_path}"' "$DEPLOY"
grep -Fq '数据备份已验证并永久保留' "$DEPLOY"
if grep -Eq 'tar .* -xzf|tar .*--extract|rm -f -- "${wipe_backup_path}"' "$DEPLOY"; then
  echo "automatic archive extraction/deletion remains in Agent manager" >&2
  exit 1
fi

grep -Fq 'confirm_data_wipe' "$DEPLOY"
grep -Fq 'FULL_RESET="${FULL_RESET:-false}"' "$DEPLOY"
grep -Fq 'WIPE_DATA="${WIPE_DATA:-false}"' "$DEPLOY"

echo "Agent manager fail-stop contract passed"
