# Agent 部署与运行边界

`Tony855/S5M-Master` 是 Agent 的唯一开发、CI 和镜像发布源。`agent/` 是执行平面；`server/` 是主控平面。两者保持独立构建、独立镜像身份。

## 部署入口

- `scripts/deploy-agent.sh`：非交互式一键部署/更新。
- `scripts/deploy-s5m-agent.sh`：交互式管理和生命周期操作。
- `scripts/lib/agent-image-export.sh`：导出当前容器实际使用的镜像。

## 镜像

- 标准版：`ghcr.io/tony855/s5m-agent`。
- RouterOS 版：`ghcr.io/tony855/s5m-agent-routeros`。
- 手动工作流：`.github/workflows/s5m-agent-image.yml`。
- 支持 AMD64/ARM64；Agent 镜像使用 S5M-Master OCI source/revision 身份，不复用 Server 镜像。

## 数据与生命周期

- 默认数据目录：`/opt/s5m-agent/data`。
- 普通升级保留现有数据、主控绑定状态和目录权限。
- 完整重装必须显式确认；旧数据备份保留供人工检查。
- 部署前验证镜像 OCI source/revision，并在替换现有容器前解析不可变镜像 ID。
- Agent 保留 Mihomo、TUN、GeoIP MMDB 和现有健康检查；不包含 SmartDNS runtime 或 SmartDNS 镜像分支。

独立脚本默认跟随 `S5M-Master/main`：每次启动先通过 GitHub API 解析 `main` 当前完整 commit SHA，再从该 SHA 获取所有辅助文件，确保单次运行内版本一致。可通过 `S5M_SCRIPT_REF` 显式覆盖为完整 commit SHA 或正式 `vX.Y.Z` tag。所有下载的 Shell/Python/systemd 辅助资产均从同一完整 commit SHA 获取。每个文件先通过 GitHub Contents API 读取该提交对应的 Git Blob SHA，再对下载内容计算 Git Blob SHA-1 并比对；随后执行适用的语法和入口检查。API 异常、文件缺失、下载中断或哈希不匹配均 fail-closed，立即停止，不加载辅助文件、不继续部署。


## Docker Compose 安全边界

`agent/docker-compose.yml` 是独立的容器启动方式，不会自动安装或启用 Linux Docker Host isolation controller，也不会生成 `linux-docker-host` evidence。其默认注册端口仅绑定 `127.0.0.1`。除非管理员已独立配置并验证 Host 防火墙的 IPv4/IPv6 INPUT、Docker DNAT/FORWARD 和 userland-proxy 路径，否则不得将 `WEB_BIND_IP` 改为公网或 LAN 地址。

需要由 S5M 自动管理 Host publication guard、Docker events reconcile、启动前保护和独立 Host evidence 时，应使用 `scripts/deploy-agent.sh` 或 `scripts/deploy-s5m-agent.sh`。Compose 部署不得被报告为已通过 Linux Host isolation 验收。RouterOS 镜像继续使用独立路径，不适用 Linux Host controller。
