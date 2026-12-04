# S5M Agent 详细部署教程（Ubuntu/Debian 与 MikroTik RouterOS）

本文用于部署已经由 GitHub Actions 构建的完整 S5M Agent 容器镜像。镜像基于 Alpine Linux，内置 Agent、Mihomo、默认配置、启动脚本和健康检查；Agent 文件位于容器内 `/app`，Mihomo 可执行文件位于 `/usr/local/bin/mihomo`。本教程同时覆盖主控安装、镜像包获取、Ubuntu/Debian Docker 部署、RouterOS 容器部署、绑定、验证、升级和故障排查。

> **重要：** 当前工作流在 main 分支的 AMD64/ARM64 测试成功后发布 GHCR 多架构镜像；PR 验证不会发布镜像。先在仓库 Actions 中确认两个架构的构建与镜像 smoke test 均成功，再下载产物。不要把“工作流已启动”当作构建成功。

## 1. 部署结构和端口

| 组件 | 端口 | 用途 |
| --- | ---: | --- |
| S5M 主控 Web/API | 80/TCP（默认） | 管理界面、节点注册、配置下发 |
| Agent 绑定页面/API | 80/TCP | 初次绑定和 Agent 管理 |
| Mihomo 控制 API | 8088/TCP | 仅供容器内部 Agent 使用，**不要映射到公网** |

建议拓扑：主控部署在 Debian/Ubuntu；每台代理节点运行一个 Agent 容器；Agent 主动连接主控地址。Agent Mihomo 的显式 mixed-port 仅作为本地诊断/兼容入口，默认关闭 LAN 监听（`allow-lan: false`）且不发布到宿主机；透明代理由 TUN 接管，不依赖客户端手动设置代理端口。Mihomo 控制 API 仍使用独立随机 `secret` 且仅监听回环地址；Linux 节点可通过 Mihomo TUN 实现透明代理；TUN 默认启用，Agent 容器默认获得 `NET_ADMIN` capability 和 `/dev/net/tun` 设备映射；如需关闭，必须同时将 `tun.enable` 设为 `false` 并移除容器对应权限。注意：Docker bridge 下的 TUN 首先接管 Agent 容器网络命名空间内的流量；要透明接管其他 LAN 客户端，还必须由宿主机/路由器配置策略路由或防火墙，把客户端流量导入该 TUN 路径。仅启用 TUN 不会自动接管 RouterOS 转发流量。未启用 TUN 时，Agent 只运行管理与 DNS 服务，不会自动接管设备流量。跨公网时优先使用 HTTPS 或 VPN/管理网。端口 80 应限制为管理员或主控管理网来源。

## 2. 部署前准备

准备以下信息：

- 主控服务器公网或管理网 IP/域名，例如 `http://203.0.113.10` 或 `https://s5m.example.com`（请替换为自己的地址）。
- 主控节点管理页面可用，并能创建/查看 Agent 注册授权密钥。
- 每个 Agent 节点的 CPU 架构：`x86_64` 通常对应 `amd64`；`aarch64` 通常对应 `arm64`。
- Agent 节点能访问主控 HTTP(S) 端口；DNS、系统时间和防火墙规则正常。
- 代理节点需要保留的本地配置目录。不要把 Agent 的 `/data` 当作临时目录。

## 3. 安装 S5M 主控（Debian/Ubuntu 原生方式）

在全新 Debian/Ubuntu 服务器上以 root 或 sudo 执行：

```bash
sudo apt-get update
sudo apt-get install -y ca-certificates curl git
git clone https://github.com/Tony855/S5M-Master.git
cd S5M-Master
sudo bash scripts/install.sh
```

检查服务状态和健康接口：

```bash
sudo systemctl status s5m-server --no-pager -l
sudo systemctl status mihomo --no-pager -l
curl -fsS http://127.0.0.1/api/v1/health
sudo journalctl -u s5m-server -n 100 --no-pager
sudo journalctl -u mihomo -n 100 --no-pager
```

