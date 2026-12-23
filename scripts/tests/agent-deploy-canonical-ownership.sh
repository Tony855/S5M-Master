#!/usr/bin/env bash
set -Eeuo pipefail
python3 - <<'PY'
from pathlib import Path
entry = Path('docs/DEPLOYMENT_GUIDE_CN.md').read_text(encoding='utf-8')
runbook = Path('docs/INSTALL_DEPLOY_RUNBOOK_CN.md').read_text(encoding='utf-8')
reference = Path('docs/AGENT-DEPLOYMENT.md').read_text(encoding='utf-8')
one_shot = Path('scripts/deploy-agent.sh').read_text(encoding='utf-8')
manager = Path('scripts/deploy-s5m-agent.sh').read_text(encoding='utf-8')
helper = Path('scripts/lib/agent-image-export.sh').read_text(encoding='utf-8')
runtime = Path('scripts/lib/s5m-agent-host-isolation-runtime.sh').read_text(encoding='utf-8')
assert 'INSTALL_DEPLOY_RUNBOOK_CN.md' in entry
assert 'Tony855/S5M-Master' in entry and 's5m-agent-image.yml' in entry
assert 'Tony855/S5M-Master' in runbook and 'scripts/deploy-agent.sh' in runbook
assert '默认跟随' in runbook and '`S5M-Master/main`' in runbook
assert 'Tony855/S5M-Master' in reference and 'scripts/deploy-s5m-agent.sh' in reference
assert 'S5M-Agent-SmartDNS' not in runbook + reference + entry
assert 'scripts/host-ingress' not in runbook + reference
assert 'S5M-Agent-SmartDNS' not in one_shot + manager
assert 'https://github.com/Tony855/S5M-Master' in one_shot and 'https://github.com/Tony855/S5M-Master' in manager
assert 'S5M_SCRIPT_REF:-main' in one_shot + manager
assert 'api.github.com/repos/Tony855/S5M-Master/commits/${SCRIPT_REF}' in one_shot + manager
assert '已解析源码引用为不可变提交' in one_shot + manager
assert 'verify_git_blob()' in one_shot + manager
assert 's5m_fetch_verified_asset()' in one_shot + manager
assert 'e673fa33440fd27554b168ecdef24f7ba4fe11f6' not in manager
assert 'S5M_SCRIPT_REF:-main' in runtime
assert 's5m_fetch_verified_asset' in runtime
assert 'expected_git_blob' not in runtime
assert 'bash -n' in one_shot + manager
assert 'mv -f -- "${runtime_tmp}" "${HOST_ISOLATION_RUNTIME}"' in one_shot + manager
assert 'mv -f -- "${HELPER_TMP}" "${HELPER_FILE}"' in manager
assert 'command -v python3' in one_shot + manager
assert '必须是普通文件且不能经过符号链接' in one_shot
assert '/commits/main' not in one_shot + manager
assert 'commits/${SCRIPT_REF}' in one_shot + manager
assert 's5m-agent-ingress' not in one_shot + manager
assert '_INGRESS' not in manager
assert 'DNS ingress' not in manager and 'ingress provisioning' not in manager
assert '6055' not in one_shot + manager and '6053' not in one_shot + manager
assert 'LEGACY_CONFIG_FILE' in one_shot
assert 's5m-agent-(smartdns|no-smartdns)' in one_shot and 's5m-agent-(smartdns|no-smartdns)' in manager
assert 'ghcr.io/tony855/s5m-agent-routeros' in manager and 's5m-agent-routeros' in helper
assert 's5m_export_agent_image' in manager
assert 'smartdns' not in helper.lower()
print('Canonical Agent deployment ownership and compatibility migration verified.')
PY
for script in scripts/deploy-agent.sh scripts/deploy-s5m-agent.sh scripts/lib/agent-image-export.sh; do bash -n "$script"; done
