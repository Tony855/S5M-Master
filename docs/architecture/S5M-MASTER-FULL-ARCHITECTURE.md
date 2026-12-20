# S5M-Master 全仓架构与 Native 安装审计基线

> 状态：以当前 `main` 分支代码为准。本文记录已落地架构和明确的兼容边界；历史迁移分支及旧 PR 状态不再作为当前实现依据。

## 1. 系统边界

- `server/`：S5M-Server 主控控制面，Go HTTP API、Web 管理界面、PostgreSQL 持久化、Agent WebSocket 控制通道。
- `agent/`：迁移分支中的 Agent 执行面源码；独立进程和 OCI 镜像，负责节点本机 Mihomo 运行、配置事务、状态上报和命令执行。
- `server/migrations/`：主控 PostgreSQL schema 演进；主控数据库为 `s5m_master`。
- `.github/workflows/`：主控验证、Agent 验证、Server 镜像和 Agent 镜像的独立工作流。
- `scripts/`：源码获取、Native 安装、PostgreSQL 测试、发布契约及部署辅助脚本。

**Native 主控边界：** 只安装 S5M-Server、PostgreSQL 17 和可选 HTTPS 入口；不得下载、安装、启用或启动 Agent、Mihomo、SmartDNS 或 Docker。Mihomo 由远端 Agent 节点运行。

## 2. 目标运行时架构

```mermaid
flowchart TB
  subgraph Admin["管理员 / 浏览器"]
    UI["Web 管理界面（嵌入 server 二进制）"]
  end

  subgraph Controller["S5M-Master：主控控制面"]
    HTTP["Go HTTP API / Auth / WebSocket"]
    APP["应用服务：节点、代理资源、策略、授权、命令"]
    APPLY["V2 配置事务：generation / SHA-256 / ACK / activation"]
    REVOKE["授权撤销：持久化事件 / epoch / ACK / fail-closed"]
    DB[("PostgreSQL 17：s5m_master")]
    HTTP --> APP
    APP --> APPLY
    APP --> REVOKE
    APP <--> DB
    APPLY <--> DB
    REVOKE <--> DB
  end

  subgraph Nodes["远端节点设备（每台独立）"]
    WS["Agent：认证 WebSocket 客户端"]
    TX["V2 配置事务与本地持久化"]
    CORE["Mihomo 内核"]
    NET["节点代理流量 / TUN / DNS"]
    WS --> TX --> CORE --> NET
    CORE --> WS
  end

  UI <-->|HTTPS / API / browser WS| HTTP
  WS <-->|心跳、遥测、配置、命令、ACK| HTTP
```

## 3. Agent 配置与授权主流程

```mermaid
sequenceDiagram
  participant UI as 管理员 UI
  participant S as S5M-Server
  participant DB as PostgreSQL
  participant A as Agent
  participant M as 节点 Mihomo

  UI->>S: 保存指定节点配置草稿
  S->>DB: 校验并持久化草稿（不创建 Apply generation）
  UI->>S: 管理员显式点击“应用配置”
  S->>DB: 捕获授权 revision，校验并创建不可变快照
  S->>DB: 分配单调递增 config_generation
  A->>S: config.request（认证 WebSocket）
  S->>DB: 读取 pending 快照或当前 active generation
  alt 存在 pending 快照
    S-->>A: config.sync（快照 request ID + generation + SHA-256 + YAML）
  else 没有已批准快照
    S-->>A: config.not_approved（不创建 generation）
  end
  A->>A: 校验代际、摘要、授权与本地事务状态
  A->>M: 应用节点配置
  M-->>A: 运行状态
  A->>S: config.ack（generation / applied hash / 状态）
  S->>DB: 持久化 ACK
  A->>S: config.activated（就绪后第二阶段回执）
  S->>DB: 持久化 activation receipt
  S-->>UI: 发布节点配置状态
```

授权撤销为独立安全通道：主控先持久化撤销事件和 epoch，Agent 必须在本地建立 fail-closed fence 后 ACK；清除 fence 必须通过独立、可验证的授权恢复流程，不能用普通心跳或旧配置 ACK 代替。

## 4. Native 安装流程（当前实现）

