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

正式版 Agent 镜像继续使用手动发布工作流（`.github/workflows/s5m-agent-image.yml`），只允许从 main 发布正式版本，并负责正式版本标签、`stable`、`latest` 与离线归档。正式发布先验证 Standard 和 RouterOS 两个候选多架构 manifest，再提升版本标签并更新 `stable` / `latest`；GitHub Release 必须等待镜像晋级和四份离线归档全部验证通过。GHCR 候选推送采用有界重试，并串行执行两个镜像变体的暂存，避免并发 Registry 上传互相干扰。PR 验证只构建、不推送。

开发版 Agent 镜像使用独立手动工作流（`.github/workflows/s5m-agent-dev-image.yml`）：从 main 手动启动，自动检出 dev 分支，读取最近一次 S5M-Agent 正式 Release 版本作为基础版本，并生成 `X.Y.Z-dev.RUN_NUMBER.RUN_ATTEMPT-SHORT_SHA` 不可变标签。标准版和 RouterOS 版均构建 AMD64/ARM64；两种镜像的候选 manifest 全部成功后，才提升不可变版本标签和可移动的 `dev` 标签。发布前再次确认 dev 分支没有前进，避免旧构建覆盖新版本。该工作流不因普通 push 自动发布、不创建 GitHub Release、不修改正式版标签或 `latest`。

`Tony855/S5M-Agent-SmartDNS` 保留为历史仓库，不删除、不再作为 canonical 开发或发布来源。
