#!/usr/bin/env bash
set -Eeuo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
FINALIZE="$ROOT/scripts/server-installer/50-finalize.sh"
TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT

bash -n "$FINALIZE"
python3 - "$FINALIZE" <<'PY'
from pathlib import Path
import sys
Path(sys.argv[1]).read_text(encoding="utf-8")
PY

# Strict nounset with optional summary variables absent must still close cleanly.
output="$(
  bash -Eeuo pipefail -c '
    unset UNIT PORT INSTALL_TMP_DIR S5M_DOMAIN
    s5m_journal_set_phase() { [[ "$1" == verifying ]]; }
    s5m_journal_set_status() { [[ "$1" == committed ]]; }
    ROLLBACK_READY=1
    source "$1"
    [[ "$ROLLBACK_READY" == 0 ]]
  ' _ "$FINALIZE"
)"
grep -Fq 'S5M-Server 安装成功' <<<"$output"
grep -Fq '服务: s5m-server（端口 unknown）' <<<"$output"
grep -Fq '管理员凭据: /root/S5M-Server-credentials.txt（权限 0600）' <<<"$output"
grep -Fq '健康: 安装阶段已通过健康检查' <<<"$output"

# Full context must preserve the actual service, port, health payload and HTTPS domain.
printf '{"status":"ok"}\n' >"$TMP/server-health.json"
output="$(
  UNIT=custom-s5m PORT=8443 INSTALL_TMP_DIR="$TMP" S5M_DOMAIN=bind.example.test \
    bash -Eeuo pipefail -c 's5m_journal_set_phase() { [[ "$1" == verifying ]]; }; s5m_journal_set_status() { [[ "$1" == committed ]]; }; source "$1"' _ "$FINALIZE"
)"
grep -Fq '服务: custom-s5m（端口 8443）' <<<"$output"
grep -Fq '{"status":"ok"}' <<<"$output"
grep -Fq 'HTTPS: https://bind.example.test' <<<"$output"

echo "Server installer finalize nounset regression tests passed."
