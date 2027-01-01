> **历史方案（已被后续决策取代）**：本文记录 2026-12-11 的双仓库拆分基线，包含独立 Agent 仓库、SmartDNS 变体和双仓库发布约束。后续用户决策已将 Agent 源码、CI、部署和镜像构建迁回 `Tony855/S5M-Master`，并移除 SmartDNS 活动运行能力。本文仅用于理解历史决策，不再作为当前实施指令。当前事实以 [Agent source of truth](../AGENT-SOURCE-OF-TRUTH.md)、[Agent 部署说明](../AGENT-DEPLOYMENT.md) 和当前 `main` 源码/CI 为准。

# S5M 双仓库精简架构重构方案

- 状态：用户已确认的唯一重构基线；本文件约束后续实施，不代表全部代码已重构
- 适用仓库：`Tony855/S5M-Master`、`Tony855/S5M-Agent-SmartDNS`
- 明确排除：`Tony855/S5M-Server` 仓库；不得对该仓库执行读取、写入、PR、CI、发布或部署操作
- 冻结基线（2026-12-11）：Master main `99724b541a48e94ded43e04a64333be5e5800aae`（337 files）；Agent main `5b1ffe40de14424a08d4d375dad1fd600bb95981`（340 files）
- 目标：职责单一、最少组件、一个功能只有一个权威实现；先收敛边界，再删除重复代码

## 1. 最终架构决策

采用双仓库、双运行时、单协议：

1. **S5M-Master 是唯一控制面**：管理员和用户、Agent 身份/注册/授权、代理节点及授权关系、策略模板和配置生成、任务/命令调度、状态汇总、PostgreSQL、HTTP API、WebSocket 服务端。
2. **S5M-Agent-SmartDNS 是唯一执行面**：注册客户端、WebSocket 客户端、策略接收/校验/应用、Mihomo、可选 SmartDNS、DNS 转发、TUN/路由、运行健康检查、撤权隔离及证据上报。
3. 两边共享稳定的 API/消息/配置协议，不共享另一端的业务实现、数据库 Store、UI、安装器或运行时。
4. Agent 不自行决定授权和代理资源范围；Master 不直接管理 Agent 主机上的进程、路由和防火墙。
5. 两个仓库独立构建、测试、发布；通过协议版本和兼容矩阵配对，不要求两个仓库使用同一 Git SHA。

## 2. 当前架构审计发现

冻结基线时 Master main 为 337 个文件，Agent main 为 340 个文件；两边仍包含 `server/`、`s5m-agent/`、`scripts/`、`.github/workflows/`。两边都存在服务端和 Agent 运行时代码，边界与目标职责仍不一致。

已确认的重复/交叉位置：
- `server/internal/app/agent_websocket.go`
- `server/internal/app/handlers.go`
- `server/internal/app/store.go`
- `server/internal/app/configgen.go`
- `s5m-agent/config_transaction.go`（两个仓库 blob SHA 相同）
- `s5m-agent/config_transaction_recovery.go`（两个仓库 blob SHA 相同）
- `scripts/deploy-s5m-agent.sh`、`scripts/s5m-deploy.sh`
- 双仓库均有 Agent 镜像、服务端测试、安装验证和发布相关 workflow。

这不是简单的“文件数量重复”：两个仓库都可能独立修改相同业务，导致实现分叉、测试重复、镜像来源混淆及发布版本不匹配。

## 3. 仓库所有权与目标目录

### Master 仓库只保留
- `server/`：Master API、认证、授权、Agent 注册、调度、数据库迁移和管理 UI。
- `scripts/master/` 或现有明确的 Master 安装脚本：只负责 Master 安装、升级前置检查和服务运维；不得部署 Agent 容器。
- `docs/architecture/`：系统总架构、协议规范、数据库模型和跨仓库兼容政策。
- Master 专属测试、CI、Release。

Master 不再保留 Agent 的 Go runtime、Agent Dockerfile、Agent Compose、Agent healthcheck、Agent init/service 文件、Agent 镜像发布 workflow 和 Agent 节点部署菜单。

### Agent 仓库只保留
- `s5m-agent/`：唯一 Agent Go runtime、状态机、配置校验/应用、Mihomo/SmartDNS 集成、健康检查。
- `s5m-agent/smartdns/`：SmartDNS 专属配置和服务定义。
- `s5m-agent/routeros/`：RouterOS 专属运行适配；不复制普通 Linux TUN/路由逻辑。
- `scripts/agent/` 或现有 Agent 部署脚本：唯一 Agent 安装/升级入口、镜像身份校验、数据目录策略。
- Agent 专属测试、CI、镜像构建和 Release。

Agent 仓库不再保留 Master 的 `server/`、Master 数据库迁移/Store、管理 UI、Master 安装器、Master 专属服务端测试和 Master Release 工作流。

### 共享内容
共享的是协议定义及兼容测试向量，不复制完整业务代码。优先以版本化、机器可读的协议 schema/fixture 为中心；暂不新增第三个共享代码仓库。若短期需要双仓库各存一份 schema，CI 必须校验字节一致或同一协议版本兼容，不允许各自扩展私有字段后声称兼容。

## 4. 最小运行时组件

### Master
- 一个 Go 服务进程。
- 一个 PostgreSQL 17 数据库。
- 一个 HTTP API + 一个 WebSocket 服务端。
- 一个管理 Web UI。
- 一个轻量任务/Outbox worker（仅当现有异步命令可靠性确实需要时，优先同进程运行，不另建微服务）。
- 不新增 Redis、消息队列、独立微服务或第二套数据库，除非有可测量的容量/可靠性需求。

### Agent
- 一个 Agent 进程。
- 一个 Mihomo 进程。
- 一个可选 SmartDNS 进程（仅 SmartDNS 镜像）。
- 由现有 s6 管理进程生命周期。
- 一个数据目录 `/data`，保存身份、配置、单调版本状态和必要运行记录。
- 不引入额外常驻控制服务；宿主机 ingress/egress 辅助服务默认关闭，仅在特定部署模式被明确启用并通过现场验收时使用。

## 5. 三种 Agent 交付变体

保留三种明确的交付目标，不复制三套业务逻辑：

1. **Linux + SmartDNS**：Agent + Mihomo + SmartDNS；SmartDNS 是可选服务能力。
2. **Linux No-SmartDNS**：同一 Agent runtime 的无 SmartDNS 构建；不安装、不启动、不探测 SmartDNS。
3. **RouterOS**：同一协议和核心 Agent 行为，采用 RouterOS 专属服务/网络适配；RouterOS 主机仍由 RouterOS 路由/防火墙管理，不执行 Linux 宿主机路由或 iptables。Agent 容器内部可在真实 `/dev/net/tun` 与 TUNSETIFF 能力验证通过后使用 Mihomo gVisor TUN，并由容器自己的 Linux 网络命名空间管理。

变体差异通过 capability manifest 明确声明。Master 根据能力拒绝不支持的命令，不用大量散落的镜像名称判断业务能力。只保留必要的构建参数和少量适配点，不为三个变体复制整套状态机。

## 6. 核心业务流程

### 注册与授权
1. Agent 使用设备专属注册凭据通过 HTTPS 注册。
2. Master 验证凭据并绑定稳定 `agent_id`；`machine_code` 仅作为兼容/展示标识。
3. 授权关系由 Master 管理；采用明确的 Agent-Proxy 多对多授权关系。
4. 注册成功不等于策略已生效；绑定、授权、Apply、Applied、Activated 状态分别展示。

### 配置下发与应用
1. Master 为目标 Agent 生成目标专属配置快照，包含协议版本、能力、generation、request_id 和摘要。
2. Agent 验证身份、版本、摘要、能力和授权范围。
3. Agent 执行必要的静态校验，再应用配置并进行最小运行探测。
4. Agent 回报 Applied；Master 校验身份、request_id、generation 和摘要后记录。
5. 达到策略生效条件后回报 Activated。Master 不得把“已发送”或“已保存”显示为“已应用/已生效”。
6. 任一步失败立即停止后续步骤，记录失败阶段和可诊断错误；不得报告成功。

### 撤权与隔离
- Master 是撤权状态和撤权事件的唯一权威来源。
- Agent 对撤权事件做身份、epoch/revision 和事件 ID 校验，持久化 Fence，并停止被撤销资源的数据面转发。
- 隔离必须以进程、监听端口、TUN、路由、DNS 劫持及防火墙检查作为证据，不能仅以进程退出作为成功。
- ACK 只确认精确事件和隔离证据；普通 Apply/心跳/注册不能清除 Fence。
- Fence 清除必须遵循独立、一次性、绑定当前撤权事件的授权协议；不把普通配置更新当作解锁。
- 不扩展复杂的恢复票据/恢复服务；先确保基本在线投递、离线重连、幂等事件和明确失败状态可靠。

## 7. 明确删除或收敛的重复功能

- 两仓库中重复的 Master 服务端源码：最终只保留在 Master。
- 两仓库中重复的 Agent runtime 源码：最终只保留在 Agent。
- 重复部署入口、重复镜像身份校验、重复 Release workflow：每种职责只保留一个权威入口。
- 重复的 API handler、Store、配置生成器、WebSocket 业务处理：按控制面/执行面归属拆开，不做机械覆盖。
- 重复测试：单仓库测试本仓库实现；跨仓库协议测试只校验协议兼容，不复制完整服务端测试套件。
- 重复文档：Master 维护系统架构和协议规范；Agent 维护执行行为、镜像和部署手册；其他文档链接到权威来源。
- 删除没有调用方、没有产品价值、没有独立验收标准的死代码和过度抽象。

## 8. 回滚功能移除政策（强制）

按照用户明确要求，两个允许仓库的重构目标中不保留任何自动/手动回滚功能，包括配置版本回滚、失败自动恢复旧配置、部署/镜像/Mihomo/MMDB 更新回滚、事务恢复日志驱动的旧状态恢复、回滚 API/UI/菜单和仅服务于回滚的测试/文档。

统一失败语义：
1. 失败即停止，不执行后续步骤。
2. 不切换回旧镜像、旧配置或旧版本。
3. 不恢复旧文件快照，不自动重放旧状态。
4. 保留现场和诊断日志，报告失败阶段、错误和受影响组件。
5. 对可能导致数据面泄漏的策略应用失败，保持 fail-closed；控制面修复通道保持可用。
6. 必须保留原子写入、文件权限检查、输入验证、数据完整性校验和必要的临时文件清理；它们不是回滚功能。
7. 不删除用户已有数据库备份或历史文件，不执行破坏性数据清理；只移除程序中的回滚能力和入口。

## 9. DNS 与网络功能的精简原则

- 默认路径只保留清晰、可解释的 DNS 处理链：客户端请求 -> SmartDNS（如有）-> Mihomo DNS/代理策略 -> 上游。
- No-SmartDNS 不得引用 SmartDNS 监听地址或启动 SmartDNS。
- RouterOS 主机使用自身网络栈和 RouterOS 路由/防火墙适配，不共享 Linux 宿主机 TUN/iptables 管理代码；Agent Alpine 容器内部可在能力探测通过后使用 Mihomo gVisor TUN，并由容器网络命名空间管理。
- 基础 DNS 分流、代理策略、IPv4/IPv6 和故障 fail-closed 属于核心功能。
- per-client ingress、宿主机 ingress/egress controller、证据采集和实验室网络仿真属于可选高级能力；默认不安装、不启动，不阻塞普通节点的基本部署。
- 仅在确有真实用户场景和可重复验收时保留高级能力；不再叠加新的策略层、守护进程或复杂状态机。

## 10. CI、构建和发布边界

### Master CI
- Go 单元/集成测试。
- PostgreSQL 17 migration、权限和数据模型测试。
- API/授权/注册/Apply/ACK/撤权协议测试。
- 管理 UI 构建与基本交互测试。
- Master 安装器语法、幂等和健康检查测试。
- 不构建或发布 Agent 镜像。

### Agent CI
- Go 单元测试和竞态测试。
- Linux SmartDNS / No-SmartDNS 镜像构建与运行验收。
- RouterOS 镜像构建和平台适配测试。
- Mihomo/SmartDNS DNS、端口、TUN、路由、fail-closed 测试。
- Agent 部署脚本、数据目录和镜像身份测试。
- 不构建或发布 Master 服务端。

### 配对验收
- 每次候选版本明确记录 Master SHA、Agent SHA、协议版本和镜像 digest。
- 先运行双方各自 CI，再运行最小配对测试：注册、授权、下发、Apply、ACK、撤权、Fence、隔离。
- CI 通过不等于生产验收通过；真实网络/宿主机行为单独记录。
- 不自动部署生产环境，不自动发布正式版本或镜像。

## 11. 分阶段重构顺序

### Phase 0 — 冻结基线与盘点
- 已冻结两边 main SHA 和 Git tree 文件数（见文件头）；旧基线 SHA 已废弃。
- 已完成核心目录、CI 工作流、API 路由和数据库迁移的基线盘点：Master `server/` 93 个文件、44 个唯一 HTTP API 路由、4 个 SQL migration；Agent 仓库仍含 `server/` 92 个文件、44 个唯一 HTTP API 路由、2 个 SQL migration。冻结时 Master 有 6 个 workflow，Agent 有 13 个 workflow。逐文件差异和调用方迁移归 Phase 2，不在 Phase 0 重复展开。
- 逐个路径建立唯一所有者清单，并确认当前调用方和构建依赖。
- 本阶段不删除运行时代码、不改变运行行为；CI 所有权迁移仅在基线记录完成后进入 Phase 1。

