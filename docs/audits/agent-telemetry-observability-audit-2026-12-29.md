# Agent 遥测诊断可观测性审计（2026-12-29）

## 审计范围

仅审计 Master 管理后台连接详情中的 Agent 在线、遥测过期、活动连接/实时流量过期，以及 Mihomo 状态显示之间的数据来源与字段传递。

涉及：
- `agent/telemetry.go`
- `agent/mihomo_status.go`
- `server/internal/app/agent_websocket_session.go`
- `server/internal/app/agent_telemetry_persistence.go`
- `server/web/admin-telemetry.js`
- `server/web/admin-agent-snapshot.js`
- `server/web/admin-realtime.js`
- `server/web/index.html`

## 已确认的数据语义

1. Agent 在线状态来自 Master 收到的认证 WebSocket 心跳；在线窗口与遥测新鲜度独立。
2. Mihomo 状态检查通过 `/version`、进程状态和运行规则回读验证；这些检查不等同于 `/connections` 遥测采集成功。
3. Agent 遥测采集器单独轮询 Mihomo `/connections`，并通过 WebSocket telemetry frame 上报 `traffic_error`、`connections_error`、`telemetry_stale` 和采样时间。
4. Master 使用服务器接收时间计算 15 秒遥测新鲜度；心跳不能刷新遥测时间戳。
5. Master WebSocket 收到的 telemetry frame 会立即发布浏览器事件；数据库快照持久化采用节流，二者是不同路径。
6. 采集器发生临时错误时保留最后一次成功计数值，并通过错误字段说明失败；过期状态不能被解释成实时零值。

## 已确认的问题

`admin-telemetry.js` 已将 `traffic_error` 与 `connections_error` 合并为 `telemetryError`，但 Agent 详情页面没有显示该字段，也没有分别呈现流量采集和连接采集错误。页面只显示 Mihomo 的 `last_error` / `runtimeMessage`，因此 Mihomo API 健康与 `/connections` 采集失败并存时，真正的遥测错误被隐藏，管理员只能看到“数据已过期”。

## 本批修复

- 在遥测归一化结果中保留 `trafficError` 与 `connectionsError` 独立字段，同时保留既有聚合 `telemetryError` 兼容字段。
- 在 Agent 连接详情分别显示“流量采集诊断”和“连接采集诊断”。
- 当遥测过期但 Agent 未报告采集错误时，明确区分“尚未收到有效遥测样本”和“超过 15 秒未收到新的有效遥测数据”。
- 保持 Agent 在线、Mihomo 状态和遥测状态彼此独立；不以遥测过期错误地将 Agent 标记为离线。
- 增加归一化字段单元断言和页面诊断展示契约断言。

## 仍需现场证据才能判定的故障

仅凭管理页面状态不能确定具体 Agent 的实际故障原因。若页面显示采集错误，应根据对应错误文本继续检查 Mihomo `/connections` 的 HTTP 状态、鉴权、超时、响应格式和大小限制；若无采集错误但接收时间仍过期，则需结合 Agent WebSocket 上报与 Master `agent_ws: telemetry rejected`、事件接收日志继续定位。Master 的拒绝日志当前属于服务器日志，不会伪装成 Agent 本地采集错误。

## 验证要求

本文件记录的是代码审计结论和本批修复范围，不代表测试或 CI 已通过。必须在本分支最新 HEAD 上执行：
- `node scripts/tests/dashboard-telemetry-freshness.test.js`
- `node scripts/tests/admin-page-response-contracts.test.js`
- Server CI 的完整 Go/PostgreSQL、Race、vet、build 与管理 UI 合同测试
- Installer Validation
- Admin Browser Acceptance

未完成以上验证前，不得标记为通过，也不得据此宣称已查明某台实际设备的运行时根因。

## 现场故障反馈与兼容性修复（2026-12-29）

