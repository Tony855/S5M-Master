# Agent 部署与运行边界

`Tony855/S5M-Master` 是 Agent 的唯一开发、CI 和镜像发布源。 `agent/` 是执行平面；`server/` 是主控平面。两者保持独立构建、独立镜像身份。

## 部署入口

- `scripts/deploy-agent.sh`：非交互式一键部署/更新。
- `scripts/deploy-s5m-agent.sh`：交互式管理和生命周期操作。
- `scripts/lib/agent-image-export.sh`：导出当前容器实际使用的镜像。

## 镜像

- 标准版：`ghcr.io/tony855/s5m-agent`。
- RouterOS 版：`ghcr.io/tony855/s5m-agent-routeros`。
- 正式版本构建与发布工作流：`.github/workflows/s5m-agent-image.yml`。从 GitHub Actions 的 workflow_dispatch 在 `main` 分支手动启动，输入正式语义版本并启用 publish；工作流执行 Agent Go 测试、vet、初始化安全测试、部署/隔离契约测试和 AMD64/ARM64 双架构构建，分阶段推送候选镜像，验证双架构 manifest 与四份离线归档后先创建带校验和的 GitHub Release，再发布不可复用的版本镜像标签并更新 `latest`。发布前检查 Git tag、GitHub Release 和两个 GHCR 版本标签均不存在；晋级后逐个核对候选、版本和 latest 的 manifest digest。多仓库标签更新无法原子提交，失败时会尝试按事先记录的 digest 恢复旧 latest，并输出无法恢复的情况。该流程同时发布标准版和 RouterOS 版，不自动修改 `stable`。PR 阶段只构建验证，不推送公开标签。
- 稳定标签晋级使用独立手动工作流：`.github/workflows/s5m-agent-stable.yml`。仅从 `main` 分支 workflow_dispatch 输入已经正式发布的 `X.Y.Z`/`vX.Y.Z` 版本；工作流先确认对应 GitHub Release 已正式发布且不是草稿/预发布，下载并核验 Release 的四份离线归档及 `SHA256SUMS`，再验证标准版与 RouterOS 版均包含 AMD64/ARM64，记录所选版本与原 stable 的 digest 后更新两个镜像的 `stable` 标签，最后验证 stable digest 与所选版本完全一致。失败时尝试按原 digest 恢复。GHCR 多标签更新并非原子操作；若恢复本身失败，必须依据工作流日志人工核对。稳定标签不随每次正式版本发布自动移动。
- 开发版镜像使用独立手动工作流：`.github/workflows/s5m-agent-dev-image.yml`。该流程只发布 `dev` 标签，不修改 `stable`/`latest`。
- MikroTik RouterOS stable 安装脚本：`scripts/install-s5m-agent-routeros.rsc`；开发版单 VETH 安装脚本：`scripts/install-s5m-agent-routeros-dev.rsc`；静态校验与下载产物工作流：`.github/workflows/s5m-routeros-installer.yml`。脚本支持 x86/AMD64 与 arm64，拒绝 32-bit arm。默认只在 `/file` 中检测到 `name=flash,type=disk` 时选择内置 `flash/`；否则使用设备内置根文件存储，不会自动选择 USB/`disk1`。持久化目录挂载到容器 `/data`。新建的 `s5m-agent` 容器使用 `user="0:0" privileged=no`。RouterOS 7.25.3 实测 `privileged=yes` 会使容器 `euid=32768`，导致 s6-overlay 因 `/run` 非 root 属主而退出；安装器禁止启用该模式。脚本使用 RouterOS 原生命令 `/file add name=... type=directory` 按父目录到子目录顺序自动创建缺失目录，复用已有目录，并在同名路径是普通文件时停止。创建容器前输出可用内存与 RouterOS 可用存储诊断；镜像拉取/解包后最多等待 10 分钟，完成后自动启动并检查 `running` 状态。安装过程使用 RouterOS `:onerror` 事务错误处理；失败时不执行自动备份或资源回滚，不自动停止/删除容器、挂载、NAT、Bridge Port、VETH、网关地址或 Bridge，已创建资源、目录与部分镜像数据均保留供人工检查。仅在全局 `tmpdir` 仍指向本次临时目录时恢复其原值，并释放安装互斥锁。安装前检查精确路由、容器地址及已配置接口网络地址的冲突；这属于保守预检，不等同于覆盖所有可能的 CIDR 重叠检测，仍须确保所选网段不与 LAN/VPN/其他路由域冲突。脚本顶部提供 RouterOS 版本、镜像版本、存储策略（默认 `auto`，也可指定内置磁盘/目录）、容器名称、网桥/VETH 名称及容器网段等可调整变量。镜像版本变量 `imageVersion` 默认 `stable`；可指定 `dev` 测试由独立 dev-image workflow 发布的开发镜像，或指定已发布的数字 `X.Y.Z` 标签。下载 dev 分支安装脚本不会自动选择 dev 镜像，必须显式把变量改为 `dev`；脚本会在安装完成时输出实际镜像引用。
  - RouterOS stable 与 dev 安装器均自动创建或复用所有权标记匹配的 `s5m-agent-Lan`，默认将 `ether1` 以外的所有 Ethernet 接口加入该 LAN Bridge；默认假设 `ether1` 为 WAN。stable 保留独立管理 VETH，并额外创建 LAN VETH；dev 使用单一 LAN VETH。已有同名 Bridge 或 LAN 物理端口若不是安装器拥有的精确资源，安装器会在修改前停止，不会擅自接管或移动。卸载器只删除带有安装器所有权标记的端口，并且仅在 Bridge 已空时删除该 Bridge。
  - RouterOS 实机安装命令、运行状态判定、诊断命令与非破坏性故障处理统一记录在 `docs/ROUTEROS_NATIVE_AGENT_CN.md`；标准命令使用独立下载文件名 `install-s5m-agent-routeros-main.rsc`，先 fetch 再 import。
