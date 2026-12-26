# S5M Agent 主控域名解析与控制面网络隔离治理方案

> **本文件是本治理任务的唯一执行基线。** 后续相关审计、设计、代码修改、测试、PR 和验收必须遵循本文。任何偏离必须先在本 PR 中说明原因并取得用户明确确认。
>
> **生命周期约束：** 本 PR 是跨批次跟踪 PR。在本文全部任务完成、最终回归通过、残留检查完成并得到用户明确验收之前，必须保持 Open；不得提前关闭、合并或以“方案已记录”作为完成依据。

## 1. 目标与问题定义

修复 S5M-Agent 无法稳定解析/连接 Master 控制域名（当前故障域名示例：`bind.v2net.cc`）的问题，并从架构上保证控制面网络不依赖 Mihomo 数据面 DNS、代理规则或 TUN 路由状态。

目标不是简单地增加一个 DNS 地址，而是完整保证：

1. Agent 控制面域名解析可用，包含 A/AAAA、TTL、缓存、超时、重试和故障恢复。
2. 控制面 DNS、TCP、TLS、HTTP、WebSocket、Ping/Pong、重连及配置 ACK 走明确、可验证的控制面网络路径。
3. Mihomo DNS 仅服务数据面；控制面不得回退到 Mihomo DNS。
4. 无可用代理时，数据面国外 DNS 必须 fail-closed，不得偷偷改为直连国外公共 DNS。
5. 标准 Linux Agent 与 RouterOS Agent 保持各自网络能力边界，不将 Linux TUN 路由做法照搬到 RouterOS。
6. 保持现有 Master/Agent 授权、注册、配置 Apply、ACK、激活、失败回执、锁定和 fail-closed 语义。

## 2. 范围与边界

- 唯一允许操作的仓库：`Tony855/S5M-Master`。
- 不操作其他仓库；不修改独立的 S5M-Server 仓库。
- 本 PR 先承载治理方案和任务台账，后续每批实际代码修改按独立批次 PR 执行，并回链本 PR。
- 不部署生产环境、不发布镜像、不执行真实设备验收；除非用户另行明确授权。
- 不恢复 SmartDNS；不引入新的 DNS 守护进程；保留现有 s6 进程管理方式，不引入 Supervisor。
- 不增加未经证明必要的特权、`NET_ADMIN`、`privileged` 或宿主机防火墙复杂度。
- 不把 `SO_BINDTODEVICE`、独立 DoH 客户端或独立 Go Resolver 单独视为已经实现网络隔离的证据。

## 3. 已确认的现场证据

现场为 Debian 13 Docker bridge Agent：

- 宿主机查询 `bind.v2net.cc` 正常，曾返回 `109.176.19.70`；宿主机出口曾观察到 `151.242.11.70`。
- 容器 `/etc/resolv.conf` 使用 `8.8.8.8` 和 `1.1.1.1`，Docker `HostConfig.Dns=[]`。
- 容器 `getent ahostsv4/6 bind.v2net.cc` 无结果。
- 容器对公共 DNS 查询普通域名时得到 Fake-IP（例如 `198.18.0.4`），查询 `bind.v2net.cc` 得到 `REFUSED`。
- Mihomo DNS 监听 `127.0.0.1:5353`；直接查询该监听时，普通域名得到 Fake-IP，`bind.v2net.cc` 得到 `REFUSED`。
- 当时运行配置使用 `nameserver: [rcode://refused]`，仅为 `geosite:cn` 配置国内 DoH policy；因此不属于 `geosite:cn` 的控制域名落入拒绝路径。
- 容器 DNS 查询受到 Mihomo TUN DNS hijack 影响是已有证据支持的故障因素。
- DoH 的 HTTPS/TCP 连接仍可能受 TUN auto-route 和规则影响；尚无充分证据证明 DNS hijack 是唯一根因，亦未证明控制面 HTTPS 已经绕过 TUN。

**证据限制：** 上述 IP、出口和运行配置均是故障现场观测值，不得写成永久地址或当前部署保证。当前路由策略、IPv6 路由、容器 capabilities、实际 TCP/TLS 路径仍须重新采集验证。

## 4. 已锁定的 Mihomo 域名规则决策

### 4.1 Fake-IP filter

最终规则只保留子域名通配，不加入根域名：

```yaml
fake-ip-filter-mode: blacklist
fake-ip-filter:
  - "*.lan"
  - "*.local"
  - "*.v2net.cc"
  - "geosite:private"
```

明确禁止重新加入：

- `v2net.cc`
- `+.v2net.cc`
- `bind.v2net.cc`

### 4.2 DIRECT 路由规则

最终只保留一条：

```yaml
rules:
  - DOMAIN-SUFFIX,v2net.cc,DIRECT
```

不得同时添加 `DOMAIN,bind.v2net.cc,DIRECT`。Mihomo 的 `DOMAIN-SUFFIX` 规则覆盖根域名及其子域名，单独的 bind 域名规则重复。

### 4.3 DNS policy 禁止项

不得为 `v2net.cc` 或 `bind.v2net.cc` 增加专属 `nameserver-policy`，不得用 DNS policy 替代控制面网络隔离。

### 4.4 三种配置职责不得混淆

- `fake-ip-filter`：决定哪些域名不使用 Fake-IP。
- `DOMAIN-SUFFIX,v2net.cc,DIRECT`：决定匹配流量的 Mihomo 出站路由。
- `nameserver-policy`：决定特定域名使用哪个 DNS 上游。

这三者互不替代。

## 5. 数据面 DNS 目标策略

### 5.1 国内 DNS

目标国内 DoH：

- 阿里 DoH：`https://dns.alidns.com/dns-query`
- DNSPod DoH：`https://doh.pub/dns-query`

目标国内 DoT Bootstrap IP：

- `tls://223.5.5.5`
- `tls://223.6.6.6`

国内域名策略目标：

```yaml
nameserver-policy:
  "geosite:cn":
    - https://dns.alidns.com/dns-query
    - https://doh.pub/dns-query
```

### 5.2 国外 DNS

候选国外加密 DNS 上游（必须在目标运行环境验证证书、可达性、超时和代理路由后才能纳入正式默认配置）：

| 服务 | DoH | DoT 主机名 | IPv4 |
|---|---|---|---|
| Cloudflare | `https://cloudflare-dns.com/dns-query` | `one.one.one.one` | `1.1.1.1`, `1.0.0.1` |
| Google | `https://dns.google/dns-query` | `dns.google` | `8.8.8.8`, `8.8.4.4` |
| Quad9 | `https://dns.quad9.net/dns-query` | `dns.quad9.net` | `9.9.9.9`, `149.112.112.112` |

约束：

- 有可用且已授权的代理策略组时，普通国外 DNS 上游必须按项目实际生成逻辑走代理出口。
- `#PROXY` 只能在确认实际配置确有该策略组且引用合法时使用；不得凭空假定策略组存在。
- 无可用代理时，普通国外 DNS 必须 fail-closed：
  ```yaml
  nameserver:
    - rcode://refused
  ```
