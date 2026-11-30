#!/usr/bin/env bash
set -Eeuo pipefail

APP="S5M-Server"
UNIT="s5m-server"
ROOT="$(cd "$(dirname "$0")/.." && pwd)"


# Ordered phases share one strict-mode shell so state, traps, and rollback handlers persist.
for phase in \
  01-bootstrap.sh \
  02-dependencies.sh \
  03-mihomo.sh \
  04-snapshot-rollback.sh \
  05-configure.sh \
  06-build-deploy.sh \
  07-verify-https.sh; do
  phase_file="$ROOT/scripts/installer/$phase"
  [[ -r "$phase_file" ]] || { echo "❌ 缺少安装阶段文件：$phase_file" >&2; exit 1; }
  # shellcheck source=/dev/null
  source "$phase_file"
done
