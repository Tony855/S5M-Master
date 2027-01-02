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


## 批次 173 — RouterOS dev 自动创建专用 LAN Bridge（2027-01-01）

**用户决策**
- 开发版 LAN Bridge 名称统一为 `s5m-agent-Lan`。
- 全新 RouterOS 安装不得要求预先存在 LAN Bridge；安装器负责自动创建。

**实施**
- `scripts/install-s5m-agent-routeros-dev.rsc`：移除对 `bridge1-Lan` 的存在性依赖；新增 `s5m-agent-Lan` 的所有权标记和预检，首次安装自动创建 Bridge。
- 默认将除 WAN 接口（当前变量 `wanInterface=ether1`）外的全部 Ethernet 接口加入新 Bridge，端口使用独立 S5M 所有权 comment；在任何资源写入前检查端口是否已属于其他 Bridge 或非 S5M 端口，冲突时 fail-closed。
- Agent 单 VETH、RouterOS 网关地址、PBR、IPv4/IPv6 anti-bypass 统一使用 `s5m-agent-Lan`；Agent 地址 `192.168.16.254/24)、网关 `192.168.16.1` 不变。
- `scripts/routeros-agent-uninstall.rsc`：只删除带有精确所有权标记的 LAN Ethernet Bridge Port；只有 Bridge 已空时才删除安装器创建的 `s5m-agent-Lan`，若仍有非自有端口则保留并报错。持久化目录 `/s5m-agent/data` 不在卸载目标中。
- 更新 RouterOS 部署文档、Agent 部署说明和 dev installer 静态契约测试。

**测试与限制**
- 已增加静态断言：固定 Bridge 名称、自动创建 Bridge、自动枚举非 WAN Ethernet 端口、物理端口所有权标记、卸载器清理约束。
- 静态文本契约不等于 RouterOS 7.25.3 解释器 dry-run；尚未在用户实机导入验证。
- 默认物理端口约定为 `ether1` WAN、其余 Ethernet 口 LAN。该约定必须与实际布线一致；安装器顶部可调整 `wanInterface`。不自动加入非 Ethernet 类型接口。
- 尚未验证首次安装的 DHCP server 创建行为；本批只自动创建 Bridge/端口，不创建或改写 DHCP server。现有脚本仅在该 Bridge 上检测到已启用 DHCP server 时创建 DHCP network 项。

**CI**
- 最新 dev HEAD `d65bdcf714a6dce978298e3bc341471956d2dddb` 的 RouterOS Installer Validation push run #308 与 PR run #309 均成功： [push](https://github.com/Tony855/S5M-Master/actions/runs/53137960608) / [pull_request](https://github.com/Tony855/S5M-Master/actions/runs/53137964546)；Documentation validation PR run #2057 成功：[run](https://github.com/Tony855/S5M-Master/actions/runs/53137964591)。安装器 artifact `s5m-agent-routeros-installers` 已生成，未过期。
- 未部署实机、未发布镜像、未合并 PR、未修改 main。

## 批次 174 — RouterOS LAN Bridge 全仓统一与双安装器自动创建（2027-01-01）

### 审计发现
- dev 安装器已使用 `s5m-agent-Lan` 并能自动创建 Bridge，但 stable 安装器仍使用旧名 `bridge1-Lan`，且要求该 Bridge 预先存在。
- 只读预检脚本、RouterOS F 方案实机验收矩阵、Agent runtime 文档及部署文档存在旧名称引用。
- `scripts/tests/s5m-agent-image-workflow-contract.py` 仍断言 stable 安装器必须使用旧 Bridge 名称，与当前统一拓扑相冲突。
- dev 安装器的 Container registration timeout 发生在 `/container/add` 之后、按名称查询容器记录时；静态仓库审计无法证明 RouterOS 现场容器创建失败的具体原因，需结合设备的 `/container/print detail` 和 RouterOS logs 诊断，不能归因于 Bridge 名称。

### 实施
- stable 与 dev 安装器的 LAN Bridge 名称统一为 `s5m-agent-Lan`。
- stable 安装器新增与 dev 一致的 Bridge 所有权标记、LAN Ethernet 端口预检和首次自动创建；默认 `ether1` 为 WAN，其余 Ethernet 接口加入该 Bridge。
- 只读 preflight、验收矩阵、Agent runtime 与部署文档统一使用新名称。
- 更新 image workflow contract 与 RouterOS installer workflow，要求 stable 安装器必须自动创建自有 Bridge、检查非 WAN Ethernet 端口，并禁止重新引入 `bridge1-Lan`。

### 安全边界
- Bridge 或物理端口已存在但不满足精确 S5M 所有权标记时，安装器 fail-closed，不接管、不移动。
- 不改变管理 VETH、Agent 数据路径、PBR、Mihomo 规则、镜像标签或持久化目录。
- 保留历史 ledger 原文；不合并 main、不发布镜像、不在实机执行配置。
- Container registration timeout 的根因仍需设备诊断输出确认；本批不宣称已修复该现场问题。


## 批次 175 — RouterOS dev 容器注册失败诊断增强（2027-01-01）

### 问题与审计结论
- 用户实机在 Container registration check 连续 12 次得到 container=0，最终触发 60 秒注册超时。
- 现有 dev 安装器虽捕获了 /container/add 的返回值到 containerId，但没有输出该值；后续仅按容器名称查询数量，超时信息无法区分添加返回 ID、名称索引可见性与容器表状态。
- 上传日志中未找到与后续 dev 安装启动时间对应的明确 container added / dev 镜像拉取事件；该日志证据不足以确定 RouterOS 原始根因，因此本批只增强证据采集，不宣称已解决设备侧根因。

### 实施
- dev 安装器单独保存 /container/add 返回值到 containerAddId，并同步输出到终端及 RouterOS 日志。
- 每次注册轮询输出容器名称、add 返回 ID 和可见记录数量。
- 60 秒超时时输出完整 /container/print detail、指定 mount list 的详细记录、镜像和 root-dir 信息，并写入明确的 RouterOS error 日志。
- 通用失败处理额外输出最后一次 /container/add 返回 ID。
- 扩展 dev installer 静态合同测试，确保 add ID、注册轮询与超时诊断不回退。
- 不增加重试次数、不更换镜像、不自动清理容器/镜像目录/挂载/网络对象，不触碰 /s5m-agent/data。

### 安全边界与验收
- 仅更新 dev；不修改 main，不合并 PR、不发布 GHCR 镜像、不在 RouterOS 实机执行。
- 以本批最终 HEAD 的 RouterOS Installer Validation、Branch Validation 及 dev installer contract 为准；CI 未通过前不宣称验证完成。
- 下一次实机诊断只需重新下载本批 dev 安装脚本并运行一次；根据新增的 add ID 与容器表完整输出定位后续问题，不要求清空或重建持久化数据。


## 批次 176 — RouterOS 接口角色默认配置移除与卸载器失效引用清理（2027-01-01）

### 问题与决策
- 用户明确要求移除安装器默认将 ether1 视为 WAN、其余 Ethernet 视为 LAN 的假设；不得根据接口名或 default-name 推断物理接口角色。
- 实机卸载后观察到 Bridge 列表为空，但 Bridge Port 仍保留带有精确 S5M 所有权 comment 的 inactive 行（interface ether2–ether6，bridge=*26）；LAN 网关地址也留下 interface=*26 的 INVALID 记录。
- 旧卸载逻辑按 bridge 名称筛选资源。Bridge 删除或 RouterOS 内部引用失效后，按名称查询无法匹配这些记录，导致卸载器可能错误报告 SUCCESS。

### 实施
- dev 安装器将 wanInterface 默认值设为空，并在任何资源创建前 fail-closed 要求管理员填写实际 WAN 接口名；不再将 ether1 或任何其他接口视为默认 WAN。
- 删除对 Ethernet 接口的自动枚举、LAN 角色推断、Bridge Port 预检及自动加入操作。安装器仍创建逻辑 s5m-agent-Lan Bridge 和 Agent 单 VETH；物理 LAN 端口由管理员明确接入，不由安装器接管。
- 卸载器改为按精确 S5M 所有权 comment 清理物理 LAN Bridge Port、Agent VETH Bridge Port 和 LAN 网关地址，不再要求其 Bridge/interface 引用仍然有效。
- 卸载验证同步检查所有带有 S5M 所有权 comment 的端口和网关地址，避免失效引用漏检。
- 扩展 dev installer contract，禁止重新引入 ether1 默认值、Ethernet 自动枚举或自动添加物理端口，并验证卸载器按所有权标记清理 dangling references。

### 安全边界与未覆盖项
- 仅处理 S5M 所有权标记明确的资源；不删除管理员创建的物理端口、Bridge、DHCP Server 或无所有权标记的 IP 地址。
- `/s5m-agent/data` 及其内容不在卸载范围内；不清理其他文件或容器存储。
- WAN 接口必须由管理员在安装器顶部明确填写；物理 LAN 端口需由管理员明确接入 `s5m-agent-Lan`。若未配置 WAN，安装器在修改设备前停止。
- 本批仅更新 dev，不修改 main、不合并 PR、不发布镜像、不在 RouterOS 实机执行。静态合同通过不等同于 RouterOS 实机解释器验证；需以最终 SHA 的 CI 结果为准。


## 批次 177 — RouterOS dev 安装器 WAN 默认预填值调整（2027-01-01）

### 用户决策
- 用户要求安装器顶部的 `wanInterface` 默认预填 `ether1`，并通过注释明确说明该值的含义。

### 实施
- `scripts/install-s5m-agent-routeros-dev.rsc`：将 `wanInterface` 初始值设为 `ether1`；在变量上方注释明确这是便捷预填值，不是自动 WAN 探测或接口角色推断，管理员运行前必须核对实际 WAN 并按需修改。
- 同步更新运行前说明，避免把预填值描述成自动识别结果。
- `scripts/tests/s5m-agent-routeros-dev-installer-contract.py`：断言默认预填值、风险注释和运行前核对说明；继续禁止枚举 Ethernet 接口或自动添加物理 LAN 端口。

### 安全边界
- 不恢复“ether1 必然是 WAN”的自动推断，也不自动接管任何物理 Ethernet 接口；`ether1` 仅为可编辑默认文本。
- 管理员若设备实际 WAN 不是 ether1，必须在导入前修改变量；填写错误仍可能影响 WAN 出口及防绕过规则。
- 仅修改 dev；不修改 main、不合并 PR、不发布镜像、不在 RouterOS 实机执行；`/s5m-agent/data` 保持不变。


## 批次 178 — RouterOS dev 安装器 WAN 自动识别（2027-01-01）

### 用户决策
- 用户要求 WAN 不再使用 ether1 固定预填，而改为自动识别。

### 实施
- `scripts/install-s5m-agent-routeros-dev.rsc`：在任何设备配置写入前，从 RouterOS IPv4 主路由表（`routing-table=main`）读取活动默认路由（`0.0.0.0/0`），通过其 `immediate-gw` 解析实际出口接口；支持 `地址%接口` 和点到点接口形式。
- 仅在恰好存在一条活动默认路由，且 `immediate-gw` 能解析到唯一现存 RouterOS 接口时继续；无路由、多条活动默认路由、空网关或接口无法解析均 fail-closed，并输出诊断信息。
- 完全移除 ether1 默认值和基于接口名称的 WAN 推断；不枚举或自动接管任何物理 Ethernet/LAN 接口。
- 更新契约测试，检查主路由表活动默认路由查询、immediate-gw 解析、歧义失败保护及物理端口不自动配置。

### 安全边界与验证限制
- 多 WAN/ECMP 场景若 RouterOS 报告多条活动默认路由，当前策略会停止安装，不擅自选路；需先明确主出口或后续扩展多 WAN 策略。
- 本次识别的是 IPv4 主路由表的活动默认路由；不把 DHCP/接口名称作为 WAN 依据。IPv6 默认路由不参与 WAN 选择。
- 仅更新 dev，不修改 main、不合并 PR、不发布镜像、不在 RouterOS 实机执行；`/s5m-agent/data` 不变。静态合同和 CI 不能替代目标设备上的 RouterOS 实际路由行为验证。


## 批次 179 — RouterOS dev 安装器 DNS 前置检查与资源注册分段诊断（2027-01-01）

### 用户决策
- 用户接受对 RouterOS dev 安装失败进行进一步诊断增强、DNS 前置检查和卸载器失效引用审计的建议。

### 实施
- 安装器在网络/存储资源写入前读取 RouterOS `/ip/dns servers`。若没有可供容器继承的 DNS 服务器则 fail-closed，明确提示管理员配置 DNS 或显式容器 DNS；不擅自修改路由器全局 DNS。
- `/container/mounts/add` 单独捕获错误和返回 ID；随后验证挂载列表记录数量必须恰好为一，并核对 source 与 `/data` destination，避免挂载创建失败被延迟到容器启动阶段才暴露。
- `/container/add` 单独捕获 RouterOS 原始错误，记录返回 ID、错误文本、root-dir 和 mount-list。
- 注册超时和通用失败输出增加挂载创建 ID/错误与挂载行数量，保留原有容器表、mount-list、日志诊断。
- 不自动清理部分创建的资源、镜像目录或持久化目录；不停止/删除容器；不触碰 `/s5m-agent/data`。

### 卸载器审计
- 复核 `scripts/routeros-agent-uninstall.rsc`：当前 dev 版本已按精确 S5M ownership comment 删除 LAN 物理端口、VETH bridge port 与 LAN 网关地址，因此即使 RouterOS 的 bridge/interface 引用变成 `*N` 失效 ID，也不会仅依赖名称引用清理。
- 卸载验证按 ownership comment 全局复查这些资源；不会删除无标记的 DHCP Server 或管理员 DHCP network。
- 本批增加合同测试，锁定上述失效引用清理与验证行为，防止后续回退。

### 安全边界与验证限制
- 仅修改 dev；不修改 main、不合并 PR、不发布镜像、不在 RouterOS 实机执行。
- `/s5m-agent/data` 保留且不作为任何删除目标。
- DNS 缺失时安装器现在会在变更设备前停止；这属于明确前置条件，不会替用户更改现有 DNS 策略。
- RouterOS 脚本静态合同与 CI 不能替代目标设备 RouterOS 7.25.3 的实际解释器验证；设备侧原始 `/container/add` 错误仍需由本批新诊断输出确认。


## 批次 180 — S5M-Agent dev 镜像发布与合同验证阻断修复（2027-01-01）

### 审计发现
- dev 专用发布工作流在自动版本计算步骤把 GitHub CLI 的 `gh api --paginate` 与不兼容的 `--slurp --jq` 参数组合在一起，导致版本计算失败，build、RouterOS TUN smoke 和 promote 均被跳过。
- 普通镜像工作流合同测试仍要求卸载器通过 `bridge=$lanBridgeName` 和 `interface=$lanBridgeName` 匹配 LAN VETH bridge port / 网关地址。当前卸载器已改为按精确 S5M ownership comment 全局定位，能够处理 dangling `*N` 引用；旧断言因此错误阻断 CI。

### 修复
- dev 版本号生成改为 `gh api --paginate ... | jq -s '...'`，先把分页响应收集为数组再筛选有 S5M-Agent 资产的稳定 X.Y.Z Release，取最近发布版本。
- 更新镜像工作流合同测试，明确禁止再次组合 `--slurp` 与 `--jq`，并检查版本步骤采用分页 JSON 汇总。
- 更新卸载器合同测试，验证 LAN VETH bridge port 和网关地址按所有权标记定位，并验证物理端口与 bridge port 标记均纳入残留检查；不放宽资源所有权边界。

### 验证与发布边界
- 修复提交已写入 dev；后续由 PR CI 自动验证普通镜像工作流合同。
- dev 镜像发布仍须在 dev 分支手动触发专用 workflow；当前可用 GitHub 工具没有 workflow_dispatch 写入能力，因此本次没有伪称已启动镜像发布。
- 镜像构建、AMD64/ARM64 清单验证、RouterOS AMD64 TUN smoke 和 dev 标签提升必须以实际 Actions 成功记录为准。
- 不修改 main、不合并 PR、不执行 RouterOS 实机部署；不改变 stable/latest 标签。


## 批次 181 — 修复 S5M-Agent dev 发布版本解析 JSON 引号错误（2027-01-01）

### 失败证据
- Publish S5M-Agent dev images #113（run `53144728088`）在 `Resolve main version and immutable dev identity` job 的 `Generate automatic dev version` 步骤失败。
- `gh api --paginate ... | jq -s '...'` 返回 JSON 字符串，命令替换捕获结果包含双引号，得到 `"v2.4.6"`；后续稳定版本正则要求纯 `v2.4.6`，因此 fail closed。
- 运行的前置验证 job 成功；构建、RouterOS TUN smoke 和 GHCR promotion 均因版本解析失败而跳过，没有发布镜像。

### 修复
- dev 版本解析器改用 `jq -sr`，对分页响应 slurp 后输出 raw tag 字符串，避免 JSON 双引号进入 shell 变量。
- 镜像工作流合同测试新增 `jq -sr` raw-output 断言，保留对 `gh api --paginate` 的验证，并继续禁止不兼容的 `--slurp` + `--jq` 组合。

### 边界
- 修复仅提交到 dev；不修改 main、不合并 PR、不触碰 stable/latest。
- 本次修复提交不代表 dev 镜像已发布。必须以修复后手动触发的完整工作流成功、双架构构建、RouterOS AMD64 TUN smoke、GHCR promotion 和远端标签验证为准。
- 不执行实机 RouterOS 部署。


## 批次 182 — 修复 S5M-Agent dev 镜像多架构验证误判（2027-01-01）

### 失败证据
- Publish S5M-Agent dev images #114（run `53147057312`）的版本解析、标准版与 RouterOS 版 AMD64/ARM64 构建、RouterOS AMD64 managed-TUN smoke 均成功。
- 最终 promote job 在验证标准版 ARM64 时失败：`docker pull --platform linux/arm64 <multi-arch-tag>` 后，对同一个可变本地 tag 执行 `docker image inspect` 仍返回 linux/amd64。
- 日志显示候选多架构 manifest 已拉取成功；失败点是复用本地 tag 的平台检查，不是 ARM64 构建或 TUN smoke。

### 修复
- 候选镜像验证先从 OCI index 按 `linux/amd64` / `linux/arm64` 精确解析唯一 child manifest digest，再通过 `repository@sha256:...` 拉取和检查该架构镜像。
- 同样修复最终 `:dev` alias 的验证路径；不再对同一个多架构 tag 反复 pull 后检查本地 tag。
- 每个 child manifest 独立验证 OCI revision 与实际 OS/architecture；缺失或重复平台 manifest 继续 fail closed。
- 更新镜像工作流合同测试，要求 digest-pinned per-platform pull/inspect，防止回退到共享 tag 验证。

### 边界
- 仅修改 dev 分支；不修改 main、不合并 PR、不触碰 stable/latest。
- #114 已上传的 candidate tag 仅作为候选，不代表正式 dev aliases 已提升；本修复不删除、不覆盖旧 candidate。
- 必须由后续 CI 和新的手动 dev 发布完整通过，才能确认 GHCR `:dev` alias 更新成功；不执行实机 RouterOS 部署。


## 批次 183 — 修复 S5M-Agent dev 镜像旧别名缺少 revision 标签导致 bootstrap 阻断（2027-01-01）

### 失败证据
- Publish S5M-Agent dev images #115（run `53147909190`）的版本解析、标准版和 RouterOS 版 AMD64/ARM64 构建、RouterOS AMD64 managed-TUN smoke、候选镜像双架构及源码 revision 验证均成功。
- 最终 promotion 在 bootstrap 检查旧 `:dev` 别名时失败：旧 `s5m-agent:dev` 的 `org.opencontainers.image.revision` 标签为空，日志为 `Refusing mixed-state dev bootstrap`。
- 该检查把历史镜像缺少 OCI revision 元数据误判为混合提交；此前已成功读取并保存旧多架构 manifest digest，可用于回滚。

### 修复
- 移除 bootstrap 阶段对旧别名本地镜像 revision 标签的硬性要求；旧别名仍必须可读取且具有有效的 linux/amd64 与 linux/arm64 manifest，否则继续 fail closed。
- 在 promotion 前保存每个已有别名的原始 manifest digest；promotion 或最终校验失败时按 digest 恢复旧别名。缺失别名明确记录无旧回滚目标。
- 两个 dev aliases 均提升到本次已验证 candidate，并继续逐架构检查最终 revision、平台和 manifest digest。
- 更新合同测试，锁定“允许无 revision 标签的 legacy alias 安全 bootstrap”及“保留旧 digest 回滚”的行为。

### 边界
- 仅修改 dev；不修改 main、不合并 PR、不执行 RouterOS 实机部署。
- 不修改 stable/latest；不删除候选镜像或旧镜像；不触碰 `/s5m-agent/data`。
- 必须以本批最终 SHA 的合同测试、Branch Validation 及后续完整 dev 发布成功为准；本次代码提交不代表镜像已发布。


## 批次 184 — RouterOS dev 安装器识别 DHCP 动态 DNS（2027-01-01）

### 现场证据与根因
- 用户 RouterOS 7.25.3 的 WAN DHCP Client（ether1）状态为 bound，use-peer-dns=yes，上游 DHCP 已下发 primary DNS 223.5.5.5 和 secondary DNS 8.8.8.8。
- /ip/dns/print 显示静态 servers 为空，但 dynamic-servers 明确包含上述两个解析器；默认 IPv4 路由也处于 active 状态。
- dev 安装器此前只读取 /ip/dns/get servers，将静态 DNS 为空误判为没有 DNS，忽略了 RouterOS DHCP 动态 DNS 字段，导致安装前置检查错误退出。

### 修复
- scripts/install-s5m-agent-routeros-dev.rsc 同时读取静态 servers 与 DHCP dynamic-servers。
- 只有两者均为空时才 fail-closed；任一来源存在 DNS 即允许通过前置检查。
- 分别输出静态与 DHCP 动态 DNS 来源，便于现场诊断；不拼接或覆盖 RouterOS DNS 配置。
- 不调用 /ip/dns/set，不修改 DHCP Client、WAN、路由、LAN、容器配置或 DNS 策略。
- scripts/tests/s5m-agent-routeros-dev-installer-contract.py 增加合同断言，锁定动态 DNS 检测、双空才失败及不写入全局 DNS 的行为。

### 安全边界与验证
- 仅修改 dev；不修改 main，不合并 PR、不发布镜像、不执行 RouterOS 实机安装。
- 不停止/删除任何容器，不更改镜像标签，不清理任何文件；/s5m-agent/data 保持不变。
- 以本批最终 SHA 的 RouterOS installer contract、RouterOS installer workflow 与 Branch Validation 结果为准；静态合同通过不等于目标设备上的完整安装成功。


## 批次 185 — 修复 RouterOS dev 安装器注册阶段错误处理与挂载复用（2027-01-01）

### 审计证据
- 当前 dev 安装器外层 `:onerror installError in={...}` 在容器注册等待、镜像拉取和健康检查之前提前关闭；对应 `do={...}` 错误处理器却放在健康检查之后，导致错误处理块没有正确包围完整安装事务。
- `existingMountId` 虽然声明并初始化为空，但原流程没有查询 `/container/mounts/find`，每次都进入新增挂载分支；中断重试可能重复创建同名 mount-list。
- 原注册阶段日志不足以区分挂载预检、挂载新增、容器新增和容器记录可见性检查。

### 修复
- 将外层错误处理块的结束位置移至完整安装/健康检查结束处，使失败路径统一执行 tmpdir 恢复、安装锁释放和保留资源诊断；不自动删除容器、镜像目录、挂载或持久数据。
- 新增按精确 mount-list 名称查询现有挂载；0 条才新增，1 条复用并继续验证 source/destination，超过 1 条立即 fail closed，不自动清理或覆盖。
- 为 mount-list 预检/新增/返回 ID/验证，以及 container add/返回 ID/记录可见性验证增加独立日志。
- 扩展 dev installer contract：验证 mount-list 查询先于 add、重复挂载 fail-closed、外层 onerror 覆盖注册至健康检查，以及 RouterOS 花括号结构平衡。

### 安全边界与验证
- 仅提交到 dev；不修改 main、不合并 PR、不发布/提升镜像、不执行 RouterOS 实机安装。
- 不触碰或清理 `/s5m-agent/data`；不停止或删除任何已有容器/挂载；不自动添加物理 LAN 端口；保留单 VETH 网络设计。
- 代码提交不代表 CI 或 RouterOS 7.25.3 实机语法/安装验证已通过；必须以本批最终 SHA 的 RouterOS installer contract、RouterOS installer workflow 和 Branch Validation 结果为准。

## 批次 186 — RouterOS dev 容器注册参数与锁恢复诊断对齐（2027-01-01）

### 审计证据
- 对照同设备已成功运行的 stable 安装器，stable 的 `/container/add` 仅使用 name、remote-image、interface、root-dir、mountlists、start-on-boot、logging；dev 额外传入 `user="0:0"` 与 `privileged=no`，并非稳定版已验证参数集合。
- dev 注册失败时 `/container/add` 返回 ID 为空且容器表无记录，现有证据尚不能证明额外参数就是唯一根因；本批先消除这两个非必要差异，保留 dev 镜像、单 LAN VETH、F 网络/PBR 和现有资源保护逻辑。
- 安装锁在正常完成路径和外层 `:onerror` 失败路径均有释放语句；但 RouterOS 作业被强制中断时错误处理器可能无法运行，布尔全局锁会残留。不能在未确认安装作业停止时自动清锁，否则可能并发运行两个安装器。

### 修复
- `scripts/install-s5m-agent-routeros-dev.rsc`：将 `/container/add` 参数恢复为 stable 已验证的参数集合，移除显式 `user` 与 `privileged` 覆盖；其余 dev 网络和持久化数据挂载保持不变。
- 更新锁冲突提示：要求先通过 `/system/script/job/print detail` 确认没有活动安装作业，再手动清除残留全局锁；明确禁止在安装作业仍活动时清锁。
- `scripts/tests/s5m-agent-routeros-dev-installer-contract.py`：增加容器注册参数与 stable 基线一致性断言，并锁定锁在成功/失败路径的释放语句及安全清锁提示。

### 验证边界
- 本批仅更新 dev；不修改 main、不合并 PR、不发布镜像、不在 RouterOS 实机执行。
- 不执行任何清锁、容器停止/删除或文件清理操作；`/s5m-agent/data` 不变。
- 这项修复用于排除 dev 相对 stable 的两个非必要注册参数差异，不宣称已确认唯一根因。最终结论须结合最终 SHA 的 RouterOS installer CI 与设备侧重新验证；若容器仍未注册，应继续依据 `/container/add` 原始错误和 RouterOS 日志定位。

## 批次 187 — 修复 RouterOS 空防火墙表插入失败（2027-01-01）

### 现场证据与根因
- 用户 RouterOS 7.25.3 输出确认 IPv4 filter、IPv4 mangle、IPv6 filter 三张规则表均为空，WAN ether1 存在且 running，安装锁为 false。
- 最新实机错误精确定位到 dev 安装器 IPv4 filter 首条规则：no such item (/ip/firewall/filter/add; line 424)。
- 源码在 IPv4 filter、IPv6 filter、IPv4 mangle 的新增规则上均使用 place-before=0。空表没有可引用的首条规则，无法以该锚点插入，故在首次创建 F 网络防火墙规则时失败；此前安装流程尚未到达 /container/add。

### 修复
- 新增 IPv4 filter、IPv6 filter、IPv4 mangle 规则时移除 place-before=0，先正常新增，再通过精确 comment 查询规则 ID 并用 move destination 设置顺序。
- IPv6 anti-bypass 和 IPv4 PBR mangle 规则无论新建还是复用，均在确认唯一规则可见后统一移动到首位。
- IPv4 filter 规则继续在创建/复用后按 PBR invalid drop、PBR accept、Agent egress、LAN anti-bypass 的顺序移动；不依赖规则表原先非空。
- 合同测试禁止三类防火墙 add 命令重新引入 place-before，并验证 IPv6/mangle 规则查找与排序路径。

### 安全边界与验证
- 仅更新 dev；不修改 main、不合并 PR、不发布镜像、不执行 RouterOS 实机操作。
- 不删除或重建已有网络资源，不触碰 /s5m-agent/data；不自动加入物理 LAN 端口。
- 本批修复空表首次插入问题；CI 通过后仍需在 RouterOS 7.25.3 实机验证 F 网络创建并继续观察容器注册阶段。


## 批次 188 — 修复 RouterOS 防火墙规则排序的 self-move 与重入问题（2027-01-01）

### 现场证据与根因
- RouterOS 7.25.3 在批次 187 后继续执行，报错：`can not move object before itself (/ip/firewall/mangle/move; line 459)`。
- IPv4 mangle 规则在空表新增后已经位于第 0 位，脚本仍无条件执行 `move ... destination=0`，RouterOS 拒绝将对象移动到自身位置。
- 同一排序区段的 IPv4 filter 与 IPv6 filter 也存在无条件 move；只修复 mangle 单行会把故障推迟到后续规则。

### 修复
- 对 IPv6 LAN anti-bypass、IPv4 PBR mangle、IPv4 PBR invalid/accept、Agent WAN egress、IPv4 LAN anti-bypass 的排序，均重新读取当前规则 ID 列表并解析目标规则的当前位置。
- 仅当当前位置与目标位置不一致时执行 move；若规则 ID 无法在当前表中解析，则 fail closed 并输出具体规则诊断。
- IPv4 LAN anti-bypass 不再先移动到首位再在最终排序阶段移动到第 4 位，避免重复排序及不必要的中间状态。
- 更新 RouterOS dev installer contract，检查每个 move 都受当前位置条件保护，并继续禁止防火墙 add 使用 place-before 锚点。

### 安全边界与验证
- 仅修改 `Tony855/S5M-Master` 的 `dev` 分支；不修改 main、不合并 PR、不发布镜像、不执行 RouterOS 实机操作。
- 不删除或重建防火墙以外的网络资源，不停止/删除容器，不触碰 `/s5m-agent/data`。
- 本批静态修复针对 RouterOS 明确报告的 self-move；仍需以本批最终 SHA 的合同测试、RouterOS Installer CI 和 RouterOS 7.25.3 实机重试结果验证。

## 批次 189 — 兼容 RouterOS IPv4 主机地址的规范化显示（2027-01-01）

### 现场证据与根因
- RouterOS 7.25.3 的实际规则详情显示 `src-address=!192.168.16.254`，其余字段为 `chain=forward`、`action=drop`、`in-interface=s5m-agent-Lan`、`out-interface=ether1`。
- dev 安装器预检只接受 `!192.168.16.254/32` 字符串；RouterOS 对主机地址省略 `/32` 的规范化表示因此被误判为策略不匹配。
- 用户在独立终端行分别声明与读取 `:local ids`，得到 Rule count=0；这是 RouterOS 局部变量作用域，不代表 print 输出中的规则不存在。

### 修复
- IPv4 LAN anti-bypass 预检同时接受 RouterOS 规范化的 `!192.168.16.254` 和显式前缀 `!192.168.16.254/32`。
- chain/action/interface/启用状态仍逐项严格校验；不放宽规则归属标记，也不自动修改已有规则。
- 合同测试增加两种合法 RouterOS 表示的静态断言。

### 安全边界与验证
- 仅修改 `Tony855/S5M-Master` 的 `dev` 分支；不修改 main、不合并 PR、不发布镜像、不执行实机 RouterOS 操作。
- 不删除或移动现有防火墙规则，不停止/删除容器，不清理镜像目录，不触碰 `/s5m-agent/data`。
- 本批只修复已证实的 IPv4 anti-bypass 预检格式兼容性；历史日志中的容器注册失败属于独立问题，不宣称已解决。以本批最终 SHA 的 CI 与设备侧后续执行结果为准。


## 批次 190 — RouterOS 地址属性类型规范化（2027-01-01）

### 现场证据与根因
- RouterOS 7.25.3 现场逐字段读取现有 IPv4 LAN anti-bypass 规则，COUNT=1；chain=forward、action=drop、in-interface=s5m-agent-Lan、out-interface=ether1、src-address 显示为 !192.168.16.254、disabled=false，全部符合预期策略。
- 批次 189 已接受地址省略 /32 的文本形式，但仍直接将 RouterOS 的 src-address 属性值与字符串比较。RouterOS 属性具有地址类型；终端显示文本相同不保证类型化值与字符串直接比较相等。
- 因此将该属性先显式转换为字符串，再比较两种 RouterOS 规范化表示，避免类型不一致导致误判。

### 修复
- IPv4 LAN anti-bypass 的两处 src-address 比较统一使用 `:tostr` 规范化。
- 保留 chain、action、接口、disabled、规则数量和注释等所有严格校验。
- 合同测试增加显式字符串规范化断言。

### 安全边界与验证
- 仅修改 `Tony855/S5M-Master` 的 `dev` 分支；不修改 main、不合并 PR、不发布镜像、不操作实机。
- 不改写/删除现有规则，不清理容器、镜像或网络资源，不触碰 `/s5m-agent/data`。
- 此修复针对现场逐字段值全部符合但复合预检仍失败的情况；CI 静态合同通过不等同于 RouterOS 真机验证。此前容器注册返回空 ID 问题仍独立待查。

 
## 批次 191 — RouterOS PBR 路由属性规范化与容器健康后下一跳验证（2027-01-01）

### 现场证据与根因
- RouterOS 7.25.3 实机显示 S5M Agent 默认路由字段为 dst=0.0.0.0/0、gateway=192.168.16.254、routing-table=s5m-agent-lan、check-gateway=arp、distance=1、disabled=false；黑洞路由为 blackhole=true、distance=254、disabled=false。
- 路由详情显示主路由带 inactive 标志且 immediate-gw 为空；同一现场容器记录数为 0、LAN VETH running=false。首次安装阶段容器尚未注册/启动时，这种暂态是预期的，不能作为安装前置失败条件。
- 第 236 行将 RouterOS 的 gateway 类型属性直接与字符串 192.168.16.254@main 比较。RouterOS 7.25.3 读取时规范化为 192.168.16.254，导致正确配置被误判。此前黑洞路由也存在类型化属性直接比较的风险。

### 修复
- Agent 与 blackhole 路由的策略字段先转换为字符串再严格比较；Agent gateway 只接受 192.168.16.254 或 192.168.16.254@main 两种精确表示，不接受其他下一跳。
- 校验失败时输出 dst、gateway、table、check-gateway、distance、disabled 等实际字段，便于现场定位，不放宽 FIB 策略。
- 保留 Agent 主路由 check-gateway=arp、distance=1 与 distance=254 blackhole 路由；不因路由在容器启动前 inactive 而错误阻断首次安装。
- 新增容器健康检查通过后的 PBR 下一跳验证：要求 Agent 主路由恰好一条 active 且 immediate-gw 非空；否则输出路由详情并 fail closed，黑洞路由保持启用。
- 扩展 RouterOS dev installer contract，锁定 gateway 规范化、黑洞字段规范化，以及下一跳存活检查必须发生在容器健康检查之后。

### 安全边界与验证
- 仅修改 `Tony855/S5M-Master` 的 `dev` 分支；不修改 main、不合并 PR、不发布镜像、不执行实机 RouterOS 操作。
- 不停止/删除/重建任何已有容器、VETH、路由、桥或防火墙规则；不清理镜像目录或挂载；不触碰 `/s5m-agent/data`。
- 重试路径继续复用精确命名且通过所有权/字段校验的 VETH、桥、PBR 路由和 mount-list；容器注册失败时保留现场供诊断。
- 本批合同测试与 CI 通过不等于 RouterOS 7.25.3 真机安装成功；设备侧仍需验证 /container/add 注册、容器健康及 PBR immediate-gw 收敛。

 
## 批次 192 — RouterOS PBR mangle IPv4 /32 规范化（2027-01-01）

### 现场证据与根因
- RouterOS 7.25.3 实机规则 `S5M-Agent F PBR IPv4 LAN ingress` 唯一且字段符合设计：prerouting/mark-routing、in-interface=s5m-agent-Lan、src-address=!192.168.16.254、dst-address=!192.168.16.0/24、dst-address-type=unicast、new-routing-mark=s5m-agent-lan、passthrough=false、disabled=false。
- 安装器原校验要求 src-address 字符串严格等于 `!192.168.16.254/32`，但 RouterOS 将类型化 IPv4 /32 属性读回为 `!192.168.16.254`，因此误报规则不符合要求。安装器在该预检处中止，所以此时 VETH 尚未运行且容器记录为 0，不能据此判断容器注册阶段故障。

### 修复
- 对 mangle 规则全部参与合同校验的类型化字段先执行 `:tostr`。
- Agent 源地址排除只接受 `!192.168.16.254` 与 `!192.168.16.254/32` 两种精确形式；其他源地址、LAN 子网排除、接口、unicast、路由标记、passthrough、disabled 条件保持严格。
- 校验失败时输出实际字段，便于后续现场定位。
- 增加静态合同测试覆盖 RouterOS /32 规范化与严格字段校验。

### 安全边界与验证
- 仅在 S5M-Master dev 分支修改安装器、合同测试和本 ledger；不修改 main、不合并 PR、不发布镜像、不执行实机操作。
- 不删除或重建 mangle/firewall 规则、VETH、路由、bridge、container 或数据挂载；不触碰 /s5m-agent/data。
- 本批 CI 不替代 RouterOS 7.25.3 真机验证。


## 批次 193 — Agent WAN egress IPv4 /32 规范化（2027-01-01）

- 现场安装在 PBR mangle 校验通过后，继续失败于已有 `S5M-Agent F Agent WAN egress` 规则校验。
- 与批次192同类：RouterOS 对类型化 IPv4 /32 firewall src-address 可能在读取时省略 `/32`。原代码要求字符串严格等于 `192.168.16.254/32`，产生误报。
- 安装器现在将 chain/action/src-address/out-interface/disabled 读取值统一 `:tostr`；源地址只接受精确 `192.168.16.254` 或 `192.168.16.254/32`，WAN 出口接口和启用状态仍严格匹配；失败信息列出实际字段。
- 合同测试覆盖两种规范化表示和其他关键字段。仅修改 dev；不更改或删除现场规则，不触碰容器数据，不执行实机部署。
- CI 与 RouterOS 7.25.3 实机复测结果待定；静态合同验证不等于现场验证。


### 批次193 CI 反馈修正
- 首轮 RouterOS Installer CI 在静态合同测试中失败，日志确认是旧断言仍要求完整固定错误句，而安装器已改为附带字段值的诊断信息；不是安装器运行逻辑失败。
- 已更新合同断言匹配新诊断前缀。等待最新 dev HEAD 的 CI 重新验证。


### 批次193 合同断言大小写修正
- 第二轮 RouterOS Installer CI 日志显示，新增诊断断言的首字母大小写与脚本实际错误信息不一致（测试用小写 Existing，脚本为大写 Existing），导致静态合同测试失败。
- 已修正断言大小写；这是测试预期字符串问题，不涉及安装器逻辑回退。


## 批次 194 — 忽略 LAN bridge 上无 MAC 的失败 ARP 残留（2027-01-01）

### 现场证据与根因
- RouterOS 7.25.3 现场 `.254` ARP 记录为动态项，interface=`s5m-agent-Lan`、status=`failed`，未显示 MAC 地址；同地址无 DHCP 租约。
- `s5m-agent-Lan` 已配置 RouterOS 网关 `192.168.16.1/24`，但对应 Agent VETH 尚不存在。该 ARP 项是 LAN bridge 上未解析的邻居记录，不足以证明 `.254` 被其他设备占用。
- 原预检将任何 ARP 表命中都判为地址冲突，阻断了可安全识别的无 MAC 失败项。

### 修复
- 预检逐条检查 `.254` 的 ARP 记录。
- 仅忽略同时满足 interface=`s5m-agent-Lan`、status=`failed`、mac-address 为空的未解析项。
- 任何已解析（有 MAC）、非 failed 状态或来自其他接口的 ARP 记录仍 fail closed，并输出实际 interface/status/MAC。
- 不删除 ARP 项、不修改网络资源、不放宽 DHCP lease 与 RouterOS 地址冲突检查。

### 安全边界与验证
- 仅更新 `Tony855/S5M-Master` 的 `dev` 分支安装器、合同测试和本 ledger；不修改 main、不合并 PR、不发布镜像、不执行实机操作。
- 不删除/重建 bridge、VETH、路由、防火墙规则、容器或挂载；不触碰 `/s5m-agent/data`。
- 合同测试与 CI 仅验证静态合同，不替代 RouterOS 7.25.3 设备侧验证。


## 批次 195 — RouterOS incomplete ARP 状态兼容修正（2027-01-01）

### 新现场证据与根因
- 用户按固定提交 SHA 下载并运行批次194脚本后，ARP 预检仍停止；诊断字段为 interface=`s5m-agent-Lan`、status=`incomplete`、mac-address 为空、address=`192.168.16.254`。
- 同一现场确认该地址没有 DHCP lease；此前输出也确认没有名为 `s5m-agent-Lan` 的 VETH，且该接口上配置的是 RouterOS LAN 网关 `192.168.16.1/24`。
- 批次194仅容忍 status=`failed`，对 RouterOS 7.25.3 返回的 `incomplete` 状态仍误报。该状态表示 ARP 解析尚未完成；无 MAC 的未解析记录不能证明存在已响应的邻居，但只允许在安装器管理的 LAN bridge 上忽略。

### 修复
- 对目标 Agent IPv4 的每条 ARP 记录，先读取 interface/status/mac-address 并规范化为字符串。
- 仅当 interface 精确等于 `s5m-agent-Lan`、MAC 为空，且 status 精确为 `failed` 或 `incomplete` 时忽略。
- 有 MAC、状态为其他值、或接口不匹配的记录仍 fail-closed，并输出实际字段。
- 合同测试显式锁定 `failed` 与 `incomplete` 两种允许状态，同时保留接口和空 MAC 限制。
- 不删除 ARP 项，不修改接口、地址、DHCP、VETH、容器或任何既有网络资源；不触碰 `/s5m-agent/data`。

### 安全边界与验证
- 仅在 `Tony855/S5M-Master` 的 `dev` 分支修改安装器、合同测试和审计台帐；不修改 main、不合并 PR、不发布镜像、不执行实机操作。
- 静态合同测试与 CI 只验证脚本逻辑，不等同于 RouterOS 7.25.3 真机安装成功。


## 批次 196 — 等待 RouterOS Agent PBR 下一跳收敛（2027-01-01）

### 现场证据与根因
- 用户在 RouterOS 7.25.3 首次安装中，容器 healthcheck 已为 HEALTHY，但安装器立即检查 PBR 时主路由仍为 inactive、active-count=0、immediate-gw 为空，因此误判安装失败。
- 随后的同一设备只读诊断确认 VETH 与 bridge 均 RUNNING，VETH 的 LOWER_UP 已置位，VETH 已接入安装器管理的 LAN bridge，Agent 地址 ARP 已解析为容器 MAC 且状态 reachable。
- 同一条 S5M-Agent F PBR IPv4 Agent default 路由随后变为 ACTIVE，immediate-gw=192.168.16.254%s5m-agent-Lan；blackhole 路由仍保持启用。
- 证据表明安装器在容器 healthcheck 与 RouterOS ARP-checked PBR 下一跳收敛之间存在时序竞态。容器 healthcheck 的 Registration pending 说明 Agent 数据面初始化尚未完成，但不等同于 VETH/ARP 不可用。

### 修复
- scripts/install-s5m-agent-routeros-dev.rsc：容器 healthcheck 通过后，不再单次读取 PBR route 并立即失败；改为最多等待 120 秒，每 2 秒重新读取主路由 active 状态与 immediate-gw。
- 只有主路由恰好一条 active 且 immediate-gw 非空才标记 PBR 就绪；保留 check-gateway=arp、distance=1 主路由和 distance=254 blackhole 路由，不关闭黑洞、不放宽路由策略。
- 超时后输出 Agent 路由、目标 ARP、VETH 和 bridge port 详细状态，再 fail-closed；不自动停止/删除/重建任何资源。
- scripts/tests/s5m-agent-routeros-dev-installer-contract.py 增加等待循环、超时诊断、检查顺序和 fail-closed 合同断言。

### 安全边界与验证
- 仅修改 Tony855/S5M-Master 的 dev 分支；不修改 main、不合并 PR、不发布镜像、不执行实机操作。
- 不触碰 /s5m-agent/data，不停止或删除现有容器、VETH、bridge、ARP、路由、挂载或镜像目录；不自动加入物理 LAN 端口。
- 本批合同测试和 CI 通过不等于 RouterOS 7.25.3 实机完整安装成功；设备侧当前诊断仅证明 PBR 下一跳已收敛。


### 批次196 CI 合同断言更新
- 首轮 RouterOS Installer CI 的 shell 合同检查通过，Python 合同测试因仍引用旧日志标记 `Post-healthcheck PBR route state:` 而失败；安装器已替换为收敛等待日志 `Post-healthcheck PBR convergence check`。
- 已将顺序断言更新为：启动 healthcheck 完成后才进入 PBR 收敛等待，且只有等待通过后才设置最终 running 状态。该失败属于测试断言未同步，不是 RouterOS 安装器执行逻辑失败。


### 批次196 CI 第二轮合同断言更新
- 最新 RouterOS Installer CI 已通过 shell 合同检查，但 Python 合同测试仍保留旧的即时失败错误文本断言，未匹配新 120 秒收敛超时诊断。
- 已将该断言更新为新的超时诊断文本；fail-closed blackhole 保持启用的断言不变。


## 批次 197 — 仅复用经 MAC 与资源归属双重验证的 Agent ARP（2027-01-01）

### 现场证据与根因
- 用户在 RouterOS 7.25.3 再次导入旧提交 `96b2fd8...` 时，ARP 记录为 `interface=s5m-agent-Lan`、`status=reachable`、`mac-address=7A:55:28:BA:4E:1A`。
- 前序只读诊断已确认该 MAC 是 S5M-Agent 容器侧 MAC；对应 VETH 为 `veth-s5m-lan`，RouterOS 侧 MAC 为 `7A:55:28:BA:4E:19`，容器侧 MAC 为 `7A:55:28:BA:4E:1A`。
- 安装器此前只允许 managed bridge 上 MAC 为空且状态为 `failed`/`incomplete` 的 ARP 记录，对已启动 Agent 的合法 `reachable` 邻居也一律拒绝，导致重复执行/中断恢复误报。
- RouterOS 官方 VETH 文档确认 `container-mac-address` 是容器端 MAC；因此可将 ARP MAC 与该属性进行精确核对，而不是仅凭 IP、bridge 或状态推断归属。

### 修复
- `scripts/install-s5m-agent-routeros-dev.rsc)：新增严格的 Agent ARP 归属验证。仅当 ARP 位于指定 LAN bridge、状态为 `reachable`，且现有容器恰好一个、容器 interface 精确指向指定 VETH、VETH 与 bridge port 恰好各一个、VETH 地址/gateway/comment 和 bridge-port comment 均匹配、ARP MAC 精确等于 VETH 的 `container-mac-address` 时，才识别为现有 S5M-Agent 自有记录。
- 仅在 managed bridge 上忽略 MAC 为空且状态为 `failed` 或 `incomplete` 的未解析邻居；其他状态、其他接口、MAC 不匹配、资源关系不完整或存在歧义，一律 fail-closed。
- 不删除、不刷新、不覆盖 ARP 项；不修改 MAC、不停止或重建容器/VETH/bridge；不触碰 `/s5m-agent/data`。
- 同步更新 `scripts/tests/s5m-agent-routeros-dev-installer-contract.py`，覆盖容器→VETH→bridge-port 归属链及 MAC 精确匹配条件。