健康接口应返回成功状态的 JSON。安装脚本首次为新环境生成的管理员凭据通常保存在 `/root/S5M-Server-credentials.txt`；立即登录并修改密码。该文件和 `/etc/s5m-master-server.env` 可能含有敏感信息，不要粘贴到公开工单或聊天中。

主控关键路径：

- 程序：`/opt/S5M-Server/S5M-Server`
- 环境配置：`/etc/s5m-master-server.env`
- 数据和 Mihomo 配置：`/var/lib/s5m-master-server/`
- 服务：`s5m-server.service`、`mihomo.service`

如果主控已部署且健康检查通过，可以跳过本节。

## 4. 从 GHCR 获取多架构镜像

当前主线工作流为 `.github/workflows/s5m-agent-smartdns.yml`。PR 阶段分别构建并测试 AMD64/ARM64；只有代码合并并推送到 `main` 后，发布 job 才会在两项测试通过后推送多架构镜像到 GHCR。

```bash
sudo docker pull ghcr.io/tony855/s5m-master-agent-smartdns:dev
sudo docker image inspect ghcr.io/tony855/s5m-master-agent-smartdns:dev --format 'OS={{.Os}} ARCH={{.Architecture}}'
```

Docker 会按宿主机架构自动选择 `linux/amd64` 或 `linux/arm64`，无需手动下载不同架构的 Actions Artifact。生产环境建议固定经过验证的版本标签或镜像 digest；`dev` 会随 main 更新，不适合作为不可变版本。

如需离线传输，可在联网的 Docker 主机拉取对应架构镜像后导出：

```bash
docker pull --platform linux/amd64 ghcr.io/tony855/s5m-master-agent-smartdns:dev
docker save ghcr.io/tony855/s5m-master-agent-smartdns:dev -o s5m-agent-smartdns-amd64.tar
sha256sum s5m-agent-smartdns-amd64.tar > s5m-agent-smartdns-amd64.tar.sha256
```

ARM64 离线导出时将平台改为 `linux/arm64`，并使用不同的 tar 文件名。接收端先运行 `sha256sum -c`，再用 `docker load -i` 导入。RouterOS 本地导入同样使用与设备架构匹配、由 `docker save` 生成的镜像归档；不要把 ZIP/源码包当作镜像 tar。

## 5. Ubuntu/Debian：运行镜像

### 5.1 安装 Docker Engine

使用 Docker 官方针对当前发行版的安装文档安装 Docker Engine；安装后确认：

```bash
sudo systemctl enable --now docker
sudo docker version
sudo docker info
uname -m
```

请确保 Docker 服务正常，且主机 CPU 与下载镜像架构匹配。

### 5.2 拉取镜像

```bash
sudo docker pull ghcr.io/tony855/s5m-master-agent-smartdns:dev
sudo docker image ls ghcr.io/tony855/s5m-master-agent-smartdns
sudo docker tag ghcr.io/tony855/s5m-master-agent-smartdns:dev s5m-agent:local
```

若 GHCR 包设置为私有，先使用有读取 packages 权限的账号登录；不要把访问令牌写入脚本或公开日志。离线导入方式见第 4 节。

### 5.3 创建数据目录并启动容器

```bash
sudo install -d -m 0700 /opt/s5m-agent/data
sudo docker run -d \
  --name s5m-agent \
  --restart unless-stopped \
  --cap-add NET_ADMIN \
  --device /dev/net/tun:/dev/net/tun \
  -e S5M_HOSTNAME="$(hostname)" \
  -p 80:80 \
  -v /opt/s5m-agent/data:/data \
  s5m-agent:local
```

如果使用仓库内的 `s5m-agent/docker-compose.yml` 而不是上面的 `docker run` 命令，启动前先在同一个 Shell 中导出宿主机名，否则 Compose 中的 `S5M_HOSTNAME` 可能为空：

```bash
export S5M_HOSTNAME="$(hostname)"
cd s5m-agent
# 默认配置启用 TUN；docker-compose.yml 已包含 NET_ADMIN 和 /dev/net/tun。
docker compose up -d
# 只有明确关闭 config.yaml 中的 tun.enable 后，才可移除 TUN 权限；
# 不要在 tun.enable=true 时使用不含 TUN capability/device 的 Compose 配置。
```

