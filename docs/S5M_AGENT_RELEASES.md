# Agent 发布与镜像维护说明

Agent 源码和 Docker 构建上下文统一由 `Tony855/S5M-Master/agent` 维护。
`Tony855/S5M-Agent-SmartDNS` 仅保留为历史仓库，不再是独立开发、CI 或 canonical release 来源；不删除或归档该仓库。

当前镜像目标：
- Linux AMD64 / ARM64：`agent/Dockerfile`
- RouterOS target：`agent/Dockerfile.routeros`

Agent runtime 只包含 Agent + Mihomo。SmartDNS/no-SmartDNS 镜像变体、服务入口和运行时均已退出目标架构。旧数据卷只保留必要的 Mihomo 配置迁移，不会启动或管理旧 SmartDNS 服务。

## 发布状态

PR #440 当前仍为 Draft。本次清理不构建镜像、不推送 GHCR、不创建 GitHub Release，也不部署生产环境。
Agent 手动构建/发布入口应在运行时清理、旧数据卷兼容性和 CI 验证完成后单独启用；未启用前不得把本仓库文档或历史 GHCR tag 当作已发布版本依据。

协议兼容性以本仓库的 [Agent API Contract](AGENT_API_CONTRACT.md) 和
[Apply Protocol V2](AGENT-APPLY-PROTOCOL-V2.md) 为准。