```mermaid
flowchart TD
  A["scripts/install.sh：root / ref 校验 / 全局 flock"] --> B["获取源码并解析固定 commit"]
  B --> C["00-preflight：环境、端口、旧配置、PGDG 状态快照"]
  C --> D["PGDG keyring / sources 配置、APT 依赖与 PostgreSQL 17 检查"]
  D --> E["20-transaction：数据库/文件/systemd/TLS 快照并启用回滚"]
  E --> F["创建缺失数据库角色与 s5m_master"]
  F --> G["30-runtime：环境配置、go mod download、隔离 PG17 测试、编译"]
  G --> H["安装主控二进制与 systemd unit"]
  H --> I{"是否配置 HTTPS？"}
  I -->|是| J["40-https：复用现有证书或 Nginx + Certbot"]
  I -->|否| K["HTTP 入口"]
  J --> L["主控健康检查"]
  K --> L
  L -->|成功| M["50-finalize：提交安装并保留 PGDG 配置"]
  L -->|失败| N["事务回滚；退出处理器恢复原 PGDG 文件/权限"]
```

Native 当前实际路径：

| 内容 | 目标路径 |
|---|---|
| 源码仓库 | `/root/S5M-Master`（主控源码位于 `server/`） |
| 主控程序 | `/opt/S5M-Server/S5M-Server` |
| 配置 | `/etc/s5m-master-server.env` |
| 运行数据 | `/var/lib/s5m-master-server` |
| 安装回滚备份 | `/var/backups/s5m-server-install-<时间戳>.<随机后缀>` |
| systemd | `s5m-server.service` |

预检查会安装系统依赖并启动/检查 PostgreSQL；失败恢复目前针对 PGDG keyring、PGDG source 文件及 keyring 目录元数据，不承诺回滚 apt 已安装的软件包或 PostgreSQL 服务状态。成功完成最终健康检查后才保留新的 PGDG 配置。

## 5. 构建与发布边界

```mermaid
flowchart LR
  SRC["S5M-Master 唯一源码仓库"]
  SERVER["server/"]
  AGENT["agent/"]
  SVCI["Server tests / PostgreSQL 17 CI"]
  ACI["Agent Go / shell / runtime CI"]
  SIMG["Server image workflow"]
  AIMG["Agent image workflow"]
  SRC --> SERVER --> SVCI --> SIMG
  SRC --> AGENT --> ACI --> AIMG
  SIMG --> SREG["ghcr.io/tony855/s5m-server"]
  AIMG --> AREG["独立 Agent OCI 包身份"]
```

测试 CI 与镜像构建/发布必须分离。普通 PR 只运行验证；镜像构建和推送必须由独立、明确的手动发布入口触发。Server 与 Agent 镜像不得混用 Dockerfile、build context 或包身份。

## 6. 本轮确认的审计问题

| 级别 | 当前代码事实 | 风险 / 必须处理 |
|---|---|---|
| P0 | Native 安装阶段包含 `10-mihomo.sh`，会自动下载主控机 Mihomo | 已处理：安装阶段与文件已删除，入口不再调用该阶段 |
| P0 | `30-runtime.sh` 创建并启用 `mihomo.service`，生成 Mihomo 配置与密钥 | 已处理：不再创建主控 Mihomo 配置/服务；旧服务与配置原样保留 |
| P0 | 主控 `handlers.go`、`mihomo_update_task.go`、`mihomo.go` 保留控制器本机 Mihomo 状态/更新路径 | 已处理：删除本机状态、流量、更新 API/UI/WebSocket 任务；Agent 远程更新保留 |
| P1 | `20-transaction.sh`、锁包装器、tmpfiles、恢复脚本仍围绕 Mihomo 更新锁和恢复标记 | 已处理：删除本机更新锁、恢复标记、锁包装器及对应脚本 |
| P1 | Native 实际路径与旧版目标目录文档不同 | 已修正：本文和部署手册统一记录当前真实路径；不擅自迁移现有数据目录或二进制布局 |
| P1 | 旧安装文档曾要求检查主控本机 Mihomo 服务 | 已修正：Native 安装后核验只检查 S5M-Server；Agent Mihomo 仍由节点独立管理 |
| P0 | 旧环境文件迁移与 PostgreSQL 凭据检查顺序曾不一致 | 已修正：`00-preflight.sh` 在 PostgreSQL 检查前读取并复制旧环境文件；原文件保留，已有角色凭据只验证、不改写 |
| P1 | `00-preflight.sh` 同时承担系统依赖、PGDG 配置、数据库角色/密码、端口与 HTTPS 探测 | 阶段职责过重；应拆成可独立测试的 preflight / PostgreSQL / network-TLS 阶段 |
| P1 | 现有管理员凭据 helper 只生成/保留密码并写入 root-only 文件；代码检索未发现首次登录强制改密状态 | 既定首次改密要求尚无可验证实现；需要补充持久化标志、登录响应与前端强制改密流程，并覆盖升级兼容测试 |
| P1 | PostgreSQL dump 不包含集群级角色 | 当前安装器不修改既有角色密码；已有数据库缺少任一预期角色时 fail-fast，首次创建角色则延后到数据库快照与回滚陷阱就绪之后 |
| P1 | `30-runtime.sh` 同时处理环境配置、密钥、Go download/test/build、systemd 和启动 | 构建、配置和服务编排仍有耦合；当前先保持阶段边界，不扩大拆分范围 |
| P2 | 生产安装曾执行 `go mod tidy` | 已在安装流程收尾中移除；生产构建使用仓库已提交的 `go.mod` / `go.sum`，只执行 download/test/build，CI 仍验证 tidy 不产生清单差异 |
| P2 | `server/internal/app/config.go` 默认指向本机 `127.0.0.1:8088`，并有本机 Mihomo 管理配置 | 已处理：删除 `MIHOMO_API` / `MIHOMO_SECRET` 配置项；Compose 不再部署主控 Mihomo |
| P2 | Agent SmartDNS 历史字段与旧卷文件仍可见 | 运行时已退役；仅保留旧事务日志读取兼容和旧卷不破坏策略，不再提供 SmartDNS 功能 |