如果用 systemd、面板或其他自动化工具启动 Compose，请在其环境配置中显式设置 `S5M_HOSTNAME` 为宿主机的真实 hostname。

迁移注意：已有节点的 `/data/config.yaml` 会保留，不会自动关闭 TUN。若其中 `tun.enable: true`，升级时必须保留 `NET_ADMIN` 与 `/dev/net/tun` 权限映射；仓库默认 Compose 已包含这两项，部署脚本默认 `ENABLE_TUN=1`，若显式设置为 0 则会拒绝保留启用 TUN 的旧配置，避免容器重启后透明代理静默失效。

迁移注意：已有节点的 `/data/config.yaml` 会保留，不会自动关闭 TUN。若其中 `tun.enable: true`，升级时必须保留 `NET_ADMIN` 与 `/dev/net/tun` 权限映射；默认 Compose 已包含这两项，`scripts/s5m-deploy.sh` 和 `scripts/deploy-agent.sh` 默认 `ENABLE_TUN=1`，若显式设置为 0 则会拒绝保留启用 TUN 的旧配置，避免容器重启后透明代理静默失效。

注意：

- `/data` 是持久化目录，保存 `config.yaml`、绑定凭据等；不要在普通升级时删除。
- 不要添加 `-p 8088:8088`。Mihomo 控制 API 只监听容器回环地址。
- Mihomo 的显式代理端口不应作为透明代理的替代入口；默认不发布 7890 到宿主机。透明代理通过 TUN 工作。容器内 TUN 只接管 Agent 容器网络命名空间的流量；要接管其他 LAN 客户端，必须额外配置宿主机/路由器策略路由或防火墙，将客户端流量导入容器 TUN 路径。不要将 7890 或 8088 暴露到公网。
- TUN 默认启用：新安装默认 `tun.enable: true`，默认 Compose 和部署脚本授予 `NET_ADMIN` 并映射 `/dev/net/tun`。如需关闭，必须同时关闭配置中的 TUN 并移除相应容器权限。已有 `/data/config.yaml` 不会被覆盖；部署脚本会在宿主机缺少 TUN 设备时停止。不要使用 host 网络模式。
- 若端口 80 已被占用，可改成 `-p 18080:80`，随后通过 `http://节点IP:18080/` 访问。
- 若 Docker 守护进程以 root 运行，宿主机目录权限应允许容器运行用户写入。若日志报 `permission denied`，先检查目录权限和容器日志，不要直接将目录权限改为全局可写。

### 5.4 验证 Agent 容器

```bash
sudo docker ps --filter name=s5m-agent
sudo docker logs --tail 200 s5m-agent
sudo docker inspect s5m-agent --format '{{json .State.Health}}'
sudo docker exec s5m-agent /usr/local/bin/mihomo -v
curl -fsS http://127.0.0.1:80/api/machine-id
curl -fsS http://127.0.0.1:80/api/hostname
curl -fsS http://127.0.0.1:80/api/config
```

确认容器处于运行状态、日志中没有持续重启或配置解析错误，并且 Mihomo 能输出版本信息。健康检查状态可能需要等待启动周期后才显示。若 `curl` 失败，先检查 `docker ps`、端口映射和日志。

### 5.5 防火墙

只向管理网或可信管理员 IP 开放 80/TCP。不要将 7890/TCP 发布到公网；若 LAN 客户端确实需要访问容器内 7890，只允许可信 LAN 网段并在上游防火墙限制来源。透明代理流量由 TUN 路由处理。示例（UFW，先确认 SSH 管理端口已放行，避免锁死远程连接）：

```bash
sudo ufw allow from ADMIN_PUBLIC_IP to any port 80 proto tcp
sudo ufw status numbered
```

还要同步检查云厂商安全组。容器端口发布可能绕过部分基于 UFW 的预期限制，应在云安全组/上游防火墙一并限制来源。

