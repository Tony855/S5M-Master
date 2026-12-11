#!/usr/bin/env bash
set -euo pipefail
python3 - <<'PY'
from pathlib import Path

entry = Path("docs/DEPLOYMENT_GUIDE_CN.md").read_text(encoding="utf-8")
runbook = Path("docs/INSTALL_DEPLOY_RUNBOOK_CN.md").read_text(encoding="utf-8")
reference = Path("docs/AGENT-DEPLOYMENT.md").read_text(encoding="utf-8")
online = Path("scripts/deploy-agent.sh").read_text(encoding="utf-8")
manager = Path("scripts/deploy-s5m-agent.sh").read_text(encoding="utf-8")

assert "INSTALL_DEPLOY_RUNBOOK_CN.md" in entry
assert "Tony855/S5M-Agent-SmartDNS" in runbook
assert "Agent canonical repository" in runbook
assert "Tony855/S5M-Agent-SmartDNS" in reference
assert "https://github.com/Tony855/S5M-Agent-SmartDNS/tree/main/scripts/host-ingress" in reference
assert not Path("scripts/host-ingress").exists()
assert not Path("scripts/lab/smartdns-dns-ingress").exists()
for script, ref_var, remote_path in (
    (online, "S5M_AGENT_SCRIPT_REF", "scripts/deploy-agent.sh"),
    (manager, "S5M_SCRIPT_REF", "scripts/deploy-s5m-agent.sh"),
):
    assert ref_var in script
    assert "https://raw.githubusercontent.com/Tony855/S5M-Agent-SmartDNS/" in script
    assert remote_path in script
    assert "bash -n" in script
    assert "curl --fail --location --silent --show-error --proto '=https' --tlsv1.2" in script
    assert "bash \"$TMP\" \"$@\"" in script
    assert "mktemp" in script and "trap 'rm -f -- \"$TMP\"' EXIT" in script

for forbidden in ("restore_previous", "rollback_on_exit", "docker run", "s5m_validate_image_identity"):
    assert forbidden not in online
    assert forbidden not in manager

print("Master Agent compatibility wrappers and canonical ownership docs passed.")
PY
