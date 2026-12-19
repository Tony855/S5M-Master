# Agent 发布与镜像维护说明

S5M-Master 只维护 Controller，不构建、发布或托管 Agent 镜像，也不负责 Agent 的版本资产清单。

Agent 的镜像构建、版本发布、GHCR 策略、Release 附件和部署说明，统一以独立仓库 **Tony855/S5M-Agent-SmartDNS** 的当前工作流和文档为准：

- [Agent GitHub Actions](https://github.com/Tony855/S5M-Agent-SmartDNS/actions)
- [Agent Releases](https://github.com/Tony855/S5M-Agent-SmartDNS/releases)
- [Agent 文档](https://github.com/Tony855/S5M-Agent-SmartDNS/tree/main/docs)

本仓库不再维护历史 SmartDNS / no-SmartDNS 镜像名称、Agent 发布工作流名称或旧版 GHCR 地址。不要根据历史归档名称推断当前可用镜像或版本。

Master 与 Agent 的接口兼容性以本仓库的 [Agent API Contract](AGENT_API_CONTRACT.md) 和 [Apply Protocol V2](AGENT-APPLY-PROTOCOL-V2.md) 为准。
