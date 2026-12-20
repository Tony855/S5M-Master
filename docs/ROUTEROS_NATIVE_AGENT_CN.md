# RouterOS Agent 部署说明

RouterOS Agent 镜像、导入脚本、支持架构和容器网络适配均由本仓库维护。

- 构建定义：[`agent/Dockerfile.routeros`](../agent/Dockerfile.routeros)
- 镜像构建工作流：[`s5m-agent-image.yml`](../.github/workflows/s5m-agent-image.yml)
- 通用部署与镜像边界：[`Agent 部署说明`](AGENT-DEPLOYMENT.md)
- 构建矩阵：[`Agent 构建矩阵`](S5M_AGENT_BUILD_MATRIX_CN.md)

当前 RouterOS 目标为 Mihomo-only Agent，不包含 SmartDNS 服务、镜像变体或 SmartDNS ingress 管理。实际安装步骤以仓库内当前 RouterOS 脚本和对应版本说明为准；本页不再跳转到历史独立仓库。
