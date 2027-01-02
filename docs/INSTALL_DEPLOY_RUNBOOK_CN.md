# S5M 安装与部署运行手册（Tony855/S5M-Master）

> 本手册以本仓库安装器、部署脚本和 CI 工作流为准。请勿混用另一个 S5M 仓库的镜像标签、环境文件或数据目录。主控安装器默认使用 `S5M_INSTALL_REF=main`，每次运行都会获取该分支当前提交并解析为完整 commit SHA 后执行；如需复现或固定某次部署，可显式指定已验证的正式版本 tag 或完整 commit SHA。Agent 镜像的 `:dev` / `:latest` 仅用于测试。安装器会输出最终解析的 commit SHA。

## 1. 部署边界与拓扑

本仓库只包含主控控制平面；Agent 是独立部署单元：

- **S5M-Server 主控**：Debian/Ubuntu 原生 systemd 服务，提供 Web/API、节点注册、授权、配置下发；由 `scripts/install.sh` 安装。
- **Agent 节点**：独立 Docker 容器，包含 Agent 与 Mihomo。每个节点单独持有持久化目录 `/data`。
- **数据库**：主控使用 PostgreSQL 17，SQLite 已废弃，不提供 SQLite 兼容或旧 SQLite 数据迁移。数据库、应用账号、维护账号和密钥必须独立于其他 S5M 项目。 本仓库安装器创建的数据库为 `s5m_master`，应用角色为 `s5m_master_app`，维护角色为 `s5m_master_maintenance`。
- **连接方向**：Agent 主动连接主控 HTTPS 地址。Agent 容器不连接 PostgreSQL；主控不需要直接访问 Agent 的 Mihomo API。

Docker Compose 是可选主控部署方式。其 HTTP 端口默认只发布到宿主机回环地址 `127.0.0.1:18081`，供同机 Nginx/反向代理访问；可通过 `S5M_SERVER_PORT` 修改端口，通过 `S5M_SERVER_BIND_IP` 显式指定绑定地址。除非确有需要并已配置防火墙，不要将绑定地址改成 `0.0.0.0`。

| 端口 | 绑定原则 |
|---|---|
| 主控 Web/API | 默认本机服务端口；公网访问应由 HTTPS 反向代理提供 |
| Agent Web 注册页面 | 新部署默认绑定 `0.0.0.0:80`，可直接访问；必须用防火墙限制可信管理来源 |
| Mihomo API `8088` | 容器内部回环，不得映射到宿主机或公网 |
| Mihomo 代理端口 `7890` | 默认不发布；如确需发布，只绑定可信接口并限制来源 |

## 2. 主控安装（Debian / Ubuntu）

### 系统准备

- 新建或已备份的 Debian/Ubuntu 服务器，root/sudo 权限。
- 可访问 GitHub、Go 模块源及 PostgreSQL 17 软件源。
- 配置正确的 DNS、系统时间和防火墙。
- 准备专用主控域名；公网 Agent 绑定必须使用有效 HTTPS。

### PostgreSQL PGDG 软件源权限故障

安装器通过 PostgreSQL 官方 PGDG 仓库安装 PostgreSQL 17，并使用独立的 `Signed-By` 公钥文件。APT 会以低权限的 `_apt` 用户读取该文件，因此 keyring 文件必须可读、父目录必须可遍历。安装器会先快照 PGDG keyring、PGDG source 文件和 keyring 目录元数据，再修复其管理的 root-owned keyring 权限，并以 `0644` 安装公钥、以 `0755` 设置 keyring 目录；失败或中断时恢复原文件与目录元数据，最终健康检查成功后才保留新配置。不会关闭签名验证，也不会使用 `trusted=yes`。APT 已安装的软件包和 PostgreSQL 服务状态不属于该文件级回滚范围。

如果看到 `sqv ... apt.postgresql.org.asc ... Permission denied`，先检查路径权限：

```bash
sudo namei -l /usr/share/postgresql-common/pgdg/apt.postgresql.org.asc
sudo stat -c '%A %a %U:%G %n' /usr/share/postgresql-common/pgdg /usr/share/postgresql-common/pgdg/apt.postgresql.org.asc
```