- 现场 Master 连接详情报告 `/connections` 解析失败：`response field connections must be an array`；Agent 仍在线，Mihomo `/version` 健康检查正常。
- 源码核对确认 Agent 只有一个 `/connections` 轮询器，同时读取活动连接列表和累计上传/下载计数；`recordMihomoTelemetryError` 会把同一错误写入 `traffic_error` 与 `connections_error`。两个页面诊断相同不代表两条独立请求失败。
- 旧解析器拒绝 `connections: null`。当 Mihomo 将空连接集合序列化为 JSON null 时，会导致每次轮询都失败，进而使全部遥测字段过期。由于现场未提供原始响应体，本修复将其作为需兼容的合法空集合表示，而不把它断言为已现场证实的具体响应。
- 修复策略：仅将 `connections: null` 归一化为空数组；缺少 `connections` 字段仍拒绝，非数组且非 null 的类型仍拒绝；`uploadTotal` 和 `downloadTotal` 仍必须存在且可解码为非负 uint64。解析失败继续保留最后成功样本，不刷新采样时间。
- 新增回归用例覆盖 `connections: null` 正常归一化为空 slice；原有对象类型、缺字段、计数器非法、尾随 JSON 等拒绝用例保留。
- 该改动只修复 Agent 响应解析兼容性，不调整心跳在线窗口、遥测 freshness 阈值、Mihomo 健康判定或 Master UI；未部署、未重启真实 Agent、未发布镜像。
- CI 验证必须以本次修复 PR 的最新 HEAD 为准；尚未通过前不得标记完成。

## 2026-12-31 追加审计：采样新鲜度与传输新鲜度混合呈现

### 新确认的语义缺陷

- Agent 的 `telemetry_stale` 来自本机 Mihomo 采样时间，阈值为 3 × 500ms = 1.5 秒。
- Master/Browser 的传输新鲜度来自 Master 接收 Telemetry 帧的时间，阈值为 15 秒。
- 原 `normalizeTelemetryFields` 将这两个独立条件合并成 `telemetryStale`，但没有保留过期来源。
- 连接详情在 `telemetryStale=true` 且无采集错误时，一律显示“超过 15 秒未收到新的有效遥测数据”。当 Agent 仍持续发送帧、只是本机 Mihomo 采样已过期时，该文案不准确，会把采集停滞误报成 WebSocket/传输中断。

### 本批实施

- 保留既有 `telemetryStale` 兼容语义，同时新增 `telemetryStreamStale` 和 `telemetrySampleStale`。
- 连接详情区分“超过 15 秒未收到新的遥测帧”与“Master 仍收到 Agent 遥测帧，但 Agent 最近一次 Mihomo 采样已过期”。
- 新增回归测试覆盖传输新鲜、Agent 采样过期，以及传输接收时间过期的组合。
- 未改变 15 秒传输新鲜度门槛、Agent 1.5 秒采样新鲜度门槛、Agent 在线判定、Mihomo 健康判定或 WebSocket 协议。

### 根因结论与边界

- 已确认一个后台诊断语义缺陷：采样过期与传输过期被合并，造成遥测说明可能指向错误的故障层。
- 这项修复可避免误判故障位置，但不能单独证明某台现场 Agent 的采集器或 WebSocket 当前故障。现场根因仍须结合页面显示的采集错误、Master `agent_ws: telemetry rejected` / `agent_ws: telemetry received` 日志，以及 Agent 端 Mihomo `/connections` HTTP/解析日志判定。
- 历史 `connections: null` 解析兼容修复继续保留；未据此断言现场设备当前仍命中该问题。

### 验收

- 已补充 `scripts/tests/dashboard-telemetry-freshness.test.js` 的独立新鲜度组合断言。
- CI 尚未完成；本条目在同一最新 dev HEAD 的完整 CI 通过前不得标记为验收通过。
- 未部署、未重启 Agent、未发布镜像。


## 2026-12-31 验收补记：Branch Validation

