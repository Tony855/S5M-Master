# RouterOS Agent 部署说明

RouterOS Agent 镜像、导入脚本、支持架构和容器网络适配均由本仓库维护。

- 构建定义：[`agent/Dockerfile.routeros`](../agent/Dockerfile.routeros)
- 镜像构建工作流：[`s5m-agent-image.yml`](../.github/workflows/s5m-agent-image.yml)
- 通用部署与镜像边界：[`Agent 部署说明`](AGENT-DEPLOYMENT.md)
- 构建矩阵：[`Agent 构建矩阵`](S5M_AGENT_BUILD_MATRIX_CN.md)

当前 RouterOS 目标为 Mihomo-only Agent，不包含 SmartDNS 服务、镜像变体或 SmartDNS ingress 管理。完整的中文安装、升级、备份和故障恢复步骤见 [RouterOS Agent 安装部署手册](ROUTEROS_AGENT_INSTALL_CN.md)。现有容器一键升级脚本见 [update-s5m-agent-2.0.1.rsc](../scripts/routeros/update-s5m-agent-2.0.1.rsc)。本页不再跳转到历史独立仓库。