- 不得在无代理场景自动回退到 Cloudflare、Google、Quad9 等国外公共 DNS 直连。
- 不得假定 nameserver 列表必然按书写顺序逐个重试；须以 Mihomo 版本、真实行为和项目实现测试为准。

### 5.3 Bootstrap resolver 职责

- `default-nameserver`：用于解析 DNS 上游自身域名，配置必须是 IP 地址，可使用加密 DNS。
- `proxy-server-nameserver`：用于解析代理节点服务器域名，避免代理节点解析依赖尚未建立的代理连接。
- 两者可以使用同一组国内 DoT IP，但职责不同。
- `respect-rules: true` 时，DNS 上游连接遵循 Mihomo 规则；必须验证 `proxy-server-nameserver` 和 Bootstrap 路径不会形成循环依赖。
- 不得将现场公共 DNS IP 当作永久硬编码依赖；优先使用 Master 已有的可配置 Bootstrap DNS 设置和校验机制。

## 6. 配置目标模板（逻辑基线，不可直接覆盖线上配置）

标准 Linux Agent DNS 逻辑目标：

```yaml
dns:
  enable: true
  ipv6: true
  listen: 127.0.0.1:5353
  enhanced-mode: fake-ip
  fake-ip-range: 198.18.0.1/16
  fake-ip-range6: fdfe:dcba:9876::1/64
  fake-ip-filter-mode: blacklist
  fake-ip-filter:
    - "*.lan"
    - "*.local"
    - "*.v2net.cc"
    - "geosite:private"
  default-nameserver:
    - tls://223.5.5.5
    - tls://223.6.6.6
  proxy-server-nameserver:
    - tls://223.5.5.5
    - tls://223.6.6.6
  respect-rules: true
  nameserver:
    - rcode://refused
  nameserver-policy:
    "geosite:cn":
      - https://dns.alidns.com/dns-query
      - https://doh.pub/dns-query

rules:
  - DOMAIN-SUFFIX,v2net.cc,DIRECT
```

说明：

- 上述 `nameserver` 是无代理时的 fail-closed 基线；有代理时必须由 Master 按真实授权代理策略生成国外加密 DNS upstream。
- 这是 DNS 与 v2net 规则的最小逻辑片段，不是完整 Mihomo 配置；不得覆盖现有完整 rules、代理组、节点、TUN 或其他策略。
- Bootstrap IP 的 DIRECT 路由规则须结合当前完整规则集和真实流量路径审计后确定，不得盲目覆盖已有规则。

RouterOS 目标：

- DNS 策略与上述一致。
- TUN 默认关闭。
- 不生成 Linux 专用 `route-exclude-address`、`route-exclude-address6`。
- 不因控制面 DNS 治理而自动开启 RouterOS TUN。
- RouterOS 控制面网络出口必须采用适合 RouterOS 运行环境的实现，不照搬 Linux Docker/TUN bypass。

## 7. 控制面与数据面隔离要求

### 7.1 DNS resolver

控制面使用独立 resolver，至少覆盖：

- A/AAAA 查询和 IPv4/IPv6 地址选择策略。
- 正缓存 TTL、负缓存 TTL、缓存上限和过期刷新。
- Bootstrap、primary/secondary upstream。
- 查询超时、连接超时、重试上限、退避和 jitter。
- SERVFAIL、REFUSED、NXDOMAIN、超时、TLS 验证失败、网络不可达等错误分类。
- 上游健康状态和恢复探测。
- CentralURL 域名、字面 IPv4、IPv6、端口及 http/https 场景。
- 不允许回退 Mihomo DNS；不允许静默回退到同样可能被劫持的系统 DNS。

独立 Go Resolver 或独立 DoH 客户端本身不等于网络路径隔离。

### 7.2 控制面网络出口

必须验证并保证控制面下列流量使用独立、稳定、可恢复的网络路径：

- DNS 查询；
- TCP 建连；
- TLS 握手和 SNI/hostname 验证；
- HTTP 请求、响应及安全重定向；
- WebSocket 建连、Ping/Pong；
- 断线恢复、重连退避；
- 配置同步和 Apply ACK/receipt。

不能只证明 DNS 查询成功；必须证明实际 HTTPS/WebSocket 数据包不再被 Mihomo TUN、DNS hijack 或 `MATCH,REJECT` 错误捕获。

TLS 必须正常校验证书链和 hostname/SNI；禁止 `InsecureSkipVerify`。

### 7.3 网络能力与最小权限

先审计实际容器 capabilities、Docker network mode、路由表和部署脚本。没有证据前：

- 不增加 `NET_ADMIN`；
- 不启用 `privileged`；
- 不假设容器可修改宿主机路由；
- 不把 `SO_BINDTODEVICE` 当作通用解决方案；
- 不通过未验证的 route exclusion 伪装控制面隔离已完成。

若现有部署能力不足，必须在 PR 中明确写出所需的最小部署边界和风险，先由用户确认后再实施。

## 8. 源码审计清单

修改前以当时最新 `main` SHA 为基准重新核实，不以历史搜索结果代替当前源码：

1. `agent/main.go`：当前 `net.DefaultResolver` 使用、控制面 resolver 初始化与调用关系。
2. Agent HTTP Client/Transport：DialContext、DNS、连接池、代理、重定向、TLS 和超时。
3. Agent WebSocket：resolver、连接生命周期、Ping/Pong、慢 RPC、重连退避、断线恢复。
4. `agent/pre_service_commands.go`：`ensureV2NetDNSBootstrapOnDisk`、fake-IP filter、nameserver-policy 清理、respect-rules、proxy-server-nameserver、Bootstrap DIRECT 规则。
5. `agent/default-config.yaml` 与 RouterOS 默认模板。
6. Mihomo 启动、TUN 路由、DNS hijack、规则生成和配置重载路径。
7. Master `server/internal/app/configgen.go` 与 Mihomo DNS Apply/Bootstrap 逻辑。
8. Master 已有 Bootstrap DNS 设置 API、持久化、验证、默认值和兼容性。
9. Agent Dockerfile、entrypoint、Compose、部署脚本、network mode、capabilities。
10. 配置候选生成、Apply 实际下发路径、授权代理组来源及相关回归测试。

审计输出必须明确：文件/函数、调用链、当前行为、证据、风险、建议修改点、测试覆盖和未确认事项。

## 9. 分批执行计划

### Phase 0 — 基线和调用链审计

- [ ] 记录当前 main SHA、分支和相关 PR 状态。
- [ ] 汇总已合并 DNS 相关 PR 的实际改动，避免重复修改或重复审计。
- [ ] 审计上述完整源码清单。
- [ ] 重新采集/核验 Docker capabilities、IPv4/IPv6 路由、TUN、DNS hijack、TCP/TLS 实际路径。
- [ ] 形成现状架构图、DNS 流程图、控制面与数据面网络路径图。
- [ ] 明确哪些问题已由历史 PR 解决，哪些仍缺少证据或代码。