## 6. RouterOS：导入 ARM64 镜像归档

> RouterOS 容器功能受设备架构、RouterOS 版本、容器设置、存储空间和设备硬件限制。请先确认目标设备支持容器功能及 ARM64 容器；x86_64 RouterOS 应使用 amd64 镜像，ARM64 RouterOS 使用 arm64 镜像。**不要把 amd64 tar 导入 ARM64 设备，反之亦然。** 容器导入命令可能随 RouterOS 版本变化，请以设备当前版本的官方 Container 文档和 CLI 的命令补全为准。

### 6.1 在 RouterOS 上准备

1. 在 RouterOS 中启用容器功能，并按该设备/版本的官方文档完成容器所需的安全设置。
2. 准备足够的持久化存储空间。镜像 tar、解包后的 rootfs 和 `/data` 配置目录都会占用存储；不要把可写数据放到会随容器重建而清除的位置。
3. 在管理电脑上从 Actions 下载 `s5m-agent-linux-arm64`（ARM64 设备）或 `s5m-agent-linux-amd64`（x86_64 设备），解压 ZIP，并确认 tar 和 SHA256 文件齐全。
4. 使用 WinBox 的 **Files** 或 SCP/SFTP（以设备已启用且支持的传输方式为准）将 tar 镜像和校验文件传到 RouterOS 可访问的存储位置。RouterOS 不一定具备 `sha256sum` 命令，请在上传前于 Linux/macOS/WSL 上完成校验。

### 6.2 建立网络接口和持久化目录

容器需要一个可用的 VETH 接口，并将其接入正确的 bridge/LAN；IP 地址、网关和防火墙规则应按现有网络规划设置。不要直接照抄示例 IP，以免与现网冲突。

以下为配置思路，不是可直接在所有 RouterOS 设备执行的完整脚本：

- 创建 VETH，例如 `veth-s5m`，为它分配一个未占用的 LAN IP/前缀；
- 将 VETH 加入目标 bridge，并配置必要的路由和防火墙；
- 在持久化磁盘目录下建立独立的容器 root directory 与数据目录；
- 建立挂载映射，把宿主持久化目录挂载到容器 `/data`；
- 通过 RouterOS Container 菜单/CLI 的本地镜像导入功能导入 tar，再创建容器并指定 VETH、root directory、`/data` 挂载和开机启动。

不同 RouterOS 版本的本地镜像导入参数存在差异。先在 CLI 输入 `/container/import-image ?` 和 `/container/add ?` 查看设备实际支持的参数，再按官方文档执行；不要假设 Linux 的 `docker load` 命令可在 RouterOS 上运行。

### 6.3 端口与管理

- 在 VETH/LAN 防火墙中仅允许管理网访问 Agent 的 80/TCP。
- Mihomo 在容器内监听 7890 mixed-port，默认不启用代理认证；通过 VETH/LAN 路由访问时只允许可信 LAN 来源，禁止公网暴露。透明代理由设备侧 TUN/策略路由实现。
- 不要把 8088/TCP 转发到公网或不可信 LAN。
- 从管理电脑访问 `http://ROUTEROS_AGENT_IP:80/`，确认页面可打开。
- 检查 RouterOS 容器状态与日志；如果容器立即退出，优先检查镜像架构、容器支持状态、root directory 可写性、`/data` 挂载以及启动日志。

RouterOS 设备 CPU/内存和闪存资源差异很大。Mihomo 规则集和配置可能明显增加内存/存储消耗；部署前应先在目标设备上验证启动、流量和重启恢复行为，再投入生产。

## 7. Agent 与主控绑定

