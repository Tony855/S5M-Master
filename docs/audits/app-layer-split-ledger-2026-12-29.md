# S5M-Master App 层四大核心文件拆分与优化台账

> 本文档是 `server/internal/app/store.go`、`handlers.go`、`agent_websocket.go`、`configgen.go` 后续拆分、重构、测试和验收的唯一专项基准。后续实施必须按本文档更新函数映射、依赖边界、状态所有权、锁/事务不变量和测试证据；不得以单纯减少行数作为完成标准。

## 0. 基线、范围和工作约束

- 仓库：`Tony855/S5M-Master`
- 审计分支：`dev`
- 本次审计 HEAD：`bbf4f4f36e07196cf5d945f2ff2e27fcd9df1954`
- 现有 PR：[#691](https://github.com/Tony855/S5M-Master/pull/691)，当前 Draft/Open，head=`dev`，base=`main`，未合并。
- 本次仅创建专项拆分台账；未修改任何生产代码、SQL、数据库结构、路由、API、WebSocket协议或配置行为。
- 不新开 PR，不合并到 main，不部署、不发布镜像。
- 本次四个源文件的审计基线：

| 文件 | 行数 | 字节 | Git blob |
|---|---:|---:|---|
| `server/internal/app/store.go` | 2,199 | 87,041 | `e2af37b585f8fda22c0b6c900b3528049bd29563` |
| `server/internal/app/handlers.go` | 1,859 | 67,439 | `946c72299a079d4cdc337634ddd87d08dd87fa56` |
| `server/internal/app/agent_websocket.go` | 2,021 | 84,566 | `44583602b9137aac4b42bb3800cfdaf3ac0f573e` |
| `server/internal/app/configgen.go` | 1,142 | 40,566 | `3415b6efa9a9fe0a1835a8c761084c931a389ef7` |

### 0.1 必须遵守的既有架构事实

1. `app.js` 已完成模块化收敛（既有批次 101），不在本台账重复审计或重做。
2. Store 中 Apply V2 方法已委托 `internal/persistence/postgres/agent_apply.go`。该 PostgreSQL Repository 是 Apply V2 事务和状态机的唯一所有者；app Store 仅保留兼容门面。
3. `proxy_agent_bindings.go`、`source_cidr_*.go`、`host_isolation_handlers.go`、`agent_websocket_revocation.go`、`postgres_restore_journal.go` 等已经存在的职责模块必须先复用和核对，不得再建同义模块。
4. 所有拆分优先保持在 `internal/app` 同一 Go package 内，先按职责移动函数，不因文件过大就创建新 package 或引入接口层。
5. 先纯移动、后算法收敛；不得在移动函数的同一批次顺便改变 SQL、HTTP合同、WebSocket协议、状态机或配置生成结果。

---

## 1. 总体目标结构与调用方向

### 1.1 目标文件布局

```text
server/internal/app/
  store.go                         # Store类型、构造、迁移和公共门面
  store_settings.go                # 设置读写、凭据读取
  store_dashboard.go               # Dashboard聚合快照和统计
  store_users.go                   # 用户/管理员/密码
  store_instances.go               # Instance与机器代理模式
  store_proxies.go                 # Proxy CRUD、代理删除事务
  store_agents.go                  # Agent身份、凭据、策略复核
  store_agent_commands.go          # 命令队列与ACK
  store_agent_host_isolation.go    # Host Isolation期望状态/重试/审计
  store_node_config.go             # NodeConfig读写、审批、批量乐观更新
  store_agent_apply.go             # Apply V2薄门面，实际逻辑仍在postgres包
  store_restore_security.go        # 恢复后的安全状态失效事务

  handlers.go                      # HTTP公共响应/解码工具及少量公共适配
  handlers_auth.go                 # 登录、当前用户、密码、Browser ticket
  handlers_settings.go             # 系统设置读写
  handlers_instances.go            # 实例与机器代理模式
  handlers_proxies.go              # 代理CRUD、批量绑定/删除
  handlers_proxy_import.go         # 代理导入解析、去重、导入HTTP入口
  handlers_overview.go             # 总览、远程Agent统计、日志
  handlers_agents.go               # Agent注册、查询、备注、Token、删除
  handlers_agent_runtime.go        # Agent配置、Mihomo更新信息/命令、心跳、命令ACK
  handlers_node_config.go          # 节点配置获取/保存/重试同步

  browser_websocket.go             # Browser WS ticket/session/连接生命周期
  browser_rpc.go                   # Browser RPC job、队列、worker、超时/并发槽
  browser_events.go                # Browser事件队列、发布、单写者
  agent_websocket.go               # Agent WS握手、会话注册/替换、read-dispatch主循环
  agent_websocket_protocol.go      # Agent消息解码、字段/状态校验、诊断脱敏、通用写入
  agent_websocket_apply.go         # Apply YAML构建、snapshot、配置发送、ACK/Activation
  agent_websocket_commands.go      # per-Agent命令锁、命令发送和ACK
  agent_websocket_revocation.go    # 复用现有撤权协议模块，不重复创建

  configgen.go                     # 配置生成公共入口和薄编排
  configgen_candidate.go            # Agent/模板/运行能力候选构建
  configgen_sync.go                 # 授权设备候选复核和pending标记
  configgen_proxy_yaml.go           # 代理清单投影、Mihomo代理/rule/proxy-group生成
  configgen_merge.go                # operator YAML与托管代理段合并、悬空引用清理
  configgen_validation.go           # YAML结构、唯一键、数据库代理清单校验
  configgen_persist.go              # 若确有持久化编排再建立；纯目录fsync helper可独立归入持久化文件
```

上述是目标候选文件，不要求一次创建全部文件。若某个文件职责不足以形成清晰边界，应合并相邻职责，不为凑文件数而拆分。所有新文件继续使用 `package app`。

### 1.2 允许的依赖方向

```text
HTTP Router / Middleware
        |
        v
HTTP Handler (request/response适配、鉴权后的参数验证)
        |
        +------> App orchestration / policy coordination
        |                    |
        |                    +------> Config candidate/build/merge
        |                    |
        |                    +------> Store facade
        |                                  |
        |                                  +--> postgresDB adapter
        |                                  +--> domain/repository
        |                                  +--> postgres AgentApplyRepository
        |
        +------> Browser WS / Agent WS transport
                              |
                              +--> protocol validation
                              +--> command / Apply orchestration
                              +--> Store facade
```

- Handler 不得反向依赖具体 SQL 实现。
- WebSocket transport 负责会话和协议，不得自行成为 Apply 状态机或授权数据的持久化所有者。
- Config generator 的纯 YAML 函数不得依赖 HTTP handler、WebSocket 或 Store 具体实现。
- Store facade 不得依赖 handler/transport。
- 同 package 文件间允许调用，但业务依赖方向仍须按上述规则；不得通过新增全局变量或包级可变状态隐藏依赖。

---

## 2. Store 专项拆分方案（P0）

审计基线和代理绑定重复实现的详细结论同时见综合台账批次 102、103；本节将其固化为四文件统一实施基准。

### 2.1 函数归属映射

| 当前行段/函数簇 | 目标文件 | 处理要求 |
|---|---|---|
| 20–87：`Store`、类型别名、`TemplateProfiles`、`OpenStore`、产品身份校验、迁移、初始化 | `store.go` | 保留构造与门面；不要移入 App 的 `store_lifecycle.go` |
| 89–148、216–279、556–606、2107–2129：设置、Agent settings、credential、设置创建/更新、Context查询 | `store_settings.go` | 先移动；普通/Context查询重复在单独批次统一 |
| 149–215：`DashboardOverviewSnapshot`、`GetDashboardOverviewSnapshotContext` | `store_dashboard.go` | 聚合快照字段与SQL一次性移动，不改统计语义 |
| 734–797：用户计数、管理员初始化、用户查询、密码更新 | `store_users.go` | 保持唯一管理员、启用状态、密码比较更新行为 |
| 798–893：Instance CRUD、机器代理模式 | `store_instances.go` | 保留机器模式默认值和兼容语义 |
| 894–1172：Proxy CRUD、单/批量删除、撤权事务 | `store_proxies.go` | 事务和锁顺序不可拆；绑定内部算法暂不在此阶段重写 |
| 1173–1318：设置删除、Agent credential删除、identity撤销、绑定/授权/运行时清理 | `store_agents.go` 或 `store_agent_revocation.go` | 同一删除事务完整移动；优先评估现有撤权模块 |
| 281–455、470–498、607–732：命令入队、Host Isolation状态/重试/审计、ACK | `store_agent_commands.go`、`store_agent_host_isolation.go` | 分开移动；ACK跨表原子性不变 |
| 499–554：`InvalidateRestoredSecurityState` | `store_restore_security.go` | 单独标记恢复调用链，不混入普通设置写入 |
| 1319–1553：NodeConfig读取、审批保存、乐观更新、批量保存 | `store_node_config.go` | YAML、审批、Apply失效必须保持原事务 |
| 1554–1667：Agent identity与Apply V2方法 | `store_agents.go`、`store_agent_apply.go` | Apply方法只能是postgres Repository薄委托 |
| 1668–1815：策略复核、策略状态事务、`invalidatePendingAgentApplyTx` | `store_agents.go` / `store_node_config.go` | helper归属按真实调用者确定；事务内调用不改变 |
| 1816–2100：绑定规范化、`replaceProxyAgentBindingsTx`、带绑定创建/更新代理 | 先留在现有绑定边界，后续收敛 | 与 `proxy_agent_bindings.go` 做行为矩阵后才提取共享事务原语 |
| 2107–2199：Context查询 | 对应领域文件 | 不保留重复SQL实现 |

### 2.2 必须优先处理的重复实现

目前 `store.go` 中单代理 `replaceProxyAgentBindingsTx` 与现有 `proxy_agent_bindings.go` 的批量授权替换有重叠的业务算法。

**不得**在纯移动批次中删除其中任何一个，也不得将批量替换改为逐条独立提交。

先建立并通过以下行为矩阵：

- 单代理授权新增、撤销、无变化。
- 多代理批量新增、撤销、混合变更、全部无变化。
- 未注册 Agent、缺失专属凭据、Agent 删除并发。
- Proxy 删除与绑定替换并发。
- Apply snapshot 与授权撤权并发。
- 撤权 outbox 的每 Agent 聚合代理 ID 完整性。
- no-op 不推进 authorization revision、不使 pending Apply 失效。

通过 PostgreSQL 真实并发测试后，才提取共享的事务内部原语；单代理、批量入口继续保留各自输入校验和事务语义。

### 2.3 Store 事务、锁和状态不变量

- Agent命令入队：凭据、稳定身份、pending command唯一性检查和命令写入保持同事务。
- Host Isolation：desired state、generation/digest、命令、审计写入保持同事务；retry不得拆成多次提交。
- Command ACK：pending command ID、旧/重复ACK判定、配置/Host Isolation回执和结果状态保持原子提交。
- Proxy删除/授权：维持既有顺序 Proxy rows → Agent credentials → stable Agent identities → binding rows → revision/outbox；不反向取锁。
- Agent删除：凭据撤销、稳定identity、授权快照、revision/epoch/outbox、active binding、Apply失效和运行时设置清理保持同事务。
- NodeConfig：配置内容、审批标记、Apply失效和模板来源更新保持既有事务边界；批量乐观更新保持全有或全无。
- `invalidatePendingAgentApplyTx` 继续在调用者事务中执行，不独立提交。
- Apply V2的generation/request fence、ACK、Activation、failed receipt和lifecycle watermark只由 `internal/persistence/postgres/agent_apply.go` 管理。
- SQL继续通过 `postgresDB`/`postgresTx` 参数重绑定适配器执行，不绕开 `bindPostgres`。

### 2.4 Context API收敛（独立批次）

已存在普通方法和Context方法并行SQL的包括：

- `GetSetting` / `GetSettingContext`
- `GetAgentSettings` / `GetAgentSettingsContext`
- `ListNodeConfigYAML` / `ListNodeConfigYAMLContext`
- `ListProxies` / `ListProxiesContext`
- `ListRegisteredAgentMachineCodes` / `ListRegisteredAgentMachineCodesContext`
- `GetNodeConfig` / `GetNodeConfigContext`

目标是普通入口委托Context实现，确保SQL只有一个来源。但必须保留空值、排序、错误包装和返回结构。

缺少Context入口的写操作需逐个检查调用者；不得批量把 `context.Background()` 替换成HTTP request context，因为这会改变取消语义。先增加Context入口，再逐个迁移调用者，旧方法保留兼容委托。

---

## 3. HTTP Handlers 专项拆分方案（P0）

### 3.1 当前函数簇与目标文件

| 当前行段/函数 | 目标文件 | 责任边界 |
|---|---|---|
| 34–58：`writeJSON`、`writeErr`、`decodeLimited`、`decode`、`decodeErrorStatus`及请求体限制常量 | `handlers.go` 或现有 `httpapi`公共包 | 只保留真正跨handler共用的HTTP适配工具；不要重复造JSON/解码工具 |
| 59–85：`handleCreateBrowserEventsTicket` | `handlers_auth.go` | Browser ticket创建与认证会话边界；ticket实际消费仍在Browser WS生命周期 |
| 86–194：登录、当前用户、密码验证/修改、密码规则 | `handlers_auth.go` | 登录限速、bcrypt时序保护、auth version/session撤销不变 |
| 195–301：内部设置过滤、设置查询/更新 | `handlers_settings.go` | policyMutation锁、设置验证、复核门禁和候选同步顺序不变 |
| 302–413：Instance CRUD、机器代理模式 | `handlers_instances.go` | 参数校验和路由/模式语义不变 |
| 414–717：Proxy list/create/update/delete/bulk bind/bulk delete、ID校验 | `handlers_proxies.go` | policyMutation锁、授权校验、门禁、Store事务、候选同步顺序不变 |
| 423–437：代理导入解析/类型规范化/指纹/去重适配 | `handlers_proxy_import.go` 或现有proxyimport包 | 纯解析能力已委托 `proxyimport`；仅保留必要兼容包装 |
| 718–787：Overview统计、日志、远程Agent状态统计、release asset类型 | `handlers_overview.go` | Dashboard API字段合同与前端保持一致 |
| 788–867：`handleImportProxies` | `handlers_proxy_import.go` | 导入请求体限制、去重、批量创建、策略门禁及部分成功响应不变 |
| 868–954：注册输入验证、常量时间secret比较、`handleAgentRegister` | `handlers_agents.go` | 注册限速、token分配/撤销互斥、完成注册后发布状态不变 |
| 955–1067：`handleAgentConfig`、machine code请求解析 | `handlers_agent_runtime.go` | Agent配置下发、JWT身份、Context校验及ETag不变 |
| 1068–1307：Mihomo更新信息、更新命令、Agent command/ACK | `handlers_agent_runtime.go` | 命令授权、pending状态、ACK幂等和事件发布不变 |
| 1308–1387：`handleAgentHeartbeat` | `handlers_agent_runtime.go` | telemetry校验、持久化节流、连接代次和事件合同不变 |
| 1388–1465：`handleDeleteAgent` | `handlers_agents.go` | Token/registration/WS撤销、Store撤权、事件发布顺序不变 |
| 1466–1698：Agent配置辅助筛选、`AgentInfo`、Agent列表、备注、Token生成 | `handlers_agents.go` | AgentInfo JSON字段、排序、状态来源、专属Token语义不变 |
| 1699–1859：NodeConfig读取、保存、重试同步、ETag匹配 | `handlers_node_config.go` | 409/ETag、候选摘要、审批、Apply门禁、错误码与响应体合同不变 |

### 3.2 Handler层职责边界

Handler只负责：
- HTTP method/path参数和请求体解析。
- 用户/Agent身份与授权适配（认证主体仍由现有middleware/auth负责）。
- 请求字段格式、范围和业务输入校验。
- 调用App编排/Store接口。
- 将既有错误映射为既有HTTP状态码、JSON字段和中文错误信息。

Handler不负责：
- 直接拼SQL或访问 `a.store.db`。
- 自己实现跨表事务。
- 复制Apply V2状态机。
- 复制配置生成/合并算法。
- 自行管理WebSocket连接、事件队列或后台goroutine。

### 3.3 已发现的边界问题

- `validateExistingProxyIDsContext`（当前约571行起）直接访问 `a.store.db.QueryContext`，绕过Store门面。后续应移入Store的批量代理ID校验方法，Handler只调用门面。需要保留1–500数量限制、重复/非正ID拒绝、缺失ID的 `sql.ErrNoRows` 映射和错误包装。
- Settings、Proxy、MachineProxyMode等修改入口使用 `policyMutationMu`。移动文件不得更换锁实例、缩短临界区或漏掉解锁。
- 代理变更目前存在“先建立Agent策略复核门禁，再修改共享输入，再重新同步候选”的fail-closed流程。不能将门禁挪到写入之后，也不能因为拆分将多个步骤误认为一个可回滚事务；当前跨步骤失败语义必须保持。
- 注册和删除Agent必须保留与token分配/撤销的互斥关系。
- NodeConfig保存必须保留候选摘要/ETag/409冲突语义，冲突时不得改变YAML、审批门禁或Apply状态。
- Browser ticket创建与Browser WS ticket消费不能拆散其签发、过期和一次性消费合同。

### 3.4 既有独立Handler文件，不得重复拆分

继续复用：
- `host_isolation_handlers.go`
- `source_cidr_handlers.go`
- `source_cidr_routing_handlers.go`
- `source_cidr_pool_handlers.go`
- `template_profiles.go`
- `template_profile_apply.go`
- 其他已经独立的专门业务Handler。

Router注册、middleware顺序、认证边界、Store access gate、恢复fail-closed gate不属于本次handler文件移动范围；只有在移动后编译/路由测试要求时才更新引用，不得重新设计路由。

---

## 4. Agent 与 Browser WebSocket 专项拆分方案（P0）

### 4.1 首要原则：这是两个协议生命周期，不是一个WebSocket模块

当前 `agent_websocket.go` 同时承载Browser管理端WebSocket和Agent控制通道。必须先按协议和生命周期分离，再拆各自的职责文件。不能只按行数切段。

### 4.2 Browser WebSocket目标拆分

| 当前行段/函数簇 | 目标文件 | 职责 |
|---|---|---|
| 45–198：ticket、RPC job、client结构、ping、连接槽、upgrader、session revoke | `browser_websocket.go` | ticket/session/连接资源生命周期；复用现有认证状态 |
| 200–628：`handleBrowserEventsWebSocket` | `browser_websocket.go` | 握手、ticket消费、origin检查、连接登记、关闭清理；保留主循环与连接生命周期完整 |
| 629–905：JSON写入、HTTP handler执行、RPC job创建/入队、worker、RPC context | `browser_rpc.go` | RPC并发槽、读写分类、请求超时、取消、队列背压、HTTP handler dispatch |
| 906–974：事件入队、事件writer、发布 | `browser_events.go` | 事件缓冲、单写者、队列溢出关闭并要求客户端重连拉取权威快照 |
| `revokeBrowserEventSessions*` | `browser_websocket.go` | session revoke保留在连接生命周期模块；密码修改的except连接语义不变 |

Browser WS不变量：
- 连接ticket校验和一次性消费行为不变；Origin必须仍与Host匹配且仅允许HTTP/HTTPS。
- 每连接RPC队列与事件队列的容量、全局read/write/connection slot限制不变。
- RPC read-only/write分类、每任务deadline、request_id关联和cancel传播不变。
- 写RPC与读RPC的全局并发限制不可合并为一个无差别池。
- 事件队列溢出时必须关闭连接并让客户端重新获取权威快照；不得静默丢事件后继续运行。
- 连接关闭必须取消排队和执行中RPC，等待后台worker/ping/writer退出；不能send-on-closed、重复释放slot或泄漏goroutine。
- Browser WS的Store lease必须继续按ticket握手和每个RPC分别获取；不得把整个升级连接一直持有Store read lock，否则PostgreSQL restore可能等待无限期。

### 4.3 Agent WebSocket目标拆分

| 当前行段/函数簇 | 目标文件 | 职责 |
|---|---|---|
| 975–1016：连接关闭、`agentWSConnection`、ping loop | `agent_websocket.go` | Agent session资源和连接代次生命周期 |
| 1017–1159：消息别名/JSON解码、duplicate成员拒绝、状态/telemetry校验、命令ID、脱敏、安全错误、通用写入 | `agent_websocket_protocol.go` | 纯协议解析、字段校验和诊断净化；不持有会话状态 |
| 1162–1609：`handleAgentWebSocket` | `agent_websocket.go` | 认证升级、pending session登记、restore gate复查、per-Agent锁、会话替换、read loop和dispatch；先保持整体函数，只有形成清晰生命周期helper后才进一步拆 |
| 1610–1741：Apply YAML、snapshot创建、generation验证 | `agent_websocket_apply.go` | Apply orchestration调用；持久化仍交Store/Apply Repository |
| 1742–1875：配置发送和发送前验证/锁定 | `agent_websocket_apply.go` | 配置帧协议、request/generation fence、策略变更并发保护 |
| 1876–1922：Apply ACK、Activation ACK | `agent_websocket_apply.go` | ACK/Activation适配；不实现数据库状态机 |
| 1923–2020：per-Agent command lock、命令发送/ACK | `agent_websocket_commands.go` | 同一Agent命令串行、不同Agent并行、ACK匹配 |

### 4.4 现有撤权模块复用

`agent_websocket_revocation.go` 已经承载：
- 撤权消息类型判定。
- 撤权通知发送。
- 撤权清理ACK。
- 撤权确认ACK。

它必须继续独立存在。新建 `agent_websocket_revocation_*.go` 同义实现属于重复拆分，禁止。

### 4.5 App状态和锁的唯一所有权

以下字段均定义在 `router.go` 的 `App` 上。拆文件不意味着重新创建锁；锁仍只有一个实例，不能改成每模块各持一把同义锁。

| App字段 | 保护的状态/职责 | 拆分约束 |
|---|---|---|
| `agentWSMu` | Agent活动/待处理连接、telemetry序列和关联状态 | 连接表与pending表唯一owner；锁内不得执行可能阻塞的网络关闭或数据库IO |
| `agentWSCommandMu`、`agentWSCommandLocks` | 每Agent命令锁表 | 只允许一个per-Agent锁注册表；保持command lock → agentWSMu的既有顺序 |
| `browserWSSessionMu` | Browser session撤销/认证生命周期协调 | 与 `browserWSMu` 的获取顺序保持不变 |
| `browserWSMu`、`browserWSClients` | Browser WS client集合 | 集合的唯一owner；快照后再执行网络关闭 |
| `browserTicketMu`、`browserTickets` | Browser ticket状态 | 保持ticket清理、过期和消费互斥 |
| `policyMutationMu` | 共享策略输入修改与Apply snapshot的互斥 | Handler移动后仍使用同一个锁；不得在模块内创建新锁 |
| `configPublishMu` | 配置发布并发协调 | 继续由现有App持有；明确所有调用者和获取顺序，不在configgen中复制 |
| `storeAccessMu`、`storeRestoreInProgress`、`storeRestoreFailed` | Store访问租约与restore切换fail-closed | 继续由store lifecycle/restore协调逻辑唯一管理；WS拆分不得绕过 |
| `webSocketsClosing` | 关闭期间阻止升级连接逃逸 | Browser/Agent连接登记均须保留检查 |
| `restoreRequestMu` | restore请求串行化 | 不迁移到WS模块 |

Agent WS关键生命周期顺序：
1. 从请求认证机器码。
2. Upgrade成功。
3. 立即登记pending session，使shutdown/restore/revocation能取消等待中的连接。
4. 检查restore/shutdown gate。
5. 获取per-Agent command lock。
6. 在锁保护下重新验证credential，避免JWT验证与Upgrade之间发生撤权竞态。
7. 按既有顺序更新活动连接代次；旧连接先取消，再在全局锁外关闭。
8. 释放command lock后开始read loop和ping后台任务。
9. 退出时cancel session、关闭socket、等待session后台任务、再清理pending/active表。
10. 每帧写状态前验证当前连接generation，旧连接不得覆盖新连接状态。

必须保持：
- 单连接唯一session generation；断线后generation watermark不回退，避免ABA。
- 每Agent命令顺序；不能让不同Agent共用一把全局慢锁。
- Ping只用WriteControl；数据帧写入仍遵守当前连接写入约束和deadline。
- 关闭socket必须打断阻塞读写；后台goroutine WaitGroup Add/Wait时序合法。
- 认证复验、restore gate、revocation和connection replacement的竞态保护不变。
- telemetry先校验再持久化；脱敏必须在日志、数据库状态和Browser event可见之前执行。
- Apply generation/request/policy fence和ACK/Activation流程不改变。

---

## 5. ConfigGen 专项拆分方案（P0）

### 5.1 当前职责簇与目标文件

| 当前行段/函数簇 | 目标文件 | 责任边界 |
|---|---|---|
| 21–94：`baseTemplate`、`proxyOut`、YAML唯一键校验、Agent proxy config规范化、indent | `configgen_validation.go` 或 `configgen_proxy_yaml.go` | 纯函数先拆；模板常量保留在生成模块或独立模板文件 |
| 95–184：`BuildConfigForMachine*` | `configgen.go` | 对外公共入口和薄编排；不再承载大段YAML拼装 |
| 185–223：Mihomo secret读取/创建、authorized configs pending入口 | secret归 `configgen.go`薄编排或 `store_settings.go`调用；pending归 `configgen_sync.go` | secret是持久化协调，不是纯YAML；不得在纯生成函数内隐式创建凭据 |
| 224–439：授权节点候选同步、节点候选构建、模板候选、runtime capability candidate | `configgen_sync.go`、`configgen_candidate.go` | 区分纯candidate build与需要写入review gate的同步编排 |
| 440–475：routing mode normalization、controller host解析 | `configgen_proxy_yaml.go` | 纯输入规范化函数；保留旧mode映射 |
| 476–751：代理投影、代理校验、proxy/group/rule/DNS生成 | `configgen_proxy_yaml.go` | 纯函数优先；只接受已经授权的代理清单和设备策略输入 |
| 752–999：managed rules/groups合并、dangling references清理 | `configgen_merge.go` | 纯YAML section merge算法，不访问Store/App |
| 1000–1104：完整节点YAML合并编排 | `configgen_merge.go` | 保留secret/mode/proxies/rules/groups的权威优先级及fail-closed替换 |
| 1105–1131：数据库代理清单约束校验 | `configgen_validation.go` | 禁止YAML自带proxy-providers和越权动态成员 |
| 1132–1142：`syncConfigDirectory` | `configgen_persist.go` 或现有配置持久化模块 | 只保留真实存在的目录fsync用途；不得虚构配置文件保存层 |

### 5.2 目标生成流水线

```text
BuildConfigForMachineContext
        |
        v
读取授权代理清单 / Agent来源CIDR / Settings / routing mode
        |
        v
获取或读取设备专属Mihomo Secret
        |
        v
纯代理投影与输入校验
        |
        v
生成 proxies / proxy-groups / rules / managed DNS
        |
        v
normalizeAgentProxyConfig
        |
        v
(如有operator或template base YAML)
validate unique YAML keys + database inventory
        |
        v
merge managed secret/mode/proxies/groups/rules
        |
        v
prune dangling proxy/group/rule references
        |
        v
重新应用Master DNS与fail-closed约束
        |
        v
最终YAML结构校验并返回候选
```

候选生成与持久化审批必须分离：
- Build/candidate函数不应保存NodeConfig、不应自动批准、不应自动Apply。
- `syncAuthorizedNodeConfigsContext` 是有状态编排：先设置pending review fail-closed gate，再按稳定排序生成候选，最后更新review状态。
- 模板候选必须验证运行能力快照、platform scope和已存在的设备专属Secret；候选预览不得偷偷创建新设备凭据。
- 模板Profile apply/rollback已经有 `template_profile_apply.go`，不得复制模板版本事务或回滚算法到configgen。
- Apply snapshot创建和发送仍由现有Apply链路负责。

### 5.3 生成结果必须严格保持的规则

- 代理出口只能来自Master数据库授权清单；不能从用户YAML的proxy-provider引入额外出口。
- Agent只使用显式 `proxy_agent_bindings` 授权关系；legacy `proxies.machine_code` 不得成为隐式授权来源。
- 代理记录只定义出口；机器路由模式以 `machine_proxy_settings` 为唯一来源。
- 代理名校验、重复名称、保留策略名、逗号/控制字符、协议类型、地址和端口验证不变。
- 代理YAML不得使用隐藏策略覆盖的YAML merge alias；重复mapping key必须拒绝。
- PROXY group成员必须来自生成的授权代理或合法自定义group；无可用代理时不生成空PROXY group。
- 删除代理后必须清除悬空引用；空静态group和无效策略目标必须保持REJECT/fail-closed，不得回退DIRECT。
- generated secret、mode、proxies、managed groups/rules优先级不变；自定义规则顺序和最终唯一MATCH规则不变。
- 当前控制器域名 `v2net.cc` 规则约束保持：域名族仅保留一条 `DOMAIN-SUFFIX,v2net.cc,DIRECT`；不得再生成冗余的 `DOMAIN,bind.v2net.cc,DIRECT`。
- fake-ip-filter中v2net域名族按既有约束只保留 `+.v2net.cc`。
- Mihomo DNS仍由 `internal/mihomo/dns` 相关实现负责；configgen调用该模块，不复制DNS provider解析、Bootstrap和普通加密上游逻辑。
- Source CIDR路由仍由现有 `source_cidr_routing.go` 等模块提供设备级数据；configgen只消费经过授权和校验的结果。
- 整段来源CIDR、地址池分配、保留地址规则不在configgen中另写一套实现。
- Mihomo配置输出必须保持Linux与RouterOS共用的兼容YAML约束。

### 5.4 internal/mihomo边界评估

可以考虑把纯YAML/纯Mihomo领域规则放入现有 `internal/mihomo`，但必须满足：
- 不反向依赖 `internal/app`。
- 不直接访问Store/数据库/App状态。
- 输入输出类型尽可能独立于app领域对象。
- 不复制现有DNS、runtime capability或proxy validation算法。
- 只有当逻辑确属可复用Mihomo领域规则时才迁移；否则先在app package内拆文件。
- 跨包迁移需单独列出导出API和调用方，不与第一轮纯移动混在一起。

---

## 6. 四大文件的统一依赖/状态所有权矩阵

| 领域状态/能力 | 唯一所有者 | 其他模块允许的行为 |
|---|---|---|
| 用户/Agent凭据与业务数据 | Store/PostgreSQL Repository | Handler/WS读取和调用Store，不直接SQL |
| Apply V2 generation、ACK、Activation、receipt | `internal/persistence/postgres/agent_apply.go` | Store薄门面、WS协议适配和编排 |
| Agent活动/待处理WS session | `App.agentWSMu`及连接表 | Agent WS生命周期模块维护 |
| per-Agent command serialization | `App.agentWSCommandMu`及锁表 | 命令/WS模块使用同一把锁注册表 |
| Browser ticket/session/client集合 | App Browser ticket/session字段 | Browser WS模块维护 |
| Browser RPC任务/事件队列 | 每个 `browserEventClient` | RPC worker / event writer消费，不复制队列 |
| policy input mutation fence | `App.policyMutationMu` | Handler和Apply orchestration共享 |
| config publish coordination | `App.configPublishMu` | 发布调用方共享，不在configgen另建锁 |
| Store restore lease/gate | `store_lifecycle.go` + App restore字段 | Handler/WS遵守门禁，不自行切换Store |
| Agent策略候选YAML | ConfigGen纯构建流水线 | Handler/WS调用并传递候选，不自行拼YAML |
| NodeConfig审批/保存状态 | Store NodeConfig事务 | Handler负责HTTP合同，ConfigGen负责候选 |
| Agent撤权协议与outbox | 现有撤权Store/WS模块 | 复用现有实现，不另建同义状态 |

---

## 7. 统一实施顺序（后续以此台账推进）

### 阶段 0：实施前冻结与映射
- 每次开始前重新确认 `dev` HEAD和四个文件blob；若已变化，先将新增差异归类，不覆盖新提交。
- 记录每个函数的原始签名、调用者、目标文件和已有测试。
- 为App锁建立完整获取/释放顺序图；对WS建立连接状态转换和goroutine所有权图。
- 为Store事务建立函数 → SQL表 → 锁 → commit/rollback矩阵。
- 为ConfigGen建立纯函数调用图和生成结果golden样本。
- 本阶段不改生产逻辑。

### 阶段 1：Store低风险纯移动
- 先移动users、instances、dashboard、settings纯查询/写入函数。
- 保持签名、SQL、错误、参数、Context和返回值不变。
- 不处理代理绑定算法去重，不改变Context语义。

### 阶段 2：Handlers纯移动
- 按auth/settings/instances/proxies/import/overview/agents/runtime/node_config移动。
- 仅修正包内引用或重复helper，不更改Router路径、中间件、JSON字段、状态码、ETag、错误消息。
- 将Handler直连 `a.store.db` 的ID校验收敛到Store门面，作为有单独测试的边界修复，不夹带SQL行为变化。

### 阶段 3：NodeConfig/Agent/命令/Host Isolation Store移动
- 先按完整事务整体移动。
- 保持credential、identity、binding和Apply锁顺序。
- 运行ACK、撤权、Host Isolation、NodeConfig和Apply专项测试。

### 阶段 4：Browser WebSocket拆分
- 先拆RPC队列/worker和事件队列/writer，再拆连接生命周期。
- 连接关闭、取消、WaitGroup和slot释放顺序必须通过并发、断线和soak测试。

### 阶段 5：Agent WebSocket拆分
- 先协议纯函数，再Apply和commands，最后评估主handler内部生命周期helper。
- 保持generation fence、per-Agent锁、credential复验、restore gate、单连接写入和ACK语义。
- 现有revocation模块只复用。

### 阶段 6：ConfigGen纯函数拆分
- 先拆YAML validation、proxy YAML build、managed merge。
- 再拆candidate builder和sync orchestration。
- 最后评估internal/mihomo跨包迁移；若无明显收益，不做跨包迁移。
- 用golden测试证明生成结果无意外差异。

### 阶段 7：重复算法与Context API专项收敛
- 代理绑定单/批量共享事务内部原语。
- Store普通/Context SQL统一。
- Handler直连Store DB全面清理。
- 这些是行为变更风险高于纯移动的独立批次，必须单独提交测试证据，但仍在既有PR #691范围内完成，不拆新PR。

---

## 8. 测试与验收矩阵

### 8.1 通用门槛
- `gofmt`检查。
- `go test ./...`。
- `go vet ./...`。
- Go race检测。
- 变更包的定向测试。
- 真实PostgreSQL集成测试；不能用SQLite替代行锁/死锁/事务隔离验证。
- 所有因环境变量缺失而Skip的PostgreSQL测试必须单列，不能写成通过。
- 每次阶段性提交必须记录SHA、测试命令、通过/失败/Skip及日志证据。

### 8.2 Store
- `store_test.go`
- `store_agent_ack_regression_test.go`
- `store_lifecycle_test.go`
- `proxy_agent_bindings_test.go`
- `proxy_agent_bindings_postgres_test.go`
- `agent_apply_transaction_test.go`
- `agent_apply_revocation_race_postgres_test.go`
- `agent_apply_ack_revocation_lock_order_postgres_test.go`
- `agent_activation_revocation_lock_order_postgres_test.go`
- Host Isolation audit/command atomic tests
- NodeConfig批量回滚、stale snapshot、racing insert、审批和Apply失效测试

### 8.3 Handlers
- `handlers_test.go`
- `router_test.go`
- `agent_auth_regression_test.go`
- `agent_registration_regression_test.go`
- `agent_registration_e2e_test.go`
- `http_agent_command_ack_regression_test.go`
- `host_isolation_handlers_test.go)
- `source_cidr_*` handler tests
- `template_profiles_test.go`及template apply/rollback tests
- 覆盖认证、CSRF/Origin、请求体限制、状态码、错误消息、JSON字段、ETag/If-None-Match、409冲突。

### 8.4 WebSocket
- `agent_websocket_test.go`
- `agent_websocket_concurrency_test.go`
- `agent_websocket_disconnect_test.go`
- `agent_websocket_lock_context_test.go`
- `agent_websocket_ping_test.go`
- `agent_websocket_restart_integration_test.go`
- `agent_websocket_soak_test.go`
- `agent_apply_websocket_test.go`
- `browser_websocket_async_test.go)
- `agent_websocket_revocation_test.go`
- `agent_websocket_revocation_reconnect_postgres_test.go)
- 覆盖慢客户端、队列满、RPC deadline/cancel、断线重连、旧session覆盖、新旧ACK竞态、shutdown/restore期间升级、WaitGroup泄漏和goroutine泄漏。

### 8.5 ConfigGen
- `configgen_test.go`
- `mihomo_dns_integration_test.go)
- 现有Source CIDR routing、proxy binding、template candidate/apply tests
- 对关键配置建立golden样本：空代理、单代理、多代理、不同routing mode、来源CIDR、模板YAML、无PROXY group、悬空引用、重复YAML key、proxy-provider注入、DNS覆盖。
- 比较生成结果的语义结构；对稳定序列化输出再比较字节级差异。
- 保留最终唯一MATCH、fail-closed REJECT、managed DNS、设备专属secret和授权代理清单。

