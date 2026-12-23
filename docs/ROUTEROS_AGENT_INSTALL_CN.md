# S5M-Agent RouterOS 安装与部署手册

本文适用于在 MikroTik RouterOS 的 Container 功能中部署 S5M-Agent RouterOS 专用镜像。当前示例版本为 **2.0.1**。

- 镜像：`ghcr.io/tony855/s5m-agent-routeros:2.0.1`
- 仓库构建定义：[`agent/Dockerfile.routeros`](../agent/Dockerfile.routeros)
- 一键升级脚本：[`scripts/routeros/update-s5m-agent-2.0.1.rsc`](../scripts/routeros/update-s5m-agent-2.0.1.rsc)
- RouterOS 官方容器手册：[MikroTik Container](https://manual.mikrotik.com/docs/containers/)

> **发布前提：** 只有在 GitHub Actions 已成功构建并推送该 GHCR tag 后，才能安装或升级。合并代码、创建工作流运行记录，不代表镜像已经发布。若 GHCR 尚无 `2.0.1`，先不要执行升级。

## 1. 镜像说明与适用范围

RouterOS 专用镜像由 Agent 和 Mihomo 组成，使用 RouterOS 目标配置：

- 容器内 Agent HTTP 端口：`80`
- Mihomo API：`127.0.0.1:8088`
- Mihomo 工作目录：`/data`
- 容器入口：`/init`
- 镜像包含健康检查脚本。
- 该 RouterOS 镜像不是标准 Linux Docker 镜像；不要套用标准版的 `7890` 端口映射或 Linux systemd 部署脚本。

Dockerfile 声明了 `/data` 为容器卷。升级前必须确认当前设备上数据实际落盘位置、`root-dir` 和所有挂载配置。不要假设 RouterOS 配置备份等同于 Agent 数据备份。

## 2. 部署前检查

在 RouterOS Terminal 执行：

```routeros
/system/resource/print
/system/package/print
/container/print detail
/container/config/print
/container/mounts/print detail
/container/envs/print detail
/interface/veth/print detail
/file/print
```

确认：

1. 已安装并启用 RouterOS `container` package，且设备模式允许 Container。
2. RouterOS CPU 架构受镜像支持。当前镜像构建目标为 AMD64、ARM64；其他架构不要尝试安装。
3. 设备有足够可用内存和存储空间。优先将容器存储放在可靠的外接磁盘，不建议使用设备内置闪存承载大型容器。
4. 记录现有容器的 `remote-image`、`root-dir`、`interface`、`mount`、`mountlists`、`envlist/envlists`、`start-on-boot`、`logging`、入口参数和资源限制。
5. 确认 GHCR 镜像已公开可拉取，或已配置相应 registry 认证。

## 3. 现有容器升级（推荐路径）

本仓库的一键脚本是**现有容器升级脚本**，要求容器名称为 `s5m-agent`。它不会创建新容器，也不会主动删除或重建容器。

### 3.1 先备份 RouterOS 配置

```routeros
/system/backup/save name=s5m-agent-before-2.0.1
/export file=s5m-agent-before-2.0.1
```

检查备份文件：

```routeros
/file/print where name~"s5m-agent-before-2.0.1"
```

### 3.2 备份容器数据

RouterOS 的系统备份和 `export` 主要用于恢复 RouterOS 配置，不等于完整 Agent 数据备份。

如果当前容器数据位于 `root-dir`，建议在有足够空间的外接磁盘上，先导出包含 root-dir 内容的 OCI 归档。以下示例中的 `disk1` 必须替换为设备实际挂载的外接磁盘名称：

```routeros
/container/save s5m-agent file=disk1/s5m-agent-before-2.0.1.tar commit
```

该命令在后台写入归档。执行后检查文件大小，等待文件大小停止增长，再继续升级：

```routeros
/file/print detail where name~"s5m-agent-before-2.0.1.tar"
```

归档可能较大；空间不足时不要执行。保存的 OCI 归档包含 RouterOS 容器附加信息，恢复时仍需按现场记录检查网络接口、挂载和容器参数。

### 3.3 导入并执行一键升级脚本

将仓库中的脚本下载到本地：

```text
https://raw.githubusercontent.com/Tony855/S5M-Master/main/scripts/routeros/update-s5m-agent-2.0.1.rsc
```

通过 WinBox Files 上传脚本，然后在 RouterOS Terminal 执行（假设上传文件名未改变）：

```routeros
/import file-name=update-s5m-agent-2.0.1.rsc
```

脚本会：

1. 检查是否恰好存在一个名为 `s5m-agent` 的容器。
2. 读取并记录旧镜像引用。
3. 创建 RouterOS system backup 和 export。
4. 仅将现有容器的 `remote-image` 改为目标 tag。
5. 调用 `/container/update` 下载并提取镜像。
6. 输出容器状态、日志和备份文件清单。

脚本不会删除容器、清空 `root-dir`、改写 VETH/IP/路由/NAT、挂载列表或环境变量。RouterOS 对运行中容器的配置变更可能触发重启，升级期间会有服务中断。

### 3.4 等待升级完成并验证

```routeros
/container/print detail where name="s5m-agent"
/log/print where topics~"container"
```

等待下载/提取状态结束。确认容器运行状态和健康检查正常，再检查：

- Agent Web/API 端口是否按现有网络配置可达（RouterOS 镜像容器端口为 80）。
- Agent 是否成功向 S5M-Master 注册/连接。
- Mihomo 是否正常启动，代理配置是否加载。
- 原有数据、挂载目录、环境变量和网络配置仍符合升级前记录。

不要仅凭 `/container/update` 命令返回成功就判定业务恢复。

## 4. 首次安装（需要现场网络参数）

首次安装与升级不同：新容器必须绑定实际存在的 VETH、root-dir、挂载和环境变量配置。本仓库不预设用户路由器的网络地址，也不会自动创建或覆盖防火墙规则。

先完成第 2 节检查，按设备实际情况准备：

- 一个已配置 IP 地址、路由和防火墙策略的 VETH 接口。
- 一个外接磁盘上的独立容器 root-dir 路径。
- S5M-Agent 所需的持久化目录挂载和环境变量列表（若部署方案使用）。
- 到 S5M-Master 的网络连通性。

示例命令仅展示结构，**必须先将示例值替换为本机真实配置，不可原样粘贴**：

```routeros
/container/add \
    name=s5m-agent \
    remote-image=ghcr.io/tony855/s5m-agent-routeros:2.0.1 \
    interface=<现有VETH名称> \
    root-dir=<外接磁盘>/containers/s5m-agent \
    start-on-boot=yes \
    logging=yes
```

下载/提取完成后检查容器状态，再按现场配置启动：

```routeros
/container/print detail where name="s5m-agent"
/container/start s5m-agent
```

如果该镜像需要访问私有 GHCR 仓库，先在 RouterOS Container registry 配置中设置正确的 registry URL 和凭据；不要把访问令牌写入公开脚本、命令历史或工单。

**不要在首次安装时猜测或照搬其他路由器的 VETH、IP、网关、NAT、mounts 或 envlists。** 如需生成适配本机的一键首次安装脚本，必须先取得本机上述配置输出。

## 5. 故障处理与回滚

### 镜像拉取失败

- 检查 GHCR tag 是否确实存在、是否公开可拉取。
- 检查 DNS、默认路由、HTTPS 出站和 registry 认证。
- 检查 RouterOS 日志及剩余存储空间。
- 不要删除容器或 root-dir 来“重试”。

### 更新后容器未启动或健康检查失败

先保留现场并收集：

```routeros
/container/print detail where name="s5m-agent"
/log/print where topics~"container"
/file/print
```

不要连续重复执行 update，也不要直接删除原容器。

### 恢复旧版本

使用升级前记录的旧镜像引用。只有在确认旧 tag 仍可拉取时，才将现有容器的 `remote-image` 改回旧值并执行更新。若容器文件系统数据也发生变化，应依据升级前 OCI 归档制定恢复步骤；恢复归档可能需要重新创建容器，必须先完整记录原容器网络、挂载和环境参数，不能盲目执行 remove/add。

## 6. 安全边界

- 不要执行 `/container/remove` 作为常规升级步骤。
- 不要删除旧 `root-dir` 或挂载目录。
- 不要将 Linux Docker 的 `docker pull/run` 命令用于 RouterOS 原生终端。
- 不要将标准 Agent 镜像的端口映射（例如 7890）套用到 RouterOS 专用镜像。
- 升级前确认镜像发布状态；代码合并不代表镜像已推送。
- 首次安装、升级、数据恢复是三个不同流程，不应使用同一组未经核实的网络参数。

## 7. 官方参考

- [MikroTik RouterOS Container 文档](https://manual.mikrotik.com/docs/containers/)
- [MikroTik RouterOS Container CLI 参考](https://manual.mikrotik.com/docs/cli-reference/container/)