### Phase 1 — 统一数据面 DNS 配置生成

- [ ] 对齐标准 Linux 首启模板、已有配置修复逻辑和 Master 下发配置。
- [ ] 对齐 RouterOS 模板和配置事务路径。
- [ ] 固定 `fake-ip-filter` 子域名规则：只保留 `*.v2net.cc`，不加入根域名。
- [ ] 固定唯一 v2net DIRECT 规则：`DOMAIN-SUFFIX,v2net.cc,DIRECT`。
- [ ] 有授权代理时生成合法国外加密 DNS upstream；无代理时严格 `rcode://refused`。
- [ ] 保证 `default-nameserver`、`proxy-server-nameserver` 与 Master Bootstrap DNS 配置职责清晰。
- [ ] 验证用户保存的 YAML、候选配置和实际 Apply 配置一致，不出现旁路覆盖。
- [ ] 增加标准 Linux、RouterOS、有代理、无代理、域名/IP CentralURL 的回归测试。

### Phase 2 — 独立控制面 DNS resolver

- [ ] 定义控制面 resolver 接口和生命周期。
- [ ] 实现 A/AAAA、缓存、TTL、negative cache、Bootstrap、primary/secondary。
- [ ] 实现超时、错误分类、有限重试、backoff+jitter 和恢复探测。
- [ ] 明确系统 resolver 使用边界，禁止 Mihomo DNS fallback。
- [ ] 为并发、缓存过期、故障切换和 IPv4/IPv6 选择增加测试。

### Phase 3 — 控制面独立网络出口

- [ ] 基于 Phase 0 证据选择最小权限的 Linux/Docker 网络隔离方案。
- [ ] 证明控制面 TCP/TLS/HTTP/WebSocket 路径不受 Mihomo TUN 和 REJECT 规则干扰。
- [ ] 证明 DNS 和 HTTPS 出口在 TUN 开关、Mihomo 重启、代理不可用等状态下符合设计。
- [ ] 审计 redirect、连接池、旧 IP 缓存、DNS 刷新及 WebSocket 长连接。
- [ ] 单独设计并验证 RouterOS 网络出口，不生成 Linux 专用路由字段。
- [ ] 若需要部署权限/网络结构变化，先记录风险与用户确认，不擅自扩大权限。

### Phase 4 — 启动、托管、重启恢复一致性

- [ ] 首次启动无 Mihomo、无代理时仍能完成控制面域名解析与注册。
- [ ] Mihomo 启动、配置更新、TUN 开关不破坏控制面连接。
- [ ] Master 托管配置 Apply、ACK、激活、失败回执、Locked 状态保持原语义。
- [ ] Mihomo 崩溃/重启、DNS 上游故障、网络短暂中断后控制面可恢复。
- [ ] 确保无 SmartDNS 依赖、无旧 SmartDNS 运行时回退。

### Phase 5 — 全量回归和最终验收

- [ ] 全量单元、集成、配置生成、Agent runtime、安装器和 PostgreSQL 测试。
- [ ] 检查 DNS 配置模板、生成器、修复逻辑、文档和测试中的残留冲突。
- [ ] 检查所有规则中不再出现重复的 bind 专属 DOMAIN DIRECT 规则。
- [ ] 检查 `fake-ip-filter` 不包含根域名 `v2net.cc`。
- [ ] 检查不存在 `v2net.cc` / `bind.v2net.cc` 专属 nameserver-policy。
- [ ] 检查无代理 fail-closed、代理组授权和实际 DNS 出口。
- [ ] 检查标准 Linux 与 RouterOS TUN 差异。
- [ ] 更新本 PR 的完成清单、验证 SHA、CI 结果、剩余风险和最终验收结论。
- [ ] 只有全部完成并得到用户明确验收后，才允许关闭本 PR。

## 10. 每批 PR 与 CI 门禁

- 每个实现批次使用独立分支和独立 PR；在批次 PR 中引用本治理 PR。
- 每次合并前必须验证最新 PR head SHA 对应的必需 CI checks，不能拿旧 commit 的通过结果代替。
- 五项必需检查必须全部 success：
  1. Agent runtime
  2. Native Server installer
  3. PostgreSQL 17
  4. Agent standard image
  5. Agent RouterOS image
- Stage/Promote 可为 skipped。
- 不等待、不核验 main push 触发的三个 jobs。
- 不触发镜像发布、GHCR 发布、release、package 或生产部署。
- 如 CI 无权限读取、缺失、失败或仍在运行，明确报告，不得声称通过；失败必须先修复再合并。
- 每次完成一个批次后更新本 PR 的任务清单、实现 PR、head SHA、测试和 CI 证据。

## 11. 现阶段已知历史工作（只作基线，不代表本方案全部完成）

以下历史 PR 已被搜索到并显示为 merged，后续应检查其现有实现和测试，避免重复：

- PR #463：Master Bootstrap DNS 可配置。
- PR #450：保留管理员配置的 Mihomo DNS upstream、代理路由和 fail-closed。
- PR #658：RouterOS TUN 路由选项保持禁用。
- PR #663：修复字面 IP controller URL 下 v2net suffix DIRECT 规则保留。
- PR #666：覆盖 Master 托管 DNS candidate pipeline 的测试。

这些历史 PR 只证明相关历史批次已合并，不代表现场故障已经解决，也不代表控制面 DNS/TCP/TLS/WebSocket 已完成独立网络隔离。Phase 0 必须检查当前 main 上的真实代码与测试。

## 12. 初始进度状态（创建本方案 PR 时）

- [x] 已收敛 v2net fake-IP filter、唯一 DIRECT 规则和禁止项。
- [x] 已整理现场 DNS 劫持证据及其边界。
- [x] 已定义国内/国外 DNS、有代理/无代理 fail-closed 方向。
- [x] 已定义控制面与 Mihomo 数据面隔离目标。
- [x] 已列出分阶段任务和 CI 门禁。
- [ ] Phase 0 当前 main 源码和调用链审计。
- [ ] Phase 0 网络路由、capabilities 和真实 TCP/TLS 路径验证。
- [ ] Phase 1 统一配置生成实现及回归测试。
- [ ] Phase 2 独立控制面 resolver 实现。
- [ ] Phase 3 独立控制面网络出口实现。
- [ ] Phase 4 启动/托管/重启恢复测试。
- [ ] Phase 5 全量回归、残留检查和最终验收。

**当前状态：仅方案记录；没有声称任何尚未完成的代码修复或现场故障解决。**


## 13. Phase 0 static source audit — 2026-12-26

### 13.1 Baseline and prior PRs

- Audited repository: `Tony855/S5M-Master` only.
- Current `main` SHA: `f7b76cda566aa0d1b7a8178d67dd761036591316`.
- PR #674 remains Draft/Open. The only other open PR found is #673 (admin Agent-card incremental rendering), unrelated and out of scope.
- Reviewed merged baseline PR summaries: #450 (managed encrypted DNS, #PROXY and fail-closed), #463 (configurable Bootstrap DNS), #658 (RouterOS TUN restrictions), #663 (v2net suffix rule with IP controller URL), #666 (final candidate-pipeline tests). Do not reimplement these merged changes without new failing evidence.