### Phase 1 — 先拆 CI 和发布责任
- Master workflow 只验证/发布 Master。
- Agent workflow 只验证/发布 Agent 镜像。
- 清理错误的 paths 触发条件、重复发布 job 和交叉源码打包。
- 在源码移动完成前，先确保两个仓库各自构建目标明确。

### Phase 2 — 收敛源码所有权
- 以 Master main 为服务端唯一来源；Agent main 为 Agent runtime 唯一来源。
- 对照文件差异逐个迁移必要修复，不覆盖掉任一边独有的安全检查。
- Agent 仓库移除 Master 服务端源码和 Master 专属测试/安装器。
- Master 仓库移除 Agent runtime、镜像构建和节点部署代码。
- 每一批只做单一职责的窄 PR。

### Phase 3 — 收敛协议和状态机
- 统一 Agent ID、machine code 兼容规则、protocol version、capability、generation、request ID、digest 和 ACK 语义。
- 统一授权/撤权的 revision、epoch、event ID、Fence 与证据格式。
- 删除重复 handler/状态逻辑；不新增微服务。

### Phase 4 — 移除回滚与过度复杂功能
- 按第 8 节清单移除回滚路径和 UI/API。
- 精简配置 Apply：验证 -> 应用 -> 探测 -> ACK；失败停止。
- 审核高级 DNS/宿主机 controller，只保留有实际调用和验收的能力。
- 清理孤立函数、重复测试、废弃文档和菜单。

### Phase 5 — 双仓库配对验收
- 双方单仓库 CI 全通过。
- Linux SmartDNS、Linux No-SmartDNS、RouterOS 变体分别通过其适用测试。
- 配对验证注册、授权、配置应用、ACK、撤权和数据面隔离。
- 对未通过项明确阻断，不通过放宽检查或伪造健康状态。

### Phase 6 — 文档与发布收口
- README、目录索引、部署手册各自只说明本仓库职责。
- 发布记录写明两端兼容版本、SHA、镜像 digest 和升级要求。
- 只有用户另行授权后才进行生产部署、正式 Release 或镜像发布。

## 12. 每批 PR 的完成标准

- PR 只涉及一个仓库和一个明确职责；跨仓库变更拆成配对 PR。
- 先检查完整 diff 和调用关系，不因文件名相同就删除。
- 所有受影响单测、集成测试、shell/python 检查和镜像构建通过。
- 检查不存在重复 API 路由、重复 workflow 触发、重复镜像名和失效文档链接。
- 精确 SHA 上的必需 CI 全通过；跳过项必须说明原因。
- 合并前检查目标分支最新状态和冲突；合并后再次核对目标 SHA。
- 不将“已设计”“已提交”“CI 通过”“已合并”“生产验收”混为一谈。

## 13. 明确不做的事情

- 不把两个仓库合并成一个仓库。
- 不引入微服务、Redis、消息队列或第三套共享代码仓库。
- 不复制一整套 Master 业务到 Agent。
- 不让 Agent 管理授权真相或任意选择代理节点。
- 不让 Master 直接操纵节点的系统进程和路由。
- 不把实验室脚本当成生产功能。
- 不为了追求抽象而增加框架、插件层或多层配置系统。
- 不对 `Tony855/S5M-Server` 仓库执行任何操作。
- 不进行生产部署、正式发布或镜像发布，除非用户另行明确授权。

## 14. 后续执行默认规则

此方案作为后续 S5M 双仓库重构的默认架构基线。后续用户说“继续/下一阶段”时，按上述阶段顺序推进，不再反复询问已明确的架构选择。遇到代码与方案冲突时，先审计调用方、协议和测试，再用窄 PR 修正；不擅自扩大功能范围。

每次进度报告必须分别列出：已审计、已修改、已验证、已合并、阻塞项，以及剩余阶段和总体进度。未实际执行的工作不得标记为完成。


---

## 15. Phase 0 — 实际仓库基线审计（2026-12-10）

### 15.1 冻结的 main 基线

- Master main：`1aa4c97424e4b23f21df7beebb1ec585f6f0116c`
- Agent main：`fdd5e98b31a3636fa89e2373cf94cf850f4d7b86`
- 两边递归 Git tree 均为 344 个文件，tree 未截断。

### 15.2 文件重叠统计（按 path 和 Git blob SHA）

| 指标 | 数量 |
|---|---:|
| Master 文件 | 344 |
| Agent 文件 | 344 |
| 两边共同路径 | 296 |
| 共同路径中 blob 完全相同 | 206 |
| 共同路径中 blob 不同 | 90 |
| 仅 Master 存在 | 48 |
| 仅 Agent 存在 | 48 |

按目录分布：

| 目录 | 完全相同 | 内容不同 |
|---|---:|---:|
| `server/` | 54 | 29 |
| `s5m-agent/` | 83 | 11 |
| `scripts/` | 54 | 29 |
| `docs/` | 6 | 10 |
| `.github/workflows/` | 5 | 8 |

### 15.3 已确认的权威来源线索

- Agent 仓库 README 明确声明：该仓库拥有 Agent runtime、SmartDNS/Mihomo 集成、Agent 镜像和节点部署工具；Master 控制器只从 Master 仓库维护和安装。
- Agent 仓库 `scripts/install.sh` 与 `scripts/install-server.sh` 已是弃用提示，要求从 Master 仓库安装控制器。
- Agent 仓库 Agent 镜像 README/部署脚本以 `ghcr.io/tony855/s5m-agent-smartdns`、`ghcr.io/tony855/s5m-agent-no-smartdns` 为目标，并声明 OCI source 为 Agent 仓库。
- Master README 仍描述统一源码仓库，并指向 `ghcr.io/tony855/s5m-master-agent-smartdns` / `s5m-master-agent-no-smartdns`，还称 Agent 仓库是 legacy。该描述与 Agent 仓库 README、部署脚本及双仓库分工冲突，属于 P0 文档/镜像身份一致性问题。
- 因此本方案的权威归属应固定为：Master 仓库拥有控制面；Agent-SmartDNS 仓库拥有 Agent 执行面和 Agent 镜像。Master 内的 Agent 目录是待清理副本，不应反过来把 Agent 仓库降为 legacy。
- Master 中独有的控制面 migrations、数据库、安装器属于 Master；Agent 中独有的 host-egress 及 Agent 网络执行适配需先做实际功能必要性审查，不得因“目录不对称”直接删除。

### 15.4 重点分叉风险

- `server/internal/app` 在两个仓库都存在；Agent 仓库中的副本不是 Agent runtime 的合理组成部分，最终应删除，但需先检查 Agent CI、Docker build context、source archive 和测试是否还依赖它。
- `s5m-agent/` 两边都存在；Agent 仓库应为唯一权威来源。Master 中 83 个相同文件可以在确认 Master 镜像/发布 workflow 已停止依赖后删除；11 个差异文件必须逐项比较并迁移必要修复。
- 两边 `scripts/` 含有重复部署入口和不同版本实现。Agent 仓库的 `deploy-agent.sh` 与 `deploy-s5m-agent.sh` 都属于 Agent 部署范围，先合并入口职责再决定是否保留兼容 wrapper；`s5m-deploy.sh` 还包含旧容器回滚逻辑，按第 8 节政策移除。
- 两边的 workflow 中有 5 个相同、8 个同名但不同内容。Agent 镜像工作流必须只留在 Agent 仓库；Master workflow 不得继续因 Agent 路径变化触发 Agent 构建。
- Agent 仓库中 48 个独有路径包括 host-egress 控制器和测试。它们是否属于可选宿主机网络能力，需要依据安装入口、默认启用状态、生产依赖和验收证据决定；不允许在未完成依赖审计前直接移除。

### 15.5 本阶段完成与未完成边界

已完成：
- 两个 main SHA 冻结。
- 完整 Git tree 读取且未截断。
- 344/344 文件数及 296/206/90/48/48 重叠统计。
- 主要目录归属和 README/镜像命名冲突确认。
- 发现旧部署脚本回滚实现的具体路径。

仍待完成：
- 对 90 个分叉路径逐项做差异和调用方审计。
- 检查 Docker build context、source archive、release workflow 对交叉目录的真实引用。
- 核对所有脚本入口、下载 URL、GHCR package、OCI source 和镜像 digest 的唯一归属。
- 核对 API 路由、数据库迁移和 Agent runtime 的跨仓库依赖。
- 生成最终逐路径所有权清单后，才能开始 Phase 1 的实际代码拆分。

本次 Phase 0 只更新了架构文档，没有修改运行时代码、镜像、CI workflow、部署或生产环境。


## 16. Phase 0 — 第二轮差异、构建与回滚审计（2026-12-10）

### 16.1 再次核验的基线

本轮重新读取两个仓库 main 的递归 Git tree，SHA 与冻结基线一致，均未变化：

- Master：`1aa4c97424e4b23f21df7beebb1ec585f6f0116c`
- Agent：`fdd5e98b31a3636fa89e2373cf94cf850f4d7b86`

文件统计仍为 344 / 344；共同路径中 90 个 blob 不同，Master 独有 48 个，Agent 独有 48 个。90 个差异按路径分布为：

| 路径范围 | 差异数 | 初步归属判断 |
|---|---:|---|
| `.github/workflows/` | 8 | 必须按构建目标拆分；Agent 镜像工作流归 Agent |
| `scripts/` | 29 | 混合 Master/Agent/实验室脚本，逐入口核对调用方 |
| `s5m-agent/` | 11 | Agent runtime 权威来源归 Agent |
| `server/` | 29 | Master 控制面权威来源归 Master |
| `docs/` | 10 | 按协议/控制面/执行面拆分权威文档 |
| 根目录及 `docker/` | 3 | 按镜像构建和运行职责归属 |
| **合计** | **90** | 不允许按 blob 差异直接覆盖或删除 |

### 16.2 已由实际文件确认的 P0 发布边界冲突

- Master 的 `README.md` 仍把仓库描述为 Server + Agent 统一源码，并公开 `s5m-master-agent-smartdns` / `s5m-master-agent-no-smartdns` 镜像。
- Agent 的 `README.md` 明确声明 Agent runtime、SmartDNS/Mihomo 集成、Agent 镜像和节点部署工具归 Agent 仓库，并明确 Controller 只从 Master 仓库维护。
- 两边同名 `.github/workflows/release.yml` 都是 Agent 镜像发布工作流；两边同名 `s5m-agent-smartdns.yml` 都在构建 Agent 镜像。Master 版本仍引用根目录构建上下文 `context: .`，并对 `scripts/s5m-deploy.sh` 的回滚行为做断言。
- Master 的 `.github/workflows/s5m-agent-smartdns.yml` 和 Agent 的对应 workflow 在同一测试主题上存在内容分叉：Master 仍包含 Agent 部署回滚测试及更多镜像运行验证步骤，Agent 版本的步骤数量/内容不同。
- 两个仓库的 `s5m-agent/Dockerfile.smartdns` 内容仅有小幅分叉，但镜像唯一来源应是 Agent 仓库；不能继续从 Master 构建第二份 Agent 镜像。
- 这证明当前问题不仅是 README 文字不一致：Master 的 CI/Release 仍实质构建并验证 Agent。Phase 1 的第一批工作必须先停止 Master 对 Agent 镜像的构建/发布责任，并确保 Agent 自身构建可独立完成；不能先删目录再修 CI。

### 16.3 Agent 部署入口与脚本重复

在 Agent main 中确认：
- `scripts/s5m-deploy.sh` 包含旧容器暂存、`restore_previous()`、`rollback_on_exit` 和 EXIT trap。
- `scripts/deploy-agent.sh` 包含旧容器/数据目录备份、恢复函数及失败时自动恢复。
- `scripts/deploy-s5m-agent.sh` 同样包含容器恢复、数据归档恢复和多条 rollback 分支，功能范围明显重叠。
- 两个部署入口（`deploy-agent.sh` 与 `deploy-s5m-agent.sh`）不能仅因名字相近就直接删除其一；需要先对菜单入口、下载 URL、配置文件、调用方和镜像选择行为做完整调用图，再收敛为一个主入口，必要时保留薄兼容 wrapper。
- `scripts/tests/deploy-s5m-agent-rollback.sh`、部署 workflow 中的 rollback fault-injection / rollback assertions，都是待移除回滚功能的测试依赖，必须与实现同步更新，不能留下反向要求回滚的 CI。

### 16.4 Mihomo 与配置事务恢复的关键风险

- 两个仓库都存在 `scripts/recover-mihomo-update.sh`；其职责是读取中断更新标记、验证备份摘要并把旧 Mihomo 二进制恢复到安装路径。这是明确的版本回滚能力，按用户要求应移除。
- Agent 的 `s5m-agent/config_transaction.go` 与 `config_transaction_recovery.go` 包含多文件联合事务回滚、旧配置快照、恢复 journal、重启旧服务及下次启动恢复逻辑；属于明确需要拆除的配置回滚能力。
- 删除这些回滚功能时，必须保留配置输入校验、身份/权限检查、原子写入、文件完整性检查、必要的临时文件清理、服务启动前置校验和 fail-closed 隔离。失败后停止，不恢复旧配置；记录失败阶段、错误和现场位置。
- Agent 的非预期进程退出后由 s6 重新拉起服务属于进程监督，不等于部署/配置回滚；只有确认其不恢复旧版本或旧配置时才保留。
- Master 中的 PostgreSQL 备份/迁移安全机制也必须逐项区分：用户要求删除的是程序提供的回滚/恢复功能入口，不是删除已有备份文件或破坏数据库一致性保障。