### 8.6 最终CI
- 在包含所有源码、测试和本台账更新的最终HEAD上运行PR #691完整workflow。
- 每项CI必须提供可点击GitHub Actions链接；没有运行链接时明确说明未运行，不得写通过。
- PR继续Draft/Open，除非用户明确授权变更；不部署、不发布。

---

## 9. 完成定义（Definition of Done）

四个文件拆分只有同时满足以下条件才算完成：

1. 每个原函数都有旧文件/旧签名 → 新文件/新签名映射，无遗漏、无重复实现。
2. 依赖方向清晰，没有新增循环依赖、隐藏全局状态或重复锁。
3. 每一份可变状态只有一个明确owner。
4. Store事务范围、SQL顺序、锁顺序、回滚语义未改变；若有必要改变，必须作为单独设计变更说明并有专项测试。
5. HTTP API、WebSocket协议、错误码、JSON字段、ETag、认证和fail-closed合同无意外变化。
6. ConfigGen关键golden输出和策略不变量通过。
7. 全量测试、Race、Vet和所需PostgreSQL集成测试完成；Skip明确列出。
8. 最终PR workflow全部结果有链接。
9. 台账记录每个阶段的提交SHA、改动文件、函数迁移清单、测试命令与结果、剩余风险。
10. 不以行数下降、文件数量增加或编译通过单独作为验收。