### 13.2 Confirmed source conflicts with this plan

**A. Both shipped default YAML templates violate the final rules.**

Files: `agent/default-config.yaml`, `agent/default-config-routeros.yaml`.

Both contain Fake-IP filter entries `v2net.cc`, `*.v2net.cc`, `+.v2net.cc`, and `bind.v2net.cc`; only `*.v2net.cc` is permitted for this domain. Both also contain both `DOMAIN,bind.v2net.cc,DIRECT` and `DOMAIN-SUFFIX,v2net.cc,DIRECT`; only the suffix rule is permitted for v2net routing.

**B. Startup repair reintroduces the forbidden filter entries.**

File: `agent/main.go`, `ensureV2NetDNSBootstrap`.

It appends all four v2net patterns, rather than normalizing the v2net filter to the single approved `*.v2net.cc` entry. This repair runs before s6 services in both standard and RouterOS init scripts, so it rewrites existing persistent configs and restores the forbidden entries on startup. Its removal of v2net-specific nameserver-policy keys is aligned with the plan.

**C. DIRECT normalizer re-adds the duplicate bind rule.**

File: `agent/main.go`, `ensureV2NetDirectRule`.

For `bind.v2net.cc`, it generates an exact `DOMAIN,bind.v2net.cc,DIRECT` before the suffix rule and preserves existing exact v2net-subdomain DIRECT exceptions. This directly conflicts with the final decision. Correct behavior must keep one v2net DIRECT rule: `DOMAIN-SUFFIX,v2net.cc,DIRECT`. A custom controller hostname outside v2net.cc must be treated separately and must not create a duplicate v2net rule.

**D. Standard Linux control-plane DNS is not independent.**

File: `agent/main.go`, `agentControlPlaneResolver`.

Standard Linux returns `net.DefaultResolver`. The explicit DNS address override is only consulted for RouterOS via `S5M_ROUTEROS_CONTROL_DNS`. Standard Compose does not provision a separate resolver. Therefore the Linux system resolver can be captured by the same container DNS redirection/TUN DNS-hijack path observed in the incident. The resolver has no explicit primary/secondary upstream pool, TTL/negative-cache control, health state, bounded retries/backoff or resolver-specific diagnostics. Existing tests assert the system resolver for non-RouterOS and will need deliberate replacement.

**E. HTTP/WebSocket reuse the same resolver but do not establish an independent route.**

File: `agent/main.go`.

HTTP and WebSocket use `newAgentControlPlaneDialer`, which uses the resolver above. HTTP also uses `http.ProxyFromEnvironment`; standard Compose does not configure a proxy environment. The dialer does not bind to a verified independent interface/route. General HTTP clients retain default redirect behavior; only registration explicitly rejects redirects. A custom WebSocket dialer does not bypass the container routing table/TUN by itself.

**F. Dynamic route exclusions are not a complete isolation solution.**

File: `agent/main.go`, `resolvedCentralRouteCIDRs`, `setCentralRouteExclusions`, config transaction path.

Controller IPs are first resolved using the same resolver, so the first bootstrap lookup remains vulnerable. Route exclusions are applied during config transactions; no independent TTL/refresh loop was found in the call sites. The helper collects IPv4 and IPv6 host CIDRs but writes them through `tun.route-exclude-address`; correct IPv6 field/schema behavior needs verification against the pinned Mihomo version. TUN route exclusions do not supply an independent resolver or prove Docker bridge/NAT egress isolation.

**G. Existing Docker permissions are container-namespace scoped.**

Files: `agent/docker-compose.yml`, `agent/docker-compose.tun.yml`, `agent/Dockerfile`.

Standard Compose already grants `NET_ADMIN` and `/dev/net/tun` for Mihomo inside the Agent container namespace. It does not specify host networking or `privileged`. This does not grant authority over host routes and does not prove host-level control-plane bypass. Do not add further capabilities without evidence and explicit approval.

**H. RouterOS boundary exists, but its control-plane DNS defaults to system DNS.**

Files: `agent/routeros_config.go`, `agent/default-config-routeros.yaml`, `agent/Dockerfile.routeros`, `agent/routeros/cont-init.d/10-mihomo-config`.

RouterOS normalization forces TUN off and removes Linux route/DNS-hijack keys. Its resolver uses `S5M_ROUTEROS_CONTROL_DNS` only when explicitly set; otherwise it uses `net.DefaultResolver`. The RouterOS image sets `S5M_ROUTEROS=1`, but no dedicated resolver override was found in the inspected image environment. Preserve the TUN-disabled boundary.

### 13.3 Master data-plane DNS pipeline confirmed

Files: `server/internal/mihomodns/dns.go`, `server/internal/app/configgen.go`.

- Master Bootstrap settings are parsed and applied to both `default-nameserver` and `proxy-server-nameserver`.
- When the exact `PROXY` group is available, encrypted ordinary upstreams are normalized to `#PROXY`; invalid/plaintext upstreams are rejected.
- Without a usable proxy group, ordinary nameserver becomes `rcode://refused` and nameserver-policy is removed.
- Mihomo fallback pools are removed.
- v2net nameserver-policy keys are filtered.
- The final candidate path reapplies Master DNS policy after merging saved Agent YAML.
- PR #666 already tests this final candidate path; preserve it unless new failing evidence appears.

This data-plane generator does not solve the independent control-plane DNS/TCP/TLS path.

### 13.4 Evidence still missing (cannot be proven from source alone)

- Actual deployed container `/etc/resolv.conf`, Docker network inspect, effective capabilities and seccomp.
- Full `ip rule`, IPv4/IPv6 route tables, TUN routes and packet path with Mihomo running/stopped.
- Actual UDP/TCP DNS hijack and HTTPS/TLS/WebSocket packet path.
- IPv6 route-exclusion behavior on the pinned Mihomo version.
- DNS/TLS upstream reachability, certificate validation, MTU/PMTU from the actual container.
- Any runtime RouterOS DNS override configured outside the repository.

No production configuration changes, container restarts or deployments were made.

### 13.5 Phase 0 progress

- [x] Current main SHA and open PR inventory recorded.
- [x] Relevant merged DNS PR summaries reviewed.
- [x] Agent resolver, HTTP client, WebSocket dialer and call sites inspected.
- [x] Standard/RouterOS defaults and s6 pre-service repair path inspected.
- [x] Master DNS generator and saved-candidate reapplication path inspected.
- [x] Docker Compose network/capability declarations and RouterOS TUN boundary inspected.
- [x] Static end-to-end call-chain/architecture diagrams recorded (Section 13.6).
- [ ] Live runtime routes, DNS hijack and TCP/TLS/WebSocket packet-path evidence.
- [ ] IPv6 route-exclusion behavior verified against pinned Mihomo.
- [ ] Phase 0 accepted as complete.