1. 登录 S5M 主控管理界面，进入 Agent/节点管理，创建或查看该节点的注册授权密钥。
2. 在浏览器打开 Agent 地址：`http://节点IP:80/`（若自定义宿主端口，请使用对应端口）。
3. 注册页面会在机器码上方显示主机名。Linux/Docker 部署请传入宿主机的 `S5M_HOSTNAME` 环境变量（见第 5.3 节）；否则默认值可能是容器自身的 hostname/容器 ID。\n4. 在绑定页面填写主控完整地址，例如 `http://主控IP` 或配置 TLS 后的 `https://主控域名`，以及节点注册授权密钥，然后提交。
4. 回到主控节点列表，确认该节点已出现。
5. 等待至少一个心跳周期（约 30 秒），查看主控在线状态与 Agent 日志，确认心跳和状态上报持续正常。

主控地址不要包含用户名/密码、查询参数或 URL fragment。不要将授权密钥、JWT、管理员密码或 Mihomo secret 发到公开 issue。绑定凭据已保存并不代表主控网络通信一定成功；必须继续验证在线状态。

## 8. 升级与回滚

升级前备份 Agent 数据目录：

Ubuntu/Debian：

```bash
sudo tar -C /opt/s5m-agent -czf /root/s5m-agent-data-$(date +%F-%H%M).tar.gz data
sudo docker inspect s5m-agent --format '{{.Config.Image}}'
```

**推荐方式：** 使用仓库的 `scripts/deploy-agent.sh` 更新 Agent。该脚本会先解析并固定新镜像的不可变 Image ID，再暂存旧容器；新容器启动检查失败时会自动移除候选容器并恢复旧容器。不要手动先删除旧容器。

如需手动升级，先备份数据并确认新镜像引用是准确的 tag 或 digest。离线导入后，必须填写 `docker load` 实际导入的完整镜像引用；不要从本机缓存中模糊选择镜像：

```bash
sudo docker load -i s5m-agent-image.tar
sudo docker image ls --digests
# 在下面的脚本中填写 docker load 后实际存在的精确引用；生产建议使用 @sha256:... digest
```

以下示例保留旧容器作为回滚副本，保持原有数据目录；默认管理页面只绑定本机回环地址。若原部署使用了不同端口、额外 env 文件或 TUN 关闭配置，必须按原容器配置调整对应参数。现有 TUN 配置启用时，保留 `NET_ADMIN` 和 `/dev/net/tun` 映射。

```bash
sudo bash <<'BASH'
set -Eeuo pipefail
NAME='s5m-agent'
# 填写上面导入或拉取的精确 tag/digest。
NEW_IMAGE_REF='ghcr.io/tony855/s5m-master-agent-smartdns@sha256:替换为已验证的digest'
NEW_IMAGE_ID="$(docker image inspect --format '{{.Id}}' "$NEW_IMAGE_REF")"
[[ "$NEW_IMAGE_ID" =~ ^sha256:[0-9a-f]{64}$ ]] || { echo "镜像不存在或 Image ID 无效" >&2; exit 1; }
BACKUP="s5m-agent.rollback.$(date +%s)"
DATA_DIR='/opt/s5m-agent/data'
HAD_OLD=0
OLD_STAGED=0
NEW_ATTEMPTED=0

rollback() {
  local status=$?
  if (( status != 0 )); then
    if (( NEW_ATTEMPTED )); then
      docker rm -f "$NAME" >/dev/null 2>&1 || true
    fi
    if (( OLD_STAGED )); then
      docker rename "$BACKUP" "$NAME" || {
        echo "回滚失败：旧容器仍保留为 $BACKUP" >&2
        return "$status"
      }
      docker start "$NAME" || echo "旧容器已恢复名称，但启动失败" >&2
    elif (( HAD_OLD )); then
      docker start "$NAME" >/dev/null 2>&1 || true
    fi
  fi
  return "$status"
}
trap rollback EXIT

if docker container inspect "$NAME" >/dev/null 2>&1; then
  HAD_OLD=1
  docker stop "$NAME"
  docker rename "$NAME" "$BACKUP"
  OLD_STAGED=1
fi

NEW_ATTEMPTED=1
docker run -d \
  --name "$NAME" \
  --restart unless-stopped \
  --cap-add NET_ADMIN \
  --device /dev/net/tun:/dev/net/tun \
  -e "S5M_HOSTNAME=$(hostname)" \
  -p 127.0.0.1:80:80/tcp \
  -v "$DATA_DIR:/data" \
  "$NEW_IMAGE_ID"

ready=0
for _ in $(seq 1 60); do
  state="$(docker inspect -f '{{.State.Status}}' "$NAME" 2>/dev/null || true)"
  health="$(docker inspect -f '{{if .State.Health}}{{.State.Health.Status}}{{else}}none{{end}}' "$NAME" 2>/dev/null || true)"
  if [[ "$state" == running && ( "$health" == healthy || "$health" == none ) ]] &&
     curl -fsS --max-time 5 http://127.0.0.1:80/api/machine-id >/dev/null; then
    ready=1
    break
  fi
  if [[ "$state" == exited || "$state" == dead || "$health" == unhealthy ]]; then
    break
  fi
  sleep 2
done
(( ready == 1 )) || { echo "新容器未通过启动/HTTP 检查，执行回滚" >&2; exit 1; }

trap - EXIT
if (( OLD_STAGED )); then
  docker rm "$BACKUP" || echo "警告：旧容器仍保留为 $BACKUP" >&2
fi
echo "升级成功；请继续验证 Agent 与主控心跳、DNS/TUN 流量。"
BASH
```