---

## 10. 当前执行状态

| 项目 | 状态 |
|---|---|
| 四个源文件基线核对 | 已完成 |
| Store专项函数/事务审计 | 已有综合批次102/103；纳入本台账 |
| Handlers函数职责拆分规划 | 本台账已制定 |
| Browser/Agent WebSocket生命周期与状态owner规划 | 本台账已制定 |
| ConfigGen候选/纯生成/合并/校验边界规划 | 本台账已制定 |
| 生产代码拆分 | 尚未开始 |
| 本次新增生产行为 | 无 |
| 本次CI | 未运行（仅新增审计文档） |

### 后续台账维护规则

- 后续优化必须先读取本文件，不重复从零审计四个源文件。
- 每次实施前核对最新HEAD；台账中的行号仅是本次基线参考，后续以函数名和签名为准。
- 每阶段完成后，在对应章节追加“实施记录”：提交SHA、函数迁移映射、实际调用方向、事务/锁验证、测试结果和未完成项。
- 发现与本台账冲突的新事实时，先更新本台账并说明依据，再实施；不允许静默改变既定架构。
- 已经移动并验证的函数不重复移动；已完成的测试不重复无差别执行，除非后续变更影响其覆盖范围。


## 6. 首轮拆分实施记录（2026-12-29）

### 6.1 ConfigGen 纯合并/校验函数提取

- 实施提交：`346c51b3f56d6d69fe8d2a48ee30e334036da4b6`
- 变更范围：仅在 `server/internal/app` 同一 Go package 内移动函数；未改变函数签名、调用点、SQL、API、WebSocket、配置生成算法或业务状态。
- 新文件：`server/internal/app/configgen_merge.go`
- 从 `configgen.go` 移出的函数：
  - `validateUniqueYAMLMappingKeys`
  - `mergeManagedRuleValues`
  - `mergeManagedProxyGroupValues`
  - `pruneDanglingProxyReferences`
  - `mergeManagedProxySections`
  - `validateDatabaseManagedProxyInventory`
- 新文件显式依赖：`fmt`、`strings`、`gopkg.in/yaml.v3`；保持同 package 访问，不引入新抽象或跨 package 依赖。
- 目的：把 YAML 唯一键检查、代理/规则合并、悬空引用清理和数据库代理清单校验集中到单一职责文件；ConfigGen 主文件保留候选生成与上层编排。
- 本次未移动 `syncAuthorizedNodeConfigsContext`、候选生成、secret创建或 `syncConfigDirectory`，避免把有状态编排与纯函数混在一起。
- 本次仅做函数原样提取，没有调整规则优先级、PROXY缺失时的REJECT策略、proxy-provider拒绝策略、最终MATCH唯一性、DNS注入时序或模板合并语义。

### 6.2 首轮验证状态

- GitHub branch `dev` 已更新至实施提交。
- 通过GitHub文件读取复核：原文件与新文件均存在；6个函数均已从原文件移出，新文件包含提取内容。
- 当前提交的 `push` 与 `pull_request` workflow run 查询均未返回运行记录。**CI尚未运行/尚无结果，不得标记通过。**
- 本执行环境无法解析 `github.com`，本地 `git clone` 失败，因此本轮没有运行 `gofmt`、`go test ./...`、`go test -race ./...`、`go vet ./...` 或 PostgreSQL 集成测试。此限制必须在最终验收时保留，直到由可运行的CI提供证据。
- 本轮只完成ConfigGen第一组纯函数文件拆分；Store、Handlers、Browser/Agent WebSocket尚未实施拆分。不得将整个四文件拆分标记为完成。

### 6.3 下一批执行顺序

1. 在有可运行Go工具链/CI的环境中，先验证本次提交的编译与全量测试；若发现格式或编译问题，优先修复本批。
2. 继续ConfigGen剩余纯投影/格式化函数的拆分，先保持原样移动，再做独立行为优化。
3. Store按台账第2节从低风险查询/用户/实例/设置分组开始；事务与锁敏感函数单独成组。
4. Handlers按台账第3节拆分HTTP适配层；WebSocket按台账第4节拆分协议纯函数、RPC/事件队列，再评估生命周期。
5. 每批在本节追加真实提交SHA、文件映射和验证结果；任何未执行的测试必须明确标记。


### 6.4 ConfigGen 第二组纯辅助函数提取

- 实施提交：`3c588ed2b9d33acb27fba83b96765e06d8ed6139`
- 新文件：`server/internal/app/configgen_helpers.go`
- 从 `configgen.go` 原样移动：
  - `normalizeProxyRoutingMode`
  - `marshalProxiesWithoutAliases`
  - `indent`
  - `normalizeAgentProxyConfig`
- 保持原函数签名和同 package 调用方式；不改变代理路由模式映射、YAML序列化方式、缩进结果或Mihomo代理配置规范化实现。
- 本次不移动 `controllerHostFromSettings`（涉及环境变量优先级）和 `buildConfigFromProxiesWithMode`（承载代理投影、来源CIDR、DNS及fail-closed策略），避免在无本地测试环境时将策略核心与纯辅助函数混合移动。
- 本批仅通过GitHub文件对象创建与分支更新完成；尚未运行gofmt、Go编译、单元测试、Race、Vet或PostgreSQL集成测试。CI workflow run查询尚无证据时不得标记通过。


### 6.4 ConfigGen 第二组纯辅助函数提取（已复核提交树）

- 实施提交：`86d35956971dda4f1a7612ceeaafad84cc2d5383`
- 新文件：`server/internal/app/configgen_helpers.go`
- 从 `configgen.go` 原样移动：`normalizeProxyRoutingMode`、`marshalProxiesWithoutAliases`、`indent`、`normalizeAgentProxyConfig`。
- 保持原函数签名和同 package 调用方式；不改变代理路由模式映射、YAML序列化方式、缩进结果或Mihomo代理配置规范化实现。
- 不移动涉及环境变量优先级的 `controllerHostFromSettings`，也不移动承载代理投影、来源CIDR、DNS及fail-closed策略的 `buildConfigFromProxiesWithMode`。
- 代码提交树已复核，确保新文件与此前第一批 `configgen_merge.go` 同时存在。此前一次台账更新使用了较早的tree作为基底，造成第二批文件未保留；已在本提交中修正并重新核对，当前提交树是完整累计状态。
- 本批尚未运行gofmt、Go编译、单元测试、Race、Vet或PostgreSQL集成测试；CI尚无运行结果，不得标记通过。


### 6.5 Store 低风险职责拆分

- 实施提交：`fb4dfd5ebc72ccf583fbf55bda5c4c7b1728be12`
- 新增文件：
  - `server/internal/app/store_users.go`
  - `server/internal/app/store_instances.go`
  - `server/internal/app/store_dashboard.go`
- 函数迁移映射：
  - users：`CountUsers`、`CountEnabledAdmins`、`CreateUser`、`CreateInitialAdmin`、`UserByUsername`、`UserByUsernameContext`、`UpdatePassword`、`UpdatePasswordContext`。
  - instances：`ListInstances`、`CreateInstance`、`DeleteInstance`。
  - dashboard：`GetDashboardOverviewSnapshotContext`。
- 三个新文件继续处于 `package app`，只移动原有Store方法；没有更改SQL文本、参数、排序、错误返回、事务边界或Context委托行为。
- `CreateInitialAdmin` 的首次管理员改密标记和存量管理员不受影响的既有策略保持原样。
- 本批没有触碰代理绑定、Agent授权、Apply事务、Host Isolation、NodeConfig或恢复安全相关代码。
- 目前仅完成源码文件对象提交与GitHub文件结构变更；尚未执行Go格式化、编译、单元测试、Race、Vet及PostgreSQL集成测试。不能据此宣称行为等价已由测试证明。


### 6.6 Handlers 公共HTTP适配工具拆分

- 实施提交：`0adf1d7fd1298e54236b3307b6d09cca5e2b278a`
- 新文件：`server/internal/app/handlers_common.go`
- 从 `handlers.go` 移动：`writeJSON`、`writeErr`、`decodeLimited`、`decode`、`decodeErrorStatus`，以及共享的 `maxJSONRequestBody`、`errRequestBodyTooLarge` 声明。
- 所有函数/变量保持原名称和签名，继续由同一 `package app` 共享；内部仍委托 `internal/httpapi`，没有新增HTTP实现或改变响应合同。
- `writeErr` 的日志记录与错误响应行为保持原样；请求体限制常量和解码错误状态映射保持原样。
- 本批没有移动具体业务Handler、直接数据库访问或Agent/WebSocket生命周期逻辑。
- 本批尚未运行gofmt、Go编译、单元测试、Race、Vet或PostgreSQL集成测试；需在最终可运行CI中验证。


### 6.7 Store settings职责拆分（统一批次）

- 基线 HEAD：`d33625e00faaf2c019df517a1966f6920b3b0c6f`。
- 新文件：`server/internal/app/store_settings.go`。
- 从 `store.go` 原样移动：`GetSetting`、`GetSettingContext`、`GetSettings`、`GetSettingsContext`、`GetAgentSettings`、`GetAgentSettingsContext`、`AgentMachineCredential`、`AgentMachineCredentialContext`、`CreateSettingIfAbsent`、`CreateSettingIfAbsentContext`、`UpdateSettings`、`UpdateSettingsContext`、`DeleteSettings`。
- 保持同一 `package app`、原函数签名与SQL；不改变设置键筛选范围、Agent凭据读取、Context取消语义、更新排序优先级、事务提交/回滚边界或错误返回。
- `initializeSettings` 保留在 `store.go`，因为它属于Store启动初始化路径，不混入运行期设置Repository。
- 本次仅进行职责文件拆分；没有改变设置数据模型或调用方。
- 代码提交后必须核验新旧函数映射、文件树累计完整性；当前环境没有执行gofmt/Go测试的证据，不能提前标记测试通过。精确HEAD的CI结果另行记录。


### 6.8 Handlers 设置与实例 HTTP 适配层拆分（统一批次）