**Phase 0 is PARTIALLY COMPLETE.** Findings A–H are static source findings. No code fix or live isolation is claimed, and the incident is not claimed resolved.


### 13.6 Static architecture and call-chain diagrams

Current standard Linux path (derived from the inspected source and Compose declarations):

```mermaid
flowchart TD
  A[s6 cont-init: restore config transaction] --> B[ensure v2net DNS and DIRECT normalization]
  B --> C[s6 starts Agent service]
  C --> D[Agent control-plane resolver]
  D --> E[net.DefaultResolver]
  E --> F[container /etc/resolv.conf]
  F --> G[Docker bridge DNS path]
  G --> H{Mihomo TUN DNS hijack active?}
  H -- yes --> I[Mihomo DNS 127.0.0.1:5353]
  I --> J{nameserver-policy match?}
  J -- no --> K[rcode://refused]
  J -- yes --> L[managed encrypted DNS upstream]
  H -- no --> M[container configured DNS upstream]

  C --> N[HTTP client / WebSocket dialer]
  N --> O[system resolver + container socket routing]
  O --> P{Mihomo TUN route captures TCP?}
  P -- yes --> Q[Mihomo routing rules / route exclusion]
  P -- no --> R[Docker bridge egress]
```

The DNS path in this diagram explains the observed failure mode; the exact packet path must still be confirmed from live route and packet evidence. The TCP branch is deliberately marked as a decision because the current source does not prove whether the dynamic route exclusion succeeds in every lifecycle state.

Current config-Apply call chain:

```mermaid
flowchart TD
  A[Master candidate YAML] --> B[Agent receives controller config]
  B --> C[validate and preserve controller payload]
  C --> D[setCentralRouteExclusions]
  D --> E[ensureV2NetDirectRule]
  D --> F[ensureV2NetDNSBootstrap]
  D --> G[resolvedCentralRouteCIDRs]
  G --> H[agentControlPlaneResolver]
  H --> I[net.DefaultResolver on Linux]
  D --> J[write tun route-exclude-address]
  J --> K[RouterOS branch strips Linux TUN route keys]
  J --> L[standard Linux candidate validation and Mihomo reload]
```

Target architecture (logical goal; not yet implemented or validated):

```mermaid
flowchart TD
  A[Agent control-plane services] --> B[Dedicated control-plane resolver]
  B --> C[Bootstrap and encrypted resolver pool]
  C --> D[Explicit independent control-plane egress]
  D --> E[Master HTTPS and WebSocket]
  F[Mihomo] --> G[Mihomo DNS for data plane only]
  G --> H[Master-managed DNS upstream policy]
  H --> I{Authorized proxy available?}
  I -- yes --> J[Encrypted upstream through approved proxy group]
  I -- no --> K[rcode://refused]
  E -. no dependency .-> F
  B -. no fallback .-> G
```

These diagrams document the current static call chain and desired separation. They do not substitute for runtime packet-path proof.


## 13.7 Live runtime evidence — 2026-12-26 (user-supplied read-only capture)

Host: Debian 13, Docker container `s5m-agent`. This capture is from the running container; it does not change production state.

**Docker boundary**
- `NetworkMode=bridge`, `Privileged=false`.
- `CapAdd=[NET_ADMIN, NET_RAW]`; `/dev/net/tun` is passed through.
- Container address `172.17.0.2/16`, bridge gateway `172.17.0.1`; no container IPv6 global address or IPv6 default route was shown.
- The effective capability bitmask was captured, but the output was not decoded into per-capability names. Do not infer additional capabilities from the hex value without decoding it.

**Container DNS and route state**
- `/etc/resolv.conf` contains `8.8.8.8` and `1.1.1.1`.
- `ip rule` includes policy rules 9000–9010; rule 9000 directs destinations in `198.18.0.0/30` to table 2022, and table 2022 has default route via `198.18.0.2 dev Meta`.
- Main IPv4 default route is via `172.17.0.1 dev eth0`; TUN interface `Meta` is up with `198.18.0.1/30`, MTU 9000.
- IPv6 output shows only link-local Meta addressing and no IPv6 default route. This is the observed container namespace state, not proof of host-level IPv6 behavior.
- Listening sockets include Mihomo DNS UDP/TCP on `127.0.0.1:5353`, Mihomo REST on `127.0.0.1:8088`, and Agent HTTP on `:80`.

**DNS results**
- `getent ahostsv4 bind.v2net.cc` returned no result.
- Queries to `8.8.8.8:53` over UDP and TCP both returned `REFUSED` in 0–4 ms.
- Direct query to `127.0.0.1:5353` also returned `REFUSED`.
- The upstream-address query response had authoritative/AD flags and near-zero latency. Combined with the active TUN policy route and local Mihomo DNS listener, this is strongly consistent with interception/synthetic handling inside the container path; however, without packet capture or the exact live Mihomo DNS/TUN config, the precise interception point is not yet proven.
- The output did not include a comparison query for a known allowed domain during this capture.

**HTTPS evidence gap**
- The attempted `curl` check did not run because `curl` is not installed in the Agent container. No conclusion about HTTPS/TLS or WebSocket reachability can be drawn from that failed command.

**Phase 0 status update**
- [x] Docker network mode, container address, TUN presence, IPv4/IPv6 namespace routes, and listening sockets captured.
- [x] Container resolver configuration and UDP/TCP DNS behavior captured.
- [ ] Decode effective capability mask and inspect seccomp only if needed for a candidate design.
- [ ] Capture exact running Mihomo DNS/TUN keys (without dumping secrets), and compare allowed vs refused DNS names.
- [ ] Prove packet destination/path for DNS and TCP/443 (container-side tcpdump or equivalent).
- [ ] Run HTTPS/TLS/SNI test using tools available in the image or a minimal temporary diagnostic method that does not alter the image or production configuration.
- [ ] Verify WebSocket path and IPv6 route-exclusion semantics.
- [ ] Complete Phase 0 acceptance.

**Interpretation:** Live evidence strengthens the hypothesis that container DNS is being intercepted by the active Mihomo/TUN path and then refused by the current data-plane DNS policy. It does not establish the TCP/TLS/WebSocket path, and does not justify changing DNS upstreams or adding network privileges yet. No production config was changed, no container was restarted, and no deployment/image publication occurred.


### 13.8 Additional live DNS comparison and running-config evidence — 2026-12-26

A second read-only capture from the same Agent container establishes the following:

- Mihomo is started as `/usr/local/bin/mihomo -d /data -f /data/config.yaml`; this identifies the active config path.
- `dig @8.8.8.8 example.com A` and `dig @127.0.0.1 -p 5353 example.com A` both return `NOERROR` with Fake-IP `198.18.0.4`.
- The same two query paths for `bind.v2net.cc A` both return `REFUSED`.
- Therefore the DNS service is not globally unavailable: behavior differs by queried domain. The current policy/config path specifically refuses the controller hostname while synthesizing Fake-IP for a normal domain.
- The running `/data/config.yaml` grep output confirms both `DOMAIN,bind.v2net.cc,DIRECT` and `DOMAIN-SUFFIX,v2net.cc,DIRECT` are present. This is a live config violation of the approved single-rule policy. The grep also confirms `MATCH,REJECT`, `auto-route: true`, and a `dns-hijack` key, but did not show the full values or DNS policy context.
- Host-side `getent` resolves `bind.v2net.cc` to `109.176.19.70`.
- The attempted Agent `wget https://bind.v2net.cc/` failed with `bad address`. Although the command was passed a `MASTER_IP` environment variable, the URL still used the hostname, so this is another DNS-dependent failure and is not a TCP-to-IP test.
- Available Agent diagnostics include `dig`, `wget`, and `timeout`; `curl` and `openssl` were not found.

**Updated interpretation:** Domain-specific refusal is confirmed and is consistent with the live data-plane policy returning `rcode://refused` for names not matched by an allowed `nameserver-policy`. The duplicate exact DIRECT rule is independently confirmed in the live YAML and must be removed by the planned normalizer. However, a DIRECT routing rule does not itself grant DNS resolution and cannot override the DNS server's refusal. Exact `dns-hijack` values and the complete relevant DNS block are still needed to prove which DNS policy branch is active.

**Phase 0 checklist**
- [x] Compare an allowed ordinary domain and the controller hostname against both the configured external resolver address and local Mihomo DNS; results differ by domain.
- [x] Identify the active Mihomo config file and confirm the duplicate controller DIRECT rule in the live config.
- [ ] Capture full relevant DNS/TUN values from the live config, with credentials and proxy node details excluded.
- [ ] Test TCP/TLS to the host-resolved IP without relying on container DNS; validate hostname/SNI and certificate separately.
- [ ] Prove DNS and TCP/443 packet paths; test WebSocket lifecycle.
- [ ] Verify IPv6 route-exclusion behavior on the pinned Mihomo version.
- [ ] Complete Phase 0 acceptance.

No live config was changed. No Agent restart, image build/publication, deployment, or device acceptance was performed.


### 13.9 Additional route, complete DNS/TUN config and IP-connect evidence — 2026-12-26

A third read-only capture from the same Debian 13 Docker Agent adds the following evidence:

**Control-plane destination route**
- `ip -4 route get 109.176.19.70` returns `109.176.19.70 via 198.18.0.2 dev Meta table 2022 src 198.18.0.1`.
- Therefore, the controller's currently resolved IPv4 destination is explicitly routed through the Mihomo TUN interface and table 2022, not directly through Docker `eth0`. This confirms that control-plane TCP traffic is subject to the TUN/data-plane routing path in the observed runtime.
- Host main routing remains via the host uplink; Docker bridge network is `172.17.0.0/16` via `docker0`. Host `nft` and `iptables` binaries are present, but `tcpdump` is absent. No packet capture was performed.

**Full active DNS/TUN policy**
- `/data/config.yaml` is the active Mihomo config.
- `fake-ip-filter` currently contains all of: `v2net.cc`, `*.v2net.cc`, `+.v2net.cc`, and `bind.v2net.cc`. This is a direct violation of the locked decision; only `*.v2net.cc` is allowed.
- DNS `nameserver` is `rcode://refused`; `nameserver-policy` contains only `geosite:cn` with AliDNS and DNSPod DoH. There is no v2net-specific policy. A controller name not matching the configured policy is therefore refused under this fail-closed configuration.
- Bootstrap entries are `tls://223.5.5.5` and `tls://223.6.6.6` in both `default-nameserver` and `proxy-server-nameserver`.
- Rules contain both `DOMAIN,bind.v2net.cc,DIRECT` and `DOMAIN-SUFFIX,v2net.cc,DIRECT`, followed by literal-IP DIRECT exceptions for the two DoT bootstrap IPs and `MATCH,REJECT`. The exact bind rule is redundant and prohibited by the locked decision.
- TUN is enabled with `auto-route: true`, `auto-detect-interface: true`, and DNS hijack for `any:53` and `tcp://any:53`.
- `proxies` and `proxy-groups` are empty in this live config. This is consistent with the `rcode://refused` fail-closed behavior; do not weaken it by adding direct foreign DNS fallback.

**TLS/IP diagnostic**
- A request to `https://109.176.19.70/` with `wget --no-check-certificate` and an HTTP `Host: bind.v2net.cc` header reached the TLS client but ended with `unexpected eof while reading` / `Connection reset by peer`.
- This is not a valid hostname/SNI certificate test: the URL used an IP literal, so the HTTP Host header does not set TLS SNI. The test establishes only that the attempted TCP/TLS exchange did not complete. It does not identify whether reset was caused by Mihomo routing/rules, the remote endpoint, an intermediary, or missing/incorrect SNI.
- The earlier hostname-based wget failed before connection with `bad address`; it remains evidence of the DNS failure, not a TCP result.
- Container has `dig`, `wget`, and `timeout`; no `curl`, `openssl`, or `tcpdump`.

**Updated Phase 0 interpretation**
- [x] Live IPv4 route lookup proves the controller IP is routed through `Meta` / table 2022.
- [x] Full active DNS and TUN settings captured (credentials and proxy nodes were not dumped).
- [x] Live forbidden Fake-IP entries and duplicate v2net DIRECT rule confirmed.
- [x] Confirmed no proxy/proxy-group in the captured active config and fail-closed DNS behavior remains configured.
- [ ] Prove packet-level DNS and TCP/443 path; no packet capture tool was available.
- [ ] Obtain a valid TLS test with correct SNI and hostname verification using a diagnostic method available without changing the production image/config.
- [ ] Verify WebSocket path and lifecycle behavior.
- [ ] Verify IPv6 route-exclusion behavior against the pinned Mihomo version.
- [ ] Complete Phase 0 acceptance.

**Safety and scope:** This capture did not modify `/data/config.yaml`, host firewall rules, Docker settings, routes, or services. No container restart, installation, image build/publication, deployment, or real-device acceptance was performed. Phase 0 remains PARTIAL; no code fix or incident resolution is claimed.


### 13.10 Host Docker forwarding and diagnostic-tool evidence — 2026-12-26

A fourth read-only capture from Debian 13 host `sqzaqceib2` establishes:

**Host Docker forwarding**
- `iptables -P FORWARD DROP`, with Docker-managed forwarding chains installed.
- `DOCKER-USER` contains only `RETURN`; no user-defined deny rule was observed.
- Forward chain permits `RELATED,ESTABLISHED` traffic toward `docker0`, jumps new traffic toward `docker0` through Docker's DNAT chain, and accepts traffic from `docker0` toward non-`docker0` interfaces.
- The `docker0` to non-`docker0` ACCEPT counter had 283 packets / 165302 bytes at capture time; the FORWARD chain had 604 packets / 4616404 bytes total. These are aggregate counters and do not identify the Agent-to-controller flow.
- Published port 80 DNAT rule to `172.17.0.2:80` had 22 packets / 1136 bytes. This is inbound published-port traffic and is not evidence for outbound controller connectivity.
- nftables showed `ip nat` and `ip filter`; the displayed `ip filter FORWARD` chain matches the Docker-managed iptables rules. No additional deny rule was shown in the inspected chains. Other nftables tables/chains were not exhaustively enumerated.
- Current evidence does not support attributing the controller failure to a host Docker FORWARD/DOCKER-USER deny rule. It does not prove the specific TCP/443 flow succeeded.

