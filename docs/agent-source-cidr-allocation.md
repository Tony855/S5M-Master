# Agent 设备独立来源地址池与代理分流方案

> 状态：用户已批准实施。本文是本次实现批次的架构与数据流基线；PR #674 继续作为项目治理跟踪基线，本功能通过独立实现分支/PR 回链，不混入 DNS 修复范围。
>
> 仓库：`Tony855/S5M-Master`  
> 审计基线：`main` @ `fad99d646230f0a6cf118b479aafef93ceae0d43`  
> 实现分支：`feat/agent-source-cidr-allocation`

## 1. 目标与范围

实现以下完整能力：

- 每台 Agent 设备可配置多个互不重叠的 IPv4 CIDR 来源地址池；每个地址池独立启用/停用并单独管理。
- 一台设备可关联多个代理；同一代理可关联多台设备。
- 每条设备—代理关系支持 `single`（自动分配稳定 /32）和 `pool`（独占设备完整地址池）两种模式。
- 同一设备内有效分配不得相同或 CIDR 重叠；不同设备的地址池彼此独立，可以重复。
- 主控端按设备当前有效授权与分配生成 Mihomo `SRC-IP-CIDR` 规则。
- 所有变更经过预览、显式确认、策略复核、显式保存完整 YAML 和单独 Apply；不得自动下发或 Apply。

本批次仅修改 `Tony855/S5M-Master`。不发布 Agent 镜像、不部署生产、不修改生产路由/防火墙、不重启生产 Agent。

## 2. 已审计的现状

### 2.1 当前模型与调用链

1. 旧版本 `proxies.source_cidr` 是代理级字段，已在本批次迁移中归档；运行时代码不再读写该字段。
2. 授权关系已由 `proxy_agent_bindings(proxy_id, agent_id)` 表示多对多；不能再建第二套授权关系。
3. `BuildConfigForMachineContext` 先按 `proxy_agent_bindings` 过滤代理，再由 `buildConfigFromProxiesWithMode` 读取 `Proxy.SourceCIDR` 生成 `SRC-IP-CIDR`。
4. 当前生成器只拒绝规范化后完全相同的 CIDR，没有拒绝父子网/包含关系造成的重叠。
5. 初始审计发现订阅、恢复、代理 CRUD/导入校验和 Web 表单依赖旧字段；本批次已迁移订阅、恢复、代理 CRUD/导入校验与 UI，并通过后续迁移删除 `proxies.source_cidr`。`domain.Proxy.SourceCIDR` 仅保留为按设备配置生成时的临时投影，不再持久化。
6. 现有管理页面的代理授权编辑以代理为中心；设备详情页只有跳转到代理页的入口，没有设备独立地址池和设备中心的分配预览/保存 API。
7. 策略输入变更与 Apply 快照已通过 `policyMutationMu` 串行化；代理授权撤销使用稳定 Agent 身份锁、授权版本和持久化撤权 Outbox。新接口必须复用这些保护，不得绕开。

### 2.2 实际流量源地址边界

Mihomo 的 `SRC-IP-CIDR` 匹配的是 Mihomo 实际收到的流量源 IP。主控端在数据库中分配一个 /32，只会建立分流规则，不会自动给 LAN 终端配置该 IP。

当前 Agent 代码中未发现 DHCP/IPAM 服务或自动给 LAN 终端分配地址的链路。因此本功能中的“自动分配单 IP”定义为：主控端从设备地址池为代理关系保留一个稳定来源 IP，并将它生成成 /32 规则；实际终端仍须通过现有 LAN DHCP/静态地址配置使用该 IP。UI 必须明确提示这一点，不能宣称 Master 已经自动配置终端 IP。

实施前/验收时必须验证目标 Agent 的实际入站数据包源地址能够到达 Mihomo TUN 且保持预期地址。若实际流量路径存在 SNAT、源地址改写或根本未进入该 Agent 的 TUN，则仅生成规则不构成有效分流；该运行时限制必须明确报告，不能用 YAML 单测代替。

## 3. 目标架构

### 3.1 关系模型