### 16.5 逐路径所有权初步规则

以下规则已由 README、部署脚本和构建 workflow 交叉验证，后续逐文件清单以此为准：
- Master：`server/` 控制面、数据库 migrations、控制面安装器、管理 UI、Master CI/Release。
- Agent：`s5m-agent/` runtime、Agent Dockerfile/Compose、Mihomo/SmartDNS/RouterOS 执行适配、Agent 节点部署脚本、Agent 镜像及其 CI/Release。
- 协议：由 Master 维护权威协议文档；Agent 维护执行侧实现和兼容测试，双方通过协议版本/fixture 校验，不复制控制面业务。
- `scripts/lab/`：按真实执行对象保留在对应仓库；纯 DNS/Agent 数据面实验归 Agent，Master 安装/数据库/控制面验证归 Master。无调用方且无验收价值的实验脚本再单独清理。
- Agent 独有的 host-egress/host-ingress 代码暂不删除；需要核对默认启用状态、安装入口、真实数据面依赖和验收记录后再作取舍。

### 16.6 本轮状态

已完成：
- 重新核验两边 main SHA、文件数和 90 个差异文件的目录分类。
- 对照两边 README、Release workflow、Agent 镜像 workflow、Dockerfile 和主要部署脚本。
- 确认 Master 当前仍有 Agent 镜像构建/发布职责，是 Phase 1 的首要拆分阻断项。
- 确认 Agent 部署脚本、Mihomo 更新恢复和配置事务恢复中的回滚实现路径。

未完成：
- 90 个差异文件尚未逐个检查完整内容和调用方；本轮是按目录分组并深查高风险代表文件，不等同于 90/90 完成。
- 尚未检查所有 workflow 的触发条件、source archive 文件清单、所有 GHCR package 和 digest 引用。
- 尚未完成 API 路由、数据库迁移与 Agent runtime 的跨仓库依赖图。
- 尚未修改运行时代码或 CI；未运行 Go、Python、Shell、Docker 构建测试；未合并 PR。

**阶段结论：Phase 0 仍未完成。** 下一步先完成剩余差异路径及构建/发布依赖矩阵，再以窄 PR 执行 Phase 1。当前 PR #399 继续保持 Draft，直到文档和实际拆分验证通过。

## 17. Phase 0 — 第三轮构建来源与入口调用审计（2026-12-10）

### 17.1 构建与发布责任进一步确认

读取两仓库 workflow、source archive workflow 和部署脚本后，确认：

| 对象 | Master 当前行为 | Agent 当前行为 | 目标归属 |
|---|---|---|---|
| Agent SmartDNS 镜像 | release.yml、s5m-agent-smartdns.yml 构建/发布 | 同名 workflow 构建/发布 | Agent |
| Agent no-SmartDNS 镜像 | s5m-agent.yml 构建/发布，package 名为 ghcr.io/tony855/s5m-master-agent-no-smartdns | Agent workflow 使用独立 package | Agent |
| Agent RouterOS 镜像 | Master 有对应 workflow/构建路径 | Agent 有执行侧文件和验证 | Agent |
| Controller source archive | Master 独有 server-source-release.yml，仅归档 server/ | Agent 有同名 archive validation workflow | Master 生成；Agent 不应发布 Controller |
| Agent runtime Dockerfile | Master 仍有 s5m-agent/Dockerfile* | Agent 有同路径 Dockerfile | Agent |
| Controller Dockerfile/Compose | Master 有 server/Dockerfile、Compose | Agent 的 server/ 是重复副本 | Master |

**重要结论：** Master 不只是 README 描述过时；其 release workflow 仍发布 s5m-master-agent 镜像，其 no-SmartDNS workflow 的 OCI source 仍指向 Master。最终迁移必须统一镜像 package 命名与 OCI source，并明确旧 package 的停止发布/兼容期限；不能直接一次改名，否则现有节点部署脚本可能无法拉取。

### 17.2 Source archive 边界

- Master 独有 .github/workflows/server-source-release.yml，从精确 tag 的 server/ 目录生成 s5m-server-<tag>.tar.gz，并生成含 commit/tree/archive SHA-256 的 manifest。这是 Master 控制面正式源码交付，保留。
- 两仓库都存在 .github/workflows/source-archive-validation.yml，验证 source.zip 中的 Server 源码结构。该 workflow 在 Agent 仓库的存在与其 README 声明的职责冲突；需要查明 Agent installer/helper 是否仍消费 Server source archive，若无调用方则从 Agent 移除该验证和相应脚本/fixture。
- Master 的 installer validation 仍断言从 Master 根目录复制 s5m-agent/，并断言 Controller 安装入口不 clone Agent repo。这是当前混合源码安装器的强耦合测试，必须在切换 Agent 镜像/部署下载源时同步重写。
- Agent 的 installer validation 仍包含 Server Go tests、Server migration 和 source archive 检查线索；在确认其测试目标后，应拆成 Agent-only 检查，不再对重复的 server/ 副本运行控制面验收。

### 17.3 部署入口和镜像身份调用链

- Agent 的 deploy-agent.sh 与 deploy-s5m-agent.sh 都是实际部署脚本，不是单纯重命名；前者偏直接拉取/校验镜像和 ingress，后者含交互菜单、镜像选择、helper bootstrap、数据清理与旧部署兼容路径。
- scripts/s5m-deploy.sh 是另一条容器替换路径。三者存在功能交叠，但菜单、单文件远程 bootstrap、image export helper 和配置入口不同，必须保留其真实用户入口图，再合并为一个主流程；不能仅用文件名猜测。
- Agent rollback 测试 scripts/tests/deploy-s5m-agent-rollback.sh 会断言旧容器重命名、数据 archive 恢复、失败时旧容器启动等行为；部署 workflow 中也显式运行它。移除回滚时，必须以失败停止、保留现场、不恢复旧容器/配置的新验收合同替代，而非简单删测试。
- Master 的 installer validation 同时引用 Server installer rollback 测试和 Agent deployment rollback 测试。由于用户要求移除所有回滚，Server 安装器中的 rollback 测试也需要清理，但其控制面安装器归 Master；不得因此删除整个 installer。
- Agent 的 Mihomo recovery 测试和 runtime contract 测试需要改成失败停止/不恢复旧二进制的验证；不能让旧 recovery journal 在服务启动时继续自动恢复。

### 17.4 额外所有权修订

本轮发现 Agent repo 的 server/ 不只是旧代码副本：其 workflow 仍尝试对它运行 Go 测试；Agent repo 的 source-archive-validation.yml 也仍以 Server source archive 为测试目标。因此删除 Agent 的 server/ 前，必须先拆除这些 CI 引用并检查是否有脚本或发行物仍打包它。

同理，Master 的 s5m-agent/ 删除前必须先将 Agent image build/release workflows、installer copy assertions、Compose 示例和部署工具引用迁移至 Agent repo。两个目录不能同步一刀切删除。

### 17.5 Phase 0 完成度与下一阶段准入

本轮增加的证据：
- 两边完整 workflow 路径清单；
- Master 的 Controller source release 与 Agent image release 的责任差异；
- Master 和 Agent 的 no-SmartDNS package / OCI source 不一致；
- 两边 source archive validation 对 Server 源码的引用；
- 两边 installer validation 对部署回滚、Mihomo recovery 和 Agent/Server 目录的引用；
- Agent 三条部署脚本路径的差异和测试调用关系。

仍未完成的关键项：
1. 90 个差异文件尚未逐个完成完整 diff 和调用方审查；本轮只对构建、入口和回滚高风险路径做了深查。
2. 所有下载 URL、helper bootstrap 的 tag/ref 固定策略、GHCR package、OCI source 和部署菜单选择仍需逐项核对。
3. Master 与 Agent API/WS 路由、Go module、数据库 migrations、协议版本和运行时能力字段的依赖图尚未完成。
4. 尚未在独立分支修改运行时代码、CI 或执行 shellcheck / Go tests / Docker build；没有可用于合并的代码 PR。

**准入判断：** 当前不应删除 Master/s5m-agent/ 或 Agent/server/，也不应改写镜像 package 名。先完成调用方和镜像迁移矩阵，然后按以下顺序分 PR：(1) Agent repo 自身构建和 package identity 规范；(2) Master 停止构建/发布 Agent 镜像并更新 installer 下载源；(3) 移除两边重复目录；(4) 移除回滚实现并替换 CI 合同；(5) 双仓库协议/配对验收。

**本轮没有修改运行时代码、CI 或镜像配置；没有运行本地测试；没有合并任何 PR。** Phase 0 仍进行中。
## 18. Phase 0 — 第四轮镜像身份、工作流与回滚范围审计（2026-12-10）

### 18.1 镜像权威身份已经可以明确判定

本轮逐行核对了两个仓库的 release.yml、s5m-agent.yml、s5m-agent-smartdns.yml、image identity helper、部署脚本和发布矩阵。结论：

- Agent 仓库的 release.yml 已使用 `ghcr.io/tony855/s5m-agent-smartdns` 和 `ghcr.io/tony855/s5m-agent-no-smartdns`，OCI source 为 `https://github.com/Tony855/S5M-Agent-SmartDNS`。
- Master 仓库的 release.yml 仍构建并发布 `ghcr.io/tony855/s5m-master-agent-smartdns` 与 `ghcr.io/tony855/s5m-master-agent-no-smartdns`，并把 OCI source 标为 `https://github.com/Tony855/S5M-Master`。
- Master 的 s5m-agent.yml 仍独立发布 no-SmartDNS Agent 镜像；Master 的 s5m-agent-smartdns.yml 仍覆盖 Agent runtime、SmartDNS、RouterOS 和 Server 路径。
- Master 的 scripts/deploy-agent.sh 与 scripts/lib/agent-image-export.sh 仍把 Master 当作官方 Agent 镜像来源，并把旧 package 名迁移到 Master package 名。
- Agent 的 scripts/lib/image-identity.sh、deploy-agent.sh、deploy-s5m-agent.sh 则只接受 Agent package 和 Agent OCI source。
- 两边 README / Release 文档 / build matrix 已形成两套互斥的权威身份，Agent README 和 Agent release metadata 与目标双仓库职责一致。因此最终镜像权威身份应以 Agent package 为准；Master package 需要制定兼容迁移方案，而不是继续双发。

### 18.2 RouterOS 发布方式更正

RouterOS 的正式交付是 GitHub Release 附件（按架构提供 tar 和 SHA-256），不是 GHCR package。Master 和 Agent 的历史 workflow 都有 RouterOS 构建/验证代码，但目标所有权应归 Agent；拆分时应迁移 tar artifact 构建和 Release 附件上传，不应误把 RouterOS 归类为 GHCR 镜像包。

### 18.3 Agent 发布 workflow 仍混入 Server 测试路径

Agent 仓库的 s5m-agent-smartdns.yml 在 paths 过滤和步骤中仍包含 `server/internal/app/**`、`server/postgres/**`、`server/migrations/**`、`server/go.mod`、`server/go.sum` 和 `server/web/**`。这意味着 Agent workflow 仍对 Server 副本承担触发与测试职责。Agent/server 目录移除前必须先拆分这些引用。

Agent 的 installer-validation.yml 仍包括 `server/**`、Server Go module cache、Server web JS 检查、Server migration/source archive 检查；它同时还运行 Agent 部署 rollback、Mihomo recovery 和 MMDB rollback 相关检查。该 workflow 应收敛为 Agent-only 安装和运行验收。

### 18.4 Master 的 Agent 部署和镜像导出工具仍强依赖 Master 镜像身份

Master 的 scripts/deploy-agent.sh 默认镜像为 `s5m-master-agent-smartdns`，官方 source 固定为 Master 仓库，并含容器/数据目录自动回滚函数。scripts/lib/agent-image-export.sh 也把 Master package 作为官方可导出镜像集合，同时允许旧 Agent package 名作为历史别名。两者不能直接删除：应先把部署入口迁移到 Agent 仓库权威实现，确认用户实际下载 URL 和安装菜单切换后，再删除 Master 副本。

### 18.5 回滚范围比前三轮清单更广

本轮在 Master 的 Agent 部署入口也确认了完整的旧容器、数据目录自动恢复实现。结合之前发现的 Agent 三条部署路径、Mihomo 更新恢复、配置事务恢复和 CI 回滚断言，后续清理必须覆盖两仓库，不得只在 Agent 删除。

同时，Master 的 README/部署文档仍明确建议保留 previous image reference for rollback；这些文档与用户的“移除所有回滚功能”要求冲突，后续应删除回滚操作指导，但保留正常版本固定、镜像摘要校验和升级前的人工风险说明。保留一个旧 digest 供用户手动重新部署也属于版本回滚操作入口，不能继续作为官方推荐功能。

MMDB bootstrap / readiness 的状态恢复、PostgreSQL backup/restore、配置原子写入、事务清理等项目仍须逐项分类：只有自动恢复旧版本/旧配置/旧运行状态的行为属于移除范围；纯备份文件保留、完整性校验、并发保护、临时文件清理和数据库一致性保护不能误删。

### 18.6 本轮状态与纠错

已完成：
- 精确确认两个仓库 release.yml 的 GHCR package 与 OCI source 不一致；
- 确认 Master 仍通过多个 workflow 构建/发布 Agent 镜像；
- 确认 RouterOS 正式交付为 Release tar 附件，不是 GHCR package；
- 确认 Agent workflow 和 installer validation 仍依赖 Server 副本；
- 确认 Master 自身 Agent deploy 脚本也含自动回滚；
- 确认 Master 文档仍保留 previous image rollback 操作指导。