- 基线 HEAD：`b71962ec705b93134d4a5f52223e49264dd107bd`。
- 新增 `server/internal/app/handlers_settings.go`：迁移 `isInternalSettingKey`、`handleGetSettings`、`handleUpdateSettings`。
- 新增 `server/internal/app/handlers_instances.go`：迁移 `handleListInstances`、`validateInstance`、`handleCreateInstance`、`handleDeleteInstance`。
- 两个文件仍属于 `package app`；只移动函数，不改路由注册、中间件、请求/响应JSON、状态码、错误消息、DNS解析器验证、策略变更锁、设置变更复核门禁或Store调用顺序。
- 设置处理仍先过滤内部凭据，再验证DNS与代理模式，计算实际变更，建立待复核门禁，保存设置并触发既有同步；实例处理仍保留URL校验与原有冲突/不存在状态码。
- 本批尚未运行gofmt、Go编译、单元测试、Race或Vet；后续必须在精确HEAD的CI中确认。纯文件迁移不等于已经通过行为回归验证。


### 6.9 Handlers 登录与密码管理拆分（统一批次）

- 基线 HEAD：`b2ba511045e906c15e67343a920651593e87e902`。
- 新增 `server/internal/app/handlers_auth.go`，迁移 `handleLogin`、`handleMe`、`validateNewPassword`、`handlePassword` 及密码策略常量 `minimumPasswordRunes`、`maximumPasswordBytes`。
- 保持登录限流、bcrypt等时序保护、Token签发、密码长度/字节限制、Context-aware用户读取与密码更新、并发密码修改冲突处理，以及浏览器实时会话撤销顺序不变。
- `handleCreateBrowserEventsTicket` 未迁移，因为其属于Browser WebSocket ticket生命周期，不与登录/密码管理混放。
- 本批仅做同package文件迁移；未改变认证中间件、JWT合同或用户存储实现。gofmt、Go测试、Race、Vet尚未在本环境执行，等待精确HEAD CI结果。


### 6.10 Dashboard Overview Handler 拆分（统一批次）

- 基线 HEAD：`9bbf5476275cbf5d214e5065ce33316dd28362ea`。
- 新增 `server/internal/app/handlers_overview.go`，迁移 `handleOverview`、`countRemoteAgentOnline`、`countRemoteMihomoHealthy`。
- 保持Dashboard snapshot读取、注册Agent过滤、remote telemetry构建、所有JSON字段/别名、计数来源和时间戳语义不变；计数仍委托既有 `internal/monitoring`。
- 未触碰Store查询、Agent状态计算规则、前端响应合同或WebSocket事件。
- 本批为同package职责迁移；gofmt、Go测试、Race、Vet尚未在本环境执行，必须以精确HEAD CI结果验证。


### 6.11 Store NodeConfig repository 拆分（统一批次）

- 基线 HEAD：`3844e151014852e6a1e4a4be71383d376c7320de`。
- 新增 `server/internal/app/store_node_config.go`，迁移 `NodeConfig` 类型及节点配置查询、单节点保存、审批保存、乐观并发写入、批量原子写入、空配置初始化与 Context-aware 查询方法。
- 具体方法：`ListNodeConfigYAML`、`ListNodeConfigYAMLContext`、`GetNodeConfig`、`GetNodeConfigContext`、`SaveNodeConfig`、`SaveApprovedNodeConfig`、`SaveApprovedNodeConfigContext`、`SaveNodeConfigIfUnchanged`、`SaveNodeConfigIfUnchangedContext`、`SaveNodeConfigs`、`SaveNodeConfigsIfUnchanged`、`SaveNodeConfigIfEmpty`。
- 保持同package与原SQL/参数/返回值；不改变审批保存时 Apply 失效、模板来源记录、策略复核标记清理、乐观并发比较、批量事务全成全败、排序写入及请求Context取消语义。
- 仅移动类型与存储适配方法；Agent Apply快照持久化包装、注册身份和策略复核状态仍在原位置，避免把不同事务生命周期混为一组。
- 本批尚未执行gofmt、编译、单元测试、Race或Vet；需在精确HEAD CI中验证。


### 6.12 Store Proxy 与设备路由模式 Repository 拆分（统一批次）

- 基线 HEAD：`db55f08c869f0f3410f9b37c1338e67ea8415678`。
- 新增 `server/internal/app/store_proxies.go`，迁移代理CRUD、代理批量删除撤权事务、代理与Agent授权绑定事务、代理列表Context读取、Dashboard代理计数，以及设备独立路由模式读写。
- 迁移方法：`ListMachineProxyModes`、`GetMachineProxyMode`、`GetMachineProxyModeContext`、`SetMachineProxyMode`、`ListProxies`、`ListProxiesContext`、`GetProxy`、`CreateProxy`、`UpdateProxy`、`DeleteProxy`、`DeleteProxyContext`、`DeleteProxies`、`deleteProxiesWithRevocation`、`deleteProxiesWithRevocationContext`、`CreateProxyWithAgentBindings`、`CreateProxyWithAgentBindingsContext`、`UpdateProxyWithOptionalAgentBindings`、`UpdateProxyWithOptionalAgentBindingsContext`、`CountProxiesContext`。
- 保持原SQL、Context、排序、锁顺序（代理行→专属凭据→稳定Agent身份→授权绑定）、撤权 outbox 与授权版本递增的同事务提交边界；保留 nil 与空切片在代理更新时“保持授权”与“清空授权”的区别。
- 设备路由模式仍独立于代理授权，默认rule及现有可用模式校验不变。
- 本批仅文件职责迁移；未运行gofmt、Go编译、单元测试、Race或Vet。


### 6.13 Proxy 管理 HTTP Handler 拆分（统一批次）

- 基线 HEAD：`02779cf15d641dcf2da162fe34617127e22f8d45`。
- 新增 `server/internal/app/handlers_proxies.go`，迁移设备路由模式读取/更新、代理列表/创建/更新/删除、批量删除/批量授权，以及代理输入与ID集合校验。
- 迁移方法：`handleListMachineProxyModes`、`handleGetMachineProxyMode`、`handleSetMachineProxyMode`、`handleListProxies`、`validateProxy`、`handleCreateProxy`、`handleUpdateProxy`、`validateExistingProxyIDs`、`validateExistingProxyIDsContext`、`handleDeleteProxy`、`handleBulkDeleteProxies`、`handleBulkBindProxies`。
- 保持原路由绑定、中间件、请求JSON字段兼容、全局机器码拒绝、授权列表nil/empty语义、策略变更锁、先建立复核门禁再变更授权/代理、失败状态码及原有同步调用顺序不变。
- 代理导入解析辅助函数与导入端点暂留原文件，避免把文本导入解析职责混入代理CRUD HTTP适配层。
- 本批仅同package文件迁移；尚未执行gofmt、编译、单元测试、Race或Vet。


### 6.14 Agent 注册、配置下发与身份认证 Handler 拆分（统一批次）

- 基线 HEAD：`e071780d28f86f73efb111a235e674c86130be90`。
- 新增 `server/internal/app/handlers_agent_registration.go`，迁移注册输入验证、恒时凭据比较、Agent注册端点、配置下发端点、Bearer身份与专属凭据二次验证、ETag条件请求辅助函数及凭据读取故障哨兵。
- 保持注册限流、Token分配/撤销共享锁、注册持久化后再签发JWT、专属Token与全局Token隔离、请求Context超时、Agent配置读取串行锁、撤权后二次鉴权、配置乐观并发保存、ETag/304响应与原始YAML字节语义不变。
- `agentMachineFromRequest` 保持原方法名与调用契约，供其他Agent处理器继续复用。
- 本批仅同package文件迁移；未运行gofmt、Go编译、单元测试、Race或Vet。


### 6.15 Agent Mihomo 更新信息与命令排队 Handler 拆分（统一批次）

- 基线 HEAD：`18c5d3163e8afde2985778d0e589df8b8969e4e3`。
- 新增 `server/internal/app/handlers_agent_mihomo_update.go`，迁移 `mihomoReleaseAsset`、`handleAgentMihomoUpdateInfo`、`handleQueueMihomoUpdate`。
- 保持架构映射、官方Release来源与URL约束、响应大小上限、SHA-256计算、版本标签校验、管理员权限、命令排队与冲突/授权错误映射不变。
- 仅拆分Mihomo更新HTTP职责；未改变Agent命令存储或运行时更新协议。
- 未执行gofmt、编译、单元测试、Race或Vet。


### 6.16 Agent 命令拉取、ACK 与心跳 HTTP Handler 拆分（统一批次）

- 基线 HEAD：`2c6d5abbd7f9eaf7a55a160ee01d366645cdc680`。
- 新增 `server/internal/app/handlers_agent_runtime.go`，迁移 `handleAgentCommand`、`handleAgentCommandAck`、`handleAgentHeartbeat`。
- 保持Bearer鉴权与 per-Agent command lock、撤权后二次鉴权、命令ACK去重/匹配冲突处理、诊断信息脱敏、重复JSON成员拒绝、心跳体积限制、状态校验、时间戳新旧比较与数据库持久化顺序不变。
- 保持全局Agent WebSocket session mutex只保护内存状态，不在其持有期间执行数据库写入。
- 仅移动HTTP处理器；WebSocket帧协议与会话生命周期暂不改动。
- 未执行gofmt、编译、单元测试、Race或Vet。


### 6.17 Agent 设备管理、撤权与Token分配 Handler 拆分（统一批次）

- 基线 HEAD：`cc986a43f6bed596e4bc0265c8e9048c01255ac4`。
- 新增 `server/internal/app/handlers_agents.go`，迁移Agent设备删除、设备列表/状态聚合、设备备注、专属Token生成及设备配置可见性筛选；同时将共享的 `agentTokenGenerateMu` 声明放入Agent管理职责文件，供注册和撤权流程共同使用。
- 保持删除时Token锁→per-Agent命令锁→数据库撤权→session mutex内摘除会话→锁外关闭连接/发布事件的顺序；不改变在线心跳缓存清理和撤权事件时序。
- 保持设备列表仅展示专属Token、registered_at授权证明、配置YAML哈希、状态/命令结果字段；Token生成仍为原子仅创建不覆盖、回读验证后才返回明文。
- 未运行gofmt、编译、单元测试、Race或Vet。


### 6.18 NodeConfig 管理与策略候选复核 Handler 拆分（统一批次）

- 基线 HEAD：`22b6ddfd953ce9881c8d9aebe0da68db96d2d38c`。
- 新增 `server/internal/app/handlers_node_config.go`，迁移 `handleGetNodeConfig`、`handleSaveNodeConfig`、`handleRetryNodeConfigSync`。
- 保持候选重新生成与SHA-256防陈旧保存、授权校验、管理员显式批准、完整Mihomo YAML结构校验、代理配置归一化、保存ApprovedNodeConfig事务以及Apply必须单独显式触发的合同不变。
- GET仍仅在已批准配置与候选不一致时建立策略复核门禁；不会自动覆盖已批准配置或自动Apply。
- 未运行gofmt、编译、单元测试、Race或Vet。


### 6.19 代理文本导入解析与导入 Handler 拆分（统一批次）

- 基线 HEAD：`9f6d77abed2c106c96f404f2d496222d877ffe54`。
- 新增 `server/internal/app/handlers_proxy_import.go`，迁移代理格式适配辅助函数、解析/指纹/重复过滤函数及 `handleImportProxies`。
- 保持1 MiB请求体限制、导入内容解析失败原因、全局授权拒绝、Agent授权校验、重复节点过滤、写入失败重试命名、复核门禁先行、同步失败标记与原JSON响应字段不变。
- 代理导入仍使用既有 `internal/proxy` 实现，不复制协议解析逻辑。
- 未运行gofmt、编译、单元测试、Race或Vet。


### 6.20 Browser WebSocket ticket 与系统日志 Handler 拆分（统一批次）

- 基线 HEAD：`2eca810cceca62d1c80aeaba13d0977e6e523a75`。
- 新增 `handlers_browser_ticket.go`：迁移一次性Browser WebSocket ticket生成、过期清理和30秒有效期处理。
- 新增 `handlers_system_logs.go`：迁移systemd日志读取、权限故障提示与日志输出规范化。
- 两者分别归属浏览器实时通道入口和系统运维日志，不混入代理/Agent业务Handler。
- 保持ticket随机字节数、hex编码、管理员校验、锁范围、过期时点与日志读取错误响应不变。
- 未运行gofmt、编译、单元测试、Race或Vet。


### 6.21 Agent Apply immutable snapshot Store facade 拆分（统一批次）

- 基线 HEAD：`9fd7342e91720e20b18ccc04c07cd643a2308526`。
- 新增 `server/internal/app/store_agent_apply.go`，迁移Apply payload digest辅助函数及不可变快照的准备、revision/fence校验、事务内准备、已确认快照读取、ACK、Activate、重启恢复失败记录、pending快照与request ID查询等Store facade。
- 保持所有调用仍委托同一个 `postgresstore.NewAgentApplyRepository`；不改变快照generation、授权revision、draft SHA fence、事务由调用方持有时的提交边界、ACK/Activate状态机与失败回执语义。
- `AgentApplySnapshot` 类型别名继续保留在Store公共类型区，未改变外部类型身份。
- 未执行gofmt、编译、单元测试、Race或Vet。


### 6.22 Agent 策略复核门禁 Store 拆分（统一批次）

- 基线 HEAD：`0ee6e9dbf0b7eb285c4d3318cd2ecad54e8e843d`。
- 新增 `server/internal/app/store_agent_policy.go`，迁移策略复核设置键前缀、单Agent/批量复核标记读取与写入方法。
- 保持空原因清除门禁、非空原因建立门禁、批量更新排序与事务原子性，以及设置门禁与 unresolved Apply snapshot terminalization 同事务提交的 fail-closed 语义。
- 未改变调用方、设置键命名或复核原因文案。
- 未执行gofmt、编译、单元测试、Race或Vet。


### 6.23 Agent Host Isolation Desired State、Retry 与审计 Store 拆分（统一批次）

- 基线 HEAD：`f3ca5a95707219a34865b882bed9cb9ea5b6d0bb`。
- 新增 `server/internal/app/store_agent_host_isolation.go`，迁移主机隔离审计类型、期望状态保存、失败策略重试排队与审计记录查询。
- 保持每个写操作在单一事务中完成：锁定专属凭据并核验全局Token隔离、校验Generation递增与SHA-256、核验命令payload和策略快照一致、写入desired state/命令/outbox审计记录后一次性提交。
- Retry仍要求当前期望状态与失败回执的Generation/digest完全匹配；禁止对已变化策略重试。
- 不改变审计查询排序、limit默认值、before/after JSONB快照及原错误语义。
- 未运行gofmt、编译、单元测试、Race或Vet。


### 6.24 Agent Command 排队与 ACK Store 拆分（统一批次）

- 基线 HEAD：`42bdf5335269497c815bd7cff963c887822cf7aa`。
- 新增 `server/internal/app/store_agent_commands.go`，迁移授权校验后排队命令、HTTP/WS兼容ACK入口、pending/result命令匹配、Host Isolation ACK证据校验与命令结果持久化方法及字段读取辅助函数。
- 保持命令插入与专属凭据撤销共享行锁、全局Token隔离、pending command唯一占用、ACK必须匹配当前pending ID、替换命令优先于旧结果duplicate、Host Isolation成功ACK必须携带匹配generation/digest/verified/scope证据、期望策略版本核验及审计写入的原事务边界。
- 不改变命令JSON结构、ACK响应三元组或错误语义。
- 未执行gofmt、编译、单元测试、Race或Vet。


### 6.26 Agent 注册身份列表与绑定撤销 Store 拆分（统一批次）

- 基线 HEAD：`a0b268a8e1ffa9bf54ebe028919d369e68b28f9d`。
- 新增 `server/internal/app/store_agent_identity.go`，迁移 `ListRegisteredAgentMachineCodes`、Context版本及 `DeleteAgentBinding`/Context版本。
- 同步修正 `store_agent_apply.go` 的导入：`EnsureAgentIdentity` 在此前Apply facade文件迁移时随相邻代码块一并迁入，该函数依赖 `fmt` 与 `strings`；本次补齐对应import，避免遗留未解析标识符。
- 保持注册证明读取、绑定撤销事务、授权版本/revoke epoch递增、outbox持久化、pending Apply失效及注册状态清理原子性不变。
- 本次是源文件级静态整理；尚未通过Go编译或测试确认。


### 6.27 Restore安全状态失效与Apply授权revision facade归位