- `agent_identities`：设备稳定身份，继续作为设备主键来源。
- `proxy_agent_bindings`：唯一授权关系，继续表达设备与代理的多对多关联。
- `agent_source_cidr_pools`：每台设备可拥有多个地址池，每个池有独立 ID、名称、CIDR、启用状态和版本。
- `agent_proxy_source_allocations`：每条设备—代理关系一个有效分配及历史记录。

建议字段：

**agent_source_cidr_pools**
- `id BIGINT GENERATED ... PRIMARY KEY`
- `agent_id UUID NOT NULL REFERENCES agent_identities(agent_id)`
- `name TEXT NOT NULL`
- `source_cidr CIDR NOT NULL`
- `enabled BOOLEAN NOT NULL DEFAULT TRUE`
- `revision BIGINT NOT NULL`
- `updated_at TIMESTAMPTZ NOT NULL`
- 同一设备内地址池 CIDR 不允许相同或重叠；由锁定设备行后的事务统一校验。

**agent_proxy_source_allocations** 另增加 `pool_id BIGINT NOT NULL REFERENCES agent_source_cidr_pools(id)`；每条设备—代理分配明确属于一个池。一个设备可以有多个不重叠池，单 IP 模式只在选定池中分配，整段模式只独占选定的一个池，不锁定设备其他不重叠地址池。

**agent_proxy_source_allocations**
- `id BIGINT GENERATED ... PRIMARY KEY`
- `agent_id UUID NOT NULL REFERENCES agent_identities(agent_id)`
- `proxy_id BIGINT NOT NULL REFERENCES proxies(id)`
- `source_cidr CIDR NOT NULL`
- `allocation_mode TEXT CHECK IN ('single','pool')`
- `state TEXT CHECK IN ('active','released')`
- `created_at`, `released_at`

为每个设备—代理关系建立有效记录唯一约束/部分唯一索引。所有分配写入必须在事务中先锁定对应 `agent_identities` 行，再检查该设备所有 active 分配的 CIDR 包含/重叠关系，避免并发分配竞态。不同 agent_id 不参与相互冲突判断。

### 3.2 分配规则

**single 模式**
- 分配一个稳定 IPv4 /32。
- 自动分配禁止使用 IPv4 地址末段为 `.1` 或 `.255` 的主机地址；同时排除所选 CIDR 的网络地址、广播地址和已占用地址。

**pool 模式的保留地址边界**
- pool 模式不分配单个主机 IP，而是让一个代理匹配所选地址池的完整 CIDR。主控端必须先为该池内所有末段为 `.1` 和 `.255` 且确实落在池范围内的 IPv4 地址生成精确 `/32` `SRC-IP-CIDR,...,DIRECT` 例外，再生成整段代理规则；例外规则顺序必须高于整段代理规则。
- 优先保留该设备—代理关系当前仍在地址池内且未冲突的有效分配。
- 新分配从该代理选定的地址池内选择最小可用主机地址；跳过 IPv4 网络地址、广播地址、末段为 `.1`、末段为 `.255` 的地址和已占用地址。`.1` 和 `.255` 是额外保留策略，即使某个 CIDR 的它们不是该 CIDR 的网络/广播地址也不分配。
- 所选地址池耗尽、没有符合保留策略的可用主机地址、地址池变更导致现有分配无法保留时，预览必须给出具体变化/冲突；提交不得静默迁移。

**pool 模式**
- 该代理独占它选定的一个完整地址池，分配 CIDR 必须等于该池 CIDR；同一设备的其他不重叠地址池仍可分配给其他代理。
- 同一池不能同时存在其他 active single 或 pool 分配；同一设备的其他不重叠池不受影响。
- 切换到 pool 模式前，若其他代理仍占用该设备地址池中的地址，必须先在同一次预览/确认操作中处理冲突；不允许重叠共存。

**通用约束**
- 同一设备内任何两个地址池不得相同或重叠；任何两个 active 分配也不得相同或重叠，包括父子网关系。
- 不同设备可使用相同 CIDR。
- 解绑时将分配标记为 released，保留历史；重新关联时按确定的稳定复用规则复用仍空闲且在池内的历史分配，否则重新分配。
- 地址池不设置隐式默认值；管理员逐设备配置。
- 地址池变更、分配模式切换和解绑都必须先预览，提交使用读取时的 revision 防止过期覆盖。