仍未完成：
1. 全部 90 个差异路径的逐文件 diff 和调用方清点；
2. 所有部署 URL、bootstrap ref/tag 固定策略、菜单入口及旧 package 兼容窗口清单；
3. Master/Agent HTTP、WebSocket、Go module、数据库 migration 和协议能力依赖图；
4. MMDB、数据库、配置事务和其他状态恢复逻辑的全量分类；
5. 代码分支修改、shellcheck、Go tests、Docker builds 和双仓库联调。

**本轮没有修改运行时代码或 workflow，没有运行代码测试，没有发布镜像，也没有合并 PR。** PR #399 仍是架构审计文档 PR，不应被描述为代码重构已完成。Phase 0 仍未完成。

### 18.7 下一阶段执行门槛

下一阶段优先建立唯一镜像/发行物映射表（Agent GHCR 两个 Linux variants + RouterOS Release tar），并将 Master workflow、Master deploy helper、Agent Server tests 和 rollback checks 全部纳入拆分依赖图。只有完成该矩阵，才开始第一批代码 PR。
## 19. Phase 0 — 第五轮部署入口、Helper 引导与归档验证调用链（2026-12-10）

### 19.1 部署入口的真实来源与版本固定

- Master 的 `docs/AGENT-DEPLOYMENT.md` 和 `docs/INSTALL_DEPLOY_RUNBOOK_CN.md` 指向 `raw.githubusercontent.com/Tony855/S5M-Master/main/scripts/deploy-agent.sh`。该入口下载时默认跟随可变 `main`，没有把脚本版本固定到 release tag 或 commit。
- Agent 的 `scripts/deploy-s5m-agent.sh` 在缺少 `scripts/lib/agent-image-export.sh` 时，使用 `S5M_SCRIPT_REF` 引导下载 helper，默认值为 `main`。它校验 ref 字符格式、对下载内容执行 `bash -n` 并检查函数名，但没有校验预期 SHA-256 或签名。
- Agent 的 `docs/AGENT-DEPLOYMENT.md` 直接下载 `scripts/deploy-agent.sh` 的 `main` 版本；同样是可变引用。
- Agent 的 `scripts/s5m-deploy.sh` 是离线镜像 tar 部署入口，明确要求 AMD64 镜像，校验导入镜像的平台和本地 image ID 后再启动。它不是 GHCR 在线部署脚本的简单重复；需要将离线安装包生成/交付链纳入入口调用图。

结论：不能仅按脚本功能相似就删除其中一条入口。必须先确定在线安装、交互式升级和离线部署三种操作是否都需要保留；如保留，统一入口调度并将 helper/脚本来源固定到不可变 commit 或发布资产，同时保留下载完整性验证。此项是供应链安全修正，不等同于回滚功能。

### 19.2 Master 与 Agent README 当前存在架构冲突

- Master README 仍自称 `Server + Agent + SmartDNS` 统一源码仓库，并称 Agent 仓库是 legacy；其 Compose 默认镜像仍指向 `s5m-master-agent-*`，还建议保留 previous image reference for rollback。
- Agent README 明确声明 Agent runtime、SmartDNS/Mihomo 集成、Agent images 和 node deployment tooling 属于 Agent 仓库；Controller 只从 Master 仓库维护和安装。
- 两份 README 对仓库所有权、Agent 镜像来源、协议兼容和回滚政策存在直接冲突。应以已批准的双仓库架构为准，待镜像构建与部署迁移 PR 完成后，同批修订 Master README、Compose defaults、build matrix、release docs 和部署手册，避免文档先于实现。

### 19.3 Agent 的 Server archive 验证调用链已被隔离

已确认 Agent 仓库中的 `source-archive-validation.yml` 只在 Agent 仓库内对可选 `source.zip` 执行安全解包校验，并进一步尝试对归档内 Controller 源码执行 Go tests/build。它不参与 Agent runtime 构建、Agent 镜像身份、节点部署或 Agent/Controller 协议验收。该工作流的唯一专用测试为 `scripts/tests/test-source-archive-validation.py`，调用唯一 validator `scripts/validate-source-archive.py`。

因此建立 Agent-only PR #453 删除该 workflow、validator 和专用测试（3 files / 211 deletions）。分支树已确认不再包含这三个路径。该变更不读取、不修改、不依赖被禁止仓库的任何文件；它只移除 Agent 仓库中错误归属的 Controller archive 检查。PR 的 Actions 仍在运行，必须以 PR exact head SHA 的全部必需 checks 成功作为合并门槛。

### 19.4 CI 触发与验收范围

- Agent `installer-validation.yml` 的 pull_request paths 并未覆盖已删除的 source archive workflow、validator 或测试，因此该 PR 不会自动运行 installer-validation 主工作流；不能把其他工作流成功误报为 Server/Agent 全量验收。
- PR #453 当前实际触发 Agent 镜像与 RouterOS 构建/运行检查。它们是额外的构建验证，不代表 archive workflow 原有 Controller 构建验收已被替代；该 Controller 验收本身不应继续留在 Agent 仓库。
- 合并前仍须检查所有 PR check runs、commit statuses、required checks、精确 head SHA 和 mergeability。若没有 required checks 或某个预期 workflow 没触发，必须说明原因，不得将 pending 当作成功。

### 19.5 下一阶段拆分顺序更新

1. 先迁移 Agent 唯一镜像权威来源：Master 的 GHCR 发布工作流、镜像导出 helper、Compose 默认值和所有下载入口必须一起迁移，不能让 Master 与 Agent 继续双发。
2. 将在线部署、交互式部署和离线 tar 部署的调用关系绘成单一入口矩阵；对 helper bootstrap 固定不可变来源并验证内容摘要。
3. 从 Agent workflows 中拆出所有 Server mirror/Controller archive 验收；PR #453 仅清理了孤立的 source archive 子系统，尚未处理 installer-validation 中的 Server compatibility mirror。
4. 清理回滚实现前，先把现有部署、Mihomo、MMDB、配置事务的测试逐项改写为 fail-stop / preserve-state 合同。
5. 最后才删除两边重复源码目录，避免构建和部署链断裂。

**本轮审计不代表 PR #453 已合并，也不代表镜像构建权属已迁移。**

## 20. Phase 0 — 第六轮回滚调用链与 Agent CI 误归属审计（2026-12-10）

### 20.1 Agent 安装验收 workflow 仍把回滚当作正式合同

重新读取 Agent main 的 `.github/workflows/installer-validation.yml` 与 `.github/workflows/s5m-agent-smartdns.yml`，确认：

- installer-validation 的 paths、bash -n、ShellCheck 和执行步骤仍引用 `recover-mihomo-update.sh`、`mihomo-update-recovery.sh`、`deploy-agent-rollback.sh`、`deploy-s5m-agent-rollback.sh`。
- workflow 仍执行 Mihomo interrupted-update recovery、MMDB bootstrap state rollback、Agent deployment rollback 和 legacy redeploy rollback。
- Agent 镜像 workflow 仍含 `scripts/s5m-deploy.sh` 的旧容器保留、`restore_previous()`、`NEW_STARTED` 等回滚断言，并执行 deployment rollback fault injection。
- Agent 镜像 workflow 还对 `server/internal/app/**`、`server/postgres/**`、`server/migrations/**`、`server/go.mod` 和 `server/web/**` 设定 paths 与静态断言；Agent workflow 仍不是纯 Agent-only。

### 20.2 已确认 Agent 运行时联合配置事务存在启动恢复

Agent 的 `s5m-agent/config_transaction.go` 和 `config_transaction_recovery.go` 并非单纯临时文件安全机制：

- 配置 Apply 前保存 SmartDNS、Mihomo、managed routes 和 controller 状态快照，并写入持久化 recovery journal。
- Apply 失败时会恢复旧文件、重启旧 SmartDNS，并执行旧状态健康检查。
- 进程中断后，Agent 在服务启动前读取 journal 并恢复旧配置集合。
- 这属于用户明确要求移除的旧配置自动恢复功能；应改为失败停止、保留现场、明确报告失败阶段，并保持 fail-closed。不得删除原子写入、路径无符号链接检查、权限校验和完整性验证等安全措施。

### 20.3 Mihomo 与 MMDB 恢复链

- `scripts/recover-mihomo-update.sh` 会读取 pending marker、验证 previous binary 的版本和 SHA-256，并将备份二进制恢复为当前 Mihomo；`scripts/tests/mihomo-update-recovery.sh` 覆盖中断恢复和缺失/篡改备份场景。它是明确的自动版本回滚，不应继续保留为 Agent 正式功能。
- `scripts/tests/mmdb-bootstrap-runtime.sh` 明确验证 Mihomo 校验失败时恢复 previous MMDB 与 marker。需要追踪对应运行时代码入口，将其改为失败即停止且保留现场；数据库文件原子替换、完整性校验和并发保护仍须保留。

### 20.4 部署脚本与测试仍保留旧容器/数据自动恢复

- `scripts/deploy-s5m-agent.sh` 存在 `restore_previous_container`、`restore_wiped_data`、`rollback_recreate`，并在升级/健康检查失败时恢复旧容器和数据目录。
- `scripts/s5m-deploy.sh` 仍定义 `restore_previous` 和 EXIT trap `rollback_on_exit`，会保留并重新命名旧容器。
- `scripts/tests/deploy-agent-rollback.sh`、`scripts/tests/deploy-s5m-agent-rollback.sh` 不只是名字过时，而是断言旧容器/数据恢复行为；必须随实现改写为失败停止和现场保留合同，不能只删除测试来掩盖功能仍存在。

### 20.5 本轮执行状态与门槛

本轮只完成只读审计与本文档追加，没有修改 Agent 运行时代码或 workflow，也没有运行本地 Go/shell 测试、发布镜像或部署生产环境。

PR #453 当前 head 为 `9ac9ca5c105578e86a82fcbd8281f53e0e2a978e`。其 Actions 有 4 个 checks：3 项已成功，AMD64 combined image 的 Agent/Mihomo/SmartDNS startup + UDP/TCP DNS smoke test 仍 in_progress；commit status 为 pending。该 PR 仅删除 Server archive validator/workflow/test，不等于回滚清理；待所有检查结束后再按 exact SHA、required checks 和 mergeability 决定是否合并。

### 20.6 下一批并行改造边界

1. Agent 联合配置事务：先替换旧状态恢复合同，再删除 recovery journal 的旧状态恢复路径；保留安全文件操作原语。
2. Agent Mihomo 更新与 MMDB bootstrap：将自动恢复改为失败停止/现场保留，保留校验与原子写入。
3. Agent 在线/离线部署：移除旧容器和数据自动恢复，改写验收测试；不得删除用户已有备份文件。
4. Agent CI：将 rollback assertions 替换为 fail-stop assertions，并把 Server mirror 检查从 Agent workflow 拆除。
5. Master 部署脚本与文档：在 Agent 唯一部署权属迁移后，再同步移除 Master 镜像/容器回滚入口。

上述改造必须分批提交并逐项验证；在旧实现尚未拆除前，不得宣称“回滚功能已移除”。


## 21. Phase 1 — Agent Controller CI mirror 解耦提交（2026-12-10）

### 21.1 第一项归档清理已合并

Agent PR #453 已在 exact head `9ac9ca5c105578e86a82fcbd8281f53e0e2a978e` 的所有非跳过构建/运行 checks 成功后 squash 合并，merge commit：

`28c7b2ec6a1c6f18c48cdae0ecade819d03e3d0f`

删除范围严格限定为 Agent 仓库内的 Controller source-archive workflow、validator 和唯一专用测试（3 files / 211 deletions）。GHCR publish check skipped，未发布镜像。

### 21.2 Agent workflow 的 Controller mirror CI 已拆分为独立 PR

Agent PR #454：

https://github.com/Tony855/S5M-Agent-SmartDNS/pull/454

head：`a0179637a929c56819a2d05ebc9d865a15938f7c`

本 PR 只修改 Agent 仓库两个 workflow：
- installer-validation：删除 Agent 内构建/测试 Controller server mirror 的 PostgreSQL 17 job、local PostgreSQL 17 test-runner job、Controller-only paths 和 PostgreSQL runner 检查。
- s5m-agent-smartdns：删除 Server/Controller 源码路径触发、Controller Web/config-generation 静态断言，保留 Agent 默认路由、SmartDNS、Mihomo、RouterOS、镜像与 Release artifact 检查。

分支内容检查确认两个 workflow 不再引用 `server/**`、`server/internal/**`、`server/migrations/**`、`server/web/**`、`server/go.mod`、`server/go.sum` 或 Controller PostgreSQL runner。Agent 仓库内的 Server 副本目录本身没有删除，等待独立的调用方/源码差异审计后再处理。

PR #454 当前 Actions checks 已排队，尚无成功结论；不能合并。该 PR 没有修改运行时代码或发布配置，不触发 GHCR publish。

### 21.3 下一阶段约束

- PR #454 的全部 Agent platform、AMD64/ARM64 image、RouterOS 和 runtime smoke checks 完成前不合并。
- 需要确认 Server mirror 的验收责任完整转回 Master workflow；本 PR 只从 Agent workflow 中移除错误归属，不代表 Master 的 Server CI 已验收。
- Agent 的回滚实现与测试仍存在，按第 20 节拆分计划继续处理；PR #453/#454 均不计入回滚删除完成度。
- 继续保留 deprecated Controller installer shim 的 fail-closed 测试；它们只验证 Agent 不再安装 Controller，不会触碰独立的 S5M-Server 仓库。