### 安全边界与验证
- 仅修改 `Tony855/S5M-Master` 的 `dev` 分支；不修改 main、不合并 PR、不发布镜像、不执行实机操作。
- 合同测试与 CI 通过只证明静态逻辑/工作流验证，不等同于 RouterOS 7.25.3 真机复跑成功。


## 批次 198 — RouterOS F 架构 LAN 代理网关完整流量路径审计与修复计划（2027-01-02）

### 用户确认的目标与架构约束
- 用户明确确认：LAN 内其他设备均应通过 S5M-Agent/Mihomo 代理访问网络；Agent 同时承担 LAN DNS 入口与代理网关职责，不是仅供容器自身出网的普通服务。
- 延续已确认的 F 架构：LAN `192.168.16.0/24`；RouterOS LAN 网关 `192.168.16.1`；Agent LAN VETH `192.168.16.254/24`；VETH gateway `192.168.16.1`；managed bridge `s5m-agent-Lan`；VETH `veth-s5m-lan`；DHCP 默认网关下发 `192.168.16.1`、DNS 下发 `192.168.16.254`；Agent 管理入口 `http://192.168.16.254:80/`。
- WAN 必须从 RouterOS main routing table 唯一 active IPv4 default route 的 immediate-gw 自动识别；不得固定 `ether1`，不得根据接口名称猜测 WAN。多条/ECMP、无法唯一映射、immediate-gw 缺失等歧义必须 fail-closed。
- 不自动把物理 LAN 端口加入 bridge；不依赖 SmartDNS；不改变现有 LAN 地址规划和 DHCP 网关/DNS 设计。
- Agent Mihomo 数据入口为 TUN，IP 协议范围 Dual（IPv4 + IPv6）；必须审计双栈接管和旁路路径，不能只验证 IPv4 NAT。