- 基线 HEAD：`0896a8265bb0e02fe80e69ae978e011dfde6ca76`。
- 新增 `server/internal/app/store_restore_security.go`，迁移恢复数据库上线前的旧会话/凭据/命令/授权/未完成Apply安全失效事务。
- 将 `AgentAuthorizationRevision` facade 放入 `store_agent_apply.go`，与Apply快照revision/fence读写方法归属一致。
- 清理 `store.go` 已不再使用的applyprotocol import；该文件保留数据库生命周期、Store类型别名、启动初始化和剩余跨领域授权绑定核心。
- Restore失效事务SQL、顺序、错误与提交边界均未改写。
- 未运行gofmt、编译、单元测试、Race或Vet。


### 6.28 Store跨域事务助手归位与主Store依赖收敛

- 基线 HEAD：`bb0c861e1573df07b73bcdfce65604fcff9f7351`。
- 将 `invalidatePendingAgentApplyTx` 移入 `store_agent_apply.go`，与pending Apply失效/快照状态职责相邻；将 `normalizeProxyAgentCodes`、`replaceProxyAgentBindingsTx` 移入 `store_proxies.go`，与代理授权关系事务归属一致。
- 保持NodeConfig替换、审批保存和策略复核流程调用同一pending Apply失效助手；代理授权替换继续保留凭据→稳定身份→binding的锁顺序、授权版本/revoke epoch/outbox及pending Apply失效。
- 从 `store.go` 清除随助手迁移而不再使用的database/sql、encoding/json、sort和internal/proxy imports。
- 未执行gofmt、编译、单元测试、Race或Vet。


### 6.29 Store根文件收敛为类型与公共错误定义

- 基线 HEAD：`aab0dc51674c7adeb85c5d1f8fb332c3f8e561b4`。
- 新增 `store_database.go`，集中数据库打开、产品身份校验、迁移、启动Agent注册密钥初始化及TemplateProfiles repository入口。
- 将 `DashboardOverviewSnapshot` 类型移动至已有 `store_dashboard.go`，与其唯一读取实现同文件。
- 将 `store.go` 收敛为Store结构、领域类型别名和共享命令冲突错误定义，清除拆分后残留的旧注释与空白区域。
- 数据库初始化顺序、错误包装、随机Token生成与TemplateProfiles构造逻辑保持原样。
- 未运行gofmt、编译、单元测试、Race或Vet。


### 6.30 Browser WebSocket RPC、事件队列与连接生命周期拆分

- 基线 HEAD：`e282ee834d96f1e641ce8d50fb216d844e10f21d`。
- 新增 `server/internal/app/browser_websocket.go`，迁移Browser WS ticket/client/RPC job/control message类型、连接接入与认证会话撤销、RPC队列/worker、HTTP handler适配、事件队列与writer、ping loop及browser event发布实现。
- Browser WS专属常量（消息上限、RPC超时、每连接只读并发槽位）随模块迁移；Agent WS常量与专属upgrader留在 `agent_websocket.go`。
- 保持RPC读写分类、全局/每连接并发槽位、request context取消、超时响应、event queue溢出断连、认证版本校验、ticket消费与WebSocket关闭/WaitGroup生命周期原样。
- 仅按协议/连接域移动代码，不改变RPC路由映射或前端消息协议。
- 未运行gofmt、编译、单元测试、Race或Vet。


### 6.31 Agent WebSocket 协议辅助层与 Mihomo 命令队列归位

- 基线 HEAD：`a0c60a18b71800b8b43909b09526e623badaff71`。
- 新增 `agent_websocket_protocol.go`，迁移Agent WebSocket消息类型别名、重复JSON成员/规范字段检查、消息解码、心跳/telemetry校验、命令ID生成、诊断脱敏、错误安全格式化及telemetry日志节流纯辅助函数。
- 将 `queueAgentMihomoUpdate` 与Context版从WebSocket连接文件移入 `handlers_agent_mihomo_update.go`，与对应管理HTTP入口及命令排队流程归属一致。
- 保持Agent消息JSON合同、字段校验、诊断脱敏规则、命令ID字节数/编码、Mihomo版本与SHA格式验证、授权命令队列调用及浏览器事件发布不变。
- 从Agent WS生命周期文件移除已迁移的rand/hex/url imports。
- 未运行gofmt、编译、单元测试、Race或Vet。


- 6.31 实施校正：Mihomo队列方法加入既有Handler文件时，首次写入位置落入import块；随后立即修正为import块闭合后的顶层方法声明。以该修复提交为当前有效版本，未将错误中间提交视为完成。


- 6.31 编译前静态复核发现协议提取脚本曾将两个多行校验函数仅取出签名行，导致函数体残留在原文件；本次将完整函数体补入 `agent_websocket_protocol.go`，并清除 `agent_websocket.go` 中对应残留代码和已无引用的imports。该修复是本批有效基线。


### 6.32 Agent WebSocket Apply 构建、下发与双阶段回执拆分

- 基线 HEAD：`a447a02a97b4dc06128fe68a84f7c760e8ad80b5`。
- 新增 `agent_websocket_apply.go`，迁移Apply YAML候选构建、快照创建、pending generation与Agent生命周期一致性校验、pending/active配置下发、Apply ACK及Activated二阶段回执方法。
- 保持普通config.request只读、不创建generation；仅显式Apply入口创建不可变快照；pending/active回执按原顺序处理；Interrupted Apply失败回执先于普通配置下发恢复；策略复核门禁和generation fence不变。
- 保持Apply ACK与Activated receipt分开持久化，Activated成功后才发布agent.config.updated事件；所有数据库请求仍使用原Context超时与事务接口。
- 未运行gofmt、编译、单元测试、Race或Vet。


### 6.33 Agent WebSocket per-node命令锁、命令投递与ACK拆分

- 基线 HEAD：`ff8737faa5b739ac99e10f772e643d109c2ba3b1`。
- 新增 `agent_websocket_commands.go`，迁移per-Agent命令锁类型及Context-aware锁获取/释放、pending命令投递、命令ACK持久化与浏览器事件发布。
- 保持锁引用计数与清理条件、取消等待者不占用锁、同一Agent严格串行且不同Agent互不阻塞、锁释放once保护、10秒数据库操作Context、命令JSON与ACK状态验证/诊断脱敏/配置数据上限不变。
- WebSocket生命周期主循环只保留连接与消息分派，不改变命令协议。
- 未运行gofmt、编译、单元测试、Race或Vet。


### 6.34 Agent WebSocket 会话入口与帧循环拆分

- 基线 HEAD：`09b9bc456aca2addafd1c17a2bca2fffbf3eaae0`。
- 新增 `agent_websocket_session.go`，将完整 `handleAgentWebSocket` 握手后会话管理与消息帧分派循环从传输基础文件迁出。
- 原 `agent_websocket.go` 仅保留Agent WS upgrader、连接结构、close/ping/write等底层传输原语。
- 保持pending session先登记、per-Agent命令锁、凭据二次验证、session replacement fence、心跳持久化与ACK顺序、全局session mutex只保护内存状态、取消/关闭/WaitGroup join及事件发布顺序不变。
- 消息分派仍调用拆分后的Apply、Command、Revocation模块，不改变任何协议类型/响应合同。
- 未运行gofmt、编译、单元测试、Race或Vet。


### 6.35 ConfigGen 候选生成与策略复核编排拆分

- 基线 HEAD：`0bc44b2a90fbfbca6136eb3095b0928a6464a52f`。
- 新增 `configgen_candidate.go`：迁移节点候选构建、Profile模板候选构建、运行能力约束候选与公共层合并/DNS fail-closed归一化流程。
- 新增 `configgen_policy.go`：迁移授权设备策略复核门禁建立、候选重算与批量复核状态更新编排。
- 保持候选生成不写入节点YAML、不自动Apply；Profile候选只接受可信新鲜运行能力快照且不得在预览时创建设备Secret。
- 保持共享策略输入变更时先写fail-closed复核门禁，再重算候选，最后原子更新复核状态；失败时门禁保持关闭。
- DNS bootstrap/ordinary resolver解析、Master DNS重新应用、代理配置归一化及候选SHA计算合同不变。
- 未运行gofmt、编译、单元测试、Race或Vet。


### 6.36 ConfigGen Mihomo配置渲染与文件同步辅助层拆分

- 基线 HEAD：`48812e4d2cc80304e7057922f54abcb616548918`。
- 新增 `configgen_render.go`，迁移proxyOut渲染类型、控制器主机地址归一化、代理/分组/规则YAML渲染、设备SourceCIDR路由生成及配置目录fsync辅助函数。
- 保持代理授权/启用筛选、端点映射与重复CIDR拒绝、reserved pool分配约束、设备SRC-IP-CIDR规则、五种routing mode的MATCH/fail-closed规则、v2net.cc单一suffix DIRECT规则和DNS bootstrap规则顺序不变。
- 仅移动渲染函数和文件系统辅助函数；BuildConfigForMachineContext主流程仍留在configgen.go。
- 未运行gofmt、编译、单元测试、Race或Vet。


### 6.37 ConfigGen 主入口与设备Secret生命周期拆分及残留清理

- 基线 HEAD：`8e5061e8efdb3f2a8d527bdcc0e7b7ee82414845`。
- 新增 `configgen_secrets.go`，迁移控制器/Agent Mihomo Secret的Context-aware读取、随机创建、并发CreateSettingIfAbsent与回读确认。
- `configgen.go` 收敛为baseTemplate与BuildConfigForMachine入口/Context主流程。
- 清理此前纯移动后残留的旧函数注释与无关import，减少主文件的历史噪声。
- 保持32字节随机Secret、hex编码、并发只创建不覆盖、失败后回读唯一已保存值、DNS bootstrap/ordinary resolver注入及设备授权SourceCIDR读取顺序不变。
- 未运行gofmt、编译、单元测试、Race或Vet。


### 6.38 Handler拆分后导入依赖静态清理

- 基线 HEAD：`b05828c8b942b979665ca4b6c9daddec9b9a84e7`。
- 静态检查本轮拆分文件的import引用，清理 `handlers_agent_runtime.go` 未使用的errors import及 `handlers_agents.go` 未使用的context import。
- 未改变任何业务代码或处理顺序；该静态检查不替代Go编译。


### 6.39 Browser WebSocket 按连接、RPC与事件职责拆分

- 基线 HEAD：`3a583bd69342c417c8b6c63adbce42d58a1ce752`。
- `browser_websocket.go` 收敛为类型定义入口；具体ticket/client/RPC job/control message类型及Browser WS常量迁入 `browser_websocket_types.go`。
- 新增 `browser_websocket_session.go`：连接接入、ticket与认证会话验证、并发连接槽、会话撤销、ping、底层JSON写入。
- 新增 `browser_websocket_rpc.go`：HTTP handler适配、RPC job创建/入队、只读/写入分类、worker并发槽、RPC context与超时。
- 新增 `browser_websocket_events.go`：事件入队、单连接writer和全局事件fan-out。
- 保持ticket消费、AuthVersion校验、每连接/全局RPC并发限制、请求超时与取消、慢客户端队列溢出断连、事件写入单writer和WaitGroup join顺序不变。
- 未运行gofmt、编译、单元测试、Race或Vet。


### 6.40 Dashboard Store 类型声明位置编译修复

- 基线 HEAD：`a2a4317fb74eef1540086bd5ba45234ba6751a70`。
- 修复 `store_dashboard.go` 中 `DashboardOverviewSnapshot` 类型声明误置于import块之前的问题，将类型声明移至import块之后、查询实现之前。
- 该问题由 `S5M-Server CI` 的Go编译步骤实际捕获；此次只调整Go文件声明顺序，不改类型字段或查询逻辑。
- 修复后等待最新HEAD CI复验；不把原失败运行标记为通过。


### 6.41 WebSocket拆分缺失共享资源声明与import修复

- 基线 HEAD：`90ef1de99928f6157d25dbdf4572f01bd17cb25b`。
- 补回Browser WS拆分时遗漏的连接并发上限、读写RPC全局槽位、连接槽位及Origin校验upgrader声明，统一归入 `browser_websocket_types.go`。
- 为Browser事件writer补充context import；为Agent Apply模块补充其候选状态解析所需的agent与strconv imports。
- 这些缺失由S5M-Server CI真实编译反馈定位；本次仅恢复原模块声明与依赖，不改变并发限额、Origin校验、Apply协议或状态机。
- 等待新HEAD重新编译验证。


### 6.42 第二轮CI编译反馈依赖修复

- 基线 HEAD：`a875fe99d1728bece931814a0e89c441132356a6`。
- 按S5M-Server CI日志修复四个拆分文件的依赖：`configgen_merge.go`补回internal/mihomo import；`store_agent_policy.go`补回sort；`store_proxies.go`补回internal/proxy；`browser_websocket_session.go`移除未使用sync和internal/agent imports。
- 上一轮Agent Apply缺失的agent/strconv与Browser events的context依赖已不再出现在本次CI错误清单中。
- 本次仅修复编译依赖，不改变函数逻辑、状态机、锁和事务。


### 6.43 Store Proxy Repository 二级拆分

- 基线 HEAD：`007b4b387cab0e852f430c81a659828444c96dd2`。
- 将设备级代理路由模式读写独立至 `store_machine_proxy_mode.go`。
- 将代理与Agent授权绑定的规范化、事务替换、创建及可选更新语义独立至 `store_proxy_agent_bindings.go`。
- `store_proxies.go` 保留代理CRUD、批量删除/撤权、代理列表与Dashboard计数。
- 保持设备模式与代理出口实体分离；保持machineCodes nil表示更新时不触碰授权、非nil空切片表示清空授权；保持授权替换的锁顺序、版本递增、撤权outbox及Apply失效事务。
- 未运行gofmt、编译、单元测试、Race或Vet。


### 6.44 Proxy Store 拆分后 import 收敛

- 基线 HEAD：`2f7473b7c98657e35f9080cb544ea02d9aa6988c`。
- 移除 `store_proxies.go` 随代理路由模式/绑定方法迁移后不再使用的strings与time imports。
- 未改变代理CRUD与撤权事务逻辑。


### 6.45 Proxy HTTP Handler 二级拆分

- 基线 HEAD：`d0d661b19f11fd42c7b8114b6bef580489a022ca`。
- 新增 `handlers_machine_proxy_mode.go`，迁移设备级代理路由模式读取/更新接口。
- 新增 `handlers_proxy_bulk.go`，迁移代理ID集合校验、批量删除与批量Agent授权接口。
- `handlers_proxies.go` 保留单代理列表/创建/更新/删除与代理字段校验。
- 保持管理员授权、策略复核门禁先行、代理授权nil/empty语义、请求体限制、原错误码和同步触发顺序不变。
- 未运行gofmt、编译、单元测试、Race或Vet。


### 6.46 Proxy Handler 拆分后 import 清理

- 基线 HEAD：`30c08da25e4cfcc527acecfc67e5f135c0cddfaf`。
- 移除 `handlers_proxies.go` 因设备路由模式与批量接口迁出而不再使用的context/fmt imports。
- 不改单代理CRUD逻辑。


### 6.47 Store Proxy Repository 最后一个残留import清理

- 基线 HEAD：`2ed8d8e5b5eb590d32f52894fd7ecc320e7b6b9a`。
- 删除代理绑定助手迁出后 `store_proxies.go` 唯一残留且未使用的internal/proxy import。
- S5M-Server CI上一轮已将其作为当前唯一编译错误报告；其他此前拆分依赖错误未再出现。
- 等待新HEAD完成完整Go测试、Race、Vet与构建。


### 6.48 Installer架构合同测试跟随Agent WS会话模块迁移

- 基线 HEAD：`7da276afd9309f27fc783f591e7e220e66025896`。
- Installer Validation的静态合同检查原先直接从 `agent_websocket.go` 读取Agent消息分派；该消息分派现已完整迁入 `agent_websocket_session.go`。
- 将测试读取路径同步到新的会话模块，继续验证mihomo update-info/update协议分派仍存在，并继续断言旧控制器本地Mihomo接口不存在。
- 该修复只更新测试取证文件路径，不改变运行时代码。


### 6.49 Installer合同测试定位到Browser WS控制消息模块

- 基线 HEAD：`a1f8112a2858a64295ac7bff9b6a50245aadd75e`。
- 复核发现Installer Validation检查的 `agent.mihomo.update-info` 与 `agent.mihomo.update` 是Browser WS控制面消息，随Browser WS拆分后位于 `browser_websocket_session.go`，而非Agent WS会话文件。
- 将静态合同测试的读取路径从 `agent_websocket_session.go` 修正为 `browser_websocket_session.go`；继续验证旧控制器本地Mihomo管理消息已移除、Agent Mihomo更新管理消息仍存在。
- 仅更新测试取证路径，不改变运行时代码。