注意：
- **不要添加 `--init`**：该镜像使用 s6-overlay 的 `/init` 作为 PID 1。
- 不要在新容器通过启动与 HTTP 检查前删除旧容器或旧镜像。
- 若回滚时旧容器仍保留为 `s5m-agent.rollback.*`，先检查新容器状态，再手动恢复；不要清理该备份容器。
- 上例假设原部署启用了 TUN。若关闭 TUN，应同时按现有配置移除 `--cap-add NET_ADMIN` 和设备映射，不能只删权限而保留 `tun.enable: true`。
- 容器回滚不会回滚新版本对共享 `/data` 写入的数据库/配置变更；升级前必须备份数据，涉及不兼容数据格式时应先验证向后兼容性。

## 9. 故障排查

| 现象 | 检查方法 |
| --- | --- |
| Actions 没有 Artifacts | 检查两个构建 job 是否成功；失败的运行不会产生完整归档 |
| SHA256 校验失败 | 重新下载 ZIP 和 tar；不要导入校验失败的文件 |
| `docker load` 失败 | 检查 tar 是否完整、是否误把 ZIP 当成 tar、磁盘空间是否充足 |
| 容器立即退出 | `docker logs --tail 200 s5m-agent`；检查 Mihomo 配置语法、目录权限和 CPU 架构 |
| 80 页面无法打开 | 检查容器状态、端口映射、主机防火墙/云安全组及 RouterOS VETH/bridge |
| Agent 页面打开但主控离线 | 检查主控健康接口、Agent 日志、主控地址、路由/DNS/时间、注册授权密钥 |
| Mihomo 无法启动 | 查看容器日志和 `/data/config.yaml`；确认配置可被当前 Mihomo 版本接受 |
| RouterOS 无法导入/启动 | 确认设备支持容器、架构匹配、空间足够，并以当前 RouterOS 版本的官方文档核对本地导入流程 |

## 10. 上线前检查表

- [ ] 主控 `s5m-server` 和 `mihomo` 服务正常，健康接口成功。
- [ ] GitHub Actions 对应提交的 amd64、arm64 构建和 smoke test 全部成功。
- [ ] 下载的 tar 已通过 SHA256 校验。
- [ ] Agent 容器运行稳定，Mihomo 版本可显示。
- [ ] `/data` 使用持久化存储，重启容器后配置仍在。
- [ ] Agent 绑定主控，持续心跳并显示在线。
- [ ] 80/TCP 仅对管理网开放；7890 未发布；8088/TCP 没有映射或公网暴露。
- [ ] 默认 Agent 的 TUN 配置与 `NET_ADMIN`、`/dev/net/tun` 权限一致；关闭 TUN 时同时移除权限。
- [ ] 已验证重启恢复、升级和回滚流程。