## 4. 数据流

```mermaid
flowchart TD
  UI[设备详情：地址池与代理关联] --> PREVIEW[预览变更]
  PREVIEW --> VALIDATE[校验授权、池范围、容量与 CIDR 重叠]
  VALIDATE --> CONFIRM[管理员显式确认]
  CONFIRM --> TX[单设备数据库事务]
  TX --> POOL[保存设备多个地址池]
  TX --> BIND[更新现有 proxy_agent_bindings]
  TX --> ALLOC[保存/释放设备-代理地址分配]
  TX --> REVIEW[标记该设备候选配置待复核]
  REVIEW --> GEN[按设备有效授权和分配生成候选 YAML]
  GEN --> YAML[管理员检查并显式保存完整 YAML]
  YAML --> APPLY[管理员单独 Apply]
  APPLY --> AGENT[Agent 收到已批准配置]
```

```mermaid
flowchart LR
  LAN[LAN 终端实际源 IP] --> INGRESS[Agent 实际入站/转发路径]
  INGRESS --> TUN[Mihomo TUN 收到的源 IP]
  TUN --> MATCH[SRC-IP-CIDR 匹配]
  MATCH --> OUT[绑定的代理出口]
  MASTER[Master 分配记录] --> RULE[生成 /32 或完整池 CIDR 规则]
  RULE --> MATCH
```

关键边界：Master 分配记录只产生规则，不会改变 LAN 终端的 IP，也不会改写数据包源地址。运行时验收必须验证 LAN 源地址与 TUN 收到的源地址一致。

## 5. API 与事务边界

设备中心接口建议：

- `GET /api/v1/nodes/{code}/source-routing`：读取设备全部地址池、各池 revision、当前代理授权和分配状态。
- `POST /api/v1/nodes/{code}/source-routing/preview`：预览地址池集合/代理/模式/池选择变化，返回新增、保留、释放、重分配和冲突。
- `PUT /api/v1/nodes/{code}/source-routing`：提交已确认的变更，要求 `expected_revision` 与当前版本一致。

提交必须：
1. 通过 `policyMutationMu` 与 Apply 快照互斥。
2. 在数据库事务中锁定设备稳定身份；校验已注册身份和设备专属凭据。
3. 校验代理存在、启用状态和请求中的代理 ID 去重。
4. 原子更新该设备的授权边、地址池和分配记录；不覆盖同一代理对其他设备的授权。
5. 对移除授权的设备递增授权版本、写入现有撤权 Outbox，并失效 pending Apply；新增授权也必须失效旧 pending Apply。
6. 更新策略复核门禁；事务失败时授权、地址池、分配和历史状态全部回滚。
7. 重新生成该设备候选配置并标记需要管理员复核；不保存用户 YAML，不自动 Apply。

新增设备中心写路径不得在 WebSocket 读写循环中执行慢 RPC；通过现有 HTTP API 和 `policyMutationMu` 管理变更，避免阻塞实时事件通道。

## 6. 配置生成

- 设备配置只读取该设备当前 active 的 `proxy_agent_bindings` 和对应 active allocations。
- 不再从代理对象读取来源 CIDR。
- `single` 输出 `SRC-IP-CIDR,<allocated-ip>/32,<proxy-name>`。
- `pool` 先输出池内每个 `.1` / `.255` 主机地址的 `SRC-IP-CIDR,<reserved-ip>/32,DIRECT` 例外，再输出 `SRC-IP-CIDR,<device-pool-cidr>,<proxy-name>`；DIRECT 例外必须更靠前。由于 Mihomo 不支持按 IPv4 最后一段通配匹配，例外按精确 `/32` 展开；单个地址池最多允许跨越 4096 个 `/24` 网段（最多 8192 条例外），超过上限时配置生成明确失败，要求拆分地址池，禁止静默省略例外。
- 规则必须位于 `MATCH` 兜底规则之前。
- Direct/Reject、禁用代理或无有效出口的代理不生成普通代理来源规则。
- 配置生成前再次校验 CIDR 规范化、地址族、分配状态、授权关系和任意 CIDR 重叠；非法数据库状态必须 fail-closed 并报告具体代理/设备。
- 订阅输出不再包含代理级 source_cidr；订阅只按设备有效授权返回代理节点数据。
- 保留现有 DNS、代理组、Mihomo YAML 归一化和 Apply Generation/ACK/Activation/failed receipt/Locked 机制。