**Diagnostic tools**
- Agent's `/usr/bin/wget` is BusyBox 1.37.0. Its help does not include `--no-check-certificate`; the prior TLS diagnostic therefore encountered the BusyBox TLS client's behavior and cannot be treated as a verified hostname test.
- Host has `/usr/bin/openssl`, `/usr/bin/curl`, and `/usr/bin/wget`; Agent container still lacks curl/openssl/tcpdump.
- A host-side `curl --resolve bind.v2net.cc:443:109.176.19.70 https://bind.v2net.cc/` or `openssl s_client -connect 109.176.19.70:443 -servername bind.v2net.cc` can test the host's own DNS-bypassed SNI/TLS baseline. Such a test does not traverse the Agent's network namespace/TUN and cannot replace an Agent-path test.

**Phase 0 update**
- [x] Host Docker FORWARD and DOCKER-USER rules inspected; no specific outbound deny rule identified.
- [x] Docker bridge outbound ACCEPT rule and aggregate counters observed.
- [x] Agent wget limitations and host TLS diagnostic tools identified.
- [ ] Test host-side DNS-bypassed SNI/TLS baseline (diagnostic only; not a substitute for Agent path).
- [ ] Prove packet-level Agent DNS and TCP/443 path; no packet capture tool is installed.
- [ ] Obtain a valid Agent-path TLS test with correct SNI and hostname verification, without changing production config/image.
- [ ] Verify WebSocket path and lifecycle behavior.
- [ ] Verify IPv6 route-exclusion behavior against pinned Mihomo version.
- [ ] Complete Phase 0 acceptance.

No firewall, Docker, route, Agent config, or service was changed. No package was installed, no container was restarted, and no image was built or published. Phase 0 remains PARTIAL.


### 13.11 Host DNS-bypassed SNI/TLS baseline — 2026-12-26

A fifth read-only capture from host `sqzaqceib2` confirms the Master endpoint is healthy from the host's ordinary uplink:

- Host route lookup for `109.176.19.70` returns `via 151.242.11.1 dev eth0 src 151.242.11.70`, unlike the Agent namespace route via `Meta` / table 2022.
- `curl --resolve bind.v2net.cc:443:109.176.19.70 https://bind.v2net.cc/` completed TLS 1.3 with certificate verification enabled; SAN matched `bind.v2net.cc`, Let's Encrypt chain verified, and HTTP returned `200 OK`.
- `openssl s_client -connect 109.176.19.70:443 -servername bind.v2net.cc -verify_hostname bind.v2net.cc -verify_return_error` completed handshake and reported `Verification: OK`, `Verified peername: bind.v2net.cc`, and `Verify return code: 0 (ok)`.
- This proves the endpoint and certificate work from the host's own route. It does not prove the Agent's TUN path works, because the host's route bypasses the Agent namespace and Mihomo TUN.

**Phase 0 update**
- [x] Host-side DNS-bypassed HTTPS request with correct SNI and certificate validation succeeds (HTTP 200).
- [x] Host-side OpenSSL SNI/hostname verification succeeds.
- [ ] Repeat the same DNS-bypassed curl/SNI test inside the Agent network namespace (e.g. host curl executed via `nsenter -t <Agent PID> -n`) to preserve the Agent's TUN route while avoiding changes to the container filesystem or config.
- [ ] Prove packet-level Agent DNS and TCP/443 path.
- [ ] Verify WebSocket path and lifecycle behavior.
- [ ] Verify IPv6 route-exclusion behavior against pinned Mihomo version.
- [ ] Complete Phase 0 acceptance.

No Agent configuration, host route, firewall, Docker setting, or service was changed. No container restart, package installation, image build/publication, or deployment was performed. Phase 0 remains PARTIAL.


### 13.12 Agent network-namespace DNS-bypassed TLS comparison — 2026-12-26

A further read-only test used the host's curl/OpenSSL binaries inside the Agent network namespace (PID 1774) and pinned the destination IP while retaining the correct TLS SNI:

- Agent namespace route lookup for `109.176.19.70`: `via 198.18.0.2 dev Meta table 2022 src 198.18.0.1`.
- `nsenter -t 1774 -n -- curl -sv --resolve bind.v2net.cc:443:109.176.19.70 https://bind.v2net.cc/` sent a TLS 1.3 ClientHello, then received an unexpected EOF before ServerHello/certificate; curl reported `unexpected eof while reading`.
- `nsenter -t 1774 -n -- openssl s_client -connect 109.176.19.70:443 -servername bind.v2net.cc -verify_hostname bind.v2net.cc -verify_return_error` likewise connected at TCP level, wrote ClientHello, read zero TLS bytes, and reported unexpected EOF / no peer certificate.
- The second command in the captured transcript omitted those `-connect`, SNI and hostname-verification options, so it is not an additional certificate validation result.
- Compared with section 13.11, the host's ordinary `eth0` path completes TLS verification and receives HTTP 200, while the Agent namespace's route through Mihomo TUN does not complete TLS. Because the destination IP is pinned in the namespace test, DNS is not involved in this specific TLS failure.

**Evidence-based conclusion:** the immediate TLS failure is on the Agent namespace egress path (or a component on that path), not a failure of the Master HTTPS endpoint or DNS lookup. The exact cause is not yet isolated: possible layers include Mihomo TUN handling/rules, proxy/upstream egress, or an intermediate network device. TCP reaching the TLS ClientHello stage does not prove the remote TLS server received it, and an EOF alone does not identify who closed the flow.

**Phase 0 update**
- [x] Host-side DNS-bypassed HTTPS + SNI + certificate verification succeeds (HTTP 200).
- [x] Agent namespace DNS-bypassed TLS + SNI test reproduces EOF before peer certificate.
- [ ] Determine whether Mihomo receives/routes the flow and which outbound is selected; correlate with Mihomo logs and runtime API/config without changing production state.
- [ ] Obtain packet-level evidence or equivalent per-flow telemetry at the Agent TUN/egress boundary.
- [ ] Verify WebSocket path and lifecycle behavior.
- [ ] Verify IPv6 route-exclusion behavior against pinned Mihomo version.
- [ ] Complete Phase 0 acceptance.

No Agent config, host firewall, route, Docker setting, or service was changed. No restart, installation, image publication, or deployment was performed. Phase 0 remains PARTIAL; do not start Phase 1 implementation yet.


### 13.13 Mihomo connection log identifies the immediate reject rule — 2026-12-26

The Agent container log captured during the DNS-bypassed namespace TLS test contains three matching events:

- `[TCP] 198.18.0.1:45626 --> 109.176.19.70:443 match Match using REJECT`
- `[TCP] 198.18.0.1:57828 --> 109.176.19.70:443 match Match using REJECT`
- `[TCP] 198.18.0.1:57842 --> 109.176.19.70:443 match Match using REJECT`

This is direct evidence that Mihomo observed the tested TCP flows and selected the terminal `MATCH` rule with `REJECT`. It explains the TLS EOF for this diagnostic flow more specifically than the earlier network-path hypothesis: the immediate local action is Mihomo policy rejection, not a certificate validation failure. The request was made with curl `--resolve` to pin the IP while preserving URL hostname/SNI; the rule log nevertheless shows `Match`, not the expected `DOMAIN-SUFFIX,v2net.cc,DIRECT` rule.

Important limitation: because `--resolve` bypassed DNS and connected to a literal destination address at the socket layer, this diagnostic alone does not establish what metadata Mihomo would have for an ordinary application request after successful hostname resolution, nor whether TLS sniffing is enabled/effective. The next audit must inspect the active TUN sniffing configuration and capture logs from a real hostname-based Agent control-plane attempt. Do not add a broad IP allowlist or weaken the terminal REJECT as a workaround.

Mihomo REST API `GET /version` returned `{"message":"Unauthorized"}`; unauthenticated `/proxies`, `/rules`, and `/connections` reads therefore yielded no usable data. No attempt was made to bypass authentication or change the API secret.

**Phase 0 update**
- [x] Confirm Mihomo receives the diagnostic TCP flows and explicitly rejects them via terminal `MATCH,REJECT`.
- [ ] Determine why the expected domain suffix rule is not selected for the diagnostic flow (hostname metadata / TLS sniffing / rule order and active config).
- [ ] Capture a real hostname-based control-plane attempt after DNS is made observable, without changing production config during this audit.
- [ ] Inspect authenticated Mihomo API only through an already-authorized secret source; do not expose secrets in output.
- [ ] Verify WebSocket path/lifecycle and IPv6 route-exclusion behavior.
- [ ] Complete Phase 0 acceptance.

No production configuration, rule, firewall, route, Docker setting, or service was changed. Phase 0 remains PARTIAL; Phase 1 implementation is not started.



### 13.14 Source and test audit after Mihomo MATCH,REJECT evidence — 2026-12-26

The latest live Agent log showed the DNS-bypassed diagnostic TCP flows to 109.176.19.70:443 matching Mihomo's terminal `MATCH,REJECT`. A follow-up source audit on the tracking branch confirms this diagnostic behavior must be interpreted separately from the ordinary hostname-based control-plane path:

**Runtime interpretation**
- The diagnostic used `curl --resolve bind.v2net.cc:443:109.176.19.70`. It pins the socket destination IP while retaining TLS SNI and HTTP hostname. Mihomo logged the destination as an IP and selected `MATCH,REJECT`; the log proves local policy rejection for this diagnostic flow.
- A domain suffix rule is not guaranteed to match an IP-only flow merely because the TLS ClientHello contains SNI. Whether Mihomo can use SNI for rule matching depends on active sniffing configuration and the relevant rule behavior. Therefore this result does not prove that a normal hostname-resolved request will or will not match the suffix rule.
- The active Mihomo REST API returned Unauthorized. No attempt was made to bypass authentication or retrieve its secret.

**Confirmed source conflicts with locked decisions**
- Both `agent/default-config.yaml` and `agent/default-config-routeros.yaml` still include `v2net.cc`, `*.v2net.cc`, `+.v2net.cc`, and `bind.v2net.cc` in `fake-ip-filter`; the only permitted v2net entry is `*.v2net.cc`.
- `ensureV2NetDNSBootstrap()` in `agent/main.go` explicitly appends those four patterns. It therefore reintroduces forbidden entries even if templates are corrected.
- `ensureV2NetDirectRule()` explicitly generates `DOMAIN,<controller-host>,DIRECT` for a hostname controller URL, then generates `DOMAIN-SUFFIX,v2net.cc,DIRECT`. For bind.v2net.cc this recreates the prohibited exact rule.
- `ensureV2NetDNSBootstrapOnDisk()` in `agent/pre_service_commands.go` invokes both normalizers before services start. RouterOS config normalization also invokes both functions. Thus changing only YAML templates would not fix persisted configs or startup behavior.
- Existing `agent/main_test.go` tests assert the prohibited behavior: they expect `DOMAIN,bind.v2net.cc,DIRECT` and all four Fake-IP patterns. These tests must be rewritten alongside implementation, not treated as evidence that the locked policy is satisfied.
- The same audit confirms `agentControlPlaneResolver()` returns `net.DefaultResolver` for standard Linux; only RouterOS supports the explicit `S5M_ROUTEROS_CONTROL_DNS` override. HTTP and WebSocket clients use that resolver, but this does not establish independent routing: their sockets still use the namespace's ordinary routing policy.

**DNS versus routing conclusion**
- Live data-plane `nameserver: rcode://refused` with only `geosite:cn` nameserver-policy explains why an ordinary `bind.v2net.cc` DNS lookup is refused when no applicable policy resolver exists. The v2net DIRECT rule is a traffic-routing rule and cannot supply DNS resolution.
- The confirmed `MATCH,REJECT` event explains the IP-pinned diagnostic's immediate local rejection. It does not establish that the domain suffix rule was bypassed for a successful DNS-resolved hostname request.
- Do not add v2net-specific nameserver-policy, public DNS fallback, broad IP allowlists, or weaken terminal REJECT. Preserve fail-closed data-plane DNS and design control-plane DNS plus egress isolation as separate concerns.

**Phase 0 / batch sequencing**
- [x] Identify Mihomo's immediate MATCH,REJECT action for the IP-pinned diagnostic flow.
- [x] Trace the two forbidden normalization functions through Linux pre-service startup and RouterOS normalization.
- [x] Identify existing unit tests that encode the forbidden exact DIRECT rule and Fake-IP entries.
- [ ] Inspect active sniffing values and capture a normal hostname-based control-plane attempt without altering production state.
- [ ] Complete control-plane DNS and route isolation evidence, including TCP/TLS/HTTP/WebSocket behavior.
- [ ] Verify IPv6 route exclusion against the pinned Mihomo version.
- [ ] Complete Phase 0 acceptance before opening implementation batch PRs.

**Implementation batch identified, not started:** one linked PR should update both templates, both normalization functions, startup/RouterOS call paths as needed, and all affected tests together. It must preserve the single suffix DIRECT rule, the sole `*.v2net.cc` Fake-IP entry, data-plane DNS fail-closed behavior, RouterOS TUN-off boundary, and all existing unrelated rules. Do not merge until all five required CI jobs pass on the exact latest PR head SHA.

No source code, tests, live Agent config, firewall, route, Docker setting, or service was changed in this audit. No restart, image build/publication, deployment, or real-device acceptance was performed. Phase 0 remains PARTIAL; implementation has not started.