仅当目录和文件确认为 root 拥有的真实目录/普通文件（不是符号链接）时，才修复权限：

```bash
sudo test -d /usr/share/postgresql-common/pgdg
sudo test ! -L /usr/share/postgresql-common/pgdg
sudo test -f /usr/share/postgresql-common/pgdg/apt.postgresql.org.asc
sudo test ! -L /usr/share/postgresql-common/pgdg/apt.postgresql.org.asc
sudo chmod 0755 /usr/share/postgresql-common/pgdg
sudo chmod 0644 /usr/share/postgresql-common/pgdg/apt.postgresql.org.asc
sudo apt-get update
```

如果所有权不正确、路径组件是符号链接，或 `apt-get update` 仍失败，请停止操作并先审计 APT 源/keyring；不要直接 `chown -R`、删除密钥、改用不安全仓库或关闭签名验证。

### 安装

安装入口固定使用 `/root/S5M-Master`。先将仓库克隆到该目录，再执行安装器；不要在普通用户 home 下 clone 后直接运行相对路径，也不要把 clone 和安装命令混为同一个工作目录。

首次安装默认跟随主控 `main` 最新代码；若需要固定版本，请显式设置已验证的正式 tag 或完整 commit SHA：

```bash
sudo git clone https://github.com/Tony855/S5M-Master.git /root/S5M-Master
sudo env S5M_INSTALL_REF=main bash /root/S5M-Master/scripts/install.sh
```

以后升级时重新执行同一安装命令即可获取当时最新的 `main`。安装器会检查现有目录的 Git 来源和工作区是否干净，再 fetch 指定 ref、解析完整 SHA 并以 detached HEAD 检出；存在未提交修改、origin 不匹配或 ref 无法解析时会停止，不覆盖本地修改。`main` 是分支引用，每次运行会解析到运行当时的最新提交，并非自动定时升级。

首次安装不启用 HTTPS（二选一）：

```bash
sudo env S5M_INSTALL_REF=main bash /root/S5M-Master/scripts/install.sh
```

### 安装时配置 HTTPS（推荐）

先将域名 A/AAAA 记录指向主控服务器，确保公网 TCP 80/443 可达。首次安装时将版本和域名参数放在同一次调用中（二选一，不要再单独运行第二遍安装器）：

```bash
sudo env S5M_INSTALL_REF=main S5M_DOMAIN=panel.example.com S5M_EMAIL=admin@example.com bash /root/S5M-Master/scripts/install.sh
```

替换为实际域名和邮箱。此命令默认获取 `main` 最新提交；需要固定版本时，将 `S5M_INSTALL_REF=main` 改为已验证的正式 tag 或完整 commit SHA。安装器会配置 Nginx、申请 Let's Encrypt 证书、设置 HTTPS 反向代理和续期检查。签发或 HTTPS 健康检查失败时安装器会执行回滚。若已有 HTTPS 配置，先检查现有 Nginx/证书，避免其他站点配置冲突。

### 安装后核验

```bash
sudo systemctl status s5m-server --no-pager -l
sudo journalctl -u s5m-server -n 100 --no-pager
ADDR="$(sudo sed -n 's/^S5M_ADDR=//p' /etc/s5m-master-server.env | tail -n1)"
PORT="${ADDR##*:}"
curl -fsS "http://127.0.0.1:${PORT}/api/v1/health"
sudo nginx -t
sudo systemctl is-enabled s5m-server
```

健康接口应返回 `"status":"ok"`。启用域名 HTTPS 后再验证：

```bash
curl -fsS https://panel.example.com/api/v1/health
sudo certbot certificates
sudo systemctl status certbot.timer --no-pager
```

首次创建环境时，管理员初始化凭据位于 root 专用文件 `/root/S5M-Server-credentials.txt`。立即登录并修改初始密码；不要复制到公开工单或聊天中。

### 主控关键路径

| 内容 | 路径 |
|---|---|
| 安装源码 | `/root/S5M-Master` |
| 主控二进制 | `/opt/S5M-Server/S5M-Server` |
| 环境配置 | `/etc/s5m-master-server.env`（应为 root-only，权限 0600） |
| 主控数据 | `/var/lib/s5m-master-server` |
| 安装失败回滚备份 | `/var/backups/s5m-server-install-*` |
| systemd 服务 | `s5m-server` |

