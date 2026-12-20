# S5M 部署指南

本页是部署入口。完整步骤请查看[《S5M 安装与部署运行手册》](INSTALL_DEPLOY_RUNBOOK_CN.md)。

Agent 执行平面的部署脚本、镜像身份校验及镜像构建工作流均由 `Tony855/S5M-Master` 维护：

- 一键部署：`scripts/deploy-agent.sh`
- 交互式管理：`scripts/deploy-s5m-agent.sh`
- 镜像导出辅助库：`scripts/lib/agent-image-export.sh`
- 手动构建工作流：`.github/workflows/s5m-agent-image.yml`

Agent 标准版与 RouterOS 版镜像独立于 S5M-Server 镜像构建。部署时保留现有 Agent 数据目录；只有明确执行完整重装并完成确认才会清空数据。

涉及 RouterOS 设备架构、镜像导入和网络配置，请查看[RouterOS 原生容器部署说明](ROUTEROS_NATIVE_AGENT_CN.md)。

本页所属仓库：`Tony855/S5M-Master`。
