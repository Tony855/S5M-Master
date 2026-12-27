# Tony855/S5M-Master 仓库级代码审计与 CI 验证记录

> 状态：进行中；第一轮静态审计与 CI 基线核验，不是最终审计结论。
> 审计基准：main `01a23f0be40f8fc7456359247573827062843dea`。
> 唯一跟踪 PR：[#674](https://github.com/Tony855/S5M-Master/pull/674)。
> 范围：仅本仓库；不包括生产部署、镜像发布或真实设备验收。

## 1. 执行约束

本 PR 统一承载仓库整体架构、依赖层、调用链、安全、并发、资源生命周期、数据一致性、部署脚本、管理后台、Agent Runtime、PostgreSQL、Mihomo/DNS 和 CI/CD 的审计、修复与验证。

- 只修复有代码证据或测试证据支持的问题；不堆叠新功能。
- 不重复审计已合并且没有新失败证据的工作。
- 所有修复和回归测试进入本 PR；不拆分子 PR。
- 五项必需 CI 必须在最终同一 head SHA 上全部成功：Agent runtime、Native Server installer、PostgreSQL 17、Agent standard image、Agent RouterOS image。
- Stage/Promote 允许 skipped；不发布镜像、不创建 Release。
- 不等待或核验 main push 的三个 job 作为 PR 合并门禁。
- 不部署生产、不修改生产配置、不重启 Agent、不执行现场验收。

## 2. 仓库结构基线

main 基准提交的 Git tree 返回 413 个 tree entry，其中：
- Go 源文件约 174 个（含测试），Go 测试文件 101 个。
- JavaScript/TypeScript 文件 10 个，YAML/YML 文件 12 个。
- GitHub Actions 工作流 6 个。

主要模块：
- `agent/`：独立 Agent Runtime、配置事务、授权撤销、生命周期、遥测、RouterOS 与镜像构建。
- `server/`：Go 控制面、API/WebSocket、PostgreSQL、Mihomo 配置生成/校验、管理后台。
- `scripts/`：原生安装、部署、升级、备份恢复辅助及测试。
- `docs/`：部署手册、API/Apply 契约和架构记录。
- `.github/workflows/`：安装器/服务端验证、Agent 镜像、源归档和文档验证。

## 3. 第一轮静态审计观察

### 3.1 Agent 控制面网络路径

已读取 main 中 Agent 控制面网络实现：
- Linux 标准 Agent 的 socket dialer 使用 `SO_BINDTODEVICE` 绑定 `eth0`；loopback 目标跳过绑定。
- 控制面 DNS resolver 使用同一 socket dialer。
- 控制面 HTTP transport 设置 `Proxy: nil`，WebSocket dialer 同样不继承环境代理。
- TLS 使用 Go 默认验证路径；已检查的控制面 client 代码没有关闭证书校验的配置。
- RouterOS 使用自身 resolver 路径，不直接复用 Linux `eth0` 绑定实现。

静态结构与“控制面绕过 Mihomo TUN、数据面仍由 Mihomo 管理”的设计一致。**这不是实际数据包路径证明**；DNS hijack、TCP/TLS/HTTP/WebSocket 出口和普通代理流量仍需运行环境证据，本 PR 不会擅自部署以获取该证据。

### 3.2 WebSocket 与后台实时通道

已读取 Server Agent WebSocket、Browser WebSocket 和前端仪表盘主要路径：
- Agent WS 消息大小限制 16 KiB；Browser events WS 消息限制 4 MiB。
- Browser WebSocket 连接上限 128；全局 RPC slot 上限 32；每连接并发只读 RPC 上限 4；RPC timeout 30 秒。
- Agent WS 使用读超时和 Pong 延期；写路径设置 write deadline。
- 浏览器请求使用 request_id 关联响应，客户端超时 15 秒，断线时拒绝未完成请求；重连采用指数退避并带抖动。
- Dashboard 快照加载具备并发请求合并和状态 revision，防止旧快照覆盖新事件。

初步判断：存在明确的资源上限、超时和断线处理机制。后续仍须检查事件队列满载行为、关闭/重连竞态、慢 RPC 与 Ping/Pong 交互，以及 UI 页面初始化是否存在重复拉取或串行阻塞。

### 3.3 PostgreSQL 与恢复

已读取 PostgreSQL 打开/迁移与恢复入口：
- PostgreSQL 是唯一受支持数据库。
- 连接池 MaxOpenConns=25、MaxIdleConns=5，并配置连接最大生命周期和空闲时间。
- 迁移使用 2 分钟上下文、advisory lock、迁移版本唯一性检查和已应用 SQL checksum 校验。
- 数据库启动后校验产品身份。
- 恢复流程限制上传文件大小、先恢复到隔离数据库，再进行结构验证；恢复入口要求独立维护数据库并使用恢复锁。

初步判断：关键安全边界已有实现。后续需逐条核对事务提交/回滚、锁释放、恢复失败后的 API fail-closed、临时库清理以及并发恢复行为。

### 3.4 Server HTTP 生命周期

`server/main.go` 配置 ReadHeaderTimeout=10 秒、IdleTimeout=90 秒、MaxHeaderBytes=1 MiB，并在退出时执行 30 秒优雅关闭。未设置全局 ReadTimeout/WriteTimeout；考虑到同一服务承载长连接 WebSocket，这不能直接判定为缺陷，但必须核对普通 HTTP handler 的 body 上限、请求上下文、外部命令 deadline 和响应体限制。

### 3.5 维护性风险（非已确认功能缺陷）

`agent/main.go` 当前约 147 KB，承载控制面网络、WebSocket、配置事务、Mihomo 管理、升级和状态采集等多类逻辑。文件过大增加审计和回归定位成本，但不能仅凭文件大小认定运行缺陷。本轮优先审计真实调用链和竞态，不进行无必要的大规模重构。

Agent 中有若干固定命令调用使用 `exec.Command` 而非 `exec.CommandContext`。部分调用是短生命周期的本地 Mihomo/s6/ip/ss 操作，部分带有命令自身的等待超时；必须逐个确认可能阻塞的调用是否有外层 deadline。当前仅列为待核查风险，不直接判定为缺陷。


### 3.6 Agent 注册 HTTP 403 文案缺陷（已修复，待 CI 验证）

复核已合并 PR #679 的实际 diff 后发现：未知 403 原因已改为“原因暂时无法确认”，但已知“机器码或专属 Token 不匹配”分支仍向 Agent 本地页面显示专属注册密钥、机器码和全局 Token 排障细节，与该 PR 的目标及用户既定文案要求不一致。

本 PR 已修复：
- 将已知 403 凭证不匹配提示统一为“设备尚未授权，请联系管理员完成设备授权后重试。”
- 增加回归断言，要求精确匹配该提示，并禁止输出 Token、机器码、专属注册密钥和全局 Token 等内部绑定细节。
- 修复提交：`a55d01c279c7eeab3932711e6de36641b91c6231`
- 回归测试提交：`104463af13ec94f0639894de0a6953399b4f5f3b`
- 结果：代码和测试已提交到本 PR；等待本 PR 最新 head 的 Agent Runtime 及完整 CI 结果。


### 3.7 Agent 部署脚本仍保留旧 SmartDNS 镜像/配置迁移（已确认，已清理）

全仓搜索发现两个部署入口仍保留历史兼容逻辑：
- `scripts/deploy-agent.sh` 仍读取 `/etc/default/s5m-agent-smartdns` 并迁移旧配置文件。
- `scripts/deploy-agent.sh` 与 `scripts/deploy-s5m-agent.sh` 仍接受 `s5m-agent-smartdns` / `s5m-agent-no-smartdns` 镜像名称并自动改写为统一镜像。
- 两个部署契约测试还在要求保留上述迁移逻辑。
- Agent 默认 YAML 注释和 MMDB 初始化注释仍出现 SmartDNS 字样；通用 Mihomo fallback 测试夹具也错误地使用 `SMARTDNS-PROXY` 作为组名。

这些与“无需旧设备迁移、删除 SmartDNS 遗留命名和迁移逻辑”的边界冲突。本 PR 已删除旧配置/镜像迁移分支，更新部署契约测试，清理 Agent 默认配置及初始化注释，并将 fallback 测试组名改为通用名称。部署脚本/契约测试清理提交：`69a2f127d13706231d47291df9a2e623bd95be7d`；Agent 镜像配置和初始化注释清理提交：`4d07de6169df097df876855dfa1ff3c9de40fd17`。 随后的 PR CI 在部署契约测试中捕获到 Web-bind 条件语句缺少 `then`（`scripts/deploy-s5m-agent.sh:490`）；已在提交 `bf1325d95d3e0bd94ed5b10a14884741f19f36b3` 修复。该失败不被计为通过，最终 head 必须重新完整运行。Agent Dockerfile 的 runtime stage 只复制编译后的二进制、默认配置、健康检查、初始化和 s6 服务文件，不复制 Go 测试源码或部署脚本；已检查的运行时复制目标不再含 SmartDNS 字样。历史数据库迁移文件不删除，避免破坏 PostgreSQL 不可变迁移历史；Master 端用于丢弃旧遥测字段的安全过滤也不属于 Agent 镜像运行依赖。


### 3.8 管理后台 Agent 列表性能基线（已测量，仍需浏览器端实测）

当前 main 的 Native Server Installer CI 已执行 `BenchmarkAgentListHandler`，包含 settings 读取、注册身份读取、节点 YAML 读取、hash 计算和 JSON 序列化。基准结果（Linux amd64 / Intel Xeon Platinum 8573C）：
- 100 Agents：1.92 ms/op，468,916 B/op。
- 500 Agents：6.60 ms/op，2,646,868 B/op。
- 1,000 Agents：14.21 ms/op，5,713,879 B/op。
- Benchmark PASS。

这说明在 CI 基准机上，服务端 Agent 列表 handler 的 1,000 节点处理约 14 ms，暂未显示明显的服务端计算瓶颈；但它不包含真实浏览器 DOM 渲染、移动设备性能、反向代理 RTT、实际 PostgreSQL 数据分布和 WebSocket 慢 RPC。不能据此宣称用户报告的页面加载慢已解决。后续应将浏览器初始化请求数、首屏数据时间、WebSocket 首次连接/首个快照耗时和真实设备渲染纳入独立测量。


### 3.9 Agent 列表 API 仍暴露独立 registered 字段（已确认，已修复，待 CI）

用户此前明确要求取消单独的“注册状态”，只保留“授权状态”，连接状态继续独立显示，并要求后端 API 与页面保持一致。复核发现 `handleGetAgents` 仍返回重复的 `registered` 字段，前端还将它复制进 Agent 状态对象；现有页面虽未直接渲染该字段，但 API 契约仍泄露了已经取消的状态维度。

本 PR 已删除响应结构中的 `registered` 字段及前端状态副本，并更新后端 API 回归测试，要求无论设备尚未授权还是已授权，响应均不包含 `registered`。数据库内部的 `registered_at` 仍保留作为授权证明，不将内部身份注册证据等同于独立用户可见状态。

### 3.10 代理授权选择器仍展示未授权设备并使用“已注册”措辞（已确认，已修复，待 CI）

进一步核对发现：`handleGetAgents` 会返回已分配专属 Token 但尚未完成授权的设备；前端 `availableMachineCodes` 原先没有按 `authorized === true` 过滤，导致待授权设备也会出现在代理授权下拉框中，而后端保存时会拒绝它们。同时，选择器文案仍使用“已注册 Agent”，与仅展示授权状态的约定不一致。

本 PR 已将选择器数据源限制为已授权设备，将文案统一为“已授权 Agent”，并将缺失设备的提示改为“设备信息暂不可用”；新增代理管理状态契约测试，防止待授权设备再次进入可选列表。

## 4. Mihomo/DNS 策略核验基线

当前 main 的两个 Agent 默认模板均满足：
- Fake-IP filter 的 v2net 项只保留 `+.v2net.cc`。
- v2net DIRECT 路由只保留 `DOMAIN-SUFFIX,v2net.cc,DIRECT`。
- RouterOS 默认 TUN 关闭。
- Agent DNS 在没有授权代理出口时保持 `rcode://refused` 的 fail-closed 行为。
- 不将 SmartDNS 作为运行依赖。

后续继续审查 Master 归一化、模板读写、配置生成、Agent 启动前归一化、Apply V2、回滚与失败收据是否在所有路径保持一致。测试夹具中的旧字符串必须区分为负向测试数据，不能误报为运行配置残留。

## 5. 已核实 CI 基线（不能替代本 PR 最终检查）

### 5.1 当前 main

- Commit：`01a23f0be40f8fc7456359247573827062843dea`
- Installer Validation run：[#52043931630](https://github.com/Tony855/S5M-Master/actions/runs/52043931630)
- 结果：completed / success。
- 成功 Job：Validate local PostgreSQL 17 test runner、Validate S5M-Agent runtime、Validate native S5M-Server installer。

Native Server Installer Job 已执行 Bash 语法与安装器契约、ShellCheck、PostgreSQL 17 测试路径、嵌入式 JavaScript 语法、Go tests、Agent list handler benchmarks 等步骤，全部成功。

### 5.2 PR #687 的 Agent 镜像构建验证

- PR #687 最终 head：`20be36e2c1047737544a4d040d60255cb46bb24c`
- Agent image run：[#52043057894](https://github.com/Tony855/S5M-Master/actions/runs/52043057894)
- Standard image build validation：success。
- RouterOS image build validation：success。
- Stage/Promote、Release 创建按非发布模式 skipped。

这是已合并 PR 的历史验证证据，不等于 PR #674 最新 head 的检查结果。

### 5.3 PR #674 原始 head

- 原 head：`c821a5b05cca9b7a2d13e9bbf383df0d32e56da4`。
- 仅触发 Documentation validation，结果 success。
- 没有触发 Agent runtime、Native Server installer、PostgreSQL 17 或两个 Agent image build jobs。
- 因此原 PR head 不具备完整验证证据，不能宣称全仓 CI 已通过。

## 6. 第一轮问题清单

| ID | 项目 | 当前判断 | 后续动作 |
|---|---|---|---|
| AUDIT-CI-001 | PR #674 仅触发文档验证 | 已确认的验证覆盖缺口；已调整工作流路径过滤 | 以本 PR 最新 head 验证五项必要 CI |
| AUDIT-UX-002 | 已知 Agent 注册 HTTP 403 仍暴露绑定密钥排障细节 | 已确认并已修复，待 CI | 精确文案及敏感细节禁止项回归测试已加入 |
| AUDIT-SMARTDNS-001 | 部署脚本保留旧镜像/旧配置迁移，Agent 模板注释和测试夹具保留旧名称 | 已确认并已清理，待 CI | 删除无迁移需求的兼容分支并更新部署契约测试 |
| AUDIT-STATUS-001 | Agent 列表 API 和前端状态对象仍保留独立 registered 字段 | 已确认并已修复，待 CI | 后端响应和前端状态对象只保留 authorized |
| AUDIT-STATUS-002 | 代理授权选择器展示未授权设备，且仍使用“已注册”措辞 | 已确认并已修复，待 CI | 仅列出 authorized=true 的设备并统一文案 |
| AUDIT-ARCH-001 | Agent 主入口文件过大 | 维护性风险，非已确认缺陷 | 评估是否影响审计/测试，不做无必要重构 |
| AUDIT-PROC-001 | 多处固定外部命令使用 exec.Command | 待核查风险 | 逐条确认命令最长耗时、输入来源和取消边界 |
| AUDIT-WS-001 | 长连接和慢 RPC 交互 | 需要更深入审计 | 检查读写协程、事件队列、锁顺序、断线清理和重连 |
| AUDIT-DB-001 | 数据库恢复事务/锁/清理 | 需要更深入审计 | 覆盖每个失败分支及并发恢复测试 |
| AUDIT-UI-001 | 后台页面加载性能 | 尚未完成 | 追踪启动请求、WS RPC 数量、DOM/计算开销和慢接口 |
| AUDIT-DNS-001 | 控制面与数据面 DNS/出口 | 静态路径已核对，现场未验收 | 保留运行时验收为未授权事项，不宣称生产故障已解决 |

## 7. 后续审计与验证阶段

1. 完成 Server API、授权、Agent 注册/生命周期、Apply V2、撤销 outbox/ACK、PostgreSQL 事务和恢复流程审计。
2. 完成 WebSocket 生命周期、锁顺序、慢 RPC、事件队列、重连、浏览器后台初始化和性能审计。
3. 完成 Agent 配置事务、崩溃恢复、升级、s6 服务边界、RouterOS、DNS 和控制面 socket 路径审计。
4. 完成 Mihomo 模板/配置生成/归一化/校验链审计，核对用户已锁定的 DNS 和路由约束。
5. 完成安装、升级、回滚、备份恢复、镜像和工作流审计。
6. 对每个确认缺陷在本 PR 中批量修复并补回归测试。
7. 在本 PR 最终 head SHA 上验证五项必需 CI 全部 success；缺失、pending、unreadable 或 failure 均不算通过。
8. 更新本文件的发现、修复提交、测试和 CI run 证据；保持 PR #674 Draft/Open，等待用户明确验收。

## 8. 本阶段结论

第一轮确认了当前 main 的 CI 基线通过，并初步核对了 Agent 控制面网络、WebSocket 资源边界、PostgreSQL 迁移/恢复和 DNS 默认模板。尚未完成全仓逐模块审计；目前没有足够证据宣布发现了新的 P0/P1 代码缺陷，也没有把静态检查冒充为运行时验收。

本报告是持续更新的审计台账，不是最终验收报告。