不要在日志、截图或 issue 中暴露数据库 URL 密码、应用/维护账号凭据、JWT、管理员密码或 Agent 授权 Token。

## 3. Agent 节点部署（Docker）

Agent 是独立执行平面。Agent runtime、部署脚本、镜像身份校验和手动镜像构建工作流统一由 `Tony855/S5M-Master` 维护；`agent/` 与 `server/` 分别构建独立镜像。Server 原机安装不安装 Docker、Agent 或 Mihomo；Agent 节点容器部署需要预先安装并启动 Docker Engine。

部署脚本位于本仓库：

- `scripts/deploy-agent.sh`：一键部署/更新。
- `scripts/deploy-s5m-agent.sh`：交互式管理。
- `scripts/lib/agent-image-export.sh`：导出当前运行 Agent 镜像。

镜像由 `.github/workflows/s5m-agent-image.yml` 手动触发，标准版与 RouterOS 版分别构建，支持 AMD64/ARM64。工作流默认只构建；只有显式选择发布才会推送 GHCR。Agent 镜像不得使用 Server 镜像标签或身份。

一键部署（生产环境将 `verified-ref` 替换为已验证的完整 commit SHA 或 tag）：

```bash
sudo curl -fsSL https://raw.githubusercontent.com/Tony855/S5M-Master/main/scripts/deploy-agent.sh -o /usr/local/sbin/s5m-agent-deploy
sudo chmod 0755 /usr/local/sbin/s5m-agent-deploy
sudo /usr/local/sbin/s5m-agent-deploy
```

交互式管理：

```bash
sudo curl -fsSL https://raw.githubusercontent.com/Tony855/S5M-Master/main/scripts/deploy-s5m-agent.sh -o /usr/local/sbin/s5m-agent-manager
sudo chmod 0755 /usr/local/sbin/s5m-agent-manager
sudo /usr/local/sbin/s5m-agent-manager
```

两个部署入口默认跟随 `S5M-Master/main`，每次启动先解析当前完整 commit SHA，并从同一 SHA 下载辅助文件；也可通过 `S5M_SCRIPT_REF` 显式指定完整 commit SHA 或正式 `vX.Y.Z` tag。Shell/Python 辅助文件下载后执行语法和必要入口检查，失败即停止。交互式管理器会刷新镜像导出辅助库、Host 隔离运行库及其 Python/systemd 辅助资产。默认配置文件为 `/root/.s5m-agent.conf`，一键部署配置为 `/etc/default/s5m-agent`，持久化数据目录为 `/opt/s5m-agent/data`。普通安装/更新保留现有数据和主控绑定；完整重装前会保留数据备份并要求显式确认。

不要使用旧 SmartDNS 镜像变体或旧仓库作为 Agent 发布来源。旧版镜像名称仅用于识别并迁移已有配置，新的部署统一使用 S5M-Master Agent 镜像。

## 4. Agent 与主控绑定

1. 在主控管理页面创建该节点的注册授权密钥。
2. 直接打开 `http://AGENT_HOST:80/`；注册页面默认监听 `0.0.0.0`。请确保防火墙仅允许可信管理来源访问。
3. 填写主控完整 HTTPS 地址和该节点授权密钥，提交绑定。
4. 返回主控节点列表确认节点已注册。
5. 至少等待一个心跳周期，确认在线状态、心跳和状态上报持续正常。

默认拒绝使用明文 HTTP 发送注册 Token。不要为了省事在公网启用不安全 HTTP；只有可信隔离内网的临时场景才可显式启用项目提供的 insecure HTTP 开关。

## 5. 升级、备份与失败处理

### 升级前备份

- 主控：使用 PostgreSQL 原生 custom-format 备份，另行备份环境配置及 HTTPS 证书配置；Mihomo 配置由各 Agent 节点独立管理。
- Agent：按 Agent 仓库规范手册备份其持久化数据目录，并记录当前镜像 digest 和部署 ref。

示例（先确认环境文件中的数据库 URL 变量名及本机 PostgreSQL 权限）：