### 现场证据与当前问题
- RouterOS 7.25.3 x86_64；Agent 容器路由为 default via `192.168.16.1 dev veth-s5m-lan`，直连路由为 `192.168.16.0/24)。
- 容器 `/etc/resolv.conf` 指向 `223.5.5.5` 与 `8.8.8.8`；容器对公网 DNS 查询超时，`bind.v2net.cc` 返回 bad address。
- RouterOS `/ip dns` 显示 `allow-remote-requests=yes`，动态 DNS 为 `223.5.5.5`、`8.8.8.8`；但 RouterOS 自身 `/resolve bind.v2net.cc` 当前也未返回解析结果。须分别验证 RouterOS→上游 DNS、Agent→RouterOS DNS、Agent→WAN 的连通性，不能仅凭 resolv.conf 推断根因。
- 当前用户指出容器尚无明确的 WAN 转发规则；现有安装器规则必须从 dev 源码和现场状态完整核对，不能未经审计就断言 NAT/forward 规则不存在或直接追加重复规则。
- Agent `/api/bind` 返回 502 与容器 DNS 失败同时出现；在 DNS/HTTPS 连通性恢复前，不判定注册密钥有效性或注册 API 故障。
- `/data/agent.json` 不存在，当前尚未成功绑定；不得清理或重建 `/s5m-agent/data`。

### 审计范围（先审计，再实施）
1. RouterOS 安装器：`scripts/install-s5m-agent-routeros-dev.rsc` 中 IPv4/IPv6 filter、mangle、NAT、routing-table/PBR、WAN egress、LAN anti-bypass 规则的创建、复用、排序、字段所有权校验、重复执行和回滚路径。
2. Agent 容器网络：VETH、bridge、地址/网关、容器 DNS 注入、RouterOS DNS remote requests、容器出站 DNS/HTTPS 的完整路径。
3. Mihomo TUN：TUN interface/address/route/auto-route/auto-redirect/strict-route、DNS hijack、路由 mark、出站 socket mark、LAN 来源流量识别与回环规避；核对 IPv4/IPv6 的行为差异。
4. LAN 客户端路径：客户端默认网关仍为 RouterOS `192.168.16.1` 时，LAN→WAN 的流量如何被透明导入 Agent；DNS 如何指向 Agent；明确哪些目标/协议应直连、代理或阻断，确保不存在无意绕过代理的公网出口。
5. WAN 与回程：WAN 自动识别、Agent 自身到服务器的控制面连接、Agent 代理出站、源 NAT/回程、conntrack、fasttrack 对 PBR/TUN 的影响、IPv6 默认路由和防火墙路径。
6. 防火墙顺序：现有 established/related、invalid、PBR mark、Agent egress、LAN anti-bypass、FastTrack 等规则的相互作用；只在已确认需要时调整，保留非 S5M 规则，不清空规则集。
7. 失败关闭：Agent/TUN/DNS 不可用时的预期行为；防止 LAN 客户端静默直连泄漏；管理面和控制面恢复路径必须可用且不形成代理回环。

### 目标流量模型
- LAN 客户端 DNS：`192.168.16.0/24 → 192.168.16.254:53`，由 Agent DNS/Mihomo DNS 处理；RouterOS 只按设计提供必要转发，不引入 SmartDNS。
- LAN 客户端代理数据：LAN ingress 在 RouterOS 被明确识别并按 F 架构导入 Agent TUN/代理路径；不能假设仅配置 Agent 自身 masquerade 就能让 LAN 客户端走代理。
- Agent 控制面/自身出站：Agent `192.168.16.254` 到 `bind.v2net.cc` 等必要公网目标可经 RouterOS WAN 正常访问；按审计结果配置精确 forward 与 source NAT。
- Agent 代理出站：Mihomo 出站必须能够经 WAN 发出，回程状态正确；不得再次被 PBR 导回自身造成环路。
- IPv6：若 LAN 向客户端通告 IPv6 默认路由/前缀，则必须实现对应的 TUN 接管、路由、防火墙与回程；若现有架构不具备完整 IPv6 透明代理能力，必须明确阻断/不下发可绕过代理的 IPv6 默认出口，不能只靠 IPv4 规则宣称 Dual 已完成。
- LAN 到 LAN 的本地通信按用户 LAN 需求保留；公网流量必须遵循代理策略。对管理地址、必要控制面和明确直连例外建立最小白名单，不允许泛化 LAN→WAN 放行绕过。

### 实施原则与安全边界
- 先读取当前 dev HEAD、安装器与合同测试，再形成代码级差异；如源码与本批方案不一致，先修订台帐。
- 仅在 `Tony855/S5M-Master` 的 `dev` 分支修改；不修改 `main)，不合并 PR，不发布镜像，不部署实机。
- 先实现幂等、可归属、可验证的安装器规则：精确 comment/字段/唯一性校验；不删除或覆盖非 S5M 规则；不以固定 WAN 接口名写死规则；对规则顺序和重入安全提供合同测试。
- 不停止、删除或重建现有 Agent 容器、VETH、bridge、路由和挂载；不清理镜像；不触碰 `/s5m-agent/data`；不自动加入物理 LAN 端口。
- 不通过放宽防火墙、关闭 anti-bypass、关闭 blackhole、忽略 IPv6 或允许 LAN 无条件直连来“修复”连通性。
- RouterOS 实机验证须单独由用户明确安排；本批代码和 CI 工作不代表已在设备应用。

### 测试与验收
- 静态合同测试覆盖规则存在/缺失/重复/字段冲突/排序/重入/空表创建、WAN 唯一识别与歧义 fail-closed、NAT 精确源地址、LAN anti-bypass、IPv4/IPv6 分流和 FastTrack 排除条件。
- 增加可重复的流量路径验证：Agent DNS 查询、Agent HTTPS 控制面、LAN 客户端 DNS、LAN 客户端代理流量、代理出站与回程、TUN 不回环、Agent/TUN 故障时无静默公网直连。
- 需要明确区分静态合同、模拟/容器测试、RouterOS 7.25.3 实机验证；任何 mock/CI 通过均不得表述为真实设备端到端通过。
- 最终以最新 dev SHA 的相关 Installer/Agent/Mihomo/DNS/Branch Validation workflow 结果为准，CI 报告附可点击 run 链接及精确 SHA。
- 剩余风险须列明：真实 WAN 网络条件、上游 DNS 可用性、运营商 IPv6 路由、RouterOS 实机规则集/FastTrack 现状及设备侧故障切换。

### 当前批次状态
- 用户已接受完整网络路径审计与修复建议。
- 本条目已记录为待执行计划；当前尚未实施代码修复、尚未修改实机配置，尚未声称容器已恢复联网或 LAN 已实现全流量代理。
- 后续按“源码审计→确认根因/修订设计→安装器与 Agent 配置批量修复→合同/集成测试→dev CI→用户授权后实机验证”的顺序执行。