**本阶段已合并 1 个 Agent-only 清理 PR；另有 1 个 CI 解耦 PR 等待 Actions。没有运行生产部署、没有发布镜像或 Release。**

## 22. Phase 1/4 — 第七轮 CI 解耦与 MMDB fail-stop 改造（2026-12-11）

### 22.1 PR #453 合并状态纠正

Agent PR #453 已实际合并，merge commit 为 `28c7b2ec6a1c6f18c48cdae0ecade819d03e3d0f`。其 exact head `9ac9ca5c105578e86a82fcbd8281f53e0e2a978e` 的 Agent AMD64 runtime smoke、ARM64 image build、RouterOS AMD64/ARM64 build 均成功；GHCR publish job 为 skipped，未发布镜像。PR 仅删除 Controller archive workflow/validator/test 三个路径（211 deletions）。

### 22.2 Agent Controller CI mirror 拆分 PR #454

PR #454：`https://github.com/Tony855/S5M-Agent-SmartDNS/pull/454`

- Exact head：`a0179637a929c56819a2d05ebc9d865a15938f7c`。
- 仅修改 Agent 仓库的两个 workflow，删除 Server mirror 与本地 PostgreSQL 17 runner 两个 job、Server-only path triggers 和 Controller config-generation 静态断言。
- 保留 Agent runtime、SmartDNS、No-SmartDNS、RouterOS、镜像与 Release artifact 检查。
- 该 exact SHA 的 GitHub Actions checks 均已完成：Agent installer validation、AMD64/ARM64 image build/runtime、RouterOS AMD64/ARM64 build 成功；GHCR publish skipped。
- 仍有一个 Trae-AI check suite 报 queued，且当前连接无法读取 main branch protection required-check 配置（GitHub 返回 403）。因此 PR #454 暂不合并，待外部 suite 完成或确认不属于 required checks 后再决定。
- PR #454 不删除 Agent 仓库内的 `server/` 副本，也不触碰独立的 S5M-Server 仓库。

### 22.3 Agent MMDB bootstrap 回滚移除 PR #455

PR #455：`https://github.com/Tony855/S5M-Agent-SmartDNS/pull/455`

- Exact head：`526eecd4a11013d5e022488da9dd1d09670a72c7`。
- 变更仅涉及 Agent MMDB bootstrap 脚本、对应 runtime test 和 installer-validation 步骤名称。
- 删除 Mihomo 校验失败时自动恢复旧 GeoIP MMDB 与旧 SHA marker 的逻辑。
- 保留 candidate staging、原子 rename、SHA-256 校验、MMDB 格式校验、启动前 Mihomo config 验证、状态文件、并发锁和临时文件清理。
- 新失败语义：候选数据库已经安装后若 Mihomo 校验失败，保留候选文件与失败状态，不恢复旧数据库/marker；启动失败并保持 not-ready。
- 测试改为断言候选文件和旧 marker 留存，且不生成旧数据库恢复备份。
- PR #455 的 CI 已排队，且由于 #454 尚未合并，当前仍触发旧版 Server mirror/本地 PostgreSQL jobs；未通过前不得合并。

### 22.4 当前回滚移除边界

本轮只提交 MMDB bootstrap 一条回滚链的改造，不代表其他回滚功能已移除。待处理仍包括：
- Agent 联合配置事务的旧配置快照、prepared journal 和启动时恢复；
- Mihomo binary update 的旧版本恢复脚本与启动钩子；
- 在线/离线部署的旧容器、旧数据目录恢复；
- Master 中重复部署入口和镜像回滚逻辑；
- 两仓库所有对应测试、workflow、UI/API/文档残留。

必须保留原子写入、文件完整性校验、权限检查、并发保护、必要的临时文件清理和 fail-closed。

### 22.5 本轮状态

已合并：
- Agent PR #453：Controller source archive 检查移除。

已提交、等待验证：
- Agent PR #454：Controller CI mirror 解耦。
- Agent PR #455：MMDB bootstrap fail-stop。

本轮尚未合并 #454/#455；未修改 Master 运行时代码；未执行生产部署、GHCR 镜像发布或正式 Release。独立的 `Tony855/S5M-Server` 仓库仍完全排除在操作范围之外。

## 23. Phase 1/4 — 第八轮 Agent 侧 Server 镜像清理与 CI 修正（2026-12-11）

### 23.1 PR #454 / #455 状态复核

- PR #454 exact head `a0179637a929c56819a2d05ebc9d865a15938f7c` 的 Agent 相关 GitHub Actions checks 全部 success，GHCR publish skipped；但 Trae-AI check suite 仍 queued，combined commit status 仍 pending。未确认其 required-check 属性，因此暂不合并。
- PR #455 exact head `526eecd4a11013d5e022488da9dd1d09670a72c7` 的 Installer Validation、SmartDNS per-client、SmartDNS routing plan、Agent 基础平台检查成功；AMD64/ARM64 镜像与 RouterOS 构建/运行仍有 in_progress。Trae-AI suite queued。未合并。

### 23.2 Agent PR #456 — 删除过时 Controller Mihomo recovery mirror

PR：`https://github.com/Tony855/S5M-Agent-SmartDNS/pull/456`

- 初始 head `45889faa65514e389ce2eedb02a6c7d8558e3450`。
- 删除 Agent 仓库中的 Controller-side `scripts/recover-mihomo-update.sh`、`scripts/tests/mihomo-update-recovery.sh`、`scripts/tests/mihomo-update-runtime-contract.py`。
- 删除 Installer Validation 对上述文件的 path filters、shell syntax、test invocation、ShellCheck 引用。
- 本次确认这组脚本测试只验证旧 Controller/server updater，不是 Agent runtime Mihomo updater；Agent 仓库的 Controller installer 已弃用，Controller 的权威实现归 Master。
- 首次 push workflow 因移除测试步骤后留下两个空 step（只有 name、无 run/uses）而失败。已修正 workflow，删除空 step；修正提交为 `0a2eccefd3d8ccf4a012b80b5c314fbcf1da97de`。必须以修正后的新 exact head 重新验证，不得将首次失败算作通过。
- PR #456 尚未合并；Agent image/RouterOS CI 仍需完成。此次清理不表示 Agent runtime 的 Mihomo 更新恢复逻辑已删除。

### 23.3 下一阶段关键风险

Agent 联合配置事务不是简单删文件即可：当前事务在 Mihomo / SmartDNS / managed CIDR / controller hash 多文件间持久化旧快照，并在 apply、reload、健康探测失败时恢复旧配置；启动时还会读取 prepared journal 恢复旧文件。若按用户要求删除回滚，必须同时移除 runtime restore、启动恢复、旧配置快照、恢复 journal 和所有相应测试，并确保失败时服务进入明确 not-ready / fail-closed 状态。原子写入、目录 fsync、权限和 symlink 校验、输入完整性校验仍需保留。

## 24. Phase 1/4 — 第九轮 exact-SHA 验收复核（2026-12-11）

### 24.1 Agent PR #455：MMDB fail-stop

- Exact head `526eecd4a11013d5e022488da9dd1d09670a72c7`。
- Installer Validation、SmartDNS per-client、SmartDNS routing plan、Agent no-SmartDNS、Agent+SmartDNS、AMD64/ARM64 runtime smoke、RouterOS AMD64/ARM64 build 均已 completed/success。
- GHCR publish 与 manual opt-in publish 均 skipped。
- Trae-AI check suite 仍 queued，branch protection required-check 配置不可读取（403），故暂缓合并。

### 24.2 Agent PR #454：Server CI mirror 解耦

- Exact head `a0179637a929c56819a2d05ebc9d865a15938f7c`。
- Installer Validation、Agent+SmartDNS 构建与运行、RouterOS AMD64/ARM64 构建均 success；GHCR publish skipped。
- Trae-AI check suite 仍 queued，故暂缓合并。

### 24.3 Agent PR #456：Server Mihomo recovery mirror 清理

- 修正后的 exact head：`0a2eccefd3d8ccf4a012b80b5c314fbcf1da97de`。
- 首次 push commit `45889faa65514e389ce2eedb02a6c7d8558e3450` 的 Installer Validation workflow 因删除测试步骤后遗留两个空 step 而失败；已修正并删除空 step。
- 修正后 Installer Validation 与 Agent+SmartDNS 构建检查已重新排队，尚未通过。
- 删除的内容仅是 Agent 仓库中已弃用 Controller updater 的副本及其专用测试/CI 引用，不是 Agent runtime 的 Mihomo 更新实现。

### 24.4 合并政策

本轮 #454/#455 的 GitHub Actions 工作流已成功，但第三方 Trae-AI suite 仍 queued，且无法从当前连接确认该 suite 是否为 required check。为避免越过尚未确认的分支保护要求，两个 PR 暂不合并。#456 必须等待修正后的 exact head CI 完成。没有任何未验证代码被合并。

### 24.5 当前执行状态

- 已合并：Agent #453。
- 等待外部 suite / 合并条件确认：Agent #454、#455。
- 等待 exact-head CI：Agent #456。
- 配置事务启动恢复与 Mihomo/SmartDNS 多文件恢复链仍未修改；后续必须先实现 fail-stop 行为和状态观测，再移除旧快照/journal/restore 路径。
- 未执行生产部署、GHCR 发布或正式 Release；独立的 `Tony855/S5M-Server` 仍完全排除。

## 25. Phase 1/4 — 第十轮 Agent Mihomo updater fail-stop（2026-12-11）

### 25.1 Agent PR #457：移除 Mihomo 二进制更新自动恢复

PR：`https://github.com/Tony855/S5M-Agent-SmartDNS/pull/457`

- Exact head：`092568562c0f664bcefe6364f523307e80959c18`。
- 仅修改 Agent runtime `s5m-agent/main.go` 与 `s5m-agent/main_test.go`。
- 移除升级前复制 `mihomo.previous`、失败后恢复旧二进制、恢复后重启、清理旧版本备份的路径。
- 保留候选文件 SHA-256、可执行文件自检、当前配置校验、同文件系统原子 rename、目录 fsync、s6 restart 和运行版本健康检查。
- 新失败语义：rename 后目录 fsync 或 restart/version health check 失败时返回明确错误，候选二进制保留用于诊断，不恢复旧版本。
- 对已经安装候选但 Agent 进程重启的重试，仍先检查磁盘版本，再核验/重启运行版本；不再要求旧二进制备份存在。
- 测试已改为验证不创建 `.previous`、缺失候选不会覆盖当前二进制、健康检查失败不会触发旧版本恢复。
- PR #457 的 Agent Installer Validation、Agent/SmartDNS/RouterOS 构建和运行检查均已排队，尚无完成结果；不得合并。

### 25.2 本轮其他 PR 状态

- #454：Agent CI 中 Server mirror 解耦；Agent 相关 GitHub Actions 全部 success，GHCR publish skipped；Trae-AI suite / combined status 仍未形成可确认的完成状态。
- #455：MMDB fail-stop；Agent 安装、SmartDNS、AMD64/ARM64 runtime、RouterOS 检查均 success；GHCR publish skipped；Trae-AI suite / combined status 仍 pending。
- #456：删除 Agent 仓库内弃用 Controller Mihomo recovery mirror；修正后的 Installer Validation success，Agent 镜像与 RouterOS 构建仍 queued。
- #453 已合并，merge commit `28c7b2ec6a1c6f18c48cdae0ecade819d03e3d0f`。

### 25.3 风险与未完成边界

- PR #457 只移除 Agent runtime Mihomo **二进制更新**回滚，不包含配置文件事务的恢复 journal。
- `config_transaction.go` / `config_transaction_recovery.go` 仍保留跨 Mihomo、SmartDNS、managed CIDR、controller hash 的旧快照、prepared/committed journal、失败恢复及启动时恢复。此处必须与 Agent ACK / Master durable receipt 状态机协同修改，不能只删除 restore helper。
- 其他旧配置回滚辅助函数及 Controller-side server mirror 需要单独按调用图审计；不得把 Agent runtime updater 改造误报为“全仓库回滚已移除”。

### 25.4 当前状态

- 本轮新增 PR #457，未合并。
- #454/#455 因第三方 check suite / combined status 未收口暂不合并；#456/#457 等待 exact-head CI。
- 未执行生产部署、GHCR 镜像发布或正式 Release。
- `Tony855/S5M-Server` 仍完全排除在本轮所有读写、审计和 CI 操作范围之外。


## 26. Phase 1/4 — 第十一轮合并状态与 fail-stop 范围复核（2026-12-11）

### 26.1 Agent PR 收口

- #454 已合并：Controller CI mirror 解耦；合并提交 `9e78600e8cfc92c96564cc1002d5e1e17c5b77c3`。
- #455 已关闭且 GitHub 标记为 merged：MMDB bootstrap fail-stop。PR 搜索返回 merged=true；当前连接未返回 merge commit SHA，因此不编造 SHA。
- #457 已合并：Mihomo kernel updater fail-stop；合并提交 `624a0a89499603c0d1c402065b7c978a06cbd5b0`。
- #456 因落后于 main 且与新基线存在合并冲突而关闭（未合并）；以干净基线重建的 #458 替代。
- #458：`https://github.com/Tony855/S5M-Agent-SmartDNS/pull/458`，head `b8cdb432b0e7b926b2280f0d8a90a8a7e2c941dd`。只删除 Agent 仓库中已弃用 Controller Mihomo recovery 镜像及其 workflow 引用，等待 exact-head CI。

