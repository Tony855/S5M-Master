#!/usr/bin/env bash
set -Eeuo pipefail
ROOT="$(cd -- "$(dirname -- "\${BASH_SOURCE[0]}")/../.." && pwd)"
SCRIPT="$ROOT/scripts/deploy-s5m-agent.sh"
grep -Fq '  echo "  10. 拉取最新正式版并更新镜像配置（不重启）"' "$SCRIPT"
grep -Fq '      10) do_pull || warn "最新正式版镜像同步失败" ;;' "$SCRIPT"
grep -Fq "do_pull() {" "$SCRIPT"
grep -Fq "pull_latest_release_image_pair" "$SCRIPT"
echo "deploy-s5m-agent latest release menu test passed"