### 批次 198 首轮源码审计发现（2027-01-02，待扩展验证）

审计基线：台帐写入提交 `2cc9af3538de12398ce1da3fbd495685f702318e`；随后读取 dev 文件：
- `scripts/install-s5m-agent-routeros-dev.rsc` blob `c4b406e4b11f1e50c0d4c28ce92d72b560ead3ca`
- `scripts/tests/s5m-agent-routeros-dev-installer-contract.py` blob `e5e9ccf5e5ab3996113fb7a3084394bf757de500`

**已确认的代码事实**
1. 安装器已建立 IPv4 PBR：LAN ingress mangle 将 LAN bridge 上、非 LAN 子网的 unicast 流量标记到 `s5m-agent-lan)；该表的主默认路由下一跳为 Agent `192.168.16.254@main`，distance=1/check-gateway=arp，并有 distance=254 blackhole 兜底。
2. IPv4 PBR filter 规则允许标记流量从 LAN bridge 转发回同一 LAN bridge，以便送达 Agent VETH；Agent WAN egress filter 只允许源地址为 Agent IPv4、出口为自动识别 WAN 的 forward 流量。
3. 安装器建立 IPv4 与 IPv6 LAN anti-bypass drop，目标均为 LAN bridge→自动识别 WAN；IPv4 规则排除 Agent 源地址，IPv6 规则不排除 Agent IPv6 源地址（需结合容器 IPv6 实际寻址继续审计）。
4. **安装器源码没有任何 `/ip/firewall/nat/add` 或现存 S5M NAT 规则创建/校验路径；合同测试还将 `/ip/firewall/nat/add` 明确列为 forbidden。** 因此仅凭当前安装器，无法保证 Agent `192.168.16.254` 的公网出站源地址会被转换；是否被管理员已有通用 masquerade 覆盖必须从现场规则确认。此处是 Agent DNS/HTTPS 出网失败的强候选根因，但尚不能仅凭源码断言现场绝无其他 NAT。
5. 安装器存在 IPv6 anti-bypass，但未发现 IPv6 对应的 LAN ingress PBR、Agent IPv6 下一跳/blackhole routing-table 规则。当前代码因此没有形成与 IPv4 对称的 IPv6 Agent 透明代理路径；anti-bypass 可能阻断直连，但不等于 IPv6 已代理。
6. 当前安装器只自动检测 main 表唯一 active IPv4 default route；这一既定 WAN 自动识别约束仍保留，不应改为固定接口名。
7. RouterOS DNS upstream 检查仅验证 static/dynamic DNS 列表非空，并没有验证 RouterOS 自身能够解析目标域名，也没有在安装器中显式建立 Agent 专属 DNS 出站转发/NAT 规则。

**合同测试的现有盲点**
- 当前合同测试禁止新增 NAT，而不是验证 Agent 专属 NAT 规则的唯一性、字段归属、WAN 动态绑定、顺序和重入安全；需要调整为允许且严格约束唯一的 S5M-owned NAT 规则，而非简单删除 forbidden 断言。
- 当前合同测试锁定 IPv4 PBR 与 IPv6 anti-bypass，但没有要求 IPv6 代理路径完整或明确 fail-closed 的客户端 IPv6 地址/RA/DHCPv6 策略。
- 尚需检查现有 FastTrack 规则对 routing-mark 流量、Agent 代理回程和 conntrack 的影响；不可仅凭当前摘录决定是否新增 FastTrack 例外。

**下一轮必须完成的验证**
- 读取安装器完整规则创建/排序段，核实 LAN anti-bypass、PBR handoff、Agent egress 的精确顺序和字段；核实是否存在其它脚本/配置为 Agent 提供 NAT。
- 审计 Agent 镜像内 TUN 初始化、路由/DNS、socket mark 与回环保护，确认 RouterOS PBR 送达的包是否确实进入 Mihomo。
- 审计 RouterOS IPv6 地址/RA/DHCPv6 与 Agent 容器 IPv6 能力，选择完整 IPv6 代理或明确禁止 LAN IPv6 公网旁路的 fail-closed 策略。
- 读取现场 NAT/FastTrack/IPv6 route 状态后，才能最终确定规则插入点及是否需要兼容管理员既有规则。
- 本轮为源码初审，不代表 NAT/IPv6 修复已实施；尚未修改 RouterOS 实机。


### 批次 198 第二轮：Agent TUN / DNS / 防火墙路径审计（2027-01-02）

本轮继续读取 dev 源码，未修改运行代码：
- `agent/routeros/network-policy.sh` blob `86c1407696bf516ce401e562d161fed3903dbd9a`
- `agent/routeros/cont-init.d/10-mihomo-config` blob `9725ff1fa29606a70449b312ef99297edd7f4d42`
- `agent/routeros/cont-init.d/20-routeros-network-policy` blob `3378b427d06793122fa81953b1b369021872b63f`
- `agent/routeros/services/mihomo/run` blob `deab483fa87d7224262ce13cc29c1cf39f94dcd3`
- `agent/routeros/services/agent/run` blob `e71b7a07737b1f9b04f8ff196936cc13a6d216eb`
- `agent/default-config-routeros.yaml` blob `2cab316739bb4e437a9913044ede26bace769eb3`
- `agent/tests/routeros-tun-smoke.sh` blob `0a36c51e5f4f11da3f0a0dc9fa3b01fdbe334b72`
- `agent/healthcheck-routeros.sh` blob `ff77ef7abd99333efeb81f44b39dca0a6f1152c8`
- `agent/Dockerfile.routeros` blob `8a0341f032965b82155491c8c06ff7e39cb93770`

**Agent 内部 IPv4 TUN 路径已实现，但有边界：**
1. `network-policy.sh` 在 LAN VETH 出现后，先将 table 2022 默认路由置为 unreachable，再建立优先级 10000 的 `iif veth-s5m-lan lookup 2022` 与 10001 的 `iif veth-s5m-lan unreachable`；开启 `net.ipv4.ip_forward` 后，仅当 `mihomo-tun` 存在才将 table 2022 默认路由替换为 TUN，否则维持 unreachable。VETH 消失时关闭 IPv4 forwarding。该设计具备 IPv4 fail-closed 意图。
2. 这套规则只处理 IPv4；没有 IPv6 rule、IPv6 forwarding、IPv6 route table 或 IPv6 fail-safe。Agent 默认配置也显式 `ipv6: false`、DNS `ipv6: false`，TUN smoke test 同样只测 IPv4。因此当前 Agent 镜像的事实是 IPv4-only TUN，不能满足用户选定的 Dual（IPv4+IPv6）透明代理。
3. 默认 TUN 使用 `device: mihomo-tun`、`stack: gvisor`，`auto-route/auto-redirect/auto-detect-interface/strict-route` 全部 false；由 Agent 的 Linux policy routing 单独接管 VETH ingress。这与 RouterOS 端 PBR 将 LAN 流量路由至 Agent VETH 的设计一致，避免 Mihomo 自动改写容器主路由。
4. 默认规则包含 `MATCH,REJECT`，空代理列表时不会将未匹配流量直接放行；但要通过真实策略配置确认授权快照是否会正确替换代理/规则配置，以及 TUN ready 与服务状态之间是否存在竞态。

**DNS / 容器控制面发现：**
1. 默认 Mihomo DNS 监听 `192.168.16.254:53`，Fake-IP 模式；`allow-lan: false`，外部 controller 仅监听 127.0.0.1:8088。需结合 Mihomo 对 DNS listener 的 allow-lan 语义验证 LAN 客户端 DNS 可达性，不应简单把 `allow-lan` 改为 true；若确需放开，只能限定 LAN 入站和明确监听地址。
2. 默认 DNS bootstrap 使用 literal-IP DoT `tls://223.5.5.5`、`tls://223.6.6.6`；v2net.cc 规则 DIRECT；其他未明确策略的域名拒绝。RouterOS 容器现场 resolv.conf 却指向明文 UDP `223.5.5.5`、`8.8.8.8`，其查询超时。需验证 RouterOS 容器 DNS 注入来源和主机 WAN/NAT/forward，不得将容器 resolv.conf 与 Mihomo 内部 DNS resolver 混为一谈。
3. RouterOS DNS `allow-remote-requests=yes` 已开启，但主机自身 `/resolve bind.v2net.cc` 也无结果；应先验证 WAN IPv4 到 DNS upstream 连通性及 RouterOS output/input path，再验证 Agent 到 `192.168.16.1:53` 的 DNS proxy path。
4. Agent healthcheck 明确只是 API liveness，不是 data-plane readiness；不能将 container healthy 视为 DNS、TUN、控制面 HTTPS 已通。

**RouterOS 安装器防火墙顺序复核：**
1. IPv4 PBR filter 顺序被固定为：PBR invalid drop（位置0）、PBR LAN→Agent 同 bridge accept（位置1）、Agent→WAN egress accept（位置2）、LAN→WAN anti-bypass drop（位置3）；代码注释要求这些规则位于 FastTrack 与通用 forward drop 之前。安装器只移动自己拥有的规则，不应清空规则集。
2. IPv4 PBR mangle 规则放在 mangle 顶部；Agent 源地址排除于 PBR；LAN 其他外网 unicast 流量打标进入 `s5m-agent-lan`，主路由为 Agent `192.168.16.254@main`，备份为 blackhole。
3. IPv6 目前仅将 LAN bridge→WAN 全部 drop 并置于 IPv6 filter 首位；这阻止了直接 IPv6 泄漏，但由于没有 IPv6 Agent handoff/TUN 路由，实际效果是 IPv6 公网流量被阻断而非代理。不能将这个 drop 误判为 IPv6 双栈代理已完成。
4. RouterOS 安装器创建 Agent WAN egress filter accept，但没有对应 NAT 创建/验证。安装器合同测试把 `/ip/firewall/nat/add` 作为 forbidden 项，必须调整为测试精确、幂等、可归属的 Agent source NAT，而非笼统允许任意 NAT。
5. 当前 RouterOS 安装器还没有证明主机 DNS 到上游可用；安装前仅检查 static/dynamic DNS 列表非空。容器 `resolv.conf` 的实际 nameserver 与安装器打印的 RouterOS DNS 来源需进一步追踪。

**当前审计结论与下一步实施分解**
- IPv4 LAN→Agent PBR handoff + Agent 内 TUN ingress policy routing 具备源码路径；但 WAN 回程 NAT 缺口仍未解决，Agent DNS/HTTPS 故障很可能与此有关。
- IPv6 是明确功能缺口：当前为 fail-closed 阻断策略，不是 Dual 代理。必须在“完整 IPv6 TUN/PBR 实现”与“继续显式禁止客户端 IPv6 公网并暂缓 Dual”之间制定可验证设计；不能仅新增 IPv6 accept。
- 继续检查 RouterOS 7.25.3 容器 DNS/resolv.conf 注入行为、Agent 镜像权限与 /dev/net/tun、运行配置生成/策略激活路径、测试目录与 CI workflow。随后设计统一变更集：Agent 专属 NAT、DNS upstream 与容器 resolver 策略、IPv6 明确支持或 fail-closed、TUN/DNS readiness、安装器合同和集成测试。
- 不对 `allow-lan`、IPv6、FastTrack 或 NAT 做未经证实的宽松修改；不开放 LAN→WAN 直通；不触碰实机与持久化数据。


### 批次 198 第三轮：测试覆盖、IPv6 明确限制与服务依赖审计（2027-01-02）

**现有测试确认了哪些行为**
- `agent/routeros/tests/network-policy.sh` blob `a83dd617dbe73ae1e294c065a06aaf4e7f105d15` 通过 fake ip 验证 IPv4 unreachable 默认路由、iif policy rule、TUN 存在时替换默认路由、monitor 退出时恢复 unreachable 并关闭 IPv4 forwarding。
- 该测试显式断言 `network-policy.sh` 不得包含 `-6` 或 `net/ipv6` 操作；这意味着当前测试不是遗漏 IPv6，而是主动把 IPv6 排除在功能范围外。
- `agent/tests/routeros-tun-smoke.sh` 仅验证 gVisor TUN 创建设备、198.18.0.1/30 地址和进程退出清理，不验证真实转发包、DNS hijack、路由回程、LAN 客户端数据流、NAT 或 IPv6。
- `agent/tests/mihomo-s6-lifecycle.sh` 验证 Pending/Locked 时 Mihomo gate、Managed 时启动、s6 监督实际 Mihomo PID；不验证 TUN 建立成功后 policy route 与服务 readiness 的同步。
- `scripts/tests/s5m-agent-routeros-dev-installer-contract.py` 当前将 `/ip/firewall/nat/add` 列为 dev 安装器 forbidden 内容；因此 dev 合同明确禁止为 Agent 添加专属 NAT。该合同需要按精确规则所有权/幂等语义重构。
- `.github/workflows/s5m-routeros-installer.yml` 在 dev push/PR 触发路径中包含 Agent network-policy、services、installer 和 ledger，并运行合同测试与 network-policy shell 测试；`.github/workflows/s5m-agent-dev-image.yml` 是 workflow_dispatch 发布流程，其 contract job 运行 Agent Go 测试与镜像发布合同，但当前所见片段没有将完整 RouterOS network-policy 测试纳入该 job。应依靠 RouterOS installer workflow 对网络脚本的覆盖，并在本批增加数据平面测试。

**重要服务依赖/生命周期事实**
- RouterOS Mihomo s6 service 依赖 Agent lifecycle gate；Pending/Locked 时 Mihomo 不启动，Agent API 独立可用。该控制面优先原则必须保留。
- `20-routeros-network-policy` 初始化失败只打印警告并允许控制面启动；routeros-network longrun 后续负责 monitor。数据面必须保持 fail-closed，不可为提高健康状态而绕过 gate。
- 当前 smoke test 使用 `mihomo.initial` 独立启动，且 CI Docker 镜像是 `privileged=no`；后续必须确认 RouterOS container 的 /dev/net/tun capability、设备访问权限及内核 TUN 支持，不可仅凭 CI Linux runner 创建 TUN 成功推断 RouterOS 7.25.3 x86 实机可用。

**实施前设计决策（形成明确任务，不再把 IPv6 状态描述为“待查”）**
1. 当前版本明确是 IPv4-only TUN。用户选定 Dual，因此目标设计必须补齐 IPv6 TUN、IPv6 forwarding、IPv6 policy rule/table、Agent IPv6 下一跳与回程，并补齐 RouterOS IPv6 LAN handoff、过滤顺序、故障黑洞与 WAN/Agent 地址自动发现。若 RouterOS 容器/VETH/路由能力无法安全支持，则必须在安装器中显式拒绝 Dual 配置并维持 IPv6 anti-bypass，不得伪装为 Dual。
2. IPv4 Agent 出站需要独立、精确的源 NAT 规则（仅 Agent 地址，出口绑定自动识别 WAN，精确 comment/字段校验、重复检测、幂等和不覆盖管理员规则）。但在实现前还要确认 Mihomo outbound socket 的实际 source/interface，以及已有 masquerade 是否已经承担此路径，避免重复 NAT 或破坏多 WAN。
3. LAN→Agent 透明代理数据路径与 Agent 自身出站是两个不同方向：前者由 RouterOS LAN PBR + Agent iif policy rule + TUN 完成；后者由 Agent main table→RouterOS gateway→WAN 完成。NAT 只针对 Agent 出站源地址，不可把 LAN 原始客户端流量直接 masquerade 成 Agent 地址，否则会破坏源客户端识别/策略。
4. DNS 应拆成三个独立面验证：RouterOS 主机→上游 DNS；容器系统 resolver→RouterOS DNS proxy 或受控上游；LAN 客户端→Agent Mihomo DNS listener。容器注册 HTTPS 也要单独验证 TCP/443 与证书验证。不能通过关闭 DNS/TLS 校验解决。
5. 增加测试：IPv4/IPv6 两套 policy route fail-closed、TUN ready/removed/restart、源地址保留、LAN anti-bypass、Agent 专属 NAT 不影响非 Agent 流量、FastTrack 排除/顺序、DNS listener LAN 可达、DNS resolver bootstrap、控制面 DNS/HTTPS、容器 TUN 权限和真实包转发。所有测试明确区分 fake、namespace/container、RouterOS 实机层级。
6. 现场下一次只读采集至少包括完整 `/ip/firewall/nat/print detail`、`/ip/firewall/filter/print detail`、`/ip/firewall/mangle/print detail`、`/ipv6/firewall/filter/print detail`、`/ipv6/route/print detail`、`/ip/route/print detail`、`/interface/veth/print detail`、`/container/print detail`，以及主机和容器 DNS 测试。采集结果用于校验管理员规则冲突，不要求用户手工分析。

本轮仍为源码/测试审计及台帐更新，没有修改安装器、Agent 运行代码或实机配置，没有触碰持久化卷。


### 批次 198 第四轮：IPv4 Agent WAN source NAT 实施（2027-01-02）

**已在 dev 提交的代码变更**
- `scripts/install-s5m-agent-routeros-dev.rsc`：新增唯一 ownership marker `S5M-Agent F Agent WAN source NAT`；预检拒绝重复 marker；复用时逐字段校验 `chain=srcnat`、`action=masquerade`、源地址仅 `192.168.16.254/32`、出口为本次自动识别的唯一 WAN、规则启用状态；缺失时创建；重新解析唯一规则 ID 并将专属规则移动到 srcnat 首位。所有校验在现有资源写入前执行，规则只 NAT Agent 自身出站，不改写 LAN 客户端原始源地址。
- `scripts/tests/s5m-agent-routeros-dev-installer-contract.py`：取消“禁止所有 NAT”的旧断言，改为要求精确 Agent-only NAT 创建、字段/重复检测、自动 WAN 绑定、顺序与幂等；把 NAT 加入空表安全和 guarded move 合同检查；增加卸载脚本必须按精确 ownership marker 清理/验证 Agent NAT 的断言。
- `scripts/routeros-agent-uninstall.rsc`：增加对 `S5M-Agent F Agent WAN source NAT` 的精确清理和残留验证，避免卸载后遗留规则。
- `agent/default-config-routeros.yaml`：明确记录当前 RouterOS F TUN/PBR 是 IPv4-only；保持 `ipv6: false` 与 DNS IPv6 disabled，直至完整 IPv6 VETH/PBR/TUN/回程实现；RouterOS LAN IPv6→WAN anti-bypass 仍为 fail-closed。没有把 IPv6 状态伪报为 Dual。