### 26.2 联合配置事务审计结论

当前 Agent `s5m-agent/config_transaction.go` 与 `config_transaction_recovery.go` 仍包含：
- Mihomo、SmartDNS、managed CIDR、controller hash 四类旧快照和 `.previous` sidecar。
- `prepared/committed` 持久化 journal。
- apply/reload/SmartDNS/ingress/哈希提交失败后的多文件恢复、SmartDNS 重启旧配置、Mihomo 旧配置 reload。
- 进程重启后读取 prepared journal 并恢复旧配置；committed journal 则重试清理 sidecar。

Agent runtime 的 ACK 通过 `rollback_state` 向 Master 报告 `succeeded/failed/not_reported`。Master `Store.AckAgentApply` 当前要求 failed ACK 必须提供 rollback outcome，并拒绝 failed + `none`。因此 fail-stop 改造需要同步协议语义（建议新增明确的 `not_attempted`，成功 ACK 仍使用 `none`），并保证失败事务持久化为 terminal failed、Agent lifecycle 进入 Locked、运行服务不被误报 Ready。不能先删 journal/restore 再补 ACK。

### 26.3 新发现的部署与配置回滚清单

待处理的自动恢复入口（均属于本轮用户明确要求移除的功能）：
- Master `scripts/deploy-agent.sh`：旧容器 rename/restore、`restore_previous`、EXIT trap 自动恢复、DATA_DIR 回迁。
- Agent `scripts/deploy-s5m-agent.sh`：旧容器恢复、full-reset 数据归档自动提取恢复、`rollback_recreate`。
- Agent `scripts/s5m-deploy.sh`：旧容器恢复函数和 EXIT trap。
- Agent `s5m-agent/main.go`：动态主控路由刷新失败时恢复 Mihomo 配置与 managed CIDR，再重载旧配置。
- Agent `config_transaction.go`：SmartDNS 启停失败时恢复 disabled marker/停止服务等回退分支，需逐一判断是否属于自动恢复，而非普通安全停机。

用户数据和已有备份必须保留；移除的是自动 restore/rollback 入口。原子写入、fsync、校验、锁、权限和临时文件清理仍保留。失败统一停止流程、保留候选/部分状态及日志、not-ready/Locked，不自动恢复旧容器、旧数据或旧配置。

### 26.4 当前执行状态与门禁

- Agent CI/镜像职责解耦：#454 已合并。
- Agent MMDB fail-stop：#455 已合并。
- Agent Mihomo 二进制 updater fail-stop：#457 已合并。
- Agent 过时 Controller Mihomo recovery 镜像清理：#458 等待 CI。
- Agent 联合配置事务 fail-stop：尚未实现，需 Master/Agent 协议配套 PR。
- Master/Agent 部署脚本 fail-stop：尚未实现。
- 动态路由刷新、SmartDNS 状态转换等剩余恢复入口：尚未实现。
- 未执行生产部署、GHCR 镜像发布或正式 Release。

本轮进度估算（按目标架构与全量 fail-stop 清理的工作包，而非已合并 PR 数量）：仓库职责/CI 解耦约 70%；Agent updater/MMDB fail-stop 约 60%；联合配置事务与 ACK 状态机约 15%；部署入口 fail-stop 约 0%；全量回归与最终验收尚未开始。整体暂估约 30%，待完成完整调用图与部署入口审计后再校准。


## 27. Phase 1/4 — 第十二轮协议 fail-stop 契约与双仓库检查（2026-12-11）

### 27.1 Master PR #400 — 显式 fail-stop ACK 状态

PR：`https://github.com/Tony855/S5M-Master/pull/400`

- Branch：`refactor/master-agent-apply-fail-stop-ack-20261211`
- Exact head：`33d834706998e144bcaeaa184a041b9f58373c25`
- 修改 `Store.AckAgentApply`，允许失败 ACK 明确报告 `rollback_state=not_attempted`。
- 保持成功 ACK 必须为 `none`；失败 ACK 不能用 `none` 混淆“未尝试恢复”。
- 更新 Agent Apply transaction tests 和 `docs/AGENT-APPLY-PROTOCOL-V2.md`，把失败语义定义为 terminal fail-stop、保留诊断、不恢复旧配置/二进制、Locked/not-ready。
- PR 当前 open、mergeable；Documentation validation、SmartDNS routing、Agent image、Installer Validation、SmartDNS routed isolation 均 queued，未合并。
- 此 PR 只完成 Master 协议兼容，不代表 Agent 已实现 fail-stop；Agent 配套实现完成前不能宣布协议闭环。

### 27.2 Agent PR #458 — 旧 Controller updater 镜像清理

PR：`https://github.com/Tony855/S5M-Agent-SmartDNS/pull/458`

- Exact head：`b8cdb432b0e7b926b2280f0d8a90a8a7e2c941dd`。
- Installer Validation 已 success；Agent + SmartDNS image 仍 in_progress。
- PR open、mergeable，尚未合并。
- 仅移除 Agent 仓库内过时 Controller-side updater 恢复镜像，不改 Agent runtime updater。

### 27.3 Agent 配置事务与生命周期调用链确认

- `applyAgentConfigTransactionWithSmartDNSApply` 在 live mutation 前持久化 Mihomo/SmartDNS/managed CIDR/controller hash 的旧快照和 prepared journal。
- 失败路径当前会恢复多个文件、reload 旧 Mihomo、重启/停止 SmartDNS，并清理恢复记录。
- WebSocket Apply 失败后当前根据 `configTransactionRollbackState` 决定是否允许 Bootstrap Direct 或恢复 Managed LKG；Master ACK 持久化后调用 `abortAgentManagedPolicyApply`。
- `abortAgentManagedPolicyApply(false, "")` 已可将生命周期置为 Locked；但当前会清空 Pending identity。若 ACK 发送/持久化失败，必须保留足够的失败事务身份以便重连时幂等重送，不能直接把当前失败分支替换为 Locked 并丢弃 request ID。
- 后续 Agent 实现必须先增加可持久化的 terminal-failed receipt/retry latch，再删除旧快照/journal/restore；服务健康状态与 SmartDNS/Mihomo 停止策略需分别验证，确保 Agent 仍能向 Master 报告失败，同时业务流量 fail-closed。
- 动态路由刷新中的旧配置恢复、SmartDNS enable/disable 事务的回退分支也仍存在，不能把联合事务改造视为全仓库清理完成。

### 27.4 本轮剩余工作与估算

- Agent CI/镜像职责解耦、MMDB 和 Mihomo 二进制 updater fail-stop 已合并。
- 旧 Controller recovery mirror 清理 #458 等待最后一个 Agent image check。
- Master fail-stop ACK #400 等待所有 exact-head checks。
- Agent 联合配置事务、终态失败收据/重连语义、动态路由及 SmartDNS 状态转换 fail-stop 尚未实现。
- Master 与 Agent 部署脚本中的旧容器/数据自动恢复仍未改造。
- 全量回归尚未开始；不发布镜像、不发正式 Release、不部署生产。

本轮按目标工作包估算整体约 32%（较上一轮约 30%）。该值反映架构/协议准备及已合并代码，不代表 fail-stop 功能已端到端完成。


## 28. Phase 1/4 — 第十三轮 offline deploy fail-stop 与协议测试修正（2026-12-11）

### 28.1 Agent PR #458 已合并

- Exact head：`b8cdb432b0e7b926b2280f0d8a90a8a7e2c941dd`。
- Installer Validation 与 Agent + SmartDNS image 两项 exact-head workflow 均 success。
- 已 squash merge，merge commit：`fa657199469f86ad019d73da85579578c3bf3def`。
- 删除 Agent 仓库中已弃用 Controller Mihomo recovery mirror 与 workflow 引用；不影响 Agent runtime Mihomo updater。

### 28.2 Agent PR #460 — offline deployment fail-stop

PR：`https://github.com/Tony855/S5M-Agent-SmartDNS/pull/460`

- 基于 #458 合并后的当前 main 重建，避免旧 #459 的 workflow 基线冲突；#459 已关闭未合并。
- 删除 `scripts/s5m-deploy.sh` 中旧容器 rename/restore、EXIT rollback trap、旧容器备份清理逻辑。
- 更新策略：停止并移除原目标容器；保留挂载的数据目录；候选容器启动/网络/健康失败时保留候选容器和日志供诊断，不恢复旧容器。
- 新增 `scripts/tests/s5m-deploy-fail-stop-contract.sh`，并替换 Agent image workflow 对 offline deploy rollback 的静态断言与 fault-injection 测试。
- Installer Validation 与 Agent + SmartDNS image exact-head workflows 已触发，当前 queued；PR open、mergeable，尚未合并。
- 仅覆盖离线 `s5m-deploy.sh`；在线 `deploy-s5m-agent.sh` 的旧容器和 FULL_RESET 数据自动恢复尚未改造。

### 28.3 Master PR #400 — ACK 测试失败修正

- PR：`https://github.com/Tony855/S5M-Master/pull/400`
- 修正首轮 CI 发现的测试断言：Store 已正确持久化 `not_attempted`，但测试仍要求旧值 `failed`；断言现与新协议一致。
- 修正提交：`48a6d827a7abbd874150dce9d828317e992b6b6e`。
- 首轮 Installer Validation 和 SmartDNS routing plan validation 的失败均定位到同一条 ACK 测试断言，不是 Agent runtime build 错误；Agent 构建和 RouterOS相关单测通过。
- 修正后 Installer Validation、SmartDNS routing plan validation、SmartDNS real-daemon routed isolation 重新排队/等待完成；PR 尚未合并。
- Master PR #400 仍只是 ACK 字段兼容和协议文档，不代表 Agent fail-stop 端到端实现已完成。

### 28.4 当前完成度与未完成边界

已合并：
- Agent #453、#454、#455、#457、#458。
- Agent #453 清理 Controller source archive 检查；#454 CI 职责解耦；#455 MMDB fail-stop；#457 Mihomo 二进制 updater fail-stop；#458 Controller recovery 镜像清理。

待验证：
- Master #400：显式 `not_attempted` ACK 协议兼容。
- Agent #460：离线部署 fail-stop。

仍未实现：
- Agent 联合配置事务的旧快照/journal/restore 删除。
- Agent terminal-failed receipt 的断线重送与 Locked/not-ready 生命周期闭环。
- Agent 动态路由刷新、SmartDNS 启停路径中剩余的旧状态恢复。
- Agent 在线部署 `deploy-s5m-agent.sh` 的容器恢复和 FULL_RESET 数据自动恢复。
- Master `scripts/deploy-agent.sh` 的旧容器/数据自动恢复。
- 完整三交付形态和双仓库端到端回归。

整体重构估算更新为约 34%。已合并 fail-stop 功能只覆盖 MMDB 与 Mihomo 二进制更新，不得误报为联合配置或部署系统已全部移除回滚。无生产部署、GHCR 发布或正式 Release。


## 29. Phase 1/4 — 第十四轮 exact-head 复测状态（2026-12-11）

- Agent #458 已在第 28 节记录的 exact head 上通过 Installer Validation 与 Agent + SmartDNS image，并合并至 main；merge commit `fa657199469f86ad019d73da85579578c3bf3def`。
- Agent #460 exact head `3e2c7588e3f8ddf009d221c2354218c4a8d1cef7`：Installer Validation run #4307 与 Agent + SmartDNS image run #3690 已触发但仍 queued；PR open/mergeable，未合并。
- Master #400 exact head `48a6d827a7abbd874150dce9d828317e992b6b6e`：首轮 Go test 失败已定位并修正，原因为测试仍断言旧 `rollback_state=failed`，而数据库实际正确存储 `not_attempted`。修正后重新触发 Installer Validation #1624、SmartDNS routing plan #1007、SmartDNS real-daemon routed isolation #915、Agent image #1302 和 Documentation validation #278；当前尚未全部完成，不合并。
- Master #399 当前文档分支最新提交：本节之后的变更仍需重新触发 Documentation validation；PR 保持 Draft。
- 本轮不执行任何生产部署、GHCR 发布或正式 Release；S5M-Server 独立仓库继续排除。


## 30. Phase 1/4 — 第十五轮 fail-stop 部署与路由验收（2026-12-11）

### 30.1 已合并基线

- Master #400 已合并：失败 Apply ACK 明确使用 `rollback_state=not_attempted`；成功 ACK 仍使用 `none`。Merge commit：`6e13e04694d134c1fd2c608c4264566a8dbe67fc`。
- Agent #460 已合并：离线部署入口移除旧容器自动恢复和 EXIT rollback；候选失败保留日志与现场，不自动切回旧容器。
- 既有 Agent #453/#454/#455/#457/#458 均已合并。

### 30.2 Agent PR #461 — 动态路由 fail-stop

PR：`https://github.com/Tony855/S5M-Agent-SmartDNS/pull/461`

- Exact head：`233c1e80c24c12d7830b7160f5cf8dd6feff660b`。
- 移除动态路由刷新旧 Mihomo 配置快照、managed-CIDR 回写和旧配置 reload。
- 路由候选已提交但状态写入或 Mihomo reload 失败时，保留候选并锁定 Agent lifecycle。
- 共享 `mihomoConfigApplyMu` 串行化路由刷新与 Master Apply reservation；`ManagedPending/Locked` 时跳过路由刷新，避免清除待 ACK 的 request identity。
- Exact-head Installer Validation、SmartDNS routing plan validation、SmartDNS per-client validation、No-SmartDNS 双架构 build/runtime smoke、SmartDNS/RouterOS AMD64/ARM64 image build/runtime checks 全部 success；GHCR publish job skipped（预期）。
- 已按 exact head `233c1e80c24c12d7830b7160f5cf8dd6feff660b` squash merge。
- Merge commit：`3da54ffb3d4771135a934051b3ea7c6dad646ab2`。
- 仅完成动态路由刷新 fail-stop，不代表联合配置事务或 SmartDNS 启停状态机已完成。

