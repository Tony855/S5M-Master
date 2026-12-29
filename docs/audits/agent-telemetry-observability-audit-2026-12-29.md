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