**本轮提交序列（均在 dev）**
- Installer NAT：`6b0bfd351f76d9309b23126f455f5851d100aac7`
- Installer contract：`83a54768b216d85538e6cb9d1ca108efad4aa44a`
- Uninstaller cleanup：`8e611f9232939dc731de7f191461cfc1be6034ad`
- Contract NAT ordering：`d6cb80b08e4474c4f6e29f0960f604f96ec60da4`
- IPv6 scope comments：`a75c2b70e04852a6398294cb0413d55f83008836`
- Uninstaller assertions：`91aad16afc5cdb808ded1ac1d2bad558ae9bdedd`

**验证边界**
- GitHub push workflow 尚待查询/完成；上述代码提交不等于测试已通过。
- 未修改 RouterOS 实机；未触碰容器、VETH、bridge、现有路由或 `/s5m-agent/data`。
- NAT 修复只覆盖 Agent 自身向 WAN 发起的流量。LAN 客户端 PBR→Agent TUN 路径保留源地址，不经该专属 NAT。
- IPv6 仍不具备透明代理能力；当前继续禁止 LAN IPv6 绕过，不声称用户的 Dual 目标已实现。
- RouterOS 主机自身 `/resolve bind.v2net.cc` 曾无结果，说明 RouterOS→上游 DNS 仍需独立排查；Agent NAT 通过 CI 也不能替代现场 DNS/HTTPS 连通验证。


### 批次 198 第五轮：安装前 DNS 可解析性预检（2027-01-02）

- `scripts/install-s5m-agent-routeros-dev.rsc` 在确认 RouterOS 静态/动态 DNS 列表非空后，新增实际解析检查：`ghcr.io`（镜像拉取）与 `bind.v2net.cc`（Agent 控制面注册）。任一解析失败或返回空地址，均在任何 S5M 资源写入前 fail-fast，并明确提示修复 RouterOS WAN/DNS；不修改全局 DNS 配置，不关闭 TLS 校验，不使用 SmartDNS。
- `scripts/tests/s5m-agent-routeros-dev-installer-contract.py` 增加两个域名的 DNS 解析预检合同断言。
- 该检查验证 RouterOS 本机 resolver，不代表 Agent 容器到上游 DNS 的路径已通；Agent 容器 NAT 已单独补齐，容器端 DNS/HTTPS 仍需实机验证。
- 提交：`52dbaad4f38eb3f717b71d7ba8ba69a6fb08a558`（DNS preflight）；`102b9ee6a4bab385e0812262dbc4ae46aaf3705a`（contract）。
- 本轮未更改 RouterOS 实机 DNS、WAN、forward 或 NAT 规则；未部署镜像，未触碰持久化数据。


### 批次 198 第六轮：CI 回归与阶段验收（2027-01-02）

**最新代码状态**
- dev HEAD：`4c2e5409eeae88c8a495f77f3ed82d5f52c796c9`
- 已更新 RouterOS uninstaller 顶部资源说明，明确记录新 F 架构 Agent WAN source NAT。
- DNS preflight 和 NAT 代码均在当前 HEAD 的祖先提交中。