## 6.2 Agent SmartDNS / V1 清理进度

Agent 执行面已切换为 Mihomo-only：

- 配置事务仅快照并原子应用 Mihomo 配置、托管路由记录和主控配置哈希；保留事务恢复日志、回滚状态、提交标记和 fail-closed。
- 恢复机制可读取旧版含 `smartdns` 快照字段的事务日志，但只恢复 Mihomo、托管路由和主控哈希；不会在升级时擅自删除旧卷中的 `smartdns.conf` 或其备份。
- 生命周期 schema 升级至 v3，移除 SmartDNS 摘要与镜像能力标识；旧 schema v2 状态会迁移并保留 generation、Applied、ACK、Activation、失败回执及 Locked 状态。
- V1 generation-zero Apply 已拒绝；V2 generation、ACK、Activation、失败回执和授权撤销 Fence 继续保留。授权撤销隔离只停止 Mihomo，并采集 Mihomo 监听/TUN 的网络隔离证据。
- 已删除 SmartDNS runtime、per-client ingress 代码、独立服务/配置变体和专属测试；镜像不再含 SmartDNS 编译开关。Agent 健康检查与默认配置统一为 Mihomo-only。
- 旧数据卷只保留一次性 Mihomo YAML 迁移，用于清除历史本地 DNS 监听和规则；它不是运行时服务，也不再提供 SmartDNS 功能。

**验证状态：** 旧事务日志和 schema v2 生命周期状态已有升级兼容测试；SmartDNS active runtime 与 Apply V1 已从当前主分支退役。此处保留的是历史数据兼容读取，不代表恢复旧运行时。

## 6.1 Native 本机 Mihomo 生命周期清理状态

Native 与 Docker Compose 均只部署 S5M-Server 控制平面和 PostgreSQL；不安装、启动或管理主控本机 Mihomo。已删除主控本机 Mihomo 状态、流量监控和更新 API、浏览器 WebSocket RPC、系统页面入口、更新任务状态机、API 客户端及相关配置字段。

旧主机上既有的 Mihomo 二进制、systemd 服务和配置不会由安装器主动删除或改写；它们仅作为历史遗留资源保留，不再受 S5M-Server 管理。旧本机更新锁、恢复标记检查、锁包装器和恢复脚本已从安装链路移除。

**保留边界：** Agent 节点的 Mihomo 进程健康状态、版本/流量遥测、远程版本查询、更新命令、节点配置模板与 V2 Apply 事务仍然保留；它们属于 Agent 执行面，不属于主控本机内核管理。

## 7. 重构验收门槛

- Native 安装脚本及其依赖不得包含 Mihomo/SmartDNS/Agent/Docker 的安装、启动或服务依赖。
- 升级保留数据库、管理员密码、JWT/Agent 凭据、HTTPS 证书和现有配置；缺失密钥只在首次生成。
- 旧环境文件与旧数据路径有明确、可重复、可回滚的迁移规则。
- PostgreSQL 17 仅创建/管理本仓库数据库和最小权限角色；备份先于 schema 迁移。
- 构建失败或健康检查失败时，旧二进制与旧数据库可恢复；回滚失败必须输出逐项错误，不能伪报成功。
- systemd 仅管理主控进程；服务以非 root 用户运行，环境文件 root-only。
- 安装器具备无交互模式、幂等升级、端口冲突 fail-fast、TLS 复用、健康检查和隔离测试。
- CI 覆盖首次安装、重复安装、旧路径迁移、数据库已存在/不存在、构建失败、启动失败、TLS 失败和回滚失败。
