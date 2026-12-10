#!/usr/bin/env bash
set -euo pipefail

python3 - <<'PY'
from pathlib import Path

entry = Path("docs/DEPLOYMENT_GUIDE_CN.md").read_text(encoding="utf-8")
runbook = Path("docs/INSTALL_DEPLOY_RUNBOOK_CN.md").read_text(encoding="utf-8")
installer = Path("scripts/deploy-agent.sh").read_text(encoding="utf-8")

assert "INSTALL_DEPLOY_RUNBOOK_CN.md" in entry, "deployment entry page must link to the canonical runbook"
assert "scripts/deploy-agent.sh" in runbook, "canonical runbook must identify the deployment script"
section = runbook.split("## 5. 升级、备份与失败处理", 1)[1].split("## 6. 发布与镜像来源", 1)[0]
required_docs = [
    "/usr/local/sbin/s5m-agent-deploy",
    "FULL_RESET",
    "立即停止部署流程",
    "/opt/s5m-agent/data",
    "候选容器",
    "数据备份",
    "不自动恢复旧容器",
]
for value in required_docs:
    assert value in section, f"missing fail-stop deployment documentation: {value}"

required_impl = [
    "resolve_image_id()",
    "s5m_validate_image_identity",
    'BACKUP_DATA_DIR="${DATA_DIR}.backup.',
    "部署已停止，不会自动恢复旧容器或旧配置。",
    'docker logs --tail 100 "$CONTAINER_NAME"',
    'docker rm "$CONTAINER_NAME"',
    "healthy",
    "docker rm",
]
for value in required_impl:
    assert value in installer, f"deployment script is missing fail-stop safeguard: {value}"

for forbidden in ("restore_previous()", "rollback_on_exit()", "ROLLBACK_ARMED=", "BACKUP_NAME="):
    assert forbidden not in installer, f"automatic rollback implementation remains: {forbidden}"

print("Canonical Agent upgrade/fail-stop documentation matches deployment safeguards.")
PY