```bash
sudo install -d -m 0700 /var/backups/s5m
sudo cp -a /etc/s5m-master-server.env /var/backups/s5m/
sudo tar -czf /var/backups/s5m/agent-data-$(date +%F-%H%M).tar.gz -C "$(dirname "/opt/s5m-agent/data")" "$(basename "/opt/s5m-agent/data")"
```

### 升级与失败处理原则

- **主控默认升级命令**：`sudo env S5M_INSTALL_REF=main bash /root/S5M-Master/scripts/install.sh`。每次执行都会获取 `main` 最新提交并检出其完整 SHA；这不是定时自动升级。需要复现或固定版本时使用已验证的正式 tag 或完整 commit SHA。
- **主控升级保护**：安装器检查 Git origin 与工作区状态；存在未提交修改、仓库来源不符或 ref 无法解析时停止，不覆盖本地修改。升级前备份和失败回滚按安装器事务流程执行。每次升级前确认相关 CI 通过，并记录安装器输出的 commit SHA。
- Agent 升级由 Agent 仓库 canonical deployer 负责；Master 不再实现或维护 Agent 容器升级逻辑。
- 普通升级、显式 FULL_RESET、永久备份及失败即停止行为，以 Agent 仓库的部署生命周期合同为准。
- 候选容器启动、业务健康检查或 routed ingress 验收失败时，立即停止部署流程；不自动恢复旧容器、旧配置或旧数据。
- Agent 部署失败后保留候选现场和诊断信息；不自动恢复旧容器、旧配置或旧数据。
- 失败处理必须遵循 Agent 仓库 fail-stop 合同，由人工诊断并使用更高 generation 的修复配置。
- 主控升级后检查 systemd 状态、健康接口、数据库迁移日志，再确认 Agent 心跳与配置下发。

## 6. 发布与镜像来源

- PR CI 负责测试、构建和运行冒烟验证；PR 验证本身不等于镜像已发布。
- 只有工作流按其发布条件成功完成后，GHCR 标签才可使用。不要推断 main 合并就一定发布镜像。
- 生产部署固定正式版本标签；记录镜像 digest、平台和对应 Git commit。不要把可变 `:dev` 或 `:latest` 当作生产锁定版本。
- 不得将本仓库镜像与另一 S5M 仓库的镜像标签混用。

## 7. 常见故障

| 现象 | 排查 |
|---|---|
| 主控安装失败 | 检查安装器终端输出、`journalctl -u s5m-server`、PostgreSQL 服务与数据库连接 |
| HTTPS 健康检查失败 | 检查 DNS、80/443、安全组、Nginx 配置、证书和 certbot timer |
| Agent 容器无法启动 | `docker logs s5m-agent`；核对架构、镜像身份、目录权限、TUN 设备和配置 |
| Agent 注册页面无法访问 | 检查 Agent 容器端口映射、`WEB_PORT` 和防火墙来源规则 |
| 节点绑定但离线 | 检查主控 HTTPS 可达性、系统时间、Token、Agent 日志和心跳 |

## 8. 上线检查清单

- [ ] 主控与 Agent 使用同一仓库的兼容版本。
- [ ] 主控健康接口返回成功，HTTPS 证书有效且自动续期已启用。
- [ ] PostgreSQL 17 正常；本项目数据库、应用账号、维护账号和密钥均独立。
- [ ] 主控环境文件权限为 0600，备份不可被普通用户读取。
- [ ] Agent 镜像来源与架构正确，/data 已持久化。
- [ ] Agent 注册页面仅对受信任管理来源开放。
- [ ] 8088 未发布；7890 未意外暴露。
- [ ] TUN 配置与容器 NET_ADMIN、/dev/net/tun 权限一致。
- [ ] 节点绑定后心跳、配置下发和状态上报均正常。
- [ ] 已记录当前 Agent 镜像版本、digest、部署 ref 和数据备份位置；不得依赖自动回滚。

## 9. 相关文档

- [Agent 一键部署与变量说明](AGENT-DEPLOYMENT.md)
- [RouterOS 原生容器部署说明](ROUTEROS_NATIVE_AGENT_CN.md)
- [Agent API 契约](AGENT_API_CONTRACT.md)
- [PostgreSQL 维护与恢复实现](../server/internal/app/)


