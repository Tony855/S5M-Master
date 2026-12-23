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

assert 'INSTALL_DEPLOY_RUNBOOK_CN.md' in entry
assert 'Tony855/S5M-Master' in entry and 's5m-agent-image.yml' in entry
assert 'Tony855/S5M-Master' in runbook and 'scripts/deploy-agent.sh' in runbook
assert '两个部署入口默认跟随 `S5M-Master/main`' in runbook
assert 'S5M-Master' in reference
assert 'S5M_SCRIPT_REF:-main' in one_shot + manager
assert 'api.github.com/repos/Tony855/S5M-Master/commits/${SCRIPT_REF}' in one_shot + manager
assert 'e673fa33440fd27554b168ecdef24f7ba4fe11f6' not in one_shot + manager
assert 'verify_git_blob()' in one_shot + manager
assert 's5m_fetch_verified_asset()' in one_shot + manager
assert '/contents/${relative}?ref=${S5M_SCRIPT_REF}' in one_shot + manager
assert '已解析源码引用为不可变提交' in one_shot + manager
assert 'expected_git_blob()' not in Path('scripts/lib/s5m-agent-host-isolation-runtime.sh').read_text(encoding='utf-8')
assert 'S5M-Agent-SmartDNS' not in runbook + reference + entry
assert 'scripts/host-ingress' not in runbook + reference

for script in (one_shot, manager):
    assert 'S5M-Agent-SmartDNS' not in script
    assert 'https://github.com/Tony855/S5M-Master' in script
    assert 's5m-agent-ingress' not in script
    assert '6055' not in script and '6053' not in script
assert 'ghcr.io/tony855/s5m-agent' in one_shot
assert 'ghcr.io/tony855/s5m-agent-routeros' in manager
assert 's5m_export_agent_image' in manager and 's5m-agent-routeros' in helper
print('Canonical Agent deployment ownership and documentation verified.')
PY
for script in scripts/deploy-agent.sh scripts/deploy-s5m-agent.sh scripts/lib/agent-image-export.sh; do bash -n "$script"; done