### 30.3 Master PR #401 — 在线 Agent 部署 fail-stop

PR：`https://github.com/Tony855/S5M-Master/pull/401`

- 最新 exact head：`da0aeeae1bfb532f6e8dc61d856d7e6284b1dd43`。
- `scripts/deploy-agent.sh` 已移除旧容器恢复、EXIT rollback、FULL_RESET 自动恢复；数据快照改为保留的独立备份。
- Installer Validation 首轮发现文档安全测试仍要求旧的“失败即停止”字样，而 runbook 使用“立即停止部署流程”；已修正测试断言并推送新提交。
- 新 exact head 的 Documentation validation 已 success；Installer Validation 和 Agent image 构建仍待完成。PR 当前 open、mergeable，未合并。
- 这次修正只处理已确认的测试文案不一致，不代表整套部署验收通过。

### 30.4 联合配置事务 fail-stop 的实施前置条件

已核对 Agent 当前实现：
- `s5m-agent/config_transaction.go` 在第一次 live mutation 前保存 Mihomo、SmartDNS、managed CIDR、controller hash 的旧快照，并写入 `prepared/committed` journal。
- apply/reload/SmartDNS/ingress/hash 提交失败时会执行多文件恢复、旧 Mihomo reload、SmartDNS 重启/健康检查；启动时 `config_transaction_recovery.go` 还会恢复 prepared journal。
- WebSocket 失败路径先向 Master 发送 ACK，再调用 `abortAgentManagedPolicyApply`。若 ACK 发送失败，pending identity 保留；但直接改成 Locked 并清空 identity 会破坏断线后的幂等重送。
- 下一步必须先实现持久化 terminal-failed receipt：保留 generation、request ID、目标 digest、失败状态与诊断；ACK 失败时重连只重送同一失败收据，不重新应用候选；Master 已确认后仍保持 Locked/not-ready。
- 只有 terminal receipt 与断线重送通过测试后，才移除旧 snapshots、prepared/committed journal、startup recovery 和旧服务 reload。原子写入、fsync、权限、symlink、输入校验和临时文件清理继续保留。
- SmartDNS enable/disable 还有独立的回退分支，需与联合事务分别审计；不得仅删除函数而留下错误的 Ready/服务状态。

### 30.5 本轮完成度与门禁

- 本轮有一项已确认的 CI 文档断言不匹配已修正；两项 PR 均尚未达到全部 exact-head checks success。
- Agent 联合配置事务、terminal-failed receipt、SmartDNS enable/disable、Master 在线部署与 Agent 管理脚本的剩余 fail-stop 仍是主要工作。
- 不执行生产部署、GHCR 发布或正式 Release；独立的 S5M-Server 仓库仍完全排除在本轮操作之外。


## 31. 第十六轮 — 在线/菜单部署 fail-stop 与终态失败收据（2026-12-11）

### 31.1 已合并基线

- Master #401 在线 Agent 部署 fail-stop 已合并；merge commit：`2b4ba2f1789f98048a44de8baed17ddd2bb50439`。
- Agent #461 动态路由刷新 fail-stop 已合并；merge commit：`3da54ffb3d4771135a934051b3ea7c6dad646ab2`。
- Master #400 ACK disposition、Agent #453/#454/#455/#456/#457/#458/#460 已合并。

### 31.2 Master #402 — Agent 管理部署入口清理

PR：`https://github.com/Tony855/S5M-Master/pull/402`

- 当前 exact head：`904bc586258cf0262902a6d61b560b7910ace8f5`。
- Master `scripts/deploy-s5m-agent.sh` 移除旧容器恢复、重启、重命名和数据归档自动解压；候选失败保留现场与日志。
- Master `scripts/s5m-deploy.sh` 与 Agent 已合并的离线 fail-stop 实现对齐。
- 删除 rollback 专用故障注入测试，增加 fail-stop 合同测试。
- 将 Agent 已合并的 MMDB bootstrap fail-stop 实现和对应运行测试同步到 Master 的 Agent 镜像构建树，消除镜像构建副本中的旧 MMDB 恢复逻辑。
- 当前 Installer Validation、镜像构建及 SmartDNS 集成检查已触发；尚未全部完成，不合并。

### 31.3 Agent #462 — 在线及交互式部署入口清理

PR：`https://github.com/Tony855/S5M-Agent-SmartDNS/pull/462`

- 验收 exact head：`95a47084a1c29961570ee7877889228cf0b919c3`。
- `scripts/deploy-agent.sh` 与 `scripts/deploy-s5m-agent.sh` 均改为 stop/remove old container → start candidate → validate 的 fail-stop 生命周期。
- FULL_RESET 数据备份永久保留，不自动恢复或删除；候选容器失败时保留日志和诊断现场。
- 删除两个入口的旧容器/数据恢复代码和 rollback 专用测试，更新 CI、Runbook、host-ingress 与生命周期文档。
- Exact-head Installer Validation、Documentation、routing plan、per-client、source-IP lab、real-daemon isolation、SmartDNS AMD64/ARM64 和 RouterOS AMD64/ARM64 构建/运行全部 success；GHCR publish skipped（预期）。
- 已 squash merge；merge commit：`611b9773a93c0519b78347c420169d2a9d940e49`。

### 31.4 Agent #463 — 持久化 terminal-failed Apply receipt

PR：`https://github.com/Tony855/S5M-Agent-SmartDNS/pull/463`

- 当前 exact head：`6c1c8ce3fdf766b6d9b516922b309da9862e044c`。
- Apply 失败后先持久化 generation、request ID、payload/applied digest、disposition 和诊断，再发送失败 ACK。
- WebSocket 重连复用原 request ID；Master 重送同一 config.sync 时只重送失败 ACK，不再次执行候选配置。
- 收到 Master config.failed 后校验终态收据，只清除重试 latch，Agent 继续保持 Locked。
- Locked 状态拒绝所有状态变更命令，仅允许只读 SmartDNS 配置诊断。
- Lifecycle/Installer Validation 已通过；SmartDNS、No-SmartDNS 构建与运行检查尚在执行，未合并。

### 31.5 联合配置事务仍未完成

- `config_transaction.go` 仍保留多文件快照、prepared/committed journal、失败时恢复旧 Mihomo/SmartDNS/managed-CIDR/hash。
- `config_transaction_recovery.go` 仍会在启动时恢复 prepared journal。
- SmartDNS enable failure 仍有禁用标记与停止服务的补偿分支。
- 本轮 #463 先补齐失败 ACK 的持久化和断线重送前置条件；下一轮才移除联合事务自动恢复，并补齐业务面 fail-closed 与 Master ACK 重试回归。不得在 receipt retry/Locked 状态机验收前直接删除 journal 或 snapshot。
- 不执行生产部署、GHCR 发布或正式 Release；`Tony855/S5M-Server` 仍完全排除在本计划操作范围之外。

## 30. Implementation status update — 2026-12-11

This section records verified implementation and merge state. A PR being open or a workflow being queued is not counted as completed.

### Verified merged work

- Agent #453–#458: remove obsolete Controller mirrors and recovery paths; decouple Agent CI; MMDB bootstrap and Agent Mihomo updater fail-stop.
- Agent #460–#461: offline deployment and dynamic route refresh fail-stop.
- Agent #462: online Agent deployment fail-stop.
- Agent #463: durable terminal failed-Apply receipt, reconnect replay, duplicate confirmation idempotency, and Locked-mode state-changing command fence.
- Agent #464: remove standard Linux and RouterOS startup restoration of `mihomo.previous`; retain candidate and failure evidence.
- Master #400–#402: explicit failed-Apply ACK disposition, online Agent deployment fail-stop, and Agent Manager deployment fail-stop.
- Master #403: remove automatic restoration of the previous routed-ingress endpoint; failed handoff leaves the old endpoint detached and candidate cleanup is fail-closed.

### Current verification queue

- Agent #465 — merged as `3e6264851e9927b8c74c2da804d2038a13377a36` after all exact-head Go unit tests, Installer Validation, SmartDNS per-client, routing-plan, SmartDNS image/runtime, No-SmartDNS and RouterOS checks passed. GHCR publish was skipped. It removes the obsolete direct config-restore helper chain and duplicate merge-layer snapshots, adds candidate-retention coverage for managed-route-record commit failure, and corrects the MMDB fail-stop guide. The enclosing joint Mihomo + SmartDNS transaction restore path remains active and is not claimed complete.
- No production deployment, GHCR publish, or formal Release has been authorized or performed.

### Remaining critical implementation

1. Remove the active joint Mihomo + SmartDNS transaction restore path in `s5m-agent/config_transaction.go` and startup recovery in `s5m-agent/config_transaction_recovery.go`.
2. Before deleting snapshots and journal recovery, implement and verify a durable terminal-failure path for crashes during Apply, preserve the failed candidate and request identity, and ensure the Master ACK can be retried without reapplying the candidate.
3. Establish a real data-plane fail-closed state for SmartDNS, No-SmartDNS, and RouterOS while keeping the Agent control plane capable of reporting failure. The lifecycle `Locked` flag alone is not proof that Mihomo/SmartDNS traffic has stopped.
4. Audit SmartDNS enable/disable transitions. Stopping a failed newly enabled service is safety cleanup, not rollback; an already-enabled unhealthy service must also be handled safely when the joint transaction fails.
5. Finish the remaining host-egress, ingress, installer and service-entrypoint audit; remove only confirmed automatic restore behavior while preserving atomic writes, integrity checks, permission checks and temporary-file cleanup.
6. Run the paired Master/Agent protocol, crash/fault, SmartDNS, No-SmartDNS and RouterOS acceptance matrix after the transaction changes.

### Progress accounting

The current rough overall work-package estimate is 53%. This is not a file-count metric. The largest remaining blocker is the combined configuration transaction and its data-plane fail-closed semantics; the merged deployment and updater changes do not imply that the full refactor is complete.

### Scope restriction

Only `Tony855/S5M-Master` and `Tony855/S5M-Agent-SmartDNS` are in scope for this work. Do not access or operate `Tony855/S5M-Server`.


## Implementation progress log — 2026-12-11

This log records implementation status without changing the frozen target architecture or Phase ordering.

### Completed and merged

- Master PR #413 (`0f54a9abcd772016a51dc20a12f668ebe22603e4`): Master deployment entrypoints became thin compatibility wrappers that fetch the canonical Agent deployment scripts from `Tony855/S5M-Agent-SmartDNS`; production can pin a verified Agent ref.
- Agent PR #469 (`cf31993b86980f6fec5b2413008eb66da7e58d57`): removed Controller-only CI jobs/path triggers and duplicated Controller tests/docs from the Agent repository.
- Master PR #414 (`febdb6cc660ef630785397f0ac53a61c35487c87`): removed the duplicated Master `s5m-agent/` runtime and `docker/smartdns/` trees, Agent-specific MMDB/RouterOS tests and installer-time Agent source copy. Controller tests now consume versioned DNS compatibility fixtures under `server/internal/app/testdata/`.

### In validation

- Agent PR #470: removes the legacy Controller source mirror `server/` from the Agent repository after eliminating local workflow, test and documentation dependencies. PR CI is still running; do not treat the removal as merged until all required checks pass.

### Remaining Phase 2 work

- Master still contains a duplicate `scripts/host-ingress/` implementation and a larger SmartDNS ingress lab. Agent is canonical for Agent-side host ingress; the Master copy contains older automatic endpoint-restoration behavior that conflicts with the fail-stop target.
- Next cleanup batch: migrate Master-only ingress lab utilities to the Agent repository where they remain useful, retain Agent's fail-stop lifecycle implementation, then remove the Master host-ingress runtime/test mirror and update Master docs/CI.
- Do not remove optional host-egress/ingress capabilities merely because they are advanced; preserve only the canonical Agent implementation and require explicit enablement/acceptance.

No production deployment, GHCR publication, or formal release was performed. The independent `Tony855/S5M-Server` repository remains outside the scope of all operations.


## Implementation progress log — 2026-12-11 (Phase 2 ingress consolidation)

- Agent PR #470 merged as `9b79bc39035c9a00d222e739f0d3d85a6f1cba7e`: the legacy Controller source mirror under the Agent repository's `server/` directory is removed. Post-merge Installer Validation, DNS ingress source-IP lab and real-daemon isolation passed; the image workflow was still running at the time of this update.
- Agent PR #471 is open: consolidates 13 Master-only deterministic DNS ingress lab utilities, adds the Agent-owned SmartDNS default-config fixture, removes the former Master fixture path dependency, and adds syntax/unit validation. Exact-head CI is queued/in progress; not merged.
- Master PR #415 is open and depends on Agent #471: removes the duplicate Master host-ingress runtime/tests, DNS ingress lab mirror and duplicate attestation document; updates docs to link to Agent canonical sources and removes Agent-only host-ingress CI. Exact-head Installer Validation is queued; not merged.
- Phase 2 remains in progress until Agent #471 merges, Master #415 passes its exact-head checks and merges, and the resulting main branches are verified.
- Hardware/physical LAN acceptance is intentionally skipped per instruction; CI is not represented as physical acceptance. No production deployment, GHCR publication, or formal release was performed. The separate `Tony855/S5M-Server` repository remains completely out of scope.


