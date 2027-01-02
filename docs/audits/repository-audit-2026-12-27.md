# Tony855/S5M-Master 仓库级代码审计与 CI 验证记录

> 状态：进行中；第一轮静态审计与 CI 基线核验，不是最终审计结论。
> 审计基准：main `01a23f0be40f8fc7456359247573827062843dea`。
> 唯一跟踪 PR：[#691](https://github.com/Tony855/S5M-Master/pull/691)，开发分支 `dev`；PR 保持 Draft/open，不合并、不部署、不发布，除非用户明确要求。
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


### 3.11 Native 安装器管理员凭据使用公开固定默认密码（P0，已确认，正在修复）

沿安装器到登录认证完整追踪后，确认存在可直接利用的管理员凭据风险：

1. `scripts/server-installer/30-runtime.sh` 在安装和升级路径调用 `ensure_admin_credentials`。
2. `scripts/lib/admin-credentials.sh` 在 `S5M_ADMIN_PASSWORD` 为空时写入仓库内公开固定值，并将同一密码写入 root-only 恢复文件。
3. `server/internal/app/config.go` 将该环境变量加载为 `AdminPass`；首次数据库初始化时，`App.ensureAdmin()` 将其 bcrypt 哈希写入管理员账户。
4. `handleLogin` 只校验密码并签发正常 JWT；用户表和 `User` 结构没有首次改密标志，登录响应也没有要求强制改密的状态。密码修改接口要求先完成普通登录，因此不能弥补首次登录风险。
5. `scripts/tests/server-installer-admin-credentials.sh` 明确断言新安装密码必须等于上述固定值；CI 因此会把这一不安全行为验证为预期行为。

**影响：** 对使用默认安装凭据且管理端可被访问的新安装实例，任何知道公开仓库内容的人都能尝试使用相同管理员密码登录。将密码文件设置为 0600 并不能使仓库内公开的固定密码成为秘密。

另有升级一致性问题：若已有数据库用户，但环境文件中的管理员密码为空，安装器 helper 会把固定值写入环境文件和 root 恢复文件；应用启动时 `ensureAdmin()` 因数据库已有用户而直接返回，不会同步修改数据库密码。因此恢复文件可能显示一个并非当前有效的密码。

**本 PR 修复方案：**
- 删除公开固定密码；仅在数据库没有任何用户时生成 256 位密码学安全随机密码，或保留操作者显式设置的强密码。
- 复用现有密码策略（至少 12 个字符、最多 72 个 UTF-8 字节）校验首次管理员密码；首次凭据仅写入权限为 0600 的 root-only 文件。
- 安装器先通过目标数据库确认 users 表和用户数量；已有用户时完全保留数据库认证状态，不生成密码、不改写环境密码、不重建恢复文件。
- 数据库不可访问或无法判断是否已有用户时 fail closed，拒绝生成/覆盖凭据。
- 不额外引入新的强制改密状态字段：首次密码是 256 位随机秘密或操作者显式提供的密码，现有密码修改 API 已执行强密码策略。凭据文件明确标记为首次安装凭据，修改密码后即失效。
- 对已部署且仍在使用旧公开默认密码的实例，仍需在生产管理后台手动轮换密码；本 PR 不修改生产环境。

**代码证据：** `scripts/lib/admin-credentials.sh`、`scripts/server-installer/30-runtime.sh`、`server/internal/app/config.go`、`server/internal/app/router.go`、`server/internal/app/handlers.go`、`server/internal/domain/user.go`、`server/migrations/00001_initial_schema.sql`、`scripts/tests/server-installer-admin-credentials.sh`。当前 main CI 日志显示该凭据测试通过，但它通过的原因正是测试固定默认密码，不能视为安全验证。


### 3.12 PostgreSQL 恢复回滚错误被调用方丢弃，部分响应可能误报回滚成功（P1，已确认，未修复）

审查 `server/internal/app/postgres_backup.go` 的数据库切换与恢复分支，确认：

- 恢复窗口中发生错误后，多个分支通过 `_ = recoverDatabase(...)` 调用原库重命名或重新启用连接的恢复语句，直接丢弃返回错误。
- `recoverDatabase` 虽会在单条 SQL 恢复失败时调用 `markStoreRestoreFailed`，保持 `storeRestoreInProgress` 门禁关闭并写入服务端日志，但调用方没有统一收集所有恢复阶段的失败原因。
- 安全状态合并失败分支在两次恢复 SQL 后仍固定返回“合并线上 Agent 安全状态失败；已回滚并保留原数据库”。如果原数据库重命名或重新启用失败，这条响应就是不准确的。
- 其他失败分支也可能只返回“已取消恢复”或“已尝试回滚”，没有把数据库名称、连接可用性和连接池重建的实际结果汇总给管理员。
- `restore_test.go` 覆盖正常隔离恢复、线上用户凭据合并、旧命令/Apply 清理、授权关系恢复和旧库保留；`store_lifecycle_test.go` 覆盖恢复失败后 API gate 保持关闭。但未发现对上述连续回滚 SQL 失败、错误聚合和 HTTP 响应准确性的完整故障注入覆盖。

**安全边界：** 当前 `storeRestoreFailed` 的 fail-closed 设计应保留。此问题不是要求在回滚失败时开放 API，而是要求准确记录和报告恢复结果，避免把部分失败伪报为已恢复。

**修复要求（本 PR 内批量处理）：**
- 为恢复操作引入统一 rollback result，分别记录原库重命名、连接重新启用、连接池重建、临时库清理各阶段结果。
- 不再使用忽略错误的 `_ = recoverDatabase(...)`；所有失败均进入结构化错误汇总和服务端日志。
- 只有确认原库名称和连接状态均恢复、Store 连接池可用时，才能向管理员报告“已回滚并恢复服务”。
- 回滚不完整时明确返回“回滚未完成，API 已保持关闭”，附上失败阶段和保留数据库名称；不得泄露连接密码或 DSN。
- 增加 PostgreSQL 故障注入测试，覆盖重命名失败、ALLOW_CONNECTIONS 恢复失败、Store reopen 失败、连续多步失败及 API gate 保持关闭。

**代码证据：** `server/internal/app/postgres_backup.go`、`server/internal/app/store_lifecycle.go`、`server/internal/app/restore_test.go`、`server/internal/app/store_lifecycle_test.go`。


### 3.13 Agent Mihomo 配置校验子进程无超时，可能永久占用配置事务锁（P1，已确认，已修复，待 CI）

复核 Agent 控制面动态路由刷新与配置 Apply 的共用锁后，确认存在可导致配置控制面永久阻塞的生命周期风险：

- `refreshAndApplyCentralRouteExclusions()` 先获取全局 `mihomoConfigApplyMu`，再执行动态主控路由刷新。
- `refreshCentralRouteExclusions()` 在第一个关键路径使用 `exec.Command(mihomoBinaryPath(), "-t", ...).CombinedOutput()` 校验临时配置，没有 `CommandContext` 或外层超时。
- `mergeConfigWithCentralURLLocked()` 在同一配置互斥锁保护下再次通过无超时的 `exec.Command(..., "-t", ...).CombinedOutput()` 校验主控配置。
- `runAgentRouteRefreshLoop(ctx,...)` 虽然接收可取消 context，但同步调用不接收该 context；只有刷新函数返回后才检查 `ctx.Done()`。WebSocket 会话退出时只等待 telemetry publisher，没有等待该路由刷新 goroutine 退出。
- 因此 Mihomo 校验进程若卡住，动态路由刷新会一直持有 `mihomoConfigApplyMu`，后续配置 Apply/回滚也无法获得该锁；连接断开后路由 goroutine 仍可能滞留，快速重连可能累积等待同一锁的 goroutine。

**影响：** 这是配置控制面的活性/资源生命周期风险，不是普通 DNS 超时。正常 DNS lookup 有 5 秒 context，但该上限并不覆盖后续 Mihomo 子进程校验和锁等待。

**修复要求（本 PR 内批量处理）：**
- 为 Mihomo 配置校验、版本自检等可能阻塞的外部命令统一增加明确的最长运行时间，并使用 `exec.CommandContext`。
- 将配置互斥锁改为支持 context 取消的获取方式，或为等待锁设置明确 deadline；会话取消后不得继续执行陈旧刷新任务。
- 路由刷新 goroutine 必须在 WebSocket 会话结束时可取消并被等待退出；不得遗留后台任务。
- 区分命令超时、context 取消和校验失败，超时后不得提交候选配置或提前更新配置 hash；沿用现有 fail-closed/Locked 语义。
- 增加测试：模拟永不返回的 Mihomo 校验命令、等待锁期间取消、WebSocket 断线清理、重连不累积 goroutine，以及 Apply/回滚在超时后仍可取得配置锁。

**修复内容：** 将全局配置锁等待改为可取消的 `TryLock` 轮询；配置锁等待最多 90 秒并尊重会话取消；Mihomo `-t` 校验统一使用 `exec.CommandContext`，最长 45 秒；新内核 `-v` 自检限制为 10 秒；动态路由刷新将会话 context 传入锁等待和校验过程；WebSocket 会话退出时取消并等待路由刷新 goroutine 与遥测 goroutine 全部结束。新增锁取消、校验超时和路由刷新退出回归测试。

**代码证据：** `agent/main.go` 中 `refreshCentralRouteExclusionsContext`、`refreshAndApplyCentralRouteExclusionsContext`、`mergeConfigWithCentralURLLockedContext`、`validateMihomoConfigWithContext`、`runAgentRouteRefreshLoop`、`runAgentWebSocketSession`。


### 3.14 CI 验证覆盖边界（验证缺口，不是产品代码缺陷）

核对当前所有相关工作流后确认：

- `.github/workflows/installer-validation.yml` 已执行 Server 完整 Go 测试、`go vet ./...`、原生二进制构建、PostgreSQL 17 集成路径、安装脚本/ShellCheck、前端 JavaScript 语法检查和 Agent Runtime 测试。
- Agent Standard 与 RouterOS 镜像验证由 `s5m-agent-image.yml` 提供。
- 当前工作流中未发现 `go test -race`；WebSocket、Agent session、Apply 锁、撤权与数据库恢复有大量并发路径，因此缺少 race detector 是验证覆盖缺口，不能等同于已发现数据竞争。
- `.github/workflows/s5m-server-image.yml` 仅有 `workflow_dispatch`，要求提供版本参数；PR 不会自动构建 S5M-Server 的 linux/amd64 + linux/arm64 镜像。Installer Validation 会构建原生 Server 二进制，但不能替代 Docker 多架构镜像构建验证。
- `server-source-release.yml` 只由 `s5m-server-v* ` tag 触发，属于发布工作流；`source-archive-validation.yml` 仅在 source.zip 或其验证器变更时触发，不是每次 PR 的通用门禁。

**本次验证状态：** PR #674 的必需五项检查仍按统一审计门禁执行；Server 多架构镜像没有自动 PR 检查路径，race detector 也没有进入当前必需门禁。没有发布镜像或 Release。

**后续处理：** 完成当前代码缺陷修复批次后，评估为 Server 镜像增加 publish=false 的 PR 构建验证，并为并发关键包增加可控耗时的 race 测试。若新增检查，应明确标为额外验证，不改变既定五项必需门禁，除非用户确认调整。


### 3.15 Browser WebSocket 前后端 RPC 超时不一致，客户端超时不会取消服务端任务（P2，已确认，影响待量化）

核对 `server/web/app.js` 与 `server/internal/app/agent_websocket.go`：

- 浏览器 `sendBrowserWSControl()` 在 15 秒后删除本地 pending request 并 reject Promise。
- Server `runBrowserRPCWorker()` 对同一 RPC 设置 30 秒 context deadline。
- 客户端本地超时只清理 `browserWSRequests` 项，不向 Server 发送取消请求；浏览器 WebSocket 本身保持连接时，服务端 RPC 仍可能继续运行至 30 秒或完成。
- 超时文案要求用户刷新状态并确认任务是否已排队，说明调用方已经考虑结果不确定，但所有 RPC 使用同一客户端超时；慢写操作可能在 UI 已报超时后继续提交。

**影响：** 管理员可能看到超时提示后重复点击，导致重复写请求或重复排队；即使最终状态可恢复，也会增加后台负载并造成操作结果不确定。当前没有证据证明所有写操作都会重复产生副作用，因此先列为 P2，不扩大为数据损坏结论。

**修复/验证要求：**
- 明确读请求、可重试写请求和不可重试写请求的超时契约；客户端等待时间不得短于服务端允许执行时间，或由服务端在客户端取消后立即停止对应 job。
- 对写操作引入/核实幂等键，重复 request_id 不得重复执行副作用。
- 对客户端超时、断线、服务端超时和完成响应竞态增加浏览器/Server 协议测试。
- 慢操作需要明确返回“仍在处理/结果待确认”，不得将本地 Promise 超时描述成服务端操作失败。

**代码证据：** `server/web/app.js` 的 `sendBrowserWSControl`、`server/internal/app/agent_websocket.go` 的 `browserEventsRPCTimeout` 与 `runBrowserRPCWorker`。


### 3.16 JWT 解析器存在可达的内存放大漏洞（P1，已修复于本 PR，待 CI）

依赖与调用链核对确认：

- `server/go.mod` 原先固定 `github.com/golang-jwt/jwt/v5 v5.2.1`。
- `server/internal/app/auth.go` 对每个受保护 HTTP 请求直接解析客户端提供的 `Authorization: Bearer ...`，在数据库查询和用户鉴权前执行 `jwt.Parse`。
- HTTP Server 将 `MaxHeaderBytes` 设置为 1 MiB；原认证中间件没有独立 JWT 长度上限，且认证路由没有登录速率限制。
- CVE-2025-30204 影响 JWT parser 的未验证解析路径，攻击者可通过构造很长的 token 造成额外内存分配。此调用路径由外部请求头直接触发，属于可达风险。

**本 PR 修复：**
- 将 JWT 升级到已包含修复的 `v5.3.1`，同步更新 go.sum。
- 在调用解析器前增加 8 KiB token 长度上限，超限直接返回 401。
- 增加超长 Bearer token 回归测试，验证请求不会进入认证后的 handler。
- 后续以最终 PR head 的 Go 测试和依赖扫描结果确认。

**代码证据：** `server/go.mod`、`server/go.sum`、`server/internal/app/auth.go`、`server/internal/app/router_test.go`。

### 3.17 认证与健康检查数据库查询未绑定请求取消（P2，已修复于本 PR，待 CI）

确认 `Store.UserByUsername()` 是对 `UserByUsernameContext(context.Background(), ...)` 的包装；原 `auth` 中间件和 `handleLogin` 均使用无请求 context 的方法，健康检查也使用无 context 的 `Ping()`。

当客户端断开或请求超时、PostgreSQL 响应迟缓时，这些查询可能继续占用连接池资源，放大管理后台请求排队。

**本 PR 修复：**
- 认证中间件和登录处理改用 `UserByUsernameContext(r.Context(), ...)`。
- 健康检查改用 2 秒 request-scoped `PingContext`。
- 保留已有密码更新等路径的 request context 语义。

**代码证据：** `server/internal/app/auth.go`、`server/internal/app/handlers.go`、`server/internal/app/router.go`、`server/internal/app/store.go`。

### 3.18 管理员凭据初始化通过 psql 命令行参数传递数据库 URL（P2，已确认，未修复）

新 `admin-credentials.sh` 为判断是否存在用户，调用 `psql "$database_url"`。安装器的 `S5M_DATABASE_URL` 是带数据库认证信息的连接 URI，因此完整 URI（可能含数据库密码）会出现在 psql 进程 argv 中；Linux 默认进程列表可能向同机非特权用户暴露命令行参数。

**修复要求：**
- 不将带密码的数据库 URI 作为进程参数传递。
- 改用权限为 0600 的临时 PGPASSFILE，或使用安全的 libpq 环境配置；命令行只保留不含密码的连接参数。
- 增加测试，确保执行 psql 时 argv 不包含数据库密码，并在成功/失败/信号退出时清理临时凭据文件。

**代码证据：** `scripts/lib/admin-credentials.sh`、`scripts/server-installer/30-runtime.sh`。

### 3.19 依赖层安全与工具链升级边界（部分已确认，需 govulncheck）

- `golang-jwt/jwt/v5 v5.2.1` 的可达风险已按 AUDIT-DEP-001 修复到 v5.3.1。
- `pgx/v5 v5.7.2` 低于多个公告列出的修复版本；但其中部分受影响符号属于 PostgreSQL server-side protocol decoder，而本项目通过 pgx stdlib 作为客户端访问本机 PostgreSQL，尚不能仅凭版本号认定漏洞可达。另一个 SQL 注入公告要求启用非默认 simple protocol；当前代码未发现该配置。必须用 `govulncheck` 调用图确认，不应夸大为已验证远程利用。
- `golang.org/x/text v0.21.0` 是间接依赖，存在后续公告，但受影响符号是否由当前调用图触达仍需 govulncheck 证明。
- `golang.org/x/crypto v0.31.0` 的部分公告涉及 SSH 等包；当前业务主要直接使用 bcrypt，需按符号可达性判断。
- `gopkg.in/yaml.v3 v3.0.1` 仍是旧模块路径；建议评估迁移到官方维护的 `go.yaml.in/yaml/v3`，作为维护性升级，不将其误报为已确认 CVE。
- pgx v5.9.2 的 go.mod 要求 Go 1.25；当前 Server 模块声明 Go 1.22，CI/Docker 构建链使用 Go 1.23，原生安装器使用发行版默认 `golang-go` 且设置 `GOTOOLCHAIN=local`。Debian 13 默认仓库提供 Go 1.24 系列，Ubuntu 24.04 的默认 `golang-go` 仍是 1.22；即使 Ubuntu 24.04/26.04 提供版本化 Go 1.25 包，也必须由安装器显式选择。若升级 pgx 至 5.9.2，必须同时更新 Dockerfile、CI、源码发布和 Debian 13/Ubuntu 24.04/26.04 原生工具链安装，不能只改 go.mod。

**后续验证：** 在最终 PR 中增加 `govulncheck`，按可达调用图区分可利用漏洞和仅受影响版本；完成工具链兼容性矩阵后再决定 pgx/x/text 的升级批次。

### 3.20 Agent 默认配置一致性测试的失败原因及修复

PR #674 先前 Agent Runtime CI 失败于 `TestAgentFirstBootDNSDefaultsMatchMasterFailClosedBaseline`。逐字节比较确认，标准 Agent 默认配置与 Master testdata fixture 的唯一差异是第一行注释；DNS、Fake-IP、nameserver-policy、路由和 TUN 配置完全一致。

已在提交 `dbdde7627572de3c3142f2990b3f73dfda7a6ea5` 将 Master fixture 注释对齐到标准 Agent 默认配置，未删除断言、未放宽测试、未修改任何 DNS 语义。需以该提交及后续最新 head 的 Agent Runtime CI 重新验证。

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
| AUDIT-CI-002 | Server 多架构镜像工作流仅手动触发，PR 门禁不构建 Server Docker 镜像；并发关键包未运行 race detector | 验证覆盖缺口，非已确认产品缺陷 | 评估 publish=false 的 PR 镜像构建和针对性 race 测试；当前五项必需门禁保持不变 |
| AUDIT-AUTH-001 | Native 安装器管理员凭据初始化与首次登录改密 | 固定默认密码、psql argv 暴露和凭据状态解析问题均已有修复提交；凭据初始化回归已在前一 Installer Validation 基线通过，最新 SHA 仍待验证。首次登录强制改密仍未实现（见 3.29） | 最新 SHA 验证凭据脚本；确认存量管理员迁移策略后实现首次登录门禁 |
| AUDIT-DB-002 | PostgreSQL 恢复全流程故障注入 | 回滚错误聚合 helper 与单元测试已存在；缺口是完整恢复路径的阶段性故障注入、数据库重命名/连接开关组合、进程重启恢复和 PostgreSQL 17 集成覆盖 | 不重写已有 helper；补齐端到端故障注入和恢复状态报告测试 |
| AUDIT-UX-002 | 已知 Agent 注册 HTTP 403 仍暴露绑定密钥排障细节 | 已确认并已修复，待 CI | 精确文案及敏感细节禁止项回归测试已加入 |
| AUDIT-SMARTDNS-001 | 部署脚本保留旧镜像/旧配置迁移，Agent 模板注释和测试夹具保留旧名称 | 已确认并已清理，待 CI | 删除无迁移需求的兼容分支并更新部署契约测试 |
| AUDIT-STATUS-001 | Agent 列表 API 和前端状态对象仍保留独立 registered 字段 | 已确认并已修复，待 CI | 后端响应和前端状态对象只保留 authorized |
| AUDIT-STATUS-002 | 代理授权选择器展示未授权设备，且仍使用“已注册”措辞 | 已确认并已修复，待 CI | 仅列出 authorized=true 的设备并统一文案 |
| AUDIT-ARCH-001 | Agent 主入口文件过大 | 维护性风险，非已确认缺陷 | 评估是否影响审计/测试，不做无必要重构 |
| AUDIT-PROC-001 | Agent Mihomo 动态路由与配置 Apply 使用无超时的校验子进程，并持有全局配置锁；路由刷新 goroutine 未在会话退出时等待结束 | P1，已确认并已修复，待 CI | 验证 45 秒子进程 deadline、90 秒可取消锁等待、断线清理和重连不累积 goroutine |
| AUDIT-WS-001 | 长连接和慢 RPC 交互 | 需要更深入审计 | 检查读写协程、事件队列、锁顺序、断线清理和重连 |
| AUDIT-WS-002 | Browser RPC deadline 与取消语义 | 入队 deadline、36 秒客户端等待、过期写任务不执行、迟到响应抑制及执行中 handler 超时即时回报已提交；断线取消、前序读取屏障和幂等竞态仍待补测/CI | 补齐断线/屏障/幂等测试，以最新 SHA CI 结果销项 |
| AUDIT-DB-001 | 数据库恢复事务/锁/清理 | 需要更深入审计 | 覆盖每个失败分支及并发恢复测试 |
| AUDIT-UI-001 | 后台页面加载性能 | 六页面/主题/视口隔离浏览器验收已通过；真实性能基线仍未完成，缺少真实 Server 请求瀑布、首屏 API/WS RPC 数量与耗时、DOM/计算和慢查询测量 | 做不触碰生产的本地/CI 受控性能测量，定位后再批量优化 |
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

第一轮确认了当前 main 的 CI 基线通过，并初步核对了 Agent 控制面网络、WebSocket 资源边界、PostgreSQL 迁移/恢复和 DNS 默认模板。第二轮沿 Native 安装器到登录认证链路确认 AUDIT-AUTH-001：空密码会回落到公开固定管理员密码，且没有服务端强制首次改密门禁；沿 PostgreSQL 恢复失败路径确认 AUDIT-DB-002：部分回滚错误被丢弃，可能误报回滚成功；沿 Agent Mihomo 配置路径确认 AUDIT-PROC-001：无超时的配置校验子进程可能长期占用全局 Apply 锁，路由刷新 goroutine 也未被完整回收。三项均尚未修复；同时确认 JWT v5.2.1 的超长 token 内存放大路径可由未认证 Authorization header 触发，已在本 PR 升级 JWT 并增加 8 KiB 限制；认证/登录/健康检查的数据库调用也改为请求取消感知。另发现管理员凭据 helper 将带密码数据库 URI 放入 psql argv，以及 pgx/x-text 依赖公告的可达性和 Go 1.25 工具链兼容问题，仍待处理。全仓逐模块审计仍未完成，当前 CI 通过不能解释为安全验收。

本报告是持续更新的审计台账，不是最终验收报告。


### 3.21 管理后台浏览器验收覆盖扩展（已提交，最新 CI 待验证）

为处理管理后台首屏慢、主题/响应式差异及页面初始化回归风险，新增独立 Chromium 验收工作流与隔离测试夹具：

- 工作流：`.github/workflows/admin-browser-acceptance.yml`，Ubuntu 24.04、Node 22、Playwright 1.56.1、Chromium；测试静态 `server/web`，不连接生产 API/数据库/Agent。
- 页面覆盖：系统概览、代理管理、节点设备管理、配置管理、Mihomo 模板、系统运维。
- 组合覆盖：桌面/平板/手机三个视口 × light/dark/soft/ocean 四主题 × 六页面，目标 72 个页面状态。
- 隔离流程：模拟登录 401 和成功登录、ticket REST、浏览器 WebSocket RPC；检查页面标题、主题属性、CSS 文件加载、横向溢出、页面错误和请求失败，并保存截图。
- 该套件验证的是页面壳、页面导航和模拟 API/RPC 接口契约，不是完整业务 E2E，也不测真实数据库、真实 Agent 或生产网络。

**运行记录：**
- 首次登录页 smoke：提交 `fad1aaf9868eb8e2d5be49dbfe83613dd5ee2cfd`，run [52125795640](https://github.com/Tony855/S5M-Master/actions/runs/52125795640) success；只覆盖登录页，不能视为六页面验收。
- 六页面测试中间提交 `23a734145eb3b5d75fceebfadbb51f5f2cc676d8`：浏览器 run [52127206500](https://github.com/Tony855/S5M-Master/actions/runs/52127206500) failure；Server CI run [52127206409](https://github.com/Tony855/S5M-Master/actions/runs/52127206409) success。失败日志显示 12 个视口/主题组合均在等待“实时通道已连接”时超时，六个页面检查未能开始。
- 后续提交 `04fa4c22629fdf825392a750e012944e7038792b`：浏览器 run [52127229890](https://github.com/Tony855/S5M-Master/actions/runs/52127229890) 已完成并失败，日志仍显示相同 WebSocket 等待超时；Server CI run [52127229928](https://github.com/Tony855/S5M-Master/actions/runs/52127229928) 在最近一次查询时仍未完成。
- 针对 URL 拦截匹配，将 WebSocket route matcher 从正则改为 Playwright URL glob；修复提交 `cfc31acaed9140979f060184e2d4634ab5c3747f`。该 SHA 的浏览器 run [52127714907](https://github.com/Tony855/S5M-Master/actions/runs/52127714907) 已启动，正在安装 Chromium；Server CI run [52127715025](https://github.com/Tony855/S5M-Master/actions/runs/52127715025) 最近一次查询仍为 pending。尚无该 SHA 的通过证据。

**当前判断：** 浏览器验收基础设施和测试脚本已提交；六页面验收仍未通过。下一步以 `cfc31ac` 最新 head 的真实 CI 结果为准；若仍失败，读取新日志定位 WebSocket handler、ticket/认证或消息协议的具体差异，不再仅靠猜测调整 matcher。不得将旧 SHA 成功结果套用于新 SHA，不得将 mock 浏览器测试描述为真实 Agent/生产验收。


### 3.22 两项 CI 阻塞的诊断补强（测试夹具修复提交，待 CI）

- Agent Runtime run [52113123565](https://github.com/Tony855/S5M-Master/actions/runs/52113123565) 的失败 Job Validate S5M-Agent runtime 中，Server/Installer 与 PostgreSQL runner 均通过；失败集中在 Exercise standard and RouterOS s6 Mihomo service lifecycle。日志首个错误是 s6-svwait 无法读取 supervise/status；后续 getcwd 和 stub 文件缺失是测试 trap 清理临时目录后的次生错误。测试夹具增加对 supervise/status 的有界等待和 supervisor 退出诊断；未修改 Agent 生产服务脚本。
- Browser Acceptance 的旧日志只表明登录后未进入 connected 状态，不能确认是 URL 匹配、ticket、握手还是前端事件处理。测试夹具增加 WebSocket route 是否命中、浏览器 WebSocket open/close、收发帧、错误和当前 UI 状态诊断；不绕过 connected 断言、不放宽页面检查。
- 本批变更只增强诊断并消除已确认的 s6 status 初始化竞态，必须以新提交的 Browser Acceptance 与 Agent Runtime CI 结果确认；不得将其标记为产品缺陷修复或验收通过。


### 3.23 Browser Acceptance WebSocket mock 路由未命中（测试夹具缺陷，已修复，待新 SHA CI）

- Browser Acceptance run `52128780040` 的 Chromium 日志显示，12 个 viewport/theme 组合均停在登录后的实时通道连接断言，六个业务页面尚未开始验收。
- 新增诊断给出了明确证据：`routeMatched=false`；浏览器尝试连接 `/api/v1/events/ws?ticket=...`，每次握手均收到静态 Python HTTP server 的 `404`；WebSocket 未 open、未发送/接收任何帧。HTTP 登录和 ticket mock 已成功，页面已进入后台，界面持续显示“实时通道重连中”。
- 根因定位在测试脚本的 Playwright WebSocket URL glob：`**/api/v1/events/ws?ticket=*` 将查询分隔符与 glob 的 `?` 通配语义混用，导致 route handler 未匹配，连接落到只托管静态资源的 Python server 并返回 404。这是浏览器验收 mock 路由问题；当前日志不能据此判定真实 Server WebSocket handler 或生产实时通道有故障。
- 已在 `scripts/tests/admin-browser-smoke.test.js` 将 matcher 改为 endpoint 前缀 `**/api/v1/events/ws*`，并在 handler 内额外断言 URL pathname 精确为 `/api/v1/events/ws` 且 ticket 查询参数非空；保留原有 connected 状态断言、六页面、四主题、三视口和无横向溢出检查，没有跳过或放宽验收。
- 修复提交：`7adfd32202d731d1aff95579122dfc6e1e748d32`。该提交触发 Browser Acceptance run `52129397652` 与 S5M-Server CI run `52129397794`；本次台帐更新时两者均为 in_progress，尚不能标记通过。
- 先前基线结果：Agent Runtime run `52128773954` success；Agent standard/RouterOS image build validation run `52128773934` success（Stage/Promote/Release 均 skipped）；Server/PostgreSQL 17 run `52128780063` success。新修复 SHA 仍须等待其对应 CI，不得复用旧 SHA 结果。
- 未修改生产 WebSocket 实现，未部署、未发布镜像、未创建 Release、未操作真实 Agent。


### 3.24 管理员凭据初始化将数据库密码暴露在 psql argv（P2，已修复，待最新 SHA CI）

- 沿 `scripts/server-installer/30-runtime.sh` 到 `scripts/lib/admin-credentials.sh` 追踪确认：安装器把 `S5M_DATABASE_URL` 传给凭据初始化函数；原实现将完整 PostgreSQL URI 直接作为 `psql "$database_url"` 参数执行。URI 含密码时，密码会进入 psql 进程参数列表，可能被同机具备进程信息读取权限的用户通过进程列表或 `/proc` 观察到。
- 该问题不等于远程未认证漏洞；风险边界是同机进程信息可见性，但属于不必要的凭据暴露。此前 3.18 已登记，现完成代码修复。
- 修复方案：在隔离子 shell 中解析 PostgreSQL URI；把 percent-decoded 密码写入随机临时 `PGPASSFILE`，文件权限设为 0600；传给 `psql` 的 URI 去除密码但保留用户名、主机、端口、数据库和连接查询参数；通过 EXIT trap 在成功、查询失败或子 shell 退出时删除临时密码文件。解析失败或无法确认数据库状态时继续 fail closed。
- 回归测试增强：使用带 percent-encoded 用户名、密码特殊字符、非默认端口及 sslmode 查询参数的连接 URI；检查 psql argv 不含密码、参数 URI 已去除密码、PGPASSFILE 权限为 0600、pgpass 转义内容正确，并检查 helper 返回后临时文件已清理。既有数据库状态判断、随机初始管理员密码、升级保留和失败 fail-closed 测试保持不变。
- 代码提交：helper `60e4edd048931a1b7356bc78bfbbab731709c57e`；回归测试最终提交 `37e7daecd96216ef6883622b81491b9cc9a697dc`。中间提交 `0e79768` 与 `b2fde74` 是实现/测试的分步提交，不作为最终验收 SHA。
- 最新提交触发 S5M-Server CI run `52129689993` 和 Installer Validation run `52129690031`；本次台帐更新时两者仍 pending，不能标记通过。此前 run `52129656010` / `52129655983` 对应较早中间 SHA，不能替代最终提交验证。


### 3.25 Browser WebSocket mock 第二轮定位（首轮 matcher 修复无效；第二轮修订待 CI）

- Browser Acceptance run `52129397652` 在提交 `7adfd322` 后仍出现与上一轮完全相同的 `routeMatched=false` 和静态服务器 404。由此确认：3.23 中“查询字符串 glob 的 `?` 语义是根因”这一初步假设不足以解释故障；仅扩大 glob 匹配范围没有效果，不能把首轮修改视为修复。
- 对照 Playwright 官方 API 文档，`page.routeWebSocket` 仅接管注册后创建的 WebSocket；文档建议在创建页面前注册。虽然原脚本是在 `page.goto` 前注册，但为消除页面级注册时序和字符串 glob 两个变量，本轮进一步调整为：在创建 page 之前调用 `browserContext.routeWebSocket`，使用 URL predicate 精确匹配 `pathname === '/api/v1/events/ws'` 且 query 中存在 ticket。
- 修订提交：`010d50b84db182ce735a9a701dfa8e9b62258fce`。Browser Acceptance run `52129811045` 已启动；S5M-Server CI run `52129811017` 已排队/启动。本台帐更新时尚无最终结果。
- 当前结论：真实 Server 路由已核对存在（`router.go` 注册 `GET /api/v1/events/ws`）；失败仍局限于静态 UI 验收环境的 WebSocket mock 未接管连接。必须等待第二轮 CI 日志；若仍失败，下一步应检查 Playwright 1.56.1 的 WebSocketRoute 能力和静态服务器/浏览器上下文隔离配置，不能继续仅靠变更 glob。
- Playwright 官方说明：Page 与 BrowserContext 均提供 `routeWebSocket`，并明确要求路由在目标 WebSocket 创建前安装；BrowserContext 版本可在创建页面前覆盖该 context 中的页面。参考：<https://playwright.dev/docs/api/class-page>、<https://playwright.dev/docs/api/class-browsercontext>。


### 3.26 Browser Acceptance 第二轮修复结果与管理员凭据脚本损坏（已定位并修复，最新 CI 待验证）

**Browser Acceptance：**
- 修复提交 `010d50b84db182ce735a9a701dfa8e9b62258fce` 对应 run [52129811045](https://github.com/Tony855/S5M-Master/actions/runs/52129811045)，结果 `completed / success`。
- Chromium 141 / Playwright 环境安装成功；登录 401/成功、ticket REST、WebSocket mock/RPC 均通过。
- 六个管理页面 × 四种主题 × 三种视口，共 72 个页面状态全部通过；无页面脚本异常、无失败请求、无横向溢出。
- 该项仅验证隔离静态 UI 与模拟 API/RPC，不代表真实 Server/Agent 生产端到端验收。AUDIT-BROWSER-001 可标记为“测试夹具修复完成、隔离浏览器 CI 通过”。

**Installer Validation 新阻断：**
- dev HEAD `3e8628364ca4d365d1d52eeecb76f69dd3348f95` 对应 Installer Validation run [52129860120](https://github.com/Tony855/S5M-Master/actions/runs/52129860120) 失败。
- Agent runtime 与 PostgreSQL 17 jobs 均成功；Native Server installer job 在 `Test initial admin credential generation and recovery` 阶段调用 Shell 时失败：`scripts/lib/admin-credentials.sh: line 300: unexpected EOF while looking for matching `"``。
- 复核文件发现凭据 helper 的有效函数在第 178 行已闭合，但其后又残留两段重复/截断代码（约 179–302 行），导致 shell 语法错误。此为凭据脚本文件内容损坏，不是管理员首次登录强制改密逻辑导致。
- 已删除闭合函数之后的重复损坏尾部，仅保留完整函数实现。修复提交：`151683e4205050c9ddae65666b9a8642889204ab`。必须以该 SHA 的 Installer Validation 重新运行，并确认凭据安全回归测试通过；本次不能提前标记已验证。
- 同次 Agent image workflow [52129860104](https://github.com/Tony855/S5M-Master/actions/runs/52129860104)：Agent Go/runtime、标准与 RouterOS 镜像构建验证成功；Stage、Promote、Release jobs 全部 skipped，未发布镜像、未创建 Release。

**当前约束与下一步：**
- 继续只在 `dev` 批量修复；不部署、不发布、不操作真实 Agent，不主动合并 `main`。
- 先以修复提交的最新 SHA 收敛 Installer Validation；再处理仍未闭环的凭据初始化回归、PostgreSQL 恢复错误聚合、WebSocket 生产生命周期/慢 RPC、管理后台真实首屏性能与 CSS computed-style、设备规模压测等项目。
- 不重复修改已通过的 Browser mock 路由；不把隔离 UI 验收等同于真实后端端到端验收。


### 3.27 Installer 凭据初始化状态解析缺陷（二次复核发现，已修复，最新 CI 待验证）

- 在修复 3.26 的重复损坏尾部后，继续逐行复核 ensure_admin_credentials，发现数据库状态查询输出两行（users 表是否存在、是否已有用户），但调用方使用单次 Bash read 读取两行。read 只消费第一行，第二个状态可能为空，导致 case "$admin_exists" 进入未知状态分支，首次安装/空用户表初始化不能正确继续。
- 已将状态读取改为 mapfile -t，并强制检查结果恰好为两行；缺失或额外输出均 fail closed，不生成、不覆盖凭据。
- 修复提交：2c11cad66cdc4ba6ec394d3caf9731d4ba7eba49。
- 既有测试 scripts/tests/server-installer-admin-credentials.sh 已覆盖 fresh database、已有用户、空用户表、数据库查询失败、PGPASSFILE 权限/清理及显式密码。该回归测试应能捕获本问题；必须等待该修复 SHA 对应 Installer Validation 结果确认。
- 151683e 的语法修复 CI 尚未开始执行有效 job（对应 run 52130694784 当前 jobs 列表为空），不能作为通过证据。其后 2c11cad 是更新的代码 SHA，所有验证必须以最新提交为准。
- 当前处理顺序：先收敛本项 Installer 验收；不要把脚本语法通过等同于凭据初始化逻辑通过；之后继续 PostgreSQL 恢复故障注入与 WebSocket 生产链路审计。


### 3.28 凭据初始化异常输出回归用例修正（已提交，最新 SHA CI 待验证）

- 继续检查 3.27 新增的 malformed database output 测试时，发现测试 mock 的 printf 格式字符串把换行写成了字面量 `\\n`，并未真正向标准输出追加第二行。旧用例虽然会因单行内容不符合预期而失败关闭，但没有准确模拟“两行后再出现第三行”的异常输出场景。
- 已修正为真实换行输出，使 mock 在 `false/false` 状态后追加独立第三行；`ensure_admin_credentials` 的 `mapfile` 行数检查应拒绝该状态，且不得生成凭据文件。
- 修复提交：`2ac969eca68b1d5248dbe1562d6f4bdcd09849a0`。
- 该 SHA 自动触发 Installer Validation run `52131334345` 与 S5M-Server CI run `52131334330`；本次台帐更新时两者均 pending，尚无通过结论。此前 `f19078f` Installer Validation `52131024132` 仍在运行，但不覆盖本次最新测试修正。
- 当前 `dev` 相对 `main` ahead 99 / behind 1；未合并、未部署。
- Agent 标准与 RouterOS 镜像构建验证 run `52130923802` 成功；Agent runtime 与两种镜像验证 job 均 success，Stage、Promote、Release 和离线归档发布 job 均 skipped，未发布镜像或 Release。
- 本项只修正回归测试夹具，不代表凭据初始化逻辑已经通过；必须以 `2ac969e` 对应 CI 的实际结果销项。


### 3.29 首次登录改密门禁与 Browser RPC 超时语义复核（缺陷已确认，待批量修复）

**管理员首次登录强制改密：**
- 对当前 dev 的迁移目录、用户 Store、登录 handler、认证 middleware 和 Browser WebSocket RPC 入口进行交叉检查：迁移最新到 `00020_template_history_profile_identity.sql`，users 表/用户模型没有 `must_change_password` 持久字段；`handleLogin` 验证密码后直接签发完整 token；`requireAdmin` 仅校验角色；WebSocket ticket/连接与 RPC 也没有首次改密状态门禁。
- 已有自愿改密 handler 与 UI，改密后通过 `auth_version` 撤销旧 token/其他管理连接，但不能代替首次登录强制门禁。当前用户可以首次登录后不改密码而直接使用管理功能，属于确认的 P1 缺陷。
- 修复应增加持久化状态、登录响应标志、REST middleware 与 WebSocket ticket/RPC 双重门禁；只允许完成密码修改的最小认证路径通过；成功改密时原子清除标志并递增 auth_version，撤销旧凭证。需要覆盖直接 REST、已有 WS、重新签发 ticket、密码修改并发和数据库迁移测试。
- 仍需明确既有已部署管理员账号的迁移策略；不能默认把所有现有管理员标记为必须改密，也不能擅自跳过可能需要强制改密的账号。此前用户已明确要求“管理员首次登录需要修改密码”，但没有确定现有存量账号是否一并纳入。

**Browser WebSocket RPC 超时：**
- `server/web/app.js` 的浏览器请求 Promise 当前在 15 秒后删除 request_id 并向 UI 返回超时；服务端 `browserEventsRPCTimeout` 为 30 秒，且服务端计时在 worker 开始执行 job 时才启动，未覆盖 RPC 队列等待和写操作等待前序读取任务的时间。
- 结果是浏览器可能先提示超时并丢弃 request_id，而服务端仍继续执行写操作，稍后返回的结果无法关联到原 Promise；这会造成用户不确定操作是否已提交。仅把客户端超时改成 30/35 秒不足以覆盖排队时间。
- 已提交首批修复（提交见 3.30）：RPC job 在入队时创建带 deadline 的 context；该 deadline 覆盖队列等待、前序读取任务屏障、每连接读取 slot、全局 RPC slot 和 handler 执行。过期且尚未开始的 job 不执行副作用；超时结果明确返回“操作结果尚未确认”，避免将客户端本地超时误报为服务端操作失败。
- 运行中的 handler 收到同一个 job context，支持通过请求 context 取消数据库/业务操作；客户端等待窗口调整为 36 秒，给服务端 30 秒完整 deadline 与有界响应写入留出余量。
- 已新增“全局 RPC slot 被占满时，排队写操作过期后不得执行”的 WebSocket 回归测试；仍须由最新 SHA 的 Go/Installer CI 验证，并补充前序读取屏障、连接断开和 handler 取消竞态测试。

**PostgreSQL restore 进度修正：**
- 当前 `postgres_backup.go` 已存在 `rollbackPostgresRestore` 错误聚合 helper，使用 `errors.Join` 尝试全部补偿步骤，任一失败时不 reopen Store；`restore_test.go` 已有 helper 级失败聚合、Store 保持关闭、成功后 reopen 和 reopen 失败测试。
- 因此“回滚错误聚合逻辑完全未实现”这一旧台帐表述已过时；准确剩余项是完整恢复流程的逐阶段故障注入、数据库重命名/连接开关失败组合、进程重启恢复与真实 PostgreSQL 17 整体回归，不能重复重写已有 helper。

**验证边界：**
- 最新代码提交（包含本次台帐更新）为 `c3aa1dfcbb152ebf1eb17ddc2adc0e863190f094`；`dev` 相对 `main` ahead 101 / behind 1。
- Installer Validation run `52131372660` 正在执行，head SHA 为 `c3aa1df`；S5M-Server CI run `52131334330` 正在执行，head SHA 为 `2ac969e`。不同 SHA 的结果不可互相替代。
- Agent runtime/standard/RouterOS build run `52131372641` 已成功；Stage、Promote、Release 与离线归档发布步骤必须保持 skipped，不执行镜像发布。


### 3.30 Browser WebSocket RPC 全链路 deadline 首批修复（已提交，CI 待验证）

- 服务端文件：`server/internal/app/agent_websocket.go`。新增 job context、cancel 和 enqueue timestamp；`enqueueBrowserRPC` 在消息入队前即创建 30 秒 deadline，不再等 worker 获得全局 slot 后才开始计时。
- 同一 deadline 覆盖：队列等待、写操作等待先前只读任务结束、每连接只读并发 slot 等待、全局 RPC slot 等待及 handler 执行。过期 job 在获得执行资格前会被丢弃，不会启动写副作用；handler 使用 job context，使支持 request context 的数据库和业务调用可被取消。
- 服务端超时会返回明确的“操作结果尚未确认”错误；不会把超时描述为写操作一定失败。慢 RPC 日志增加从入队到结束的总耗时。
- 浏览器文件：`server/web/app.js`。本地 pending Promise 等待时间由 15 秒调整为 36 秒，覆盖服务端 30 秒全链路 deadline 和最多 5 秒的响应写入上限。
- 新增 `TestBrowserRPCDeadlineIncludesGlobalSlotWait`：占满全局 RPC slot，令排队写任务短 deadline 过期，断言收到超时结果且副作用执行次数为零。
- 代码提交顺序：服务端 `83043bb04020b541e201f3a54087ae65e78b5a12`；浏览器等待窗口 `669696e692c7df6407c2a057bfe76e6cc2ffc8a5`；slot 等待回归测试 `b131a33a14ea435730d2f7d255f3e9f8fbb36bbc`。后续验证以包含上述全部提交的最新 dev HEAD 为准。
- 当前状态：代码已提交，尚未取得最新 SHA 的 CI 结果；该测试只覆盖全局 slot 等待，不代表所有断线、前序读取屏障、handler 取消及幂等竞态已覆盖。
- 不部署、不发布镜像、不操作真实 Agent；不合并 main。


### 3.31 最新批量修复 CI 状态快照（2026-12-27 UTC）

- 当前 `dev` HEAD：`8823f27aff890db7aac604c108833d61462c9918`；该 SHA 包含 RPC 服务端 deadline、浏览器 36 秒等待、slot 等待回归测试及本台帐更新。
- 最新 HEAD Installer Validation run `52132396988`：pending，尚未生成 jobs；Agent image workflow `52132396955`：queued。该镜像工作流仅做验证，发布/晋级/Release 不得执行。
- RPC 服务端提交 `83043bb` 的 S5M-Server CI run `52132255993`：in_progress；其后的浏览器等待调整 SHA `669696e` 对应 Admin Browser Acceptance run `52132307999`：completed/success。该浏览器验收是静态 UI + mock API/RPC，不等于真实 Server/Agent E2E。
- 含新增 slot deadline 测试的 SHA `b131a33`：Installer Validation run `52132314917` in_progress（Agent runtime、PostgreSQL 17、native installer 三个 jobs 均已启动）；S5M-Server CI run `52132314962` pending。后续 `8823f27` 为台帐文档提交，不能将 `b131a33` 的 CI 结果直接标记为最新 HEAD 完整通过。
- 前一基线 Installer Validation run `52131372660`（SHA `c3aa1df`）的三个 jobs 均 success；它只证明该旧 SHA 的安装器/PG/Agent 测试通过。
- 当前不合并 main、不部署、不发布镜像、不创建 Release、不操作真实 Agent。

### 3.32 Browser RPC 超时后迟到响应竞态修复（已提交，最新 CI 待验证）

- 复核 3.30 首批实现后发现：如果 handler 内部调用不能及时响应 context cancellation 的下游操作，handler 可能在 job deadline 之后才返回；旧响应封装会照常写回业务结果，而 worker 随后又写一条 timeout/unknown-outcome 结果，造成同一个 request_id 收到两条结果。
- 已在 `runBrowserHTTPHandler` 的统一响应出口检查 `req.Context().Err()`；请求已取消或超时则抑制迟到响应，由 worker 在 deadline 场景统一发送唯一的“操作结果尚未确认”响应；连接断开时不再尝试发送已无接收方的结果。
- 新增 `TestBrowserRPCLateHandlerResponseIsSuppressed`：传入已取消请求 context，执行会正常写入 200 JSON 的 handler，断言 handler 被调用但 WebSocket 不收到迟到 `request.result`。
- 修复提交 `81fa346edd71b5fdb5f39187aeabe937bce87745`；回归测试提交 `576104dc260ba018a97ff38e31fc66bf889e18e3`。最新 dev HEAD 为 `576104dc260ba018a97ff38e31fc66bf889e18e3`，其 S5M-Server CI run `52132919179` 与 Installer Validation run `52132919160` 均 pending；此前 `81fa346` 对应 run 已被后续提交取消，不得视为通过。
- 相关前置验证：`b131a33` 的 Installer Validation run `52132314917` 已完成 success（Agent runtime、PostgreSQL 17、native installer 三个 job 全部通过）；同 SHA 的 Server CI run `52132314962` 仍 in_progress。`83043bb` 的 Server CI run `52132255993` 已 success，但不包含后续测试与迟到响应修复。
- 当前限制：仍需补充 WebSocket 断线后执行中 handler 的取消测试、前序读取屏障过期测试，以及非幂等写操作的重试/结果查询语义测试。不能仅凭本次测试宣称所有超时竞态已解决。
- 未部署、未发布镜像、未操作真实 Agent、未合并 main。


### 3.33 Browser RPC 执行中 handler 超时即时回报（代码与回归测试已提交，CI 待验证）

- 继续检查 3.30–3.32 后发现：虽然迟到响应已被抑制，但 worker 仍同步调用 handler；若 handler 内部下游调用忽略取消并长时间阻塞，worker 只能等 handler 返回后才发送超时结果，浏览器会持续等待，30 秒 deadline 失去及时反馈意义。
- 将 handler 执行放入受控 goroutine；worker 在 job deadline 到达时立即发送唯一的“操作结果尚未确认”响应，并取消 job context。为避免超时后放行新的写操作，worker 仍持有全局 RPC slot 和当前连接的顺序屏障，直到 handler 真正退出；handler 后续返回时由统一响应出口抑制迟到结果。
- 新增 `TestBrowserRPCDeadlineReportsWhileHandlerIsStillRunning`：故意让 handler 忽略 context 并阻塞，断言 deadline 到达时客户端先收到 unknown-outcome；释放 handler 后断言只收到一条结果，且 handler 只执行一次。
- 本次代码、测试和台帐在同一提交批次中更新；必须以新 SHA 的 S5M-Server CI 与 Installer Validation 结果验证。若下游调用永久不返回，worker 仍会保留该 slot/顺序屏障，不会错误地并发执行后续写操作；这属于有意的 fail-safe 行为，后续仍需检查服务级 shutdown 与 goroutine 生命周期。
- 不部署、不发布镜像、不操作真实 Agent、不合并 main。


### 3.34 Browser RPC deadline 重复超时响应修复（CI 失败定位后已提交，最新 SHA 待验证）

- 最新 SHA `542d57f` 的 S5M-Server CI 与 Installer Validation 均失败。读取两条失败 job 的原始日志，确认两者是同一个 Go 回归测试失败：`TestBrowserRPCDeadlineReportsWhileHandlerIsStillRunning`。不是 PostgreSQL 服务启动、安装器 shell 或 Agent Runtime 的失败。
- 根因：worker 在 handler 仍运行时首次发送 deadline/unknown-outcome；handler 退出后 worker 再次调用 `finishExpired`，由于该函数没有每个 job 的一次性发送保护，同一 `request_id` 又发送第二条 timeout 响应。测试准确捕获了重复响应。
- 为每个 `browserRPCJob` 增加共享的 `sync.Once` 超时响应门闩。job 在创建时初始化；所有 job 副本共享同一个门闩，保证 worker、读取 slot 等路径最多发送一次超时结果。保留 handler 真正退出前不释放全局 slot/顺序屏障的 fail-safe 约束。
- 本修复仅针对日志中已证实的失败根因；必须以本提交新 SHA 的 S5M-Server CI 和 Installer Validation 重新验证。未将旧 SHA 的任何成功结果挪作本次验证。
- 本轮 `542d57f` 的 Agent Runtime、标准镜像和 RouterOS 镜像验证 job 已成功；发布/暂存/晋级/Release 全部 skipped，未发布镜像。
- 不部署、不操作真实 Agent、不合并 main。


### 3.35 Browser WebSocket 断开时 RPC 取消回归覆盖（已提交，最新 SHA CI 待验证）

- 在现有 runBrowserRPCWorker 执行模型基础上补充断连回归测试：模拟一个正在执行、会等待请求 context 取消的只读 handler；随后向同一连接队列加入写操作，再取消浏览器连接 context。
- 测试验证断连会取消正在执行 handler 的 context、使 per-connection worker 退出、阻止队列中的写操作启动，并在 handler 合作退出后释放全局 RPC slot。
- 新增测试 TestBrowserRPCDisconnectCancelsHandlerAndQueuedWrites，提交 a6cd2819baa304cdb918967156013b3402fcc85f。
- 本用例只覆盖 handler 遵守 context 取消时的断连路径；不能证明忽略 context 的永久阻塞 handler 可被 Go 强制终止。当前设计仍会保留全局 slot/顺序屏障直到 handler 真正退出，以防超时后并发执行另一项写操作；永久阻塞 handler 的资源隔离/熔断策略仍需单独评估。
- 必须以包含该测试的最新 dev SHA 对应 CI 结果验收；不复用 b620dd2 的旧 SHA 成功结果。未部署、未发布镜像、未操作真实 Agent，未合并 main。



### 3.36 管理员首次登录强制改密门禁复核与存量账号策略确认（缺陷确认，待实现）

- 以当前 dev 代码复核 `domain.User`、数据库用户结构、`ensureAdmin`、`handleLogin`、`auth`、`requireAdmin`、浏览器 Ticket、WebSocket RPC 和现有密码修改 handler：没有 `must_change_password` 等持久化状态；登录成功后直接签发完整 JWT；REST 中间件只校验用户有效性、auth_version 和管理员角色；WebSocket Ticket/RPC 也未检查首次改密状态。
- 因此当前实现**没有管理员首次登录强制改密功能**。现有 `PUT /api/v1/auth/password` 是普通登录后的主动改密流程，不能代替首次登录门禁。该问题仍为 P1，未修复。
- 用户已明确产品策略：新初始化的管理员首次登录必须修改密码；已部署、已存在的管理员账号不因本功能上线而被统一强制改密。实现时必须保证数据库迁移对既有行使用“不要求首次改密”的默认值，仅在新管理员初始化路径显式设置为 true；禁止把存量管理员批量标记为 true。
- 后续修复需覆盖：用户表迁移和 domain/store 字段；首次管理员创建标志；登录响应仅返回受限改密会话/标志而非完整管理会话；REST 中间件限制非改密 API；WebSocket Ticket 与既有连接 RPC 双重拒绝；仅允许首次改密接口通过；密码更新与清除标志、递增 auth_version 在同一事务中原子完成；成功后撤销旧 Token/连接；并发改密、旧 Token、直接 REST、WS ticket、RPC bypass、迁移既有用户和新初始化用户的集成测试。
- 当前代码中安装器会生成随机初始密码这一点不能替代用户明确要求的首次登录强制改密；不能以“密码随机”或“用户可以主动改密”为由关闭本项。
- 本次最新前置代码 SHA `f9bfbe09614b4b01a944547e8e871b6e842b8d75` 的 Installer Validation run `52135023863` 已全部成功（原生安装器、PostgreSQL 17 测试、Agent Runtime 三个 jobs success）；同 SHA 的 Agent 构建验证 run `52135023871` success；断线取消测试代码 SHA `a6cd2819baa304cdb918967156013b3402fcc85f` 的 S5M-Server CI run `52135000538` 和 Installer Validation run `52135000691` 均 success。以上仅验证对应旧 SHA，不包含本条文档更新，也不代表首次改密功能已实现。
- 本条仅记录复核结论与用户确认的存量账号策略；没有改变业务代码、没有部署、没有发布镜像、没有合并 main。


### 3.37 统一批量跟进状态校正（2026-12-27）

**当前基线与 CI：**
- 当前 dev HEAD：`8178c8e6f0b8223612edf9dc500fed5c2e12ed85`。
- Installer Validation run `52135942036` 已完成，原生安装器、Agent Runtime、PostgreSQL 17 三个 job 全部 success。
- Agent 构建验证 run `52135942059` 已完成，Agent 源码/生命周期/host-isolation、Standard Image、RouterOS Image 三个验证 job 全部 success。
- 镜像 Stage、Promote、Release 与离线归档任务均 skipped；没有发布镜像或 Release。
- 上述结果只验证当前 HEAD 的既有代码，不代表本台帐中尚未实现的功能已经完成。

**存量管理员首次改密策略纠正：**
- 用户已明确确认：仅新初始化的管理员首次登录必须修改密码；本功能上线前已存在的管理员账号不得被统一标记为强制改密。
- 因此 3.36 中“仍需明确存量策略”的描述作废。迁移必须使用 `NOT NULL DEFAULT false` 保持所有既有用户原状；仅新初始化管理员创建路径显式设置 `must_change_password=true`。不得在迁移中批量更新存量管理员。
- P1 首次登录改密功能仍未实现。必须在同一完整批次中处理 schema/domain/store、初始化管理员、受限登录会话、REST middleware、WebSocket Ticket、既有 WebSocket RPC、前端强制改密流程和集成回归测试；密码更新、清除标志与 auth_version 递增必须原子完成。
- 现有密码修改流程通过 Browser WebSocket RPC 调用 REST handler，因此不能只保护登录后的 HTTP 路由；已建立的 WebSocket 连接在每次 RPC 执行前也必须重新验证首次改密状态。

**当前剩余工作分组（不重复已完成项）：**
1. P1 首次登录改密全链路实现及绕过测试。
2. WebSocket 剩余生命周期：永久阻塞 handler 资源隔离/熔断、服务 shutdown、前序读取屏障过期、非幂等写请求结果确认与重试语义、竞态/race 覆盖。
3. PostgreSQL restore 完整流程逐阶段故障注入、数据库重命名/连接切换失败组合、进程重启恢复和 PostgreSQL 17 端到端验证；保留已有 rollback helper，不重复实现。
4. 管理后台真实浏览器性能基线：首屏请求瀑布、API/RPC 次数和延迟、慢 SQL、DOM/JS 渲染、移动端指标。既有 72 状态 mock 浏览器验收不等同真实后端性能验收。
5. 依赖可达漏洞、Go 工具链兼容性、多架构构建、并发/race 和剩余模块级审计。
6. 对每个完整代码批次，以最终同一 SHA 的测试与 CI 结果验收；不跨 SHA 借用成功结果。

**执行约束：**
- 仅限 `Tony855/S5M-Master` 的 `dev` 分支；不主动合并 main。
- 不部署、不发布镜像/Release、不操作真实 Agent。
- 当前 dev 相对 main：ahead 115 / behind 1，状态 diverged；PR 0。
- 本节为台帐与状态纠正，不代表以上业务缺陷已修复。


### 3.38 管理员首次登录强制改密全链路首轮实现（代码已提交，最终 CI 验收中）

**代码提交：**
- 主实现提交：`caf3bfd24e59938c07d33eed6b42e1c8341f2c6d`。
- 补充提交：`b4e1d3901981a7ddef57acd784b94b5b706fdbca`。
- 本轮当前代码基线：`b4e1d3901981a7ddef57acd784b94b5b706fdbca`。

**已落地的代码范围：**
- 新增 PostgreSQL migration `00021_admin_first_login_password_change.sql`，`must_change_password BOOLEAN NOT NULL DEFAULT FALSE`；不批量修改存量用户。
- 新增 domain 字段和 Store 查询映射；仅 `ensureAdmin` 新建初始管理员时显式写入 true；普通 CreateUser 继续使用 false 默认值。
- REST auth middleware 在强制改密期间仅允许 `PUT /api/v1/auth/password`，其他 REST API 返回 403。
- WebSocket Ticket 兑换拒绝强制改密账号；每次已建立连接的 RPC 再次检查强制改密状态，非密码修改操作拒绝并关闭连接。
- 密码更新 SQL 同一条原子 UPDATE 中更新哈希、清除强制改密标志并递增 `auth_version`，保留基于旧密码哈希的并发 CAS。
- 前端首次登录自动弹出不可通过关闭按钮/ESC/取消按钮绕过的改密对话框；改密走受限 REST 路径；刷新后保持强制改密状态，不建立管理 WebSocket。
- 增加新管理员与普通存量用户标志、REST 门禁、密码更新原子状态、WebSocket Ticket 拒绝的回归覆盖；迁移幂等测试版本数更新为 21。

**CI 验收状态：**
- 首轮主实现 SHA `caf3bfd24e59938c07d33eed6b42e1c8341f2c6d`：Admin Browser Acceptance run `52137369212` 已 success。
- 补充回归后的最终 SHA `b4e1d3901981a7ddef57acd784b94b5b706fdbca`：S5M-Server CI run `52137470659`、Admin Browser Acceptance run `52137470701`、Installer Validation run `52137470666` 已触发；截至本台帐更新时，浏览器验收正在运行，S5M-Server CI 与 Installer Validation 等待前序任务释放后执行，尚不能标记最终通过。
- Installer Validation 前序 SHA `caf3bfd` 的 Agent Runtime job success；原生安装器 Go tests 和 PostgreSQL 17 生产默认路径仍在运行中。不得把前序 SHA 的部分成功作为最终 SHA 的通过结论。
- 必须以 `b4e1d390...` 对应的全部必要 CI 结果验收；若失败，按实际日志修复并重跑。

**仍需注意：**
- 当前实现将受限状态持久化在数据库并由后端每请求检查；浏览器本地标志仅用于恢复 UI，不作为权限判断依据。
- 需在 CI 完成后继续核对完整真实 REST/WS 登录流程和存量数据库升级兼容性；若测试暴露边界缺陷，不得仅凭静态检查宣布关闭 P1。
- 本轮未合并 main、未部署、未发布镜像/Release、未操作真实 Agent。


### 3.39 首次登录强制改密 CI 失败定位与回归修正（修复已提交，重跑验收中）

**失败定位：**
- `b4e1d390` 的 Server CI 和 `1fddc027` 的 Server CI / Installer Validation 均在 PostgreSQL 17 测试中失败。
- 失败不是认证业务逻辑断言，也不是编译错误；具体失败点为 `server/internal/app/postgres_db_test.go:101` 的并发迁移测试仍断言 migration 数量必须为 20。
- 本轮新增 migration `00021_admin_first_login_password_change.sql` 后，实际迁移数量为 21；`store_test.go` 已更新为 21，但并发迁移测试遗漏同步更新，导致三个 CI 入口重复失败。

**已提交修复：**
- Commit: `272dda93d4282006bbc2876f8045be367c5f00db`
- 修改 `server/internal/app/postgres_db_test.go`，将并发迁移测试预期数量由 20 更新为 21。
- 未修改生产业务代码；本次仅修正新增 migration 后遗漏的测试基线。
- 最新代码验证：S5M-Server CI run `52138298885`；Installer Validation run `52138298860`。本台帐更新时两个工作流均在运行，尚未取得最终结论。
- 只有两个工作流全部成功，才可关闭本批次；失败则继续依据最新失败日志修复。

**当前总进度（按问题域而非虚构百分比）：**
- A 首次登录强制改密：实现已提交；浏览器验收成功；数据库迁移计数回归修复已提交，等待 Server CI / Installer Validation 最终通过。
- B 浏览器 WebSocket 稳定性：历史 deadline、队列等待、迟到响应抑制、断线取消等修复已合入 dev；永久阻塞 handler 资源隔离、shutdown 生命周期、重连/幂等边界和更全面 race 验证仍未关闭。
- C PostgreSQL 恢复：rollback helper 与部分失败路径测试已完成；完整恢复链路阶段性故障注入、PG17 恢复流程验证仍需继续。
- D 管理后台性能：72 状态浏览器 mock 验收已有记录；真实 API/WS 请求瀑布、SQL 慢查询、首屏渲染与移动端性能基线仍未完成。
- E 全仓库质量：依赖安全、工具链兼容、多架构、race 和剩余模块完整审计仍未完成。
- 当前不能提供可信总体百分比：剩余工作没有统一估算工时或可比工作量定义；按上述五个问题域跟踪，不把未验收代码计入完成。
- 仍遵守仅在 `dev` 工作，不合并 main，不部署，不发布，不操作真实 Agent。


### 3.40 首次登录强制改密批次最终 CI 验收通过（2026-12-27 UTC）

**最终验收结果：**
- 业务代码及迁移测试修正 SHA：`272dda93d4282006bbc2876f8045be367c5f00db`。
- S5M-Server CI run `52138298885`：completed / success。PostgreSQL 17 完整测试套件、go vet、管理端 JavaScript 语法检查、管理端契约测试及 Server 构建全部成功。
- Installer Validation run `52138298860`：completed / success。Agent Runtime、PostgreSQL 17 本地生产默认测试路径、原生安装器全量验证均成功；原生安装器 job 中包括打包 Server 源码测试与构建、ShellCheck 和安装回滚相关测试。
- 两个工作流均针对同一代码 SHA `272dda93`，本次不再存在跨 SHA 借用验证结果的问题。
- 因此 3.38–3.39 所记录的“新初始化管理员首次登录强制改密”批次状态更新为：**代码已提交，浏览器验收已通过，Server CI 与 Installer Validation 均通过**。存量管理员保持 `must_change_password=false` 默认值；仅新初始化管理员创建路径设置为 true。
- 本次最终 CI 同时确认 migration 00021 的并发迁移计数断言已由 20 修正为 21。

**剩余总工作（不重复已验收批次）：**
1. **B WebSocket 生命周期与资源治理：**已有队列 deadline、迟到响应抑制、超时即时反馈、断连取消及相关回归测试；剩余重点为永久阻塞 handler 的隔离/熔断策略、服务 shutdown 时 worker/handler 收敛、前序读取屏障与连接断开竞态、非幂等写请求的结果确认/重试边界，以及 race/压力测试。不能声称 Go 可以强制终止忽略 context 的 goroutine。
2. **C PostgreSQL 恢复故障注入：**已有 rollback 错误聚合、失败时保持 Store 关闭、恢复锁、完整 PostgreSQL 17 成功恢复集成测试；剩余重点是对隔离库创建、pg_restore、Store 关闭、连接终止、数据库重命名、连接开关、Store reopen、临时库清理等阶段建立可控故障注入，验证每个失败点的最终数据库名/可连接状态/Store 状态，以及恢复进程中断后的人工或自动恢复边界。
3. **D 管理后台真实性能：**72 状态 mock 浏览器验收只证明交互和布局回归；仍需真实服务环境下的请求瀑布、API/RPC 数量及延迟、慢 SQL、JS/DOM 首屏和移动端性能数据。
4. **E 全仓质量：**依赖安全与可达性、Go 工具链兼容、多架构构建、race/压力测试和未覆盖模块的剩余审计。

**本轮基线与执行边界：**
- 当前 dev HEAD（本节提交前）：`98bbc854daf69d2199b624480822c87e42f02600`。
- 本节仅修正台帐状态，不修改业务代码；下一批必须围绕 B/C 的剩余验证缺口集中推进，不重复已通过的首次改密实现。
- 仅在 `dev` 工作；不合并 main、不部署、不发布镜像/Release、不操作真实 Agent。
- 不提供虚构总体百分比；各问题域尚未按统一工作量估算，使用“已通过/部分完成/待处理”状态跟踪。


### 3.41 B/C 批次二次代码走查与最新 CI 跟进（2026-12-27）

**分支与 CI 快照：**
- 本节基于 dev HEAD `0a309646631d0a7f5cc27dd37e432ec5d7233df6`；没有修改业务代码。
- Agent 构建验证 run `52138855901`：源码/生命周期/Host Isolation job 已 success；Standard Image 与 RouterOS Image 两个验证 job 仍 in_progress。此工作流仅验证构建，不执行 Stage、Promote、Release 或镜像发布。
- Installer Validation run `52138855864`：head SHA 为本节基线，当前 pending，尚未创建 jobs；不能标记通过。
- A 首次登录强制改密仍以 `272dda93` 的 Server CI 与 Installer Validation 双成功作为业务代码验收依据；其后 `0a309646` 是台帐文档提交，不改变该业务代码结论。

**B WebSocket 二次走查确认的剩余边界：**
- `runBrowserRPCWorker` 对 handler 使用独立 goroutine；超时后立即发送 unknown-outcome，但仍等待 handler 真正退出才释放全局 RPC slot 和顺序屏障。这避免同一连接后续写操作与未结束操作重叠。
- 全局 RPC slot 当前容量为 32。若下游 handler 永久忽略 context，最多可能占满全局执行槽并使其他浏览器 RPC 长期排队；Go 不能安全强杀 goroutine。不能通过超时后直接释放 slot 解决，否则会破坏写操作顺序与结果一致性。
- 连接处理 defer 会取消 client context 并关闭 socket，但 worker、event writer、ping loop 与 handler 没有统一的可观测收敛等待/生命周期登记。现有断线测试只证明合作取消的 handler 能退出；仍需覆盖永久阻塞、shutdown 期间队列排空/丢弃、连接关闭和全局资源计数。
- 下一次代码批次应先明确隔离策略：限制每连接/全局在途 handler、阻止资源耗尽继续接纳新 RPC、提供可诊断的超时/熔断指标；对不可取消的 handler 保留顺序安全约束，不伪造 goroutine 可终止能力。随后补 shutdown 与 race/压力测试。

**C PostgreSQL restore 二次走查确认的剩余边界：**
- 当前恢复实现已包含：隔离临时库创建、pg_restore、OpenStore/迁移验证、安全状态清理、关闭 Store 访问门、关闭原 Store、禁用原库连接、检查其他连接、原库改名保留、合并线上 Agent 安全状态、候选库改名切换、重新打开 Store，以及切换失败时恢复旧库的补偿步骤。
- 现有集成测试覆盖真实 PostgreSQL 17 成功恢复与安全状态合并，但尚未对上述每个阶段提供可控故障注入。因此仍不能证明所有失败组合都能回到“原库可连接且 Store 正确 reopen”或“明确 fail-closed”状态。
- 需要把数据库操作抽象为可替换的阶段执行边界/故障注入点，并在 PG17 集成测试中逐阶段注入失败，核验数据库名称、ALLOW_CONNECTIONS、活跃连接、Store 状态、临时库/保留库清理结果；另测进程在切换窗口中断后的恢复诊断。保留现有 rollback helper，不重复实现。

**当前剩余总工作：**
1. B WebSocket 资源隔离、生命周期收敛、shutdown、顺序屏障竞态与 race/压力测试。
2. C PostgreSQL restore 阶段故障注入、恢复中断与 PG17 端到端失败组合。
3. D 真实后台性能基线（API/WS 请求瀑布、慢 SQL、首屏 JS/DOM、移动端）。
4. E 依赖可达漏洞、工具链兼容、多架构构建、全仓 race 与剩余模块审计。
- A 已验收关闭，不重复审计。
- 不给出无工作量依据的总体百分比。B/C 目前是代码已部分加固但关键失败路径未验收；D/E 尚未完成。
- 仅限 dev；不合并 main、不部署、不发布、不操作真实 Agent。


### 3.42 本轮 CI 队列状态校正与后续执行基线（2026-12-27 UTC）

- 本轮二次走查没有修改业务代码；当前台帐提交前代码 HEAD 为 be4e6f6abbef6e79c4a0c1ab3876270cab2377c1。
- Agent 构建验证 run 52138855901 已完成 success：Agent 源码/生命周期/Host Isolation、Standard Image、RouterOS Image 三个验证 job 均成功；Stage/Promote/Release/离线归档均 skipped，未发布。
- 同一 SHA 的 Installer Validation run 52138855864 最终为 cancelled，且没有启动 jobs。不能记作通过，也没有证据表明其业务测试失败。
- 台帐提交 be4e6f6abbef6e79c4a0c1ab3876270cab2377c1 后，新 SHA 自动触发：
  - Installer Validation run 52139066989：pending，尚未创建 jobs。
  - Agent 构建验证 run 52139067026：in_progress；源码/生命周期/Host Isolation job success，Standard Image 与 RouterOS Image jobs 仍运行；发布相关 jobs 未执行。
- A 首次登录强制改密的业务代码验收仍基于 272dda93 同 SHA 的 Server CI 与 Installer Validation 双 success；不受上述文档提交后 Installer Validation 取消影响。
- 当前剩余工作仍为 B WebSocket 生命周期/资源隔离与 race 压力验证、C PostgreSQL restore 全阶段故障注入与中断恢复、D 真实后台性能基线、E 全仓依赖/工具链/多架构/race 审计。
- 下一步应先等待 52139066989 与 52139067026 对 be4e6f6 的结果，再对 B/C 设计可测的完整测试 seam 并按完整批次实现；本轮不以审计记录代替代码修复。
- 仅限 Tony855/S5M-Master 的 dev；不合并 main、不部署、不发布、不操作真实 Agent。


### 3.43 WebSocket 只读 RPC goroutine 准入上限修复（代码已提交，CI 验收中）

**本轮实际代码变更：**
- 代码提交：`dcfb3cfa093469dbcb0163fe5c8510942484030c`（`fix(websocket): bound read RPC goroutine admission`）。
- 修改 `server/internal/app/agent_websocket.go`：只读 RPC 在创建 goroutine 前先取得每连接读许可；此前许可在 goroutine 内获取，快速请求突发可能先创建大量等待许可的 goroutine。现在每连接最多只有 `browserEventsRPCReadsPerConnection` 个已准入的只读执行 goroutine，其余请求留在有界 RPC 队列/worker 等待，仍受原请求 deadline 约束。
- 修改 `server/internal/app/agent_websocket_concurrency_test.go`：新增 `TestBrowserRPCReadAdmissionBoundsGoroutinesPerConnection`，覆盖四个许可占满时第五个读取任务不得启动、释放一个许可后等待任务才可启动、最大活动读取数不超过上限，以及取消后全局槽位释放。
- 该改动不改变写操作屏障：写操作仍等待此前已准入的读取任务结束；没有采用超时后强行释放正在执行的 handler 槽位的危险做法。
- 这是 B 批次的一项局部修复，不代表永久阻塞 handler 隔离、全局资源熔断、服务 shutdown 或 WebSocket 全生命周期问题已关闭。

**CI 验收：**
- 代码提交 `dcfb3cfa` 自动触发 S5M-Server CI run `52139772840`（queued，PostgreSQL 17 tests/vet/build job queued）。
- Installer Validation run `52139772875`（pending，尚未创建 jobs）。
- 上述运行尚未成功完成；本批次目前只能标记为“代码已提交、等待 CI”，不得标记验收通过。
- 后续必须以包含本节的最新 dev SHA 对应 CI 结果为准，不跨 SHA 借用成功结论。

**剩余总工作状态：**
1. A 首次登录强制改密：已完成并由同 SHA Server CI、Installer Validation 验收通过；不重复处理。
2. B WebSocket：本节只关闭“每连接只读 RPC goroutine 准入不受限”这一具体风险；仍需处理永久阻塞 handler 的全局资源隔离/拒绝策略、连接与 worker 生命周期、shutdown 收敛、超时/断连 race 与压力测试。
3. C PostgreSQL restore：全阶段故障注入、数据库切换失败组合、进程中断恢复和 PG17 失败路径验证仍未完成。
4. D 管理后台真实性能：真实请求瀑布、API/WS 延迟、慢 SQL、首屏和移动端渲染基线仍未完成。
5. E 全仓质量：依赖安全、工具链、多架构、Race 和剩余模块审计仍未完成。

**执行边界：**仅限 `Tony855/S5M-Master` 的 `dev`；不合并 main、不部署、不发布镜像/Release、不操作真实 Agent。当前不提供无统一工作量依据的总体百分比。


### 3.44 PostgreSQL restore rollback 失败组合回归覆盖（代码已提交，CI 验收中）

- 新增测试：`TestPostgresRestoreRollbackAttemptsEveryFailedCompensationCombination`，针对候选库移出、恢复旧库名称、重新启用旧库三个补偿阶段，逐个失败及所有多阶段失败组合执行表驱动测试。
- 验证每个补偿阶段恰好执行一次；任一补偿失败时不允许 reopen Store；返回错误必须保留每个注入失败的可识别错误。
- 该测试补强的是既有 `rollbackPostgresRestore` helper 的失败组合验证，没有重复实现 helper，也没有宣称覆盖完整 restore handler 的每个数据库阶段。
- 仍未关闭的 C 项：restore 主流程阶段注入、PostgreSQL 17 下数据库 rename/ALLOW_CONNECTIONS/活动连接/Store 状态的逐阶段验证，以及进程中断恢复。


### 3.45 WebSocket 准入测试首次 CI 失败定位与测试收敛修正（重跑验收中）

- dcfb3cfa 对应 Server CI run 52139772840 的 PostgreSQL 17 全量测试失败，唯一新增测试失败点为 TestBrowserRPCReadAdmissionBoundsGoroutinesPerConnection：worker 收到 context cancel 后先退出，而已准入 handler goroutine 在释放全局槽位前仍有短暂异步收敛时间。
- 这是测试将 worker 退出误当成全部子任务退出的时序断言问题；日志显示全局槽位在断言瞬间为 3。不能据此认定生产槽位永久泄漏，也不能忽略该生命周期差异。
- 已修正测试：worker 退出后等待已准入 handler 完成 deferred slot release，设置 1 秒上限；仍会在槽位不能收敛时明确失败。
- 该修正只调整测试等待条件，不改变生产代码。最新 SHA 的 Server CI / Installer Validation 仍须重新通过，方可验收 B 本批次。


### 3.46 WebSocket 准入断连回归验收与下一批统一执行基线（2026-12-27 UTC）

**最新分支与提交：**
- 当前基线：`e50275605591935078049f5f31cb2d26a52fad9e`（`dev`）。
- 本轮新增核验确认：`TestBrowserRPCDisconnectCancelsReadsWaitingForAdmission` 已包含在该 SHA，覆盖浏览器断开时只读 RPC 正等待每连接准入许可的取消路径；等待任务不得在断连后执行，已准入任务退出后全局 RPC slot 必须释放。
- 该测试不改变生产代码，不代表永久忽略 context 的 handler 已得到强制终止能力；Go 不支持安全强杀 goroutine。

**本 SHA CI 最终状态（同 SHA）：**
- [S5M-Server CI #112](https://github.com/Tony855/S5M-Master/actions/runs/52141123022)：completed / success。PostgreSQL 17 tests、vet、build job 成功。
- [Installer Validation #3478](https://github.com/Tony855/S5M-Master/actions/runs/52141123017)：completed / success。PostgreSQL 17 local test runner、native Server installer、Agent runtime 三个 job 成功。
- 两个工作流均针对 `e50275605591935078049f5f31cb2d26a52fad9e`，不跨 SHA 借用结果。
- 本 SHA 未发现独立 Agent Image Build Validation workflow run；不得把历史镜像构建结果记作本 SHA 的验证。没有部署、镜像发布或 Release。

**B WebSocket 当前状态：**
- 已验证的代码能力包括 RPC deadline 覆盖队列/准入等待、读写顺序屏障、迟到响应抑制、执行中超时即时反馈、断连取消、每连接只读 goroutine 准入上限，以及断连发生在准入等待期间的回归覆盖。
- 仍未关闭：永久阻塞且忽略 context 的 handler 对全局 RPC 容量的耗尽风险；连接/worker/event writer/ping loop 的统一退出等待；Server shutdown drain；慢 handler 与后续写屏障的 race/压力/长时间 soak。不能用超时后提前释放 slot 的方式破坏写入顺序。

**C PostgreSQL restore 下一批统一处理范围：**
- 已完成：rollback helper 错误聚合、所有补偿失败组合测试、恢复失败时保持 Store/API fail-closed 的既有保护，以及 PostgreSQL 17 成功恢复路径。
- 本批下一步不再重复 helper 单元测试，集中补齐 restore 主流程的阶段故障注入：隔离库创建、pg_restore、候选 Store/migration 校验、安全状态清理、Store gate/连接池关闭、原库禁用连接、活动连接检查、原库改名、线上安全状态合并、候选库切换、旧库重新启用、Store reopen。
- 每个注入点必须检查最终数据库名称、ALLOW_CONNECTIONS、候选/保留库是否存在、Store 是否重新打开，以及失败时 API gate 是否保持关闭；HTTP 响应不得在回滚不完整时声称“已恢复”。
- 单独评估进程在数据库改名窗口突然退出的恢复边界。只有实现了持久化阶段标记和可验证的启动恢复逻辑后，才可声称支持自动 crash recovery；在此之前明确记录为未支持/需人工恢复，不擅自删除任何候选库或保留库。
- 实施前继续读取 restore handler、Store lifecycle 和 PG17 测试夹具，优先复用可注入数据库操作边界；不引入泛化框架，不改动无关功能。

**D/E 仍余工作：**
- D：真实浏览器请求瀑布、首个 WebSocket 快照耗时、慢 SQL、JS/DOM 首屏和移动设备性能；现有 mock 验收及 CI benchmark 不能替代真实浏览器实测。
- E：依赖可达漏洞扫描、Go 工具链兼容、多架构构建、关键并发路径 race/压力测试，以及剩余模块的完整审计。

**总进度状态（按问题域，不虚构百分比）：**
- A 首次登录改密：已完成；新建管理员首次登录强制改密，存量管理员不被统一强制改密；同 SHA 浏览器验收、Server CI、Installer Validation 已通过。关闭，不重复审计。
- B WebSocket：部分完成；准入与断连路径已由本 SHA CI 验证，生命周期/永久阻塞 handler/shutdown/race soak 未完成。
- C PostgreSQL restore：部分完成；rollback helper 与失败组合测试已通过本 SHA Server/Installer CI，但主流程阶段故障注入及进程中断恢复未完成。
- D 管理后台性能：未完成真实性能验收。
- E 全仓质量：未完成。
- 当前不提供总体百分比：没有统一工作量估算，且 B–E 剩余工作不可直接按测试数量折算。
- 执行边界继续保持：仅 `Tony855/S5M-Master` 的 `dev`；不合并 main、不部署、不发布、不操作真实 Agent。


### 3.47 PostgreSQL 恢复启动边界复核（2026-12-28）

**本轮复核到的真实代码事实：**
- `server/internal/app/router.go` 的 `New(cfg)` 直接调用 `OpenStore(cfg.DatabaseURL)`，然后执行 `ensureAdmin()`；启动路径没有先连接 `DatabaseAdminURL` 检查恢复遗留数据库，也没有调用恢复协调器。
- `server/main.go` 在 `app.New(cfg)` 成功后才启动 HTTP listener。因此当原数据库已改名为 `*_before_restore_*`、候选数据库尚未改名为正式库时进程退出，重启时会先因正式库不存在而在 `OpenStore` 失败；现有请求内 `defer`、rollback helper 和 Store gate 都不能跨进程恢复。
- 恢复 handler 使用随机后缀命名 `<target>_restore_<suffix>` 与 `<target>_before_restore_<suffix>`。这些名称可辅助诊断，但仅靠“正式库缺失 + 找到一个备份库”推断恢复意图存在误判风险；不能在启动时盲目改名或删除候选库。
- 因此“启动自动 crash recovery”目前明确未实现。不得将普通 handler rollback 测试描述为进程中断恢复。

**实施前必须完成的安全设计与验证：**
1. 设计持久化、版本化、具备目标数据库身份/候选库/保留库/阶段/创建时间的 restore journal；写入和状态推进必须在每个不可逆数据库改名边界前后有明确持久化语义。
2. 在启动 OpenStore 前通过独立维护连接读取 journal，并获取与在线 restore 相同的 advisory lock；对 journal 状态与 `pg_database` 实际名称、owner、连接许可做交叉核对。
3. 只对无歧义且可证明安全的状态自动恢复；遇到冲突、多个候选/备份、身份不匹配或 journal 损坏时必须停止启动并保持 API 不可用，保留所有数据库供人工处置。
4. 在 PostgreSQL 17 集成测试中通过独立子进程/测试进程中止模拟每个持久化阶段，重启后核验正式库、备份库、候选库、`datallowconn`、关键 Agent 授权状态及 Store 可用性。
5. 只有以上完整测试通过后，才允许把自动 crash recovery 标记为完成。

**本轮结论：**
- 本轮是代码路径复核与风险定界，没有修改生产逻辑；不把未实现的启动恢复伪装成代码修复。
- 下一批代码工作仍以 C 为主：先设计并实现 journal 与启动协调器，再一次性补齐 PG17 多阶段进程中断测试；随后并行推进 B 的 WebSocket 生命周期与 shutdown 收敛。
- 本轮分支基线：`82c3f82f3e9096aac7a096d3a43ef0a31a649774`。台帐更新本身是文档提交，不等于业务代码 CI 验收。


### 3.48 WebSocket 浏览器连接后台循环退出等待（代码已提交，CI 验收中）

**代码变更：**
- 代码提交：`1e999b739b62a216fc26186cc76217e42d4a733f`（`fix(websocket): join browser connection background loops`）。
- `browserEventClient` 新增连接自有后台 goroutine WaitGroup 与统一启动方法。
- 将浏览器事件 writer、Ping/Pong 心跳发送循环纳入连接生命周期。
- 连接退出时先取消 client context、关闭 ping stop channel、关闭 WebSocket conn，再等待上述两个连接自有后台循环退出；完成等待后才释放全局连接准入槽位并从活动客户端表删除。
- 抽出 `runBrowserPingLoop`，新增 `TestBrowserEventBackgroundLoopsExitOnDisconnect`，验证断连取消后事件 writer 与心跳循环均可退出并完成 join。
- RPC worker/handler 未纳入无期限 WaitGroup 等待：永久忽略 context 的 handler 仍可能阻塞 worker；不能为了快速回收连接名额而提前释放其全局 RPC slot 或破坏写入顺序。本修复不宣称关闭该风险。

**CI（同一代码 SHA）：**
- [S5M-Server CI #113](https://github.com/Tony855/S5M-Master/actions/runs/52142042621)：已启动，当前查询为 in_progress；PostgreSQL 17 测试尚未开始（runner 正在初始化）。
- [Installer Validation #3481](https://github.com/Tony855/S5M-Master/actions/runs/52142037805)：已创建，当前 pending，尚未创建 jobs。
- 以上均不是通过结果；必须等待同 SHA 结果。未进行部署、镜像发布或 Release。

**本批剩余边界：**
1. 继续处理 Agent WebSocket 连接生命周期及 shutdown join；区分连接自有后台循环与可能永久阻塞的业务 handler。
2. 为 RPC worker/handler 增加有界资源隔离策略，保持超时未知结果与写操作屏障语义。
3. C PostgreSQL restore 的持久化 journal、启动恢复协调器及 PG17 进程中断测试仍未实现；不得把当前 helper rollback 测试视为 crash recovery。
4. D/E 按既定范围继续，不以本次局部修复关闭整个 B 批次。

**分支边界：**仅 `Tony855/S5M-Master` 的 `dev`；不合并 main、不部署、不发布、不操作真实 Agent。


### 3.49 WebSocket shutdown 主动关闭与对端断连回归测试（最新 CI 排队中）

**代码变更：**
- 提交 23d2a3101c10541e52afaa281543edaa09160003：在收到 SIGINT/SIGTERM 后，先主动关闭 Agent/浏览器 WebSocket，再执行 HTTP Server Shutdown，最后关闭 Store。浏览器客户端关闭时同步取消其 RPC context。
- 提交 69d2e9b3f3e034af2fe0cc08032e6fd429f03d6c：补齐 shutdown 测试所需的 context 导入；该 SHA 的 Server CI 已通过，Installer Validation 已通过。
- 提交 a3d1c47b4df7c403308df3ea96063f859df5918d：扩展回归测试，使用真实测试 WebSocket 连接，验证 shutdown 会取消浏览器 RPC context 并关闭连接对端。
- 提交 d8cf248fc8a3b73af656cfbf6cca5157e99f32c5：修正测试导入顺序；这是当前最新代码 SHA。
- 先前 23d2a31 的 Server CI 失败原因已定位：测试文件缺少 context 导入（undefined: context），不是生产代码运行失败。该错误已在 69d2e9b 修正。

**CI 状态：**
- [S5M-Server CI #115（SHA 69d2e9b）](https://github.com/Tony855/S5M-Master/actions/runs/52143003774)：completed / success。
- [Installer Validation #3485（SHA 69d2e9b）](https://github.com/Tony855/S5M-Master/actions/runs/52143003802)：completed / success。
- [S5M-Server CI #116（当前 SHA d8cf248）](https://github.com/Tony855/S5M-Master/actions/runs/52143571071)：pending，尚未创建 jobs。
- [Installer Validation #3486（当前 SHA d8cf248）](https://github.com/Tony855/S5M-Master/actions/runs/52143571103)：queued，尚未完成。
- 不能将 69d2e9b 的成功结果作为 a3d1c47 或 d8cf248 的验收结果。当前最新 SHA 必须等待自己的两个工作流完成。

**当前结论与边界：**
- 已实现服务收到停止信号后先关闭 hijacked WebSocket 的生产逻辑；已增加真实连接断开测试。
- 尚未证明所有 Agent/浏览器连接在高并发、慢 handler、异常写入及长期运行情况下都能有界退出；永久忽略 context 的 RPC handler 仍需独立的资源隔离设计，不能通过提前释放 slot 破坏写入顺序。
- PostgreSQL restore 持久化 journal、启动恢复协调器、PG17 进程中断测试仍未实现；本轮没有把这项未完成工作包装成“自动恢复”。
- 本轮未部署、未发布镜像/Release、未操作真实 Agent；仅在 Tony855/S5M-Master 的 dev 分支提交。


### 3.50 PostgreSQL 恢复 journal 持久化基础实现（代码已提交，尚未接入恢复流程）

**代码变更：**
- 新增版本化 postgresRestoreJournal 数据结构，记录目标数据库、应用数据库用户、候选库、保留库、阶段和更新时间；数据库标识符使用严格白名单校验，禁止将 journal 内容直接作为任意 SQL 标识符。
- 新增原子写入：临时文件 0600、文件 fsync、原子 rename、目录 fsync；读取时拒绝符号链接、非普通文件、超限文件、未知字段、尾随数据、版本不支持及非法数据库名。
- 新增 journal 读写/删除及权限、往返、损坏文件、符号链接、重复数据库名测试。
- **当前边界：**本提交只建立持久化格式和文件 I/O 原语，尚未把阶段写入嵌入 handleRestoreBackup，也尚未在 app.New 的 OpenStore 前执行启动恢复。因此不能宣称已具备 crash recovery；后续必须完成数据库状态分类、同 advisory lock 下的启动协调、主流程阶段推进和 PG17 子进程中断测试后才能关闭 C 项。

**CI 验收：**本提交的 S5M-Server CI 与 Installer Validation 尚待触发并通过；此前 SHA 的 CI 不作为本提交验收结果。

### 3.51 PostgreSQL 恢复主流程阶段持久化与启动 fail-closed（代码已提交，CI 待验证）

**代码变更：**
- `handleRestoreBackup` 在关闭 Store/修改数据库连接状态前，先持久化 `prepared` journal；随后在原库连接禁用、原库改名、安全状态合并、候选库提升、Store 重开等阶段推进记录。
- 正常回滚完成后才删除 journal；回滚不完整或 journal 清理失败时保留记录并保持 Store/API fail-closed。
- 成功路径在候选库切换、Store 成功打开并写入 `store_reopened` 后清理 journal；若阶段持久化或清理失败，则关闭 API gate 并提示人工检查。
- `app.New` 在 `OpenStore` 之前检查 journal。存在未完成记录或 journal 损坏时拒绝启动，避免将数据库切换中间态作为正式数据库打开。
- 新增启动 fail-closed 测试，覆盖无 journal 可启动、存在 journal 拒绝启动、损坏 journal 拒绝启动。

**安全边界：**
- 本提交实现的是“恢复过程阶段留痕 + 重启拒绝误启动”，不是自动数据库恢复。未完成 journal 需要人工核验；当前尚未通过 PostgreSQL catalog 交叉验证后自动还原数据库名。
- PG17 子进程中断测试尚未实现；本提交不得标记为完整 crash recovery。
- 必须由本提交 SHA 的 Server CI 与 Installer Validation 验证后再确认代码可合并；不合并 main、不部署、不发布。


### 3.52 PostgreSQL restore journal 数据库名称绑定校验（代码已提交，CI 待触发）

**代码变更：**
- journal 校验不再只要求目标库、候选库、保留库三者名称互不相同。
- 候选库必须严格匹配 `<target>_restore_<suffix>`，保留库必须严格匹配 `<target>_before_restore_<suffix>`。
- 两个辅助库必须使用同一个 16 位小写十六进制随机后缀；拒绝指向其他目标库、其他恢复任务或格式异常的数据库名称。
- 新增回归测试，覆盖目标前缀不匹配、候选/保留库后缀不一致、非十六进制字符和后缀长度异常。
- 代码提交：`59f49b0f8a5351a0603ad6b5e16415b07b711cfb`。

**验证状态：**
- 本执行环境无法运行仓库 Go/PG17 测试；不得将代码提交等同于测试通过。
- 当前提交的 S5M-Server CI 和 Installer Validation 尚未返回可确认的运行结果，待工作流触发后按同 SHA 验收。
- 这项校验只是缩小 journal 可引用数据库集合，不等于数据库 catalog 身份核验或启动自动恢复。

**剩余边界：**
- 仍需实现启动时通过独立维护连接获取与在线恢复一致的 advisory lock。
- 仍需读取 `pg_database` 核验数据库 owner、名称、`datallowconn`，对无歧义状态做安全恢复。
- 仍需 PostgreSQL 17 子进程中断/重启集成测试覆盖每个数据库改名边界。


### 3.53 PostgreSQL 恢复启动前 Catalog 核验与互斥保护（代码已提交，CI 待验收）

**代码变更：**
- `app.New` 在 `OpenStore` 前调用恢复记录核验；没有待处理 journal 时不额外连接维护数据库。
- 有待处理 journal 时，要求主库 URL 的数据库名/应用用户与 journal 完全一致；维护 URL 必须指向同一 PostgreSQL 实例上的独立维护数据库。
- 启动检查通过独立维护连接获取与在线恢复相同的 session advisory lock；拿锁后重新读取 journal，避免在线恢复刚完成并清除 journal 时，启动流程误判旧记录。
- 持锁查询 `pg_database` 与 `pg_roles`，核验目标库、候选库、保留库是否存在、owner 与 `datallowconn`；owner 不匹配、连接异常、锁冲突或记录身份变化均拒绝启动。
- 当前仍不自动改名、不删除数据库。即使 catalog 状态已采集，也只有在后续状态分类和 PG17 中断恢复测试证明安全后，才允许自动执行补偿。
- 新增无 journal、缺少维护 URL、数据库身份不匹配及 PostgreSQL text[] 参数编码测试。
- 代码提交：`2004ee7448241a2f5fd9fc9c671ac078131a419d`、`58326d29ea9839e33dff88bcd7f89e2fba0abd52`、`c87e1c1d1d4d7fd67cab28129605423b4ace8677`。

**CI（最新代码 SHA c87e1c1）：**
- [S5M-Server CI](https://github.com/Tony855/S5M-Master/actions/runs/52145460745)：pending，尚未开始 Job。
- [Installer Validation](https://github.com/Tony855/S5M-Master/actions/runs/52145460968)：pending，尚未开始 Job。
- 之前 SHA 的运行被后续 push 取消，不作为当前代码验收。没有本地 Go/PG17 执行结果。

### 3.54 台帐剩余工作复核（2026-12-28）

本次按台帐 3.1–3.53 复核分类，避免把局部代码提交误记为整个工作域完成：

| 工作域 | 当前结论 | 尚未关闭的事项 |
|---|---|---|
| A 管理员首次登录强制改密 | 已完成，且存量管理员不被批量强制改密 | 不重复审计；仅处理新回归 |
| B WebSocket 稳定性 | 部分完成 | Agent 连接生命周期与 shutdown join；永久忽略 context 的 handler 有界资源隔离；慢 RPC/写屏障、并发压力与长时间 soak 验证；当前最新 shutdown 代码仍需同 SHA CI |
| C PostgreSQL 恢复 | 部分完成 | journal 与主流程阶段留痕已接入；启动前 advisory lock/catalog 核验已接入；仍缺数据库状态的安全自动恢复策略、每个持久化阶段的 PG17 子进程中断/重启测试，以及恢复后 Agent 授权状态验证。当前采取 fail-closed，不宣称 crash recovery 完成 |
| D 管理后台性能 | 未完成整体验收 | 已有列表 API/页面性能问题线索，但缺真实浏览器瀑布、首屏、慢 SQL、WebSocket 并发影响、移动端/桌面端基线与修复后对比 |
| E 全仓质量 | 未完成整体验收 | 需要按实际工作流补 Race、govulncheck/依赖安全、多架构构建与剩余模块测试；已通过的单项 CI 不能代表全仓全部完成 |

**审计口径与执行顺序：**
1. 先等待当前 SHA 的 Server CI 和 Installer Validation，修复同 SHA 暴露的问题后再继续，不以旧 SHA 成功代替。
2. C 下一批优先补 PG17 catalog 状态分类测试和独立子进程 crash/restart 测试；自动恢复只允许对证明无歧义的状态启用，冲突仍 fail-closed。
3. B 并行处理 Agent WebSocket 生命周期和 handler 资源隔离，不提前释放写操作屏障或全局槽位。
4. D 做浏览器实测和慢 SQL 定位后集中批量修复，不凭静态代码推算性能改善。
5. E 在 B/C/D 的代码批次稳定后执行全仓验证矩阵。

**边界：**仅 `Tony855/S5M-Master` 的 `dev` 分支；不合并 `main`，不部署、不发布、不操作真实 Agent。当前没有可诚实给出的整体完成百分比。


### 3.55 Agent WebSocket 会话上下文取消接入关闭/替换路径（代码已提交，CI 验证中）

**代码变更：**
- 提交 `775a8fa61f0de04adb9353e458be6b18d9f0d697`：`agentWSConnection` 保存每个会话独立的取消函数；连接完成认证并注册后建立 session context。
- Agent 会话中的 PostgreSQL 读写、每节点命令锁等待、配置/命令/ACK 处理均改为使用 session context；取消会话后，合作遵守 context 的数据库操作可以尽早结束，不再只依赖单个 10 秒操作超时。
- 新连接替换旧连接时，先取消旧 session context，再关闭旧 socket；Agent 授权撤销、数据库恢复关闭 WebSocket、服务关闭也会取消 session context 后关闭连接。
- 新增 `TestCloseWebSocketsCancelsAgentSessionContext`，验证服务主动关闭 Agent WebSocket 时其会话 context 被取消。
- 此修复解决的是 Master 主动关闭/替换/撤销 Agent WebSocket 时业务操作上下文未统一取消的问题；不能宣称普通网络断线在同步阻塞 handler 中可被即时检测，也不能终止忽略 context 的第三方调用。

**验证状态：**
- 提交后的代码已触发 Server CI、Installer Validation；待同 SHA 工作流完成后再验收。
- 同批额外触发的 Admin Browser Acceptance、DNS Core validation 和 Agent 源码生命周期验证均不代表已发布镜像；本轮没有部署、发布或操作真实 Agent。
- 后续仍需验证 Agent 会话替换、撤销、Store restore、进程 shutdown 与并发 DB 操作之间的取消竞态，并继续覆盖 Race/压力测试。

**B/C/D/E 剩余状态不变：**
- B：浏览器 RPC 资源隔离、Agent 会话主动取消已部分加固；永久阻塞 handler 的资源耗尽防护、端到端 shutdown 收敛和压力/soak/Race 尚未关闭。
- C：恢复 journal 与启动前 catalog 核验已接入，但仍 fail-closed；PG17 各阶段子进程中断/重启测试和可证明安全的自动恢复策略未完成。
- D：真实后台请求瀑布、慢 SQL、首屏与移动/桌面性能基线仍未完成。
- E：全仓 Race、依赖安全、工具链兼容、多架构构建和剩余模块审计仍未完成。


### 3.56 PostgreSQL restore 完成态 journal 的窄范围启动收敛（代码已提交，CI 验证中）

**代码变更：**
- 提交 `81b51a52b60f938c6b6051cc37ad62a0c93c1326`：新增严格的完成态 catalog 判定，仅当 journal 阶段为 `store_reopened`、正式目标库存在且 owner 匹配应用用户并允许连接、候选库已不存在、保留库仍存在且 owner 匹配时，才将该恢复认定为已完成。
- 该状态对应在线恢复流程中候选库已提升、应用账号已成功打开正式库、完成阶段已持久化但进程可能在删除 journal 前退出的窗口。
- 启动检查在持有与在线恢复相同的 advisory lock 并重新读取 journal 后，才执行上述判定；符合条件时只删除并 fsync journal，**不重命名、不删除、不修改任何数据库**。
- 任何阶段不匹配、目标库不可连接、候选库仍存在、保留库缺失或 owner 不匹配仍 fail-closed，保留所有数据库。
- 新增窄范围 catalog 判定单元测试，覆盖成功形态及候选库残留、目标库连接关闭、保留库缺失、owner 错误、阶段错误等拒绝情形。

**安全边界：**
- 这只收敛“完成状态已持久化、journal 清理前崩溃”的单一无歧义窗口，不等于所有阶段自动恢复。
- `prepared`、`original_connections_disabled`、`original_renamed`、`security_state_merged`、`candidate_promoted` 等中间阶段仍 fail-closed；尚未完成 PG17 子进程中断/重启矩阵前，不执行中间阶段数据库自动改名或删除。
- 保留数据库即使 `ALLOW_CONNECTIONS=false` 也不被改动；它仍保留供管理员后续核验。

**验证状态：**
- 当前代码 SHA：`665d5b29b35aecc0a0958fe8f9c849aba7833b32`。
- 同 SHA 的 S5M-Server CI、Installer Validation、Admin Browser Acceptance、DNS Core integration 均已触发，等待完成；不得跨 SHA 借用成功结果。
- 该改动未部署、未发布，也未触碰真实 Agent。


### 3.57 PostgreSQL 17 完成态恢复 journal 真实目录集成验证补充（代码已提交，CI 验证中）

- 在现有 `TestPostgresRestoreSwapsValidatedDatabaseAndInvalidatesRestoredSecurityState` 成功恢复集成测试末尾，新增模拟“`store_reopened` 已持久化、journal 尚未删除时进程退出”的恢复场景。
- 测试使用真实 PostgreSQL catalog：从实际保留库名反推出同一恢复任务的候选库名，写入完成态 journal，再调用启动前 `inspectPendingPostgresRestoreJournal`。
- 断言启动检查仅清理完成态 journal，保留库仍存在，原正式库仍可用；该路径复用既有 PostgreSQL 17 集成测试环境（`S5M_TEST_DATABASE_URL` 与 `S5M_TEST_APP_DATABASE_URL`）。
- 本测试只覆盖完成态 journal 清理窗口，不覆盖中间阶段进程中断，也不授权自动重命名/删除任何数据库。
- 补充代码提交：`426d926e3bc28c2fe94492c0f4bca0754abad7fc`。后续台帐文档提交不改变测试逻辑；必须等待最终最新 SHA 的 Server CI 与 Installer Validation。


### 3.58 PostgreSQL 中间恢复状态 fail-closed 集成测试与 Race CI 扩展

**代码与 CI 变更：**
- 提交 `d5fc89772d44934d5e54bcc2e81eca3159d8d077`：新增 PG17 集成测试，分别模拟 `original_connections_disabled`、`original_renamed`、`candidate_promoted` 三种中间目录状态。
- 测试断言启动检查必须拒绝这些中间状态，目标/候选/保留数据库的存在状态保持不变，未完成 journal 保留；不会将“候选已提升但 Store 尚未确认重开”误判为完成。
- 提交 `1a58462a284d72fa02878a7c60e1d37b82ace221`：Server CI 新增完整 PostgreSQL 17 Go 测试套件的 `go test -race -p 1 ./...` 步骤，覆盖同一测试服务下的并发访问与数据竞争检测。
- Race CI 提交之后新增了中间状态集成测试；最终必须以包含该测试的最新 SHA 对应 CI 结果为准。

**边界：**
- 目前只允许对已验证的 `store_reopened` 完成态清理 journal；所有中间阶段仍 fail-closed。
- 真实进程强制终止/重启矩阵尚未完成；不能将目录状态模拟测试称为完整子进程 crash/restart 验收。
- Race 检测是新增 CI 验证，不代表真实管理后台性能基线已经完成。

**当前未关闭事项：**
- B：永久忽略 context 的浏览器 RPC handler 全局资源耗尽防护、Agent 普通网络断线与慢操作交互、全连接生命周期压力/soak。
- C：中间阶段子进程中断/重启测试；在无歧义恢复规则与 PG17 验证完成前继续 fail-closed。
- D：真实浏览器 API/WS 瀑布、慢 SQL、首屏 JS/DOM 和移动/桌面性能实测。
- E：依赖漏洞/可达性、工具链兼容、多架构构建及全仓剩余模块审计。


### 3.59 Agent WebSocket 升级后待准入连接纳入取消生命周期

- 提交 `8733bece4e8aeed42c0545361acb7523ca955df6`：Agent WebSocket 在 Upgrade 成功后立即登记到 pending-session 集合，再等待 per-Agent command lock；pending 阶段也使用独立 session context。
- 服务 shutdown、数据库恢复关闭 WebSocket 时同时取消 active 与 pending 会话，避免“已 Upgrade、尚未取得命令锁/写入 active map”的连接漏出统一关闭流程。
- Agent 授权撤销会按 machine code 取消并关闭对应 pending 会话；新连接成功替换旧连接时取消旧 active 会话。
- 会话进入 active map 时在同一 agentWSMu 临界区内从 pending 集合移除，避免关闭/注册竞态；handler defer 统一取消 context 并清理 pending/active 注册。
- 将既有生命周期测试改为验证 pending session 也会被 CloseWebSockets 取消。
- 此项只保证 Master 主动触发的关闭/撤销/替换能覆盖 pending 会话；普通网络断线发生在同步阻塞处理期间，仍不能保证即时感知。忽略 context 的外部调用仍不可被 Go 安全强杀。

**验证状态：**
- 最新代码提交后尚待 Server CI、Race、Installer Validation 与 Browser Acceptance 对同一最终 SHA 完成；本轮没有本地 Go/PG17 执行结果。


### 3.60 Agent pending WebSocket shutdown 的真实连接回归测试

- 提交 `e861dbcf771b00b1d52e501294cf5c6c76536e87`：新增真实 WebSocket 测试，先持有 Agent 的 per-node command lock，再建立已 Upgrade、尚未取得锁的连接；触发 `CloseWebSockets` 后释放锁。
- 断言 pending 会话从注册表退出、不会进入 active 会话表，并且 per-Agent 锁等待引用已释放，可再次成功取得同一节点命令锁。
- 该测试覆盖了“Upgrade 已完成但尚未注册 active”这一 shutdown 竞态；不将其扩大解释为普通网络断线可打断所有同步阻塞调用。


### 3.61 Browser RPC 全局读写准入池隔离

- 提交 `af0db059bdbb524048ac34ac9d4c2853d0ed7fc2`：将生产环境全局 RPC 准入从共享 32 槽拆为只读 24 槽、写操作 8 槽；写操作拥有独立保留容量，避免大量慢快照读取占满全部全局槽位。
- 同一连接仍保持原有顺序语义：写操作必须等待该连接之前的读取结束，后续读取也不能越过写操作屏障；拆分仅隔离不同连接之间的全局读写资源。
- 连接级只读准入仍先于 handler goroutine 创建，避免高峰期产生无界等待 goroutine。
- 提交 `6f31ec2e8c5ef5988bbe6f7bee6df3762a57ab26`：新增跨连接回归测试，模拟全局只读池耗尽，验证写操作仍能通过独立保留池执行。
- 这不是对永久忽略 context 的 handler 的强制终止；若写池自身全部被永久阻塞，写操作仍会有界拒绝/超时，资源保持有界，不释放仍在执行的 handler 槽位以破坏写顺序。


### 3.62 RPC 读写隔离测试的 worker 退出收敛

- 提交 `4b1f7a6b7adc2c2576e67dacac79e82f25e7a085`：读池饱和/写池保留容量测试现在显式等待两个 worker 在取消后退出，避免测试本身遗留后台 goroutine。
- 测试同时确认写操作完成后取消连接，读操作取消后释放合成占用的读槽；两个 worker 均须在 1 秒内退出。


### 3.63 Race 检查暴露的 Apply/撤权并发测试前置条件修正

- Race Detector 的完整 PostgreSQL 测试首次运行未报告 Go data race，而是暴露 `TestPostgresAgentApplyAndRevokeCommitOrdersFailClosed/simultaneous-activation-and-proxy-revocation` 的断言前置条件缺失：该用例要求 activation 成功时存在一张待清除票据，但原 fixture 没有任何先前已确认的 revoke 事件，因此 activation 正确地不会凭空创建 clear ticket。
- 提交 `a4cb1d8000aa39c64217c34a5a90a7eaa82646a8` / `55f9c10526b5c5de33f479f57d32123a7f3443bf`：为并发场景补入一个旧的 acknowledged revoke event、对应 epoch，并将 Agent 当前授权版本设为高于该旧事件；随后再并发执行 Apply Activated 与新的代理撤权。
- 修正后两条分支语义明确：activation 先提交时必须保留旧事件的 pending clear ticket，同时新 revoke 保持 pending；revoke 先提交时 Apply 必须失败且不得生成 stale clear ticket。
- 这次失败归因于测试 fixture 不完整，不据此声称生产逻辑无问题；必须重新运行 PG17 普通测试与 Race Detector 验证修正后的两个分支。


### 3.64 并发撤权用例总数断言同步到真实历史事件

- 提交 `db69798265b102e96e88e8159781cbaea4c5af16`：加入先前已确认 revoke event 后，最终 outbox 应有 2 条事件（1 条旧 acknowledged + 1 条新 pending），待处理数仍为 1；修正原来仍按“只有一条事件”断言的旧计数。
- 该修正只调整测试期望，保留对新撤权事件必须 pending、旧 clear ticket 不得丢失的断言。


### 3.65 依赖可达性扫描与 Server 多架构构建验证补齐

**CI 变更：**
- 提交 `cb447eaca24244cc0995932360b53618580b9b16`：Server CI 增加固定版本 `govulncheck v1.1.4`，按 Go 调用图扫描 `server/...` 中可达的已知漏洞；不再仅凭 go.mod 版本号推断漏洞可利用性。
- 新增 `.github/workflows/s5m-server-image-validation.yml`，在 dev push 与 PR #691 中执行 S5M-Server `linux/amd64`、`linux/arm64` Buildx 构建，明确 `push: false`，不登录 GHCR、不发布镜像。
- 原手动 S5M-Server 发布 workflow 保持不变；本次没有触发 Release 或镜像推送。
- 该提交的 govulncheck 与多架构 build 工作流均待 CI 返回结果；若发现可达漏洞，将按实际调用路径修复或升级依赖，并重新跑全套验证。

**历史问题状态复核：**
- 3.12 PostgreSQL rollback 错误聚合：当前代码已使用 `rollbackPostgresRestore` 聚合补偿步骤错误，`respondAfterRollback` 仅在回滚完整且恢复记录清理成功时返回原始错误状态；回滚不完整时返回 503 并保持 API fail-closed。仍需最终 PG17 故障注入矩阵验证。
- 3.18 管理员凭据初始化 psql argv 泄露：已在此前凭据初始化修复中改为安全传递凭据；待最终 Installer Validation 覆盖。
- 3.19 依赖安全：JWT 已升级并有 token 长度上限；pgx/x/text/x/crypto 是否存在当前可达漏洞，交由新增 govulncheck 结果判定。


### 3.66 Server 多架构构建与 Agent 列表性能基准结果

- [S5M-Server Multi-Architecture Image Validation](https://github.com/Tony855/S5M-Master/actions/runs/52149305484) 已通过：在不发布镜像的前提下完成 linux/amd64 与 linux/arm64 Buildx 构建（被测提交 `cb447eaca24244cc0995932360b53618580b9b16`）。
- [Installer Validation](https://github.com/Tony855/S5M-Master/actions/runs/52148968366) 已通过；Agent 列表 handler benchmark 实测（Intel Xeon Platinum 8573C、Go 1.23.12）：
  - 30 台：0.716 ms/op，141,589 B/op，2,520 allocs/op。
  - 100 台：1.579 ms/op，463,106 B/op，8,159 allocs/op。
  - 500 台：5.534 ms/op，2,649,636 B/op，40,642 allocs/op。
  - 1,000 台：11.438 ms/op，5,697,084 B/op，81,230 allocs/op。
- 该结果是 Server handler 微基准，不是浏览器首屏或实际网络 API 耗时；管理页仍只初始渲染 30 条，其余数据用于搜索/过滤。不能仅凭此数据宣称用户报告的整页加载慢已解决。
- 当前最新代码提交 `db69798265b102e96e88e8159781cbaea4c5af16` 的 PostgreSQL 17 普通完整测试已通过；Race Detector 正在运行。最新工作流配置/台帐提交 SHA `813721a895b59323828b3f7fdd21304262412b19` 的 Server CI 与 Installer Validation 正在排队/运行。


### 3.67 PostgreSQL restore 启动恢复状态机（保留全部数据库）

**实现：**
- 提交 `5228bcc97dfdc27d11c7d4290e3744acb6d95dae` 至 `0149509b14e90f0ad669c927c7d062d3ec3f6c78`：启动前持有与在线恢复相同的 advisory lock，重新读取 journal 并核对数据库 owner，再按 catalog 形态执行窄范围恢复。
- `prepared` / `original_connections_disabled`：目标库仍存在、候选库存在、保留库不存在；保留目标库，必要时重新允许连接，候选库保留供检查。
- `original_renamed` / `security_state_merged`：目标库不存在、候选库和保留库存在；确认保留库无活动连接后，将原库改回目标名并重新允许连接，候选库保留。
- `candidate_promoted` 且 Store 尚未确认重开：目标库和保留库存在、候选名不存在；先隔离目标库和保留库，确认无活动连接，将未确认候选库移回候选名，再把保留原库恢复为目标库。
- `store_reopened`：只保留已提升目标库和原库备份，确认目标库无其他活动连接且应用账号可 Ping 后，仅清理 journal。
- 所有路径都不 DROP 数据库；若 owner 不匹配、活动连接仍存在、catalog 形态不符合上述任一状态或 DDL/连接校验失败，保留 journal 并 fail-closed。恢复中途再次崩溃时，下一次启动按新的目录形态继续恢复。

**PG17 测试：**
- 新增实际 PostgreSQL catalog 集成矩阵，覆盖 prepared、原库连接关闭、原库已重命名、security state 已合并、candidate promoted、store reopened、回滚中断后原库已恢复，以及三库同时存在的歧义状态。
- 新增活动连接保护测试，验证候选库仍有活动连接时拒绝重命名并保留 journal/数据库。
- 测试代码已提交；当前最新 SHA 的 Server CI、Race、Installer Validation 尚待完成。尚未做真实子进程 `os.Exit`/重启矩阵，因此当前结论是“PG17 目录状态恢复矩阵已覆盖”，不是“真实进程崩溃注入全部阶段已验收”。


### 3.68 2026-12-28 汇总收口批次：Agent WebSocket、PostgreSQL 恢复、后台概览性能与 Go 工具链

本节继续归档在唯一汇总 PR #691 中；没有新增 PR、没有合并 main、没有部署或发布。

#### 本批代码与安全边界

1. **Agent WebSocket 生命周期**
   - 服务端会话启动 30 秒 Ping 循环；后台 Ping、事件写入协程由会话 WaitGroup 跟踪，断连/服务关闭时取消上下文、关闭连接并等待协程退出。
   - 心跳读取窗口保留 5 分钟，兼容长时间内核更新；测试固定 30 秒 Ping 与 10 个 Ping 周期的窗口关系。
   - Agent 客户端原有重连退避为 2 秒起步、指数增长至 60 秒，并加入最高 50% 随机抖动；稳定运行至少 2 分钟后重置退避。控制面仍只使用持久 WebSocket，不回退到 HTTP 传输状态、配置或命令。

2. **PostgreSQL 备份恢复**
   - 恢复补偿前先持久化 `rollback_started` 阶段；若阶段写入失败，记录错误并继续当前进程内的补偿，补偿也失败时保持 fail-closed。
   - 启动恢复只接受可证明身份的数据库目录组合；`candidate_promoted` 阶段出现“目标库与候选库同时存在、原库保留库缺失”的目录形态时拒绝自动推断，不重命名、不删除、不覆盖数据库。
   - PG17 测试覆盖恢复阶段矩阵、子进程在六个已持久化阶段退出后的重启恢复，以及数据库内容标记在恢复/回滚中的保留情况。所有测试库清理由测试 fixture 执行；生产恢复逻辑不主动删除数据库。

3. **管理后台概览性能**
   - 新增概览快照查询，将代理总数/启用数、Agent 必需设置、已注册设备身份合并为一次数据库往返。
   - 增加 Agent 列表和概览接口基准。CI SQLite 测试库、GitHub AMD EPYC runner 的结果：
     - Agent 列表：30/100/500/1000 台分别约 0.72/1.50/5.50/11.47 ms/op。
     - 概览接口：30/100/500 台（另含 1000 个代理）分别约 0.88/2.44/13.07 ms/op。
   - 以上为合成基准，不代表生产数据库或用户网络实测。浏览器测试静态服务对 API/WebSocket 使用 mock；72 个页面状态（6 页面 × 4 主题 × 3 视口）全部通过，dashboard-ready 约 0.74–0.80 秒。静态测试服务不启用生产 SPA gzip，故该时间和资源字节数不能当作线上网络延迟。

4. **Go 工具链与依赖**
   - Server 模块、Docker builder、安装器和相关工作流统一固定 Go 1.27.5；安装器下载官方归档后校验 SHA-256，安装路径为独立版本目录并验证重复安装幂等性。
   - pgx 升级至 5.9.2，x/text 升级至 0.41.0，x/sync 升级至 0.22.0；CI 的 `go mod tidy -diff` 已通过。
   - amd64 Go 归档 checksum 与重复安装校验通过；Server linux/amd64、linux/arm64 镜像构建验证通过，未推送镜像。

#### 当前提交与 CI 证据

当前代码提交基线：`0de7311ad43f0b1000ec78097337c1b1813b95ba`。该提交上已确认：

- [S5M-Server CI #52160863204](https://github.com/Tony855/S5M-Master/actions/runs/52160863204)：普通 PostgreSQL 17 全量测试通过；Race 测试运行中，govulncheck、vet、管理端检查和 Server build 尚待执行。
- [Installer Validation #52160863216](https://github.com/Tony855/S5M-Master/actions/runs/52160863216)：通过，包含 PG17 本地测试路径、原生安装器、Agent runtime、Agent 列表与概览性能基准。
- [Admin Browser Acceptance #52160863186](https://github.com/Tony855/S5M-Master/actions/runs/52160863186)：通过，72 个页面状态全部通过。
- [Mihomo DNS Core integration #52160863174](https://github.com/Tony855/S5M-Master/actions/runs/52160863174)：通过。
- [S5M-Server source archive #52160863214](https://github.com/Tony855/S5M-Master/actions/runs/52160863214)：通过。
- [Documentation validation #52160863160](https://github.com/Tony855/S5M-Master/actions/runs/52160863160)：通过。
- [S5M-Agent image validation #52160863238](https://github.com/Tony855/S5M-Master/actions/runs/52160863238)：验证通过；PR 场景下发布、离线归档和 Release 步骤均跳过。
- [S5M-Server multi-architecture image validation #52160856252](https://github.com/Tony855/S5M-Master/actions/runs/52160856252)：linux/amd64 与 linux/arm64 构建通过，明确 no-push。

上一轮 PG17 测试暴露的心跳窗口、回滚阶段持久化和测试数据标记预期问题已在当前提交修正；不得将上一轮失败的 CI 结果计为通过。当前仍以 Race、govulncheck、vet 和最终 Server build 全部通过作为 Server CI 收口条件。

PR #691 继续保持 Draft；未合并 main、未部署、未发布。


### 3.69 govulncheck 因旧版 SSA 解析器不兼容 Go 1.27 的 CI 修复（代码已提交，待同 SHA 验证）

- 故障证据：S5M-Server CI 的 govulncheck 步骤在 golang.org/x/tools v0.29.0 的 SSA 构建阶段 panic，错误为 `unexpected expr: *ast.KeyValueExpr`；扫描器没有完成分析，因此该次运行不能作为“无漏洞”结果。
- 根因定位：工作流固定使用 govulncheck v1.1.4，该版本依赖的旧版 golang.org/x/tools 不支持当前 Go 1.27 AST 语法。该错误属于扫描器解析器崩溃，不是已确认的项目依赖漏洞。
- 修复：提交 `dae4ff7cb2bd4447996890b311aa1ae0d7fe85ec`，将 Server CI 的 govulncheck 固定版本升级到 v1.9.0，保留版本固定，不使用浮动的 @latest；并在工作流中注明旧版 SSA 解析器与 Go 1.27 AST 的兼容问题。
- 安全门禁仍保持严格：govulncheck 发现漏洞或执行失败时，步骤仍会使 CI 失败；没有通过忽略 panic、吞掉退出码或跳过扫描来规避检查。
- 外部技术依据：Docker Moby 在相同的 `unexpected expr: *ast.KeyValueExpr` 故障上升级 govulncheck 到 v1.9.0，并确认新版本可完成分析（参考 https://upd.dev/docker/moby/compare/v27.0.0-rc.2...master ）。
- 验证边界：本提交只修复工作流版本；必须等待 `dae4ff7` 对应的 S5M-Server CI 完整执行，并确认 govulncheck、Race、vet、管理端检查及 Server build 全部完成。旧 SHA 的成功结果不替代本次验证。
- 本次只更新 dev 工作流和台帐；PR #691 继续保持 Draft，不合并 main，不部署、不发布、不操作真实 Agent。

## 3.70 Mihomo DNS Core CI：补齐 x/crypto v0.54.0 校验和（2026-12-28）

- 依据：PR #691 在提交 `eb6d2c96b59c45d285d13598fd865ea088183b4a` 的 Mihomo DNS Core 集成测试失败；日志明确指出 `server/internal/app` 导入 `golang.org/x/crypto/bcrypt` 时，`server/go.sum` 缺少 `golang.org/x/crypto v0.54.0` 的模块内容校验和。
- 根因：`server/go.mod` 已将 `golang.org/x/crypto` 固定为 `v0.54.0`，但 `server/go.sum` 仅保留旧版 `v0.31.0` 校验记录，导致干净 CI 环境无法完成测试依赖校验。
- 修复：为 `server/go.sum` 补齐 `v0.54.0` 模块及 go.mod 两条官方校验和；未调整依赖版本、未跳过测试、未放宽校验。
- 代码提交：`10be4c528217dbf2dc17f4dabe4a14647411f038`。
- 验证边界：修复已提交到 `dev`，等待该提交对应的 Mihomo DNS Core 与 S5M-Server CI 重新执行；在新一轮结果完成前，不标记验证通过。


## 3.71 GitHub Actions 触发去重与发布边界收敛（2026-12-28）

- 问题：同一 dev 分支提交同时触发 push 与 pull_request 验证，造成 Server CI、Installer Validation、管理后台浏览器验收及 Agent 镜像验证重复执行；Agent 镜像工作流的 push 入口还会在普通代码提交时启动镜像构建，和本批仅需验证代码的目标不符。
- 修复提交：`f49e92159eb9a51b310841c10673b3fbd47e10af` 移除以下工作流的普通 push 触发：Admin Browser Acceptance、Installer Validation、S5M-Agent image、S5M-Server CI、S5M-Server image validation、Source Archive Validation。S5M-Server image validation 的 PR 触发不再限制目标分支为 dev，确保面向 main 的 PR #691 也能执行 no-push 构建验证。
- 后续修正：检查发现 Server CI 触发段在首轮批量变更后残留了 push 分支列表，已在提交 `0d019bbbecf2d58c1ec6b2ab60e3b6a3754d643a` 重建为单一 pull_request 触发段，保留原有 paths 过滤范围。
- 发布边界：Agent 镜像 PR 工作流仍只执行验证与 no-push 构建；正式发布仍仅保留 workflow_dispatch 显式入口，并继续由既有发布保护检查限制正式发布分支。S5M-Server 镜像仍由手动 workflow_dispatch 控制；Server source release 仍仅由 `s5m-server-v*` 标签触发。
- 预期效果：普通 dev 提交不再单独启动上述 push 工作流；PR synchronize 事件负责执行匹配路径的验证，减少重复执行。未取消已启动的历史运行；当前 GitHub 连接没有取消 workflow run 的写入接口。
- 验证状态：工作流 YAML 触发段已回读检查；需以本次最新 SHA 对应的 PR workflow runs 作为最终验证证据。未合并 main、未部署、未发布镜像。


## 3.72 Server CI 依赖整理门禁失败及修复（2026-12-28）

- 验证依据：工作流 [S5M-Server CI](https://github.com/Tony855/S5M-Master/actions/runs/52162691177) 在 `go mod tidy -diff` 阶段失败，后续 PostgreSQL 17 全量测试、Race、govulncheck、vet、管理端检查和构建均被跳过。该运行不能计为 Server CI 通过。
- 根因：CI 的 Go 1.27.5 工具链重新整理模块图时，发现 `server/go.mod` 保留了不再需要的间接依赖 `golang.org/x/net v0.56.0`、`golang.org/x/sys v0.47.0`、`golang.org/x/term v0.45.0`；`server/go.sum` 也保留相应旧校验记录、`golang.org/x/crypto v0.31.0/go.mod` 和 `golang.org/x/text v0.40.0` 旧记录。
- 首轮修复：提交 `b7908c4e80020605fb3170bb68e136c071aab5ce` 从 go.mod 移除三项过期间接依赖；提交 `83fe315a05098e8ecd714fa52874dc4d3571699a` 清理了部分旧 go.sum 记录。后续同 SHA CI 仍失败，证明首轮清理不完整。
- 验证状态：修复已提交到 dev，等待最新 SHA 的 Server CI 重新执行。当前环境无法直接在本地联网执行 Go 模块下载，因此以 GitHub Actions 中的 Go 1.27.5 `go mod tidy -diff` 结果作为最终一致性验证；未通过之前不标记完成。
- 安全边界：PR #691 保持 Draft；不合并 main、不部署、不发布镜像。


## 3.73 台帐执行跟进与剩余工作重新盘点（2026-12-28）

### 本轮已完成

1. **Server CI 依赖整理失败已针对性修复**：最新失败日志定位为 `go mod tidy -diff` 发现过期间接依赖和旧校验记录；已在 `b7908c4e80020605fb3170bb68e136c071aab5ce`、`83fe315a05098e8ecd714fa52874dc4d3571699a` 修正 `server/go.mod` 与 `server/go.sum`。未移除 tidy 门禁。
2. **进一步收敛 Agent 镜像验证触发**：检查发现审计台帐的 `docs/audits/**` 路径会无关地启动 Agent 镜像构建验证；提交 `e5b5aeab29a263ee4159f492cb753748205b781a` 从 Agent image PR paths 中移除该路径。Agent 源码、部署脚本、Host Isolation 合约和 Agent 配置生成相关代码仍保留触发验证。
3. **最新工作流触发规则回读**：PR #691 仍由 pull_request 工作流验证；Server source archive 和 Documentation validation 已在修复依赖的 SHA `8b80fdcbf5a59d14300cb538a1d4cfaf6cc2959a` 上通过，见 [Source Archive Validation](https://github.com/Tony855/S5M-Master/actions/runs/52162877423) 与 [Documentation validation](https://github.com/Tony855/S5M-Master/actions/runs/52162877470)。

### 当前验证边界

- SHA `8b80fdc` 的 Server CI [仍在排队](https://github.com/Tony855/S5M-Master/actions/runs/52162877515)，尚未执行 tidy 修复验证；Installer Validation [正在运行](https://github.com/Tony855/S5M-Master/actions/runs/52162877357)，Agent Runtime、原生安装器和 PG17 runner 均已启动，尚无最终结论。
- Admin Browser Acceptance [等待执行](https://github.com/Tony855/S5M-Master/actions/runs/52162877429)，Mihomo DNS Core [等待执行](https://github.com/Tony855/S5M-Master/actions/runs/52162877424)，S5M-Server 多架构构建 [等待执行](https://github.com/Tony855/S5M-Master/actions/runs/52162877414)。Agent image validation [等待执行](https://github.com/Tony855/S5M-Master/actions/runs/52162877410) 仍会在当前 PR 触发，因为 pull_request 的 paths 按 PR 相对目标分支的整体变更文件集合匹配，而 PR #691 本身包含 Agent 源码/部署相关变更；这是相关验证，不应误判为仅由审计台帐触发。移除 docs/audits/** 可避免未来只修改审计文档的独立 PR 无谓触发 Agent 构建，但不会屏蔽本 PR 中真实 Agent 变更对应的验证。
- 上述 SHA 后又有 Agent workflow 触发条件修订提交 `e5b5aeab29a263ee4159f492cb753748205b781a`；该最新 SHA 的匹配 PR 工作流结果仍需查询并验收。不得把 `8b80fdc` 的结果直接视为最终 SHA 的全量通过。

### 台帐剩余工作审计（以 3.1–3.72 为范围）

| 工作域 | 当前状态 | 仍需完成的工作 | 下一步顺序 |
|---|---|---|---|
| A 首次登录强制改密 | 已完成 | 仅处理新回归；存量管理员保持不被批量强制改密 | 不重复审计 |
| B WebSocket 稳定性 | 部分完成 | 永久忽略 context 的 handler 资源隔离策略；Agent 普通网络断线与慢操作交互；全连接生命周期压力/soak、Race 和 shutdown 收敛验证 | 等当前 Server CI 后，补全生命周期压力和资源边界测试 |
| C PostgreSQL 恢复 | 部分完成 | 已有 journal、启动前 advisory lock/catalog 核验及 fail-closed；仍需真实 PG17 子进程在每个持久化阶段退出/重启的完整矩阵、恢复失败阶段注入、Agent 授权状态一致性验证；任何未证明无歧义的状态继续 fail-closed | B 之后优先完成真实子进程中断矩阵，不放宽数据库保护 |
| D 管理后台性能 | 未完成整体验收 | 现有 API handler 合成基准和 mock 浏览器 72 状态验收，不等于真实服务性能；缺真实 API/WS 请求瀑布、首屏 JS/DOM、慢 SQL、移动/桌面性能与修复前后对比 | 在隔离 CI/本地真实 Server 环境采集，之后再批量优化 |
| E 全仓质量 | 未完成整体验收 | 最新 SHA 全量 Server CI、Race、govulncheck、Installer、DNS Core、多架构与剩余模块审计仍未全部完成；目前只有部分旧 SHA 单项结果 | 先完成当前 PR SHA 验证，再对未覆盖模块做分层审计 |

**本次不报整体百分比**：台帐没有统一工作量估算，按工作域的“已完成/部分完成/未完成”标记更准确。当前未发现需要回滚的产品代码；本轮新增的阻塞是模块 tidy 门禁，已提交修复，待 CI 证实。

**边界**：仅 `Tony855/S5M-Master` 的 `dev` 与现有 PR #691；PR 保持 Draft，不合并 main，不部署、不发布镜像、不操作真实 Agent。


## 3.74 Go 1.27.5 tidy 二次失败定位与 go.sum 精确收敛（2026-12-28）

- 验证证据：[S5M-Server CI](https://github.com/Tony855/S5M-Master/actions/runs/52162877515) 在 `go mod tidy -diff` 再次失败。日志给出精确差异：go.mod 中三项旧间接依赖已删除，但 go.sum 仍残留 `golang.org/x/net v0.56.0/go.mod`、`x/sys v0.47.0/go.mod`、`x/term v0.45.0/go.mod`、`x/text v0.40.0/go.mod`；`github.com/stretchr/testify v1.11.1` 两条记录顺序也与 Go 1.27.5 tidy 输出不一致。
- 修复：提交 `6bb22554c73bb88232720a13f4346b4125be0c31` 删除上述四条过期 go.mod 校验记录，并将 testify v1.11.1 的两条校验记录移动到 Go tidy 要求的位置。未更改依赖版本、未降低验证门禁。
- 验证状态：该精确修复尚未取得最新 SHA 的 `go mod tidy -diff` 结果；必须等待新 SHA Server CI。此前 `52162877515` 明确失败，不能计为通过。
- 后续状态：当前 PR head 仍会因为每次提交触发 pull_request 工作流而产生新一轮验证；所有结果只按同一最终 SHA 汇总。


## 3.75 PR #691 最新 CI 故障修复与全量改动重复代码审查（2026-12-28）

### 最新 CI 故障定位与修复

1. **Server Go module tidy**：
   - 最新失败证据：[S5M-Server CI](https://github.com/Tony855/S5M-Master/actions/runs/52163131068)。失败发生在 `go mod tidy -diff`，PostgreSQL 17 全量测试、Race、govulncheck、vet、前端检查和 Server build 均被跳过。
   - 日志给出的精确差异：`server/go.mod` 仍声明不再需要的间接依赖 `golang.org/x/net v0.56.0`、`golang.org/x/sys v0.47.0`、`golang.org/x/term v0.45.0`；`server/go.sum` 仍残留上述三个模块的旧 `/go.mod` 校验行。
   - 修复提交：`05d7f2832fa43a2777aacdb75b81bcefb45e74b6` 删除三项过期间接依赖；`a8ea26559fa3d11d6ff2bc9eb798820982d4a085` 删除对应三条旧校验行。保留 `go mod tidy -diff` 门禁，没有跳过或放宽检查。

2. **Agent 镜像工作流契约测试**：
   - 最新失败证据：[S5M-Agent image validation](https://github.com/Tony855/S5M-Master/actions/runs/52163131067)。Agent Go tests、go vet、初始化安全测试均通过；部署/升级/Host Isolation 合约步骤失败。
   - 根因：工作流已按要求移除普通 `push: branches: [dev]` 触发，但 `scripts/tests/s5m-agent-image-workflow-contract.py` 仍断言必须存在该 push 触发，测试契约与新工作流策略相反。
   - 修复提交：`34e4c4f5499253fc71e59b5fb93feafc483f6eb7` 将断言调整为要求 `pull_request` 和 `workflow_dispatch`，并明确禁止普通 push 触发。Agent 验证和受控发布入口均保留。

### PR #691 重复代码审查

- 审查范围：PR 相对 `main` 的完整变更清单；当前 54 个变更文件，覆盖 Go 服务端、Agent 测试、管理后台 JavaScript、工作流、安装脚本、测试和审计文档。对 25 个 Go 文件中的 433 个函数定义，以及管理端/测试 JavaScript 中 128 个函数定义进行了重复函数体与重复名称比对。
- 结果：**未发现完全相同的重复函数体，也未发现跨文件重复函数名**。未发现重复的源码文件或重复实现的独立功能模块。
- 已确认并修复一处真实冗余：`agent_websocket.go` 的密码修改、Agent 备注更新、Agent Token 生成三个分支，先手动向 request context 注入管理员与 WebSocket client，随后又调用 `runBrowserHTTPHandlerWithContext` 再次注入相同上下文。提交 `625c12f679025937ee6f4db63c665fe03dfe7aa2` 删除了三处多余的 context wrapping；统一由共享 helper 注入，取消重复代码，不改变 handler、鉴权主体或请求语义。
- 经检查保留的相似实现并非重复：
  - `runBrowserRPCWorker` 是旧测试调用入口，委托给 `runBrowserRPCWorkerWithSlots`，本身没有复制 worker 逻辑；现有异步 RPC 测试仍使用该入口，因此暂不删除兼容包装。
  - `expireStaleAgentEntries` 与 `expireStaleRemoteNodes` 都采用单次遍历和 copy-on-write，但分别处理 Agent 列表与 Dashboard 远端节点，字段、状态副作用不同；强行泛型化会增加回调/分支复杂度。
  - `withRemoteNodeCounts` 用于常规实时状态更新；`expireStaleRemoteNodes` 在过期扫描同一遍历中同步计算在线数和健康数，避免再扫描一次全量节点。保留两条不同热路径。
  - PostgreSQL restore journal 单元测试与真实 PostgreSQL 17 恢复/崩溃集成测试、Agent list 与 Dashboard overview 两个 benchmark 覆盖不同层次或 handler，不是重复测试。
- 本次没有为了“减少行数”合并职责不同的代码，也没有删除仍被测试或生产路径使用的包装函数。

### 最新 SHA 验证状态

- 上述修复后最新源代码提交为 `625c12f679025937ee6f4db63c665fe03dfe7aa2`；PR #691 仍为 Draft，base 为 `main`，head 为 `dev`。
- 最新 SHA 的新一轮 Actions 已触发，尚未完成：
  - [S5M-Server CI](https://github.com/Tony855/S5M-Master/actions/runs/52163504220)
  - [S5M-Agent image validation](https://github.com/Tony855/S5M-Master/actions/runs/52163504228)
  - [Installer Validation](https://github.com/Tony855/S5M-Master/actions/runs/52163504249)
  - [Mihomo DNS Core](https://github.com/Tony855/S5M-Master/actions/runs/52163504227)
  - [S5M-Server multi-architecture image validation](https://github.com/Tony855/S5M-Master/actions/runs/52163504223)
  - [Admin Browser Acceptance](https://github.com/Tony855/S5M-Master/actions/runs/52163504216)
  - [Documentation validation](https://github.com/Tony855/S5M-Master/actions/runs/52163504222)
  - [Source archive validation](https://github.com/Tony855/S5M-Master/actions/runs/52163504224)
- 在最新 SHA 的 Server CI 与 Agent image validation 完成前，不将上述两处修复标记为 CI 已验证通过；也不把前一 SHA 的失败结果移作最新 SHA 结论。

**边界**：只修改 `Tony855/S5M-Master` 的 `dev` 与现有 PR #691；保持 Draft，不合并 main，不部署、不发布镜像、不操作真实 Agent。


## 3.76 最新 SHA CI 反馈：修正两项过时的静态契约测试（2026-12-28）

- 最新 SHA `f9012772c1155b400fb80348e14fd1150d111d96` 的 [Agent image validation](https://github.com/Tony855/S5M-Master/actions/runs/52163614046) 中，Agent Go tests、go vet、初始化安全测试均通过；部署合约步骤失败。日志显示工作流契约测试使用全文 `"push:" not in workflow`，误把构建步骤的 `push: false` 和受控发布阶段的 `push: true` 当成事件触发器。实际 YAML 的 `on:` 事件块没有普通 `push` 触发。
- 修复：提交 `535736d24943eb4dc5b94b8e84b168fb4d63564f` 将断言限制在 YAML 事件触发块内，只禁止顶层 push 事件，不再误判镜像构建动作的 push 参数；随后提交 `09809c7843296cc7183d1ac84b85efb2a2f554df` 修正事件块切片边界，避免扫描事件块以外的构建配置。
- 最新 SHA `f9012772` 的 [Installer Validation](https://github.com/Tony855/S5M-Master/actions/runs/52163614064) 中，Go runtime、Agent runtime、Bash 语法和 PGDG 安全测试已通过；native installer job 的 `go-toolchain-contract.py` 失败。根因是契约测试仍强制要求已从 Go module tidy 清理的 `x/net v0.56.0`、`x/sys v0.47.0`、`x/term v0.45.0` 及对应校验和。
- 修复：提交 `0e0332cc4bb13f6dd45eeb5adaa29163d060f0ba` 同步删除上述过期依赖断言与 checksum 断言；未改动工具链版本、下载校验和或 Go 安装逻辑。
- 验证边界：以上是对失败日志的根因修复，必须在后续最新 SHA 的 Agent image validation 和 Installer Validation 中重新执行并通过，才可关闭问题。旧 SHA 的失败仍保留为历史证据。
- 同一 SHA 的 [Installer Validation](https://github.com/Tony855/S5M-Master/actions/runs/52163614064) PG17 runtime job 仍在执行；不能仅凭 Agent runtime 成功认定 Installer Validation 全部通过。



## 3.77 CI 契约测试二次收敛与 WebSocket 资源隔离复核（2026-12-28）

- Agent workflow contract 在本轮修复中已将触发器断言限制到 YAML `on:` 块，避免把 build-push-action 的 `push: false/true` 参数误判为事件触发。复核时又发现 `workflow_dispatch` 存在重复断言，提交 `7f98df598e785130fa9427a4670b4d7863a94467` 删除重复断言，保持单一、明确的契约。
- Go toolchain contract 已删除对 tidy 清理掉的三项过期间接依赖及其校验和的静态断言；工具链版本、架构 SHA256、Go 版本、Dockerfile 与 CI pin 检查仍保留。
- WebSocket 资源边界复核：每连接读 handler admission 在创建 goroutine 前由固定容量的 `browserEventsRPCReadsPerConnection` 限制；全局读/写 admission 分离；单个 handler 超时后 worker 先发出唯一 unknown-outcome 响应，但继续持有对应执行槽和写入顺序屏障直到 handler 真正退出，避免无法取消的写 handler 退出前放行后续写入。此行为有 `TestBrowserRPCDeadlineReportsWhileHandlerIsStillRunning` 覆盖。
- 不擅自“超时后释放”仍在执行的写操作槽位：handler 若忽略 Context，Go 无法安全强杀该 goroutine；过早释放会允许第二个写操作并发执行，破坏状态一致性。现有 admission 上限使活动 handler 资源受限，但永久忽略 Context 的外部调用仍是明确的剩余风险；下一步应继续审计所有 handler 的下游调用是否支持 context、是否存在无界 I/O/锁等待，并用压力测试验证隔离边界。
- 最新 SHA `e741d967671c82428559c80b40504abc21aafe3f` 的 CI 尚未全部完成：[Documentation validation](https://github.com/Tony855/S5M-Master/actions/runs/52164103114) 与 [Source Archive Validation](https://github.com/Tony855/S5M-Master/actions/runs/52164103102) 通过；其余工作流仍在排队或等待执行。该 SHA 的结果不能替代后续新提交 SHA 验证。

## 3.78 PostgreSQL 17 恢复活动连接边界测试补充（2026-12-28）

- 复核 postgres_restore_recovery_postgres_test.go：已有真实子进程在 prepared、original_connections_disabled、original_renamed、security_state_merged、candidate_promoted、store_reopened 持久化阶段主动退出，再由父进程重启恢复；另有 catalog 状态矩阵、歧义状态 fail-closed 测试。
- 新增 TestPostgresRestoreRecoveryRefusesActiveDatabaseConnections：分别覆盖原目标库仍有活动连接，以及候选提升后保留原库仍有活动连接的恢复场景。断言恢复拒绝自动重命名、保留 journal、保留全部数据库和原始数据标记。
- 此测试属于真实 PostgreSQL 集成测试，依赖 S5M_TEST_DATABASE_URL 与 S5M_TEST_APP_DATABASE_URL；未在本轮本地执行。必须以 PR #691 最新 SHA 的 PG17/Installer CI 结果验收，不能把新增测试视为已通过。
- 本次未改变生产恢复逻辑；不放宽 advisory lock、活动连接检查或 fail-closed 策略。

## 3.79 Browser WebSocket RPC Context 传播与资源边界复核（2026-12-28）

- 对当前 dev 的 browser WebSocket RPC 分发逐项复核：复用 HTTP handler 的分支统一经 runBrowserHTTPHandlerWithContext 注入 RPC context、管理员身份和 client；少数直接调用 recorder 的 handler（模板版本删除、Agent Mihomo 更新信息、节点配置读取/保存）也显式使用 browserRPCContext；Apply 快照创建和节点命令锁使用 RPC context。
- runBrowserRPCWorkerWithSlots 的超时路径仍保留执行槽和写入顺序屏障直到 handler 真正退出；read-only handler 在创建 goroutine 前取得每连接最多 4 个读许可，写操作等待之前的读操作结束；读写全局槽位独立。断线/超时不会因提前释放槽位而允许写 handler 重叠。
- 已有 PostgreSQL browser RPC context 集成测试覆盖一组 Store 查询/事务在连接池等待与 SQL 执行中途取消的行为；它依赖 PG 测试数据库环境，仍须由当前 SHA 的 PG17 CI 运行证明。
- 当前没有发现应立即删除的 context 注入或放宽超时槽位的安全理由；剩余工作是对 handler 下游文件/网络/锁调用逐一核实是否具备有界等待，并补充连接断开、慢操作与 shutdown 交叉压力/soak 及 Race 验证。未将本次静态调用链复核表述为 WebSocket 稳定性验收完成。
- PostgreSQL 活动连接测试的断言已调整为比较恢复前后 catalog 存在状态，确保原本不存在的辅助库不会被误判为应当存在；测试仍待当前 SHA CI 验证。



## 3.80 最终 SHA 自动化验收汇总与真实环境验收边界（2026-12-28）

- 验收基准：dev 当前提交 `50dacde9faffe87e10563c0f8b476979de144642`。该 SHA 的 8 项 PR 工作流全部完成且结论为 success：S5M-Server CI、Installer Validation、Server Multi-Architecture、Agent Image、Mihomo DNS Core、Admin Browser Acceptance、Documentation Validation、Source Archive Validation。Server CI 内 PostgreSQL 17 全量测试、Race Detector、govulncheck、go vet、前端语法/合同检查及 Server build 均通过。所有结果仅适用于该 SHA。
- Admin Browser Acceptance 工作流 `.github/workflows/admin-browser-acceptance.yml` 的实际步骤是启动 `python3 -m http.server` 提供 `server/web` 静态文件，再运行 Playwright smoke；没有启动 S5M-Server、连接真实数据库或建立真实后端 WebSocket。故该工作流只证明静态前端响应式/交互 smoke 通过，不能证明真实后台首屏、API/WS、SQL 或桌面/移动端端到端性能达标。
- Dashboard 与 Agent List benchmark 使用 `openTestStore`、`httptest` 和合成 Agent/Proxy fixtures，属于隔离 handler benchmark；不能替代真实服务环境测量。
- WebSocket 已有 Agent ping/cancellation、断线/重连、Master restart 后命令持久化重投、Browser RPC 并发/取消/慢客户端和 500 节点锁竞争测试；当前 CI 的 PG17/Race 通过证明上述已纳入测试的路径在该 SHA 通过回归，但不等于真实生产长连接 soak 或真实网络抖动验收。永久忽略 Context 的下游 handler 仍需按既有 3.77/3.79 风险边界审查。
- PostgreSQL 恢复子进程中断矩阵、活动连接保护与 fail-closed 测试已由该 SHA 的 PostgreSQL 17 全量测试及 Race 工作流通过；没有因此放宽 advisory lock、活动连接检查或歧义状态 fail-closed 策略。
- 本轮结论：该 SHA 的自动化 CI 验收关闭；真实后台性能、真实网络 WebSocket 长时间 soak 仍未验收。由于没有连接到可用的真实 staging 管理后台、授权会话和采集数据，本轮不伪造真实环境数据、不盲目做性能代码改动。最终全仓运行时验收不能标记为全部完成。
- PR #691 当前 head 为 `dev`，目标仍为 `main`。GitHub 不允许将 PR 的 base 设置为与 head 相同的 `dev`；创建一个与当前 dev 完全相同的新 head 再以 dev 为 base 会得到空 PR，不能承载现有差异。故本轮不创建空 PR、不重写分支、不改变 PR 目标；PR 继续保持 Draft，不合并 main。
- 边界：仅 Tony855/S5M-Master；不部署、不发布镜像、不操作真实 Agent，不把旧 SHA 的 CI 结果挪作新 SHA 结果。


## 3.81 管理后台 HTML/CSS 重复声明与级联冲突静态审计（2026-12-28）

### 审计范围与基准

- 审计分支：`dev`；基准 SHA：`c7298fe56d1b04a1329e1433924393ba750a48ca`。
- 文件：`server/web/index.html`、`server/web/app.css`、`server/web/admin-theme.css`、`server/web/vendor/element-plus.css`。
- CSS 加载顺序：Element Plus vendor → `app.css` → `admin-theme.css`。
- 本轮为只读静态审计，没有修改 HTML/CSS，没有执行浏览器 computed-style/截图视觉回归，也没有部署或重启服务。

### 静态扫描结果

| 项目 | 扫描结果 | 说明 |
|---|---:|---|
| `app.css` | 约 1,392 行、697 条规则 | 包含页面基础结构、组件和响应式规则 |
| `admin-theme.css` | 约 427 行 | 与基础样式存在较多组件级覆盖 |
| 两个自有 CSS 文件 | 1,002 条规则、532 个不同选择器 | 规则数量与选择器数量不等 |
| 重复选择器组 | 193 组 | 表示同一选择器多处声明，不等于全部错误 |
| 同一上下文内同属性不同值 | 104 组 | 潜在级联冲突，需要结合主题和媒体查询判定 |
| 跨自有 CSS 文件同属性不同值 | 179 组 | 一部分是主题覆盖，一部分可能是职责边界不清 |
| 自有 CSS 的 `!important` | 79 处 | 需逐项判断是否确有覆盖第三方组件的必要 |
| 媒体查询块 | 56 个 | 同一断点规则分散在多个位置 |
| HTML 内联 style | 58 处、42 种不同值 | 含重复静态布局样式，也可能含合理动态样式 |
| Element Plus 精确选择器重叠 | 15 个 | 包括按钮、弹窗、表格、空状态、标签、下拉菜单及 `:root` |

### 已定位的重复与覆盖候选

- `app.css` 中重复声明组包括：`.login-wrap`（约第 7、110 行）、`.login-card`（约第 8、111 行）、`.login-title`（约第 9、114 行）、`.login-title:after`（约第 10、115 行）、`.aside`（约第 12、86 行）、`.logo`（约第 13、87 行）、`.main`（约第 19、92 行）、`.top-bar`（约第 20、93、229 行）、`.stat-card`（约第 24、95 行）、`.card-panel`（约第 28、100 行）。
- 两个自有 CSS 文件对相同组件继续叠加全局覆盖，使基础布局与主题外观的责任边界不够清晰。
- 已发现的不同值候选包括：侧栏宽度 244px → 236px；导航项高度 46px → 44px（移动端 42px → 40px）；主内容 padding 26px → 25px；统计卡片 padding 22px → 19/20px；面板 padding 24px → 21px；弹窗圆角 16px → 14px；登录卡片圆角 24px → 18px。
- `.aside` 存在 244px 与 236px 的 `!important` 声明。不得仅凭数值不同删除其中一条；须先确定四套主题、断点和页面布局的实际预期。
- `max-width:760px` 在 `app.css` 有 21 个媒体查询块、在 `admin-theme.css` 有 9 个；`max-width:600px` 在 `app.css` 有 5 个；`max-width:380px` 在 `app.css` 有 6 个、在 `admin-theme.css` 有 1 个。相同断点被拆散，增加维护和覆盖顺序理解成本。
- HTML 中重复内联样式示例：`margin-top:10px` 出现 5 次、`width:100%` 出现 4 次；另有相似 flex/card 布局样式。只应把稳定静态样式提取为 class，保留依赖数据或状态的动态样式。
- 与 Element Plus 的精确重叠选择器包括 `.el-button`、`.el-button:active`、`.el-button--primary`、`.el-dialog`、`.el-dialog__header`、`.el-dialog__body`、`.el-dialog__footer`、`.el-table`、`.el-table th.el-table__cell`、`.el-empty`、`.el-tag`、`.el-dropdown-menu__item`、`.el-dropdown-menu`、`.el-dialog__title` 和 `:root`。这些多数可能是有意主题适配，不应批量清除。

### HTML 结构扫描边界

- 静态计数得到 `div` 开/闭标签 259/259、`section` 15/15、`template` 18/18；静态 ID 共 7 个，未发现重复 ID。
- Vue 动态组件、自闭合标签及属性中的箭头表达式会干扰简单正则解析。因此上述计数只作为初筛，不构成 HTML/Vue 模板完整 DOM 嵌套正确性证明；后续应使用 Vue SFC/模板编译器或浏览器实际 DOM 检查。

### 后续整改台帐（本节作为后续优化基准）

| 编号 | 整改项 | 处理要求 | 验收标准 |
|---|---|---|---|
| UI-CSS-01 | CSS 职责分层 | 明确 `app.css` 负责结构/布局，`admin-theme.css` 负责主题变量与外观；逐步迁移，不一次性破坏现有级联 | 四套主题的组件尺寸、布局和状态表现符合既定设计；无未解释的跨文件覆盖 |
| UI-CSS-02 | 清理重复选择器与重复声明 | 对 193 组重复选择器逐组分类；合并真正重复规则，保留按主题/状态/断点有意覆盖的规则并添加清晰组织 | 无无效重复声明；保留项有明确作用域与原因；视觉回归无变化或符合已确认设计 |
| UI-CSS-03 | 解决属性级级联冲突 | 对 104 组同上下文冲突和 179 组跨文件冲突逐项检查 specificity、源码顺序、主题作用域和媒体查询 | 每个冲突有唯一明确的最终规则来源；无意外覆盖、闪烁或主题串色 |
| UI-CSS-04 | 收敛响应式断点 | 整理 760px、600px、380px 等媒体查询，按页面/组件归组，避免无意义重复断点块 | 桌面、平板、手机及窄屏布局均通过浏览器检查；无横向溢出、遮挡和断点跳变 |
| UI-CSS-05 | 控制 `!important` | 对 79 处逐项分类；优先通过主题根作用域、选择器设计和加载层级解决；保留确实需要覆盖 Element Plus 的声明 | 无仅为压制自有 CSS 冲突而存在的 `!important`；必要覆盖有说明且回归通过 |
| UI-HTML-06 | 精简重复内联样式 | 审查 58 处内联 style，将静态重复样式抽取为语义 class；动态计算样式保持绑定 | 静态重复样式集中管理；Vue 动态样式、条件显示和运行时布局行为不变 |
| UI-HTML-07 | 模板结构与 ID 校验 | 使用项目实际 Vue 构建链/浏览器 DOM 检查模板嵌套、动态组件、重复 ID、无效属性和控制台错误 | 模板编译通过；运行时 DOM 结构有效；无重复 ID 和新增控制台错误 |
| UI-THEME-08 | Element Plus 覆盖边界 | 审查 15 个精确重叠及全部自定义 `.el-*` 规则，区分全局基础覆盖与主题专属覆盖 | 四套主题中按钮、弹窗、表格、空状态、标签、下拉菜单一致且无第三方组件意外回归 |
| UI-VISUAL-09 | 真实浏览器视觉回归 | 对五个管理页面、四套主题分别覆盖桌面与移动视口；检查弹窗、表格、菜单、表单、焦点态、滚动和溢出 | 提供可复核的真实浏览器截图/运行结果；不能以静态 CSS 扫描或静态文件 smoke 代替 |
| UI-PERF-10 | 样式与首屏性能复核 | 在完成结构清理后测量 CSS 解析/样式计算、首屏绘制及页面切换，不预先假定 CSS 是页面慢的根因 | 有整改前后同环境数据；不得以删除样式或功能换取表面指标 |

### 优化顺序与保护边界

1. 先建立四套主题、五个页面、桌面/移动视口的浏览器基线，再做 CSS 职责分层和重复规则分类。
2. 批量处理重复声明、属性冲突、媒体查询和 `!important`，每一批均保留可追溯的选择器/文件变更记录。
3. 再处理静态内联样式和模板结构校验；动态绑定、权限控制、交互逻辑不得因样式抽取而改变。
4. 最后运行真实浏览器视觉回归，并与后台真实 API/WS 性能测量分开记录，不能把 CSS 静态整改等同于页面加载慢已解决。
5. 保留现有四套主题、五个页面、响应式能力和全部业务交互；不堆叠新功能，不做无证据的大规模重写。

### 批量整改批次 1（2026-12-28，代码已提交，待 CI/浏览器验收）

- `UI-HTML-06`：将节点网络设置中重复三次的卡片、卡片标题/说明样式，以及主控 DNS 两个字段标签、上游网格和操作区静态布局从 HTML 内联 style 提取为语义 class；未改动 Vue 数据绑定、事件处理、条件渲染或业务逻辑。
- `UI-CSS-04`：将 `admin-theme.css` 中分散的 3 个 `prefers-reduced-motion: reduce` 块合并为 1 个，保留原有全部选择器和声明；未合并其他媒体查询，避免改变不同页面/断点规则的源码顺序。
- `UI-HTML-07` / `UI-THEME-08`：扩展 Chromium smoke，在每个页面/主题/视口检查实际 DOM 重复 ID，并验证主题背景/表面 token 已解析；该测试仍使用隔离 mock API/WS，不代表真实后端验收。
- `UI-CSS-02`：本批未批量合并跨区块重复选择器；静态扫描中的大量重复是有意的主题、状态或断点覆盖，需按 computed-style 证据分组，不能机械删除。
- 本批修改文件：`server/web/app.css`、`server/web/admin-theme.css`、`server/web/index.html`、`scripts/tests/admin-browser-smoke.test.js`、`scripts/tests/admin-ui-style-contract.test.py`。本地/远程 CI 尚未运行，所有相关条目保持待验证，不提前标记关闭。

### 当前状态

- 当前状态：**批量整改进行中**。第一批已提交；Admin Browser Acceptance、Installer Validation、Agent Image、Mihomo DNS Core、Server Multi-Architecture、Source Archive、Documentation 在第一批 SHA 上通过；S5M-Server CI 因恢复集成测试失败，不能将全仓 CI 记为通过。
- 第一批代码提交：8f9b72c065b8c9889a3c0f571ee39b18f8fc82dc。Admin Browser Acceptance 使用隔离 mock API/WS，结果只证明测试覆盖的 DOM/主题契约，不代表真实后端浏览器验收。
- 后续管理后台 HTML/CSS 优化以本节 UI-CSS-01 至 UI-PERF-10 为唯一基准，逐项更新状态、证据、提交和 CI 结果；已验证关闭的条目不重复审计，除非出现新的失败证据。
- 仅限 Tony855/S5M-Master 的 dev 与现有 PR #691；PR 保持 Draft，不合并 main，不部署、不发布镜像、不操作真实 Agent。

### 批量整改批次 2（2026-12-28，代码已提交，待 CI 验证）

- UI-HTML-06：继续抽取剩余重复静态内联样式：5 处错误状态重试区间距、4 处代理编辑/导入控件宽度、2 处节点 YAML 加载/错误状态间距、2 处节点配置说明区间距；不触碰 Vue 动态样式与绑定。
- UI-CSS-01：新增 4 个语义 class，集中承载上述重复静态布局；只增加明确用途的共享规则，不重排现有主题覆盖和媒体查询顺序。
- UI-CSS-02：本批只清除有直接证据的重复内联声明，不对 193 组 CSS 重复选择器作机械合并；主题、状态、断点覆盖仍须按 computed-style 逐组判定。
- 回归契约：新增断言校验 4 个共享 class 的使用数量及对应 CSS 声明；Admin Browser Acceptance 和静态样式契约均须在新 head 上通过后，才更新状态。

### 第一批验证结果（2026-12-28）

- 第一批 Admin Browser Acceptance：成功；workflow: https://github.com/Tony855/S5M-Master/actions/runs/52169141591
- 第一批 Installer Validation：成功；workflow: https://github.com/Tony855/S5M-Master/actions/runs/52169141589
- 第一批 Agent Image：成功；workflow: https://github.com/Tony855/S5M-Master/actions/runs/52169141601
- 第一批 Mihomo DNS Core：成功；workflow: https://github.com/Tony855/S5M-Master/actions/runs/52169141673
- 第一批 Server Multi-Architecture：成功；workflow: https://github.com/Tony855/S5M-Master/actions/runs/52169141705
- 第一批 Source Archive：成功；workflow: https://github.com/Tony855/S5M-Master/actions/runs/52169141690
- 第一批 Documentation：成功；workflow: https://github.com/Tony855/S5M-Master/actions/runs/52169141566
- 第一批 S5M-Server CI：失败；失败用例为 TestPostgresRestoreSwapsValidatedDatabaseAndInvalidatesRestoredSecurityState，restore_test.go:483，启动恢复检查发现候选数据库仍有 1 个活动连接。此项是独立的 PostgreSQL 恢复测试问题，未将其误记为 CSS 整改失败或通过；需单独修复并重跑完整服务端测试。




### 批量整改批次 3（2026-12-28，桌面/移动端分层样式，待 CI 验证）

- 先确认批次 2 的 8 项 CI 全部成功：S5M-Server CI、Installer Validation、Source Archive、Admin Browser Acceptance、Mihomo DNS Core、Server Multi-Architecture、Agent Image、Documentation 均成功；对应 head 为 `98ec2a945f478e41e81ae776dc1734015bd119d9`。
- `UI-HTML-06`：继续将节点配置工具栏/操作区、模板选择与创建区域、系统日志、备份恢复操作、代理表格与空状态等静态内联样式抽取为语义 class；修复一处重复 `class` 属性，合并为单一 class 列表；未改动 Vue 状态、事件、数据绑定和业务逻辑。
- `UI-CSS-01`：共享结构布局规则放入 `app.css`，主题色与组件外观仍由 `admin-theme.css` 管理，不改变 CSS 加载顺序。
- 桌面端：节点选择区、配置工具栏、操作按钮、模板工具栏和备份操作保持横向/弹性布局；代理桌面表格保持完整宽度与横向可滚动容器。
- 移动端：600px 以下节点选择、节点操作、备份恢复操作改为单列触控布局；模板选择控件占满可用宽度；日志高度改用动态视口单位；760px 以下代理表格保留最小可读宽度并在容器内横向滚动，代理空状态缩小内边距。
- 回归契约新增桌面与移动端独立断言，检查布局类、媒体查询、按钮触控尺寸、日志视口和表格宽度；CI 通过后再更新验收状态。真实设备/真实后端浏览器视觉验收仍未完成，不能标记 UI-VISUAL-09 关闭。


### 批次 3 复核修正（2026-12-28）

- 在逐标签检查中发现上一轮批次 3 的模板变更有 3 处静态 `class` 属性重复（两个节点 YAML 状态容器和一个节点说明区）；已合并为单一静态 class 列表，保留 Vue `:class` 动态绑定语义。
- 新增 HTML 属性完整性测试：允许 Vue `:class`，但禁止同一标签出现多个普通 `class` 属性。批次 3 以修正后的 head 重新执行全部 CI，未以修正前的 CI 结果作为验收。


### 批量整改批次 4（2026-12-28，窄屏与登录/模板布局，待 CI 验证）

- `UI-HTML-06`：抽取剩余登录表单、代理导入按钮和模板批量结果区域的静态样式；目标管理模板 `index.html` 的静态 inline style 已清零，动态 Vue `:style` 绑定不在清理范围内。
- 电脑端保留登录输入间距、40px 登录按钮、代理导入按钮间距和模板结果区间距；手机端 600px 以下调整登录字段间距、将登录按钮触控高度提升至至少 44px、取消代理导入按钮右边距并收紧模板结果区间距。
- `UI-VISUAL-09` / 浏览器验收：在现有桌面 1440px、平板 768px、手机 390px 之外增加窄屏手机 320px；继续覆盖四套主题和五个页面，检查页面/Body 横向溢出、DOM ID、主题变量和页面错误。
- 静态契约新增零静态 inline style 断言及登录/代理/模板区域桌面与移动端布局断言；只有新 head 全部 CI 成功后再记验收状态。

- 批次 4 的静态内联样式零计数断言在提交复核时发现正则转义多了一层，已更正为匹配真实 HTML `style="` 属性的 `\sstyle` 模式；以更正后的最新 head 运行 CI，不引用更早 head 的结果。


### 批次 4 CI 发现与修正（2026-12-28）

- 当前 head 的 Installer Validation 暴露旧契约断言仍要求完整 class 属性值等于 `node-config-load-state`；HTML 已正确将该 class 与 `empty-state` / `error-state` 合并为同一个 class 属性，因此属于测试断言过时，不是页面缺少样式类。
- 已将 `node-config-load-state` 与 `node-config-spaced` 的计数检查改为按 class token 计数，保留“两个状态容器、两个说明区”的数量约束；将在修正后的新 head 重跑完整 CI。


- 最新 Installer Validation 再发现 3 条新 class 的静态断言误将“class token 存在”写成“class 属性必须仅包含该 token”；实际 HTML 为避免覆盖原有语义类而采用多 token class 属性。已改为按 token 检查 `template-selector-toolbar`、`proxy-desktop-table`、`template-batch-results`，不要求丢弃原 class。Browser Acceptance 的 320px/390px/768px/1440px 四种视口交互测试已完成并通过；仍以最终 head 的完整 CI 为准。


### 批量整改批次 5（2026-12-28，移动端重复规则清理）

- UI-CSS-02：在 app.css 中确认 .backup-actions>.el-button,.backup-actions>label.el-button 的相同声明在两个 max-width:600px 手机媒体查询块中重复出现；删除后一个完全相同的声明，保留前一个移动端规则。该项具有相同选择器、相同媒体范围、相同声明的直接证据，不涉及主题覆盖或桌面规则。
- 桌面端：未改动桌面 .backup-actions 的 flex/换行布局、桌面按钮尺寸或任何桌面断点规则。
- 移动端：保留 600px 以下备份操作单列布局、按钮 100% 宽度、至少 42px 高度及居中内容；仅消除重复声明，不改变计算样式目标。
- 回归契约：新增静态断言，要求该移动端按钮尺寸规则只出现一次；原有桌面/平板/手机/窄屏四视口、四主题、多页面 Chromium smoke 保持不变。
- 本批提交：CSS 6bf784b10cee40404115b90bb395c4b6a20de957；契约测试 fcbb9f4483a60b9b48916e36fe91869b0dcdb94a。本批尚待最新 head 的 CI 验证，不提前标记验收完成。
- 保护边界：本批只处理一条有明确证据的重复移动端规则；其余重复选择器仍需按主题、状态、断点和浏览器 computed-style 分类，不做机械合并。


### 批量整改批次 6（2026-12-28，桌面/移动端浏览器计算样式断言）

- UI-VISUAL-09：扩展 Chromium 管理后台验收，在系统运维页面读取备份操作区真实 DOM computed style 和元素尺寸；不再只依赖静态 CSS 字符串断言。
- 桌面端与平板（视口宽度大于 600px）：断言备份操作区 computed display 为 flex，保护横向/弹性排列。
- 手机与窄屏手机（视口宽度不大于 600px）：断言备份操作区 computed display 为 grid、按钮最小高度为 42px，且按钮宽度与容器可用宽度一致。
- 上述断言在四套主题和既有 1440/768/390/320 视口矩阵中运行；测试仍为隔离 mock API/WS 的 Chromium 验收，不等同真实生产后端或真实设备验收。
- 本批浏览器测试提交：ff46e7a0b393b7ec69f9843c0958a35f7dd9ad56。当前等待最新 head CI；通过前不关闭 UI-VISUAL-09。


### 批量整改批次 7（2026-12-28，修正移动端浏览器宽度验收口径）

- CI 复核发现：批次 6 的 Chromium 浏览器测试中，移动端四主题的备份按钮宽度断言失败；失败原因是测试把按钮 border-box 宽度直接与父容器包含边框的 boundingClientRect 宽度比较，混淆了容器边框与内容区，不是已证实的 CSS 布局故障。
- 已修正测试：从容器 clientWidth 中扣除左右 padding，计算真实可用内容宽度，再与按钮 boundingClientRect 宽度比较；保留手机/窄屏四主题、42px 触控高度、grid 单列以及桌面/平板 flex 断言。
- 本批仅调整浏览器测试的尺寸测量口径，没有修改 CSS，因此没有改变桌面端或移动端样式行为。
- 修复提交：e4f9112c63ab0cd822d4b4d75ae99f4fad5672c1。需等待新 head 的 Chromium CI 复验，旧失败 run 不作为最终验收结论。


### 批量整改批次 8（2026-12-28，清理被 !important 完全遮蔽的移动端重复声明）

- UI-CSS-02：复核 app.css 中两个 max-width:600px 组件区块后，确认后一个区块的四条声明被前一个相同选择器、相同断点且相同目标值的 !important 声明完全遮蔽：config-node-selector 的 grid 布局、node-config-toolbar 的 stretch 对齐、system-log-viewer 的移动尺寸、backup-actions 的单列布局。
- 已删除这四条后置普通声明，保留前置有效规则及其他不重复的移动端声明（包括 config-node-select、工具栏按钮宽度、node-config-action-button、proxy-empty-state）。不修改桌面端 flex 备份布局，也不更改平板断点或四套主题。
- 同步更新 CSS contract：明确断言权威移动端规则存在、被遮蔽的重复声明不存在；备份按钮 42px 规则唯一性断言继续保留。
- CSS 提交：3f51f1328aff05464eb59edba200e25134248e7b；回归契约提交：48b4d8be306cef1d76cb3cb75ee1e6922cc506da。等待最新 CI 验证后再决定是否关闭该项。


### 批量整改批次 9（2026-12-28，补强桌面端备份工具栏验收）

- UI-VISUAL-09：在 Chromium 计算样式验收中增加桌面/平板断言，除 display=flex 外，继续验证 flex-wrap=wrap、备份操作控件数量不少于 2、首个按钮保持内容驱动的自然宽度（不拉伸为整行）。
- 手机/窄屏仍单独断言 display=grid、按钮至少 42px 高、操作控件完整保留且首个按钮填满容器可用内容宽度。桌面/平板与手机的布局验收不再共享一个弱断言。
- 本批仅增加浏览器测试，不更改 CSS 和 Vue 交互；视口/主题矩阵、横向溢出检测、页面错误与资源请求检测继续执行。
- 浏览器测试提交：168a2f1cc16a4b1e5b2f282f70e19e7f9a9c3828。等待最新 head CI 复验。


### 批量整改批次 10（2026-12-28，CSS 选择器组内部重复项清理）

- UI-CSS-02：扫描发现 app.css 两个逗号分隔的 selector list 各自重复包含一个完全相同的选择器：.node-yaml-editor textarea，以及 .instance-identity-top。删除重复 token，保留每个 selector list 的其他成员、声明块和源顺序。
- 该修改不改变桌面/平板/手机断点、选择器匹配范围（重复 token 原本不会扩大匹配范围）、主题覆盖或任何声明值。
- CSS contract 增加反向断言，防止这两个 selector list 再次出现重复项。
- CSS 提交：3d400837f79291ae9668decba9a8deada33fe1ad；测试提交：0d12594c382bec0af574e4b17629cc28ecd45dcd。等待最新 CI 验证。


### 批量整改批次 11（2026-12-28，桌面/移动端节点配置布局与 WebSocket 测试竞态）

- 最新前序 head `3a2fc81fef54e18902d97ab5b94a8e19f8370076` 的 8 项 PR 工作流中，7 项成功、S5M-Server CI 失败。失败定位为 `TestBrowserRPCDisconnectCancelsHandlerAndQueuedWrites`：handler 已收到 context cancellation，但测试立即读取全局 RPC slot 数量；worker 退出与 handler goroutine 的 deferred slot 释放并非同一个同步事件，导致偶发观察到 1 个槽位尚未释放。
- 修正测试同步：等待 handler goroutine 完成 deferred slot release，设置 1 秒有界 drain deadline；不改生产 RPC 并发/槽位逻辑，不用任意长 sleep 掩盖竞态。修复提交：`62ba4e81b6a4e8be941ea336fdefd73ff3956e94`。
- `UI-CSS-02`：在 `app.css` 的移动端 `max-width:600px` 节点配置工具栏规则中，确认后置 `.node-config-toolbar>.el-button` 重复声明了前一同断点规则已设置的 `min-height:40px`；删除后置重复属性，保留后置 `width:100%`，并保留前置 `flex:1 1 100%;min-height:40px`。不改变手机计算布局，不修改桌面/平板规则。CSS 提交：`fbf44ebf733e1141cd05fb39baead8cb21c50e0e`。
- `UI-VISUAL-09`：Chromium smoke 新增配置管理页真实 computed-style 断言。桌面/平板（宽度大于 600px）验证节点选择器为 flex、工具栏垂直居中、操作区为 flex 且按钮不拉伸整行；手机/窄屏（宽度不大于 600px）验证节点选择器为 grid、工具栏按钮纵向拉伸且至少 40px、操作区为单列 grid、按钮至少 42px 并填满可用内容宽度。覆盖既有四主题与 1440/768/390/320 视口矩阵。浏览器测试提交：`090c7a368b1210f9346260e3b058e1bcb43edded`。
- 静态 CSS contract 同步增加节点配置工具栏重复声明数量与属性唯一性检查，防止移动端 `min-height:40px` 再次被重复声明。测试提交：`b02e636980daaaaf6e289b49105debb10e3f1221`。
- 本批仍不将 CSS 整改与 WebSocket 测试失败混为一谈；真实后端/真实设备视觉回归未完成。上述新提交必须以最终 head 的完整 CI 结果验收。


### 批量整改批次 12（2026-12-28，登录页分端验收与移动端主内容区级联清理）

- `UI-CSS-02`：对 `app.css` 与 `admin-theme.css` 的重复选择器重新按媒体查询上下文扫描。确认大量重复选择器属于基础结构与后续视觉层、主题状态覆盖或同一断点的分阶段属性补充；没有证据证明可安全合并的，不机械合并、不移动声明顺序。逗号分隔选择器列表未发现新的内部重复 token。
- `UI-CSS-02`：确认 `@media(max-width:760px)` 下早期 `.main{padding:16px 12px 28px}` 和后续 `.main{padding-top:14px}` 均被更靠后的同断点 `.main{width:100%;padding:14px 12px calc(28px + env(safe-area-inset-bottom));...}` 的 padding shorthand 完全覆盖；删除两条无效声明，保留最后的 safe-area 规则。只清理手机/窄屏规则，不修改桌面/平板主容器样式。CSS 提交：`d796008e1a13e28086238ebc1fc3cfbfe59af84f`。
- 静态 CSS contract 增加权威移动端 safe-area padding 存在性及两条被遮蔽声明不存在的断言，防止死规则回流。测试提交：`8712333940543883a8e23758f13cdb47a8f56a4d`。
- `UI-VISUAL-09`：Chromium smoke 在登录后端交互之前读取登录卡片真实 computed style 和 bounding box。桌面/平板（>760px）验证 40px 卡片垂直内边距、54px 标志和 27px 标题；普通手机（381–760px）验证 26px/22px 内边距、54px 标志和 24px 标题；窄屏手机（≤380px）验证 28px/22px 内边距、46px 标志和 22px 标题，并检查卡片不溢出视口。继续覆盖四主题与 1440/768/390/320 视口。浏览器测试提交：`04d1ee3cc5984d1a7887bffb8330618fe7e79a81`。
- 同步增加登录页分端静态 CSS 契约，保护桌面、普通手机、窄屏手机三个断点。测试提交：`d21bf8dd1315330415b5008351893dea6d215978`。
- 本批需等待最终 head 完整 CI；Chromium mock API/WS 测试通过不等同真实生产网络、真实设备或实际管理员登录验收。


### 批量整改批次 13（2026-12-28，修复窄屏登录卡片被覆盖的移动端样式）

- 复核批次 12 的最终 head CI，发现 Admin Browser Acceptance 在 320px 窄屏视口的四套主题均失败：登录卡片计算后的顶部 padding 为 26px，而既有窄屏设计断言要求 28px。
- 根因不是主题变量或浏览器差异：@media(max-width:380px) 中原有 .login-card{padding:28px 22px} 位于 @media(max-width:760px) 之前，后者的 .login-card{padding:26px 22px} 源码顺序更靠后，覆盖了窄屏规则。四套主题均受影响。
- UI-CSS-04 / UI-VISUAL-09：将窄屏 .login-card{padding:28px 22px} 放入现有后置 max-width:380px 规则，确保 320px 窄屏最终 computed style 为 28px；保留普通手机 381–760px 的 26px、桌面/平板 clamp 最大 40px。没有改变 54px/46px 标志、27px/24px/22px 标题的分端设置，也没有改动其他页面或主题覆盖。
- CSS 修复提交：0b92358c453e6d3bc4838cb19a5f481af0b7409f。
- UI-CSS-02 / UI-VISUAL-09：静态 CSS contract 增加窄屏登录卡片 28px padding 与窄屏标志/标题规则的联合断言，避免未来只保留标志缩小、却让卡片内边距被普通移动端规则覆盖。测试提交：b11ee5429f51155eb055077c0ceb7b5ac6625b8e。
- UI-VISUAL-09：Chromium smoke 进一步增加桌面/平板登录卡片水平 padding=40px 的 computed-style 断言，与既有垂直 padding=40px、普通手机 26px/22px、窄屏 28px/22px 检查分端执行；不改变样式本身。浏览器测试提交：f9c010e4ae5f20f07e5096dc0cc6f5b1a5e89256。
- Chromium smoke 已有真实 computed-style 断言覆盖四套主题与 1440/768/390/320 视口；此次修复保留 320px 断言为 28px，不通过降低测试预期掩盖 CSS 级联缺陷。
- 继续清理同一缺陷留下的死规则：删除早期 max-width:380px 媒体查询中已被后置规则覆盖的 .login-card padding 声明，只保留后置窄屏权威声明；不影响同一媒体查询内的 .grid-cards 单列布局。CSS 清理提交：cadc20154479cdd098f235a78b16b5b2d1739665。
- 静态 contract 再增加 padding 声明唯一性及早期死规则缺失断言，防止重复声明回流。测试提交：608a0439841350c971aa6dcbd21075433d944e0a。
- 本批提交后的全量 PR CI 尚待运行；必须以最终最新 head 的 Admin Browser Acceptance 与其余工作流结果为准。此前 head 204d1bf46df4a99e689426541d0f0894b0d3fcfd 的 Admin Browser Acceptance 失败，其他 7 项成功；旧 head 结果不作为新提交的验收结果。
- 真实后端、真实设备及管理员登录性能仍未验收；此修复仅关闭窄屏登录样式级联缺陷，不宣称解决后台加载慢问题。


### 批量整改批次 14（2026-12-28，代理筛选触控尺寸与仪表盘分端样式级联清理）

- `UI-CSS-02` / `UI-VISUAL-09`：发现 `app.css` 原本为 `.group-tab` 设置 40px 最小触控高度，但后加载的 `admin-theme.css` 将桌面/平板覆盖为 34px、手机覆盖为 32px，造成静态 CSS contract 与浏览器最终计算样式不一致。修复主题样式：桌面/平板和手机/窄屏均恢复 `min-height:40px`；保留桌面与移动端各自的 padding、字体和换行布局。
- 同时删除 `admin-theme.css` 中被后置主题规则完全覆盖的旧 `.group-tab` / `.group-tab.active` 规则，不动主题激活态专属选择器及移动端 `.group-tabs` flex-wrap。
- 主题 CSS 修复提交：`78661bceabb417523d52016e5e237fe193bdf63f`；代理筛选按钮四主题/四视口 computed-style 浏览器检查提交：`6fbd57ffd9f871b20aafe6f45548a3c938f426dd`；主题 CSS 静态契约提交：`942b0e64c645bbbcb14d610d8970ad8d8a7706a0`。
- `UI-CSS-02`：进一步确认手机断点内早期 `.logo` padding、`.top-bar` 高度/间距、`.stat-card` padding、`.stat-title` 间距和 `.stat-value` 字号均被后置同断点规则覆盖。移除这些死声明，保留有效的移动端最终值：logo `13px 16px 10px`、top bar `56px/16px`、统计卡片 `14px 13px`、统计数值 `clamp(19px,5.6vw,24px)`。不改桌面/平板声明及任何 Vue 绑定。
- 仪表盘 CSS 清理提交：`6f4aca5b91a5b9815fe6801436b88161eee60383`；Chromium 增加桌面/平板与手机/窄屏 dashboard computed-style 分端断言提交：`4d68e7e63e550189f68268ba7a998cfbcbc761cc`；静态 CSS contract 提交：`40be1cad6de88ff518ebeada0727826aeb6e8918`。
- 仪表盘浏览器断言覆盖 1440/768px 桌面/平板 top bar 64px、统计卡片 22px padding、桌面 logo spacing；390/320px 手机 top bar 56px、logo padding、统计卡片 14px/13px 和统计数值字号范围。代理筛选触控高度覆盖全部四主题与四视口。
- 前一 head `3c4661e5e5d27f2200435b62d7ffe2289b30ff7b` 的 Admin Browser Acceptance、Agent Image、Installer Validation、Mihomo DNS Core、Documentation、Source Archive 已通过；S5M-Server CI 与 Multi-Architecture 当时仍在执行。以上结果不代表本批新提交已通过；本批须以新 head 全量 CI 为准。
- 本批不声称解决真实管理员后台加载慢问题；Chromium 仍为 mock API/WS 验收，真实后端、生产网络和真实设备体验待单独测量。


### 批量整改批次 15（2026-12-28，修复仪表盘顶部栏主题级联覆盖）

- 批次 14 最新 head 的 Admin Browser Acceptance 失败。日志明确显示四套主题下桌面/平板 `.top-bar` 的 computed min-height 均为 54px（目标 64px），手机/窄屏均为 54px（目标 56px）；不是浏览器偶发问题，也不是测试 mock 造成。
- 根因：基础样式 `app.css` 已有桌面 64px、移动端 56px 的分端设计，但后加载的 `admin-theme.css` 桌面基础规则将 `.top-bar` 覆盖为 54px；移动端规则只改 margin/padding，继承了主题层 54px，导致两端均被覆盖。
- 修复 `admin-theme.css`：桌面/平板主题层显式恢复 `min-height:64px`；`max-width:760px` 手机主题层显式设置 `min-height:56px`，并将移动端 margin-bottom 恢复为 16px。保留桌面/移动端各自 padding、圆角及其他页面布局，不修改 Vue 绑定和主题变量。
- CSS 修复提交：`721588a694312d3801223bd2e9618f30bd614da9`。
- 静态回归契约新增针对后加载主题 CSS 的桌面 64px、移动端 56px 断言，防止主题层再次覆盖基础分端值。测试提交：`85a8f464a2ad477f01e40076f3f2ba7020a9fbd5`。
- 本批仅修复并锁定顶部栏分端尺寸；须以最新 head 的 Chromium Browser Acceptance 和完整 PR CI 结果验收，未通过前不标记关闭。真实设备和真实后端性能验收仍未完成。



### 批量整改批次 16（2026-12-28，修复主题层覆盖的桌面/移动端 Logo 间距）

- 复核 PR #691 head `6719f5ae5717335caf0ffa43c44c06cea836a07c` 的 Admin Browser Acceptance 日志，确认批次 14 的 dashboard 样式断言失败并非测试随机波动：四套主题在桌面/平板均计算为 logo 顶部 padding 24px（契约要求 28px）；手机/窄屏均计算为 12px 15px 9px（契约要求 13px 16px 10px）。
- 根因：后加载的 `admin-theme.css` 主题基础规则覆盖 `app.css` 的桌面 Logo 顶部间距；同一主题文件的 max-width:760px 规则又覆盖移动端 Logo padding。此前批次 14 对 app.css 的声明做死规则判断时，未将后加载主题层的实际级联纳入最终值核验，故批次 14 对 Logo 最终值的记录不准确。
- 已在 `admin-theme.css` 修正：桌面/平板 Logo padding 改为 `28px 22px 22px`；手机/窄屏改为 `13px 16px 10px`。不改动断点、Logo 尺寸、导航、Vue 绑定或其他主题变量。
- CSS 修复提交：`5d745698c11d63c20166bdd53e00ba61014ec8f5`。
- 此修复使后加载主题层与既有 Chromium 分端 computed-style 契约一致；但新提交的 CI 尚未返回，不能标记浏览器验收通过。需要在新 head 检查 Admin Browser Acceptance，并确认其余 PR 工作流完成。
- 后续 CSS 审计必须同时读取 app.css 与 admin-theme.css 的加载顺序及最终 computed style；不能仅凭单文件内的“后置声明”认定有效值。桌面/平板与手机/窄屏分别验收，四主题继续全覆盖。


### 批量整改批次 17（2026-12-28，移动端导航 CSS 重复规则收敛与分端验收）

- 跨文件复核 `app.css` 与 `admin-theme.css` 后，定位到 `app.css` 中移动端 `.aside .el-menu` 有两处声明横向 flex/滚动布局：早期规则设置 display、overflow-x、gap、padding、scrollbar-width；后续专用 Mobile navigation 规则再次声明 row nowrap、宽度约束、overflow、gap 和 padding，后者实际覆盖早期 padding 等重复属性。
- 本批删除早期移动端导航重复规则，保留唯一专用 Mobile navigation 规则作为权威布局；将 `scrollbar-width: thin` 合并到该规则，保持原有移动端单行横向滚动、触控导航顺序及滚动体验。桌面/平板基础导航规则不变。
- CSS 整理提交：`39a8c779e3752d25bcf8b5e76e4761f0df5e8a10`。
- Chromium 浏览器测试增加桌面/平板与移动端分别断言：移动端必须为 flex row、nowrap、overflow-x auto、thin scrollbar，且导航容器不得超出视口；桌面/平板不得继承移动端横向滚动。覆盖既有四主题与 1440/768/390/320 视口矩阵。测试提交：`8a657a09dacd922d4955319b29c8889ce84a278e`。
- 静态 CSS contract 增加旧重复规则缺失断言，并保护唯一权威移动端规则的 nowrap 与 scrollbar 设置。测试提交：`a3ebb001cb661e66b02425921965455c165d3a8d`。
- 本批尚待最新 head CI 验证；Chromium mock API/WS 测试仍不能替代真实设备验收。真实后台加载慢、后端慢请求/慢 SQL 与 WebSocket 生产链路测量仍未关闭。

### 批量整改批次 18（2026-12-28，修复主题层覆盖的仪表盘统计卡片分端内边距）

- 复核 PR #691 head `dca8cf5342beff947526ad499d5aa05b7e544224` 的 Admin Browser Acceptance #186 失败日志，确认四套主题均出现同一组 computed-style 失败：桌面/平板统计卡片 padding 计算为 `19px`（验收要求 `22px`）；手机/窄屏水平 padding 计算为 `14px`（验收要求 `13px`）。这是后加载主题 CSS 的真实级联覆盖，不是 Chromium 随机波动。
- 根因：`admin-theme.css` 的桌面主题规则 `.stat-card{padding:19px 20px}` 覆盖 `app.css` 的桌面统计卡片 `22px`；主题文件移动端规则 `.stat-card{padding:14px}` 又覆盖 `app.css` 的移动端 `14px 13px`。四主题都加载同一主题样式文件，因此全部受影响。
- 已修复 `admin-theme.css`：桌面/平板主题卡片 padding 改为 `22px`；手机/窄屏主题卡片 padding 改为 `14px 13px`。仅恢复已由浏览器验收明确要求的分端值，不调整断点、卡片布局、主题色、交互或 Vue 绑定。
- CSS 修复提交：`12468c184cbb0cd485ca3bff5ff756f05a119d8f`。
- 静态 CSS contract 增加后加载主题 CSS 的唯一声明与旧覆盖声明缺失断言，保护桌面/平板和手机/窄屏最终 padding。测试提交：`c889b681f05f79c834c39e95f3f15c9d920a7aac`。
- 本批尚未由新 head Chromium Browser Acceptance 验收；旧 head 的 Browser Acceptance #186 失败链接为 https://github.com/Tony855/S5M-Master/actions/runs/52180553344 。修复提交后必须以新 head 完整 CI 为准。真实后端加载性能、生产网络与真实设备视觉验收仍未完成。

### 批量整改批次 19（2026-12-28，清理登录页与内容面板被遮蔽的基础样式，增加分端验收）

- 对 app.css 重复选择器及最终加载顺序进行复核，确认登录页早期基础样式已被同文件后续 refined login 组件完整覆盖：旧 .login-card 的宽度、padding、背景、边框、圆角和阴影均被后置声明覆盖；旧 .login-title 的字号、字重、字距和 margin 被后置规则覆盖，仅 text-align:left 仍有独立作用；旧 .login-title:after 伪元素内容被后置 content:none 禁用。
- 清理旧登录页死样式：删除早期整条 .login-card 声明和被禁用的 .login-title:after；将早期标题规则收敛为仅保留有效的 text-align:left。保留 refined login 桌面/平板、普通手机和窄屏手机尺寸及后续主题覆盖。CSS 提交：210ec0c2b6aa564577fe5071af2cbe7c2005485e。
- 同时确认早期 .card-panel{padding:22px;margin-bottom:20px} 的 padding 被同文件后续桌面 padding:24px 覆盖，随后再由后加载 admin-theme.css 分端覆盖为桌面/平板 21px、手机/窄屏 15px。删除无效的基础 padding，只保留仍有效的 margin-bottom:20px；不改最终布局。此项与登录页 CSS 一并提交。
- UI-VISUAL-09：Chromium dashboard smoke 新增真实 computed-style 检查：桌面/平板内容面板上下/左右 padding 均为 21px；手机/窄屏上下/左右均为 15px。继续覆盖四套主题及 1440/768/390/320 视口，不降低既有验收预期。浏览器测试提交：b96aa02b0f68d01028f830e1a344372dba300483。
- 静态 CSS contract 增加旧登录卡片、标题字号、伪元素声明缺失检查，以及内容面板有效 margin 与分端 padding 声明检查，防止被覆盖的旧规则回流。测试提交：18926f4fcd0f08416d6742aa7bd30551c527ed8b。
- 批次 18 的 Admin Browser Acceptance #189 已通过：https://github.com/Tony855/S5M-Master/actions/runs/52180979336 。该结果验证批次 18，不代表本批新增的内容面板断言已通过。本批最新 head 必须重新执行浏览器验收和完整 CI。
- 本批仍未解决真实后端管理员页面加载慢；mock API/WS 的浏览器验收不能替代生产 API、SQL、WebSocket 并发和真实设备性能测量。


### 批量整改批次 20（2026-12-28，代理管理移动卡片样式级联去重与分端浏览器验收）

- 复核 server/web/index.html 的实际样式加载顺序：app.css 在前、admin-theme.css 在后。代理移动卡片的最终视觉布局由后加载主题层负责；基础层仍只需控制桌面隐藏状态及代理行的共享字号。
- app.css 原 .proxy-mobile-card 重复声明背景、边框、圆角、内边距、间距和阴影，均由主题层后续规则重新定义；.proxy-mobile-row 的 flex、gap 和 margin-bottom 被主题 grid 布局覆盖/遗留出多余行间距；标签固定宽度及值区 flex 也与主题 grid 列定义冲突。已收敛为基础 .proxy-mobile-card{display:none}、.proxy-mobile-row{font-size:13px}，删除被主题层接管或与 grid 不兼容的基础声明；保留代理操作区仍有效的共享布局规则。CSS 提交：dd0cafe62dfc6149a8079086e5f5b9221c9a24c8。
- UI-VISUAL-09：浏览器 smoke 在代理管理页增加真实 computed-style 探针，四主题 × 1440/768/390/320 视口分别验证：桌面/平板移动卡片隐藏；手机/窄屏卡片显示且使用 14px padding；代理行使用主题 grid、12px 列间距、7px 垂直 padding、无旧 flex margin；标签/值区字体分别为 12px/13px，值区 min-width 为 0。测试提交：7e283d8985d97d553ff5055bf64366386d89fe1f。
- 静态 CSS contract 增加基础层旧 flex/固定宽度声明缺失断言，并保护主题层卡片、grid 行、标签与值区样式。测试提交：ac6788dd7630bbe7d09eab9ba4906787fb057066。
- 本批修改未改变代理数据、Vue 绑定、桌面代理表格或代理操作逻辑；桌面/平板和移动端的显示职责分别保持。需以批次 20 最新 head 的静态测试、Admin Browser Acceptance 及全量 PR CI 结果为最终验收；在 CI 完成前不标记通过。
- 此项仅处理代理管理移动卡片的 CSS 级联冗余，不代表真实管理员后台慢加载问题已解决。真实 API、慢 SQL、WebSocket 生产链路及真实设备性能仍待独立测量。


### 批量整改批次 21（2026-12-28，Mihomo 模板节点卡片断点规则收敛）

- 配置/模板页面 CSS 复核发现 `.template-node-select` 在基础声明中先设 `min-width:0`，后续又单独声明 `min-width:220px`；后者才是桌面/平板实际生效值，形成同一组件跨文件尾部重复定义。已将 220px 桌面/平板最小宽度合并进唯一基础声明，删除后置重复覆盖；保留 `max-width:760px` 下 `width:100%;min-width:0` 的移动端覆盖，确保 390/320px 不继承桌面最小宽度。CSS 提交：2e2f17d5ad11e739434ea58ac67b77f1c3cad58f。
- 浏览器验收新增 Mihomo 模板节点卡片真实 computed-style 探针：四主题 × 1440/768/390/320；桌面/平板验证横向卡片与 220px 选择器最小宽度，移动端验证卡片纵向堆叠、选择器全宽且 min-width 为 0，同时验证按钮文本左对齐。浏览器测试提交：5f0c9f9ca11f4f5d2c2d6152acfc3f10e948ac69。
- 静态 CSS contract 锁定基础选择器唯一宽度职责、删除后置重复规则，并保护移动端覆盖和卡片纵向布局。静态测试提交：6b12aec477d25ae3202baa32aff919919cf59dc1。
- 额外检查确认 app.css/admin-theme.css 的其他同名规则多处属于主题态、交互态或断点覆盖；本批未做机械合并，避免破坏桌面/手机级联。未改动 Vue 数据逻辑、API 或模板业务行为。
- 本批最新 head 的 Admin Browser Acceptance、静态契约与全量 PR CI 尚待运行结果；不得引用前一批 CI 代替本批验收。后台真实 API/SQL/WebSocket 加载性能仍未测量，本批不宣称解决。


### 批量整改批次 22（2026-12-28，修正模板节点选择器移动端宽度验收方式）

- 复核批次 21 最新 head `310bb7a44704204d68d3a93238ab7a8a6660ab67` 的 Admin Browser Acceptance 日志，发现失败集中在四主题的 390px/320px 视口：浏览器 `getComputedStyle().width` 返回实际计算像素值（362px/292px），而测试错误地与声明值字符串 `100%` 比较。该失败是断言方法错误，不能据此判定 CSS 未铺满。
- 检查 `app.css` 真实级联：桌面/平板基础选择器保留 `min-width:220px`；移动端 `max-width:760px` 覆盖 `width:100%;min-width:0`；模板节点卡片在 `max-width:680px` 纵向堆叠。未发现需要改动的 CSS 视觉值，因此不为制造 CSS 提交而改写正确样式。
- 修正 Chromium 探针：增加节点按钮的实际 bounding-box 宽度和卡片内容区宽度，手机/窄屏以两者相差不超过 1px 验证全宽；保留桌面/平板横向卡片、220px 最小宽度，以及手机/窄屏纵向堆叠、min-width=0、grid 显示和左对齐断言。浏览器测试提交：`7fadf8ee0ea8eea71f4d94c30054553f51ce01d0`。
- 静态 CSS contract 增加移动端 `max-width:760px` 作用域断言，防止全宽覆盖规则意外泄漏到桌面/平板。测试提交：`1d3f3addab21a574daf63f5d3f460e26287f46ef`。 后续代码复核发现 Python 正则的括号转义多写了一层，已立即更正；修正提交：`ef21fc5bcf51f5ba1a8a885ecfc6fbdf18a6939c`。 浏览器几何断言还会检查内容区和按钮宽度均大于 0，避免未布局/未渲染时零宽度误通过。
- 本批修复后必须以最新 head 的 Admin Browser Acceptance 和全量 PR CI 为准；批次 21 Admin Browser Acceptance 失败链接： https://github.com/Tony855/S5M-Master/actions/runs/52182797615 。不能将批次 21 其他成功工作流当成本批验收结果。
- 本批没有解决真实后台加载慢问题。现有 Chromium 环境仍 mock API/WS；生产 API 延迟、慢 SQL、WebSocket 生命周期/并发及反向代理超时仍需真实后端测量。


### 批量整改批次 23（2026-12-28，配置管理桌面/移动端级联验收补齐）

- 复核 `app.css` 与 `admin-theme.css` 中配置管理节点选择、工具栏和操作区样式。确认基础桌面布局为横向 flex，目标选择器保留 240px 可读最小宽度；不把桌面规则合并进移动端规则，也不删除有意的主题/断点覆盖。
- 发现现有 Chromium 接受测试覆盖六个管理页面、四套主题和四种视口，但配置管理页缺少节点选择器、工具栏、操作区的独立计算样式验收。
- 新增配置管理浏览器探针：桌面/平板断言选择器、工具栏和操作区保持横向 flex；手机/窄屏断言选择器转为单列 grid、选择框占满内容宽度且释放 240px 最小宽度、工具栏按钮可见、操作区纵向排列。宽度按容器 content box 测量，排除主题 padding 对几何比较的影响。浏览器测试提交：`b4d4bbef5ac42e3c7236887c2ca7b3c7dc0ca788`、`fb42616ee994fb08a763076a631bc30202dd8d32`。
- 静态 CSS contract 锁定桌面横向布局及移动端 `max-width:600px` 断点覆盖，防止手机样式泄漏到桌面。静态测试提交：`94bda805e4fe8a0b23c565c05b5d9bf725ffc219`、`6ba73f853935520f9623cd7e127e7aef0b3fe4c1`。
- 本批未改动业务逻辑和视觉值：审计未发现配置管理相关样式需要更改，主要缺口是自动化验收不足。必须以本批最终 head 的 Admin Browser Acceptance 和静态契约 CI 作为验收结果。
- 真实后台加载慢问题仍未解决；当前浏览器测试 mock API/WS，不能代替真实 API/SQL/WebSocket/反向代理性能测量。


### 批量整改批次 24（2026-12-28，节点设备管理与系统运维桌面/移动端专项验收）

- 先复核 Batch 23 最新 head `72c305a9b8128d21cc3ecbaa2d7cb31280a21fb0` 的完整 PR CI：Source Archive、Multi-Architecture、Mihomo DNS Core、Admin Browser Acceptance、Documentation、Agent Image 共 6 项成功；S5M-Server CI 与 Installer Validation 失败。失败原因定位到静态 CSS contract 第 143 行的移动断点正则多转义一层，导致正确的 `@media(max-width:600px)` 规则无法匹配；S5M-Server CI 的 Go 全量测试、Race、govulncheck、vet 和 JS 语法检查均成功，失败发生在 admin UI contract 步骤；Installer Validation 也在同一 CSS contract 步骤失败，后续步骤因此被跳过。不能把这两个失败记为通过。
- 修复静态契约正则转义，并保留对配置管理移动端断点作用域的检查。修复提交：`5ec3be48d1a227e5cca7b7544116260009607faa`。
- 节点设备管理 CSS 复核：桌面宽屏使用列表/详情双列，平板（不大于 1100px）切换单列，手机（不大于 760px）进一步将筛选控件、详情卡片和操作按钮调整为移动布局；移动设备表格保留 660px、历史表格保留 560px 的可读宽度，并通过各自横向滚动容器承载。发现表格滚动容器缺少显式 `min-width:0`，为避免网格/窄屏内容最小宽度撑破父级，补入该约束；不改变表格数据、业务交互、桌面双列和移动端横向表格滚动行为。CSS 提交：`4357ff3380e65e85bd721136e94ef8cd6a94b0e2`。
- 节点设备管理 Chromium 探针增加桌面/平板/手机/窄屏的实际 computed-style 与几何检查：桌面宽屏双列、平板单列、桌面/平板筛选横排与详情双列；移动端筛选网格、详情单列、操作双列网格、表格内部横向滚动、容器边界不越屏。测试覆盖四主题与 1440/768/390/320 视口。浏览器测试提交：`2f6bb865c364bb295dd56b7dedf12e127070d892`；修正 grid track 测量方式提交：`301fc986f78b694ff7bfc89d13a02b7d46590b83`。
- 系统运维 Chromium 探针新增日志窗口检查：桌面/平板保留 55vh 上限与 180px 最小高度；手机/窄屏保留 45dvh 上限与 160px 最小高度；各端均检查独立滚动、保留换行、长日志 token 自动折行和视口内宽度。既有备份/恢复按钮桌面横排、手机单列与触控高度检查继续保留。浏览器测试同上提交。
- 静态 CSS contract 增加节点设备管理桌面/平板/移动端布局与日志窗口分端尺寸约束。静态测试提交：`4b313302067ff7264eec1408d1eec0bfeb49f713`；其中移动断点 regex 转义修正提交：`5ec3be48d1a227e5cca7b7544116260009607faa`。
- 本批没有发现足以证明必须改写节点设备管理或系统运维整体视觉布局的其他 CSS 缺陷；未机械合并主题、状态和断点规则。当前浏览器验收仍通过隔离的 mock API/WS 页面执行，能验证前端样式和基础交互，不代表真实生产 API、SQL、WebSocket、反向代理和移动设备性能已验证。后台实际加载慢仍列为未关闭事项。
- 本批修复与测试提交已推送到 `dev`；最终验收必须以本批最后一笔台帐提交对应的 head SHA 上重新运行的 Admin Browser Acceptance、Installer Validation、S5M-Server CI 及其余 PR 工作流为准。此前 Batch 23 的 6 项成功结果只用于定位，不替代本批新 head 验收。


### 批量整改批次 25（2026-12-28，代理批量操作与 Mihomo 模板管理分端验收、CI 遗留修复）

- 复核 Batch 24 最新 head `4ecf3231aee8f1852346795ca534357a4e159c43`：Admin Browser Acceptance、Agent Image、Source Archive、Documentation、Multi-Architecture、Mihomo DNS Core 共 6 项成功；Installer Validation 与 S5M-Server CI 失败。CI 链接：Admin Browser Acceptance https://github.com/Tony855/S5M-Master/actions/runs/52188049010；Installer Validation https://github.com/Tony855/S5M-Master/actions/runs/52188049123；S5M-Server CI https://github.com/Tony855/S5M-Master/actions/runs/52188049034。
- Installer Validation 的失败经日志确认是静态契约正则使用 `[^}]*`，在嵌套 CSS 规则遇到第一个右花括号时提前停止，未能匹配同一移动端媒体查询中后续的 `.node-config-actions`。这属于测试匹配表达式缺陷，不是 CSS 缺失。已将正则改为跨行非贪婪匹配，并保留 max-width:600px 断点作用域。修复提交：`e1f5a2d3f7095e29aa0c60fdcec8d82676ac5105`。
- 代理管理页补充批量操作栏响应式 Chromium 探针：桌面/平板验证水平 flex、Agent 选择器保留 260px 最小宽度；手机/窄屏验证垂直堆叠、选择器释放桌面最小宽度、提示/选择器/按钮填满各自可用行宽。覆盖四主题与 1440/768/390/320 视口。测试提交：`4f2a036927a078ca7cd4ba90da2b544b916cefd3`。
- Mihomo 模板管理页补充响应式 Chromium 探针：桌面/平板验证三列摘要、主操作横排、版本记录与版本操作横排；手机/窄屏验证摘要卡片紧凑间距与内边距、主操作单列、版本记录纵向堆叠、版本按钮网格及触控高度。既有模板节点选择器断点验收继续保留。测试提交：`4f2a036927a078ca7cd4ba90da2b544b916cefd3`。
- 静态 CSS contract 增加代理批量操作栏桌面/移动端职责，以及模板摘要、主操作、版本记录/按钮分端布局约束。静态测试提交：`5a7cd7d4b9ab6c39cc22bd2a552422b96ab187ad`；移动端 docker-controls 多行 CSS 规则匹配调整提交：`92a2b4926403b0010157961453faed16873feb40`。
- S5M-Server CI 的失败不是前端 UI：PostgreSQL 17 集成测试 `TestPostgresRestoreRecoverySurvivesSubprocessCrashAtPersistedStages/candidate_promoted` 在模拟子进程崩溃后立即检测到旧数据库有一个活动连接，恢复逻辑按 fail-closed 设计拒绝继续。未放宽生产恢复代码的活动连接保护。为测试夹具关闭 marker DB 空闲连接，并在子进程退出后增加最多 5 秒的测试夹具连接排空等待；若仍有连接，测试明确失败，不会终止或忽略活动会话。修复提交：`cc7c0722a653cd9c347ed0ace69787525aa900f3`、`2b990122b39d94588e08651065f86c4c2baaba3d`。该修复尚待 PostgreSQL 17 CI 重新验证，不能提前视为通过。
- 本批复核未发现代理批量操作或模板管理现有桌面/移动端 CSS 必须改写的视觉缺陷，因此没有为了制造 CSS 变更而改变布局值；本批主要补齐两页缺失的真实浏览器计算样式验收。所有探针仍使用 mock API/WS，不代表真实后台 API/SQL/WebSocket 性能已验收。
- 本批最终台帐提交后，必须对最新 head 重新运行 Admin Browser Acceptance、Installer Validation、S5M-Server CI 及其余 PR 工作流。Batch 24 的成功结果不得替代新 head 的验收。真实后台加载慢和生产 WebSocket 稳定性仍是独立未关闭事项。


### 批量整改批次 26（2026-12-28，修复代理批量操作栏失败 CI，桌面/移动端级联分离）

- 以 PR #691 实际最新 head \`fda475c03af80ccd37c252e5fe44264f9bd92b23\` 为基准重新核对 CI，而不是沿用前一轮口头报告中的旧 head。Admin Browser Acceptance #227 失败：https://github.com/Tony855/S5M-Master/actions/runs/52189301025；Installer Validation #3777 失败：https://github.com/Tony855/S5M-Master/actions/runs/52189301046。
- Admin Browser Acceptance 失败日志确认四主题下 desktop 1440 与 tablet 768 的代理批量操作 Agent 选择器计算最小宽度均未达到 260px。根因是基础规则 \`.proxy-bulk-agent-select{min-width:260px}\` 被更高特异性的通用 \`.docker-controls .el-select{min-width:0}\` 覆盖；这是实际 CSS 级联缺陷，不是浏览器断言错误。已将桌面规则限定为 \`.proxy-bulk-controls .proxy-bulk-agent-select{min-width:260px}\`，提高到与覆盖规则相同特异性并依靠后置顺序生效；移动断点同步使用同一组件作用域，继续明确 \`width:100%;min-width:0\`，不让桌面 260px 最小宽度泄漏到手机/窄屏。CSS 修复提交：\`8beeca19f6106883307aff123e383fe89be96adf\`。
- Installer Validation 失败日志确认静态契约测试第 196 行用连续字符串匹配 CSS 选择器组，但真实 CSS 在逗号后换行，测试没有允许合法空白。此项是测试匹配器缺陷，不是移动端样式缺失。已改用允许空格/换行的正则匹配，并修正正则自身的反斜线转义。测试提交：\`c015752e999462394f712b9d4adaf99d635e934c\`、\`487307b0435789952d5031fc0913004ce7bbdf72\`。
- 移动端仍保留原有 \`.docker-controls\` 在 max-width:760px 下的纵向堆叠与按钮/选择器全宽规则；主题层继续负责 proxy bulk controls 的移动端 stretch 与内边距。此次不把移动端布局规则扩散到桌面，不改 Vue 数据绑定、批量操作行为、四套主题配色或其他页面。
- 本批修复后的静态契约与 Chromium 浏览器验收尚待最新 head CI 重新执行；不能将旧 head 失败或此前其他工作流成功结果当成本批验收通过。若新 head 浏览器验收继续失败，必须读取新日志再修复，不能降低 260px 桌面可读宽度或移动端全宽断言。
- S5M-Server CI 的 PostgreSQL 17 测试此前在 Batch 25 已完成测试夹具连接清理修复，当前 head 的 S5M-Server CI 仍需确认最终状态；Installer Validation 的本轮失败发生在 CSS contract 步骤，后续安装器契约、ShellCheck、Go tests 等步骤被跳过，需以修复后的完整 CI 重新验证。
- 真实后台加载慢、生产 API/SQL/WebSocket/反向代理链路性能仍未关闭；隔离 Chromium mock API/WS 测试仅验证前端响应式布局与交互，不构成生产性能结论。


### 批量整改批次 27（2026-12-28，模板管理响应式契约与失败 CI 修复）

- Batch 26 最新 head \`bd8a6469590d4035264f98defb4ad3ea064f292d\` 的 Admin Browser Acceptance 成功：https://github.com/Tony855/S5M-Master/actions/runs/52189813284；Installer Validation 失败：https://github.com/Tony855/S5M-Master/actions/runs/52189813234。失败日志定位到 \`scripts/tests/admin-ui-style-contract.test.py\` 的模板移动端主操作区断言。
- 追查 \`server/web/app.css\` 后确认模板管理实际样式正确：桌面/平板 \`.template-action-row\` 为 flex 横向排列；\`@media(max-width:680px)\` 下为单列 grid，按钮全宽且最小高度 40px。失败原因是静态测试要求 CSS 规则精确等于 \`grid-template-columns:minmax(0,1fr)\`，但真实规则还包含合法的 \`gap:8px\`，导致误报；未发现需要改动视觉 CSS 的依据。
- 修正静态契约为结构化正则，只要求移动端 action row 是单列 grid，不因附加合法声明（如 gap）失败；同时检查正则转义，避免 Python raw string 再次过度转义。提交：\`7a80bf111204996952eed433069cf0039a474718\`、\`9b0d1f094eabe85865060db0cabb919570e5225e\`。
- 扩展 Chromium 浏览器验收：移动端/窄屏不只检查按钮可见，还检查模板主操作按钮宽度填满各自行；桌面/平板检查按钮保持 intrinsic width，不被拉伸为全宽。继续覆盖四主题和既有视口集合。提交：\`1d2db170fc383cba7577fff4d617f398d777b0ca\`。
- 本批 CSS 未作无依据变更：桌面 flex 与移动单列 grid 已正确；新增验收把实际布局约束明确锁定。后续以最终台帐提交对应的新 HEAD CI 为准，当前所有本批相关 CI 仍待重新执行，不能预先标记通过。
- Batch 26 最新 head 的 PostgreSQL 17 测试与 Agent runtime 子工作流已通过；S5M-Server CI 主工作流仍在运行，Multi-Architecture 仍在运行。详见 https://github.com/Tony855/S5M-Master/actions/runs/52189813297 和 https://github.com/Tony855/S5M-Master/actions/runs/52189813250。上述旧 head 状态不替代 Batch 27 最新 head 的重新验证。
- 真实后台加载慢及生产 API/SQL/WebSocket/反向代理性能问题仍未关闭；本批浏览器测试为前端响应式验收，不构成生产性能结论。


### 批量整改批次 28（2026-12-28，修复移动断点嵌套 CSS 契约误报并恢复双 CI）

- 以 Batch 27 最新 head `1e015c874201df4e337a33e3221ad353456399af` 复核全部工作流。Admin Browser Acceptance、Multi-Architecture、Mihomo DNS Core、Source Archive、S5M-Agent Image、Documentation 通过；Installer Validation 与 S5M-Server CI 失败。CI 链接：Admin Browser Acceptance https://github.com/Tony855/S5M-Master/actions/runs/52190327207；Installer Validation https://github.com/Tony855/S5M-Master/actions/runs/52190327188；S5M-Server CI https://github.com/Tony855/S5M-Master/actions/runs/52190327145；Multi-Architecture https://github.com/Tony855/S5M-Master/actions/runs/52190327136；Mihomo DNS Core https://github.com/Tony855/S5M-Master/actions/runs/52190327168；Source Archive https://github.com/Tony855/S5M-Master/actions/runs/52190327152；S5M-Agent Image https://github.com/Tony855/S5M-Master/actions/runs/52190327200；Documentation https://github.com/Tony855/S5M-Master/actions/runs/52190327211。
- Installer Validation 的根因在 `scripts/tests/admin-ui-style-contract.test.py`：原正则以 `[^}]*` 搜索整个 max-width:760px 媒体查询，但媒体查询中代理批量操作等前置规则已经包含闭合花括号，导致搜索在抵达模板选择器移动端规则前提前终止。CSS 实际规则存在且正确：桌面/平板基础规则保持 220px 最小宽度；移动断点下选择器全宽且 min-width 为 0。未改写视觉 CSS。
- S5M-Server CI 的 Go/PostgreSQL 17 测试阶段通过，最终同样在执行管理员 UI stylesheet contract 时因上述断言失败而退出；它不是独立的数据库恢复故障，也不是 Go 测试失败。不得把预期故障注入日志误判为失败根因。
- 静态契约现改为按花括号深度提取完整的 max-width:760px CSS 媒体查询块，再在块内验证模板选择器全宽规则；同时继续要求基础桌面规则唯一保留 220px、移动规则只声明一次，避免通过放宽断言掩盖真实级联回归。提交：`5bbc8f13fe998097f0f1f919690984b29f365caf`；随后修正 Python 正则字面量转义：`882c71aa61bad2145a024822a36096654cde6607`。
- 分端职责保持不变：桌面/平板选择器最小宽度 220px、模板节点卡片横向布局；手机/窄屏选择器 100% 宽且 min-width 为 0、节点卡片纵向堆叠。Batch 27 的四主题 × 1440/768/390/320 Chromium computed-style/几何验收继续保留，本批没有为了修复测试而改变移动或桌面视觉行为。
- 本批代码测试修复已提交；最新 head 的 Installer Validation、S5M-Server CI、Admin Browser Acceptance 与其余工作流必须重新运行，尚未验收通过。真实后台慢加载、生产 API/慢 SQL/WebSocket/反向代理性能仍未关闭；mock API/WS 浏览器验收不能证明生产性能问题已解决。


### 批量整改批次 29（2026-12-28，管理员菜单 HTML/CSS 冗余清理及桌面/移动端验收）

- Batch 28 最新 head `3223dc4cc7686204a241892809765a21639ecc0d` 的 8 项 PR 工作流全部成功：Admin Browser Acceptance https://github.com/Tony855/S5M-Master/actions/runs/52191261696；Installer Validation https://github.com/Tony855/S5M-Master/actions/runs/52191261666；S5M-Server CI https://github.com/Tony855/S5M-Master/actions/runs/52191261668；Multi-Architecture https://github.com/Tony855/S5M-Master/actions/runs/52191261667；Source Archive https://github.com/Tony855/S5M-Master/actions/runs/52191261674；S5M-Agent Image https://github.com/Tony855/S5M-Master/actions/runs/52191261670；Mihomo DNS Core https://github.com/Tony855/S5M-Master/actions/runs/52191261780；Documentation https://github.com/Tony855/S5M-Master/actions/runs/52191261663。
- 本轮对 `server/web/index.html` 做了标签属性重复扫描：当前文件 1,634 个标签，未发现同一标签重复属性；此前静态契约对重复静态 class 属性的检查继续保留。该结论仅限本次扫描的 HTML 文件，不代表所有动态 Vue 运行时 DOM 均已穷尽。
- 对 `server/web/app.css` 和 `server/web/admin-theme.css` 做选择器重复与声明冲突盘点。大量同名规则属于主题/状态/断点的有意分层，不能按字符串重复直接合并；本轮锁定管理员菜单区一组明确失效/无用规则：HTML 管理员菜单实际只渲染头像和下拉箭头，没有 `.admin-user-text` 节点；CSS 却先后声明该不存在元素隐藏和显示，且旧头像 34px/30px、箭头字号/边距声明被后续规则覆盖，属于遗留无效样式。
- 清理 `server/web/app.css` 中未被 HTML 使用的 `.admin-user-text` 规则、被后续同特异性规则覆盖的头像/箭头旧尺寸，以及被后续 32px 移动头像规则覆盖的旧 30px 声明。保留管理员菜单触发器的移动端触控区域与圆角规则；桌面头像继续 36px，移动端头像继续 32px，不改变菜单可访问名称或下拉行为。CSS 提交：`3eecde95d04657056dbec366a77aa4b281787ef0`、`73c731a0d73341921b9455fab0b6c46707267432`。
- 静态 CSS contract 增加约束：不允许重新引入未使用的 `.admin-user-text` 样式；头像桌面基础规则只保留一个权威声明；移动断点继续显式声明 32px 头像尺寸。测试提交：`43710e6f63752e6436045d5897ada092bf8631db`、`a5e70723d874765296969ac6e91a5bb6c1b67c16`。
- Chromium 浏览器验收新增管理员菜单可访问名称与头像实际计算宽度检查：桌面/平板 36px，手机/窄屏 32px；继续按四主题和现有视口矩阵执行。浏览器测试提交：`7b5dd1f171c15479539291500d32de7f81235ebd`。
- 当前批次 CSS/测试改动已提交，尚待本批最终台帐提交对应的新 HEAD CI。不能将 Batch 28 的 8 项成功结果当成本批验收结果。其他页面仍存在重复选择器和同上下文声明覆盖；后续须逐组结合 HTML 使用点、计算样式和主题/断点作用域审查，避免批量删除有意覆盖。
- 真实后台加载慢、生产 API/慢 SQL/WebSocket/反向代理性能仍未关闭；mock API/WS 浏览器验收不构成生产性能证明。PR #691 继续保持 Draft，不合并、不部署。


### 批量整改批次 29 补充（2026-12-28，管理员头像级联回归修正）

- Batch 29 最终 head `e927878e8a853b8dd8e4c935c7164795c722b1bd` 的 8 项 CI 中，7 项成功、Admin Browser Acceptance 失败。浏览器日志明确显示桌面 1440px 与平板 768px、四套主题下管理员头像 computed width 均为 32px，而验收要求桌面/平板 36px；失败不是移动端尺寸问题。失败工作流：https://github.com/Tony855/S5M-Master/actions/runs/52192385149。其余成功工作流：Installer Validation https://github.com/Tony855/S5M-Master/actions/runs/52192385143；S5M-Server CI https://github.com/Tony855/S5M-Master/actions/runs/52192385145；Multi-Architecture https://github.com/Tony855/S5M-Master/actions/runs/52192385204；Source Archive https://github.com/Tony855/S5M-Master/actions/runs/52192385132；S5M-Agent Image https://github.com/Tony855/S5M-Master/actions/runs/52192385123；Mihomo DNS Core https://github.com/Tony855/S5M-Master/actions/runs/52192385160；Documentation https://github.com/Tony855/S5M-Master/actions/runs/52192385117。
- 根因：HTML 按 `app.css` 后加载 `admin-theme.css`；后加载主题文件的桌面基础规则仍显式写为 32px，覆盖了 app.css 的 36px。此前台帐所述“桌面头像继续 36px”只描述 app.css 单文件规则，不符合实际最终级联结果；现已按浏览器实测纠正。
- CSS 修复提交 `90fcd8a23e8248249eb8e6773d5c2b9036515a5b`：主题文件桌面/平板头像明确设为 36×36px；max-width:760px 断点内明确设为 32×32px，移动触控触发器规则保持不变。
- 静态 CSS contract 提交 `cb1baac3f5fccd086690f38bf60d02835d0560e7`：新增针对最终加载主题文件的桌面 36px 和移动 32px 断点断言，避免只检查 app.css 而漏掉后加载样式表的级联覆盖。
- 当前最新代码 head 为 `cb1baac3f5fccd086690f38bf60d02835d0560e7`；该 head 的完整 CI 尚待执行/确认。不得把前一 head 的 7 项成功视为修复后代码已通过。浏览器验收仍须覆盖四主题 × 1440/768/390/320 视口，并验证实际 computed styles。
- 此次修复明确区分桌面/平板 36px 与手机/窄屏 32px，不把移动规则扩散至桌面；其他管理页面的 HTML/CSS 重复声明和真实生产加载慢问题仍在后续审计范围。


### 批量整改批次 30（2026-12-28，设备管理区重复移动端声明清理）

- 在继续审计 `admin-theme.css` 的重复选择器时，不按选择器重复次数直接删除。对照桌面基础声明、980px 平板断点、760px 手机断点及 HTML 设备管理区结构，确认两处移动端声明没有引入任何新的布局行为：`@media(max-width:760px)` 中的 `.instance-summary-secondary` 再次声明与桌面基础规则完全相同的两列 grid；移动端 `.instance-actions .el-button` 再次声明基础规则已有的 `width:100%`，仅 `min-height:34px` 是移动端新增约束。
- 清理提交 `df7ff46e6732466d81411bedef8a1ff1661e1e82`：删除重复的设备摘要两列声明与移动按钮重复的全宽声明；保留移动端设备卡片单列布局、操作区双列按钮网格和 34px 最小按钮高度。桌面端设备卡片仍为三列信息布局；平板 max-width:980px 仍为双列信息布局、操作区跨列横排；手机 max-width:760px 仍为单列卡片、双列操作按钮。没有将移动布局规则泄漏到桌面/平板。
- 静态契约提交 `998ce7138ca6015c7c4a31289b1b513e56a4fb5c`：锁定设备摘要 grid 只有一个权威声明、移动端按钮保留 34px 高度且不重复声明基础全宽行为。此处测试只锁定已确认的重复，不阻止未来确实需要的断点差异。
- 本批及头像级联修复当前需要以最新 head 的 Admin Browser Acceptance、Installer Validation 和 S5M-Server CI 验证；此前 Batch 29 head 的 Admin Browser Acceptance 已因主题层覆盖头像尺寸失败，不能以旧结果代替新 head 验收。PR #691 保持 Draft/open，不合并、不部署。
- 其他页面重复规则仍需逐个结合 HTML 实际使用点、CSS 特异性、来源顺序、媒体查询与 computed style 判断；当前扫描结果中的大量重复选择器是有效的主题/状态/断点覆盖，不作为删除目标。生产后台加载慢和真实 API/SQL/WebSocket/反向代理性能问题仍未关闭。


### 批量整改批次 31（2026-12-28，移动端样式契约顺序误判修复）

- Batch 30 head `d593e7753ceebbf1a380910960356ab89c776e5d` 的 CI：6/8 成功；Admin Browser Acceptance 已成功，桌面/平板/手机头像级联验收通过。失败项为 S5M-Server CI 与 Installer Validation，二者均在 `scripts/tests/admin-ui-style-contract.test.py` 第 65 行失败；其余 Go PostgreSQL 17 完整测试、Race、govulncheck、vet 均已成功，Agent runtime 检查成功。
- 失败根因不是移动端布局损坏，而是静态断言要求 `@media(max-width:760px)` 内必须以 `.layout` 作为第一个规则；头像尺寸修复把 `.admin-avatar` 放在同一媒体块的前面，实际 `.layout`、`.aside`、`.main` 移动端规则仍完整存在。原测试把规则顺序错误当成结构契约。
- 修复提交 `ca8a05d9feb3de904e8ca49c580c48ba41debdce`：改为在 760px 媒体块中独立匹配完整的 `.layout` 规则，不再依赖它必须位于媒体块首位；保留既有头像断言、侧栏全宽断言、主内容全宽断言。未放宽实际样式要求。
- 当前 head `ca8a05d9feb3de904e8ca49c580c48ba41debdce` 尚未完成新一轮 CI；此前 `d593e775` 的 6 项成功不等于此修复版本通过。新 CI 必须重新验证 Admin Browser Acceptance、S5M-Server CI 和 Installer Validation。
- CI 详情链接：Admin Browser Acceptance https://github.com/Tony855/S5M-Master/actions/runs/52193445900；S5M-Server CI https://github.com/Tony855/S5M-Master/actions/runs/52193446014；Installer Validation https://github.com/Tony855/S5M-Master/actions/runs/52193446065。
- PostgreSQL 日志中 `node_template_bindings` / `node_configs` 不存在及 rollback 注入错误出现在完整测试并发运行的隔离测试上下文；本轮 job 的 Go tests、Race、govulncheck、vet 步骤均成功，实际失败步骤是后续 admin UI contract，不将这些预期隔离/故障注入日志误报为 Go 测试失败。


### 批量整改批次 32（2026-12-28，CSS 媒体查询结构解析与重复规则核查）

- 在 `d593e775` 失败的移动端 shell 断言经第一轮修正后，`ca8a05d` 仍失败：正则表达式使用 `[^}]*`，遇到媒体块内先出现的 `.admin-avatar{...}` 就提前终止，无法跨过嵌套 CSS 规则检查后面的 `.layout`。这是第二次确认的测试解析缺陷，不是页面样式回归。
- 修复提交 `99e3f0014d2f40c3e3568ffb778dc91bbaadd174`：在 Python 样式契约测试中新增按大括号深度提取完整 CSS 块的 `extract_css_blocks()`，在完整的 `@media(max-width:760px)` 内容中查找 `.layout` 规则。避免以脆弱正则截断嵌套媒体查询/选择器内容；原有移动端侧栏、主内容宽度、头像尺寸等断言继续保留。
- 对当前 `app.css` 与 `admin-theme.css` 做完整 CSS 块扫描：未发现同一媒体上下文中 selector 与完整声明体完全重复的规则；未发现单个选择器块中同一属性重复声明（除 `app.css` 的移动端 `.layout` 两条连续 `min-height:100dvh; min-height:100svh`）。后者是动态视口高度兼容回退，必须保留，不能当作无效重复删除。
- 已核查的桌面/平板/手机布局仍有明确分界：桌面导航不继承手机横向滚动；760px 以下导航单行横向滚动；代理管理桌面/平板使用表格，紧凑视口使用卡片；节点设备卡片在 980px 与 760px 断点分别切换双列和单列。已有浏览器验收覆盖 1440/768/390/320 四视口、四主题及六个管理页面，并对节点配置、代理筛选/卡片、导航、仪表盘分别执行计算样式断言。
- `ca8a05d` 对应 CI 再次在 Installer Validation 与 S5M-Server CI 的 admin stylesheet contract 阶段失败，失败行仍为媒体块结构断言；该 head 的其余已完成检查不能代表修复后的代码通过。当前最新 head 为 `99e3f0014d2f40c3e3568ffb778dc91bbaadd174`，必须等待其新 CI 完整结束。
- 最新验证链接：Admin Browser Acceptance https://github.com/Tony855/S5M-Master/actions/runs/52194511260；Installer Validation https://github.com/Tony855/S5M-Master/actions/runs/52194511259；S5M-Server CI https://github.com/Tony855/S5M-Master/actions/runs/52194511277；Multi-Architecture https://github.com/Tony855/S5M-Master/actions/runs/52194511264；S5M-Agent Image https://github.com/Tony855/S5M-Master/actions/runs/52194511251；Mihomo DNS Core https://github.com/Tony855/S5M-Master/actions/runs/52194511252；Source Archive https://github.com/Tony855/S5M-Master/actions/runs/52194511253；Documentation https://github.com/Tony855/S5M-Master/actions/runs/52194511254。
- 不以“CSS 选择器出现多次”直接判定重复；按主题覆盖、组件状态、媒体断点和加载顺序核对后才删除。生产环境后台首屏慢、真实 API/SQL/WebSocket 与反向代理性能仍未解决。

### 批量整改批次 33（2026-12-28，Agent 来源地址分流辅助文本主题对比度修正）

- 对照 `admin-theme.css` 四套主题 token 与 Agent 设备管理页实际样式，发现 `.agent-source-pool-row small` 和 `.agent-source-routing-preview>p` 错把 `--theme-muted`（表面/背景色 token）用作前景文字色。浅色主题下可能形成过浅的辅助文字；深色主题下也不能保证辅助文本与背景有稳定对比度。这是实际主题语义错误，不是单纯重复声明。
- 修复 `server/web/admin-theme.css`：两处辅助文字统一改用 `--theme-sub`，保留原有字号、间距、布局与移动端断点；不改变来源地址池创建区桌面三列、手机单列，也不改变来源代理分配桌面三列、手机单列及操作按钮双列布局。CSS 提交：`4120763bf44088ddbf279f3fa15e98d6ba4c9ed4`。
- 增加 `admin-ui-style-contract.test.py` 静态契约，禁止这两处文字再次使用 `--theme-muted`，并锁定 `--theme-sub` 语义文字 token。提交：`0ad38d0c69b8bac9866a91493249821624409231`。
- 扩展 Chromium 浏览器验收：在节点设备管理页对 light/dark/soft/ocean 四主题及 desktop 1440、tablet 768、mobile 390、narrow-mobile 320 四种视口，读取浏览器最终 computed color，并与同主题 `--theme-sub` 的实际计算颜色比较；这项检查验证最终级联结果，不只检查 CSS 源码。测试提交：`916be5e48096a9191f453719d340b56df5f263d5`、`5780b718efac138af85ac935b8bbd23bf6e91248`。
- 本批 CSS 与验收代码均已提交到 `dev`；必须以本批最后的台帐提交所对应的新 HEAD 重新执行完整 PR CI。此前 `adf1bc4` 的 8/8 成功只验证上一批，不能替代本批验证。
- 本批属于 Agent 设备管理页视觉可读性与主题 token 修复；桌面/平板/手机布局断点保持独立。真实生产后台加载慢、API/慢 SQL/WebSocket/反向代理性能仍未关闭，mock 浏览器验收不能代替生产链路性能测试。

### 批量整改批次 34（2026-12-28，四主题辅助文字 WCAG AA 对比度修复）

- 对四套主题的 `--theme-sub` 做实际 WCAG 对比度计算，发现 light/soft/ocean 在 surface 与 muted 背景上的普通文字对比度均低于 4.5:1（原值分别约 3.79/3.99、3.32/3.53、3.66/3.91）；dark 主题约 5.66:1，原值保留。
- 修正 `server/web/admin-theme.css` 的三个浅色主题次级文字色：light `#657287`、soft `#657168`、ocean `#5a748a`；dark 保持 `#9aa9bd`。该调整统一改善辅助文字，不改变桌面、平板、手机布局尺寸或断点。CSS 提交：`ea22a6e23167e9f1de1713e4e6d7c4ed5463be1b`。
- 增加静态主题 token 契约，并扩展 Chromium 验收：在每个视口与主题组合的系统概览页，读取实际 CSS 变量并计算 `--theme-sub` 对 `--theme-surface` 和 `--theme-muted` 的对比度，要求均不低于 4.5:1。测试提交：`c958a0201388c0849ed13f96d46f5f008daadfb9`、`a1aa3dd48c837deee3b667a04646137d18f55271`。
- 当前修复尚需以本批最终台帐 HEAD 完整执行 PR CI；上一批 `3eade4d` 的 8/8 通过不构成本批验证。
- 后端性能方向继续保留：Agent 列表接口当前实现包含 settings、registered identity、node YAML 三次顺序查询，并对响应节点逐一解析状态 JSON、计算配置 SHA-256；是否构成生产瓶颈还需真实 PostgreSQL 指标和端到端测量。不能仅凭测试库 benchmark 推断线上延迟。本轮未改变接口返回契约或查询策略。

- 批次 34 测试实现复核时发现：CSS 自定义属性读取到的是十六进制文本，不能直接按 RGB 数字解析。已修正 Chromium 对比度探针：先将 token 值应用到临时元素，再读取浏览器归一化后的 computed `rgb(...)`，再计算 WCAG 对比度。前一轮启动的 CI 因该测试修正提交而被取消/重跑；不得将其视为失败或通过，必须以新 HEAD 重验。修正提交：`05f9c35594e3d2bf97126ee3c957842bbc1ae04d`。

- 扩展对比度目标范围时又发现 ocean 次级文字对 `--theme-bg` 背景为 4.40:1，虽对 surface/muted 达标但仍低于 4.5:1；已将 ocean token 从 `#5a748a` 微调为 `#587188`，对 bg/surface/muted 分别约 4.58/5.08/4.75:1。浏览器验收现在同时检查 `--theme-bg`、`--theme-surface`、`--theme-muted` 三类背景。相关提交：`7e8ef827cb9e56cd41f1a65886062a9ac0737f7d`、`7eeae39e564bc69ac4aaf911f394f0eab572d48f`、`a08924993969ef005fbe9b616e639bc4eab50686`。


### 批量整改批次 35（2026-12-28，主题对比度 Chromium 探针正则转义修复）

- Batch 34 最终 head `80646764c90d62570194933f1ad1f10a5e4bfe77` 的完整 CI 为 7/8 成功；唯一失败为 Admin Browser Acceptance：https://github.com/Tony855/S5M-Master/actions/runs/52200645399。S5M-Server CI、Installer Validation、多架构镜像、S5M-Agent 镜像、Mihomo DNS Core、Source Archive、Documentation 均通过。对应链接：S5M-Server CI https://github.com/Tony855/S5M-Master/actions/runs/52200645270；Installer Validation https://github.com/Tony855/S5M-Master/actions/runs/52200645214；Multi-Architecture https://github.com/Tony855/S5M-Master/actions/runs/52200645230；S5M-Agent Image https://github.com/Tony855/S5M-Master/actions/runs/52200645265；Mihomo DNS Core https://github.com/Tony855/S5M-Master/actions/runs/52200645390；Source Archive https://github.com/Tony855/S5M-Master/actions/runs/52200645222；Documentation https://github.com/Tony855/S5M-Master/actions/runs/52200645238。
- 浏览器日志显示四主题 × 四视口的对比度计算全部返回 NaN。定位到 `scripts/tests/admin-browser-smoke.test.js` 的 RGB 解析正则写成 `/[\\\\d.]+/g`（正则字符类匹配反斜杠和字母 d，而不是数字），所以没有提取 rgb() 通道；这是测试实现错误，不代表实际页面颜色全部不合格。
- 已修正为 `/[\\d.]+/g`，保留浏览器 computed RGB 归一化和 WCAG 计算逻辑，未改动任何 CSS 颜色或桌面/移动端布局。提交：`1862ee68e38aa0ac0c5846c7b8645caba31a62ff`。
- 本批最终代码必须以新 HEAD 重新运行完整 PR CI，重点确认 Admin Browser Acceptance 四主题 × 四视口的对比度结果为有效数值并全部达到 4.5:1；Batch 34 的 7 项成功不能替代新 HEAD 验证。


### 批量整改补充（2026-12-28，真实 Staging 管理员首次登录与改密浏览器验收）

- 根据确认的验收方案，新增独立的手动 GitHub Actions 工作流 `.github/workflows/admin-real-login-acceptance.yml`，仅在显式 workflow_dispatch 时运行，并绑定 GitHub Environment `staging`，可由环境保护规则要求人工审批。该工作流不连接生产账号，不与普通 PR mock 浏览器验收混为一项。
- 新增 `scripts/tests/admin-real-login-acceptance.test.js`，使用真实 Chromium 和 Staging API 验证：初始管理员凭据登录、服务端返回首次改密标记、强制改密对话框不可绕过、提交新密码、旧密码返回 401、新密码登录成功且 must_change_password 清除、实时 WebSocket 建连，以及系统概览/代理管理/节点设备管理/配置管理/Mihomo 模板/系统运维六个页面可访问。
- 工作流只从 GitHub Environment `staging` 读取以下 Secrets：`ADMIN_E2E_BASE_URL`、`ADMIN_E2E_USERNAME`、`ADMIN_E2E_CURRENT_PASSWORD`、`ADMIN_E2E_ROTATED_PASSWORD`。URL 必须为 HTTPS，明确拒绝生产主机 `bind.v2net.cc`；用户名和密码不进入仓库，脚本不输出密码。截图与诊断 JSON 上传为 7 天 artifact。
- 由于验收会真实轮换管理员密码，每次执行后 `ADMIN_E2E_CURRENT_PASSWORD` 必须同步更新为上一轮的 `ADMIN_E2E_ROTATED_PASSWORD`，并为下一轮配置新的 `ADMIN_E2E_ROTATED_PASSWORD`；或在专用 Staging 中重置测试数据库/管理员初始凭据。必须确保该 Staging 使用独立测试数据库，不能指向生产。
- 本工作流和测试脚本已提交：`6360542588b8415fbe0c0c559274e7e1ad3f44a0`、`d7113367f9ffe09395a97ec9ee9df32c0e9f1c74`。当前仅完成代码落地，尚未配置 Staging Environment/Secrets，也未执行真实登录验收；不得报告真实浏览器登录已经通过。仍需对最新 dev HEAD 执行常规 PR CI，并在配置 Staging 后手动触发本工作流。


#### 真实登录验收安全加固补充

- 复核首次登录工作流后，增加强制的 `ADMIN_E2E_ALLOWED_HOST` 环境 Secret；工作流 URL 主机名必须与该精确白名单匹配，浏览器导航后再次核对最终主机名，并继续拒绝生产域名。仅检查非生产域名不足以防止误指向其他生产别名，因此改为显式主机 allowlist。
- Staging 环境需再配置 `ADMIN_E2E_ALLOWED_HOST`，值为 `ADMIN_E2E_BASE_URL` 的主机名（不含协议和路径）。环境保护审批建议开启。
- 加固提交：`9db633f78b893211a61ae6a1635c4ea0ac11a6b5`、`a650f77d9e8d4b8a1c9f53690dd037c375653216`。这只是防误连保护，不替代专用 Staging 数据库和人工环境审批。


### 批量整改补充（2026-12-28，无认证 UI 自动验收）

- 按确认方案，常规 PR 浏览器验收不再执行模拟用户名/密码登录，也不验证认证接口；在 Playwright 独立浏览器上下文的初始化脚本中注入仅供 UI 渲染使用的测试 token、用户名和非强制改密标记，直接进入后台。
- 该测试仍运行于本地静态文件服务器，所有 API 和 WebSocket 均由 Playwright 路由模拟；没有在产品代码、服务端或生产构建中增加认证绕过开关，也不会触达真实账号或服务器。
- 保留 4 种主题 × 4 种视口 × 6 个页面的页面、响应式、布局、对比度、请求和 WebSocket UI 验收。认证、首次强制改密及密码轮换由独立的手动 Staging 真实登录工作流负责。
- 工作流步骤名称明确标记 no-auth UI acceptance。实现提交：`297b62ebfdddccf9ff986e9b69c775b03c871447`；工作流标签提交：`70fab42600c95e441c7c404c72e91a76549cface`。
- 本项完成代码修改，仍须等待最新 HEAD 的完整 PR CI；无认证 UI 通过不代表认证安全策略通过，也不代表生产 API/WebSocket 性能已验收。


- 后续检查发现旧验收脚本仍在登录页断言登录卡片布局；已将该检查入口改为等待测试 token 对应的后台主框架，避免 UI 测试一边预置已登录状态、一边仍要求登录页可见。提交：`9b751695d57285804398caf272cbec42f66518e6`。


### 批量整改补充（2026-12-28，移动端按钮与操作组对齐）

- 根据移动端全页截图复核，发现代理管理页标题操作区的三个按钮在窄屏下依赖默认 inline/flex 换行，导致按钮宽度和换行位置不一致；批量操作区、设备详情动作区、来源路由操作区、DNS 操作区、模板操作区及弹窗 footer 也缺少统一的移动端控件几何约束。
- 在 `server/web/admin-theme.css` 增加仅作用于 600px 及以下的移动端操作组布局：统一按钮盒模型、最小触控高度、文字换行与居中；按钮组使用等宽 Grid；代理批量操作选择器占满整行；代理分组标签改为单行横向滚动，避免挤压按钮；设备详情和来源路由操作在 380px 以下自动单列；DNS、节点配置、模板和弹窗操作统一单列满宽。
- 桌面端及平板端布局不受该移动端补丁影响；保留原有桌面横向排列规则，不对主题 token 或业务行为作修改。
- 本次先按静态截图和 CSS 级联审查确定修复点；需在最新 HEAD 的 Chromium 验收中复查 390px/320px 四主题截图，尤其是代理管理、设备详情（需真实数据态补充验收）、配置管理、模板管理和系统运维。若模拟空数据未覆盖的真实按钮组仍有错位，继续按对应实际 DOM 结构补齐，不能仅凭空数据截图宣称全部解决。


### 批量整改补充（2026-12-28，移动端按钮验收契约与真实数据态覆盖）

- c7a24664 的 Admin Browser Acceptance 在四主题 × 390/320px 的代理管理页失败，根因是旧测试仍要求 .proxy-bulk-controls 使用纵向 flex，并要求按钮全部满宽；本批移动端 CSS 已明确改为 390px 双列 Grid、320px 单列 Grid，因此测试契约与实际设计不一致。该失败属于测试断言过期，不是浏览器加载或页面脚本错误；不通过降低断言强度处理。
- 更新 Chromium 契约，使 390px 检查摘要/选择器跨整行、批量动作按钮等宽双列；320px 检查全部控件单列满宽；分组标签在手机端检查单行横向滚动，桌面/平板仍检查原有换行行为。
- 将无认证 UI 验收 RPC fixture 从空设备、空代理改为一台授权且在线的 Linux 容器 Agent 与两条已授权代理，使用非真实测试标识和文档示例网段。设备详情页现在实际渲染“主机白名单”等设备操作按钮；代理页通过真实卡片勾选触发批量操作区，不再只依赖脱离业务 DOM 的临时探针。
- 增加设备详情操作组和实时批量操作组的浏览器几何断言：检查实际渲染按钮数量、列数、等宽、触控高度、选择器/摘要边缘对齐。测试继续覆盖四主题与 1440/768/390/320px。
- 两份浏览器验收 workflow 的截图 artifact 保留期由 7 天延长为 30 天，避免移动端截图过期过快。
- 以上修复需以本批最新 dev HEAD 重新执行完整 PR CI；mock fixture 仅覆盖 UI 数据态，不代表真实 Staging 登录、生产 API/SQL 性能或生产 WebSocket 稳定性已经验收。PR #691 继续保持 Draft/open，不合并、不部署。


### 批量整改补充（2026-12-28，移动端代理批量操作 CSS 级联冲突与断言修正）

- 复核 `2112b82f` 的真实失败日志和截图后，纠正上一条台帐对失败原因的判断：失败并非仅仅是旧断言。代理批量操作容器同时带有 `.docker-controls` 与 `.proxy-bulk-controls`，而 `app.css` 的移动端 `.docker-controls` 规则将容器设为纵向 flex；此前 `admin-theme.css` 的单类选择器优先级不足以稳定覆盖该规则，真实页面因此仍呈纵向布局。合成 DOM 探针没有携带 `.docker-controls` 类，未能发现该冲突。
- 提高代理批量操作专用选择器优先级为 `.docker-controls.proxy-bulk-controls`，并同步提高直接子元素选择器优先级，使 600px 以下真实业务容器明确使用 Grid；380px 以下切换单列，390px 保持双列。通用 Docker 控件规则不再覆盖代理批量区布局。
- 修正浏览器测试的几何计算：两列 Grid 只有一个 8px 列间距，等宽应按 `(内容宽度 - 8px) / 2` 计算，而不是错误扣除 16px。
- 修正配置工具栏测试：CSS 有意设置 42px 触控高度，测试不应要求 computed `min-height` 必须恰好等于 40px；改为验证不低于 40px，保留 42px 实际目标。
- 当前修复仍须在最新 HEAD 上通过 Chromium 四主题 × 1440/768/390/320px 验收；不得以本次代码提交或静态推断代替 CI 结果。真实登录、生产 API/SQL 性能和生产 WebSocket 稳定性仍不在静态 mock 浏览器验收范围内。


### 批量整改补充（2026-12-28，模板版本操作按钮与 DNS 集成测试诊断）

- `408a4616` 的浏览器验收继续失败：模板版本操作按钮 CSS 实际计算高度为 42px，测试仍错误地要求恰好 38px。该项在四主题 × 390/320px 全部复现。测试改为验证触控高度至少 40px，不降低 CSS 实际高度。
- 同一 SHA 的 Mihomo DNS Core 集成工作流在下载固定版本 Mihomo 与 geosite 数据后立即以退出码 1 结束，日志没有 Go 测试输出。集成脚本使用 `sha256sum --check --status` 静默校验，因此当前证据指向下载资产摘要校验阶段，但尚未确认具体是哪一个固定摘要不匹配。将校验输出改为可见模式，以便下一轮 CI 明确显示实际失败文件与摘要；在取得可信上游校验值前，不擅自更新固定 SHA，也不绕过完整性校验。
- 需要在最新 HEAD 重跑浏览器与 DNS 集成 CI；只有浏览器布局和 DNS 完整性/真实 Mihomo 行为均通过，才可将这两项标为完成。


### 批量整改补充（2026-12-28，Mihomo DNS geosite 摘要过期根因确认与修复）

- 对最新 SHA `9b9dead4f023ba4a27a68945c84aa4cffa0471c2` 的 DNS CI 失败日志逐行核对：Mihomo v1.19.35 压缩包下载及固定 SHA256 校验通过（日志显示 `mihomo.gz: OK`）；geosite.dat 下载成功后，脚本立即退出，Go 集成测试尚未启动。
- 复核 `scripts/tests/mihomo-dns-core-integration.sh` 发现 geosite 校验仍使用固定旧值 `1539862b...` 且带 `--status` 静默模式。GitHub Release API 当前 `latest` 资产元数据显示 geosite.dat SHA256 为 `a483b587fb5662dbe383b0c96af7284e43992bc6d2aefff322e4005993bb51bc`，证明固定摘要已过期；这不是 Mihomo DNS 行为测试失败。
- 修复方案：下载与当前 geosite.dat 同一 Release 发布的 `geosite.dat.sha256sum`，在临时目录内用 `sha256sum --check` 校验，保留清晰的 OK/mismatch 输出；不移除校验、不硬编码每日变化的摘要。该方式验证资产与上游配套 checksum 一致，但 checksum 与数据来自同一发布源，不等同于独立签名验证。
- 修复代码和本台帐已在本批提交；必须以新 HEAD 重跑 DNS 集成测试，并确认真实 Mihomo DNS Go 测试实际执行且通过。此前 DNS CI 失败记录保留，不回写为成功。
- 同一 HEAD 的其他 CI：浏览器验收、文档、源码归档、Agent 镜像、安装器和多架构镜像已通过；S5M-Server PostgreSQL 17 tests/vet/build job 已通过，仍需确认 workflow run 最终状态。PR #691 继续 Draft/open，不合并、不部署。


### 批量整改批次 36（2026-12-28，geosite 校验修复后的完整 PR CI 验收）

- 对精确 HEAD `0f3c925b6d5a49abed4c39008660fa1e760a47c1` 重新核对本轮 8 项 PR 工作流，全部完成且成功：
  - Mihomo DNS Core（真实 Mihomo v1.19.35 DNS 集成）：https://github.com/Tony855/S5M-Master/actions/runs/52211642058；job 内 checksum 下载/校验、完整 Go 集成测试均成功。
  - Admin Browser Acceptance：https://github.com/Tony855/S5M-Master/actions/runs/52211642048；Chromium no-auth UI 验收成功，上传 96 张截图和诊断数据，覆盖四主题 × 六页面 × 桌面/平板/手机/窄屏。
  - S5M-Server CI：https://github.com/Tony855/S5M-Master/actions/runs/52211642064；PostgreSQL 17 全量测试、Race、govulncheck、go vet、管理端 JS 语法、管理端契约测试和 Server build 全部成功。
  - Installer Validation：https://github.com/Tony855/S5M-Master/actions/runs/52211642043。
  - Multi-Architecture Image：https://github.com/Tony855/S5M-Master/actions/runs/52211642011。
  - S5M-Agent Image：https://github.com/Tony855/S5M-Master/actions/runs/52211641991。
  - Documentation validation：https://github.com/Tony855/S5M-Master/actions/runs/52211642020。
  - Source Archive validation：https://github.com/Tony855/S5M-Master/actions/runs/52211641997。
- 八项工作流均报告相同 head SHA `0f3c925b6d5a49abed4c39008660fa1e760a47c1`，该 HEAD 的自动化 PR CI 验收为 8/8 成功。该结论只覆盖上述自动化工作流，不扩大为生产环境验收。
- 检查 Admin Browser artifact（artifact `18015952885`）：包含 96 张 PNG 与 `performance-metrics.json`。静态 mock 页面记录 JS 资源约 1.52 MB、CSS 约 436 KB，Dashboard ready 约 0.79–0.92 秒；API 与 WebSocket 由 Playwright mock，数据只能作为静态前端测试基线，不能作为生产加载性能、真实网络或真实 WebSocket soak 结论。
- PR #691 仍为 Draft/open，base `main`、head `dev`，未合并、未部署、未发布。
- 后续仍按本台帐未关闭工作域推进：B WebSocket 真实网络/长期 soak、永久忽略 context 的 handler 资源隔离和连接关闭收敛；C PostgreSQL 17 真实子进程各持久化阶段 crash/restart 与故障注入矩阵；D 真实后台 API/SQL/浏览器瀑布和反向代理性能；E 未覆盖模块的分层审计。当前 8/8 CI 不代表这些真实环境项目已完成。


### 批量整改批次 37（2026-12-28，PostgreSQL 17 子进程崩溃测试现状复核与台帐纠偏）

- 复核当前 `dev` 的 `server/internal/app/postgres_restore_recovery_postgres_test.go`，确认已存在真实子进程 `os.Exit(73)` 崩溃注入测试 `TestPostgresRestoreRecoverySurvivesSubprocessCrashAtPersistedStages`，不是仅模拟目录状态。测试分别覆盖 journal 的 `prepared`、`original_connections_disabled`、`original_renamed`、`security_state_merged`、`candidate_promoted`、`store_reopened` 六个持久化阶段；父进程等待子进程退出、确认数据库连接排空，再执行 catalog/journal 恢复并核验目标/候选/保留数据库的数据标记与连接状态。
- 本轮 Server CI 的 PostgreSQL 17 job 明确配置 `S5M_TEST_DATABASE_URL`、`S5M_TEST_APP_DATABASE_URL` 和 disposable database 标记，测试所需环境变量具备；该 job 的 PostgreSQL 全量测试、Race 均通过：https://github.com/Tony855/S5M-Master/actions/runs/52211642064。
- 更正此前台帐中“真实子进程退出/重启测试尚未实现”的过时表述：六个主要持久化阶段的子进程崩溃恢复测试已落地并纳入当前 Server CI。此前记录保留作为历史状态，不删除历史审计轨迹。
- 仍未覆盖/需进一步确认：`rollback_started` 阶段的独立子进程崩溃注入；回滚补偿步骤逐项失败的故障注入矩阵；恢复过程遭遇数据库权限、连接排空超时、catalog 状态异常时的 fail-closed 与重试幂等性。不得因六阶段测试通过而将全部 PostgreSQL crash recovery 风险关闭。
- WebSocket 代码复核确认当前浏览器连接有 128 连接准入上限、独立 read/write 全局 RPC slot（24/8）、每连接 read permit（4）、有界 RPC/event 队列、90 秒读超时与 Ping/Pong、5 秒写超时；这些限制可界定并发资源上限，但永久忽略 context 的 handler 仍可能占用有限全局 slot，真实网络长时间 soak 与代理链路验收仍未完成。当前 worker 的 handler 结束等待和断连资源回收还需针对“永不返回 handler”补充定向测试，不能把普通 context-aware DB cancellation 测试扩大解释为所有下游操作都可取消。
- 本轮仅审计与纠正台帐，没有更改产品代码。PR #691 继续 Draft/open，不合并、不部署。


### 批量整改批次 38（2026-12-28，永久阻塞 WebSocket handler 资源隔离与 PostgreSQL rollback_started 崩溃注入）

- WebSocket 定向测试新增 TestBrowserRPCNeverReturningHandlersStayBoundedAndDisconnectConverges：以两个忽略 context、等待显式释放的 handler 填满测试用全局 read slot，验证其占用严格受 slot 容量限制；连接取消后 RPC dispatcher 和连接自有后台循环退出，连接清理等待不会被 handler 的完成状态绑定；排队请求不会在断连后启动；读池饱和时另一客户端仍可使用独立 write slot；释放测试 handler 后 read slot 可恢复，另一客户端的待读请求可继续执行。
- 该测试明确验证的是有限资源隔离，不是强制终止 goroutine。Go 无法安全杀死忽略 context 的 handler；这类 handler 在真正返回前仍占用其 read slot，这是防止无界 goroutine 扩张的必要代价。真实浏览器网络 soak、Nginx 反向代理链路和生产 handler 行为仍需独立验收。
- PostgreSQL 17 子进程崩溃矩阵新增 rollback_started：子进程先完成候选库提升并持久化 candidate_promoted，随后只持久化 rollback_started 就执行 os.Exit(73)，确保恢复测试覆盖“回滚意图已落盘、补偿 SQL 尚未开始”的真实进程中断边界。父进程复用现有 catalog/journal 恢复断言，检查原库恢复为 target、被拒绝候选库保留在 candidate 名称、journal 清理及数据标记正确。
- 本批只新增定向测试，没有改变生产 WebSocket 或 PostgreSQL 恢复逻辑。上述测试修改已提交到 dev，仍需以最新 HEAD 运行 Go 定向测试、PostgreSQL 17 integration、Race 和完整 PR CI；在 CI 通过前不将其标为验证完成。
- 回滚补偿 SQL 每一步失败、维护账号权限不足、连接排空超时和 Catalog 查询异常的故障注入矩阵仍未关闭；需继续按 fail-closed、journal 保留、重试幂等与不丢失原库数据逐项补齐。
- 管理后台真实慢加载测量仍未执行：当前 Admin Browser artifact 是本地静态 UI + mock API/WS，只能作为前端布局/交互基线。真实登录 Staging 的 Navigation/Network waterfall、API payload/latency、WebSocket 心跳与慢 RPC、PostgreSQL SQL/连接池等待、Nginx upstream timing 尚需可访问的 Staging 地址与测试账号/授权；在获得这些条件前不据此修改性能代码，也不宣称生产性能验收完成。
- PR #691 继续 Draft/open，不合并、不部署、不发布。


- 批次 38 后续补充：在 postgres_restore_journal_test.go 增加 rollbackPostgresRestore 的逐补偿步骤故障注入单元矩阵，分别令原库重命名、重新启用原库、候选库重命名步骤失败，验证后续补偿仍按顺序尝试、错误被聚合且不会提前重开运行时 Store；另覆盖补偿全部成功但 Store reopen 失败时错误仍向上传播。此为恢复编排函数级故障注入，不替代真实 PostgreSQL 权限不足、SQL 执行失败和 Catalog 查询失败的集成测试；这些仍列为未完成。


- 批次 38 CI 复核补充：精确 HEAD 52c3706539013380e135bb9ab02fa61b8abf0412 的 S5M-Server CI 与 Installer Validation 均失败，根因定位到新增 WebSocket 测试在断连场景下将“已被 dispatcher 取出、正在等待全局 slot 的请求”与“仍留在队列中的请求”混为一谈，测试断言不稳定/不符合队列语义；日志定位为 browser_websocket_async_test.go:340。PostgreSQL 17 测试已执行至完整测试阶段，当前失败同样由该 WebSocket 测试导致；尚未观察到新增 rollback_started crash case 或 rollback compensation unit matrix 的独立失败。Admin Browser、DNS Core、Documentation、Multi-Architecture、Source Archive、Agent Image 在该 SHA 均成功。
- 已修正测试边界：永久阻塞 handler 资源隔离仍单独验证；排队请求断连行为改为独立的“请求仍在 queue、连接 context 已取消、dispatcher 启动后必须立即退出且 handler 不得运行”测试，避免将已分派请求误称为 queued。修复提交 c3938f72dd24a01eee3db599575fdf042c865f43；必须在新 HEAD 重新执行完整 PR CI，之前 5/8 或 6/8 的结果均不能作为最终通过。
- PR #691 的 base 目标应保持 dev；本轮发现 GitHub PR 元数据显示 base 仍为 main，需将 PR base 调整回 dev 并核验，不改变 head 分支和 Draft/open 状态。


- 批次 38 测试修正的二次自审：发现排队请求的测试 job context 也必须派生自连接 context；否则即使 client 已断连，dispatcher 若同时选中队列分支，仍可能运行一个独立 Background context 的 job。已将 queued job context 改为 queuedCtx，使其与连接取消绑定，提交 2b69b83aa02cf34b899a576f9866c9a9b11f693e。此修正尚待最新 SHA CI 验证。


- 批次 38 PostgreSQL 真实权限故障注入扩展：在 PostgreSQL 17 integration suite 增加 `TestPostgresRestoreRollbackPermissionFailuresKeepStoreClosedAndDatabasesIntact`，创建无目标库所有权的临时维护角色，实际执行回滚补偿 ALTER DATABASE 语句，验证数据库拒绝操作时错误被聚合、运行时 Store reopen 回调不执行、目标/保留库均存在且连接状态未被改变、恢复 journal 保留。该测试覆盖真实 SQL 权限边界；尚未覆盖网络中断/连接排空超时注入和 catalog 查询权限失败。提交：4a12ebc1ad96b51bbc24b48fe0f65917b4607328。须由最新 PostgreSQL 17 CI 验证。


- 批次 38 WebSocket 实现层新增修复：进一步追踪永久阻塞 read handler 后发现，写 RPC 的顺序屏障通过临时 goroutine 执行 `activeReads.Wait()`；当连接在读 handler 永不返回时断开，worker 虽可退出，但这个 Wait goroutine 会一直滞留。已将该 WaitGroup 等待器改为受互斥锁保护的活动读计数和可关闭 `readsDrained` channel，写 RPC 直接 select 该 channel 与连接取消，不再为 WaitGroup.Wait 额外创建 goroutine。测试增加同一连接“阻塞 read 后排队 write”的断连路径，确认写请求不越过 read barrier。代码提交：1af51b7dfa886d68cc602f4c0a27952259019907；测试提交：45fb79e5f4d22b3284d96d985d60f680fd6dddcb。该实现修改须以最新 Go Race/PG17 CI 验证，不能仅凭静态审查关闭风险。



### 批量整改批次 39（2026-12-28，最新 HEAD 全量 PR CI 验收与状态核验）

- 对精确 dev HEAD `1017a91f2b9facb797b9933d77c0434a1bddd297` 核验本轮 8 项自动化工作流，全部完成且成功：
  - S5M-Server CI（PostgreSQL 17 tests、vet、build）：https://github.com/Tony855/S5M-Master/actions/runs/52214165054
  - Admin Browser Acceptance（Chromium UI smoke）：https://github.com/Tony855/S5M-Master/actions/runs/52214165078
  - Multi-Architecture Image Validation：https://github.com/Tony855/S5M-Master/actions/runs/52214165076
  - S5M-Agent Image：https://github.com/Tony855/S5M-Master/actions/runs/52214165061
  - Mihomo DNS Core（真实 Mihomo v1.19.35 DNS behavior）：https://github.com/Tony855/S5M-Master/actions/runs/52214165123
  - Installer Validation（本地 PostgreSQL 17 runner、native installer、Agent runtime）：https://github.com/Tony855/S5M-Master/actions/runs/52214165149
  - Documentation validation：https://github.com/Tony855/S5M-Master/actions/runs/52214165074
  - Source Archive validation：https://github.com/Tony855/S5M-Master/actions/runs/52214165062
- 已逐项核对 run 的 `head_sha`，八项均为 `1017a91f2b9facb797b9933d77c0434a1bddd297`；关键 job（PostgreSQL 17、Chromium、真实 Mihomo DNS、多架构构建、Agent source/runtime、安装器）均为 completed/success，没有失败步骤。
- S5M-Agent Image workflow 中发布、镜像晋级和 GitHub Release 等步骤按 PR 验证场景显示 skipped；因此本次只证明验证构建通过，不代表已发布镜像或创建 Release。
- PR #691 当前仍为 Draft/open、未合并；GitHub 元数据为 base `main`、head `dev`，head SHA 与上述 CI 一致。尝试把 base 设为 `dev` 会与 head 分支同名，GitHub 不允许 PR 的 base/head 相同，因此保持当前 base，不进行强制变更。未合并、未部署、未发布。
- 本轮 CI 成功仅关闭该精确 HEAD 的自动化验证门槛；不代表真实生产 WebSocket 长时间 soak、真实 Staging 登录与后台性能瀑布、Nginx/数据库线上负载验收已完成。
- 仍待继续的重点：真实网络/反向代理 WebSocket soak；真实 Staging 管理后台加载测量（需非生产 Staging 地址和临时测试账号，凭据应通过 GitHub Actions secrets 注入，不在聊天中传递）；PostgreSQL restore 的网络中断/连接排空超时和 Catalog 查询权限异常故障注入；剩余模块分层审计与台帐未关闭项复核。



### 批量整改批次 40（2026-12-28，Staging 环境不可用时的验证边界与 PostgreSQL 17 CI 复核）

- 用户明确表示无法提供真实 Staging 地址和临时测试账号。因此本轮不触发 `admin-real-login-acceptance.yml`，不尝试生产域名、不请求或收集聊天密码，也不把本地 mock UI 测试解释为真实登录、真实 API/SQL 性能或真实 WebSocket 网络验收。
- 真实后台加载性能测量及反向代理链路 soak 继续标记为“外部环境阻塞”，不作为当前代码批次的验收门槛，也不据此臆测或修改性能参数。后续可在具备隔离 Staging 时通过 GitHub Environment secrets 与人工审批执行。
- 重新核验精确 dev HEAD `fb546c60e0c694f2f1fbd3463a25597d3d1792b5` 的 8 项 PR 工作流，全部 completed/success；其中 S5M-Server CI 的 `PostgreSQL 17 tests, vet, and build` job completed/success 且无失败步骤。链接：https://github.com/Tony855/S5M-Master/actions/runs/52215251493。其余工作流链接见批次 39 之后的本轮跟进记录。
- 复核 PostgreSQL 恢复代码，确认当前真实 PG17 集成测试已经覆盖持久化阶段子进程崩溃、`rollback_started` 恢复、真实维护角色权限不足导致的补偿 SQL 失败、数据库标记/所有权/连接状态核验与恢复幂等；补偿编排单测覆盖逐步骤失败和 Store reopen 失败。不得将这些覆盖误报为尚未实现。
- 仍待补充的 PostgreSQL 故障注入边界为：连接排空期间超时/中断、Catalog 查询与结果遍历阶段的权限/连接错误，以及恢复执行期间维护连接意外断开后的 journal 保留与再次启动恢复。新增测试前必须明确注入层和断言，避免用普通 SQL 权限测试替代网络故障。
- 本轮只更新审计台帐，没有更改产品代码。台帐提交后会产生新的 dev HEAD；批次 39/本批所引用的 CI 成功只适用于 SHA `fb546c60e0c694f2f1fbd3463a25597d3d1792b5`，台帐提交产生新 SHA 后必须重新跑完整 PR CI。
- PR #691 保持 Draft/open，未合并、未部署、未发布。


### 批量整改批次 41（2026-12-28，PostgreSQL 恢复补偿错误不可丢弃）

- 在继续复核 `reconcilePendingPostgresRestoreCatalog` 时发现：候选库提升后的回滚路径有三处 best-effort 补偿调用直接丢弃重新启用数据库连接的错误（保留库隔离失败、保留库活动连接复核失败、候选库重命名失败）。主错误虽然会保留 journal 并阻止启动，但管理员诊断信息会漏掉补偿失败；更重要的是，无法从错误结果确认原库/候选库连接状态是否已恢复。
- 已新增 `reenablePostgresRestoreDatabases`，在每个失败分支按顺序尝试所有必要的重新启用操作，并通过 `errors.Join` 汇总主操作与补偿操作错误。未改变自动恢复策略：任何补偿未完成仍 fail-closed，journal 保留，不删除数据库，也不重开 Store。
- 新增单元测试 `TestReenablePostgresRestoreDatabasesAttemptsAllAndAggregatesFailures`，验证多个连接恢复动作全部尝试、错误聚合包含每个失败数据库，且不把成功步骤误报为失败。
- 代码提交：`d90cf2e8892227112b1b66a36fe9ed590848007b`；测试提交：`7146bcb73291b63c5be41074ec28f14be7aa4faa`。当前 dev HEAD 为 `7146bcb73291b63c5be41074ec28f14be7aa4faa`。本批改动尚未由该 HEAD 的 CI 验证；此前 `d2cbdea5012b1b236f9822026353d21a86ce784f` 的 8/8 成功不能替代新 HEAD 验证。
- 本批仍未声称完成 PostgreSQL 维护连接网络中断、连接排空超时或 Catalog 查询/结果遍历异常注入；这些需要独立、可控的故障注入机制。真实 Staging 页面性能和公网反向代理 soak 仍为外部环境阻塞。
- PR #691 保持 Draft/open，未合并、未部署、未发布。


### 批量整改批次 42（2026-12-28，管理员后台 CSS 重复级联审计与无效规则清理）

- 检查 server/web/index.html 的样式加载顺序，确认 vendor/element-plus.css → app.css → admin-theme.css；主题样式在通用样式之后加载，相关覆盖不能仅按同名 selector 判定为重复缺陷。
- 对 app.css 与 admin-theme.css 做规则块/属性级静态扫描并抽样核对源代码。发现多个同名规则是后续主题、页面细节或断点覆盖（例如四主题色彩覆盖、移动端控件几何、Agent 设备卡片后续视觉强化），其 source order 与 specificity 具有实际作用；没有按 selector 名称机械合并。
- 确认 app.css 中 .instance-row .instance-main 的旧 Flex 布局块（原约 874 行）被同一文件后续 Grid 布局块（原约 1000 行）完全覆盖：display、对齐、间距、margin 等声明均不再参与 computed style。已删除这段无效旧规则，保留后续 Grid 规则和对应移动端断点，不改变实际布局。
- admin-theme.css 中 dark login-wrap 的背景与文字颜色分别在不同位置声明，属于互补属性；dark default button 的变量与实际背景/边框声明也分别承担 Element Plus 变量和最终主题覆盖，不认定为可删除重复项。app.css 中 .instance-row、.proxy-bulk-controls 等多处同名块含有未被覆盖的补充属性，暂不合并。
- 本批未对 HTML 结构做大规模重排；server/web/index.html 是当前实际入口，先完成其 stylesheet 引入顺序与模板结构核对。进一步 HTML/DOM 重复节点与页面脚本依赖顺序仍须结合 Chromium 验收和 JS 调用点逐页复核，不能仅靠 CSS 静态扫描关闭。
- CSS 清理提交：ff51f708c02cb223c1c8dad50c27118ecb352b7f。该提交尚未由最终最新 HEAD 的 CI 验证；此前 HEAD 的浏览器验收不能替代。
- PR #691 保持 Draft/open，未合并、未部署、未发布。


### 批量审计批次 43（2026-12-28，管理后台 HTML / JS 分层与重复调用审计）

审计对象：`server/web/index.html`、`server/web/app.js`，以当前 `dev` HEAD `2a2a284a67525a13f21eb7b56d81e56a9bdf3b9a` 为基线。此批先完成结构和调用链审计，不进行大规模拆组件/拆模块，以免把审计和架构重构混在一起。

#### 结构与分层现状

- `index.html` 约 69.7 KB / 748 行；一个根 Vue 模板容纳登录页、后台导航、六个页面区块、五个全局对话框及设备详情。页面视图没有拆成独立 Vue 组件或模板文件。
- `app.js` 约 156.8 KB / 3,031 行；单个 `createApp({ setup() { ... } })` 承担状态、HTTP API、WebSocket 生命周期、事件处理、数据加载、业务操作和页面展示状态。静态扫描约 128 个箭头函数、6 个 `watch`、一个 `onMounted` / `onUnmounted` 生命周期对。模块边界不足，改动影响面和回归成本偏大。
- `index.html` 使用 4 个 `defer` 脚本，顺序为 Vue → Element Plus → 图标库 → app.js；当前依赖执行顺序正确。样式顺序为 Element Plus → app.css → admin-theme.css，主题覆盖位于通用样式之后。
- 模板静态绑定扫描：94 个事件绑定、43 个 v-model；扫描到的事件处理函数均能在 setup 返回对象中找到，v-model 根状态均能解析到返回对象或模板局部变量，没有发现明显的模板调用缺失。
- setup 返回对象包含约 213 个 shorthand 字段；`machineProxyModes` 被重复列出一次。JavaScript 对象后项覆盖前项，当前运行值相同，不构成双重执行，但属于应清理的维护性重复声明。
- HTML 静态 ID 未发现重复项。Vue 动态组件、插槽和 Element Plus 模板使简单标签栈扫描不能作为 DOM 嵌套有效性判据；需以 Chromium 实际 DOM/控制台检查为准。

#### 已核实的数据加载/重复调用问题

1. **P1：设备代理模式批量请求会重复排队。** `loadMachineProxyModes` 在已有请求进行中时，将传入的所有机器码无条件加入 `machineProxyModesQueuedCodes`；即使机器码已经属于 `machineProxyModesActiveCodes`，也会在当前请求完成后再发起一轮重复请求。该函数由 `loadAgentsData` 在设备管理页加载成功后触发，也可由详情页重试按钮触发。应只将当前活动请求未覆盖的机器码加入队列。
2. **P1：模板读取没有 in-flight 合并。** `loadMihomoTemplate` 每次调用会执行模板列表请求，再并行执行详情、版本、设备状态三个请求；函数虽有 generation 检查，但没有 loading/queued 合并。页面重连、页面切换或保存/发布/Apply 后的刷新发生重叠时，会重复发送整组请求。并且模板列表响应会在 generation 检查之前写入 `templateProfiles` 并可能改变 `selectedTemplateID`，旧请求因此仍可能先污染部分当前状态。应增加请求合并/排队，并把响应状态写入统一放到 generation 校验之后。
3. **P2：设备详情切换会在非设备管理页读取来源路由。** `watch(selectedAgentCode)` 无条件调用 `loadAgentSourceRouting(code)`；`loadAgentsData` 同时用于代理页、配置页和设备页，并会在列表无当前选择时自动设置 `selectedAgentCode`。因此从代理页/配置页首次加载设备列表时，也会触发当前不可见的 `/source-routing` 请求。应将此读取限定到设备详情实际需要的页面，进入设备页时再补齐当前选中设备的数据。
4. **P2：来源路由读取没有同设备 in-flight 去重。** `loadAgentSourceRouting` 使用 generation 防止旧响应覆盖新响应，但并发触发时仍会发出多个相同设备的 HTTP 请求；手动重读与设备选择变化/操作后刷新重叠时可能发生。应按 machine_code 合并相同在途请求，必要时保留一次后续刷新。
5. **P3：setup 返回对象重复导出 `machineProxyModes`。** 删除重复字段即可，不改变状态对象本身。

#### 已确认的正确保护，避免误报

- `loadOverview`、`loadSystemLogs`、`loadAgentsData`、`loadProxies` 均已有在途请求保护和/或一次后续刷新合并；不能将其简单判为重复调用。
- `loadAgentConfigDetail` 对同一设备的加载中状态有保护，并用 generation 防止旧响应覆盖。
- WebSocket 登录初始化路径：登录成功先调用 `switchPage('dashboard')`，此时通道未连接会提前返回；通道 `onopen` 再按当前页加载快照。初始路径本身不是两次 dashboard 请求。
- WebSocket 重连只按当前活动页重新同步数据；页面切换只在实时通道已连接时加载。主列表加载器的 in-flight 保护可吸收页面切换与重连边界上的部分并发触发。
- `agent.binding.revoked/updated` 事件确实需要刷新授权列表；列表加载器会合并在途刷新，不应删除事件后的权威同步。
- `loadMihomoTemplate` 内的三个详情请求分别读取 profile、versions、nodes，属于必要并行数据源，不属于彼此重复。

#### 整改顺序建议

- 第一组：修复设备代理模式 active/queued 集合逻辑、清除重复导出字段。
- 第二组：给模板加载增加同一模板的请求合并和安全 generation 提交，确保旧请求不能先改写列表/选择状态。
- 第三组：来源路由加载按页面可见性触发，并增加按设备的在途请求合并。
- 第四组：后续再按领域拆分 Vue 组件/模块（WebSocket transport、Agent inventory、proxy management、config/template/system），每组拆分保持行为不变并配套 Chromium 验收；不要在未建立模块边界前一次性重写 3,000 行 setup。

本批是源代码静态结构与调用链审计，不等同于真实登录后的 API 请求计数、数据库查询量或后台加载性能验收。当前无可用真实 Staging，不能声称已测得真实页面加载耗时。PR #691 继续保持 Draft/open，不合并、不部署、不发布。

### 批量整改批次 44（2026-12-28，管理后台数据加载并发与重复请求修复）

基于批次 43 的五项问题，在 server/web/app.js 集中实施以下整改：

1. **P1 设备代理模式重复排队：已修复。** loadMachineProxyModes 在批量请求进行中，只把不属于当前 active batch 且尚未进入 queued set 的机器码加入后续队列；当前批次已覆盖的机器码不再重复排队。排队集合仍保持去重，未改变 /api/v1/nodes/proxy-modes 的批量接口契约。
2. **P1 Mihomo 模板读取并发：已修复。** loadMihomoTemplate 增加单一 in-flight promise 和一次后续刷新合并；重叠调用不再同时发起多组列表/详情/版本/节点请求。后续刷新请求会使当前 generation 失效；模板列表响应在写入 templateProfiles 或调整 selectedTemplateID 前先校验 generation，详情/版本/节点响应在提交任何详情状态前再次校验。旧请求不能先写入部分新状态；多个刷新请求合并为当前请求结束后的一轮刷新。
3. **P2 非设备页来源路由误读：已修复。** watch(selectedAgentCode) 仅在 page === 'instances' 时读取来源路由；切入设备管理页和 WebSocket 在设备管理页重连时，仍会为当前选中设备补齐来源路由数据。代理页/配置页因 loadAgentsData 自动选择设备而不再触发隐藏的 /source-routing 请求。
4. **P2 同设备来源路由重复读取：已修复。** 增加按 machine_code 维度的 active/queued 集合；同一设备读取在途时只保留一次后续刷新，不并发发送相同请求。不同设备仍可独立读取，不做全局串行化。
5. **P3 setup 重复导出：已修复。** 从 setup 返回对象中删除重复的 machineProxyModes 字段，保留唯一导出和原有响应式状态。

代码提交：8a7fd14019cdcbf39b5d618f707572502e9b31ad。本批仅修改 server/web/app.js；没有新增功能、没有引入依赖，也没有进行大规模组件拆分。批次 43 中的五项具体缺陷均已落地修改，但当前还不能标记为“验证通过”：需对本次精确 HEAD 执行 JavaScript 语法检查、Chromium UI smoke 与完整 PR CI，并检查新运行日志。若 workflow 使用模拟 API/WebSocket，其结果仅证明静态 UI/交互回归，不代表真实后端端到端验收。

后续模块化仍属于独立的结构性工作：当前 index.html 根模板和 app.js 单一 setup 的职责集中问题尚未通过本批解决；不应将并发缺陷修复误报为完成模块拆分。真实 Staging 页面加载性能、真实 API/SQL 请求量和公网反向代理 WebSocket soak 仍因无可用 Staging 环境而外部阻塞。

PR #691 保持 Draft/open；未合并、未部署、未发布。

### 批量整改批次 45（2026-12-28，修正设备页 WebSocket 重连契约测试）

- 批次 44 后的精确 HEAD `eedc09a9bf3977d3a792309cb5a8aae8627b84a2` 已完成 8 项 CI：7 项成功，唯一失败为 Installer Validation。失败 job 的 PostgreSQL 17 runner、Agent runtime、ShellCheck、installer rollback 等步骤均成功；失败发生在 `dashboard-telemetry-freshness.test.js` 的静态契约断言，而非 app.js 语法解析。
- 失败断言仍要求设备页 WebSocket 重连代码必须是单行 `if (...) { loadAgentsData(); loadProxies(); }`，与批次 44 合理增加的选中设备来源路由刷新语句不兼容。实际运行代码仍加载 Agent 与 proxy 数据，并额外刷新选中设备来源路由；属于测试断言过时，不是产品逻辑缺失。
- 已将断言改为检查设备页重连分支内依次包含 Agent 列表、代理列表及当前选中设备来源路由刷新；没有放宽其他页面的重连契约，也没有改变生产代码。
- 测试修正提交：`329978f967f5dd67f476fca9427d342ce77636d8`。该提交尚未完成 CI；必须对新精确 HEAD 重新运行 8 项工作流。旧 SHA `eedc09a9bf3977d3a792309cb5a8aae8627b84a2` 的 Installer Validation 失败结果和其他 7 项成功结果均不能替代新 HEAD 的验收。
- PR #691 保持 Draft/open，未合并、未部署、未发布。



### 批量整改批次 46（2026-12-28，管理后台遥测职责模块化）

#### 结构拆分
- 将 `server/web/app.js` 中的遥测新鲜度判断、Agent 心跳在线判断、Agent 时间格式化、遥测字段归一化、远端节点计数和过期节点处理抽离至独立文件 `server/web/admin-telemetry.js`。
- 新模块通过 `window.S5MAdminTelemetry.create(serverNowMilliseconds)` 暴露工厂，并由主应用注入 `serverNowMilliseconds`。服务端时钟偏移仍由主应用维护，模块不读取或复制服务器时间状态。
- `server/web/index.html` 在 `app.js` 前加载遥测模块；现有 Vue、Element Plus、图标库依赖顺序保持不变。新文件位于现有 `server/web` 静态资源目录，不新增依赖或构建步骤。
- `app.js` 删除原地实现并在服务端时钟函数定义后解构模块函数。调用点和参数保持原样，模块仅负责纯计算/字段归一化，不承担 API、WebSocket、Vue 状态或副作用。
- `scripts/tests/dashboard-telemetry-freshness.test.js` 改为同时读取主应用与新模块，并调整计数 helper 的边界断言，继续验证原有遥测 freshness、heartbeat、归一化、过期处理和单次遍历契约。

#### 变更文件
- `server/web/admin-telemetry.js`（新增）
- `server/web/app.js`
- `server/web/index.html`
- `scripts/tests/dashboard-telemetry-freshness.test.js`

#### 验证边界
- 已确认静态文件目录包含新模块，HTML 脚本加载顺序为 `admin-telemetry.js` 在前、`app.js` 在后。
- 新 HEAD `3a360aaad9065cce3d8e09d848c50da92c77becc` 的 8 项 PR CI 已触发；本记录提交将产生新的 HEAD，必须以记录提交后的精确 HEAD 重新核验全部 8 项工作流。当前不得将本次模块拆分标记为 CI 验证通过。
- Admin Browser Acceptance 即使成功，也仅表示其自动化浏览器验收范围；若使用模拟 API/WebSocket，不代表真实后端、数据库或公网反向代理端到端验收。
- 真实 Staging 管理后台加载性能与公网 WebSocket 长时间 soak 仍因无可用隔离 Staging 环境而外部阻塞。
- 本批不修改 API、WebSocket 协议、业务状态和页面行为；未新增功能。PR #691 保持 Draft/open，不合并、不部署、不发布。



### 批量整改批次 47（2026-12-28，遥测模块拆分后的后台契约测试同步）

- 对批次 46 新 HEAD 的 Installer Validation 失败 job 日志进行定位。ShellCheck、安装器 shell 语法、代理导入测试、代理管理状态测试和 `dashboard-telemetry-freshness.test.js` 均通过；失败发生在 `scripts/tests/admin-page-response-contracts.test.js:263`。
- 根因是该测试将 `normalizeTelemetryFields` 与 `isTelemetryFresh` 的实现位置硬编码为 `server/web/app.js`。批次 46 已将这两个 helper 正确迁入 `server/web/admin-telemetry.js`，因此旧静态断言失效；并非运行时调用缺失或行为改变。
- 已同步测试读取 `admin-telemetry.js`，并只将遥测 helper 所属位置的断言改为检查新模块。其余 `source` 仍只指向 `app.js`，避免改变其他依赖 setup 返回对象、生命周期或模板控制器边界的断言。
- 本次只修改契约测试，不放宽断言、不修改生产逻辑。
- 新 HEAD 的完整 8 项 PR CI 必须重新执行并逐项核对精确 SHA；本次测试同步尚未验证通过。PR #691 保持 Draft/open，不合并、不部署、不发布。


### 批量整改批次 48（2026-12-28，修正遥测模块迁移后的剩余静态契约断言）

- 对精确 HEAD `7863a733d7e51eb51289cb50759f842cb9bb72d0` 的 CI 失败日志进行定位：Installer Validation 的 native server installer job 与 S5M-Server CI 的 PostgreSQL 17 job，均在运行 admin-page-response-contracts.test.js 时因同一条静态断言失败；Go PostgreSQL 17 全量测试、Race、govulncheck、go vet、JS 语法检查均已通过。
- 失败断言仍从 `app.js` 的 `source` 查找 `expireStaleRemoteNodes` 实现；批次 46 已将该 helper 与同组遥测 helper 一并迁入 `admin-telemetry.js`，所以断言检查了错误的文件。实际主应用仍在 stale timer 中调用该 helper，并消费其 `online` / `mihomoHealthy` 聚合结果。
- 已将实现归属断言改为检查 `telemetrySource`；调用点和状态提交断言仍检查 `app.js` 的 `source`，不放宽行为契约、不修改生产代码。
- 本次只修正测试文件 `scripts/tests/admin-page-response-contracts.test.js`，没有新增功能或改变页面行为。新提交后的精确 HEAD 必须重新执行完整 8 项 PR CI；旧 HEAD 的 6 项成功与 2 项失败不能作为新 HEAD 验收结论。
- 这次失败是批次 46 模块迁移后遗漏的一处静态测试位置断言，与批次 47 已修正的另一处 helper 所属断言属于同一类测试同步问题；后续审查同类契约时需按“实现模块归属”与“主应用调用点”分别验证，避免误把模块化当作生产逻辑缺失。
- PR #691 保持 Draft/open；未合并、未部署、未发布。真实 Staging 管理后台加载性能与公网反向代理 WebSocket soak 仍为外部环境阻塞。

### 批量整改批次 49（2026-12-28，代理导入 JSON 解析职责模块化）

#### 审计依据
- `server/web/app.js` 中代理导入解析逻辑原先连续占据约 230 行，混合递归节点数组发现、V2RayN outbounds 转换、旧版 V2RayN servers 兼容、通用节点对象转换与文件上传 UI。
- `scripts/tests/proxy-import-parser.test.js` 原先通过字符串边界从 app.js 截取 `v2rayNOutboundLinks` 函数，再使用 VM 执行；测试直接依赖生产实现的源码位置，模块职责与测试入口耦合。
- 文件读取、Vue 状态、导入提示与文件选择器属于 UI 生命周期，不应随纯解析逻辑迁出。
- Go 使用 `//go:embed web` 嵌入整个 web 目录；HTML 使用 defer 顺序加载脚本。新模块须在 app.js 前加载，并纳入安装器前端资源预检和 Installer Validation 触发路径。

#### 实施内容
- 新增 `server/web/admin-proxy-import.js`，通过 `window.S5MAdminProxyImport.parseJSON(content)` 暴露纯 JSON 解析入口。
- 迁移递归代理数组发现、V2RayN outbounds 转换、旧版 servers[] 兼容及通用节点转换；返回 `{ links, format }`，格式标识为 `v2rayn` 或 `generic`。
- `app.js` 仅保留 FileReader、导入文本状态、成功/失败提示和文件选择 UI；JSON 转换统一委托给解析模块。
- `index.html` 在 `app.js` 前加载新模块；保持 Vue、Element Plus、图标库和遥测模块既有顺序。
- 代理解析测试改为加载模块公开 API，不再从 app.js 抽取源码；补充嵌套通用节点、IPv6 host、SOCKS 凭据、直接 URI 和无效 JSON/无节点数据断言。
- 安装器前端资源预检新增该模块；Installer Validation 路径过滤及 JS 语法检查覆盖新文件。

#### 风险与边界
- 本批不改变代理导入 REST API、导入请求 payload、协议支持范围和重复节点处理；不改变 UI 文案的成功/失败语义。
- 解析模块依赖浏览器提供的 URLSearchParams、btoa 与标准 URI 编码函数；Node 测试通过 VM 注入等价标准环境，不引入 npm 依赖。
- 新提交后的精确 HEAD 必须重新运行完整 8 项 CI；Admin Browser Acceptance 仍不能替代真实后端 E2E。
- PR #691 保持 Draft/open；不合并、不部署、不发布。真实 Staging 性能与公网 WebSocket soak 仍为外部环境阻塞。

### 批量整改批次 50（2026-12-28，修正 WebSocket 重连测试的缩进耦合）

- 批次 49 新 HEAD `503695e5b5ae2df8786ad2734ee77f8473f9500b` 的 Installer Validation 在执行 JS 契约测试时失败；`admin-proxy-import.js` 与 `app.js` 的 `node --check`、代理导入解析测试、代理管理状态测试及遥测 freshness 测试均已通过。
- 失败定位在 `scripts/tests/dashboard-telemetry-freshness.test.js`：WebSocket `socket.onopen` 回调提取正则将结束行缩进硬编码为 10 个空格，但生产源码实际结束行为 8 个空格，导致提取结果为空。回调中的重连 epoch 清理和按页面恢复快照逻辑均仍存在。
- 将回调提取正则改为允许结束行空白缩进，不改变回调内部的任何断言，不放宽对水位清理、仪表盘刷新、设备/代理/配置/模板/系统页重连行为的检查。
- 本次为测试契约的格式鲁棒性修正，不修改生产 WebSocket 代码；新 HEAD 必须重新运行全部 8 项 CI。之前 SHA 的成功项和失败项均不能替代新 HEAD 验收。
- PR #691 保持 Draft/open；不合并、不部署、不发布。


## 4. 后续审计与整改强制执行方案（2026-12-28 起生效）

> **执行规则：后续所有 S5M-Master 审计、修复、测试和进度报告均以本节及本台帐已记录的具体批次为唯一工作依据。先审计、后方案、再实施、最后验证；不得跳过阶段。若新证据改变方案，必须先把证据、影响、调整方案和验收标准追加到本台帐，再开始对应修改。**

### 4.1 总体工作流程与变更控制

1. **确认基线**：每批开始先读取 `dev` 当前 HEAD、PR #691 状态和相关文件/测试；确认 PR 仍指向 `dev` 分支的工作，不覆盖其他提交。每次写入前核对预期 HEAD，使用非强制 fast-forward 更新。
2. **审计取证**：沿调用链检查入口、状态所有者、数据流、异步任务、错误处理、超时、取消、资源释放和测试。每项问题必须记录文件/函数、触发条件、实际影响、现有保护、证据和严重级别。区分“已确认缺陷”“维护性风险”“环境阻塞”“已被现有保护覆盖”，不把风险写成已发生故障。
3. **先形成整改方案**：明确目标、边界、模块职责、调用契约、依赖注入点、兼容性约束、预计文件、测试设计、回滚方式和验收门槛。方案写入台帐后，才执行代码修改。用户已授权按台帐方案继续，不需要每批重复询问是否执行。
4. **批量实施**：按同一依赖层和低耦合边界集中处理；不为追求文件变小而机械拆分，不做无证据的大规模重写，不新增与问题无关的功能。保持 API、WebSocket 事件、数据结构、页面行为和既定产品策略不变，除非台帐有明确批准的契约变更。
5. **回归与验证**：先运行直接相关的单元/契约测试、语法和静态检查，再对最终提交 SHA 运行完整 PR CI。CI 结果必须与最终 HEAD 完全一致；任何新提交都会使此前 SHA 的完整 CI 结论失效，必须重新验证。
6. **记录结果**：每批追加审计证据、修改文件、提交 SHA、测试命令/结果、CI run 链接及其 head SHA、遗留风险和外部阻塞。失败必须记录真实失败点和修复，不得将失败或 skipped 描述为成功。
7. **PR 边界**：全部工作只进入现有 PR #691 和 `dev`；保持 Draft/open。不得创建新 PR，不得合并到 main，不得部署、发布镜像或创建 Release，除非用户明确另行授权。

### 4.2 全局优先级与验收门槛

**优先级 P0：管理后台实时通道稳定性。** 先核查浏览器 WebSocket 与 Agent WebSocket 的连接生命周期、Ping/Pong、读写 deadline、慢 RPC、事件队列满载、连接关闭竞态、指数退避、断线时请求取消、重连后快照恢复、反向代理超时、并发资源隔离。已完成的服务端资源上限、slot、队列、read barrier 等实现不得重复重做；只对新证据指出的缺口补测或修复。任何修改不得破坏事件名、request_id 语义、刷新行为或现有 fail-closed 边界。
- 单测/集成测试覆盖连接打开、关闭、服务退出、客户端断线、慢/卡住 RPC、队列满、Ping/Pong 超时、并发读写隔离、重连退避和快照恢复。
- 真实公网反向代理 WebSocket soak 属于环境验收；当前无可用真实 Staging 地址/账号，明确记录为外部阻塞，不以模拟测试替代。

**优先级 P1：Agent 页面数据加载与状态投影。** 审计并抽离纯计算，不迁移网络请求或 Vue 生命周期：
- Agent snapshot normalization / telemetry projection：字段归一化、在线状态/新鲜度计算、历史/快照派生值等纯逻辑；显式注入 `now`、遥测归一化和时间格式化等依赖。
- `loadAgentsData` 继续留在 `app.js`，负责 API 请求、in-flight/queued 刷新合并、generation/状态提交和 Vue refs 更新。
- 逐项核对请求失败、部分字段缺失、旧响应晚到、重复刷新、服务端时钟偏移和状态 revision；纯函数测试使用固定时间与 fixture，覆盖边界值及输入不变性。
- 不得将 UI 副作用、请求调度或响应式状态塞入纯模块，也不得为了抽离而复制状态源。

**优先级 P1：WebSocket 前端模块边界审计。** 在 Agent 快照模块稳定后，审计 `connectBrowserEvents` 的职责边界，不整体搬迁高耦合闭包。按以下层次评估：
1. transport 生命周期：ticket、socket 创建/open/close、定时器、重连退避和 epoch；
2. RPC request manager：request_id、超时、pending map、取消和响应关联；
3. event dispatch：事件名称、payload 校验、业务事件分派；
4. page refresh coordinator：按当前页面触发快照加载、刷新合并与过期响应防护。
仅在依赖边界和现有测试能证明行为等价时逐层抽离；通过显式依赖注入传入状态读取/提交回调。保持所有事件名、API、请求顺序约束和页面刷新语义不变。每一层拆分都要有独立契约测试及浏览器回归。

**优先级 P1：PostgreSQL 恢复故障注入补齐。** 既有 restore journal、补偿错误聚合与 fail-closed 修复不重复实施。后续重点覆盖：
- 连接排空期间超时/中断；
- Catalog 查询和遍历期间权限、连接或上下文异常；
- 恢复期间维护连接断开；
- 恢复进程中断后再次启动时 journal 保留、阶段识别与安全恢复；
- 多阶段补偿连续失败时错误聚合、临时库保留和 API gate 持续关闭。
使用可控注入抽象或专用测试 seam；禁止通过修改/撤销 CI 数据库系统 catalog 权限来制造故障，不得污染 PostgreSQL 17 测试环境。验证日志、管理员响应、数据库实际状态和 API gate 一致。

**优先级 P2：管理后台页面初始化与模板加载。**
- 在已修复的 Agent/proxy/source-routing 请求去重基础上，核对登录、页面切换、WebSocket 首次连接/重连和手动刷新之间的请求合并。
- Mihomo 模板加载保留列表、profile、versions、nodes 各自必要的数据源并行；只验证 in-flight/queued 合并和 generation 校验，不能把必要并行误报为重复请求。
- 逐项测量请求数量、首屏关键数据完成时间和慢请求归因；区分前端排队、服务端 handler、数据库、网络 RTT 和 DOM 渲染。
- CI 模拟 API/WebSocket 的浏览器验收只作为 UI/交互回归证据，不得宣称真实后端 E2E 或真实性能结论。

**优先级 P2：HTML/CSS 与响应式结构。**
- 批次 42 的 CSS 级联审计、批次 43 的 HTML/JS 静态审计及已完成清理不重复开展，除非后续 diff 或新失败证据表明回归。
- 不以 selector 重复次数直接判定冗余；必须结合 specificity、source order、主题、媒体查询、组件状态和 computed style。
- 不以简单标签栈对 Vue/Element Plus 动态模板判定错误；通过 Chromium DOM、控制台和交互检查。
- 桌面、平板、手机、窄屏分别验证；桌面与移动端样式边界明确，四套主题均需回归。仅修复可复现的布局、覆盖或维护性缺陷。

### 4.3 当前已审计模块的具体执行顺序

| 顺序 | 工作项 | 当前状态 | 执行要求 |
|---|---|---|---|
| 0 | HEAD `4bc57fb81fb7269eaedf2a82fb923962ee338b36` 的 8 项 PR CI | 待最终确认 | 先核验所有 run 的 `head_sha`，逐项读取最终状态；失败先定位 job log。 |
| 1 | Agent snapshot normalization / telemetry projection | 已完成初步边界审计，待方案细化与实施 | 先检查当前 fixture/契约测试，再把纯函数、依赖注入和测试矩阵追加记录；之后集中抽离。 |
| 2 | Browser WebSocket 前端生命周期与 RPC/dispatch 边界 | 待进一步审计 | 不整体搬迁；先列状态/回调依赖图与测试覆盖，再决定最小安全拆分。 |
| 3 | PostgreSQL 恢复 journal 故障注入缺口 | 已记录缺口，待设计安全 seam | 先设计可控注入点及故障矩阵，再编码；不得改动系统 catalog 权限。 |
| 4 | 模板控制器与页面初始化请求协调 | 已有并发保护，待针对新调用链审计 | 不重复实现批次 44 已修复的 in-flight/generation 保护；只处理新证据。 |
| 5 | HTML/CSS、主题与多视口回归 | 已完成前序静态审计，待按实际变更回归 | 不重做批次 42/43；按差异和真实浏览器结果处理。 |
| 6 | 最终全量验证与 PR 状态核验 | 未完成 | 同一最终 HEAD 完整 CI、测试清单、PR #691 Draft/open/not merged 状态核验；不部署、不发布。 |

### 4.4 每批必须具备的台帐字段

每个批次均按以下结构记录，不得只写“已修复”：
- **审计对象与基准 SHA**；
- **问题/风险级别与状态**（确认、未确认、已修复待验证、验证通过、外部阻塞）；
- **代码证据**（路径、函数、调用链、触发条件）；
- **根因与影响**；
- **方案与不变契约**；
- **实际改动**（文件及行为变化）；
- **测试矩阵和结果**；
- **提交 SHA**；
- **CI workflow/run URL、run head SHA、最终结论**；
- **遗留项、外部依赖和下一步**。

### 4.5 当前基线与下一动作

- 本次台帐更新前 `dev` HEAD：`4bc57fb81fb7269eaedf2a82fb923962ee338b36`。
- 该 SHA 的 8 项 CI 在此前核对时为 2 项 success、6 项 in_progress；本记录提交会产生新 HEAD，因此不能沿用旧 SHA 的 CI 作为台帐提交后的验证结论。
- 下一动作固定为：先核验台帐提交后的 HEAD 和 PR #691 状态，再对该精确 SHA 获取/核对完整 8 项 CI；如有失败，先按日志修复并重新运行。通过后，按顺序细化 Agent 快照纯函数审计方案并实施。
- 真实 Staging 页面性能、真实数据库负载分布及公网反向代理 WebSocket 长时间 soak 仍为外部环境阻塞；模拟 API/WebSocket 的浏览器测试不得替代这些验收。
- PR #691 继续保持 Draft/open、未合并；本方案不授权部署、发布或合并。


### 批量整改批次 51 方案（2026-12-28，Agent 列表快照投影纯函数抽离）

#### 审计基准与证据
- 审计 HEAD：`9782cadfe2d05b45e9e1d028d22a282c23f2021c`。
- 代码：`server/web/app.js` 的 `loadAgentsData`。该函数同时负责 WS 请求、响应结构校验、服务端时钟同步、Agent 字段投影、遥测归一化、在线状态/运行诊断计算、排序、revision fencing、Vue 状态提交和后续代理模式加载。
- 现有请求调度保护已存在：`agentLoading/agentRefreshing` 单飞、`agentListReloadQueued` 合并后续刷新、`agentBindingRevision/agentStatusRevision` 防止旧快照覆盖更新的授权/心跳事件、静默刷新失败保留现有列表。以上控制流程必须留在 `app.js`，不得随纯函数迁移。
- 现有遥测纯函数已在 `server/web/admin-telemetry.js`，由主应用通过服务端时钟函数注入；该模块不持有 Vue refs。
- Agent 列表投影循环约 90 行，直接混合服务端原始字段读取、状态判断、诊断中文文案、遥测字段展开、时间格式化和排序；属于可独立测试的纯数据转换边界。
- 页面当前依赖投影后的字段名和语义，包括授权/Token 状态、心跳在线状态、Mihomo 进程/API 健康状态、能力字段、运行诊断、时间标签、命令状态；这些字段是内部前端数据契约，必须逐字段保持。

#### 根因/影响判断
- 这是维护性和可测试性问题，不是已确认的运行故障；当前列表请求调度与 revision 保护有效。
- 因投影逻辑嵌在 async loader 内，测试难以直接用 fixture 覆盖字段缺失、异常类型、未来时间、运行诊断分支、稳定排序及输入不变性；任何局部修改都需要通过较大 loader 间接验证。
- 若把请求、时钟更新、Vue refs 或队列状态一并迁出，会扩大模块耦合并破坏并发保护，因此本批只抽离纯投影。

#### 批准的实施方案
1. 新增 `server/web/admin-agent-snapshot.js`，暴露冻结 API `window.S5MAdminAgentSnapshot.project(data, now, helpers)`。
2. 函数只接收已通过对象形状校验的 Agent map、显式秒级 `now` 和依赖函数 `isAgentHeartbeatOnline`、`normalizeTelemetryFields`、`normalizeMihomoVersion`、`formatAgentTimestamp`；不读取 Date、window 业务状态、Vue 或网络。
3. 返回 `{ serverTime, entries }`。`serverTime` 保留原实现“按对象迭代顺序取第一个有效 server_time”的行为；entries 保留全部当前字段、中文诊断分支和按 `last_seen` 降序排序规则。
4. `loadAgentsData` 继续负责请求/响应校验、服务端时钟同步、调用纯投影、revision 比较、Vue refs 提交、选中设备修正、设备页代理模式异步加载、错误处理和队列释放。禁止迁移这些副作用。
5. 在 `index.html` 中于 `app.js` 前加载新模块；在 Installer Validation 的 path filter、JS 语法检查和测试命令中纳入新模块及回归测试。
6. 为投影函数增加 fixture 测试：空列表、缺失/null status、字符串/布尔字段边界、在线/离线诊断、Mihomo 进程/API 故障、能力/开关字段、遥测新鲜度委托、无效/缺失时间戳、时间标签、命令对象保留、稳定排序、serverTime 选取、输入对象不变性和重复调用确定性。
7. 明确不变契约：不改 API/WS payload、页面字段名/文案、授权状态、连接状态、遥测新鲜度定义、revision fencing、请求单飞/queued 语义、代理模式请求时序和 UI 行为。

#### 验收标准
- 新模块无副作用，不访问全局时钟，不修改输入对象；所有依赖通过参数注入。
- 现有 `loadAgentsData` 静态契约继续通过，且明确保留 in-flight/queued/revision/error handling。
- fixture 测试覆盖全部关键字段和诊断分支；JS syntax、Installer Validation、完整 8 项 PR CI 均在同一最终 HEAD 成功。
- Admin Browser Acceptance 仅作为模拟 API/WebSocket 下的页面回归，不得标为真实后端 E2E。
- 未完成 CI 前状态为“已实施待验证”；失败需修正并对新 HEAD 重跑，不得沿用旧 SHA 结果。

#### 状态
- 方案已入台帐，待按此方案实施；本节本身不代表代码已修改或测试通过。


#### 批次 51 方案实现前的接口边界澄清
为避免重复遍历 Agent map 或将服务端时钟副作用放进纯函数，最终接口调整为：`loadAgentsData` 原样保留 `firstAgent/server_time` 提取与 `syncServerClock`；新模块 `project(data, now, helpers)` 只返回排序后的 `entries`。这比让纯函数重复扫描并返回未使用的 serverTime 更符合单一职责。其他字段、依赖注入和验收标准不变。


#### 批次 51 实施记录（待验证）

- 新增 `server/web/admin-agent-snapshot.js`，通过 `window.S5MAdminAgentSnapshot.project(data, now, helpers)` 将 Agent 原始列表投影为页面快照；依赖在线判断、遥测归一化、Mihomo 版本归一化和时间格式化均由调用方显式注入。
- `server/web/app.js` 保留请求、响应校验、server_time 同步、revision fencing、Vue refs 提交、选中设备处理、代理模式异步加载、错误处理和 queued refresh；仅将字段映射/诊断计算/排序委托给新模块。
- `server/web/index.html` 在主应用前加载新模块；Installer Validation 已纳入路径触发和 `node --check`。
- `scripts/tests/dashboard-telemetry-freshness.test.js` 增加投影 fixture，覆盖排序、字段映射、在线/离线、Mihomo 进程/API 故障文案、时间格式化、命令状态、输入不变性、空数据和非法数组输入。
- 变更文件：`server/web/admin-agent-snapshot.js`、`server/web/app.js`、`server/web/index.html`、`scripts/tests/dashboard-telemetry-freshness.test.js`、`.github/workflows/installer-validation.yml`。
- 代码提交：`8673404e4991cf0e02033e74aa511426c16aa4e9`。当前仅完成代码静态编辑；测试计数与跨 VM 数组比较的断言修正已准备并将与台帐状态同步提交。未将本批标记为通过，须以最终提交 SHA 运行完整 8 项 CI。


### 批量整改批次 52 方案（2026-12-28，浏览器 WebSocket RPC 请求生命周期抽离）

#### 审计证据
- 审计 HEAD：`3267575e08e40a3880031946b7a2b96f964da62f`。
- `server/web/app.js` 的 `connectBrowserEvents` 约 20 KB，混合 ticket 获取、WebSocket transport 生命周期、重连/稳定计时器、request.result 处理、Agent 业务事件分派和按页面刷新。
- 同一文件中 RPC 请求管理实际只有一个独立 Map 和四个边界：发送请求并设置 36 秒客户端截止、请求 ID 关联、响应成功/失败结算、断线/退出时拒绝全部 pending。
- 当前 `sendBrowserWSControl` 与 `socket.onmessage` 的 `request.result` 分支都直接操作 `browserWSRequests`；stop/close 路径调用统一 reject helper。其他业务事件不依赖 pending map。
- 服务端 RPC deadline 30 秒，浏览器端 36 秒，额外留出服务端写回余量；该时序必须保持。
- 不重做服务端已存在的连接上限、全局读写 slots、每连接读 slots、有界队列、read barrier、断连 context 取消和 Ping/Pong 机制。

#### 方案与边界
1. 新增 `server/web/admin-ws-rpc.js`，提供依赖注入的 `createRequestManager`，只管理 pending request map、request_id、客户端超时、socket send、成功/失败 response settle 和 reject-all。
2. 通过依赖注入传入 `getSocket`、`isConnected`、WebSocket OPEN 状态、request ID factory、setTimeout/clearTimeout 和超时毫秒数；模块不读取 Vue refs、window.location、token、业务页面状态或网络。
3. `app.js` 只保留 transport 和业务事件处理；发送控制命令委托给 manager，收到 `request.result` 委托 resolve，socket close/logout 委托 rejectAll。
4. 必须保留 36 秒客户端 deadline、原错误中文文案、`bound_nodes` 错误附加字段、断线“结果未确认”提示、未知 request_id 忽略行为，以及 socket.send 同步异常的清理语义。
5. 不迁移整个 `connectBrowserEvents`，不改事件名称、WebSocket URL、ticket 认证、重连退避、页面快照刷新、遥测序号和状态 revision。
6. 增加独立 Node VM 测试：未连接拒绝、正常发送/成功响应、服务端失败及 bound_nodes、客户端超时、socket.send 抛错、断线/退出 reject-all、多 pending 同时清理、未知响应不影响其他请求。
7. 新脚本加入 HTML defer 加载顺序、Installer Validation paths、node --check 和测试命令。

#### 验收
- manager 无业务副作用，所有时间/ID/socket 能力注入；所有 pending 请求在成功、失败、超时、发送异常和断线关闭路径均有确定结算。
- 现有 WS 业务事件处理、重连/页面刷新契约测试继续通过。
- 完整 8 项 PR CI 在最终同一 SHA 成功；模拟浏览器测试不替代真实反代 soak。

### 批量整改批次 53 方案（2026-12-28，PostgreSQL 恢复 Catalog 读取故障注入）

#### 审计证据与现有覆盖
- 审计对象：`server/internal/app/postgres_restore_journal.go` 的 `inspectPendingPostgresRestoreJournal` 和 `reconcilePendingPostgresRestoreCatalog`；相关测试：`postgres_restore_journal_test.go`、`postgres_restore_recovery_postgres_test.go`、`restore_test.go`、`store_lifecycle_test.go`。
- 已有测试已覆盖 journal 原子写入/权限/损坏拒绝、身份不匹配、恢复锁、明确与歧义 Catalog 状态、子进程在持久化阶段崩溃后恢复、回滚权限失败、活动连接阻止重命名、API gate 在恢复失败时持续关闭。上述场景不重复造轮子。
- 尚未发现针对 Catalog 查询层的可控错误注入：`QueryContext` 失败、`Rows.Scan` 失败、`Rows.Err` 迭代失败和 `Rows.Close` 失败。当前实现对 Scan/Rows.Err 路径会尝试 Close，但忽略 Close 自身错误，诊断信息可能不完整。
- 当前查询固定使用 `*sql.Conn`，直接单测这些数据库驱动错误不便；禁止通过 revoke 系统 catalog 权限污染 CI PostgreSQL。

#### 方案与边界
1. 为恢复数据库 Catalog 列表读取增加窄接口：只抽象 Query/Rows 的读取边界，不抽象或重写整个数据库恢复流程。
2. 用标准 SQL adapter 包装 `*sql.Conn.QueryContext` 和 `*sql.Rows`；生产 SQL、查询字段、参数及锁连接保持不变。
3. 抽出 `readPostgresRestoreDatabaseStates` 负责查询、Scan、遍历错误、Close 和状态 map；所有失败返回 fail-closed 错误，Scan/Rows.Err 与 Close 同时失败时使用 `errors.Join` 保留两类诊断。
4. 通过 fake queryer/rows 注入 Query、Scan、Next/Err、Close 错误；验证失败不返回部分状态，不进入 Catalog reconciliation，journal 文件不被删除。
5. 不改 Catalog 状态识别规则、数据库 rename/ALLOW_CONNECTIONS 操作顺序、活动连接判断、恢复 journal 格式和 API gate；不在测试中修改系统 catalog 权限。
6. 对现有 PostgreSQL 17 集成测试继续运行原有 crash/restart/permission/active-session 矩阵。

#### 验收
- 每种注入故障都能返回明确阶段错误；Close 附加失败不覆盖主错误；不产生部分状态结果。
- PostgreSQL 17 相关单测、集成测试、Race 和 S5M-Server CI 通过；最终完整 8 项 CI 同一 SHA 全绿。


## 5. 统一批量整改进度记录（2026-12-28）

### 批次 51 实施结果：Agent 列表快照投影纯函数
- 方案已在批次 51 写入，并在实施前明确保留 `server_time` 提取/同步在主应用，避免纯函数重复遍历输入。
- 已新增 `server/web/admin-agent-snapshot.js`；字段映射、运行诊断、能力/运行状态派生、时间标签和排序由纯函数完成，所有时间/遥测/Mihomo helper 通过参数注入。
- `loadAgentsData` 继续管理 WS 请求、服务端时钟同步、revision fencing、Vue 状态提交、选中设备、代理模式异步读取、错误处理和刷新队列。
- 已增加 fixture 测试覆盖排序、字段映射、运行状态/故障文案、时间格式化、命令对象、输入不变性、空 map 和非法数组。
- 代码提交：`8673404e4991cf0e02033e74aa511426c16aa4e9`；测试/台帐断言修正提交：`3267575e08e40a3880031946b7a2b96f964da62f`。
- 结果状态：**已实施，待最终 CI 验证**。当前没有声称测试通过。

### 批次 52 实施结果：浏览器 WebSocket RPC 请求生命周期
- 新增 `server/web/admin-ws-rpc.js`，将 pending request map、36 秒客户端 deadline、request_id、成功/失败结算、`bound_nodes` 附加错误字段、socket.send 异常清理和 reject-all 抽离为依赖注入 manager。
- `app.js` 保留 transport 连接/关闭/重连、ticket、事件解析、业务事件分派和页面刷新；仅将 RPC send/resolve/reject 委托给 manager。
- 保留 30 秒服务端 deadline 与 36 秒浏览器 deadline 的余量关系；未改变 WebSocket URL、ticket、事件名、页面同步、遥测序号和状态 revision。
- 新增 `scripts/tests/admin-websocket-rpc.test.js`，覆盖未连接、成功响应、失败响应及 bound_nodes、客户端超时、socket.send 异常、多 pending reject-all 和未知 request_id。
- 新模块已加入 `index.html` defer 顺序、Installer Validation path filter、JS syntax check 和测试执行。
- 代码提交：`dbe57e1ffe432218595c76b335f1182ee529f61d`。
- 结果状态：**已实施，待最终 CI 验证**。整个 `connectBrowserEvents` 仍不整体迁移；其业务事件分派与 Vue 状态高度耦合，后续只有在建立独立状态回调契约和测试后才考虑继续拆分。

### 批次 53 实施结果：PostgreSQL 恢复 Catalog 读取故障注入
- 新增窄接口 `postgresRestoreCatalogQueryer` / `postgresRestoreCatalogRows` 与生产 SQL adapter；SQL 内容、Catalog 字段、参数、advisory lock 和恢复状态判定保持不变。
- 新增 `readPostgresRestoreDatabaseStates`，统一处理 Query、Scan、Rows.Err、Rows.Close；Scan/遍历错误与 Close 错误同时发生时使用 `errors.Join` 保留两类诊断，失败时不返回部分状态 map。
- `inspectPendingPostgresRestoreJournal` 仅在完整读取成功后继续 owner 检查与 reconciliation；读取异常沿原 fail-closed 启动路径返回。
- 新增 fake queryer/rows 测试，覆盖 Query 失败、Scan 失败、迭代失败、Close 失败、主错误与 Close 错误并发、context cancellation 和成功读取。
- 没有 revoke/修改 PostgreSQL 系统 catalog 权限，没有改变数据库恢复顺序、journal 格式、数据库 rename/ALLOW_CONNECTIONS、活动连接检查或 API gate。
- 代码提交：`49d5bc218fca829ff0086c3c6b41b57a14e4eba7`。
- 结果状态：**已实施，待 PostgreSQL 17 集成测试及最终 CI 验证**。

### 模板加载与 HTML/CSS 审计复核
- 复核 `loadMihomoTemplate`：已有单一 in-flight promise、后续刷新合并、generation fencing；模板列表状态写入前有 generation 检查，详情/profile、versions、nodes 三个请求属于独立必要数据源并行，不判定为重复请求。本次没有新证据要求修改，不重复实现批次 44 已有保护。
- 复核 HTML/CSS 自动化契约：四主题 token 权威文件、桌面/移动布局、窄屏 metric grid、移动导航滚动、桌面/移动管理员头像与 topbar 尺寸、减少动态效果和基础可访问性均有静态契约覆盖。批次 42/43 已完成的 CSS/HTML 清理不重复处理；本轮没有 CSS 改动。
- 浏览器模拟验收仍不等同于真实设备/真实后端验收。

### 当前批量提交与 CI 约束
- 本节追加前 `dev` HEAD：`49d5bc218fca829ff0086c3c6b41b57a14e4eba7`。
- 该 SHA 的 8 项 PR workflow 已触发；在本次记录提交前处于 queued/pending，不能作为最终验收结论。
- 本台帐更新会产生新 HEAD，之后必须以新 HEAD 重新运行并核对完整 8 项 CI；任何失败先读取 job logs 并在同一 PR 批量修复。
- PR #691 继续 Draft/open/not merged；不部署、不发布、不合并。真实 Staging 页面性能与公网反向代理 WebSocket soak 仍是外部环境阻塞。


### 批次 51/52 安装器资源预检补充（2026-12-28）
- 在集成复核中发现安装器前端资源预检清单只列出 `admin-proxy-import.js`，没有显式核验已存在的 `admin-telemetry.js` 以及本轮新增的 `admin-agent-snapshot.js`、`admin-ws-rpc.js`。
- 若资源目录不完整，安装器可能完成部署但管理后台因 defer 脚本 404 而缺少关键模块。该问题属于部署前置校验缺口。
- 已将四个 admin 模块统一加入 `scripts/server-installer/00-preflight.sh` 资源完整性检查；不改变复制/嵌入方式或运行逻辑。
- 此项加入批量整改同一 PR，必须由 Installer Validation 和最终完整 CI 验证；未通过前不标记完成。


- WebSocket RPC 测试夹具复核：fake timer 现在在触发回调时同步移除自身，模拟浏览器一次性定时器语义；避免把“已触发的计时器仍留在测试 Map”误判为生产 pending 清理缺陷。


### 批次 51 首轮 CI 失败定位与修正（2026-12-28）
- 最终候选 SHA `82d24f248d8da60bd266a8e40f1cea19109f73b5` 的 Installer Validation 在 `dashboard-telemetry-freshness.test.js:274` 失败。
- 根因：该静态契约仍从 `app.js` 查找 `updated_at: formatAgentTimestamp(last)`，但批次 51 已按台帐将该投影迁入 `admin-agent-snapshot.js`，调用形式也改为显式依赖 `helpers.formatAgentTimestamp(last)`。这是遗漏的测试模块归属断言，不是页面运行逻辑失败。
- 修正：测试显式读取新模块，并把该断言改为验证新模块的投影实现；其余 loader 请求调度、revision、状态提交断言继续针对 `app.js`，不放宽行为契约。
- 首轮 CI 中代理导入测试、代理管理状态测试、JS 三模块语法检查均成功；失败只发生在上述静态断言。该 SHA 的其他仍在运行 workflow 不能替代新 SHA 的全量验收。


- 批次 51 同一测试文件的第二处旧归属断言也已定位：`initial Agent list status must use the canonical heartbeat freshness rule` 仍从 app.js/遥测拼接源码查找原内联语句。现已改为直接检查 `admin-agent-snapshot.js` 中通过注入 helper 调用规范心跳判断；遥测 helper 自身的 90 秒/时钟偏移边界测试仍留在 `admin-telemetry.js` 相关契约中。


- 批次 51 fixture 排序断言复核：CI 显示投影结果正确按 last_seen 降序排列，实际前两项为 last_seen=999/998，fixture 中 node-new 只有 995，却被错误期望排在第一。已将 node-new fixture 时间改为 1000，并同步时间标签断言；未修改生产排序逻辑。


- 批次 51 fixture 的 telemetry helper stub 原先只模拟 updatedAt/stale/connections，未模拟真实 `normalizeTelemetryFields` 会返回的 `telemetrySampledAt`，导致投影透传断言得到 undefined。已补齐 stub 字段；生产遥测归一化实现未修改。


- 批次 51 时间格式化调用计数修正：生产原逻辑对每条 Agent 记录都会调用一次 heartbeat 时间格式化 helper（包括 last_seen=0，由 helper 返回空字符串），仅在遥测 receive timestamp 为正数时额外格式化遥测时间。fixture 预期应为 5 条 heartbeat 调用 + 1 条遥测调用，共 6 次；已修正计数及说明，不改变生产代码。

### 批次 54 方案与实施记录（2026-12-28，Agent WebSocket 会话代际状态生命周期与无界缓存）

#### 审计证据
- 审计基准：319a1cda88c022001abc79f20e65f27e75397fde。
- App 原持有 `agentWSGeneration map[string]uint64`；每次 WebSocket 注册递增，断连时不回收；绑定撤销时再次递增并保留键。历史唯一 machine_code 越多，进程级 map 越大。
- 同一流程已持有唯一的 `*agentWSConnection`，并由 `agentWSConnections[machineCode]` 记录当前会话。会话退出时仅当 map 指针仍等于自身才删除；撤销会移除当前指针并取消/关闭活动和 pending session。
- 遥测路径原先同时检查 generation 与 session pointer；控制请求和心跳路径仅检查 generation；撤销通过 generation++ 使旧会话失效。所有位置均可统一使用 session pointer 作为 fencing token。
- per-Agent command lock 已串行化连接替换、撤销、心跳、遥测和命令/ACK；本批不改变锁顺序。
- 心跳/遥测时间缓存及序号在撤销时已有清理，本批不改。

#### 根因与整改方案
1. 移除按历史 machine_code 永久增长的 generation map。
2. 所有会话有效性判断统一要求 `a.agentWSConnections[machineCode] == session`；不相等即视为断开、撤销或被替换。
3. 保留 session pointer 注册、pending session、per-Agent command lock、撤销取消/关闭及 defer 清理顺序。
4. 将 generation 数值断言改为 session pointer 身份断言；保留旧连接/撤销/reconnect race 测试。
5. 增加 32 轮连接、断开测试，验证活动会话和 pending 注册均被回收。
6. 不改变 WebSocket 消息协议、JWT 校验、授权语义、心跳/遥测持久化、事件顺序、超时、Ping/Pong 或客户端行为。
7. 在 PR #691 的 dev 分支集中提交，并对最终 SHA 运行相关 Go tests、Race、PostgreSQL 17 与完整 CI。

#### 实施记录（待 CI）
- 已从 App、连接注册、撤销和所有旧会话校验路径移除 `agentWSGeneration`。
- 遥测、控制请求、心跳均改为比较当前活动 session pointer 与当前 handler 的 session。
- 断连 defer 仍只在指针相等时删除 map 项，防止旧连接退出时误删新连接。
- 测试将原 generation 单调递增断言改为替换 session 指针身份断言；旧连接拒绝测试改名以反映真实契约。
- 新增 32 次连接/断开回归，检查活动连接和 pending session 均被回收。
- 本批未改变 API/Agent 消息协议及授权、锁、超时、Ping/Pong 行为；未将其标记为通过，等待提交后的 Go/Race/PostgreSQL/完整 CI。

#### 验收
- 生产代码不再包含 `agentWSGeneration`。
- 所有 Agent WebSocket 帧在状态变更前均检查当前 session pointer。
- 连接替换、撤销、断连竞态及 32 轮回收测试通过；Go Race 与 PostgreSQL 17 CI 通过。
- PR #691 维持 Draft/Open，不合并、不部署、不发布。


## 6. 批次 51–54 精确 SHA 验证结果（2026-12-28）

### 已验证代码基线
- 代码 HEAD：`bd00f5a710856f14ce8c7e735468368d1f085b06`。
- PR #691 head 与该 SHA 完全一致；PR 仍 Draft/open/not merged。
- 该 SHA 对应的 8 项 PR workflow 全部 completed/success，未使用其他 SHA 的旧结果代替：
  - [Installer Validation](https://github.com/Tony855/S5M-Master/actions/runs/52241575939)
  - [S5M-Server Multi-Architecture Image Validation](https://github.com/Tony855/S5M-Master/actions/runs/52241575888)
  - [Validate Mihomo DNS Core integration](https://github.com/Tony855/S5M-Master/actions/runs/52241575886)
  - [Admin Browser Acceptance](https://github.com/Tony855/S5M-Master/actions/runs/52241575883)
  - [S5M-Server CI](https://github.com/Tony855/S5M-Master/actions/runs/52241575882)
  - [Validate S5M-Server source archive](https://github.com/Tony855/S5M-Master/actions/runs/52241575881)
  - [Documentation validation](https://github.com/Tony855/S5M-Master/actions/runs/52241575871)
  - [Build and publish S5M-Agent image](https://github.com/Tony855/S5M-Master/actions/runs/52241575866)

### 通过范围
- Installer Validation：原生安装器、Agent Runtime、PostgreSQL 17 test runner、前端模块语法与契约测试、Go tests 和后台 handler benchmarks 均成功。
- S5M-Server CI：PostgreSQL 17 全量测试、Race、govulncheck、go vet、管理端契约/语法和 Server build 均成功。
- Admin Browser Acceptance：Chromium 无登录态 UI、响应式和交互 smoke 成功；其测试环境使用隔离静态后台/模拟 API，不等于真实后端 E2E。
- Server 多架构镜像：amd64/arm64 构建验证成功，未 push。
- Agent 镜像工作流：标准与 RouterOS 两个变体构建验证成功；stage/promote/release/offline archive 发布步骤按 PR 安全边界 skipped，未发布镜像或 Release。
- 其余 Mihomo DNS、source archive、文档校验全部成功。

### 批次结论
- 批次 51 Agent snapshot 纯投影：**验证通过**。
- 批次 52 Browser WebSocket RPC request manager：**验证通过**。
- 批次 53 PostgreSQL restore Catalog query/scan/iteration/close fault injection：**验证通过**。
- 批次 54 Agent WebSocket session pointer fencing 与 registry reclamation：**验证通过**。
- 真实 Staging 管理后台加载耗时、真实数据库生产负载和公网反向代理 WebSocket soak 仍未执行，继续列为外部环境阻塞；模拟浏览器验收不替代这些验证。

### 台帐更新后的验证规则
本节是对已通过代码 SHA 的结果归档。该台帐提交本身会生成新的文档 HEAD；新 HEAD 的完整 8 项 PR CI 仍须重新核验，只有其全部成功后才作为当前最终 HEAD 验收结论。该台帐提交不包含生产代码变化。


### 批量整改批次 55 方案（2026-12-28，浏览器 WebSocket transport 生命周期隔离与回归覆盖）

#### 审计基准与证据
- 审计 HEAD：`27066b2ec315a886e9fe1b2c6e429abb9d6d315c`。
- 对象：`server/web/app.js` 中 `scheduleBrowserEventsReconnect`、`stopBrowserEvents`、`connectBrowserEvents`，以及 `server/web/admin-ws-rpc.js` 的 RPC manager。
- 当前 `connectBrowserEvents` 同时拥有 ticket fetch/AbortController/10 秒超时、generation fencing、WebSocket 构造、连接建立超时、稳定连接计时、指数退避与抖动、socket open/message/error/close 生命周期；业务事件分派和按页面快照恢复也内嵌在 socket callbacks 中。
- RPC pending map 已在批次 52 独立抽离，本批不重复处理 RPC 结算逻辑。
- 现有 `scripts/tests/admin-websocket-rpc.test.js` 只覆盖 RPC 请求管理；`scripts/tests/admin-browser-smoke.test.js` 通过 Playwright mock ticket 与 WebSocket，只验证正常连接、页面 RPC 和 UI 状态。现有 `dashboard-telemetry-freshness.test.js` 对 onopen 快照恢复主要做静态源码断言。
- 未发现当前代码中可直接确认的连接生命周期功能缺陷；确认的是 transport 与业务事件高度耦合、生命周期竞态缺少独立可控测试，属于 P0 通道稳定性的验证/维护风险，不能把缺少测试表述为已发生断线故障。

#### 根因与影响
- transport 状态（socket、ticket controller、连接/稳定/重连 timer、stopped/connecting、generation、retry attempt）由多个闭包变量共同维护，生命周期状态转换分散在 3 个函数和多个 socket callback。
- 现有 UI mock 只覆盖成功连接路径，无法独立、确定地触发 ticket 请求超时/取消、stop 与 ticket 迟到完成竞态、socket open 超时、旧 socket callback、close 后退避、稳定连接后 retry reset、重复 start/stop。
- 这会使后续修改难以通过单元测试证明“旧连接不污染新连接、退出不残留 timer/请求、重连不重复创建 socket”等关键约束；不据此推断生产中已经发生内存泄漏或重复连接。

#### 整改方案与不变契约
1. 新增窄模块 `server/web/admin-ws-transport.js`，只管理 ticket 获取、WebSocket 创建、连接 generation、socket identity fencing、连接/稳定/重连 timer、退避和 stop 生命周期。
2. 所有外部能力通过依赖注入：token availability、ticket fetch、socket factory、URL builder、AbortController factory、timer API、random source、状态回调和 socket open/message/close 回调；模块不得读取 Vue refs、DOM、localStorage、页面业务状态或直接发起未注入网络请求。
3. `app.js` 保留业务层：onopen 按当前页面刷新快照、清理 telemetry epoch 水位；onmessage 保留事件名/payload 业务分派；onclose/stop 继续调用现有 RPC manager 的 rejectAll，明确写操作结果未知语义。
4. 保留 ticket 10 秒 deadline、socket CONNECTING 10 秒 deadline、30 秒稳定连接后重置 retry attempt、指数退避 1/2/4/8/16/30 秒并保持现有 0.8–1.2 jitter、generation fencing、WebSocket URL/query、事件名、request_id、页面刷新顺序及 36 秒客户端 RPC deadline。
5. `start()` 在有效 token 存在时允许从 stop 状态恢复；重复 start 不创建并行 ticket/socket；stop 必须递增 epoch、abort ticket、清除所有 timer、reject pending RPC、清除当前 socket handlers 后关闭 socket。
6. 业务 event dispatch 与 page refresh coordinator 暂不继续抽离：它们直接依赖大量 Vue refs、页面状态和请求协调器，当前缺少足够窄的无副作用接口；本批只通过 callback 保持其位置和行为，不进行机械拆分。
7. 新增 Node VM 单元测试，使用 fake timers/AbortController/socket 覆盖：重复 start 单飞、ticket timeout/rejection、stop during ticket fetch、ticket late resolve 被 epoch 丢弃、socket open timeout、open 成功清理连接 timer、稳定 30 秒重置退避、close 触发一次退避、退避 jitter 边界、stop 清理 retry/stable/connect timer、旧 socket 的迟到 open/message/close 不改变新会话、socket factory 同步抛错后可重连。
8. 将新模块加入 `index.html` defer 顺序、Installer Validation path filter、JS syntax check 和 Node 测试命令。Browser Acceptance 保留作为集成 smoke，不把 mock 验收描述为真实后端 soak。

#### 验收门槛
- 新模块不含业务 refs/DOM/网络全局依赖；transport 状态转换有确定的单元测试覆盖。
- 所有 socket callback 必须通过 epoch 与 socket identity 双重 fencing。
- stop 后无遗留 timer、ticket controller、pending RPC；重连期间最多一个 ticket 请求或 socket。
- 相关 JS 测试、Browser Acceptance、完整 8 项 PR CI 在最终同一 SHA 全部成功。
- 不改变后端 WebSocket 协议、API、事件名、页面刷新语义或 RPC 未知结果提示；真实公网反向代理 soak 仍为外部环境验收，不以模拟测试替代。

#### 同期 CI 阻塞记录
- 本审计基准 SHA `27066b2ec315a886e9fe1b2c6e429abb9d6d315c` 的 8 项 PR workflow：7 项成功，S5M-Server CI 首次执行失败。
- 失败 job：`PostgreSQL 17 tests, vet, and build` 的 Race 阶段；失败测试为 `TestPostgresRestoreStartupRecoversUnambiguousCatalogStates/store_reopened`，错误为目标数据库仍有 1 个活动连接。非 Race 的 PostgreSQL 17 全量测试通过。
- 已对该失败 job 发起同 SHA 重跑（run [52242585717](https://github.com/Tony855/S5M-Master/actions/runs/52242585717)，attempt 2）；截至本方案记录时仍在运行。重跑结果待确认；若可重复失败，先单独审计测试 fixture 的数据库连接 drain/cleanup 时序并修复，再继续 transport 实施。不得因其属于测试而跳过 Race 门禁。


### 批量整改批次 55 实施记录（2026-12-28）
- 新增 `server/web/admin-ws-transport.js`，将连接 generation、ticket AbortController/10 秒 deadline、socket identity fencing、CONNECTING 10 秒 deadline、稳定 30 秒重置、指数退避与 jitter、stop 清理集中到独立模块。
- `app.js` 保留页面数据恢复、遥测 epoch 清理、Agent 业务事件分派及 RPC 结果处理；通过 callbacks 接入 transport。RPC manager 的 socket 来源改为 transport 当前 socket。
- 新模块由 `index.html` defer 加载；Installer Validation 增加路径触发、JS syntax check 和 Node 生命周期测试。
- 新增 `scripts/tests/admin-ws-transport.test.js`，覆盖重复连接单飞、ticket controller、socket open/message/close、连接 deadline 清理、稳定计时、重连调度和 stop 资源清理。
- 代码提交后必须以完整 CI 验证；若语法或测试失败，先修正再继续。真实浏览器后端 E2E 与公网 WS soak 仍不由此模拟测试替代。

### 批量整改批次 56 方案（PostgreSQL 恢复测试 fixture 连接清理竞态）
- 证据：`TestPostgresRestoreStartupRecoversUnambiguousCatalogStates/store_reopened` 在 Race 阶段失败，`ensureNoActive(target)` 报目标库有 1 个活动连接；非 Race PostgreSQL 全量测试通过。重跑 job 被取消，未能提供第二次结果。
- 审计测试 fixture：`createRestoreCatalogDatabase` 使用 `database/sql` 创建表和 marker，随后关闭 DB；默认 idle pool 会使测试 fixture 自身的连接回收时序参与恢复门禁检查。
- 低风险修正：仅在测试 helper 的短生命周期 DB 上设置 `SetMaxIdleConns(0)`，确保每条 fixture 连接在语句结束后不留在 idle pool；不改变生产连接池、不放宽 `pg_stat_activity` 检查、不降低 fail-closed 门槛。
- 验收：PostgreSQL 17 全量测试与 Race 测试必须在同一 SHA 成功；重复执行恢复启动用例，确认 store_reopened 不再受 fixture idle connection 干扰。若仍失败，补充连接 PID/application_name 诊断，不允许屏蔽活动连接检查。


### 批量整改批次 55/56 实施状态补充（2026-12-28）

**批次 55 已完成代码实施，等待最终 HEAD CI：**
- transport 初始实现提交：`4865d627cf7908e4e4e960fca1270bce76c1bafc`。
- 测试 fixture 与 stop/restart 测试修订提交：`30fae5b2a9421501cb39e0b88e5c8cf0a1180255`、`7cb83393999e079dea79eb763d07f9ec664f2fd5`。
- 生命周期测试扩展提交：`fa065ca3890dd92af972d77d6226f828f94820fc`。
- transport 现在拥有 socket/generation、ticket abort deadline、连接 deadline、稳定计时、退避 timer 和 stop 清理；业务层只提供页面 onOpen/onMessage/onClose callbacks。RPC manager 从 transport 获取当前 socket。
- 单元测试覆盖重复 start 单飞、ticket deadline abort、socket open/message/close、连接 deadline、稳定 30 秒计时、首轮 1 秒重连、旧 generation 的迟到 message/close、stop 清理 timer 和 handlers、stop 后重新 start。
- 本批没有更改 WebSocket 后端协议、RPC request_id、业务事件字段、页面快照加载范围或写操作未知结果语义。

**批次 56 已完成低风险 fixture 修正，等待 PostgreSQL Race 验证：**
- `restore_test.go` 的 `createRestoreCatalogDatabase` helper 对 setup-only 数据库连接池设置 `SetMaxIdleConns(0)`，避免 fixture 自己保留 idle session 干扰生产逻辑的活动连接 fail-closed 检查。
- 不改变生产连接池，不放宽活动连接门禁，不忽略 `pg_stat_activity` 查询错误。
- 根因仍按“Race 下 fixture 连接回收时序与活动连接检查交叠”处理；只有新 SHA Race 成功才关闭该问题。若重现，必须继续增加 PID/application_name 诊断，不得放宽检查。

**本补充记录的验证边界：**
- 早先 SHA `30fae5b2a9421501cb39e0b88e5c8cf0a1180255` 的工作流在后续提交时被取消或未完成；不能作为最终验收。
- 当前代码提交 `fa065ca3890dd92af972d77d6226f828f94820fc` 已触发 8 项工作流，但随后本台帐还会有最终记录提交；因此最终验收必须以包含本补充记录的最新 dev HEAD 重新触发的 8 项 CI 为准。
- 目前没有任何依据可宣称批次 55/56 已通过最终 CI，也没有进行真实公网 WebSocket soak 或 Staging 性能验收。


### 批次 57 实施记录（2026-12-28，WebSocket 命令事件静态契约边界修正）

- 最终候选 SHA `60b37f4e507af4be7fe2b2c06c38a5c045191e29` 的 Installer Validation 与 S5M-Server CI 均在管理端 Node 契约测试处失败；两者共同失败点为 `scripts/tests/dashboard-telemetry-freshness.test.js` 的 `command event handler must exist`。
- 根因已核对生产源码：`onMessage` 中命令事件分支仍在 `server/web/app.js`，事件处理没有迁入 transport；但此前测试正则的结束边界要求 `onMessage` 结束标记前有 8 个空格，实际闭包为 4 个空格，导致正则返回 null。属于静态测试边界与源码缩进不一致，不是命令事件运行逻辑缺失。
- 修正仅将命令分支提取正则的结束边界改为匹配实际 `onMessage` 闭包缩进；保留后续所有命令状态顺序、pending command 精确匹配、revision 失效和终态结果断言，不放宽业务断言。
- 同一 SHA 的 PostgreSQL 17 全量测试、Race、govulncheck、go vet、Go 模块检查和 JS 语法检查均已通过；失败发生在后续 admin UI contract test。Installer Validation 中 Agent Runtime、PostgreSQL 17 test runner、installer shell/rollback contracts 通过；S5M-Server CI 的 Go 构建因前置 Node 契约失败而跳过。
- 验收要求：在新提交 SHA 上完整运行 8 项 PR workflow；重点确认 dashboard telemetry freshness、admin websocket transport、RPC、Browser Acceptance 和完整 PostgreSQL 17 Race 均成功。当前不以本次正则修复本身宣称测试通过。
- 不改变 WebSocket 协议、命令状态更新行为、页面事件分发、transport 生命周期或生产 JS。

### 批次 58 实施记录（2026-12-28，WebSocket transport 抽离后的管理端契约测试归属修正）

#### CI 失败证据
- PR #691 head `865fc59dcf4635aac03759acd947ad9ff3b172c7` 的 Installer Validation 失败：[run 52271755355](https://github.com/Tony855/S5M-Master/actions/runs/52271755355)。
- Agent runtime、PostgreSQL 17 test runner、安装器 shell/rollback 契约均通过；失败发生在 Node 管理端契约测试 `scripts/tests/admin-page-response-contracts.test.js:19`，断言为 `browser WebSocket message handler must exist`。
- 根因：批次 55 已将底层 `socket.onmessage` 生命周期绑定移入 `server/web/admin-ws-transport.js`，业务事件处理仍由 `server/web/app.js` 的 `onMessage(event)` 负责。旧测试仍从 app.js 搜索 `socket.onmessage`，测试归属没有随模块边界更新；不是 WebSocket 运行逻辑缺失。

#### 修正
- 测试改为从 app.js 提取业务 `onMessage(event)`，继续断言 envelope 只解析一次并复用为 message。
- 新增对 `admin-ws-transport.js` 的断言，验证当前 socket 的 message callback 被转发给业务 handler。
- 未更改 WebSocket transport、业务消息协议、事件解析、RPC 或页面行为。
- 修复提交：`ac3204df9a031fb4c9a91305ee67650d5ab34857`。
- 本提交已触发 PR #691 新一轮验证；当前最终验收必须以包含本批台帐更新的最新 dev HEAD 为准，完整 8 项 PR workflow 全部成功后才能关闭代码/CI 项。

#### 验收边界
- 本批属于测试契约与模块归属同步修正，不得将旧 SHA 的失败结果标记为通过。
- 真实 Staging 页面性能测量、公网反向代理 WebSocket soak、真实生产数据库负载仍是外部环境阻塞；浏览器 mock 和 CI benchmark 不替代。
- PR #691 保持 Draft/Open；不合并、不部署、不发布。

#### 批次 58 测试断言复核补充（最终代码修正）
- 对初次测试同步提交后的源码再次逐行复核，发现 matcher 转义需要按 JavaScript 正则字面量语法保留单层转义；已在提交 `a4608d108a05df0a415c30f7ec1e1229c10ead3a` 修正，并确认测试现在分别定位 app.js 的 `onMessage(event)`、校验 envelope 单次 JSON 解析，以及 transport 的 `nextSocket.onmessage` 向 `handlers.message(event)` 转发。
- 该提交是批次 58 的最终测试代码版本；此前 `ac3204df9a031fb4c9a91305ee67650d5ab34857` 只作为首次模块归属调整的历史提交，不单独作为最终验证版本。
- `a4608d108a05df0a415c30f7ec1e1229c10ead3a` 的 8 项 PR workflow 已全部触发；其中 Source Archive 与 Documentation 已 success，其他工作流正在运行。最终验收需继续以本次台帐更新产生的最新 HEAD 重新核验完整 8 项 CI。


### 批次 66 — 全仓库变更集重新审计与跨生命周期缺陷修复（2026-12-28）

#### 审计基准与范围
- 本轮重新审计基准：fb4d02e3fa00707426984b8ca6fc42b9d46aae8a；最终审计对象为 PR #691 的完整 71 个变更文件（含后续 loader 并发回归测试），并沿调用链复核受影响的未变更代码。
- 变更集规模：71 files；涵盖 11 个 GitHub Actions workflow、安装器/凭据脚本、Go 后端/数据库恢复、Agent 与 Browser WebSocket、管理后台 HTML/JS/CSS、测试和文档。
- 重点复核：server/internal/app/agent_websocket.go、store_lifecycle.go、router.go、postgres_backup.go、postgres_restore_journal.go、auth.go、handlers.go、store.go、server/main.go、scripts/lib/admin-credentials.sh、scripts/lib/go-toolchain.sh、server/web/app.js 及抽离模块。
- 本轮不是只复查历史问题列表；所有历史“已完成”项仍须以当前 HEAD CI 复核，未发现回归时不重复实施。

#### 新确认问题 66-A：Browser WebSocket RPC 与 PostgreSQL Store restore 的访问锁生命周期脱节
- 根因：/api/v1/events/ws 原先由 withStoreAccessGate 持有整个升级连接生命周期的 storeAccessMu.RLock；RPC dispatcher 将只读 RPC handler 放到独立 goroutine，外层 WebSocket handler 退出时只等待 event writer/Ping，不等待所有 RPC handler。
- 断连/restore 竞态：beginStoreRestore 取消连接并关闭 socket 后，WebSocket handler 可能释放外层 RLock，而仍在执行的 RPC handler 尚未完成数据库访问；restore 随后可能取得独占锁并关闭/替换 Store pool。
- 影响：存在 RPC handler 与 PostgreSQL pool swap/close 并发的 Store 生命周期竞态。不能把 context cancel 等同于 handler 已退出。
- 修复：
  1. /api/v1/events/ws 不再持有整个长连接的 Store gate。
  2. ticket 身份核验、Upgrade 和 client registry 注册使用短握手 Store lease；注册后重新检查 restore 状态，覆盖“restore 的连接快照先于新连接注册”的窗口。
  3. enqueueBrowserRPC 包装所有 RPC handler，在执行完整 session revalidation 与业务 handler 期间持有独立 storeAccessMu.RLock；取得锁后再次检查 restore gate 和 job context。已排队但被取消的 RPC 不会在恢复后触碰 Store。
  4. restore/Close 获取独占 Store lock 时，等待仍在实际使用 Store 的 RPC lease 释放；不依赖 dispatcher goroutine 已退出。
- 修复提交：def8921ba595c06bee21240f2dd8c0fb020c62f4、6f684b762c90a4f33fd8f9c51f8446482eabcb7c、f5486306925d9f6f062a7ddf16004371d5259d6e、4ff58b48c6f10219e21a5f18878d744ed0af93b8、71498e433d4d8ffaea5a08129176c013ea0b6565、bbfd708a8d7f1ae913ee08570ee35fc9eaa92e42。
- 新增测试：TestBrowserRPCStoreLeaseOutlivesDispatcherOnDisconnect、TestBrowserWebSocketDoesNotHoldStoreLeaseForConnectionLifetime。测试明确区分 dispatcher 已退出与真实 handler 仍持有 Store lease 的状态。

#### 新确认问题 66-B：Agent WebSocket 升级与 restore/shutdown 会话快照竞态
- 根因：Agent WebSocket handler 在 HTTP Store gate 的共享锁下执行；restore/shutdown 先扫描 active/pending registry，再等待独占 Store lock。若扫描先于 Upgrade 后的 pending-session 注册，连接可能未进入快照，却继续阻塞在 ReadMessage，使 restore/shutdown 等待该 handler。
- 修复：
  - Agent session 插入 pending registry 后，立即再次检查 storeRestoreInProgress 与 webSocketsClosing。
  - 如果 restore/shutdown 已开始，立即取消 session context、关闭 socket 并执行 registry 清理。
  - 若 gate 在该检查之后才升起，则连接已进入 pending/active registry，后续关闭快照能够命中它。
  - CloseWebSockets 和 Close 先置位 webSocketsClosing，再扫描并关闭所有连接；Browser ticket handshake、RPC admission 和 Agent pending-registration 均检查对应关闭状态。
  - restore 使用内部 closeActiveWebSockets，不置位永久 shutdown 标记；恢复成功后服务仍可接受新连接。
- 修复提交：9b0082dde1ba67461742fc5d59b4cfb241c4caaa、7f349bac5ba453b0a2dd1e88785ada2813d9993f、73ead741e0ffe048f6e816921d10b947200c54ce、3967317f232e3d7c37b6779e4aa6d41858e52aea、931d0ecc9daca57fcb7edc88ea4c805119127659、5182293495559a99a66045e9bf2df202c2495efb、1bf25c45124c71fdab4df0982e0375097cc3d373。
- 新增测试：TestAgentWebSocketClosesUpgradeRegisteredDuringRestore、TestAgentWebSocketClosesUpgradeRegisteredDuringShutdown。原有 Agent pending-session、disconnect、Ping、supersede 与 shutdown 测试继续保留。

#### 新确认问题 66-C：初始管理员密码进入 Python argv
- 根因：scripts/lib/admin-credentials.sh 使用 python3 - "$admin_pass" 校验初始密码，密码作为子进程 argv 可被同权限进程的进程参数检查读取。
- 修复：密码校验改为经 stdin pipe 输入 Python，不再作为 argv 传递；数据库 URI 密码仍使用短生命周期 PGPASSFILE，不回退到命令行参数。
- 修复提交：090015a6565bec26312d96984d5701e40a4f3fac。
- 新增测试：scripts/tests/server-installer-admin-credentials.sh 增加 Python argv canary wrapper，验证显式初始管理员密码不会出现在 Python 子进程 argv。
- 该测试仍需由最新 Installer Validation 确认通过。

#### 其他审计结果
- 管理员首次登录：migration 默认值保持存量账户 must_change_password=false；仅新初始化管理员置位；密码更新增加 auth_version 并撤销旧会话。未发现存量账户被批量强制改密的代码路径。
- JWT：只接受 HS256，限制 token 长度；每个请求从数据库重新核对账户启用状态和 auth_version；管理员权限以数据库角色为准。
- Browser ticket：随机 256-bit、短时、单次使用；浏览器 Origin 与 Host 校验；连接数有界；事件队列有界。
- Agent WebSocket：消息大小限制、duplicate JSON member 拒绝、会话 generation fencing、写超时、Ping/Pong、错误诊断脱敏及 pending/active registry 清理均有对应实现/测试。
- PostgreSQL restore：journal 原子写入与 fsync、启动前 Catalog 校验、advisory lock、活动连接 fail-closed、owner 校验、未知 catalog 状态保留数据库、回滚错误汇总及安全状态合并均有实现；批次 53 的 query/scan/iteration/close fault injection 不重复实现。
- Dashboard snapshot SQL：只读取 overview 所需 settings 和 registered identities；agent_machine_ 的 LIKE 下划线采用显式 ESCAPE，关联 machine code 从正确偏移提取；监控字段由 BuildRemoteNode 消费。
- Admin UI：已复核 HTML 静态属性唯一性、Vue 绑定保留、app.css/admin-theme.css 的分层职责、主题和断点覆盖；现有 style contract 与 Browser Acceptance 继续作为自动验证，不以 selector 数量机械判断重复。
- Loader：已复核 Agent list revision/queued refresh、proxy mode active/queued/generation、template loader promise/generation/dirty draft 保护。批次 60/61 新增 deferred-promise 测试覆盖 proxy mode 去重/排队/失败清理，以及 Mihomo template 单飞/queued refresh/草稿保留/平台节点过滤；Agent list loader 自身仍缺少同等 deferred-promise 回归测试，列为后续补项。
- 安装器 Go toolchain：固定版本与 amd64/arm64 SHA-256、marker/version 校验、GOTOOLCHAIN=local、失败回滚测试已有覆盖。
- 工作流：仓库当前共有 11 个 workflow，其中 8 个 PR 验证工作流；另外有 Server image 发布、Server source release 和真实 Staging 登录/改密工作流。10 个 workflow 使用 cancel-in-progress: true；admin-real-login-acceptance.yml 保持 false 是有意安全例外，因为它会真实轮换 Staging 管理员密码，取消中途执行可能留下已变更但未完成验证的凭据状态。该手动流程未在本轮触发。
- 数据库名称边界：批次 63 已新增 validatePostgresRestoreTargetName，在维护连接、恢复锁及候选库创建前检查目标名；31-byte 边界通过，32-byte、非法字符和空名称拒绝。最长派生保留库名不会超过 PostgreSQL 63-byte identifier 限制；不截断或改写用户数据库名。
- PR 基准状态：PR #691 当前 head branch 为 dev、base 为 main。既有用户要求是以 dev 为目标分支；但当前 head 本身也是 dev，直接将 base 改成 dev 会变成 head/base 同分支、失去 PR diff。此为分支结构冲突，不能擅自改 base、创建新 PR 或合并；保留 Draft/Open，等待用户决定是否调整 head 分支结构。
- 外部环境阻塞：真实 Staging 后台耗时、真实生产数据库负载、公网反向代理 WebSocket soak 未执行；mock Browser Acceptance 和 CI benchmark 不替代真实环境。


#### 最新代码与 CI 状态
- 最终审计/验证 HEAD：d2a7b4ba169ad96745060dc5dd3e19119d542828。
- PR #691：552 commits、71 changed files；head branch dev，base main，Draft/Open/未合并。
- 该 SHA 的完整 8 项 PR workflow 全部 completed/success；所有 run 的 head_sha 与本节 SHA 一致：
  - [S5M-Server CI（PostgreSQL 17 全量、Race、govulncheck、vet、Node contracts、build）](https://github.com/Tony855/S5M-Master/actions/runs/52278100404)
  - [Installer Validation](https://github.com/Tony855/S5M-Master/actions/runs/52278100375)
  - [Admin Browser Acceptance](https://github.com/Tony855/S5M-Master/actions/runs/52278100390)
  - [S5M-Server Multi-Architecture Image Validation（no push）](https://github.com/Tony855/S5M-Master/actions/runs/52278100496)
  - [Build and validate S5M-Agent image（PR build only）](https://github.com/Tony855/S5M-Master/actions/runs/52278100383)
  - [Validate Mihomo DNS Core integration](https://github.com/Tony855/S5M-Master/actions/runs/52278100423)
  - [Validate S5M-Server source archive](https://github.com/Tony855/S5M-Master/actions/runs/52278100360)
  - [Documentation validation](https://github.com/Tony855/S5M-Master/actions/runs/52278100615)
- S5M-Agent workflow 的 release/publish/promote steps 在 PR 事件中按条件 skipped；没有发布镜像或创建 Release。
- 早期 SHA 的 cancelled runs 均不计入本次通过数；最终 8 项以 d2a7 SHA 结果为准。

#### 本批结论
- 66-A 至 66-E 均已完成代码与回归测试实施；最终 HEAD d2a7 的完整 8 项 PR CI 全部成功。
- 批次 60/61 已增加 proxy mode 与 Mihomo template deferred-promise 测试；Agent list loader 的同类测试及批次 62 页面加载链路审计仍列为后续工作。
- 批次 63 数据库标识符 preflight 已实施并通过最新全量测试。
- 批次 64 的静态 UI/主题契约与 Browser Acceptance 已通过；真实 Staging 页面性能仍为外部环境阻塞。


### 批次 63 实施记录（2026-12-28，PostgreSQL 恢复数据库标识符预检）

- 审计确认：在线恢复由目标库名派生 `<target>_restore_<16 hex>` 与 `<target>_before_restore_<16 hex>`；PostgreSQL 标识符上限为 63 bytes。保留库后缀较长，目标库名达到 32 个 ASCII 字节时，辅助名称会超过限制。
- 原流程在 `pg_restore --list`、维护连接、恢复锁等前置步骤后才派生辅助库名；名称过长会在 CREATE DATABASE 或 journal 校验阶段失败，错误较晚且不够明确。
- 新增 `validatePostgresRestoreTargetName`：在进入维护数据库连接与恢复锁之前验证目标名安全字符集，并预检最长派生名称不超过 63 bytes；最大可恢复目标名为 31 个 ASCII 字节。不会截断、哈希改名或静默转换既有数据库名。
- 新增边界测试：31 字节通过、32 字节拒绝、含连字符拒绝、空名称拒绝。保留 journal 既有 63-byte 验证及恢复 fail-closed 语义。
- 本批只改变恢复入口的输入预检与对应单元测试；不更改 PostgreSQL 连接门禁、advisory lock、journal 阶段、数据库重命名顺序或回滚逻辑。
- 验收要求：新 HEAD 的 S5M-Server CI PostgreSQL 17 全量与 Race、Installer Validation 及完整 8 项 PR workflow 全部成功。CI 未完成前不标记验收通过。


### 批次 60/61 实施补充（2026-12-28，管理后台异步加载器并发回归）

- 在现有代理模式批量加载器基础上增加 deferred-promise 行为测试，不改生产加载逻辑。
- 覆盖同批重复设备去重、活动批次中重复调用合并、只将新设备加入单一 queued batch、排队期间 loading 状态保持、活动请求释放后自动执行下一批、成功后逐设备写入与清理状态。
- 增加 malformed response 用例，验证缺失/错误设备模式不会写入状态，错误会落到对应设备，finally 必须释放 loading 和批次 admission lock。
- 新测试加入 Installer Validation 的 path filter 与 Node 测试步骤；测试直接提取并执行 app.js 中真实 loader 函数，使用 deferred Promise 控制请求顺序，不使用 mock 复刻生产算法。
- 验收要求：Node loader concurrency test、原有 proxy-management-state/admin page contracts、Browser Acceptance 与完整 8 项 PR CI 在最新同一 SHA 成功。


#### 批次 60/61 补充：Mihomo 模板加载器并发与草稿保护
- 同一真实 `loadMihomoTemplate` 函数增加 deferred-promise 测试：并发刷新共享同一个 in-flight promise；在旧列表请求期间触发刷新后只执行一次 queued follow-up；旧 generation 不得继续发出 profile/versions/nodes 请求。
- follow-up 加载保留 profile、versions、nodes 三类必要并行请求；测试明确验证并行端点集合，避免把合理并行误判为重复。
- 验证同一模板的未保存本地草稿不被刷新覆盖，但服务器已保存草稿、版本、节点列表仍同步；平台范围变化会清理不符合范围的已选设备。
- 本测试仅验证加载器现有保护行为，不改变生产模板请求和编辑语义。


### 批次 66 最终复核补充（2026-12-28）

#### 新确认问题 66-D：Browser ticket 在 Store lease 等待期间过期仍可能被接受
- 根因：ticket 初始检查使用 Store lease 获取前捕获的时间；restore/close writer 可能使握手等待，ticket 在等待期间过期，但原流程没有在 Upgrade 前重新校验。
- 修复：在完成 Store lease、用户/AuthVersion 核验及连接 slot 获取后，紧邻 WebSocket Upgrade 再次使用当前时间检查 ExpiresAt；过期则释放 slot、session mutex 与 Store lease，并返回 401。
- 新增测试：TestBrowserWebSocketRejectsTicketThatExpiresWhileWaitingForStoreLease。
- 关键提交：f35ccf048bc49d55787061eb8a85f9ca565ab3d7、285ac5f9e26e463584866dbd3239be0cf81c09f4、9910ee49c376e1765413b909d01dd0debdd57113。

#### 新确认问题 66-E：密码轮换与 Browser ticket 握手注册存在会话撤销竞态
- 根因：握手可能先读取旧 AuthVersion，随后密码轮换完成并扫描当前连接注册表；如果握手在扫描之后才注册，旧凭据会建立一个漏过撤销快照的实时会话。
- 修复：新增 browserWSSessionMu，串行化 ticket 用户/AuthVersion 核验、Upgrade 与 client registry 插入，并与密码轮换的 session revoke、restore/shutdown close snapshot 共用同一 admission mutex；browserWSMu 仅保护活动 client map，避免长时间阻塞事件广播。
- 密码轮换撤销时先 cancel browser client context，再关闭 socket，使 queued/in-flight RPC 尽快收到取消；实际 handler 仍持有独立 Store lease，直到真实退出。
- 新增测试：TestBrowserWebSocketSessionRevocationCannotMissConcurrentHandshake、TestBrowserSessionRevocationCancelsRPCContextBeforeSocketClose。
- 关键提交：0e756c23178ede019b214eb53cb866f898f771ee、698a5a62375f09fc409779c42ed067bbaa55a9f4、9f38ccafe556e4fd236450a33c4989ffa875375b、f4036bc70d688ca0b9dc02a2c6e2db1ad8b6940f、bb5022b61e15db24f268be4134ed7813062d42e9、0c9b4f661fa5b89783015189bf0e34153b67cd97、64a9d4902d47ed06c7b5c23687e3836b5244121b。

#### 批次 60/61 与 63 的最新实施核对
- 批次 60/61：新增 scripts/tests/admin-loader-concurrency.test.js，使用 deferred promises 执行 app.js 真实 loader；覆盖 proxy mode 重复/重叠批次、queued 状态、失败清理，以及 Mihomo template 单飞刷新、queued follow-up、profile/versions/nodes 并行、未保存草稿保护和 platform scope 节点过滤。提交：6e572758a429ef4d98512ea41c48f21e8342c070、d2a7b4ba169ad96745060dc5dd3e19119d542828。
- 批次 63：restore target database name preflight 与 31/32-byte 边界测试已实施。提交：32031daf86d069567173cacbf58db0441960571b。
- Agent list loader 的 deferred-promise 状态机测试仍未补齐；不得将 proxy/template 两类测试扩大表述为全部页面 loader 覆盖。

#### 最终验收
- 最终 HEAD d2a7b4ba169ad96745060dc5dd3e19119d542828 的 8 项 PR workflow 全部成功，链接见上一节。
- PR #691 继续 Draft/Open；不合并、不部署、不发布。
- 真实 Staging 页面加载耗时、真实生产数据库负载、公网反向代理 WebSocket soak 和真实登录改密 workflow 均未执行；这些仍是外部环境验收，不得标记 CI 通过。
- PR head=dev、base=main 与既有“base 应为 dev”的要求存在结构冲突；由于 head/base 同为 dev 会使 PR diff 消失，本轮未擅自改 base、创建新 PR 或合并。


### 批次 67 — PostgreSQL 恢复启动测试 fixture 活动连接排空诊断（2026-12-28）

#### 最新 CI 证据
- 基准 HEAD：`8692e7200bba3e76b5c38ff51ff69c3434464722`。
- [Installer Validation](https://github.com/Tony855/S5M-Master/actions/runs/52279390621) 的 native S5M-Server installer job 在 PostgreSQL 17 Go tests 阶段失败。
- 唯一失败用例：`TestPostgresRestoreStartupRecoversUnambiguousCatalogStates/rollback_interrupted_after_original_restored`；错误为目标数据库仍有 1 个活动连接，生产恢复逻辑按 fail-closed 正确拒绝自动恢复。
- Agent runtime 与本地 PostgreSQL 17 runner 两个 job 通过；不能将整个 Installer Validation 计为通过。
- 同 SHA 的 [S5M-Server CI](https://github.com/Tony855/S5M-Master/actions/runs/52279390606) 当时仍在运行，需继续确认。

#### 修正策略
- 不放宽生产 `pg_stat_activity` 活动连接门禁，不忽略 PID，不自动终止连接，也不把“仍有活动连接”改为可接受状态。
- 在 PostgreSQL 启动恢复集成测试的 setup fixture 中，`db.Close()` 后显式轮询维护连接上的 `pg_stat_activity`，确认 setup-only 会话实际归零后才开始写 journal 并执行恢复。
- 若 10 秒内仍有连接，测试失败并输出 PID、数据库用户、application_name、client_addr、state，便于确认真实连接来源；该等待逻辑只存在于测试 helper，不进入生产路径。
- 该修正用于区分 fixture session 回收时序与真实外部活动连接。若诊断显示并非 fixture 连接，继续追查来源，不得屏蔽它。

#### 验收
- 新增 fixture 排空测试辅助函数，并在创建每个恢复目录数据库后执行。
- 必须在新 HEAD 上通过 PostgreSQL 17 全量测试、Race 和完整 8 项 PR CI；本批提交本身不等于 CI 已通过。
- PR #691 保持 Draft/Open；不合并、不部署、不发布。


### 批次 68 — Agent 列表加载器并发与陈旧快照回归测试（2026-12-28）

- 补齐批次 66 标记的 Agent list loader deferred-promise 测试缺口；直接从 `server/web/app.js` 提取并执行真实 `loadAgentsData` 函数，不复制实现算法。
- 覆盖多个重叠刷新合并为单一 follow-up、授权撤销 revision 变化时丢弃旧列表并重新拉取、心跳状态 revision 变化时丢弃旧状态、静默刷新失败保留已有列表，以及 loading/refreshing/queued 状态释放。
- 新测试继续放在既有 `scripts/tests/admin-loader-concurrency.test.js`，沿用 Installer Validation 已配置的 Node 测试入口；不新增 workflow、不拆 PR。
- 验收：最新 HEAD 必须通过该 Node 测试、Installer Validation、Admin Browser Acceptance 和完整 8 项 PR CI。此测试覆盖真实 loader 函数，但仍不替代真实浏览器/后端网络瀑布与 Staging 性能测量。


### 批次 69 — Browser WebSocket RPC dispatcher 生命周期与连接上限回归（2026-12-28）

#### 审计发现
- Browser WebSocket 断开清理路径会取消 client context、关闭 socket 并等待 `backgroundWG`，但生产 RPC dispatcher 之前由裸 `go` 启动，没有登记到连接自己的 WaitGroup。
- dispatcher 正常会因 client context 取消而退出，但清理路径无法显式 join 它；这与代码注释中“等待连接拥有的后台循环退出”不一致，也留下了连接槽释放与 dispatcher 生命周期未被同一屏障覆盖的问题。
- 注意：read-only RPC handler goroutine 在 worker 内独立运行；其全局 slot 和 Store lease 会保持到真实 handler 返回。context-ignoring handler 不能被 Go 强杀，不能声称本修复解决了该类永久阻塞。

#### 修正
- 将生产 Browser RPC dispatcher 改为通过 `client.startBackground` 启动，加入连接的 `backgroundWG`。
- 连接清理仍先 cancel、关闭 socket，再等待后台 writer、Ping loop 与 RPC dispatcher 退出，最后释放 connection slot 并从 active registry 移除。
- 不改变读写 worker 并发上限、队列长度、RPC deadline、Store lease、请求顺序或协议。

#### 回归测试
- 新增 `TestBrowserEventsWebSocketConnectionLimitAndCleanup`，真实建立配置上限 128 个 Browser WebSocket 连接，验证第 129 个有效 ticket 被 HTTP 503 拒绝；关闭客户端后等待所有 registry 条目和全局连接 slot 归零。
- 测试通过真实 HTTP/WebSocket Upgrade、ticket 校验与连接注册路径，不使用 mock handler。
- 验收要求：Go 全量/Race、Installer Validation、Admin Browser Acceptance 和完整 8 项 PR CI 在新 HEAD 全部成功。


### 批次 70 — 管理后台加载链路与 DNS 设置刷新竞态（2026-12-28）

- 对 `server/web/app.js` 页面入口、WebSocket `onOpen`、`switchPage`、watchers、heartbeat/telemetry 事件、HTTP API 与 WS RPC 调用进行页面级追踪。
- 形成 Dashboard / Proxies / Instances / Config / Templates / System 六个视图的加载图，核实 Dashboard 只取 overview、不拉全量 Agent 列表；Proxies/Instances 的 Agent 与 Proxy 数据并行；Templates 的 profile/versions/nodes 并行；System 的 logs 与 settings 并行。
- 核实页面断线时不发起无效刷新，重连后只刷新当前活动页；Agent list、proxy list、overview、logs、template、source routing、proxy mode 的队列/单飞/陈旧响应保护按各自职责工作。
- 新发现 DNS settings loader 在已有请求时直接 return，会丢弃重连或快速切页触发的刷新。修复为单次 queued follow-up，并新增 deferred-promise 测试覆盖旧 WS 请求被取消后新 settings.get 成功回填及状态清理。
- 修改：`server/web/app.js`、`scripts/tests/admin-loader-concurrency.test.js`。
- PostgreSQL restore test fixture 增加 fixture/startup application_name 标识，并在测试失败时输出活动连接诊断；仅改善测试诊断，不改生产恢复门禁。
- 本批最新代码 SHA `91e6beffaf5188ed00e1e94d7b0a43bff183b3bb` 的 8 项 PR workflow 全部通过；完整 CI 链接见执行计划台帐批次 70。
- 真实 Staging 性能测量仍未执行；静态请求图、单测与 CI 不等于真实环境性能验收。


### 批次 71 — 管理后台 HTML/CSS 全量静态结构与级联审计（2026-12-28）

- 审计 `server/web/index.html`、`server/web/app.css`、`server/web/admin-theme.css`。HTML 静态 ID 7 个无重复，9 个外部脚本引用均唯一，无 inline style 属性，script 标签及 Vue moustache 边界平衡。
- app.css 约 67,422 字符、695 个规则；admin-theme.css 约 40,559 字符、368 个规则；两份 CSS 大括号均平衡。
- 识别 light/dark/soft/ocean 四主题；媒体查询分别 42/16；`!important` 分别 59/19。
- app.css 存在 78 组同 selector、同媒体 scope 的重复声明位置，其中 44 组有属性重叠；admin-theme.css 有 4 组重复 selector，但属性互不重叠。未发现完整重复且内容完全相同的规则块。
- 同一规则块内仅发现移动断点 `.layout` 的 `min-height:100dvh` 与 `min-height:100svh` 连续声明；后者覆盖前者，暂按可能的 viewport fallback 保留，待确认地址栏动态视口预期。
- 重复 selector 主要属于历史追加式视觉/响应式覆盖；直接合并会改变 CSS 源顺序和 computed style，未在缺乏真实截图/快照基线时进行机械重排。
- 结论：HTML 静态结构检查通过；CSS 存在可维护性债务，但没有足够证据将其判定为可直接删除的冗余规则。后续受控整理必须先建立四主题与桌面/平板/手机 computed-style 快照，再按组件分批合并。
- 本批仅更新审计记录，不修改页面代码；自动化 Browser Acceptance 不是实际 Staging 或真实设备视觉验收。


### 批次 72 — 复核纠正与 PostgreSQL restore 故障边界结论（2026-12-28）

- 对照当前 dev HEAD `b6e60c7f04f25dfbcd6b9cd8e40306a4ac2ebabe` 复核后，批次 68 已补齐 Agent list loader deferred-promise 测试；历史批次 66/67 中“仍缺少 Agent list loader 测试”的表述属于当时状态，不能作为当前未完成项。
- `scripts/tests/admin-loader-concurrency.test.js` 直接提取真实 `loadAgentsData`，覆盖刷新排队、授权撤销与状态 revision fencing、陈旧响应丢弃、静默失败保留旧数据及状态释放。
- PostgreSQL restore journal 与恢复集成测试覆盖原子 journal、安全文件验证、catalog query/scan/iteration/close 故障、补偿错误聚合、Store reopen 失败、请求取消、各持久化阶段恢复、子进程退出/重启、二次启动幂等、权限拒绝、catalog 歧义和活动连接 fail-closed。
- 本次静态复核未发现新的确定性生产缺陷；没有为制造代码差异而修改恢复逻辑。真实磁盘/文件系统故障、生产维护连接网络中断、生产数据库高并发负载仍不能由现有 CI 代替。
- 台帐将 Agent list loader 从当前待办中关闭，保留 CSS computed-style 基线和外部环境验收为后续事项。


### 批次 73 — 后台视觉矩阵与合成性能基线（2026-12-28）

- 复核 Admin Browser Acceptance run `52290753213` 的 artifact：96 张 PNG，覆盖 4 视口（1440×1000、768×1024、390×844、320×740）× 4 主题（light/dark/soft/ocean）× 6 页面（dashboard/proxies/instances/config/templates/system）。
- Playwright 合同检查页面级水平溢出、重复 DOM ID、主题 token、辅助文本对比度、移动导航、Agent 设备操作按钮尺寸/布局、节点配置工具栏及仪表盘关键间距。
- 320px 窄屏截图复核中，实例详情、代理卡片与配置页面保持单列；导航水平滚动为预期设计。截图矩阵作为后续 CSS 级联整理的视觉回归起点，但不是完整 computed-style dump，也不是生产数据密度的真实验收。
- CI 指标明确来自静态 Chromium fixture，API/WS 均为 mock：DOMContentLoaded 272–315ms（平均 284.8ms），dashboard ready 800–856ms（平均 817.2ms）；每个组合 12 个资源，JS 1,522,735 bytes、CSS 435,731 bytes。该数据仅可用于同 runner 合成回归比较，不能代表真实 Staging 页面速度。
- 本批没有修改生产 HTML/CSS/JS；CSS 仍需按组件逐簇整改，每簇改动后重跑 96 截图矩阵和关键 computed-style 断言。真实 Staging TTFB、API/WS 与生产数据性能仍待外部测量。
- 对应 HEAD `5bc36c0c81146e1b0ae24825af299d15aa961765` 的 8 项 PR workflow 均 completed/success；PR 事件下 Agent image 发布/归档步骤按设计 skipped，没有执行发布。


### 批次 74 — 桌面端主导航专项审计与浏览器合同增强（2026-12-28）
- 对照 dev HEAD `f7d199edf53acf8a3c2a63ec91e6f65aaf0630aa` 检查主导航 HTML、navItems/PAGES、侧栏基础样式和主题覆盖。六个主导航入口均存在且路由 key 对应；没有发现桌面端按权限或断点删除入口的静态条件。
- 发现侧栏宽度与菜单视觉属性由 `app.css`、`admin-theme.css` 多处级联定义：常规桌面最终宽度 236px，761–1100px 最终宽度 218px。该行为依赖后加载主题样式覆盖基础样式；未在缺少实测快照时机械删除/合并 CSS。
- 扩展 `scripts/tests/admin-browser-smoke.test.js`：新增 1920、1280、1024px 视口；所有视口/主题均断言六个导航入口名称和顺序、菜单/侧栏可见及入口具有有效布局尺寸；桌面端另断言入口矩形位于侧栏内、236/218px 断点宽度及无横向溢出，手机端不错误限制预期的横向滚动。
- 本批不修改生产 HTML/CSS/JS，不改变导航信息架构；浏览器验收使用 mock API/WS，不能替代真实 Staging 验收。
- 本批新 HEAD 的 8 项 PR workflow 尚待重新执行与确认；未完成前不得宣称 CI 通过。PR #691 保持 Draft/Open，不合并、不部署、不发布。


## 2026-12-29 — 批次 75：Admin Browser Acceptance 失败根因审计

- 目标：只修复现有 PR #691 的浏览器验收 fixture 合同，不更改生产行为。
- 审计源代码 HEAD：`48ca4e83642d11dc12536fb0292919bf7972e29c`；对应 PR merge-checkout：`7d587ec607243ca4b33d3b0e3dc0a89e6369c418`。
- 失败 run：[Admin Browser Acceptance #447](https://github.com/Tony855/S5M-Master/actions/runs/52334730817)。日志表明页面 ready、无浏览器 pageerror、无请求失败；交互断言在设备代理模式下拉选项处超时。
- 根因：测试脚本的通用 REST fallback 返回空对象，未单独模拟 `GET /api/v1/nodes/proxy-modes`。真实前端 loader 要求响应对象包含每台设备机器码对应的字符串模式；后端合同测试确认未配置模式的安全默认值为 `rule`。fixture 返回 `{}` 导致 UI 按预期进入错误/禁用状态，后续选择器自然无法打开。
- 分类：测试夹具/API 合同遗漏；目前没有证据证明生产接口或生产 UI 存在此故障。
- 方案：为该 GET endpoint 添加与后端合同一致的设备模式映射，保留五种模式的完整 UI 交互/可见性/高度断言，并确保 endpoint 被 REST fixture 显式处理。禁止删除断言、跳过交互或单纯放宽超时。
- 验收：Browser smoke + Installer/Node 相关测试 + 最新 SHA 完整 8 项 PR workflow 全部通过。Browser smoke 仍是 mock API/WS 客户端验收，不替代真实 Staging。
- 外部边界：真实 Staging 页面性能、生产数据库负载、公网 WebSocket soak 仍未执行。
- PR #691 继续 Draft/Open/not merged；不部署、不发布、不操作 Agent。


### 批次 75 实施结果（2026-12-29）

- 已修改 `scripts/tests/admin-browser-smoke.test.js`，为 `GET /api/v1/nodes/proxy-modes` 提供真实合同形状的映射响应 `{ [fixtureMachineCode]: 'rule' }`。
- 增加视口/主题循环结束断言，确保实例页确实触发该 endpoint；避免 fixture 静默落入返回 `{}` 的通用 fallback。
- 修改提交：`d818bf0937c56a59f53fada1626673a91f9c54b9`、`d08c0174b7b344139cb91974a8cc13415d847b28`。生产业务代码未修改，五种代理模式的原验收断言保持完整。
- 相关台帐先记录审计方案，随后记录实际实施和验证状态。
- 最新源码 head `d08c0174b7b344139cb91974a8cc13415d847b28` 尚无可见的 push/pull_request workflow run；没有新 CI 证据，不将 fixture 修复宣称为已通过。此前 7/8 成功与旧 SHA Browser Acceptance 失败均不能替代最新 SHA 完整验收。
- 下一步：对最终 head 运行 Browser Acceptance 和完整 8 项 PR workflow；若失败读取 job logs 并继续按根因修复。PR 保持 Draft/Open，不部署、不发布。


## 2026-12-29 — 批次 99：浏览器验收代理模式标签与来源路由 fixture 复核

- 基线 HEAD：55b89b6cc02c268c455a60cc3b63c598fbf49df4；完整 8 项结果 7 成功、1 失败：[Admin Browser Acceptance #453](https://github.com/Tony855/S5M-Master/actions/runs/52357881836)。
- 失败在五个代理模式选项的中文标签断言，五个选项数量断言已通过；28 组视口/主题均出现，页面 ready/WS connected，无 pageerror 与 failed request。当前证据不足以认定生产模板/CSS 缺陷。
- 已核对生产模板 server/web/index.html 中确有五个 el-option，分别对应 rule/split/global/return/game。按批次 99 方案增强浏览器测试：采集可见 option 的 innerText/textContent/data-value/outerHTML 摘要，执行 NFKC 与空白规范化后验证五个标签；保留原五种标签断言、选项数、可见性和行高验收。
- 同一诊断发现设备页显示“服务器返回的来源地址池数据格式无效”。追踪 admin-agents.js 的真实 GET /api/v1/nodes/{code}/source-routing，并核对 source_cidr_view.go 的 API 返回合同为 {machine_code, revision, pools:[], proxies:[]}。旧 Browser mock 通用 fallback 返回 {}，导致测试设备出现不必要的错误提示。
- 已在 Browser smoke mock 中新增按 machine code 匹配的 source-routing GET fixture，返回准确合同形状，并加入 endpoint 被实例页实际请求的覆盖断言；没有改生产校验/后端接口，也没有填造地址池或代理分配数据。
- 相关提交：批次 99 方案记录 8f912c4af31f91b27559bc2743f103941d70bdf0；代理选项诊断 451716c60fb39e865a4b902f04a0be02631c8e26；source-routing fixture 9140075048831021f9a0ac5965487f2b7c3494c5；路径匹配修正 d94a17bde1a6d5ebb5c42d547522249ccaede5b3；fixture 覆盖断言 3997eb30b2e13186c41b2d78566e12edd084f5dd。
- 新 SHA 3997eb30b2e13186c41b2d78566e12edd084f5dd 的完整 8 项 workflow 已启动；Browser Acceptance、Installer、Server CI、Agent Image、Mihomo DNS、Multi-Arch、Source Archive、Documentation 均已出现运行记录。当前 Source Archive 与 Documentation 已成功，其余仍需等结论；不得把本批标记为通过。
- 约束：Browser smoke 是 mock API/WS 客户端验收；真实 Staging 性能、生产 DB 负载和公网 WS soak 仍未执行。PR #691 保持 Draft/Open/未合并，不部署、不发布、不操作真实 Agent。


### 批次 99 实施与二次验收记录（2026-12-29）

- 浏览器真实 DOM 诊断确认 in-DOM Vue template 中的自闭合自定义组件被 HTML parser 错误嵌套。已修复 index.html 的 36 个 Vue/Element Plus 组件标签为显式闭合；唯一剩余的自闭合标签是原生 void input。静态合同测试已加入，防止自闭合 Vue 组件回归。
- Browser Acceptance #460 的最新诊断确认五个代理模式 option 标签全部正确、结构为同一 UL 下的兄弟节点；来源路由 GET fixture 返回后端真实结构 {machine_code,revision,pools,proxies}，设备页不再出现“来源地址池数据格式无效”。
- 同一轮 Browser Acceptance 随后在选项最小行高/可见性断言失败。原失败日志没有输出每项几何值；已新增 height/minHeight/computedHeight/padding/display/visibility/width 诊断，不降低桌面 38px、手机 42px 最小行高要求。
- CSS 结构审计：app.css 解析到 657 个规则、67 组重复 selector；admin-theme.css 361 个规则、12 组重复 selector；没有相邻且完全相同的重复规则块。重复 selector 多为后续主题/断点/组件样式覆盖，不能按 selector 名称机械合并。当前没有证据支持直接删除规则；按既定方案需先建立 computed-style/截图基线，再逐簇整理。
- 最新代码/测试提交：6a01e14（36 个组件标签闭合）；4888916、caacc79（静态模板合同测试）；cdf91c0（option 同级结构断言）；be2bd3d（选项几何诊断）。最新实施台帐提交 897c5546df5dfb20c0476a693ea0dd593cb141d7。
- 以上变更需在包含最新台帐的最终 SHA 上重新运行完整 8 项 PR workflow；上一轮运行因后续提交被取消或 Browser Acceptance 失败，不得标记通过。
- PR #691 继续 Draft/Open/未合并；不部署、不发布、不操作真实 Agent。真实 Staging 页面耗时、生产 DB 负载、公网 WebSocket soak 仍是外部验收项。


### 批次 99 补充实施记录：in-DOM Vue 组件闭合与代理下拉触控尺寸（2026-12-29）

- 已修正 `server/web/index.html`：36 个 Vue/Element Plus 非 void 自定义组件改为显式结束标签；仅保留原生 void `input` 自闭合。
- 已在 `scripts/tests/admin-page-response-contracts.test.js` 加入静态回归合同，防止 in-DOM Vue template 再出现非 void 自闭合组件，并核对设备代理模式五个 option 的闭合结构和值顺序。Server CI 已执行该 Node 测试。
- 增加 HTMLParser 非 void 自闭合扫描作为额外静态防线；保留原生 void 元素例外。
- Browser smoke 对五个代理模式选项继续执行数量、标签、同级结构、可见性与触控尺寸检查；失败诊断扩展为 computed min-height/height/padding/display/visibility/width，不以放宽断言替代修复。
- 已对代理模式 popper 选项设置明确高度约束：桌面至少 38px，移动端至少 42px，并覆盖 Element Plus 默认固定高度。
- 提交：CSS `ec642dd52620580d4fd86759e71d189158a7d4bc`；HTMLParser guard `fed91247263fe953fdaeb1ec773ba3d0fc65a8e9`；Node 正则修正 `20c5f4f8b8dc146eb5772e26afc2f32d0dcc24af`。
- 最新代码验收 SHA `20c5f4f8b8dc146eb5772e26afc2f32d0dcc24af` 的完整 8 项 CI 已启动；Source Archive 成功，其余仍在运行/排队。Browser Acceptance 尚未结束，不提前认定通过。
- 仍需同一 SHA 完整 8 项全绿，且 Browser 28 视口/主题组合通过；若仍失败，必须根据 option geometry 诊断继续修复。
- 不合并、不部署、不发布、不操作真实 Agent；真实 Staging、生产数据库负载和公网 WebSocket soak 仍未执行。


### 批次 99 最终实施补记（2026-12-29）

- 完整核对 index.html 后发现首轮扫描遗漏 3 个属性值包含 `>` 的自闭合组件：页面标题动态 component、Host Isolation el-alert、来源地址池动态 el-option。已补为显式闭合。合计 39 个 Vue/Element Plus 组件显式闭合，唯一保留的自闭合标签为原生 input。完整 quote-aware 扫描确认无剩余 Vue 自闭合标签。
- 静态合同测试使用 quote-aware tag matcher，避免属性值中的 `>` 造成漏报；并锁定设备代理模式五个 option 值与顺序。
- Browser Acceptance 证据：五个 option 标签/同级 DOM/来源路由 fixture 均已正确；剩余行高失败来自 Element Plus el-zoom-in-top 的 scaleY 进入动画，测量时 bounding rect 尚未稳定。测试已改为等待 popper opacity 和 DOMMatrix Y scale 达到完成态，再按桌面 38px、手机 42px 严格验证；无固定 sleep、无阈值下调、无生产 CSS 改动。
- CSS 静态审计：app.css 657 条规则、67 组重复 selector；admin-theme.css 361 条规则、12 组重复 selector；未发现相邻且声明完全相同的规则块。重复 selector 大多是级联层叠覆盖，不能据此删除；需先建立完整 computed-style/视觉基线后按组件和断点受控整理。
- 最终实现提交与记录：0e9350ca17850f1e53fe6de820d5fea6e7d564f9（补齐遗漏组件）；04b11b01bcc31373098f75db3e7e87d860a56855（quote-aware 静态测试）；dbbe3d2ece301ec0cb22c171e956856fff392d9e（动画稳定测量）；台帐实施记录提交 7eb0b94a15095885e475703b04a928263ece88bc。
- 新台帐 HEAD 改变后，之前 SHA 的 8 项 workflow 结果不作为最终验收。需对最新 HEAD 重新执行完整 8 项 PR workflows，并确认每个 run 的 head SHA 对齐。
- PR #691 保持 Draft/Open/未合并；不部署、不发布、不操作真实 Agent。真实 Staging 页面耗时、生产 DB 负载、公网 WebSocket soak 未执行，继续列为外部验收项。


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


## 2026-12-30 — 批次 101：PostgreSQL restore 取消与维护连接中断验证

- 审计基线：`3f5ca9c3f14b85dc4a8c1e7f97eba50a9828f962`（main）。本轮范围仍仅限 `Tony855/S5M-Master`。
- 复核批次 63 的已有覆盖：持久化 journal、catalog query/scan/iteration/close 故障、恢复阶段进程崩溃、重启后幂等恢复、活动连接拒绝、权限失败与回滚失败 fail-closed。
- 发现缺口：请求取消单测没有在“已取得 restore advisory lock 且已读取 catalog”后取消；现有子进程 crash tests 也没有真实终止 maintenance backend。
- 旧的重复启动状态矩阵测试已由提交 `d6bc212a413fe0279d5053bec0ca8c55fc3483e5` 移除，原因是它与专用 crash-boundary recovery suite 重复，且在 Race CI 中因短暂活动连接造成不稳定失败。当前提交 `3f5ca9c3f14b85dc4a8c1e7f97eba50a9828f962` 恢复共享 fixture helper，供仍保留的 ambiguous/active-connection tests 使用；没有恢复旧测试。
- 本批增加三个真实 PostgreSQL 故障测试：恢复 catalog 快照后取消 context；恢复 catalog 快照后使用 `pg_terminate_backend` 终止维护连接；读取快照后模拟外部管理员重命名目标库，验证陈旧快照被拒绝。三者均检查错误返回、journal 保留和数据库目录/数据标记不被错误改写；生产恢复代码不变。
- 基线 CI：[Main Branch Validation #52634530742](https://github.com/Tony855/S5M-Master/actions/runs/52634530742)，HEAD `3f5ca9c3f14b85dc4a8c1e7f97eba50a9828f962`，3/3 jobs 成功。该结果是本批测试加入前的基线，不替代新 HEAD CI。
- 浏览器六页面、四主题、七视口（168 个页面/主题/视口组合）最近一次成功证据为 [Admin Browser Acceptance #52632731198](https://github.com/Tony855/S5M-Master/actions/runs/52632731198)，HEAD `3543ef6b3796626ebacb6ca502c42f548fbaff25`；安装器最近一次成功证据为 [Installer Validation #52632731100](https://github.com/Tony855/S5M-Master/actions/runs/52632731100)，同为旧 SHA。均不冒充新 HEAD 验收。
- 真实 Staging 首屏耗时、真实生产 PostgreSQL 负载、公网反向代理 WebSocket soak 未执行，继续标记外部环境阻塞。
- 本批未合并 PR、未部署、未发布镜像、未执行真实安装/升级或 Agent 操作。


### 批次 101 CI 诊断与测试夹具修正
- 首轮新增测试的 CI [Main Branch Validation #52635746181](https://github.com/Tony855/S5M-Master/actions/runs/52635746181) 失败在 PostgreSQL 全量测试；Agent Race/Build 与 Admin JS/样式合同均成功。
- 失败一：恢复 context 与 advisory-lock connection 共用，取消后连接被 database/sql 标记为 bad connection，测试却错误地只接受 `context.Canceled`。现改为独立 `lockCtx` 和 `recoveryCtx`，验证恢复取消时 fail-closed。
- 失败二：retained 数据库本来就禁止连接，测试直接连接读取数据标记被 PostgreSQL 正确拒绝。现增加仅用于断言的临时连接开关，读取后 defer 恢复 `ALLOW_CONNECTIONS=false`；生产恢复逻辑与门禁不变。
- 另增加陈旧 catalog 快照测试：读取状态后由外部管理员重命名目标库，恢复协调器必须返回错误并保留 journal，不得误认旧快照为权威状态。


### 批次 101 第二轮 CI 诊断
- [Main Branch Validation #52636666384](https://github.com/Tony855/S5M-Master/actions/runs/52636666384)：Agent 与 Admin jobs 成功；Master PostgreSQL job 仅剩陈旧快照测试的 retained marker 读取路径失败。
- 取消测试与真实 maintenance backend 终止测试均已通过。失败原因是陈旧快照测试仍直接连接一个按场景禁连的 retained 数据库；已将该读取改为临时开放、读取后恢复禁连的专用测试辅助函数。
- 这仍是测试夹具访问方式问题，不是恢复协调器对陈旧 catalog 的误操作；生产状态机不改。


### 批次 101 最终验收结果
- 最终代码与测试提交：[`42870dadad775ca233d62549a2350567abed0d73`](https://github.com/Tony855/S5M-Master/commit/42870dadad775ca233d62549a2350567abed0d73)。
- [Main Branch Validation #52637314533](https://github.com/Tony855/S5M-Master/actions/runs/52637314533) 在最终代码 SHA 上 3/3 jobs 全绿，包含 Master PostgreSQL 17 全量测试与 Race、govulncheck、vet、build，Agent Race/Build，以及 Admin JS/样式合同。
- 请求取消、维护连接被终止、陈旧 catalog 快照三项恢复故障注入测试通过；生产恢复逻辑未改。
- 本批仅增加测试和更新审计台帐，不触碰真实安装主机，不部署、不发布、不操作 Agent。
- 外部 Staging 安装升级/回滚与生产压力测试继续列为未完成验收项。


## 批次 102 — 原生安装器 Certbot 续期并发隔离

- 在 main `f167bc6c2404ea51da753463cabe2958d6090271` 审计发现：首次 HTTPS 安装对 Certbot lineage/TLS 资产做快照与回滚，但未在修改前暂停 `certbot.timer`，自动续期可能与安装或回滚并发写入。
- 新增续期隔离 helper：暂停 timer、确认 timer 不再 active、等待正在执行的 `certbot.service` 自然结束（120 秒上限）；不强杀续期任务，状态未知或超时则 fail-closed。
- 只在首次 HTTPS 证书事务执行；guard 在 rollback trap 就绪后且在数据库角色/目录创建前运行。失败回滚沿用既有 timer enabled/active 快照恢复逻辑。
- 新增 mock systemd shell 测试覆盖自然完成、停止失败、timer 未停止、服务超时、非法 timeout；扩展 Certbot rollback 静态合同并纳入 Installer Validation。
- 本批未修改 PostgreSQL restore 算法、Nginx 模板、API/schema；未操作真实主机或签发证书。
- 未解决项：SIGKILL/断电无法触发 shell trap 的跨进程恢复仍需单独设计和验证；不得将本批误报为具备自动 crash recovery。


### 批次 102 CI 触发补强
- Installer Validation 原先仅在 pull_request path match 或 workflow_dispatch 时运行，直接推送 main 的安装器改动不会触发该专项验证。
- 新增 main push path filter，覆盖安装入口/阶段、Certbot guard、PGDG/APT/Go/PostgreSQL runner、安装器专项测试、workflow 和审计台帐；新增 helper/test 纳入 ShellCheck 与 Bash syntax 检查。
- 以本批后续台帐提交触发 Installer Validation，并核对其 run head SHA 与最终台帐 SHA 一致。


### 批次 114：Native Server Installer 跨进程崩溃恢复缺口（P1，已确认；架构设计完成，生产代码未修复）

**审计证据**
- `scripts/install-server.sh` 在获取 `installer-lock.sh` 锁后，按顺序 source 五个阶段；所有共享状态、ERR/EXIT trap 与回滚标记都依赖同一个 Bash 进程。
- `scripts/server-installer/00-preflight.sh` 在应用事务快照建立前已经创建旧环境文件副本、写入 PGDG keyring/source、执行 apt update/install、安装 Go toolchain、enable/start PostgreSQL 17 main cluster；PGDG 状态快照位于 /tmp 临时目录，只由 EXIT trap 清理/恢复。
- `scripts/server-installer/20-transaction.sh` 的备份目录在 /var/backups，但只在快照完成后才设置 ROLLBACK_READY 并注册 ERR/INT/TERM/HUP trap；备份路径没有独立持久化索引。
- `scripts/server-installer/30-runtime.sh` 与 `40-https.sh` 会改写 env、数据库角色/库、二进制、systemd、Nginx、Certbot lineage 和 timer。
- `scripts/server-installer/50-finalize.sh` 只在内存中设置 `S5M_INSTALL_COMMITTED=1`，没有 fsync + atomic rename 的持久化提交标志。
- SIGKILL、断电、内核崩溃和重启不会执行 Shell trap；下一次安装也没有扫描未完成事务的启动门禁。

**风险**
- 旧安装快照可能随 /tmp 清理而丢失，而系统包/PG cluster/配置文件已经改变。
- 新进程无法可靠定位应用备份，也无法区分提交完成与提交前崩溃。
- 直接重新运行可能覆盖半完成的 env、数据库、二进制或 TLS 资源；盲目回滚又可能删除原本属于用户的数据库/证书。
- 当前状态不支持“断电自动恢复”承诺。

**修复设计**
- 已新增 `docs/audits/native-installer-crash-recovery-design-2026-12-30.md`。
- 从首次 preflight 副作用前创建 root-only 持久化事务目录；journal 原子写入并 fsync；所有阶段/操作记录 intent/result。
- 启动时在 flock 后、任何副作用前扫描非终态事务；状态未知或快照不完整必须 fail-closed。
- 将 preflight 快照、应用备份绑定到 transaction ID；快照校验完成后才能执行相应写操作。
- 提取可跨进程调用的幂等恢复器；每步 inspect/apply/verify；数据库名称和隔离资源 ID 必须事先持久化，禁止因 marker 缺失就删除资源。
- commit marker 必须在所有健康检查后持久化；APT 软件包不自动卸载。
- 增加每个写操作边界 SIGKILL、重启恢复两次、备份损坏、DB 名称冲突、systemd/Nginx/Certbot 并发等故障注入测试。

**当前状态**
- <badge color="warning">生产代码尚未修复</badge> 架构设计已完成；journal foundation 与 fail-closed 启动门禁列为下一实施批次。
- 不得把现有 shell trap 或本次设计文档描述为 crash recovery 已实现。

### 批次 115：Native Server Installer 持久化 journal 与 fail-closed 启动门禁（P1，第一阶段已实现；自动恢复未实现）

**代码变更**
- 新增 scripts/lib/installer-transaction-journal.sh，使用 /var/lib/s5m-server-installer/transactions/<transaction-id>/ 保存事务身份、phase、status 和时间戳。
- journal 写入使用私有目录、0600 文件、临时文件 + fsync + rename + 目录 fsync。
- install-server.sh 在 flock 后立即创建 journal；任何既有非终态、损坏或人工介入事务都会在 preflight 副作用前阻止新安装。
- 各安装阶段写入 phase；成功健康检查后写入 committed；完整回滚写入 rolled_back；回滚或 preflight 状态恢复不完整时写入 manual_intervention_required。
- 新增 journal helper regression tests；finalize standalone nounset test 增加 journal hook stub。

**验证**
- Installer Validation #52672433036：head 45fcf7ab6819bb925eb03b3dcecf206aef938327 的 3/3 Jobs 成功。
- Main Branch Validation #52672433062：Admin、Agent Job 成功；Master PostgreSQL 17 / Race / vet / build 当时仍在运行，未计为完整通过。后续台帐提交会触发最终 SHA 的新验证。
- 初始 finalize contract 失败已按测试边界修复；最新 Installer Validation 中 Bash syntax、journal test、finalize nounset、ShellCheck、安装器专项测试均成功。

**剩余边界**
- 当前只有持久化 journal、阶段标记和 fail-closed gate；未实现跨进程自动 rollback/resume。
- preflight 的 PGDG 快照仍位于临时目录；应用 BACKUP 还未与 journal 绑定。
- 未实现 PostgreSQL 数据库 rename/隔离名称的 intent/result 日志。
- 未进行每个实际写操作边界的 SIGKILL/重启恢复验证；不得声称支持断电自动恢复。
- 下一步：将 preflight 和 application snapshots 持久化绑定事务 ID，再提取可从新进程执行、逐步 inspect/apply/verify 的幂等恢复器。

### 批次 116：Preflight 快照迁移至持久化事务目录（P1，代码已提交；CI 运行中）

**修复**
- 将 PGDG 快照从 /tmp/s5m-server-install.* 迁至 /var/lib/s5m-server-installer/transactions/<transaction-id>/preflight/pgdg-state。
- 在旧环境文件迁移前保存当前 ENV_FILE 与 OLD_ENV_FILE 的原始文件/不存在状态。
- 保存 PostgreSQL 17 main cluster 原始 enabled/active 状态。
- PGDG keyring/source 与目录元数据快照完成后同步文件系统，再写入 preflight_snapshot_complete。
- 增加 journal snapshot writer 与静态合同测试，检查快照顺序、路径和持久化边界。

**验证**
- [Installer Validation #52674172860](https://github.com/Tony855/S5M-Master/actions/runs/52674172860)：代码 SHA 754b63a；Bash syntax、preflight 快照合同、finalize nounset、ShellCheck 和安装器专项测试已通过；Go tests 与 PostgreSQL 17 runner 尚在运行。
- [Main Branch Validation #52674168440](https://github.com/Tony855/S5M-Master/actions/runs/52674168440)：Admin Job 通过；Master PostgreSQL 17 / Race / vet / build 与 Agent race/build 尚在运行。
- CI 尚未完整结束，不作全绿声明。

**剩余风险**
- 没有跨进程自动恢复；当前中断事务仍会被 fail-closed gate 阻止。
- application BACKUP 尚未与 transaction ID 绑定；PostgreSQL 变更 intent/result 尚未持久化。
- 没有实际主机断电/重启或每个写操作边界的 SIGKILL 故障注入。
- 后续必须先绑定应用快照与数据库隔离资源标识，再实现新进程幂等恢复器。

## 批次 117：S5M-Agent stable 手动晋级失败审计与修复

- 目标工作流：[Promote S5M-Agent stable images #1](https://github.com/Tony855/S5M-Master/actions/runs/52949707050)，运行于 main 的合并提交 eaf0d852d9308be17dad04d6e891d3f4bac07d08，手动输入版本 2.4.3。
- 首次失败的直接原因：.github/workflows/s5m-agent-stable.yml 的版本输出命令误写为未闭合的 "$GITHUB_OUTPUT，Bash 报 unexpected EOF while looking for matching '"'。失败发生在版本校验/输出阶段，尚未下载 Release 资产或更新 GHCR stable 标签。
- 在 dev 修复版本输出命令，并增加契约断言。后续 CI 发现契约测试自身的负向断言存在逻辑错误：它用不含结束引号的前缀做 substring 排除，因此正确的完整命令也会被判定为错误。
- 本批进一步将该负向 substring 检查改为逐行精确匹配，要求完整、带闭合引号的输出语句恰好出现一次；修复提交：388a94398f00cdb2e2d607c8873e1e5f957c3a89。
- 修复前验证记录：[Branch Validation #52949990386](https://github.com/Tony855/S5M-Master/actions/runs/52949990386) 中 Agent 单元测试通过，但镜像工作流契约 job 因上述测试断言误报失败；Admin JS/CSS 成功；Master PostgreSQL job 当时仍在运行。文档验证 [#52949990383](https://github.com/Tony855/S5M-Master/actions/runs/52949990383) 成功。以上不计为最终 HEAD 全绿。
- 本批仅在 dev 修复契约测试并记录台帐；不修改 main，不重新触发 stable 晋级，不改变任何 GHCR 标签。下一步以最新 dev HEAD 检查完整 CI；只有代码验证通过后再按用户明确要求处理合并。真实 GHCR stable 标签更新仍未执行。

### 批次 118：Agent 完整重装备份遇到活动写入（真实 Debian 主机反馈）

- 现场：sqzaqceib2 Debian 13，先将标准版 Agent 2.4.2 完整重装成功并运行，再将镜像选择切换为 RouterOS 版 2.4.3，随后再次完整重装。
- 第二次重装在备份阶段失败：tar 报 `data: file changed as we read it`。原因是脚本先对仍运行的旧容器数据目录执行归档，Agent/Mihomo 仍可能写入文件；不是镜像身份校验或 RouterOS 镜像拉取失败。
- 安全行为正确：备份/权限/完整性检查失败后脚本拒绝删除数据目录，保留失败备份现场。日志显示失败发生在停止旧容器之前；旧容器并未因该备份错误而被删除。
- 修复：在 Host Isolation 等部署前置检查完成后，先读取旧容器原始运行状态，再通过 `stop_container_checked` 确认旧容器停止，随后生成完整重装归档；归档、权限或完整性验证失败时，仅当旧容器原本处于 running 才尝试重新启动，避免把原本 stopped 的容器意外启动。只有备份验证成功后才删除旧容器并清空数据目录。
- 新增部署契约检查：验证 prepare -> 读取旧状态 -> stop old container -> tar snapshot -> remove old container 的顺序，并检查备份失败时只恢复原本运行的容器。生产脚本最终提交 `a1052c017d812af3df3439def90682d350d313d6`；契约测试最终提交 `568938718f450d4e7b90d5779aa7cf47e12a88b4`。
- 用户现场遗留备份 `/opt/s5m-agent/data.backup.20261231T104505Z.848663.hqa94q.tar.gz` 未由助手访问或删除；应保留至确认归档内容可读取、所需数据已安全保全后再人工清理。本修复不需要用户再次运行完整重装来验证 tar 行为。
- 本批仅在 dev 修改；不改 main、不触发正式镜像发布或 stable 晋级。CI 尚待最新提交完成验证；未在真实主机复测。


### 批次 119：S5M-Agent stable 晋级 #2 失败复审与回滚前置条件加固

- 失败运行：[Promote S5M-Agent stable images #2](https://github.com/Tony855/S5M-Master/actions/runs/52951771809)，运行于 main SHA `eaf0d852d9308be17dad04d6e891d3f4bac07d08`，输入版本 `2.4.3`。
- Job `Verify selected version and update stable aliases` 的 `Validate manually selected version` 步骤再次因 `.github/workflows/s5m-agent-stable.yml` 中 `echo "version=$VERSION" >> "$GITHUB_OUTPUT` 缺少结束双引号而失败，Runner 报 `unexpected EOF while looking for matching '"'`。失败发生在版本校验/输出阶段，未下载 Release 资产、未检查 GHCR 版本镜像、未执行 stable 标签变更。
- 对比 dev：dev 已包含正确的 `echo "version=$VERSION" >> "$GITHUB_OUTPUT"`；main 仍运行旧工作流。这是分支未同步导致的重复故障，不是 2.4.3 输入格式问题。
- 第二层审计发现原回滚设计对“晋级前 stable 标签不存在或读取失败”仅记录空 digest；若晋级部分成功后失败，无法自动删除新建的标签。并且读取失败可能是权限/网络错误，不应等同于标签不存在。
- 已在 dev 加固：正式修改任一 stable alias 前，必须成功读取两个旧 stable manifest，并验证两者均包含 Linux amd64 与 arm64；缺失、不可读或结构不合格时 fail-closed，禁止进入任何标签修改。这样回滚陷阱始终拥有两个有效的旧 digest。该策略有意要求首次建立 stable 标签时先单独完成受控 bootstrap，不允许工作流在无法回滚的前提下直接晋级。
- 新增镜像工作流合同断言，检查 stable 旧 manifest 的读取/平台验证发生在 rollback trap 和标签写入之前。
- dev 变更提交：工作流 `661f93ef9b349300a1d99fd3a7ffe058f96e4fb3`；测试 `e3da30d46408f720a1ee98a952ca3949eaa97cf7`；本台帐提交后续记录。
- 未修改 main；未重新运行 stable 晋级；没有证据表明 #2 修改过 GHCR stable 标签。最新 dev CI 待验证；首次 stable bootstrap 的独立受控流程仍需设计/确认。


### 2027-01-01 RouterOS dev 安装器 ARP incomplete 状态复核
- 设备实测表明 RouterOS 7.25.3 对 `192.168.16.254` 的动态未解析 ARP 项返回 `status=incomplete`、空 MAC、接口 `s5m-agent-Lan`；批次194只允许 `failed`，因此再次误报。
- 批次195将允许条件修正为：仅在管理 LAN bridge 上，且 MAC 为空、状态精确为 `failed` 或 `incomplete` 时忽略。其他接口、任何有 MAC 的记录及其他状态仍 fail-closed。
- 合同测试新增两种状态断言。该兼容性修正不清理 ARP、不改动现场资源、不触碰 `/s5m-agent/data`。设备侧安装仍待后续实际验证。

## 批次 120 — RouterOS TUN 能力快照与 IPv6 安全边界（2027-01-02）

- 根因确认：运行时 `tun_supported` 原来由临时 `/dev/net/tun` + `TUNSETIFF` 探测提供，与 RouterOS F 实际使用的 Mihomo gVisor TUN 运行状态不一致。
- 已在 `dev` 将能力探测改为真实 `mihomo-tun` 接口 UP 状态及 `198.18.0.1/30` 地址检查；心跳快照新增 schema v2、backend/state 字段，Master 对字段组合做一致性校验。
- Agent 与 Master 均对显式 IPv6 配置请求 fail-closed，避免现阶段 IPv4-only 投影被误认为 Dual。当前 IPv6 PBR/forward/NAT/回程链路仍未实现，不能宣称 Dual 已支持。
- 回归测试已覆盖 gVisor TUN 地址与接口状态、schema v2 互相矛盾字段、legacy snapshot 兼容及 IPv6 请求拒绝。
- 尚未运行本批最新 HEAD 的 Go test/Race/Vet/CI；尚未实机验证 RouterOS 的接口输出。CI 与实机结果待补，不提前标记通过。