## 10. RouterOS Agent：稳定版与开发版安装、更新、卸载

本节仅适用于 RouterOS 7.x Container。所有命令均在 **RouterOS Terminal** 执行，不是在 Alpine 容器 shell、Linux SSH shell 或 S5M-Server 上执行。先确认设备已启用 Container、安装匹配的 RouterOS container package，并完成要求的重启/实体确认。

### 10.1 稳定版与开发版的区别

| 类型 | 脚本来源 | 镜像标签 | 用途 |
|---|---|---|---|
| 稳定版双栈 | `main/scripts/install-s5m-agent-routeros.rsc` | 稳定发布标签（由脚本固定） | 正式环境；要求上游 IPv6 默认路由等双栈前置条件 |
| 开发版双栈 | `dev/scripts/install-s5m-agent-routeros-dev.rsc` | `:dev` | 开发/验收；要求 IPv4、IPv6 WAN 前置条件 |
| 开发版 IPv4-only | `dev/scripts/install-s5m-agent-routeros-dev-ipv4.rsc` | `:dev` | 上游没有提供 IPv6 时的开发验收；只跳过 IPv6 WAN 前置检查，不伪造 IPv6 地址/路由 |
| 卸载 | 稳定版用 `main`；开发版用 `dev` | 不适用 | 卸载 RouterOS Agent 管理资源 |

**重要：** 不要把稳定版脚本与开发版镜像混用。开发版脚本拉取的是可变 `:dev` 镜像；仅在对应 dev 镜像已成功构建并发布 GHCR 后才能安装/更新。CI 构建成功但发布任务 skipped，不代表镜像已经可拉取。生产环境不要使用 `:dev` 或 `:latest`。

### 10.2 稳定版安装（双栈）

在 RouterOS Terminal 逐行执行：

```routeros
/tool/fetch url="https://raw.githubusercontent.com/Tony855/S5M-Master/main/scripts/install-s5m-agent-routeros.rsc" dst-path="install-s5m-agent-routeros.rsc"
/import file-name="install-s5m-agent-routeros.rsc"
```

该入口为稳定版双栈安装器。若上游没有 IPv6 默认路由/全局 IPv6 能力，脚本应按设计停止；不要通过手工添加虚假的 IPv6 默认路由绕过检查。应先恢复上游 IPv6，或在开发验收阶段明确选择下方 IPv4-only 开发版。

### 10.3 开发版安装

**开发版双栈：**

```routeros
/tool/fetch url="https://raw.githubusercontent.com/Tony855/S5M-Master/dev/scripts/install-s5m-agent-routeros-dev.rsc" dst-path="install-s5m-agent-routeros-dev.rsc"
/import file-name="install-s5m-agent-routeros-dev.rsc"
```

**开发版 IPv4-only（上游没有 IPv6 时使用）：**

```routeros
/tool/fetch url="https://raw.githubusercontent.com/Tony855/S5M-Master/dev/scripts/install-s5m-agent-routeros-dev-ipv4.rsc" dst-path="install-s5m-agent-routeros-dev-ipv4.rsc"
/import file-name="install-s5m-agent-routeros-dev-ipv4.rsc"
```

IPv4-only 是显式的安装模式，不代表设备已具备 IPv6，也不会创建 IPv6 WAN 默认路由、IPv6 地址或 NAT。待上游真正提供 IPv6 后，应先执行双栈迁移预检，再按迁移流程切换，不能只把 IPv4-only 脚本换成双栈脚本就假设迁移完成。

### 10.4 更新现有 RouterOS Agent

更新前先确认对应镜像已经发布，并确认当前设备架构受镜像支持。更新脚本会复用已存在的 Agent 数据挂载；**不得删除或格式化持久化数据目录**。

稳定版更新：重新拉取并导入稳定版安装器：

```routeros
/tool/fetch url="https://raw.githubusercontent.com/Tony855/S5M-Master/main/scripts/install-s5m-agent-routeros.rsc" dst-path="install-s5m-agent-routeros.rsc"
/import file-name="install-s5m-agent-routeros.rsc"
```

开发版 IPv4-only 更新：

