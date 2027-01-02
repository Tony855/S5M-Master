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

## RouterOS TUN runtime contract

The RouterOS image uses Mihomo Meta gVisor TUN as its managed packet ingress:

- `tun.enable: true`, device `mihomo-tun`, stack `gvisor`.
- `auto-route`, `auto-redirect`, `auto-detect-interface` and `strict-route` are forced to `false`; Mihomo must not modify container/host routing automatically.
- RouterOS Agent reports `tun_supported=true` only for this managed TUN capability. The server applies the same fixed TUN contract to each delivered RouterOS config; user-provided route automation and DNS hijack keys are removed.
- TUN startup is not proof of end-to-end transparent forwarding. LAN TCP/UDP, DNS, return-path, IPv6, and fail-closed behavior remain separate acceptance gates. No LAN-wide RouterOS route/firewall takeover is enabled by this image change.
- The dev-image workflow runs Agent Go tests, focused Server runtime-capability tests, `go vet`, shell syntax checks, and the image publication contract on every relevant dev push. Manual candidate publication additionally runs an AMD64 RouterOS container smoke test with only `/dev/net/tun` and `NET_ADMIN` (no privileged mode); the test verifies Mihomo gVisor TUN startup and interface cleanup before the `dev` aliases can move. ARM64 is build/manifest-validated; this hosted runtime smoke test is AMD64-only.

## Build/release status

正式版 Agent 镜像使用手动发布工作流（`.github/workflows/s5m-agent-image.yml`），只允许从 main 发布用户指定的正式版本，并负责不可变版本标签、`latest` 与四份离线归档。正式发布不会自动更新 `stable`；先验证 Standard 和 RouterOS 两个候选多架构 manifest，再提升版本标签并更新 `latest`；GitHub Release 必须等待镜像晋级和四份离线归档全部验证通过。GHCR 候选推送采用有界重试，并串行执行两个镜像变体的暂存，避免并发 Registry 上传互相干扰。PR 验证只构建、不推送。

稳定版标签由独立手动工作流（`.github/workflows/s5m-agent-stable.yml`）管理：从 main 手动运行并明确输入已发布的 `X.Y.Z` / `vX.Y.Z` 版本。工作流只读取并验证该版本的 Standard 与 RouterOS 双架构 manifest，全部通过后才将两个镜像的 `stable` 指向所选版本；不会重新构建、覆盖版本标签或移动 `latest`。因此稳定版不会随普通正式版本发布自动变化。

开发版 Agent 镜像使用独立手动工作流（`.github/workflows/s5m-agent-dev-image.yml`）：从 main 手动启动，自动检出 dev 分支，读取最近一次 S5M-Agent 正式 Release 版本作为基础版本，并生成 `X.Y.Z-dev.RUN_NUMBER.RUN_ATTEMPT-SHORT_SHA` 不可变标签。标准版和 RouterOS 版均构建 AMD64/ARM64；两种镜像的候选 manifest 全部成功后，才提升不可变版本标签和可移动的 `dev` 标签。发布前再次确认 dev 分支没有前进，避免旧构建覆盖新版本。该工作流不因普通 push 自动发布、不创建 GitHub Release、不修改正式版标签或 `latest`。

`Tony855/S5M-Agent-SmartDNS` 保留为历史仓库，不删除、不再作为 canonical 开发或发布来源。
