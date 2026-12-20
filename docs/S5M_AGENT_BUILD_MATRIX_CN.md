# S5M-Agent 镜像构建矩阵

Agent 源码与构建上下文统一位于本仓库 `agent/`；不再以
`Tony855/S5M-Agent-SmartDNS` 作为独立开发或构建来源。

| Target | Dockerfile | Runtime |
|---|---|---|
| Linux AMD64 / ARM64 | `agent/Dockerfile` | Agent + Mihomo |
| RouterOS target | `agent/Dockerfile.routeros` | Agent + Mihomo，RouterOS 专用配置 |

## Runtime boundary

- Agent 是 Mihomo-only 执行面，不包含 SmartDNS 二进制、服务、配置或 per-client ingress runtime。
- 两个镜像都使用 Mihomo-only Agent Go package；不存在 SmartDNS/no-SmartDNS build switch。
- 旧数据卷升级保留一次性 Mihomo YAML 迁移，清除历史本地 DNS 监听和路由规则；旧 SmartDNS 数据文件不由迁移脚本删除。
- Bootstrap DNS 与 Mihomo DNS 属于 Agent/Mihomo 原生配置，不是独立 SmartDNS 服务。

## Build/release status

Agent 镜像构建工作流已恢复为手动工作流（`.github/workflows/s5m-agent-image.yml`），支持标准版和 RouterOS 版 AMD64/ARM64 构建。`publish` 默认关闭；本次迁移及清理没有执行镜像构建、GHCR 推送或 GitHub Release。任何实际发布仍须由操作者显式启用 publish。

`Tony855/S5M-Agent-SmartDNS` 保留为历史仓库，不删除、不再作为 canonical 开发或发布来源。