- 支持 AMD64/ARM64；Agent 镜像使用 S5M-Master OCI source/revision 身份，不复用 Server 镜像。

## 数据与生命周期

- 默认数据目录：`/opt/s5m-agent/data`。
- 普通升级保留现有数据、主控绑定状态和目录权限。
- 完整重装必须显式确认；旧数据备份保留供人工检查。
- 部署前验证镜像 OCI source/revision，并在替换现有容器前解析不可变镜像 ID。
- Agent 保留 Mihomo、TUN、GeoIP MMDB 和现有健康检查；不包含 SmartDNS runtime 或 SmartDNS 镜像分支。

独立脚本默认跟随 `S5M-Master/main`：每次启动先通过 GitHub API 解析 `main` 当前完整 commit SHA，再从该 SHA 获取所有辅助文件，确保单次运行内版本一致。可通过 `S5M_SCRIPT_REF` 显式覆盖为完整 commit SHA 或正式 `vX.Y.Z` tag。所有下载的 Shell/Python/systemd 辅助资产均从同一完整 commit SHA 获取。每个文件先通过 GitHub Contents API 读取该提交对应的 Git Blob SHA，再对下载内容计算 Git Blob SHA-1 并比对；随后执行适用的语法和入口检查。API 异常、文件缺失、下载中断或哈希不匹配均 fail-closed，立即停止，不加载辅助文件、不继续部署。

## Agent Web 公网监听

Agent Web 注册/API 服务在容器内明确监听 `0.0.0.0:80`。Linux 一键部署、交互式管理器和 Compose 默认将容器 80/tcp 发布到宿主机 `0.0.0.0:80`；交互式管理器会把已有配置中的旧默认映射 `127.0.0.1:80:80/tcp` 迁移为 `0.0.0.0:80:80/tcp`，同时保留 Mihomo `7890` 的 loopback 映射。

这会使注册页面/API 在所有 IPv4 宿主机接口上可达。公网部署必须同时配置访问控制：一键部署/交互式管理器继续执行 Linux Docker Host isolation controller 的 pre-start guard、nftables trusted-source 策略和动态 reconcile；Compose 不管理该 Host controller，必须由管理员自行配置防火墙。不要为了让端口可访问而关闭 Host guard 或将可信来源策略放宽为全网。RouterOS 镜像继续使用独立路径。

- RouterOS dev 安装器固定使用 `ghcr.io/tony855/s5m-agent-routeros:dev`，创建或复用安装器所有权标记正确的 `s5m-agent-Lan`，并将除 WAN（默认 `ether1`）外的 Ethernet 接口加入该 Bridge，再接入 `veth-s5m-lan`，Agent 地址 `192.168.16.254/24`、网关 `192.168.16.1`，管理页面为 `http://192.168.16.254:80/`；保留并挂载持久化数据目录，不创建独立管理 VETH/bridge 或管理 NAT。Agent 自身源地址从 LAN PBR 中排除并单独允许 WAN 出站，其他 LAN 客户端继续 fail-closed。