### 6.50 Dashboard Telemetry合同测试跟随Agent模块迁移

- 基线 HEAD：`a9ce1a6c4bb6600b7049026b48d66fdf5f11c9a9`。
- 将 `dashboard-telemetry-freshness.test.js` 的Agent WebSocket合同取证源改为会话模块与命令模块合并内容，继续验证heartbeat ACK先于浏览器事件、queued/updated命令事件带毫秒时间戳。
- 将Agent注册Handler取证源从空的聚合入口 `handlers.go` 改为 `handlers_agent_registration.go`，继续验证注册持久化完成后才发布授权事件。
- 仅更新静态测试读取路径，不改运行时代码和测试断言。


### 6.51 Dashboard Telemetry合同测试覆盖Agent Mihomo命令队列模块

- 基线 HEAD：`5d2b0b75501e5f93eab8c113cf476fe1fab5b946`。
- 进一步按代码实际归属确认：queued命令事件由 `handlers_agent_mihomo_update.go` 发布，updated命令事件由 `agent_websocket_commands.go` 发布，heartbeat ACK/状态事件顺序位于 `agent_websocket_session.go`。
- 将静态合同测试的组合源扩展为以上三个模块，继续验证queued/updated事件均携带毫秒服务器时间戳，以及heartbeat ACK先于浏览器状态事件。
- 不改断言内容和运行时行为。


### 6.52 Store Context API 单一查询源与代理ID校验下沉（统一批次）

- 基线 HEAD：`8f7a7eb0cf319050576f6507e0f0235b193cf1f8`。
- 普通Store入口统一委托Context实现，消除重复SQL：
  - `GetSetting` → `GetSettingContext`
  - `GetAgentSettings` → `GetAgentSettingsContext`
  - `ListRegisteredAgentMachineCodes` → Context版本
  - `ListNodeConfigYAML` / `GetNodeConfig` → Context版本
  - `ListProxies` → Context版本
- 对齐 `GetAgentSettings` 的历史投影差异：Context实现原本包含 `agent_remark_*`，普通实现遗漏该字段；现在普通入口统一使用Context投影，确保设备备注不会因调用入口不同而丢失。新增回归测试验证两种入口结果一致且不泄漏无关设置。
- 将批量代理ID的长度、正数、重复项、存在性校验从HTTP Handler直接访问 `a.store.db` 下沉至 `Store.ValidateExistingProxyIDsContext`；两个批量Handler均传递请求Context，保留原错误文案、`sql.ErrNoRows` 缺失ID语义及404/400映射。
- 新增代理ID校验测试，覆盖有效集合、重复ID、非正ID、缺失ID与取消Context；未改变代理删除/授权事务、策略复核门禁或提交顺序。
- 新增/修改文件：`store_settings.go`、`store_node_config.go`、`store_proxies.go`、`store_agent_identity.go`、`handlers_proxy_bulk.go`、`proxy_bulk_test.go`、`store_test.go`。
- 当前提交完成后，必须以新HEAD CI验证格式、编译、Store/Handler回归与PostgreSQL测试；未完成前不标记通过。


- 6.52 编译反馈修正：首轮 CI 发现单代理更新/删除入口仍调用旧的 App 校验方法（位于 `handlers_proxies.go`，而非批量Handler文件）。已将两处调用一并改为 `Store.ValidateExistingProxyIDsContext(r.Context(), ...)`，覆盖单代理与批量代理的全部四个调用点；后续以修复后的新HEAD重新执行完整PR workflow。


### 6.53 Proxy-Agent Binding 查询、校验与批量事务模块分离

- 基线 HEAD：`239c11aaa56e66d0cf2e2484c3171f99fdef4d31`。
- 将原 `proxy_agent_bindings.go` 按职责拆分：
  - `proxy_agent_bindings.go`：授权边模型、单代理授权历史查询、带授权代理列表查询。
  - `store_proxy_agent_bindings_batch.go`：单入口兼容包装与多代理批量替换事务。
  - `store_proxy_agent_bindings_queries.go`：授权集合一致性预检、Agent活动代理ID读取、授权代理过滤。
  - `store_proxy_agent_bindings_validation.go`：Agent机器码/凭据/注册状态校验。
- 原非Context `ListProxiesWithAgentBindings` 改为委托Context实现，避免重复查询逻辑；其他API和SQL行为不变。
- 明确不合并 `replaceProxyAgentBindingsTx` 与 `ReplaceProxyAgentBindingsBatchContext`：前者属于单代理Create/Update事务，后者需要跨代理统一锁定、按Agent聚合撤权代理ID并生成批量Outbox；二者锁范围和撤权聚合语义不同，不能为去重而合并。
- 仅移动既有函数并收敛一个完全重复的普通/Context查询入口；不改锁顺序、授权校验、revision/epoch、Outbox、pending Apply失效、事务提交或策略复核门禁。
- 已核对相关静态脚本未硬编码旧源文件路径；既有单代理/批量/撤权Outbox/PostgreSQL并发测试保持原位并继续作为回归覆盖。
- 本批需要在新HEAD执行完整8项PR CI，尤其验证PostgreSQL 17授权事务、race、Installer及双架构构建。


### 6.54 HTTP请求Context贯通与Store缺失Context入口补齐

- 基线 HEAD：`96ecb9f774842c25bba6048dd159e04076e9f8c1`。
- 对照全部17个生产Handler文件与Store现有Context方法，按真实请求调用点迁移，不批量改写没有Context入口的API：
  - Settings读取/更新、Agent命令读取/ACK、Agent心跳/last-seen更新、Agent配置请求状态写入。
  - Proxy创建/更新的Agent授权校验、策略pending门禁、候选同步；批量代理删除。
  - Machine Proxy Mode读取/更新及其策略pending/同步。
  - Instance列表/创建/删除。
- 为缺少Context入口的Store操作补齐可取消实现，并保留旧方法作为 `context.Background()` 兼容包装：Instance CRUD、Machine Proxy Mode列表/设置、Agent命令ACK、批量代理删除。
- 不改HTTP状态码、JSON字段、授权校验、策略门禁先后顺序、事务/锁顺序；取消发生在写入后续步骤时继续保留既有pending fail-closed状态，不自动回滚已提交的前序事务。
- 新增取消Context回归测试，覆盖新增Store入口和批量代理删除不发生部分写入。
- 本批仅收敛请求取消传播和重复入口；不新增产品功能。需在新HEAD验证PostgreSQL 17、Race、Installer、Browser Acceptance和双架构构建。

### 6.55 Agent 设备端代码模块化可拆分性审计（审计记录，尚未实施）

- 审计分支：`dev`；审计范围仅限 `Tony855/S5M-Master` 仓库中的 `agent/` 设备端源码，不涉及 Server 管理后台模块，也不触碰独立旧 Agent 仓库。
- 文件基线：
  - `agent/main.go`：约 4,105 行、150 KB，单文件同时包含控制面网络/DNS、主控地址规范化与注册HTTP客户端、Mihomo配置读写/校验/路由排除/规则核对、运行状态与心跳、Agent WebSocket配置同步与命令处理、Mihomo内核下载升级、数据面启停/就绪检查、机器码/主机名、重连、绑定撤权、设备HTTP API及 `main()` 启动编排。
  - `agent/index.html`：约 17.6 KB；HTML、约 4.8 KB 内联CSS、约 10.4 KB 内联JavaScript集中在一个文件。页面脚本包含支持链接加载、主机名/机器码读取、绑定状态轮询、注册绑定、按钮状态和提示文案。
- 已有拆分基础：Agent 目录已存在 `runtime_lifecycle.go`、`command_journal.go`、`config_transaction.go`、`config_transaction_recovery.go`、`pre_service_commands.go`、`authorization_revocation_*.go`、`telemetry.go`、`routeros_config.go`、`route_refresh_fail_stop.go` 等职责文件及相应测试。因此后续必须先盘点现有文件和函数归属，复用现有边界，不得重复创建同职责模块。
- 结论：**可以拆分，且建议拆分；当前主要问题是 `agent/main.go` 仍然承担过多职责，以及设备页面资源内联。** Go 同一 `package main` 内可先做低风险函数/类型归位，不需要为了拆文件引入新包或改变运行时依赖。
- 建议目标边界（候选，不代表已实施）：
  1. `agent/control_plane_network.go`：主控DNS解析、接口绑定、HTTP/WebSocket dialer、URL规范化与注册HTTP客户端。
  2. `agent/mihomo_config.go` / `agent/mihomo_routes.go`：YAML安全校验、配置原子写入入口、路由排除与Bootstrap规则维护；配置事务继续由现有 transaction 文件拥有。
  3. `agent/mihomo_runtime.go` / `agent/mihomo_upgrade.go`：运行规则核验、状态采集、数据面启停/就绪、版本下载与升级；不得重复实现 s6 生命周期管理。
  4. `agent/control_plane_session.go` / `agent/control_plane_commands.go`：WebSocket会话、心跳/配置同步、命令处理与ACK；先确认与现有撤权客户端、命令Journal的边界，避免拆散协议生命周期。
  5. `agent/identity.go`、`agent/registration_handlers.go`、`agent/http_server.go`：机器码/主机名、注册与设备API、HTTP路由和服务启动。
  6. `agent/index.html` 后续可拆为静态HTML、独立CSS、独立JS资源；需同步核对Docker镜像COPY/embed方式、缓存禁用合同、部署资源路径与页面回归测试，不能先改路径再补镜像。
- `main.go` 中的 `main()` 仍包含预服务命令、事务恢复、数据面监控、HTTP路由注册、绑定处理闭包及WebSocket重连循环；后续应只保留启动装配，绑定处理应提取为具名Handler，连接循环按会话/重连职责归位。HTTP默认Mux与共享全局状态的所有权需先审计，禁止在拆分时创建第二份状态或替换锁/atomic实例。
- 强制保护的不变量：单条持久Agent WebSocket控制通道（HTTP不得回退承载配置/命令/状态）；绑定凭证原子落盘后才切换连接代次；旧连接失败不得污染新绑定状态；授权撤销与凭证拒绝的处理区别；Apply V2 generation/request/digest、Applied/ACK/Activation/Activated及failed receipt；Locked/fail-closed、启动恢复、配置事务/journal；Mihomo与Agent的s6监督关系；RouterOS专属网络/路由行为；所有现有API JSON字段、HTTP状态码和错误码。
- 现有测试分布已覆盖 lifecycle、授权撤销、配置事务/崩溃恢复、命令Journal、telemetry、RouterOS、healthcheck等；拆分时测试应随职责迁移或保持可发现，不能删减或以纯编译替代行为回归。新增模块直接单测，并对标准Linux与RouterOS执行完整Agent测试及镜像构建验证。
- 风险排序：P0 先拆 `main.go` 中启动/注册Handler和纯网络工具等低耦合职责；P1 再拆配置/路由与运行状态/升级；P1/P2 最后处理长生命周期WebSocket会话和页面静态资源，因其跨越状态机、并发、镜像打包与HTTP缓存合同。
- 本节仅记录审计结论和候选架构，**未修改Agent业务代码、未拆文件、未运行新的Agent CI、未发布镜像、未部署或触碰真实设备**。实施时沿用当前PR #691/dev批量处理流程，并在每批完成后执行相关测试与完整CI验证。

### 6.56 Agent 设备端第一批职责迁移：控制面网络、设备身份与HTTP Handler

- 基于 6.55 审计结论，在现有 `agent/` 同一 `package main` 内完成第一批低耦合文件拆分；不引入新Go package，不改变运行时依赖注入方式。
- 新增 `agent/control_plane_network.go`：迁出主控 DNS resolver、控制面 socket/interface binding、HTTP/WebSocket dialer、注册 HTTP client、主控URL规范化/校验及安全注册失败文案；保留 RouterOS resolver 分支、Linux eth0绑定策略、禁止环境代理、注册请求不跟随重定向等原有行为。测试覆盖用的 interface override 与 socket setter 一并迁移，仍为同一包级状态。
- 新增 `agent/identity.go`：迁出机器码归一化、持久化/回退机器码、系统机器ID读取、机器码创建、主机名读取及两个只读HTTP Handler。
- 新增 `agent/http_handlers.go`：迁出设备注册页 no-cache Handler、Agent配置/连接/授权状态查询、支持链接类型与URL校验、支持链接配置加载及API Handler。
- `agent/main.go` 从约4,105行降至约3,600行（本批约减少505行）；启动入口和绑定注册闭包暂留待后续单独提取，避免在首次移动时同时改变锁范围与凭证提交顺序。
- 本批只移动既有函数/类型并调整文件级imports；不改变JSON字段、HTTP状态码、路由、绑定请求大小限制、绑定互斥锁、凭证原子落盘、binding generation、WebSocket切换时序或授权状态语义。
- 已知测试文件继续保留原位置；下一步必须验证 Agent Linux 与 RouterOS 编译/测试、Race及镜像构建。代码移动不代表测试通过；当前尚未取得本批HEAD的CI运行结果。
- 本批未拆分 Mihomo配置/路由、运行时/内核升级、WebSocket会话及页面CSS/JS资源；这些继续按依赖顺序在后续批次处理。未部署、未发布镜像。

### 6.57 Agent 设备端第二批统一模块迁移：Mihomo、控制面与启动入口

- 在 6.56 基础上继续完成 Agent 主程序职责迁移，仍限定同一 `package main`，不引入新的包边界，不改变现有进程拓扑。
- 新增/拆分模块：
  - `config.go`：Agent绑定配置类型。
  - `mihomo_config_files.go`、`mihomo_config_apply.go`：Mihomo路径、YAML安全校验、secret保护、配置hash、原子持久化及配置应用编排。
  - `mihomo_routes.go`：主控DNS地址解析、托管路由CIDR journal、v2net域名直连/DNS bootstrap、配置路由排除刷新与应用锁。
  - `mihomo_runtime_rules.go`、`mihomo_status.go`、`mihomo_runtime.go`、`mihomo_upgrade.go`：运行规则/provider回读校验、设备心跳状态快照、Mihomo进程启停/就绪/版本核验、内核下载/校验/原子安装/健康验证。
  - `control_plane_commands.go`、`control_plane_session.go`、`control_plane_connection.go`、`control_plane_binding.go`、`control_plane_reconnect.go`、`control_plane_compat.go`：命令协议与执行、单条认证WebSocket会话、控制面探测/重连退避、绑定generation/活动连接/凭证拒绝状态、兼容性辅助方法。
  - `http_server.go`、`registration_handler.go`、`http_handlers.go`、`identity.go`：HTTP路由与服务启动、具名绑定Handler、设备状态/支持链接Handler、机器码与主机名。
  - `control_plane_network.go`：第一批迁出的控制面DNS、socket绑定、HTTP/WebSocket dialer和注册URL校验。
- `main.go` 已收敛至约50行，仅保留预服务命令处理、数据面启动校验、配置事务崩溃恢复、监控/HTTP服务启动和控制面循环装配；注册绑定闭包改为具名 `agentBindHandler`，HTTP server仅负责路由装配。
- 原 `main.go` 约4,105行，本批迁移后约50行；共新增职责文件19个。已有 `runtime_lifecycle.go`、`config_transaction*.go`、`authorization_revocation_*.go`、`command_journal.go`、`telemetry.go`、`routeros_config.go` 等既有模块继续保留，没有重建同职责副本。
- 迁移只做函数/类型/包级状态归位。包级状态与测试注入变量随其所有权迁移；不复制mutex/atomic、没有新增第二份状态。绑定锁、generation、活动WebSocket连接、telemetry写锁和Mihomo配置Apply锁继续保持单实例。
- 明确保留：单条持久WebSocket控制面、HTTP不回退承载状态/配置/命令、注册凭证原子fsync+rename后再generation切换、旧连接失败不能污染新绑定、凭证拒绝锁定数据面、授权撤销清理绑定、Apply V2双阶段回执和Failed receipt、事务恢复、Mihomo route bootstrap/排除规则、RouterOS resolver差异、内核下载重试/redirect allowlist/SHA-256/自检/配置验证/运行态健康检查。
- 本批将原注册Handler闭包提取为具名函数，但未改变请求体8 KiB限制、上游注册请求、响应状态/错误文案、凭证落盘权限0600或绑定锁覆盖的远端注册+本地提交范围。
- 本批未拆 `agent/index.html` 的内联CSS/JS；页面资源拆分留待镜像COPY、静态资源路径、no-cache响应和页面合同一起验证，避免只改HTML而导致镜像运行时404。
- **验证状态：** 文件与函数迁移已提交到 `dev`；本次尚未获得最终HEAD的完整CI结果，不宣称Go编译、Race、RouterOS构建或镜像构建通过。需以本节之后的最新HEAD执行Agent合同/测试、Linux与RouterOS双架构构建及PR全套workflow。
- 未发布镜像、未部署、未触碰真实设备；PR #691仍保持Draft/Open。

