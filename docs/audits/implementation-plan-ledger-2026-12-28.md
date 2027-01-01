# S5M-Master 统一批量整改执行台帐（2026-12-28）

> **本台帐是后续审计、整改、测试和验收的执行主计划。** 用户明确要求：详细方案记录到新台帐，后续一律按台帐方案执行，并采用一次统一批量处理。
>
> 范围仅限 `Tony855/S5M-Master`。全部工作继续在 `dev` 分支、现有 PR #691 中完成；不新开 PR，不合并、不部署、不发布。

## 0. 强制执行规则

1. 每批必须先审计当前代码、调用关系、状态转换、测试和 CI 证据；再形成具体方案并写入本台帐；之后才允许实施。不得先改后补审计。
2. 按依赖顺序一次集中批量推进已列工作，不要每做一个小模块就停下来询问或汇报。只有真实阻塞才暂停相关依赖链。
3. 只修复已确认缺陷、已确认的测试空白或可证实的维护风险；不堆新功能、不为缩短文件而机械拆分、不扩大到其他仓库。
4. 批次 41–58 已记录完成的事项不重复实施；只有新证据证明回归或尚有明确未覆盖边界时才重新打开。
5. 最终验收必须由**同一个最新 dev HEAD** 的完整 8 项 PR workflow 全部成功构成。旧 SHA 的成功、部分 job 成功、被取消的重跑均不能替代。
6. CI 失败必须读取失败 job 日志、定位根因、修复后产生新 SHA 并重跑完整 8 项；不得删断言、放宽 fail-closed、跳过 Race 或掩盖失败。
7. PR #691 保持 Draft/open/not merged。当前 head 为 dev、base 为 main；历史用户要求 base 改为 dev，但 head/base 同为 dev 会失去 PR diff。此结构冲突必须单独解决，不得擅自改 base、创建新 PR 或合并。
8. 每次 CI 报告必须附可点击 run 链接、workflow 名称、结论及精确 SHA。Admin Browser Acceptance 使用 mock API/WebSocket，只能称客户端/UI smoke，不得称真实后端 E2E。
9. 不要求用户提供真实 Staging 地址、临时账号或密码。真实 Staging 性能、生产数据库负载、公网反向代理 WebSocket soak 未执行时必须标为外部环境阻塞。
10. CSS 重复 selector 不可机械删除；需核对 specificity、source order、theme、media query、computed style。动态 Vue/Element Plus 模板不使用简单标签栈判断错误嵌套。
11. 每批实施后更新本台帐与原审计历史 `docs/audits/repository-audit-2026-12-27.md`，记录方案、实际改动、测试、CI 和剩余风险。实际源码若与方案不符，先补审计/修订台帐再执行。

## 1. 当前基线与状态

- 计划基线 SHA：`bff7278976f22530f12e5bd2e55d6aa0b2a0d61a`。
- 分支：`dev`；PR #691：[链接](https://github.com/Tony855/S5M-Master/pull/691)。
- PR head 与基线 SHA 一致；PR open、Draft、未合并。
- 当前 `server/web/app.js` 约 2,598 行；`server/web/admin-ws-transport.js` 约 99 行；`scripts/tests/admin-ws-transport.test.js` 约 89 行。行数仅用于定位，不是优化目标。
- 此基线的 8 项 CI 在台帐写入前仍有运行中的任务；目前可见 2 项成功、6 项进行中（具体 run 均须按 SHA 复核）：
  - [Installer Validation](https://github.com/Tony855/S5M-Master/actions/runs/52272859388)
  - [Admin Browser Acceptance](https://github.com/Tony855/S5M-Master/actions/runs/52272859461)
  - [S5M-Server Multi-Architecture Image Validation](https://github.com/Tony855/S5M-Master/actions/runs/52272859391)
  - [Validate S5M-Server source archive](https://github.com/Tony855/S5M-Master/actions/runs/52272859428)（当时 success）
  - [S5M-Server CI](https://github.com/Tony855/S5M-Master/actions/runs/52272859355)
  - [Build and publish S5M-Agent image](https://github.com/Tony855/S5M-Master/actions/runs/52272859394)
  - [Documentation validation](https://github.com/Tony855/S5M-Master/actions/runs/52272859389)（当时 success）
  - [Validate Mihomo DNS Core integration](https://github.com/Tony855/S5M-Master/actions/runs/52272859426)
- 本台帐提交将产生新 HEAD；以上状态仅作审计快照，**不能作为新 HEAD 的最终验收**。新 HEAD 必须重新确认完整 8 项。

## 2. 已完成范围（不重复做）

- 批次 41：PostgreSQL restore journal 补偿错误汇总与 fail-closed。
- 批次 42：CSS 级联重复规则审计与安全清理。
- 批次 43：HTML/JS 页面逻辑及重复调用审计。
- 批次 44：设备代理模式请求去重、模板加载合并/generation、来源路由读取与同设备请求去重、setup 导出字段清理。
- 批次 45：设备页 WebSocket 重连契约测试修复。
- 批次 49–50：代理导入 JSON parser 模块化、公开 API 测试及安装器资源检查。
- 批次 51：Agent snapshot 纯投影模块化。
- 批次 52：浏览器 WebSocket RPC request manager 抽离。
- 批次 53：PostgreSQL restore Catalog query/scan/iteration/close 故障注入。
- 批次 54：Agent WebSocket session pointer fencing 与 registry reclamation。
- 批次 55：浏览器 WebSocket transport 生命周期模块化。
- 批次 56：PostgreSQL restore 测试 fixture idle connection 清理。
- 批次 57–58：transport 模块边界调整后的静态契约测试归属修正。
- Agent 后端 WebSocket 已有连接上限、全局读写 slots、每连接 read slots、有界队列、Ping/Pong、读超时、读写隔离和断连取消；不重复重做。
- 以上“已实施”不代表免除最新 HEAD 全套 CI。

## 3. 审计结论与风险分类

### P0 — WebSocket transport 与调用者边界尚需完整闭环

当前审计事实：
- `admin-ws-transport.js` 管理 generation、ticket AbortController/deadline、socket attach、CONNECTING deadline、稳定计时、退避和 stop。
- ticket HTTP 请求、ticket URL/参数、WebSocket URL 构造和 `new WebSocket(...)` 仍由 `app.js` 的 `connectBrowserEvents` 负责；当前模块不是完整的 ticket/socket IO adapter。
- 业务事件 dispatch、页面快照恢复、telemetry epoch 清理和 RPC pending reject 仍由 app.js/RPC manager 负责，这是需要保留的业务边界。
- 当前单测覆盖单飞、ticket deadline abort、socket open/message/close、连接 deadline、稳定计时、首轮退避、stop 清理、旧 generation 回调隔离；ticket fetch reject/late resolve、stop 与请求竞态、socket constructor throw、retry jitter 边界等仍需补齐可控测试。
- 当前证据是模块边界与生命周期测试覆盖风险，不代表线上已经发生重复 socket、timer 泄漏或断线故障。

### P1 — Agent list 与 proxy mode loader 状态协调

- `loadAgentsData` 仍负责请求互斥、刷新排队、binding/status revision、快照投影调用、错误回退和 Vue refs 提交。
- Agent snapshot 纯 projection 已在批次 51 抽离，不得重复迁移。
- `loadMachineProxyModes` 负责 code 去重、active/queued 集合、generation、批量 API、数据校验、错误归集和排队补刷。
- 目前无证据证明批量语义错误；需审计调用入口、过期响应、队列合并、页面切换和状态清理。优先加可控测试，不搬走整个 loader。

### P1 — Mihomo template loader 并发与草稿保护

- 已有 in-flight promise 合并、一次后续刷新排队、generation 检查和本地草稿保护。
- profile、versions、nodes 三个详情请求是不同必要数据源，不能误报为重复请求或无依据地串行化。
- 需测试快速切换模板、旧 generation 迟到、部分详情失败、刷新排队、dirty draft 保留及 loading/error/promise 清理。

### P1 — PostgreSQL restore 剩余故障注入

批次 53 已覆盖 Catalog query/scan/iteration/close；仍需核查：
- 连接排空期间 timeout/cancel/interruption；
- 维护连接中断时 journal 保留；
- 进程中断后第二次启动的安全、幂等恢复；
- 恢复过程中的 catalog/目标库状态竞态。
测试必须使用可控故障注入；不得 revoke PUBLIC 系统 catalog 权限，不得降低活动连接门禁，不得忽略 catalog 查询错误。

### P2 — 后台页面加载性能与 HTML/CSS 响应式复核

- app.js 仍是约 2,598 行主入口；之前已修正部分重复请求与 stale response，不做无差别重构。
- 必须先建立页面→触发器→API/WS RPC→状态 refs→渲染依赖图，再确认是否有重复请求、串行阻塞、过期提交或整表重绘热点。
- mock/CI benchmark 不代表真实 Staging 响应时间。
- 四主题（经典浅色默认、深色专业、柔和灰白、蓝色科技）和桌面/平板/手机/窄屏均须考虑；仅审查实际变更影响面。

## 4. 后续批次详细方案（按顺序执行）

### 批次 59 — WebSocket transport 生命周期与跨模块竞态闭环（最高优先级）

**审计/实施步骤**
1. 追踪 `connectBrowserEvents`、`stopBrowserEvents`、transport、RPC manager 的完整时序和所有失败分支。
2. 明确 ticket controller owner、timeout abort 后 promise rejection、stop 时 fetch cancel、ticket late resolve、socket constructor 同步 throw、CONNECTING timeout、error/close 连续触发语义。
3. 审计 `resume/beginAttempt/beginTicket/finishTicket/attachSocket/fail/stop` 状态机，检查连接中、ticket pending、socket attached、stopped 等状态组合是否能被重复进入。
4. 对照批次 55 原方案评估是否将 ticket fetch/socket factory 注入 transport；只有能实质减少竞态且不增加耦合时才移动 IO。否则保留“transport 管生命周期、app 管 IO”并写清接口契约。
5. 扩充 fake timers/socket/AbortController 测试：ticket reject/late resolve、stop during ticket fetch、重复 start/stop、constructor throw、open deadline、error-close 顺序、旧 socket open/message/close、稳定连接重置 retry attempt、jitter 上下界、token 消失、stop 后所有 timer 清零。
6. 静态契约测试按真实职责分层：socket handlers 属于 transport；业务事件分派留在 app.js；RPC 结算属于 RPC manager。
7. 如调整加载顺序，更新 index.html defer、Installer Validation paths、语法与测试命令。

**必须保持**
- ticket deadline 10 秒；socket CONNECTING deadline 10 秒；稳定 30 秒后 retry attempt reset。
- 退避基数 1/2/4/8/16/30 秒、0.8–1.2 jitter、30 秒上限。
- generation 与 socket identity 双重 fencing；stop abort ticket、清全部 timer、detach 当前 socket handlers、reject pending RPC。
- 不改变 WebSocket URL/query、API、事件名/payload、request_id、页面快照范围和写操作未知结果提示。

**验收**
- 生命周期状态转换有可控测试覆盖；不存在 stop 后残留 timer/ticket/socket callback。
- Browser Acceptance 通过；完整 8 项 PR CI 同一 SHA 全绿。
- mock 验收不得写成真实后端 soak。

### 批次 60 — Agent list 与 proxy mode loader 状态机验证

**审计/实施步骤**
1. 追踪页面进入、手动刷新、heartbeat、binding revoke、WS reconnect、设备增删改的所有 `loadAgentsData` 入口。
2. 画清 loading/refreshing/reloadQueued/bindingRevision/statusRevision 状态转换，验证 finally 总能释放锁并执行必要 follow-up。
3. 用 deferred promises 验证 heartbeat/revoke 插入请求期间时，旧 snapshot 不覆盖新事件。
4. 审计 proxy mode active/queued code 合并、generation 过期保护、部分数据错误、API 失败、设备列表变化时的 loading/error 清理。
5. 仅抽离无 Vue 依赖的纯 helper；没有清晰边界就保留 app.js，不机械拆分。
6. 测试并发刷新、事件插入、旧响应、批次追加、失败后补刷和空列表，不增加真实 API 请求。

**不变契约**
- 不重复迁移 batch 51 snapshot projection。
- 保留批量 API、去重、generation 和现有 UI 状态字段。
- 首屏 Agent 列表不能等待次要 proxy mode 请求完成。

**验收**
- loader/proxy-mode 测试、静态契约、Browser Acceptance、完整 8 项 CI 同 SHA 通过。

### 批次 61 — Mihomo template loader 并发与草稿一致性

**审计/实施步骤**
1. 追踪 `loadMihomoTemplate` 的全部入口、模板切换、创建、保存、发布和回滚后的调用顺序。
2. 用 deferred promises 模拟列表慢响应、详情乱序、部分失败、刷新排队、快速切换 ID 和 dirty draft。
3. 验证旧 generation 不提交 profile/versions/nodes/selected-node 状态；未保存草稿不被刷新覆盖。
4. 验证 loading/error/promise/queued 在成功、失败、循环补刷后归零。
5. 只有确认缺陷才改生产代码；不把三个详情请求串行化，不新增后端 API。

**验收**
- 模板 loader 并发/草稿保护测试通过；完整 8 项 CI 同 SHA 全绿。

### 批次 62 — 管理后台页面加载链路与重复请求审计

**审计/实施步骤**
1. 建立 dashboard、proxies、instances、config、templates、运维页面的页面→触发器→API/WS RPC→refs→渲染依赖图。
2. 统计请求数量、调用入口、依赖关系、重复触发、是否可延迟；区分必须并行的请求和可延后请求。
3. 检查 in-flight 去重是否错误跨页共享、锁是否可能不释放、页面离开后旧响应是否写入。
4. 检查大列表重复映射/深拷贝/排序过滤、心跳触发整表重绘等热点；仅修复有证据的热点。
5. 用本地 fixture/benchmark 记录优化前后数据；不得把 CI benchmark 说成生产耗时。
6. Staging 不可用时将真实性能测量保留为外部阻塞，不向用户索要地址或密码。

**不变契约**
- 不新增功能，不改变 API/页面数据语义。
- 保留五大导航、四主题和响应式视觉模板。

**验收**
- 有可复现的前后对比测试/benchmark；功能测试及完整 8 项 CI 同 SHA 通过；真实 Staging 未测则明确未测。

### 批次 63 — PostgreSQL restore 剩余故障注入与重启恢复

**审计/实施步骤**
1. 对照批次 41/53 代码与测试列出已覆盖/未覆盖路径，避免重复。
2. 为连接排空 timeout/cancel/interruption 增加可控注入，验证 journal 保留与 fail-closed。
3. 为维护连接断开设计注入 seam，验证不会错误清理 journal、开放服务或将未知状态当成功。
4. 模拟进程中断和第二次启动，验证 journal 恢复幂等、安全续做。
5. catalog 与活动连接错误必须 fail-closed；不修改 CI 数据库全局权限、不忽略 pg_stat_activity 错误。
6. PostgreSQL 17 全量测试和 Race；fixture 若残留连接，诊断 PID/application_name，不绕过门禁。

**验收**
- PostgreSQL 17 全量测试、Race、go vet 和完整 Server CI 同 SHA 成功；journal 在失败/重启路径符合 fail-closed 约定。

### 批次 64 — HTML/CSS 与多视口回归（仅限本轮改动影响面）

**审计/实施步骤**
1. 检查受影响 HTML 的静态 ID、标签闭合、Vue 条件/循环结构和组件层级。
2. 检查相关 CSS selector 的来源、顺序、specificity、主题覆盖、媒体查询和 computed-style 预期。
3. 在桌面、平板、手机、窄屏检查导航、表格/卡片、弹窗、滚动容器、长文本和控件。
4. 四主题分别检查颜色、边框、阴影、禁用/错误/成功状态；经典浅色为默认。
5. 只修复可证明的布局/级联问题，不删除承担主题或断点覆盖的声明。

**验收**
- Admin Browser Acceptance mock UI/responsive/interaction 通过；受影响区域代码复核通过；完整 8 项 CI 同 SHA 全绿。

### 批次 65 — 最终总回归与审计结案

1. 复核 55–64 批所有实施、失败、回滚点和剩余风险。
2. 对最终最新 SHA 运行完整 8 项 PR workflow，逐项核对 run.head_sha。
3. 核实 PR #691 仍 Draft/open/not merged，无 merge/deploy/release/image promotion。
4. 汇总 Go tests/Race/vet、Node tests、Installer Validation、Browser Acceptance、Mihomo DNS、source archive、documentation、multi-arch build 的准确覆盖范围。
5. 明确列出真实 Staging 管理后台耗时、真实 DB 生产负载、公网反代 WebSocket soak 等外部验收；未访问不得标通过。
6. 更新本台帐和原审计台帐，按“已完成 / CI 通过 / 外部阻塞 / 未开始”归档。

## 5. 执行依赖、停止条件与记录格式

**顺序：** 59 → 60 → 61 → 62 → 63 → 64 → 65。批次 63 可独立准备，但其 CI 与最终总回归必须纳入同一最终验收链。

- 59 是管理端控制通道优先级最高项；其状态机测试未闭环前，不扩大页面请求并发改动。
- 60/61 分别审计和验证，不合并成一次大重构。
- 62 必须在 60/61 稳定后执行，避免把状态竞态误判为性能问题。
- 64 只覆盖实际变更影响面。
- 普通 CI 失败不是外部阻塞，必须定位修复；真实环境缺失、第三方服务不可用或安全门禁无法满足才可标阻塞。
- 新发现问题先追加子批次与验收标准，再实施，不得静默扩大范围。

**每批必须记录：**
- 批次编号/日期/审计 HEAD；
- 涉及文件与函数；
- 调用链、状态机、日志、测试等审计证据；
- 已确认缺陷/测试缺口/维护风险/外部阻塞分类；
- 根因（假设须标注待验证）；
- 实施范围与明确不做事项；
- 测试设计和覆盖边界；
- CI run 链接与精确 SHA；
- 结果（通过/失败待修/外部阻塞/未开始）；
- 剩余风险与回滚方式。

## 6. 当前状态

- 批次 55–58：历史实施与契约修正已记录；不重复实施，最终回归以 d2a7 HEAD 的 8 项 CI 为准。
- 批次 59：Browser/Agent WebSocket 与 PostgreSQL Store 生命周期问题已修复；包括 RPC scoped Store lease、Agent Upgrade restore/shutdown 注册竞态、Browser ticket 过期复核及密码轮换会话撤销竞态。最终 CI 通过。
- 批次 60/61/68：proxy mode、Mihomo template 与 Agent list loader 均已增加 deferred-promise 并发/陈旧响应/草稿保护回归测试；测试直接执行 app.js 真实 loader，已纳入 Installer Validation。
- 批次 62/70：已完成页面→触发器→API/WS RPC→refs 的静态加载链路审计；确认各页面必要请求并行、重连只刷新当前页，未发现需要机械重构的重复请求或请求瀑布。修复 DNS 设置 loader 并发刷新被静默丢弃的问题；真实 Staging 页面耗时仍未测。
- 批次 63：PostgreSQL restore target name preflight 与 31/32-byte 边界测试已实施；最新 PostgreSQL 17 全量与 Race 通过。
- 批次 64：HTML/CSS、主题和断点静态契约已审查；Admin Browser Acceptance 通过。真实 Staging 页面耗时仍为外部环境阻塞。
- 批次 65：历史代码 HEAD d2a7b4ba169ad96745060dc5dd3e19119d542828 的 8 项 PR workflow 全部成功；后续最新代码 HEAD 91e6beffaf5188ed00e1e94d7b0a43bff183b3bb 的 8 项 PR workflow 也全部 completed/success，详见批次 70。
- 批次 66：71 文件变更集完整复审，66-A 至 66-E 已实施并通过最终 CI。
- PR #691：Draft/open/not merged；不合并、不部署、不发布。当前 head=dev、base=main 与既有 base=dev 要求冲突，保留待用户决策。
- 外部环境阻塞：真实 Staging 后台耗时、真实生产数据库负载、公网反向代理 WebSocket soak、真实登录改密 workflow 未执行。

## 7. 台帐变更规则

本文件是后续工作顺序、范围与验收门槛的主依据；`repository-audit-2026-12-27.md` 是详细历史证据台帐。源码与本台帐不一致时，先补审计和方案修订，再执行。用户明确调整范围时，先记录变更再实施。未经明确要求，不扩展到其他仓库、不改独立 S5M-Server 仓库、不推翻已确认架构决策。


## 8. 2026-12-28 全仓库变更集重新审计（批次 66）

### 8.1 审计基线
- 重新审计起点：fb4d02e3fa00707426984b8ca6fc42b9d46aae8a。
- 最终 PR #691 变更集：71 个文件、552 commits；本轮覆盖所有变更域并追踪受影响的未变更调用链。
- 涉及：11 个 workflows、安装器和凭据脚本、Go 后端、PostgreSQL restore journal、Agent/Browser WebSocket、管理后台 HTML/JS/CSS、测试和文档。
- 最终代码与审计基准 SHA：d2a7b4ba169ad96745060dc5dd3e19119d542828；该 SHA 的完整 8 项 PR workflow 全部成功。更新本计划/审计台帐后会产生新 HEAD，必须对新的最终文档 HEAD 再核验 8 项 CI。

### 8.2 已确认并已实施的问题
1. Browser WebSocket 外层 Store gate 生命周期与并发 RPC handler 生命周期脱节。改为短握手 lease + 每个 RPC 独立 Store RLock；restore/Close 等待真实 Store 使用者释放 lease。新增 Browser RPC lease disconnect 测试和 WebSocket 不持有全生命周期 Store lock 测试。
2. Agent WebSocket Upgrade 与 restore/shutdown session snapshot 存在注册竞态。pending registry 注册后再次检查 restore/shutdown admission；CloseWebSockets/Close 先关闭 websocket admission，再关闭现存连接；Browser handshake/RPC admission 也检查 shutdown 标志。新增 restore 和 shutdown 注册竞态测试。
3. 初始管理员密码曾作为 Python argv 参数传递。改为 stdin pipe；凭据测试增加 argv canary。
4. 以上三组问题已实施；另补充 66-D ticket 过期复核和 66-E 密码轮换/会话撤销竞态修复。最终 HEAD 的 8 项 PR workflow 全部成功。

### 8.3 复核通过的审计域
- 首次管理员改密只针对新初始化管理员；存量用户默认字段为 false。
- JWT HS256、长度限制、AuthVersion、数据库角色检查、Bearer ticket 单次使用和 Origin 校验。
- Agent WebSocket 消息限制、重复 JSON member 拒绝、generation fencing、写 deadline、Ping/Pong、错误诊断脱敏和 pending/active registry 清理。
- PostgreSQL journal 原子持久化、Catalog fail-closed、advisory lock、owner 检查、活动连接检查、恢复安全状态合并与 rollback 错误汇总。
- Dashboard snapshot SQL 的设置键范围、LIKE ESCAPE、machine-code 提取和 monitoring projection。
- Admin HTML 属性、Vue 绑定、CSS 分层/主题/断点覆盖；loader 的 revision、generation、dirty draft 与排队刷新边界。
- 固定 Go 工具链版本与 checksum、安装器 credential bootstrap/upgrade safety。
- 未发现依据足以对已完成的 Agent snapshot、RPC manager 或 CSS 批次进行机械重构。批次 60/61 已补 proxy mode 与 template loader 的 deferred-promise 测试；Agent list loader 仍需独立测试。

### 8.4 新增待办与安全例外
- PostgreSQL restore 数据库名称边界已由批次 63 关闭：恢复入口在连接维护数据库和创建候选库前执行 target-name preflight；31-byte 接受、32-byte/非法/空名称拒绝，辅助 identifier 不会超出 PostgreSQL 63-byte 上限。
- Workflow 当前总数 11；8 个 PR workflow 是最终 CI 门禁。10 个 workflow 使用 cancel-in-progress=true。真实 Staging 登录/改密 workflow 是有意例外：cancel-in-progress=false，避免中途取消破坏性密码轮换。该 workflow 未触发。
- PR base 冲突：当前 PR head=dev、base=main；既有目标要求 base=dev，但 head/base 相同会使 PR diff 消失。不得自动调整，列为需单独决策的分支结构问题。
- 真实 Staging 页面耗时、生产数据库负载、公网反代 WebSocket soak 未执行，继续标记外部环境阻塞。

### 8.5 批次 66 验收
- 最终 HEAD：d2a7b4ba169ad96745060dc5dd3e19119d542828。
- 同一 SHA 的完整 8 项 PR workflow 全部 completed/success：
  - [S5M-Server CI（PostgreSQL 17 全量、Race、govulncheck、vet、Node contracts、build）](https://github.com/Tony855/S5M-Master/actions/runs/52278100404)
  - [Installer Validation](https://github.com/Tony855/S5M-Master/actions/runs/52278100375)
  - [Admin Browser Acceptance](https://github.com/Tony855/S5M-Master/actions/runs/52278100390)
  - [S5M-Server Multi-Architecture Image Validation](https://github.com/Tony855/S5M-Master/actions/runs/52278100496)
  - [Build and validate S5M-Agent image](https://github.com/Tony855/S5M-Master/actions/runs/52278100383)
  - [Validate Mihomo DNS Core integration](https://github.com/Tony855/S5M-Master/actions/runs/52278100423)
  - [Validate S5M-Server source archive](https://github.com/Tony855/S5M-Master/actions/runs/52278100360)
  - [Documentation validation](https://github.com/Tony855/S5M-Master/actions/runs/52278100615)
- Installer Validation 包含 Node admin loader deferred-promise tests、管理员凭据 argv canary、Go tests、Agent runtime、PostgreSQL runner 与 handler benchmarks。
- S5M-Server CI 包含 PostgreSQL 17 完整测试、Go Race、govulncheck、go vet、Admin UI contract 与 S5M-Server build。
- PR #691 保持 Draft/Open；不合并、不部署、不发布。
- 文档更新提交会产生新 HEAD；最终还需对该文档 HEAD 运行 8 项 CI，避免只验证文档更新前的 SHA。


### 批次 70 — 管理后台页面加载链路审计与 DNS 设置刷新补强（2026-12-28）

#### 审计基线与页面请求图
- 审计基线：PR #691 dev 分支，管理端入口 `server/web/app.js`（约 2,598 行）；本批未进行机械拆分。
- Dashboard：`onOpen` → `loadOverview` → Browser WS `monitor.overview.get`；心跳/telemetry 直接更新局部状态，未知节点的 overview resync 合并为单次请求；5 秒 stale timer 仅在状态实际过期时替换数组。
- Proxies：`loadProxies`（WS `proxies.list.get`）与 `loadAgentsData`（WS `agents.list.get`）并行；代理列表加载中的刷新合并为一个 follow-up。
- Instances：Agent 列表与代理列表并行；选中设备的来源路由通过 HTTP 单独加载并按 machine code 合并请求；批量 proxy mode 是次要数据，不阻塞 Agent 首屏列表。
- Config：Agent 列表提供设备选项；选中设备后通过 WS `node.config.get` 读取配置；generation 与 machine code 双重检查阻止旧设备响应覆盖当前配置。
- Templates：先取模板列表，再根据选中模板并行读取 profile、versions、nodes；保留单飞、queued refresh、generation 和 dirty draft 保护，不将三项必要详情请求串行化。
- System：日志与 DNS 设置通过两个独立 WS RPC 并行加载；日志已有 queued refresh。
- 连接生命周期：`switchPage` 仅在实时通道已连接时直接加载；断线期间只更新当前页状态，重新连接后 `onOpen` 仅加载当时活动页。Dashboard 不再拉取完整 Agent 列表。
- 已复核 overview、system logs、proxy list、Agent list、source routing、proxy modes、template loader 的请求合并、状态释放与 stale response fencing；未发现依据足以进行无差别并发或组件重构的性能问题。

#### 新确认问题与修复
- DNS 设置 loader 原先在 `dnsSettingsLoading.value` 为 true 时直接 return。若用户快速切换页面或 WebSocket 重连在旧 settings RPC 完成前发生，新一轮权威刷新会被丢弃，旧请求随后失败/完成后也没有自动补刷，可能使页面保留过期 DNS 设置。
- 新增 `dnsSettingsReloadQueued`：并发刷新只排队一次；当前请求无论成功或因断连失败，在 finally 释放 loading 后都会执行一次新的 `settings.get`。
- 新增 deferred-promise 回归测试：模拟旧 WebSocket 请求因重连被取消，验证新请求自动执行、最终 DNS 字段更新、loading/queued/error 状态清零。
- 涉及文件：`server/web/app.js`、`scripts/tests/admin-loader-concurrency.test.js`。
- PostgreSQL 恢复测试诊断补充：`server/internal/app/restore_test.go` 为 fixture 与启动 probe 设置独立 `application_name`，并在恢复测试失败后输出活动 session 的 PID/user/app/client/state。该诊断只在测试失败时执行；不修改生产活动连接门禁、不终止连接、不放宽 fail-closed。
- 明确不做：不新增页面/API/功能；不改变 WebSocket 协议；不将 profile/versions/nodes 串行化；不以静态审计代替真实 Staging 测量。

#### 本批验证结果
- 最新代码验证 SHA：`91e6beffaf5188ed00e1e94d7b0a43bff183b3bb`。
- 同一 SHA 的完整 8 项 PR workflow 全部 completed/success：
  - [S5M-Server CI（PostgreSQL 17 全量、Race、govulncheck、vet、Node contracts、build）](https://github.com/Tony855/S5M-Master/actions/runs/52284030956)
  - [Installer Validation](https://github.com/Tony855/S5M-Master/actions/runs/52284030980)
  - [Admin Browser Acceptance](https://github.com/Tony855/S5M-Master/actions/runs/52284030952)
  - [S5M-Server Multi-Architecture Image Validation（no push）](https://github.com/Tony855/S5M-Master/actions/runs/52284030924)
  - [Build and validate S5M-Agent image（PR build only）](https://github.com/Tony855/S5M-Master/actions/runs/52284031069)
  - [Validate Mihomo DNS Core integration](https://github.com/Tony855/S5M-Master/actions/runs/52284031456)
  - [Validate S5M-Server source archive](https://github.com/Tony855/S5M-Master/actions/runs/52284030947)
  - [Documentation validation](https://github.com/Tony855/S5M-Master/actions/runs/52284030938)
- PostgreSQL 17 全量测试、Go Race、govulncheck、go vet、Admin UI contracts、Server build 均成功；Installer Validation 的 Go tests、Node loader tests、Agent runtime 与 local PostgreSQL runner 均成功。
- Batch 67 在 SHA `8692e7200bba3e76b5c38ff51ff69c3434464722` 的 Installer Validation 曾因 restore fixture 仍有 1 个活动连接而失败；未改生产门禁。补充会话诊断后，SHA `91e6...` 的 Installer Validation 与 Server PostgreSQL 17 全量/Race 均通过。
- Agent image 工作流仅执行 PR 构建/验证；publish/promote/release/offline archive 步骤 skipped，未发布镜像或 Release。
- 真实 Staging 页面加载耗时、生产数据库负载、公网反向代理 WebSocket soak、真实登录改密流程仍未执行，均为外部环境验收，不属于 CI 通过项。

#### PR 与执行边界
- PR #691：head `dev` / `91e6beffaf5188ed00e1e94d7b0a43bff183b3bb`，base `main`，563 commits、71 files，Draft/Open/未合并。
- 不合并、不部署、不发布、不操作真实 Agent。
- head 与 base 的分支结构冲突仍待单独决策；不擅自将 base 改为 dev（会与 head 同名而失去 diff），不创建新 PR。


### 批次 71 — 管理后台 HTML/CSS 全量静态结构与级联审计（2026-12-28）

#### 审计范围与方法
- 审计分支：`dev`；审计 HEAD：`a70a001682c7505aabf2a5aac4aaefc8d056e74d`。
- 文件：`server/web/index.html`、`server/web/app.css`、`server/web/admin-theme.css`；同步检查脚本引用顺序和四主题标记。
- HTML：约 69,983 字符；静态 ID 7 个且无重复；9 个外部 script src 均唯一；无 inline style 属性；script 开闭数量一致；Vue moustache `{{ }}` 数量平衡。
- CSS：`app.css` 约 67,422 字符、695 个顶层规则；`admin-theme.css` 约 40,559 字符、368 个顶层规则。两文件大括号均平衡。
- 四个主题标记均存在：light、dark、soft、ocean。
- app.css 42 个媒体查询、admin-theme.css 16 个；`!important` 分别 59/19 处。该计数是审计线索，不单独证明错误。

#### 重复声明与级联结果
- 按 selector + 所属 @media scope 统计：app.css 有 78 组重复 selector，admin-theme.css 有 4 组。
- 未发现同一 scope 内完整重复且内容完全相同的 CSS rule block。
- app.css 中 44 组重复 selector 存在属性重叠，主要是基础样式与后续视觉/响应式覆盖；多数不是完全重复规则，而是级联覆盖、组件补充或断点覆盖。
- admin-theme.css 的 4 组重复 selector 属性没有重叠，属于将同一主题组件的不同属性分段声明。
- 发现一个同一规则块内的重复属性：移动断点下 `.layout` 依次声明 `min-height:100dvh` 和 `min-height:100svh`。后者在支持两者的浏览器中覆盖前者；当前写法可能是兼容性回退序列，不直接删除，需结合地址栏动态视口设计确认。
- 发现多个历史追加式组件规则（尤其 instance-row、instance-actions、top-bar、aside、card-panel），同一 selector 分散在多个位置。不能只按 selector 合并：合并后可能改变它与中间规则的源顺序，从而改变 specificity 相同情况下的最终 computed style。
- HTML 没有发现重复静态 ID、重复脚本引入或 inline style 膨胀；CSS 结构没有发现括号不平衡或完整重复 rule block。

#### 处理结论
- 本批没有机械删除 CSS 声明或重排规则。静态重复 selector 不等于无效重复；未取得桌面/移动、四主题 computed-style 基线前，批量移动规则会有改变布局的风险。
- 当前已通过的 Admin Browser Acceptance 只能作为自动化 UI/响应式契约证据，不代表真实设备截图或真实 Staging 视觉验收。
- 后续若执行 CSS 整理，应按组件和断点分组，先固定四主题及桌面/平板/手机 computed-style 快照，再逐组件合并，逐步移除被证明不可达的旧声明；不得全文件 regex 去重。
- 本批结果：静态结构审计通过；发现 CSS 级联维护债务，列为受控整理项，不将其误报为运行故障。

#### 本批验证边界
- 最新已验证文档 HEAD `a70a001682c7505aabf2a5aac4aaefc8d056e74d` 的 8 项 PR workflow 全部 completed/success。
- 静态审计没有修改 HTML/CSS/JS 代码，因此无需声称产生新的代码验证结果；本台帐更新后产生的新文档 HEAD 仍需跑完整 8 项 PR CI。


### 批次 72 — Agent 列表加载器与 PostgreSQL 恢复故障边界复核（2026-12-28）

#### 审计基线
- 审计 HEAD：`b6e60c7f04f25dfbcd6b9cd8e40306a4ac2ebabe`。
- 复核 `server/web/app.js` 的 `loadAgentsData`、`scripts/tests/admin-loader-concurrency.test.js`，以及 `postgres_restore_journal.go`、`postgres_restore_journal_test.go`、`postgres_restore_recovery_postgres_test.go`、`restore_test.go`。

#### Agent list loader 缺口状态纠正
- 历史批次 66/67 曾记录 Agent list loader deferred-promise 测试未完成；后续批次 68 已补齐，不能继续将历史状态当作当前待办。
- 当前测试直接从 `server/web/app.js` 提取并执行真实 `loadAgentsData`，覆盖并发刷新合并为单次 follow-up、授权撤销 revision fencing、heartbeat/status revision fencing、旧快照丢弃、静默刷新失败保留已有列表，以及 loading/refreshing/queued 状态释放。
- 当前测试文件 SHA：`8dc264f9eacfb4504ca571b18291aa237274a849`；生产 `app.js` SHA：`0c666fb1a03216ec3b86b66e9358664962d88673`。
- 结论：批次 68 已关闭 Agent list loader deferred-promise 缺口；仍不替代真实浏览器网络瀑布、真实后端压力或 Staging 页面加载耗时测量。

#### PostgreSQL restore 故障与恢复边界复核
- Journal 单元测试覆盖原子 round-trip/权限、损坏或不安全文件拒绝、symlink 拒绝、辅助数据库名绑定、目标名称边界、数据库名重复、缺少维护 URL、身份不匹配、rollback 补偿失败聚合、Store reopen 失败、catalog query/scan/iteration/close 失败和 context 在 catalog query 前取消。
- PostgreSQL 17 集成测试覆盖各持久化阶段的 catalog 重建、独立子进程真实退出后的重启恢复、二次启动幂等、权限不足时保留 journal/数据库并保持 Store closed、catalog 不明确时 fail-closed、目标/保留库存在活动连接时拒绝改名。
- Online restore 测试另覆盖请求取消后恢复上下文独立继续、同一目标 restore 锁串行化、rollback 多阶段补偿错误组合，以及启动恢复的原始/候选库状态。
- 恢复代码对 journal 重新读取、身份绑定、同实例独立维护数据库、advisory lock、catalog 读取错误、owner 检查、活动连接检查均保持 fail-closed；本轮未发现可据静态代码证据确认的新生产缺陷。
- 仍需谨慎区分的边界：真实生产 PostgreSQL 高并发负载、真实磁盘/文件系统故障注入和生产维护连接网络中断；CI 子进程退出与 SQL 权限注入不能等同于真实主机掉电或生产环境故障演练。

#### 本批结论与执行范围
- 本批属于复核和历史状态纠正，没有发现足以支持修改生产恢复逻辑的确定性缺陷；不为制造代码变更而修改生产代码。
- 已有 CI 在 PostgreSQL 17 全量与 Race 上通过；本次只更新台帐后会产生新文档 HEAD，仍需在新 HEAD 上重跑 8 项 PR CI。
- 下一阶段优先项：建立可重复的四主题 × 桌面/平板/手机 computed-style 基线后，按组件受控整理 CSS；真实 Staging 页面耗时、生产 PostgreSQL 负载、公网反代 WebSocket soak 继续作为外部验收。
- PR #691 保持 Draft/Open；不合并、不部署、不发布、不操作真实 Agent。


### 批次 73 — 管理后台多视口/多主题视觉基线与 CI 性能指标复核（2026-12-28）

#### 证据来源
- 代码与验收脚本 HEAD：`5bc36c0c81146e1b0ae24825af299d15aa961765`。
- GitHub Actions：Admin Browser Acceptance run `52290753213`，job `Chromium admin UI smoke acceptance` completed/success；截图与诊断 artifact：`admin-browser-acceptance`（96 张 PNG + 1 份 performance-metrics.json + HTTP log）。
- 验收脚本：`scripts/tests/admin-browser-smoke.test.js`；视口 1440×1000（desktop）、768×1024（tablet）、390×844（mobile）、320×740（narrow-mobile）；主题 light/dark/soft/ocean；页面 dashboard、proxies、instances、config、templates、system。

#### 视觉与布局基线
- 已取得完整 4 视口 × 4 主题 × 6 页面 = 96 张截图，覆盖四主题及桌面、平板、手机、窄屏手机。
- Playwright 验收同时检查页面错误/请求失败、主题 token、重复 DOM ID、文档/Body 水平溢出、导航布局、Agent 设备操作按钮触控尺寸与列数、节点配置工具栏布局、仪表盘间距/字体、代理批量控件、主题辅助文本 WCAG AA 对比度等。
- 代表性截图复核：桌面 light dashboard 正常呈现；320px narrow-mobile 的实例详情、代理卡片、配置页面保持单列/可滚动导航与内容容器内滚动表格，没有观察到页面级横向溢出。窄屏导航横向滚动属于脚本明确要求的设计行为，不作为缺陷。
- 该 artifact 可作为后续 CSS 级联受控整理的视觉回归起点；它不是逐元素完整 computed-style dump，也不是生产数据密度的真实视觉验收。后续 CSS 改动必须重新生成同一矩阵并比较截图/关键 computed-style 断言。

#### 浏览器合成环境性能基线（非生产延迟）
- 指标文件明确说明：Chromium static-admin smoke，API 与 WebSocket 路由均为 mock，不是生产网络延迟测量。
- 16 个 viewport × theme 组合的 DOMContentLoaded / load event：272–315ms，平均约 284.8ms。
- Dashboard ready：800–856ms，平均约 817.2ms。
- 每个组合 12 个资源；JavaScript 资源合计 1,522,735 bytes；stylesheet 资源合计 435,731 bytes。
- 这些数据仅作为同一 runner、同一静态 fixture 的相对回归基线；不得将其解释为真实 Staging 用户的页面加载时间。真实 Staging 的 TTFB、API/WS 建连、数据量、后端耗时和浏览器设备性能仍需单独测量。

#### 批次结论
- 首次取得完整截图矩阵后，CSS 整理的前置视觉证据已具备；但目前仍没有历史版本逐像素差异或完整 computed-style 快照，因此本批不贸然重排/合并 CSS。
- 后续可以按组件选取重复规则簇，逐个建立关键 computed-style 断言、改动后重跑 96 截图矩阵，确认没有主题/断点回归，再处理下一簇。
- 本批没有修改生产 HTML/CSS/JS；只记录已存在的 CI artifact 与量化基线。
- 本批对应的前一审计 HEAD `5bc36c0c81146e1b0ae24825af299d15aa961765` 的 8 项 PR workflow 均 completed/success。当前 PR 不执行发布动作；Agent image workflow 的发布/归档步骤在 PR 事件下按设计 skipped，仅执行源代码、生命周期与两种镜像验证。
- PR #691 仍 Draft/Open、未合并；不部署、不发布、不操作真实 Agent。



### 批次 74 — 桌面端主导航断点与可见性专项验收（2026-12-28）

#### 审计依据
- 基线 HEAD：`f7d199edf53acf8a3c2a63ec91e6f65aaf0630aa`。
- 审计文件：`server/web/index.html`、`server/web/app.js`、`server/web/app.css`、`server/web/admin-theme.css` 与 `scripts/tests/admin-browser-smoke.test.js`。
- HTML 使用单一 `navItems` 列表渲染主菜单；六个页面 key 均在 `PAGES` 白名单中，静态源码未发现桌面端导航入口过滤条件。
- 侧栏几何尺寸由两份样式表共同参与：`app.css` 初始宽度 244px、窄桌面覆盖 218px；后加载的 `admin-theme.css` 将常规桌面宽度覆盖为 236px，并在 761–1100px 区间设为 218px。该级联结果依赖文件顺序，尚无理由在缺少 computed-style 证据时机械删除规则。
- 菜单颜色、悬停、选中和间距也存在跨文件重复定义；这是维护风险，不等同于已确认的桌面显示故障。

#### 本批方案与实施
- 扩展现有 Admin Browser Acceptance 视口矩阵，新增 1920px、1280px、1024px 桌面宽度，保留 1440px、768px 与手机视口。
- 在四主题、全部视口下直接读取真实 DOM 主导航：检查侧栏与菜单可见、六个入口名称及顺序完整；桌面端另检查每个入口边界位于侧栏内部，手机端保留横向滚动行为。
- 在桌面断点断言侧栏宽度：大于 1100px 为 236px，761–1100px 为 218px；同时检查桌面菜单没有意外水平溢出。
- 本批只增强现有浏览器验收脚本与台帐，不重排生产 CSS、不更改导航文案/页面路由、不增加新页面。CSS 受控整理须待本轮浏览器证据确认后另行逐簇实施。

#### 验收边界
- 视口矩阵扩大为 7 个宽度 × 4 主题 × 6 页面，即 168 个页面状态；其中新增桌面宽度用于覆盖宽屏、常规桌面与窄桌面。
- Admin Browser Acceptance 仍使用隔离 fixture 和 mock API/WebSocket，只能证明前端 DOM/CSS 合同，不代表真实 Staging 或真实用户设备验收。
- 新提交 HEAD 的完整 8 项 PR workflow 必须全部 completed/success 后才可标记 CI 验收通过；pending/in-progress/skipped/cancelled 不计成功。
- PR #691 保持 Draft/Open；不合并、不部署、不发布、不操作真实 Agent。


### 批次 75 — 深色专业主题灰色文字可读性修复（2026-12-28）

#### 问题与根因
- 用户反馈深色专业主题中的灰色字体难以辨认。
- 复核发现深色主题的 `--theme-sub` 为 `#9aa9bd`，而页面仍有部分旧组件直接声明浅色主题灰色值，未消费语义主题变量；既有浏览器对比度测试只校验 `--theme-sub` 与三类背景的对比度，因此不能发现硬编码灰色文字的漏网项。
- 已确认的遗留组件包括仪表盘分组标题、卡片说明、远程 Mihomo 表头、远程节点元数据、Docker 移动视图辅助文字及统计总量文字。

#### 修复
- 将深色主题次级文字 token 提高至 `#c0ccdd`，保持正文主文字、背景和主题结构不变。
- 为上述遗留灰色文字组件增加深色主题覆盖，统一使用 `var(--theme-sub)`；不改变成功、警告、错误等状态色。
- 扩展 Admin Browser Acceptance：除验证次级文字 token 在背景、卡片和弱化表面上达到 WCAG AA 4.5:1 外，增加遗留灰色组件的 computed-style 断言，防止后续重新引入硬编码浅色主题灰值。
- 仅修改深色主题样式、浏览器验收脚本与本台帐；不改业务逻辑、API、导航和其他三种主题。

#### 验收边界
- 本批代码提交后，必须在该精确 HEAD 上运行 Admin Browser Acceptance 与完整 PR CI；只有 completed/success 才计为通过。
- 浏览器测试使用隔离 fixture 与 mock API/WebSocket，不代表真实 Staging 验收。
- PR #691 保持 Draft/Open；不合并、不部署、不发布、不操作真实 Agent。

### 批次 76 — Agent 设备授权凭据卡片位置纠正（2026-12-28）

#### 问题与根因
- 用户反馈“设备授权凭据生成卡片”出现在设备管理页面底部，要求放在页面最顶部。
- 静态检查确认 `server/web/index.html` 将 `.agent-token-inline` 放在设备列表/详情及设备状态历史之后，因此这是明确的 HTML 区块顺序问题，不是 CSS 排序或浏览器缓存问题。

#### 修复
- 将设备授权凭据卡片移动为 `page === 'instances'` 工作区的第一个子区块，位于页面工具栏、设备列表/详情和状态历史之前。
- 保留原有机器码输入、Token 生成、复制行为、Vue 状态绑定及样式类，不改变授权 API 或凭据生成逻辑。
- 扩展 Admin Browser Acceptance：在全部 7 种视口与 4 种主题下，断言授权凭据卡片可见、是设备管理工作区第一个子元素，并且位于工具栏和状态历史之前。

#### 验收边界
- 本批修改仅涉及管理后台 HTML、浏览器布局验收脚本和本台帐。
- 必须在新提交的精确 HEAD 上完成 Admin Browser Acceptance 与完整 PR CI；pending/in-progress 不计通过。
- PR #691 继续 Draft/Open；不合并、不部署、不发布、不操作真实 Agent。


### 批次 77 — 设备代理模式下拉显示与 Mihomo 新模板默认内容修复（2026-12-28）

#### 问题与根因
- 设备代理模式 HTML 已包含 rule、split、global、return、game 五个选项；但原生 select 未指定独立 Popper 类，无法对该弹层的宽度、选项行高、滚动边界进行组件级约束。用户实际页面只看见“游戏模式”，需要把五项真实弹层渲染纳入浏览器验收。
- Mihomo 模板创建界面发送 `draft_yaml: ""`；后端创建处理器原样持久化空字符串。新建模板因此打开时 YAML 编辑器为空，虽然内置 default profile 和服务端 starter 常量包含完整安全默认配置。

#### 修复
- 设备代理模式选择器显式启用 teleported Popper 并设置专属 `agent-proxy-mode-popper` 类；为弹层和列表设置视口约束、可滚动最大高度、选项最小行高和换行规则，避免被设备详情容器或窄屏裁切。
- 新建模板提交空白草稿时，后端自动使用 `defaultMihomoTemplate` 作为初始草稿；非空草稿仍执行完整模板安全校验。用户后续编辑/保存空 YAML 仍被拒绝，不改变已有模板草稿、已发布版本或节点配置。
- 生命周期测试改为模拟 UI 的空白创建请求，并断言新模板读取结果包含 DNS、空代理列表、空代理组和 fail-closed 规则。
- Admin Browser Acceptance 在全部视口和主题下实际展开设备代理模式菜单，断言五个标签均可见且选项行高符合断点要求。

#### 安全与兼容边界
- 不改五种代理模式的后端语义，不改 Mihomo DNS 上游、fake-ip-filter、路由规则、TUN 平台差异或模板 Apply/发布流程。
- 仅对新建且初始 YAML 为空的模板进行安全 starter 初始化；既有空草稿不自动覆盖，避免破坏用户有意留空的草稿或现有数据。
- PR #691 保持 Draft/Open；不合并、不部署、不发布、不操作真实 Agent。新 HEAD 完成 Go 测试、Admin Browser Acceptance 和完整 PR CI 后再报告验收通过。


### 批次 78 — 主控 DNS 策略归位与主导航顺序验收（2026-12-28）

#### 用户反馈与结构复核
- 用户指出主控 DNS 策略被放入“系统运维”不符合配置语义，建议归入 Mihomo 模板；同时要求“代理管理”排在“节点设备管理”之前。
- 复核确认主控 DNS 设置由 Master 统一维护，并注入所有 Agent 候选 Mihomo 配置的默认 DNS 上游；它不是主机运维/日志/数据库恢复功能，因此 UI 归入 Mihomo 模板更符合配置职责。
- 当前导航数据源 `navItems` 已经按“系统概览 → 代理管理 → 节点设备管理 → 配置管理 → Mihomo 模板 → 系统运维”排列，代理管理已在节点设备管理之前。浏览器验收已有全视口/全主题完整顺序断言，继续保留。

#### 实施
- 将“主控 DNS 策略”卡片从系统运维页面移动到 Mihomo 模板页面顶部，置于模板管理/编辑区之前。
- 保留原有设置 API、表单字段、保存/刷新行为、输入约束及安全语义；仍为 Master 级全局默认 DNS 策略，适用于所有 Agent 候选配置，不伪装成某个单独模板私有 DNS 值。
- 页面首次打开、实时通道重连后的 active-page 初始化以及手动切换至 Mihomo 模板页面时，统一加载主控 DNS 设置；系统运维页面仅加载系统日志和运维功能。
- 更新节点独立配置说明中的入口路径。
- 扩展 Admin Browser Acceptance：断言主控 DNS 卡片仅出现在 Mihomo 模板页且位于第一个区块；系统运维页不再出现该卡片；模板页测试 fixture 增加 settings API 响应。
- 代理管理在节点设备管理之前的顺序已由现有浏览器测试断言覆盖，本批不重复改写导航数组。

#### 边界
- 不改 DNS resolver 默认值、Bootstrap DNS 规则、fake-IP 过滤、路由规则、代理出口策略、模板 YAML 结构、节点绑定及 Apply 流程。
- 不将 Master 全局 DNS 策略改成每模板独立配置；本次仅调整管理入口归属，避免不同模板平台范围造成策略语义不一致。
- PR #691 保持 Draft/Open；不合并、不部署、不发布、不操作真实 Agent。
- 新 HEAD 的 Admin Browser Acceptance 与完整 8 项 PR CI 全部 completed/success 后才可标记通过。


#### 批次 78 测试脚本复核补充
- 复核浏览器脚本时发现新增的页面归属断言应放在逐页面导航循环内，而非页面循环外；已将断言移入对应页面导航/REST 请求验收范围，避免引用循环变量前置使用。
- 本修正属于验收脚本结构校正，需以新 HEAD 重新运行 Admin Browser Acceptance。

### 批次 79 — 主导航顺序按用户确认调整（2026-12-28）

#### 最终确认顺序
用户明确指定管理后台主导航顺序为：
1. 系统概览
2. 节点设备管理
3. 代理管理
4. 配置管理
5. Mihomo 模板
6. 系统运维

#### 实施
- 将唯一导航数据源 `server/web/app.js` 中的节点设备管理移至代理管理之前。
- 同步更新 Admin Browser Acceptance 的六项完整顺序断言，继续覆盖全部视口和四种主题。
- 不更改页面 key、路由、权限、数据加载、页面内容和代理/设备业务逻辑；DNS 策略仍位于 Mihomo 模板页面顶部。

#### 验收边界
- 以本批新 HEAD 运行 Admin Browser Acceptance 和完整 PR CI；全部 completed/success 才算通过。
- PR #691 继续 Draft/Open；不合并、不部署、不发布、不操作真实 Agent。


### 批次 80 — 管理后台 app.js 职责边界与模块拆分可行性审计（2026-12-28）

#### 审计基线与静态规模
- 审计仓库：`Tony855/S5M-Master`；分支：`dev`；审计 HEAD：`e71d82e53f49d405c5bd7f0556e4dcf316a04ac5`。
- 文件：`server/web/app.js`，当前 2,610 行、约 130,322 字符；静态识别 119 个局部箭头函数/函数声明。
- Vue setup 中约 99 次 `ref()`、19 次 `reactive()`、15 次 `computed()`、6 次 `watch()`；另有 31 处内部 `api()` 调用、5 处直接 `fetch()` 调用（包括 API helper 本身/相关调用点的静态计数口径），7 类 WebSocket 消息类型分支。
- `setup()` 同时拥有全部页面状态、API helper、页面切换/懒加载、WebSocket 生命周期与事件分派、实时遥测合并、Agent 设备操作、代理 CRUD/批量绑定、Mihomo 模板/DNS、节点 YAML 编辑与快捷设置、系统运维和生命周期清理。

#### 已有模块化边界
- HTML 已按 defer 顺序加载 `admin-telemetry.js`、`admin-proxy-import.js`、`admin-agent-snapshot.js`、`admin-ws-rpc.js`、`admin-ws-transport.js`，这些模块已分别承接遥测计算、代理订阅/导入解析、Agent 快照投影、WebSocket RPC 与传输生命周期。
- 这些模块使用显式 window 全局工厂/对象接口，适配当前无 bundler 的 Vue Global + Element Plus 静态页面；因此新增模块必须遵循相同依赖顺序、显式参数注入与独立测试方式，不能直接假设可使用 ES module import/export。
- 现有 `admin-loader-concurrency.test.js` 等测试通过读取并用正则从 `app.js` 提取函数体再在 VM 中执行。直接移动函数会使测试失效或测试到旧代码片段；拆分时必须把测试改为直接加载模块导出并测试公开行为，禁止只修改正则使测试表面通过。

#### 确认的架构问题
- `app.js` 已超过 130 KB/2,600 行，职责跨度大；页面状态与操作函数集中在单一 `setup()`，模块之间通过闭包变量隐式耦合，修改某个页面功能需要在大型文件中定位其状态、操作、加载入口及 return 暴露项。
- WebSocket 传输/RPC 已拆出，但业务事件分派、连接重同步、遥测状态更新仍留在 `app.js`；这使传输层与 Agent/Overview/Proxy 页面状态的业务协调集中在同一文件。
- 页面级数据加载已经按活动页面分发，不能把当前文件体积直接解释为浏览器运行时一定慢；拆分的主要收益是职责隔离、可测试性、降低回归半径和维护成本，不应承诺拆文件本身会明显降低网络加载时间。
- 约 99 个 Vue ref 和多个跨页面共享状态存在真实共享关系。若仅按函数名/页面标签机械搬迁，容易造成闭包引用丢失、重复状态源、重复事件监听、循环依赖或 Vue 生命周期钩子注册时机改变。

#### 拆分结论与目标边界
- 结论：**需要继续拆分，但采用按职责的渐进式独立模块，不进行一次性全量重写。**
- 建议目标边界：
  1. `admin-core.js`：认证会话、统一 API/错误处理、主题/导航、通用消息与安全存储；
  2. `admin-realtime.js`：WebSocket 业务事件分派、活动页面重同步、状态/遥测事件协调（复用现有 transport/RPC，不重复实现）；
  3. `admin-agents.js`：设备列表快照、授权凭据、设备详情、设备来源地址池、主机隔离、内核更新、设备代理模式；
  4. `admin-proxies.js`：代理 CRUD、筛选/选择、批量绑定/删除、导入入口（复用现有 proxy-import 模块）；
  5. `admin-config.js`：节点独立 YAML、快捷设置、保存/Apply/重试同步；
  6. `admin-templates.js`：Mihomo 模板、版本、批量应用/恢复与 Master DNS 策略；
  7. `admin-system.js`：日志、数据库备份/恢复。
- Vue 组件的唯一状态所有者仍应是根应用 setup 或显式创建的 domain controller；模块通过 `createXxx(deps)` 工厂接收明确依赖并返回状态/方法，不允许新模块直接读写未声明的 window 全局变量，也不允许多个模块各自复制 token、API、loading 或选中项状态。
- 保留 `app.js` 作为轻量应用组合入口：创建共享依赖、实例化各 domain 模块、注册生命周期/导航，并将公开绑定交给模板；避免将整个 setup 再包装成一个同样庞大的单体工厂。

#### 实施顺序与保护条件
- 第一阶段先抽离无 Vue 状态或纯计算/解析逻辑，并把测试从正则提取迁移为直接加载模块；第二阶段抽离代理与模板等页面域；第三阶段抽离 Agent 业务域；最后拆分实时事件协调与认证/应用核心。
- 每阶段都要检查 index.html defer 顺序、模块工厂依赖图无环、同一状态只有一个所有者、事件监听和 timer 在卸载/登出时成对清理。
- 建立 app.js 公开模板绑定清单、API 路径清单、WebSocket 消息类型清单、导航/页面初始化矩阵；迁移前后逐项比对，避免漏掉模板引用或页面初始化。
- 保留并扩展当前 loader 并发、陈旧响应 fencing、WS 重连/断开、ticket 过期、实时状态重同步、页面切换懒加载、认证失效登出和四主题/七视口浏览器验收。
- 本批仅完成审计和方案入帐，没有修改生产 JS/HTML，也没有宣称 app.js 已拆分或性能已提升。

#### 相关导航顺序确认
- 当前唯一导航数据源与用户最新要求一致：系统概览 → 节点设备管理 → 代理管理 → 配置管理 → Mihomo 模板 → 系统运维；本批不改导航顺序。

#### 验收边界
- 后续模块化必须留在现有 PR #691 和 `dev` 分支，先完成依赖图与批次方案，再分批实施并更新台帐。
- 只有在最新提交 SHA 上完成对应单元/契约测试、Admin Browser Acceptance 和完整 PR CI 后，才可报告通过；旧 SHA 的 CI 不得复用。
- PR #691 继续 Draft/Open；不合并、不部署、不发布、不操作真实 Agent。


### 批次 80 补充执行约束 — app.js 后续模块化优化
- 用户已确认：后续代码优化必须以本批 app.js 模块化审计方案为执行基准，不得只停留在建议或重新设计方案。
- 执行时按依赖顺序推进：依赖/纯逻辑与测试基础 → 代理、模板、配置、系统运维域 → Agent 设备域 → 实时事件协调 → 核心入口收敛。
- 每一批均需先核对当前 HEAD 与依赖图，按明确的 createXxx(deps) 工厂和单一状态所有者迁移；同步更新 index.html 脚本加载顺序及模块测试，不做机械搬迁。
- 不得改变现有业务语义、API/WS 契约、页面懒加载、认证与 fail-closed 行为；不得引入循环依赖、重复状态源、重复监听或未清理 timer。
- 按用户已确认的统一批量工作方式连续推进，完成对应代码、台帐、测试和 CI 后集中汇报；遇到真实阻塞才暂停。所有工作仅限 Tony855/S5M-Master 现有 PR #691 / dev 工作流，不另开 PR，不合并、不部署、不发布、不操作真实 Agent。


### 批次 81 — app.js 第一阶段纯逻辑模块抽离（2026-12-28）

#### 当前 HEAD 审计与依赖边界
- 本批基线 HEAD：`5e5f851623cca5cbacae356375dcfa5161bc8cc7`；PR #691 仍为 Draft/Open，工作分支为 `dev`。
- `server/web/app.js` 为 2,610 行、约 130 KB；当前静态脚本顺序为 Vue、Element Plus、图标、telemetry、proxy-import、agent-snapshot、WS-RPC、WS-transport、app.js。
- 已确认以下四个函数不读取 Vue refs、DOM、网络、token 或页面闭包状态：`normalizeMihomoVersion`、`fmtBytes`、`fmtSpeed`、`buildMachineProxyCounts`。它们是当前可独立测试的纯逻辑边界。
- `buildMachineProxyCounts` 的语义是：对每个代理记录内部的 machine_codes 去重后计数；同一设备可被不同代理分别计数；返回无原型字典以避免特殊键污染。格式化函数必须保持现有单位、精度、前缀归一化及负速率钳制行为。
- 当前 `admin-loader-concurrency.test.js` 的正则提取仍覆盖尚未迁移的页面 loader；本批不移动这些 loader，因此不改动其测试目标。新增模块测试直接加载模块公开工厂，不通过正则提取 app.js 代码。
- HTML 采用 defer 脚本，无 bundler；新模块必须在 app.js 之前加载。CI 的 server-ci 与 installer-validation 都有显式 JS syntax/test 列表，必须同步更新，避免新增文件未进入验证门禁。

#### 本批实施方案
1. 新增 `server/web/admin-core.js`，使用独立 `S5MAdminCore.createCore()` 工厂导出上述四个纯函数；模块不读取未声明全局依赖，不创建 Vue 状态，不持有业务状态。
2. `app.js` 在创建 Vue 应用前实例化 core，在 setup 中显式解构使用；删除原地重复实现，保留模板公开绑定名称与全部调用点。
3. 在 `index.html` 中将 `admin-core.js` 放在 `app.js` 前，其他脚本顺序不变。
4. 新增 `scripts/tests/admin-core.test.js`，直接加载模块并覆盖版本前缀、字节/速率边界、负值、空值、代理设备码去重与跨代理计数。
5. 将模块语法检查和测试分别纳入 server-ci、installer-validation；把新增源码与测试加入 installer-validation paths 过滤。
6. 以当前 HEAD 为父提交，采用 expected_sha 更新 dev；随后对新 HEAD 运行本地可执行检查及完整 PR 8 项 CI，CI 未全部完成前不标记通过。

#### 本批保护条件
- 不迁移任何 API、WS、Vue ref、页面 loader 或事件监听；不改变 API/WS 契约、格式化文案、模板绑定或导航。
- 不新增 bundler、ES module 或运行时依赖；不改变无 bundler 的全局脚本架构。
- 后续代理/模板/Agent 模块仍按批次 80 顺序逐步推进；本批不以“减少行数”为理由机械移动函数。
- PR #691 保持 Draft/Open；不合并、不部署、不发布、不操作真实 Agent。


#### 批次 81 实施记录（源码拆分第一批）
- 已新增 `server/web/admin-core.js`，以 `S5MAdminCore.createCore()` 导出四个无 Vue/DOM/API 依赖的纯函数：Mihomo 版本规范化、字节格式化、速率格式化、代理设备绑定计数。
- `app.js` 已改为显式实例化 core 并从工厂结果解构函数；原四处本地实现已移除，模板暴露名及调用点不变。
- `index.html` 在 app.js 前加载 admin-core.js；现有五个模块与 Vue/Element Plus 的顺序未调整。
- 新增直接加载模块的 `admin-core.test.js`，覆盖版本前缀、单位边界、负值/无效数值、代理内去重、跨代理累计和特殊对象键。
- server-ci 与 installer-validation 已纳入新模块语法检查及测试；installer-validation paths 过滤已纳入新增源码和测试。
- 本记录写入时：源码已完成静态替换检查；Node 本地执行与新 HEAD CI 尚待验证，不提前标记通过。


### 批次 82 — 节点 YAML 快捷设置纯解析逻辑抽离审计与方案（2026-12-28）

#### 当前代码审计
- 本批基线 HEAD：`c245eeb6f77e63075dbd9f2ad303b23fdc425372`。
- `app.js` 第 2249–2337 行包含 9 个 YAML 结构/标量 helper：`yamlIndent`、`yamlSectionBounds`、`assertUniqueYamlSections`、`yamlChildIndent`、`findYamlChild`、`setYamlScalar`、`readYamlScalar`、`readYamlRootScalar`、`setYamlRootScalar`。
- 这 9 个函数只接收字符串/数组/键名/值，不读取 Vue ref、API、DOM、存储或页面闭包状态，属于可独立测试的纯解析与文本变换逻辑；调用者 `syncConfigQuickSettingsFromYaml`、`applyConfigQuickSettings` 仍需要 Vue 状态与提示函数，暂时留在 app.js。
- 轻量编辑器只处理指定顶层区块及简单 scalar，不是通用 YAML parser；注释、缩进、重复顶层区块报错和 IPv6 fake-ip-range6 条件逻辑必须保持原样，不得替换成通用解析库或扩大可编辑 YAML 语法。
- `config-yaml-quick-settings.test.js` 当前检查应用层仍使用 helper 的语义，但尚未直接覆盖 helper 的文本变换边界；模块化时应保留现有应用层合同并增加直接模块测试。
- `index.html` 使用 defer 全局脚本；server-ci 与 installer-validation 对 JS 文件/测试有显式命令和路径过滤，必须同步纳入新模块。

#### 本批方案
1. 新增 `server/web/admin-config.js`，通过 `S5MAdminConfig.createConfig()` 暴露上述 9 个纯函数；不创建 Vue 状态，不处理网络/API，不接管页面配置状态。
2. app.js 在 setup 中显式解构 config helper；删除原地重复实现；保持 `syncConfigQuickSettingsFromYaml` 和 `applyConfigQuickSettings` 的逻辑与模板绑定不变。
3. index.html 在 app.js 前加载 admin-config.js；脚本顺序为 core/config 与其他依赖模块在 app.js 之前，不引入 ES module 或 bundler。
4. 扩展 `config-yaml-quick-settings.test.js`，直接加载 admin-config.js 并测试 section/root scalar 的读取、更新、插入、注释保留、缩进、缺失区块与重复区块拒绝；保留现有 Master DNS 与页面应用层断言。
5. server-ci、installer-validation 的语法检查、测试命令和 installer-validation paths 均纳入 admin-config.js。
6. 对修改后的 app.js、admin-config.js、HTML 和 YAML helper 测试进行本地 Node 校验；新 HEAD 自动触发完整 8 项 PR CI，最终只认最新 HEAD 的完整结果。

#### 保护条件
- 不修改 YAML 业务语义、DNS/TUN/IPv6 快捷设置、fake-ip-range6 值、错误提示、API/WS、保存/Apply 流程或 Master DNS 策略。
- 不把轻量 helper 宣称为通用 YAML parser；复杂/嵌套集合继续按现有保护边界处理。
- 本批只抽离纯解析/文本变换逻辑，不移动 config refs、watch、API loader 或保存/Apply handlers。
- PR #691 保持 Draft/Open；不合并、不部署、不发布、不操作真实 Agent。


#### 批次 82 实施记录（节点 YAML 纯逻辑拆分）
- 已新增 `server/web/admin-config.js`，以 `S5MAdminConfig.createConfig()` 导出 9 个纯 YAML 文本 helper；模块明确限定为现有轻量编辑器使用的结构/标量操作，不是通用 YAML parser。
- `app.js` 显式实例化 config 工厂并解构 helper，原有 quick-settings 状态同步和 YAML 应用逻辑仍在 setup 中；未移动 refs、watch、API、保存/Apply handlers。
- `index.html` 在 app.js 前加载 admin-config.js；原脚本其余顺序不变。
- `config-yaml-quick-settings.test.js` 保留原 Master DNS/页面合同，新增直接加载模块的文本变换测试，覆盖缩进、读取/更新、注释保留、缺失子项/区块插入和重复区块拒绝。
- server-ci 与 installer-validation 已纳入模块语法检查和测试；installer-validation paths 已纳入新模块与对应测试。
- 本记录写入时本地 Node 校验与新 HEAD CI 尚待执行，不提前标记通过。


### 批次 83 — Admin Core 存储与认证 API 客户端边界审计/方案（2026-12-28）

#### 当前审计
- 本批基线 HEAD：`f489f58bce7f5ecfa309ec0327f64d0e6835dab6`。
- app.js 仍在 setup 内定义 `safeStorage`（12 处使用）、`authHeaders`（4 处使用）和 `api(path, opts)`；它们分别负责受限浏览器存储容错、Bearer header 生成、统一 fetch 与 401 logout。
- `safeStorage` 不依赖 Vue，只依赖一个可注入的 window/storage owner；可移入 core 模块。
- `authHeaders` 由备份下载、订阅 token 操作和 API helper 共享；`api` 在 401 时必须执行原 logout 并抛出“登录已失效”，不能吞掉错误或返回未授权响应。
- API helper 当前会原位更新传入 opts.headers，默认 Authorization 可被调用者传入的同名 header 覆盖；迁移必须保留该行为、fetch 错误传播和原始 Response 返回值。
- app.js 有直接 fetch 的登录、密码更新、备份下载、订阅 token 操作；这些请求语义并不完全相同。本批只抽离共用 authHeaders 与通用 api helper，不把它们全部强制改为同一个 API 路径，以免改变 401 文案或响应处理。
- `admin-page-response-contracts.test.js` 当前用静态断言要求 `async function api(path, opts)` 留在 app.js；抽离时必须把该合同迁移为检查 admin-core 模块及其 app 注入关系，不能简单删除断言。

#### 实施方案
1. 扩展 `admin-core.js` 的 `createCore({ windowRef })` 工厂：安全存储通过注入的 windowRef 访问；新增 `createApiClient({ getToken, onUnauthorized, fetchImpl })`，返回 `authHeaders` 与 `api`。
2. app.js 继续创建唯一 core 实例，使用 `window` 作为 windowRef；从 core 取得 safeStorage；token ref 创建后注入 getter、原 logout callback 与 window.fetch adapter 创建 API client。
3. 移除 app.js 内联 safeStorage/authHeaders/api 实现，保留主题、登录、logout、各页面业务调用者及直接 fetch 的特殊流程。
4. 扩展 admin-core.test.js：测试 localStorage 正常读写/删除、访问被禁用时的安全回退、Bearer header 与自定义 header、普通响应返回、401 logout+拒绝、fetch rejection 传播。
5. 更新 admin-page-response-contracts.test.js：改为验证 API client 在 core 模块、app 注入 token/logout/fetch 的明确边界；继续验证页面所有 REST 调用使用该 authenticated api helper。
6. 运行 core、页面合同、相关 Node 测试和全量 PR workflow；仅以最终最新 HEAD 的完整 8 项 CI 结果作为最终验收。

#### 保护条件
- 保持 401 必须 logout 并拒绝、Authorization header 覆盖顺序、opts.headers 原位合并、fetch rejection 传播和 Response 原样返回。
- 不改登录/首次改密/普通改密/备份下载/订阅 token 的独立请求语义，不改密码策略与持久化 key。
- 不重复创建 token 状态；API client 只通过 getToken 读取根 setup 的唯一 token ref。
- 不允许模块自行注册事件或 timer；core 仍为无生命周期副作用的依赖工厂。
- PR #691 保持 Draft/Open；不合并、不部署、不发布、不操作真实 Agent。


#### 批次 83 实施记录（Admin Core 存储与认证 API）
- 已将 safeStorage 移入 admin-core 工厂，并通过 `windowRef` 注入；浏览器禁用/阻止 localStorage 时仍返回空值、写入失败标记或安全忽略删除。
- 新增 `createApiClient({ getToken, onUnauthorized, fetchImpl })`，集中提供 authHeaders 与 api；app.js 注入唯一 token ref、原 logout callback 和 window.fetch adapter。
- app.js 内联 safeStorage、authHeaders、api 实现已移除；备份下载和订阅 token 的特殊直接 fetch 流程继续使用共享 authHeaders，登录/密码更新等独立流程未被合并。
- admin-core.test.js 已扩展存储可用/不可用、header 合并顺序、opts.headers 原位更新、200 Response 原样返回、401 logout+拒绝、fetch rejection 传播测试。
- admin-page-response-contracts.test.js 已将原来要求 app.js 内存在 api 函数的静态断言迁移为 core 所有权与 app 依赖注入合同。
- 本记录写入时 Node 执行与新 HEAD 完整 CI 尚待验证，不提前标记通过。


### 批次 84 — 代理管理域独立模块化审计与方案（2026-12-28）

#### 当前状态与边界审计
- 本批基线 HEAD：c410717f1c202ef77dd823a1d9670e816a8a5a50。
- 代理管理状态/逻辑仍散布在 app.js：代理列表/加载状态、分组筛选、编辑表单、批量选择、批量授权/删除、导入表单和文件处理；代理 CRUD/导入函数与多组 ref/reactive/computed 混合在根 setup。
- 当前明确的代理域函数：loadProxies、openCreateProxy、openEditProxy、saveProxy、onProxySelectionChange、syncDesktopProxySelection、toggleSelectAllFilteredProxies、toggleMobileProxySelection、bulkDeleteProxies、bulkBindProxies、deleteProxy、handleFileUpload、importProxies。
- 当前代理域状态：proxies/loadingProxies/proxyLoadError/proxyReloadQueued、proxyDialog/proxyForm/savingProxy、导入状态、已选代理 ID、桌面表格 ref、批量授权目标与 busy 状态、activeGroup；筛选/选择/可授权设备集合由 computed 派生。
- machineProxyModes、设备模式读取/保存、Agent 设备状态/授权与来源路由不属于代理 CRUD 域，仍留在 Agent 域；agentEntryByCode、设备标签文案与设备详情仍由 app/Agent 域持有。
- 代理管理模块需要复用现有 admin-core authenticated API client、Browser WebSocket RPC、Element Plus confirm、admin-proxy-import JSON parser；不得重复实现认证、API、WS、JSON parser。
- 代理页面桌面表格与移动卡片共享 selectedProxyIds canonical state；切换视口时 watch 必须继续同步 Element Plus table selection。过滤分组下的选择、加载失败时禁用写操作、代理删除可能先提交再返回同步失败、批量导入结果未知提示等语义必须原样保留。
- 已发现受影响测试：proxy-management-state.test.js 目前从 app.js 正则提取 loadProxies；admin-page-response-contracts.test.js 断言 filteredProxies/selectedProxyIdSet；proxy-import-parser.test.js 断言上传入口委托 JSON parser；dashboard-telemetry-freshness.test.js 只检查页面/重连分支仍调用 loadProxies（调用点留在 app.js，不应迁移）。

#### 本批实施方案
1. 新增 server/web/admin-proxies.js，使用 S5MAdminProxies.createProxies(deps) 工厂接收 Vue primitives、api、sendBrowserWSControl、showMsg、parseErr、ElementPlus、windowRef、agentEntries、isCompactViewport 与 console；由模块单一持有代理域 refs/computed/watch 和上述操作函数。
2. app.js 在 setup 中实例化代理模块，显式注入共享 API/WS/提示依赖及唯一 Agent 数据引用；从模块返回值解构模板绑定，不复制 token/API/代理列表/选择状态。
3. 将 app.js 中代理状态、分组筛选、代理列表加载/CRUD/批量操作/导入 UI handler 移出；保留页面导航、页面/WS 重连的 loadProxies() 调用、设备标签 helper、Agent 模式状态和设备详情逻辑。
4. machineProxyCounts 与设备页面的代理计数仍可在 app.js 基于模块返回的 proxies 计算；openProxiesForMachine 保留 app.js 作为跨页协调器，设置模块的 activeGroup 后切换页面。
5. 更新 index.html defer 顺序：admin-proxy-import 与 admin-core/admin-config 依赖先加载，admin-proxies 在 app.js 前加载。
6. 重写 proxy-management-state.test.js：直接加载模块公开 factory，使用 deferred promises 覆盖并发刷新合并、malformed response 保留现有列表/错误、选中 ID 清理、桌面选择同步；保留页面按钮禁用和分组授权静态合同。
7. 更新 admin-page-response-contracts.test.js 与 proxy-import-parser.test.js，让断言指向 admin-proxies 模块实际所有权；保留 dashboard-telemetry-freshness.test.js 对 app.js 页面/重连调用入口的检查。
8. server-ci 与 installer-validation 同步新增模块语法检查/测试，installer-validation paths 纳入新增文件；对最新 HEAD 运行模块测试、页面合同、浏览器验收和完整 8 项 PR CI。

#### 不变业务契约
- 代理列表仍通过 Browser WebSocket proxies.list.get 获取；新增/编辑/删除仍使用现有 WS RPC 及 payload；批量删除/绑定/导入仍使用既有 REST 路径与 JSON body。
- 保留 proxyReloadQueued 单飞+一次 follow-up、返回数据 shape 校验、成功刷新时清除已不存在的选中 ID、桌面 table 与移动 card selection 同步。
- 保留分组 ALL/UNBOUND/单设备过滤；删除分组最后一个代理后回到 ALL。
- 保留批量写入在 proxyLoadError 时 fail-closed；批量授权仍要求至少一个已授权 Agent；不改变单个编辑中空凭据不覆盖既有 JSON credential 的语义。
- 保留删除后端已提交但节点同步失败时的提示与重新加载行为；保留导入的 TypeError 未知结果提示和重复项去重语义。
- 不把 Agent 代理模式或 N:M 授权数据模型迁移到此模块；不改变后端 API/WS 契约、页面文案、布局或导航。
- PR #691 保持 Draft/Open；不合并、不部署、不发布、不操作真实 Agent。


#### 批次 84 实施记录（代理管理域拆分）
- 已新增 server/web/admin-proxies.js，使用 S5MAdminProxies.createProxies(deps) 工厂，集中代理列表、加载队列、分组筛选、编辑表单、桌面/移动选择、批量操作和导入 UI 状态/handler。
- app.js 仅注入共享 api、WS RPC、消息提示、parseErr、Element Plus、window、Agent 列表与视口状态；保留导航/页面初始化/WS 重连调用点和跨页打开设备代理分组的协调函数。
- index.html 已在 app.js 前加载 admin-proxies.js；原 admin-proxy-import.js parser 仍由模块复用，不重复实现 JSON 转换。
- proxy-management-state.test.js 已改为直接加载模块 factory 并使用 deferred promises 测试刷新单飞/排队、无效响应保留旧快照、选中 ID 清理、分组回退、桌面/移动选择同步；保留 UI fail-closed 合同。
- admin-page-response-contracts.test.js 与 proxy-import-parser.test.js 的模块所有权断言已迁移至 admin-proxies.js；dashboard 页面/重连中的 loadProxies 调用仍留在 app.js。
- server-ci 与 installer-validation 已纳入模块语法检查/代理管理测试；installer-validation paths 已纳入新模块和测试。
- 本记录写入时 Node 执行与新 HEAD 完整 CI 尚待验证，不提前标记通过。


### CI 修复记录 — 深色主题次级文字 token 合同同步（2026-12-28）
- 最新 Installer Validation 在 admin-ui-style-contract.test.py 第 342 行失败：测试仍要求深色主题 --theme-sub:#9aa9bd，而 dev 当前 admin-theme.css 已使用 --theme-sub:#c0ccdd。
- 已核对深色 surface #1b2535 上的 WCAG 对比度：旧值约 6.45:1，新值约 9.48:1；现有 CSS 的新值对比度更高。本修复只更新过期测试期望值，不回退 CSS、不降低可读性，也不改变主题视觉实现。


### 批次 85 — 节点配置页面域模块化审计与方案（2026-12-28）

#### 当前审计
- 本批基线 HEAD：e4a1fb515cf4d997b3edad01c4af1c087dc63a07。
- 节点 YAML 页面仍在 app.js 中持有 selectedConfigNode、configYaml、savedConfigYaml、candidateConfigSHA256、configLoading/configLoadError、TUN/DNS/IPv6 快捷开关、saving/applying/retrying 状态和 nodeConfigLoadGeneration。
- 同一配置域函数包括 syncConfigQuickSettingsFromYaml、applyConfigQuickSettings、loadNodeConfig、saveNodeConfig、applyNodeConfig、retryNodeConfigSync；全部属于节点 YAML 读取/草稿保存/显式 Apply/同步重试流程。
- 所有读写目前通过 sendBrowserWSControl，依赖 admin-config.js 的轻量 YAML helper；不需要重复 API client、token、storage、WS transport 或 JSON/YAML parser。
- selectedConfigNode 由设备详情/跨页跳转选择，Agent 删除流程会清理 selectedConfigNode/configYaml；因此模块必须返回唯一状态引用供根 app 协调，不可在 app 与模块各自创建副本。
- selectedConfigNode watcher 会清空草稿/候选摘要并触发 loadNodeConfig；loadNodeConfig 使用 generation 与当前机器码双重 fencing，防止切换节点后旧响应覆盖新节点；保存操作又校验回读内容、编辑器是否变化、needs_review 和 candidate SHA-256。
- Apply 仅在 YAML 与 savedConfigYaml 完全一致时允许；保存与 Apply 是两个独立动作，不能自动 Apply。409 过期候选必须清空保存标记与摘要。retryNodeConfigSync 也必须保留独立忙状态与错误处理。
- 现有 config-yaml-quick-settings.test.js 仍从 app.js 提取 applyConfigQuickSettings；模块化时必须改为直接加载 admin-node-config 工厂，并保留 Master DNS 设置仍位于 Mihomo 模板页的静态合同。

#### 本批实施方案
1. 新增 server/web/admin-node-config.js，使用 S5MAdminNodeConfig.createNodeConfig(deps) 接收 ref、watch、sendBrowserWSControl、showMsg 和 admin-config.js helper；模块持有节点 YAML 页面状态、watcher、快捷设置与读取/保存/Apply/重试 handlers。
2. app.js 在 setup 中创建该模块并解构唯一状态/handlers；openNodeConfigForMachine 与 Agent 删除时清理选中节点仍由 app.js 做跨域协调。
3. 从 app.js 删除节点配置状态、selectedConfigNode watcher 和上述六个配置 handler；不移动 Agent 详情 config status cache、来源路由或 Master DNS settings。
4. index.html 在 admin-config.js 后、app.js 前加载 admin-node-config.js。
5. 新增 admin-node-config.test.js，直接加载工厂并覆盖节点切换 generation fencing、quick settings YAML 变换、读取失败清空/提示、保存回读校验、409 stale candidate fail-closed、Apply 未保存拦截及显式重试状态。
6. 更新 config-yaml-quick-settings.test.js：原 applyConfigQuickSettings 正则断言迁移至 admin-node-config.js；保留 Master DNS 不属于 per-node quick settings 的既有合同。
7. server-ci 与 installer-validation 纳入新模块语法检查、测试及路径过滤；以最终最新 HEAD 运行 Node 合同测试、浏览器验收和完整 PR CI。

#### 保护条件
- 不改变 node.config.get/save/apply 与 nodes.config-sync.retry WebSocket 消息类型、字段、顺序、响应校验或提示文案。
- 保留 generation fencing、selected machine code 双校验、保存后回读 YAML、编辑期间内容变化提示、needs_review 处理和 SHA-256 校验。
- 保留 IPv6 默认 true、TUN/DNS quick settings、fake-ip-range6 写入/移除条件及轻量 YAML helper 的重复区块拒绝。
- Apply 必须仍要求 YAML 已保存且与 savedConfigYaml 完全一致；不得把保存动作自动升级为 Apply。
- PR #691 不合并、不部署、不发布、不操作真实 Agent。


#### 批次 85 实施记录（节点配置页面域拆分）
- 已新增 server/web/admin-node-config.js，使用 S5MAdminNodeConfig.createNodeConfig(deps) 接管节点 YAML 状态、选中节点 watcher、TUN/DNS/IPv6 快捷设置、候选读取、草稿保存、显式 Apply 与同步重试。
- app.js 通过共享 sendBrowserWSControl、showMsg 与 admin-config.js YAML helper 注入；Agent 删除清理与跨页选择仍使用模块返回的唯一 selectedConfigNode/configYaml 状态。
- app.js 原节点配置六个 handler 与状态块已移除；保留 Master DNS 策略、Agent 配置状态快照、来源路由和跨页协调函数。
- index.html 已在 admin-config.js 后、app.js 前加载 admin-node-config.js。
- 新增 admin-node-config.test.js，直接加载工厂并覆盖节点响应 generation fencing、快捷设置、IPv6 fake-ip-range6 删除、409 stale candidate fail-closed、未保存 YAML 禁止 Apply、显式 Apply 和同步重试。
- config-yaml-quick-settings.test.js 的快捷设置断言已迁移至新模块，Master DNS 设置仍由原应用层合同验证。
- server-ci 与 installer-validation 已纳入新模块语法检查和测试，installer-validation paths 已纳入新增源码/测试。
- 本记录写入时 Node 本地执行与新 HEAD 完整 CI 尚待验证，不提前标记通过。


### 批次 86 — Mihomo 模板/Master DNS 与系统运维域模块化审计方案（2026-12-28）

#### 当前审计
- 本批基线 HEAD：463a1283ca3c501208f089e5e67ffc045bd77c57。
- app.js 中 Mihomo 模板域包含模板 Profile 列表、选中模板、创建表单、未保存草稿保护、版本/节点快照、平台范围筛选、批量设备选择、模板验证/保存/发布/批量 Apply/回滚/历史版本删除等状态和 handler，约 280 行。
- Master DNS bootstrap/default resolver 设置已在模板页，使用 settings.get Browser WS 读取、/api/v1/settings REST PUT 保存；必须随模板页一起归属 admin-templates 模块，不能放回配置页。
- 模板加载具有 templateLoadPromise 单飞与 queued follow-up、generation fencing；同一模板有未保存草稿时 refresh 不得覆盖；模板 Profile/versions/nodes 响应必须 shape validate；平台范围根据 nodes REST runtime_platform 过滤。
- 发布流程必须先确认，再 validate、保存精确 draft、最后 publish；批量 Apply/节点回滚/历史版本删除均有明确确认，必须保留逐设备结果、当前版本禁止删除、设备仍绑定版本的后端错误原样展示。
- 系统运维域包含 system.logs.get 单飞+queued refresh、日志数据格式校验、数据库备份下载和数据库恢复确认/文件大小上限/重新登录；downloadBackup 与 restoreBackup 的特殊 401/文件/DOM 处理不能被简单合并成普通 api 调用。
- 受影响测试：admin-page-response-contracts.test.js 静态检查 system log loader 与模板 handlers；dashboard-telemetry-freshness.test.js 检查 app 的 page/open/reconnect 入口仍调用 loadSystemLogs/loadDnsSettings/loadMihomoTemplate；这些调用入口必须留在 app.js。

#### 实施方案
1. 新增 server/web/admin-templates.js，使用 S5MAdminTemplates.createTemplates(deps) 接收 ref/computed、api、sendBrowserWSControl、showMsg、ElementPlus；模块单一持有模板与 Master DNS 状态、generation、load locks、所有模板/DNS handlers。
2. 新增 server/web/admin-system.js，使用 S5MAdminSystem.createSystem(deps) 接收 ref、sendBrowserWSControl、api、authHeaders、logout、showMsg、ElementPlus、windowRef；模块持有 system logs 与 backup/restore 状态和 handlers。
3. app.js 在 setup 中实例化两个模块，显式注入现有共享服务并解构模板绑定；页面导航、onOpen、WS reconnect 的调用入口留在 app.js。
4. 从 app.js 移除模板/Master DNS/系统日志/备份恢复状态与 handler；不移动 kernel update、Host Isolation、Agent 设备管理、Agent 模式或主应用生命周期。
5. index.html 在 app.js 前加载 admin-templates.js 与 admin-system.js。
6. 新增 admin-templates.test.js 覆盖 template load 单飞/排队、draft preservation、platform filtering、REST response shape、validate-save-publish 顺序、batch apply/rollback confirmation、current-version delete guard、Master DNS settings read/write。
7. 新增 admin-system.test.js 覆盖 system log single-flight/queued refresh/malformed response、backup fetch/401 handling、restore file size/confirmation/FormData/logout。
8. 更新 admin-page-response-contracts.test.js 将模板与日志代码所有权断言改为读取新模块；保留 app.js 导航、page route 和 reconnect 调用断言；CI path/syntax/test gates 同步新增模块和测试。
9. 对最新 HEAD 执行所有新增 Node 测试、页面合同、浏览器接受测试和完整 8 项 PR CI。

#### 保护条件
- 不改变 Mihomo template REST routes/payload、Master DNS settings.get/settings PUT 字段、节点模板回滚、批量 Apply、版本删除行为。
- 保留模板发布 validate -> draft save -> publish 顺序与用户确认；不自动将模板发布或草稿保存应用到 Agent。
- 保留 template load promise/generation、unsaved draft preservation、profile/version/node shape checks 和 platform filtering。
- 保留系统日志单飞刷新、数据库备份下载 401 logout、恢复 128 MiB 文件限制、确认、成功后 logout。
- 不移动页面导航、WebSocket reconnect page routing、kernel update、Host Isolation 或 Agent 域状态。
- PR #691 不合并、不部署、不发布、不操作真实 Agent。


#### 批次 86 实施记录（模板、Master DNS 与系统运维域拆分）
- 已新增 server/web/admin-templates.js，使用 S5MAdminTemplates.createTemplates(deps) 接管 Mihomo 模板 Profile/版本/节点快照、草稿、发布、批量 Apply、回滚、历史版本删除，以及模板页 Master DNS settings 读写。
- 已新增 server/web/admin-system.js，使用 S5MAdminSystem.createSystem(deps) 接管 system.logs.get 单飞刷新、数据库备份下载与数据库恢复确认/文件限制/重新登录。
- app.js 通过共享 api、authHeaders、logout、Browser WS、showMsg、Element Plus 与 windowRef 注入；页面导航、页面切换和 WS reconnect 的刷新调用点仍保留在 app.js。
- app.js 中模板、Master DNS、system logs、backup/restore 的状态和 handlers 已移除；kernel update、Host Isolation、Agent 与主应用生命周期保持原位。
- index.html 已在 app.js 前加载 admin-templates.js 与 admin-system.js。
- 新增 admin-templates.test.js 覆盖模板加载单飞/排队、草稿保护、平台过滤、发布 validate→draft→publish 顺序、批量 Apply、回滚、当前版本删除保护和 Master DNS 设置。
- 新增 admin-system.test.js 覆盖 system log 排队刷新/异常响应保留、备份下载/401 logout、恢复文件大小限制/确认/FormData/logout。
- admin-page-response-contracts.test.js 的模块所有权断言已迁移至模板/系统模块；导航、PAGES 和 reconnect 入口仍检查 app.js。
- server-ci 与 installer-validation 已纳入新模块语法检查、测试与 installer paths；本记录写入时新 HEAD CI 尚待执行，不提前标记通过。


#### 批次 86 实施记录（模板、Master DNS 与系统运维域拆分）
- 已新增 server/web/admin-templates.js，使用 S5MAdminTemplates.createTemplates(deps) 接管 Mihomo 模板 Profile/版本/节点快照、草稿、发布、批量 Apply、回滚、历史版本删除，以及模板页 Master DNS settings 读写。
- 已新增 server/web/admin-system.js，使用 S5MAdminSystem.createSystem(deps) 接管 system.logs.get 单飞刷新、数据库备份下载与数据库恢复确认/文件限制/重新登录。
- app.js 通过共享 api、authHeaders、logout、Browser WS、showMsg、Element Plus 与 windowRef 注入；页面导航、页面切换和 WS reconnect 的刷新调用点仍保留在 app.js。
- app.js 中模板、Master DNS、system logs、backup/restore 的状态和 handlers 已移除；kernel update、Host Isolation、Agent 与主应用生命周期保持原位。
- index.html 已在 app.js 前加载 admin-templates.js 与 admin-system.js；app.js 当前为 1,579 行，相比批次 80 审计基线减少 1,031 行。
- 新增 admin-templates.test.js 覆盖模板加载单飞/排队、草稿保护、平台过滤、发布 validate→draft→publish 顺序、批量 Apply、回滚、当前版本删除保护和 Master DNS 设置。
- 新增 admin-system.test.js 覆盖 system log 排队刷新/异常响应保留、备份下载/401 logout、恢复文件大小限制/确认/FormData/logout。
- admin-page-response-contracts.test.js 的模块所有权断言已迁移至模板/系统模块；导航、PAGES 和 reconnect 入口仍检查 app.js。
- 已核对 server-ci 与 installer-validation 现有 gates 已包含模板/系统模块的语法检查和测试，installer-validation paths 也已包含对应源码/测试；本批不重复改动 workflow。
- 本记录写入时 Node 本地测试与最新 HEAD 完整 CI 尚待验证，不提前标记通过。


### 批次 87 — Agent 设备管理域独立模块化审计与方案（2026-12-28）

#### 当前审计
- 本批基线 HEAD：da9f4c766e9f686b495bdebec49d01b25055e86b。
- app.js 仍包含 Agent 设备列表/搜索/状态筛选/渐进渲染、设备选择、配置状态快照、来源 CIDR 地址池与代理分配预览/保存、代理模式读取/保存、Host Isolation 白名单/审计/重试、Mihomo 内核更新、Token 生成/撤销、设备备注、订阅 Token 轮换等完整设备管理域。
- Agent 状态还包括 agentEntries、加载/刷新状态、selectedAgentCode、agentConfigDetails、agentSourceRouting、sourceRoutingDrafts/previews、machineProxyModes、Host Isolation、kernel update、agentSessionHistory 与 subscriptionTokenBusy 等。
- loadAgentsData 依赖 AgentSnapshot.project、服务器时钟/heartbeat/telemetry normalizers，并使用 agentBindingRevision 与 agentStatusRevision 做并发旧快照保护；这些 revision 由 app 的 WebSocket 事件处理递增，故模块必须通过 getter 注入，不得复制 revision 状态。
- app 的实时事件合并函数 updateDashboardAgentStatus、expireStaleAgentEntries、overview snapshot merge 与 WebSocket event dispatch 属于 realtime 域，当前批次不迁移；它们继续使用 Agent 模块返回的唯一 agentEntries/session-history 引用。
- 代理管理模块依赖 agentEntries 生成已授权设备选项；必须先实例化 Agent 模块，再把唯一 agentEntries 引用注入 admin-proxies，不得另建 Agent 列表。
- deleteAgent 会清理 node-config 模块的 selectedConfigNode/configYaml；必须注入现有引用或清理 callback，不能直接依赖 app 全局或建立第二份配置状态。
- rotateAgentSubscriptionToken 使用独立 fetch、authHeaders、401 logout、URL 构造与 safeCopy；不得改成普通 API helper 而改变提示/复制流程。Host Isolation 空白名单拒绝、多个 IPv4/IPv6 地址解析、generation fencing、audit read、expected_generation 与禁用确认都必须保持。
- 受影响测试：admin-page-response-contracts.test.js 检查 Agent snapshot、Host Isolation、loadAgentsData、代理模式 loader；admin-instance-proxy-mode-feedback.test.js 通过正则从 app.js 提取 loadMachineProxyModes；dashboard-telemetry-freshness.test.js 检查 app.js 的页面/重连调用点与实时事件 revision（这些调用点和实时 revision 留在 app.js）。

#### 本批实施方案
1. 新增 server/web/admin-agents.js，使用 S5MAdminAgents.createAgents(deps) 工厂，接收 Vue primitives、api、Browser WS RPC、showMsg、Element Plus、windowRef、AgentSnapshot、server clock/heartbeat/telemetry helpers、page、revision getters、node-config refs 和 safeCopy callback。
2. Agent 模块单一持有 agentEntries、设备列表/筛选/选择、设备配置详情、session history、source routing/CIDR pools、machine proxy modes、Host Isolation、Mihomo kernel update、Token/remark/subscription token 状态及 handlers。
3. app.js 仅保留 realtime event/status/overview merge、revision counters、agentEntryIndex cache、导航与生命周期协调；createAgents 在 createNodeConfig 后实例化，createProxies 在 createAgents 后实例化。
4. 从 app.js 删除 Agent 状态、selectedAgent watcher、配置详情 loader、source routing handlers、loadAgentsData、代理模式/Host Isolation/kernel update/Token/remark/delete/subscription handlers；保留页面/重连的 loadAgentsData/loadAgentSourceRouting 调用点。
5. index.html 在 admin-node-config.js 后、admin-proxies.js 前加载 admin-agents.js。
6. 新增 admin-agents.test.js 覆盖 loadAgentsData revision fencing、Agent list snapshot shape、代理模式单飞/排队/失败 fail-closed、source routing generation、Host Isolation IPv4/IPv6 多行解析与空白拒绝、expected_generation、内核更新 SHA-256 校验、Token/撤销与配置状态清理。
7. 更新 admin-instance-proxy-mode-feedback.test.js 与 admin-page-response-contracts.test.js，让模块所有权断言直接读取 admin-agents.js；保留 dashboard-telemetry-freshness.test.js 对 app.js 实时 revision 与页面调用入口的检查。
8. server-ci/installer-validation 增加模块语法检查、Agent 测试和 installer path；执行所有 Agent 相关 Node 测试、页面合同、浏览器验收与完整 8 项 PR CI。

#### 保护条件
- 不改变 Agent API/WS message types、payload、revision fencing、设备状态文案、token 生成/撤销、订阅 token 401 logout、备注长度/确认文案。
- 保留 AgentSnapshot projection、heartbeat online/offline 计算、telemetry normalizers、Agent 列表静默刷新失败时保留旧数据。
- 保留来源 CIDR 按设备归属、代理选择/地址池分配预览与 revision 校验、保存后复读；不改变代理出口数据模型。
- 保留 Host Isolation 多行 IPv4/IPv6/CIDR 解析、重复项提示、无效行定位、空 allowlist 保持隔离关闭、enabled false 二次确认、audit 与 retry。
- 保留 machine proxy mode 仅允许 global/split/rule/return/game，加载失败时禁止保存；保留 Mihomo update 官方版本/SHA-256 双校验和确认。
- 不迁移实时 WS event dispatch/overview telemetry merge；不改页面布局、文案、API/WS 契约或引入新功能。
- PR #691 不合并、不部署、不发布、不操作真实 Agent。


#### 批次 87 实施记录（Agent 设备管理域拆分）
- 已新增 server/web/admin-agents.js，采用 S5MAdminAgents.createAgents(deps)，集中管理 Agent 列表、设备配置详情、session history、来源 CIDR 地址池/代理分配、机器代理模式、Host Isolation、Mihomo 内核更新、Token/备注/订阅 Token 等状态和 handlers。
- app.js 的 Agent 业务状态与 handler 已移出；app 仅保留实时 WS 事件分发、overview/telemetry 合并、revision counters、导航和生命周期协调。Agent 模块通过 getter 使用 app 的 agentBindingRevision/agentStatusRevision，未复制 revision 状态。
- 初始化顺序调整为 node-config -> agents -> proxies；代理模块复用 Agent 模块唯一 agentEntries，删除设备时通过注入的 node-config refs 清理当前设备配置。
- admin-agents.js 使用显式依赖注入，fetch/URL/confirm/console 等浏览器依赖通过 windowRef/consoleRef 提供；Browser WS RPC transport 与 stopBrowserEvents 仍由 app 管理。
- index.html 已在 admin-node-config.js 后、admin-proxies.js 前加载 admin-agents.js。
- 新增 admin-agents.test.js 覆盖 Agent list revision fencing、Host Isolation 多 IPv4/IPv6 地址与重复/无效项、空白名单 fail-closed、expected_generation、来源路由、代理模式读取失败禁止保存、Mihomo SHA-256 校验、Token 生成与设备删除配置清理。
- admin-instance-proxy-mode-feedback.test.js 与 admin-page-response-contracts.test.js 已将 Agent handler 所有权断言切换到 admin-agents.js；dashboard-telemetry-freshness.test.js 的页面调用点与实时 revision 断言仍保留在 app.js。
- server-ci/installer-validation 已增加 Agent 模块语法检查和测试；installer-validation paths 已包含新模块和测试。
- 本记录写入时 Agent 模块测试与完整 CI 尚待验证，不提前标记通过。


#### 批次 88 实施记录（WebSocket 实时业务协调层拆分）
- 新增 server/web/admin-realtime.js，使用 S5MAdminRealtime.createRealtime(deps) 独立管理 WebSocket 业务事件分发、request.result RPC 回传、绑定/心跳/遥测/命令事件合并、Overview 状态更新、陈旧心跳过期、重连页面数据同步和实时 revision 版本。
- app.js 不再承载 onMessage/onOpen/onClose、Agent/Overview 实时事件合并、telemetry sequence/throttle map、stale heartbeat timer 与 overview remote-node 索引；保留 WebSocket transport/RPC 连接建立、ticket 获取、socket attach、页面导航和 Overview snapshot loader。
- agentBindingRevision 与 agentStatusRevision 由实时模块单一持有；Agent 模块通过 getter 注入读取 revision，Overview loader 通过 getter 做旧快照 fencing，避免状态复制。
- 实时模块依赖显式注入唯一 agentEntries、overview、selectedAgentCode、Agent handlers、页面加载函数、时钟/telemetry helpers 与 browserWSRPC；不重复创建 Agent/Overview 状态，不更改 API/WS 消息类型和 payload。
- index.html 在 admin-system.js 后、app.js 前加载 admin-realtime.js；server-ci/installer-validation 增加实时模块语法检查和独立回归测试。
- dashboard-telemetry-freshness 与 admin-page-response-contracts 测试改为按模块职责读取实时协调代码；admin-node-config.test.js 的局部变量由 module 改名，避免 Node 22/24 CommonJS wrapper 标识符冲突导致文件被重新识别为 ESM。
- Browser acceptance 修正颜色断言：将 CSS token 先通过浏览器 computed style 规范化后比较；代理模式下拉测试仅定位当前可见 popper，避免被历史隐藏的 teleported popper 节点误命中。真实可见性/选项数量/行高仍保持严格验收。
- 本批源码、测试与 workflow 更新后必须在新 HEAD 重新执行相关 Node tests、Chromium browser acceptance 与完整 PR workflows；未完成前不标记通过。


#### 批次 89 实施记录（Overview 与 app core 收敛）
- 将 monitor.overview.get 单飞刷新、旧快照 revision fencing、错误状态和排队后续刷新迁入 admin-realtime.js；实时模块现在统一拥有 Browser WS 业务事件、Overview 快照加载、重连页面同步、Agent 状态/遥测/命令合并与陈旧心跳计时器。
- admin-core.js 新增 createSessionState/createSessionActions/createNavigation：统一创建 token、用户名、登录输入、首次改密标记和密码对话框状态；统一处理登录、IME Enter 防误提交、首次登录改密、普通密码 WebSocket 修改、登出和 401 清理；统一创建页面导航状态、页面标题、四主题状态及持久化。
- app.js 只负责组合 admin-core 与各业务模块、注入依赖、连接 Browser WS ticket/transport、页面切换/数据刷新编排、Vue 生命周期与最终模板绑定；不再直接持有 auth/session refs、login/password/logout handlers、theme watcher、Overview snapshot loader 或 WS 业务事件 dispatcher。
- app.js 当前 370 行，相比批次 80 的 2,610 行审计基线减少 2,240 行（约 85.8%）；保留的代码主要是组合根与页面绑定，不通过机械搬移拆分业务状态。
- admin-core.test.js 增加持久化 session 恢复、首次登录改密对话框、主题状态持久化、导航标题、IME Enter 防提交、登录成功后的页面/实时连接启动、密码修改后退出旧会话测试；admin-page-response-contracts.test.js 同步检查 app/core/realtime 的职责归属。
- 修正登录成功后 stale-status timer 的调用入口，改为通过 adminRealtime.startStaleStatusTimer 注入调用，避免原函数移出 app.js 后留下未定义引用。
- 本批不改变 REST API、Browser WS message type/payload、认证错误语义、首次登录改密策略、主题选项、导航顺序、页面加载行为或 Agent 状态 revision fencing。
- 已在工具隔离运行环境验证 admin-core、admin-agents、admin-node-config、admin-realtime 四组独立 Node 回归脚本通过；完整 server/installer/browser workflows 仍须在最终提交 HEAD 上执行并以 GitHub Actions 结果为准。


#### 批次 90 回归测试修正（跨 VM Realm 的对象比较）
- 最终 CI 首轮暴露 admin-realtime.test.js 在 Node VM 中对 JSON.parse 产生的跨 Realm 对象使用 deepStrictEqual，导致原型不同而误报；这不是业务事件处理失败。
- 将 request.result 测试改为逐字段断言 request_id/type/ok/data.accepted，仍验证 RPC 事件正确转交，不再依赖跨 Realm 对象原型相同。
- 修正后需在新提交重新运行 server-ci、installer-validation 与 Chromium acceptance；其他 admin-core、node-config、Agent、templates、system 测试在同一轮 installer 日志中均已先行通过。


#### 批次 91 架构收敛修正（消除 Agent/Realtime 工厂构造循环）
- 复核依赖图后发现 Agent 工厂曾通过闭包读取尚待创建的 adminRealtime revision getter，而实时工厂又注入 Agent handlers；虽无脚本导入循环，但形成延迟构造依赖环，不符合台帐中的无循环要求。
- 将 Agent binding/status revision 的唯一所有权收敛到 admin-core.createRevisionClock()；app 组合根创建单一 revision clock，并分别注入 Agent 模块 getter 与 realtime 模块 clock API。
- realtime 模块只调用 bump/get，不再声明自己的 revision counters；Agent 模块不再引用 adminRealtime；实时模块与 Agent 模块的依赖方向因此成为 app composition root 的两条单向注入边。
- 增加 revision clock 单调递增测试，并在 admin-page-response-contracts 中断言不存在 Agent -> adminRealtime 延迟构造引用。
- 新增回归需随新 HEAD 重跑；不改变 revision fencing 的原有语义和计数时机。


#### 批次 92 回归测试修正（代理计数 helper 归属已迁入 core）
- 最新 Installer Validation 已通过 admin-core、node-config、Agent、templates、system、realtime 等独立测试；dashboard telemetry 测试暴露一条遗留静态断言仍在 app+telemetry 拼接文本中查找 buildMachineProxyCounts，未切换到已承载该 helper 的 admin-core.js。
- 将代理计数 helper 的提取源改为 coreModuleSource，并按 admin-core 当前 `const buildMachineProxyCounts = items =>` 签名断言；代理数量单次遍历/去重行为测试保持不变。
- 这是测试模块归属更新，不改变代理计数生产逻辑；修正后需重新执行 server-ci、installer-validation 和浏览器验收。


#### 批次 93 回归测试修正（Master DNS 页面归属）
- 最新 Installer Validation 的 admin-core、node-config、Agent、templates、system、realtime、dashboard telemetry 等测试均已通过，随后 dashboard freshness 测试中的旧断言失败：它仍要求 system 页面重连时加载 Master DNS。
- 按已确认的页面归属（Master DNS 策略位于 Mihomo 模板页面），更新断言为 system 页面只刷新系统日志，templates 页面刷新模板和 DNS 设置；生产代码行为保持不变。
- 该修正仅同步回归测试与已实施的页面职责，不恢复 DNS 设置到系统运维页面。


#### 批次 94 测试语法清理（删除旧 system/DNS 断言残行）
- 批次 93 替换 dashboard reconnect 断言时，旧断言的第二行消息文本未随首行一并删除，造成重复孤立字符串并使测试文件语法错误。
- 已删除唯一残留的旧断言消息行；保留 system 页面仅刷新日志、templates 页面刷新模板与 Master DNS 的两组新断言。已对测试源码执行 JavaScript 语法解析。
- 该提交仅修复测试文件语法，不修改生产代码。


#### 批次 95 回归测试修正（Agent 模块浏览器依赖注入断言）
- dashboard freshness 与 realtime 测试现已通过；admin-page-response-contracts 随后暴露一条迁移后未更新的静态断言，仍期待 Agent 后台刷新失败分支直接调用 console.warn。
- admin-agents.js 已通过 consoleRef 显式注入控制台依赖，测试现改为断言 consoleRef.warn；Host Isolation confirm 等 windowRef 注入断言已保持正确。
- 该项为模块边界测试同步，不改 Agent 列表失败保留现有数据的生产行为。


#### 批次 96 回归测试修正（代理管理响应式状态归属）
- admin-page-response-contracts 在 Agent consoleRef 断言后续还覆盖代理管理响应式布局；其中 watch(isCompactViewport) 与 selectedProxyIdSet 已由 admin-proxies.js 持有，静态断言仍错误地从 app.js 查找。
- 将两项断言的读取源改为已有 proxyModuleSource，保留断点监听、移动端选择恢复和 Set 选中查询的行为验证；不修改生产逻辑。


#### 批次 97 回归测试重构（loader concurrency 直接测试模块 API）
- CI 显示 admin-page-response-contracts 已通过；随后 admin-loader-concurrency.test.js 仍从 app.js 正则提取 loadMachineProxyModes/loadAgentsData/loadMihomoTemplate/loadDnsSettings，违反模块拆分后直接加载模块 API 的测试策略。
- 重写 loader concurrency 测试：直接 vm 加载 admin-agents.js/admin-templates.js 并实例化 createAgents/createTemplates；验证代理模式批量请求合并、重复设备去重、排队状态和失败释放，以及 Master DNS 请求断线后 queued refresh 不丢失。
- Agent list revision fencing/coalescing 与 Mihomo template single-flight/draft preservation 已分别由 admin-agents.test.js 与 admin-templates.test.js 直接测试模块工厂，本文件不再重复通过 app.js 抽取函数体。


#### 批次 98 审计记录（Admin Browser Acceptance 工作流耗时与失败路径）

**审计基线**
- 分支 dev，代码 HEAD `0ff7616e89b9e3dcb3f96187c10c84e6662b0591`；工作流 `.github/workflows/admin-browser-acceptance.yml`，脚本 `scripts/tests/admin-browser-smoke.test.js`。
- PR run #443：`52329982742`（https://github.com/Tony855/S5M-Master/actions/runs/52329982742），head_sha 与审计 HEAD 一致；Job `161846437274`，约 15 分钟（15:50:12 至 16:05:13 UTC），结论 failure。
- 同一 HEAD 其他 7 项 PR workflows completed/success；Browser Acceptance 是本轮唯一失败项。

**已确认的耗时根因**
1. 测试矩阵为 7 个 viewport × 4 个 theme = 28 个组合，嵌套循环串行执行。
2. 每个组合创建独立 browser context、注册 API/WS mock、导航并等待应用 shell。
3. `.layout` 的 `waitFor({ state: 'visible' })` 使用 Playwright 默认 30 秒 timeout；本次 28 个组合均在此处超时，测试阶段约 14 分钟。共同启动条件已失败，后续组合重复等待，没有增加有效覆盖。
4. `page.goto(..., { waitUntil: 'networkidle' })` 在应用 shell 等待之前增加网络空闲门槛；需评估改为 DOMContentLoaded 后显式等待 app ready 与 WS connected。
5. workflow 每次执行 npm 安装 Playwright，再执行 `playwright install --with-deps chromium`；日志显示 apt 更新/安装并下载约 104 MiB Chromium/browser 资源。当前没有 npm/Playwright browser cache。
6. 脚本虽收集 pageerror/requestfailed，但 shell 等待失败时没有把诊断即时输出；当前日志不能证明 `.layout` 不出现的具体 JS 根因。失败 artifact 仅 2.6 KiB，未提供有效截图/性能指标。
7. 20 分钟 Job timeout 与 28×30 秒串行失败等待不匹配；一个共同启动故障即可消耗大部分时限。
8. 常规工作流是本地静态服务 + mock REST/WS；独立 real-login workflow 才连 staging。两者职责清晰，不应将真实登录凭据引入 PR smoke。

**当前不能下的结论**
- 不能仅凭日志断定 Vue/Element Plus 未加载、token fixture 失效或某模块抛错；必须补充 console/pageerror、关键资源 HTTP 状态、Vue mount/token state 与页面文本诊断。
- 不能将 mock Browser Acceptance 称为真实后端 E2E 或真实 Staging 性能。

**后续统一整改方案（先诊断再优化，不降低验收覆盖）**
1. 首个 viewport/theme 作为启动探针：记录 document ready、app root、Vue mount、token fixture、关键 JS/CSS 请求状态、console/pageerror、页面文本和 WS route 命中；应用 shell 未就绪时快速失败并输出诊断，不再运行其余 27 个等价失败组合。
2. 为导航、应用 shell、WebSocket ready、页面交互分别设置明确 timeout；区分启动失败与业务断言失败。
3. 评估 DOMContentLoaded 替代 networkidle，但保留应用 shell 与 WS connected 明确等待，不以跳过就绪条件换取速度。
4. 确认 fixtures 不跨组合污染后复用 browser；每个 viewport/theme 仍使用隔离 context/storage，保留 28 个组合与全部六页交互/布局断言。
5. 缓存 Playwright npm 包与浏览器目录，键包含 Ubuntu runner、Playwright 精确版本和浏览器 revision；缓存未命中才下载。评估 hosted image 系统依赖后避免每次无条件 apt 更新/升级，不得忽略真实缺失依赖。
6. 截图、失败诊断 JSON、performance metrics、HTTP server log 均纳入 artifact；启动探针失败也上传诊断。
7. 负向验证一个启动条件故障：只发生一次短时失败，输出具体资源/console 线索，不重复执行 27 轮；正常路径仍覆盖 28 组合和六页。
8. 本地/CI 分段计时正常与故障路径；提交后对最新 HEAD 执行完整 8 项 PR workflows。实测前不承诺具体秒数。

**保护条件**
- 不删减 7 个视口、4 个主题、6 个页面、页面交互、布局、主题 token、overflow、重复 ID、Agent 操作和 WS RPC 检查。
- 不降低断言、不以固定 sleep 代替 ready condition、不吞掉 pageerror/requestfailed。
- 不把 staging login 引入 PR 自动触发的 mock workflow；不请求或暴露真实 staging 密码。
- 不改产品 HTML/CSS/JS 业务行为，除非诊断证明存在实际缺陷并另行记录根因。
- 所有改动继续在 PR #691 / dev；保持 Draft/Open，不合并、不部署、不发布。

**验收状态**
- 当前完成工作流/脚本审计和方案记录；源码与 workflow 尚未修改。
- Browser Acceptance #443 failure，其他 7 项 success；不得将该 SHA 标记为完整 CI 全绿。


#### 批次 98 实施记录（Admin Browser Acceptance 快速失败、诊断与缓存）
- Playwright 浏览器目录固定为 `/tmp/s5m-playwright-browsers`，新增 actions/cache 缓存；缓存键绑定 Ubuntu 24.04、Playwright 1.56.1 与 Chromium 缓存版本。浏览器安装改为 `install chromium`，避免每次运行 `--with-deps` 触发 apt 更新/安装；缓存未命中仍正常下载浏览器。
- 页面导航由 `networkidle` 改为 `domcontentloaded`，保留显式应用 `.layout` 和 WebSocket connected 等待；导航超时 15 秒、应用 shell 超时 10 秒。
- 新增 console warning/error、HTTP 4xx/5xx、pageerror、requestfailed、app root/layout、页面文本、脚本/样式资源与 WS mock 命中诊断；启动失败输出 JSON 与截图 artifact。
- 首个 viewport/theme 在应用 shell 或 WS 初始化阶段失败时，立即停止其余 27 个等价组合；app shell 与 WS 就绪后，仍执行原有全部 28 组合及六页验收。
- 保留 7 视口、4 主题、6 页面、交互、布局/overflow、主题 token、重复 ID、Agent 操作与 WS RPC 断言；不改产品 HTML/CSS/JS，不连接真实 Staging。
- 本次提交完成代码/workflow 整改；正常路径覆盖、故障路径快速退出、浏览器缓存命中和耗时改善仍须以该提交 CI 实测为准。


- 批次 98 CI 首轮真实浏览器诊断确认根因：Vue setup 抛出 `ReferenceError: loadOverview is not defined`（`server/web/app.js` 约第 288 行），导致 `#app` 未挂载、`.layout` 不存在；页面无 pageerror，但 console error 已捕获。原因是批次 89 已将 loadOverview 实现迁入 `admin-realtime.js` 工厂内部，app composition root 仍把旧的自由变量 `loadOverview` 当作依赖传入；该工厂本身并不接收该参数。已确认应删除该过期注入属性，保留 `adminRealtime.loadOverview()` 的唯一调用入口与工厂内部单飞/revision fencing 逻辑。
- 批次 98 第二轮浏览器运行确认 Vue setup 已成功挂载并建立 WS；随后暴露 `admin-realtime.js` 内部仍调用未定义的 `adminRealtime.getAgentStatusRevision()`（事件处理与快照加载均在工厂内部）。该工厂已注入唯一 revision clock `revisions`，因此内部读取必须改用 `revisions.getStatusRevision()`，避免工厂反向引用组合根变量；保持 revision fencing 语义不变。

### 批次 75 — Admin Browser Acceptance 代理模式 API fixture 合同修复（2026-12-29）

#### 审计 HEAD 与证据
- 审计代码 HEAD：`48ca4e83642d11dc12536fb0292919bf7972e29c`；PR merge-checkout SHA：`7d587ec607243ca4b33d3b0e3dc0a89e6369c418`。
- [Admin Browser Acceptance 失败运行](https://github.com/Tony855/S5M-Master/actions/runs/52334730817)，失败 job：Chromium admin UI smoke acceptance。
- 失败发生在 `scripts/tests/admin-browser-smoke.test.js:361`：点击设备代理模式下拉框后，等待 `.agent-proxy-mode-popper .el-select-dropdown__item` 超时；四主题及全部视口重复出现。
- 诊断 artifact 显示页面本身已 ready、无 pageerror、无 failed request；但设备代理模式区域显示“读取代理模式失败：服务器返回的代理模式数据格式无效或缺少设备模式”。
- `server/web/admin-agents.js` 的真实 loader 调用 `GET /api/v1/nodes/proxy-modes`，并要求响应是对象且每个请求机器码对应字符串模式。
- `server/internal/app/handlers_test.go` 的后端合同测试明确：未设置模式的设备返回安全默认值 `rule`；显式配置的设备返回已配置模式。
- Browser smoke 的 `page.route('**/api/v1/**')` 仅为 ticket、模板等接口提供专用响应，通用 fallback 返回 `{}`；遗漏了代理模式 GET endpoint。这是测试 fixture 与真实 API 合同不一致，不是已证实的生产 UI 缺陷。

#### 实施方案
1. 在 Browser smoke REST route 中为 `GET /api/v1/nodes/proxy-modes` 添加明确 fixture 响应：`{ [fixtureMachineCode]: 'rule' }`，使用后端测试确认的默认模式。
2. 保留五种代理模式选项数量、标签、可见性和触控高度全部断言；不跳过交互，不延长超时掩盖问题。
3. 增加/调整 fixture 合同断言，确保该请求被记录为已处理 REST endpoint，避免再次落入通用空对象 fallback。
4. 运行 Browser smoke 与相关 Node/Installer 测试；提交后重新执行完整 8 项 PR workflow，并按最终 SHA 核对全部 run.head_sha。
5. 只修改测试 fixture/测试断言所需范围，不改生产 API、业务状态或 UI。

#### 验收边界
- 必须验证下拉框真实渲染五种模式，并通过全部视口/主题矩阵。
- Browser Acceptance 仍是静态页面 + mock API/WebSocket 的客户端验收，不得称为真实后端 E2E。
- 本批修复完成及 CI 通过前，整批最终验收保持未通过。
- PR #691 保持 Draft/Open/未合并；不部署、不发布、不操作真实 Agent。


#### 批次 75 实施记录（2026-12-29）
- 已按上述方案更新 `scripts/tests/admin-browser-smoke.test.js`：显式模拟 `GET /api/v1/nodes/proxy-modes`，返回 fixture 设备的安全默认模式 `rule`；同时在每个视口/主题矩阵结束前断言该 endpoint 确实被实例页面请求，防止回退到通用空对象 fixture。
- 生产文件 `server/web/admin-agents.js`、后端 handler/API、页面模板与 CSS 均未修改；五种模式的下拉选项断言未删除或放宽。
- 相关提交：fixture 合同修复 `d818bf0937c56a59f53fada1626673a91f9c54b9`；fixture 请求覆盖断言 `d08c0174b7b344139cb91974a8cc13415d847b28`。
- 两份台帐已先记录审计结论与实施方案，再提交测试修复。
- 最新 PR head：`d08c0174b7b344139cb91974a8cc13415d847b28`。截至本次检查，GitHub 未返回该 SHA 的 pull_request/push workflow run；因此本批本地/CI 测试结果尚无新证据，**不能标记通过**。需在该最终 SHA 上执行 Browser Acceptance 与完整 8 项 PR workflow。
- 上一 SHA `48ca4e83642d11dc12536fb0292919bf7972e29c` 的 7/8 成功不能替代本 SHA 验收；Browser Acceptance 失败 run 为 [52334730817](https://github.com/Tony855/S5M-Master/actions/runs/52334730817)。
- PR #691 保持 Draft/Open/未合并；不部署、不发布、不操作真实 Agent。真实 Staging 性能与公网验收仍未执行。


### 批次 99 — Browser Acceptance 代理模式选项标签失败复核（2026-12-29）

- 验收基线：PR #691 HEAD `55b89b6cc02c268c455a60cc3b63c598fbf49df4`。完整 8 项 workflow 为 7 成功、1 失败；[Admin Browser Acceptance #453](https://github.com/Tony855/S5M-Master/actions/runs/52357881836) 失败，其余 Server CI、Installer、Agent Image、Mihomo DNS、Multi-Arch、Source Archive、Documentation 成功。
- 失败点：`scripts/tests/admin-browser-smoke.test.js:375`。五个 option item 数量断言已通过，随后五个中文标签断言失败；28 个视口/主题组合重复失败。页面 ready、WS connected、无 pageerror/failed request。
- `server/web/index.html` 明确声明 rule/规则模式、split/分流模式、global/全局模式、return/回国模式、game/游戏模式五个 el-option。现有日志尚不能确定是 Element Plus 渲染文本、popper 选择器命中或测试读取方式问题，禁止猜测为 CSS 故障。
- 实施：为断言补充可见 popper 的 innerText/textContent/data-value/outerHTML 诊断；对文本做空白规范化；同时断言实际 option 的 data-value 集合严格等于 rule/split/global/return/game。保留标签、值、可见性、最小行高和 28 组合矩阵。
- 同批检查 Host Isolation 来源地址池错误是否来自 mock 缺少准确 API fixture；若确认是 mock 问题，只补 fixture，不改生产校验。
- 诊断证实生产渲染缺陷才改 HTML/CSS/JS；不得删断言、放宽超时或隐藏失败。最终同一 SHA 完整 8 项 CI 全绿才验收。
- PR #691 保持 Draft/Open/未合并；不部署、不发布、不操作真实 Agent。


#### 批次 99 实施记录（代理选项诊断与来源路由 mock 合同修复）

- 已在 scripts/tests/admin-browser-smoke.test.js 增加代理模式下拉项诊断：采集当前可见 popper 每项 innerText/textContent/data-value/outerHTML 摘要；对文本执行 NFKC 与空白规范化后核对规则/分流/全局/回国/游戏五个标签。五项数量、可见性与最小行高断言仍保留。
- 已核对真实 GET /api/v1/nodes/{code}/source-routing handler 返回 AgentSourceRoutingView，包含 machine_code、revision、pools、proxies。Browser smoke 原先将该接口落入通用 {} fallback，导致设备页错误显示“服务器返回的来源地址池数据格式无效”。
- 已为 source-routing GET 增加精确 fixture：按 URL 提取设备机器码，返回 machine_code、revision:0、pools:[]、proxies:[]；并增加 endpoint 覆盖断言。未改生产 handler、数据校验、业务状态或实际分配逻辑。
- 代码提交：451716c60fb39e865a4b902f04a0be02631c8e26（代理选项诊断）；9140075048831021f9a0ac5965487f2b7c3494c5（source-routing fixture）；d94a17bde1a6d5ebb5c42d547522249ccaede5b3（修正 URL matcher）；3997eb30b2e13186c41b2d78566e12edd084f5dd（fixture 覆盖断言）。批次 99 方案提交：8f912c4af31f91b27559bc2743f103941d70bdf0。
- 新增历史台帐记录提交 ae20127fd49365cefd7016992b407d73dd8e5814。该文档提交使 3997eb30 对应的 CI 运行被新 head 取代并取消；不能将取消运行作为验证结果。
- 当前批次 99 代码变更已完成，验收尚未完成。必须在最新最终 SHA 上重新运行完整 8 项 PR workflow；特别读取 Browser Acceptance 新诊断输出，若仍失败则按实际 optionDetails 修正 selector/渲染契约，禁止仅放宽断言。
- PR #691 保持 Draft/Open/未合并；不部署、不发布、不操作真实 Agent。


#### 批次 99 根因扩展：浏览器原生 HTML parser 对 Vue 自闭合组件的误解析（2026-12-29）

- 最新 Browser Acceptance #460 仍失败；诊断输出已经证明不是五种标签文案缺失，而是实际 DOM 树结构损坏：五个 el-option 被浏览器解析为互相嵌套的 li；每个 option 的 innerText/textContent 都变成最后一个“游戏模式”。
- 根因：server/web/index.html 是浏览器直接解析的 in-DOM Vue template。HTML parser 会忽略普通自定义元素的 self-closing flag；因此 el-option、el-input、el-switch、component、Refresh/Search/Monitor 等使用 `<tag ... />` 的写法不会按 Vue SFC 的方式自闭合，后续节点会被错误嵌套。此问题可影响表单、下拉框、图标和其后续页面 DOM，不是 CSS 或 API 缺陷。
- 审计扫描发现 index.html 共 37 个自闭合标签：component 1、el-input 13、native input 1、Refresh 1、Search 1、el-option 16、Monitor 1、el-switch 3。native HTML input 是 void element，保持原样；其余 36 个 Vue/Element Plus 组件必须改为显式开始/结束标签。
- 实施方案：1) 将 36 个 Vue 组件自闭合标签改为显式闭合，保持属性、顺序、slot、v-if/v-for、model 与事件完全不变；2) 增加静态 HTML-template contract test，禁止 index.html 中出现自闭合的 Vue/Element Plus 组件标签，同时允许原生 void input；3) Browser Acceptance 保留五种代理模式标签/数量/可见性/行高验收，并增加 DOM sibling/parent 结构断言，确保五个 option 为同一 select 下的五个兄弟节点；4) 保留来源路由准确 fixture 与无格式错误断言；5) 运行 Node template contract、Browser 168 状态矩阵与完整 8 项 PR workflow。
- 保护：不改任何业务文案、选项值、API/WS 契约、状态模型或 CSS；不删减断言、不使用浏览器测试专用模板，不用测试 mock 掩盖真实模板结构。
- PR #691 仍 Draft/Open/未合并；不部署、不发布、不操作真实 Agent。


#### 批次 99 实施记录追加：修复 in-DOM Vue 自闭合标签（2026-12-29）

- 已修复 server/web/index.html 中全部 36 个 Vue/Element Plus 自闭合组件：el-input 13、el-option 16、el-switch 3、component 1、Refresh/Search/Monitor 图标各 1，全部改为显式闭合；原生 HTML input（void element）保持自闭合。扫描确认剩余自闭合标签仅有原生 input，Vue 组件自闭合数为 0。
- 根因在浏览器原生 HTML parser，而不是 Vue SFC 编译器：in-DOM 模板中的自定义元素 self-closing flag 被忽略，导致后续 option 被嵌套。修复后 Browser Acceptance 日志已确认五种模式中文标签全部正确、五个 li 处于同一个 UL 并列；设备 source-routing mock 也正确显示“该设备尚未配置来源 IP 地址池”，不再显示格式无效错误。
- scripts/tests/admin-page-response-contracts.test.js 新增静态合同，禁止 index.html 出现自闭合 Vue/Element Plus 组件，防止回归。
- scripts/tests/admin-browser-smoke.test.js 增加代理模式五个选项必须为同一 UL 下兄弟节点的结构断言；五种标签、数量、可见性和行高合同均保留。最新追加了行高失败时的 computed geometry 诊断（height/minHeight/computedHeight/padding/display/visibility/width），以便准确定位剩余断言。
- 生产模板提交：6a01e14beb3aa890d19e10f3484cccaf8ae6275d；静态合同测试提交：4888916b3d1ffac1214dbbccbae369f859447f48、caacc79e178ab1178b4c31a3aaed5c12bd299023；Browser DOM sibling 断言：cdf91c010f6c1a8c438cbbbf07354caac4f7d2e1；行高诊断：be2bd3d1ca7bac3772a75461cc18d8a5e66991a5。
- Browser Acceptance #460（SHA cdf91c0）已确认模板标签与 DOM sibling 问题修复，继续暴露行高/可见性合同失败；失败日志未包含几何值，故新增诊断后再跑。该轮其余 workflow 运行中时被新提交取代；不能作为完整验收。
- 批次 99 尚未验收完成。必须在包含全部源码、测试与台帐的最终 SHA 上完成 Browser Acceptance 和完整 8 项 PR workflow；如行高仍失败，读取新增几何诊断后按真实 computed style 修复 CSS，不能降低阈值。
- 不改 API/WS、业务状态、标签文案或 CSS（尚未有证据证明 CSS 值错误）；不部署、不发布、不操作真实 Agent。


#### 批次 99 实施补充：HTML 模板结构与代理模式触控尺寸（2026-12-29）

- 已将 `server/web/index.html` 中 36 个非 void Vue/Element Plus 组件的自闭合写法改为显式闭合；保留唯一原生 void `input` 自闭合。当前最终模板扫描只剩 `<input />`，没有自闭合 Vue 组件。
- `scripts/tests/admin-page-response-contracts.test.js` 已增加静态合同：禁止 `el-*`、`component` 与大写图标组件自闭合，并检查设备代理模式 select 内的五个 option 必须按 `rule/split/global/return/game` 顺序显式闭合。该 Node 合同已列入 Server CI 的 admin UI contract test 步骤。
- 同时增加 Python HTMLParser 非 void 自闭合检测，作为更宽泛的模板静态保护；原生 void input 仍允许自闭合。
- Browser Acceptance 保留五个选项数量、标签、同级 DOM 结构、可见性和最小行高断言，并增加每项 computed height/min-height/padding/display/visibility/width 诊断，不降低验收门槛。
- 根据 Browser Acceptance #460 后续测量，代理模式 popper 的选项最小高度规则显式设置 `height:auto!important`、桌面 `min-height:38px!important`、移动端 `min-height:42px!important`，避免 Element Plus 默认固定高度覆盖触控尺寸。
- 本轮相关提交：`ec642dd52620580d4fd86759e71d189158a7d4bc`（触控尺寸 CSS）；`fed91247263fe953fdaeb1ec773ba3d0fc65a8e9`（HTMLParser 静态 guard）；`20c5f4f8b8dc146eb5772e26afc2f32d0dcc24af`（修正 Node 合同正则转义）。
- 最新验收基准 SHA：`20c5f4f8b8dc146eb5772e26afc2f32d0dcc24af`。该 SHA 的完整 8 项 PR workflow 已启动；Source Archive 已成功，其余仍运行中或排队中，尚未取得 Browser Acceptance 结果。不得沿用旧 SHA 的 CI 结果。
- 验收仍要求：五个选项为五个同级 li；标签、值、可见性、桌面 38px/移动 42px 最小高度全部通过 7 视口 × 4 主题矩阵；同一最终 SHA 的完整 8 项 CI 全部成功。
- PR #691 保持 Draft/Open/未合并；不部署、不发布、不操作真实 Agent。真实 Staging 性能、生产 DB 负载、公网 WebSocket soak 仍为外部验收。


#### 批次 99 行高验收根因补充：Element Plus 下拉弹层过渡动画

- 在 SHA 20c5f4f8b8dc146eb5772e26afc2f32d0dcc24af 的 Browser Acceptance artifact 中，option DOM/五种标签/同级结构均已通过；失败仅剩行高断言。
- 实际几何诊断显示 option CSS computedHeight/minHeight 为 38px，但 getBoundingClientRect.height 在动画过程中为 8.8–22.9px；display:flex、visibility:visible、width 正常。不同主题/视口的矩形高度随采样时刻变化。
- 已核对 vendor/element-plus.css：.el-zoom-in-top-enter-active 对 popper 使用 transform scaleY(1) 过渡，enter-from 使用 scaleY(0)。测试仅等待首个 option visible，早于 popper transform transition 完成，因此测量到缩放中的 rect；不是生产 CSS 最小高度失效。
- 实施：在测量五项 option geometry 前，以浏览器可观察状态等待当前 .agent-proxy-mode-popper opacity 达到 1 且 transform 的 Y scale 回到 1（或 transform none）；不得使用固定 sleep。之后仍严格检查每项实际 rect.height：桌面 >=38px、viewport <=600px >=42px。
- 生产 CSS 保持不变；不降低触控尺寸要求。失败日志中的几何诊断保留，以便未来真实 CSS 回归可见。


#### 批次 99 最终实施记录补充：完整模板自闭合扫描与动画稳定测量（2026-12-29）

- 复核发现首轮简单正则扫描漏掉了属性值中含 `>` 的三个自闭合 Vue 组件（页面标题动态 component、Host Isolation el-alert、来源地址池动态 el-option）。已追加显式闭合；合计修复 39 个 Vue/Element Plus 组件标签，保留 1 个原生 HTML input void tag。最新完整扫描确认 Vue 自闭合标签为 0。
- 新增的静态门禁已改为 quote-aware 标签匹配，能够正确跳过引号属性中的 `>`，不再重复首轮扫描漏报。另增加当前设备代理模式五个 el-option value 的精确顺序合同：rule/split/global/return/game。
- 浏览器行高问题已证实为 Element Plus el-zoom-in-top transition：CSS computed min-height/height 正确，getBoundingClientRect 在 scaleY 过渡期间暂时缩小。Browser smoke 现在等待 popper opacity>=0.999 且 DOMMatrixReadOnly.m22 接近 1（或 transform none）后才测量，使用事件/状态条件而非固定 sleep；仍保持桌面 38px、手机 42px 的真实 rect 高度要求。生产 CSS 未修改。
- 补充提交：剩余组件闭合 0e9350ca17850f1e53fe6de820d5fea6e7d564f9；quote-aware 静态扫描 04b11b01bcc31373098f75db3e7e87d860a56855；动画完成后测量 dbbe3d2ece301ec0cb22c171e956856fff392d9e。批次 99 根因与方案追加记录 af9dd5d53c8f2eeded087751e31c6390c00090c0。
- CSS 静态审计结果：app.css 657 rules / 67 repeated selector groups；admin-theme.css 361 rules / 12 repeated selector groups；没有相邻且完全相同的重复规则块。重复 selector 属于基础样式与后续组件/主题/断点覆盖的混合级联，当前无证据支持机械删除；保留 CSS，等待 computed-style/视觉基线后逐簇整理。
- 当前 Browser/8 项 CI 在文档补充提交前运行于 SHA 04b11b0；本次台帐更新会产生新最终 SHA，旧 SHA 的运行不作为最终验收。最新 SHA 必须完整 8/8 成功，Browser Acceptance 必须完成 7 viewport × 4 themes × 6 pages 的矩阵。
- PR #691 保持 Draft/Open/未合并；不部署、不发布、不操作真实 Agent。真实 Staging 性能、生产 PostgreSQL 负载、公网 WebSocket soak 仍为外部验收项。


#### 批次 99 行高验收最终校准：CSS 像素浮点误差

- SHA 04b11b0 的 Browser Acceptance artifact 证明动画完成后 CSS computed height/min-height 分别准确为桌面 38px、手机 42px，visibility/display/width 均正常；getBoundingClientRect 读数分别约 37.974px/41.971px，差异仅 0.026–0.029 CSS px。
- 这是浏览器布局/设备像素换算的浮点误差，不是实际尺寸不足。实施测试时同时验证 computed height >= 对应阈值，且稳定后的 rect 与 computed height 差值 <=0.1px；禁止把 0.1px 容差用作降低 CSS min-height，也不得修改生产 CSS。


### 批次 100 — Admin Browser Acceptance 弹层稳定性与 REST fixture 观测修正（2026-12-29）

#### 审计与根因
- 继续追踪批次 99 的 Browser Acceptance 失败，不降低五种代理模式选项数量/标签/值/同级 DOM/可见性/尺寸断言。
- 发现页面切换后 Element Plus 可能保留多个同 class 的历史 popper；原测试用 querySelector 取第一个节点，可能命中隐藏旧弹层。修正为从全部候选中选择当前可见且有实际几何尺寸的弹层，并等待其 opacity/transform 达到稳定态后验收选项几何。
- 另发现测试等待 REST 请求时依赖 performance Resource Timing 条目；Playwright route mock 请求不保证按该路径留下可供断言的资源记录。改为以 fixture route 实际观察到的请求集合为准，在有限 deadline 内等待请求命中，并对缺失 endpoint 明确失败。未增加固定 sleep、未放宽超时、未跳过接口覆盖断言。

#### 实施
- scripts/tests/admin-browser-smoke.test.js：改为识别当前可见 popper，要求五个选项都存在且布局高度稳定；桌面 38px、手机 42px 门槛与 0.1px 浮点误差校准保持不变。
- 同文件 REST fixture 验收改为轮询 route handler 实际记录的 endpoint 命中情况，移除对 Resource Timing 的错误依赖。
- 相关提交：1369ce5f4fa0332a89dfba0e63e7e0162f463845（稳定可见弹层/选项几何）；61cd7dacd09e1317eb3ea472c276b24710c36aea（REST fixture 请求观测）。
- 未修改生产 API、Vue 模板、CSS、业务状态或 WebSocket 契约；未删除或降低 Browser Acceptance 断言。

#### CI 状态与验收边界
- 上述最终代码 SHA 61cd7dacd09e1317eb3ea472c276b24710c36aea 的 8 项 PR workflow 已启动：Source Archive、Documentation Validation、Mihomo DNS Core Integration、S5M-Agent image source/lifecycle contracts 已成功；Admin Browser Acceptance、Installer Validation、Multi-Architecture Image Validation、S5M-Server CI 当时仍运行中。运行链接：
  - https://github.com/Tony855/S5M-Master/actions/runs/52364110543
  - https://github.com/Tony855/S5M-Master/actions/runs/52364110506
  - https://github.com/Tony855/S5M-Master/actions/runs/52364110510
  - https://github.com/Tony855/S5M-Master/actions/runs/52364110512
  - https://github.com/Tony855/S5M-Master/actions/runs/52364110597
  - https://github.com/Tony855/S5M-Master/actions/runs/52364110491
  - https://github.com/Tony855/S5M-Master/actions/runs/52364110630
  - https://github.com/Tony855/S5M-Master/actions/runs/52364110516
- 台帐更新会产生新 HEAD；因此本 SHA 的运行仅作为本批诊断证据，不能替代最新台帐 HEAD 的完整 8 项 CI。必须在包含本批台帐的最终 HEAD 上重新跑齐 8 项并核对每个 run 的 head SHA。
- PR #691 继续 Draft/Open，不合并、不部署、不发布、不操作真实 Agent。真实 Staging 页面性能、生产 PostgreSQL 负载、公网 WebSocket soak 与人工 Staging 登录/改密验收仍未执行。


### 批次 101 — app.js 模块化收敛复核与最终组合根边界确认（2026-12-29）

#### 审计基线
- 仓库：`Tony855/S5M-Master`；工作分支：`dev`；审计文件以本次提交前 dev HEAD 为准。
- `server/web/app.js` 当前 371 行、约 21.7 KB；静态识别 17 个局部箭头函数/回调，Vue 状态创建收敛为 6 个 `ref`、3 个 `computed`，无 `reactive` 或 `watch` 留在组合根。
- 页面域已由 `admin-config.js`、`admin-node-config.js`、`admin-agents.js`、`admin-proxies.js`、`admin-templates.js`、`admin-system.js` 承担；实时业务协调由 `admin-realtime.js` 承担；WebSocket RPC/transport 分层独立；telemetry、Agent snapshot、proxy import 继续由纯逻辑/专用模块承接。
- `index.html` 的 defer 顺序先加载依赖模块，再加载 `admin-core.js`、各页面域与 `admin-realtime.js`，最后加载 `app.js`；未发现脚本顺序倒置。

#### 复核结论
- 当前 `app.js` 已由最初约 2,610 行/130 KB 收敛至 371 行/21.7 KB，减少约 85.8% 行数与 83.3% 字符量。当前主体是模块工厂实例化、跨域依赖显式注入、导航/生命周期编排及模板公开绑定，符合批次 80 的轻量组合根目标。
- 剩余 root-owned 逻辑包括：全局认证/API 客户端装配、WebSocket ticket/socket 启动编排、页面导航与懒加载调度、dashboard 汇总计算、服务端时钟偏移、视口状态、通用消息/复制与少量模板 view-model。它们属于跨域组合职责；继续机械抽离会增加反向回调、工厂依赖或循环引用，当前没有足够证据要求再拆成一个新模块。
- 各 domain 模块使用显式 `createXxx(deps)` 工厂；浏览器对象/计时器/console 等环境能力通过 `windowRef`、`consoleRef`、`fetchImpl`、`setTimeoutFn`、`setIntervalRef` 等依赖或可替换默认值提供。当前静态复核未发现模块通过 `window.S5MAdmin...` 反向读取其他域模块，未发现新增的模块级跨域全局引用。
- 本批不再拆分 `app.js`，不改变 API/WS 契约、状态所有权、页面懒加载、认证和 fail-closed 行为；避免为追求更小文件而制造更多依赖边。
- 本批为架构复核与台帐收口，无生产代码变更。

#### 最新 SHA 的 CI 证据（记录时）
- 代码验收 SHA：`95f5660fb59467efeb6490e4e75246dd4b36d02f`。
- Admin Browser Acceptance 已通过：[52365534304](https://github.com/Tony855/S5M-Master/actions/runs/52365534304)。
- Installer Validation 已通过：[52365534274](https://github.com/Tony855/S5M-Master/actions/runs/52365534274)。
- Documentation validation、S5M-Agent image、Mihomo DNS Core、Server source archive 已通过：
  - [Documentation](https://github.com/Tony855/S5M-Master/actions/runs/52365534263)
  - [S5M-Agent image](https://github.com/Tony855/S5M-Master/actions/runs/52365534265)
  - [Mihomo DNS Core](https://github.com/Tony855/S5M-Master/actions/runs/52365534267)
  - [Server source archive](https://github.com/Tony855/S5M-Master/actions/runs/52365534439)
- S5M-Server CI 与多架构镜像验证仍在运行：[Server CI](https://github.com/Tony855/S5M-Master/actions/runs/52365534285)、[Multi-Architecture](https://github.com/Tony855/S5M-Master/actions/runs/52365534254)。因此本批不标记为完整 CI 通过；台帐提交产生新 HEAD 后，仍须核对新 SHA 对应的全部 workflow。

#### PR 元数据阻塞
- GitHub 当前返回 PR #691 为 Draft/Open，head=`dev`、base=`main`。按既定要求尝试将 base 改为 `dev`，GitHub 拒绝：head 与 base 将是同一分支，提示 “There are no new commits between base branch 'dev' and head branch 'dev'”。
- 因 PR #691 的 head 本身就是 `dev`，不能仅修改 base 来实现 `dev → dev`；现有 PR API 也不支持原地替换 head 分支。本批未擅自关闭/重建 PR、未创建第二个 PR、未改动分支指针。当前 PR base 与用户既定的 dev 目标不一致，需作为单独的流程阻塞处理。
- PR 保持 Draft/Open/未合并；不部署、不发布、不操作真实 Agent。真实 Staging 登录/首次改密、生产 PostgreSQL 负载和公网 WebSocket soak 仍未执行。


### 批次 102 — 后端 P0/P1 大文件职责、调用关系、状态所有权与事务边界审计（2026-12-29）

#### 审计范围与基线

- 仓库：`Tony855/S5M-Master`；审计分支：`dev`；本记录基于读取时的 dev 文件内容。
- PR #691：Draft/Open/未合并；head=`dev`，base=`main`。因 head 与期望 base 同为 `dev` 会形成无差异 PR，GitHub 当前不允许将其改成 dev→dev；本批不关闭/重建 PR、不创建新 PR、不改分支指针，也不擅自修改 base。
- 本批只做结构审计和拆分台账，不修改生产代码、不变更 API/WS/数据库 schema、不部署、不发布、不操作真实 Agent。
- 文件规模：`store.go` 2,199 行 / 87,041 bytes；`handlers.go` 1,859 行 / 67,439 bytes；`agent_websocket.go` 2,021 行 / 84,566 bytes；`configgen.go` 1,142 行 / 40,566 bytes。对应读取时 blob SHA：store `e2af37b585f8fda22c0b6c900b3528049bd29563`、handlers `946c72299a079d4cdc337634ddd87d08dd87fa56`、Agent WS `44583602b9137aac4b42bb3800cfdaf3ac0f573e`、configgen `3415b6efa9a9fe0a1835a8c761084c931a389ef7`。
- 已确认现有边界：`internal/persistence/postgres/agent_apply.go` 已独立承载 Apply V2 核心事务；`proxy_agent_bindings.go`、`source_cidr_routing.go`、`host_isolation_handlers.go`、`agent_websocket_revocation.go`、`postgres_restore_journal.go` 已有独立实现。不得把这些已有职责重复搬入新模块。

#### 1. Store 数据访问层：职责与事务审计

- `Store` 当前是 `app` 包的数据访问门面，内部持有 `*postgresDB`；业务 handler、WebSocket 与配置生成均通过 `a.store` 访问数据。Store 同时包含通用设置、Dashboard 查询、用户/密码、实例、代理 CRUD、Agent 授权/命令、Host Isolation 状态、节点配置、代理绑定等 SQL 实现，职责边界过宽。
- 可识别的职责簇：
  - 初始化与迁移：`OpenStore`、`validateProductIdentity`、`migrate`、`initializeSettings`。
  - 系统设置与 Dashboard：`GetSetting(s)`、`UpdateSettings`、`GetDashboardOverviewSnapshotContext`、Agent settings / node YAML 批量读取。
  - 用户认证数据：用户计数、创建初始管理员、按用户名读取、密码条件更新。
  - 实例与代理主数据：Instance CRUD、Proxy CRUD、机器代理模式。
  - Agent 命令与 Host Isolation：授权命令入队、Host Isolation desired-state/retry/audit、命令 ACK 与配置回执。
  - Agent / 节点配置：设备身份、注册设备列表、NodeConfig 读写、审批配置、批量条件更新。
  - 代理授权绑定：代理与设备关联、删除代理时撤销授权及关联清理。
  - Apply V2：Store 中的 Apply 方法主要是 `postgresstore.NewAgentApplyRepository(s.db.DB)` 的薄包装；真正的事务和状态转换已在 `internal/persistence/postgres/agent_apply.go`。不得再次复制 SQL 或拆出第二套状态机。
- 事务与锁边界：
  - Store 中存在多组 `BeginTxx` / `FOR UPDATE` / `Commit` 事务，覆盖 Host Isolation desired state、命令 ACK、代理删除/撤销、Agent 绑定删除、NodeConfig 审批与条件保存、批量代理绑定等。拆文件不得改变事务的开始/提交范围、锁定行顺序、回滚语义或上下文传播。
  - Apply V2 Repository 使用 `sql.LevelSerializable`、稳定 Agent identity 行锁及 generation/request fence；ACK、Activation、Interrupted failure receipt 共享同一持久化状态机。该边界保持在 PostgreSQL Repository，Store 只保留兼容门面，除非后续证明调用者可安全迁移且测试覆盖完整。
  - `source_cidr_routing.go` 和 `proxy_agent_bindings.go` 已各自拥有独立事务实现；与 `store.go` 中旧/内部代理绑定事务 helper 存在潜在重叠。实施前逐条比较行为、调用点和锁顺序，确认是否为共享底层 helper 或历史重复实现；禁止直接删除或合并。
- 推荐文件拆分（先在同一个 `app` package 内移动定义，不新建 package）：
  - `store_settings.go`：设置、Dashboard 快照和 Agent settings 查询。
  - `store_users.go`：用户、管理员、密码数据访问。
  - `store_instances.go`：实例和机器代理模式。
  - `store_proxies.go`：代理 CRUD 与删除授权事务；先核对现有绑定模块，避免重复。
  - `store_agents.go`：Agent identity、授权、命令队列、ACK、Host Isolation 持久化。
  - `store_node_config.go`：NodeConfig 查询、保存、审批和批量更新。
  - Apply V2 facade 暂不独立复制；可留在 `store_agent_apply.go` 作为薄适配文件，明确实际实现归属 PostgreSQL Repository。
- 独立 package 的前置条件：先定义 Store 接口/Repository contract、消除跨文件私有类型耦合，并验证不引入循环依赖；本轮不授权直接把 app Store 拆成多个 package。

#### 2. HTTP handlers：接入适配职责审计

- `handlers.go` 将认证/密码、系统设置、实例、代理、Dashboard、日志、Agent 注册/配置/心跳/命令/删除/Token、节点配置审批等 HTTP 入口放在同一文件。
- 建议按 HTTP 资源边界移动到同 package 文件：
  - `handlers_auth.go`：登录辅助、当前用户、密码更新、浏览器事件 ticket。
  - `handlers_settings.go`：系统设置读写。
  - `handlers_instances.go`：实例和机器代理模式。
  - `handlers_proxies.go`：代理 CRUD、批量删除/绑定、导入与输入校验。
  - `handlers_overview.go`：Dashboard、日志及远端状态汇总。
  - `handlers_agents.go`：注册、设备列表/备注/删除、Token。
  - `handlers_agent_runtime.go`：Agent config、Mihomo 更新信息/队列、命令、ACK、heartbeat。
  - `handlers_node_config.go`：节点配置获取、保存、重试同步。
- 已独立的 `host_isolation_handlers.go`、`source_cidr_routing_handlers.go`、`source_cidr_pool_handlers.go` 保持原边界，不迁回通用 handlers。
- 发现 `validateExistingProxyIDsContext` 在 Handler 层直接访问 `a.store.db.QueryContext`。这是 HTTP 层绕过 Store 门面的数据访问耦合；后续应评估移入 Store/Repository，并保持 ID 去重、空输入、上下文、错误码与事务行为一致。
- Handler 拆分只移动 HTTP 适配与资源校验，不把业务状态机塞进 Handler，不改变路由注册、JSON 字段、状态码、ETag、认证中间件或错误文案合同。

#### 3. WebSocket：连接生命周期、调度和协议状态机审计

- 当前 `agent_websocket.go` 同时包含 Browser Events WS、浏览器 RPC 队列/Worker、事件广播/写协程、Agent WS、Agent 消息验证、Agent Apply 配置发送与 ACK、命令锁/ACK；文件混合两种客户端协议和不同生命周期。
- 推荐同 package 拆分：
  - `browser_websocket.go`：浏览器 ticket/session、连接升级、会话撤销、ping/close。
  - `browser_rpc.go`：RPC job、入队、读写并发槽、Worker、超时与 context 注入。
  - `browser_events.go`：事件队列、单写协程、广播和 overflow 处理。
  - `agent_websocket.go`：Agent 握手、连接生命周期、消息读取/分派、心跳与连接清理。
  - `agent_websocket_protocol.go`：消息 JSON 规范化、重复 key 拒绝、status/telemetry 校验、错误脱敏。
  - `agent_websocket_apply.go`：生成候选配置、Apply snapshot、generation fence、配置发送、ACK、Activation 和中断失败收据。
  - `agent_websocket_commands.go`：命令发送、命令 ACK、按设备命令锁。
- 当前 `handleAgentWebSocket` 是重点拆分对象，但必须先把读取循环、写入协程、ping、断开清理、session/background WaitGroup 和消息分派画成生命周期图，再移动代码。
- 状态所有权/并发不变量：
  - Browser WS 与 Agent WS 连接状态分开管理；Browser 的 RPC worker、事件 writer 与 Agent 的连接 writer 不得共享不兼容的队列。
  - WebSocket 每条连接的写入必须维持单写者约束；关闭连接前停止/等待后台协程，不能产生 send-on-closed、重复 close 或 goroutine 泄漏。
  - RPC read/write global slots、deadline/cancel、队列背压与只读分类保持原语义。
  - Agent Apply generation、request ID、policy lock、ACK、Activation 和 failed receipt 的唯一持久化所有者仍是 Apply Repository；WS 层只做协议编排。
  - Agent 命令锁与策略锁不可因拆分改变获取顺序；保留 context-aware lock、撤销/重连竞态保护。
  - `router.go` 的 App struct 当前集中声明 host isolation、Agent WS、Agent command、Browser session/ticket、config publish、policy mutation、Store access、restore request 等锁。它们是跨模块共享同步原语的所有权入口；不得在新文件重复创建同名或语义相同的锁。拆分时为每把锁补充 owner、保护状态、获取顺序和释放责任注释。
- 已存在的 `agent_websocket_revocation.go` 继续作为撤销子域，不重复拆分或复制逻辑。

#### 4. ConfigGen：配置生成与应用协调审计

- `configgen.go` 当前包含配置构建入口、设备配置同步、模板候选配置、Mihomo secret、代理 YAML 生成、managed rules/proxy-groups 合并、悬空代理引用清理、数据库代理清单校验和目录 fsync。
- 建议同 package 拆分：
  - `configgen.go`：公共入口与薄编排。
  - `configgen_candidate.go`：设备基础配置、模板候选生成与运行时模板候选。
  - `configgen_sync.go`：授权设备配置标记 pending、批量同步和保存。
  - `configgen_proxy_yaml.go`：代理序列化与代理/组/路由 YAML 构造。
  - `configgen_merge.go`：托管与自定义 sections 合并、dangling references 修剪。
  - `configgen_validation.go`：唯一 YAML key、数据库代理库存及候选配置校验。
- 纯 YAML 变换函数可评估迁入已有 `internal/mihomo`，但必须先核对该 package 当前职责、输入输出类型和依赖方向；不得让 mihomo package 反向依赖 app/domain，也不得在 app 与 mihomo 维护两份规则合并实现。
- 配置生成、保存草稿、审批、Apply snapshot 创建、Agent ACK/Activation 是不同阶段；拆分不得把“生成成功”误作“已审批/已激活”，不得改变 fail-closed、master hash、generation、ETag 或原子写入语义。

#### 5. PostgreSQL backup / restore：P1 边界

- `postgres_backup.go` 当前混合恢复上下文/锁、URL 与 CLI 参数安全处理、CLI 执行、备份下载 HTTP handler、恢复上传/恢复协调 HTTP handler。
- `postgres_restore_journal.go` 已独立承担 Journal 校验、pending journal 检查、数据库目录状态读取与恢复目录 reconcile；不要再次拆出平行 Journal。
- 候选拆分：`postgres_backup_handler.go`（下载备份 HTTP 适配）、`postgres_restore_handler.go`（上传恢复 HTTP 适配）、`postgres_backup_executor.go`（安全 CLI/URL/执行器）、`postgres_restore_coordinator.go`（恢复步骤编排与锁）。是否拆成独立文件取决于完整调用图与测试 fixture，优先保持恢复步骤原子边界。
- 恢复的关键安全合同：恢复期间 Store 连接池替换、restore lock、journal 持久化、失败回滚、重新打开 Store；若回滚或重新打开失败，API gate 必须 fail-closed。任何拆分都必须覆盖取消/中断、部分恢复、journal 重启恢复、连接池替换与 gate 状态。
- 现有恢复相关测试较多，先补函数调用/步骤状态图，不因文件行数而改变恢复算法。

#### 6. 依赖调用关系（当前可确认的主链）

- HTTP：Router / middleware → resource Handler → `App` service/helper → `Store` facade → `postgresDB` / `internal/persistence/postgres` repositories。
- Agent WS：WebSocket handshake/read-dispatch → protocol validation → config/command orchestration → Store facade；Apply V2 持久化委托 `AgentApplyRepository`；Agent 回执回到 Repository，再由 WS 生命周期继续发送下一阶段消息。
- Browser WS：ticket/session → browser event connection → RPC queue/worker → HTTP Handler（带用户/context）→ event queue/writer；事件广播与单写协程属于 Browser WS 子系统。
- Config：配置生成入口 → settings/proxy/template/source-routing inputs → candidate YAML build/normalize/merge/validate → NodeConfig draft/save/approval → Apply snapshot/WS delivery；不得把 candidate generation 与 activation 合并。
- Proxy mutation：HTTP Handler → policy mutation lock → Store/代理绑定事务 → authorization revocation/outbox/Agent command queue；必须按现有测试确认锁与 DB row lock 顺序。
- Restore：restore Handler → restore lock / CLI executor / Journal coordinator → Store pool swap/reopen → API fail-closed gate；该链不能被普通 Store 文件拆分切断。

#### 7. 后续统一整改顺序与验收门槛

1. 先补齐函数级调用图与 App 锁所有权表，重点覆盖 Store 事务 helper、代理绑定重复边界、Agent WS read/write 生命周期、Apply V2 委托链和 Restore 步骤状态机。
2. 第一批只移动 `store.go`、`handlers.go` 中无行为变化的函数到同 package 文件；不改接口、不改 SQL、不改锁、不改事务。
3. 第二批拆 Browser WS 与 Agent WS 文件，先按生命周期边界移动，再逐个运行既有并发/断线/重连/soak 测试。
4. 第三批拆 ConfigGen，纯函数优先，逐段保持 golden/config integration tests。
5. 第四批按恢复调用图拆分 backup/restore HTTP 适配与 executor；Journal/rollback/gate 逻辑不做算法重写。
6. 每批都要验证 Go 全量测试、Race、PostgreSQL integration、现有专项回归；前端相关批次另跑 Browser Acceptance。最终在包含全部代码和台账的同一最新 SHA 上运行完整 8 项 PR workflow，并提供每个 CI run 的可点击链接。
7. 不将“文件拆开”作为验收结果；必须同时提供旧→新函数映射、调用方向、状态 owner、事务边界、测试覆盖与无行为变化证据。

#### 本批结论与未完成项

- P0 拆分候选已确认：`store.go`、`handlers.go`、`agent_websocket.go`、`configgen.go`。优先在同 package 内拆文件，不先做 package 级重构。
- P1 候选：`postgres_backup.go`；`postgres_restore_journal.go` 已是独立边界，不重复拆。
- 已有独立模块（代理绑定、来源 CIDR、Host Isolation、Agent WS 撤销、Apply V2 Repository）不重复审计/搬迁，只核对交界处调用和事务。
- 本批为结构审计和台账记录；尚未生成逐函数完整调用图/锁顺序图，也未实施文件移动。不得宣称拆分完成或 CI 通过。
- PR #691 仍 Draft/Open/未合并；head=`dev`、base=`main` 的目标分支问题仍是流程阻塞，未擅自关闭或重建 PR；不部署、不发布、不操作真实 Agent。


## 批次 103 — `store.go` 函数级职责、重复实现与事务边界审计（2026-12-29）

### 审计基线与范围

- 仓库：`Tony855/S5M-Master`；分支：`dev`；代码 HEAD：`26e3c403c2db013fa354a35b017af821e1f7f59c`。
- 文件：`server/internal/app/store.go`；2,199 行、约 87 KB、约 100 个函数/类型声明；Blob SHA：`e2af37b585f8fda22c0b6c900b3528049bd29563`。
- 同步核对：`postgres_db.go`、`proxy_agent_bindings.go`、`internal/persistence/postgres/agent_apply.go`、Store 与代理绑定/Apply 并发测试。
- 本批仅审计和规划；未修改生产代码、SQL、数据库结构、接口或运行行为。

### 1. 函数职责清单与目标文件

| 当前行段 | 当前职责/函数簇 | 建议目标文件 | 风险 |
|---|---|---|---|
| 20–87 | Store 类型、模型别名、OpenStore、身份校验、迁移、初始化 | 保留在 `store.go` 作为 Store 门面/构造入口；不移入现有 `store_lifecycle.go`（该文件属于 App restore gate/WebSocket 生命周期） | 低 |
| 89–279、2107–2155 | 设置读写、Agent settings、Dashboard 快照、节点 YAML 批量读取、代理统计 | `store_settings.go`、`store_dashboard.go` | 低至中 |
| 281–455、470–498、607–732 | Agent 命令入队、Host Isolation desired-state/retry/audit、命令 ACK | `store_agent_commands.go`、`store_agent_host_isolation.go` | 高 |
| 499–554 | 恢复后安全状态失效 | `store_restore_security.go` 或 `store_agents.go` 中单独标注的恢复事务 | 高 |
| 734–796 | 用户计数、用户创建、初始管理员、用户读取、密码更新 | `store_users.go` | 低 |
| 798–893 | Instance CRUD、机器代理模式 | `store_instances.go` | 低 |
| 894–1172 | Proxy CRUD、代理删除与撤权事务 | `store_proxies.go` | 高 |
| 1173–1318 | 设置删除、Agent credential 删除/身份撤销/绑定清理 | `store_agents.go` 或 `store_agent_revocation.go` | 高 |
| 1319–1553 | NodeConfig 读写、审批、乐观更新、批量同步 | `store_node_config.go` | 高 |
| 1554–1815 | Agent identity、Apply Repository 门面、策略复核、Apply 失效 helper | `store_agents.go` + `store_agent_apply.go`（仅薄门面） | 高 |
| 1816–2100 | 代理绑定规范化、单代理绑定事务 helper、带绑定创建/更新代理 | 不直接新建第二套绑定模块；先与 `proxy_agent_bindings.go` 收敛边界 | 高 |
| 2107–2199 | Context-aware 查询方法 | 按设置、代理、Agent、NodeConfig 归属移动 | 低 |

说明：以上按同一 `app` package 内移动函数规划；不在本阶段新建 package，不改变 Store 公共方法签名。

### 2. 已确认的重复实现与边界问题

1. **代理绑定存在两套重叠实现（重点 P0/P1）**
   - `store.go` 的 `replaceProxyAgentBindingsTx`（约 1820–2040 行）服务于 `CreateProxyWithAgentBindingsContext` 与 `UpdateProxyWithOptionalAgentBindingsContext`。
   - `proxy_agent_bindings.go` 的 `ReplaceProxyAgentBindingsBatchContext`（约 77–295 行）处理一个或多个代理的批量授权替换。
   - 两者都执行：读取旧授权、按 machine_code 排序锁 credential、锁稳定 Agent identity、重读并锁 binding rows、识别 no-op、写入撤权历史、更新 authorization_revision、失效旧 Apply；但单代理和多代理批量的事件聚合粒度、输入/错误语义与事务入口不同。
   - **结论：这是重复业务算法，不是简单重复文本。** 不得直接删除任一实现。先建立行为矩阵（单代理新增/删除/不变、批量跨代理新增/删除/混合、未注册 Agent、缺失 credential、并发 Agent 删除、Apply 并发），再决定提取共享的事务内部原语；批量方法仍须一次事务原子提交，撤权 outbox 每 Agent 的 revoked proxy IDs 必须完整。
2. `GetSetting` 与 `GetSettingContext`、`GetAgentSettings` 与 Context 版、`ListNodeConfigYAML` 与 Context 版、`ListProxies` 与 Context 版、`ListRegisteredAgentMachineCodes` 与 Context 版、`GetNodeConfig` 与 Context 版存在并行 SQL 实现。优先让无 Context 入口委托 Context 实现，避免查询逻辑分叉；保持返回值、排序、空值和错误行为。
3. Context 覆盖不统一：部分写操作仍只有无 Context 版本（例如设置删除、用户/实例 CRUD、NodeConfig 批量保存、部分代理 CRUD）；另一些有 Context 入口。此项与纯文件移动分开，不能在“无行为变化拆文件”批次里顺便改变调用取消语义。后续单独盘点调用者并补 Context API/测试。
4. `InvalidateRestoredSecurityState` 是恢复后安全状态清理事务，不应随普通设置 CRUD 机械移动；必须与 restore coordinator、Store pool swap 和 fail-closed gate 的调用链一起核对。
5. `invalidatePendingAgentApplyTx` 是 NodeConfig 替换事务的共享 helper；调用者必须继续把 Apply 失效与 YAML/审批来源更新放在同一个事务内。不得移入 Apply Repository 并产生第二套 Apply 状态更新。
6. Apply V2 Store 方法（authorization revision、Prepare snapshot、ACK、Activation、interrupted failure、pending/latest snapshot 查询）均为 `NewAgentApplyRepository(s.db.DB)` 薄委托。实际事务/状态机唯一所有者仍为 `internal/persistence/postgres/agent_apply.go`；保留 Store 门面兼容调用者，不复制 SQL。
7. `postgres_db.go` 的 `postgresDB`/`postgresTx` 负责 SQL 参数重绑定。移动时必须保留通过该适配器执行 SQL 的路径；不可把 `postgresTx` 改成裸 `sql.Tx` 或绕开参数绑定。

### 3. 必须保持的事务与锁不变量

- Agent command enqueue：Agent credential 与稳定身份的锁定、pending command 唯一性检查和命令写入必须保持在同一事务。
- Host Isolation desired state/retry：设备身份、generation/digest、desired-state、命令记录和审计写入的原子性保持；不得拆成先保存状态、后单独入队。
- Command ACK：当前 pending command、command ID、配置/Host Isolation 回执和结果状态保持原子提交；重复 ACK 与旧 ACK 的判定不变。
- Proxy delete：先按 ID 排序锁定代理行，再发现受影响 Agent，按 machine_code 排序锁 credential 与稳定身份，再锁 binding rows；授权 revision、outbox 与代理删除同一事务提交。
- Agent binding delete：credential 删除、订阅凭据撤销、稳定 identity 锁、授权快照、revision/epoch/outbox、active binding 撤销、Apply 失效、注册状态清理、运行时设置与模板绑定清理同一事务提交。
- NodeConfig：Apply 失效与配置 YAML 写入/审批标记/模板来源变更保持同事务；批量更新继续全有或全无；乐观写继续比较调用者读取的旧 YAML，任一冲突回滚整批。
- Agent policy review：按稳定 machine_code 顺序锁 credential 与 identity；非空复核原因触发 pending Apply 失效，复核标记写入与失效保持同一事务。
- 代理授权：统一维持代理行 → credential → stable identity → binding row 的既有锁顺序；Agent 删除仍维持 credential → identity → binding 的协调顺序。不得引入反向锁顺序。
- Apply V2：generation/request fence、serializable 事务、ACK/Activation/failed receipt 与生命周期 watermark 继续只由 PostgreSQL Apply Repository 管理。

### 4. 推荐实施批次（仅同 package 文件移动）

**阶段 A：低风险纯移动**
- 先拆 `store_users.go`、`store_instances.go`、`store_dashboard.go`。
- 设置读写移动到 `store_settings.go`；暂不顺手统一 Context API。
- 逐函数保持签名、SQL 文本、参数、返回和错误包装不变。

**阶段 B：NodeConfig 与 Agent 身份**
- 整体移动 NodeConfig 函数和 `invalidatePendingAgentApplyTx` 到 `store_node_config.go`。
- 将 identity、policy review 与 credential lifecycle 移到 `store_agents.go`；Apply 薄委托集中到 `store_agent_apply.go`。
- 不改变任何事务起止点、锁顺序和 Apply invalidation 条件。

**阶段 C：命令与 Host Isolation**
- 分别移动 command queue/ACK、Host Isolation desired-state/retry/audit。
- 单独运行 ACK 旧消息/重复消息、并发命令、撤权竞态和 Host Isolation generation/retry 测试。

**阶段 D：代理主数据与绑定算法收敛**
- 先移动 Proxy CRUD/删除事务到 `store_proxies.go`，绑定算法仍留在原处。
- 对照 `proxy_agent_bindings.go` 做行为矩阵；通过 PostgreSQL 并发测试后，才提取共享内部事务原语。
- 保持 Create/Update proxy 与 grant 变更同事务，批量替换保持全有或全无，no-op 不推进 revision、不失效 pending Apply。

**阶段 E：Context API 收敛（独立变更）**
- 为仍缺 Context 入口的写操作逐个识别调用者、请求生命周期和异步任务边界。
- 先新增 Context 方法，再让兼容旧入口委托；不一次性把 Background 换成 request context，以免取消行为发生非预期变化。

### 5. 测试与验收矩阵

- 基础：`go test ./...`、`go vet ./...`、Go race。
- Store 行为：`store_test.go`、`store_agent_ack_regression_test.go`、`store_lifecycle_test.go`。
- 代理授权：`proxy_agent_bindings_test.go`、`proxy_agent_bindings_postgres_test.go`，覆盖 no-op、单/批量授权、撤权历史、并发替换、撤权与重新注册。
- Apply：`agent_apply_transaction_test.go`、`agent_apply_revocation_race_postgres_test.go`、`agent_apply_ack_revocation_lock_order_postgres_test.go`、`agent_activation_revocation_lock_order_postgres_test.go`。
- Host Isolation/命令：对应 Host Isolation handler/store tests、command ACK regression/atomic tests、并发 command tests。
- NodeConfig：现有批量回滚、stale snapshot、racing insert、审批与 Apply invalidation 测试；补齐“配置写入失败时 Apply invalidation 一并回滚”的断言。
- PostgreSQL 真实锁测试不得用 SQLite 替代；环境变量缺失导致 Skip 时，报告必须明确列出，不算 PostgreSQL 集成通过。
- 最终提供旧函数 → 新文件映射、调用者未变证据、SQL/事务/锁顺序差异为零的检查结果；在最终代码 HEAD 上运行完整 PR workflow，逐项附可点击 CI 链接。

### 本批结论

- `store.go` 可以拆成同 package 多文件，但不应整体搬进一个新的 Repository package。
- 最大的结构性风险不是文件行数，而是单代理绑定 helper 与批量绑定实现之间存在重复业务算法，以及多个跨域事务与 Apply/撤权状态耦合。
- 推荐先做纯移动，再做绑定算法统一和 Context API 收敛；这两项必须独立测试、独立验收。
- 本批仍为审计与方案，不代表已开始或完成生产代码拆分。


## 批次 104 — Proxy-Agent 授权替换事务原语收敛（2026-12-29）

### 实施范围
- 将单代理替换与多代理批量替换收敛为同一事务原语 replaceProxyAgentBindingsTx(ctx, tx, proxyIDs, normalizedCodes, revokeResultMessage)。
- CreateProxyWithAgentBindingsContext、UpdateProxyWithOptionalAgentBindingsContext 和 ReplaceProxyAgentBindingsBatchContext 共用代理行、凭据、稳定身份、授权边行锁定顺序；代理 ID 统一排序并拒绝重复/无效值。
- 统一旧授权集合发现、凭据/身份验证、锁定后重读、no-op 判断、授权边替换、按 Agent 聚合 revision 更新、撤权 Outbox 和 pending Apply 失效；批量请求仍在单个 PostgreSQL 事务内全有或全无。
- 撤权事件复用 enqueueProxyGrantRevocationWithMessage；保留单代理原有 Apply result_message，批量替换与代理删除继续使用默认文案。新增 grant 仍只递增 authorization_revision 并失效 pending Apply，不创建 revoke epoch/outbox。
- 保留 UpdateProxyWithOptionalAgentBindings 的 nil 语义：nil 仅更新代理资料、不触碰授权；非 nil（包括空 slice）表示执行完整授权替换。

### 行为合同与测试
- 保留代理行 → credential → stable identity → active binding row 锁顺序；Agent 删除仍由 credential → identity → binding 协调路径串行化。
- 单代理撤权每 Agent 一个 outbox 事件；批量撤权按 Agent 聚合全部被撤销 proxy IDs，升序去重；每次有效集合变更每 Agent 只递增一次 revision。
- no-op 不推进 revision、不创建 outbox、不失效 pending Apply；未注册 Agent、缺失凭据、重复/非法 machine code、无效/重复 proxy ID 继续拒绝。
- 新增 CreateProxyWithAgentBindings 和 UpdateProxyWithOptionalAgentBindings nil/非 nil 语义测试；保留既有原子性/no-op 测试、PostgreSQL 并发、撤权重注册、outbox 聚合与 proxy deletion tests。
- 最新 HEAD 必须验证 PostgreSQL 17 全量测试、Race、授权相关 PostgreSQL integration tests、Installer、Browser Acceptance 和完整 8 项 PR workflow。PostgreSQL 环境缺失导致 Skip 时必须明确列出，不计为集成通过。

### 验收边界
- 不更改 HTTP/API、前端、数据库 schema、WebSocket 协议、Apply Repository 状态机或部署行为。
- 最新 HEAD CI 未完成前不将本批标记为通过；PR #691 继续 Draft/Open，不合并、不部署、不发布、不操作真实 Agent。


## 批次 105 — Store Context API 覆盖收敛（2026-12-29）

### 实施范围
在保持现有无 Context 方法签名兼容的前提下，为此前仍直接使用无上下文数据库调用的 Store 操作补充 Context 入口；所有旧入口改为委托对应 Context 方法，默认仍使用 `context.Background()`，本批不擅自把调用方切换到 request context。

- `store_users.go`：新增 `CountUsersContext`、`CountEnabledAdminsContext`、`CreateUserContext`、`CreateInitialAdminContext`；旧方法委托新方法。
- `store_settings.go`：新增 `DeleteSettingsContext`；事务通过 `BeginTxx(ctx)` 创建，删除语句使用 `ExecContext`。
- `store_node_config.go`：新增 `SaveNodeConfigContext`、`SaveNodeConfigsContext`、`SaveNodeConfigsIfUnchangedContext`、`SaveNodeConfigIfEmptyContext`。批量保存仍在单个事务中按 machine_code 排序，全量失败回滚；乐观批量保存仍逐行比较旧 YAML，任一冲突回滚整批；单节点显式保存仍与 pending Apply 失效保持同一事务。
- `store_proxies.go`：新增 `GetProxyContext`、`CreateProxyContext`、`UpdateProxyContext`；SQL 查询/写入使用 Context API，JSON 序列化、MachineCode 清空、Mode 默认值、RowsAffected 与错误语义保持不变。
- 新增 `store_context_api_test.go`：使用已取消的 Context 验证新增读写入口返回取消错误，覆盖用户计数/创建、初始管理员创建、设置删除、NodeConfig 单条/批量/乐观批量/空配置初始化及代理读取/创建/更新。

### 调用者与兼容策略
- 已盘点旧 API 的主要同步调用边界：初始化/启动路径（管理员用户计数与创建）、恢复校验路径（启用管理员计数）、HTTP 管理后台代理与 NodeConfig Handler，以及配置生成/测试 fixture。
- 本批只建立可取消的 Store API 与旧入口委托，不批量改写上层调用者；后续按 request 生命周期逐个迁移 Handler/同步服务调用，后台任务继续显式使用其自身生命周期 Context。
- 实例 CRUD 已在此前拆分中提供 Context 方法，无需重复改动。
- 不改变 API/JSON、SQL 业务条件、代理授权、Apply V2 状态机、NodeConfig 审批/失效语义、数据库 schema 或事务原子性。

### 验收状态
- 代码与新增取消测试已提交到 `dev`，继续沿用 PR #691。
- 必须以本批台账提交后的最新 HEAD 检查 Go 全量测试、Race、PostgreSQL 17、go vet、Installer、Browser Acceptance 及适用的完整 PR workflows；CI 完成前不标记通过。
- 本批未合并 PR、未部署、未发布镜像、未操作真实 Agent。


## 批次 80 — 四主题卡片表面与文字对比度修复（2026-12-29）

### 审计发现
- app.css 中仍有多处旧版浅色固定样式：实例面板、Docker 移动卡片、远端节点移动卡片、Docker/远端 Mihomo 表格容器、Docker 批量工具栏及表格表头。
- admin-theme.css 已将通用卡片映射到主题变量，但上述组件未全部纳入主题覆盖；深色主题下容器继承浅色主题文字变量（浅色文字），同时背景仍可能保持 #fff 或浅色渐变，造成低对比度/白字白底。
- 另有卡片内部标题、指标值、辅助说明和表格表头使用固定颜色，无法随主题切换。

### 实施方案
- 不改业务逻辑、API、数据结构或组件结构；不全局反转文字颜色。
- 在 admin-theme.css 的主题层为受影响的卡片/表格/工具栏统一使用 --theme-surface、--theme-muted、--theme-text、--theme-sub、--theme-border、--theme-brand。
- 主文字、辅助文字、表格表头、悬停态分别使用语义 token；保留状态徽标自身的成功/警告/错误语义颜色。
- 增加样式合同测试，防止旧版浅色固定背景再次覆盖主题变量。

### 本批范围与验证
- 变更文件：server/web/admin-theme.css、scripts/tests/admin-ui-style-contract.test.py、本台帐。
- 仅追加主题覆盖和静态合同断言；不修改 app.css 现有布局与组件行为。
- 待执行 Python 样式合同测试、完整相关 CI 和真实浏览器四主题/桌面移动视口验收；未完成前不得宣称视觉验收通过。
- 本批未合并、未部署、未发布。


### 补充审计：管理员账户菜单（2026-12-29）
- 用户补充指出账户菜单同样存在深色主题对比度问题。
- 管理员账户菜单使用 Element Plus Dropdown，弹层会 Teleport 到应用节点之外；仅依赖应用内部 `[data-s5m-theme]` 后代选择器不够稳健，无法保证弹层始终继承主题上下文。
- 已在账户 Dropdown 上按当前 `theme` 绑定独立 popper class，并为经典浅色、深色专业、柔和灰白、蓝色科技四种主题定义菜单表面、文字、边框、悬停和分隔线颜色；不改账户菜单命令、密码修改或退出登录行为。
- 已增加 HTML/CSS 样式合同断言；仍需等待 PR #696 全部 CI 和浏览器验收完成。


## 批次 106 — Agent WebSocket config.unchanged 生命周期校验修复（2026-12-29）

### 根因与影响
- Master 在 Agent 已持有最新激活配置且 SHA-256 相同时，合法返回 `config.unchanged`，其 `config_generation` 必然等于 Agent 当前已激活 generation。
- Agent WebSocket 会话此前在按响应类型分派前，对所有非 fatal 响应统一调用 `validateAgentConfigGenerationForLifecycle`。Managed 状态要求新 generation 严格大于已激活 generation，因此把合法 unchanged 响应误判为重放并断开 WebSocket。
- 生命周期模块已经具备 `validateAgentUnchangedConfigForLifecycle`，但校验顺序使专用分支无法正常到达。该故障发生在配置健康检查通过之后的协议响应校验阶段，不是 Mihomo YAML 健康检查失败。

### 修复
- 新增 `validateAgentConfigResponseForLifecycle`，按 WebSocket 响应类型选择生命周期规则：
  - `config.unchanged`：generation、Applied/Acknowledged/Activated generation、当前 Managed 状态及 SHA-256/LastKnownGood 必须与本地持久化激活快照完全一致。
  - 其他响应（包括 `config.sync` 与事务收据响应）：继续走原有严格 generation 校验，Pending 仅允许精确事务恢复，Managed 不接受小于或等于当前 generation 的新 Apply，Locked 仍要求失败收据确认与显式更高 generation 恢复。
- WebSocket 会话在响应分派前调用新的响应类型路由校验；删除 unchanged 分支的重复校验，保留成功后清除同步错误并发送 unchanged ACK 的既有行为。
- 不重置 generation、不放宽新策略版本条件、不改变 Master/WebSocket 消息合同、不绕过 Pending/Locked/fail-closed 状态机。

### 回归测试
- 新增 Managed generation 2 的响应类型路由测试：精确相同 generation+digest 的 `config.unchanged` 被接受；错误 digest 和旧 generation 被拒绝；相同 generation 的 `config.sync` 仍被拒绝；严格更高 generation 的 `config.sync` 仍被接受。
- 验收命令：Agent 全量 Go 测试、Go Race、go vet；随后运行 PR 对应完整 CI workflow。CI 必须以包含代码、测试和本台账的最终 HEAD 为准，逐项记录可点击链接；未完成前不标记通过。

### 边界与状态
- 仅涉及 Agent WebSocket 响应生命周期校验、生命周期单测和本开发台账；不修改 Server、数据库、配置生成、Mihomo 运行参数或生产部署。
- 分支：`fix/agent-config-unchanged-generation`，目标：`dev`。不合并到 `main`，不部署、不发布镜像、不操作真实 Agent。
- 当前为代码准备阶段；测试与 CI 结果待实际执行。


### 6.70 代理列表空数据响应格式修复（2026-12-29）

#### 故障与根因
- 管理后台代理模块通过 Browser WebSocket RPC 调用 `proxies.list.get`，并按协议要求将 `request.result.data` 作为代理数组读取。
- Server 的 `handleListProxies` 将 Store 返回的切片直接 JSON 编码；当数据库没有代理记录时，`ListProxiesContext` 返回 nil slice，JSON 编码结果为 `null`，而非数组 `[]`。
- Browser WebSocket RPC 正确把 HTTP 成功响应体放入 `data`，因此前端严格数组校验触发“服务器返回的代理列表格式无效”。这是空代理库存时的 API 响应合同缺陷，不是代理记录损坏，也不是 WebSocket envelope 层级错误。

#### 修复
- `handleListProxies` 在序列化前将 nil 切片规范化为空的非 nil `[]Proxy{}`，保证空集合稳定返回 JSON `[]`；非空列表及 Agent 授权字段保持原样。
- 新增 `TestHandleListProxiesReturnsEmptyArrayWhenInventoryIsEmpty`，验证空库存时 HTTP 200 且响应体严格为 `[]`。
- 变更提交：`f78c6a6ca65966a600b24b57f5f7cdf22828627a`（API 修复）；`d3190ee3615f53892da7ee6cf32dbb4f7e9f7579`（回归测试）。

#### 验证边界
- 已完成代码提交与回归测试用例新增；尚未据此声称测试或 CI 已通过。需在最新 dev HEAD 检查 Server Go/PostgreSQL 17、Race/Vet、Installer Validation 与 Admin Browser Acceptance 的实际结果。
- 继续沿用 PR #691 / dev；不新开 PR、不合并 main、不部署、不发布、不操作真实 Agent。


## 批次 107（main 侧）— PostgreSQL restore 取消与维护连接中断故障注入（2026-12-30）

### 审计基线与现状
- 审计 HEAD：`3f5ca9c3f14b85dc4a8c1e7f97eba50a9828f962`，执行分支：`main`。
- 批次 63 已覆盖 catalog 查询/扫描/迭代/关闭错误、持久化阶段崩溃恢复、第二次启动幂等、活动数据库连接 fail-closed、权限拒绝和回滚失败时 Store 保持关闭。
- 复核发现 `TestPostgresRestoreRecoveryContextSurvivesRequestCancellation` 只证明请求取消后独立 recovery context 仍可用；尚未直接验证恢复已经取得 advisory lock、读取 catalog 后再收到取消的行为。
- 现有子进程 crash tests 覆盖进程退出，不等价于 PostgreSQL maintenance backend 在恢复过程中被断开；缺少该断连边界下 journal 与数据库目录保持不变的直接回归。
- 旧的 `TestPostgresRestoreStartupRecoversUnambiguousCatalogStates` 已在 `d6bc212a413fe0279d5053bec0ca8c55fc3483e5` 删除：其状态矩阵与 `TestPostgresRestoreRecoveryReconcilesCrashBoundaryCatalogStates` 重复，且旧 fixture 在 Race CI 中出现瞬时活动连接误报。新测试保留在专用 recovery fixture 中；不得恢复旧重复测试，也不得放宽生产活动连接门禁。
- 基线 Main Branch Validation：[#52634530742](https://github.com/Tony855/S5M-Master/actions/runs/52634530742)，HEAD `3f5ca9c3f14b85dc4a8c1e7f97eba50a9828f962`，三个 Job 全部成功（Master PostgreSQL 17/Race/Vuln/Vet/Build、Agent Race/Build、Admin JS/样式合同）。

### 本批方案
1. 使用现有 `restoreRecoveryFixture` 和真实 PostgreSQL 17，不修改生产恢复状态机。
2. 在 `candidate_promoted` 目录状态下先取得与生产相同的 advisory lock，并读取 catalog 快照。
3. 取消 recovery context 后直接调用恢复协调器，断言恢复立即 fail-closed，journal 原样保留，target/candidate/retained 的存在状态、allow_connections 和数据标记均不变化。
4. 另一个测试在 catalog 快照读取后，通过 `pg_terminate_backend` 真实终止 maintenance backend，再调用恢复协调器；断言连接错误不会被当作成功，journal 与数据库目录均保持原样。
5. 在读取 catalog 快照后模拟外部数据库重命名，验证陈旧快照不能驱动错误恢复或清理 journal。
6. 不注入生产代码开关、不跳过 Race、不降低超时或活动连接门禁；现有子进程 crash、第二次启动幂等、活动连接和 catalog 故障测试继续保留。

### 实施与验收
- 新增 `assertPromotedRestoreFixtureUnchanged`、`TestPostgresRestoreRecoveryCancellationPreservesJournalAndCatalog`、`TestPostgresRestoreRecoveryMaintenanceConnectionLossPreservesJournalAndCatalog`、`TestPostgresRestoreRecoveryRejectsStaleCatalogSnapshot`，仅扩充 `server/internal/app/postgres_restore_recovery_postgres_test.go`。
- 代码与台帐同批提交；新 HEAD 的 PostgreSQL 17 全量测试、Race、go vet、Server CI 与 Main Branch Validation 未完成前，不标记本批通过。
- 不改变恢复生产逻辑、数据库 schema、安装脚本、HTTP/API；不部署、不发布、不操作真实 Agent。
- 真实 Staging 安装升级/回滚、生产数据库负载仍属外部验收，不由 CI fixture 代替。


### 批次 107 CI 诊断补记
- 首轮新测试运行 [Main Branch Validation #52635746181](https://github.com/Tony855/S5M-Master/actions/runs/52635746181) 在 Master PostgreSQL 全量测试阶段失败，Agent 与 Admin 两个 job 成功。
- 失败原因均在测试夹具：取消 recovery context 同时影响了持锁连接，pgx/database/sql 返回 `driver: bad connection`；maintenance-disconnect 用例尝试连接一个按场景正确设置为 `ALLOW_CONNECTIONS=false` 的 retained 数据库读取标记。
- 修正：持锁/读取 catalog 使用独立 `lockCtx`，仅取消 `recoveryCtx`；新增 `readRestoreRecoveryMarkerPreservingAllowConnections`，仅在断言数据标记时短暂启用 retained 数据库连接，并用 defer 恢复原禁连状态。
- 该失败没有证据表明生产恢复逻辑应放宽；不修改 `postgres_restore_recovery.go`，不改变活动连接门禁。


### 批次 107 第二轮 CI 诊断补记
- [Main Branch Validation #52636666384](https://github.com/Tony855/S5M-Master/actions/runs/52636666384)：Agent Race/Build 与 Admin JS/样式合同通过；Master PostgreSQL 全量测试只剩陈旧快照测试的断言读取失败。
- 取消场景与 maintenance backend 真实断连场景均已通过。剩余失败发生在陈旧快照测试读取 retained 数据标记时，遗漏调用临时开放连接的测试辅助函数；PostgreSQL 正确拒绝了对 `ALLOW_CONNECTIONS=false` 数据库的直接连接。
- 修正该测试读取路径，保持 retained 数据库禁连状态在断言前后不变；不修改生产恢复逻辑。


## 批次 107 — PostgreSQL restore 取消与维护连接中断故障注入（2026-12-30）

### 审计基线与现状
- 审计 HEAD：`3f5ca9c3f14b85dc4a8c1e7f97eba50a9828f962`，执行分支：`main`。
- 批次 63 已覆盖 catalog 查询/扫描/迭代/关闭错误、持久化阶段崩溃恢复、第二次启动幂等、活动数据库连接 fail-closed、权限拒绝和回滚失败时 Store 保持关闭。
- 复核发现 `TestPostgresRestoreRecoveryContextSurvivesRequestCancellation` 只证明请求取消后独立 recovery context 仍可用；尚未直接验证恢复已经取得 advisory lock、读取 catalog 后再收到取消的行为。
- 现有子进程 crash tests 覆盖进程退出，不等价于 PostgreSQL maintenance backend 在恢复过程中被断开；缺少该断连边界下 journal 与数据库目录保持不变的直接回归。
- 旧的 `TestPostgresRestoreStartupRecoversUnambiguousCatalogStates` 已在 `d6bc212a413fe0279d5053bec0ca8c55fc3483e5` 删除：其状态矩阵与 `TestPostgresRestoreRecoveryReconcilesCrashBoundaryCatalogStates` 重复，且旧 fixture 在 Race CI 中出现瞬时活动连接误报。新测试保留在专用 recovery fixture 中；不得恢复旧重复测试，也不得放宽生产活动连接门禁。
- 基线 Main Branch Validation：[#52634530742](https://github.com/Tony855/S5M-Master/actions/runs/52634530742)，HEAD `3f5ca9c3f14b85dc4a8c1e7f97eba50a9828f962`，三个 Job 全部成功（Master PostgreSQL 17/Race/Vuln/Vet/Build、Agent Race/Build、Admin JS/样式合同）。

### 本批方案
1. 使用现有 `restoreRecoveryFixture` 和真实 PostgreSQL 17，不修改生产恢复状态机。
2. 在 `candidate_promoted` 目录状态下先取得与生产相同的 advisory lock，并读取 catalog 快照。
3. 取消 recovery context 后直接调用恢复协调器，断言恢复立即 fail-closed，journal 原样保留，target/candidate/retained 的存在状态、allow_connections 和数据标记均不变化。
4. 另一个测试在 catalog 快照读取后，通过 `pg_terminate_backend` 真实终止 maintenance backend，再调用恢复协调器；断言连接错误不会被当作成功，journal 与数据库目录均保持原样。
5. 不注入生产代码开关、不跳过 Race、不降低超时或活动连接门禁；现有子进程 crash、第二次启动幂等、活动连接和 catalog 故障测试继续保留。

### 实施与验收
- 新增 `assertPromotedRestoreFixtureUnchanged`、`TestPostgresRestoreRecoveryCancellationPreservesJournalAndCatalog`、`TestPostgresRestoreRecoveryMaintenanceConnectionLossPreservesJournalAndCatalog`，仅扩充 `server/internal/app/postgres_restore_recovery_postgres_test.go`。
- 代码与台帐同批提交；新 HEAD 的 PostgreSQL 17 全量测试、Race、go vet、Server CI 与 Main Branch Validation 未完成前，不标记本批通过。
- 不改变恢复生产逻辑、数据库 schema、安装脚本、HTTP/API；不部署、不发布、不操作真实 Agent。
- 真实 Staging 安装升级/回滚、生产数据库负载仍属外部验收，不由 CI fixture 代替。


## 批次 107（dev 侧）— Agent A+ 持久在线与 Master 事件驱动配置交付审计（2026-12-29）

### 107.1 审计基线与分支事实

- 审计仓库：`Tony855/S5M-Master`；审计分支：`dev`。
- 审计 HEAD：`6166415bfa53e27ae2e78c134cf4c17bbe384c29`。
- 当前 `main` HEAD：`00ac1ed263e66f17a3fb9c0e7ceaa506ad1c729e`；`dev` 已包含该 main 提交，两个分支当前文件树一致。
- 历史 PR #691 已于 2026-12-29 合并到 main（merge commit `d7241afcc1fb06cbf5153d43baaab44cd2fa6f4d`），不能继续作为本批待合并 PR。当前 A+ 变更必须先提交到 dev，再创建新的 dev→main PR，CI 通过后合并。
- 本批只进行代码/协议审计和方案入帐；本条记录本身不代表 A+ 已实施或已通过测试。

### 107.2 当前调用链与已确认事实

**Agent 侧**
- `agent/control_plane_reconnect.go:runAgentControlPlaneLoop`：Agent 主动建立 WSS；认证/连接失败后指数退避并带随机抖动重连；HTTP health probe 仅诊断，不承载配置、命令或心跳回退。
- `agent/control_plane_session.go:runAgentWebSocketSession`：读取 welcome 后，启动独立 telemetry publisher 和 controller-route refresh goroutine；主协程仍按顺序执行 heartbeat → 等待 heartbeat.ack → config.request → 等待配置响应 → Apply/ACK/Activated → 命令/撤权相关交换。
- Agent 心跳成功确认后才标记连接已连接；配置请求仍由 Agent 在每轮会话主循环主动发起。收到 `config.not_approved` 不会关闭控制连接，但没有 Master 主动事件消费器。
- 当前读写结构是同步 request/response，不是通用异步消息分发器。直接增加 Master 异步帧而不先改造 Agent 单读者/消息分派，会造成 welcome/heartbeat/config/command 的响应错位风险。

**Master 侧**
- `server/internal/app/agent_websocket_session.go:handleAgentWebSocket`：认证后注册当前 session；同一 Agent 新连接会替换旧 session；旧 session 关闭；每个 heartbeat 和业务请求都做 session-generation/current-session fencing 与授权复核。
- `agentWSConnection` 当前有连接取消、machine_code、后台 worker waitgroup 和独立 telemetry queue；没有 config-available 通知队列/唤醒机制。
- `server/internal/app/agent_websocket.go`：服务端每 30 秒 Ping；Pong/read deadline 使用 5 分钟 TTL。Agent welcome 的 heartbeat interval 为 30 秒。
- `handleAgentWebSocket` 当前将 heartbeat 状态持久化到 `agent_lastseen_<machine_code>` / `agent_status_<machine_code>`，持久化成功后才返回 `heartbeat.ack`。
- `server/internal/app/agent_websocket_apply.go:sendAgentWSConfig`：仅在收到 Agent `config.request` 后读取 pending immutable snapshot，并做 policy review、generation/lifecycle、request ID 和摘要校验，再返回 `config.sync` / `config.unchanged` / `config.not_approved`。
- 管理员 Apply 通过 Browser WebSocket RPC 调用 `createAgentApplySnapshot`；快照已持久化，但目前没有在快照提交后主动唤醒对应 Agent session 的配置通知链路。
- Pending Apply snapshot 本身已是持久化的权威事实来源；可用它实现离线/重启后的恢复对账，不应仅依赖内存事件队列，也不必在没有明确收益前引入重复的 outbox 数据表。

### 107.3 已确认缺口与风险分级

1. **P1 — 配置交付仍是周期性 Agent pull。** 每轮会话均主动发送 `config.request`；Master 不会在管理员 Apply 提交后立即发送 `config.available`。这与已批准的 A+ 目标不符。
2. **P1 — 协议缺少异步消息分发。** Agent 主循环使用单一同步读者等待特定响应；直接添加异步通知可能被错误解析为 heartbeat/config/command ACK。必须先建立每连接唯一读者、按消息 ID/类型分发响应，以及安全的单写者机制。
3. **P1 — Apply 事件没有连接级唤醒。** Master session registry 仅管理连接/遥测，没有 per-session config notification signal；Apply snapshot 创建成功后没有即时通知活动 session。
4. **P1 — 恢复对账需要成为明确连接生命周期步骤。** 新连接/重连后必须主动检查数据库中最新 pending snapshot，而不能假设断线期间的内存通知仍存在；通知重复必须幂等。
5. **P1 — 在线判断存在两个时间窗口。** WebSocket Ping/Pong read TTL 为 5 分钟；Apply 下发前另要求 Master 最近心跳不超过 90 秒（允许 -30 秒时钟偏差）。这两个窗口服务于不同目的，但目前没有统一状态模型解释其差异。不得直接把其中一个阈值机械改成另一个。
6. **P2 — 在线状态与业务健康必须分开。** Ping/Pong、持久化 heartbeat、telemetry freshness、配置 Activated、Mihomo readiness 各自表达不同事实；UI 不得用一个 Online 字段替代全部状态。
7. **P2 — 会话替换与关闭路径已有较强 fencing。** 新 session 替换旧 session、旧连接关闭、heartbeat/request 检查当前 session；本批不应另建第二套 session generation 或破坏既有 lock ordering。
8. **P2 — 遥测已经使用独立 publisher/持久化 worker。** 配置通知不得复用 telemetry queue，也不得让 telemetry DB 写入阻塞心跳/控制消息。
9. **P2 — 命令与撤权目前通过同一持久连接但各自有协议/持久化处理。** A+ 必须保持命令 ACK、授权撤权 lease/ACK、Apply ACK/Activated 彼此独立，不可把 config.available 当成通用 command。

### 107.4 A+ 目标实现顺序

**阶段 A：协议读写基础（先完成，不改变业务语义）**
- Agent 每条连接建立唯一读者和有界消息分发器；welcome、heartbeat ACK、config response、command response、authorization revocation response 按 type/id 路由。
- 保留每连接单写者/写锁，所有业务写入和 telemetry 写入串行安全；Ping/Pong control frame 继续使用 Gorilla 允许的并发控制写路径。
- 对未知消息、重复/错序响应、超大帧、超时、连接关闭和旧 binding generation 建立明确处理规则。
- 保留现有同步事务语义、错误脱敏、超时、fail-closed 与 Apply V2 状态机。

**阶段 B：持久化快照驱动通知**
- 管理员显式 Apply 创建 immutable snapshot 并成功提交后，按 machine identity 查找当前 session，发送轻量 `config.available`（request ID、generation、SHA-256；不携带 YAML）。
- 通知仅用于唤醒，不作为授权或配置数据事实来源；Agent 收到后仍发送带目标 generation/request ID 的 `config.request`。
- Master 再次从 PostgreSQL 读取 pending snapshot，并重新验证 session identity、授权 revision、policy review、generation fence 和摘要后才交付 YAML。
- 同一 generation 的重复通知幂等；并发 Apply/撤权/配置变更必须由既有 policy mutation lock、per-Agent command lock 和 PostgreSQL Apply Repository fence 处理。

**阶段 C：离线/重启/竞态恢复**
- Apply 快照持久化后若 Agent 离线，保留 pending snapshot；不要求内存通知存活。
- Agent 新连接注册并完成首个可信 heartbeat 后，Master 查询最新 pending snapshot；存在则立即发 `config.available`。
- 通知发送失败/连接关闭时不删除快照、不推进 ACK/Activated、不标记 Apply 失败；重连后重新对账。
- Agent 收到过期 generation 通知时不直接应用；必须重新请求，Master 返回数据库当前有效快照或明确拒绝。
- 测试覆盖 Apply 与断线同时发生、通知与 session 替换竞态、Master 重启、Agent 重启、重复通知、授权撤销与 Apply 并发。

**阶段 D：在线状态与后台投影**
- 明确 Online / Degraded / Offline / Unknown 计算所需事实来源：当前认证 session、最近服务端 heartbeat、Ping/Pong/read deadline、Master 心跳处理/数据库健康。
- telemetry freshness、Apply state、Activated generation、Mihomo readiness 单独投影，不反向覆盖连接状态。
- Master 自身不可可靠判断时返回 Unknown，不批量把 Agent 标记 Offline；旧 session 的 close 事件不得覆盖新 session 状态。
- 心跳 TTL、在线租约和 Apply freshness threshold 先依据代码/负载/测试确定，再决定是否调整；保留服务端收到时间，不信任 Agent 本地时钟。

### 107.5 测试与 CI 验收门槛

- Agent：消息分发单测、并发 reader/writer、响应错序/未知帧、config.available 唤醒、重复通知、断线重连对账、旧 binding/session fencing、race。
- Master：Apply snapshot commit 后即时通知、离线不丢通知、重连补通知、通知写失败、session superseded、Apply/撤权并发、pending snapshot 仍为唯一权威数据来源。
- PostgreSQL 17：确认 pending snapshot 持久化、事务提交/失败边界、撤权和策略变更使旧 pending snapshot 失效；不得用 SQLite 替代 PostgreSQL 并发/锁测试。
- 全量：Agent Go tests/Race/Vet；Server PostgreSQL 17 full tests/Race/Vet/govulncheck；Node contracts；Installer Validation；Admin Browser Acceptance；8 项 PR workflow 全部在同一最终 SHA completed/success。
- 真实公网反代长连接 soak、Staging 登录/页面与设备真实在线恢复属于外部验收，未执行不得计为 CI 通过。

### 107.6 当前批次状态

- 代码审计：已完成首轮调用链审查；需在实施阶段补齐完整 Agent session 消息时序、所有写入点、Browser Apply commit 后调用点、状态投影和所有现有测试矩阵。
- 已确认生产代码缺口：Master 事件通知、Agent 异步消息分发、持久化 pending snapshot 的重连对账流程。
- 本条台账提交后，A+ 尚未进入生产代码实施；不得将本批标记为已实现。
- 分支流程：只在 dev 实施；完成并在最终 dev SHA 通过完整 CI 后，创建 dev→main PR；PR 检查通过后合并 main。不得直接把未经验证的 dev HEAD 合并到 main。
- 不部署、不发布镜像、不操作真实 Agent。



## 批次 108（dev 侧）— A+ 协议迁移边界与消息所有权二次审计（2026-12-29）

### 108.1 审计基线与执行状态

- 仓库：`Tony855/S5M-Master`；分支：`dev`；审计 HEAD：`a7901609a8fab1b8a499becf9676f8ee106ef494`。
- 台帐文件当前 blob：`46a2561dfb6d3a1c0bd7d11776b664a6ae0c38c1`。
- 本轮确认该 HEAD 的 GitHub Actions push runs 为空，commit combined status 也没有状态项；因此没有可引用的本批 CI 成功证据。
- 本批仅补充协议迁移边界审计与实施顺序；没有修改 Agent/Master 生产代码，没有运行 Go/Node/PostgreSQL 测试，也没有创建 PR 或合并。

### 108.2 Agent 端消息所有权补充审计

- `runAgentWebSocketSession` 建立主控制连接后，直接读取 welcome；进入会话后主循环通过同步读函数依次等待 heartbeat ACK、配置响应及后续业务响应。
- 同一主控制连接还被独立 telemetry publisher 和 controller-route refresh goroutine 使用；telemetry 是单向消息，但共享该连接的写锁。连接 teardown 必须先 cancel 并 join 这两个 goroutine，之后才能释放连接写锁注册。
- `processAgentCommandWebSocket` 另行建立独立 WebSocket，独立读取 welcome、command deliver、command ACK 确认；它不是主控制连接上的同一读者。迁移时不能把所有 WebSocket 机械合并为一个全局 dispatcher，必须以“每个连接一个 reader owner”为边界。
- `readAgentWSJSON` / `readAgentWSJSONStrict` 是连接读操作的共享入口；调用者分布在主控制会话、命令流程和授权撤权流程。实施前必须逐个确认连接生命周期和调用时序，禁止保留隐藏的直接 `ReadJSON/ReadMessage` 与新 reader pump 并存。
- 首次 welcome 读取也必须由该连接 reader owner 管理，或明确作为 reader pump 启动前的唯一同步读取阶段；两者不能同时读。
- 写入侧现有 `lockAgentWSWrite` 是 per-connection 协调基础。新增 dispatcher 不得创建第二把互不知情的写锁；连接取消后必须 join reader、writer/telemetry、route refresh，再清理连接级注册。

### 108.3 Master 端消息所有权补充审计

- `handleAgentWebSocket` 在认证与 session replacement 后，由单一 handler loop 调用 `conn.ReadMessage` 并解析消息类型；telemetry、heartbeat、config、command、revocation 等均在此入口分流。
- telemetry 是单向输入；Master 对 telemetry 校验失败不会向 Agent 发送 unsolicited error，避免污染 Agent 当前同步等待的响应。这证明异步帧必须明确区分事件与 request/response，不能把所有错误都当作可任意回写的消息。
- Master 已有 session cancel、旧 session 替换关闭、后台 Ping/telemetry worker join 及 per-Agent command lock。配置通知必须加入现有 session 生命周期和锁顺序，不得在第二套 registry 中维护影子连接状态。
- Browser Apply 的 `createAgentApplySnapshot` 成功后目前只返回 request result；该点是未来通知 signal 的唯一合法触发边界。快照创建失败不得发通知；通知失败不得回滚已提交快照或伪造 Apply 失败。

### 108.4 实施顺序修订（对批次 107 阶段 A/B/C 的细化）

1. **连接级 reader owner 与 envelope 类型定义**：先为 Agent 主控制连接实现单一 reader owner；welcome 阶段、同步响应、异步 event 各自定义明确的连接生命周期。为独立 command WebSocket 保留独立 reader owner，不共享跨连接 channel。
2. **请求关联与路由**：明确 heartbeat ID、config request ID、command ID、revocation request ID 的匹配规则。只有匹配当前 pending request 的响应才可结算；未知、重复、过期或错类型响应按协议错误处理，不得被后续请求误消费。
3. **事件队列与容量策略**：config.available 使用独立、有界、可合并的事件通道；同一 machine/generation 的重复唤醒可合并。队列满时不能静默丢弃唯一事实，必须依靠 pending snapshot 重连/周期对账恢复；事件只携带唤醒元数据。
4. **取消与关闭**：reader 阻塞必须由关闭 socket 解除；所有 waiter 收到确定错误；关闭后拒绝新请求；旧 binding generation 的事件不可唤醒新绑定。goroutine 必须全部 join 后再清理连接注册。
5. **Master session signal**：在 `agentWSConnection` 上加入独立 config signal；单一 handler/writer 路径消费 signal 并发送事件，避免后台 goroutine 与同步响应 writer 争用 Gorilla data write。Ping/Pong 仍走 control frame 路径。
6. **快照提交与唤醒**：Browser Apply 只在 immutable snapshot 持久化成功后 signal 当前 session；连接不存在/取消/发送失败时保留 pending snapshot。重连认证并完成可信 heartbeat 后执行数据库对账，再补发当前有效 pending generation。
7. **配置请求仍以数据库为权威**：Agent 收到通知后发起带 generation/request ID 的 config.request；Master 从 PostgreSQL 读取 pending snapshot，并继续执行 policy review、authorization/session fence、generation/lifecycle、digest 校验。通知 payload 不作为配置授权凭据。
8. **状态投影最后实施**：Online/Degraded/Offline/Unknown 只使用服务端可验证的连接与心跳事实；telemetry freshness、Apply Activated 和 Mihomo readiness 独立展示。保留 30 秒 Ping、5 分钟 read TTL、90 秒 Apply heartbeat freshness 的不同语义，除非独立测量证明需要调整。

### 108.5 新增必须覆盖的回归矩阵

- Agent：welcome 与 reader pump 启动边界；heartbeat ACK 与 config.available 交错；config response 与 command/revocation response 错类型；重复/未知 ID；事件队列满/合并；关闭唤醒所有 waiter；旧 binding generation 事件；telemetry 写入与事件并发；route refresh 退出 join；独立 command WebSocket 不受主连接 dispatcher 影响。
- Master：Apply commit 后 signal；commit 失败不 signal；无在线 session；signal 与 session superseded 竞态；通知写失败保留 snapshot；重连先认证再补通知；多次 Apply 只交付数据库最新有效快照；撤权/策略变更使旧 snapshot 不可交付；telemetry 输入期间配置事件不阻塞 heartbeat。
- 并发验证：Agent 与 Server 分别执行 race；PostgreSQL 17 验证 pending snapshot、策略锁和撤权锁的事务边界；禁止用 mock-only 结果替代数据库并发测试。
- 验收仍遵循批次 107.5：Go tests/Race/Vet、PostgreSQL 17、Node contracts、Installer Validation、Admin Browser Acceptance、完整 8 项 PR workflow 必须指向同一最终 SHA 并全部成功。

### 108.6 当前结论

- 已进一步明确：A+ 的核心不是“增加一个消息类型”，而是每连接单读者所有权、响应关联、事件唤醒、session 生命周期和持久化恢复之间的完整闭环。
- 生产代码实施仍未开始；测试、CI、dev→main PR 与 main 合并均未完成。
- 下一批必须先完成 Agent 主连接 reader owner 的最小垂直切片及其测试，再接 Master signal；在 Agent 能正确接收/分流事件前，Master 不得发送 config.available。
- 不部署、不发布镜像、不操作真实 Agent。


## 批次 109 — A+ Agent 主控制连接 reader-owner 迁移前代码定位复核（2026-12-29）

### 109.1 审计范围与证据

本批基于当前 `dev` 文件内容复核以下文件：
- `agent/control_plane_session.go`
- `agent/control_plane_reconnect.go`
- `agent/control_plane_commands.go`
- `agent/authorization_revocation_client_v2.go`
- `server/internal/app/agent_websocket_session.go`
- `server/internal/app/agent_websocket_apply.go`
- `server/internal/app/browser_websocket_session.go`

复核结果确认 A+ 异步事件分发仍未进入生产代码：
- Agent 主控制连接仍直接 `conn.ReadJSON(&welcome)` 读取 welcome；后续 `readAgentWSJSON` 直接调用 `conn.ReadJSON`，`readAgentWSJSONStrict` 直接调用 `conn.ReadMessage`。
- 主控制连接在 heartbeat ACK、配置响应、Apply ACK/Activated、command response 和 authorization revocation response 等阶段仍由同步调用方轮流读取。
- `control_plane_commands.go` 与 `authorization_revocation_client_v2.go` 复用上述读取 helper；实施时必须先区分它们传入的连接是否为主控制连接，不能将独立 command WebSocket 或其他独立连接错误接入主连接 dispatcher。
- 主控制连接仍由独立 telemetry publisher / route refresh goroutine 共享写入路径；关闭时的 cancel/join 顺序必须保留。
- Master 的 `handleAgentWebSocket` 仍由单一 handler loop 直接 `conn.ReadMessage`；`agentWSConnection` 当前初始化 telemetryQueue，但没有 config notification signal。
- Browser `node.config.apply` 仍在 `createAgentApplySnapshot` 成功后仅向 Browser 返回快照元数据；没有触发 Agent session notification。
- `sendAgentWSConfig` 仍以 Agent 发来的 `config.request` 为入口，使用现有 policy mutation lock 与 pending snapshot 校验。

### 109.2 本轮确认的精确实施边界

1. 首个可实施垂直切片只覆盖 Agent **主控制连接**：welcome、heartbeat、config response、Apply ACK/Activated、同连接 command/revocation request-response 的读取所有权必须统一到一个 reader owner。
2. 独立 command WebSocket 保持自己的 reader owner；不得跨连接共享接收 channel 或全局 dispatcher。
3. 现有 `readAgentWSJSON*` 不能在新 dispatcher 启用后继续对同一连接直接读取。应明确连接注册/上下文传递方式，使调用方等待分发结果，而不是保留两套并发读路径。
4. welcome 读取采用单一明确方案：要么 reader owner 从握手后即启动并负责 welcome，要么 welcome 作为 reader owner 启动前唯一同步读取；禁止双 reader。
5. 每个待处理响应必须具备明确的 type 与 request ID 关联；对未知、重复、错类型、过期响应必须返回确定协议错误，不得被后续请求消费。
6. config.available 使用与同步响应分离的有界事件通道；事件合并/队列满时依靠持久化 Pending Snapshot 对账恢复，不能把内存队列当作唯一事实来源。
7. Master 端后续应让唯一 handler/writer 生命周期安全消费 config signal，避免新增后台 goroutine 与现有同步 JSON writer 竞争；Apply snapshot commit 失败绝不发 signal。
8. 重连补通知必须在认证及可信 heartbeat 完成后执行；通知失败不删除 pending snapshot、不伪造 ACK/Activated。

### 109.3 本批状态与验收限制

- 二次代码定位审计：完成。
- Agent dispatcher 生产代码：未修改。
- Master config signal / Apply 唤醒 / 重连对账：未修改。
- 本轮未运行 Go tests、Race、Vet、PostgreSQL 17、Node tests 或 GitHub Actions；不得将代码定位审计记为测试通过。
- 本轮未创建 A+ 实施 PR，未合并 main，未部署或发布镜像。
- 当前连接器能够读取/提交 GitHub 文件，但当前会话没有可用的仓库检出与命令执行环境；因此无法对跨端并发协议重构执行本地编译、Race 和数据库验证。未经这些验证不应提交生产代码或创建声称可合并的 PR。

### 109.4 下一批执行要求

- 必须在具备仓库检出及命令执行能力的环境中，按 109.2 的边界实施 Agent 主控制连接 reader-owner 最小垂直切片，并同步新增 dispatcher 单测、旧 helper 调用点迁移测试、连接关闭/取消/race 测试。
- 在 Agent 单读者分发器完整通过测试前，Master 不得发送 config.available。
- Agent 阶段通过后再集中实施 Master session config signal、Apply commit 唤醒、重连 Pending Snapshot 对账和 PostgreSQL 17 并发测试。
- 之后再做在线状态投影；保留 30 秒 Ping、5 分钟 read TTL、90 秒 Apply heartbeat freshness 的既有不同语义，除非有独立测量与测试证明调整必要。
- 所有代码和测试先落在 `dev`；最终同一 dev SHA 的完整 CI 成功后才创建 dev→main PR 并合并。


## 批次 110 — main 已验证变更同步至 dev 与双分支收敛记录（2026-12-30）

### 110.1 同步范围

- PR [#702](https://github.com/Tony855/S5M-Master/pull/702) 已以 merge commit 合并：main → dev。
- 合并提交：`46547e95bc048111c0d213ae347042e407f5f0ba`。
- 合并前 PR head：`3f5ca9c3f14b85dc4a8c1e7f97eba50a9828f962`；base dev 合并前 HEAD：`4bddc0024358abbc135ee68c6c82e6ab7537bc1d`。
- 本次同步保留 dev 原有台帐批次 107–109，并纳入 main 上已完成的 Agent 主 WebSocket reader/mux、Master 配置通知、管理后台与遥测等已审查变更；没有 squash 或重写两侧提交历史。

### 110.2 最终提交验证

以下 workflow 均针对 PR 最终 head `3f5ca9c3f14b85dc4a8c1e7f97eba50a9828f962` 完成，所有执行中的 Job 最终为 success：
- [S5M-Server CI](https://github.com/Tony855/S5M-Master/actions/runs/52634537861)：PostgreSQL 17 测试、vet、build。
- [Main Branch Validation](https://github.com/Tony855/S5M-Master/actions/runs/52634530742)：Master PostgreSQL 17 / race / vet / build、Admin JS syntax/contracts、Agent unit/race/build。
- [Installer Validation](https://github.com/Tony855/S5M-Master/actions/runs/52634537823)：PostgreSQL 17 test runner、native Server installer、Agent runtime。
- [Admin Browser Acceptance](https://github.com/Tony855/S5M-Master/actions/runs/52634537842)：Chromium 管理后台验收。
- [Multi-arch validation](https://github.com/Tony855/S5M-Master/actions/runs/52634537907)：AMD64/ARM64 no-push 构建。
- [Agent image workflow](https://github.com/Tony855/S5M-Master/actions/runs/52634537886)：Agent source/lifecycle/host-isolation、standard 与 RouterOS image validation；stage/promote/archive/Release 步骤 skipped，未发布。
- [Mihomo DNS integration](https://github.com/Tony855/S5M-Master/actions/runs/52634537817)：成功。
- [Documentation validation](https://github.com/Tony855/S5M-Master/actions/runs/52634537874)：成功。

### 110.3 当前边界与后续

- PR #702 已合并到 dev；这不等于 main 与 dev 已完全一致，仍需把 dev-only 台帐提交通过 PR 同步回 main，并在完成后双向 compare。
- A+ 方案的本次同步包含现有 reader/mux 与通知相关实现及测试；不得将分支同步误报为整个 A+ 方案所有后续状态投影/运行验证工作均已完成。后续仍以最新台帐和代码证据为准。
- 本批未发布 Agent/Server 镜像、未创建 Release、未部署或重启服务、未操作真实 Agent。


### 批次 107 最终验收结果（2026-12-30）
- 最终代码与测试提交：[`42870dadad775ca233d62549a2350567abed0d73`](https://github.com/Tony855/S5M-Master/commit/42870dadad775ca233d62549a2350567abed0d73)。
- [Main Branch Validation #52637314533](https://github.com/Tony855/S5M-Master/actions/runs/52637314533) 在该 SHA 上 3/3 jobs 全部成功：
  - Master PostgreSQL 17：完整测试、Race、govulncheck、go vet、S5M-Server build。
  - Agent：unit tests、Race、build。
  - Admin：JavaScript syntax、contract tests、stylesheet contract。
- 三项新增恢复故障用例全部随 PostgreSQL 17 全量测试通过：请求取消、maintenance backend 断连、陈旧 catalog 快照。
- 本批没有修改生产恢复状态机、安装脚本、数据库 schema 或 API；修复范围为恢复流程故障注入测试及台帐。
- 批次 107 的自动化验收完成。真实 Staging 安装/升级/回滚、生产数据库负载、公网 WebSocket soak 仍需外部环境验证，未标记完成。

## 批次 111 — main 恢复测试后续提交与台帐收敛（2026-12-30）

### 111.1 main 后续提交已同步

- PR [#706](https://github.com/Tony855/S5M-Master/pull/706) 已合并至 dev，merge commit：`21341d00422d43580eb1cc75e3fe2c584a64d14e`。
- 本次 main 同步包含提交 `0a4dea41ad3e5a5008fda860c5d9ffd0a3280233`（journal 时间戳比较）、`d96136b333667f5b8f2132c1716ce33f80d31c2c`（拒绝过期 catalog snapshot）、`71e5e6024403f7b233a7882bf1caadf25eb11a81`（取消与数据库夹具隔离）、`42870dadad775ca233d62549a2350567abed0d73`（安全读取 retained marker）。main 最新提交 `f167bc6c2404ea51da753463cabe2958d6090271` 仅补充这些测试的最终验收台帐。
- 采用双父 merge commit 保留 dev 与 main 历史；main 为第二父提交，dev 为第一父提交。dev 原有 A+ 批次 107–109、批次 110 与 15.20 节均保留。

### 111.2 本轮验证结果

- PR #706 最终 head `230ed5d93d628e260c7eb3b107d28a95f037c139` 的三个检查全部成功：
  - [S5M-Server CI #52638237827](https://github.com/Tony855/S5M-Master/actions/runs/52638237827)：PostgreSQL 17 全量测试、Race、go vet、build。
  - [Multi-arch no-push #52638237810](https://github.com/Tony855/S5M-Master/actions/runs/52638237810)：AMD64/ARM64 构建成功，未推送镜像。
  - [Documentation Validation #52638237829](https://github.com/Tony855/S5M-Master/actions/runs/52638237829)：文档链接检查成功。
- main 代码最终测试 SHA `42870dadad775ca233d62549a2350567abed0d73` 的 [Main Branch Validation #52637314533](https://github.com/Tony855/S5M-Master/actions/runs/52637314533) 三个 Job 全部成功：Master PostgreSQL 17 / Race / govulncheck / vet / build、Agent Race/Build、Admin JS/样式合同。
- 本轮 CI 验证的是测试与文档构建；没有发布镜像或创建 Release。

### 111.3 分支收敛状态

- PR #702、#705、#706 均已合并到 dev；dev 已包含截至 main `f167bc6` 的提交与测试审计结果。
- 本批之后仍需将 dev-only 台帐内容通过 merge commit PR 同步回 main，并在合并后双向比较分支。不得把单向合并或共同祖先存在误报为分支完全一致。
- 不部署、不重启服务、不发布镜像、不操作真实 Agent。

## 批次 112 — main 安装器加固同步与最终回同步准备（2026-12-30）

### 112.1 main → dev 合并

- PR [#710](https://github.com/Tony855/S5M-Master/pull/710) 已合并到 dev，merge commit：`5b95f33e7e308da4e15634f513829124a994fba5`。
- 纳入 main 提交 `4feabb9c83bfe506d866dceae43cb7dc4ca4dc05`：首次 HTTPS 安装证书事务前暂停 Certbot timer，等待正在执行的续期自然结束；状态未知、timer 停止失败或超时均 fail-closed，进入既有 rollback，不强杀续期服务。
- 纳入 main 提交 `0cbcadaadad8441c01eca9b73c45b38f0319cecf`：Installer Validation 增加 main push path filters，并将 Certbot guard helper/test 纳入 Bash syntax 与 ShellCheck。
- 保留 dev 原有 A+ 批次 107–111、批次 110、15.20 节，以及 main 侧批次 108/102 的审计细节。

### 112.2 最终 SHA 验证

- PR #710 最终 head `d5a8ef1f4d687a116470b390d8983adc052468f0` 的适用检查全部成功：
  - [Installer Validation #52641724040](https://github.com/Tony855/S5M-Master/actions/runs/52641724040)：PostgreSQL 17 local runner、native Server installer、Agent runtime 三个 Job 成功。
  - [S5M-Server CI #52641723825](https://github.com/Tony855/S5M-Master/actions/runs/52641723825)：PostgreSQL 17 全量测试、Race、vet、build 成功。
  - [Mihomo DNS integration #52641723870](https://github.com/Tony855/S5M-Master/actions/runs/52641723870)：成功。
  - [Documentation Validation #52641723823](https://github.com/Tony855/S5M-Master/actions/runs/52641723823)：成功。
- main 最新提交 `0cbcadaadad8441c01eca9b73c45b38f0319cecf` 的 [Main Branch Validation #52640920827](https://github.com/Tony855/S5M-Master/actions/runs/52640920827) 三个 Job 全部成功；[Installer Validation #52640920789](https://github.com/Tony855/S5M-Master/actions/runs/52640920789) 三个 Job 全部成功。
- 本批只同步安装器代码/测试/工作流与审计台帐；没有部署、重启、发布镜像、创建 Release 或操作真实 Agent。


- CI path-filter 收尾：将两份审计台帐加入 Installer Validation 的 `pull_request.paths`，使 PR 中的安装器台帐/审计记录变更也触发原生安装器专项验证；与现有 main push path filter 保持一致。该 workflow 合同变更随最终 dev→main PR 一并验证。


- 台帐编号说明：main 与 dev 曾独立推进并使用相同批次编号；本次仅为同号的 main/dev 批次 107、108 标注来源侧，不改变原始记录内容、日期或历史结论。

### 112.3 分支回同步状态

- PR #702、#705、#706、#708、#710 均已合并到 dev；main 当前 HEAD `0cbcadaadad8441c01eca9b73c45b38f0319cecf` 是 dev 的祖先。
- 当前待办只剩将 dev-only 台帐内容经 PR 同步回 main，并在最终合并后双向 compare；不能以单向 ahead/behind 或 merge base 存在替代最终零差异验证。


## 批次 108（main 侧）— 原生安装器 Certbot 续期并发隔离（2026-12-30）

### 审计发现
- 审计基线：main `f167bc6c2404ea51da753463cabe2958d6090271`。
- 首次 HTTPS 安装会快照 Certbot domain lineage、archive、renewal conf、共享 TLS assets 与 deploy hook；失败时恢复这些资源。
- 但在首次 HTTPS 安装的证书资源被修改/回滚期间，原有 `certbot.timer` 未提前暂停。定时续期可能与证书目录快照、Certbot 手动签发或失败回滚并发，造成恢复文件与续期写入竞争。
- 已有 rollback 会恢复 timer 的 enabled/active 状态；本批补上修改证书前的 quiescence barrier，不改变现有 timer 最终状态语义。

### 本批整改
1. 新增 `scripts/lib/certbot-renewal-guard.sh`：先停止 `certbot.timer`，确认 timer 已停止，再读取 `certbot.service` ActiveState；等待正在运行的任务自然结束，默认最多 120 秒。
2. 不对运行中的 Certbot service 执行 kill/stop；无法暂停 timer、状态未知或续期任务超时均 fail-closed，进入既有 rollback。
3. 仅在首次 HTTPS 配置且存在 HTTPS 资源快照时执行 guard；已有 HTTPS 复用路径不改变 Certbot timer。
4. guard 在 rollback trap 已安装后、任何 PostgreSQL 角色/数据库创建前执行；失败时由既有 rollback 恢复安装前 timer enabled/active 状态。
5. 新增可执行 shell 测试，mock systemctl/sleep 覆盖：正在运行的续期自然完成、timer 停止失败、timer 停止后仍 active、续期服务超时、无效等待参数。
6. 扩展 Certbot 回滚静态合同测试，并将新 helper/test 纳入 Installer Validation workflow 与 ShellCheck。

### 边界与后续风险
- 不修改 PostgreSQL 数据恢复算法、Nginx 虚拟主机生成、证书内容、Certbot account、API/schema；不触碰真实主机。
- SIGKILL/断电导致 shell trap 无法执行的跨进程安装恢复仍未由本批解决；当前备份保留和人工恢复边界必须继续单独审计，不能声称支持自动崩溃恢复。
- 需在最终包含代码、测试和台帐的 SHA 上通过 Installer Validation、Main Branch Validation；若主分支推送触发的工作流未包含完整 Installer Validation，应额外触发/验证对应 workflow。


### 批次 108 CI 触发补强
- Installer Validation 原先只由 pull_request path filter 或 workflow_dispatch 触发；直接推送 main 的安装器修复不会自动运行该工作流。
- 增加 main push path filter，覆盖原生安装入口/阶段、Certbot guard、PGDG/APT/Go/PostgreSQL runner、安装器专项测试、工作流自身和两份审计台帐。
- 将 Certbot guard helper 与 mock 测试纳入 ShellCheck；新增 guard shell test 也在 Bash syntax 检查阶段检查。
- 该触发配置通过下一次 main 台帐提交触发 Installer Validation，要求其 head SHA 对齐最终台帐 SHA；本次主分支验证与 Installer Validation 的最终结果分别记录。

## 批次 113 — PostgreSQL 恢复测试夹具连接排空与台帐编号澄清（2026-12-30）

### 113.1 Race 偶发失败处理

- 首轮 Installer Validation [#52644826781](https://github.com/Tony855/S5M-Master/actions/runs/52644826781) 的 native Server installer Job 发现 `TestPostgresRestoreRecoveryReconcilesCrashBoundaryCatalogStates/prepared` 偶发看到 1 个活动连接；生产逻辑按设计拒绝恢复，没有放宽活动连接 fail-closed 门禁。
- 根因处理范围限定为测试夹具生命周期：fixture 创建阶段关闭 marker DB pool 后，测试立即启动恢复检查，缺少对 PostgreSQL 侧连接实际排空的同步点。
- 在每个 crash-boundary 子测试启动恢复检查前，以及第二次启动幂等检查前，调用现有 `waitForNoFixtureConnections` 等待 fixture 数据库连接排空；超时仍明确失败，不跳过活动连接检查。
- 未修改 `inspectPendingPostgresRestoreJournal`、恢复状态机、数据库连接门禁或生产配置。

### 113.2 最终验证

PR [#712](https://github.com/Tony855/S5M-Master/pull/712) 最终 head `59d46e5210391fcb827c44dcd6b9248c68e6f6bd` 全部检查成功：
- [S5M-Server CI #52645642121](https://github.com/Tony855/S5M-Master/actions/runs/52645642121)：PostgreSQL 17 全量测试、Race、vet、build。
- [Multi-arch no-push #52645642131](https://github.com/Tony855/S5M-Master/actions/runs/52645642131)：AMD64/ARM64 构建成功，未推送。
- [Installer Validation #52645642188](https://github.com/Tony855/S5M-Master/actions/runs/52645642188)：local PostgreSQL 17 runner、native Server installer、Agent runtime 三个 Job 全部成功。
- [Documentation Validation #52645642113](https://github.com/Tony855/S5M-Master/actions/runs/52645642113)：成功。

### 113.3 台帐来源标识

- main 与 dev 曾独立编号；已将重号的批次 107、108 标注为 main 侧/dev 侧，保留原始内容和验收结论，避免合并后误读为同一批次。
- PR #712 已合并到 main；该批仅修正测试夹具同步点和台帐标题，不改变生产恢复行为，不部署、不发布、不操作真实 Agent。


## 批次 114 — Native 安装器崩溃恢复架构审计与状态机设计（2026-12-30）

### 114.1 审计发现
- 审计基线：main `d7d19d605bb1399d136a3aa133cba26cd36864cc`。
- 安装入口在 flock 后依次 source 00-preflight、20-transaction、30-runtime、40-https、50-finalize。
- 00-preflight 已在 20-transaction 创建持久化应用备份前修改 PGDG keyring/source、安装 APT 依赖和 Go 工具链、启动 PostgreSQL cluster；其快照位于 `/tmp/INSTALL_TMP_DIR`，仅靠 EXIT trap 恢复。
- 20-transaction 的 BACKUP 虽位于 /var/backups，但路径只存在于当前 Shell 变量；快照尚未完成时没有持久化事务索引。
- 50-finalize 的提交标记 `S5M_INSTALL_COMMITTED=1` 仅在内存中，不存在持久化 commit marker。
- 因而只在 20-transaction 增加 journal 无法覆盖完整事务；必须从 00-preflight 首次副作用之前开始持久化事务记录。

### 114.2 设计决策
- 新增独立设计文档 `docs/audits/native-installer-crash-recovery-design-2026-12-30.md`，定义持久化双阶段事务、状态机、存储布局、启动门禁、恢复不变量与故障注入矩阵。
- 事务目录放在 `/var/lib/s5m-server-installer/transactions/<transaction-id>/`，快照不再依赖 /tmp。
- 状态机：created → preflight_snapshotting → preflight_mutating → application_snapshotting → application_mutating → verifying → committed；异常/崩溃进入 recovery_required，恢复失败或状态不确定进入 manual_intervention_required。
- APT/Go 软件包作为系统依赖单调副作用，不自动卸载；只恢复本安装器拥有且有完整原始快照的配置和服务状态。
- PostgreSQL 资源操作必须持久化 intent、固定隔离数据库名，并在恢复时检查真实数据库 owner/name/allow_connections/连接状态；不能因 marker 缺失就 DROP 资源。
- 先实现 journal foundation 和 fail-closed 启动门禁，再迁移 preflight/application 快照，最后提取幂等恢复器与 crash injection；不把第一阶段误报为完整自动恢复。

### 114.3 本批边界
- 本批完成架构审计与实施顺序设计，尚未修改安装器生产脚本，也未声称具备自动崩溃恢复。
- 下一实施批次先实现持久化 journal foundation、启动门禁和状态迁移测试；在此之前，遇到 SIGKILL/断电留下的半成品仍需人工检查。
- 不部署、不安装/升级真实 S5M-Server、不操作真实 PostgreSQL/Certbot/Nginx、不发布镜像或 Release。

## 批次 115 — Native 安装器持久化事务日志与中断安装启动门禁（2026-12-30）

### 115.1 实现内容
- 新增 scripts/lib/installer-transaction-journal.sh，事务记录写入 /var/lib/s5m-server-installer/transactions/<transaction-id>/；目录 0700、记录文件 0600。
- 记录写入采用同目录临时文件、文件 fsync、原子 rename、目录 fsync；不将事务日志放在 /tmp。
- scripts/install-server.sh 在获取现有 flock 后、加载 preflight 阶段前创建事务 ID 和 active journal；扫描既有事务时，只有 committed / rolled_back 可放行。
- 缺失/损坏状态、未知状态、活动事务、manual_intervention_required 或符号链接事务目录均 fail-closed；提示事务 ID 与证据路径，不删除旧事务或备份。
- 安装阶段记录 installer_running、preflight_mutating、application_snapshotting、application_mutating、runtime_mutating、https_mutating、verifying。
- 正常安装只有在现有服务/HTTPS 健康检查均通过后，才持久化 committed；回滚完整时记录 rolled_back，回滚失败或 preflight 资源恢复失败时记录 manual_intervention_required。
- 新增 scripts/tests/installer-transaction-journal.sh，覆盖创建与权限、phase/status 更新、活动事务阻止重复安装、terminal 状态放行、损坏 journal 与人工介入状态阻止启动。
- 更新独立 finalize nounset 测试，为 finalizer 注入 journal hooks；防止独立测试因未加载 journal helper 而误报失败。
- Installer Validation 将新 helper/test 加入 Bash syntax、ShellCheck 与 main push/PR path filters。

### 115.2 提交与验证
- journal 接入与启动门禁：提交 30503b02e97bac4ebf1493a8e9d59d8f98490269。
- 阶段状态记录：提交 6d517d417288e4b2e00600e30e15ff1f962ce578。
- finalize 测试边界修正：提交 45fcf7ab6819bb925eb03b3dcecf206aef938327。
- Installer Validation #52672433036：在 SHA 45fcf7a 上三个 Job 全部成功；覆盖本地 PostgreSQL 17 runner、原生安装器、Agent runtime。
- Main Branch Validation #52672433062：Admin 与 Agent 两个 Job 已成功；Master PostgreSQL 17 / Race / vet / build 当时仍在运行，不计为完整通过。该 run 的 head 为代码 SHA 45fcf7a，不包含本次台帐提交，最终验收以台帐提交后的 SHA 重新运行结果为准。

### 115.3 严格边界与剩余工作
- 本批实现的是持久化事务身份、阶段标记和中断事务启动门禁；不是自动崩溃恢复。
- journal 当前尚未绑定 preflight PGDG 快照与应用 BACKUP 目录，也没有持久化 PostgreSQL rename/隔离库操作意图；不能据此自动重放现有 rollback。
- 发现未完成事务时会阻止下一次安装并保留证据；当前需要人工核查，尚无自动恢复命令。
- 尚未覆盖真实主机断电、重启和每个写操作边界的 SIGKILL 恢复测试。
- 下一批先把 PGDG/env/cluster 快照从 /tmp 迁入 transaction ID 目录，再把应用备份清单和数据库隔离名称持久化；之后才提取跨进程幂等恢复器。
- 不部署、不运行真实安装、不操作生产 PostgreSQL/Nginx/Certbot，不发布镜像或 Release。

## 批次 116 — Preflight 快照持久化并绑定 transaction ID（2026-12-30）

### 116.1 实现内容
- preflight 快照目录改为 /var/lib/s5m-server-installer/transactions/<transaction-id>/preflight，不再把 PGDG 快照放在 /tmp 临时目录。
- 在旧环境迁移前，先分别快照当前 ENV_FILE 与旧 OLD_ENV_FILE；使用 present/absent 标记区分原始存在状态，并同步快照文件和目录。
- PostgreSQL 17 main cluster 原始 is-enabled / is-active 状态写入持久化 preflight 快照。
- PGDG keyring、source 与 keyring 目录元数据快照写入持久化 preflight/pgdg-state；快照文件完成后执行 sync，再记录 preflight_snapshot_complete。
- journal helper 增加受限名称的 snapshot writer；快照名称不接受路径分隔符或任意文件路径。
- 新增 scripts/tests/server-installer-preflight-journal.py，检查快照目录归属、legacy env 快照顺序、cluster/PGDG 快照标记与持久化同步顺序。
- Installer Validation workflow 将静态合同测试纳入 Bash syntax/test 阶段；push/PR 路径覆盖新测试。

### 116.2 提交与 CI
- 代码提交：754b63a3a0de1b48d3a37ca2c92b725b293de702。
- [Installer Validation #52674172860](https://github.com/Tony855/S5M-Master/actions/runs/52674172860)：针对代码 SHA 754b63a，正在执行；当前 Bash syntax、preflight snapshot contract、finalize nounset、ShellCheck 与既有安装器专项检查已通过，Go tests 与 PostgreSQL 17 runner 尚在运行。
- [Main Branch Validation #52674168440](https://github.com/Tony855/S5M-Master/actions/runs/52674168440)：针对代码 SHA 754b63a，Admin Job 已通过，Master PostgreSQL 17 / Race / vet / build 与 Agent race/build 尚在运行。
- 当前尚未将上述两个 workflow 标记为完整通过；最终以本台帐提交后触发的新 SHA 验证为准。

### 116.3 边界与后续
- 本批只持久化 preflight 证据，不执行自动恢复；未完成事务仍由启动门禁阻止覆盖。
- APT 安装的系统依赖仍按设计作为单调副作用，不自动卸载。
- 现有 preflight EXIT trap 仍是同进程恢复路径；跨进程恢复器尚未实现。
- 下一阶段需要把 application BACKUP 目录、数据库 dump 完整性、数据库隔离名称和资源操作 intent/result 绑定同一 transaction ID；之后才能实现可重复执行的 inspect/apply/verify 恢复器。


## 批次 117 — Agent 设备配置状态自动读取与并发控制（2026-12-30）

### 117.1 审计结论与数据来源
- 基线：dev `04c6a88a8fce96409dca04f3ccd1244e1fb40fd0`。
- `server/web/admin-agents.js` 的 `agentConfigStatus` 在 `agentConfigDetails[code]` 尚无缓存时直接显示“未读取”；原有 `loadAgentConfigDetail` 仅由设备详情中的手动按钮触发，因此首次进入设备管理页容易长期显示“未读取”。
- `node.config.get` 经浏览器 WebSocket 转发到主控服务器的节点配置 HTTP handler，读取主控数据库中保存/生成的配置候选，并非向 Agent 实时读取本地配置文件。因此 Agent 离线不应被直接映射为“配置不可读取”；应将服务器 WebSocket/接口实际返回作为读取结果。
- 配置读取只对已授权设备执行；未授权设备显示“未授权”，避免把权限拒绝误显示为“未配置”。

### 117.2 本批实施方案
1. 进入设备管理页并取得设备列表后，自动读取当前首屏最多 30 台已授权设备的配置状态；使用全局最多 3 个并发请求，避免设备较多时集中冲击 WebSocket/RPC。
2. 选中设备时自动确保该设备配置状态已读取；与列表自动读取共享同一 machine code 的 in-flight Promise，避免重复请求。
3. 已成功读取的结果缓存复用；提供强制重新读取选项，手动按钮明确绕过成功缓存。
4. 继续保留 generation fencing；失效或被替代的请求不得覆盖新状态。错误结果独立显示，不得折叠为“未配置”。
5. 设备离线不阻止读取服务器持久化配置；读取失败以真实请求错误呈现。未授权设备不发起配置读取。
6. 补充模块回归测试，覆盖自动读取、重复请求合并、并发上限、失败与手动重读。

### 117.3 本批边界
- 只改管理后台配置状态投影、读取调度、模板按钮与对应测试/台帐；不改变后端 API、WebSocket 消息类型、配置审批、Apply 或 Agent 协议。
- 不修改配置数据，不自动保存/Apply，不部署服务、不发布镜像、不操作真实 Agent。

### 117.4 首轮 CI 反馈与合同测试修正
- 首轮 [Branch Validation #52783574795](https://github.com/Tony855/S5M-Master/actions/runs/52783574795) 的 Admin 合同测试发现既有 `admin-page-response-contracts.test.js` 仍要求实例列表后仅存在单行 proxy-mode 延迟调用；本批将同一延迟任务扩展为 proxy-mode 与配置状态两项并行调度，因此该静态合同断言需要同步覆盖新增读取任务。
- 这是测试合同与新调度结构不一致，不是配置读取回归；首轮 Admin Agent 管理模块回归测试自身已通过。已将合同断言更新为同时要求保留 proxy-mode 延迟加载并加入配置状态自动加载。
- 首轮 Documentation validation 已成功；Branch Validation 其余 Master/Agent jobs 与 Chromium Admin Browser Acceptance 在首轮记录时仍运行，不能据此标记全量 CI 通过。最终结果以本轮修正后最新 dev SHA 的全部相关 workflow 为准。

- 自动读取回归用例进一步明确区分设备连接与配置数据来源：授权但离线的设备仍应成功读取主控保存配置；未授权设备不发起读取并显示“未授权”。

- 对分页与筛选补齐自动读取触发：设备列表扩大可见范围、筛选结果变化或切回设备管理页时，自动补齐当前可见已授权设备的配置状态；请求仍通过相同去重与 3 并发调度器。

### 117.5 第二轮 CI 反馈与静态合同修正
- 最新 Branch Validation 首轮 Admin 合同测试再次发现旧静态断言将 `loadAgentConfigDetail` 的函数签名固定为 `async (code)`；本批为实现跨页面共享 in-flight Promise 与全局并发队列，已改为返回受控 Promise 的 `(code, options = {})`，所以旧断言需要同步更新。
- 已将合同调整为验证新签名仍请求 `node.config.get`，并新增检查批量调度器及 3 并发上限；不放宽实际行为断言。

- 第三处旧合同位于 `admin-instance-proxy-mode-feedback.test.js`，同样固定要求单行 proxy-mode 延迟加载；已更新为验证 proxy-mode 与配置状态批量读取都保留在实例列表接受后的异步任务中。

### 批次 71 — 遥测采样新鲜度与传输新鲜度分离诊断（2026-12-31）

**审计基线**
- 在 `dev` 当前源码上复核 Agent 采集、Telemetry 发布、Master WebSocket 接收/校验/事件发布、数据库快照节流、浏览器归一化与详情渲染。
- Agent 本机采样 stale 阈值为 1.5 秒（3 × 500ms）；Master/Browser 接收帧 freshness 阈值为 15 秒；二者来源不同。

**已确认缺陷**
- `admin-telemetry.js` 原先将 Agent 的 `telemetry_stale` 与 Master 接收时间过期合并为一个布尔值，没有保留来源。
- 连接详情把所有 stale 且无采集错误的情况都显示为“超过 15 秒未收到新的有效遥测数据”。如果 Master 仍持续收到 Agent 帧、只是 Agent 本机 Mihomo 采样停止更新，说明文案会错误指向传输链路。

**实施范围**
- `server/web/admin-telemetry.js`：新增 `telemetryStreamStale` 与 `telemetrySampleStale`，保留原 `telemetryStale` 兼容字段。
- `server/web/index.html`：按过期来源呈现不同诊断说明。
- `scripts/tests/dashboard-telemetry-freshness.test.js`：覆盖新鲜帧/过期采样与过期传输时间两类场景。
- `docs/audits/agent-telemetry-observability-audit-2026-12-29.md`：记录代码证据、根因边界及现场诊断要求。

**明确不做**
- 不调整 1.5 秒 Agent 采样阈值、15 秒传输阈值、在线判定或 Mihomo 健康判定。
- 不更改 Agent/Master WebSocket 协议，不把 mock/静态审计描述为现场运行时根因。
- 不部署、不重启 Agent、不发布镜像，不修改 `main`。

**验收**
- 先执行遥测 freshness、Admin 页面响应契约、Agent/Master 遥测 Go 测试及 Race，再运行最新 dev HEAD 的完整 8 项 PR workflow。
- CI run 链接、每个 workflow 结论和精确 HEAD 待 CI 产生后补记；未完成前状态为“实施中 / CI 待验证”。


### 批次 71.2 — 遥测 freshness CI 验收记录（2026-12-31）

- 验收 HEAD：`ca8201896cae152e98603359a83deb2185a40c62`（dev）。
- [Branch Validation Run 52869291052](https://github.com/Tony855/S5M-Master/actions/runs/52869291052)：3/3 Jobs 成功。Admin JavaScript syntax、全部 Admin contract tests、stylesheet contract；Master PostgreSQL 17 完整测试、Race、govulncheck、vet、build；Agent unit tests、Race、build 均通过。
- Admin Job 使用工作流中明确指定的 checkout 步骤；Run 元数据显示触发分支为 dev、head SHA 为上述提交。Master/Agent 测试覆盖该次 dev HEAD。
- 结论：代码级 CI 验收通过；浏览器真实交互验收、Agent/Mihomo 故障注入与现场运行时根因确认仍未完成，不得将其标记为现场问题已解决。
- 未部署、未重启 Agent、未发布镜像，未修改 main。


### 批次 71.3 — 遥测故障恢复测试覆盖复核（2026-12-31）

- 对 Agent、Master、Browser 现有测试逐项复核，确认已有采样 stale、缓存保留、secret loader helper、JSON 解码、WS 写失败关闭、Master 非法帧拒绝、telemetry 快照持久化、Browser sequence 去重及 realtime 断开状态保护。
- 发现关键覆盖缺口：生产 `pollMihomoConnections` 闭包没有可注入 HTTP client / secret loader，现有测试未直接覆盖 401/403 secret 轮换、非 2xx、连接拒绝、timeout、超大响应和恢复采样；跨 Master→Browser 的拒收后恢复链路及 browser socket epoch 新帧隔离也未形成完整测试。
- 现有 Chromium smoke 是 no-auth 静态 UI 响应式/交互验收，不等同真实登录后的 Agent 详情端到端验收；最近一次成功运行 SHA `14cfa0a`，本批最新 HEAD 未重新执行该 workflow。
- 下一批在 `dev` 批量完成 Agent poller 可注入测试 seam、HTTP 故障矩阵、Master 拒收后恢复发布、Browser epoch 重置测试；必要时增加隔离登录 E2E fixture。生产默认仍使用回环 Mihomo API，不改变协议和 freshness 阈值。
- 本次为审计与台帐记录，未改生产代码；未部署、未重启、未发布镜像、未修改 `main`。


### 批次 71.4 — 遥测采集与 Master 恢复路径故障注入（2026-12-31）

**Agent poller**
- 将生产轮询逻辑拆为薄包装与依赖显式的内部执行函数；生产仍固定使用 127.0.0.1:8088、2 秒 HTTP timeout 和现有本地 secret loader。
- httptest 新增 secret 401 轮换、HTTP 502、非法 JSON 结构、超大响应、请求 timeout 后恢复、连接失败等闭环测试。
- 该测试 seam 不暴露外部配置入口，不改变生产 Mihomo endpoint、采样间隔或 freshness 阈值。

**Master → Browser 恢复**
- 新增 WebSocket 恢复用例：非法 telemetry 被拒绝后，同一 Agent session 接收下一条合法 telemetry。
- 断言恢复帧的 event sequence 从有效帧计数继续，Browser event queue 收到 agent.telemetry.updated，且有效快照最终持久化。
- 既有 Browser realtime 测试增加 socket onOpen 后首条新 epoch telemetry 的序号重置/接受断言。

**提交与 CI**
- Agent poller seam 与故障矩阵：a807f2d6b62725d69caff461344df5c5d430a03c。
- Browser epoch 测试：62eb48b27fd746248f3706bc1caaf61124934659。
- Master 恢复链路测试：120fa758d5bdbab7926d437ed4eebff12685db74。
- Browser event queue 断言：b8361d4bc3bfa832419c0a05f11726e03732e3f3。
- 前一批最新 SHA 62eb48b 的 [Branch Validation #52871889731](https://github.com/Tony855/S5M-Master/actions/runs/52871889731) 3/3 jobs 全部成功，覆盖 Agent poller seam 与 Browser epoch 测试。
- 当前最终 SHA b8361d4 的 [Branch Validation #52873054277](https://github.com/Tony855/S5M-Master/actions/runs/52873054277) 已触发；本条记录时 workflow 尚在 pending，不能把前一 SHA 的成功结果冒充为当前 SHA 的验收结果。
- 先前 120fa758 的 [Branch Validation #52872945827](https://github.com/Tony855/S5M-Master/actions/runs/52872945827) 尚未完成，随后被最新提交替代；以最终 SHA 的 run 为准。

**边界与剩余缺口**
- 这些是确定性单元/集成测试，不是生产 Agent 的现场采集或公网 WebSocket 实测。
- 尚未构建真实登录后的 Browser E2E；现有 no-auth Chromium smoke 不能替代该验收。
- 尚未证明真实现场遥测过期根因，也未调整采样阈值、传输阈值或 WebSocket 协议。
- 未部署、未重启 Agent/Master、未发布镜像或 Release，未修改 main。

## 批次 118 — Agent 代理授权边界与来源地址分配预览修复（2026-12-31）

### 118.1 审计结论
- `GetAgentSourceRoutingContext` 原查询从全量 `proxies` 开始并对授权表使用 LEFT JOIN，导致未授权代理也进入设备代理分配视图。
- 旧 `Selected` 字段实际表达“已授权”，却被前端当作“已有来源地址分配”；授权关系与来源分配状态混淆。
- `ReplaceAgentSourceRoutingContext` 同时增删 `proxy_agent_bindings`，使来源地址分配页面具备修改代理授权的副作用。
- 预览计划在无新增/释放/调整项目时可能将切片编码为 JSON null；前端模板直接读取 `.length`，可触发 Vue 渲染异常，导致预览结果区域白屏。前端此前也缺少响应结构校验及空结果/错误状态展示。
- 代理授权管理的统一替换逻辑撤销 grant 时没有同步释放对应 active source allocation，可能使配置读取遇到“有效分配但授权不是 active”的 fail-closed 错误。

### 118.2 统一实施内容（dev）
- `source_cidr_view.go`：改为 INNER JOIN 当前 Agent 的 active proxy grant；候选代理只来源于显式授权。`Selected` 改为由 active source allocation 决定，不再把“已授权”误当“已分配”。
- `source_cidr_routing.go`：预览结果的 allocations/added/removed/changed 始终输出空数组而非 null；保存事务只接受当前 Agent 已 active 授权的代理 ID，未授权 ID 在预览和保存两层拒绝。
- `ReplaceAgentSourceRoutingContext`：不再新增或撤销代理授权；只增量替换来源地址分配。授权关系变化仍由独立代理授权管理入口负责。
- `store_proxy_agent_bindings.go`：独立授权管理撤销 grant 时，在同一数据库事务内释放该 Agent 对应代理的 active source allocation，并递增来源路由 revision；失败则整个授权撤销事务回滚。
- `admin-agents.js` / `index.html`：预览响应做结构校验并将可空切片规范化为空数组；增加计算中、错误、零分配结果状态；保存确认文案明确不会新增/撤销代理授权。
- 自动化测试新增授权候选过滤、未授权 ID 预览/保存拒绝、来源分配保存不改变授权、撤销授权同步释放来源分配；Admin 模块测试覆盖 JSON null 空结果的规范化与预览可渲染契约。

### 118.3 验收边界
- 代码已提交到 `dev`；CI 需以本批最后台帐提交对应 SHA 的最新 Branch Validation / Installer / Browser / Documentation workflow 为准。
- 预览白屏的静态根因证据是后端 nil slice 可序列化为 null、前端直接读取 `.length`；真实浏览器交互仍需 CI Chromium acceptance 或登录后 E2E 进一步验收。
- 不调整 Agent/Master WebSocket 协议，不自动 Apply，不部署、不重启服务、不发布镜像或 Release；本批不合并 main。


### 批次 118 浏览器验收补充修复（2026-12-31）
- Chromium 全屏幕/主题验收发现：设备详情模板读取 `sourceRoutingPreviewErrors[machine_code]`，但 `admin-agents.js` 虽已创建并返回该状态，根 Vue `app.js` 的 setup 返回对象遗漏暴露，导致切换到设备详情时 Vue 渲染异常。
- 修复：将 `sourceRoutingPreviewErrors` 加入根 setup 返回对象；在 Agent 管理模块回归测试中增加模板消费与根 setup 暴露契约断言，避免模块内部状态存在但未传递到模板的回归。
- 浏览器验收失败产物：`Admin Browser Acceptance` run `52880503884`，已上传截图及诊断 artifact `18295403949`。修复后需重跑 Chromium 和完整 Branch Validation；通过前不得宣告批次最终验收完成。

- 二次浏览器复验确认首轮补丁只把字段补入了 `adminAgents` 解构，未补入 Vue 根 `setup()` 的最终 `return` 对象；静态断言也因此需要收紧为检查最后的根 setup 返回块。此次进一步修正实际暴露位置，并加强测试，明确防止仅解构但未暴露给模板的假阳性。



## 批次 119 — 代理授权、来源 IP 分配与 Apply 一致性审计（2026-12-31）

### 119.1 审计范围与基线
- 仅审查 `dev`：来源地址池 CRUD、来源分配事务、代理授权替换、配置生成、Profile Apply V2、Agent WebSocket pending snapshot 发送与 ACK/Activated 持久化。
- 关键文件：`source_cidr_pools.go`、`source_cidr_routing.go`、`store_proxy_agent_bindings.go`、`source_cidr_store.go`、`configgen.go`、`template_profile_apply.go`、`agent_websocket_apply.go`、`internal/persistence/postgres/agent_apply.go`。
- 本批为只读审计与台帐记录；未修改业务代码、未部署、未重启、未发布镜像，未修改 `main`。

### 119.2 已确认的数据一致性保护
1. 配置生成先按 `proxy_agent_bindings.state='active'` 获取授权代理，再读取该 Agent 的 active source allocations；分配读取会拒绝无效授权、停用地址池、CIDR 越界、重复分配及网络重叠，并且发现分配引用未授权代理时 fail-closed。
2. 撤销代理授权、释放对应 active source allocation、递增授权 revision / 来源路由 revision、写入撤权 outbox、使 pending Apply 失效均在同一数据库事务内；撤权 outbox 失败会使整个事务回滚。
3. 来源地址分配保存只写分配关系，不修改授权关系；它在同一事务内释放旧分配、写入新分配、使 pending/待激活 Apply 失效并递增来源路由 revision。
4. Profile Apply V2 在候选生成前持有 `policyMutationMu`，候选生成后以 PostgreSQL SERIALIZABLE 事务锁定模板版本并复核版本 SHA、runtime capability；随后在同一事务内通过 Agent 身份行锁、authorization revision、已批准草稿 digest 和生命周期状态 fence 创建不可变 generation，并提交节点配置/模板绑定/历史记录。失败由事务回滚，不会单独留下 generation。
5. WebSocket 配置发送路径在读取 pending snapshot 到写出响应期间持有策略变更锁，避免本进程内策略输入在快照读取与 YAML 写出之间被并发修改；ACK 与 Activated 回执分别以持久化事务确认。

### 119.3 并发风险：数据库锁顺序不统一
- `ReplaceAgentSourceRoutingContext` / 地址池 CRUD 通过 `lockRegisteredAgentTx` 先对 `agent_identities` 执行 `FOR UPDATE`，来源分配随后按代理 ID 排序锁定 `proxies`。
- `replaceProxyAgentBindingsTx` 当前先按代理 ID 锁定 `proxies`，随后按 machine_code 顺序锁定凭据与 `agent_identities`。
- 因此同一 Agent/Proxy 的来源分配事务与授权替换事务存在相反锁顺序：事务 A 持有 Agent identity 等待 Proxy；事务 B 持有 Proxy 等待 Agent identity。PostgreSQL 会检测并中止其中一个事务，造成并发请求失败。
- 当前 HTTP handler 的 `policyMutationMu` 会在单个 App 进程内串行化来源分配保存、代理 CRUD/授权替换与 Profile Apply；这降低了常规单实例 HTTP 路径触发概率，但不是数据库层的全局锁，也不能覆盖多实例部署或绕过 handler 的 Store 调用。因此该锁顺序仍需修正，不能把进程内互斥当作数据库事务锁顺序正确的替代。
- 尚未发现会静默绕过授权或重复分配的证据；该项当前定性为可恢复死锁/请求失败风险，不夸大为已确认数据损坏。

### 119.4 测试覆盖缺口与下一阶段
- 现有来源分配测试覆盖授权过滤、未授权代理拒绝、授权撤销释放分配及 revision 行为；Apply 测试覆盖 generation fence 与事务提交/回滚。但尚未发现专门使用两个 PostgreSQL 并发事务、确定性屏障复现“Agent identity ↔ Proxy”反向锁等待的测试。
- 下一阶段建议统一所有授权/分配写路径的数据库锁顺序，并增加真实 PostgreSQL 并发回归：授权替换 vs 来源分配、授权撤销 vs 来源分配、地址池更新 vs 来源分配；断言操作最终成功/明确冲突、无遗留 active allocation、revision 与 outbox 状态一致。
- 另需补齐配置生成在授权撤销/分配更新并发下的快照一致性测试，以及 Profile Apply 在候选生成、快照提交、WebSocket 写出各故障边界的回滚/失效测试。当前静态审计确认了保护机制存在，但不将其等同于已完成上述并发故障注入。
- 建议修复先统一锁顺序，再运行 PostgreSQL 17、Race、完整 Branch Validation 与 Chromium acceptance；不得仅凭 mock 测试或静态合同断言宣称并发安全。



## 批次 120 — 来源分配与代理撤权数据库锁顺序修复（2026-12-31）

### 120.1 修复内容
- `ReplaceAgentSourceRoutingContext` 不再先锁 Agent identity 再锁代理。
- 新顺序：非锁定读取稳定 Agent ID → 读取当前授权代理集合 → 按代理 ID 升序锁定当前/目标代理行 → 锁定已注册 Agent identity → 验证 identity 未变化 → 重读授权集合并要求与锁前集合一致。
- 代理授权替换路径本来就是先按代理 ID 升序锁代理，再按 machine_code 顺序锁 Agent identity；来源分配现在与其共享 proxy → Agent 的数据库锁顺序。
- 授权集合在锁后发生变化时 fail-closed 返回刷新冲突；未授权目标仍拒绝分配。来源分配事务的 revision、分配行、pending Apply 失效逻辑未改变。

### 120.2 PostgreSQL 并发回归
- 新增 `source_cidr_authorization_lock_order_postgres_test.go`。
- 测试通过独立 PostgreSQL 测试数据库、identity 行锁和 `pg_stat_activity` 等待状态建立确定性锁队列：撤权事务先持有代理行并等待 Agent identity；来源分配必须等待代理行，而不能先占用 Agent identity。
- 释放 identity 锁后，撤权应成功提交；排队的来源分配必须因授权集合变化而 fail-closed；最终断言无 active grant、无 active source allocation，且存在一个 pending revocation outbox 事件。
- 测试需要 Branch Validation 提供的 PostgreSQL 17 环境变量；未配置时按既有集成测试约定 Skip，不得把 Skip 报告为通过。

### 120.3 验证与边界
- 本批改动仅限 `dev`；不修改 `main`，不部署、不重启、不发布镜像。
- 待最新 SHA 的 Go app 测试、PostgreSQL 17 并发测试、Race/Vet/Build、完整 Branch Validation 和 Chromium acceptance 全部完成后，才能标记批次通过。
- 后续仍需独立覆盖多个代理批量授权替换、地址池 CRUD 与分配并发，以及配置生成/Apply 故障边界；本次测试只证明来源分配与单代理撤权共享锁顺序并 fail-closed，不扩大为所有数据库并发路径已全面验证。


## 批次 121 — 配置快照与 WebSocket 下发并发一致性审计（2026-12-31）

### 121.1 审计范围
- 仅审查 `dev` 当前实现：`BuildConfigForMachineContext`、节点配置候选合并、来源地址分配读取/写入、Profile Apply V2、普通 Agent Apply 快照创建、Rollback V2，以及 WebSocket pending snapshot 读取和 `config.sync` 写出。
- 重点验证来源路由 revision 是否参与 Apply fence，以及 pending 快照是否在读取到写出期间具备跨实例撤销保护。
- 本批只读审计与台帐记录；未修改业务代码、未部署、未重启、未发布镜像，未修改 `main`。

### 121.2 已确认的保护
1. Profile Apply V2 在候选构建后使用 PostgreSQL SERIALIZABLE 事务；锁定模板版本并校验 SHA、平台范围及 Agent runtime capability 快照；Apply Generation、节点 YAML 和模板绑定在同一事务提交。
2. Apply Generation 当前会锁定 Agent 专属凭据与稳定身份，并校验注册状态、代理授权 revision、已批准 YAML digest、策略复核标记和生命周期状态；未完成的 Apply/Activation 会阻止被新 Generation 覆盖。
3. 来源地址分配变更在同一事务内释放/写入 allocation、递增 `agent_source_cidr_state.revision` 并使当时已存在的 pending/待激活 Apply 失效；代理撤权也会在同一事务释放对应 allocation、递增来源路由 revision 并写撤权 outbox。
4. Agent WebSocket 写出前持有当前 App 实例的 `policyMutationMu`，可保护同一进程内的策略变更与快照发送顺序。

### 121.3 已确认缺口 A：Apply fence 未覆盖来源路由 revision
- `BuildConfigForMachineContext` 分别读取代理列表/授权、来源地址分配、Secret、Settings 和代理模式；这些读取不在同一个数据库事务快照内。
- Profile Apply V2 在候选生成前读取 `AgentAuthorizationRevision`，并在最终事务中复核该授权 revision；但没有读取并复核 `agent_source_cidr_state.revision`。
- `PrepareAgentApplySnapshotWithFenceTx` 当前 fence 只校验授权 revision、已批准 YAML digest、策略复核状态和生命周期报告，不包含来源路由 revision。
- 来源分配变更仅使事务提交时已经存在的 pending/待激活 Apply 失效。若候选先读取旧 allocation，随后另一实例提交来源分配变更（此时尚无 pending generation 可失效），再由 Apply 事务创建 Generation，则现有授权 revision 仍可能相同，旧来源路由候选缺少数据库 fence 阻止提交。
- 普通 Agent Apply 快照路径同样依赖候选构建与现有 Apply fence；需一并审计和修复，不能只修 Profile Apply。
- 定性：这是跨实例并发下候选配置与来源路由输入可能不一致的可复现风险；目前未证明已发生生产错误配置下发或数据损坏。

### 121.4 已确认缺口 B：pending snapshot 读取与 WebSocket 写出缺少跨实例撤销屏障
- `sendAgentWSConfig` 在当前 App 实例内持有 `policyMutationMu`，随后单独读取 pending Apply snapshot 并直接写出 `config.sync`。
- 来源分配/授权撤销的事务可在另一 App 实例中提交并将 pending generation 标记失败；它不受当前实例内存互斥锁约束。
- 因此存在“实例 A 读取 pending snapshot → 实例 B 提交撤销/失效 → 实例 A 仍写出此前读取的 YAML”的窗口。
- 现有 ACK/Activated 持久化与重连回执机制有助于状态恢复，但不能替代发送前的数据库级有效性屏障。
- 定性：跨实例的过期快照发送竞态；尚未证明 Agent 已因此激活过期配置。

### 121.5 下一阶段统一修复与回归要求
1. 为来源路由 revision 增加事务级读取/锁定与候选 fence：候选构建前记录 revision，Apply Generation 提交事务中锁定对应 Agent 来源路由状态行并复核 revision；来源路由变更必须与该锁形成明确先后关系。处理无 state row 的初始化情形，避免缺行绕过 fence。
2. 将该 fence 同时接入 Profile Apply V2、普通 Agent Apply、Rollback V2 等所有创建 Generation 的路径；不得只修单一路径。
3. 对候选生成涉及的代理授权与来源分配输入，增加 PostgreSQL 双连接确定性屏障测试：候选读取后暂停、并发提交来源分配变更、恢复 Apply，断言旧候选不能创建 Generation；反向顺序也要证明 Apply 持锁后分配变更只能在 Apply 提交后继续，并按现有逻辑使 pending Generation 失效。
4. 对 WebSocket 发送增加数据库级发送屏障：读取 pending generation 时取得可阻止并发失效提交的行锁/事务保护，并明确锁持有范围、超时与连接写失败释放策略；避免在慢网络写期间无限持有事务锁。必要时采用可重验证的发送租约/版本令牌，但必须证明失效提交与最终写出之间不存在未检测窗口。
5. 新增多实例 PostgreSQL 集成测试：实例 A 读取 pending 后暂停；实例 B 撤权/修改来源分配并提交；实例 A 恢复发送时不得写出失效 YAML。另覆盖 ACK/Activated 与撤销并发、写出失败及断线重连。
6. 只有 PostgreSQL 并发故障注入、完整 Branch Validation、Race/Vet/Build 均通过后，才能标记修复完成；静态 mock 不足以证明跨实例一致性。

### 121.6 边界
- 本批是审计发现和实施计划，不是修复完成声明。
- 不修改 Apply 协议字段、Agent 本地生命周期语义或 freshness 阈值，除非后续修复证明确有必要并经过测试。
- 不部署、不重启服务、不发布镜像或 Release；不修改 `main`。


## 批次 122 — Apply 来源路由版本 fence 与跨实例 WebSocket 发送屏障（2026-12-31）

### 122.1 实施范围
- 仅在 `dev` 实施；未修改 `main`，未合并、部署、重启服务或发布镜像。
- 将来源路由 revision 加入 Apply Generation 创建时的数据库 fence。
- 将 Agent WebSocket 配置响应从仅依赖进程内 `policyMutationMu` 扩展为共享 PostgreSQL Agent identity 行锁，覆盖读取 gate、pending/active 快照及最终响应写出。
- 统一处理来源地址池 CRUD 对待处理 Apply 的失效语义。

### 122.2 已提交代码
1. `server/internal/app/store_agent_apply.go` 新增来源路由 revision 读取及 Apply Routing Fence / Tx Fence Store 入口；无状态行时幂等初始化，默认 revision 不允许缺行绕过校验。
2. `server/internal/persistence/postgres/agent_apply.go` 新增 `PrepareAgentApplySnapshotWithRoutingFence` 与 Tx 版本。Apply 事务先锁定已注册 Agent identity，再初始化并 `FOR UPDATE` 锁定 `agent_source_cidr_state`，复核候选构建前采集的来源路由 revision；旧 API 保留兼容。
3. `server/internal/agent/apply_service.go` 普通 Apply 在候选构建前采集授权 revision 和来源路由 revision，最终由 SERIALIZABLE 事务同时复核。
4. `server/internal/app/template_profile_apply.go` Profile Apply 与 Rollback V2 均采集并使用来源路由 revision fence，保持 Generation、配置和模板历史在同一事务提交。
5. `server/internal/app/agent_websocket_apply.go` 新增 `withAgentApplyDeliveryFence`：在有界 10 秒上下文内持有已注册 Agent identity 的 PostgreSQL `FOR SHARE` 锁，pending/active 查询和响应写出均在锁释放前完成。来源授权、分配、地址池、配置及策略复核写事务通过 identity `FOR UPDATE` 与其跨实例互斥；写出失败时事务回滚并释放锁。进程内策略锁仍保留。
6. `server/internal/app/source_cidr_pools.go` 的统一 revision bump helper 在同一事务中失效 pending/待激活 Apply，补齐此前地址池创建/更新/删除只递增 revision、未同步失效快照的遗漏。

### 122.3 新增 PostgreSQL 回归测试
- `agent_apply_source_routing_fence_postgres_test.go`：
  1. 模拟候选构建读取旧来源路由 revision 后并发提交分配变更；旧候选必须被拒绝，且不得创建 Generation。
  2. 使用真实 PostgreSQL identity 行锁和双并发操作，模拟另一 Master 实例在 config.sync 写出期间修改来源分配；第二操作必须等待 delivery fence 释放，之后再提交并使 pending Generation 失效。
  3. 地址池 revision 变更必须在同一事务内使 pending Apply 终结为 failed/policy_changed。
- 测试使用 PostgreSQL 连接和锁等待观测，不以 mock 锁顺序替代数据库并发验证。
- 需以 CI 的 PostgreSQL 17 集成测试实际执行结果确认；若测试数据库缺失导致 Skip，不得记录为通过。

### 122.4 当前验证状态
- 最后代码/测试提交：`3a01161aabf04afdb548af291602f6f2daffbf55`；随后服务契约注释提交：`bc39f218dec11c6d304eb30bdb1958cb18dc6335`。
- Branch Validation run `52892057770` 已触发，当前等待 CI 结果；尚未宣称 Batch 122 验证通过。
- 本批没有真实生产多实例网络环境验证；PostgreSQL 锁测试验证的是共享数据库互斥边界，不等同于生产集群端到端演练。

### 122.5 约束与后续
- 保留 Agent WebSocket 协议、Generation/ACK/Activated 状态机及 10 秒有界请求上下文，不引入第二套连接注册表或持久化通知队列。
- 如 PostgreSQL 集成测试、Race、Vet 或构建失败，继续在 `dev` 修复并重跑完整 CI。
- CI 全部通过后再审查最终 diff 和分支状态；未经用户明确要求，不合并到 `main`，不部署。


### 122.6 CI 回归修正（追加记录，2026-12-31）
- 首轮完整 PostgreSQL 17 CI 失败：`TestAgentWebSocketConfigRequestDoesNotHoldGlobalLockDuringDatabaseIO` 在 3 秒读 deadline 内未收到 config response。
- 根因：发送屏障持有事务连接后，pending generation 校验再次通过 `GetSettingsContext` 获取独立连接；当连接池只有一个连接时形成连接池自锁。
- 修正提交：`ec13196db8003ea8bccffa844a46a39c29de4dc8`。新增事务内生命周期设置读取路径，pending generation 校验复用 delivery transaction，避免第二次连接池借用；保留 Agent identity `FOR SHARE` 直到响应写出。
- 回归测试仍由原有单连接 PostgreSQL WebSocket 测试覆盖；新提交 Branch Validation run `52893283897` 已触发，最终结果待定。
- 本追加记录不将失败的首轮 CI 记为通过；Race/Vet/Build 需在修正提交对应的完整 CI 中确认。


## 批次 123 — 代理管理设备/服务器双筛选与服务器分组展示（2026-12-31）

### 123.1 用户确认的交互方案
- 显示样式：方案 A，顶部双下拉框 + 服务器分组卡片。
- 筛选器位置：节点设备与服务器分类均放在页面顶部。
- 分组默认状态：全部服务器分组默认展开，可逐组折叠。
- 桌面端保留表格，移动端保留代理信息卡片；两种布局使用相同筛选结果和服务器分组顺序。

### 123.2 现有实现审计
- 代理管理前端：`server/web/admin-proxies.js`；页面模板：`server/web/index.html`；根 Vue 状态桥接：`server/web/app.js`；主题样式：`server/web/admin-theme.css`。
- 现有列表通过 Browser WebSocket RPC `proxies.list.get` 读取；新增/编辑/删除继续使用既有 WS RPC，批量删除/绑定/导入继续使用既有 REST API。
- 当前代理列表字段包含 `id`、`name`、`type`、`server`、`port`、`enabled`、`machine_codes`、`extra`；其中 `machine_codes` 来自显式 active proxy-agent binding 关系投影。
- 现有设备筛选为全部、未绑定、指定 machine_code；桌面表格与移动卡片共享筛选结果，批量选择以代理 ID 为唯一状态。
- 当前数据模型和列表 API 没有独立的服务器分类字段或服务器分类表。为避免无依据扩展 schema/API，本批以现有 `proxy.server` 地址作为服务器分类值和分组键；同一服务器地址下不同端口的代理归为同组。空服务器地址归入“未设置服务器地址”组。
- 节点设备候选项由代理列表中的有效授权 machine_code 与已授权 Agent 列表取交集；另保留“未绑定设备”选项，避免把未授权/未关联设备显示为代理归属设备。

### 123.3 统一实施内容
- 顶部增加“节点设备”和“服务器分类”两个下拉框，默认均为全部；组合过滤即时生效，不增加 API 请求。
- 移除原机器码按钮组，保留全部/未绑定/指定设备的筛选语义。
- 服务器分组由当前筛选结果动态构建；所有分组默认展开，可逐组折叠；标题显示服务器地址和代理数量。
- 桌面端每个服务器分组使用独立表格，选择状态仍由全局代理 ID 集合维护；全选当前筛选结果和刷新后的选择恢复保持一致。
- 移动端每个服务器分组显示原代理信息卡片；筛选栏纵向排列，分组标题和计数适配窄屏。
- 删除最后一个代理、服务器地址变化或授权变化后，失效筛选自动回到“全部”。
- 保留列表 RPC、HTTP API、请求单飞刷新、错误保护、导入/编辑/删除/授权 payload 和后端数据模型；不新增迁移、不改变 Agent/WebSocket 协议。

### 123.4 回归与验收
- 扩展 `scripts/tests/proxy-management-state.test.js`、`scripts/tests/admin-page-response-contracts.test.js` 与 `scripts/tests/admin-ui-style-contract.test.py`：覆盖设备+服务器组合筛选、服务器分组键、服务器选项动态生成、失效筛选自动重置、桌面/移动选择状态兼容、分组表格引用、双筛选器无障碍标签、分组表格可访问区域、默认展开分组与移动端布局契约。
- 扩展 `scripts/tests/admin-browser-smoke.test.js`：在全部桌面/移动视口与四种主题检查双下拉框、桌面三栏/移动单列布局、分组数量和默认展开状态；桌面 light 组合额外执行服务器筛选及恢复全部的交互验收；通过 Element Plus 输入框键盘 ArrowDown 打开下拉框，验证可访问键盘交互并避免已选文本覆盖内部输入；移除旧机器码按钮组的浏览器布局断言。
- 完整 CI 需包含 Admin JS、Master Branch Validation、PostgreSQL 17、Go Race/Vet/Build、Agent runtime、Installer Validation、Chromium browser acceptance 和文档链接检查；以最终 SHA 对应 Actions 结果为准。
- 代码修改仅在 `dev`；CI 通过后检查最终 diff 与运行链接。未经用户另行明确要求不合并 `main`，不部署、不重启服务、不发布镜像或 Release。

## 批次 121 — 设备代理候选列表页面切换刷新（2026-12-31）

### 121.1 追加审计发现
- 批次 118 的后端授权过滤已经在当前 main/dev 基线中：GetAgentSourceRoutingContext 通过当前 Agent 的 agent_id 与 proxy_agent_bindings.state='active' INNER JOIN 生成候选列表。
- 但 admin-agents.js 的页面 watcher 在进入“节点设备管理”时只刷新设备配置详情，没有重新读取当前设备的来源路由上下文。
- 因此管理员在代理管理页面调整代理授权后，再返回设备管理页面，可能继续看到此前缓存的代理候选列表；后端授权过滤正确，但前端缓存未及时刷新，表现为已撤销/未绑定代理仍显示。
- WebSocket 的 Agent 注册/撤销事件不能替代代理授权关系变化刷新；当前事件处理也没有在页面重新进入时自动重取来源路由。

### 121.2 修复
- 进入“节点设备管理”页面时，除加载设备配置详情外，若当前已有选中设备，立即重新请求该设备的 /source-routing 数据。
- 保持服务端 INNER JOIN 授权过滤为最终事实来源；不引入第二套授权字段，不放宽 API，不改变代理授权和来源 IP 分配的职责边界。
- 增加 Admin 模块回归测试：模拟离开设备管理页面后返回，断言重新请求当前设备来源路由接口，避免旧缓存持续显示。

### 121.3 验收边界
- 本批仅修改 dev；不修改 main，不部署、不重启、不发布镜像或 Release。
- 需以本批最终 SHA 的 Admin JS 契约测试、完整 Branch Validation、PostgreSQL 17、Chromium 桌面/移动端验收为准。
- 页面重新进入时的刷新修复不等同于跨管理员实时推送；若需要在页面停留期间同步其他管理员的授权变更，后续需设计明确的代理授权变更事件并验证其事务提交后发布顺序。

## 批次 124 — 设备代理关联与来源地址分配支持多代理批量设置（2026-12-31）

### 124.1 需求与审计结论
- 本批“批量配置”定义为：在一台已选设备内，同时对多个已授权代理节点应用相同的来源地址池与分配模式；不是跨多台设备批量配置。
- 现有 UI 已支持勾选多个代理作为分配草稿，但地址池和分配模式只能逐行编辑，缺少将相同设置一次应用到多个已选代理的操作区。
- 后端现有 `POST /api/v1/nodes/{code}/source-routing/preview` 与 `PUT /api/v1/nodes/{code}/source-routing` 已接收 assignments 数组；Store 会在一个 PostgreSQL 事务中复核代理授权集合、锁定代理与 Agent identity、检查 revision、重新规划 CIDR 分配并统一提交。因此无需新增批量 API 或数据库字段。
- 单个代理的地址池/分配模式下拉框保留，继续支持独立编辑。

### 124.2 实施
- 在设备代理关联与分配区域增加批量设置工具栏：展示当前勾选代理数量，选择目标地址池与分配模式，并应用到所有已勾选代理。
- 批量操作至少要求选择两个代理；仅允许当前设备已启用的地址池，以及 single/pool 两种合法分配模式。
- 批量设置只修改当前设备的前端草稿，不直接保存；自动清除旧预览，要求重新预览后再统一保存。
- 逐行地址池/分配模式编辑继续独立生效，不会联动修改其他代理。
- 保持现有 API payload、版本检查、服务端授权复核、CIDR 冲突规划和事务保存行为不变。
- 新增窄屏单列布局，避免移动端工具栏横向溢出。

### 124.3 回归覆盖
- Admin Agent 模块测试增加多代理选择、批量地址池/模式应用、单个代理编辑不影响其他代理，以及批量控件模板/根组件状态桥接断言。
- Chromium 验收 fixture 增加两个可配置代理和启用地址池；在四主题、桌面/平板/移动/窄屏矩阵中检查批量工具栏控件可见、宽度不溢出及移动端单列布局。
- 首次 Chromium 验收发现桌面/平板批量工具栏四列最小内容宽度会使工具栏边界越过视口；已改为桌面双列（标题与应用按钮跨整行）、移动端单列，并将样式设置为 `width/max-width:100%`、`min-width:0`、`box-sizing:border-box`。浏览器断言同步检查桌面双列和移动单列；待最新 SHA 重跑验收。
- 仍需以本批最终 SHA 对应的 Admin JS/样式合同测试、PostgreSQL 17、Race/Vet/Build、完整 Branch Validation 和 Chromium 桌面/移动端验收结果为准；静态测试不能替代浏览器验收。
- 本批仅在 `dev` 修改；不修改 `main`，不合并、不部署、不重启服务、不发布镜像或 Release。


## 批次 125 — 来源地址分配预览与草稿并发一致性

**审计基线：** `dev` @ `f603fb626cf3d0d4cebb4d4d8fa7c16a859d3da4`。仅操作 `Tony855/S5M-Master` 的 `dev`。

### 已确认事实
1. `previewAgentSourceRouting` 发起请求时复制 assignments，但没有记录本地草稿版本；响应返回时无条件写入预览。预览期间的勾选、单项编辑或批量编辑会清除旧预览，却无法阻止在途旧响应再次创建预览。
2. `saveAgentSourceRouting` 在确认弹窗完成后才设置 busy；弹窗等待期间可编辑草稿，随后仍提交弹窗打开前的 preview assignments。
3. 保存请求执行期间，代理勾选框及单项地址池/模式选择器未全部禁用；本地草稿可能在保存期间被修改，成功刷新后被服务端快照覆盖。
4. 后端保存已在事务内重新检查 revision、当前授权集合、代理行锁、地址池及分配计划；授权撤销路径与分配路径已有锁顺序回归测试。不得重复重写现有事务。
5. 后端预览目前由多个独立读取组成，存在展示层快照不一致可能；但保存使用旧 revision 会冲突失败，不能据此绕过事务保存保护。本批优先修复可复现的前端草稿竞态，并补充 revision 变化失败路径测试；若后续测试证明预览可返回混合快照，再单独改为一致性事务读取。

### 批量实施方案
- 为每台设备维护来源路由草稿版本；任何勾选、单项编辑、批量应用、重新加载都会推进版本并使预览失效。
- 预览请求捕获草稿版本、设备 revision 和 assignments 快照；响应只有在版本与 revision 仍一致时才可写入预览，否则丢弃并提示重新预览。
- 保存确认弹窗返回后、发送 PUT 之前，再核对草稿版本、当前 revision 和 assignments；任何差异都拒绝提交并要求重新预览。
- busy 期间在方法层拒绝编辑，并在 UI 层禁用勾选框、地址池/模式选择器及批量工具，避免保存中本地草稿变化。
- 增加 deferred Promise 测试，覆盖预览在途修改、确认弹窗期间修改、保存期间编辑保护、revision 冲突及刷新导致的旧预览响应。
- 保持现有 API、请求字段、后端事务、单代理编辑、批量编辑和预览后确认保存流程兼容。
- 更新 Chromium smoke 对 busy 禁用状态的断言；完整 CI 必须以最终同一 dev HEAD 验收。

### 本批边界
不新增 API/表/迁移，不修改授权业务，不自动 Apply，不改生产配置；不合并 main、不部署、不发布。

### 实施记录（待最终 CI）
- 已在 `admin-agents.js` 增加设备级草稿版本；重新加载和每次编辑均使旧预览失效。
- 预览响应现在必须同时匹配发起时草稿版本、当前设备 revision 和返回 revision，过期响应不会重新写入可保存预览。
- 保存确认弹窗返回后再次比较草稿版本、revision 与完整 assignments；期间有编辑即拒绝 PUT 并要求重新预览。
- busy 期间在方法层拒绝编辑，页面层禁用批量选择器、代理勾选框及逐代理选择器。
- Admin JS 测试加入 deferred preview/confirmation 竞态；Chromium smoke 加入真实 UI pending-preview 状态下所有编辑控件禁用断言。
- 当前实现 SHA 后续提交及 CI 结果需在最终验收时补记；未完成同一 SHA 全套 CI 前不得标记批次完成。

## 批次 126 — 修复设备代理来源地址批量设置按钮文字不可见（2026-12-31）

- 根据移动端真实截图确认：批量设置区域的主按钮背景正常，但“应用到已选代理”文字完全不可见；两个下拉框及其他按钮显示正常。
- 为批量应用按钮增加独立 class 和显式文字 span，避免按钮默认 slot 文本受主题/组件样式影响。
- 对按钮及文字节点明确设置可读文字颜色、字体大小、行高、可见性和对齐方式，保持移动端按钮宽度及现有批量应用逻辑。
- Chromium 浏览器验收增加按钮文字内容、尺寸、颜色和可见性断言，覆盖现有主题及视口矩阵。
- 不修改 API、数据模型、服务端分配规则或生产配置；仅在修复分支实施，待 CI 通过后再合并。

- 补充修复：来源地址分配的“确认保存关联”禁用态背景过浅；统一将确认保存与批量应用两个主操作的禁用背景调整为更清晰的蓝色，文字保持白色，并以轻微透明度区分禁用态。
- Chromium 验收增加禁用状态、背景色和文字颜色断言；不改变禁用条件及保存流程。

## 批次 127 — S5M-Agent GHCR 发布失败与 Release 顺序修复（2026-12-31）

### 127.1 审计输入与问题
- 复核 Run #1048：https://github.com/Tony855/S5M-Master/actions/runs/52922792846；源码 SHA bbbf8bfae91f5f19ff21ecc3ea68b027172ef594。
- Standard candidate manifest 推送报错 `unknown: blob unknown to registry`；Go 测试和双架构构建通过，RouterOS candidate 暂存通过，正式 Promote/Release 未完成。
- 当前 dev 基线的正式发布 DAG 存在顺序问题：Promote 依赖 Release，而 Release 只依赖离线归档，可能在 GHCR 镜像晋级前创建 GitHub Release；修复为 Promote 依赖 Stage + Archives，Release 依赖 Promote + Archives。
- GHCR 暂存阶段原先单次 push，无有限重试；两个镜像变体并行推送，增加候选推送三次有界重试及串行矩阵执行。重试仅写入本次 candidate 标签，不接触版本、stable 或 latest；关闭 BuildKit provenance 附加 manifest，随后强制检查候选 manifest 同时包含 linux/amd64 与 linux/arm64。
- stable / latest 已存在于当前 dev 工作流晋级逻辑，本批保留并强化验证；不是在本批首次新增。
- 当前 dev 的 GitHub Release 归档清单已包含四个唯一归档（Standard AMD64/ARM64、RouterOS AMD64/ARM64）；与 Run #1048 对应 main 工作流中的历史重复 RouterOS AMD64 清单不同。本批增加自动契约断言，防止缺失或重复归档。

### 127.2 实施范围
- 仅创建修复分支 fix/agent-image-publish-1048，基于 dev SHA 196db8cf79602bc013a5d64a07a9ef52bc54e512；未修改 dev/main 指针。
- .github/workflows/s5m-agent-image.yml：GHCR candidate push 改为三次有界重试；两个变体暂存串行；校验 candidate manifest 架构；调整 Promote 与 Release 依赖关系，保证镜像晋级验证成功后才创建 Release。
- scripts/tests/s5m-agent-image-workflow-contract.py：增加重试、发布依赖顺序及四份 Release 归档恰好各出现一次的静态契约。
- docs/S5M_AGENT_BUILD_MATRIX_CN.md：补充 stable/latest 与 GHCR 发布门禁说明。
- 本台帐追加批次 127。

### 127.3 验收状态与边界
- 目前已提交到修复分支，等待 PR 触发 GitHub Actions；尚未声称 CI 通过。
- 三次重试是对 Registry 临时上传/Blob 一致性错误的韧性缓解，不足以单独证明 GHCR 服务端根因；若重试仍失败，必须保留完整 BuildKit 日志并继续定位。
- 本批不重新运行 #1048，不发布 GHCR 镜像，不创建 Release，不部署 Agent，不修改 main；需在 PR 的最终 HEAD 上验证 Branch Validation 与 Agent 镜像工作流契约。
- stable/latest 多标签更新属于多次 Registry 写操作，不宣称跨镜像真正事务原子；发布前必须完成两种候选镜像和版本 manifest 的双架构验证，任一前置检查失败不得推进移动标签。
 
## 批次 128 — stable 稳定版改为手动指定版本晋级（2026-12-31）

### 128.1 审计与决策
- 原正式发布工作流虽由 workflow_dispatch 手动输入版本，但每次正式版本发布都会自动将 stable 指向本次版本；这使“发布新版本”与“选择稳定版本”绑定，无法保留旧稳定版。
- 将稳定版选择从正式版本发布流程解耦：正式版本工作流继续手动指定版本并更新不可变版本标签与 latest，不再写入 stable。
- 新增独立 s5m-agent-stable.yml 手动晋级工作流，要求输入已发布的 X.Y.Z / vX.Y.Z 版本；不构建、不创建 Release、不修改版本标签或 latest。

### 128.2 实施范围
- 新增 .github/workflows/s5m-agent-stable.yml：仅允许 main 手动运行；验证输入语义版本；先检查 Standard 和 RouterOS 两个已发布版本的 manifest 均包含 Linux AMD64/ARM64，再分别将 stable 指向指定版本并复核结果。
- 修改 .github/workflows/s5m-agent-image.yml：正式发布只更新 latest，移除对两个镜像 stable 标签的自动推进；Release notes 不再暗示稳定标签随发布自动变化。
- 修改 scripts/tests/s5m-agent-image-workflow-contract.py：断言正式发布不移动 stable；新增稳定版手动输入、双镜像双架构预检、stable 更新及不移动 latest 的契约。
- 更新 docs/S5M_AGENT_BUILD_MATRIX_CN.md 与本台帐。

### 128.3 安全边界与验收
- 两个镜像的指定版本 manifest 全部验证通过前，不得写入任一 stable 标签；指定版本不存在或架构不完整时 fail closed。
- stable 标签更新是两个独立 Registry 写操作，不宣称跨镜像事务原子；更新后分别检查 stable manifest 架构。
- 不自动发布 GHCR、不创建 Release、不部署 Agent、不修改 main；需以 PR 最新 HEAD 的全部相关 CI 通过为合并门槛。


## 批次 129 — GitHub Actions 重复测试执行治理（2026-12-31）

### 129.1 审计基线与重复项
- 基线：dev @ 876631d3fbe0169b5c581228b38fea3c21e653f0；仅在 dev 实施，不修改 main。
- installer-validation.yml 在同一个 Admin 测试步骤内重复调用 config-yaml-quick-settings.test.js；该文件与 Admin 合约测试组整体由 Server CI / Branch Validation 负责。
- Installer 工作流还重复执行 Admin 核心合约测试、Agent 镜像/部署合约、Agent Host Isolation 测试及 Agent Go 单测；这些测试已有对应 Server CI 或 Agent 镜像验证入口。
- 不把不同覆盖目标误判为重复：PostgreSQL 外部服务模式与本地隔离 PostgreSQL 17 集群模式继续保留；Installer 专属事务/回滚、预检、权限、工具链、ShellCheck 和 Agent runtime 生命周期测试继续保留。Race、TUN、真实浏览器、真实登录、镜像构建和发布门禁不在本批删除范围。

### 129.2 统一实施
- 精简 installer-validation.yml：移除由 Server CI / Agent image workflow 负责的重复 Admin 测试组、重复 Agent Go 单测及重复 Agent 部署/Host Isolation 合约测试；保留唯一的 dashboard-telemetry-freshness.test.js 回归测试。
- 移除 Installer 对已转交 Server CI / Agent image workflow 的 Admin、Agent 专属测试文件路径触发，避免这些变更无必要地启动 Installer 全量工作流。
- 新增 scripts/tests/workflow-test-dedup.py，扫描每个工作流中的直接测试脚本和 Python unittest 调用，阻止同一工作流重复调用同一测试目标。
- 新增 .github/workflows/workflow-test-dedup.yml，在 dev 推送及工作流相关 PR 中执行重复调用检查。不同工作流之间允许为 PR、分支推送和发布阶段保留必要的独立验证。

### 129.3 验收状态与边界
- 当前审计扫描确认：基线仅发现 Installer 内 config-yaml-quick-settings.test.js 存在重复直接调用；本批将其所在的重复 Admin 测试组从 Installer 移除。
- 变更提交后必须以最终 dev HEAD 检查 Branch Validation、Installer 相关路径契约及新增去重守卫结果；本台帐不预先宣称 CI 通过。
- 不合并 main，不部署、不重启服务、不发布镜像或 Release。


## 批次 130 — RouterOS x86_64 架构识别修复（2026-12-31）

### 130.1 现场问题与根因
- 用户在 MikroTik RouterOS x86_64 设备执行 `/import file-name=install-s5m-agent-routeros.rsc`，脚本在架构预检处报 `Unsupported architecture: x86_64`。
- 脚本原白名单错误地接受 `x86`，却没有接受 RouterOS 实际返回的 `x86_64`；错误文案将 x86/AMD64 混为一谈，可能误放行 32 位 x86。
- RouterOS 架构名 `x86_64` 对应镜像平台 `linux/amd64`；32 位 x86 不受发布镜像支持。

### 130.2 修复
- 安装脚本白名单调整为 RouterOS `x86_64`、兼容别名 `amd64` 和 `arm64`。
- 明确拒绝 32 位 `x86` 与 `arm`，错误提示与实际支持平台一致。
- 将架构映射加入 Agent 镜像工作流契约测试，防止后续回归。

### 130.3 验收边界
- 仅在 `dev` 修改；不修改 `main`，不部署、不触发稳定版晋级、不更新 GHCR `stable` 标签。
- 需以最终提交 SHA 对应的 Agent image contract / Branch Validation CI 验证通过为准；RouterOS 实机重新导入验证仍需在用户设备上完成。


## 批次 131 — RouterOS Container device-mode 布尔判断修复（2026-12-31）

### 131.1 现场证据与根因
- 用户设备为 RouterOS x86_64；/system/device-mode/print 显示 container: yes，且 features 列表包含 container。
- 用户已执行 /system/device-mode/update container=yes 并完成设备断电确认；重启后再次查看仍显示启用，但安装脚本持续在 Container device-mode 预检处报错。
- 审计 dev 当前安装脚本发现：/system/device-mode/get container 的内部属性类型为布尔值，CLI 文本界面将启用状态显示为 yes。原脚本将返回值与字符串 "yes" 比较，导致已启用时仍错误拒绝安装。
- 该错误发生在创建 bridge、VETH、NAT、挂载目录和容器之前；本次修复不需要清理已创建的网络或容器资源。

### 131.2 统一修复
- scripts/install-s5m-agent-routeros.rsc：将 Container device-mode 预检改为与布尔值 true 比较，保持 fail-closed；当实际值为 false 时仍拒绝继续安装。
- scripts/tests/s5m-agent-image-workflow-contract.py：增加静态回归断言，要求脚本使用布尔比较，并禁止重新引入与字符串 "yes" 的比较。
- 不改变 RouterOS 设备安全设置、不绕过物理确认、不改变镜像、架构白名单、存储目录、网络拓扑、容器参数或 stable 标签。

### 131.3 验收与边界
- 仅修改 dev；不修改 main，不合并、不部署、不发布镜像、不晋级 GHCR stable。
- 需以修复后最新 dev HEAD 的 Agent image contract 和 Branch Validation Actions 结果为准；CI 未完成前不宣称验证通过。
- CI 通过后，用户重新下载 dev 安装脚本并在 RouterOS 实机导入，确认设备模式预检通过；后续若出现错误，再按实际阶段定位。


## 批次 132 — RouterOS 容器挂载参数名称修复（2026-12-31）

### 132.1 实机错误与根因
- 用户在 x86_64 RouterOS 设备重新下载 dev 安装脚本后，架构与 device-mode 预检通过，并成功输出可用内存、RouterOS 存储及所选存储根目录。
- 安装在 `/container/add` 阶段失败：`bad parameter mounts`，定位到脚本原调用 `/container/add ... mounts=$mountList`。
- 对照 MikroTik 当前 RouterOS Container CLI Reference：容器引用挂载列表的参数名称为 `mountlists`（复数）；`/container/mounts/add` 中的 `list=` 用于定义挂载列表。原脚本将该引用误写为 `mounts=`，设备因此拒绝创建容器。
- 本次错误发生在容器创建/镜像拉取之前；此前 mount list 与网络对象由脚本的错误回滚分支按本次运行捕获的 ID 尝试清理。存储目录按设计保留，不应递归删除。

### 132.2 统一修复
- `scripts/install-s5m-agent-routeros.rsc`：将 `/container/add` 的参数从 `mounts=$mountList` 改为 `mountlists=$mountList`；保留 `/container/mounts/add list=$mountList src=$dataPath dst="/data"` 的定义方式。
- `scripts/tests/s5m-agent-image-workflow-contract.py`：增加契约断言，要求容器创建使用 `mountlists=`，禁止回归为 `mounts=`，并检查数据挂载列表仍被定义。
- 依据：MikroTik RouterOS Manual — Container 与 CLI Reference：`https://manual.mikrotik.com/docs/docs/containers/`（Container 文档）及 `https://manual.mikrotik.com/docs/cli-reference/container/`（CLI 参数表）。

### 132.3 验收边界
- 仅修改 `dev`；不修改 `main`，不合并、不部署、不发布镜像、不晋级 GHCR `stable`。
- 需以本批最终 SHA 的 Agent installer/image contract 与 Branch Validation Actions 结果为准；CI 未完成前不宣称验证通过。
- CI 通过后，用户重新下载脚本并在 RouterOS 实机导入；继续按实际失败阶段排查，不要求用户手动删除保留的数据目录。


## 批次 133 — RouterOS 安装工作流契约同步（2026-12-31）

- 审计批次 132 的首次 CI 日志发现，独立工作流 `.github/workflows/s5m-routeros-installer.yml` 仍保留过期架构断言：要求旧的 `x86` 字符串，而当前安装脚本正确支持 `x86_64` / `amd64` / `arm64` 并拒绝 32 位 x86。
- 同一工作流原先只检查挂载定义存在，没有断言 `/container/add` 使用 RouterOS 正确参数 `mountlists=`，因此未能提前捕获本次实机参数错误。
- 已同步工作流门禁：验证三种受支持架构、显式拒绝 32 位 x86；验证 `mountlists=$mountList`，并禁止 `mounts=$mountList`。
- 本批只调整 dev 的 RouterOS installer workflow 和台帐，不修改 main，不发布/晋级 stable。需以本次最终 dev HEAD 的 Installer workflow、Branch Validation 与 Agent image contract 全部通过为准。

## 批次 134 — RouterOS root-dir 预创建冲突与安全重试修复（2026-12-31）

### 134.1 实机错误与根因
- 用户在 RouterOS x86_64 实机完成架构、device-mode、存储预检，并通过 `mountlists=` 参数校验后，`/container/add` 报错：`root-dir /containers/s5m-agent already exists`。
- 审计发现安装脚本先用 `/file/add` 创建了 `containers/s5m-agent`，随后又把同一路径传给 `/container/add root-dir=`。RouterOS 在创建容器时要求该 root-dir 路径尚不存在，因此脚本自身预创建目录导致必然冲突。
- 此前失败回滚按设计保留了存储目录；这次失败发生在容器创建/镜像拉取前，现有 root-dir 是脚本预创建的目录，不代表镜像下载成功。

### 134.2 统一修复
- `scripts/install-s5m-agent-routeros.rsc`：目录创建清单移除 `containers/s5m-agent`，只创建 root-dir 的父目录 `containers`；保留 Agent 持久化数据目录 `s5m-agent/data` 与临时目录创建。
- 将 root-dir 路径计算提前到资源创建前，并增加 fail-closed 检查：若 root-dir 已存在，明确提示检查并仅在确认是未使用的空目录后清理；脚本不会递归删除任何目录或潜在镜像数据。
- `scripts/tests/s5m-agent-image-workflow-contract.py`：增加目录清单断言，防止再次预创建 root-dir，并检查 stale root-dir 防护与 `mountlists=` 参数保持正确。
- 本次不自动删除 RouterOS 现存目录，不改变用户选择的内置存储，不修改网络拓扑、Agent 数据挂载或 stable 镜像标签。

### 134.3 实机重试与验收边界
- 用户设备当前的 `containers/s5m-agent` 是旧脚本创建的 root-dir；在重新导入修复版之前，必须先检查该目录内容。只有确认目录为空且没有任何容器引用时，才删除这个目录条目；不得递归清理 `s5m-agent/data`。
- 本批仅在 `dev` 修改；不修改 `main`，不合并、不部署、不发布镜像、不晋级 GHCR `stable`。
- 需以本批最终 SHA 对应的 Agent image contract、RouterOS installer workflow 与 Branch Validation 结果为准；CI 未通过前不要求用户重新导入，也不宣称安装成功。
- CI 首轮发现新增契约测试误将 `routeros`（`agent/Dockerfile.routeros`）变量用于检查安装脚本，触发 `IndexError`；已修正为直接读取 `scripts/install-s5m-agent-routeros.rsc` 后再验证目录创建清单。该问题属于测试目标引用错误，不是安装脚本运行逻辑失败；以修正后的最终 SHA 重跑 CI 为准。

## 批次 135 — RouterOS 7.20+ 容器生命周期状态标志兼容修复（2026-12-31）

### 135.1 实机错误与根因
- 用户在 RouterOS x86_64 实机重新导入 dev 安装脚本后，架构、device-mode、存储目录、挂载列表及 root-dir 预检均通过，执行到镜像拉取状态检查时失败：`input does not match any value of value-name (/container/get (value-name))`。
- 安装脚本使用旧式 `/container/get $containerId status` 并把生命周期当作 `status` 字段。RouterOS 7.20 起容器生命周期状态已改为 flags；当前 CLI Reference 列出 stopped、starting、running、downloading/extracting、download/extract failed、starting-with-healthcheck、healthy、unhealthy 等标志。
- 因此不能通过调整 `get` 参数名称解决，必须改用 `/container/print count-only where ...` 检查状态标志。

### 135.2 统一修复
- `scripts/install-s5m-agent-routeros.rsc`：删除容器 `status` 属性读取；镜像拉取阶段轮询 extracting/stopped/running/failed 标志，下载/解压失败立即 fail closed，十分钟超时保留容器和下载数据供诊断。
- 镜像就绪后仅在 stopped 标志存在时启动容器；随后轮询 running、starting、starting-with-healthcheck 标志，最长等待 60 秒，未运行则报错并保留现场。最终状态变量只在确认 running 后设为 `running`。
- `scripts/tests/s5m-agent-image-workflow-contract.py`：增加契约断言，禁止重新引入 `/container/get ... status`，并要求生命周期逻辑检查 extracting/stopped/running/failed/starting/starting-with-healthcheck。
- 依据：MikroTik RouterOS CLI Reference — Container（状态 flags）；RouterOS 7.20 起容器状态从 status 字段迁移为 flags。官方文档：https://manual.mikrotik.com/docs/cli-reference/container/ 。

### 135.3 验收边界
- 仅在 `dev` 修改；不修改 `main`，不合并、不部署、不发布镜像、不晋级 GHCR `stable`。
- 必须以本批最终 dev HEAD 的 Agent image contract、RouterOS installer workflow 与 Branch Validation 结果为准；静态契约通过不等于 RouterOS 实机安装成功。
- 用户当前失败发生在容器状态轮询阶段；此前创建的容器、镜像层及存储目录必须保留检查，不得清理或重新导入覆盖。

- 首轮 RouterOS Installer CI 在脚本契约步骤发现独立工作流仍断言旧的 `/container/get $containerId status`，属于门禁未同步；已在 dev 更新 `.github/workflows/s5m-routeros-installer.yml`，改为禁止旧 status 读取并检查 extracting/stopped/running/failed flags。该首轮失败不代表新状态轮询脚本运行失败；以同步门禁后的最终 HEAD 重跑结果为准。


## 批次 136 — 修复 RouterOS Container 全局 tmpdir 属性读取参数（2026-12-31）

### 136.1 实机证据与根因
- 用户在 MikroTik RouterOS 7.25.3 x86_64 实机执行 `/container/config/print`，确认当前 `tmpdir: /tmp`。
- 用户实机执行 `:put [/container/config/get value-name=tmpdir]`，成功返回 `/tmp`，直接确认该版本正确读取语法必须显式使用 `value-name=tmpdir`。
- 审计 dev 安装脚本发现，安装前保存旧 tmpdir 和失败回滚前比较 tmpdir 的两处调用均写成 `/container/config/get tmpdir`，将属性名作为位置参数，触发 RouterOS `value-name` 参数错误。此前将该错误归因于容器生命周期 flags 的判断不准确；用户实测已证明 extracting/stopped 查询可正常执行，且当前容器表为空。

### 136.2 统一修复
- `scripts/install-s5m-agent-routeros.rsc`：两处读取统一改为 `/container/config/get value-name=tmpdir`；保留原有 tmpdir 备份、失败回滚时条件比较及恢复逻辑。
- `scripts/tests/s5m-agent-image-workflow-contract.py`：新增断言，要求恰好存在两处正确读取，并禁止旧式位置参数。
- `.github/workflows/s5m-routeros-installer.yml`：同步加入相同参数检查，避免独立 RouterOS Installer 工作流漏检。
- 不改 tmpdir 默认值、不改变用户内置存储选择、不清理任何目录或镜像层、不改变容器生命周期 flags、网络或挂载设计。

### 136.3 验收边界
- 仅修改 `dev`；不修改 `main`，不合并、不部署、不发布镜像、不晋级 GHCR `stable`。
- 以最终 dev HEAD 的 Agent image contract、RouterOS installer workflow 和 Branch Validation CI 结果为准；静态检查通过不等于 RouterOS 实机安装成功。
- CI 全绿后再让用户重新获取脚本并实机导入；本次实机确认仅验证 getter 语法，不代表容器安装已完成。


## 批次 137 — 修复 RouterOS 安装脚本字符串转义语法错误（2026-12-31）

### 137.1 实机错误与根因
- 用户从 dev 下载批次 136 脚本后执行 /import，RouterOS 报 expected end of command (line 222 column 151)；错误发生于脚本解析阶段，尚未执行容器创建或镜像拉取。
- 对照 dev 安装脚本，第 222 行启动超时错误文案及第 251 行日志提示均嵌入 topics~"container" 并使用多重反斜杠转义。第 222 行实际含 8 个反斜杠，导致 RouterOS 解析器无法正确识别字符串边界。
- 本问题与 tmpdir getter、容器状态 flags、设备存储、网络连通性及镜像拉取无关。

### 137.2 统一修复
- scripts/install-s5m-agent-routeros.rsc：将第 222 行错误文案和第 251 行日志提示改为不包含嵌套引号的普通文本，分别提示检查容器详情及通过 /log/print 查看容器事件。
- scripts/tests/s5m-agent-image-workflow-contract.py：增加回归断言，要求两条新提示文案存在并禁止重新引入 topics~ 嵌套引号过滤。
- .github/workflows/s5m-routeros-installer.yml：同步增加相同脚本契约检查。
- 不改变启动轮询、60 秒超时、失败回滚、存储目录保留、网络拓扑、镜像版本及 tmpdir 恢复逻辑。

### 137.3 验收边界
- 仅修改 dev；不修改 main，不合并、不部署、不发布镜像、不晋级 GHCR stable。
- 必须以最新 dev HEAD 的 RouterOS Installer、Agent image contract、Branch Validation 与文档校验结果为准；CI 通过只证明静态门禁通过，仍需 RouterOS 实机重新导入验证。
- 用户无需清理目录或容器数据；CI 全绿后再提供新的下载命令。

## 批次 138 — RouterOS 容器创建可见性轮询与部署手册命令补齐（2026-12-31）

### 138.1 现场证据与审计结论
- 用户在 RouterOS 7.25.3 x86_64 实机已通过脚本导入解析和 Preflight，脚本进入镜像拉取/解压轮询；现场连续输出 `extracting=0; stopped=0; running=0; failed=0`。
- 原轮询只读取生命周期 flags，没有同时确认 `s5m-agent` 容器记录是否已在 `/container` 菜单中可见。因此四个计数同时为 0 时，脚本无法区分容器记录尚未出现、记录消失或存在未覆盖的状态，可能持续等待十分钟后才超时。
- 本次不把现场零计数直接推断为 GHCR、DNS 或镜像架构故障；需先把“容器对象存在性”与“对象生命周期 flags”分开观测。MikroTik 官方 CLI Reference 将 downloading/extracting、stopped、running、download/extract failed 列为独立 flags；官方 Container 手册说明添加容器会异步下载/解包，完成后需手动启动。

### 138.2 统一修复
- `scripts/install-s5m-agent-routeros.rsc`：在镜像轮询前增加最多 60 秒的容器记录可见性检查；只有 `/container/print count-only where name=$containerName` 确认对象存在后，才刷新容器 ID 并读取生命周期 flags。
- 镜像轮询每次同时输出容器记录数和 extracting/stopped/running/failed 计数；对象在下载期间消失时立即 fail closed，避免把空结果当作下载中状态；十分钟超时文案明确说明未观察到任何认可的生命周期 flag，并保留目录/镜像现场。
- `docs/ROUTEROS_NATIVE_AGENT_CN.md`：补齐 RouterOS 7.25.3 前置条件、架构、默认稳定镜像标签、内置存储与网段说明、准确 fetch/import 命令、成功判定、检查命令及非破坏性故障处理。
- `docs/AGENT-DEPLOYMENT.md`：增加 RouterOS 专项手册入口。
- `scripts/tests/s5m-agent-image-workflow-contract.py` 与 `.github/workflows/s5m-routeros-installer.yml`：新增容器记录可见性和生命周期输出契约；检查手册中 fetch/import 命令和运行成功判据；RouterOS 手册路径纳入独立 Installer workflow 触发范围。

### 138.3 安全与验收边界
- 仅修改 `dev`；不修改 `main`，不合并、不部署、不发布镜像、不晋级 GHCR `stable`。
- 不删除或覆盖设备现有容器、root-dir、持久化数据、tmp 或镜像层；实机现场仍需用户提供本次脚本的最终输出及必要的 `/container/print detail`、`/log/print` 结果。
- CI 通过只证明脚本/文档静态契约通过，不等于 RouterOS 实机安装成功；必须在最终 dev HEAD 上检查 Installer、Agent image contract、Branch Validation 与 Documentation validation。

## 批次 139 — RouterOS 容器计数输出契约断言校正（2026-12-31）

### 139.1 CI 失败根因
- 批次 138 的 Branch Validation 中，Agent unit tests/race/build job 在执行 `scripts/tests/s5m-agent-image-workflow-contract.py` 时失败。
- 失败断言错误地要求脚本源文件包含连续字面量 `container=$containerCount`；实际 RouterOS 输出采用字符串拼接 `"container=" . $containerCount`。这是测试/工作流 grep 断言与真实源码写法不匹配，不是 Go 测试失败，也不构成 RouterOS 执行故障证据。

### 139.2 修复
- Python 契约测试改为检查实际字符串拼接表达式。
- RouterOS Installer workflow 的 shell grep 同步检查实际表达式。
- 保留容器记录可见性检查、生命周期状态轮询及故障保护逻辑，不通过删减测试或删掉运行时检查绕过失败。

### 139.3 验收边界
- 仅修改 `dev`；不修改 `main`，不合并、不发布镜像、不晋级 stable。
- 需在最新 dev HEAD 上重新确认 Branch Validation、RouterOS Installer 与 Documentation validation 的实际结果；当前不宣称 CI 通过或 RouterOS 实机安装成功。


## 批次 140 — RouterOS Installer CI 触发范围补齐（2026-12-31）

- 审计发现 RouterOS Installer workflow 的 `push.paths` 仅监听安装脚本和自身；部署手册与契约测试变更不会单独触发 Installer 验证，导致最近提交的手册/断言修复只有 Branch Validation 与 Documentation validation 运行。
- 将 `scripts/tests/s5m-agent-image-workflow-contract.py` 和 `docs/ROUTEROS_NATIVE_AGENT_CN.md` 纳入 dev push 触发范围，与既有 pull_request 触发范围对齐。
- 仍保留 `workflow_dispatch` 手动运行入口。
- 仅修改 dev；不修改 main、不合并、不发布 stable。需检查最新 HEAD 的 Branch Validation、Documentation validation 和 RouterOS Installer 结果，不能以旧 SHA 的结果代替。


## 批次 141 — S5M-Agent 机器码复制按钮视觉优化（2026-12-31）

### 141.1 调整内容
- `agent/index.html`：移除“复制机器码”按钮文字前的方框字符，按钮仅显示“复制机器码”。
- `agent/assets/registration.css`：将按钮由白底改为浅蓝填充背景，调整边框与文字颜色，增加 hover、active 和键盘 focus-visible 状态；保持按钮尺寸紧凑并与设备信息区的浅蓝色系协调。
- 不修改 `copyMachineId()`、机器码读取逻辑、复制 API、设备授权/连接状态或服务器绑定流程。

### 141.2 验收边界
- 仅在 dev 修改；不直接修改 main，不发布镜像、不晋级 stable。
- 以本批最终 dev HEAD 的 Branch Validation（Admin JS/CSS 等相关检查）和 Installer Validation 结果为准；静态 CI 通过不替代 iOS Safari 实机视觉验收。


## 批次 142 — 修复手动晋级 S5M-Agent stable 工作流版本输出 Shell 引号错误（2026-12-31）

### 142.1 失败证据与根因
- `Promote S5M-Agent stable images #1`（run `52949707050`）失败于 job `Verify selected version and update stable aliases` 的第一步 `Validate manually selected version`。
- 日志显示输入版本 `2.4.3` 已通过版本格式正则，但脚本在写入 `GITHUB_OUTPUT` 时因结束双引号缺失，触发 Bash：`unexpected EOF while looking for matching '\"'`（exit 2）。
- 失败发生在任何 Release 资产下载、GHCR 镜像检查或 stable 标签写入之前；本次 run 没有执行 stable 晋级。

### 142.2 修复与防回归
- `.github/workflows/s5m-agent-stable.yml`：将版本输出修正为完整的 `echo "version=$VERSION" >> "$GITHUB_OUTPUT"`。
- `scripts/tests/s5m-agent-image-workflow-contract.py`：增加精确正确行断言，并拒绝缺失结束引号的旧写法，避免仅通过 YAML 解析却漏掉运行时 Bash 语法错误。
- 不改变版本输入规则、Release/资产/SHA256 校验、多架构校验、stable digest 验证或失败回滚逻辑。

### 142.3 验收边界
- 仅在 dev 修复；不直接修改 main，不触发 stable workflow，不更新 GHCR stable 标签。
- 以本批最终 dev HEAD 的 Branch Validation、Agent image workflow contract 与 Documentation validation 为准。CI 静态验证通过后，仍需明确选择正式版本并手动触发 main 上的 stable workflow；本批不自动执行该晋级。


## 批次 143 — RouterOS 安装脚本支持固定 Agent 镜像版本（2026-12-31）

### 143.1 需求与行为
- 用户确认 RouterOS 安装脚本需要支持手动指定 Agent 镜像版本，同时默认使用稳定标签。
- `scripts/install-s5m-agent-routeros.rsc` 新增顶部变量 `:local imageVersion "stable"`。默认仍拉取 `ghcr.io/tony855/s5m-agent-routeros:stable`；将变量改为已发布的数字版本（例如 `2.4.4`）时，脚本改用对应不可变版本标签。
- 版本输入仅接受 `stable` 或数字 `X.Y.Z` 格式；拒绝空段、额外点号及非数字/点号字符，避免错误或不安全的镜像引用。安装结束打印实际使用的完整镜像引用，便于核对。
- 指定版本必须已经由正式发布工作流推送到 GHCR；脚本不会创建版本、发布镜像或移动 stable 标签。

### 143.2 文档与 CI 契约
- `docs/ROUTEROS_NATIVE_AGENT_CN.md`：说明默认 stable、固定版本变量修改方式、版本必须已发布，并注明安装结束输出实际镜像引用。
- `docs/AGENT-DEPLOYMENT.md`：同步 RouterOS 镜像版本选择说明。
- `scripts/tests/s5m-agent-image-workflow-contract.py` 与 `.github/workflows/s5m-routeros-installer.yml`：增加默认 stable、版本格式校验、镜像引用拼接及最终输出的契约断言。
- 本批修改范围仅限 `dev`；不改 main、不触发正式镜像构建、不晋级或移动 GHCR stable。
- 验收以本批最终 dev HEAD 的 Agent image contract、RouterOS Installer workflow、Branch Validation 和 Documentation validation 为准；静态 CI 通过不代表 RouterOS 实机已完成安装。


## 批次 144 — RouterOS 首次启动健康检查、重试隔离与安装器生命周期审计（2026-12-31）

### 144.1 现场证据与根因复核
- 用户现场安装日志：Rollback stop wait (3/15): running=0; starting=0; healthcheck=0; stopped=1，随后报告容器未在 60 秒内进入 running 并触发回滚。
- 该日志证明回滚阶段容器已经 stopped；它本身不能证明镜像拉取失败、DNS 失败或 Agent 进程崩溃。RouterOS 官方容器状态包含 stopped、starting、running、starting-with-healthcheck、healthy、unhealthy 等独立 flags；健康检查尚未通过期间的 C 状态不能直接等同于进程启动失败。
- 安装器原先只等待 30×2 秒，并只接受 running；没有单独记录 healthy/unhealthy，超时不足以覆盖 Dockerfile 的 start-period、interval 和 retries 组合。
- 原 RouterOS 健康检查虽然声称只验证存活，但仍强制要求 MMDB ready 和 Mihomo PID。RouterOS Mihomo 服务本身受数据面策略门控；未绑定设备的控制面需要先开放注册入口，因此这两个条件会把数据面未就绪错误升级为容器不健康。
- root-dir 冲突预检查在 storage=auto 解析之前执行，存在 flash/ 设备检查错误路径的问题；同时固定 root-dir 名称使失败保留的镜像目录阻塞后续重试。
- 安装期间设置的 /container/config tmpdir 是全局 RouterOS 设置，成功路径此前没有恢复操作员原始值。

### 144.2 本批统一修复
- agent/healthcheck-routeros.sh：改为控制面 liveness probe，只验证 Agent API 响应；不再依赖 Mihomo PID、MMDB 或 DNS。未绑定设备可保持健康，注册入口不会被数据面初始化状态阻断。
- agent/Dockerfile.routeros：健康检查间隔调整为 10 秒、start-period 90 秒、retries 6，给首次启动留出明确的初始化窗口。
- scripts/install-s5m-agent-routeros.rsc：
  - 启动等待从 60 秒扩展到最多 240 秒；每轮同时输出 running、healthy、starting、starting-with-healthcheck、unhealthy、stopped。
  - 明确区分 unhealthy、提前 stopped 与健康检查仍在进行；超时诊断包含 healthcheck-status。
  - root-dir 预检查移动到 storage 自动识别之后，使用最终存储路径进行判断。
  - 每次安装使用独立随机 root-dir 后缀，失败保留的部分镜像目录不会阻塞下一次安装；Agent 持久化目录仍独立挂载到 /data，不会因随机 root-dir 改变。
  - 镜像拉取/解压完成后恢复原有全局 tmpdir；失败回滚仍保留条件恢复逻辑。
- agent/healthcheck_test.go：拆分标准镜像的数据面健康检查契约与 RouterOS 控制面 liveness 契约；新增断言，防止 RouterOS 再次依赖 Mihomo/MMDB。
- .github/workflows/s5m-routeros-installer.yml：把 RouterOS Dockerfile、MMDB bootstrap、RouterOS cont-init 和 service 文件纳入 PR/push 触发范围；更新启动等待、状态 flags、随机 root-dir 和 liveness 契约断言。
- scripts/tests/s5m-agent-image-workflow-contract.py：增加 240 秒启动窗口、健康/不健康 flags、随机 root-dir 和安装输出契约。

### 144.3 本轮进一步审计发现、尚待 CI/实机验证的风险
- RouterOS installer 当前只做地址/路由的精确网段冲突匹配；尚未证明能检测所有更宽前缀覆盖的重叠网段（例如已有 /16 覆盖默认 /24）。需在不引入误报的前提下补充前缀重叠测试。
- 资源预检目前只打印 free-memory/free-hdd-space，没有根据架构、镜像大小与 RouterOS remote-image 行为实施硬性容量门槛；应继续审查是否能从可信 manifest/镜像元数据得到安全阈值，避免用臆测阈值拒绝设备。
- 每次失败都会保留唯一 root-dir 供诊断；这解决重试互相阻塞，但长期失败会积累未引用镜像目录。当前不自动递归删除，避免破坏用户文件；需要补充只读 orphan inventory 与明确的人工清理步骤。
- RouterOS liveness 只代表 Agent API 控制面存活，不代表 Mihomo/DNS 数据面健康。必须在状态/遥测中独立呈现数据面 readiness；不得把容器 healthy 标签解释为代理转发已经可用。
- 当前 GitHub CI 为脚本/契约和镜像构建验证，不是 RouterOS 7.25.3 x86 真机测试；仍需用户设备实测安装、未绑定注册、绑定后数据面启动、容器重启、失败回滚与再次安装。

### 144.4 验收边界
- 所有改动仅在 dev；不修改 main， 不合并、不发布版本镜像、不晋级 stable。
- 不删除持久化目录 /data、旧 root-dir 或任何用户数据；唯一 root-dir 只解决新尝试之间的冲突，不自动清理历史失败现场。
- 以最终 dev HEAD 的 Branch Validation、RouterOS Installer、Agent image contract、Documentation validation 为准。CI 全绿仍不能替代 RouterOS 真机回归。


### 批次 144 补充 — RouterOS 启动状态瞬态处理
- 安装器增加 stopped 连续观察计数：容器启动命令后的短暂 stopped 状态不会立即触发回滚；只有 stopped 且没有 starting/starting-with-healthcheck/running 状态连续持续 10 秒才判定启动提前退出。
- RouterOS Installer workflow 与 Agent image contract 同步增加 stopped 瞬态保护断言。


### 批次 144 补充 — MMDB 初始化与 Agent 注册控制面隔离
- 进一步审计发现，RouterOS 镜像此前把 18-mmdb-bootstrap 放在全局 cont-init.d。即使 healthcheck 不再要求 MMDB ready，只要 MMDB 校验/持久化配置验证失败，s6 服务启动仍会被全局初始化脚本阻断，Agent 注册 API 依然无法启动。
- RouterOS Dockerfile 现在将 MMDB bootstrap 打包为 /usr/local/bin/s5m-mmdb-bootstrap，不再作为全局 cont-init 脚本。
- RouterOS Mihomo longrun 服务先独立重试 MMDB bootstrap（失败间隔 30 秒），再等待 Agent 数据面授权门控；Agent longrun 不依赖该服务，因此注册控制面可以先启动。
- 增加 Go 契约测试、RouterOS Installer workflow 与 Python image contract 断言，防止 MMDB 初始化重新进入全局启动阻塞链。


## 批次 145 — RouterOS 安装器 CIDR、健康检查与并发/回滚加固（2027-01-01）

### 145.1 修复内容
- `scripts/install-s5m-agent-routeros.rsc`：
  - 在创建持久化目录及更改全局 tmpdir 前，对选定内置存储执行随机唯一目录创建/查找/删除探针；容量仍只输出诊断值，不使用未经实测的硬阈值。
  - 校验 subnet 是规范 IPv4 网络地址（/1–/30），并校验 gateway/containerAddress 属于同一子网、前缀一致且为不同可用主机地址；网关地址前缀从 subnet 派生，不再硬编码 /24。
  - 修正存储写探针路径在 storage=auto 时提前拼接的问题：现在在 auto 存储识别完成、安装锁取得后再解析 flash/ 前缀。
  - 新增 IPv4 CIDR 范围重叠函数；扫描 RouterOS interface address（包含动态地址）和 IPv4 routes，检查前缀包含关系，不再只比较完全相同的网段。
  - 容器启动成功条件收紧为 RouterOS `healthy`；仅 `running` 时继续等待，避免健康检查尚未通过就输出安装成功。
  - 增加同一 RouterOS 用户作用域的全局安装锁，避免同一安装器并发修改全局 `/container/config tmpdir` 和网络对象；异常中断后需人工确认并清除陈旧锁。
  - `/container/add` 在返回异常前可能已创建对象；回滚时仅在容器名称、root-dir、镜像引用和 VETH 接口全部匹配本次安装参数时接管清理，否则保留对象并告警。
- `docs/ROUTEROS_NATIVE_AGENT_CN.md`：同步 CIDR 检测、healthy 成功条件、安装锁恢复方式及现有 forward firewall 规则边界。
- `scripts/tests/s5m-agent-image-workflow-contract.py`：增加上述脚本契约断言。

### 145.2 保留的安全边界
- 不自动添加 RouterOS firewall filter accept 规则，不放宽现有 LAN/WAN 转发策略。
- 不设定未经设备与镜像实测的磁盘/内存硬阈值；脚本保留资源诊断输出。存储容量不足仍由 RouterOS 创建/拉取错误触发安全回滚，不能把诊断性 free-space 值误当成可靠可用容量。
- 不自动清理旧 root-dir、持久化数据或失败镜像层。
- LAN 全量 TCP/UDP 透明代理仍为独立实施与实机验收阶段。

### 145.3 验收边界
- 仅修改 dev；不改 main、不合并、不发布 stable 镜像。
- 静态 contract/CI 不能代替 RouterOS 7.25.3 x86 实机验证，尤其是 `ip-prefix` containment、`/container/add` 异常回滚和强制中断锁恢复。


### 145.4 RouterOS IP-prefix 类型修正（2027-01-01）
- 依据 RouterOS 官方 scripting 类型说明，`:toip` 转换目标是 `ip`，而 CIDR containment 的 `in` 运算需要 `ip-prefix`。修复了 CIDR helper 中把 `address/prefix` 字符串错误交给 `:toip` 的问题：先对网络 IP 执行地址运算，再用 `:parse ":return IP/prefix"` 构造真正的 `ip-prefix` 值。
- 为 subnet、gateway、containerAddress 增加转换类型校验；删除遗留硬编码 gateway `/24` 的重复预检查。
- 增加 contract assertions，禁止回归到对 CIDR 字符串调用 `:toip`。
- 依据：MikroTik RouterOS Scripting 文档的数据类型、`in` 运算、IP bitwise 运算与 `:parse` 命令说明。该检查仍需 RouterOS 7.25.3 真机执行确认。


## 批次 146 — RouterOS CIDR 类型修复后的设备自测入口（2027-01-01）

- 新增 `scripts/tests/routeros-cidr-selftest.rsc`，只执行 RouterOS IP 运算，不修改接口、路由、NAT、容器或文件。
- 覆盖不同前缀嵌套、完全相同网段、相邻网段、不同网段及单主机包含关系。
- RouterOS Installer workflow 将自测文件纳入 contract 验证和可下载 artifact；Agent image contract 同时验证自测用例和关键 ip-prefix 解析表达式。
- 部署手册增加 RouterOS 7.25.3 实机运行命令。只有输出 PASS 才继续后续安装验证。
- 该自测未在用户实机执行前，不宣称 RouterOS CIDR 运算已完成设备验收。


## 批次 147 — 根据 RouterOS 7.25.3 实机失败修正 CIDR 重叠算法（2027-01-01）

### 147.1 实机失败证据
- 用户在 RouterOS 7.25.3 x86 执行 `routeros-cidr-selftest.rsc`，首个用例 `172.30.250.0/24` 与 `172.30.0.0/16` 返回 FAIL。
- 该结果证明此前依赖 `:parse` 构造 `ip-prefix` 后再使用 `in` 的方案在目标设备上未通过；不得继续以静态断言或文档推导宣称该算法实机可用。

### 147.2 算法替换
- 安装器和只读自测统一改为 IPv4 掩码包含判断：分别将一侧规范网络地址应用另一侧掩码，若结果等于另一侧网络地址，则两个 CIDR 范围重叠。
- 逻辑对称，不依赖动态构造 `ip-prefix`、`:parse` 或 `in`；保留地址类型校验及现有网络扫描范围。
- 自测新增反向参数顺序的 /16 包含 /24 用例；契约测试同步验证掩码逻辑并禁止回归旧实现。

### 147.3 验收边界
- 仅修改 dev；不修改 main，不合并、不安装、不发布镜像、不晋级 stable。
- 必须重新在 RouterOS 7.25.3 x86 执行更新后的只读自测并取得完整 PASS 输出；在此之前安装器 CIDR 冲突检测仍未通过实机验收。


## 批次 148 — CIDR 实机验收记录与部署手册实现说明校正（2027-01-01）

### 148.1 实机验收证据
- 用户在 RouterOS 7.25.3 x86 实机执行更新后的只读函数诊断，确认 IPv4 地址、掩码、网络地址及双向包含判断结果正确；/24 位于 /16 时 matches=true，反向参数顺序亦通过。
- 用户随后执行更新后的 routeros-cidr-selftest.rsc，得到：PASS: all S5M-Agent RouterOS IPv4 CIDR overlap self-tests passed.
- 以上结果关闭批次 147 的 CIDR 算法实机阻塞项；只证明 CIDR 计算逻辑，不代表安装器完整安装、容器回滚或 LAN 透明代理通过实机验收。

### 148.2 文档一致性修正
- docs/ROUTEROS_NATIVE_AGENT_CN.md 原先仍描述已废弃的运行时 ip-prefix / :parse / in 算法，与当前安装器及自测实现不一致。
- 已改为准确说明：CIDR 重叠判断使用 IPv4 地址和掩码按位运算；:toip 仅处理拆分后的 IPv4 地址部分；不再构造 ip-prefix，也不调用 :parse 或 in。
- 不改变安装器运行逻辑、网络资源、容器、镜像或数据。

### 148.3 下一阶段审计范围
- 审计 scripts/install-s5m-agent-routeros.rsc 的失败回滚与再次安装路径，重点覆盖 /container/add 部分成功、stop/remove 失败、容器仍运行、mount/NAT/VETH/Bridge 依赖关系、tmpdir 恢复失败及全局安装锁异常中断。
- 将静态契约升级为隔离的失败注入/状态矩阵；不得调用真实 RouterOS、systemd 或生产主机，不得自动删除用户数据或历史 root-dir。
- 对不能证明归属的资源必须保留并报告，不能为了“清理干净”扩大回滚范围。

### 148.4 验收边界
- 仅修改 dev；不修改 main，不合并、不安装、不修改 LAN、不发布镜像或晋级 stable。
- 本批 CIDR 自测已由用户实机通过；部署手册修正仍需最终 dev HEAD 的 Documentation validation、RouterOS Installer 与 Branch Validation 结果确认。

## 批次 149 — RouterOS 安装器回滚身份复核与网络依赖保护（2027-01-01）

### 149.1 审计发现
- 原回滚路径对 /container/add 返回的已捕获 ID 直接执行 stop/remove；在安装期间容器对象被外部修改、替换或记录变得不明确时，没有在破坏性操作前重新核验 root-dir、remote-image 与 interface 三元组。
- 原网络资源回滚对 Bridge Port、VETH、网关地址和 Bridge 逐项尝试删除，但单个子对象删除失败后仍继续尝试删除其父级对象，缺少依赖链保护。

### 149.2 修复
- 回滚停止/删除容器前重新按名称读取唯一容器记录，并核验 root-dir、remote-image、interface 与本次安装参数完全一致；记录缺失、重复或属性变化时拒绝 stop/remove，并保留全部依赖资源。
- 网络回滚按 Bridge Port → VETH → 网关地址 → Bridge 顺序执行；任一子对象删除失败时，不再尝试删除其父级对象，并输出明确保留原因。
- Mount 与 NAT 清理失败分别输出保留对象诊断；不递归删除存储目录、/data、root-dir 或镜像层。
- 扩展 Agent image contract 与 RouterOS Installer workflow 检查，覆盖实时容器身份复核、删除顺序和父级资源保护。

### 149.3 尚未完成的验证
- 代码已提交 dev，但当前尚无本批最终 HEAD 的 CI 成功证据；GitHub API 对本次提交查询暂未返回 workflow run。
- RouterOS RSC 运行时语法及错误处理语义尚未在 RouterOS 7.25.3 真机验证；契约 grep 不等于执行验证。
- 下一步需运行 Python image contract、RouterOS Installer workflow、Branch Validation 和 Documentation validation；如 CI 通过，再评估是否补充独立故障注入状态矩阵。

### 149.4 验收边界
- 仅修改 dev；不修改 main，不合并、不执行 RouterOS 安装、不修改 LAN、不发布镜像或晋级 stable。
- 任何容器身份无法确认或依赖对象删除失败的情况均采取保留策略，不扩大回滚范围。

## 批次 145 — RouterOS 安装器取消自动备份与资源回滚（2027-01-01）

### 145.1 用户决定
- 用户明确表示不需要备份回滚，要求移除。
- 本批只移除 RouterOS 安装脚本失败后的自动资源回滚；不改数据库事务回滚、GHCR stable 标签晋级恢复或其他独立机制。

### 145.2 实现
- `scripts/install-s5m-agent-routeros.rsc`：删除失败后自动停止/删除容器、移除 Mount/NAT/Bridge Port/VETH/网关地址/Bridge 的逻辑，以及容器身份复核、回滚安全门和相关 ID 跟踪。
- 安装失败时保留已经创建的资源、持久化目录和部分镜像数据，不自动停止或删除任何资源；输出容器、Bridge、VETH、NAT、Mount、root-dir 和 data 路径供人工检查。
- 保留全局 `tmpdir` 条件恢复与安装互斥锁释放。这是恢复 RouterOS 全局运行设置和本次脚本运行状态，不是资源备份/回滚。
- `.github/workflows/s5m-routeros-installer.yml`：删除原先要求回滚实现存在的断言，改为验证安装脚本不包含自动停止/删除/资源回滚命令。
- 更新 RouterOS 实机手册与 Agent 部署文档，明确失败现场保留策略和人工检查责任。

### 145.3 验收边界
- 所有改动仅在 `dev`；不改 `main`，不合并、不发布 stable 镜像。
- CI 必须验证最终 HEAD；尚未完成 RouterOS 7.25.3 实机失败场景验证。
- 安装失败后资源会保留并可能继续运行；操作者需根据诊断输出人工检查。该行为是用户明确选择的策略。


## 批次 150 — RouterOS S5M-Agent 容器启用原生最高权限（2027-01-01）

### 150.1 需求与官方能力核实
- 用户明确要求 TUN 使用最高权限。
- 核实 MikroTik RouterOS 7.24 Stable changelog：新增容器 privileged mode；RouterOS 7.25.3 高于该最低版本。
- RouterOS CLI 的原生容器参数包含 `privileged`、`user`、`devices`；运行容器时可使用 `privileged=yes`，进程用户可设置为 `user="0:0"`。这不是 Docker `--cap-add` 的等价逐项 capability 配置，而是 RouterOS 宿主级容器特权模式。
- 官方警告 privileged 容器可访问更多宿主设备和系统资源，存在影响 RouterOS 防火墙、设备及存储的风险；因此权限只针对专用 S5M-Agent 容器，镜像必须来自可信发布链。

### 150.2 实施
- `scripts/install-s5m-agent-routeros.rsc`：新建容器时设置 `user="0:0" privileged=yes`；不更改已存在容器，不触碰其他容器。
- `scripts/tests/s5m-agent-image-workflow-contract.py`：新增安装器契约断言，要求 root 用户和 RouterOS 原生 privileged 属性同时存在。
- `docs/ROUTEROS_NATIVE_AGENT_CN.md`：说明 RouterOS 特权模式的权限范围与风险，纠正残留的“失败时自动回滚网络资源”旧文案，继续明确失败资源保留策略。
- `docs/AGENT-DEPLOYMENT.md`：同步记录 RouterOS 专用 Agent 容器权限配置。

### 150.3 尚未完成的验证与明确边界
- 本次 GitHub 更新产生多个连续提交；最终 dev HEAD 为 `9ab8ee73317a5f549ee0c0c94c916bab7b2c99de`。早期提交触发的部分 workflow 因后续 push 被取消，不能算最终 HEAD 验收。
- 需要对最终 HEAD 运行 RouterOS Installer、Agent dev image validation、Branch Validation 和 Documentation validation；只有同一 SHA 的相关检查完成后才能报告 CI 通过。
- 用户实机尚未重新导入安装器验证 RouterOS 7.25.3 接受 `privileged=yes user="0:0"`，也未验证容器内 TUN 行为变化。
- privileged mode 只提升容器权限，不等于 VETH→Mihomo TUN 双向透明转发已实现；TCP/UDP/QUIC、DNS、回程、IPv6、回环隔离及 Mihomo 故障 fail-closed 仍未完成端到端实现和实机验收。
- 不修改 LAN/WAN、不执行实机安装、不发布 dev/stable 镜像、不合并 main；安装器仍不自动回滚失败资源。


## 批次 151 — 修复 RouterOS 安装器错误启用 privileged 模式（2027-01-01）

### 151.1 实机根因
- RouterOS 7.25.3 x86 实机上，安装器设置 `privileged=yes user="0:0"` 后容器内 `euid=32768`，`/run` 属主为 UID 32768；s6-overlay 报 `/run belongs to uid 32768 instead of 0` 并以 exit code 100 退出。
- 将容器恢复为 `privileged=no` 后，容器内 `uid=0/euid=0`，Agent Web、Mihomo API 与 DNS 监听能够启动。该实测不代表 TUN/LAN 透明代理数据面已经通过验收。

### 151.2 修复
- `scripts/install-s5m-agent-routeros.rsc`：新建容器明确使用 `user="0:0" privileged=no`；删除错误的“privileged=yes 是 TUN 必需权限”注释，说明实机观测到的 UID 与 s6-overlay 失败原因。
- `scripts/tests/s5m-agent-image-workflow-contract.py` 与 RouterOS Installer workflow：要求安装器显式使用 `privileged=no`，并禁止 `privileged=yes` 回归。
- `docs/ROUTEROS_NATIVE_AGENT_CN.md`、`docs/AGENT-DEPLOYMENT.md`：同步真实行为、运行边界和实机证据。

### 151.3 验收边界
- 仅修改 dev；不修改 main，不合并、不发布镜像、不执行 RouterOS 安装或修改实机网络。
- 必须以同一最终 dev HEAD 的 RouterOS Installer、Agent image contract、Branch Validation 和 Documentation validation 结果为准。
- `privileged=no` 下 Agent/Mihomo 基础服务启动与 TUN/LAN TCP/UDP 透明转发是不同验收项；不得将前者表述为后者已通过。

## 2027-01-01 RouterOS 安装器中断续装修复

- 修复范围：scripts/install-s5m-agent-routeros.rsc、对应静态契约测试、RouterOS 部署手册。
- 根因：安装器失败时按非破坏性策略保留已创建资源，但再次执行时把所有同名 Bridge/VETH/挂载/NAT 一律视为冲突，导致部分安装无法续装；用户实机遇到的 VETH already exists 即属于此类。
- 修复：对 Bridge、Bridge 网关地址、VETH、Bridge Port、NAT 和 /data 挂载进行逐项所有权标记及完整参数核验；仅对完全匹配的 S5M-Agent 资源复用，对缺少标记或参数不一致的资源 fail-closed；缺失项才创建。CIDR 冲突检测跳过已核验的 Agent 网关地址及其对应的已存在连接路由，其他重叠仍拒绝。
- 安全边界：不自动删除/停止容器或网络资源，不清理持久化目录及镜像层；已有同名容器会核验镜像引用、VETH、挂载列表及 user=0:0/privileged=no；兼容 RouterOS 默认 root（user 字段为空）及布尔值文本格式后，完全匹配才复用原容器与 root-dir；错误报告列出实际配置，任何不匹配均停止，不擅自替换。
- 验证状态：已检查安装器源文件中的资源复用分支、CIDR 检测顺序、存储路径解析顺序、无自动删除命令，并增加静态契约断言，覆盖已存在容器的精确配置复用。按当前任务约束，本轮未触发 GitHub Actions，也未在 RouterOS 实机导入验证；实机验证仍待执行。

- 2027-01-01 追加修正：实机反馈原有容器被通用配置比较误拒绝。现将容器字段先转换为文本比较，允许 `user` 为空（RouterOS 默认 root）或 `0:0`，允许 `privileged` 返回 `false` 或 `no`；其余字段不匹配时输出逐字段实际值和期望值，不修改现场资源。静态契约同步更新；仍待实机复验。


### 2027-01-01 追加修正：复用已存在的 Agent NAT 规则

- 实机反馈：安装器已完成容器配置预检，但在第 244 行因发现已有 `s5m-agent-routeros-nat` 规则而被旧的无条件冲突保护中止。
- 根因：前置资源核验已支持将唯一且参数完全匹配的 NAT 规则记录到 `existingNatId` 并复用；随后遗留的无条件 guard 却对任何同名规则直接报错，与后续复用分支矛盾。
- 修复：移除过时的无条件 guard；对同一 ownership comment 多条规则采取 fail-closed；唯一规则必须精确匹配 `chain=srcnat`、`action=masquerade`、`src-address=$subnet`，匹配后复用，不匹配则停止且不修改现场。
- 同步静态契约测试与 RouterOS 中文手册。仅更新 dev；不改 main、不发布镜像、不触发 CI、不修改 RouterOS 实机资源。实机重新导入结果待用户反馈。


## 批次 152 — RouterOS 安装器生命周期检测与 dev 镜像选择修复（2027-01-01）

### 152.1 实机证据与根因
- RouterOS 7.25.3 x86 日志显示镜像层全部完成（`download/extract done`），随后容器启动并输出 `*** healthy`。
- 安装器镜像阶段只检查 `extracting/stopped/running/failed`，未把 `starting`、`starting-with-healthcheck`、`healthy`、`unhealthy` 纳入完成态；自动启动容器可能直接越过 stopped/running 可观察窗口，造成 10 分钟误报超时。
- 用户从 dev 分支下载安装脚本，但脚本默认 `imageVersion=stable`，且原校验拒绝 `dev`；因此仅下载 dev 脚本并不代表安装了 dev Agent 镜像。

### 152.2 修复
- 镜像拉取/解压轮询现在检查 `extracting` 与全部相关生命周期/健康标志；当 extraction 已结束且容器进入 stopped、running、starting、starting-with-healthcheck、healthy 或 unhealthy 任一状态时，认定镜像阶段完成。
- `failed` 仍立即报镜像拉取/解压失败；容器健康异常交由后续 startup healthcheck 阶段给出准确诊断；healthy 状态不会再被误报为拉取超时。
- `imageVersion` 支持 `stable`、`dev` 和已发布数字 `X.Y.Z`。默认仍为 stable；需要测试 dev 镜像时必须显式设置 `imageVersion="dev"`，且先确认独立 dev-image workflow 已发布该标签。
- 同步 RouterOS installer workflow 静态契约、Agent 镜像契约测试和两份部署文档。

### 152.3 验收边界
- 修改仅在 `dev`；不合并 `main`、不发布镜像、不部署、不清理用户 RouterOS 现场资源。
- 本次只完成代码与静态契约修订；未启动 GitHub Actions，未声称 CI 或 RouterOS 实机复测通过。
- 现场原有 `/s5m-agent/data` 持久化目录及容器 root-dir 均保持不动；安装器失败仍保留诊断现场。


## 批次 153 — S5M-Agent dev 镜像工作流审计与发布保护修复（2027-01-01）

### 153.1 审计发现
- RouterOS TUN smoke test 的 `docker run` 两行续行符实际各包含两个反斜杠，Bash 不会按预期将后续参数续接到同一命令。
- 工作流要求从 `main` 手动触发，却在 dev 分支新增完整验证和发布逻辑；从 main 触发时会执行 main 上较旧的工作流定义，无法保证执行 dev 上的最新流程。
- 候选镜像发布前仅检查 manifest 可读取，未逐平台核验 AMD64/ARM64 实际镜像及 OCI revision。
- dev 标签更新缺少双镜像一致性保护；其中一个标签更新成功、另一个失败时，可能留下混合版本。

### 153.2 修复
- 将手动发布入口改为必须从 `dev` 分支触发，使执行的工作流定义和构建源码属于同一分支；继续锁定 `dev` HEAD，并在晋级前拒绝已过期源码。
- 修正 RouterOS TUN smoke test 的 Bash 续行符为每行单个反斜杠。
- 候选镜像晋级前检查 manifest 同时包含 Linux AMD64/ARM64；分别拉取两个平台镜像，核验实际平台及 `org.opencontainers.image.revision` 与 prepare 阶段锁定的源码 SHA 完全一致。
- 晋级前拒绝覆盖已存在的不可变 dev 版本标签；记录两个旧 `dev` 标签的 manifest digest，更新后逐个核验。任一更新或最终核验失败时，EXIT trap 尝试将两个移动标签恢复到原 digest。
- 扩展 `scripts/tests/s5m-agent-image-workflow-contract.py`，对分支触发约束、单反斜杠续行、双架构、源码 revision、不可变标签及 dev 标签回滚保护增加断言。

### 153.3 验收边界
- 本批修改仅提交到 `dev`；不修改或合并 `main`，不触发 workflow_dispatch，不构建/发布 GHCR 镜像，不移动 `dev`、`stable` 或 `latest` 标签。
- 当前已完成 GitHub 文件更新；尚未运行 Python contract、Go tests、Docker multi-arch build 或 GitHub Actions。不得将静态源码修改表述为 CI 通过。
- 双标签恢复依赖 GHCR 允许从已记录 digest 创建标签；若注册表恢复操作本身失败，工作流会输出 WARNING，仍需人工核验标签状态。不可变版本标签在晋级失败时可能保留，不能覆盖或自动删除。
- 下一步需在最终 dev HEAD 运行 Agent dev image workflow 的 contract job，并在获得明确授权后再手动触发实际 dev 镜像发布。


## 批次 154 — Agent / Server 镜像构建发布链全局审计修复（2027-01-01）

### 154.1 修复范围
- 仅在 `dev` 修改 Agent 正式镜像、Agent dev 镜像、Server 镜像发布工作流、Server 多架构 PR 验证工作流、Server Dockerfile 及镜像契约测试。
- RouterOS 安装器脚本未清理、未修改；未触碰生产容器、`/s5m-agent/data` 或其他持久化数据。

### 154.2 Agent 正式发布
- 修复正式发布工作流 RouterOS TUN smoke test 的 Bash 续行符，确保 `docker run` 的设备、capability 和 entrypoint 参数属于同一条命令。
- 正式发布现在允许对同一源码 SHA 的中断发布进行恢复：已有 Git tag 必须解析到当前 `GITHUB_SHA`；已有 GHCR 版本标签必须在 AMD64/ARM64 拉取后核对 OCI revision；其他 SHA 的标签仍拒绝覆盖。
- 已存在的同版本 GitHub Release 使用校验后的离线归档重新上传（`--clobber`）并更新说明；不存在时才创建。GHCR 版本标签仅创建一次，已有同 SHA 标签被复用，不会覆盖不同版本来源。
- latest 的旧 manifest 检查区分明确的 manifest not found 与认证/网络错误；无法确认旧标签状态时 fail-closed，不开始移动 latest。

### 154.3 Agent dev 首次初始化和中断恢复
- dev 标签晋级识别两个移动标签均缺失、单个缺失、两个均存在三类状态。
- 首次初始化或部分中断恢复时只创建缺失标签；任何已有标签必须核验 OCI revision 与本次构建锁定的源码 SHA 一致，不能把未知或旧版本标签当作安全基线。
- 两个标签均存在时沿用原先的双标签 digest 快照与失败恢复；最终检查两个镜像的 AMD64/ARM64 manifest、实际平台及源码 revision。
- Agent stable 工作流本身已有缺失标签 bootstrap 与混合状态保护，本批扩展了 Agent contract 对其状态分支、错误分类和 rollback 保护的断言。

### 154.4 Server 正式发布链重构
- 发布并发锁改为所有版本共享的固定组，`cancel-in-progress: false`，避免不同版本并发争抢 latest，也避免取消进行中的发布事务。
- build-only 可在任意分支执行；真正 `publish=true` 时强制仓库身份及 `refs/heads/main`，防止从 dev 手动触发正式版本或 latest 发布。
- 改为先推送 run-id/run-attempt 隔离的 candidate manifest，再验证 AMD64/ARM64 manifest、分别拉取两个架构并核验实际平台及 OCI revision；之后才创建不可变版本标签并晋级 latest。
- 版本标签如已存在，只在两个架构 OCI revision 都与当前源码 SHA 一致时复用；其他情况拒绝覆盖，支持发布中断后的同 SHA 恢复。
- 晋级前快照 latest digest；只有明确 not found 才按首次 bootstrap 处理，认证/网络/其他错误 fail-closed。latest 更新后核验版本标签与 latest digest 完全一致及双架构 manifest；失败时尝试恢复旧 latest digest。
- Server PR 多架构验证 workflow 加入发布契约测试触发路径及执行步骤。

### 154.5 Server 基础镜像供应链固定
- `server/Dockerfile` 的 Go builder 与 Alpine runtime 从可移动 tag 改为固定 multi-platform manifest index digest：
  - `golang:1.27.5-alpine@sha256:cf40e1b34de12ac6ed54971f02603801f1ae6071e4cf469d34af8b5f7ac5be3b`
  - `alpine:3.21@sha256:bc21487101ae47172509130ee1092cc273a831968d64b617776d1f69c81e42ab`
- 更新策略：基础镜像升级时先核实官方多架构 index digest，再同步更新契约测试并运行 Server 双架构构建验证。

### 154.6 契约测试与未完成验收
- 扩展 `scripts/tests/s5m-agent-image-workflow-contract.py`，覆盖正式 TUN 命令单反斜杠、同 SHA 发布恢复、GHCR revision 检查、Release 幂等上传、latest fail-closed，以及 Agent dev/stable bootstrap 状态保护。
- 扩展 `scripts/tests/s5m-server-image-workflow-contract.py`，覆盖 main-only 发布、全局发布锁、candidate→验证→版本标签→latest 晋级、失败恢复和基础镜像 digest pinning。
- 本批未手动 dispatch CI 或镜像发布工作流；dev 分支 push 规则自动触发了部分验证。提交 `b652105424a2a0f0febe4e0409498b8e374b92a7` 的 Documentation validation 已成功。Agent dev image contract workflow 在较早提交 `727fcf705f606a2f69089113e8ba273a30a0692b` 上失败于一个过时断言（测试要求硬编码 `ghcr.io/tony855/s5m-agent:`，但实际工作流使用 `matrix.image` 动态标签）；同一 run 的 Agent/Server runtime capability Go tests 均成功。已将断言改为验证 `image: s5m-agent` 矩阵项及动态 tag 表达式，修复提交 `85e4abfb4984a80bbbc2f302bf7bb697a3fa18cf`；尚未在最终 HEAD 重跑验证。Branch Validation 的先前运行尚未提供最终结果；当前最终 dev HEAD 尚无关联的 Actions run。尚未获得最终 HEAD 的 Agent/Server 镜像 contract、Docker AMD64/ARM64 build 全部通过证据。不得宣称 CI 全部通过、镜像已发布或 latest/stable/dev 标签已改变。
- 尚需在最终 dev HEAD 运行 Agent image contract、Server image contract、Agent dev validation、Server multi-architecture validation、Branch Validation 与 Documentation validation；再依据 CI 结果修正问题。
- 本批不修改 main、不合并、不触发发布工作流、不推送 GHCR、不晋级 latest/stable/dev，不执行部署。


### 154.7 Server 发布前运行时健康门追加
- 将 Server candidate 运行时验证拆分为独立 job，依赖 candidate manifest 验证，并在晋级 job 之前完成。
- 使用一次性 PostgreSQL 17 service 创建隔离的应用/维护角色与数据库；拉取 candidate AMD64 镜像，按生产 compose 的必要环境变量启动容器，并验证 `/api/v1/health` HTTP 响应及 Docker HEALTHCHECK 最终进入 `healthy`。
- 运行时 smoke 失败时不会创建/移动版本标签或 latest；晋级 job 依赖 runtime_smoke 成功。
- 此 smoke 使用临时数据库与临时容器，不连接生产数据库，不挂载或触碰生产数据。


### 154.8 不可变标签预检错误分类补强
- Agent dev 与 Server 发布在检查不可变版本标签时，只有明确的 `not found` / `manifest unknown` 才视为标签尚不存在；认证失败、网络错误及其他 registry 错误均 fail-closed，不再误当成可创建标签。
- 对应 Agent / Server publication contract 增加断言，防止回退为“任何 inspect 失败都继续创建/覆盖”的行为。


### 154.9 CI 暴露的旧断言修复与 Server contract 接入
- 自动触发的 Agent dev contract run 在较早 SHA 上失败于旧断言：测试要求硬编码 `ghcr.io/tony855/s5m-agent:`，而 dev 工作流正确使用 `matrix.image` 动态标签。该 run 的 Agent/Server runtime capability Go tests 均通过。
- 已将断言修正为验证标准镜像矩阵项及 `ghcr.io/tony855/${{ matrix.image }}:` 动态标签表达式；不改变实际镜像命名或发布行为。
- 将 `s5m-server-image-workflow-contract.py` 加入 Branch Validation 的 Server job，确保 dev/main 分支验证都会执行 Server 镜像发布契约；此前仅 Server PR validation 和手动 Server build workflow 执行该脚本。
- 该断言修复及 Branch Validation 接入尚待最终 dev HEAD 的自动 CI 结果确认。


### 155. Alpine 基础镜像统一升级至 3.25.1
- S5M-Agent 标准镜像与 RouterOS 镜像统一使用 Docker Official Image 的 Alpine 3.25.1 多架构 index digest：`alpine:3.25.1@sha256:d9cf96350ec9866cddd85dd2e5aabdde338cd3171de5cac73f2d3f02f3eb21e6`。
- S5M-Server runtime 同步到相同 Alpine 3.25.1 index digest；Go builder 使用 Go 1.27.5 + Alpine 3.25 的官方多架构镜像：`golang:1.27.5-alpine3.25@sha256:8a75a689dd0c842764e6df05ff6d8a06fd2c2824f3668352f747bef28e6b39fa`。
- Agent 与 RouterOS Agent 共用同一个 `ALPINE_IMAGE` build arg，确保 builder、下载阶段和 runtime 不发生 Alpine 小版本漂移；Server builder/runtime 的 Alpine 系列保持一致。
- Agent / Server 镜像契约测试增加精确版本与 digest 断言，并拒绝旧的 Alpine 3.24 / 3.21 引用。
- Digest 来源：Docker Official Image 的 Alpine 3.25.1 标签索引及 Go 1.27.5-alpine3.25 标签索引；升级时必须重新核验官方多架构 index digest。
- 本批仅更新 dev 分支 Dockerfile、契约测试和实施台账；不触发手动 CI、不发布镜像、不修改 main、不部署生产容器或数据。dev push 自动触发的验证结果需后续单独检查。


## 批次 156 — GitHub Actions 重复验证与重复执行收敛（2027-01-01）

### 156.1 审计问题
- Agent dev image workflow 与 Agent official image validation 在 Agent 源码 PR 上重复运行 Agent Go 全量测试和镜像契约脚本；dev workflow 的 Go 测试入口同时覆盖 Server capability 子集，而 PR/push 已分别有 Server CI / Branch Validation 负责完整测试。
- Installer Validation 的外部 PostgreSQL job 再次执行完整 Server PostgreSQL 测试、go vet 和 Server build；同一 PR 的 Server CI 也执行这些检查。Installer Validation 另有 local PostgreSQL 17 job，专门验证生产默认隔离实例运行器，属于不同数据库运行模式，予以保留。
- 旧 workflow-test-dedup.py 只识别少量单行命令，无法检查 YAML 多行 run block、Go test/vet/build 命令和跨 workflow 重复调用。

### 156.2 整改
- s5m-agent-dev-image.yml：PR 触发范围移除 agent/**。Agent 源码 PR 由 s5m-agent-image.yml 负责 Go tests、契约测试和不发布的 AMD64/ARM64 镜像构建；dev image workflow 的 PR gate 专注 Server Agent capability 变更及 RouterOS/镜像发布静态契约。
- s5m-agent-dev-image.yml：移除重复的 Agent/Server Go test 与 vet 执行步骤。dev push 的完整运行时测试由 Branch Validation 负责；Server 相关 PR 由 Server CI 负责。手动 dev 镜像发布仍依赖同一 contract job，不改变候选镜像构建、晋级或标签回滚逻辑。
- installer-validation.yml：保留本地 PostgreSQL 17 隔离实例完整测试，以验证生产默认测试路径；移除重复的外部 PostgreSQL 全量 Server tests、go vet 和 Server build。保留 Go module 下载/整洁检查及独立 handler benchmarks。
- workflow-test-dedup.py：解析 YAML literal/folded 多行 run block，检查直接测试脚本、Python unittest、Go test/vet/build 在单 workflow 内重复执行；跨 workflow 相同命令输出审计清单，供结合触发路径和执行环境复核，不把合法的独立环境验收误判为失败。
- workflow-test-dedup.yml：更新检查任务名称以匹配扩展后的检查范围。

### 156.3 安全边界与验证
- 仅修改 dev；不修改 main，不合并、不发布 GHCR 镜像，不移动 dev/stable/latest 标签，不部署生产容器，不触碰 /opt/s5m-agent/data。
- 不删除 RouterOS 安装器脚本，不修改安装器运行逻辑。
- 本次 workflow 变更由 GitHub Actions 自动触发；必须以最终 dev HEAD 的 Workflow test de-duplication guard、Agent image validation、Agent dev contract、Server CI、Installer Validation 和 Branch Validation 结果为准。
- 本批没有将不同数据库模式、真实浏览器验收、RouterOS 专项或镜像多架构构建合并成单一 mock 检查；这些仍作为独立验收保留。


### 156.4 首轮 CI 反馈修正
- Agent dev image workflow 的 PR/push contract job 原先由静态契约断言要求包含 Go runtime tests。改为该工作流仅保留 workflow_dispatch 入口：dev push 由 Branch Validation 验证，Agent PR 由 official image validation 验证；手动 dev 镜像发布仍在发布前运行 Agent/Server runtime capability tests、RouterOS shell 检查及 publication contract。
- 将 s5m-agent-dev-image.yml 纳入 s5m-agent-image.yml 的 PR paths，确保修改手动发布工作流本身时仍执行正式 Agent workflow contract 与非发布双架构构建验证。
- 去重解析器对 bash -n / sh -n 语法检查的脚本路径产生误报；增加命令边界约束与自测，区分语法检查和实际脚本执行。


### 156.5 发布入口契约同步
- CI 首轮发现 Agent 镜像工作流契约仍要求 dev image workflow 必须含有 push 分支过滤器；工作流现已改为仅手动 dispatch，且在 job 内强制 `GITHUB_REF=refs/heads/dev`。同步更新契约测试，检查手动入口和 dev 分支硬性约束，不放宽发布分支保护。


### 156.6 移除 Installer Validation 中的 Server 镜像契约重复入口
- Installer Validation 原先因 Server 镜像工作流文件变化而触发，并再次执行 s5m-server-image-workflow-contract.py；该检查已由 Server Multi-Architecture Image Validation（PR）、Branch Validation（dev/main push）及正式 Server 镜像工作流（手动发布）分别负责。
- 从 Installer Validation 移除 Server/Agent 镜像工作流路径及重复的 Server 镜像契约步骤，Installer Validation 只负责安装器自身和相关运行时测试。


### 156.7 手动发布入口断言补齐
- 最终 HEAD 的 Agent/Branch Validation 暴露契约测试仍要求 dev image workflow 含 push 触发器，与本轮去重设计的 manual-only 入口冲突。
- 更新契约为明确禁止 push/pull_request 触发，并继续要求 workflow_dispatch、refs/heads/dev 检查及所有镜像构建/晋级 job 仅在手动 dispatch 时运行。


### 156.8 去重清单补充 shell 工作目录跟踪
- 首轮跨 workflow inventory 将 `(cd agent && go test ./...)` 与 source archive 中先切换到临时 Server 目录后执行的 `go test ./...` 误归为同一命令。
- 去重解析器现在跟踪 run block 内的持久 `cd` 与 scoped subshell `(cd DIR && ...)`，按实际工作目录区分 Go 命令；新增自测覆盖这两种写法。


### 156.9 修正工作目录跟踪正则的转义
- 去重解析器新增 scoped/persistent cd 跟踪后，首轮 guard 在自测阶段发现正则转义过度，尚未进入 workflow 扫描。
- 修正为真实 shell 括号、空白及路径匹配，并确保自测中的换行是实际 run block 换行；待最终 HEAD guard 再次确认。


### 156.10 Agent 官方镜像 PR 验证与发布锁隔离
- Agent 官方镜像工作流原先让 PR 非发布验证与正式 release 共用 `s5m-agent-official-release` 且 `cancel-in-progress: false`。一个旧 PR 验证运行可长时间占用发布锁，使最新 PR 验证排队等待。
- 改为 workflow_dispatch 正式发布继续使用全局互斥锁且不可取消；PR 验证按 PR number 独立分组，并允许新提交取消同 PR 的过期验证。发布事务安全和 PR 验证新鲜度分别保障。


- 同步更新 Agent image workflow contract：正式 release 保持固定全局锁且不可取消；PR validation 必须使用 per-PR concurrency group 并允许取消过期验证。



### 156.11 Installer Validation PostgreSQL benchmark 角色初始化修复
- 最终 HEAD CI 显示 Installer Validation 的安装器测试与本地 PostgreSQL 17 隔离集群检查均通过；唯一失败来自外部 PostgreSQL service 的 Agent list handler benchmark：测试通过管理员连接创建隔离数据库并指定 OWNER `s5m_test_app`，但 service 只初始化了默认 postgres 角色，未创建应用角色。
- 在 Installer Validation 中安装 PostgreSQL client，并在 benchmark 前使用一次性 service 的管理员 URL 创建受限 LOGIN 角色 `s5m_test_app`，将 disposable `s5m_test` 数据库所有权授予该角色。密码仅用于临时 CI 数据库，与工作流中的应用测试 URL 保持一致。
- 不跳过、不弱化 Agent list handler benchmark；继续执行 30/100/500/1000 Agent 数据规模的完整基准准备与响应正确性检查。
- 本修复只影响 dev 的 CI 测试环境，不修改安装器脚本或生产数据库，不触碰生产容器和 `/opt/s5m-agent/data`。需以新 HEAD 的 Installer Validation、Server CI、Branch Validation 和 de-dup guard 结果重新验收。

### 批次 157 — RouterOS F 方案 TUN 能力实测探针与 fail-closed 修复（2027-01-01）

- RouterOS Agent 不再仅凭 `S5M_ROUTEROS=1` 静态宣称 TUN 可用；新增 Linux TUN 能力探针，实际打开 `/dev/net/tun` 并执行 `TUNSETIFF`，使用唯一临时接口名，关闭文件描述符后清理临时接口。
- RouterOS 心跳的 `tun_supported` 改为来自真实设备/权限探测；缺少设备或缺少创建 TUN 接口的权限时报告 `false`。
- RouterOS 配置规范化与 Mihomo s6 启动门禁共用能力检查；未通过 TUN 探测时拒绝启用/应用 gVisor TUN，也不会启动 Mihomo 数据面，不允许仅靠 YAML 强制开启。
- 增加能力不可用、普通文件冒充 TUN 设备、RouterOS 能力状态切换及启动门禁等单元测试；Dockerfile 已通过 `COPY agent/*.go` 自动包含新 Go 文件。
- 首轮 Agent Go CI 在旧测试 `TestRouterOSProductionConfigTransactionKeepsTUNRouteOptionsDisabled` 失败：测试没有注入 TUN capability，普通 runner 因此被新门禁正确拒绝。已为该测试注入正向能力夹具；修正后的精确 HEAD 尚未取得新的 CI 结果。
- 更新 Agent API contract，说明能力快照与本地配置事务的双重门禁。
- 本批仅完成 TUN 能力真实性与 fail-closed 修复；**尚未完成 F 方案双 VETH、LAN IPv4/IPv6 网关、TCP/UDP 策略路由、DNS 劫持/监听和 RouterOS 防绕过规则**。
- 自动化验证：当前提交尚未取得精确 HEAD 的 GitHub Actions 成功结果；不得将历史 CI 结果视为本批通过。
- 实机验证：尚未在 RouterOS 7.25.3 x86 实机验证 `TUNSETIFF`、gVisor TUN 收发包或完整 LAN 数据路径。未发布镜像、未部署、未修改 `/s5m-agent/data`。

### 批次 158 — RouterOS F 方案双 VETH 安装器基础（2027-01-01）

- RouterOS 安装脚本增加独立 LAN VETH：`veth-s5m-agent-lan`，默认地址 `192.168.88.2/24`，加入现有 `bridge1-Lan`；不配置 LAN VETH 默认网关，保留管理 VETH `veth-s5m-agent` 的 `172.30.250.1` 默认出口。
- 新建容器时将管理 VETH 与 LAN VETH 一起传入 RouterOS `/container interface` 多值属性；现有容器只允许从精确匹配的旧单 VETH 配置升级，或复用精确匹配的双 VETH 配置。
- 对 LAN bridge、VETH 资源归属、LAN VETH 地址、DHCP lease 和 ARP 邻居进行预检；已有资源不匹配时拒绝覆盖。未删除/清理任何旧资源。
- RouterOS CLI 文档确认 `/container interface` 类型为 `multi { interface: iface_enum }`，并确认 RouterOS 支持把 VETH 直接加入 LAN bridge、VETH 内可配置 IPv4/IPv6 地址。参考 MikroTik Container CLI 与 VETH 文档。
- 更新 Agent image workflow contract，要求双 VETH、无 LAN 默认网关、旧配置升级边界保持一致。
- **当前仅完成双 VETH 接入配置的安装器代码；尚未实现容器内部 Linux 双网卡转发/策略路由、Mihomo TUN 回程隔离、RouterOS LAN DHCP/RA 默认网关切换、IPv6 前缀/回程、DNS LAN 监听/劫持、TCP/UDP 防绕过和真实数据包验收。**
- 安装器脚本尚未在 RouterOS 7.25.3 实机导入/执行；仅能通过静态契约和后续 CI 检查，不能视为实机验证。
- 不部署、不发布镜像、不触碰 `/s5m-agent/data`，不修改 `main`。

### 批次 158.1 — RouterOS TUN 契约与双 VETH 静态验证修正（2027-01-01）

- 首轮 Agent CI 的 Go tests、go vet、Mihomo init safety 均通过；部署/镜像契约测试失败是因为旧断言硬编码 `tun_supported=true`，与新增的真实 TUN 探测策略冲突。已改为检查动态探测函数、TUNSETIFF 和数据面启动门禁。
- 已更新 RouterOS 生命周期/部署/双仓库架构文档：明确 RouterOS 主机仍由 RouterOS 管理路由和防火墙；仅 Agent Alpine 容器内部可使用经能力探测确认的 gVisor TUN。不得在 RouterOS 主机执行 Linux host route/nftables/iptables 操作。
- 最新双 VETH + 静态契约修复提交尚未获得新的精确 HEAD Actions 结果；不得把上一轮 Go tests 通过误报为最新提交 CI 全绿。

### 批次 158.2 — LAN VETH 命名及 Bridge 所有权边界（2027-01-01）

- 将 LAN VETH 名称调整为 `veth-s5m-lan`，控制在 Linux 网络接口名 15 字节上限内；RouterOS 文档说明 VETH 在容器内以对应接口名出现。
- 增加“同名 LAN VETH 已加入其他 Bridge”检测；安装器拒绝自动迁移已有 VETH，避免改变其他网络拓扑。
- 更新静态契约，验证接口名长度、LAN bridge ownership 和 F 方案多接口参数。
- 当前 Actions 尚未提供最新 HEAD 的运行结果。先前失败的 Agent workflow contract 静态断言已按真实 TUN 探测逻辑更新；需等待最新 CI 精确 SHA 结果。
- 仍未实现容器内部策略路由/转发、DNS LAN 监听、DHCP/RA 切换及 IPv6 PD；双 VETH 安装器不能单独构成可用透明代理。

### 批次 159 — RouterOS F 方案容器内双栈策略路由与 DNS 入口（2027-01-01）

- Agent 本地配置与 Master per-delivery capability projection 同步强制 RouterOS 管理型 gVisor TUN、IPv4/IPv6、LAN DNS listener `192.168.88.2:53`，以及 UDP/TCP DNS `dns-hijack`；同时移除 Mihomo 自动改路由/自动重定向和 route-exclude 配置。
- 新增容器内部 `network-policy.sh`：仅匹配从 `veth-s5m-lan` 进入的转发包，分别为 IPv4/IPv6 建立策略路由表 2022；先写入 `unreachable default` 和兜底 `unreachable` 规则，只有检测到 `mihomo-tun` 后才切换为 `default dev mihomo-tun`。
- 开启的 IPv4/IPv6 forwarding 只发生在 Agent Alpine 容器网络命名空间；不在 RouterOS 主机执行 Linux sysctl/ip rule/ip route。
- 新增 s6 longrun 监督：Agent 控制面先启动，策略路由服务等待 LAN VETH，Mihomo 依赖该服务；TUN 消失或服务停止时恢复 unreachable 路由并关闭容器 forwarding。LAN VETH 尚未接入时不阻断 Agent 控制面。
- 新增 fake-ip 路由测试脚本，验证双栈 unreachable 基线、TUN 存在时路由切换、服务退出回退及 LAN VETH 缺失时不启用 forwarding；本地 shell harness 已通过。GitHub Actions 精确 HEAD 结果仍待确认。
- **未完成项**：RouterOS DHCPv4 gateway 切换、IPv6 RA/PD 与 Agent IPv6 LAN 地址、LAN IPv6 DNS 地址、RouterOS LAN-WAN 防绕过防火墙、完整回程验证和实机 TCP/UDP/QUIC/DNS/IPv6 测试。当前 DNS listener 使用默认 LAN IPv4 地址 `192.168.88.2`，尚未实现自定义 LAN 前缀的动态注入。
- 未执行实机安装/配置、未发布镜像、未触碰 `/s5m-agent/data`、未修改 `main`。

### 批次 159.1 — Agent Go 编译错误修复及 RouterOS workflow 触发范围（2027-01-01）

- 首轮精确 PR CI 在 Agent Go tests 编译阶段失败，原因是 `agent/config_transaction_test.go` 新增 DNS 断言使用 `fmt.Sprint`，但未导入 `fmt`；已补充导入。
- RouterOS installer workflow 的 pull_request/push path filters 增加 `agent/routeros/network-policy.sh` 和 `agent/routeros/tests/network-policy.sh`，确保后续改动会触发 RouterOS 专项检查。
- 最新提交的精确 HEAD CI 尚未全部完成；上一轮 Agent Go 测试失败不能视为修复后结果。无镜像构建/发布、无实机部署。

### 批次 159.2 — Master DNS 劫持 projection 完整性修正（2027-01-01）

- 代码复核发现 Master runtime capability projection 虽然建立了 managed `dns-hijack` YAML 节点，但 managed-key 输出列表遗漏该键；这会导致 Master 投影丢弃 DNS 劫持配置。
- 已将 `dns-hijack` 纳入 managed TUN 输出字段，确保 Master 下发与 Agent 本地规范化一致。
- Agent Go 首轮编译缺少 `fmt` 导入已修复；后续 CI 需验证最新提交，不能以旧 run 结果替代。

### 批次 159.3 — WebSocket 配置投影测试与 LAN DNS 断言（2027-01-01）

- 更新 Master Agent WebSocket RouterOS 配置投影测试：要求实际下发的 YAML 含 managed gVisor TUN、UDP/TCP DNS hijack、LAN DNS listener 和 IPv6，而不是旧的“无 dns-hijack”断言。
- 保留 `tun_supported=false` 的拒绝路径测试；能力探测失败仍不能下发/启动 RouterOS TUN。
- 最新精确 HEAD 的 Agent Go、Master Go、Mihomo Core 和 Installer Validation 检查仍需等待；上一轮缺少 fmt 的失败结果仅用于定位，不代表当前 HEAD。

### 批次 160 — RouterOS LAN DHCP 网关交接与 WAN 防绕过（2027-01-01）

- 安装器新增 RouterOS LAN IPv4 网关变量：LAN 子网 `192.168.88.0/24`，Agent 地址 `192.168.88.2`。
- 对匹配该 LAN 子网的 DHCP network entry，只更新 gateway 和 dns-server 为 Agent 地址；若 LAN bridge 上存在 DHCP server 但尚无对应 network entry，则创建该 network entry；无 DHCP server 时明确输出需手工设置客户端网关/DNS。
- 新增 IPv4 与 IPv6 RouterOS forward-chain anti-bypass drop 规则：从 `bridge1-Lan` 进入并准备从 WAN `ether1` 转发的流量被阻断，规则置于 forward chain 首位；Agent Mihomo 出口走独立管理 bridge，不匹配 LAN ingress 条件。
- 对同一 S5M ownership comment 的已有防绕过规则做精确验证；配置不匹配时拒绝覆盖。防绕过规则在启动容器前建立，避免 Agent 未就绪时 LAN 流量回退 RouterOS WAN 直连。
- 当前规则保证“不能绕过”，但 IPv6 RA 尚未把默认路由交给 Agent；在 IPv6 RA/PD 方案完成前，IPv6 客户端可能被 fail-closed 阻断而非成功代理。未实现完整 IPv6 网关交接。
- DHCP pool 是否排除 `192.168.88.2` 仍要求管理员预留；安装器当前检查已有 RouterOS 地址、DHCP lease 和 ARP 邻居，但未解析所有 DHCP pool range。
- 未在 RouterOS 实机导入执行；未发布镜像、未修改 `main`、未触碰 `/s5m-agent/data`。

### 批次 160.1 — 防绕过规则优先级与启用状态保护（2027-01-01）

- 对已存在的 S5M anti-bypass IPv4/IPv6 filter rule，验证 chain/action/in-interface/out-interface/disabled 状态；不匹配或被禁用时拒绝复用。
- 精确匹配的既有规则会被移动到 forward chain 首位，避免落在 FastTrack/accept 规则之后而失效。
- 新规则通过 `place-before=0` 插入首位；安装器静态契约同步检查 IPv4/IPv6 规则和 move 操作。
- 当前仍需 RouterOS 实机确认 RouterOS 7.25.3 的 filter rule move 行为及 LAN bridge 流量在 forward chain 中的接口匹配；尚未导入执行。

### 批次 160.2 — RouterOS DNS 默认监听差异测试修复（2027-01-01）

- 最新 Agent Go CI 发现 `TestAgentFirstBootDNSDefaultsMatchMasterFailClosedBaseline` 将标准版与 RouterOS 版 DNS map 做完全相等比较，未允许 F 方案要求的 LAN listener 地址差异。
- 已改为比较其余 DNS 策略字段一致，并明确断言 RouterOS listener 为 `192.168.88.2:53`。
- 该失败属于测试契约未更新；本批修复后的精确 HEAD 尚待 CI 验证。

### 批次 160.3 — 双 VETH 容器复用契约断言修正（2027-01-01）

- 最新 Agent Go tests、go vet、Mihomo init safety、RouterOS policy routing shell harness、s6 生命周期测试均通过；Mihomo v1.19.35 DNS Core 集成通过。
- Agent deployment contract 随后失败于旧日志断言 `Reusing verified existing S5M-Agent container;`，安装器当前已明确输出双 VETH 复用日志 `Reusing verified existing S5M-Agent container with both F-scheme VETH interfaces.`。
- 已更新静态契约断言以匹配新日志；完整 deployment contract 的修正后结果尚待下一轮 CI。

### 批次 160.4 — 旧容器双 VETH 迁移安全门禁（2027-01-01）

- 复核 RouterOS Container 配置变更生命周期后，不再假设修改运行中容器的 `interface` 属性会自动安全重启。
- 现有 Agent 若仍是旧单 VETH 配置，安装器预检要求容器已经处于 stopped；否则在创建新 VETH、修改 DHCP 或安装防绕过规则之前立即报错。
- 安装器不会自动执行 `/container/stop`，不会中断正在运行的生产 Agent；管理员需在维护窗口手动停止后重新导入安装脚本。
- 已更新 Agent workflow contract 和 RouterOS installer workflow 检查，保证该停止边界不被后续改动移除。


### 批次 160.5 — Agent 镜像工作流地址派生契约修正（2027-01-01）

- 精确 HEAD `4c4a319` 的 Agent 镜像工作流中，Go tests、go vet、初始化安全、路由模拟均通过，但部署/升级静态契约因继续查找旧字面量 `lanContainerAddress "192.168.88.2/24"` 失败。
- 安装器实际以 `lanAgentIPv4` 派生 `lanContainerAddress`；已将测试改为同时断言 IPv4 主地址与 `($lanAgentIPv4 . "/24")` 派生关系，不放宽安装器资源验证。
- 修复提交：`305a0c5603689d5fc1e9ef9f387d70dadac9c6cf`。后续 HEAD 继续进行 IPv4-only 范围调整，因此该修复结果需由新 HEAD CI 重新确认。

### 批次 161 — RouterOS F 方案本阶段收敛为 IPv4-only（2027-01-01）

- 按用户最新决定，本阶段跳过 IPv6 透明代理数据面：不实现 IPv6 policy routing、Agent 容器 IPv6 forwarding、IPv6 TUN 默认路由、RA、DHCPv6-PD 或 IPv6 DNS。
- Agent 容器网络策略管理器仅操作 IPv4 rule、IPv4 table 2022、IPv4 unreachable fallback 和 IPv4 forwarding；TUN 不存在或服务退出时继续 fail-closed。
- RouterOS Mihomo runtime YAML 与默认配置显式设置根级 `ipv6: false`、DNS `ipv6: false`，不保留 IPv6 Fake-IP range；Master runtime capability projection 同样强制关闭 IPv6。
- 更新 Agent、Master、WebSocket 配置投影测试及 workflow contract，确保 IPv6 数据面不被重新启用。
- 保留 RouterOS LAN → WAN IPv6 firewall drop 规则，仅作为防止客户端绕过 IPv4 代理的泄漏保护；该规则不代表 IPv6 透明代理已实现。
- 更新 Agent runtime lifecycle 文档和 PR #727 说明，明确 IPv4-only 阶段边界。
- 仅修改 `dev`；未合并、未发布镜像、未部署 RouterOS、未触碰 `/s5m-agent/data`。新 HEAD CI 与 RouterOS 7.25.3 实机 IPv4 数据包验收仍待完成。


### 批次 162 — RouterOS LAN 子网、默认网关与 Agent 入口地址纠正（2027-01-01）

- 按最新网络规划将 LAN 子网统一为 `192.168.16.0/24`。
- RouterOS LAN bridge 地址设为 `192.168.16.254/24`；DHCPv4 option 3（默认网关）必须下发 `192.168.16.254`，由 RouterOS 继续承担客户端默认三层网关职责。
- Agent LAN VETH 地址调整为 `192.168.16.1/24`，不配置默认网关；Mihomo DNS listener 调整为 `192.168.16.1:53`。
- DHCPv4 DNS server 下发 `192.168.16.1`，与默认网关分开配置。客户端将普通三层流量交给 RouterOS，RouterOS 再负责把需要透明代理的 LAN TCP/UDP 流量导入 Agent；Agent 不是 DHCP 默认网关。
- 修正安装器 DHCP network entry 的更新和创建逻辑，确保 gateway 使用 `$lanRouterIPv4`，dns-server 使用 `$lanAgentIPv4`；同步修正日志和最终输出。
- 更新 Agent 默认 RouterOS 配置、配置规范化、Master runtime capability projection、健康检查测试和 Agent image workflow contract；新增 RouterOS LAN gateway `192.168.16.254` 的静态契约断言。
- 本批仅提交到 `dev`，由 PR #727 跟踪；不修改 `main`，不合并、不发布镜像、不部署 RouterOS 实机，不触碰 `/s5m-agent/data`。变更后精确 HEAD 的 CI 仍需重新运行并通过。
- 实机验收前仍需核对现有 RouterOS LAN 地址、DHCP network/pool、地址冲突和 RouterOS 策略路由/防火墙规则；不能直接把安装器导入视为安全完成。


### 批次 163 — Agent 接管目标地址纠正与 RouterOS 全流量导入审计（2027-01-01）

- 按用户最新明确规划，地址关系反转为：LAN `192.168.16.0/24`；RouterOS LAN Bridge `192.168.16.1/24`；Agent LAN VETH `192.168.16.254/24`（不配置默认网关）。
- DHCPv4 默认网关下发 RouterOS `192.168.16.1`；DHCPv4 DNS 下发 Agent `192.168.16.254`；Mihomo DNS listener 使用 `192.168.16.254:53`。
- 已同步更新 Agent 默认 RouterOS YAML、运行时规范化、Master runtime capability projection、Agent health/config 测试、RouterOS 安装器地址变量和 Agent image workflow contract。
- 修正 Agent config 测试中残留的旧地址 `192.168.88.2:53`；Server runtime capability 测试中的旧断言同步改为 `192.168.16.254:53`。
- RouterOS 全流量导入仍未实现：当前安装器的双 VETH、DHCP 与 LAN→WAN drop 不会自动把路由后的 LAN 客户端数据包交给 Agent。必须新增并验证 RouterOS IPv4 policy-routing handoff。
- 官方 RouterOS 文档确认：v7 routing table 需先创建为 FIB；mangle routing-mark 可在 prerouting 选表；需排除 RouterOS 本机地址。FastTrack 会绕过 firewall/mangle，且仅支持 main routing table，因此全流量策略路由必须排除 Agent 接管连接的 FastTrack。
- 设计审计需进一步覆盖：LAN 本地网段/RouterOS 本机目的排除、Agent 下一跳可达性、独立路由表中的 LAN connected route 与 unreachable/blackhole 兜底、mangle 规则优先级、既有 FastTrack 与用户 mangle 规则兼容、Agent 管理 VETH 控制面回程隔离。
- 当前只完成地址修正与设计审计记录；未声称已实现全流量导入，未修改实机配置，未发布镜像，未触碰 `/s5m-agent/data`，PR #727 保持 Draft 且不合并。


### 批次 164 — RouterOS Agent DNS 地址断言补齐（2027-01-01）

- 新地址切换后的 Agent 镜像 CI 首轮暴露 `agent/config_transaction_test.go` 仍断言旧 `192.168.88.2:53`；已修正为 `192.168.16.254:53`。
- 本次修复仅更新测试期望，不改变配置事务运行逻辑。
- 修复提交：`25539202361fc95697e3f426d980655715cd6bcf`；该提交的完整 CI 尚未产生最终结果。
- RouterOS 全流量 policy-routing handoff 仍未实现；本批不部署、不合并、不发布镜像，不触碰 `/s5m-agent/data`。


### 批次 165 — RouterOS IPv4 全流量交接路由设计收敛（2027-01-01）

- RouterOS 7.25.3 侧拟采用独立 FIB 表 `s5m-agent-lan`，默认下一跳 Agent `192.168.16.254@main`，通过 ARP gateway check 检测 Agent LAN VETH 可达性，并以高 distance blackhole default 作为 fail-closed 兜底。
- prerouting mangle 仅匹配从 `bridge1-Lan` 进入、源地址属于 `192.168.16.0/24`、目的为 LAN 子网之外的 IPv4 unicast 流量；不捕获 RouterOS 本机目的、同 LAN 互访、广播和组播。
- forward filter 计划先丢弃带 Agent routing mark 的 invalid 包，再只允许带该 routing mark 且 in/out 均为 `bridge1-Lan` 的包交给 Agent；规则必须在 FastTrack 和通用 forward drop 之前，避免 FastTrack 截获或防火墙误拦截交接流量。
- 该过滤 allow 只针对明确被策略路由到 Agent 的客户端流量，不改写现有 FastTrack 规则；Mihomo 仍是 DIRECT/PROXY/REJECT 唯一策略决策者。
- 安装器编码前置条件：检测并拒绝冲突的既有 prerouting `mark-routing` 规则；校验 S5M 路由表、路由、mangle 和 filter 资源 ownership；保证 Agent 下一跳失效时不回退 main/WAN；卸载脚本只清理 S5M 自有资源。
- 当前为审计后的设计目标，尚未写入 RouterOS 安装器或卸载器；没有实机变更，不能声称全流量接管已完成。

### 批次 166 — RouterOS PBR 编码前安装/卸载所有权审计（2027-01-01）

- 复核当前 RouterOS 安装器与完整卸载器，确认安装器已创建 LAN VETH `veth-s5m-lan`、LAN bridge port、RouterOS LAN 地址 `192.168.16.1/24`、IPv4/IPv6 anti-bypass filter 规则，并可能创建 DHCP network entry；当前卸载器没有完整清理这些 LAN 资源。
- 当前卸载器只删除管理侧 VETH/bridge、管理侧地址、NAT 和容器 mount-list；它没有按 ownership comment 清理 LAN bridge port、LAN VETH、LAN gateway address、anti-bypass 规则及安装器新建的 DHCP network entry。若直接加入 PBR 而不先修复卸载器，会留下策略路由/防火墙残留或使卸载后的网络状态不一致。
- 发现安装器对已存在的 DHCP network entry 直接执行 `set gateway=... dns-server=...`，但没有持久记录修改前的用户值；卸载器因此无法安全恢复。后续必须改为可恢复的变更记录，或对非 S5M-owned DHCP entry 拒绝静默修改并要求显式人工配置，不能在卸载时猜测原值。
- PBR 实施前必须为每一项新增路由表、unicast/default route、blackhole route、mangle rule 和 forward filter rule 设置独立且稳定的 ownership comment；预检发现同名但参数不符、重复条目、既有用户 routing-mark 冲突时应停止，不得覆盖。
- 本批仅完成静态审计与风险记录，未改动安装器/卸载器逻辑、未导入 RouterOS 实机、未修改 `/s5m-agent/data`、未发布镜像、未合并 PR、未修改 `main`。
- 同 LAN 客户端互访是否也需进入 Mihomo 仍待用户确认；本批 PBR 设计范围暂限 LAN 到 LAN 子网之外的 IPv4 unicast 流量，不宣称包含二层 east-west、广播或组播。

### 批次 167 — RouterOS DHCP 所有权与 LAN 资源安全卸载（2027-01-01）

- 安装器不再对已存在的 `192.168.16.0/24` DHCP network entry 执行 set/覆盖；只有其 gateway 已是 `192.168.16.1` 且 dns-server 已是 `192.168.16.254` 才复用，否则在任何资源变更前报错并要求管理员手动调整。
- 仅当 LAN bridge 上不存在该 DHCP network entry 且检测到启用的 DHCP server 时，才创建带有 `S5M-Agent F LAN DHCP network` ownership comment 的条目。
- 安装器现在拒绝把同地址但没有精确 S5M ownership comment 的 RouterOS LAN gateway address 当作自身资源；避免卸载器误删管理员原有地址。
- 卸载器增加按精确 ownership comment 清理 S5M 创建的 LAN anti-bypass IPv4/IPv6 规则、DHCP network entry、LAN bridge port、LAN gateway address 和 LAN VETH；用户的 `bridge1-Lan` 本身不删除，未带 S5M 标识的 DHCP/address/firewall/bridge-port/VETH 不作为清理目标。
- 静态 deployment contract 增加上述 DHCP 不覆盖、资源 ownership 和卸载范围断言，并明确检查卸载器不会删除用户 LAN bridge 或其全部地址。
- 本批仅修改 `dev`；未新增 RouterOS PBR 导流规则，未执行实机导入，未发布镜像，未修改 `main`，未触碰持久化目录 `/s5m-agent/data`。下一步先验证脚本契约与 RouterOS 7.25.3 语法，再继续 PBR 编码。

### 批次 168 — RouterOS IPv4 LAN 全流量 PBR 交接实现（2027-01-01）

- 安装器新增独立 RouterOS v7 FIB 表 `s5m-agent-lan`；正常默认路由下一跳为 `192.168.16.254@main`，启用 `check-gateway=arp`；同表增加 distance 254 的 blackhole 默认路由，Agent 下一跳不可达时不回退 main/WAN。
- 新增 prerouting mangle：只匹配从 `bridge1-Lan` 进入、源地址为 `192.168.16.0/24`、目的地址不属于本 LAN 子网且目的类型为 IPv4 unicast 的流量，设置 routing-mark `s5m-agent-lan` 并停止后续 mangle mark 覆盖。
- RouterOS 预检检查路由表 FIB 属性、S5M 主路由/blackhole route 完整性及参数、mangle/filter ownership marker 唯一性；发现全局或 LAN bridge 上可能重叠的管理员 prerouting `mark-routing` 规则时停止，不覆盖用户策略。
- 新增 forward invalid drop 与仅允许标记流量从 LAN bridge 路由回同一 LAN bridge 的 accept 规则；每次安装均将二者稳定排在 forward chain 最前，先 drop invalid，再 accept handoff，确保先于 FastTrack 和通用 drop。
- 卸载器新增精确 ownership 清理：删除 S5M mangle、forward filters、两条 S5M routes；只有两条路由 ownership 都可证明且表内无其他 routes 时才删除 `s5m-agent-lan` 表。若存在用户路由或 ownership 不完整，则保留表并报告错误。
- 修正 blackhole 路由采用 RouterOS 原生 `blackhole` 属性语法，而非 `type=blackhole`；契约测试同步约束该语法。
- Agent lifecycle 文档更新为已实现的 RouterOS IPv4 PBR 设计，明确 Agent 控制面继续走管理 VETH/main，LAN 客户端流量进入 Agent LAN VETH 后由容器内策略路由送入 Mihomo TUN；不添加客户端路径 NAT。
- 范围仍仅为 LAN 外部 IPv4 unicast。普通同 LAN east-west（二层交换）、广播/组播、IPv6 透明代理均不在本批范围；不声称覆盖。
- 新增静态 contract assertions，覆盖独立 FIB、ARP gateway check、blackhole、mangle 匹配、管理员规则冲突、FastTrack 前过滤顺序及精确卸载。
- **验收限制**：尚未在 RouterOS 7.25.3 实机导入/执行；同 bridge 三层 hairpin 到 Agent VETH、ARP check 切换 blackhole、forward 过滤顺序、TCP/UDP/QUIC/DNS 实际数据包仍须维护窗口硬件验收。当前 CI 静态契约不能替代实机验收。
- 本批仅提交到 `dev`；未合并 PR、未修改 `main`、未发布镜像、未部署实机，未触碰持久化目录 `/s5m-agent/data`。

### 批次 168.1 — PBR 所有权边界与 RouterOS CI 覆盖加固（2027-01-01）

- PBR 复用预检现在要求 `s5m-agent-lan` 表内恰好只有两条路由：S5M Agent ARP-check default 与 S5M blackhole default；额外 route、部分创建表、用户自定义路由均拒绝接管，避免更具体路由绕过 Agent。
- 既有 PBR primary/blackhole route、mangle 和 forward filter 若被禁用，安装器拒绝将其当作有效配置；mangle passthrough 检查兼容 RouterOS 布尔值 `false/no`，blackhole 检查兼容 `true/yes`。
- RouterOS 原生 blackhole route 使用 `/ip/route/add ... blackhole` flag 语法；已对照 MikroTik 官方 IP Routing / ROSv6-to-v7 migration 文档修正，未使用 `type=blackhole`。
- RouterOS installer workflow 修正 DHCP gateway contract 断言为 RouterOS `.1` + Agent DNS `.254`；增加 PBR 路由表、ARP gateway check、blackhole、mangle、filter 排序和卸载器 ownership 检查。
- RouterOS workflow 的 PR path filter 不再只匹配 base=dev，确保 PR #727（base=main/head=dev）也运行；push 路径同时覆盖卸载器和 lifecycle 文档。下载 artifact 增加卸载脚本。
- Python deployment contract 增加 PBR 表不能混入额外 route、native blackhole、冲突检测及卸载资源断言。
- 本批 CI 最新 HEAD 尚需重新确认；之前 `c52b285` 的 RouterOS installer workflow 已成功，但后续所有权加固提交不继承该成功结果。


### 批次 169 — RouterOS F 方案只读实机预检与 IPv4-only DNS 投影修复（2027-01-01）

- 新增 `scripts/routeros-agent-preflight.rsc`，面向 RouterOS 7.25.3，仅读取系统版本、Container 包/设备模式、LAN bridge/VETH/bridge port、地址、ARP、容器状态、DHCP、PBR FIB/路由、mangle/filter 规则与计数器、FastTrack 顺序及 anti-bypass 规则。
- 预检脚本仅执行 RouterOS `print`、`ping count=3` 和输出，不含配置新增/修改/移动/启停/删除命令；ping 是有界 ICMP 探测，不构成 TCP/UDP/QUIC 数据面验收。
- RouterOS installer workflow 增加该脚本的 PR/push path 覆盖与 artifact 打包；Agent deployment contract 增加只读命令和关键诊断字段断言。
- 精确 HEAD CI 暴露 Master RouterOS runtime capability projection 只设置 `ipv6: false`，但保留 DNS `fake-ip-range6`，导致 IPv4-only 声明与下发配置矛盾。现已在投影中移除继承的 `dns.fake-ip-range6`，并增加单元测试和 WebSocket 下发测试。
- 修正 RouterOS DNS runtime test 中残留的旧监听地址 `192.168.88.2:53` 为 `192.168.16.254:53`。
- 修正 Agent workflow contract 对 PBR 路由预检错误文案的断言，使其与安装器真实错误信息一致；不放宽资源所有权、路由参数或 fail-closed 断言。
- 本批仅提交到 `dev`；预检脚本尚未在 RouterOS 实机运行。未合并 PR、未修改 `main`、未发布镜像、未部署实机，未触碰 `/s5m-agent/data`。


### 批次 169.1 — IPv4-only DNS 投影回归夹具补齐（2027-01-01）

- 将带有 `dns.fake-ip-range6` 的输入明确加入 Master RouterOS runtime capability 单元测试，验证投影确实移除继承的 IPv6 Fake-IP range，而不是仅在没有该字段的空 DNS 节点上通过。
- WebSocket 配置下发回归测试同时断言 Agent 收到的 DNS 配置不含 `fake-ip-range6`，并继续验证保存的操作员 YAML 未被改写。
- 该批修复提交后的完整 CI 仍需以最新 HEAD 重新验证。


### 批次 170 — RouterOS F IPv4 数据面维护窗口验收矩阵（2027-01-01）

- 新增 `docs/ROUTEROS_F_ACCEPTANCE_MATRIX_CN.md`，把只读预检、DHCP、DNS UDP/TCP、TCP、UDP、QUIC、DIRECT/PROXY/REJECT、Agent 停机 fail-closed、恢复收敛和停止条件整理为可执行验收顺序。
- 故障注入步骤明确标记为维护窗口操作；手动 stop/start Agent 会中断客户端外网访问，未执行任何实机命令。
- 验收要求同时保留 RouterOS mangle/filter counter 与 Mihomo 规则命中证据；单纯客户端访问成功不能作为通过依据。
- 明确禁止在 Agent 故障期间运行完整卸载器或移除 blackhole/anti-bypass；回滚需单独审批并保留 `/s5m-agent/data`。
- RouterOS installer workflow path filter 纳入验收矩阵文档。文档仅定义流程，尚未完成 RouterOS 7.25.3 实机验证。

### 批次 171 — RouterOS DNS runtime 投影 CI 断言诊断修复（2027-01-01）

- 镜像发布工作流在 Master runtime capability 单测阶段失败；Agent 测试、Server Agent 包测试均已通过。失败点为 `TestApplyAgentRuntimeCapabilitiesEnablesManagedTUNOnlyForRouterOS` 的 DNS 投影复合断言。
- 复核当前 `dev` 源码：生产投影逻辑明确将根级 IPv6 设为布尔 false、DNS enable 设为 true、DNS IPv6 设为 false、listener 设为 `192.168.16.254:53`，并移除 `fake-ip-range6`。
- 将原复合比较拆分为逐字段、带类型的断言，明确区分 YAML 布尔值与字符串/其他类型；DNS 节点不是 mapping 时立即失败，避免后续断言对 nil map 产生误导。
- 不放宽 IPv4-only 约束，不删除 DNS listener 或 fake-ip-range6 检查，不修改生产运行逻辑。
- 本批提交后必须在新 HEAD 重新运行 Agent dev image workflow；当前尚未声称 CI 通过。未修改 `main`，未发布镜像，未部署实机，未触碰 `/s5m-agent/data`。


### 批次 172 — RouterOS dev 单 VETH 安装器独立化（2027-01-01）

- 基于原 `scripts/install-s5m-agent-routeros.rsc` 建立独立 `scripts/install-s5m-agent-routeros-dev.rsc`，stable 安装器保留不变。
- dev 安装器固定使用 `ghcr.io/tony855/s5m-agent-routeros:dev`；单一 `veth-s5m-lan` 接入既有 `bridge1-Lan`，地址 `192.168.16.254/24`，默认网关 `192.168.16.1`，管理入口 `http://192.168.16.254:80/`。
- 移除 dev 安装器中的独立管理 bridge/VETH、管理网段和 NAT；容器使用单 LAN VETH。PBR mangle 排除 Agent 自身源地址，新增精确 Agent WAN egress allow，并将其他 LAN 源地址 WAN bypass drop 保持 fail-closed；保留 IPv6 anti-bypass（不代表 IPv6 透明代理）。
- 持久化目录仍使用设备内置 flash 或根存储下的 `s5m-agent/data`，挂载到容器 `/data`；保留原有数据目录，不执行自动容器/挂载/网络资源回滚或删除。
- RouterOS installer workflow 增加 dev 安装器与独立 Python 静态契约检查，并将 dev 脚本加入下载 artifact；文档新增 dev 安装方式。stable 脚本和正式发布流程不变。
- 当前提交仅包含静态脚本和契约更新；尚未在 RouterOS 7.25.3 实机 dry-run/import，也不能据此宣称网络数据面验收通过。未修改 `main`、未合并 PR、未发布镜像、未触碰实机及 `/s5m-agent/data`。
