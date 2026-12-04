#!/usr/bin/env bash
set -euo pipefail

python3 - <<'PY'
from pathlib import Path

entry = Path("docs/DEPLOYMENT_GUIDE_CN.md").read_text(encoding="utf-8")
runbook = Path("docs/INSTALL_DEPLOY_RUNBOOK_CN.md").read_text(encoding="utf-8")
installer = Path("scripts/deploy-agent.sh").read_text(encoding="utf-8")

assert "INSTALL_DEPLOY_RUNBOOK_CN.md" in entry, "deployment entry page must link to the canonical runbook"
assert "scripts/deploy-agent.sh" in runbook, "canonical runbook must identify the deployment script"
section = runbook.split("## 5. 升级、备份与回滚", 1)[1].split("## 6. 发布与镜像来源", 1)[0]
required_docs = [
    "/usr/local/sbin/s5m-agent-deploy",
    "不要先删除现有容器",
    "启动/健康检查失败",
    "/opt/s5m-agent/data",
    "容器回滚不等于回滚共享",
    "记录镜像 tag、Image ID 和数据备份",
]
for value in required_docs:
    assert value in section, f"missing safe-upgrade documentation: {value}"

required_impl = [
    "resolve_image_id()",
    "s5m_validate_image_identity",
    "BACKUP_NAME=",
    "restore_previous()",
    "rollback_on_exit()",
    'docker rename "$CONTAINER_NAME" "$BACKUP_NAME"',
    'docker rename "$BACKUP_NAME" "$CONTAINER_NAME"',
    'docker start "$CONTAINER_NAME"',
    "healthy",
    "docker rm",
]
for value in required_impl:
    assert value in installer, f"deployment script is missing documented rollback safeguard: {value}"

print("Canonical Agent upgrade/rollback documentation matches deployment script safeguards.")
PY
