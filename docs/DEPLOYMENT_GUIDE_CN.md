# S5M 部署指南

本页已收敛为入口页。完整且与当前安装器/部署脚本同步的步骤请查看：

**[《S5M 安装与部署运行手册》](INSTALL_DEPLOY_RUNBOOK_CN.md)**

涉及 RouterOS 的设备架构、镜像导入和网络配置，请继续查看 [RouterOS 原生容器部署说明](ROUTEROS_NATIVE_AGENT_CN.md)。Agent 部署参数与生命周期以 Agent canonical repository 的[规范手册](https://github.com/Tony855/S5M-Agent-SmartDNS/blob/main/docs/AGENT-DEPLOYMENT.md)为准。

> Agent 部署脚本的唯一实现位于 `Tony855/S5M-Agent-SmartDNS`。本仓库的 `scripts/deploy-agent.sh` 和 `scripts/deploy-s5m-agent.sh` 仅为兼容下载入口，不包含 Agent 部署逻辑；生产使用时请固定到已验证的 Agent commit SHA 或 tag。

本页所属仓库：`Tony855/S5M-Master`。