**已完成验证**
- [S5M-Agent RouterOS installers push #53174245160](https://github.com/Tony855/S5M-Master/actions/runs/53174245160)：success。作业 `Validate S5M-Agent RouterOS installers` 成功；日志明确输出 dev installer single-VETH contract、WAN 自动识别/物理端口不触碰、RouterOS IPv4 policy-routing tests passed；并成功打包安装脚本 artifact。
- [S5M-Agent RouterOS installers PR #53174250468](https://github.com/Tony855/S5M-Master/actions/runs/53174250468)：success。
- [Documentation validation PR #53174250523](https://github.com/Tony855/S5M-Master/actions/runs/53174250523)：success。

**仍在运行（不得提前标记通过）**
- [Branch Validation push #53174245169](https://github.com/Tony855/S5M-Master/actions/runs/53174245169)
- [Build and publish S5M-Agent image PR #53174250503](https://github.com/Tony855/S5M-Master/actions/runs/53174250503)
- [S5M-Server CI PR #53174250517](https://github.com/Tony855/S5M-Master/actions/runs/53174250517)
- [Validate Mihomo DNS Core integration PR #53174250499](https://github.com/Tony855/S5M-Master/actions/runs/53174250499)
- [Admin Browser Acceptance PR #53174250455](https://github.com/Tony855/S5M-Master/actions/runs/53174250455)
- [S5M-Server Multi-Architecture Image Validation PR #53174250526](https://github.com/Tony855/S5M-Master/actions/runs/53174250526)
- [Installer Validation PR #53174250454](https://github.com/Tony855/S5M-Master/actions/runs/53174250454)

**本阶段结论**
- IPv4 Agent-only WAN source NAT 与 RouterOS 本机 DNS 解析 preflight 已实施并通过 RouterOS installer push/PR contract CI。
- 这仍不是实机数据面验收：未证明现场 RouterOS 的 upstream DNS、Agent HTTPS、容器 DNS、LAN 客户端代理流量真实可用。
- Dual 目标尚未完成。Agent 仍明确 IPv4-only；LAN IPv6→WAN 继续 fail-closed。IPv6 完整路径需要单独设计与实机能力验证，不能通过打开 IPv6 或删 anti-bypass 规则规避。
- 未合并 PR、未修改 main、未发布镜像、未部署实机、未修改用户现有容器/网络资源或 `/s5m-agent/data`。


### 批次 198 第七轮：现有运行容器在线 NAT 修复脚本（2027-01-02）

**新增可单独执行的 RouterOS 脚本**
- `scripts/s5m-agent-routeros-f-wan-nat.rsc`：针对已存在且正在运行的 F 架构 Agent，提供窄范围在线 NAT 对账，不要求停止/重建容器。
- 脚本先自动识别唯一 active IPv4 main-table default route 的 WAN，再核验 S5M bridge/VETH/bridge-port/container 归属与地址、已存在的 Agent WAN egress accept 规则；任一归属或字段不匹配即停止。
- 仅创建或复用 `S5M-Agent F Agent WAN source NAT`，源地址严格限定 `192.168.16.254/32`、出口严格绑定动态识别 WAN，并将此规则置于 srcnat 首位。
- 只移动该精确归属的 NAT 规则；不添加/删除其他 filter、route、VETH、bridge、DHCP、容器或数据目录，不修改 RouterOS DNS。
- `scripts/tests/s5m-agent-routeros-dev-installer-contract.py` 增加在线修复脚本约束，明确禁止容器停止/删除、路由改动、DNS改动、其他防火墙删除。
- `.github/workflows/s5m-routeros-installer.yml` 将新脚本加入 push/PR path filters 和可下载安装器 artifact。

**提交**
- 新脚本：`721ab49128db71f0e4d5f53c689a49b54b88071c`
- Disabled 字段规范化：`0123f1cd82898815166965c0497df29c7f3e3e25`
- 在线修复合同测试：`d7f786c750941dbb518a022f03d50dd6e8e5b655`
- CI 路径与 artifact：`f9d764467931734bef681e0f2ce2a86713bbc9ad`

**验证**
- [RouterOS installers push #53174661427](https://github.com/Tony855/S5M-Master/actions/runs/53174661427)：success。
- [RouterOS installers PR #53174665633](https://github.com/Tony855/S5M-Master/actions/runs/53174665633)：success。
- [Documentation validation PR #53174665626](https://github.com/Tony855/S5M-Master/actions/runs/53174665626)：success。
- [Workflow de-duplication guard PR #53174665620](https://github.com/Tony855/S5M-Master/actions/runs/53174665620)：success。
- 当前仅 RouterOS 安装器合同/静态测试和 Agent IPv4 policy fake-IP 测试通过；在线修复脚本没有在真实 RouterOS 上执行。

**使用边界**
- 新脚本尚未导入用户设备。执行前仍需确认现场唯一 WAN、现有 egress filter 规则与 S5M VETH 所有权。
- 现场 RouterOS 自身 `/resolve bind.v2net.cc` 曾无结果；若主机上游 DNS 本身不可用，单独补 NAT 不会修复 RouterOS 自身 DNS。必须先按现场只读诊断确认公网 IP 连通性和上游 DNS。
- 用户选定的 Dual 仍未实现；Agent 仍 IPv4-only，LAN IPv6 继续 fail-closed。
- 不修改 main、不合并 PR、不发布镜像、不触碰 `/s5m-agent/data`。


### 批次 198 第八轮：在线修复前置条件收紧与最终 Installer CI（2027-01-02）

- `scripts/s5m-agent-routeros-f-wan-nat.rsc` 进一步要求容器当前确实处于 running 状态，避免把在线修复脚本误用于未启动或已移除的容器；仍不执行 start/stop/recreate。
- disabled 属性统一转为字符串后校验，兼容 RouterOS 对布尔字段的 `yes/true` 表示。
- 合同测试增加 running 前置条件断言。
- 提交：`6e8bf99b0dcb179e7c1c8fa7050b0c4e821fb6dd`（运行态保护）；`bcc2f92f20e4fd3332edb6f66a0ff22017649d95`（合同测试）。
- [RouterOS installers push #53174781105](https://github.com/Tony855/S5M-Master/actions/runs/53174781105)：success。
- [RouterOS installers PR #53174771502](https://github.com/Tony855/S5M-Master/actions/runs/53174771502)：success。日志确认 installer contract、WAN 自动识别、IPv4 policy fake-IP 测试全部通过；artifact 已包含在线 NAT 修复脚本。
- 上述为合同/模拟测试通过，不是 RouterOS 现场执行成功；在线 NAT 脚本尚未在设备导入。


### 批次 198 第九轮：修正 RouterOS 7.25.3 Healthy 容器运行态识别（2027-01-02）

- 现场 /container print detail 明确显示 Agent 为 H - HEALTHY，且 healthcheck 输出 API alive / data-plane pending；但在线 NAT 修复脚本只筛选 running，导致把有 healthcheck 的健康容器误判为未运行。
- MikroTik RouterOS 容器状态文档说明 healthcheck 通过时显示 H - HEALTHY；健康检查状态与普通 R - RUNNING 标志是独立标志。在线修复脚本现同时接受唯一 running 或唯一 healthy 状态，不调用 start/stop，不触碰容器生命周期。
- 合同测试同步要求两个状态标志均可识别，并校验拒绝条件提示。
- 现场 NAT 表目前为空，证明 Agent 专属 WAN source NAT 尚未创建；但唯一 WAN 与既有 Agent egress filter 尚未取得现场输出，因此脚本仍保留严格的 WAN、资源归属和 egress 规则检查。
- 本轮只修复 dev 上在线脚本和合同测试；未修改 main、未合并 PR、未发布镜像、未执行实机配置、未触碰容器或 /s5m-agent/data。

## 批次 199 — RouterOS gVisor TUN 运行能力快照一致性与 IPv6 fail-closed（2027-01-02）

### 故障证据与根因
- 现场 Apply 错误：`RouterOS Agent reported TUN support inconsistently`。
- Agent 原先在每次心跳中使用 `/dev/net/tun` + `TUNSETIFF` 临时创建内核 TUN 的结果填充 `tun_supported`；但 RouterOS F 实际运行的是 Mihomo `stack: gvisor`，能力探测与实际运行后端不一致。
- 临时创建/关闭第二个内核 TUN 既不等同于验证 Mihomo 当前托管的 gVisor 接口，也会让心跳能力值与数据面生命周期出现不一致。
- 现场日志已明确出现 `[TUN] Tun adapter listening at: mihomo-tun([198.18.0.1/30],[])`，因此能力快照应基于真实托管接口、UP 状态和预期 IPv4 地址，而不是重复创建临时 TUN。

### 本批实施
1. `agent/routeros_tun_capability.go`
   - 移除用于运行能力上报的临时内核 TUNSETIFF 探测。
   - 统一改为读取 `ip -o link show dev mihomo-tun`，要求接口存在且带 UP 标志；再读取 IPv4 地址，要求精确存在 `198.18.0.1/30`。
   - Agent 运行态上报和 RouterOS 配置规范化共用同一 gVisor 运行态探测，不再混用两种 TUN 语义。
   - IPv6 地址只作为诊断字段采集，不把“接口上有 IPv6 地址”误判为完整 IPv6 代理能力。
2. `agent/mihomo_status.go`
   - RouterOS 能力快照增加 schema v2、`tun_backend=gvisor`、`tun_runtime_state=active|inactive`、`ipv6_supported=false` 和 `ipv6_tun_address_present`。
   - `tun_supported` 仅在真实 gVisor TUN 接口 UP 且地址正确时为 true。
3. `server/internal/agent/runtime_capabilities.go`
   - 对 schema v2 校验平台、后端、状态、布尔字段和 `tun_supported` 一致性。
   - 不再接受 `tun_supported=true` 与 inactive 状态互相矛盾的快照；旧版无 schema 字段的 Agent 仍走原有兼容校验。
   - 对显式请求 IPv6 的 RouterOS Apply YAML fail-closed，不再静默生成 IPv4-only 配置冒充 Dual。
4. `agent/routeros_config.go`
   - Agent 本地再次拒绝 `ipv6: true`、`dns.ipv6: true` 或 `dns.fake-ip-range6`，避免绕过 Master 校验。
5. 新增/更新 Agent 与 Server 回归测试，覆盖接口 UP、地址正确性、TUN 能力状态一致性、旧协议兼容和 IPv6 请求拒绝。

### 本批安全边界
- 这是 Apply 能力快照语义修复，不等于 RouterOS Dual IPv4+IPv6 数据面已完成。
- 当前 RouterOS F 的 network-policy 仍只有 IPv4 PBR/转发/不可达兜底；IPv6 完整路径（LAN IPv6 接入、策略路由、TUN IPv6、forward/filter、WAN/NAT/回程及 anti-bypass）尚未完成。
- 因此本批明确拒绝 IPv6-enabled Apply，不将 IPv6 流量泄漏到 WAN，也不声称支持 Dual。
- 未操作真实 RouterOS；未重启、删除、重建容器/VETH/Bridge；未修改 `/s5m-agent/data`；未部署或发布镜像。

### 验证状态
- 已提交到 `dev`，最新代码提交暂为 `ee5f690fd26f1806c608a4b63fe2fab20af763ad`（后续台账提交将继续推进 HEAD）。
- 本环境尚未运行 Go 格式化、Agent/Server Go tests、Race、Vet 或 RouterOS 实机验收；必须以台账提交后的最新 HEAD 检查 GitHub Actions。
- 待 CI 完成后补充每个 workflow 的可点击链接、job 结果和精确 SHA。CI 通过也不能替代 RouterOS 实机 Dual 数据面验收。

### 下一阶段
- 在本批能力快照稳定后，单独审计并实现 RouterOS IPv6 Dual 数据路径：Agent VETH IPv6 地址/路由、IPv6 policy table 与 unreachable fallback、转发 sysctl、Mihomo TUN IPv6 地址、RouterOS IPv6 filter/NAT/回程，以及 DNS AAAA/fake-IP v6。
- 逐段证明 IPv6 不会绕过代理；未完成端到端路径前保持 IPv6 Apply fail-closed。


## 批次 129 — 节点设备管理批量设置支持代理节点全选（2027-01-02）

### 129.1 需求
- 在“节点设备管理 → 批量设置”中增加代理节点全选能力，避免设备下代理节点较多时逐项勾选。
- 全选范围仅限当前设备来源路由上下文中实际展示的可配置代理：已关联代理保留可取消选择；新候选仅包含启用且模式不是 `direct` / `reject` 的已授权代理。
- 不跨设备选择，不改变代理授权过滤、来源地址分配、预览和事务保存 API。

### 129.2 实施
- 在“设备代理关联与分配”标题行增加“全选代理节点 / 取消全选”切换按钮。
- 全选将尚未勾选的可配置代理加入当前设备草稿；新增项沿用首个启用地址池和 `single` 默认模式，不覆盖已勾选代理已有的单项设置。
- 取消全选仅移除当前可配置列表范围内的草稿，不误删不在当前列表中的草稿。
- 任一全选/取消全选动作推进草稿版本并清除旧预览；仍需重新预览后才能统一保存。
- busy 状态禁用全选按钮；增加移动端换行布局。
- 将新方法和状态显式桥接到根 Vue 模板上下文。

### 129.3 回归
- Admin Agent 单元测试覆盖候选范围、全选、取消全选、全选状态计算及 Vue 根组件桥接。
- Chromium Browser Smoke 覆盖实际点击全选/取消全选，并检查所有代理复选框状态。
- 本批仅修改 `dev`；不修改 `main`，不合并、不部署、不发布镜像或 Release。
- 待最终 dev HEAD 的 Admin JS、样式合同、Branch Validation 和 Chromium 桌面/移动端矩阵全部通过后标记完成。


## 批次 200 — Publish S5M-Agent dev images 默认选择 dev 源分支（2027-01-02）

- .github/workflows/s5m-agent-dev-image.yml 的 workflow_dispatch 新增 source_branch choice 输入，默认值为 dev，当前仅提供 dev 选项。
- 发布前置检查改为验证 inputs.source_branch == dev，不再要求 GitHub 页面顶部 Branch 下拉框必须选中 dev；工作流所有 checkout 仍固定使用 dev，并继续验证构建提交与发布时 dev HEAD 一致。
- scripts/tests/s5m-agent-image-workflow-contract.py 增加触发输入默认值、选项和 fail-closed 分支检查合同，移除旧的“必须从 refs/heads/dev 手动启动”断言。
- GitHub Actions 页面顶部 Branch 下拉框默认值由仓库默认分支控制，不能由 workflow_dispatch YAML 设置；本批提供的源码分支输入默认就是 dev。
- 提交：工作流 769803aa4e2539d8e4fc0f8d2190d9336af3b799；合同测试 dd4bdca619d1550ecb16f297f594fa7756fa932a。
- 仅修改 dev；本轮没有触发镜像构建/推送、没有移动 GHCR 标签、没有发布 Release、没有部署或修改 main。
- 待最新 dev HEAD 的 Agent image workflow contract CI 通过后完成验收。

- CI 首轮发现合同测试仍残留一处旧断言（要求 GITHUB_REF 必须为 refs/heads/dev），导致 Agent job 在 Go 单测通过后于 workflow contract 阶段失败；已修正该断言，改为验证 inputs.source_branch == dev。修复提交：d8ae72b8f423272968ef01b5a5bdda3341befdab。该失败属于测试断言未同步，不是 Agent Go 单元测试失败；最新提交需重新跑 CI 验证。


## 批次 201 — Chromium 验收关闭残留下拉层后再操作代理复选框（2027-01-02）

- 最新 HEAD `f7b148a` 的 Chromium 管理后台验收在设备代理分配页失败：Element Plus 地址池 `.el-select` 下拉浮层仍处于打开状态，覆盖代理复选框，Playwright 点击被下拉项拦截；错误在多个 viewport/theme 组合复现。
- 该失败是浏览器测试交互未清理上一步下拉层，不是业务 API、代理全选逻辑或页面 JS 异常。日志定位到 `scripts/tests/admin-browser-smoke.test.js` 的 busy-state 复选框点击处。
- 在真实点击代理复选框前发送 Escape，关闭可能残留的 Element Plus 下拉浮层，再执行正常 pointer click；不使用 force click，不绕过真实交互命中检测。
- 测试修复提交：`5880560fc86a15e6b9156cca961fe1eaa119aa62`。
- 本轮仅修改 `dev` 的浏览器验收测试和台账；不修改 `main`，不部署、不发布镜像、不执行 RouterOS 设备操作。
- 待最新 HEAD 的 Chromium 全 viewport/theme 矩阵重新通过后，才将批次 129 的浏览器验收标记完成。

## 批次 202 — S5M-Server CI 重复测试执行审计（2027-01-02）

### 审计结论
- 没有发现“同一 Go package 内重复定义同名 Test 函数”的证据；Go 测试编译和执行成功，若同一 package 出现重复顶层函数名会在编译阶段失败。跨 package 同名测试函数本身合法。
- 确认存在重复执行完整 Go 测试套件：`.github/workflows/server-ci.yml` 先调用 `scripts/lib/run-postgres-tests.sh`，该脚本 external-database 分支执行 `go test -p 1 ./...`；随后 workflow 又对同一 PostgreSQL 17 disposable DB 执行 `go test -race -p 1 ./...`。同一套测试断言因此运行两遍，第二遍增加 race instrumentation，但不增加新的测试用例。
- `.github/workflows/main-branch-validation.yml` 的 `master-postgres` job 具有相同的完整测试 + race 测试双跑结构。
- 同一 PR head `0fbd287a9bc099bfe46bb5f8aaa91008b8bd1e22` 同时触发 PR `S5M-Server CI` 和 dev push `Branch Validation`；两者均执行 Master PostgreSQL/race 检查，并重复运行一组相同的 Admin JS contract tests。此为跨 workflow/event 的重复覆盖，增加 CI 时间与 PostgreSQL 负载。
- `Installer Validation` 的 `Validate local PostgreSQL 17 test runner` 也执行 `run-postgres-tests.sh`，但其目的在于验证生产默认的本地临时 PostgreSQL 集群路径，与两个 workflow 的外部 PostgreSQL service 路径不同，暂不判定为无意义重复。
- `workflow-test-dedup.py` 当前输出已列出跨 workflow 重复调用，但它只解析 workflow `run:` 块中的直接命令，不展开 `scripts/lib/run-postgres-tests.sh` 内部的 `go test`；并且 race 与普通测试参数不同，不会被归并为同一测试套件。因此它报告“无 workflow 内重复直接调用”不能证明不存在嵌套脚本或不同参数导致的重复测试。

### 日志与验收
- [S5M-Server CI PR #53238760778](https://github.com/Tony855/S5M-Master/actions/runs/53238760778)：success；Go tests、race、vet、Admin JS contracts、build 均通过。
- [Branch Validation push #53238757178](https://github.com/Tony855/S5M-Master/actions/runs/53238757178)：success；Master PostgreSQL/race、Agent、Admin contracts 均通过。
- [Installer Validation #53238760796](https://github.com/Tony855/S5M-Master/actions/runs/53238760796)：success；本地 PostgreSQL 17 runner 通过。
- [Workflow test de-duplication guard #53238760780](https://github.com/Tony855/S5M-Master/actions/runs/53238760780)：success；日志明确列出跨 workflow 重复的 `go test -race -p 1 ./...` 及 Admin contract tests。
- PostgreSQL 日志中出现的 serialization errors、故意注入的 rollback/migration failures、缺失表错误来自回归测试中的并发/故障注入场景；本次 workflow 最终成功，不能据这些预期日志判定 CI 失败。

### 建议后续优化（本批只记录审计，不改测试覆盖）
- 在 `run-postgres-tests.sh` 增加受控的 race 模式开关，让外部 PostgreSQL 测试 runner 在同一次完整执行中启用 `-race`；随后从 `server-ci.yml` 和 `main-branch-validation.yml` 删除紧随其后的第二次完整 `go test -race`。保留 Installer Validation 的本地 PostgreSQL 默认路径验收。
- 评估 PR 与 dev push 两个 workflow 的触发边界，避免同一 head SHA 在两个事件中重复跑完整 Master/Admin 套件，同时保留 PR 合并前与 main 合并后的必要验证。
- 扩展 `workflow-test-dedup.py`：识别 `run-postgres-tests.sh` 的嵌套 Go 测试执行，并将普通/race 模式按 package target 归并，输出测试套件重复执行审计结果。
- 本批未删除或改写任何 S5M-Server 测试函数；未修改 `main`、未合并 PR、未发布镜像或部署。

### Chromium 验收重复失败的后续修正
- 最新 Chromium 日志仍显示上一页 Element Plus 地址池下拉浮层在页面导航后残留，`Escape` 未关闭浮层并持续拦截代理复选框点击（`admin-browser-smoke.test.js:493`）。
- 测试改为点击页面标题区域执行真实 outside click，并等待所有 `.el-select-dropdown` 浮层确认隐藏后，再执行真实复选框点击；不使用 force click。
- 测试修复提交：`676e34bcd050248ce6d1384fa4bc6073f29fc030`。需在最新 HEAD 的 Chromium matrix 重新通过后才能完成批次 129。

## 批次 203 — Branch Validation 与 S5M-Server CI 重复测试统一优化（2027-01-02）

### 扩展审计结论
- Go 测试函数声明与 workflow 重复执行是两类问题：Go 同一 package 内重复声明同名顶层测试函数会在编译阶段失败；本轮去重审计器新增对 `agent/**/_test.go`、`server/**/_test.go` 的 package + 函数名静态扫描，跨 package 的同名函数不误报。
- `Branch Validation` 的 Agent job 原先先执行 `go test ./...`，再执行 `go test -race ./...`；两次调用覆盖相同 Agent 测试函数，Race 只是第二次执行的检测模式，不增加独立测试用例。
- `Branch Validation` 和 `S5M-Server CI` 的 Server job 原先都先通过 `run-postgres-tests.sh` 执行完整 `go test ./...`，再执行完整 `go test -race -p 1 ./...`，对同一 disposable PostgreSQL 17 数据库重复运行相同 Server 测试。
- 两个 workflow 还有相同的 Admin JS contract 子集。PR 源分支为 `dev` 时，dev push 的 Branch Validation 已经针对该 commit 运行 Server/Admin 检查；PR workflow 再运行一遍没有新增覆盖。
- Installer Validation 的本地 PostgreSQL 17 临时集群测试仍然保留：它验证 runner 的生产默认本地集群创建、启动、清理路径，与外部 PostgreSQL service 模式不同，不作为重复项删除。

### 本批统一优化
1. `scripts/lib/run-postgres-tests.sh`
   - 新增严格的 `S5M_TEST_RACE=0|1` 开关，默认 0，不改变安装器生产默认测试路径。
   - 外部 disposable PostgreSQL 模式在 `S5M_TEST_RACE=1` 时必须显式设置 `CGO_ENABLED=1`，并在同一次完整测试执行中追加 `-race`；非法值和缺少 CGO 时 fail-closed。
   - 本地 PostgreSQL 临时集群路径保持默认非 Race，Installer Validation 不受影响。
2. `.github/workflows/server-ci.yml` 与 `.github/workflows/main-branch-validation.yml`
   - 两个外部 PostgreSQL 17 job 均设置 Race 模式，由共享 runner 一次执行完整测试。
   - 删除随后重复执行的第二次完整 `go test -race` 步骤，保留 govulncheck、vet、build、数据库安全预检及 Admin 合同测试。
   - `S5M-Server CI` 的 Server job 对 PR head branch 为 `dev` 时跳过；该精确 dev commit 已由 Branch Validation push gate 验证，避免同一 commit 的 Server/Admin 整套重复执行。其他来源分支的 PR 检查不受影响。
3. `Branch Validation` Agent job
   - 将普通 Agent 单测与 Race 单测合并为一次 `CGO_ENABLED=1 go test -race ./...`，保留完整测试与 Race 覆盖，避免同一 Agent 测试函数执行两遍。
   - Agent image contract 和 build 仍独立运行。
4. `scripts/tests/postgres-test-runner-guard.py`
   - 新增 Race 模式成功、CGO 前置条件、非法开关值测试；测试环境显式默认 Race=0。
5. `scripts/tests/workflow-test-dedup.py`
   - 新增 Agent/Server Go 测试函数同 package 重复声明扫描。
   - 展开共享 PostgreSQL runner 的完整 Server suite 调用。
   - 普通与 Race Go test 按 package target 归并，避免参数差异掩盖重复执行。
   - 保留跨 workflow 重叠清单供 event/path 语义审查；同 workflow 内重复直接/嵌套执行会失败。
   - Workflow de-dup guard 的 path filter 同步包含共享 PostgreSQL runner。

### 提交
- Runner Race 开关：`638679b70d53483a96ab83b5d898146cf992b761`
- S5M-Server CI 合并执行：`f43dd529cd3c3b1a394b0c6c483006e9772dfacb`
- Branch Validation Server 合并执行：`ab36a7ceb9ddc210c1d66b51486936884f6a6b21`
- Agent 普通/Race 合并执行：`2f95a7f17e6a362a320a47abea9a19d03f063d64`
- PostgreSQL runner Race 合同测试：`5d03a100b12a5dc6e97ebce51879d9096356b29a`、`2c24b345c8ee43b88eeb195c7a5ff7f2bddc85db`
- Workflow 去重审计器：`7103d486fa3c4f855ba92fda3f5a31bdc4cb6b35`
- Workflow 去重 guard 触发路径：`3713e6d04cce2dce0ce203984c9590427a4bb7a0`

### 验证状态与边界
- 所有变更只提交到 `dev`；当前需要以最新 dev HEAD 的 GitHub Actions 结果验收，不能把源码修改视为 CI 已通过。
- 必须重点检查 Workflow test de-duplication guard、Branch Validation、S5M-Server CI（dev 源分支 PR 预期 Server job skipped）、Installer Validation 本地 PostgreSQL runner。
- CI 验收前不删除任何测试函数，不降低 Race、PostgreSQL、Installer、Admin 或 Agent 覆盖。
- 未修改 `main`、未合并 PR、未发布镜像或 Release、未移动 GHCR 标签、未部署或操作真实 RouterOS。


### 批次 203 验证迭代补记
- 去重审计器首轮 CI 自测发现归一化遗漏：`-p 1` 是 Go 测试并发参数，不应被视为测试选择条件；首轮 guard 因自测预期不一致失败（不是仓库测试函数重复，也不是 Go 测试失败）。
- 已修正 canonicalizer：`-race`、`-p N`、`-count N` 不改变测试套件身份；`-run`、`-bench` 等会改变执行范围的参数仍保留，避免把基准测试误判为完整单测重复。
- 新增 Agent 单测/Race 合并后，Branch Validation 仅保留一次 `go test -race ./...`；Server 两个 workflow 的完整 PostgreSQL 测试均通过 runner 的单次 Race 执行。
- 后续提交：去重归一化修复 `e3020fef2b05244d2857357cb02be62dce777137`；Server CI 单次 Race 步骤命名 `7ecfe4e1f87a41a9901962309f8780aba6f5f1a9`；Branch Validation 单次 Race 步骤命名 `6b89602cfa60930d1046a5cd9d988bdf709aaf53`。
- 以上提交之后再次更新本台账，CI 必须以最终 HEAD 为准。首轮失败 run 不代表最终修复失败，也不能计为通过。


### 跨工作流同 SHA 去重补充
- 扩展 guard 的跨 workflow inventory 后发现：`s5m-agent-image.yml` 的 PR validate job 也会对 Agent 执行普通 `go test ./...`，与 `dev` push 的 Branch Validation Agent Race suite 覆盖同一测试函数。
- 已对 `s5m-agent-image.yml` 的 Agent Go tests step 增加条件：PR 源分支为 `dev` 时跳过普通单测（该 commit 已由 Branch Validation 的 Race suite 验证）；仍保留 Agent `go vet`、初始化安全测试、部署/Host Isolation contracts 及镜像构建验证。其他来源分支 PR 和手动 workflow_dispatch 不受影响。
- 提交：`fce17fc582def42caa549c5448606b4f2dfe87b1`。
- 跨 workflow 仍存在但属于不同生命周期目的的测试执行：手动 dev image workflow 的发布前 Agent/Server capability 验证、S5M-Server source tag release 的完整 Server suite，以及 Installer Validation 的本地 PostgreSQL 17 runner。它们不是同一事件下同一 SHA 的重复 CI gate，故保留。


## 批次 204 — Admin Browser Acceptance 视口/主题组合受控并行（2027-01-02）

### 需求与范围
- 将 `scripts/tests/admin-browser-smoke.test.js` 中 7 个视口 × 4 个主题的串行外层遍历改为受控并行。
- 仅调整组合调度方式；不删减视口、主题、6 个管理页面、交互步骤、REST/WebSocket 检查、布局断言、页面错误检查或截图。
- 最大并发数固定为 3，避免一次启动 28 个 Chromium Context 造成 Runner CPU/内存争用。

### 实施
- 预先生成完整 28 组 viewport/theme 组合，由 3 个 worker 从共享队列领取任务。
- 每组继续创建独立 Browser Context 和 Page；原有 API/WebSocket mock、页面导航、全部业务断言和逐页全屏截图保持原样。
- 现有截图文件名包含 viewport/theme/page，组合唯一，并行执行不会互相覆盖。
- 失败诊断文件也按 viewport/theme 命名；启动阶段失败时停止继续分派新组合，已开始的组合完成清理。
- 汇总性能指标按原视口与主题顺序排序，避免并行完成顺序导致报告不稳定；性能报告增加实际并发数。
- 不修改 workflow、应用代码、测试范围或生产配置。

### 提交与验收
- 浏览器测试并行化提交：`3b7b514b6a467e5097304fd00964d224c93e5983`。
- 本台账更新后，以最新 dev HEAD 触发/检查 GitHub Actions；必须确认 Admin Browser Acceptance 及相关脚本合同/测试通过，并记录实际耗时。
- 代码提交不等于 CI 已通过；在 CI 完成前不宣称并行化已验收。
- 仅修改 `dev`；未修改 `main`，未合并 PR，未发布镜像或 Release，未部署，未操作真实 RouterOS。


### 批次 204 浏览器验收失败根因与交互顺序修正
- 并行版本在最新 PR CI 中复现代理复选框点击失败；Job 日志确认 Playwright 的点击中心被同一行已挂载的 Element Plus 地址池选择器文本拦截，触发 30 秒点击超时。该故障在串行版本已存在，并非 Worker 并发竞争。
- 测试此前先“全选”代理，随后尝试在仍选中的行上点击复选框；已选行会挂载每代理地址池/模式选择器，形成点击目标遮挡。
- 调整测试步骤：先验证全选、取消全选、再次全选及保存按钮禁用样式；随后再次取消全选，断言所有代理行均未选中，再执行真实指针路径的单项复选框点击与预览忙碌态验证。未使用 force click、未跳过交互、未减少覆盖范围。
- 修正提交：`be1abaf46b78be4b86fd5944cbcbb2d028d90d50`（台账记录提交：本次后续提交）。
- 最新并行 CI 已覆盖 28 组组合，但失败；修正后必须重新验证全部 28 组、168 个页面状态，再记录并行实际耗时。


## 2027-01-02 RouterOS Agent dev 镜像容器级重建与卸载停止状态修复

- 在 `dev` 分支新增 `scripts/routeros-agent-rebuild-dev.rsc`：只重建现有 `s5m-agent` 容器和其唯一、经路径前缀校验的镜像 root-dir；固定重新拉取 `ghcr.io/tony855/s5m-agent-routeros:dev`。
- 重建前验证容器镜像、VETH、Bridge、Bridge Port、挂载列表、`/data` 挂载源及容器 root-dir；无法证明归属时 fail-closed。
- 停止阶段使用 RouterOS lifecycle flags 轮询，必须观察到唯一容器进入 `stopped` 才执行删除；镜像拉取、提取和启动后健康检查均有超时与失败保护。
- 保留 `/s5m-agent/data`（含 `machine-id`、`agent.json`、`cache.db` 等），保留挂载列表、VETH、Bridge、PBR、NAT、DHCP 和防火墙；脚本不执行完整卸载、不修改路由或物理端口。
- 修复 `scripts/routeros-agent-uninstall.rsc`：不再以 `/container/find ... running=yes` 的空结果推断容器已停止；改为 `/container/print count-only` 检查 running/stopped，并在最多 60 秒内等待正向 stopped 确认，失败时拒绝后续删除。
- 新增 `scripts/tests/routeros-agent-rebuild-dev-contract.py`，并接入 `.github/workflows/s5m-routeros-installer.yml` 的触发路径、契约测试和下载构件。
- 验证：RouterOS Installer workflow run [53249483734](https://github.com/Tony855/S5M-Master/actions/runs/53249483734) 在 commit `552758aa1ef3c2b3554b7b8763edad2cda5e8157` 上成功；验证步骤及构件打包步骤均通过。下载构件 `s5m-agent-routeros-installers` 已生成。
- 限制：CI 是静态契约与打包验证，不代表真实 RouterOS 设备上已完成镜像拉取、容器启动或 LAN 流量回归；尚未在设备执行重建。


## 2027-01-02 RouterOS 完整卸载脚本停止收敛与存储删除安全修复

- 审查发现卸载脚本原有停止流程在发出 stop 后仍沿用初始容器 item ID；容器状态转换期间 RouterOS 动态 item ID 可能变化，且 stop 命令自身报错会直接中断，缺少基于最新容器记录的二次确认。
- 修复 `scripts/routeros-agent-uninstall.rsc`：
  - stop 请求通过受控错误处理执行；无论 stop 请求是否返回错误，都必须继续以真实 lifecycle flag 判定，绝不把 running 查询为空当作 stopped。
  - 每次轮询重新按唯一容器名查找记录，校验 root-dir 未变化；最多 60 秒等待唯一 stopped 且 running=0。
  - 删除前再次重新查找容器 ID，并立即复核 stopped/running 状态；状态转移、记录丢失或多记录均 fail-closed。
  - 对容器 root-dir 的唯一目录后缀增加字符白名单校验，阻止路径分隔符或异常路径进入镜像存储删除流程。
  - 只有容器记录删除成功后，才删除精确匹配的镜像 root-dir；不对持久化 `/s5m-agent/data` 执行文件删除。
- 扩展 `scripts/tests/routeros-agent-rebuild-dev-contract.py`，覆盖重新查找 ID、停止命令错误后的状态核实、删除前状态复核、root-dir 后缀约束和持久化数据保护。
- `.github/workflows/s5m-routeros-installer.yml` 已包含卸载脚本和该合同测试的 push/PR 路径及验证步骤，本批无需重复添加 workflow 条目。
- 提交：卸载脚本 `978ca4fdc0fc145cc9fe1ebc38d3e49fe6642262`；合同测试 `314580c3ccbc384a9120cf1dc66b26b5f0edb77f`。
- 仅修改 `dev`；未修改 `main`，未合并 PR，未发布镜像，未部署，未操作真实 RouterOS 设备。CI 结果待最新 dev HEAD 验证。

## 批次 205 — RouterOS Agent 显式 IPv4-only 安装模式（2027-01-02）

### 需求与设计
- 上游路由器 `192.168.100.1` 当前未提供 IPv6，RouterOS 7.25.3 没有 active IPv6 main-table 默认路由；标准 dev 安装脚本按既有安全要求拒绝双栈安装。
- 用户明确接受增加 IPv4-only 安装模式。
- 保留 `scripts/install-s5m-agent-routeros-dev.rsc` 为默认双栈安装入口，不降低或绕过 IPv6 默认路由检查。
- 新增独立显式入口 `scripts/install-s5m-agent-routeros-dev-ipv4.rsc`，避免用变量误设或默认值悄悄改变标准安装行为。

### 实施
- IPv4-only 脚本只配置 IPv4 VETH 地址/网关、IPv4 WAN 自动检测、IPv4 Agent egress/source NAT、IPv4 LAN anti-bypass、IPv4 PBR 主路由与 blackhole、IPv4 DHCP/DNS。
- 不创建 IPv6 地址、VETH gateway6、RA/RDNSS、IPv6 PBR、IPv6 firewall/NAT 或 IPv6 默认路由；不会伪造 IPv6 WAN。
- 明确输出 `Network mode: IPv4-only`，并说明没有配置 IPv6 LAN 地址、网关、DNS 广告、PBR 或 NAT。
- 保留原有容器镜像、架构检查、DNS preflight、数据挂载、持久化目录、安装锁、镜像拉取、healthcheck 和 IPv4 PBR convergence 流程。
- IPv4-only 和双栈脚本共享相同的 RouterOS 资源名称；现有 VETH 地址必须与所选模式一致，不匹配时 fail-closed。切换模式前应完整卸载后再安装，避免混合配置。
- 扩展 `scripts/tests/s5m-agent-routeros-dev-installer-contract.py`，分别验证双栈入口仍保留 IPv6 默认路由保护，以及 IPv4-only 入口不含 IPv6 配置命令/gateway6、只保留 IPv4 网络路径，并检查 RouterOS 花括号平衡。
- `.github/workflows/s5m-routeros-installer.yml` 的 push/PR path filters 和 artifact packaging 已纳入新脚本；原有 Installer Validation job 执行扩展后的合同测试。

### 提交
- 新增 IPv4-only 安装脚本：`4d943549262f64a793857c5662e75666d0a7d6f4`（后续清理未使用 IPv6 prefix 变量：`35947188706907914ccdfe0162c008942da3f7d6`）。
- 扩展安装合同测试：`c313602ecab08113c683aae773702ec215c979d3`；转义字符解析修正：`e6f55ab1a9e8e1d434fd5289133c091d91febbc8`。
- CI workflow 触发路径与 artifact packaging：`ce0ae390ec3bdbfa7ca689d85444a3bc56392cb5`。
- 所有变更只在 `dev`；未修改 `main`，未合并 PR，未发布镜像/Release，未部署，未操作真实 RouterOS。
- 静态审查确认 IPv4-only 脚本无 `/ipv6/` 命令、无 `gateway6=`，RouterOS 花括号计数平衡；这不是 RouterOS 真实导入或联网验证。待 Installer Validation 和 Branch Validation 对最终 dev HEAD 完成后再验收。

## 2027-01-02 RouterOS IPv4-only cold-start and PBR convergence repair

**Evidence and root causes**
- RouterOS logs show Mihomo successfully created `mihomo-tun` on the first start, but after a container re-pull the interface was absent while `mihomo/run` was still waiting for `--validate-data-plane-before-service`. That guard called the live-TUN probe before starting the only process capable of creating the interface: a deterministic cold-start deadlock.
- Runtime YAML normalization also used the live interface probe as a creation-capability check. This conflated permission/device availability with runtime readiness and could reject config work while Mihomo was intentionally stopped.
- The IPv4-only installer refreshed the owned active-route ID list but read `existingPbrAgentRouteId`, a stale identifier, before checking that exactly one active route existed. RouterOS therefore raised `no such item` at the final PBR convergence stage despite a healthy container.
- Device evidence confirms RouterOS 7.25.3 x86_64, `device-mode=advanced`, container enabled, VETH `192.168.16.254/24`, and healthy container. No RouterOS permissions or real-device network configuration are changed by this repair.

**Implementation**
1. Separate TUN creation capability (`/dev/net/tun` character device plus effective `CAP_NET_ADMIN`) from live managed-TUN readiness (interface UP and `198.18.0.1/30`).
2. Startup authorization checks only the durable lifecycle state and revocation Fence. The supervised Mihomo process can therefore start and create its own TUN.
3. Runtime readiness still requires the live managed TUN. The watchdog grants a bounded 45-second first-start grace, resets that grace when Mihomo is stopped/restarted, and immediately fails closed if a previously-ready TUN disappears. Activation readiness also verifies the live TUN after Mihomo API/rule readiness.
4. The IPv4-only installer re-resolves the active route from the exact S5M ownership comment on every poll and reads `immediate-gw` only when exactly one active route exists. Zero/multiple routes remain fail-closed and continue waiting for convergence.
5. Preserve IPv4-only behavior, IPv6-disabled behavior when the upstream has no IPv6, existing PBR blackhole, Agent control-plane availability, and `/s5m-agent/data`. No deployment, image publication, branch merge, or RouterOS device mutation is part of this batch.

**Required verification**
- Go unit tests for creation-capability vs live-readiness separation, cold-start authorization, bounded startup grace, and immediate failure after loss of a previously-ready TUN.
- RouterOS installer static/syntax validation, including zero/one/multiple active PBR route cases and proof the stale route ID is not used in the convergence loop.
- RouterOS AMD64 image build and runtime startup smoke tests; full required PR workflow set must pass on the exact final `dev` HEAD.
- Real RouterOS packet-path acceptance remains external and is not inferred from CI or the container health flag.


## 批次 206 — Mihomo 延迟测量与进程查找优化（2027-01-02）

### 审计结论
- S5M Linux Agent、Master 基础模板使用 tun.stack: system；RouterOS Agent 运行时由能力投影强制使用 tun.stack: gvisor。本批不改变 TUN backend，避免破坏 RouterOS 专用 TUN/IPv6/PBR 数据面。
- S5M 自动生成的规则不依赖进程匹配；管理员自定义规则可能使用 PROCESS-NAME、PROCESS-PATH、对应正则规则或远程 classical rule-provider，因此不能无条件关闭进程识别。
- 不增加全局 GEOSITE,CN,DIRECT / GEOIP,CN,DIRECT 规则，不扩大 Fake-IP filter；这些会改变设备代理模式和自定义分流语义。
- unified-delay: true 统一测速显示口径，但不代表真实转发时延下降。

### 实施
- Master baseTemplate、默认 Mihomo 模板、Linux Agent 默认配置、RouterOS Agent 默认配置和 Agent 测试 fixture 统一增加 unified-delay: true，默认 find-process-mode: off。
- Agent 配置归一化检测顶层进程规则：无进程匹配规则时关闭进程查找；发现 PROCESS-NAME、PROCESS-PATH、PROCESS-NAME-REGEX 或 PROCESS-PATH-REGEX 时强制 strict。
- 远程或内联 behavior: classical rule-provider 保守保留 strict，避免远程规则内容未下载时漏检进程规则；无进程规则时保留显式 always。
- 新增覆盖无进程规则、四种进程规则、remote/inline classical provider、显式 always 和 unified-delay 的归一化测试。
- 更新本文档化说明；没有改动 DNS 上游、DNS 分流、Fake-IP、代理组、来源 IP/CIDR 分配和路由模式。

### 提交与验证
- 核心配置/归一化/测试提交：60e0f067c1b414ce37fd5e902dae51ba91465a40、793940c0c993365006cc86c4db9bbf22194d3735、f1942a8201718da971d3997e6bead4cb5ec716d0、d69dbe181e637ae89d3dd0cfa440232c5d6f4ed8。
- 配置默认值、测试 fixture 与说明提交：2209b428efc89dc11aa801eacfce65ac37770cab、924ead25b37218ff52247650582312698cf5f46b、4fb4c583c379f564993feeafca926a71954b3120、f300aa8c56ab9070c52d77d9304d492bd7a805ab、a946a5469d2aa944d00ea3e42887d6d869155a83。
- dev HEAD：d69dbe181e637ae89d3dd0cfa440232c5d6f4ed8。Agent unit/race/build、Mihomo DNS Core integration、Admin Browser Acceptance、Agent runtime validation、RouterOS installer validation、Agent image build、文档验证及 workflow 去重检查已通过；Master PostgreSQL 17 race/vet/build、Installer 的 PostgreSQL runner、Server multi-architecture build 仍在运行。
- CI runs: Branch Validation https://github.com/Tony855/S5M-Master/actions/runs/53277725033 ; Mihomo DNS Core https://github.com/Tony855/S5M-Master/actions/runs/53277729911 ; Admin Browser Acceptance https://github.com/Tony855/S5M-Master/actions/runs/53277729895 ; Installer Validation https://github.com/Tony855/S5M-Master/actions/runs/53277729884 ; Server multi-architecture https://github.com/Tony855/S5M-Master/actions/runs/53277729943 ; Agent image validation https://github.com/Tony855/S5M-Master/actions/runs/53277729963。
- 仅修改 dev；未修改 main，PR #727 保持 Draft，未合并、未发布镜像/Release、未部署或修改真实设备。真实网络延迟改善尚未验证，下一阶段需在 Agent 运行环境分别对照 DNS DIRECT/PROXY 并记录实际请求延迟、P50/P95 与 CPU。


## 批次 207 — 普通 DNS 设置测试契约修正（2027-01-02）

### CI 失败定位
- 最新 Branch Validation run `53278013776` 中，Agent unit/race/build 与 Admin JavaScript syntax/contract tests 通过；Master PostgreSQL 17 job 失败。
- 失败不是 PostgreSQL rollback 注入矩阵本身：日志中确认的两个 Go 测试失败均为 DNS 测试契约与当前实现不一致。
- `TestMasterDNSSettingsAPIValidatesAndReturnsEffectiveDefaults` 仍将普通 IP DNS 上游视为非法，但当前 Master DNS 功能已支持普通明文 IP；日志实际返回 HTTP 200 并保存设置。
- `TestParseDefaultNameserverResolversRejectsPlaintextHostnamesAndUnsafeValues` 将 `223.5.5.5#PROXY` 错误列为非法值，而同文件另一测试明确要求保留 `#DIRECT` / `#PROXY` 显式出口策略。

### 修正
- API 测试改为拒绝普通 DNS hostname，接受并验证普通 IP `223.5.5.5` 被保存；后续仍验证 DoH/DoT 配置标准化。
- Parser 测试保留显式 `#PROXY` 合法语义，将非法 selector 覆盖改为 `#GLOBAL`，并增加带 selector 的 hostname 非法用例。
- 提交：`f1b00fd92d8e696ade5f097f5921543a489c29a5`、`9cb007b3c495a016e8ca0466bc32dedca8d952ab`。

### 验收边界
- 两项修正只改 dev 分支测试，不改变 DNS 运行时逻辑或生产 Agent 配置。
- 最新 dev HEAD 为 `9cb007b3c495a016e8ca0466bc32dedca8d952ab`；本台账提交后重新检查完整 Branch Validation、Mihomo DNS Core、Admin Browser Acceptance、Installer、Server multi-architecture、Agent image 与 RouterOS installer workflows。
- 在最新 HEAD 的 Master PostgreSQL 17 race/vet/build 完整通过前，不宣称批次 206/207 完整验收；真实 Agent DNS A/B 尚未开始。
- 仅修改 dev；未修改 main，PR #727 未合并，未发布镜像/Release，未部署或更改真实 Agent DNS。


## 批次 208 — Agent 普通 DNS DIRECT/PROXY 隔离 A/B 实测工具（2027-01-02）

### 前置门禁
- \`dev\` HEAD \`e41e1f2918e498b5dc415f6ee42c57d3fa042a8a\` 的 Branch Validation、Installer Validation、Admin Browser Acceptance、Mihomo DNS Core integration、RouterOS installer、Workflow 去重与 Documentation validation 全部 success。
- Branch Validation jobs 已逐项确认：Agent unit/race/build、Admin JS contract、Master PostgreSQL 17 race/vet/build 均成功；Installer 的 Agent runtime、PostgreSQL 17 runner、native Server installer 均成功。
- CI runs：Branch Validation [53278548461](https://github.com/Tony855/S5M-Master/actions/runs/53278548461)；Installer [53278552971](https://github.com/Tony855/S5M-Master/actions/runs/53278552971)；Admin Browser [53278552773](https://github.com/Tony855/S5M-Master/actions/runs/53278552773)；Mihomo DNS Core [53278552731](https://github.com/Tony855/S5M-Master/actions/runs/53278552731)；RouterOS installer [53278552738](https://github.com/Tony855/S5M-Master/actions/runs/53278552738)；Workflow de-dup [53278552810](https://github.com/Tony855/S5M-Master/actions/runs/53278552810)；Documentation [53278552800](https://github.com/Tony855/S5M-Master/actions/runs/53278552800)。

### 实施
- 新增 \`scripts/tests/agent-mihomo-dns-ab.py\`，用于真实 Agent 容器内运行独立 Mihomo 临时实例，对同一个普通 DNS IP 分别执行 \`#DIRECT\` 与 \`#PROXY\` 对照。
- 从当前运行配置和 Mihomo 本地 API 读取实际 \`PROXY\` 选择；如 API 不可访问，允许用户显式传入叶子代理节点名，避免 A/B 使用不同节点。
- 两个测试实例都关闭 TUN、仅绑定 loopback，临时设置 \`redir-host\` DNS、移除 DNS policy/fallback 干扰，并以 \`MATCH,PROXY\` 保持 HTTPS 请求使用相同代理节点。
- 每种模式采集 DNS query P50/P95/mean、失败数；通过本地 HTTP mixed-port 执行 HTTPS 请求，采集请求 P50/P95/失败数；同时采集测试 Mihomo 进程 CPU 时间与单核利用率估算。
- 测试配置、API secret、日志均在私有 \`/tmp\` 临时目录；结束时只终止测试实例并清理临时目录。不会写入 \`/data/config.yaml\`、不会调用生产实例热加载 API、不会停止或重启生产 Mihomo、不会改写 \`/data/cache.db\`。
- 增加 Mihomo DNS Core workflow path filter 和 \`python3 -m py_compile\` 检查，确保该运行时工具至少通过语法门禁。
- 运行依赖：Agent 容器需有 Python 3、PyYAML、curl；\`dig\` 已由镜像 \`bind-tools\` 提供。若缺少，可在容器临时安装 \`apk add --no-cache python3 py3-yaml curl\`；这只安装容器运行时工具，不改变持久化 \`/data\` 配置。

### 边界与验收
- 脚本只是实测工具，当前尚未在真实 Agent 运行；CI 语法检查通过也不等于 DNS A/B 结果已取得。
- 默认解析器为 \`223.5.5.5\`，默认 HTTPS 测试 URL 为 Cloudflare trace；可通过参数覆盖。A/B 结果必须结合失败率、实际出口和当前代理节点状态解读，不能只看平均延迟。
- 若当前 Mihomo API、\`PROXY\` group、缓存 proxy-provider 文件或代理节点选择无法确认，脚本 fail-closed，不擅自选择不同节点或修改生产配置。
- 仅修改 \`dev\`；未修改 \`main\`，未合并 PR #727，未发布镜像/Release，未部署，未操作真实 Agent/RouterOS。


## 批次 209 — 所有 Mihomo DNS 上游强制 DIRECT（2027-01-02）

### 实测依据与根因
- 真实 RouterOS Agent 容器隔离 A/B 使用同一代理节点 `Sing-box-IPv6-21080`：DNS DIRECT 30/30 成功（P50 70 ms、P95 90 ms、平均 75.67 ms）；DNS PROXY 0/30，全部 SERVFAIL。
- 两组 HTTPS 请求均 10/10 成功（DIRECT DNS P50 274.40 ms；PROXY DNS P50 285.27 ms），说明代理节点 HTTPS 通路可用，但不能证明代理 DNS UDP/TCP 转发可用。
- 原 `mihomodns.ApplyWithBootstrap` 对明文 IP 默认加 `#DIRECT`，对 DoH/DoT/DoQ 默认加 `#PROXY`，并保留管理员显式 `#PROXY`；nameserver-policy 也沿用该策略。因此加密 DNS 仍可能进入代理隧道，与本次“DNS 全部不走代理”的要求冲突。

### 实施
- 所有普通 DNS nameserver 与 nameserver-policy 统一覆盖为 `#DIRECT`，不论原上游是明文 IP/UDP/TCP 还是 DoH/DoT/DoQ；历史显式 `#PROXY` 也会被覆盖为 `#DIRECT`。
- `default-nameserver` 与 `proxy-server-nameserver` 的 Bootstrap 上游也显式固定 `#DIRECT`，避免依赖隐式出口默认值。
- 保留 `rcode://refused` 的显式拒绝哨兵、SmartDNS 退役监听清理、v2net 控制面规则、Fake-IP 策略、代理组和其他路由规则；不新增 GEOSITE/GEOIP 规则。
- 即使当前节点没有可用 PROXY 组，已配置 DNS 上游仍保持 DIRECT，不再因“无代理”而拒绝普通 DNS。空上游仍 fail-closed。
- 更新 Mihomo DNS 单测：明文/加密上游、逐域 nameserver-policy、旧显式 PROXY selector、无 PROXY 组和 Bootstrap resolvers 全部要求 DIRECT；解析器输入仍可接受 selector，实际输出层统一覆盖为 DIRECT。

### 变更文件与提交
- `server/internal/mihomodns/dns.go`：`18856306493f307c27623ed29ae370237715884a`。
- `server/internal/mihomodns/dns_test.go`：`1162e5fb9c49cd12fa7aa8072f17c29bc7fdd159`、`2944627c3d4107f2d2d91aa62b9c56a5cb620bc7`、`7fc2de6f1eebc2fde355daffe1908f3b47d95e7d`。
- 本批台账随本次提交更新；最终以最新 dev HEAD 的完整 PR CI 为验收依据。

### 安全边界与验收
- 仅修改 `Tony855/S5M-Master` 的 `dev`；不改 `main`，不合并 PR #727，不发布镜像，不部署，不热加载或修改 RouterOS Agent 的生产 `/data/config.yaml`。
- A/B 结果是本次真实 Agent DNS 出口证据；代码改动仍须通过 Master Go tests/Race/vet/build、Mihomo DNS Core、Installer、Agent runtime、RouterOS installer、Browser、multi-arch、workflow/documentation 等完整 CI。
- 生产 Agent 当前配置尚未因本次代码提交而改变；需后续经 dev 镜像构建/部署流程及用户明确授权后才会生效。


## 批次 210 — Mihomo 明文 DNS 与统一代理出口开关（2027-01-02）

### 需求与行为定义
- 客户端解析方式固定为 Mihomo DNS；不提供关闭 Mihomo DNS 的第二解析模式。
- 普通 DNS 上游与 Bootstrap DNS 全部使用明文 IP/UDP/TCP，不生成 DoH、DoT、DoQ。
- 管理后台增加统一的“DNS 上游通过代理发送”开关，默认关闭（DIRECT）。
- 开关控制普通 `dns.nameserver` 和全部 `dns.nameserver-policy`；关闭时统一 `#DIRECT`，开启时统一 `#PROXY`。
- Bootstrap `default-nameserver` / `proxy-server-nameserver` 始终明文直连，避免代理节点域名解析形成启动依赖循环。
- 开启代理 DNS 但 Agent 没有可用 PROXY 出口时，Agent 候选 fail-closed 为 `rcode://refused`，不允许静默泄漏到 DIRECT。

### 实施
- `server/internal/mihomodns/dns.go`：默认普通/Bootstrap 上游改为明文 IP；解析器仅接受字面 IP、`udp://`、`tcp://`；拒绝 DoH/DoT/DoQ、hostname 和逐条出口 selector。新增 `ApplyWithDNSSettingsMode`，统一应用 DNS 代理开关；保留原 `ApplyWithDNSSettings` 为默认 DIRECT 的兼容入口。
- `server/internal/app/handlers_settings.go`：设置 API 默认返回 `mihomo_dns_proxy_enabled=false`，并验证开关只接受 `true/false`。
- `server/internal/app/configgen.go` 与 `configgen_candidate.go`：读取同一设置并应用到普通 DNS 和策略 DNS；候选配置继续强制启用 Mihomo DNS。
- `server/internal/app/template.go`：默认 Mihomo 模板 Bootstrap DNS 改为明文 IP，移除 DoH nameserver-policy。
- `server/web/admin-templates.js`、`server/web/index.html`：增加“走代理/直连”开关、默认值读取和保存；更新普通 DNS 与 Bootstrap 输入提示。
- 更新 Mihomo DNS 单元测试、Master DNS API 测试、配置生成测试、Mihomo Core 集成测试、模板安全测试及后台 JS/HTML 契约测试。真实 TUN DNS-hijack 集成路径改用明文 UDP DNS 上游。

### 相关提交
- 核心解析/策略：`96627dc521842811095109f5321b2473b4b8ec3f`、`a559c034401115319112ed7465917f9925487ff5`、`4b15a101b6cc42829cf3ef784dc9bf16b4bab634`。
- 设置与下发：`a67f37aff5133407c8fcb00034d2b5161b8184d4`、`cc637d2e95e4b1972a630c2231d4b74a90099061`、`357f40cfd597bf228fd957054184feb8b7f3091f`。
- 模板与后台：`c2fae67b08af68470e2245630b41367341669441`、`0e60a70529c8b742f1fb28e68c5f5974a8005974`、`f05d0a2e04195625a045c3562f84134d58fa7955`、`9a1595f700d6bb8d44b44b917cf48cb1f467ab84`。
- 测试：`4969cafa111e9e030749051d368cea9db4c3b6b4`、`408073b01d7e677fc1ed94e9aa236b0599db897e`、`aa32079b368baae45ecbbf46e914979420151b79`、`40e063fdd64c230c5df8679ab0c72075e976df6c`、`f69fcca6e6f135d11f993a946ebe9604cef70e9e`、`b097f34611524c26802451dc8bd3107b7996ca74`、`b6bd85ff053c17a1853535a4aec29308f7da7898`、`2f44aa57114ea0565c077b224e741192b51a2e2f`。

### 验收与边界
- 本批已提交到 `dev`；最终 HEAD（台账更新前）为 `2f44aa57114ea0565c077b224e741192b51a2e2f`。
- 当前尚未取得该 HEAD 的完整 CI 结果；Go tests、Race/Vet/Build、Mihomo v1.19.35 Core integration、Admin Browser Acceptance、Installer、RouterOS installer、Agent image validation、Server multi-architecture 与 Documentation validation 必须在最终 HEAD 重新验收。
- 仅修改 `Tony855/S5M-Master/dev`；不修改 `main`，PR #727 保持 Draft、不合并；不发布镜像、不部署、不修改生产 Agent 配置。设置保存后仅标记受影响节点待复核，需管理员显式检查并 Apply。


### 批次 210 补充 — 回归契约与最终验证
- 第一轮 Branch Validation 的 Admin JavaScript contract 暴露旧 loader fixture 仍返回 DoH Bootstrap DNS，导致新加载器按严格设置 schema 拒绝旧 fixture。已更新为明文 IP，并显式提供默认关闭的 `mihomo_dns_proxy_enabled=false`。
- 补齐候选配置回归：授权代理 + 开启 DNS 代理时，普通 DNS 与 nameserver-policy 统一 PROXY；无授权代理但开关开启时，候选 fail-closed；Bootstrap DNS 保持明文直连。
- 补齐配置生成和模板回归：默认 DNS DIRECT、代理 DNS PROXY、加密上游拒绝、模板 Bootstrap 明文；TUN DNS-hijack 集成测试改为本地明文 UDP 上游。
- 新增补充提交：`dbdbdf714be3d1be66a6c387e0cdc4c18b6a6185`、`92814a740c5ba5c281651b11d2f8f06dd8ae06ed`、`9e27923365cfb9ddf21ca868df6bde67bfa1fac9`。
- Branch Validation run `53284078071` 在旧 fixture 上 Admin contract 失败；Admin JS syntax、后台 DNS 模块、页面契约和其余已执行 JS 子测试通过。该 run 随后因新 push 被 cancel-in-progress 取消，不作为最终验收。修复后 HEAD `9e27923365cfb9ddf21ca868df6bde67bfa1fac9` 的 Branch Validation run `53284163289` 已排队，尚未完成。


### 批次 210 补充二 — Agent 首启、模板与重复归一化（2027-01-02）

- 补齐所有运行时默认来源：`server/internal/app/configgen.go` 生成基线、`server/internal/app/template.go` 默认模板、Linux/RouterOS Agent 首启 YAML、Master testdata 全部改为明文 IP 上游；删除默认 DoH/DoT policy。
- `server/internal/mihomo/normalize.go` 不再把 Bootstrap IP 自动改写为 `tls://`；模板安全校验只接受明文 IP / UDP / TCP 普通上游，Bootstrap 只接受明文 IP，并拒绝 loopback、link-local、退役 SmartDNS 6053/6054 端口。
- Agent `ensureV2NetDNSBootstrap` 验证并保留 Master 的 `#DIRECT` / `#PROXY`；旧配置若含加密普通上游则降级为 `rcode://refused` 并移除无效策略，旧加密 Bootstrap 回退为明文 IP 默认池，不阻断 Agent 启动。
- 修正候选构建中 DNS 策略重复应用的问题：重复应用时先剥离此前生成的 `#DIRECT` / `#PROXY`，再由当前全局开关统一重写；设置 API 仍拒绝用户逐条指定 selector。
- 增补候选生成、模板校验、Agent 首启迁移、Agent 配置事务、DNS selector 重应用等测试。更新 `docs/agent-control-plane-dns-resolution-and-egress-plan.md`，明确新 DNS 策略覆盖旧加密上游目标。
- 追加实现提交：`9334e78b`（生成基线明文 DNS）、`b764eb2a`（模板 Bootstrap 明文 DNS）、`e548a766`（重复应用 selector 归一化）、`0f1edc15`（selector 回归测试）、以及 Agent 明文 DNS 校验/旧配置迁移、默认配置与测试更新提交（以 dev 分支提交历史为准）。
- 当前代码验收 HEAD：`0f1edc15ba6cac9336005ec0f704f7966bd32818`。Branch Validation run `53287882887` 正在运行：Admin JavaScript syntax/contract 已通过，Agent unit/race/build 已通过；Master PostgreSQL 17 race/vet/build 仍在执行，未宣称整体通过。Admin Browser Acceptance run `53285292857` 已通过（该次之后 UI 未再变更）。Documentation validation run `53287003147` 已通过。
- 本批未合并 PR #727、未修改 `main`、未发布 Agent 镜像、未部署或重启生产 Agent。


### 批次 210 最终提交说明
- 上一条记录的代码验收 HEAD `0f1edc15` 之后，Branch Validation 被后续 ledger push 取消；因此不将该次未完成的 Master PostgreSQL race 结果视为通过。
- 最终代码注释澄清与本 ledger 更新将作为同一个原子提交落在 `dev`，避免 ledger 更新再次取消最终验证。最终验收以该原子提交的 HEAD 及其 Branch Validation / 后续工作流结果为准。


## 批次 211 — RouterOS Agent 卸载生命周期修复（2027-01-02）

### 故障根因
- RouterOS 7.25.3 启用 Healthcheck 的容器可能显示 `H`（healthy）但不显示 `R`（running）；`running=0` 不能证明容器已停止。
- 原卸载脚本仅在 `runningCount > 0` 且 `stoppedCount = 0` 时调用 `/container/stop`。因此 H-only 容器未收到停止命令，脚本连续轮询得到 `running=0; stopped=0`，60 秒后安全中止。

### 修复
- `scripts/routeros-agent-uninstall.rsc`：改为只要 `stoppedCount = 0` 就请求 `/container/stop`，不再以 running flag 决定是否发送停止命令；停止请求报错时仍继续观察真实生命周期状态。
- 保留严格删除屏障：必须重新按名称定位容器、核对 root-dir 不变、观察到唯一 `stopped` flag 且 `running=0`，并在删除前再次验证；超时仍拒绝删除容器、镜像存储和依赖资源。
- 新增 `scripts/tests/routeros-agent-uninstall-contract.py`，覆盖 S/R/H/N/T/E/U 状态决策及停止确认、root-dir 身份校验和 fail-closed 删除屏障。
- `.github/workflows/s5m-routeros-installer.yml` 增加卸载脚本生命周期契约测试。

### 提交
- 契约测试：`771ae69faeed802654f53ff08a87d8457d36fc08`
- 卸载脚本：`b703d307573ca7bf28c3bde144ca6c0617f8039b`
- RouterOS CI 接入：`5e3c6771c07196788a33b8cf72fe26dc8aa59e37`
- 本批 ledger 更新后以最新 `dev` HEAD 和 RouterOS Installer Validation 工作流结果为准。

### 安全边界
- 仅更新 `Tony855/S5M-Master/dev`；不修改 `main`，不合并 PR，不发布镜像，不部署、不重启或修改生产 Agent。
- 本修复尚未在用户的 RouterOS 7.25.3 实机重新执行；必须先通过 CI，再由用户重新运行卸载脚本验证。


## 批次 212 — Master 合并候选清理旧加密 nameserver-policy（2027-01-02）

### 故障与根因
- 主控端节点配置读取失败，报错定位为 `dns.nameserver-policy.geosite:cn[0]` 不符合明文 DNS 上游限制。
- `ApplyWithDNSSettingsMode` 已将普通 `nameserver` 替换为 Master 管理的明文上游，但合并后的旧节点 `nameserver-policy` 仍走严格校验；历史 DoH/DoT/DoQ 项导致整个候选配置重建失败。

### 修复
- `server/internal/mihomodns/dns.go`：重新应用统一 DNS 出口策略时，逐条处理 nameserver-policy；含非法/旧加密上游的策略项直接丢弃，使对应域名回落到 Master 管理的普通 nameserver pool；合法策略项继续保留并统一套用当前 DIRECT/PROXY 开关。不会将加密 DNS 转换为明文，也不会把非法上游发送给 Agent。
- `server/internal/mihomodns/dns_test.go`：新增混合策略回归，确认旧加密 `geosite:cn` 被清理、合法 `geosite:private` 保留，候选生成成功。
- 提交：`b293d5ee8d1655dd06c0e593b404240ef3b906b9`、`614d1e503d3e18a1bae87355a26fbbddbd7308a2`。

### 验收边界
- 代码已提交 `dev`；需以最新 HEAD 的 Mihomo DNS Core integration 和 Branch Validation 成功作为验收条件。
- 仅修改 `Tony855/S5M-Master/dev`；不修改 `main`，不合并 PR #727，不发布镜像、不部署、不修改生产 Agent。


## 批次 213 — 主控端旧 Mihomo DNS 全局设置迁移（2027-01-02）

### 故障与审计结论
- 主控端候选生成从 `settings` 读取 `bootstrap_dns` 与 `mihomo_dns_nameservers` 后立即执行明文 DNS 严格解析；历史 DoH/DoT/DoQ 或域名上游会阻断节点候选生成。
- 管理端 GET 对空值提供默认值，但非空旧值原样返回；普通设置写入接口只校验新值，无法自动修复数据库历史值。
- 节点 YAML 的旧 nameserver-policy 已在候选重建路径逐条清理；模板草稿和历史模板保留原始历史内容，不应直接改写审计历史，候选生成仍统一重套 DNS 策略。

### 修复
- 新增 `server/migrations/00022_normalize_legacy_mihomo_dns_settings.sql`：旧 Bootstrap DNS 只要包含非 IP token 即回退默认明文 IP 池；普通 DNS 只要包含非 IP/UDP/TCP IP-literal endpoint 即回退默认明文 IP 池；合法自定义明文池保留；DNS 代理开关缺失或非法时默认 `false`。
- 新增 PostgreSQL 迁移回归测试，覆盖旧 DoT/DoH 值回退、缺失开关默认关闭、合法 IPv4/IPv6/UDP/TCP 自定义池保留，以及迁移幂等性。
- 不直接篡改节点已批准 YAML、模板草稿或历史模板版本；继续通过候选重建清理非法 DNS policy，并保持节点管理员复核门禁与显式 Apply。

### 变更提交
- `f109ec8825a54d342bfdbffa5ddb39a4dcd5938f`：新增数据库迁移。
- `e01d54a6a3b4faef4d164bbff281416f7bf1ebc1`、`2d790980cc693b4894c94f67b5da07a62a966a5c`：增加并完善 PostgreSQL 迁移回归测试。

### 验收边界
- 等待最新 dev HEAD 的 Branch Validation / PostgreSQL 迁移测试通过后再宣布验收。
- 仅修改 `Tony855/S5M-Master/dev`；不改 main、不合并 PR、不发布镜像、不部署生产节点。


### 批次 213 验收修正 — PostgreSQL CI 失败项（2027-01-02）

- 首轮 Branch Validation run `53292171029` 中 Agent 与 Admin job 通过，Master PostgreSQL job 暴露两项真实回归：迁移计数测试仍固定为 21；DNS migration 的 bracketed IPv6 正则多转义，误将合法 TCP IPv6 nameserver 判为非法并回退默认池。
- 修正 migration 正则为 PostgreSQL 标准字符串中的单反斜杠括号转义；更新并发迁移与迁移幂等测试的预期迁移数为 22。
- 修复提交：`934aeeb92f004d578548b9a038ab567af5628f43`（迁移文件变更）、`37866e3c6cf022f7965fe66f092cabda88709072`（并发迁移测试）、`66c4a7dc1eefd36b3293de60ad4c1f051bd33e4e`（幂等测试）、`ccaf7d666d8422199fc9f43931561fbe2ae307b2`（IPv6 正则最终修正）。
- 最终验收必须以包含以上所有文件的最新 dev HEAD 的完整 Branch Validation 为准；本条记录不代表 CI 已通过。
- 不修改 main、不合并 PR #727、不发布镜像、不部署或重启生产 Agent。


## 批次 214 — RouterOS 7.25.3 实机反馈与卸载桥接保留语义修复（2027-01-02）

### 实机观察
- RouterOS 7.25.3 x86_64 上，首次执行 IPv4-only 安装器因 `192.168.16.254` 存在 `s5m-agent-Lan` 上的 stale ARP 记录（带非空 MAC）而 fail-closed 中止；该记录无法仅凭状态证明属于 Agent，故不自动删除或认领。
- 随后卸载器第一次遇到容器 `running=0; stopped=0`，未观察到正向 stopped flag，按安全删除屏障中止；重新下载脚本后，第三轮出现 stopped flag，容器才被安全删除。
- 卸载继续清理 VETH、路由和 S5M 自有资源，但因桥接接口仍含未归属端口而保留 `s5m-agent-Lan`。原脚本把这种保护性保留计入 errors，最终错误报告 `S5M LAN bridge remains`。
- 之后重新安装 IPv4-only Agent 成功：容器 HEALTHY，VETH `192.168.16.254/24`、网关 `192.168.16.1`，ARP reachable，Ping 3/3；DHCP gateway/DNS 正确，IPv4 PBR 主路由 ACTIVE 且有计数，blackhole 兜底存在。IPv6 ULA、gateway6、IPv6 PBR/NAT66 均未配置，符合本次使用 IPv4-only 安装器的预期。

### 修复
- `scripts/routeros-agent-uninstall.rsc`：当专用 S5M LAN bridge 仍连接未归属端口时，明确记录为 INFO 并保留桥接及其端口，不再把安全保留本身计入卸载错误。
- 最终校验区分两种状态：仅有未归属端口时，桥接保留是允许的；若仍有 S5M 自有 VETH/物理端口，或桥接在无其他端口情况下残留，则继续报错。
- `scripts/tests/routeros-agent-uninstall-contract.py`：新增契约，覆盖保留未归属端口、不得误报失败、仍须检查 S5M 自有端口全部清除。
- ARP stale 项仍保持 fail-closed；不自动清除带非空 MAC 的缓存，也不把后续成功安装误当成旧 ARP 归属证明。

### 变更提交
- 卸载器初步修复：`68198c61e1a39b490d8b947415d25df9b8e2c6d8`、`9ab61c765d5369e4ac822a16db94a720aba5d2eb`、`14c3fe9bddc385b10e222e84322d2672f8562007`。
- 卸载器契约测试：`de88269ee13813f40e8cd44de09c42651e7432ff`。
- 本 ledger 更新后，以最新 `dev` HEAD 的 RouterOS Installer Validation 和 Branch Validation 结果为准；尚未宣称 CI 通过。

### 验收边界
- 仅修改 `Tony855/S5M-Master/dev`；PR #727 保持 Draft，不合并，不修改 `main`。
- 不发布 Agent 镜像、不部署、不重启生产 Agent；本轮修复尚未在 RouterOS 实机重新运行卸载验证。
