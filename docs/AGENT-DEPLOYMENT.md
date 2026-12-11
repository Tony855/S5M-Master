# Agent 部署文档归属

Agent 部署逻辑、镜像选择、OCI 身份校验、数据目录安全、宿主机 ingress 部署协同和 fail-stop 生命周期均由 **Tony855/S5M-Agent-SmartDNS** 唯一维护。

本文件保留为 Master 仓库的迁移入口，不复制 Agent 脚本参数或运行步骤：

- [Agent 安装与部署运行手册](https://github.com/Tony855/S5M-Agent-SmartDNS/blob/main/docs/INSTALL_DEPLOY_RUNBOOK_CN.md)
- [Agent 部署参数与安全约束](https://github.com/Tony855/S5M-Agent-SmartDNS/blob/main/docs/AGENT-DEPLOYMENT.md)
- [Agent 部署生命周期](https://github.com/Tony855/S5M-Agent-SmartDNS/blob/main/s5m-agent/docs/DEPLOYMENT-LIFECYCLE.md)
- [Agent Host ingress controller 与 DNS ingress 实验](https://github.com/Tony855/S5M-Agent-SmartDNS/tree/main/scripts/host-ingress)；Master 不再保留其运行时代码、测试或实验工具副本。

兼容入口 `scripts/deploy-agent.sh` 与 `scripts/deploy-s5m-agent.sh` 仅下载并执行 Agent 仓库中的 canonical 实现。生产使用时必须通过 `S5M_AGENT_SCRIPT_REF` 或 `S5M_SCRIPT_REF` 固定到已验证的 Agent commit SHA 或 tag；默认 main 仅供开发和临时验证。

Master 不再拥有 Agent 部署业务逻辑、Agent 镜像身份校验副本或 Agent 部署回归测试副本。Master 仅维护控制平面安装、服务和数据库运维。