```routeros
/tool/fetch url="https://raw.githubusercontent.com/Tony855/S5M-Master/dev/scripts/install-s5m-agent-routeros-dev-ipv4.rsc" dst-path="install-s5m-agent-routeros-dev-ipv4.rsc"
/import file-name="install-s5m-agent-routeros-dev-ipv4.rsc"
```

开发版双栈更新：

```routeros
/tool/fetch url="https://raw.githubusercontent.com/Tony855/S5M-Master/dev/scripts/install-s5m-agent-routeros-dev.rsc" dst-path="install-s5m-agent-routeros-dev.rsc"
/import file-name="install-s5m-agent-routeros-dev.rsc"
```

如果更新输出提示镜像拉取失败、启动失败、TUN capability/readiness 不通过、PBR 路由不唯一或健康检查失败，应停止后续操作并保留现场日志；不要连续重复导入，不要手工删除容器目录来“清理重试”。更新后检查：

```routeros
/container/print detail where name="s5m-agent"
/container/mounts/print detail where list="s5m-agent-data"
/interface/veth/print detail where name="veth-s5m-lan"
/ip/address/print detail where interface="s5m-agent-Lan"
/ip/route/print detail where comment~"S5M-Agent"
/log/print where message~"s5m-agent"
```

确认容器进入 running/healthy、Agent Web 管理入口可访问、Master 节点在线且心跳持续更新。容器显示 running 不等于 TUN 数据面已就绪；还需在 Agent 日志中确认 TUN live-ready 和业务流量验收。

### 10.5 卸载 RouterOS Agent（保留身份与数据）

卸载脚本会停止并移除 Agent 容器、容器镜像存储以及带有 S5M 所有权标记的网络资源。**脚本设计为保留持久化数据卷 `/s5m-agent/data`**，其中包含 Agent 身份/机器标识和配置数据；不要手动删除该目录。卸载会中断经 Agent 转发的 LAN 流量，请在维护窗口执行。

稳定版来源：

```routeros
/tool/fetch url="https://raw.githubusercontent.com/Tony855/S5M-Master/main/scripts/routeros-agent-uninstall.rsc" dst-path="routeros-agent-uninstall.rsc"
/import file-name="routeros-agent-uninstall.rsc"
```

开发版来源：

```routeros
/tool/fetch url="https://raw.githubusercontent.com/Tony855/S5M-Master/dev/scripts/routeros-agent-uninstall.rsc" dst-path="routeros-agent-uninstall.rsc"
/import file-name="routeros-agent-uninstall.rsc"
```

成功时应看到类似以下结果：

```text
SUCCESS: All S5M-Agent configuration resources removed.
SUCCESS: Only the persistent S5M-Agent data volume was retained.
```

如果出现 WARNING/FAILED、容器无法收敛到 stopped、资源归属不明确或残留非 S5M 端口，立即停止，不要自行删除被保留的资源。卸载后可检查：

```routeros
/container/print detail where name="s5m-agent"
/container/mounts/print detail where list="s5m-agent-data"
/file/print where name="s5m-agent"
/interface/bridge/print detail where name="s5m-agent-Lan"
/interface/veth/print detail where name="veth-s5m-lan"
```

确认 Agent 容器与 S5M 网络资源已移除；持久化目录仍存在。重新安装时应使用对应稳定/开发脚本，安装器应复用保留的数据挂载。不要把“卸载”误认为“清空身份并重新注册”。

### 10.6 版本选择与操作纪律

1. 正式环境优先稳定版；开发版仅用于明确的测试/验收。
2. 稳定版脚本 URL 固定指向 `main`；开发版 URL 固定指向 `dev`。不要从浏览器页面复制错误分支的 Raw URL。
3. 下载脚本与执行脚本是两个动作。先核对文件名/来源，再执行 `/import`。
4. 安装/更新前确认镜像发布状态；拉到脚本不代表镜像已发布。
5. 保留 `/s5m-agent/data`。禁止为了更新或排错而删除该目录。
6. 不要把 `ether1` 等物理接口名写死为通用 WAN 假设；安装器按活动默认路由检测 WAN。
7. 不要自动将物理 LAN 端口加入 S5M Bridge；按现场网络设计单独配置。
8. 不要将完整 Agent 授权 Token、`agent.json` 凭据或管理密码贴到聊天、截图或公开日志。