### 6.58 Agent 设备注册页静态资源拆分与服务合同

- 将 `agent/index.html` 中原内联 CSS/JavaScript 分别迁移到：
  - `agent/assets/registration.css`
  - `agent/assets/registration.js`
- HTML 改为引用 `/assets/registration.css` 与 defer 加载的 `/assets/registration.js`；CSS/JS 内容保持原有实现，不改变页面DOM、状态轮询、绑定请求、错误提示或交互逻辑。
- `agent/http_server.go` 增加独立静态资源 Handler，限制 GET/HEAD，保留 no-store/no-cache 响应头；注册页自身原有 no-cache 行为不变。
- 标准 Agent 与 RouterOS 两份 Dockerfile 均显式复制 `agent/assets/` 到 `/app/assets/`，避免镜像运行时静态资源缺失。
- `agent/main_test.go` 页面源码合同改为同时读取HTML/CSS/JS；新增外部资源引用、文件存在性、静态资源HTTP返回和缓存策略测试。
- 本次拆分覆盖页面的CSS/JS资源层；没有改动页面业务逻辑，没有改变静态资源路径之外的API/HTTP合同。
- 中间CI反馈已用于修复Go文件迁移中的函数签名边界和包级依赖导入；最新代码提交 `fb9d2e1f9a7e69e7a0875d76aeed0237c8ceeb4a` 后又补充了配置模块fmt依赖，随后加入资源Handler与页面合同测试。最终台帐提交后必须以最终HEAD重新执行完整PR workflow。
- **当前验证状态：** 资源文件、HTML引用、双镜像COPY及测试代码已提交；最终HEAD完整Agent Go test/vet、Linux/RouterOS镜像构建和全套8项PR CI仍待完成。不得将中间版本的CI失败/取消标记为最终结果，也不得提前宣称通过。
- 至此Agent代码模块化主批次已完成文件归位；下一阶段以最终CI失败反馈做集中修复，之后仅保留真实设备/环境验收，不继续无目标地切碎模块。
- 未发布镜像、未部署、未触碰真实设备；PR #691继续Draft/Open。

### 6.59 Agent 模块化批次 CI 结果记录

- 本批代码验证基准 SHA：`63dc32f4fcd2c8c35aa80bf79bb6151e4dd35ba9`。
- Agent 专项 workflow #52442523813：**成功**。Agent Go tests、go vet、Mihomo initialization safety、部署/升级/Host Isolation contracts 均成功；标准 Agent AMD64/ARM64 和 RouterOS Agent AMD64/ARM64 镜像构建均成功。
- 发布边界：该 workflow 的 release guard、stage、promote、offline archive、GitHub Release 作业全部 skipped；镜像构建为 `push: false`，未发布、未推广、未创建Release。
- Installer Validation #52442523797 中的 Agent runtime job 已成功；其余 Server installer/本地PostgreSQL作业在记录时仍在执行。
- 同一代码SHA的完整PR workflow状态（记录时）：成功5项（Agent image validation、Admin Browser Acceptance、Documentation Validation、Source Archive、Mihomo DNS Core）；仍在执行3项（S5M-Server CI、Installer Validation、S5M-Server Multi-Architecture Image Validation）。仍在执行的项目不计为成功。
- 本节是验证结果的文档记录，不修改生产代码；后续若再修改Agent源码，必须重新运行Agent tests/vet/contracts及标准/RouterOS双架构构建。
- PR #691 保持Draft/Open，未合并；不部署、不发布、不操作真实Agent。


### 6.60 PostgreSQL Restore Journal 与恢复协调职责拆分

- 将原 `server/internal/app/postgres_restore_journal.go` 中 PostgreSQL catalog 查询抽象、数据库目录读取、恢复状态识别、恢复目录协调及补偿辅助函数整体迁移至 `postgres_restore_recovery.go`。
- `postgres_restore_journal.go` 仅保留恢复 journal 的版本/阶段/数据库标识校验、目标数据库名称边界校验，以及 journal 文件路径、原子写入、受限读取和持久化删除。
- 按职责重新整理文件级 imports；不改任何函数签名、SQL、advisory lock 获取/释放顺序、数据库连接生命周期、catalog 状态判定、数据库重命名/连接启停、journal 持久化顺序或错误语义。
- 既有 `postgres_restore_journal_test.go`、PostgreSQL 17 恢复故障/重启测试保持原位；没有删减测试，也没有改变恢复状态机。此提交仅为文件职责归位，仍需在新 HEAD 执行 Server Go tests、PostgreSQL 17、Race、vet、Installer、Browser Acceptance 和完整 PR CI。
- 未执行真实数据库恢复、未部署、未发布；PR #691 保持 Draft/Open。


### 6.61 Server WebSocket 与空占位文件清理

- 清理 `server/internal/app/agent_websocket.go` 中函数迁移后遗留的空白区和指向已迁出函数的孤立注释；保留当前文件实际拥有的 Agent WebSocket upgrader、连接状态类型、关闭、Ping 与有界 JSON 写入实现。
- 修正 Ping 失败日志格式字符串中的双重转义，使日志按预期换行；不改变 Ping 周期、deadline、连接关闭方式、Origin 校验或 WebSocket 帧行为。
- 删除仅含 `package app`、没有任何声明的 `browser_websocket.go` 与 `handlers.go` 空占位文件；实际实现仍由现有职责文件提供。未删除任何生产函数或测试。
- `server/web/browser_websocket`、Agent WebSocket 生命周期及协议合同保持不变。需在最新 HEAD 重新执行 Go tests、Race、vet、PostgreSQL 17、Installer、Browser Acceptance 和完整 PR CI。
- 未部署、未发布；PR #691 保持 Draft/Open。


### 6.62 PostgreSQL Restore Catalog / Recovery 二次边界拆分

- 在 6.60 的基础上进一步将 catalog 访问层独立为 `postgres_restore_catalog.go`：包含数据库状态类型、可注入的 catalog rows/queryer 接口、SQL catalog adapter、目录结果读取/错误关闭处理、完成态识别、PostgreSQL text-array driver 编码及状态描述。
- `postgres_restore_recovery.go` 现在只保留启动恢复入口、catalog 状态机协调、数据库连接/重命名/启停补偿和 fail-closed 歧义处理。
- 三个文件职责分别为 journal 持久化与验证、catalog 访问与状态表达、恢复编排与状态迁移；测试仍使用原 package 内类型和函数，不改变可见 API。
- 不改变 PostgreSQL SQL、advisory lock、连接排空校验、状态阶段判定、补偿顺序、journal fsync/rename 或数据库保留策略。既有单元与 PostgreSQL 17 故障/重启测试继续覆盖这些行为。
- 当前仅完成文件职责拆分和格式清理；未执行本地 Go/PostgreSQL 测试，CI 状态以最新 HEAD 的实际 Actions 结果为准。


### 6.63 拆分后 CI 静态合同同步修正

- 最新 Installer Validation 暴露一个旧静态合同仍直接读取已清理的空 `server/internal/app/handlers.go` 占位文件，导致 `FileNotFoundError`；失败发生在安装器源码静态断言准备阶段，并非 Go 编译、PostgreSQL 恢复逻辑或真实安装步骤失败。
- 已将该合同改为聚合读取 `server/internal/app/handlers*.go` 的实际 Handler 模块，再统一断言旧控制器本地 Mihomo Handler 不存在；原有安全断言保持不变，没有降低覆盖范围。
- Handler 模块聚合使用真实换行分隔；不恢复空占位文件，不修改生产 Handler/API。
- 此合同修复后必须重新执行 Installer Validation 和完整 PR CI；失败的旧 run 不计为新 HEAD 的验证结果。


### 6.64 本批 CI 反馈与最终验证边界