## 7. 历史数据迁移与恢复

- 迁移前将所有非默认旧 `proxies.source_cidr` 原值归档，包含代理 ID、原始字符串、当时 active binding 数量和迁移状态。
- `0.0.0.0/0` 视为旧默认值，不代表显式来源分流。
- 旧 CIDR 不能因为代理关联多个设备就复制给每台设备；多设备共享、一个设备多个代理且地址池无法唯一推断、无绑定、无效 CIDR 等情况必须进入待确认归档。
- 对唯一绑定且可无歧义映射的旧记录，也必须保证地址池语义与分配模式明确；不满足条件时保留归档而不自动生成规则。
- 迁移 00016 先归档旧值并为受影响设备建立策略复核门禁；运行时代码完成迁移后，迁移 00018 删除 `proxies.source_cidr`。归档表保留原值以供审计。
- 数据库恢复时，线上最新地址池、地址池版本和分配历史随安全授权状态一并合并；代理 ID 必须按唯一语义匹配映射到恢复候选库，歧义匹配不猜测。恢复后校验 active allocations 与最终 active bindings 的一致性；被撤销授权的分配不得重新成为有效规则。
- 为恢复安全合并、迁移中断重试、旧备份兼容和孤儿分配增加 PostgreSQL 测试。

## 8. 前端调整

- 将地址池与代理分配管理放到 Agent 设备详情中。
- 设备详情展示地址池、已分配数量、剩余可用地址、代理列表、每个代理的模式和分配 CIDR。
- 支持设备中心批量选择多个代理并统一设置模式。
- 显示预览差异和冲突原因；保存前必须显式确认。
- 代理管理页继续管理代理出口和基础信息，移除代理级源 CIDR 输入/列表列。
- 桌面端使用表格/分栏；移动端使用纵向卡片，不使用横向宽矩阵。
- 中文提示准确说明“分配的来源 IP 必须与终端实际源 IP 一致；Master 不会通过此设置修改终端 IP”。

## 9. 验证矩阵

- IPv4 CIDR 语法、规范化、非法地址族、边界前缀、网络/广播地址、额外 `.1`/`.255` 保留地址。
- 最低可用地址、稳定复用、耗尽、释放后复用。
- 同一设备多个地址池重叠、同一设备重复 /32、父子 CIDR 重叠、同池 pool 与 single 冲突、不同池独立分配。
- 不同设备使用相同地址池。
- 单设备多代理、同代理多设备、跨设备更新不误撤销其他授权。
- 模式切换、地址池扩缩、revision 过期、并发提交、事务中途失败回滚。
- 代理禁用/删除、Direct/Reject、授权撤销 Outbox、pending Apply 失效。
- 候选配置规则顺序、订阅输出、手工 YAML 合并、显式保存、Apply ACK/Activation。
- 历史数据迁移、旧备份恢复、安全状态合并、迁移失败重试。
- Linux Docker 与 RouterOS 的实际流量路径验收：验证 Mihomo TUN 实际看到的源 IP；仅 YAML 生成测试不算运行时验收。

## 10. 治理与完成标准

- 仅操作 `Tony855/S5M-Master`。
- PR #674 保持唯一治理跟踪基线并保持 Open；本功能以独立实现 PR 回链。
- 统一批量实现，不拆成无关小功能，不重审已合并且没有新失败证据的工作。
- PR 合并前五项必需 CI 必须在同一个最终 Head SHA 全部 success：Agent runtime、Native Server installer、PostgreSQL 17、Agent standard image、Agent RouterOS image。Stage/Promote 可 skipped；不等待 main push 三 jobs。
- 不发布镜像、不部署生产、不重启 Agent、不修改生产路由/防火墙，除非用户另行明确授权。
- 代码/CI 通过不等于实际终端源 IP 已经正确进入 TUN；运行时验收状态必须单独报告。