- 验收提交：`ca8201896cae152e98603359a83deb2185a40c62`（dev）。
- [Branch Validation Run 52869291052](https://github.com/Tony855/S5M-Master/actions/runs/52869291052)：Admin JavaScript syntax/contract/style、Master PostgreSQL 17 完整测试/Race/govulncheck/vet/build、Agent unit tests/Race/build，3 个 Job 全部成功。
- 该结果仅证明当前 CI 覆盖范围内的自动化检查通过；不等同于真实设备现场根因确认，也不替代 Admin Browser Acceptance、真实 Agent 断线重连和 Mihomo API 故障注入验收。
- 本轮未部署、未重启 Agent、未发布镜像，未修改 main。


## 2026-12-31 自动化覆盖复核：剩余故障注入缺口

### 已有自动化覆盖（源码复核）
- Agent：覆盖最近一次成功样本保留、采样 freshness、API secret 缺失/延迟加载/缓存、`connections:null` 与非法 JSON 字段、Telemetry WebSocket 写失败关闭会话、publisher/poller 生命周期退出同步。
- Master：覆盖合法 telemetry 接收与快照持久化、诊断字段脱敏、非法 telemetry 拒绝且不污染后续 heartbeat ACK、持久化队列合并最新快照、过期 session 不得覆盖当前 session。
- Browser：覆盖 telemetry event 更新列表/总览、重复 sequence 拒绝、旧 heartbeat 不回滚状态、Master realtime 断开时状态标记 unknown、恢复连接后过期 heartbeat 再判离线。
- Chromium workflow：提供独立静态 Admin UI 的 no-auth、响应式和交互 smoke；最近一次成功运行 SHA 为 `14cfa0a`，不是本批最新 HEAD。

### 仍未覆盖 / 不能据此声称已验证
- Agent `pollMihomoConnections` 生产轮询闭环没有可控 HTTP transport 注入点；现有用例主要测试解析器/状态 helper，未直接驱动真实 poll closure 验证 401/403 后 secret 重新读取、非 2xx、连接拒绝、慢请求 timeout、响应体超限、恢复后 sample timestamp 与速率基线重建。
- Master 现有测试覆盖非法帧拒绝和正常持久化，但尚未形成完整的“拒收原因可观测 → 后续合法帧恢复发布 → browser 接收新 sequence”跨层故障恢复场景。
- Browser 的实时协调测试覆盖普通 telemetry、重复 sequence 与 socket reopen 刷新，但尚未直接断言 socket epoch 重建后第一条新 telemetry 可应用、旧 epoch/旧 render timestamp 不能覆盖新 epoch。
- Chromium smoke 是静态 UI no-auth 测试，不是登录后的真实 Agent 详情/遥测状态端到端测试；最近一次通过不代表本轮最新 SHA 已重新执行浏览器验收。

### 下一批实施要求
- 给 Agent poller 注入可替换的 HTTP client / secret loader / endpoint，生产默认仍固定回环 Mihomo API；使用 httptest 覆盖鉴权轮换、超时、连接错误、非法/超大响应与恢复路径，避免真实 Mihomo 依赖。
- 在 Master 测试中构造拒收后合法帧恢复的可观测链路，并验证有效帧继续发布及持久化。
- 扩展 Browser realtime 测试覆盖 socket epoch / telemetry sequence 重置和旧事件隔离。
- 若需真实登录后的页面验收，必须提供隔离测试环境和测试凭据；不得把 no-auth 静态 smoke 误称为真实登录 E2E。
- 上述缺口是测试覆盖缺口，不是已经确认的生产代码缺陷；在补齐前不应仅为测试而更改生产 freshness 阈值或 WebSocket 协议。


## 2026-12-31 补充：故障恢复自动化测试（批次 71.4）

- Agent poller 的生产逻辑现可在内部测试入口注入 HTTP client、secret loader 和 endpoint；生产包装仍固定回环 Mihomo API 与 2 秒 timeout。
- 新增 httptest 场景覆盖 401 后密钥轮换、非 2xx、非法响应结构、超大响应、请求 timeout 后恢复及连接失败。
- Master WebSocket 测试覆盖非法 telemetry 被拒绝后，同一 session 接收合法帧、发布 Browser telemetry event 并完成快照持久化。
- Browser realtime 测试覆盖 socket 重连后清空 telemetry sequence/render watermark，并接受新 epoch 的首帧。
- 当前验证仍属于自动化测试，不是实际设备现场故障注入或公网网络稳定性验收；没有证据据此确定生产现场的具体根因。
- 最新最终 SHA 的 Branch Validation 仍需完成；前一 SHA 的成功 run 不替代最终 SHA 验收。
- 不改变 Agent 1.5 秒采样阈值、Master 15 秒接收 freshness、在线心跳窗口或 WebSocket 消息协议；未部署、未重启、未发布镜像。