- 代码拆分后的 PR workflow run：
  - [Installer Validation #52444194627](https://github.com/Tony855/S5M-Master/actions/runs/52444194627)：原生 Server installer 静态合同因读取已删除的空 `handlers.go` 而失败；Agent runtime 与本地 PostgreSQL runner 在后续提交触发并发取消后未完成。
  - [S5M-Server CI #52444194637](https://github.com/Tony855/S5M-Master/actions/runs/52444194637)：PostgreSQL 17 全量测试步骤被取消，Race/vet/build 未执行完成，不计成功。
  - [Admin Browser Acceptance #52444194695](https://github.com/Tony855/S5M-Master/actions/runs/52444194695) 与 [S5M-Server Multi-Architecture Image Validation #52444194701](https://github.com/Tony855/S5M-Master/actions/runs/52444194701)：因后续推送触发并发取消，未形成有效验收结论。
  - 同一轮的 Documentation Validation、Source Archive、Mihomo DNS Core Integration 成功；这些结果不替代 Server Go/Race/Installer 验证。
- 已修复 Installer Validation 的过时文件路径假设：从读取单一空占位文件改为扫描所有实际 `handlers*.go` 模块并保持原 Mihomo 旧功能移除断言。
- 修正后的最新 HEAD 尚未返回新的 workflow run 或 combined status；因此本批当前状态为**代码与台帐已提交，CI 待重新取得有效结果**。不得将已取消或修复前失败的 run 标记为最新代码通过。


### 6.65 本批收尾与 CI 触发状态

- 最后一次代码提交 `b61d393e6c6b426ebee70e516c272bbffa5b3cb7` 仅补充 catalog 模块的只读职责注释，不改变运行逻辑。
- 在 Installer 静态合同修复之后，针对该代码提交及最新台帐 HEAD 查询 PR workflow runs / combined status，GitHub Actions 接口未返回新的运行记录或状态；因此没有可确认的修复后 CI 结果。
- 修复前失败/取消的运行仍仅作诊断证据，不作为最终代码验证。待通过 PR #691 的新一次 synchronize/workflow run 完成 Server Go + PostgreSQL 17 + Race + vet、Installer、Browser Acceptance 和多架构构建后，才可结项。
- 本批所有变更继续位于 `dev` / PR #691；未新建 PR、未合并、未部署、未发布镜像。


### 6.66 Agent 遥测接口端到端链路审计（2026-12-29）

#### 审计范围与调用链

本批只审计现有遥测接口链路，不改变生产协议或业务行为；范围限定在当前仓库的 Agent、Server、Monitoring、Browser RPC 与管理后台：

1. **Agent 采集：** `agent/telemetry.go` 每 500ms 轮询 Mihomo loopback API `127.0.0.1:8088/connections`，使用当前 Mihomo 配置中的 Bearer secret；HTTP client 超时 2 秒。以累计上传/下载计数器和单调采样间隔计算速率；采样失败保留最近成功的数值和采样时间，并设置诊断信息。
2. **Agent 发布：** 同文件每 1 秒经当前已认证的 `GET /api/v1/agent/ws` 会话发送 `type=telemetry` 单向帧。Telemetry 与 heartbeat/config/command 共用一条 WebSocket，但写入经同连接写锁串行化；Telemetry 不等待逐帧 ACK。发布器拥有 poller 生命周期，退出时 cancel 并 join。
3. **Server 接收：** `server/internal/app/agent_websocket_session.go` 在已认证会话的读循环中识别 telemetry；Server WebSocket 入站帧限制 16 KiB，先做重复 JSON member 检查、结构/数值验证和诊断脱敏。非法 Telemetry 仅记录并丢弃，不发未经请求的 error 帧。
4. **身份与并发：** 每帧使用当前已注册的 session 指针作为会话代次边界，并通过 per-Agent command lock 与撤权/连接替换/heartbeat 状态写入串行化；不为每个高频 Telemetry frame 单独查凭据数据库。撤权时清理 per-Agent sequence、persist/log timestamp 缓存并关闭会话。
5. **Server 持久化与事件：** 有效帧生成 Server receive timestamp 和 per-Agent event sequence；状态快照最多每 5 秒写回现有 `agent_status_<code>`，遥测接收日志最多每分钟一次；Browser event `agent.telemetry.updated` 则按有效帧发布，携带 `machine_code`、`event_seq`、`received_at_ms` 和状态字段。
6. **查询投影：** `GET /api/v1/agents` 返回完整 Agent 状态快照；`GET /api/v1/monitor/overview` 经 `internal/monitoring.BuildRemoteNode` 投影仪表盘所需遥测字段。前端实际通过 Browser WebSocket RPC 读取这两个管理端快照。
7. **管理后台实时更新：** `server/web/admin-realtime.js` 校验 Server receive timestamp 和 event sequence，按 450ms 限制渲染频率，并将同一归一化结果写入 Agent 设备列表与 Dashboard remote node；heartbeat 事件只更新连接/运行状态，不用缓存指标覆盖实时遥测。撤权、重连、快照并发和旧事件顺序均有对应状态处理。

#### 已核实的数据与状态合同

- 采样间隔 500ms、Telemetry 发布间隔 1 秒；前端渲染节流 450ms；Server 持久化节流 5 秒；日志节流 1 分钟。
- Agent 本地采样 stale 阈值为 3 × 500ms；管理后台新鲜度窗口为 15 秒。Agent heartbeat 在线窗口为 90 秒，另允许 30 秒未来时钟偏差；两者是不同状态，不得互相替代。
- 前端新鲜度只信任 Server 生成的 `telemetry_received_at_ms` / 事件 `received_at_ms`，不使用 Agent wall clock 的 `telemetry_sampled_at_ms` 作为在线/新鲜度依据；Agent stale 标志优先。遥测过期时当前连接数和速率归零，累计流量保留。
- Telemetry 校验覆盖五项数值字段（速率、累计计数、连接数）的有限非负数及整数约束、诊断字符串长度、可选 stale 标志和采样时间戳；heartbeat 有独立必需字段和生命周期/撤权 fence 校验。
- `agent.telemetry.updated` 不改变 heartbeat `last_seen`、不单独把 Agent 标记在线；heartbeat ACK 在 Browser event fan-out 前发送。Browser event 队列溢出会关闭慢客户端，要求重新获取权威快照，不静默丢弃后继续维持连接。
- Dashboard 的 `healthy` 是 Agent 报告的 Mihomo API probe 结果，不等于代理线路或上游可达性；Telemetry stale 不会把仍然 heartbeat-online 的 Agent 错误标记为离线。

#### 本批发现与风险分级

**P1 — 遥测持久化与 WebSocket 控制消息共用同步读循环（架构性能风险，待专项整改方案）**

- 当前 Server 在处理某一 Telemetry frame 时，读循环会持有该 Agent 的 per-Agent command lock，执行 `GetSettingsContext` + `UpdateSettingsContext` 的同步读改写；数据库操作有 10 秒 Context 上限。
- 该锁不是全局锁，因此不会因单个 Agent 的遥测持久化直接串行阻塞其他 Agent；但同一 Agent 的后续 heartbeat、配置请求、命令请求和 ACK 必须等待当前持久化结束，Browser telemetry event 也在持久化尝试后才发布。
- 数据库慢或暂时不可用时，单个 Agent 的控制消息处理和遥测事件时效可能受到影响。现有 5 秒节流限制了写频率，但没有消除读循环耦合。
- **本批不直接改为异步写入。** 后续方案必须设计有界、按 Agent 合并的 latest-snapshot 队列，明确 session/revocation fence、写入顺序、关闭时 drain/join、数据库失败重试与事件发布时序；不得引入无界 goroutine/队列，也不得让旧 session 覆盖新 session 的状态。

**P2 — Mihomo `/connections` 成功响应缺少字段完整性验证（已确认的数据正确性缺口）**

- `agent/telemetry.go` 当前将响应直接 Decode 到含 `[]json.RawMessage` 和两个 `uint64` 的结构体；语法合法但缺少 `connections`、`uploadTotal` 或 `downloadTotal` 的 JSON 对象（例如 `{}`）会被 Go JSON decoder 以零值填充。
- 当前代码随后会把该响应当作成功样本，更新 `SampledAt`、将错误字段清空并发布零连接/零累计计数，可能把 API schema 异常显示成真实零流量，而不是保留旧样本并标记 stale/error。
- 后续应使用可区分“字段缺失”和“字段值为零”的解析结构，验证 `connections` 数组及两个累计计数器存在且类型正确；同时增加单一 JSON 值/尾随数据校验与响应体上限边界测试。合法的零值仍须接受。
- 本批只记录缺口，未改变 Agent 采样行为。

**P2 — HTTP Heartbeat 旧 Handler 与当前单 WebSocket 合同不一致（未暴露路由的遗留代码）**

- 当前 `router.go` 未注册 `POST /api/v1/agent/heartbeat`；正式 `docs/AGENT_API_CONTRACT.md` 明确 Agent runtime 只使用持久 WebSocket，不允许 HTTP heartbeat fallback。
- `handleAgentHeartbeat` 及相应 HTTP heartbeat 测试仍保留在源码中，但它不是当前 Router 的可访问 API 路由；不构成当前公开接口暴露。
- 后续应将这段旧 Handler/测试标记为历史兼容测试或清理掉，并同步整理错误/重复测试，避免维护者误以为 HTTP heartbeat 是受支持接口。清理前须检查是否还有非 Router 内部调用，不得重新挂载该路由。

**P3 — 前端保留未读取的 telemetry timestamp Map（低风险清理项）**

- `admin-realtime.js` 中 `telemetryLastReceivedAt` 目前只在声明、WebSocket 重连清空、Agent 撤权删除和事件到达时写入，没有读取点；实际旧事件排序由 `telemetryLastSeq` 完成。
- 对应测试仍断言该 Map 的清理动作。后续若清理，应同时删除无效状态和过时静态断言，保留 sequence watermark 与 render throttle 的覆盖，不改变事件顺序行为。

**P3 — WebSocket 遥测注释与真实发送周期不一致**

- `agent/telemetry.go` 的测试和常量确认实际发布周期为 1 秒；`agent_websocket_session.go` 有注释仍称每 200ms 收到 Telemetry frame。应在后续低风险清理中修正注释，避免将 200ms 误当成协议频率。

#### 已有回归测试覆盖盘点（仅代码审阅，非本批运行结果）

- Agent 端 `agent/telemetry_test.go` 已有 14 项测试，覆盖共享快照、500ms/1s 周期、WebSocket 发布、计数速率/计数器 reset、错误时保留旧样本、stale 阈值、Mihomo secret 重试/校验、heartbeat 与 telemetry schema 一致、写失败关闭会话、publisher/poller 退出 join。
- Server 端 `server/internal/app/agent_telemetry_test.go` 覆盖字段校验、敏感诊断脱敏、HTTP heartbeat 历史 Handler、遥测节流持久化和非法 Telemetry 不污染后续 heartbeat ACK。
- `server/internal/app/agent_websocket_test.go` 还覆盖会话替换、撤权、sequence 清理、高频 Telemetry burst、每 Agent 日志节流、数据库等待上限和 session registry 清理。
- `server/internal/monitoring/agent_overview_test.go` 覆盖 remote node 投影、旧健康字段兼容、received-at fallback、遥测 stale 与 heartbeat 在线边界。
- `scripts/tests/dashboard-telemetry-freshness.test.js` 覆盖 15 秒 freshness、未来/缺失 timestamp、heartbeat 不冒充 telemetry、Agent stale、事件排序、节流、双视图同步、旧快照防覆盖和 stale 清零。
- 本节列出的是已存在测试，不表示本次执行了 Go test、Race、Node contract 或 CI；所有测试仍须在最新 HEAD 的实际运行结果中确认。

#### 结论与后续顺序

- 遥测主链路的单向协议、身份/撤权边界、heartbeat 与 telemetry 分离、Server 时间戳新鲜度、前端双视图投影总体一致；本次未发现未授权遥测写入、未经请求 ACK、heartbeat 被遥测事件冒充或 Agent 诊断明文直接进入 UI 的确定性问题。
- 已确认的首要数据缺口是 Mihomo `/connections` 响应缺字段时被当作零值成功样本；优先补解析校验与单测。
- 随后设计 Server 遥测持久化与控制读循环解耦；最后清理未注册的 HTTP heartbeat 遗留代码、无读取 Map 与错误周期注释。
- 当前只完成审计和本台账更新；未修改生产代码、API 路由、WebSocket 协议、数据库结构或管理后台行为。继续沿用 PR #691 / dev；不新开 PR、不合并、不部署、不发布、不操作真实 Agent。


### 6.67 Agent 遥测链路统一批量修复（2026-12-29）

#### Agent Mihomo 响应解析修复

- agent/telemetry.go 新增 decodeMihomoConnectionsPayload，先验证顶层 JSON 对象，再要求 connections 为数组、uploadTotal / downloadTotal 两个累计计数器均存在且类型可解码为非负 uint64。
- 合法的空数组与零计数器继续接受；缺字段、null、错误类型、小数、负数、uint64 溢出、非对象 JSON、尾随第二个 JSON 值均拒绝。
- /connections 响应体读取上限固定为 4 MiB；超过上限或读取/解析失败会重置速率基准、保留最后一次成功的指标和 SampledAt，并记录错误，不刷新成功采样时间、不把缺失字段伪装为真实零流量。
- agent/telemetry_test.go 增加完整字段合同表驱动测试，覆盖合法零值和各类不完整/畸形响应。

#### Server 遥测持久化从 WebSocket 读循环解耦

- 新增 server/internal/app/agent_telemetry_persistence.go，将持久化拆成 session-owned worker、单槽有界队列、最新快照合并、上下文可取消的 per-Agent persistence lock 和持久化函数。
- Agent WebSocket session 创建固定容量 1 的 Telemetry 队列，并将持久化 worker 加入 session backgroundWG；连接结束时 cancel、关闭 socket 并 join worker，避免遗留 goroutine。
- WebSocket 读循环只负责验证、分配 Server receive timestamp、递增 per-Agent event sequence、更新 1 分钟日志节流、将每个有效帧写入单槽最新快照队列并即时发布 Browser event；不再在读循环内执行 GetSettingsContext / UpdateSettingsContext，也不再执行 5 秒持久化节流判断。
- 队列容量固定为 1；队列满时丢弃旧待处理快照并保留最新快照，不创建无界队列或每帧 goroutine。实时 Browser event 不等待数据库持久化。
- worker 在获取 per-Agent persistence lock 后核对 session pointer；队列中尚未处理的旧快照会被新快照替换。5 秒持久化节流在 worker 内执行，窗口内持续到达的事件只更新 pending 最新快照，窗口到期后写入最新待处理快照。event sequence 只用于 Browser event 的前端顺序水位，不作为数据库写入 fence；已撤权/被新连接替代的 session 仍不得持久化。
- 新 persistence lock 与 command lock 分离：遥测 worker 不获取 command lock，因此慢数据库写入不再占住 WebSocket reader 的 per-Agent command lock。该 lock 仍串行化 heartbeat 状态写入、遥测快照、session replacement 和 binding revoke/delete，防止两类状态读改写互相覆盖，也防止旧 session 在撤权或换代后提交写入。
- handlers_agents.go 的 Agent 删除路径在提交撤权前取得 persistence fence；WebSocket session replacement 在切换当前 session pointer 前取得同一 fence；WebSocket heartbeat 在保存 status/last-seen 时也取得 fence。锁等待可随 request/session context 取消，锁引用计数归零时回收 per-Agent lock 项。
- 保持原 5 秒持久化节流（移至 worker）、1 分钟日志节流、每帧 Browser event、heartbeat ACK 先于 Browser fan-out、session/revocation fence、数据库 10 秒写入上限与现有持久化字段合同不变。

#### HTTP Heartbeat 遗留实现与前端无效状态清理

- 移除 handlers_agent_runtime.go 中未注册路由的 handleAgentHeartbeat HTTP fallback Handler；正式 Router 和 docs/AGENT_API_CONTRACT.md 仍只支持持久 WebSocket heartbeat，不增加 HTTP fallback。
- 删除仅用于该旧 HTTP heartbeat Handler 的单测、并发测试和两个 HTTP heartbeat benchmark 文件；保留 WebSocket heartbeat、遥测校验、撤权与状态持久化覆盖。
- 从 admin-realtime.js 删除从未读取的 telemetryLastReceivedAt Map 及其 reconnect/revocation/event 写入；保留 telemetryLastSeq 的事件顺序水位和 telemetryLastRenderAt 的 450ms 渲染节流。同步删除只针对无效 Map 的静态断言。
- 读循环内旧注释所称“200ms Telemetry frame”随持久化逻辑迁移一并移除；协议实际发布周期仍为 Agent 每 1 秒。

#### 新增回归测试

- Agent 端解析测试：完整字段、合法空数组/零值、缺字段、null、错误类型、小数、负数、溢出、非对象与尾随 JSON。
- Server 端新增：单槽队列连续入队时最终保留最新快照；persistence lock 支持 context cancellation，释放后可再次获取且引用归零回收；持有 per-Agent command lock 时遥测持久化仍可独立完成；已被替代的旧 session 不得写入遥测状态。
- 既有 WebSocket 节流持久化测试继续验证实际存储字段；需以最新 HEAD 的 Go test / Race / PostgreSQL 17 CI 结果确认，不把测试代码新增视为已运行通过。

#### 验证状态与边界

- 本批生产代码和测试已提交到 dev，仍沿用 PR #691；未创建新 PR、未更改 Router 对外 API、未改变 WebSocket 消息协议或数据库 schema。
- 代码最终验证基准 SHA 为 8db9b4f4305185d37b7c549becf10b9918729f97；该 SHA 的完整 8 项 PR workflow 已全部 completed/success，逐项结果与链接见批次 6.68。
- 台帐更新会产生新的最终 HEAD；应以台帐提交后的最新 PR head 重新检查 workflow，只有最终 SHA 上 Server Go/PostgreSQL 17/Race/vet、Installer、Browser Acceptance 和其他适用 workflow 全部完成，才可给出验证结论。
- 未部署、未发布镜像、未操作真实 Agent；PR #691 保持 Draft/Open。


### 6.68 遥测批次最终回归修正与 CI 验证结果（2026-12-29）

#### CI 反馈闭环
- 第一轮代码编译检查发现 agent_websocket_session.go 的 strings import 在遥测逻辑迁移后已无使用；已移除，修复提交 ef54dc8ae98c3b49733b779f91bb9a3bc7f52fca。
- 随后高频 Telemetry burst 回归测试暴露两个测试/实现时序问题：一是首个排队请求在 Worker 获得调度前可能被 burst 后续帧合并替换；二是旧会话测试把 websocketTestApp 预置的 status JSON 当成空值预期。前者将 5 秒节流移到后台 Worker，每个有效帧都更新容量为 1 的 latest-snapshot queue；Worker 在节流窗口内持续合并，只在窗口到期时写入最新 pending snapshot。后者改为比较持久化前后的原始 status，验证旧 session 不会改变既有状态。
- 高速 burst 集成测试现在等待异步 Worker 实际提交快照，并验证速率、累计上传/下载计数来自同一帧范围；不再要求异步队列必须保留调度前的第一帧。
- 最新代码修复提交 8db9b4f4305185d37b7c549becf10b9918729f97；该 SHA 的 8 项 PR workflow 全部成功：
  - [S5M-Server CI #52447710247](https://github.com/Tony855/S5M-Master/actions/runs/52447710247)：PostgreSQL 17 全量测试、Go Race、govulncheck、go vet、Admin JS syntax/contracts、Server build 全部成功。
  - [Installer Validation #52447710291](https://github.com/Tony855/S5M-Master/actions/runs/52447710291)：原生安装器、Agent runtime、PostgreSQL 17 local runner、Go tests 和 Agent/Overview benchmarks 全部成功。
  - [S5M-Server Multi-Architecture Image Validation #52447710233](https://github.com/Tony855/S5M-Master/actions/runs/52447710233)：AMD64/ARM64 build 成功，Buildx no-push 验证。
  - [Admin Browser Acceptance #52447710269](https://github.com/Tony855/S5M-Master/actions/runs/52447710269)：Chromium 管理后台验收成功。
  - [S5M-Agent Image Validation #52447710248](https://github.com/Tony855/S5M-Master/actions/runs/52447710248)：Agent source/lifecycle/host-isolation、standard、RouterOS AMD64/ARM64 验证成功；release version check、stage、promote、offline archive、GitHub Release 均 skipped，未发布。
  - [Source Archive #52447710196](https://github.com/Tony855/S5M-Master/actions/runs/52447710196)：成功。
  - [Documentation Validation #52447710207](https://github.com/Tony855/S5M-Master/actions/runs/52447710207)：成功。
  - [Mihomo DNS Core Integration #52447710228](https://github.com/Tony855/S5M-Master/actions/runs/52447710228)：成功。

#### 最终行为边界
- 遥测读循环不做数据库 I/O；容量 1 的 per-session queue 持续保留最新待处理快照，worker 内执行 5 秒写入节流和 per-Agent persistence fence。
- Browser telemetry event 仍按每个有效帧发布，event sequence 仍供前端排序；数据库持久化节流不会抑制实时 Browser event。
- Worker 退出随 session cancel 并 join；heartbeat 状态写入、session replacement 和 Agent revoke/delete 与遥测数据库写入共用独立 persistence lock；命令请求不获取此 lock。
- 5 秒节流只在 worker 内控制持久化；单槽队列满时只替换 pending snapshot，不产生无界队列或 per-frame goroutine。
- 本批不增加 HTTP heartbeat 路由、不改变 WebSocket 协议、不改数据库 schema；不部署、不发布、不操作真实 Agent。

#### 台帐更新后的验证边界
- 本节记录的 8/8 成功结果对应代码 SHA 8db9b4f4305185d37b7c549becf10b9918729f97。
- 当前台帐提交会产生新的文档 HEAD；文档 HEAD 触发的后续 CI 需单独检查，不把代码 SHA 的 8/8 结果冒充为新文档 SHA 的验证结果。
- PR #691 保持 Draft/Open，未合并；所有改动继续留在 dev 与现有 PR。


### 6.69 管理后台 Agent IP/CIDR 地址池表单布局修复（2026-12-29）

#### 根因
- 设备详情页地址池创建区原本是三列 CSS Grid，但实际包含两个输入框、辅助说明文本和一个按钮，共四个直接子项；第三列被辅助说明占用，按钮被隐式放入下一网格行，缺少明确的操作区布局约束。
- 原布局没有对 Element Plus 输入组件设置网格收缩边界，也没有独立约束按钮容器；在窄详情面板和多视口下容易出现控件挤压、按钮错位及视觉重叠。
- 此问题属于 Agent 设备详情页 IP/CIDR 地址池创建表单，不涉及地址池 API、CIDR 校验、地址分配、代理关联或配置生成逻辑。

#### 修复
- 将地址池表单改为明确的结构：名称输入、CIDR 输入、跨列辅助说明、独立按钮操作行。
- 桌面端使用两列输入布局；输入控件设置 `width:100%` 与 `min-width:0`，辅助说明和按钮操作行跨整行，按钮右对齐且不再参与隐式网格放置。
- 760px 及以下切换为单列；按钮占满可用宽度并保持至少 42px 高，辅助说明独立换行；所有样式均限定在地址池表单专属 class，避免影响其他管理页面。
- 不修改 `createAgentSourcePool` 的请求路径、请求体、busy 状态、成功/失败提示、刷新行为或后端业务合同。

#### 回归覆盖
- 扩展 Admin Browser Acceptance：在现有四主题、四视口矩阵中验证地址池表单唯一性、两个输入框不重叠、辅助说明位于输入框下方、添加按钮位于说明下方且不越界。
- 移动视口额外验证添加按钮铺满表单宽度；每个布局元素必须具有非零可见尺寸。
- 本次提交后需以最新 dev HEAD 运行 Browser Acceptance 与完整适用 PR workflow；CI 未完成前不标记通过。

#### 边界
- 仅修改 `server/web/index.html`、`server/web/admin-theme.css`、`scripts/tests/admin-browser-smoke.test.js` 与本台帐。
- 继续使用 PR #691 / dev；不新建 PR、不合并、不部署、不发布、不操作真实 Agent。