## Implementation progress log — 2026-12-11 (Phase 2 closed; Phase 3 started)

### Phase 2 close-out

- Agent PR #471 merged as `4176c8e473c755c062508648378dfb6fa28f2dc5`. The 13 Master-only deterministic DNS ingress lab tools and Agent-owned SmartDNS fixture are now maintained in the Agent repository. Exact-head Agent validation, AMD64/ARM64 image/runtime checks and RouterOS AMD64/ARM64 builds passed; GHCR publication was skipped.
- Master PR #415 merged as `3b73b891e402579b1161de1c6b4d4b612ee6c3c3`. Master-side Agent Host Ingress runtime/tests, duplicate DNS ingress lab tree and duplicate attestation document were removed. Master docs now link to Agent canonical sources.
- Phase 2 source ownership and duplicate ingress cleanup is complete. Physical LAN/hardware acceptance remains intentionally skipped and is not claimed by CI.

### Phase 3 active queue

- Agent PR #472 is open at latest exact head `c2a91bf7adb0504d3c1caed1e666314ed2f62b2c`: durable terminal receipt for interrupted `managed_pending` startup, persisted lifecycle lock reason, pending identity preservation, prepared/committed journal recovery disposition, and reconciliation of a Master-replayed `config.failed` receipt. Exact-head Agent CI is running; not merged.
- Master PR #416 is open at exact head `dab3151d06a71242810744395ac7b46dfcd2c812`: regression coverage for immutable/idempotent terminal failed Apply ACKs, rejection of conflicting disposition or late success, pending-queue closure, and monotonic next generation. Exact-head Installer Validation/PostgreSQL Go tests are queued; not merged.
- These two PRs validate in parallel. Merge queue order is Agent #472 first, then Master #416 after Agent receipt semantics are confirmed; both require all exact-head required checks to pass and `mergeable=true`.
- Next Phase 3 work after this batch: verify full crash/reconnect/ACK receipt state transitions and Locked command fencing across SmartDNS, No-SmartDNS and RouterOS. Phase 4 must not begin until Phase 3 state-machine and compatibility acceptance are complete.

### Safety and release boundary

- No production deployment, GHCR publication, or formal release was performed. Physical hardware/LAN verification remains skipped.
- Only `Tony855/S5M-Master` and `Tony855/S5M-Agent-SmartDNS` are in scope. The independent `Tony855/S5M-Server` repository remains completely out of scope.

- Agent #472 first exact-head Go run exposed two test-fixture expectation errors: the receipt hash reads the controller payload file (not the Mihomo runtime file). The fixture assertions and committed-candidate inputs were corrected in commit `c2a91bf7adb0504d3c1caed1e666314ed2f62b2c`; rerun status at this log update: Installer Validation, routing-plan validation, and SmartDNS per-client validation success; No-SmartDNS AMD64/ARM64 runtime and SmartDNS/RouterOS image/runtime checks still in progress. No merge until all required checks on the latest head pass.

## Implementation progress log — 2026-12-11 (Phase 3 receipt queue merged)

### Exact-head verification and merge results

- Agent PR #472 passed all exact-head required checks at `c2a91bf7adb0504d3c1caed1e666314ed2f62b2c`: Installer Validation; routing-plan validation; SmartDNS per-client validation; No-SmartDNS AMD64/ARM64 build and runtime smoke; SmartDNS image/runtime; RouterOS AMD64/ARM64 image builds and runtime checks. GHCR publication jobs were skipped as intended.
- Agent PR #472 squash-merged after exact-head validation. Merge commit: `4b8640d6fe54df37de5e67b5f760435a7843e8bc`.
- Master PR #416 passed exact-head PostgreSQL 17 test-runner and native Master installer validation at `dab3151d06a71242810744395ac7b46dfcd2c812`.
- Master PR #416 squash-merged after Agent receipt semantics were confirmed. Merge commit: `bf15d008071f37b739daa6b484834b0a24d0ded6`.
- The interrupted Apply receipt and immutable terminal ACK test batch is merged in both repositories. These changes do not yet prove full data-plane isolation in all three Agent variants.

### Next Phase 3 batch

- Implement explicit Locked data-plane isolation for Linux SmartDNS, Linux No-SmartDNS and RouterOS while retaining the Agent control-plane reconnect/diagnostic path.
- Add fault-injection tests for Locked startup, live transition to Locked, service/port/TUN/route isolation evidence, and higher-generation authorized repair.
- Audit revocation revision/epoch/event identity and fence-clearing semantics alongside Apply lifecycle; do not let an ordinary Apply or heartbeat clear a revocation fence.
- Keep Phase 4 transaction rollback removal blocked until Phase 3 state-machine, ACK retry, Locked isolation and three-variant compatibility tests pass.

### Scope and safety

- No production deployment, GHCR publication or formal Release was performed. Physical hardware/LAN verification remains intentionally skipped.
- Only `Tony855/S5M-Master` and `Tony855/S5M-Agent-SmartDNS` are in scope. The independent `Tony855/S5M-Server` repository remains completely excluded.


## Implementation progress log — 2026-12-12 (Phase 3 live isolation and revocation transport)

This is an append-only implementation status update. The frozen target architecture and phase ordering above are unchanged.

### Completed and merged

- Agent PR #473 merged as `87c5efe57217cbfae9439debd9799c07983cf347`: Linux SmartDNS, Linux No-SmartDNS and RouterOS data-plane startup now checks durable lifecycle state before starting.
- Agent PR #476 merged as `8ebe76adc1bca12d2c3c2d5706c876f6e4c07912`: Mihomo supervisors for Linux and RouterOS continuously recheck lifecycle/Fence state and stop the running data-plane process on a live transition; SmartDNS supervisor now also stops on live lifecycle/Fence, ingress, upstream or disable-marker failure. Exact-head AMD64/ARM64, SmartDNS, No-SmartDNS, RouterOS image/runtime and compiled s6 checks passed. GHCR publication was skipped.
- The older Agent PR #452 was closed as superseded because both changed Fence v2 source/test blobs are identical to current Agent main.
- The older Master PR #380 was closed as superseded because it is 19 commits behind, mixes Agent runtime source into Master and includes the rejected separate Recovery Ticket transport. Master-side Outbox/storage work already present on main is retained; only Master-owned authenticated WebSocket dispatch is being ported forward.

### Parallel Phase 3 validation queue

- Agent PR #477 is open at latest head `5a4f93b4d24c3d11022e8df356365367380325ad`: polls revocation on the existing authenticated persistent WebSocket; pins stable Agent identity locally; persists the Fence before data-plane isolation; returns a lease-bound isolation receipt and requires Master ACK confirmation; data-plane startup checks the persisted identity/Fence. Exact-head Agent CI is running: Go unit tests, static analysis, AMD64/ARM64 standard runtime checks and No-SmartDNS checks passed. RouterOS AMD64/ARM64 exposed a malformed JSON binding fixture in the CI script (over-escaped shell quoting); the fixture was corrected to copy a real JSON file and run the startup guard. Exact-head rerun is in progress. Not merged.
- Master PR #422 is open at exact head `4a889c2ebb067d39829ebffa12cac11aff221240`: routes revocation poll/ACK through the existing authenticated Agent WebSocket, leases one Outbox event to the authenticated machine_code, returns stable Agent identity even when no event is pending, releases the lease if WebSocket delivery fails, and persists only exact lease-bound isolation ACKs. Native installer and PostgreSQL 17 checks passed. Not merged pending the Agent side of the protocol.
- Merge order: Agent #477 first after all exact-head required checks pass; Master #422 second after the Agent protocol and receipt semantics are confirmed. Both require current head, all required checks green and mergeability before squash merge.
- Phase 3 is not closed: still required are explicit one-time Fence-clear authorization, stale/replayed event and lease-expiry fault injection, end-to-end offline/reconnect/duplicate-ACK tests, and proof that process/listener/TUN/route/DNS isolation remains effective across all three variants.
- Phase 4 remains blocked until Phase 3 state-machine, clear authorization and compatibility acceptance are complete.

### Progress estimate

- Phase 0: 100%; Phase 1: 100%; Phase 2: 100%.
- Phase 3: approximately 72%; Phase 4: approximately 45%; Phase 5: approximately 20%; Phase 6: approximately 18%.
- Overall work-package completion is approximately 60%. These are rough engineering estimates, not PR/file counts; remaining cross-repository fault-injection and final compatibility work is substantial.

### Scope and safety

- No production deployment, GHCR publication or formal Release was performed. Physical hardware/LAN verification remains intentionally skipped.
- Only `Tony855/S5M-Master` and `Tony855/S5M-Agent-SmartDNS` are in scope. The independent `Tony855/S5M-Server` repository remains completely excluded.


## Implementation progress log — 2026-12-12 (Phase 3 protocol v2 and post-merge verification)

This append-only update records the next verified batch. The frozen architecture, ownership boundaries, and phase ordering above remain unchanged.

### Completed and merged

- Master #422 squash-merged as `e4c303d14460d67004e3b98979264ea5fa28e2fb`: authenticated Agent WebSocket revocation poll/ACK is now wired to the durable Outbox. The merged implementation enforces protocol_version=2, canonical `lease_token`, lease-bound durable receipt validation, exact ACK replay semantics, and no second transport.
- Agent #477 is present on Agent main at `b2b3175afcbaf26c98cfadcaae5b36790a396673`: stable identity pinning, durable Fence-before-isolation, receipt and authenticated WebSocket ACK flow.
- Agent #478 squash-merged as `a027c973dd5f38486f175c5d24184351c1433eda`: Locked supervisor termination fixture and RouterOS valid identity/binding fixture corrected.
- Agent #479 squash-merged as `c12b18dd6b947a3a55e6502ff0e9a6f467ffc04d`: strict protocol v2 enforcement on poll/response/ACK, canonical `lease_token`, versioned isolation receipt and one-time Fence-clear authorization input validation.
- Master #423 is merged as `7bcc3811b90c86f13a6bcc84ddabbec85327993e`; Master #425 is merged as `66c9a274a3534166bd669b7be4dc2146f78e5a76`, adding lease-expiry and Agent-isolation regression coverage.
- Master #424 was closed as superseded by #422; no duplicate WebSocket implementation was merged.

### Exact-head and post-merge CI

- Agent #479 exact PR head `4f86f1bf8c17ca3c486db510c6a96e22fca15f23`: five reported required workflows passed (Installer Validation, SmartDNS routing plan, SmartDNS per-client, No-SmartDNS, SmartDNS image).
- Master #422 exact PR head `4e234f1306656c5a49d2a9a7994447d9bd6b0825`: Installer Validation passed.
- Master #422 post-merge Installer Validation passed on merge commit `e4c303d...`.
- Agent post-merge run on `c12b18d...`: SmartDNS per-client validation passed. Installer Validation failed twice at the existing `scripts/tests/mmdb-bootstrap-runtime.sh` concurrent cold-start assertion (`concurrent MMDB bootstrap entered Mihomo validation simultaneously`). No-SmartDNS and SmartDNS image/runtime workflows were still running at the time of this log. This is an unresolved mainline CI blocker and must be fixed/retested; it is not counted as a successful post-merge verification.
- Master #421 remains open and is not merge-ready. Its exact head `5cbe85692150332ca6c927f31c32c850387353ea` failed both native installer Go tests and the PostgreSQL 17 test path. Failure groups include unregistered identity test fixtures, missing explicit grant fixtures in config-generation tests, and an Apply snapshot that was created for an unregistered Agent. A review comment records the required corrections. Do not weaken fail-closed authorization to make these tests pass.
- Master #421 was created against an older main base; rebase onto current main and rerun all required checks after correcting the failures.

### Remaining Phase 3 acceptance

1. Fix Master #421 registration gates, explicit-grant fixtures, and Apply snapshot authorization; rebase and obtain green exact-head PostgreSQL 17/native installer CI.
2. Rebase and pair Agent #431 against the final Master N:M implementation; keep the root PR Draft until cross-repository acceptance passes.
3. Complete one-time, tuple-bound Fence-clear authorization and durable monotonic clear watermark. Generic Activated and recovery ACK must never clear Fence.
4. Bind every Apply generation to the current authorization revision and reject stale Apply/ACK after grant reduction or credential deletion.
5. Complete paired PostgreSQL 17 fault-injection for expired leases, duplicate events, disconnect/reconnect, lost ACK response, exact ACK replay and Apply/Revoke races.
6. Verify data-plane isolation evidence (processes, listeners, TUN, DNS interception, routes and firewall/residual forwarding) across SmartDNS, No-SmartDNS and RouterOS.
7. Re-run both repositories' post-merge CI on the final paired candidate heads before closing Phase 3.

### Phase order and estimate

- Phase 0–2: complete.
- Phase 3: approximately 78%; transport and strict v2 wire contract are merged, but N:M authorization, Fence-clear, Apply/Revoke race and paired three-variant acceptance remain open.
- Phase 4: not started in this batch; remains blocked until Phase 3 acceptance is complete.
- Overall work-package completion: approximately 63%. These are engineering estimates, not PR/file counts, and exclude production deployment, GHCR publication, formal Release and physical hardware/LAN verification.

### Scope and safety

- No production deployment, GHCR publication or formal Release was performed.
- Only `Tony855/S5M-Master` and `Tony855/S5M-Agent-SmartDNS` are in scope. The independent `Tony855/S5M-Server` repository remains excluded.
