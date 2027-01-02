# S5M Agent 主控域名解析与控制面网络隔离治理方案

> **本文件是本治理任务的唯一执行基线。** 后续相关审计、设计、代码修改、测试、PR 和验收必须遵循本文。任何偏离必须先在本 PR 中说明原因并取得用户明确确认。
>
> **生命周期约束：** 本 PR 是跨批次跟踪 PR。在本文全部任务完成、最终回归通过、残留检查完成并得到用户明确验收之前，必须保持 Open；不得提前关闭、合并或以“方案已记录”作为完成依据。

## 1. 修正后的目标（替代此前复杂方案）

本任务改为最小修复，只解决 Agent 主控域名解析和控制面连接故障：

1. 统一 v2net Fake-IP 与 DIRECT 规则。
2. 控制面 DNS 不依赖 Mihomo DNS。
3. 控制面 DNS、HTTP/HTTPS、WebSocket 连接绕过 Mihomo TUN；数据面仍由 Mihomo 管理。

不建设独立 DNS 子系统，不做复杂缓存/多级上游调度，不重构全套路由管理。控制面 resolver 复用现有 Agent 代码结构，增加满足故障修复所需的最小超时、有限重试和 A/AAAA 支持即可。

**核心边界：控制面直连，数据面继续由 Mihomo 管理。** 不得通过放宽 `MATCH,REJECT`、添加宽泛 IP 白名单或关闭 TLS 验证来绕过问题。

## 2. 范围与边界

- 唯一允许操作的仓库：`Tony855/S5M-Master`。
- 不操作其他仓库；不修改独立的 S5M-Server 仓库。
- 用户已明确要求：本轮仓库审计、缺陷修复、回归测试和 CI 验证统一在本 PR #674 中完成；不再拆分实施 PR。所有相关提交进入本 PR 分支，最终结果以本 PR 最新 head SHA 为准。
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
  - "+.v2net.cc"
  - "geosite:private"
```

明确禁止重新加入：

- `v2net.cc`
- `*.v2net.cc`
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
    - "+.v2net.cc"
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

## 7. 最小控制面隔离要求（替代旧复杂架构）

### 7.1 DNS

- 控制面解析不得调用 Mihomo DNS `127.0.0.1:5353`。
- 使用 Agent 容器现有系统 DNS 入口，但必须同时确保 DNS 请求本身不被 TUN DNS hijack 截获。
- 支持 A/AAAA、合理超时和有限重试；不建设独立 DNS 守护进程、多级缓存、健康调度或复杂故障切换系统。
- 不得把系统 resolver 名义上的独立误认为网络路径已经独立。

### 7.2 控制面连接

- 控制面 DNS、HTTP/HTTPS、WebSocket 统一走容器普通网络出口，不进入 Mihomo TUN。
- 优先复用现有容器 `eth0` / 默认网关及现有权限；具体实现须根据当前 policy rules、路由表和 socket mark 冲突审计确定。
- 若现有容器权限无法实现该路径，不得擅自增加 capabilities、privileged、host network 或修改宿主机防火墙；先报告最小必要部署边界并取得用户确认。
- TLS 证书链、hostname 和 SNI 验证必须保持开启；不得使用 `InsecureSkipVerify`。
- 不改普通代理流量路径，不放宽 Mihomo `MATCH,REJECT`。

### 7.3 RouterOS

- RouterOS TUN 仍默认关闭。
- 不把 Linux Docker/TUN bypass 路由实现直接照搬到 RouterOS。
- 仅在其现有网络模型内复用控制面 resolver/连接接口；若需额外权限或网络改动，先报告，不擅自扩大范围。

### 7.4 不实施的旧设计

取消独立 DNS 子系统、多级缓存与上游调度、动态路由刷新架构、复杂多阶段隔离重构、额外守护进程及无证据的部署权限扩张。

## 8. 最小源码核对清单

只核对确定修复所需的代码路径：

1. `agent/default-config.yaml` 与 `agent/default-config-routeros.yaml`：Fake-IP 和 v2net DIRECT 规则。
2. `agent/main.go`：`ensureV2NetDNSBootstrap()`、`ensureV2NetDirectRule()` 及控制面 resolver。
3. `agent/pre_service_commands.go`：启动前归一化调用。
4. Agent HTTP Transport/DialContext 与 WebSocket dialer：DNS、socket 出口是否共用并绕过 TUN。
5. Mihomo TUN policy rules、DNS hijack、当前容器路由及 Docker 权限：确认最小直连方式是否可行。
6. RouterOS 对应 resolver/dialer 和 TUN-off 边界。
7. 上述路径对应的现有测试。

不重新审计与本故障无关的 Master 数据面 DNS 生成器；不重复审计已合并且没有新失败证据的工作。

## 9. 修正后的执行计划

### Batch 0 — 治理文档修正与最小核对

- [x] 已有现场证据记录：宿主机 DNS/TLS 正常、Agent DNS REFUSED、Agent 目标路由进入 Meta/table 2022、IP-pinned 诊断命中 Mihomo `MATCH,REJECT`。
- [x] 已定位 v2net 模板、启动归一化逻辑和相关测试中的规则冲突。
- [x] 更新本文件和 PR 描述，正式废止旧的复杂多阶段方案。
- [x] 完成源码调用链核对；控制面 DNS、HTTP/HTTPS、WebSocket 共用 eth0 绑定 socket 路径，RouterOS 不套用 Linux 绑定。运行时 DNS hijack/数据包路径验收仍列入 Batch 2，未经授权不执行。
- [x] 已确认实现使用现有 Agent NET_RAW 能力，不增加 capabilities、privileged 或宿主机权限；运行时行为仍待现场验收。

### Batch 1 — 单个最小实现 PR

<badge>已完成</badge>

- 实现 PR #675 已 squash 合并，merge commit `4ca2dbf21649f915663646c60e22318225a359a5`。
- 最新 PR head `d14c019e8f8d0ab424893df60e5c0a2f9aacad89` 的五项必需 CI 全部 success：Agent runtime、Native Server installer、PostgreSQL 17、Agent standard image、Agent RouterOS image。
- Stage/Promote skipped，按门禁约定接受；没有等待 main-push jobs。


一次性修改并测试：

- 两个 Agent 默认配置模板。
- `ensureV2NetDNSBootstrap()` 和 `ensureV2NetDirectRule()`，并确保启动前及 RouterOS 归一化不会重新引入违规项。
- 控制面 DNS 使用非 Mihomo DNS 路径。
- 控制面 HTTP/HTTPS/WebSocket 使用统一的 TUN-bypass 出口。
- 对应单元/集成测试。

规则必须严格保持：
- Fake-IP filter 的 v2net 项只允许 `+.v2net.cc`。
- v2net DIRECT 只允许一条 `DOMAIN-SUFFIX,v2net.cc,DIRECT`。
- 不加 v2net 专用 nameserver-policy。
- 数据面无授权代理时继续 `rcode://refused`。
- Mihomo `MATCH,REJECT` 不变。
- RouterOS TUN 默认关闭。

### Batch 2 — 验证与收尾

- [ ] 现场验证控制面 DNS 不经过 Mihomo DNS hijack（需部署新镜像/重启 Agent；当前未授权）。
- [ ] 现场验证控制面 TCP/TLS/HTTP/WebSocket 不进入 Meta TUN，TLS 校验正常（需部署新镜像/重启 Agent；当前未授权）。
- [ ] 现场验证普通代理流量仍由 Mihomo 接管（需运行时验收；当前未授权）。
- [ ] 现场验证 RouterOS TUN-off 和控制面连接边界（需目标 RouterOS 运行环境；当前未授权）。
- [ ] 现场验证首启、Mihomo 重启/配置更新、短暂断网后的控制面恢复（需运行时验收；当前未授权）。
- [x] 完成代码残留扫描及 PR 必需 CI 回归；生产容器实际配置残留检查仍待现场验收。

不得将文档修订、静态源码核对或单项测试描述为故障已修复。

## 10. 每批 PR 与 CI 门禁

- 本轮所有审计、代码修复、回归测试和 CI 验证均在本 PR #674 分支完成，不创建实施子 PR。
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
- [x] Phase 0 当前 main 源码和调用链静态审计。
- [ ] Phase 0 网络路由、capabilities 和真实 TCP/TLS 路径验证（只完成既有现场 IPv4 路由/能力证据；新代码部署后的真实路径未验证）。
- [x] Phase 1 Agent 模板/启动归一化实现及回归测试（PR #675）。
- [x] Phase 2 标准 Linux 控制面 DNS resolver socket 路径实现（PR #675）；现场 DNS 验收待完成。
- [x] Phase 3 标准 Linux 控制面 HTTP/HTTPS/WebSocket eth0 socket 绑定实现（PR #675）；现场路径验收待完成。
- [x] Phase 4 自动化启动/配置归一化相关回归覆盖已通过 Agent runtime CI；真实设备首启/重启/断网恢复待现场验收。
- [ ] Phase 5 五项必需 CI 已全部通过；生产运行时残留检查、现场验收和用户最终验收仍未完成。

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

Both contain Fake-IP filter entries `v2net.cc`, `*.v2net.cc`, `+.v2net.cc`, and `bind.v2net.cc`; only `+.v2net.cc` is permitted for this domain. Both also contain both `DOMAIN,bind.v2net.cc,DIRECT` and `DOMAIN-SUFFIX,v2net.cc,DIRECT`; only the suffix rule is permitted for v2net routing.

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

**H. RouterOS has a separate host/container network boundary; its control-plane DNS still defaults to system DNS.**

Files: `agent/routeros_config.go`, `agent/default-config-routeros.yaml`, `agent/Dockerfile.routeros`, `agent/routeros/cont-init.d/10-mihomo-config`, `agent/routeros_tun_capability.go`.

RouterOS host routing/firewall remain owned by RouterOS and must not receive Linux host route, nftables, or iptables changes. The Agent's Alpine container has its own Linux network namespace and may use Mihomo gVisor TUN only after a real `/dev/net/tun` + `TUNSETIFF` capability probe succeeds; runtime YAML and data-plane startup both fail closed when the probe fails. The RouterOS VETH/forwarding/IPv6/DNS policy path is still being implemented and is not yet complete. The control-plane resolver uses `S5M_ROUTEROS_CONTROL_DNS` only when explicitly set; otherwise it uses `net.DefaultResolver`. The RouterOS image sets `S5M_ROUTEROS=1`, but no dedicated resolver override was found in the inspected image environment.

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
- `fake-ip-filter` currently contains all of: `v2net.cc`, `*.v2net.cc`, `+.v2net.cc`, and `bind.v2net.cc`. This is a direct violation of the locked decision; only `+.v2net.cc` is allowed.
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


### 13.15 User-approved simplified repair plan — 2026-12-26

The user explicitly approved replacing the previous complex multi-phase architecture with a minimal repair plan. This section and the revised normative sections 1, 7, 8 and 9 supersede the earlier complex resolver/cache/failover/route-management design.

**Only three repair objectives remain:**
1. Normalize both Agent templates and all startup/RouterOS normalization paths so the v2net Fake-IP filter contains only `+.v2net.cc` (alongside unrelated existing entries), and the sole v2net DIRECT rule is `DOMAIN-SUFFIX,v2net.cc,DIRECT`.
2. Resolve control-plane hostnames without using Mihomo DNS; use the existing container system DNS path only when it is proven not to be intercepted by Mihomo TUN DNS hijack. Keep implementation minimal: A/AAAA, bounded timeout and limited retry; no standalone DNS daemon or elaborate cache/upstream scheduler.
3. Keep Agent control-plane DNS, HTTP/HTTPS and WebSocket on the dedicated management VETH/main route, while forwarded LAN TCP/UDP traffic is steered through the Agent-managed Mihomo gVisor TUN. Preserve TLS verification, terminal `MATCH,REJECT`, and fail-closed behavior; do not install Linux host routes or firewall rules on the RouterOS host.

**Explicitly cancelled:** independent DNS subsystem, multi-level cache and resolver health scheduling, complex dynamic route refresh architecture, broad network-isolation redesign, extra daemon, broad IP allowlists, changes to Master data-plane DNS, Docker host-network/privileged changes, and unrelated features.

**Execution:** first finish only the minimal socket/DNS-path feasibility check; then one unified implementation PR covering templates, normalizers, resolver, HTTP/WebSocket dialers and tests. No production deployment, image publication or real-device acceptance. Merge only after all five required CI jobs succeed on the exact latest implementation PR head SHA.

**Status:** plan approval received; this documentation change does not mean code implementation or incident resolution has started/completed. Existing live evidence remains valid; Phase 0 is not to be expanded into the cancelled architecture audit.


### 13.16 Minimal source feasibility audit — 2026-12-26

Current `main` audited at `bb3b63f8d91824b80608ca52a86d90316d9234f4`; deployment script at the same main snapshot family was read at `4a98fe6269e18e15567d78ddde6bcd1dd6587359`.

**Existing control-plane code**
- `agentControlPlaneResolver()` returns `net.DefaultResolver` on standard Linux; only RouterOS may use its explicit `S5M_ROUTEROS_CONTROL_DNS` resolver override.
- `newAgentControlPlaneDialer()` sets timeout, keepalive and resolver, but no socket control/mark or interface binding. Therefore it does not bypass Linux policy routing/TUN.
- `newAgentHTTPClient()` uses `http.ProxyFromEnvironment`; environment proxy variables can alter the intended direct path and must not be allowed to silently redirect control-plane HTTP through a proxy.
- `newAgentWebSocketDialer()` shares the same ordinary `net.Dialer`, but likewise has no independent route selection.
- Existing code already has an 8-second DNS diagnostic timeout and a 10-second dial timeout; do not add a larger resolver framework.

**Existing deployment capability**
- `scripts/deploy-s5m-agent.sh` already adds `NET_ADMIN` and `NET_RAW` to the standard Linux Agent container and maps `/dev/net/tun`.
- This is evidence of the deployment script's configured capabilities, not a fresh proof of the current live container's effective capability set. Do not add capabilities.

**Minimal route feasibility still to verify**
- The observed live namespace policy routes ordinary non-DNS traffic through table 2022 / Meta; the existing main-table default route is suppressed by the current policy rule. A resolver change alone cannot bypass that route.
- A socket-marked control-plane path with one narrowly scoped in-container policy rule is a candidate, but is not approved as implemented until its routing behavior is verified against the live namespace rules and existing marks. No broad IP allowlist or host route changes are acceptable.
- Before implementation, one read-only route lookup is still needed to confirm the container's ordinary eth0 path and gateway: run `ip -4 route get 109.176.19.70 oif eth0` inside the Agent network namespace. This does not modify routes or configuration.

**Conclusion**
- The current resolver is system DNS but not network-isolated; current HTTP/WebSocket dialers are not TUN-bypassed. The minimal implementation must unify marked DNS and TCP sockets, not merely replace the resolver.
- No source code, test, runtime config, route, firewall, Docker setting or service was changed. This is a source audit only; implementation has not started.


### 13.17 Agent eth0 route lookup confirms in-container direct gateway — 2026-12-26

User executed inside the Agent network namespace:

```sh
PID=$(docker inspect -f '{{.State.Pid}}' s5m-agent)
nsenter -t "$PID" -n -- ip -4 route get 109.176.19.70 oif eth0
```

Observed result:

```text
109.176.19.70 via 172.17.0.1 dev eth0 src 172.17.0.2 uid 0
cache
```

This confirms the namespace main routing table can select the existing Docker bridge gateway and eth0 source when the output interface is constrained. It does not itself prove marked sockets use that path, nor does it validate IPv6. Combined with the previously captured default lookup via `198.18.0.2 dev Meta table 2022`, this supports a minimal in-container policy-routing exception for explicitly marked control-plane sockets, subject to automated tests and exact rule-priority verification.

No Docker network, route, firewall, container, service, or production configuration was changed by this diagnostic. This completes the read-only IPv4 route feasibility check; implementation and CI remain outstanding.


### 13.18 Unified implementation batch opened — 2026-12-26

The user asked to continue under PR #674 as the sole governance baseline and to batch the work. One unified implementation PR has been opened:

- PR #675: https://github.com/Tony855/S5M-Master/pull/675
- Branch: `fix/agent-control-plane-direct-egress`
- Head SHA at opening: `668fc7f8e49ff6150f820344261a7679e03f879f`
- Base: `main` at `f7b76cda566aa0d1b7a8178d67dd761036591316`

The batch currently changes only five files: both Agent default templates, `agent/main.go`, `agent/main_test.go`, and `agent/routeros_config_test.go`.

Implementation approach:
- Standard Linux Agent control-plane DNS uses Go's system resolver configuration with a custom Go resolver dial callback; DNS sockets are bound to the verified container uplink `eth0`.
- HTTP/HTTPS and WebSocket use the same control-plane dialer and bind sockets to `eth0`; environment proxy inheritance is disabled.
- Binding uses Linux `SO_BINDTODEVICE` and existing `NET_RAW`; no additional capability, host route, host firewall, Docker mode, or daemon is introduced. Socket-binding failure is fail-closed. Loopback connections are exempt.
- RouterOS keeps its existing resolver path and does not receive the Linux `eth0` binding. Existing TUN-off normalization remains in place.
- v2net Fake-IP normalization retains only `+.v2net.cc`; v2net nameserver-policy keys are removed; v2net DIRECT normalization retains only one `DOMAIN-SUFFIX,v2net.cc,DIRECT` rule.

Validation state at PR creation:
- GitHub reported exactly five check runs for the implementation head; all were `queued` at the time checked: Agent runtime, Native Server installer, PostgreSQL 17, Agent standard image, Agent RouterOS image.
- Combined commit status was `pending` with no legacy status entries.
- The local container could not resolve github.com for a local clone, so no local Go test result is claimed. GitHub Actions is the authoritative validation path for this batch.
- PR #675 remains Draft/Open. It must not be merged until all five required jobs succeed on its exact latest head SHA.

No production configuration, running container, route, firewall, service, image publication or real-device state was changed. This implementation is not yet considered verified or complete.


### 13.19 Static review after implementation commit — 2026-12-26

Latest implementation PR #675 head: `cca01ba601721f16d63a3fe2c8c7141cd517f71d`.

Static review confirms:
- Exactly five files are in the implementation PR; no Master data-plane DNS generator, Docker deployment file, host firewall, or route file was changed.
- Standard and RouterOS Agent templates no longer contain the redundant exact bind DIRECT rule or the root/plus/bind Fake-IP entries.
- Agent startup normalization now canonicalizes v2net Fake-IP entries to `*.v2net.cc`, removes v2net nameserver-policy keys, and canonicalizes v2net DIRECT rules to one suffix rule.
- Control-plane DNS uses the Go resolver with a custom socket dial path bound to `eth0` on standard Linux. HTTP and WebSocket share the bound dialer and do not inherit environment proxies. RouterOS is excluded from Linux interface binding; loopback sockets are exempt.
- The implementation uses existing `NET_RAW` only; no new capability or host-level change is introduced. The previously captured effective capability mask `0xa80435fb` includes bit 13 (`CAP_NET_RAW`).
- The current source has one `changed := false` declaration in the DNS normalizer; static scan found no old v2net Fake-IP pattern list or generated exact bind DIRECT rule in `agent/main.go`.

CI on the exact latest head `cca01ba...` is not complete: standard and RouterOS image jobs are in progress; the Installer Validation workflow is pending and has not exposed its jobs yet. No five-job pass is claimed. Earlier check runs on prior head `668fc7f...` are obsolete and do not count.

The implementation PR remains Draft/Open. Do not merge, publish images, deploy, or perform live-device acceptance until all five required jobs are visible and successful on the exact latest head SHA, followed by the agreed review. No production Agent configuration or running service has been changed.


### 13.20 CI regression feedback and corrected test expectations — 2026-12-26

The first implementation head `668fc7f8e49ff6150f820344261a7679e03f879f` produced an Agent runtime test failure. The failure log identified four stale expectations, not a reason to restore the old rule set:

1. `TestAgentFirstBootDNSDefaultsMatchMasterFailClosedBaseline` compared the updated Agent template against a stale Master testdata fixture and still required `+.v2net.cc`.
2. `TestSetCentralRouteExclusionsKeepsCurrentManagedCIDRWithoutChange` used a legacy Fake-IP filter and exact bind rule, so its fixture was no longer a canonical idempotence case.
3. `TestSetCentralRouteExclusionsInstallsDNSBootstrapBeforeLookup` still required the removed exact bind DIRECT rule.
4. `TestPreServiceCommandsAreHandledWithoutEnteringAgentLoop` still required an exact external controller hostname DIRECT rule, which is no longer needed because control-plane sockets bypass TUN.

All four test expectations were updated in the implementation branch; the testdata fixture now byte-matches `agent/default-config.yaml`. No Master production template or data-plane DNS generator was changed.

Latest implementation head after these test corrections: `bc70752448039e1f5abff0fce1ef5f618f274a4a`.
- PR #675: https://github.com/Tony855/S5M-Master/pull/675 (Draft/Open).
- Latest head's Installer Validation and Agent image workflows have been created but are pending behind the earlier Installer Validation run. No latest-head check is yet successful or complete.
- Earlier head failures are recorded as diagnostic feedback only; they are not accepted as final validation.
- No merge, image publication, production deployment, or real-device test has occurred.


### 13.21 Implementation PR merged after all five required checks passed — 2026-12-26

Implementation PR #675 was merged by squash after verifying every required check on the exact final PR head SHA.

- PR: https://github.com/Tony855/S5M-Master/pull/675
- Final PR head SHA: `d14c019e8f8d0ab424893df60e5c0a2f9aacad89`
- Merge commit on main: `4ca2dbf21649f915663646c60e22318225a359a5`
- Merge result: GitHub confirmed `merged=true`.

Required checks on the exact final head:
1. Agent runtime — success
2. Native Server installer — success
3. PostgreSQL 17 — success
4. Agent standard image — success
5. Agent RouterOS image — success

Stage/Promote were skipped as permitted. No main-push jobs were awaited or checked.

**Code status:** the simplified repair batch is merged. Both Agent templates and startup normalization now enforce the canonical v2net entries; standard Linux control-plane DNS, HTTP/HTTPS and WebSocket use the existing eth0-bound socket path; RouterOS retains its own resolver behavior and TUN-off boundary.

**Operational status:** no image was published, no Agent container was restarted, no production configuration/route/firewall was changed, and no live post-merge network acceptance was performed. Therefore this is a merged code repair, not a claim that the production incident has been verified resolved. The operational rollout/acceptance remains intentionally outstanding and requires a separately authorized deployment step.

PR #674 remains the sole governance baseline and remains Draft/Open pending the user's explicit acceptance of the overall result and any separately authorized operational verification.


### 13.22 Post-merge governance status and next authorized boundary — 2026-12-26

The post-merge repository audit confirms that `main` is exactly at merge commit `4ca2dbf21649f915663646c60e22318225a359a5` (comparison against the merge commit: identical; no unreviewed commits or extra files since merge at audit time). PR #675 is merged. Its merged diff is limited to the two Agent default templates, Agent runtime/normalization code, related Agent tests, and the Master-side Agent default-config test fixture. No production Master data-plane DNS generator, deployment script, Docker network definition, host route, firewall or release workflow was changed by this batch.

**Current task state:** implementation and five required CI jobs are complete. The remaining work is exclusively runtime/operational acceptance: DNS not intercepted by Mihomo DNS hijack; TCP/TLS/HTTP/WebSocket bypassing Meta TUN with certificate verification intact; ordinary proxy traffic remaining under Mihomo; RouterOS TUN-off boundary; startup/config-update/restart/temporary-network-loss recovery; and deployed-config residue inspection.



Static residue review of the eight merged files additionally confirms:
- Both shipped Agent YAML templates contain only the approved `*.v2net.cc` Fake-IP entry and one `DOMAIN-SUFFIX,v2net.cc,DIRECT` rule; their terminal `MATCH,REJECT` remains intact.
- No v2net-specific nameserver-policy entry exists in either shipped template. The legacy forbidden strings in Go tests are intentional negative-test inputs, not shipped defaults.
- No `InsecureSkipVerify: true` or `ProxyFromEnvironment` remains in the touched control-plane implementation path.
- SmartDNS text found in the touched templates is a comment explicitly stating there is no SmartDNS dependency; test references are negative residue assertions. No SmartDNS service or runtime dependency was introduced.
- This is a static repository scan only; it does not replace inspection of the deployed container's effective config or packet path.

**Authorization boundary:** user has not authorized image publication, production deployment, Agent container restart, or real-device acceptance. Therefore do not start any of these actions. Do not close PR #674. Continue with read-only repository-side checks only until explicit authorization is provided. The incident must not be described as resolved solely because code and CI are merged/passing.

## 14. Implementation follow-up and authoritative current state — 2026-12-27

本节为当前状态的权威更新；如前文初始计划、Phase 0 历史审计或早期模板示例与本节冲突，以本节及当前 `main` 为准。第 13 节是历史静态审计记录，不代表当前源码仍存在相同问题。

### 14.1 Merged implementation batches

- **PR #675** — control-plane DNS/socket egress isolation implementation. Merge commit: `4ca2dbf21649f915663646c60e22318225a359a5`. Five required CI checks passed on final PR head `d14c019e8f8d0ab424893df60e5c0a2f9aacad89`.
- **PR #682** — RouterOS DNS refresh failure and stale Apply generation correction. Merge commit: `55a14fc8917c630c8cf7376f242d514e917d732a`.
- **PR #687** — Mihomo template management and DNS policy normalization. Merge commit: `01a23f0be40f8fc7456359247573827062843dea`.

Do not reimplement these merged changes without new failing evidence. The PR merge and CI results establish source integration, not successful live-device incident resolution.

### 14.2 Final v2net policy (supersedes Sections 4.1, 4.2, 6 examples and historical statements that conflict)

The only permitted v2net Fake-IP exception is:

```yaml
fake-ip-filter:
  - "+.v2net.cc"
```

The only permitted v2net DIRECT rule is:

```yaml
rules:
  - DOMAIN-SUFFIX,v2net.cc,DIRECT
```

Do not add the root-domain Fake-IP exception `v2net.cc`, wildcard `*.v2net.cc`, exact `bind.v2net.cc` exception, or v2net-specific `nameserver-policy`. Do not duplicate the suffix DIRECT rule with a bind-specific DOMAIN rule. These rules are independent: Fake-IP filtering controls synthetic answers; the DIRECT rule controls Mihomo routing.

### 14.3 Current source review

On current `main`, the reviewed paths show:

- `agent/default-config.yaml` and `agent/default-config-routeros.yaml` use `+.v2net.cc` and one `DOMAIN-SUFFIX,v2net.cc,DIRECT` rule.
- `ensureV2NetDNSBootstrap()` removes legacy v2net nameserver-policy keys, normalizes the Fake-IP exception, and enforces the DNS bootstrap policy.
- `ensureV2NetDirectRule()` removes v2net-specific exact/suffix DIRECT duplicates and inserts the single suffix rule.
- Linux control-plane resolver and HTTP/WebSocket dialers use the dedicated control-plane socket path with Linux interface binding; RouterOS retains its separate resolver behavior and TUN-off boundary.
- PR #682 addresses RouterOS refresh behavior; PR #687 is the final source of truth for the v2net template rules.

These are source-level findings only. They do not prove the deployed container's actual DNS hijack, route, TCP/TLS, or WebSocket packet paths.

### 14.4 Remaining acceptance gates

- [ ] Verify the deployed Agent DNS requests do not enter Mihomo DNS hijack.
- [ ] Verify control-plane DNS, TCP/TLS, HTTP and WebSocket remain outside Mihomo TUN, with certificate and hostname verification enabled.
- [ ] Verify ordinary proxy traffic remains under Mihomo policy and data-plane fail-closed behavior is unchanged.
- [ ] Verify RouterOS TUN-off and control-plane resolver/connection behavior on a real RouterOS runtime.
- [ ] Verify startup, Mihomo restart, config apply/update, transient network loss and recovery.
- [ ] Inspect the deployed persistent config and runtime for legacy v2net rule residue.
- [ ] Record actual runtime evidence and obtain the user's explicit acceptance.

No production deployment, image publication, container restart, host firewall/route change, or live-device acceptance has been performed as part of this documentation update. PR #674 must remain Draft/Open until the outstanding gates are completed and explicitly accepted.


## 15. 当前完整治理方案与后续执行台账 — 2026-12-27

> 本节是当前后续执行的权威计划。此前章节保留为历史证据；如有冲突，以本节、当前 main 源码和最新用户明确决策为准。PR #674 是唯一治理基线。所有相关审计、方案更新、验证记录均回写本文件及 PR #674。

### 15.1 总体目标与配置架构

建立清晰、单一、可追踪的 Agent 配置生成与网络职责边界，避免默认模板、Master 动态生成、设备配置和 Agent 启动归一化相互覆盖。

1. 默认模板：只提供平台适配后的公共运行配置底座，不保存设备身份、密钥、代理节点、出口授权、来源地址分流等动态数据。
2. Master 管理的设备配置：按设备读取授权代理、来源 IP/CIDR 分配、代理模式、设备 Secret、DNS 设置及平台信息，生成每台设备的最终候选配置。
3. 最终配置：公共模板配置 + Master 管理的动态配置 + 设备专属配置合成；独立配置模式不继承默认模板。
4. Apply 生命周期：所有来源统一进入配置校验、保存、Apply 快照、Generation、ACK、Activation、失败回执及 Locked/fail-closed 状态流程。不得由模板应用或回滚绕过统一 Apply 管线。
5. 模板更新：管理员修改默认模板后，手动选择目标设备，批量为每台设备重新生成最终配置并 Apply；不自动影响设备。独立配置设备不参与模板批量应用。每台设备分别记录成功或失败，不能以批次总体成功掩盖单设备失败。
6. 平台差异：Linux 与 RouterOS 使用各自兼容的运行参数。Linux TUN/DNS hijack 行为不得无差别复制到 RouterOS；RouterOS 默认 TUN 关闭。

### 15.2 配置职责边界

| 配置内容 | 唯一职责来源 | 默认模板 |
|---|---|---|
| log-level、find-process-mode、ipv6、profile | 公共运行模板 | 是 |\n| mode / routing mode | Master 按设备的代理模式设置 | 否 |\n| allow-lan、external-controller loopback、安全 catch-all | 系统强制安全不变量 | 不允许模板覆盖 |
| DNS enable/listen/Fake-IP 模式与地址池 | 公共模板并保留平台差异 | 是 |
| Fake-IP v2net 排除项 | 系统统一归一化 | 不允许模板覆盖 |
| v2net DIRECT 路由规则 | Master/Agent 统一归一化 | 不允许模板重复定义 |
| Mihomo API Secret | 每台设备独立生成/保存 | 否 |
| proxies、proxy-groups、出口规则 | Master 按授权动态生成 | 否 |
| 设备来源 IP/CIDR 分流 | 设备与代理授权分配关系 | 否 |
| Bootstrap DNS | Master 的 bootstrap_dns 设置；首启模板只作启动 fallback | 否 |
| 普通 DoH/DoT DNS 上游及 #PROXY | Master DNS 策略与有效代理授权 | 否 |
| DNS 劫持 | 平台运行模式 | Linux TUN 专属 |
| Agent 自身解析主控域名 | Agent 控制面系统 resolver | 否 |

禁止默认模板存放设备 Secret、代理出口、设备来源 CIDR、控制面域名 DIRECT 例外、Bootstrap DNS 和普通 DNS 上游。不要让完整模板 YAML 覆盖 Master 动态生成的数据。

### 15.3 DNS 四条链路及规则

必须严格区分以下链路：

1. Bootstrap DNS：解析 DoH 上游域名和代理节点服务器域名，避免解析依赖代理连接。Master 设置 bootstrap_dns 是 Master 生成配置的运行时来源；default-nameserver 与 proxy-server-nameserver 是不同职责，可使用同一组经校验的字面 IP DoT 地址。
2. 普通客户端 DNS：由 Mihomo DNS 处理。存在已授权 PROXY 出口时，普通加密 DoH/DoT 上游必须经 #PROXY；无有效代理时 nameserver 必须为 rcode://refused，不允许 DIRECT、明文 DNS 或系统 DNS fallback。
3. DNS 劫持：Linux TUN 接管客户端 53 端口并交给 Mihomo DNS；RouterOS 默认 TUN 关闭，不套用 Linux 劫持配置。
4. Agent 控制面 DNS：Agent 自身解析 Master 域名，使用系统 resolver/控制面 socket 路径；不得依赖 Mihomo 127.0.0.1:5353。DNS socket 和控制面 TCP/TLS/HTTP/WebSocket 必须验证实际出口不经过 Mihomo TUN。

域名规则是强制约束，不得改写：

```yaml
fake-ip-filter:
  - "+.v2net.cc"
rules:
  - DOMAIN-SUFFIX,v2net.cc,DIRECT
```

不允许增加 v2net.cc 根域、*.v2net.cc、bind.v2net.cc 单独 Fake-IP 项；不允许增加 DOMAIN,bind.v2net.cc,DIRECT；不允许增加 v2net 专属 nameserver-policy。Fake-IP 排除不等于存在真实 DNS 上游，DIRECT 路由也不负责 DNS 查询。

### 15.4 本轮新增的 DNS 缺口与修复方向

当前 main 静态审计（2026-12-27）确认：

- Linux 与 RouterOS 默认模板的普通 dns.nameserver 是 rcode://refused。
- 默认 nameserver-policy 只有 geosite:cn 的 DoH 上游。
- mihomodns.ApplyWithBootstrap() 保留显式 rcode://refused；有 PROXY 时仅把现有 nameserver-policy 上游追加 #PROXY；proxyRoutedPolicy() 删除 v2net 域名 policy。
- 因此 bind.v2net.cc 被排除 Fake-IP 后，若未命中其他显式 nameserver-policy，仍可能落到 rcode://refused。Fake-IP filter 不会自动提供真实解析器；default-nameserver 只用于 DNS 上游自身域名解析，不是普通域名兜底。
- Agent 自身系统 resolver 与客户端 Mihomo DNS 是两条不同链路。控制面连接成功不能证明客户端 Mihomo DNS 正常。

修复方向：

1. 有有效且已授权 PROXY 出口时，为普通 nameserver 配置 Master 管理的默认加密 DoH 上游池，统一追加 #PROXY，作为未命中专用 nameserver-policy 的默认解析路径；保留已有显式策略（例如 geosite:cn）。
2. 无可用 PROXY 时继续使用唯一 rcode://refused，并清除会绕过代理策略的 fallback/fallback-filter 和不适用 policy；不得新增 DIRECT 或明文回退。
3. Bootstrap DNS 仍只负责解析上游/代理服务器域名，不得拿来填充普通 nameserver 兜底。
4. 不为 v2net.cc 添加专属 DNS policy；bind.v2net.cc 应通过普通默认加密 DNS 上游获得真实 IP，路由再由唯一 DOMAIN-SUFFIX 规则决定。
5. 对普通 DNS 上游的选取、Master 设置字段、缺省值、代理组引用及配置校验做完整调用链审计；不得在未确认可用性前擅自把候选国外 DNS 服务写入正式默认值。

### 15.5 Bootstrap DNS 默认值治理

- Master 设备配置生成以 settings[bootstrap_dns] 为唯一运行时来源，经 ParseBootstrapResolvers 校验后注入 default-nameserver 与 proxy-server-nameserver。
- mihomodns 包内 defaultBootstrapResolvers 只作为 Master 设置为空时的集中 fallback，不应形成多份彼此独立的业务默认值。
- configgen.go 的 baseTemplate 不应再维护一份看似生效、实际随后被覆盖的重复 Bootstrap DNS 值；若保留占位必须明确为非权威占位并有测试。
- Agent Linux/RouterOS 首启模板中的 Bootstrap DNS 只用于未注册/未获批前的启动阶段；Master 配置获批后由 Master 设置接管。必须通过测试覆盖首启、配置审批和后续 Apply 的切换。
- 不把 Bootstrap DNS 与普通 nameserver、系统 resolver 混用；不把 6053/6054 SmartDNS 监听作为任何引导依赖。

### 15.6 分批执行计划（按顺序，不跳步）

#### Batch A — 基线与完整调用链审计（静态调用链已完成；Core 行为转 Batch B）

- [x] 以当前 main SHA `01a23f0be40f8fc7456359247573827062843dea` 为准复核 Mihomo DNS 生成、ApplyWithBootstrap、默认模板及 v2net 规则。
- [x] 将 bind.v2net.cc 普通 DNS 上游缺口和初步方案写入 #674；本次进一步修正其适用条件，详见 15.9。
- [x] 完成 Master DNS 设置 UI/API/存储/校验到配置生成的完整静态调用链审计；确认 `bootstrap_dns` 有管理员 API，但当前管理后台没有对应设置控件。
- [x] 追踪普通 nameserver 默认值与 nameserver-policy 的来源、覆盖顺序、无代理/有代理分支及设备 YAML 合并后的二次归一化。
- [x] 确认 Agent 镜像锁定 Mihomo Core `v1.19.31`（Linux 与 RouterOS Dockerfile）；DNS policy 匹配、Fake-IP 排除后的实际查询和 `rcode://refused` 运行语义留给 Batch B 用该版本实测。
- [x] 对照 Linux/RouterOS 首启模板、Master 生成配置、设备已保存 YAML 和 Apply 候选重建的优先级。
- [x] 形成字段级唯一来源表和静态缺陷清单；本批只读，未修改业务代码。

#### Batch B — 固定版本 Mihomo DNS 集成验证

- [跳过] 使用仓库锁定的 Mihomo Core 版本加载当前实际生成配置。
- [跳过] 验证 bind.v2net.cc 命中 +.v2net.cc Fake-IP 排除后会发起真实 DNS 查询。
- [跳过] 验证 bind.v2net.cc 未命中 geosite:cn 时使用默认 nameserver，而不是 default-nameserver。
- [跳过] 验证有 PROXY 时默认 DoH 上游实际经 #PROXY，且返回真实 IP。
- [跳过] 验证无有效 PROXY 时拒绝解析，不发生 DIRECT、明文 DNS 或 fallback 泄漏。
- [跳过] 分别验证 Linux TUN DNS hijack 与 RouterOS TUN-off 配置。
- [跳过] 将真实 Core 测试固定为自动化回归；该批不作为当前执行门槛。

#### Batch C — 统一 DNS 配置来源与生成逻辑

- [x] 将普通 DNS 默认加密上游纳入 Master DNS 设置的明确策略和校验。
- [x] 有有效代理时生成默认 nameserver 的 #PROXY 加密上游；保留显式 nameserver-policy 优先策略。
- [x] 无有效代理时保持 nameserver=[rcode://refused]，移除所有绕过策略的 fallback/policy。
- [x] 将 Bootstrap DNS 运行时来源统一为 Master bootstrap_dns；清理无意义的重复硬编码来源。
- [x] 保留 Agent 首启 Bootstrap DNS fallback，并明确只在首启阶段使用。
- [x] 确保 v2net Fake-IP 与 DIRECT 规则严格符合唯一规则，不生成 v2net 专属 nameserver-policy。
- [x] 复核 Linux/RouterOS runtime capability 约束；RouterOS 交付前强制关闭 TUN 及 Linux 专属路由/DNS hijack 字段，Agent runtime CI 通过。

#### Batch D — 默认模板与设备配置架构收敛

- [ ] 默认模板只保存公共配置，不包含 Secret、代理、授权、来源 CIDR、DNS 上游等设备动态内容。
- [ ] 每台 Agent 选择一个默认模板；允许设备选择独立配置模式。
- [ ] 设备最终配置按公共模板 + Master 动态策略 + 设备专属参数合成；独立配置不继承默认模板。
- [ ] 模板修改后仅由管理员手动选择设备批量应用，不自动推送全部设备。
- [ ] 批量应用对每台设备独立生成候选配置、校验、快照、Apply 和结果记录。
- [ ] 模板应用、普通保存、模板回滚共用统一配置写入与 Apply 生命周期；不得绕过 Generation/ACK/Activation/Locked。
- [ ] Secret 必须按设备隔离；不得把一个模板 Secret 复制给多台设备。
- [ ] 独立配置设备不参与默认模板批量更新。

#### Batch E — 全面回归与 CI

- [ ] 单元测试覆盖 DNS 默认值、上游策略、Bootstrap 注入、代理可用/不可用、Fake-IP、v2net DIRECT、平台差异。
- [跳过] Mihomo Core 集成测试覆盖真实解析、PROXY 出口、拒绝路径及 DNS hijack 行为；按用户决定不运行，风险见 15.12。
- [ ] 配置管理测试覆盖模板选择、独立配置、批量应用、单设备失败隔离、回滚和 Apply 状态机。
- [ ] 运行 Batch D 完成后的相关 Go tests、Agent runtime tests、Server tests、配置生成/模板测试和仓库要求的完整 CI。
- [ ] 每次验证绑定最新 PR head SHA；不得用旧 SHA 的通过结果替代。
- [ ] 五项必需 CI 必须全部 success：Agent runtime、Native Server installer、PostgreSQL 17、Agent standard image、Agent RouterOS image。Stage/Promote 可 skipped；不等待 main push 的三个 jobs。
- [ ] 进行 SmartDNS 残留、旧 DNS 端口、重复默认值、违规域名规则及不兼容平台参数扫描。

#### Batch F — 运行时验收与最终关闭门槛

- [ ] 只有获得用户明确授权后，才安排镜像发布、部署、容器重启和真实设备验收。
- [ ] 验证 Agent 控制面 DNS、TCP/TLS、HTTP、WebSocket 不经过 Mihomo DNS/TUN，证书校验正常。
- [ ] 验证客户端普通 DNS 有代理时经加密代理上游，无代理时 fail-closed。
- [ ] 验证普通代理流量仍由 Mihomo 管理，MATCH,REJECT 未被放宽。
- [ ] 验证 Linux 首启、配置审批、Apply、Mihomo 重启、断网恢复。
- [ ] 验证 RouterOS 首启、TUN-off、DNS 与控制面路径。
- [ ] 检查真实设备持久配置及运行配置无旧规则、旧上游和 SmartDNS 残留。
- [ ] 汇总全部证据、遗留项和实际结果，取得用户明确最终验收。

### 15.7 执行纪律与禁止事项

- 唯一仓库：Tony855/S5M-Master；唯一治理基线：PR #674。不得转移到其他仓库或另建治理主线。
- 后续按本台账顺序执行，统一批量处理；每批开始前核对当前 main 与 PR head，完成后更新本文件和 #674。
- 本轮新增 DNS/模板工作在 #674 唯一治理分支中跟踪；如仓库协作机制要求独立代码 PR，必须明确回链 #674，且不能取代 #674 的唯一治理地位。不得重复实施已合并的 #675/#682/#687。
- 只修复有源码、测试或运行证据支持的问题；不堆叠新功能，不重复审计已合并且没有新失败证据的部分。
- 修改前先完成调用链和影响面审计；一批统一实现，不拆成大量零碎改动。
- 代码修改后先运行对应测试，再运行五项必需 CI；同一最新 head SHA 全部通过后才允许合并实施代码。
- 不等待 main push 的三个 jobs；不把 skipped 的 Stage/Promote 当失败。
- 未经用户明确授权，不发布镜像/Release、不部署生产、不修改生产配置/数据库/宿主机网络/防火墙、不重启 Agent、不执行真实设备验收。
- 不增加 SmartDNS，不引入新的 DNS 守护进程，不使用明文 DNS，不允许无代理 DNS DIRECT fallback，不放宽 Mihomo MATCH,REJECT。
- PR #674 必须保持 Draft/Open；全部台账任务、测试、CI、残留检查、运行时验收和用户明确验收完成前不得关闭或合并。

### 15.9 Batch A 静态调用链审计结果（2026-12-27）

本节以当前 main SHA `01a23f0be40f8fc7456359247573827062843dea` 为静态审计基线。相关源码均来自该 main。Batch A 只读完成；未修改业务代码、未运行 CI、未部署或操作真实设备。

#### 15.9.1 字段级唯一来源与调用链

| 配置项 | 当前唯一/实际来源 | 调用与覆盖路径 | 审计结论 |
|---|---|---|---|
| Bootstrap DNS | PostgreSQL `settings` 表中的 `bootstrap_dns` 键 | 管理员 `PUT /api/v1/settings` → `handleUpdateSettings` → `ParseBootstrapResolvers` 校验/规范化 → `Store.UpdateSettings`；生成配置时 `GetSettingsContext` → `ParseBootstrapResolvers` → `ApplyWithBootstrap` | API 可读写且要求管理员权限；当前 Web 管理后台没有 `bootstrap_dns` 控件，无法从现有 UI 管理此字段 |
| Bootstrap 空值默认 | `server/internal/mihomodns/dns.go` 的 `defaultBootstrapResolvers` | 设置为空时 `ParseBootstrapResolvers` 返回 `tls://223.5.5.5`、`tls://223.6.6.6` | 集中 fallback；不是普通客户端 DNS 上游 |
| Master 普通 nameserver 默认 | `server/internal/app/configgen.go` 的 `buildConfigFromProxiesWithMode` | 有已启用且被设备授权的代理出口时写入 Cloudflare/Google/Quad9 三个 DoH；无出口时写入 `rcode://refused` | 目前硬编码在生成器中，不是 Master 可配置策略 |
| nameserver-policy | Master 生成基础配置中的 `geosite:cn` → Ali DoH / DNSPod DoH | `mihomodns.ApplyWithBootstrap` 有代理时追加 `#PROXY`；无代理时删除 policy；v2net 专属 policy 被过滤 | 与普通 nameserver 分开；没有 v2net 专属 DNS policy |
| 最终 Bootstrap 字段 | Master `bootstrap_dns` 经过 `ParseBootstrapResolvers` 的结果 | 覆盖最终配置的 `default-nameserver` 和 `proxy-server-nameserver` | 两字段由同一 Master 设置注入，但职责仍不同 |
| 已保存设备 YAML | 每台设备 `node_configs.yaml_text` | `buildNodeConfigCandidateContext` 先合并设备 YAML 与当前授权代理生成结果，再重新执行 `ApplyWithBootstrap` 和 Agent 配置归一化；Apply 快照也使用此候选构建路径 | 设备 YAML 不会绕过最终受管 DNS 归一化；自定义 DNS 字段仍会参与候选合并 |
| 首启 Agent DNS | `agent/default-config.yaml` 与 `agent/default-config-routeros.yaml` | 未获批前使用镜像内首启配置；获批后的 Master Apply 候选替换其受管运行配置 | 首启 fallback 与 Master 运行时设置是两个阶段，不应合并成一个来源 |
| 管理后台 DNS 快捷设置 | `server/web/app.js` 与 `server/web/index.html` | 每台设备 YAML 编辑器的快捷设置；默认列表另行硬编码 Cloudflare/Google/Quad9 | 这是设备 YAML 编辑器，不是 Master 全局 DNS 设置；JS 默认值与后端生成器重复 |

#### 15.9.2 实际普通 DNS 分支（纠正此前过度概括）

1. **有可用代理出口的新生成配置：** `buildConfigFromProxiesWithMode` 生成三条默认 DoH；`ApplyWithBootstrap` 将普通 nameserver 和 geosite:cn policy 的加密上游追加 `#PROXY`。
2. **无可用代理出口：** 普通 nameserver 固定为 `rcode://refused`，nameserver-policy 被删除，fallback/fallback-filter 被删除；不会自动 DIRECT 或明文回退。
3. **已有设备 YAML 明确保存 `rcode://refused`：** `ApplyWithBootstrap` 将其视为显式拒绝哨兵，即使当前有代理也继续保留拒绝；这会使未命中其他 policy 的域名无法使用默认 DoH。
4. 因此，不能笼统声称 Master 所有生成配置的普通 nameserver 都是 `rcode://refused`。Agent 首启模板/无代理配置是拒绝默认；有授权代理的新生成 Master 配置则有三条 DoH。bind.v2net.cc 的静态风险主要出现在无代理，或设备已保存 YAML 仍带拒绝哨兵的场景。是否按 Mihomo 实际行为命中默认 nameserver，必须在 Batch B 实测。
5. `fake-ip-filter` 排除 `+.v2net.cc` 只决定不返回 Fake-IP；它不创建 DNS 上游。唯一 `DOMAIN-SUFFIX,v2net.cc,DIRECT` 是流量路由规则，不负责 DNS 查询。

#### 15.9.3 已确认的静态缺口

- `bootstrap_dns` 有后端 API、校验和数据库存储，但 `server/web/app.js` / `server/web/index.html` 没有对应 UI 字段；管理员无法通过当前管理页面维护 Master Bootstrap DNS。
- 普通默认 DoH 上游在 `configgen.go` 与设备配置编辑器 `app.js` 分别硬编码三条地址；没有统一 Master DNS 策略字段或统一校验来源。前端回归测试还明确锁定了这三条值。
- 当设备 YAML 中 `nameserver` 是 `rcode://refused` 时，前端快捷设置读取逻辑会把拒绝哨兵显示成三条 DoH 默认值；这是 UI 展示值与 YAML 实际值不一致。用户点击“应用基础设置到 YAML 草稿”后才会写入编辑器，后端 Apply 候选随后仍会执行受管 DNS 归一化。
- `configgen.go` 基础模板仍写有 223.5.5.5/223.6.6.6，但最终 Master 配置随后由 `ApplyWithBootstrap` 覆盖；这份基础模板值不是运行时权威来源，属于重复/易误读来源。
- 已有测试覆盖生成器有代理/无代理的字符串输出、DNS policy 的 #PROXY 追加、拒绝哨兵保留及 UI 默认列表；尚无固定 Mihomo Core 的真实 DNS 查询行为集成验证。

#### 15.9.4 Mihomo Core 固定版本与 Batch B 边界

- `agent/Dockerfile` 与 `agent/Dockerfile.routeros` 均固定 `MIHOMO_VERSION=v1.19.31`，并按架构校验下载资产 SHA-256。Batch B 必须使用 v1.19.31，不能用本机任意新版替代。
- Batch B 需实测：Fake-IP 排除后是否按真实域名查询；未命中 geosite:cn 的域名是否使用普通 nameserver；普通 DoH 的 `#PROXY` 是否真实走代理；`rcode://refused` 的最终行为；Linux TUN DNS hijack 与 RouterOS TUN-off 差异。
- 本次未改动任何业务代码；未触发 CI 或运行时部署。

#### 15.9.5 dev 分支普通明文 DNS 上游支持（2027-01-02）

本次实现将 Master 管理的 `mihomo_dns_nameservers` 从仅支持 DoH/DoT/DoQ 扩展为支持普通 DNS 与加密 DNS 混合配置：

1. 普通 IPv4/IPv6 字面地址默认按 Mihomo UDP DNS 使用；显式 `udp://IP:port` 和 `tcp://IP:port` 也受支持。明文 UDP/TCP 仅允许 IP 字面地址，拒绝主机名，避免 DNS bootstrap 循环。
2. DoH/DoT/DoQ 保留原有支持。普通 IP/UDP/TCP 上游默认生成 `#DIRECT`，加密上游默认生成 `#PROXY`；管理员可以显式指定 `#DIRECT` 或 `#PROXY`。
3. 设置 API 继续调用同一解析校验函数；配置生成和 Agent 候选配置生成均复用该函数，确保后台保存、配置预览和最终 Mihomo YAML 一致。
4. 管理后台 DNS 设置输入提示同步支持 IP、UDP、TCP、DoH、DoT、DoQ，并说明出口策略。Bootstrap DNS 仍独立限定为 `tls://` 字面 IP，不与普通客户端 DNS 混用。
5. 新增解析器校验、IPv4/IPv6、UDP/TCP、DIRECT/PROXY 路由单元测试；真实 Mihomo Core 集成测试新增本地可观测 UDP 与 TCP DNS 上游测试，验证请求确实到达 DIRECT resolver。
6. 不改变 fake-ip、`+.v2net.cc` 排除、`DOMAIN-SUFFIX,v2net.cc,DIRECT`、Bootstrap DNS 规则和无可用代理时的 REFUSED fail-closed 行为。

**验证状态：** 代码已提交到 `dev`；GitHub Actions 尚未对本次最新 HEAD 产生可用运行记录，因此不能标记 CI 通过。真实 Mihomo UDP/TCP 集成测试需在带固定 Core 的 CI job 执行后才能验收。

### 15.10 Batch B 真实 Mihomo Core 集成测试（2026-12-27）

Batch B 已建立真实 Core 集成测试入口并接入 PR CI；测试结果仍以最新 head SHA 对应的 GitHub Actions job 为准。未将测试代码已提交等同于验证通过。

#### 已新增

- `server/internal/app/mihomo_dns_integration_test.go`：
  - 要求 `S5M_MIHOMO_BIN` 指向真实 Mihomo，且版本输出必须包含 `v1.19.31`。
  - 直接调用 Master `buildConfigFromProxiesWithMode` 生成含授权代理出口的配置，并断言生成器提供三条当前 DoH 默认上游。
  - 使用本地 TLS DoH 测试端点和可观测 SOCKS5 转发器，将测试 DoH 地址替换为本地端点，再经 `mihomodns.ApplyWithBootstrap` 验证 `#PROXY` 路由。
  - 查询真实 `bind.v2net.cc` DNS 名称，断言 Mihomo 返回 DoH 测试端点提供的真实 A 记录 `203.0.113.42`，而非 Fake-IP；同时断言 DoH CONNECT 请求经过测试 SOCKS5 出口。
  - 无代理配置启动真实 Mihomo，断言 `rcode://refused` 返回 DNS REFUSED。
  - 核对 Linux 首启模板 TUN 默认开启、RouterOS 首启模板 TUN 默认关闭。
- `scripts/tests/mihomo-dns-core-integration.sh`：下载官方 Mihomo v1.19.31 Linux AMD64 compatible 资产，校验值与 `agent/Dockerfile` 中的 SHA-256 一致，再运行指定 Go 集成测试。
- `.github/workflows/mihomo-dns-core-integration.yml`：新增独立 PR CI job，权限仅 `contents: read`，不发布镜像、不部署设备；DNS 台账更新也会触发该 job。
- 当前治理分支已提交测试代码与工作流；必须等该 head SHA 的 job 结束并检查日志后才能标记通过。

#### 本测试的边界（不可过度宣称）

- 为避免 CI runner 上创建/接管系统 TUN，本次真实 DNS 查询测试会关闭测试进程的 TUN，只验证 Mihomo DNS 引擎、Fake-IP 排除、DoH 请求与 SOCKS5 代理出口。
- Linux TUN 开启与 RouterOS TUN 关闭目前只核对了首启模板默认值；尚未验证真实 TUN DNS hijack 数据路径。
- 为隔离默认 nameserver 路径，测试中移除了 `geosite:cn` nameserver-policy；该 policy 的匹配优先级/真实上游行为尚未通过本次集成测试覆盖。
- 当前测试覆盖无代理时的 REFUSED；设备已保存 YAML 在有代理时仍显式保留 `rcode://refused` 的 Core 行为还需补充独立用例。
- 尚未证明所有外部 DNS 运营商可用；本地 DoH 测试端点用于验证 Mihomo 的真实 DoH 请求路径，不代表外部服务的可用性。

#### CI 证据

- 最新一次提交后已触发 `Validate Mihomo DNS Core integration`、`Installer Validation`、`Build and publish S5M-Agent image` 与文档校验。
- 运行结果需绑定最终 head SHA；当前 job 尚未取得完成结论，不能标记成功。
- 当前执行容器没有 Docker CLI 且无法解析 `github.com`；真实 Core 的下载和运行交由上述 GitHub Actions job 执行。

#### Batch B 剩余动作

1. 读取最新 head SHA 的 Mihomo DNS Core job 日志，修复编译、配置或运行时测试失败。
2. 补充“有代理但设备 YAML 显式保留 `rcode://refused`”的真实 Core 用例。
3. 对 `geosite:cn` policy 设计可控数据源/匹配测试，验证 policy 优先级与其 `#PROXY` 出口。
4. 在不修改宿主机网络的前提下验证 Linux TUN DNS hijack 配置的 Core 接受性；真实 TUN 流量接管留待获授权的运行时验收。RouterOS 保持 TUN-off。
5. 同一最终 head SHA 上取得集成 job 完成成功，才将 Batch B 标记完成。

### 15.8 当前进度快照

| 阶段 | 状态 | 说明 |
|---|---|---|
| 历史控制面隔离实现 | 已合并 | #675/#682/#687 已合并；代码与 CI 不等于现场验收完成 |
| v2net 唯一规则 | 已完成源码核对 | 仅 +.v2net.cc 与 DOMAIN-SUFFIX,v2net.cc,DIRECT |
| bind.v2net.cc 普通 DNS 行为 | 风险为条件性 | 有代理的新生成配置含默认 DoH；无代理或设备 YAML 保留拒绝哨兵时仍可能拒绝，Batch B 实测 |
| Bootstrap DNS 来源 | Batch C 已收敛并通过 CI | Master `bootstrap_dns` 通过系统页/API/DB 注入；默认值统一，动态 IPv4/IPv6 直连规则由候选生成 |
| 普通 DNS 默认加密上游策略 | Batch C 已收敛并通过 CI | Master `mihomo_dns_nameservers` 统一维护；有代理时经 `#PROXY`，无代理拒绝解析 |
| 默认模板/设备配置架构收敛 | 方案已明确，未实现 | 等待 Batch D |
| Mihomo Core DNS 集成测试 | 用户决定跳过 | 不运行真实 Core 集成测试；具体未验证风险见 15.12，不计入当前 CI 门禁 |
| 生产/真实设备验收 | 未授权、未执行 | 必须另获明确授权 |

Batch A 静态调用链审计已完成。Batch B 的临时真实 Core 测试 harness 已按用户决定删除，Batch B 保持“跳过/未验证风险接受”。Batch C 的静态实现、Go/Node 回归和最新 head SHA CI 已通过；不据此宣称真实 Mihomo Core 或现场 DNS 解析行为已验证。

### 15.11 Batch B 首轮 CI 失败定位与修复（2026-12-27）

#### 首轮 CI 结果（治理分支提交 a562 前的测试版本）

首轮工作流对应 PR merge commit `7cdad1d2b682ec7656b493d49780982d0f6b2fc2`，其 head commit 为当时的测试提交 `f1a85a7a602d86c90fddc458b9134d942b196cb5`。检查结果：

| Workflow / Job | 结果 | 证据与结论 |
|---|---|---|
| Documentation validation | success | 文档入口链接检查通过 |
| Validate Mihomo DNS Core integration | failure | Go 编译错误，未运行真实 Mihomo DNS 查询 |
| Installer Validation — PostgreSQL 17 runner | failure | PostgreSQL 17 临时集群启动、角色和数据库创建成功；完整 Go 测试因同一 Go 编译错误失败 |
| Installer Validation — Agent runtime | success | Agent shell、Mihomo 生命周期、RouterOS 初始化及 SmartDNS 残留断言通过 |
| Installer Validation — Native Server installer | failure | 内嵌 Go tests 阶段因同一 Go 编译错误失败；前置 Shell、安装器契约及多数脚本检查通过 |
| Build and publish S5M-Agent image | success | standard 与 RouterOS 两个架构镜像构建验证成功；发布/Stage/Promote/Release 步骤均 skipped，未发布镜像 |

#### 根因

server/internal/app/mihomo_dns_integration_test.go 在 yaml.Marshal 后，变量 candidate 的类型为 []byte。随后代码将 mihomodns.ApplyWithBootstrap(...) 返回的 string 赋回 candidate，并继续把该变量传给 strings.Contains 和接收 string 的 runMihomoDNSAndAssert，造成编译错误：

- cannot use ApplyWithBootstrap return value (string) as []byte
- cannot use candidate ([]byte) as string in strings.Contains
- cannot use candidate ([]byte) as string in runMihomoDNSAndAssert

这三个报错解释了 Mihomo 集成 job 与两个 Go 测试入口的失败。现有证据不支持将其归因于 PostgreSQL 服务或安装器运行逻辑；PostgreSQL 17 测试集群本身启动成功。

#### 已实施修复

- 将 ApplyWithBootstrap 的返回值接收到独立的 candidateText string 变量。
- 后续 strings.Contains 与真实 Mihomo 启动断言统一使用 candidateText。
- 修复提交：a562c728ba5998923d42011d8e940c814b6f0d7c。
- 本次只修复集成测试的编译类型，不改业务 DNS 生成逻辑、PostgreSQL、安装器、镜像或生产配置。

#### 当前状态与下一步

- 修复提交后的 Mihomo Core 集成、Installer Validation、文档校验和镜像构建必须在新 head SHA 上重新执行；旧 SHA 的失败或通过结果都不能替代新 SHA 证据。
- 目前尚未取得修复后 CI 结果，因此不能标记该修复通过，也不能宣告 Batch B 完成。
- 新一轮 CI 通过编译后，继续补充保存的 rcode://refused 哨兵在有代理时的真实 Core 行为、geosite:cn policy 优先级/代理出口，以及 Linux TUN DNS hijack 配置接受性测试。
- PR #674 继续保持 Open / Draft；未合并、未发布镜像、未部署、未重启 Agent。


### 15.12 用户决定跳过 Batch B，转入 Batch C（2026-12-27）

用户明确指示“跳过”Batch B。该决定作为本项目执行授权记录：Batch B 不再继续补充测试、不等待其 CI，也不把未验证项目标记为通过。Batch B 状态为“用户决定跳过 / 未验证风险接受”，后续不得将其描述为已完成或已验证。

#### 清理动作

- 删除仅为 Batch B 引入的 `server/internal/app/mihomo_dns_integration_test.go`、`scripts/tests/mihomo-dns-core-integration.sh` 和 `.github/workflows/mihomo-dns-core-integration.yml`，避免保留未经实际运行验证的专用测试及额外 CI 门禁。
- 删除提交依次为：`325695666d963f704dc609c9046e37929c7e5f88`、`4e1a386315c41d91ff1524f61dd5f12422d8f14e`、`e8e044f7ce11b37d13d2d88b1c59f1c1109ce7ee`。
- 15.10 与 15.11 保留为历史记录，说明曾尝试建立测试、首轮 CI 编译失败及其修复；其后测试 harness 已按用户决定撤销。历史记录不代表测试通过。

#### 接受的未验证风险

- 未用真实 Mihomo v1.19.31 验证 Fake-IP 排除后的真实 DNS 查询、DoH 经 #PROXY 的实际出口及无代理 REFUSED 行为。
- 未验证设备已保存 YAML 保留 `rcode://refused` 且当前已有代理时的 Core 实际行为。
- 未验证 `geosite:cn` policy 的真实匹配优先级与代理出口。
- 未验证 Linux TUN DNS hijack 的实际流量路径；RouterOS TUN-off 仅保留既有模板静态审计结论。
- 因此不能声称 bind.v2net.cc 的客户端 DNS 解析已通过真实 Core 验证。后续若出现相关线上故障或新的明确要求，应重新打开对应验证，不得引用本次跳过作为通过证据。

#### 执行顺序调整

- Batch A：静态调用链审计，已完成。
- Batch B：用户决定跳过，未验证风险接受。
- Batch C：代码与静态审计已完成；Go/Node 回归、PostgreSQL 17、Agent runtime、Native installer、standard/RouterOS 镜像及文档检查均在同一 head SHA `d5db11c19a75e3db8c23fb2abbb51abf59efd218` 通过。真实 Mihomo Core 测试仍按用户决定跳过。
- Batch D：进入模板/设备配置架构审计；Batch E：仍需在后续最终 head 完成残留扫描和全量回归。五项必需 PR CI 不跳过；Batch B 专用真实 Core 集成 job 不再是门禁。

PR #674 继续保持 Open / Draft。跳过 Batch B 不等于允许跳过 Batch C、Batch D、Batch E 的常规测试与五项 CI，也不改变未经授权不得发布、部署、重启 Agent 或进行真实设备验收的限制。


### 15.13 Batch C DNS 配置来源审计与首轮收敛实现（2026-12-27）

#### 15.13.1 审计确认的问题

- 普通 DNS 默认 DoH 上游此前分别硬编码在 `server/internal/app/configgen.go` 和 `server/web/app.js`；前后端各自维护 Cloudflare、Google、Quad9 三条默认地址，存在来源重复。
- `server/internal/app/handlers.go` 已提供通用 GET/PUT settings API，支持 `bootstrap_dns` 校验和持久化；但管理页面没有读取/修改该字段的界面，且普通 DNS 上游没有对应 Master 设置键。
- 设备配置编辑器的“DNS 上游服务器”输入框把普通 DNS 默认上游作为每台设备 YAML 草稿字段维护；这与“Master 统一维护默认 DNS 策略”的目标冲突。
- `BuildConfigForMachineContext` 会先生成基础 YAML 并注入 Bootstrap DNS；`buildNodeConfigCandidateContext` 随后合并设备已保存 YAML，再次执行 DNS 归一化。只改基础生成器无法覆盖已保存 YAML 中的旧 nameserver 或 `rcode://refused`。
- 通用 settings PUT 已通过 `policyMutationMu` 与 Apply 快照串行化；变更时先设置 Agent 策略待复核门禁，保存后重新计算候选，不会自动覆盖设备 YAML 或自动 Apply。新的 Master DNS 设置复用此生命周期。

#### 15.13.2 统一配置模型

- 普通 DNS 默认加密上游的唯一设置键为 `mihomo_dns_nameservers`，默认值由 `server/internal/mihomodns/dns.go` 集中维护；允许 1–8 个 DoH/DoT/DoQ endpoint，拒绝明文 DNS、凭据和 `#DIRECT` 等出口片段。
- Bootstrap DNS 继续使用既有唯一键 `bootstrap_dns`，只接受 1–4 个 `tls://` 字面 IP；它只用于解析代理服务器及加密 DNS 上游域名，不作为普通客户端 DNS。最终候选同时根据该 IP 池动态生成 `IP-CIDR`/`IP-CIDR6,DIRECT,no-resolve` 例外，避免 Bootstrap 查询落入普通代理路由。
- `handleGetSettings` 返回两个字段的有效默认值，前端不再复制 DNS provider 默认地址。
- 有可用 PROXY 时，Master 的普通 nameserver 默认池在候选配置最终合并后覆盖旧设备 YAML 值，并统一追加 `#PROXY`；显式 `nameserver-policy` 仍保留并按既有逻辑追加 `#PROXY`。
- 没有可用 PROXY 或候选缺少托管 PROXY group 时，普通 nameserver 保持 `rcode://refused`，并移除 nameserver-policy、fallback 和 fallback-filter，不提供 DIRECT/明文回退。
- 设备配置页不再提供重复的普通 DNS 上游编辑框；TUN、DNS 模块开关和 IPv6 快捷设置继续按设备编辑。
- 管理员在“系统运维 → 主控 DNS 策略”统一修改普通 DNS 默认上游和 Bootstrap DNS。保存后设备进入待复核状态；管理员仍需按既有流程检查配置并单独 Apply。

#### 15.13.3 已提交的实现与测试

- `server/internal/mihomodns/dns.go`：集中普通 DNS 默认值；新增 DoH/DoT/DoQ 解析校验、有效默认值导出和 `ApplyWithDNSSettings`。
- `server/internal/app/configgen.go`：基础模板默认 fail-closed；Master DNS 设置注入普通 DNS 默认池；候选在合并已保存设备 YAML 后重新应用 Master DNS 与 Bootstrap DNS。
- `server/internal/app/handlers.go`：GET 返回两个 DNS 字段的有效默认值；PUT 校验并规范化 `mihomo_dns_nameservers`。
- `server/web/app.js` 与 `server/web/index.html`：新增 Master DNS 设置读取/保存和管理界面；删除设备级重复 nameserver 快捷编辑。
- `server/internal/mihomodns/dns_test.go`：新增默认值、加密 endpoint 校验、保存拒绝哨兵被 Master 默认覆盖、显式 policy 保留和无代理 fail-closed 单元测试。
- `server/internal/app/configgen_test.go`：覆盖设备 YAML 合并后由 Master nameserver 覆盖、Bootstrap 注入、policy 保留和无代理拒绝。
- `server/internal/app/handlers_test.go`：覆盖 GET 有效默认值、拒绝明文上游、合法设置规范化。
- `scripts/tests/config-yaml-quick-settings.test.js`：更新前端契约，确保 DNS 默认上游只在 Master 设置维护。
- 上述代码和测试已提交到治理分支；当前没有本地执行 Go/Node 测试的运行证据。必须以最新 head SHA 的 PR CI 为准。

#### 15.13.4 待验证与边界

- 需要检查 Go 编译、mihomodns 单元测试、配置生成测试、settings handler 测试、前端 quick-settings 回归和五项必需 PR CI。
- 真实 Mihomo Core 行为属于用户已决定跳过的 Batch B，不得在本节重新标记为通过。
- 需要检查自定义普通 DNS endpoint 的 hostname 连接是否按 Mihomo `#PROXY` selector 生效；本轮不声称有真实 Core 验证。
- DNS provider 的可用性、真实 TUN DNS hijack 和真实设备解析仍未验证。
- 当前 Batch C 状态：首轮实现已提交，测试/CI 待验证；如 CI 失败，先修复再进入 Batch D。


#### 15.13.5 Batch C 后续修正与最新验证基线

- 移除 `configgen.go` 基础模板中重复的 Bootstrap DNS IP；`default-nameserver` 与 `proxy-server-nameserver` 在基础模板中为空占位，最终由 `bootstrap_dns` 唯一注入。Agent 镜像首启模板仍保留其独立 bootstrap fallback。
- 候选配置回归用例改为设备已保存 `rcode://refused` 的真实合并场景，验证有代理时由 Master 普通 DNS 默认池覆盖旧拒绝哨兵；显式 `nameserver-policy` 仍保留。
- 普通 DNS endpoint scheme 统一小写规范化；系统页面 Bootstrap DNS placeholder 不再重复硬编码某个默认 IP。
- 前端系统页 WebSocket 重连会同时重新加载系统日志和 Master DNS 设置；对应 `dashboard-telemetry-freshness.test.js` 旧断言已更新为新行为。
- 首轮 Batch C CI 基线 head `f64fe127ef27df32773979914612621a682508d8`：Documentation validation success；Agent runtime success；standard/RouterOS image validation success（发布/Stage/Promote 均 skipped）；Native Server installer failure，日志定位为旧前端断言仍要求 `if (page.value === 'system') loadSystemLogs()` 单行形式，和新增系统页 DNS 设置加载代码块形式不一致；PostgreSQL 17 job当时仍在运行。该结果不是最新 head 的验证结果。
- 已更新前端断言，等待后续最新 head CI 复验；当前最新代码提交为 `e1fc613c647d1b198239cf3157a2152c4148cea9`。本轮尚未取得最新 head 的完整测试结论。


#### 15.13.6 首轮 Batch C CI 失败定位与修复（2026-12-27）

针对首轮 head `f64fe127ef27df32773979914612621a682508d8` 的失败日志，确认两项测试契约与新 DNS 所有权模型不一致：

1. PostgreSQL 17 runner 的 Go 测试失败于 `TestNodeConfigCandidateReappliesManagedDNSAfterCustomYAMLMerge/with-authorized-proxy`。旧断言要求设备 YAML 中的 `custom-resolver.example` 继续成为默认 nameserver；新设计明确由 Master 默认池覆盖设备级 `dns.nameserver`，保留的是显式 `nameserver-policy`。已更新 `handlers_test.go`，断言三条 Master 默认上游均追加 `#PROXY`，并继续检查 CN policy 保留、Bootstrap 注入和无代理拒绝。修复提交：`52a392a86a03143c2b9b2b4b58020a19119d1cbb`、`6fd27f50cb9386f2876ee1a6e90d293554145d16`。
2. Native Server installer 的 Node 前端回归测试失败于 `dashboard-telemetry-freshness.test.js`。旧断言要求系统页 WebSocket 重连只调用单行 `loadSystemLogs()`；现在系统页还必须重新加载 Master DNS 设置。已更新断言，同时要求重连时加载日志与 DNS 设置。修复提交：`6adc5ef577195ea393335086853b25b462901740`。

首轮 Go 日志中 `internal/mihomodns` 包测试已通过；`internal/app` 仅报告上述旧 nameserver 期望失败。Agent runtime、standard image、RouterOS image 和文档检查通过；Native installer 与 PostgreSQL 17 因上述测试失败未通过。以上只说明旧 head 的失败根因，不代表修复后的最新 head 已通过。

当前最新代码修复提交：`6fd27f50cb9386f2876ee1a6e90d293554145d16`；管理端配置说明另更新于 `d88aa4166831ec3cc146b536abdd3843138efd61`。最新完整 CI 必须在更新后的治理台账提交对应 head SHA 上重新执行。


#### 15.13.7 Bootstrap DNS 出口规则与可配置地址联动

继续检查 Bootstrap DNS 运行路径后，发现仅统一 `default-nameserver` 和 `proxy-server-nameserver` 字段还不够：自定义 Bootstrap IP 也必须有对应的直连路由例外，不能依赖普通流量的 `MATCH` 规则或代理组处理。

已补充：
- `ApplyWithDNSSettings` 解析当前 Master Bootstrap DNS IP 池，并在最终候选 `rules` 中紧随唯一 `DOMAIN-SUFFIX,v2net.cc,DIRECT` 规则之后、普通路由规则之前，补齐每个 IPv4 的 `IP-CIDR,<ip>/32,DIRECT,no-resolve`，以及每个 IPv6 的 `IP-CIDR6,<ip>/128,DIRECT,no-resolve`。
- 已存在完全相同的直连规则不会重复插入；默认模板原有两个 Bootstrap 例外因此不会产生重复规则。
- 新增单元测试覆盖自定义 IPv4/IPv6 Bootstrap IP 的动态直连规则和重复规则去重。
- 该逻辑仍属于静态配置生成与单元测试；真实 Mihomo Core 对自定义 IPv6 Bootstrap 路由的运行行为属于用户跳过的 Batch B，未作通过声明。
- 相关实现提交：`6350e5ba28b1cc4a0e5c0a0dfe15422eb6ff99c1`、`e823da52d54a2e2a5a9eb88228f3963d33dec40b`；测试提交：`1feac2f8caf32071dd1ff6e0d539cde5f364ffa7`、`e0c0d594cdf4dfad3ef74bf3586f9ded88e54134`、`7b4d811994e6ca1c962c149775513b32631e6361`。

当前 Batch C 仍需在最新 head SHA 上重新运行 Go/Node 测试及五项必需 PR CI；在这些检查完成前不得标记 Batch C 完成。


#### 15.13.8 Bootstrap 直连规则的默认项清理与确定性顺序

- 动态规则生成按 Master Bootstrap DNS 输入顺序输出，所有当前受管 Bootstrap 直连规则统一重建到 v2net DIRECT 后、普通路由规则前，避免混合默认/自定义地址时顺序漂移或重复。
- 当 Master Bootstrap 池不再包含默认的 `223.5.5.5` 或 `223.6.6.6` 时，移除模板遗留的对应 `IP-CIDR,DIRECT,no-resolve` 规则；当前池中的地址重新生成 IPv4/IPv6 直连规则。
- 默认池未变化时保留已有规则，不重复插入。
- 单元测试现覆盖：自定义 IPv4/IPv6 地址替换旧默认例外、按输入顺序输出，以及默认地址规则去重。
- 本逻辑仅处理项目内置的两个历史默认 Bootstrap 例外；不声称清理任意管理员手工添加的其他 DIRECT IP 规则。若后续发现设备自定义 YAML 中存在非 Bootstrap 的 DIRECT IP 规则，应按具体证据单独审计。
- 最新实现/测试提交：`df2410bada2d77f7b84d846ed7d16b838663a0ad`、`774674b44dc17bc3a86a5b25e17bf84c9a9a52f9`、`470790aecc761eeef54330aa18739d8ff0729bfa`。


#### 15.13.9 Bootstrap 规则混合地址顺序回归

- 进一步修正混合地址场景：当当前 Bootstrap 池同时包含一个默认 IP、一个自定义 IPv4 和一个自定义 IPv6 时，所有受管规则都从 Master 输入顺序重建到唯一 v2net DIRECT 规则之后；旧的第二个默认 IP 例外被移除。
- 这样既保证了默认项去重，也避免“保留的默认规则留在原位置、自定义规则被插到前面”导致顺序和配置展示不一致。
- 单元测试已扩展为混合默认/自定义 IPv4/IPv6 顺序用例。
- 最新代码与测试提交：`a33aef88f2f989223cfa44e255007ade0b9ead00`、`cccf1870d502a7e7068635a04d3833a8f0ba7783`。


#### 15.13.10 保留 v2net 唯一 DIRECT 域名规则的优先级

- Bootstrap IP 直连例外不能覆盖或打乱项目要求的唯一 v2net 域名 DIRECT 规则。
- `ensureBootstrapDirectRules` 现在将 Bootstrap IP 规则插入唯一 `DOMAIN-SUFFIX,v2net.cc,DIRECT` 之后、普通路由规则之前；若输入没有该规则，Bootstrap 例外才放在列表最前。
- 新增测试确认最终顺序为 v2net suffix、Master Bootstrap IPv4/IPv6 例外、普通 MATCH 规则。
- 候选最终的 `NormalizeAgentProxyConfig` 仍会再次规范化并确保 v2net suffix 是第一条规则。
- 最新提交：实现 `a68648614ccaff97bfeb1cfb0e66e5b42be9b5b5`；测试 `d5e927fc1e528a6a9ec32abb7d143456808c0b8b`。


#### 15.13.11 Bootstrap 默认值单一代码来源

- `server/internal/mihomo/normalize.go` 原先另有两处 223.5.5.5/223.6.6.6 fallback 硬编码；现改为调用 `mihomodns.DefaultBootstrapResolvers()`，与 Master 设置 parser 和配置生成共用同一默认值来源。
- `server/internal/app/template.go` 的内置 starter template 仍展示原默认 Bootstrap 值和对应规则，作为可编辑模板的初始示例；最终 Agent 候选会由 `ApplyWithDNSSettings` 覆盖字段、重建 Bootstrap DIRECT 规则。该模板展示层在 Batch D 默认模板审计中继续核对，不将其当作运行时权威来源。
- Agent Linux/RouterOS 镜像首启模板保留独立 Bootstrap fallback，符合“首启 fallback 与获批后 Master 运行配置分阶段”的设计。
- 共享默认值提交：`14215b62204feaa860cf310205b67cd29e2354ee`。


#### 15.13.12 重复 v2net 规则输入防重复插入

- 当输入 YAML 含重复的 `DOMAIN-SUFFIX,v2net.cc,DIRECT` 时，Bootstrap 规则只插入第一条 v2net suffix 之后一次，不会因每个重复项都插入一份 Bootstrap 池。
- 后续 `NormalizeAgentProxyConfig` 仍负责将 v2net suffix 规范为唯一第一条规则。
- 新增重复 v2net 输入测试，验证 Bootstrap IPv4/IPv6 规则不会被重复复制。
- 修复提交：`d1632086158d226532c538b5c1ab6002e7def70b`；测试提交：`1cdefe5945b03aff7f27af04cdac0b736a0e2ca2`。


### 15.14 Batch D 默认模板与设备配置架构审计（2026-12-27）

本轮只完成只读审计和问题/方案记录；尚未修改模板业务代码，也没有对任何 Agent 设备应用配置。

#### 15.14.1 当前实现确认

审计基线：治理分支 head `d5db11c19a75e3db8c23fb2abbb51abf59efd218`。

1. **当前只有一个全局模板族，不支持多个应用模板。**
   - 草稿存储在全局 settings 键 `mihomo_template_draft`，当前发布版本存储在 `mihomo_template_current_version`。
   - `mihomo_template_versions` 以单一 `version` 为主键，没有 `template_id/profile_key/application_type/platform`。
   - `node_template_bindings` 以 `machine_code` 为主键，仅保存 `template_version/source/config_sha256`，没有模板身份和应用类型。
   - 当前 UI 只有一个模板草稿/版本列表和一个 `templateSelectedNode`；应用请求一次只携带一个 `machine_code`，没有多设备批量选择。

2. **Starter template 混入不属于公共模板的动态配置。**
   - `defaultMihomoTemplate` 包含 `secret` 占位值、Bootstrap `default-nameserver/proxy-server-nameserver`、Bootstrap IP DIRECT 规则、`geosite:cn` DNS 上游、`proxies/proxy-groups` 空数组，以及固定 `tun.enable: true`。
   - 这些字段与 15.2 唯一来源表冲突：Secret 应每设备生成；代理/代理组由 Master 授权动态生成；Bootstrap/普通 DNS 上游由 Master DNS 设置管理；TUN 参数按运行平台适配。
   - `ValidateTemplateSecurity` 将 Bootstrap DIRECT 例外限制为固定的 223.5.5.5/223.6.6.6；自定义 Bootstrap IP 的真实规则由 Batch C 候选阶段动态生成，模板校验层却仍保留旧默认 IP 假设。
   - `nameserver-policy.geosite:cn` 上游仍写在模板中，候选阶段虽会追加 `#PROXY`，其来源仍是模板而非 Master DNS 设置。

3. **模板 Secret 会覆盖设备独立 Secret。**
   - `BuildConfigForMachineContext` 为每台设备读取/生成 `agent_mihomo_secret_<machine_code>`。
   - `buildNodeConfigCandidateContext` 将已保存节点 YAML 作为 custom YAML 合并到生成配置。
   - 初始审计发现 `mergeManagedProxySections` 未强制恢复生成配置中的 `secret`，模板 Secret 会覆盖设备 Secret。首轮修复已在 `36e8bcd388e7e614629e0c04e65603e8a3d56570` 提交：合并时强制使用生成的设备 Secret；starter template 移除 Secret；模板校验拒绝 Secret；模板 apply 不再要求模板提供 Secret。新增候选合并和模板校验测试，最新 head `63745552ca84fcd8f94bbbf0ff99d4a2e5437ab9` 的 CI 尚待完成。
   - 模板校验只在 Secret 存在时要求非空；模板应用 handler 还要求模板必须含非空 Secret，与“模板不保存 Secret、Secret 按设备隔离”矛盾。

4. **模板应用和回滚没有直接进入 Apply V2。**
   - `handleApplyMihomoTemplate` 在数据库事务中写入完整模板 YAML 和 `node_template_bindings`，并调用 `invalidatePendingAgentApplyTx`；没有调用 `createAgentApplySnapshot`、`PrepareAgentApplySnapshotWithFence` 或 Apply Service 创建新 Generation。
   - `handleRollbackNodeTemplate` 同样直接恢复 `node_configs` 并使旧 pending snapshot 失效，没有创建新的 Apply snapshot。
   - Agent WebSocket 的 `sendAgentWSConfig` 只发送 pending Apply snapshot；无 pending 时返回 `config.not_approved/apply_required`，普通 `config.request` 不会从 `node_configs` 自动创建 Generation。
   - 因此模板页面“Agent 将在下一次拉取时获取配置”的提示与 Apply V2 实际下发契约不一致。模板应用可能只改变数据库节点 YAML，并使旧 pending Apply 失效；它本身不保证设备收到新配置。
   - 模板应用 handler 没有清除设备策略复核门禁；若节点已有 pending review，后续 `buildAgentApplyYAML` 会拒绝创建快照。

5. **当前模板是整份 YAML 覆盖，不是字段级公共模板合成。**
   - 模板应用把规范化后的完整 YAML 写入 `node_configs`；后续候选再将该 YAML 与 Master 生成的代理、代理组、规则及 DNS 策略合并。
   - 当前没有明确公共字段白名单/托管字段黑名单，也没有按 `template_id + application_type + platform` 做兼容性校验。
   - RouterOS TUN-off 目前由 Apply 交付阶段的 runtime capability 处理；这不等于模板本身已按平台分类。

#### 15.14.2 必须修正的问题

- [ ] 支持多个独立模板身份，不能继续用单一全局草稿和全局版本号代表所有 Agent 应用。
- [ ] 每台 Agent 明确绑定一个模板身份及版本，或明确选择独立配置；独立配置设备不得进入默认模板批量应用集合。
- [ ] 公共模板禁止保存 Secret、代理出口、代理组、设备授权、来源 CIDR、Bootstrap DNS、普通 DNS 上游和 Master 生成的控制面规则。
- [ ] 模板合成必须保留每设备 Secret；最终候选托管动态字段由 Master 生成值覆盖，不能由模板反向覆盖。
- [ ] 模板应用、普通配置保存、模板回滚统一复用 Apply V2 候选生成、校验、快照、Generation、ACK、Activation、失败回执和 Locked/fail-closed 生命周期。
- [ ] 模板更新仅允许管理员手动选择目标设备后批量应用，不得发布即自动推送。
- [ ] 批量处理按设备独立生成和提交；某设备失败不污染其他设备，逐台记录失败原因与 Apply 状态。
- [ ] 模板应用成功提示区分“候选已生成/快照已创建/Agent 已 ACK/已 Activated”，不得把数据库写入成功描述为设备已收到配置。

#### 15.14.3 收敛方案（实施前结构约束）

1. **模板身份与版本**：增加稳定模板身份键（如 `template_id` 或 `profile_key`），版本在模板身份范围内唯一；每个模板身份有独立 draft/current_version。模板身份表达 Agent 应用配置类型，并明确平台兼容范围；不得仅靠 YAML 的 `tun.enable` 猜平台。
2. **字段职责与合成顺序**：公共模板仅提供经审计的公共运行参数；Master 动态层负责每设备代理清单、PROXY 组、来源 CIDR、v2net/Bootstrap 规则、DNS 上游和出口策略；设备层负责每设备 Secret、运行平台能力和本地参数。合成顺序固定为公共模板片段 → Master 动态配置 → 设备专属参数/运行能力 → 最终安全归一化与校验。Master/设备托管字段始终覆盖模板。
3. **独立配置**：独立配置不继承任何默认模板，但仍须经过 Master 授权代理、DNS fail-closed 和设备运行能力约束；“独立”不代表绕过安全托管层。
4. **手动批量 Apply**：发布模板只创建不可变版本，不触碰设备。管理员选择同一模板身份兼容的设备；独立配置设备自动排除，平台不兼容设备禁选并显示原因。每台设备独立构建候选、校验并创建 Apply V2 snapshot；分别产生 Generation 和结果。单设备失败不撤销其他设备已创建的快照。回滚也创建新的候选和 Apply Generation。
5. **Secret 与模板安全**：模板保存/发布/校验时拒绝 `secret` 字段；最终合成阶段无条件使用 `agent_mihomo_secret_<machine_code>`。模板校验器只允许公共字段，禁止 `proxies`、`proxy-groups`、Master 管理的规则子集、DNS resolver 字段及设备身份字段。

#### 15.14.4 本轮范围与下一步

- 本轮只读审计确认了数据模型、模板字段、Secret 覆盖、单设备 UI 和 Apply V2 生命周期缺口；随后已提交 Secret 隔离首轮修复，尚待最新 head CI 验证。未部署或对设备应用配置。
- 字段矩阵已记录于 15.14.5，模板身份/平台兼容模型和批量 Apply 状态契约已记录于 15.14.6–15.14.7。下一步统一修改 schema、API、候选合成、模板 UI 和 Apply V2 入口；不要先做局部 UI 或只把单设备按钮改成多选。
- 回归必须覆盖多模板版本隔离、设备模板绑定、独立配置排除、平台兼容、模板 Secret 拒绝、跨设备 Secret 隔离、动态代理/CIDR/DNS 不被模板覆盖、批量部分失败隔离、每设备 Generation/ACK/Activation 和模板回滚新 Generation。
- Batch D 当前状态：“审计发现已记录，字段矩阵与模板身份方案待完成；尚未开始业务代码实现”。PR #674 保持 Open/Draft。


#### 15.14.5 公共模板字段级审计矩阵

本矩阵依据 configgen.go、template.go、template_validation.go、Linux/RouterOS agent/default-config*.yaml 及 runtime capability 代码归纳。

| 字段/配置组 | 归属 | 是否进入公共模板 | 处理要求 |
|---|---|---:|---|
| log-level、find-process-mode、ipv6 | 公共运行参数 | 是 | 按模板身份/应用配置类型维护 |
| profile.store-selected/store-fake-ip | 公共运行参数 | 是 | 默认模板可维护 |
| mode | Master 按设备代理模式 | 否 | 由 machine_proxy_settings 和 Master 生成逻辑决定，不能被模板覆盖 |
| allow-lan: false | 安全不变量 | 否 | 校验器强制，不允许模板放宽 |
| external-controller | Agent 本地管理接口安全不变量 | 否 | 固定 loopback，Secret 单独注入 |
| secret | 每设备独立 Secret | 否 | 每设备从 agent_mihomo_secret_<machine_code> 取得，最终合成强制覆盖 |
| proxies、proxy-groups | Master 授权代理动态层 | 否 | 根据设备代理授权生成，模板不得声明 |
| rules 中 v2net、Bootstrap、SRC-IP-CIDR、代理出口和 MATCH 终结规则 | Master/系统动态层 | 否 | 统一生成并固定优先级 |
| 经审计的公共自定义路由规则 | 模板公共策略 | 可选 | 若保留，建议使用独立 custom_rules 字段；不能让模板覆盖系统/Master 管理规则 |
| DNS enable/ipv6/listen/enhanced-mode/fake-ip-range/fake-ip-range6/fake-ip-filter-mode | 公共 DNS 运行参数 | 是 | 可按应用模板维护；平台差异需校验 |
| DNS fake-ip-filter 中非 v2net 的本地/私有域名项 | 公共 DNS 策略 | 是 | 可作为公共模板列表；禁止重复/宽泛 v2net 项 |
| DNS fake-ip-filter 的 +.v2net.cc | 系统强制不变量 | 否 | 统一归一化为唯一项，模板不得增删或替换 |
| DNS default-nameserver/proxy-server-nameserver | Master Bootstrap DNS | 否 | 仅从 bootstrap_dns 注入 |
| DNS nameserver 默认池 | Master 普通 DNS 设置 | 否 | 从 mihomo_dns_nameservers 注入；有代理 #PROXY，无代理 REFUSED |
| DNS nameserver-policy 匹配键 | DNS 策略结构 | 待定 | 需决定是否作为模板公共策略；若保留，resolver endpoint 不应散落在多个模板中 |
| DNS nameserver-policy resolver endpoint | DNS 上游 | 否（建议） | 应由 Master DNS 策略统一维护并应用 #PROXY，避免模板私自引入上游 |
| tun | 平台运行能力 | 仅平台模板 | Linux 模板可启用 TUN/route/DNS hijack；RouterOS 模板必须 TUN-off 且不得带 Linux 专属接管参数 |
| Agent 控制面 socket/resolver 路径 | Agent Runtime | 否 | 不由 Mihomo 公共模板控制 |

**审计结论：**
- 当前 baseTemplate 里的 mode 会被 Master 按设备路由模式覆盖，因此 15.2 的旧字段分类已修正；mode 不应作为公共模板字段。
- allow-lan、external-controller、v2net 规则、DNS fail-closed 和代理出口安全规则应视为系统强制不变量，而不是可编辑模板项。
- nameserver-policy 的匹配键与 resolver endpoint 应拆开治理。当前 Batch C 保留已有 policy 并追加 #PROXY，但公共模板若继续保存 endpoint，就仍存在 DNS 上游多处来源；本项列为模板字段矩阵的最后一个待定设计点。
- 多模板身份建议采用管理员可维护的稳定 profile_key/template_id，另带 platform_scope（Linux、RouterOS 或兼容集合）；不预设用户尚未给出的具体应用名称。这样可以让不同 Agent 应用配置拥有独立模板，又不把“应用类型”和“运行平台”混成一个字段。


#### 15.14.6 多模板身份、版本和设备绑定模型

基于本轮字段矩阵，采用“模板身份由管理员维护、平台兼容范围独立声明”的模型，不在代码中预设尚未确认的应用名称：

1. 模板身份使用稳定且唯一的 profile_key/template_id；另存 display_name 和 platform_scope。profile_key 代表一类 Agent 应用配置模板，platform_scope 独立表达 linux_container、routeros_container 或 any。一个应用配置可以有多个平台模板，不把应用类别与运行平台混为一谈。
2. 每个模板身份拥有独立 draft、current_version 和不可变版本序列；版本唯一键为 (template_id, version)。模板列表、版本列表、发布、回滚和删除都必须限定 template_id。
3. 每台设备的 node_template_bindings 保存唯一 template_id + template_version + source。source=template 时绑定一个模板版本；source=independent 时不绑定默认模板，也不参加模板批量应用。设备的运行平台从已认证、未过期的 runtime capability snapshot 读取；未知平台不得套用平台专属模板。
4. 数据库迁移保留现有单模板数据：旧全局草稿、current_version 和历史版本映射为 profile_key=default；已有 source=template 的设备绑定映射到 default；node_configs、历史 YAML 和设备 Secret 不在迁移时清空或覆盖。
5. 新增/改造的模板 API 必须显式携带 template_id；节点状态返回 template_id、version、platform、source 和兼容性。模板 apply API 接收 machine_codes 数组，但后端仍按设备分别构建和提交，逐台返回结果。
6. 模板绑定设备的最终候选以绑定的不可变模板版本为公共配置来源，再合并 Master 动态配置和设备专属参数；独立配置设备继续使用其独立 YAML，不读取任何默认模板。管理员对模板绑定设备执行完整 YAML 手动编辑时，应明确切换为 independent，避免“模板继承”和“独立配置”两套来源混杂。

#### 15.14.7 手动批量 Apply 的事务与状态契约

- 模板发布仅新增版本，不创建任何 Agent Apply snapshot。
- 管理员明确选择目标设备并确认后，Master 对每台设备独立执行：读取授权/平台/模板绑定状态 → 校验 profile_key 与 platform_scope → 合成公共模板 + Master 动态配置 + 设备 Secret → 最终 YAML/安全/平台校验 → 保存本设备已批准配置和模板绑定 → 创建带授权 revision 与候选摘要 fence 的 Apply V2 snapshot。
- 保存批准配置与创建 snapshot 必须有明确的失败补偿/事务边界；若 snapshot 创建失败，不得把设备显示为“已应用”，必须保留 fail-closed review gate 并在该设备结果中标记失败。不得留下可被普通 config.request 自动下发的裸 node_configs。
- 每台设备使用独立 request_id 和 Generation；批次汇总不替代单设备状态。结果至少区分 candidate_failed、snapshot_failed、pending_ack、acked_pending_activation、activated、activation_failed/locked。
- 一个设备失败不得撤销其他设备已创建的 snapshot；相同设备已有未完成 Apply 时按既有 Apply 状态机拒绝或按明确的终态规则处理，不能静默覆盖 pending generation。
- 模板回滚读取该设备最近一次历史来源/模板身份/版本，重新合成候选并创建新的 Apply V2 Generation；不得仅恢复数据库 YAML 并使旧 pending 失效。

#### 15.14.8 当前待确认边界

- nameserver-policy 的匹配键可以属于模板公共 DNS 策略，但 resolver endpoint 不宜分散在不同模板。推荐将 policy resolver endpoint 与普通 nameserver 一样纳入 Master DNS 策略；在实现前应核对现有业务是否依赖每设备自定义 nameserver-policy，避免无意删除显式策略。
- 本轮未开始 schema/API/UI/Apply V2 业务实现。下一阶段按 15.14.5–15.14.7 的矩阵和模型统一实施，并在新 head 运行完整回归及五项必需 CI。


#### 15.14.9 Secret 隔离首轮代码修复（2026-12-27）

- `mergeManagedProxySections` 现在始终以 `BuildConfigForMachineContext` 生成的设备 Secret 覆盖已保存 YAML 中的 Secret，避免模板或独立 YAML 注入共享 Secret。
- starter template 删除 Secret 占位；公共模板校验器拒绝 `secret` 字段；模板应用不再要求模板携带 Secret。
- 新增测试：模板中出现共享 Secret 必须校验失败；配置合并必须保留生成的设备 Secret；`buildAgentApplyYAML` 输出必须等于对应设备独立 Secret。
- 实现提交：`36e8bcd388e7e614629e0c04e65603e8a3d56570`；补充候选 Secret 断言：`63745552ca84fcd8f94bbbf0ff99d4a2e5437ab9`。
- 当前仅声明代码和测试已提交；尚未取得最新 head 的 Go/Node/五项 PR CI 结果，不标记修复通过。


#### 15.14.10 Secret 测试契约修正与 CI 复验（2026-12-27）

- 首轮最新 head `1a63579fa0cdb6174215704b256e2bda759d28bd` 的 PostgreSQL 17 测试和 Native Installer 验证均因同一个测试断言失败：`TestGetNodeConfigRemovesExplicitProxyListeners` 仍要求旧 YAML 中的 `secret: keep-this-secret` 被保留，与“最终候选必须使用每设备生成 Secret”的新安全契约冲突。
- 已修正该测试：要求候选存在生成的 Secret，并明确拒绝沿用旧 YAML Secret；不改变生产逻辑，不恢复旧 Secret 继承行为。
- 修复提交：`5071e9bde9c8aff05518f4064a143b3dff286bb3`。
- 该 head 的文档验证已通过；Agent Standard/RouterOS 镜像、PostgreSQL 17、Native Installer 和 Agent Runtime 验证在最近一次读取时仍运行中。必须以此 head 最终完成结果为准，不沿用旧 head 结果。
- Batch D 仍未完成：本次仅修正测试契约，不代表多模板身份、批量 Apply V2、平台兼容及回滚 Generation 已实现。PR #674 继续保持 Open/Draft；没有生产部署或真实设备 Apply。


#### 15.14.11 多模板身份 Schema 第一阶段（2026-12-27）

- 在确认现有迁移最高版本为 `00013` 后，新增前向迁移 `server/migrations/00019_mihomo_template_profiles.sql`；不修改任何已发布迁移。
- 新增 `mihomo_template_profiles`：以稳定 `template_id` 为主键，包含管理员显示名称、平台范围（`any` / `linux_container` / `routeros_container`）、独立草稿和当前版本指针。
- 新增 `mihomo_template_profile_versions`：不可变版本按 `(template_id, version)` 唯一，保留 YAML、SHA-256、备注和创建时间。
- 对旧全局模板做兼容迁移：旧草稿/current_version 映射为 `default` profile；所有旧版本复制到 `default` 版本族。
- `node_template_bindings` 新增可空 `template_id`；仅 `source='template'` 的既有绑定映射到 `default`；独立或未知来源继续保持未绑定，不进入默认模板批量应用集合。
- 本迁移只增加新表/列和复制历史数据，不删除旧表、旧设置、node_configs、历史 YAML 或 Secret。当前业务 API 尚未切换到新表；该提交仅完成可回滚审查的 Schema 基础，不得宣称多模板功能已可用。
- 实现提交：`98b4c35097b3c618e98f2752251ce9e9580d5e0a`。迁移已确认以 `00013` 为前序版本，仍须通过最新 head 的 PostgreSQL 17 全量迁移与回归测试。
- 下一步：补充迁移兼容测试；再将模板 CRUD/发布/删除按 `template_id` 切换，接着实现设备绑定状态和平台兼容校验；最后统一接入批量 Apply V2。不得先改 UI 假装支持多模板。


15.14.12 修正模板迁移版本冲突（2026-12-27）

- 复核发现仓库已有 `00014_retire_legacy_proxy_machine_code.sql`，模板迁移不得复用 `00014`。迁移执行器会拒绝重复版本号，冲突会导致数据库迁移启动失败。
- 已将模板 profile 迁移调整为 `00019_mihomo_template_profiles.sql`；当前已有历史迁移最高为 `00018`。未修改任何已存在历史迁移。
- 已移除错误命名的新增 `00014_mihomo_template_profiles.sql`，并将本台账此前对模板迁移路径的引用全部更正为 `00019`。
- 本修正尚待同一最新 head 的迁移唯一性检查、PostgreSQL 17 全量测试、旧模板数据升级兼容测试及五项 PR CI 验证；未通过前不得合并。


15.14.13 迁移版本冲突修正后的测试基线（2026-12-27）

- 迁移目录复核确认历史版本为 `00001` 至 `00018`，其中 `00014_retire_legacy_proxy_machine_code.sql` 已经存在；模板 profile migration 已顺延至 `00019`。
- `TestPostgresMigrationRunnerIsIdempotent` 原先断言应用迁移数为 18；加入第 19 个迁移后同步调整为 19，避免旧断言造成 PostgreSQL 测试必然失败。
- 初始化路径：安装脚本先执行 `00001_initial_schema.sql` 建立规范基础 Schema；Go Server 启动时从二进制内嵌迁移目录按文件名顺序应用其余未执行迁移，并以 `schema_migrations` 记录版本与 SHA-256。`00010` 是历史功能迁移，不是全新安装的固定初始化版本。
- 最新代码提交：`c4895eb9da0d70147862bdf24fe0a042cb49d92a`。该 head 的 PR CI 已重新排队，尚未完成；旧 head 的检查结果不作为新 head 通过依据。
- 仍需补充并验证从旧版本数据升级的模板迁移兼容测试，尤其覆盖旧全局 draft/current/version、template 来源绑定和 independent 来源绑定；未完成前 Batch D 不得标记完成或合并。


15.14.14 SmartDNS 历史迁移与运行时残留边界复核（2026-12-27）

- `00010_remove_master_smartdns_settings.sql` 是前向清理迁移：删除旧 settings 中的 SmartDNS 配置、待执行命令和旧状态快照字段。它不是当前功能入口或运行时依赖，必须保留，供旧数据库升级；全新数据库顺序执行时该清理操作为空操作。
- 历史迁移 `00002` / `00004` 曾创建 V1 Apply 的 SmartDNS 摘要字段；`00012_remove_legacy_v1_apply_columns.sql` 已在 V1 事务终结后删除这些字段。历史迁移不可删除或改写，否则全新安装重放迁移链会失败。
- `00010`、`00012` 属于已退役功能的历史升级/清理记录；不能把“迁移文件包含旧字段名”误判为当前仍运行 SmartDNS。
- 本轮源码检查确认 Agent 部署脚本 `scripts/deploy-s5m-agent.sh`、`scripts/deploy-agent.sh` 已无 SmartDNS / no-SmartDNS 字符串；Agent 容器启动脚本也无 SmartDNS 引用。Master 的 `sanitizeAgentStatusDiagnostics` 仍丢弃旧 Agent 心跳可能带来的 SmartDNS 遥测字段，属于输入兼容清理，不启动或管理服务；相关测试验证旧字段被丢弃。
- PostgreSQL 备份代码中一条过时的 `Agent-SmartDNS` 产品注释已改为通用产品数据库描述（提交 `04b2eb62bc3b63e08e464fdde1fbfd8965315693`）。
- 历史基线文档 `SMARTDNS-REMOVAL-BASELINE-INVENTORY.md` 明确标注为实施前历史盘点，不代表当前实现；保留其审计证据价值。
- 当前结论：没有证据表明 `00010` 对应 SmartDNS 运行时仍存在；历史迁移保留是正确做法。后续残留扫描应区分历史迁移/历史审计、旧输入字段兼容、当前运行时代码三类，不得为追求全文无字符串而破坏数据库升级链。

### 15.14.15 最新 head CI 失败定位与迁移回归断言修正（2026-12-27）

- 在 head `f7c7abdb4566c5fdf56a11ba14da80017c81069b` 检查最新 PR workflow：Agent Runtime、Standard/RouterOS 镜像构建、Documentation validation 均成功；Installer Validation 失败。
- PostgreSQL 17 并发迁移测试明确失败原因为 `TestPostgresMigrationsSerializeConcurrentStartup` 仍断言迁移数为 18，而当前迁移链已新增 `00019_mihomo_template_profiles.sql`，实际为 19。Native Installer Go tests 复用同一测试断言，因此同一问题导致两条必需验证失败。
- 已修正 `server/internal/app/postgres_db_test.go`：期望迁移数更新为 19；并发迁移测试新增对 `mihomo_template_profiles`、`mihomo_template_profile_versions` 两张表及 `node_template_bindings.template_id` 列的存在性断言，避免只改数量却漏测新迁移结构。
- 修复提交：`0b4f225e5aabdfd5966c57d539c596c83cc9778d`。本修复尚未通过新 head CI 验证；等待相同新 head 的 PostgreSQL 17 与 Native Installer 检查结果。日志中 `node_template_bindings` / `node_configs` 不存在的记录来自 fail-closed 测试夹具主动删除表后的预期路径，未出现独立 `--- FAIL` 断言，当前不作为额外失败根因。
- Batch B 仍按用户决定跳过；真实 Mihomo Core DNS 集成行为未验证。没有发布镜像、部署或对真实 Agent 执行 Apply。


### 15.14.16 Batch D 多模板 API 接线与 Apply 生命周期复审（2026-12-27）

- 复核分支 `plan/agent-control-plane-dns-isolation` 的当前源码：迁移 `00019_mihomo_template_profiles.sql` 已建立 profile 与 profile-version 表，并把旧 template 来源绑定映射到 `default`；但应用层尚未切换到新模型。
- `server/internal/app/template.go` 的读取、保存草稿、发布、删除版本仍读写全局 settings（`mihomo_template_draft`、`mihomo_template_current_version`）及旧表 `mihomo_template_versions`；节点状态、版本删除检查、Apply 和 rollback 仍按全局 version 查询，没有按 `template_id` 隔离版本号。
- `server/internal/app/router.go` 目前只注册旧的单模板 GET/PUT/validate/publish/delete/nodes/apply/rollback 路由；尚无 profile 列表/创建/更新/删除、按 profile 读写 draft/publish、兼容设备筛选或批量 Apply API。
- 当前 Apply handler 仍只接受单个 `machine_code`，读取旧全局版本表；事务中失效旧 pending snapshot、直接写入 `node_configs` 和 `node_template_bindings`，提交后返回 Agent 下次拉取。没有创建 Apply V2 Generation，也没有经过 ACK、Activation、failed receipt、Locked 状态和失败补偿的完整生命周期。rollback 同样直接写回节点配置并失效 pending snapshot。
- 新增的 `node_template_bindings.template_id` 尚未被上述状态查询、应用、回滚、删除保护逻辑使用；因此当前 profile 表只是 additive schema，不能宣称多模板 API/运行功能已上线。
- `handleApplyMihomoTemplate` 目前只检查模板包含 `tun` 与 `dns`，没有基于经过认证且未过期的 Agent runtime capability snapshot 校验 `platform_scope`，也未证明未知平台 fail-closed。RouterOS 的 TUN 禁用边界仍需在 profile 候选构建与 Apply 校验中强制落实。
- `ValidateTemplateSecurity` 仍允许模板携带 `dns.nameserver-policy` 的 resolver endpoint；这与“匹配键可作为模板公共策略、resolver endpoint 由 Master DNS policy 管理”的目标尚未收敛。需先审计现有保存 YAML / candidate pipeline 对 nameserver-policy 的保留依赖，再定义字段 allowlist 与迁移策略。
- 本轮只完成源码复审和台账记录，没有新增业务代码提交、没有发布镜像或部署、没有对真实 Agent 执行 Apply。
- 同一 head `7ba80cc6f67674ed53dfc7422d03626bb955d27d` 的 Documentation validation、Agent image workflow、Installer Validation 均已完成并成功；Installer Validation 下 PostgreSQL 17、Native Server Installer、Agent Runtime 三个 jobs 全部 success。该结果只证明当前已提交代码通过这些 workflow，不代表 Batch D 完成。
- 下一步顺序：先定义 profile API/数据访问边界与字段 allowlist；再实现 profile CRUD、独立 draft/publish/version 与 template_id binding；随后实现设备平台兼容筛选和逐设备结果的批量 Apply；最后将每设备候选接入 Apply V2 Generation/ACK/Activation/失败补偿，并补齐旧接口兼容和迁移回归测试。Batch B 仍按用户决定跳过，Batch F 真实设备验收仍需单独授权。


### 15.14.17 最新 head CI 验证与多模板 API 实施边界（2026-12-27）

- 最新 head `8d3adacc43b8bd0bed0d14a91d15a67db25540a9` 的 PR 工作流全部完成：Documentation validation success；Agent image workflow 中 Standard 与 RouterOS 验证 jobs success；Installer Validation 中 PostgreSQL 17、Agent Runtime、Native Server Installer jobs success。Release/version promotion/offline archive/Release creation 步骤按 PR 验证工作流预期 skipped，不视为发布失败，也没有发布镜像。
- PR #674 仍为 Open / Draft；CI 通过不代表 Batch D/E 完成，不触发合并。
- API 实施应以 `mihomo_template_profiles` 与 `mihomo_template_profile_versions` 为唯一模板身份和版本数据源。不得继续将 `mihomo_template_versions` 或全局 settings draft/current pointer 作为新 API 的权威来源；旧 API 如需兼容，应明确代理到 `default` profile，且不能双写两套互相独立的版本状态。
- 预期 API 资源边界：profile 列表/详情、创建/更新元数据、保存 draft、发布不可变版本、删除未绑定的历史版本、设备绑定状态查询。所有版本资源必须携带 `template_id`；版本号只在同一 profile 内单调递增。
- profile 删除必须拒绝删除仍被任何设备绑定的 profile，且默认 profile `default` 不允许删除。版本删除必须拒绝删除该 profile 当前版本或仍被设备绑定的版本；删除检查与删除操作必须在同一事务中完成。
- 新绑定写入必须同时保存 `template_id`、`template_version`、`source=template`、配置 hash；`source=independent` 的设备保持 `template_id=NULL`，不参与模板批量 Apply。旧绑定只在迁移中映射为 `default`，未知 source 不得自动提升为 template。
- profile 创建/更新必须校验稳定 ID 格式、名称长度、平台范围；platform_scope 仅允许 `any`、`linux_container`、`routeros_container`。不能只靠客户端筛选平台；Apply 服务端必须重新读取设备 capability，并在缺失、未认证、过期或未知时拒绝应用。
- 批量 Apply 请求仅接受管理员明确选择的设备列表、模板 ID/版本和显式覆盖确认；服务端对每台设备独立构建、校验、创建 Apply V2 Generation 并返回逐设备状态。不得使用单个大事务让一台设备失败回滚其他设备，也不得在 Apply V2 之前直接写入最终 node_configs。
- 本轮只完成最新 head CI 核验及 API 数据边界定义，没有提交业务代码变更。下一实现切片应先增加 profile repository/transaction helper 与迁移兼容测试，再逐步替换旧单模板 handlers；不应先开放未经 Apply V2 保护的批量 Apply API。


### 15.14.18 Batch D：Profile 数据访问层与现有 Apply V2 接入点审计（2026-12-27）

审计基线：PR #674 head `508a3ca68769033077a1b2a7ec7ae2566d93752e`。

#### 数据库与事务边界

- Server 仅使用 PostgreSQL：`Store` 持有 `*postgresDB`，由 `OpenStore` 调用 `internal/persistence/postgres.Open`。
- `postgresDB` / `postgresTx` 对 `database/sql` 进行封装，并统一执行 PostgreSQL 占位符重绑定；事务入口为 `BeginTxx(ctx, opts)`，提交/回滚仍使用标准 SQL transaction。
- Store 既有业务方法大量直接执行 SQL；Apply V2 已有独立 PostgreSQL Repository（`internal/persistence/postgres.NewAgentApplyRepository`），Store 对外暴露 Prepare、Pending、LatestAcknowledged 等生命周期方法。
- 模板 profile 数据访问层应落在 PostgreSQL persistence 层并由 Store 提供上下文方法；不要在 HTTP handler 中散落重复 SQL，也不要引入第二套数据库抽象或 SQLite 兼容分支。
- PostgreSQL 测试使用真实隔离集群路径；新 Repository 测试应复用现有 PostgreSQL 测试基础设施，覆盖并发发布、删除与绑定竞争。

#### 当前模板逻辑的实际耦合

- `template.go` 的 GET、保存草稿、发布、删除版本、Apply、回滚仍读写旧全局 settings 和 `mihomo_template_versions`。
- 发布事务以旧表 `MAX(version)+1` 计算版本号，并更新全局 `mihomo_template_current_version`；新 profile 表目前仅迁移复制，未成为运行时权威来源。
- Apply 仍通过单个 `machine_code + version` 读取旧版本，在事务中直接更新设备配置和绑定；没有创建 Apply V2 Generation。回滚仍沿用旧全局模板版本语义。
- Router 仅注册旧模板 GET/PUT/validate/publish/delete/nodes/apply/rollback 路由；尚无 profile CRUD、profile 独立版本、平台兼容设备筛选或批量 Apply API。
- `node_template_bindings.template_id` 已由迁移新增，但旧 handlers 和状态读取尚未消费该字段。
- Apply V2 的 Prepare/Pending/ACK/Activation/failed receipt 能力已存在，应复用其 Store/Repository 入口；模板 Apply 不得自行写入最终配置或绕过 Generation fence。

#### 下一代码切片（不开放批量 Apply）

1. 新增 profile Repository：按 `template_id` 读取 profile、草稿、current_version 和版本列表；创建/更新/删除 profile 时在事务内执行约束检查。
2. 增加按 `(template_id, version)` 发布不可变版本的方法；版本号在 profile 行锁保护下递增，避免并发发布产生重复版本。
3. 增加模板绑定读取/写入方法，明确 `source=template` 必须具有 template_id 和版本；`source=independent` 保持 template_id NULL；未知 source 不自动迁移。
4. 为上述 Repository 编写 PostgreSQL 集成测试：迁移后 default 数据完整、独立 profile 版本序列、并发发布唯一性、绑定约束、删除 default 拒绝、被绑定 profile/版本删除拒绝、检查与删除同事务。
5. 本切片通过后，再切换只读 profile API；随后切换 draft/publish/delete。Apply/rollback 必须等 Apply V2 Generation/ACK/Activation/失败补偿改造完成后再开放 profile 维度与批量入口。

#### 本轮核验状态

- PR #674 head `508a3ca68769033077a1b2a7ec7ae2566d93752e` 的 Documentation validation、Agent Standard/RouterOS image build、Agent Runtime、Native Installer、PostgreSQL 17 test runner 均通过。
- Release version gate、offline archive、image stage/promote、GitHub Release jobs 在 PR 事件下 skipped，属于预期，不代表发布。
- 本节为代码结构审计与实施切片定义；尚未新增 Repository 代码，未切换 API，未执行批量 Apply，未部署或操作真实设备。


### 15.14.19 Batch D：首个 Template Profile PostgreSQL Repository 切片（2026-12-27）

新增实现文件：
- `server/internal/persistence/postgres/template_profiles.go`
- `server/internal/app/template_profiles_postgres_test.go`

本切片实现：
- Profile 列表、按 ID 读取、创建、元数据更新、草稿保存。
- 独立 profile 发布不可变版本；在事务中锁定 profile 行、递增版本号、写入 SHA-256 和版本记录，再更新 current_version。
- 按 profile 读取不可变版本列表。
- 删除历史版本前检查是否为当前版本及是否仍有设备绑定；检查与删除处于同一事务。
- 删除 profile 时拒绝 default，锁定 profile 行，在同一事务内检查设备绑定、删除历史版本和 profile。
- 新增 PostgreSQL 集成测试：并发发布版本号唯一且连续、草稿/读取、当前版本保护、default 删除保护、绑定中的版本/profile 删除保护、解除绑定后删除。
- 并发发布采用 PostgreSQL 默认 READ COMMITTED 事务并显式 `SELECT ... FOR UPDATE` 锁定 profile 行；避免 SERIALIZABLE 下并发发布因可重试序列化冲突而令管理员批量操作出现非必要失败。

边界与未完成项：
- 该 Repository 尚未接入 Store 或 HTTP handlers；旧全局模板 API 仍在使用旧 settings/旧版本表。
- 尚未实现设备绑定 Repository 方法、profile API、平台兼容设备筛选和批量 Apply。
- Apply/rollback 尚未接入 Apply V2；本切片没有改变现有设备配置，不会向 Agent 推送配置。
- PostgreSQL 集成测试需要 CI 提供 `S5M_TEST_DATABASE_URL` 和 `S5M_TEST_APP_DATABASE_URL`；本地未声称已执行通过。

#### 提交与 CI 状态

- Repository 初始实现：`06942f4d74b719e8b2e72bdfce78ed71f8dcc1f3`
- 并发锁定修正：`de73670bce05ffd240dfd9b8a91d9ea4dc0c5648`
- 生命周期集成测试：`d757ec9c2362dc9222fc23df05099527e8878c4a`
- 绑定删除保护测试：`68c819efb265014df6eb5df5ad8e29ebd35a00d7`
- 前一 head `991251bbd0b9dc689c753e770b494b9c03858516` 的 Documentation validation、Agent Standard/RouterOS image jobs、Agent Runtime、PostgreSQL 17 runner 已通过；Native Installer job 当时仍运行中。
- 新 head `68c819efb265014df6eb5df5ad8e29ebd35a00d7` 的 CI 已触发，尚未取得完成结果。本节记录实现提交，不将代码提交等同于测试通过。


#### 15.14.19 补充记录：测试夹具占位符与最终待验 head

- PostgreSQL 集成测试中的绑定 fixture 已统一使用 Store 的 `?` 参数占位符，由 `postgresDB` 负责转换为 PostgreSQL 参数格式。
- 测试验证真实绑定的历史版本和 profile 均不可删除；解除绑定后允许删除历史版本及非 default profile。
- 测试提交：`2e9a3874644312b993919564faf404a7552086f7`。
- 后续 CI 调度观察到：提交 `c4fb90d68131a2d831b1d8a87018d36bdf46f93d` 的 Installer Validation 已排队；其后续被更新 head 的 push 取消。当前分支 head 为 `2e9a3874644312b993919564faf404a7552086f7`，尚未观察到该精确 head 对应的 workflow run；必须以该 head 的实际 CI 结果作为验收，不得引用被取消的旧 run。


### 15.14.20 Batch D：Store 入口与模板绑定事务保护（2026-12-27）

- 将 Template Profile Repository 暴露为 Store 的统一访问入口 Store.TemplateProfiles()；HTTP 层后续应通过 Store 调用，不直接创建 Repository 或散落访问 profile 表 SQL。
- 新增 Bind / BindTx：写入模板来源绑定前，先在同一事务中 SELECT FOR UPDATE 锁定 profile 行，再验证 (template_id, version) 存在，最后写入 node_template_bindings.template_id、template_version、source=template 和配置 SHA-256。
- 该锁与 Delete / DeleteVersion 使用相同 profile 行锁；绑定与删除的事务顺序因此可串行化：先绑定则删除看到绑定并拒绝，先删除则绑定发现 profile/version 不存在并拒绝。
- 新增 PostgreSQL 集成测试覆盖 Store 入口、绑定与历史版本删除的并发竞争、解除绑定后的 profile 清理。测试依赖 CI 的隔离 PostgreSQL 凭据；必须以最新 head 的 PostgreSQL 17 Job 结果确认，不把测试代码提交视为测试已通过。
- 本切片没有切换旧全局模板 handlers，没有将旧 Apply/rollback 接入新绑定方法，也没有开放批量 Apply；下一步需把 profile-aware 读写 API 与现有绑定写入点统一迁移，再进入 Apply V2。


- 格式与最终并发断言修订：26e7c5deb69e4f84723aecf722bf075b6e8e3992 的绑定切片在 CI 启动前完成 gofmt 风格整理，并将测试改为真正并发启动 Bind 与 DeleteVersion；断言只允许两种串行化结果（绑定先成功且删除返回 ErrTemplateVersionInUse，或删除先成功且绑定返回 ErrTemplateVersionNotFound）。最终代码以紧随其后的修订提交为准。

- 测试数据修正：并发测试的 YAML fixture 使用 Go 字符串换行转义，避免把反斜杠字符写入 YAML 标量；修正后的最终 head 仍需重新跑完整 PR CI。


### 15.14.21 Batch D：现有模板绑定写入路径审计（2026-12-27）

对当前旧模板 API、Store 配置保存和 Agent 撤权路径进行定向检索，确认新 Profile Repository 尚未成为所有业务写入的唯一入口。以下事项列为下一批必须处理的代码缺口，不得把本次 Repository/BindTx 提交描述为已经完成 API 切换：

1. `handleApplyMihomoTemplate` 仍从旧全局表 `mihomo_template_versions` 读取模板，并直接写 `node_template_bindings`；没有写入新列 `template_id`，也没有调用 `TemplateProfiles().BindTx`。当前 Apply 仍是旧的 node_configs + pending snapshot invalidation 路径，不是 Apply V2 Generation/ACK/Activation 完整生命周期。
2. `handleRollbackNodeTemplate` 恢复历史配置时直接 upsert `node_template_bindings`，没有恢复 `template_id`。回滚的 `previous_source='template'` 必须同时恢复对应模板身份；独立配置必须将模板身份清空。
3. `handleDeleteMihomoTemplateVersion` 按 `template_version` 全局扫描绑定，没有按 `template_id` 限定；引入多模板后，同版本号的其他模板设备可能被错误阻止删除，孤儿绑定清理也可能误删其他模板的绑定。删除操作必须改为指定 `template_id` 并使用 Repository 的 profile 行锁和版本绑定检查。
4. `SaveApprovedNodeConfigContext` 将绑定改为 `source='independent'`、`template_version=0`，但 UPDATE 分支没有清空新增的 `template_id`，独立配置可能残留旧模板身份。必须在迁移到新列的测试环境中补充回归断言。
5. `handlePublishMihomoTemplate`、`handleGetNodeTemplateStatus` 仍只读写旧全局 draft/current-version/settings 和旧版本表；多模板 CRUD/status API 尚未接通新 Profile Repository。
6. `DeleteAgentBindingContext` 删除整条设备绑定记录，当前语义可保留；后续设备重注册与历史审计需确认不会复用旧模板身份。

下一批串行处理顺序：
- 先统一 Store 层绑定读写 API，保证 template / independent / untracked 的转换均原子更新 `template_id`、版本、来源和配置哈希；
- 再迁移 Apply、rollback、独立配置保存和设备撤权相关写入，增加模板身份保留/清除测试；
- 再迁移 publish、delete、status 和 draft API 到 profile-aware Repository，并补充跨模板同版本号删除隔离测试；
- 最后将模板应用/回滚接入 Apply V2 完整生命周期，之后才实现管理员批量设备选择和逐设备结果。


### 15.14.22 Batch D：模板身份历史回滚与 CI 失败修复（2026-12-27）

- PR head `73d8a759cdebcb6a523654ca990e774268544dc3` 的 Documentation validation、Agent image workflow 均通过；Installer Validation 失败。
- PostgreSQL 17 失败证据：`TestPostgresMigrationsSerializeConcurrentStartup` 与 `TestPostgresMigrationRunnerIsIdempotent` 仍断言 19 个迁移，实际已执行 20 个；这是新增 `00020_template_history_profile_identity.sql` 后未同步更新测试计数。
- 同一 PostgreSQL 17 测试还发现 `TestGetNodeTemplateStatusLoadsNodeConfigsInOneBatch` 因前置 `TestRollbackNodeTemplateFailsClosedOnBindingReadError` 永久 DROP 共享测试数据库中的 `node_template_bindings` 表而失败。修复测试夹具为临时改名并在测试结束时恢复，避免污染后续测试。
- 回滚逻辑此前读取当前绑定时没有读取 `template_id`，备份回滚前当前配置时写入 NULL，导致连续回滚会丢失模板身份；修复为同时读取并保存当前模板身份，并增加回归测试。
- 本节修复需以新 head 的三项必需 PR workflow 重新验证；未通过前不进入下一代码批次、不合并。


### 15.14.23 Batch E：PostgreSQL 模板状态测试表缺失问题的二次诊断（2026-12-27）

- 最新失败 head `1d2b6b24225af1f9c0b098e638c6f32c27a73d13` 的 PostgreSQL 17 日志显示：`TestGetNodeTemplateStatusLoadsNodeConfigsInOneBatch` 的绑定 INSERT 已成功，随后状态 handler 查询同一表时 PostgreSQL 报 `relation "node_template_bindings" does not exist`。因此该测试数据库中的表是在测试数据写入后、handler 查询前消失或改名；单纯“迁移未创建表”不能解释这一时序。
- 同一日志中 `DELETE FROM node_template_bindings` 对应 `injected revoke rollback` 触发器主动抛错，是撤权事务回滚测试的预期故障注入，不是成功删除表或绑定行的证据。
- 当前 PR 分支 `template_rollback_test.go` 已由永久 DROP 改为临时 RENAME，并注册 defer 恢复；源码顺序为先注册恢复 defer、后执行测试清理 defer，正常返回时恢复应先执行。此前 CI 仍失败，说明不能仅凭源码断言恢复污染问题已经解决。
- `newTemplateRollbackTestApp` 与状态测试均通过 `t.TempDir()` 路径调用 `openTestStore`；`postgresstore.Open` 按路径 SHA-256 派生 `s5m_test_<hash>` 数据库。现有日志未包含失败查询的 `current_database()`，尚不能实证测试是否连接到同一个数据库，也不能据此断言测试数据库隔离实现有缺陷。
- 本轮增加诊断输出：在回滚故障注入前、恢复后，以及状态测试开始时记录 `current_database()`、`current_schema()`、`to_regclass('public.node_template_bindings')`、迁移数量和 backend PID；状态查询失败时将相同诊断加入断言。下一轮以 PostgreSQL 17 job 原始输出对比数据库名，确定是否发生跨测试数据库污染或同库并发 DDL。
- 这是诊断性测试变更，不是根因修复。未修改历史 migration、未补建业务表、未绕过迁移；PR 保持 Draft/Open。诊断变更必须通过最新 head 的 PostgreSQL 17 与 Native Installer Go tests 后，才继续 Batch D 业务 API 接线。

### 15.14.24 Batch E：模板状态接口 NULL 扫描错误修复（2026-12-27）

- 复查 PostgreSQL 17 诊断后，确认 15.14.23 中“绑定表在 INSERT 后消失或改名”的初步推断不成立：回滚测试和模板状态测试使用不同的 `s5m_test_*` 数据库；回滚测试的表改名已恢复。
- `node_template_bindings.template_id` 在迁移 00019 中明确允许 NULL，以兼容独立配置及历史绑定。状态接口此前直接把该列扫描到 Go `string` 字段；测试插入的历史绑定没有 `template_id`，会在 `rows.Scan` 时失败并返回 HTTP 500。
- 修复：状态查询改为 `COALESCE(template_id, '')`，将数据库 NULL 规范化为空字符串，不改变数据库绑定来源或模板身份；回归测试明确断言旧绑定可读取且 template_id 为空。
- PostgreSQL 日志中 `relation "node_template_bindings" does not exist` 来自回滚测试主动改名表期间的预期故障注入，不是状态接口失败根因。保留诊断输出以便后续若再出现真实数据库问题时定位；后续可在确认稳定后清理诊断噪声。
- 本修复仅覆盖状态查询的 NULL 兼容性，不代表多模板 Profile API、批量 Apply、Apply V2 生命周期或 Batch D 完成。必须以修复后同一最新 head 的 PostgreSQL 17、Native Installer、Agent Runtime、Standard/RouterOS 镜像及文档检查结果验收。

### 15.14.25 Batch D：多模板 Profile HTTP 生命周期 API 接线（2026-12-27）

- 新增受管理员认证路由：模板列表、创建、详情、元数据更新、删除、草稿保存、发布、版本列表、历史版本删除。
- Handler 统一通过 `Store.TemplateProfiles()` 调用 PostgreSQL Repository，不直接访问 Profile 表；生命周期写操作使用现有 `configPublishMu` 串行化。
- 请求校验模板 ID、显示名称、平台范围和 YAML；默认模板禁止删除；被设备绑定的模板/版本由 Repository 拒绝删除；当前发布版本禁止删除。
- 新增 API 生命周期回归测试，覆盖默认 Profile 保留、Profile 创建/列表/元数据更新、草稿保存、连续发布版本、历史版本删除及 Profile 删除。
- 现有单模板兼容 API、旧全局模板状态 API 和单设备 Apply/rollback 仍保留，尚未切换到 Profile-aware 批量 Apply；此提交不能标记 Batch D 完成。
- 仍需在后续批次接入 Profile-aware Apply / rollback / status、平台兼容筛选、批量设备选择和逐设备结果，并统一走 Apply V2 Generation/ACK/Activation/receipt/Locked 生命周期。必须由最新 head PostgreSQL 17 与 Native Installer CI 验证本 API 测试。

### 15.14.26 Batch D/E：Profile 发布并发保护与当前 head 验证记录（2026-12-27）

- 修复编译错误后的 head `b25a46adef772e93982a375f3b1900536cf9aca2`，其 PR 工作流全部完成成功：
  - Documentation validation；
  - Installer Validation 中 Agent Runtime、PostgreSQL 17、Native Server Installer；
  - Agent image workflow 中 Standard 与 RouterOS 构建验证。
- Agent 镜像工作流的 Stage、Promote、Release 等发布任务均按预期跳过；没有发布镜像。
- Native Server Installer 的 Web JavaScript 语法检查、Server build、Go tests 和 Agent list handler benchmarks 均完成成功。
- 以上结果只证明 `b25a46a` 这个 head 的 CI；后续提交必须重新验证，不能沿用该结果。
- 并发审计确认：Profile publish handler 先读取草稿并校验，再调用 Repository 发布；进程内 `configPublishMu` 无法覆盖多实例之间的草稿并发更新。原 Repository 发布事务只锁 profile 行并使用 handler 传入的旧 YAML，没有核对数据库当前草稿，存在发布未被本次校验的旧草稿的竞态。
- 修复：新增 `PublishDraft`。事务内 `SELECT ... FOR UPDATE` 同时读取当前版本与数据库草稿，并与 handler 已校验的草稿逐字比较；不一致时返回 `ErrTemplateDraftChanged`，HTTP 映射为 409 Conflict。草稿匹配后，在同一事务写入不可变版本、SHA-256 并递增 current_version。数据库行锁覆盖多实例并发，不依赖进程内 mutex。
- 原通用 `Publish` 保留给 Repository 并发版本号测试及内部调用；HTTP Profile publish 已切换为 `PublishDraft`。
- 新增 PostgreSQL 集成回归测试：读取已校验草稿后并发替换数据库草稿，再尝试发布旧草稿，必须返回 `ErrTemplateDraftChanged`。
- 本次修复提交：
  - `8196b5af5aae9fcc814d26214a3a6656bc921334`：Repository 增加事务内草稿一致性保护；
  - `7037609dfa01c3fb89ab3dd6cdc964f10f84f49f`：HTTP handler 改用 PublishDraft 并将草稿冲突映射为 409；
  - `afd4c3685452e9f2703e8c0c0111e3bffcf32b2b`：增加 PostgreSQL stale-draft 测试；
  - `89a907503943b0dd6d12a9f20a45bf457eb27f93`：修正测试 YAML 换行 fixture。
- 最新代码 head 为 `89a907503943b0dd6d12a9f20a45bf457eb27f93`；上述修复尚未由该最新 head CI 验证。必须重新执行五项必需 PR 检查后才能标记通过。
- 管理后台仍使用旧 `mihomo.template.*` WebSocket RPC，尚未接入 Profile REST API；Apply/rollback/status 尚未全部迁移到 Profile identity 和 Apply V2；平台筛选、批量选择、逐设备 Apply 结果仍未实现。Batch D 仍未完成。


### 15.14.27 Batch D：Profile Apply / rollback 与 Apply V2 生命周期差距复核（2026-12-27）

- 当前 PR head：`e218fa5e755661e677776c0fe84f543d67906e93`。该 head 的五项必需 PR 检查均已完成成功：Agent Runtime、Native Server Installer、PostgreSQL 17、Agent Standard 镜像、Agent RouterOS 镜像；Documentation validation 也成功。Stage/Promote/Release 按预期 skipped，没有发布镜像。
- 复核 `server/internal/app/template.go`：旧 `handleApplyMihomoTemplate` 仍从全局 `mihomo_template_versions` 读取版本，写入 `node_configs` 与 `node_template_bindings`，绑定身份固定为 `default`。它会调用 `invalidatePendingAgentApplyTx` 使既有 pending Apply 失效，但没有创建新的 Apply V2 Generation，也没有创建可由 Agent WebSocket 下发的 pending Apply snapshot。
- 复核 `handleRollbackNodeTemplate`：仍直接从 `node_template_history` 读取 YAML 并更新 `node_configs` / binding；同样只失效 pending snapshot，没有创建新的 Apply V2 Generation。其成功响应称已恢复配置，但 Agent 下一次普通请求不会因此得到新的批准配置。
- Agent WebSocket 的配置请求路径只下发 `PendingAgentApplySnapshot`；没有 pending snapshot 时，最多回放已终结 receipt / 当前 active snapshot，否则返回 `config.not_approved` / `apply_required`。因此旧模板 Apply/rollback 的数据库写入与 Agent 实际激活生命周期脱节，属于已由代码路径确认的阻断问题，不是单纯缺少 UI。
- 复核 `server/web/app.js`：模板页面仍通过旧 `mihomo.template.get/nodes.get/save/publish/apply/rollback/delete` Browser WebSocket RPC；Apply 每次只传一个 `machine_code`，尚未使用新 Profile REST API，也没有多模板选择、平台兼容筛选、管理员手动多设备选择和逐设备结果汇总。
- 新 Profile REST API 目前覆盖 Profile CRUD、草稿、发布和版本管理；尚无 Profile-aware Apply/rollback/status 路由。现有 Profile Apply 缺口不能通过仅将 UI 改成调用 REST API 解决，必须先完成服务端 Apply V2 事务设计和测试。
- 下一批实施顺序：先抽取可复用的 Apply V2 snapshot/generation 创建事务入口，确保 policy review gate、Generation fence、ACK、Activation、failed receipt、Locked/fail-closed 与普通配置 Apply 共用一致生命周期；再实现 Profile-aware 单设备 Apply 与 rollback，并为每台设备独立校验/快照/结果；随后补平台兼容筛选和管理员显式选择的批量编排；最后将管理端 UI 从旧 RPC 切换到 Profile REST API，并增加真实 router/admin-auth 测试。
- 批量操作必须逐设备独立事务/失败结果，一个设备失败不得污染其他设备；不得自动推送全部设备。未完成 Apply V2 之前，不得把旧直接写库 handler 包装成批量 Apply。
- 本节为静态代码审计与执行顺序记录，本轮没有修改业务代码；PR 保持 Draft/Open，未部署、未发布镜像、未触碰真实 Agent 设备。下一步开始审计并抽取 Apply V2 创建事务入口，先补服务端集成测试，再迁移 Profile Apply/rollback。

### 15.14.28 Batch D：统一 Apply V2 入口与 Profile 配置持久化边界审计（2026-12-27）

- 最新审计基线仍为 PR #674 head `691c8205f7310d0bec4add97fcb3d2299c2037dc`。该 head 的 Documentation validation 已通过；Installer Validation 和 Agent image workflow 在本次查询时仍运行中，不能把它们记为通过。
- 已确认现有统一入口位于 `server/internal/agent/apply_service.go`：`ApplyService.CreateApprovedSnapshot` 先读取 Agent authorization revision，再调用只读 candidate builder，最后通过 `PrepareAgentApplySnapshotWithFence` 创建快照；Repository 在 serializable transaction 内复核授权 revision、saved draft SHA256、策略复核标记、稳定 Agent identity、注册状态、撤权清除 outbox 和现有 pending transaction。此入口是后续 Profile Apply 应复用的唯一 generation 创建路径，不应另造第二套 generation 分配器。
- App 层唯一显式入口为 `App.createAgentApplySnapshot`，在调用 ApplyService 前持有 `policyMutationMu`；Browser RPC `node.config.apply` 另持有每设备 WebSocket command lock，生成 request ID 后调用该入口。Agent WebSocket 仅下发持久化 pending snapshot，ACK 和 Activation 分别通过 Store/Repository 的精确 request ID + generation + digest 校验。
- 发现必须处理的持久化语义：`Store.SaveApprovedNodeConfigContext` 会在同一事务中失效旧 pending snapshot、写入 `node_configs`、清除 policy review gate，并将 `node_template_bindings` 强制改为 `source='independent'`、`template_id=NULL`。因此不能直接用它保存 Profile 派生 YAML，否则会丢失模板来源身份；也不能先调用它再声称 Profile Apply 已完成。
- 旧 `handleApplyMihomoTemplate` 与 `handleRollbackNodeTemplate` 仍直接写 `node_configs` / binding 并调用 `invalidatePendingAgentApplyTx`，没有创建新 generation；该失效动作会把旧 pending / acknowledged-awaiting-activation transaction 终结为 failed，但不会为新 YAML 建立可下发的新 pending snapshot。
- 设计约束：Profile Apply 必须在持久化事务中同时完成：(a) 锁定并验证 profile/version 与设备平台兼容性；(b) 保存最终、经 Master 动态策略和 Agent runtime capability 合成的节点 YAML；(c) 保存 `template_id + template_version + source=template + config_sha256` 绑定；(d) 创建新的 Apply V2 generation/snapshot。上述动作应共享一个 PostgreSQL transaction / 同一稳定 Agent identity 锁顺序，避免配置已保存但 generation 未创建，或 generation 已创建但模板绑定未更新的半完成状态。
- 不能简单在旧 handler commit 后调用现有 `createAgentApplySnapshot`：这会形成两个事务；第二步失败时数据库已换成新 YAML/绑定但没有新 pending generation。也不能在生成候选前清理 review gate；必须保留现有 review gate、authorization revision、draft digest 和 lifecycle heartbeat fence。
- 建议下一步将 Repository 的快照创建拆为可复用的 transaction-scoped primitive（接收调用方已开启的 `*sql.Tx`，内部执行现有身份/授权/生命周期/Generation 检查和插入），并保留当前公开方法作为开启 serializable transaction 的包装。再由 Profile Apply repository use-case 在同一事务内更新 node config、template binding 和 Apply snapshot。需要明确事务锁顺序与现有撤权、SaveApprovedNodeConfig、profile delete/bind 路径一致，并补 PostgreSQL 17 并发/故障回滚测试。
- Profile rollback 不能直接恢复历史 YAML 后结束；它应先读取并校验历史 YAML 与 profile identity，再以相同的 transaction-scoped Apply V2 primitive 创建新 generation，回滚历史记录也要在同一事务中写入。
- 本轮只完成静态审计和方案入账，没有改业务代码、没有部署或触碰真实 Agent。下一步实施顺序：抽取 transaction-scoped Apply V2 primitive → 先给普通显式 Apply 保持行为不变的回归测试 → 新增 Profile Apply/rollback 原子事务 → 增加失败注入、并发和 generation fence PostgreSQL 测试 → 再接入批量 API/UI。

### 15.14.29 Batch D：Apply V2 transaction-scoped primitive 首轮实现与模板候选生成依赖（2026-12-27）

- 在 `server/internal/persistence/postgres/agent_apply.go` 抽取 `prepareAgentApplySnapshotTx`，并新增导出方法 `PrepareAgentApplySnapshotWithFenceTx(ctx, tx, ...)`。原有 `PrepareAgentApplySnapshot*` API 保留原行为，仍由 Repository 开启 SERIALIZABLE 事务、调用事务级 primitive 并负责 commit；调用方 Tx API 不提交、不回滚调用方事务。
- `server/internal/app/store.go` 新增 `PrepareAgentApplySnapshotWithFenceTx` Store 转发入口，使用 `*sql.Tx` 让 app 层可在单个事务内组合 Apply Generation、节点 YAML、模板绑定和历史快照。
- `server/internal/app/agent_apply_revocation_race_postgres_test.go` 新增 PostgreSQL 集成测试：调用方回滚后 Apply Generation 数量为 0；调用方提交后 Generation 持久化且数量为 1。测试使用 SERIALIZABLE 事务，与现有授权版本、saved-draft digest、生命周期心跳、撤权 outbox、设备稳定身份 fence 共用原逻辑。
- 对应提交：`f68f70ff825330ab2e3cac1e338e87a4acd832e0`（Repository primitive）、`94c2e07467ddf44234612b9725480c6c1c92f1ad`（Store 入口）、`7e70c3b71125ea3631219cd51ea51f366870fa2b`（提交/回滚集成测试）。本节写入时，`7e70c3b` 的 Documentation validation 已通过，Installer Validation 与 Agent image workflow 仍 pending、尚无 jobs；代码和 PostgreSQL 测试尚未由该 head CI 证明通过。
- 当前普通 Apply 仍通过 `ApplyService.CreateApprovedSnapshot` → `PrepareAgentApplySnapshotWithFence`，因此原有对外调用链没有切换到 Tx API，也没有改变普通 Apply 的提交时机。事务级 API 只供后续原子化 Profile Apply/rollback 使用。
- 继续审计 `buildNodeConfigCandidateContext`：它固定读取当前 `node_configs` YAML，再通过 `mergeManagedProxySections` 与 Master 动态策略合并；`buildAgentApplyYAML` 还要求已有管理员保存的非空 YAML，并把该 YAML digest 作为 Apply fence。Profile Apply 不能把 Profile YAML 直接写入 `node_configs` 后再调用原 builder，否则会形成先写后建 Generation 的两事务问题，也会使 fence 对比的变成新 YAML 而不是构建候选时审核过的旧草稿。
- 下一步必须新增纯函数/只读候选构建路径：输入 Profile 不可变版本 YAML，复用 Master 动态代理策略、DNS policy、设备 Secret、平台 runtime capability 合并；同时独立读取并返回当前已批准 node config 的 digest 作为并发 fence。候选生成不得写数据库或清除 policy review gate。若设备没有已保存的批准配置，须明确 fail-closed 返回，不得绕过现有管理员审核流程。
- Profile Apply 的事务顺序需先锁定并验证 Profile/version（包括 platform_scope 与 Agent 可信 runtime capability），然后在同一个 SERIALIZABLE 事务中以旧 node_config digest 调用 Tx snapshot primitive，再写最终 YAML、调用 `TemplateProfileRepository.BindTx` 写入 template_id/version/source/config_sha256，并记录当前配置历史；任何一步失败整体 rollback。必须确保 profile version 不会在候选构建与提交间被删除或改变，候选 YAML 摘要与绑定摘要完全一致。
- 当前不实施批量 API/UI：先完成单设备 Profile Apply/rollback 的原子生命周期和 PostgreSQL 集成测试，再以逐设备独立事务实现手动批量应用。一个设备失败不能回滚其他设备，也不能自动选择全部设备。
- 本轮没有合并、部署、发布镜像或修改真实 Agent。下一阶段：实现只读 Profile 候选构建器及其 DNS/Secret/platform tests；随后实现单设备 Profile Apply 原子事务，再实现 rollback。

### 15.14.30 Apply Tx primitive 首轮 CI 编译失败与修复（2026-12-27）

- head `5b2e3f13806424acddcb01aa39e2dbd1da8088f7` 的 Installer Validation run `52081408287` 中，PostgreSQL 17 test runner 和 Native Server Installer 的 Go tests 均因同一编译错误失败：`server/internal/persistence/postgres/agent_apply.go:267-299 undefined: err`。Agent Runtime 成功；Agent image workflow 成功；Documentation validation 成功。
- 根因：抽取事务级 `prepareAgentApplySnapshotTx` 时，原方法体之前依赖外层 `err` 变量；新 helper 在 `lifecycle` 读取处没有声明该变量。该失败属于本次抽取引入的 Go 编译问题，不是 PostgreSQL 17 服务启动或迁移失败。
- 已在 `788d9b8fccf114281cb87e0808662c7e159430dd` 增加局部 `var err error`，供 lifecycle 查询和 pending transaction 查询共用。新 head 的 Installer Validation、Agent image、Documentation 三个 workflow 已触发，尚待完成；修复暂不能标记 CI 通过。
- Profile 候选生成依赖确认：现有 `buildNodeConfigCandidateContext` 先调用 `BuildConfigForMachineContext`，再将保存的节点 YAML 作为自定义层调用 `mergeManagedProxySections`，随后重新应用 Master Bootstrap/普通 DNS、代理可用性 fail-closed 和 `normalizeAgentProxyConfig`。Profile 候选必须把不可变 Profile YAML 作为自定义公共层传入相同合并流水线，不能直接把 Profile YAML 写入 `node_configs` 后调用旧 builder。
- `mergeManagedProxySections` 会把 Master 生成的设备 Secret 和 mode 覆盖到模板层，并由 Master 接管 proxies、proxy-groups、managed rules；DNS policy 在合并后重应用。Profile builder 还必须验证平台专属 `tun` 配置和 Agent 可信 runtime capability，且独立返回旧批准 `node_configs` 的 digest 作为 snapshot fence。当前 `buildNodeConfigCandidateContext` 返回的 existing `NodeConfig` 可用于旧摘要，但候选生成函数不得执行数据库写入。
- 下一项实现应先抽取 `buildNodeConfigCandidateFromBaseContext(ctx, machineCode, baseYAML)`，使现有普通候选继续以 saved node YAML 为 base，Profile 候选以 Profile immutable version 为 base；抽取后先验证普通候选字节级/语义级行为不回归，再添加 Profile 平台/Secret/DNS 测试。之后再实现同一事务内 Apply snapshot + YAML + binding + history。
- 本轮未合并、未部署、未发布镜像、未触碰真实 Agent。

### 15.14.31 Batch D：统一候选构建器抽取与 Profile 候选测试（2026-12-27）

- `server/internal/app/configgen.go` 新增只读公共层候选构建函数 `buildNodeConfigCandidateFromBaseContext(ctx, machineCode, baseYAML)`；普通设备候选继续使用保存的 node YAML 作为 base，新增 `buildMihomoTemplateCandidateContext` 使用不可变 Profile YAML 作为 base。两者共用同一条 Master 生成、设备 Secret/mode/proxies/groups/rules 合并、DNS policy 重应用、fail-closed 和 `normalizeAgentProxyConfig` 流水线。
- 该函数不写 node_configs、不修改模板绑定、不清理 policy review gate；现有 `buildNodeConfigCandidateContext` 仍返回原保存配置，供现有候选摘要和管理员复核路径使用。Profile builder 当前仅完成候选生成层，不执行 Apply，也尚未验证/绑定可信 runtime capability 的平台快照。
- `server/internal/app/configgen_test.go` 新增 `TestMihomoTemplateCandidateUsesManagedDeviceAndDNSLayers`：验证模板内伪造 Secret 被设备专属 Secret 覆盖、mode 由 Master 接管、模板 TUN 公共块保留、DNS 开关和 resolver 被 Master 管理策略覆盖、无授权代理时普通 DNS fail-closed 为 `rcode://refused`。
- 代码提交：`26bcde10b520beda0534a64532994f28f047b31d`；测试提交：`678d7e12c4c1349f948f5e2e1e8e5fbe1324c189`。这些提交之后仍需在最新 PR head 上等待 CI，不能仅凭测试代码存在宣称验证通过。
- 后续 Profile Apply 还必须先检查 profile platform_scope 与 Agent 当前可信、未过期 runtime capability；对 Linux/RouterOS TUN 参数执行平台专属约束；并以当前已批准 node_configs YAML 摘要作为旧草稿 fence。之后同一 PostgreSQL SERIALIZABLE 事务内调用 `PrepareAgentApplySnapshotWithFenceTx`、写最终 YAML、写 template_id/version/source/config_sha256、保存 history。当前尚未接入这些写操作。
- 本轮未合并、未部署、未发布镜像、未触碰真实 Agent。

### 15.14.32 Batch D：Profile 事务锁定与平台能力候选约束（2026-12-27）

- `TemplateProfileRepository.GetVersionTx(ctx, tx, templateID, version)` 新增：在调用方事务中对 Profile 行执行 `FOR UPDATE`，读取 Profile 元数据和精确不可变版本；profile 不存在与版本不存在分别返回既有 typed errors。Profile 锁与 `Delete` / `DeleteVersion` 共用，可供后续原子 Apply 在提交前阻止模板范围修改或版本删除。
- `template_profiles_test.go` 在 Profile 生命周期集成测试中覆盖事务内读取指定 Profile/version、验证 `platform_scope`、版本号和不可变 YAML，再由调用方控制 rollback。
- `buildMihomoTemplateCandidateForRuntimeContext` 新增严格候选路径：对 runtime capability JSON 执行既有 `DecodeRuntimeCapabilitySnapshot` 校验（含 received_at 新鲜度、平台/TUN 字段一致性），仅接受显式 `linux_container` / `routeros_container`；按 Profile `platform_scope` 匹配；要求 Agent 专属 Mihomo Secret 已存在，防止候选构建阶段隐式创建凭据；最后对 RouterOS 应用现有 TUN-off / Linux 专属参数清理。
- `configgen_test.go` 新增 Linux 兼容、RouterOS 兼容、平台不匹配、未知平台和过期能力快照测试，并验证 RouterOS 最终候选关闭 TUN 且不保留 `auto-route`。
- 对应提交：`13b690de612f5c9652189eb0b39ddd831820428f`、`672d64c96881c5014f7ba024fac8ce0020ef22e1`、`dd333146ab5e60ed780a6d892c0029e374ca7c59`、`0d0c5ec38ee4abd242e7aed2a34a1e4020ebcb35`、`a69275ccf0f6ee1f94b58f7407e011c76a156170`、`b8863b581cf2e15b7d00e871e9ad422d330e8ff6`。
- 注意：候选生成的底层 `BuildConfigForMachineContext` 仍有 get-or-create Secret 逻辑；新 Profile runtime helper 先确认设备 Secret 已存在，故该路径不会触发创建。普通候选路径既有行为未改变。
- 本节所列代码与测试尚未由最新 head CI 验证。下一步应基于 `GetVersionTx`、runtime candidate helper 和 `PrepareAgentApplySnapshotWithFenceTx` 实现单设备 Profile Apply 原子 use-case：在同一 SERIALIZABLE Tx 内锁 profile/version、通过旧批准 YAML digest 和授权 revision fence 创建 Generation、写历史、更新 node_configs、调用 BindTx；任何一步失败必须整体回滚。

### 15.14.33 Batch D：Profile 配置、绑定与历史的事务级持久化原语（2026-12-27）

- `TemplateProfileRepository.ApplyConfigTx(ctx, tx, machineCode, templateID, version, expectedYAML, candidateYAML)` 新增：在调用方事务中锁定当前 node_configs 并比较旧 YAML，读取并锁定既有模板绑定，写入上一份配置及 template identity 历史、保留最近 20 条历史、CAS 更新 node_configs，再通过 `BindTx` 写入 template_id/version/source/config_sha256。方法不自行 commit/rollback。
- 该方法要求调用方在同一个事务中先调用 `GetVersionTx` 锁定 Profile/version，并在调用本方法前通过 `PrepareAgentApplySnapshotWithFenceTx` 创建 Apply V2 snapshot；任一步失败都应由调用方 rollback。它没有自行创建 Generation，避免形成第二套 Apply 生命周期。
- `template_profiles_test.go` 新增 PostgreSQL 集成测试，分别验证 caller rollback 时 node_configs、binding、history 均无残留，以及 caller commit 时配置、模板绑定和历史记录一起持久化。
- 代码提交：`372e7961c38f4b15a77f64d621a5019f7142ae12`；集成测试提交：`695b6069b501a56c959e7756247965cead35270f`。最新 head CI 尚待完成，不能标记测试已通过。
- 该原语仍未接入 HTTP handler，也未与 Apply Generation primitive 组成实际 Profile Apply use-case；没有任何 Profile Apply 已发送到 Agent。下一步实现 App 层 use-case：候选生成前读取批准 YAML、policy review gate、authorization revision 和可信 capability；候选生成后开启 SERIALIZABLE Tx，`GetVersionTx` 复核版本与平台范围，调用 `PrepareAgentApplySnapshotWithFenceTx`（以旧批准 YAML digest 为 fence），再调用 `ApplyConfigTx`，最后一次 commit。使用稳定唯一 request_id；不允许旧 handler 先写配置再另行创建 Generation。
- 本轮未合并、未部署、未发布镜像、未触碰真实 Agent。


### 15.14.34 Batch D：Profile Apply V2 App 用例接入与 Server CI 建立（2026-12-27）

- 新增 `server/internal/app/template_profile_apply.go`，实现统一 Profile Apply V2 App 用例：按顺序检查模板/不可变版本、设备策略复核门禁、已批准 YAML、授权 revision、可信 runtime capability；使用现有 `buildMihomoTemplateCandidateForRuntimeContext` 生成设备专属候选。
- 候选生成后开启 PostgreSQL SERIALIZABLE 事务，通过 `GetVersionTx` 锁定 Profile 并复核平台范围与版本 SHA；再次复核 runtime capability JSON 未变化；同一事务内调用 `PrepareAgentApplySnapshotWithFenceTx`（以旧已批准 YAML digest 和授权 revision 为 fence），再调用 `ApplyConfigTx` 保存历史、候选 YAML 与 template_id/version/source/config_sha256，最后一次 commit。任何失败由调用方 rollback，不会单独留下 Generation 或配置绑定。
- 旧默认模板 HTTP/WebSocket Apply 入口已改为委托同一 App 用例（template_id=default），新增 `POST /api/v1/mihomo/templates/{templateID}/apply`，返回 request_id 与 Generation。前端旧 RPC 仍可通过默认模板入口工作；多 Profile 前端管理和 WebSocket RPC 清理尚未完成。
- 修正旧接口缺失模板版本时的错误语义：保留 404，不应先因设备授权/运行时检查而返回冲突。对应提交：`224fedc5e488bd516862ee52d1b828b896e78d50`、`ef27f1515266ea0e4b7a1cc55e92217a1079c177`。
- 新增 `.github/workflows/server-ci.yml`：在 dev push 与相关 PR 上使用 PostgreSQL 17 一次性服务，执行完整 `run-postgres-tests.sh`、`go vet ./...` 和 Server build。首次执行发现脚本没有可执行权限，CI 命令已修正为显式 `bash scripts/lib/run-postgres-tests.sh`。对应 CI 基础设施提交：`8e41c9ecf568a8db312f0f09c59c7c7a16fc184d`、`ef3ec69d3776060fa14c08adcf17573d0dd9961f`。
- 验证状态：run `52084446537` 因脚本权限调用方式失败；run `52084567767` 是修复前的旧 workflow 版本，同样未进入 Go 测试；修复后的 run `52084610996` 当前仍在执行，尚未取得 PostgreSQL 17 测试、go vet 或构建结果。不能将本批标记为验证通过。
- 下一步：先取得修复后 CI 的完整结果并修复失败；随后实现 rollback V2（恢复 YAML、template identity、历史记录和 Generation 同事务），再统一 WebSocket RPC/前端 Profile REST 调用，并补并发 Apply、撤权、能力变化、配置冲突、事务失败和失败恢复测试。
- 本批未合并到 main，未部署或发布镜像，未触碰真实 Agent。PR #674 仍保持 Open/Draft，base=main；本批 dev 提交未自动并入该 PR。


### 15.14.35 Batch D：D1 Server CI 通过与 D2 Rollback V2 事务审计（2026-12-27）

- dev 当前 head：34c0c0cb857c8a518f87b5ede37ad4165345c54d。针对该精确 head 的 Server CI run 52084867542 已完成，job `PostgreSQL 17 tests, vet, and build` 结论为 `success`：完整 PostgreSQL 17 测试、`go vet ./...`、Server build 三个步骤全部 success。D1 的 Server CI 门槛由此通过；这不等同于 PR #674 的五项全仓 CI 门禁通过。
- PR #674 当前仍为 Open/Draft，base=`main`，head=`plan/agent-control-plane-dns-isolation`，head SHA=`a89c25fef2d264b093e698eec55b135bedf4858d`。该 PR head 与 `dev` 当前 head 不同；它继续作为方案/审计入口，不把 `dev` 的 CI 成功误报为 PR #674 head 的检查结果，不更改 PR base、不合并。
- D2 对 `server/internal/app/template.go: handleRollbackNodeTemplate` 的只读审计确认：当前回滚使用非 SERIALIZABLE 事务，读取最近一条 `node_template_history`，调用 `invalidatePendingAgentApplyTx` 终止旧快照，再恢复 YAML 和模板绑定；它没有创建新的 Apply V2 Generation，也没有在事务内检查历史模板不可变版本是否仍存在或复核历史 Profile 的 platform_scope。该路径因此不能满足统一 Apply V2 生命周期要求。
- 历史身份约束：`00019_mihomo_template_profiles.sql` 将 `template_id` 作为 Profile 外键；`00020_template_history_profile_identity.sql` 为历史记录增加 `previous_template_id` 外键并将旧 template 来源归属 default。历史记录没有对 `previous_template_version` 建立不可变版本外键；版本删除流程主要检查当前设备 binding。因此 Rollback V2 必须显式锁定并验证历史 Profile/version，不能仅凭 history 中的 ID/version 恢复绑定。
- 来源语义必须区分：`source=template` 时，要求 `previous_template_id` 与 `previous_template_version` 对应的 Profile 和 immutable version 均存在，并校验平台范围与当前可信 runtime capability；`source=independent` 时不得虚构或恢复 Profile 绑定，恢复后应保持 independent provenance。
- 现有 `template_rollback_test.go` 的基础 fixture 只写入 dedicated credential 和普通历史 YAML（例如 `previous-yaml`），没有建立已注册 Agent identity、authorization revision、可信 runtime capability、有效模板版本及设备 Mihomo Secret；这些旧 handler 测试不能直接证明 Apply V2 rollback 正确。需要将成功路径和并发/撤权/能力变化测试迁移到隔离 PostgreSQL fixture，并保留错误路径的 fail-closed 检查。
- D2 实施顺序：先新增 Repository 事务原语，在调用方 SERIALIZABLE Tx 内锁定当前 node config/history/绑定；template 来源锁定 Profile/version 并校验；写入回滚前配置历史；CAS 更新恢复后的候选 YAML；按来源写回 template 或 independent binding；与 `PrepareAgentApplySnapshotWithFenceTx` 在同一事务创建新 Generation；仅在一次 commit 成功后返回。失败统一 rollback，不允许留下孤立 Generation、YAML 或 binding。候选构建应复用当前无副作用的 managed base builder，并重用当前 policy review gate、authorization revision、runtime capability 新鲜度与设备 Secret 约束。
- 必测：template/independent 两类成功回滚；历史 Profile/version 缺失；平台不匹配；授权撤销/策略复核拒绝；runtime capability 变化或过期；配置摘要 fence 冲突；并发回滚；事务中途失败/commit 失败；旧 pending generation 的终止和新 generation 的 pending/locked 恢复。不得将旧 `invalidatePendingAgentApplyTx` 当作新 Generation 的替代。
- 本节仅完成 D2 代码路径、schema 和现有测试 fixture 的审计与实施边界确认；D2 业务代码尚未修改或提交。下一步按上述原子事务方案实现 Repository + App use-case + PostgreSQL 集成测试，再接 D3 RPC/REST/前端批量应用。
- 本轮没有合并到 main、没有发布镜像、没有部署或触碰真实 Agent。

### 15.14.36 Batch D2：Rollback V2 实现、测试夹具修正与 SmartDNS runtime 定向扫描（2026-12-27）

- D2 已从审计进入业务实现，代码当前基线（台账提交前）为 `178a4744bed0f66390e51ea3f41201f303852797`。旧 `handleRollbackNodeTemplate` 已改为委托 `rollbackMihomoTemplateProfile`，不再直接恢复 YAML 并失效旧快照。
- Rollback V2 当前实现：读取最近历史快照；拒绝空 YAML、未知来源和不一致来源字段；template 来源要求 Profile 与 immutable version 存在，并在事务中锁定复核 Profile 平台范围和版本 SHA；independent 来源不得推断或绑定 default Profile；通过策略复核 gate、授权 revision、可信且新鲜 runtime capability 和已存在的设备 Mihomo Secret 生成候选；以 SERIALIZABLE 事务创建新的 Apply V2 Generation，并对当前批准 YAML digest 做 fence；同一事务锁定并复核历史行、保存回滚前历史、CAS 更新候选 YAML、恢复来源绑定并裁剪历史记录，最后单次 commit。任一步失败均回滚事务。
- 对 Agent 存在 unresolved Apply 的情形不调用旧 `invalidatePendingAgentApplyTx` 强行清除；新的 Apply V2 快照创建会按现有生命周期规则拒绝覆盖未完成 Generation。新增测试覆盖该 fail-closed 行为，确认 YAML、历史和 Generation 计数不发生部分变化。
- 新增/调整 PostgreSQL 测试覆盖 template 来源成功、independent 来源成功、缺失历史版本、缺失当前配置、绑定表读取失败、回滚前来源历史留存、未完成 Apply 拒绝覆盖。测试夹具需要完整的 Agent 注册身份、运行能力、设备 Mihomo Secret 和最近心跳时间。
- CI 纠错记录：run `52086063086`（旧代码 `a9203768`）曾因测试夹具未提供 default immutable version 失败；run `52086404170`（`b0eeb158`）发现测试夹具缺少 `agent_lastseen`，且部分 SQL YAML 字符串没有正确使用 PostgreSQL escape string，导致一项测试断言比较了不同字节内容。已在后续测试夹具提交中补齐心跳时间并修正 `E'...\\n'` 转义。上述失败均不能算作 D2 通过。
- 当前 CI 状态：run `52086762590` 针对中间提交 `66e88201705a0c53b8148a33e8b727a5bf67c9a8` 仍在 PostgreSQL 17 测试阶段；它不包含最后的 `agent_lastseen`/SQL 转义夹具修正。包含这些修正的代码提交 `178a4744bed0f66390e51ea3f41201f303852797` 对应 run `52086907319` 处于 pending，必须以该最终 SHA 的 CI 结果作为 D2 验证门槛。`go vet` 和 build 尚未对最终 SHA 验证。
- SmartDNS runtime 定向扫描固定在 `178a4744bed0f66390e51ea3f41201f303852797`：检查 Agent main/runtime lifecycle、健康检查、Dockerfile/compose、s6 Mihomo/Agent 服务、默认配置、配置事务与崩溃恢复、授权撤销、遥测、RouterOS 配置、部署脚本、Host Isolation runtime/systemd、Agent 镜像 workflow 和部署测试。上述运行时代码、镜像、健康检查及部署路径未发现 `smartdns`、`no-smartdns`、6053 或 6054 残留。
- 本次定向扫描中仍有的非运行时引用：`server/internal/app/agent_websocket.go` 仅丢弃旧 heartbeat 中的 SmartDNS 诊断字段；`scripts/tests/agent-deploy-canonical-ownership.sh` 保留禁止 SmartDNS 回归的断言；部署说明写明镜像不含 SmartDNS runtime；历史架构文档及 `00010_remove_master_smartdns_settings.sql` 保留迁移与移除证据。它们不是 Agent runtime 组件，不应为追求全仓零字符串而删除。此处为重点路径定向扫描，不宣称全仓所有历史文本均无该字符串。
- D2 目前仍标记为实现中、未通过最终 CI。下一步先等待 run `52086762590` 收敛，再验证 `178a474` 对应最终 run；如有失败按日志修复并重跑。最终 Server CI 通过后，再批量完成 D2 并发/撤权/能力变化/事务提交失败覆盖，再推进 D3 WebSocket RPC 与前端 REST 批量应用。
- 本批未合并 main、未更新 PR #674 base、未发布镜像、未部署或触碰真实 Agent。


### 15.14.37 Batch D2：最终 CI 失败定位、回滚测试断言校正与复验启动（2026-12-27）

- 已读取最终代码 SHA `178a4744bed0f66390e51ea3f41201f303852797` 对应的 CI run `52086907319` 完整失败日志。PostgreSQL 17 测试套件只有一条明确的 Go 测试失败：`TestRollbackNodeTemplateRestoresConfigAndAllowsMissingBinding`，失败位置为 `template_rollback_test.go:88`；日志显示回滚成功响应已返回，但测试错误地要求候选 YAML 保留 `mixed-port: 7891`。
- 根因是测试把 `mixed-port` 当作模板公共层字段，但当前配置合并流水线由 Master 统一管理监听端口并归一化为 `mixed-port: 7890`。该差异符合既定配置所有权边界，不应修改生产候选生成器去接受模板覆盖 Master 管理字段。
- 已在 `server/internal/app/template_rollback_test.go` 将该成功路径的模板版本 fixture、历史 YAML 和断言改为使用公共字段 `log-level: debug`，验证历史模板公共层被恢复；不再以 Master 管理的 `mixed-port` 作为恢复成功条件。变更提交：`d4fb9314166a1af122fd69a3eb34d4944660214b`。
- 日志中的 `TestRollbackNodeTemplateFailsClosedOnBindingReadError` 是有意重命名绑定表的故障注入测试；handler 按预期返回冲突并 fail-closed，测试 defer 随后恢复表。它不是本次 CI 失败项。
- 当前测试修正仅是断言与 fixture 的定向校正；尚未在 PostgreSQL 17、`go vet` 或 Server build 上复验。必须以该提交或后续包含它的最新 dev SHA 对应的完整 CI 结果为准，不能预先标记 D2 通过。
- 下一批 D2 工作：先验证该 CI；若通过，继续补充并发回滚单赢家、授权 revision/撤权竞争、policy review gate 拒绝、runtime capability 变化/过期、事务中途及提交失败原子回滚测试。若失败，按最新日志逐项修复并重跑，不放宽安全断言。
- D3、全仓回归和 SmartDNS 全量 runtime residual scan 仍未完成；本轮不以局部定向扫描代替全仓结论。
- 本批仅更新 dev 测试与台账；未合并 main、未修改 PR #674 base、未发布镜像、未部署或触碰真实 Agent。



### 15.14.38 Batch D2：Rollback V2 修正后 Server CI 通过与覆盖缺口复核（2026-12-27）

- 测试修正提交 `d4fb9314166a1af122fd69a3eb34d4944660214b` 对应 Server CI run `52087966936` 已完成，结论 `success`。唯一 PostgreSQL 17 job 的全部步骤均成功：初始化 PostgreSQL 容器、Checkout 精确源码、Go setup、模块下载、完整 PostgreSQL 17 测试套件、`go vet ./...`、S5M-Server build。由此确认本次测试断言修正通过完整 Server CI；不等同于 D2 全部覆盖完成，也不等同于 PR #674 五项全仓 CI 门禁通过。
- 本轮复核 `template_rollback_test.go` 当前基础测试：template 成功恢复、缺少当前配置、绑定读取失败 fail-closed、恢复前模板身份留存、独立来源恢复、历史版本缺失、未完成 Apply 拒绝覆盖。现有通用 Apply 测试 `agent_apply_revocation_race_postgres_test.go` 已覆盖 Apply 与代理撤权/ACK 的提交顺序及事务回滚，但不能替代 Rollback V2 handler/use-case 自身在撤权竞争下的测试。
- Rollback V2 App 用例当前已包含策略复核 gate、授权 revision 读取、可信 runtime capability/平台校验、SERIALIZABLE 事务、历史行锁定复核、Apply snapshot fence、配置/历史/绑定/Generation 同事务提交。代码路径存在不代表这些边界均已有针对回滚入口的回归测试。
- D2 尚缺的专门测试仍包括：并发回滚竞争及最终 YAML/history/Generation 原子性；回滚准备期间授权 revision 变化或撤权竞争；策略复核 gate 拒绝且无状态变更；runtime capability 在候选生成与事务复核间变化、过期或平台不兼容；事务中途错误与 commit 失败时 YAML/history/binding/Generation 全部回滚；failure receipt、pending/locked 生命周期恢复。
- 下一批按这些缺口集中补测试，先复用现有 PostgreSQL race/transaction fixture 与注入点，避免重复建设通用 Apply 测试；每个拒绝路径均检查 YAML、history、binding 和 Generation 不发生部分写入。测试覆盖与 Server CI 全部通过后，才将 D2 标记完成并推进 D3。
- 最新已验证代码提交为 `d4fb9314166a1af122fd69a3eb34d4944660214b`；该 run 验证的是测试修正代码。台账当前 dev 提交及后续新增代码须各自以精确 SHA 对应 CI 结果为准。
- PR #674 仍保持 Open/Draft，base=`main`，head=`plan/agent-control-plane-dns-isolation`；dev 的 Server CI 成功不作为该 PR head 的 CI 证据。未更改 PR base、未合并 main、未发布镜像、未部署或触碰真实 Agent。



### 15.14.39 Batch D2：回滚并发、策略复核门禁与运行能力过期专项测试（2026-12-27）

- 在 `server/internal/app/template_rollback_test.go` 新增三个 Rollback V2 专项回归测试，提交 `e7598b74e36f879fb748f3b5a794c9b0c508a812`：
  1. `TestRollbackNodeTemplateConcurrentRequestsCreateOnlyOnePendingGeneration`：并发提交两次回滚，要求只有一次成功，另一次因未完成 Apply 被拒绝，并核对 Generation=1、History=2、配置内容一致。
  2. `TestRollbackNodeTemplateRejectsPolicyReviewWithoutMutation`：策略复核门禁开启时拒绝回滚，核对当前 YAML、History、Generation 无部分写入。
  3. `TestRollbackNodeTemplateRejectsStaleRuntimeCapabilityWithoutMutation`：运行能力快照过期时拒绝回滚，核对 YAML、History、Generation 不变。
- 本批没有修改生产回滚逻辑；只新增针对现有 fail-closed 行为的测试。授权 revision 变化/撤权竞争、候选生成与事务复核之间的 runtime snapshot 变化、事务中途/commit 故障注入、Failure Receipt/Pending/Locked 恢复专项测试仍未完成。
- 新 CI：Server CI run `52088547670`，验证 SHA `e7598b74e36f879fb748f3b5a794c9b0c508a812`，当前 queued，尚无通过结论。必须等待此 SHA 的 PostgreSQL 17 tests、go vet、build 全部完成；若失败，按日志修正并重新验证。
- 上一轮 Server CI run `52087966936` 仅验证 `d4fb9314166a1af122fd69a3eb34d4944660214b`，不能代替本批测试的 CI。
- D2 仍未完成，不推进 D3 的实现批次。PR #674 保持 Open/Draft、base=`main`、head=`plan/agent-control-plane-dns-isolation`；不合并 main、不改 PR base、不发布镜像、不部署或触碰真实 Agent。

### 15.14.40 Batch D2：Rollback V2 前批 CI 通过与 Failure Receipt 门禁专项测试（2026-12-27）

- 前批回滚并发、策略复核门禁、过期 runtime capability 三项测试提交 `e7598b74e36f879fb748f3b5a794c9b0c508a812` 已由 Server CI run `52088547670` 完整验证，结论 `success`。PostgreSQL 17 完整测试、`go vet ./...`、S5M-Server build 全部通过。该结果只覆盖该精确代码 SHA。
- 本批新增 `TestRollbackNodeTemplateRejectsPendingFailureReceiptWithoutMutation`，构造 Agent 已报告失败 Apply 且 Failure Receipt 仍 pending 的状态，要求 Rollback V2 拒绝继续回滚，并验证 node_configs YAML、node_template_history、agent_apply_transactions Generation 不发生部分写入。
- 新测试代码提交：`84ecdb07b8adce0d8f6ff2984055065499cb040f`。对应 Server CI run `52089057347`，当前状态 `queued`；尚不能标记通过。必须等待 PostgreSQL 17 tests、go vet、build 三步完成。
- 当前测试覆盖进度：并发单赢家、policy review gate、stale capability、pending failure receipt 均已有专门测试；授权 revision/撤权竞争在 Rollback V2 handler/use-case 层、候选生成与事务复核之间的 runtime capability 变化竞态、事务中途错误与 commit failure 原子回滚、Failure Receipt 清除后的恢复及 Locked 状态生命周期仍待专项覆盖。通用 Apply 撤权竞争测试不能代替 Rollback V2 自身覆盖。
- 只有本轮 CI 通过且剩余关键竞态/事务/receipt 生命周期测试补齐后，才可关闭 D2 并进入 D3。当前不推进 D3 实现，不以测试数量替代覆盖质量。
- 本轮仅在 dev 更新测试和台账；未合并 main、未修改 PR #674 的 base/head、未发布镜像、未部署或触碰真实 Agent。

### 15.14.41 Batch D2：Failure Receipt pending 门禁专项测试 CI 通过及下一批验证边界（2026-12-27）

- 更正并收敛 15.14.40 当时的排队状态：代码提交 `84ecdb07b8adce0d8f6ff2984055065499cb040f` 对应 Server CI run `52089057347` 已完成，结论 `success`。PostgreSQL 17 完整测试套件、`go vet ./...`、S5M-Server build 均成功；job `161063229917` 的全部步骤完成。此前 `queued` 是当时的中间状态，不是最终结论。
- 因此当前已通过 CI 的 Rollback V2 专项测试包括：并发回滚单赢家、策略复核门禁拒绝且无部分写入、stale runtime capability 拒绝且无部分写入、pending Failure Receipt 时拒绝回滚且无部分写入。上述结论仅对应精确代码 SHA `84ecdb07b8adce0d8f6ff2984055065499cb040f`。
- 本轮复核 `template_profile_apply.go`：Rollback V2 先读取授权 revision 和 runtime status，构建候选后进入 SERIALIZABLE 事务；事务中复核模板版本、锁定 runtime status 并比较快照、调用 `PrepareAgentApplySnapshotWithFenceTx`，再锁定历史行、核对当前 YAML 与 binding，最后在同一事务写入 history/config/binding 并提交。该路径已有多层 fence，但仍需 Rollback V2 专项竞态测试证明，不以代码存在代替测试证据。
- 下一批 D2 不重复通用 Apply 的撤权/ACK 测试；重点针对 Rollback V2 增加授权 revision 在候选生成与 snapshot fence 之间变化时拒绝且无持久化副作用、runtime status 在候选生成与事务复核之间变化时拒绝且无副作用。随后补事务中途错误和提交失败时 YAML/history/binding/Generation 原子性，以及 Failure Receipt 清除后可恢复和 Locked 生命周期测试。
- 当前 `dev` 代码 SHA 为 `84ecdb07b8adce0d8f6ff2984055065499cb040f`；台账更新独立提交，不应将台账提交误记为上述 CI 的被测代码 SHA。PR #674 仍 Open/Draft、base=`main`、head=`plan/agent-control-plane-dns-isolation`。本轮未合并 main、未改 PR #674 base/head、未发布镜像、未部署或触碰真实 Agent。
- D2 尚未关闭，D3 尚未启动；DNS/Core/真实设备验收边界不变。

### 15.14.42 Batch D2：事务原子性故障注入与运行能力变化竞态测试（2026-12-27）

- 前批 `84ecdb07b8adce0d8f6ff2984055065499cb040f` 对应 Server CI run `52089057347` 已成功，PostgreSQL 17 全量测试、`go vet ./...`、Server build 全部通过。
- 新增两项 PostgreSQL 故障注入测试，代码提交 `dbcd5bf286767dad3569836486a4fd13155d0fe9`：配置写入失败及模板绑定写入失败时，验证配置、历史、Generation、绑定不会留下部分写入。
- 新增 Rollback V2 runtime capability 竞态测试，代码提交 `6b73e8200f004ddfb0bcacd853d375b196b0c777`：在 Apply Generation 插入事务内通过 PostgreSQL trigger 改变 Agent runtime status，要求事务复核发现候选生成后快照变化并拒绝回滚，且 YAML、history、Generation 无部分写入。
- 上述新增测试尚未取得 CI 结果；最新精确代码 SHA `6b73e8200f004ddfb0bcacd853d375b196b0c777` 对应 Server CI 必须完整通过 PostgreSQL 17、go vet、build 后才能记为验证通过。
- 授权 revision/撤权竞态、数据库 commit failure、Failure Receipt 清除后恢复及 Locked 生命周期仍为 D2 剩余专项。
- 最新代码只在 dev；未合并 main、未改 PR #674 base/head、未发布镜像、未部署或触碰真实 Agent。


### 15.14.43 Batch D2：CI 持续状态复核与剩余测试边界收敛（2026-12-27）

- 本轮重新读取 dev 分支、两条精确 SHA 的 Server CI、Rollback V2 实现及测试文件。dev 当前 HEAD 仍为台账提交前后同一 SHA：`d5ddd7382e52db32c5628cb7e445db2e437af4c1`；本轮未产生新的业务代码提交。
- `dbcd5bf286767dad3569836486a4fd13155d0fe9` 对应 run `52089687578` 仍为 `in_progress`。PostgreSQL 17 全量测试仍在执行；初始化、容器、精确源码 checkout、Go setup、模块下载步骤均成功；`go vet` 与 Server build 尚未开始。当前不得记为通过。
- `6b73e8200f004ddfb0bcacd853d375b196b0c777` 对应 run `52089838307` 仍为 `pending`，Jobs 列表尚为空；不得记为通过。
- 已复核 Rollback V2 实际实现：授权 revision 在候选构建前读取，并由 `PrepareAgentApplySnapshotWithFenceTx` 在事务中执行 fence；运行能力快照在候选构建后以 settings 行锁复核；随后锁定历史、当前配置与绑定，并在单一 SERIALIZABLE 事务内创建 Generation、写入回滚前 history、更新 YAML、恢复来源绑定、裁剪历史后 commit。此实现顺序明确了后续竞态与事务故障测试应命中的窗口，不能用通用 Apply ACK/撤权测试代替回滚入口自身的覆盖。
- 已确认本轮剩余专项仍未闭环：①回滚候选构建后至 Generation fence 之间的授权 revision 变化/撤权竞争；②数据库事务 commit 阶段失败时 YAML、history、binding、Generation 全部回滚；③Failure Receipt 从 pending/failed 到清除/恢复的可继续 Apply 路径；④Locked 状态进入、保持及解除/恢复路径。配置写入失败、绑定写入失败、runtime capability 变化竞态测试均等待上述精确 SHA 的 CI 结果。
- 为避免虚构测试结果，本轮没有在未验证数据库触发点和生命周期语义前盲目追加测试，也没有提前进入 D3。下一批将把授权 revision fence 与 deferred-constraint commit-failure 故障注入优先合并为一批 PostgreSQL 测试；Receipt/Locked 生命周期随后以真实状态转换和现有 Agent 事件处理逻辑为依据补齐。
- PR #674 仍为 Open/Draft，base=`main`、head=`plan/agent-control-plane-dns-isolation`、head SHA=`a89c25fef2d264b093e698eec55b135bedf4858d`；未更改 PR、未合并 main。未发布镜像、未部署或触碰真实 Agent。


### 15.14.44 Batch D2：配置/绑定写入故障注入测试完整 CI 通过（2026-12-27）

- 状态更正：15.14.43 记录时，`dbcd5bf286767dad3569836486a4fd13155d0fe9` 对应 run `52089687578` 仍在运行；随后已完成，最终结论为 `success`。唯一 job `PostgreSQL 17 tests, vet, and build` 成功，完整 PostgreSQL 17 测试、`go vet`、S5M-Server build 及清理步骤全部成功。
- 因此 `TestRollbackNodeTemplateRollsBackGenerationAndHistoryWhenConfigWriteFails` 与 `TestRollbackNodeTemplateRollsBackConfigAndGenerationWhenBindingWriteFails` 两项事务原子性故障注入测试已在精确代码 SHA `dbcd5bf286767dad3569836486a4fd13155d0fe9` 上通过完整 Server CI。
- runtime capability 变化竞态测试提交 `6b73e8200f004ddfb0bcacd853d375b196b0c777` 对应 run `52089838307` 已从 pending 进入 `in_progress`；当前正在初始化 PostgreSQL 容器，checkout、Go setup、完整测试、vet、build 尚未完成，继续等待精确 SHA 验证。
- 本次台账提交为 `e99fb065c7e5271f8713d81f8e084c1e62b4868f`；该 SHA 是文档台账提交，不是上述业务测试的被测 SHA。当前 dev HEAD 更新为该台账提交。
- D2 剩余：Rollback V2 授权 revision/撤权竞态、commit failure、Failure Receipt 清除后的恢复、Locked 生命周期。D2 未完成，不启动 D3。


### 15.14.45 Batch D2：Rollback V2 延迟提交失败原子性测试（2026-12-27）

- 本轮在 dev 新增 PostgreSQL 延迟约束触发器故障注入测试：`TestRollbackNodeTemplateRollsBackAllStateWhenCommitFails`。测试在回滚历史表上创建 `DEFERRABLE INITIALLY DEFERRED` constraint trigger，使回滚事务内的 Generation、History、YAML、Binding 写入先执行，随后在 COMMIT 阶段抛错；断言事务失败后当前 YAML 仍为原值、History 数量不变、Apply Generation 不存在、Binding 不产生。
- 测试代码提交：`75be7318175a11499ad41712ed9c0a31b8688003`，已触发 S5M-Server CI run `52090171442`，当前状态 `pending`。尚未取得 PostgreSQL 17 全量测试、go vet、Server build 的结果，不得标记通过。
- runtime capability 竞态测试 SHA `6b73e8200f004ddfb0bcacd853d375b196b0c777` 对应 run `52089838307` 仍为 `in_progress`；PostgreSQL 17 全量测试正在执行，vet/build 尚未开始。
- 本轮未改生产逻辑。授权 revision 在候选构建与事务 fence 之间的 Rollback 专项竞态、Failure Receipt 清除后恢复、Locked 生命周期仍未完成。已通过的配置写入/Binding 写入失败原子性测试继续按精确 SHA `dbcd5bf286767dad3569836486a4fd13155d0fe9` 记录，不重复计算本轮覆盖。
- 台账更新提交独立于业务测试提交；本条记录只说明新增测试和 CI 运行状态，不将 pending 结果写成通过。D2 仍未完成，D3 不提前启动。
- PR #674 保持 Open/Draft、base=`main`、head=`plan/agent-control-plane-dns-isolation`；未修改 PR、未合并 main、未发布镜像、未部署或触碰真实 Agent。


### 15.14.46 Batch D2：Failure Receipt 与 Locked 恢复覆盖复核（2026-12-27）

- 本轮进一步检查现有测试文件后，修正 15.14.43–15.14.45 对剩余范围的估计：Failure Receipt 清除后的恢复与 Locked 重启恢复并非完全空白，仓库已有专门测试覆盖，不能继续作为“未开始”重复安排。
- `server/internal/app/agent_apply_transaction_test.go` 中的 `TestAgentApplyFailedReceiptIsImmutableAndIdempotent` 已验证失败回执持久化、精确重复回执幂等、冲突/迟到成功回执拒绝、终态不再作为 pending，并允许后续更高 Generation。
- `server/internal/app/agent_apply_websocket_test.go` 中的 `TestAgentWebSocketReconcilesRestartAfterDurableApplyACKBeforeActivation` 已验证 Agent 在 ACK 后、Managed 激活前重启时以 Locked 失败回执恢复；Master 持久化 activation failure、确认回执、允许更高 Generation，并确保旧 Generation 的延迟回执不污染新事务。
- 上述属于已有实现/测试覆盖，不新增重复测试。它们仍需随本轮最新代码 SHA 的完整 CI 再次确认；已完成的旧 SHA CI 只能证明当时源码。
- 因此当前 D2 未闭环的关键专项收敛为：① Rollback V2 候选生成后、事务 fence 前的授权 revision 变化/撤权竞态；② Rollback V2 deferred commit failure 原子性测试（新测试 SHA `75be7318175a11499ad41712ed9c0a31b8688003`，CI run `52090171442` pending）；③ runtime capability 变化竞态测试（SHA `6b73e8200f004ddfb0bcacd853d375b196b0c777`，CI run `52089838307` in_progress）。
- 既有 Receipt/Locked 生命周期测试的存在不等于 Rollback V2 授权竞态和事务提交故障已完成；D2 仍保持进行中，D3 暂不启动。


### 15.14.47 Batch D2：Rollback V2 竞态测试时序修正与授权 revision 覆盖（2026-12-27）

- 复核两个失败 CI 的精确日志：runtime capability 测试在 SHA `6b73e8200f004ddfb0bcacd853d375b196b0c777` / run `52089838307` 失败；新增 deferred commit failure 测试在 SHA `75be7318175a11499ad41712ed9c0a31b8688003` / run `52090171442` 也因同一条 runtime capability 测试失败。失败断言均为 `TestRollbackNodeTemplateRejectsRuntimeCapabilityChangedAfterCandidateBuild` 实际返回 200、预期 409；PostgreSQL 17 测试阶段失败，go vet 与 Server build 因前置失败而跳过。
- 根因已定位：旧测试把 runtime status 更新放在 `agent_apply_transactions` 的 AFTER INSERT trigger 中，但 Rollback V2 在插入 Generation 之前已经完成事务内 runtime snapshot 复核。因此旧注入点发生在被测 fence 之后，不能证明候选生成后、事务复核前的竞态行为；这是测试时序错误，不应据此修改安全断言或误判生产 fence 已被验证。
- 已将测试注入点移到 Rollback V2 候选生成完成后、SERIALIZABLE 事务启动前。通过 App 内仅供测试使用、生产环境保持 nil 的 `afterRollbackCandidateBuilt` 同步 seam，分别覆盖：
  1. runtime status 在候选生成后变化，事务复核必须拒绝，且 YAML、History、Binding、Generation 无部分写入；
  2. Agent `authorization_revision` 在候选生成后递增，`PrepareAgentApplySnapshotWithFenceTx` 必须拒绝旧候选，且 YAML、History、Binding、Generation 无部分写入。
- 原 deferred constraint commit failure 测试保留；它在前两轮日志中没有独立断言失败，待新一轮完整 CI 一并复验。
- 修正涉及三个提交：App 测试 seam `35282661dfc0e622413e6e937f38ec9d0ec89d62`；Rollback 候选边界调用 `7c5e9e570bb65fde7ab08c7a0f0edcc9ef63d703`；runtime 与 authorization revision 竞态测试 `e79eeebaca7d36fb8e571ee48f78d9e16bdb61bc`。当前 dev HEAD 为最后一个提交。
- 新 Server CI run `52094902003` 正在排队（pending），对应最终代码 SHA `e79eeebaca7d36fb8e571ee48f78d9e16bdb61bc`。尚未取得 PostgreSQL 17 全量测试、`go vet ./...`、S5M-Server build 结果，不能标记通过。
- D2 当前待闭环只保留：本轮竞态修正 CI 完整通过；随后复核 Rollback V2 授权 revision / runtime snapshot 两条竞态确实命中拒绝路径。Failure Receipt / Locked 生命周期已有独立测试覆盖，不重复新增。
- 本轮只在 dev 修改代码和台账；未合并 main、未修改 PR #674、未发布镜像、未部署或触碰真实 Agent。


### 15.14.48 Batch D2：竞态修正 CI 队列与验证顺序复核（2026-12-27）

- 本轮核验 GitHub Actions 工作流配置及 dev 最近 15 条运行记录，确认 `server-ci.yml` 的 concurrency group 按 PR 编号或 Git ref 分组，`cancel-in-progress: false`。同一 dev 分支的 push CI 串行执行；本轮三个文件分别提交，触发了多个独立 push workflow，因此最终代码 SHA 的验证需要排在先前运行之后。此前 `52094902003` 的 pending 并非测试失败，也不是已经完成；其 jobs 列表为空，说明尚未开始执行。
- 当前队列状态：
  - run `52094891950`，被测 SHA `35282661dfc0e622413e6e937f38ec9d0ec89d62`：`in_progress`。PostgreSQL 17 全量测试正在执行；初始化、Checkout、Go setup、模块下载均成功；Vet/Build 尚未开始。该 SHA 仅包含测试 seam 字段的第一段提交，不是最终竞态测试 SHA。
  - run `52094896380`，被测 SHA `7c5e9e570bb65fde7ab08c7a0f0edcc9ef63d703`：`cancelled`。该中间提交不是最终验证目标。
  - run `52094902003`，被测 SHA `e79eeebaca7d36fb0bcacd0d530dd848725b2b4`：`pending`，jobs 为空。此 run 才包含完整的 runtime capability 与 authorization revision 竞态测试，应作为本批最终 CI 结论依据。
- 已复核最终 dev 文件：Rollback 候选构建完成后调用仅供测试的 `afterRollbackCandidateBuilt` seam；runtime 测试在该位置改变 `agent_status_<machine_code>`，authorization 测试在该位置递增已注册 Agent 的 `authorization_revision`；两者随后都进入原有事务复核/fence，并断言 HTTP 409 及 YAML、History、Generation、Binding 均无部分写入。测试 fixture 会创建并注册 Agent identity，因此授权版本更新具有实际目标行。
- 本轮没有为了消除排队而修改 CI concurrency 策略，也没有再提交业务代码，避免产生更多重复 CI 队列。下一步等待 `52094891950` 结束后，立即核验最终 SHA `e79eeeb...` 对应 run `52094902003` 的 PostgreSQL 17、Vet、Build 全结果；如失败按日志修复，修复代码尽量通过 Git Trees/单次 Commit 批量提交，避免多文件多次 push 造成重复 CI。
- D2 仍未关闭；D3 不启动。已通过的配置写入/绑定写入故障原子性测试仍以 `dbcd5bf286767dad3569836486a4fd13155d0fe9` / run `52089687578` 为依据。Failure Receipt / Locked 既有测试不重复实现，待最终 SHA CI 复验。
- PR #674 继续保持 Open/Draft、base=`main`、head=`plan/agent-control-plane-dns-isolation`；未修改 PR、未合并 main、未发布镜像、未部署或触碰真实 Agent。


### 15.14.49 Batch D2：中间提交失败归因与最终竞态代码 CI 执行状态（2026-12-27）

- run `52094891950` 已完成，结论 `failure`，被测 SHA `35282661dfc0e622413e6e937f38ec9d0ec89d62`。失败仍是 runtime capability 竞态测试返回 200 而预期 409；复核该 SHA 对应的提交顺序后确认，它只包含 `App.afterRollbackCandidateBuilt` 字段，尚未包含 Rollback 候选生成完成后的 hook 调用，因此该中间提交运行时测试注入并未生效。此失败属于分步提交期间的非最终状态，不代表最终竞态修正 SHA 的结论；也不能将该 run 标记为最终代码验证。
- 最终代码 SHA `e79eeebaca7d36fb0bcacd0d530dd848725b2b4` 对应 run `52094902003` 已从 pending 进入 `in_progress`。PostgreSQL 17 服务、Checkout、Go setup、模块下载全部成功；当前完整 PostgreSQL 17 测试正在执行，Vet 与 Build 尚未开始。
- 最终代码已同时包含 seam 字段、候选生成后的 hook 调用、runtime capability 竞态测试及 authorization revision 竞态测试；后续以 `52094902003` 的完整结论为准，不以中间 SHA 运行结果替代。
- 本轮检查 deferred COMMIT failure 测试实现：使用 `DEFERRABLE INITIALLY DEFERRED` constraint trigger，在 History 写入后于事务提交阶段抛错，并验证 YAML、History、Generation、Binding 均恢复原状。该测试已在中间 SHA 日志中执行并显示预期注入错误，但仍须以最终 SHA 全量 CI 结果为准。
- 台账更新仅改文档，不触发 Server CI 的 dev push path；没有追加业务代码提交。D2 继续保持进行中，D3 不提前启动。PR #674、main、镜像与真实设备边界均未改变。




### 15.14.50 Batch D2：Rollback V2 最终竞态 CI 通过、D2 关闭与 D3 启动（2026-12-27）

- 最终 Rollback V2 竞态修正代码 SHA `e79eeebaca7d36fb8e571ee48f78d9e16bdb61bc` 对应 Server CI run `52094902003` 已完成，结论为 `success`。唯一 job `161083191638` 的 PostgreSQL 17 完整测试套件、`go vet ./...`、S5M-Server build 全部成功。
- 最终 SHA 包含候选生成后 runtime capability 变化竞态与 authorization revision 变化竞态两项专门测试；均要求 HTTP 409，并检查 YAML、History、Generation、Binding 不发生部分写入。该结果连同此前已通过的配置写入失败、Binding 写入失败、deferred commit failure、并发单赢家、policy review gate、stale capability、pending Failure Receipt 测试，关闭 D2 的代码与测试工作。
- Failure Receipt 不可变/幂等、迟到回执拒绝、ACK 后重启进入 Locked 并恢复的测试已在仓库存在；本批未重复实现。D2 的结论仅代表 Rollback V2 当前服务端测试范围已通过 Server CI，不代表 Agent 真实设备验收或 Mihomo Core 实测。
- D3 已进入实施阶段。现状复核：Profile CRUD、Draft/Publish/Version REST API 和单设备 Profile Apply V2 handler 已存在；但管理页面仍调用旧 Browser WebSocket RPC（`mihomo.template.*`），旧 Apply 每次只选择一台设备。下一批集中处理 Profile-aware REST 接线、管理员显式多设备选择、批量 API 的逐设备独立事务与结果汇总，并补 PostgreSQL 集成测试；禁止自动向全部设备推送。
- 最新被测业务代码 SHA：`e79eeebaca7d36fb8e571ee48f78d9e16bdb61bc`；该 SHA 的 Server CI 已通过。当前 dev HEAD（含本台账更新前）为 `1efa421e9e3d2c29aff2859baa85ff2e34320f15`。
- PR #674 仍保持 Open/Draft，base=`main`、head=`plan/agent-control-plane-dns-isolation`；未更改 PR base/head，未合并 main，未发布镜像、未部署或触碰真实 Agent。


### 15.14.51 Batch D3：Profile 批量 Apply API 与逐设备隔离测试提交（2026-12-27）

- 新增 `POST /api/v1/mihomo/templates/{templateID}/apply-batch`。请求必须明确提供 1–100 个不重复的 `machine_codes`、不可变模板版本及 `confirm=true`；服务端不会自动发现或追加其他设备。
- 批量入口逐台调用既有单设备 Profile Apply V2 use-case。每台设备独立执行 SERIALIZABLE 事务并独立创建 Generation；某台设备失败会记录该设备错误并继续处理其他已选择设备，不会回滚已成功设备。响应汇总所选数、成功数、失败数及逐设备 request_id/Generation/错误。
- 新增 PostgreSQL 回归测试：一台设备 Apply 成功、另一台因缺少已批准配置失败，验证成功设备 Generation=1、失败设备 Generation=0；另验证重复设备选择在任何持久化写入前返回 400。
- 业务代码提交：`54008eb5e820db363531564ab745cd9ca1948c8c`。对应最终 SHA Server CI run `52096177660` 当前 pending，尚未取得 PostgreSQL 17 全量测试、`go vet` 和 build 结论，不能标记通过。
- 纠正执行记录：同一业务代码曾在中间 SHA `18ae086ee67bea3719bc7fdb51086810ba209f11` 触发 run `52095984482`，因提交序列化时 Go 反引号被转义而在测试阶段失败；该中间 SHA 已从 dev 分支历史替换，不作为当前实现依据。修正后的代码树 SHA `fc28ffed7a82146f520896c9c8b17bf5d0ab1fc0` 对应 run `52096048488` 仍在运行，但该 SHA 缺少本台账 D2 结项记录；最终验收仍以 `54008eb` 对应 run 为准。
- 当前 D3 仍未完成：前端仍需从旧 Browser WebSocket `mihomo.template.*` 调用迁移到 Profile REST API，补充多模板选择/创建管理、平台兼容的设备筛选、多设备勾选和逐设备结果展示；随后补充 UI/API 回归并验证完整 CI。
- 未合并 main，未修改 PR #674，未发布镜像，未部署或触碰真实 Agent。


### 15.14.52 Batch D3：批量 Apply 测试模板安全基线夹具修正（2026-12-27）

- 首轮 PostgreSQL 17 测试发现批量成功路径的 fixture 复用了 Rollback 测试的最小历史 YAML（仅含 `log-level`），不满足当前强制 Mihomo DNS 安全策略，因此服务端正确拒绝该模板；测试预期成功的前提不成立。
- 已将批量测试的 default Profile v7 fixture 替换为仓库现有且通过安全校验的 `defaultMihomoTemplate`，不修改生产校验逻辑、不降低 DNS/模板安全要求。部分失败设备仍使用“缺少已批准配置”作为独立失败场景。
- 修正代码将与台账通过一次 Git tree/commit 批量提交；后续以修正后的最终 SHA 对应 PostgreSQL 17、Vet、Build 完整 CI 作为 D3 API 验收依据。旧中间 SHA 的失败不作为最终代码结论。


### 15.14.53 Batch D3：Profile REST 管理页面与平台筛选、显式多设备选择（2026-12-27）

- 已确认 D3 API 批量 Apply 最终 SHA `afcd49766832ebab7403934f466c7b5dedc8853c` 的 Server CI run `52096482735` 完整成功，PostgreSQL 17、Vet、Build 全部通过。
- 新增 Profile-scoped `GET /api/v1/mihomo/templates/{templateID}/nodes`，返回模板绑定/偏离状态及 Agent runtime platform，供前端按模板平台范围筛选；不依赖浏览器 WebSocket 推送设备清单。
- 管理页面模板列表、模板详情、版本列表、节点状态、创建模板、保存草稿、发布版本、校验、删除历史版本及批量 Apply 已迁移到 Bearer-auth REST API。
- 前端新增模板选择和创建入口；按 `any/linux_container/routeros_container` 平台范围筛选已授权设备；支持全选/清空/逐台勾选，并显示批量 Apply 每台设备的 accepted/failed、Generation、request ID 或错误原因。仍需管理员明确二次确认，不会自动向未选设备推送。
- 本批尚待完成：Profile-scoped nodes API PostgreSQL 集成测试、前端静态/交互回归；模板回滚目前仍沿用旧 WebSocket RPC，需评估并迁移到 Profile REST API；随后完整 Server CI。
- 本轮只改 dev；PR #674 仍保持 Open/Draft，未合并 main、未发布镜像、未部署或触碰真实 Agent。


### 15.14.54 Batch D3：REST 页面首轮 CI 语法错误归因与测试修正（2026-12-27）

- D3 REST 页面批量提交 SHA `2f1e6c359a7618d4babdf1c865410f9e079b1c8a` 对应 run `52097420563` 失败，失败发生在 Go 编译阶段，原因是通过批量源码写入时 Go struct tag/raw string 的反引号被多余反斜杠转义；不是运行时逻辑或数据库测试失败。
- 已修正 Profile nodes handler 的 Go 源码反引号和 import 顺序；同一批新增的 Profile nodes PostgreSQL 测试文件也发现相同转义问题，已一并修正。未改变模板策略校验、设备筛选或 Apply V2 事务语义。
- 前端设备筛选改为使用 Profile nodes REST 响应中的 `runtime_platform`，不依赖管理页面是否已加载 Agent 列表；批量 Apply 结果在刷新模板/节点状态后保留，不再被刷新流程清空。
- 当前待验证修正后的 SHA 对应完整 Server CI；前端静态语法与浏览器交互回归仍需补齐。旧失败 SHA 不作为最终验收依据。


### 15.14.55 Batch D3：模板回滚 REST 化与草稿跨模板隔离（2026-12-27）

- 新增 `POST /api/v1/nodes/{code}/template/rollback`，直接调用既有原子 Rollback V2 use-case；设备标识来自路由参数，必须显式 `confirm=true`。模板管理页的回滚操作已迁移 REST，页面不再调用旧 `mihomo.template.*` Browser WebSocket RPC。
- 修正切换模板时未保存草稿可能串到另一个模板的问题：只有当前选择仍是上次加载的同一模板时才保留本地未保存内容；切换模板会加载目标模板自己的草稿。
- 新增 REST 回滚 handler 测试，复用 PostgreSQL 回滚 fixture，验证响应包含 Apply V2 Generation。
- 当前最终业务 SHA 待本批 GitHub Actions 完整 CI 验证；此前首轮 REST 提交的 Go 反引号转义失败属于已修正的中间 SHA，不作为最终结论。
- 前端当前已覆盖模板列表/详情/版本/节点状态/创建/校验/保存/发布/删除/批量 Apply/回滚的 REST 调用。仍需对浏览器实际交互、移动端布局与页面切换/刷新竞态做最终回归。


### 15.14.56 Batch D3：Profile 节点列表测试夹具基线修正（2026-12-27）

- Profile nodes API 首轮集成测试失败的原因已定位：公共 `newTemplateRollbackTestApp` fixture 默认创建 `node-a`，新测试又增加 `router-node`，所以接口正确返回两台设备，而测试错误地只预期一台。
- 已修正断言：验证列表含两台设备，并通过机器码定位 `router-node`，核验其 `runtime_platform=routeros_container`；不更改生产接口或过滤行为。
- REST 回滚入口及前端草稿隔离改造已包含在当前 dev HEAD；最终验收以本次修正后的 SHA 完整 CI 为准。


### 15.14.57 Batch D3：管理后台 REST 契约验收接入 CI 与 SmartDNS 运行时残留初筛（2026-12-27）

- D3 服务端最终业务代码 SHA `54f8f9b59682802c22718f467748dbcbcf36f733` 对应 Server CI run `52098081767` 已完整成功：PostgreSQL 17 全量测试、`go vet ./...`、S5M-Server build 全部通过。
- 前端复核发现旧管理后台契约测试仍断言模板页面必须调用 `mihomo.template.*` Browser WebSocket RPC，并使用旧的单模板 API 路由/草稿状态表达；这些断言已不适用于当前 Profile REST 页面。已更新 `scripts/tests/admin-page-response-contracts.test.js`，改为核验 Profile REST 路由、已认证 API helper、模板/版本/节点快照、平台过滤、同模板草稿隔离、显式多设备确认、批量逐设备结果、节点 REST 回滚，并禁止模板页面重新调用退役 RPC。
- 扩展 `.github/workflows/server-ci.yml`：新增 Node.js 22、`node --check server/web/app.js`、管理后台两个 Node 契约测试及 `admin-ui-style-contract.test.py`；并将 `scripts/tests/**` 纳入 push 与 pull_request 触发路径，避免仅修改测试脚本时漏掉 CI。
- 前端验收批次最终候选 dev SHA 为 `55df8ef0f3312c6d71764aeeb1e75f35ef158f86`，对应 Server CI run `52099180415` 当前为 `pending`，尚未开始执行；不得提前标记前端验收通过。此前 SHA `42de0ff07e8ff199e580bef77d5983ca236bfad8` 对应 run `52098966502` 正在执行，但它是修正前中间提交，不作为最终验收依据。
- SmartDNS 运行时残留初筛覆盖 Agent 镜像入口、Linux/RouterOS Dockerfile、默认配置、健康检查、Mihomo 启动入口、Agent 主程序、部署脚本、镜像导出脚本、部署契约测试、Master Mihomo DNS 与 Agent WebSocket 输入兼容处理共 19 个关键文件。未发现 Agent runtime service、镜像构建或默认配置重新引入 SmartDNS 的证据；发现的残留仅包括：测试明确断言旧名称不存在、DNS 代码注释说明已退役监听器、WebSocket 兼容清理逻辑丢弃旧 SmartDNS telemetry 字段。它们不构成运行时依赖，但全仓扫描尚未完成。
- SmartDNS 历史迁移 `00010_remove_master_smartdns_settings.sql` 与历史架构清理文档继续保留；不得删除历史迁移或为追求关键词归零而破坏数据库升级链。
- 下一批：以 `52099180415` 对应最终 SHA 的 PostgreSQL 17、Vet、Node 语法、两项 JS 契约、Python 样式和 Build 全部成功作为 D3 页面 CI 验收门槛；随后完成 Agent/Master 全量 SmartDNS runtime 残留扫描、Server/Agent/Frontend 全量回归与页面实际浏览器交互验收。浏览器真实交互和真实设备验收未执行，不得记为完成。
- 当前 dev 只做开发与验证；PR #674 仍 Open/Draft、base=`main`、head=`plan/agent-control-plane-dns-isolation`；未合并 main、未改 PR base/head、未发布镜像、未部署或触碰真实 Agent。


### 15.14.58 Batch D3：前端契约测试中间提交失败归因与最终候选复核（2026-12-27）

- 更正 15.14.57 的 CI 状态：中间 SHA `42de0ff07e8ff199e580bef77d5983ca236bfad8` 对应 run `52098966502` 已完成，PostgreSQL 17 全量测试、`go vet`、Node.js setup 与 `node --check server/web/app.js` 均成功；失败发生在管理后台契约测试步骤。
- 失败原因是首轮批量替换测试断言时，正则表达式转义过度，Node 在加载测试脚本时报告 `SyntaxError: Invalid regular expression`。不是管理后台业务代码语法错误，也不是 PostgreSQL 测试失败。
- 已将模板契约断言改为直接字符串/函数片段检查，避免不必要的复杂正则转义；最终候选代码与 CI 配置 SHA 为 `55df8ef0f3312c6d71764aeeb1e75f35ef158f86`，对应 run `52099180415` 当前 `pending`，等待前序 workflow 结束后执行。
- `scripts/tests/**` 已加入 Server CI 的 push 与 pull_request paths，确保只修改管理后台测试脚本也会触发该工作流。台账文档提交不改变被测业务代码；最终验收仍以 `55df8ef...` 的完整 CI 结果为准。
- 本轮未修改 D3 业务实现，不把中间测试脚本失败计为业务回归通过；未合并 main、未修改 PR #674、未发布镜像、未部署或触碰真实 Agent。


### 15.14.59 Batch D3：最终前端验收 SHA 已进入 PostgreSQL 17 全量 CI（2026-12-27）

- 最终候选代码与 CI 配置 SHA `55df8ef0f3312c6d71764aeeb1e75f35ef158f86` 对应 run `52099180415` 已由 `pending` 进入 `in_progress`，job `161096219381` 已成功完成初始化、PostgreSQL 服务启动、精确源码 checkout、Go setup 与模块下载；当前正在执行完整 PostgreSQL 17 测试套件。
- 后续步骤尚未执行：`go vet`、Node.js setup、管理后台 JavaScript 语法检查、两个 Node 契约测试、Python 移动端样式契约、Server build。必须全部成功后才能关闭 D3 页面 CI 验收。
- 当前 dev HEAD 可能因本台账追加记录而高于被测代码 SHA；本轮仅追加文档，不改变 run `52099180415` 所验证的业务代码树。不得将文档提交 SHA 当作被测代码 SHA。


### 15.14.60 Batch D3：最终 Profile REST 页面 CI 全项通过（2026-12-27）

- 最终候选 SHA `55df8ef0f3312c6d71764aeeb1e75f35ef158f86` 对应 Server CI run `52099180415` 已完成且结论为 `success`。
- PostgreSQL 17 全量测试、`go vet`、Node.js 22 setup、`node --check server/web/app.js`、管理后台两个 JavaScript 契约测试、Python 管理后台样式/移动端契约测试、S5M-Server build 全部成功。
- D3 Profile REST 页面、显式多设备批量 Apply、逐设备结果展示、REST 回滚与跨模板草稿隔离的服务端/前端 CI 门槛已关闭。此结论不等同于浏览器真实操作验收或 Agent 真实设备验收。
- 此后 dev 最新代码继续推进 Agent 全量 CI 接入；不得把 `55df8ef...` 当作最新 dev HEAD。

### 15.14.61 Batch E：补齐 Agent dev 自动验证与 Go/部署/Host Isolation 测试门槛（2026-12-27）

- E 阶段审查发现原 `.github/workflows/s5m-agent-image.yml` 只在 Pull Request 或手动触发；dev push 不会自动触发 Agent 验证，且原工作流只构建标准版/RouterOS 多架构镜像，没有执行 Agent Go 全量测试或 `go vet`。
- 已在 dev 提交 `125a7550467e417dcf0bbdc8b0a559a8d3050d36` 集中补齐：Agent 工作流针对 dev 分支相关 Agent/部署/Host Isolation 文件变更自动触发；新增独立 validate job，执行 Agent `go test ./...`、`go vet ./...`、Mihomo 初始化安全脚本、部署/升级/镜像工作流契约、Agent Web 绑定契约、Host Isolation 部署/安装/执行器/Linux Docker 隔离单元测试；原标准版和 RouterOS AMD64/ARM64 镜像构建变为依赖 validate 成功后执行，仍为 `push: false`，不会发布 GHCR 镜像。
- 同步更新 `scripts/tests/s5m-agent-image-workflow-contract.py`，防止 dev 自动触发与 Agent Go 测试门槛回退。PR 与 workflow_dispatch 入口保留；官方 release/stage/promotion 仍受原 main 分支与显式 publish 条件限制。
- 当前 SHA `125a755...` 对应 Agent workflow run `52100790629` 正在执行；validate job `161100991114` 已完成 checkout/Go setup，当前执行 Agent Go tests。后续还需完成 Agent vet、初始化安全、部署/Host Isolation 契约测试，以及标准/RouterOS 多架构 build。该 run 尚无最终结论。
- 同一 SHA 对应 Server CI run `52100790627` 也已启动，需完整通过 PostgreSQL 17、Vet、管理后台语法/契约/样式检查及 Server build。
- SmartDNS 定向扫描继续覆盖 Agent 镜像 Dockerfile、标准/RouterOS 默认配置、健康检查、初始化脚本、Mihomo s6 入口、Agent 主程序及全部非测试 Go 源文件、部署脚本、镜像导出、Host Isolation Python/runtime/systemd 文件。Agent 运行时代码与镜像/默认配置/部署路径未发现 SmartDNS 服务、二进制、监听器或构建依赖；已知关键词仅在测试中用于断言旧功能不存在，或在 Master DNS 注释和 Agent WebSocket 兼容清理代码中用于说明/丢弃历史 telemetry 字段。
- SmartDNS 历史迁移 `00010_remove_master_smartdns_settings.sql` 和历史架构清理文档继续保留；不因历史关键字命中而删除迁移链。
- 当前尚未完成：Server 全量 SmartDNS 残留扫描、Agent/Server 全量 CI 结果、浏览器真实页面交互回归、WebSocket 长连接稳定性实测。未部署 Agent、未发布镜像、未触碰真实设备。
- PR #674 仍 Open/Draft、base=`main`、head=`plan/agent-control-plane-dns-isolation`；没有合并 main 或更改该 PR。


### 15.14.62 Batch E：Agent 首轮 CI 结果与契约断言修正（2026-12-27）

- Agent workflow 首轮 run `52100790629` 对 SHA `125a7550467e417dcf0bbdc8b0a559a8d3050d36` 执行结果：Agent `go test ./...`、`go vet ./...`、Mihomo 初始化安全测试、Shell 语法、升级文档契约、Agent Web 绑定契约均通过。
- 唯一失败为新增镜像工作流契约测试第 13 行断言大小写与 workflow job 实际名称不一致：断言写成 `Host Isolation`，实际 job name 使用 `host-isolation`。已修正为与 workflow 一致的小写，不修改 Agent 业务代码、运行时策略或 Host Isolation 实现。
- 修正提交 SHA：`b8b9bf7c62736035b9e70e75318bcf43f2b5b141`。由于该提交只改测试断言，仍需等待其触发的 Agent workflow 与 Server CI 完整运行；不能沿用前一 SHA 的失败结论，也不能提前宣称 Agent 全量验收通过。
- 前一 Agent run 的镜像构建矩阵因 validate job 失败而正确跳过；未发生镜像 push、发布、部署或设备操作。


### 15.14.63 Batch E：Agent 全量代码验证与双平台镜像构建通过（2026-12-27）

- 修正后的 Agent workflow run `52100935381` 对 SHA `b8b9bf7c62736035b9e70e75318bcf43f2b5b141` 已完整成功。
- Agent validate job `161101441969` 全部成功：`go test ./...`、`go vet ./...`、Mihomo 初始化安全测试、Agent Shell 语法检查、升级文档安全契约、Web 绑定契约、镜像工作流契约、交互安装引导测试、Host Isolation 部署/安装/执行器/Linux Docker 隔离测试。
- 标准版镜像 build job `161101684056` 和 RouterOS 镜像 build job `161101684047` 均成功完成 AMD64/ARM64 多架构构建。该工作流的构建参数为 `push: false`；stage、offline archives、promotion、release jobs 均因没有显式 publish 输入而跳过，没有向 GHCR 推送、没有创建 Release。
- Agent 的 Go、部署、Host Isolation 与双平台镜像构建自动验收门槛已关闭。真实设备升级/运行验收仍未执行。

### 15.14.64 Batch E：Master/Agent 生产 Go 源码 SmartDNS 运行时残留定向扫描（2026-12-27）

- 已逐文件扫描 `server/internal/**` 全部 60 个非测试 Go 源文件，以及 `server/main.go` 和 `server/migrations/embed.go`；未发现 SmartDNS 服务启动、进程管理、端口监听、配置生成或镜像依赖。关键词仅在 `server/internal/mihomodns/dns.go` 的两处说明性注释，以及 `server/internal/app/agent_websocket.go` 的旧 telemetry 字段丢弃兼容逻辑中出现。
- `agent/**` 全部 14 个非测试 Go 源文件已扫描，包括 Agent 主程序、配置事务、恢复、运行时生命周期、服务前置命令、RouterOS 配置与 telemetry；未发现 SmartDNS 字符串或运行时引用。
- 同时定向扫描标准版/RouterOS Dockerfile、默认 YAML、healthcheck、cont-init、Mihomo s6 service、Agent 镜像导出与部署脚本、Host Isolation Python/runtime/systemd 关键文件；未发现 SmartDNS binary、服务、端口、健康检查、默认配置或 image variant 依赖。
- 保留的关键词命中属于明确的负向测试断言、DNS 清理注释和 WebSocket 历史 telemetry 字段剔除逻辑，不会启动 SmartDNS。历史清理文档与 `00010_remove_master_smartdns_settings.sql` 仍必须保留。
- 本项关闭的是生产 Go 源码与 Agent runtime/deploy 关键路径的定向扫描；迁移历史/文档中的 SmartDNS 记录是有意保留的历史证据，不纳入运行时残留。
- 同 SHA `b8b9bf7...` 的 Server CI run `52100935387` 在本条记录时仍执行 PostgreSQL 17 全量测试；待其 PostgreSQL、Vet、前端检查、Build 全部通过后，才可关闭本批 Server 回归门槛。


### 15.14.65 Batch E：WebSocket 稳定性回归覆盖复核（2026-12-27）

- 复核现有自动化测试，不重复实现已有覆盖。浏览器 WebSocket 测试已覆盖：慢 RPC/数据库查询期间读循环仍能响应 Ping/Pong、并发只读 RPC、写请求作为并发读取屏障、断线时取消正在执行的 RPC 并丢弃排队任务、连接槽位上限、长连接多轮 heartbeat/Ping-Pong。
- Agent WebSocket 测试已覆盖：心跳与状态持久化、旧连接被新连接取代、连接 generation 单调性、授权撤销后立即关闭、命令投递与 ACK、Master 重启/断线后的命令 ID 恢复。
- Agent 命令锁测试已覆盖：同设备串行、不同设备并行、取消等待、锁条目回收、500 设备压力/突发锁测试；断线期间数据库等待超时后释放设备锁。
- 上述测试均属于 Server PostgreSQL 全量测试套件，最终 SHA `b8b9bf7...` 对应 Server CI run `52100935387` 正在执行。当前只能确认测试覆盖存在，需等该 run 完整通过；真实浏览器跨网络长连接与反向代理超时/断线恢复实测仍未执行。
- 未发现需要新增 WebSocket 功能或重复增加测试的证据；本批不堆叠新功能，继续优先完成现有全量 CI 和剩余实际交互验收。


### 15.14.66 Batch E：Server/Agent 双工作流全量 CI 通过与当前验收边界（2026-12-27）

- Agent 修正提交 SHA `b8b9bf7c62736035b9e70e75318bcf43f2b5b141` 对应 Agent workflow run `52100935381` 已完整成功：Agent validate、标准版镜像构建、RouterOS 镜像构建均 success。validate 覆盖 Go 全量测试、go vet、Mihomo 初始化安全、部署/升级/镜像工作流契约、Web 绑定、Host Isolation 部署/安装/执行器/Linux Docker 隔离测试；标准版与 RouterOS AMD64/ARM64 构建均通过。
- 同一 SHA 的 Server CI run `52100935387` 已完整成功：PostgreSQL 17 全量测试、`go vet ./...`、管理后台 JavaScript 语法检查、管理后台契约测试、Server build 全部 success。
- Agent workflow 的 stage、release version gate、offline archive、promotion、GitHub Release 均 skipped；本次只验证构建，不推送 GHCR、不发布、不部署。
- 当前 dev HEAD 为文档提交 `dd4488404ca888accc628f8cdeab5cecb66812b6`，其业务代码祖先包含上述通过 CI 的 SHA；最近新增提交均为台账文档记录。不能把文档 HEAD 说成独立重新执行过完整 CI 的业务 SHA。
- SmartDNS 运行时定向扫描已覆盖 Master 全部生产 Go 源码、Agent 全部生产 Go 源码、镜像 Dockerfile/默认配置/健康检查/启动入口、部署与 Host Isolation 关键路径；未发现运行时服务、二进制、端口、健康检查或镜像依赖。保留的命中仅为负向测试、历史字段清理兼容及说明性注释；历史迁移和清理文档保留。
- WebSocket 稳定性自动化覆盖复核已记录于 15.14.65：Ping/Pong、慢 RPC 期间读循环、断线取消、连接槽位、并发屏障、Agent 心跳/连接替换/授权撤销/命令 ACK 与恢复、设备命令锁竞争等已有测试，不重复堆叠测试。真实浏览器跨网络与反向代理长连接实测仍未执行。
- 本轮尝试读取已连接浏览器页面以开展后台实际交互验收，但浏览器连接返回 originating browser context 不可用；因此页面真实点击、切换模板、移动端布局与刷新竞态仍标记为未验收，不能用静态契约测试代替。
- 当前阶段：D2 Rollback V2、D3 Profile REST/批量 Apply/回滚、E 阶段 Server/Agent CI 与 runtime SmartDNS 定向扫描均已完成自动化门槛；剩余重点是浏览器真实交互与跨网络 WebSocket 实测，以及在不部署真实 Agent 的前提下完成其余可自动化回归。真实设备验收仍未获授权。
- PR #674 继续 Open/Draft、base=`main`、head=`plan/agent-control-plane-dns-isolation`；未合并 main、未更改 PR base/head、未发布镜像、未部署或触碰真实 Agent。


### 15.14.67 Batch E：Installer CI 纳入 dev 与 Nginx WebSocket 代理契约补强（2026-12-27）

- 本轮复核发现 Installer Validation workflow 的 push 触发分支只有 `main`，虽然支持 Pull Request 和手动触发，但持续独立维护的 `dev` 上修改安装器、Nginx/HTTPS 配置或对应测试时不会自动运行完整安装器验证。已将 push 分支扩展为 `main, dev`，保留现有路径过滤、PR 与 workflow_dispatch 入口。
- WebSocket 稳定性审查确认：管理后台服务端每 25 秒发送 Ping、90 秒读超时并由 Pong 刷新；Agent 服务端以 10 分钟读 TTL 接收 Agent 每 30 秒 heartbeat，Agent 客户端等待 heartbeat ACK 最长 90 秒；浏览器端具备带 jitter 的指数退避（上限 30 秒）、稳定连接后重置退避、断线后拒绝未确认请求并提示刷新核实。现有测试覆盖不替代跨公网与反向代理实测。
- Nginx 安装器在 HTTP 首次签发阶段和 HTTPS 最终配置阶段均使用 HTTP/1.1、Upgrade/Connection 转发与 3600 秒 proxy_read_timeout。此前这些 WebSocket 代理关键配置只有源码可读，Certbot rollback contract 未对两段配置的指令数量建立回归断言；已扩展 `scripts/tests/server-installer-certbot-rollback.py`，分别要求两段配置都保留上述指令。
- 本批只修改 CI 触发分支与安装器静态契约测试，不改变生产 Nginx 行为、不部署、不连接真实设备。将通过一次 Git tree/commit 集中提交；提交后必须等待 dev 上 Installer Validation workflow 的实际结果，不能提前结项。
- 当前浏览器扩展连接仍不可用，因此管理后台真实浏览器点击/移动端交互与跨网络 WebSocket soak 实测仍未完成；这些项目不以静态契约测试替代。
- PR #674 继续 Open/Draft、base=`main`、head=`plan/agent-control-plane-dns-isolation`；不合并 main、不修改 PR、不发布镜像、不部署或触碰真实 Agent。


### 15.14.67 Batch E：Installer CI 纳入 dev 与 Nginx WebSocket 代理契约补强（2026-12-27）

- 本轮复核发现 Installer Validation workflow 的 push 触发分支只有 `main`，虽然支持 Pull Request 和手动触发，但持续独立维护的 `dev` 上修改安装器、Nginx/HTTPS 配置或对应测试时不会自动运行完整安装器验证。已将 push 分支扩展为 `main, dev`，保留现有路径过滤、PR 与 workflow_dispatch 入口。
- WebSocket 稳定性源码复核：管理后台服务端每 25 秒发送 Ping、90 秒读超时并由 Pong 刷新；Agent 服务端以 10 分钟读 TTL 接收 Agent 每 30 秒 heartbeat，Agent 客户端等待 heartbeat ACK 最长 90 秒；浏览器端具备带 jitter 的指数退避（上限 30 秒）、稳定连接后重置退避、断线后拒绝未确认请求并提示刷新核实。现有测试覆盖不替代跨公网与反向代理实测。
- Nginx 安装器在 HTTP 首次签发阶段和 HTTPS 最终配置阶段均使用 HTTP/1.1、Upgrade/Connection 转发与 3600 秒 proxy_read_timeout。已扩展 `scripts/tests/server-installer-certbot-rollback.py`，分别要求两段配置都保留上述指令；静态检查确认 Python 字符串转义与安装器 heredoc 中的两个反斜杠匹配。
- 本批集中业务/测试/工作流提交 SHA：`05abededfd9d274ee109a07437b0db913d1b5004`。该 SHA 已触发 Installer Validation run `52102168087` 和 Server CI run `52102168149`；本台账记录时两个 workflow 均为 `in_progress`，尚未获得完整结论，不能提前验收。
- Installer Validation 当前包含 native installer、local PostgreSQL 17 runner、Agent runtime 三个 job；Agent runtime 的 shell、Mihomo 初始化、RouterOS volume、SmartDNS 负向断言等早期步骤已通过，s6 生命周期测试正在执行。Server CI 正在初始化 PostgreSQL 服务，测试/Vet/UI/Build 尚未全部结束。
- 本批只修改 CI 触发分支与安装器静态契约测试，不改变生产 Nginx 行为、不部署、不连接真实设备。浏览器扩展连接仍不可用，因此管理后台真实点击/移动端交互与跨网络 WebSocket soak 实测仍未完成；这些项目不以静态契约测试替代。
- PR #674 继续 Open/Draft、base=`main`、head=`plan/agent-control-plane-dns-isolation`；不合并 main、不修改 PR、不发布镜像、不部署或触碰真实 Agent。


### 15.14.68 Batch E：Installer 回归断言修正与 CI 重跑（2026-12-27）

- 上一批目标 SHA `05abededfd9d274ee109a07437b0db913d1b5004` 的 Server CI run `52102168149` 已全部通过（PostgreSQL 17 全量测试、Vet、管理后台 JS 语法/契约检查及 Server Build）。
- Installer Validation run `52102168087` 的 local PostgreSQL 17 runner 与 Agent runtime 两个 job 全部通过；native Server installer job 仅在 Certbot rollback 静态契约的 Upgrade header 断言处失败。失败原因是 Python 测试字符串对安装器 heredoc 中字面反斜杠的转义数量写错，并非 Nginx 配置或安装器执行失败。
- 已将断言改为 raw string，精确匹配源码中的 `proxy_set_header Upgrade \\$http_upgrade;`，修复提交：`221d65ba0881fb89bfde497f54227f691b674d1a`。同时将 `scripts/tests/server-installer-certbot-rollback.py` 纳入 Installer Validation 的 push paths，避免仅改此契约测试时漏跑安装器验证；工作流路径补强提交：`739d170a3a5432b3d4975cc837d8d78879c80278`。
- 修复后已重新触发 Installer Validation run `52103129449` 与 Server CI run `52103129447`，两者均针对修复测试代码 SHA `221d65ba0881fb89bfde497f54227f691b674d1a`。台账更新时两条均为 `in_progress`，不得提前标记通过；待结果完成后继续更新本台账。
- 当前 `dev` HEAD 为 `739d170a3a5432b3d4975cc837d8d78879c80278`。PR #674 仍 Open/Draft、base=`main`、head=`plan/agent-control-plane-dns-isolation`；未合并 main、未发布镜像、未部署或触碰真实 Agent。
- 管理后台真实浏览器交互仍受浏览器上下文不可用阻塞；跨公网/反向代理 WebSocket soak test 未执行。静态契约和 CI 不替代这两项实测。


### 15.14.69 Batch E：修复后双 CI 通过与 dev 最新工作流触发验证（2026-12-27）

- 修复提交 `221d65ba0881fb89bfde497f54227f691b674d1a` 的 Installer Validation run `52103129449` 已完成且 conclusion=`success`：Agent runtime、native S5M-Server installer、local PostgreSQL 17 test runner 三个 job 全部通过。
- 同一修复 SHA 的 Server CI run `52103129447` 已完成且 conclusion=`success`：PostgreSQL 17 tests、Vet、管理后台 JS syntax/contract checks、Server build 所在 job 全部通过。
- 工作流路径补强提交 `739d170a3a5432b3d4975cc837d8d78879c80278` 又自动触发 Installer Validation run `52103152571`，验证 workflow 对测试文件/自身变更的触发路径。复核时 Agent runtime job 已通过；local PostgreSQL 17 runner 和 native installer job 仍在运行，不能提前标记整条流水线通过。
- 当前 dev HEAD（本节更新前）为 `83cbdb05ad081043b995c9a0c7bcee1e9453bb01`。上一批修复代码与两条 CI 已通过；本次 workflow 自身变更的独立触发验证仍待 run `52103152571` 完成。该文档更新为 docs-only，不改变生产代码。
- 浏览器连接再次尝试仍返回 originating browser context 不可用，管理后台真实浏览器交互/移动端回归未验收；跨公网与反向代理 WebSocket soak test 未执行。两项仍是环境实测阻塞，不以 CI 代替。
- PR #674 继续 Open/Draft、base=`main`、head=`plan/agent-control-plane-dns-isolation`；未合并 main、未更改 PR、未发布镜像、未部署或触碰真实 Agent。



### 15.14.70 Batch E：Installer workflow 自身变更验证通过与当前剩余验收边界（2026-12-27）

- Installer Validation run `52103152571` 已完成且 conclusion=`success`，对应 workflow 路径补强提交 `739d170a3a5432b3d4975cc837d8d78879c80278`。三个 job——local PostgreSQL 17 test runner、S5M-Agent runtime、native S5M-Server installer——全部 completed/success。此前因测试字符串转义失败的修复回归，以及 workflow 自身变更触发的验证现已全部闭合。
- 修复代码 SHA `221d65ba0881fb89bfde497f54227f691b674d1a` 的 Installer Validation run `52103129449` 与 Server CI run `52103129447` 均已通过；workflow 补强 SHA `739d170a3a5432b3d4975cc837d8d78879c80278` 的 Installer Validation run `52103152571` 也已通过。Server CI 覆盖 PostgreSQL 17 全量测试、Vet、管理后台 JS syntax/contract checks 与 Server build；Installer Validation 覆盖 Agent runtime、原生安装器和本地 PostgreSQL 17 runner。
- 修复代码与工作流触发规则均已由各自对应 SHA 的 CI 验证；本节写入前的 `dev` HEAD `9b515f278fb39ca90c7b88d7157cbbef23ef4968` 仅含台账文档更新。本节台账提交 `1e2c9a5629fe9972c8b43c07aee1f3c77ec542a1` 同样只修改本文件，不包含业务代码变更；docs-only 台账提交不触发受路径过滤的生产 CI。
- 本轮再次尝试读取连接浏览器标签页，仍因 originating browser context 不可用而失败。管理后台真实页面交互、模板切换、移动端布局与刷新竞态仍未验收；跨公网/反向代理 WebSocket 长连接 soak test 仍未执行。两项必须在真实浏览器/网络环境可用后实测，不能用静态测试或 CI 替代。
- 自动化代码验收方面，D2 Rollback V2、D3 Profile REST/批量 Apply/回滚、Server/Agent CI、Agent 标准版与 RouterOS AMD64/ARM64 镜像构建（仅构建、不推送）、生产 Go/runtime SmartDNS 定向扫描及 Installer/Nginx WebSocket 代理契约验证均已完成。当前不再重复审计这些已关闭项目，也不新增功能堆叠。
- 当前按计划工作项估算整体进度约 90%（不是 CI 通过率）：自动化代码与构建验收已闭合；剩余约 10% 主要是浏览器真实交互/移动端回归、跨公网与反向代理 WebSocket 实测，以及上述实测完成后的最终结项复核。真实 Agent 设备验收未获授权，继续不执行。
- PR #674 仍 Open/Draft、base=`main`、head=`plan/agent-control-plane-dns-isolation`；没有合并 main、没有修改该 PR、没有推送镜像、没有发布或部署 Agent，也未触碰真实设备。



### 15.14.71 Batch E：按用户决定跳过环境实测并进入结项（2026-12-27）

- 用户明确决定跳过以下两项，不再作为项目结项阻塞条件：
  1. 管理后台真实浏览器交互、模板切换、刷新竞态及移动端布局回归；
  2. 跨公网/反向代理 WebSocket 长连接稳定性 soak test。
- 上述两项状态统一标记为“用户决定跳过（未执行）”，不标记为通过或已验证；后续不再等待浏览器 originating context 恢复，也不再安排公网压力实测。
- 自动化验收结论保持不变：修复代码 Server CI run `52103129447`、Installer Validation run `52103129449` 均 success；workflow 变更触发的 Installer Validation run `52103152571` 三个 jobs 全部 success。此前完成的 Server/Agent 测试、Agent 双平台镜像构建（仅构建）、Installer/Nginx WebSocket 静态契约和生产 Go/runtime SmartDNS 定向扫描均保留原验收结论。
- 当前阶段转为最终结项复核：核对 `dev` 最新 HEAD、台账章节、关键 CI 结果与 PR #674 状态；不重新审计已关闭内容，不增加新功能，不部署、不发布、不触碰真实 Agent。
- 跳过上述两项后，按本项目已约定的验收范围，剩余环境实测不再构成未完成工作；最终结项状态以本节复核结果为准。真实 Agent 设备验收仍未获授权，不在本次跳过范围内，也不执行。
- PR #674 继续 Open/Draft、base=`main`、head=`plan/agent-control-plane-dns-isolation`；不合并 main、不修改 PR base/head、不发布镜像、不部署 Agent。


### 15.15 Batch B 重新开启：固定 Mihomo Core DNS 集成验证（2026-12-27）

- 用户最新明确指示恢复并完成此前跳过的 Batch B；该新指示取代 15.12 中“本阶段跳过、不继续执行”的当前执行授权，但 15.12 历史记录保留，不改写为当时未曾跳过。
- 验收范围恢复为固定 Mihomo Core v1.19.31：Fake-IP 排除后的真实 DNS 查询；Master 默认加密 DoH 的 #PROXY 出口；无有效代理时 REFUSED 且无上游请求；保存 YAML 中的 rcode://refused 在当前 Master DNS 合成流程中的实际覆盖行为；geosite:cn policy 匹配优先级与实际代理出口；Linux TUN DNS-hijack 与 RouterOS TUN-off 配置由真实 Core 校验。
- 已从跳过前的历史提交恢复真实 Core 测试、SHA-256 校验下载脚本和独立 PR workflow；在 dev HEAD 2d84e63ffbdf20a097b4d293ddf230517b088d8f 上建立分支 fix/restore-mihomo-dns-core-batch-b-20261227，并创建目标为 dev 的 Draft PR #688。没有改动 main，PR #674 不作为本批合并目标。
- 恢复后首轮 Core CI run 52104768110 失败：旧 harness 仍断言 buildConfigFromProxiesWithMode() 直接返回三条 Master DoH 默认值；Batch C 已把 Master DNS 权威合成放在 ApplyWithDNSSettings()，因此实际生成器基线返回 rcode://refused，属于过时测试断言，不是生产代码故障。已据此将真实 Core 测试改为调用当前 ApplyWithDNSSettings() 路径。
- 当前测试已增加：无代理 REFUSED 且受控 DoH 端点请求数为零；已保存 rcode://refused 经 Master DNS 合成后被当前 Master 默认 DoH 上游替换；真实 geosite:cn policy 与普通默认 nameserver 分别使用不同本地 DoH 回答，并分别核对可观测 SOCKS5 目标；Linux/RouterOS 默认配置由真实 Core -t 校验。
- geosite.dat 测试资产 SHA-256 固定为 1539862baf6ba6116a7021f47cc1966da4df3f8422f38fb7d17791e81b7a2cd6；Mihomo Core 资产继续固定 v1.19.31 与原 Dockerfile SHA-256。下载脚本对两个资产均执行哈希校验。
- 最新代码提交 cb50f9146534fec0785fe195e5c808d3b6f5af5b 已触发 Mihomo DNS Core run 52104978560、Installer Validation run 52104978553、Server CI run 52104978605；记录本节时均尚未完成，不能宣称通过。后续以 PR 最新同一 head SHA 检查结果为准。
- 当前 TUN 验收明确区分：真实 Core 对 Linux tun.enable=true 与 dns-hijack 配置的接受性，以及 RouterOS tun.enable=false 的接受性已纳入 Core -t；这不等于在真实宿主机上验证了 TUN 实际流量劫持路径。若后续 CI runner 无法安全建立 TUN 设备，实际宿主机 TUN 流量仍单独标为未验证，不以 -t 冒充。
- 本批不发布镜像、不创建 Release、不部署、不重启 Agent、不操作真实设备。所有 Batch B 验证完成并在最终同一 head SHA 通过后，再按用户后续指示合并入 dev。


### 15.15.1 Batch B 真实 Core 与 TUN 集成验收通过（2026-12-27）

- 最终代码验收 SHA：157e41e69c16b18bd6702593076b0990e052274d。该 SHA 上以下四项 PR workflow 均 completed/success：
  - Mihomo DNS Core integration：run 52105478446。
  - S5M-Server CI（PostgreSQL 17 全量测试、Vet、管理端 JS 检查与 Server build）：run 52105478454。
  - Installer Validation（Agent runtime、local PostgreSQL 17 runner、native Server installer）：run 52105478497，三个 job 全部 success。
  - Documentation validation：run 52105478456。
- Mihomo DNS Core run 的实际测试日志确认以下五个子测试全部 PASS：
  1. fake-ip-exclusion-uses-proxy-routed-default-doh：bind.v2net.cc 通过 Fake-IP 排除返回受控 DoH 的真实 A 记录，并确认请求通过可观测 SOCKS5 PROXY。
  2. no-proxy-remains-refused：无有效代理返回 REFUSED，受控 DoH 上游请求计数为零。
  3. saved-refused-is-overridden-and-geosite-policy-wins：历史保存的 rcode://refused 在当前 Master DNS 合成路径中由主控默认 DoH 池覆盖；geosite:cn 与普通默认 nameserver 分别返回不同的受控答案，并分别验证经 PROXY 的真实出口。
  4. linux-and-routeros-tun-defaults：固定 Core v1.19.31 对 Linux TUN/DNS-hijack 模板和 RouterOS TUN-off 模板均通过真实 Core 配置校验。
  5. linux-tun-dns-hijack-real-udp-and-tcp-traffic：在有 /dev/net/tun 的 Linux runner 上以 root 启动 Mihomo，创建独立 s5mtest0 TUN，临时仅将测试网段 198.19.0.0/16 路由到该接口，分别发送 UDP 与 TCP DNS 查询，均收到受控 DoH 的真实答案；确认 DoH 请求经过可观测 SOCKS5 PROXY。测试退出时删除临时路由并终止 Core 进程。
- Core 固定版本 v1.19.31 的官方压缩资产 SHA-256 为 04cf9f09671704f839ddbee2e93069dc831a4123a75281e725d1d96ab9ac1afc；geosite.dat SHA-256 为 1539862baf6ba6116a7021f47cc1966da4df3f8422f38fb7d17791e81b7a2cd6。脚本先下载再校验，测试不依赖可变内容未经校验的 GEO 数据。
- 早期首轮失败均为恢复测试时发现的旧断言与 Batch C 当前 DNS 合成顺序不一致，或 Fake-IP 模式下预期了真实 IP；已修正测试以验证当前真实配置链路，最终同一代码 SHA 的 Core 集成与其余 CI 均成功。没有放宽产品逻辑或删除断言来取得通过。
- 至此 Batch B 原验收矩阵全部完成；此前 15.12 的跳过记录保留为历史事实，当前状态由用户最新恢复指令及本节通过证据覆盖。Batch B 不再有未执行的 DNS Core/TUN 验收项。
- 本批仅运行 GitHub CI 中的隔离集成测试，不发布镜像、不创建 Release、不部署、不重启 Agent、不连接真实生产设备。测试中临时创建的 TUN 与路由仅存在于一次性 CI runner。
- PR #688 已于 2026-12-27 合并进入 dev，合并提交为 200998eb22e812ee9a75575d57db5b5cd8776f14；未合并 main。


### 15.15.2 Batch B 合并入 dev 与最终结项（2026-12-27）

- PR #688 已从 Draft 标记为 Ready，并以 squash 方式成功合并至 dev；GitHub 返回 merged=true。
- 合并提交：200998eb22e812ee9a75575d57db5b5cd8776f14。合并后通过 GitHub Branch API 复核，dev HEAD 与该合并提交一致；PR #688 状态为 closed/merged。
- 最终合并前 head 6580dfa5239b165ef3a2d11edd6788cdf60f1bac 上，以下四条 CI 全部 completed/success：Mihomo DNS Core integration run 52106043932、S5M-Server CI run 52106043856、Installer Validation run 52106044022、Documentation validation run 52106043853。四条 run 的 head_sha 均为 6580dfa5239b165ef3a2d11edd6788cdf60f1bac。
- 最终专项日志确认五个 Core 子测试通过，包含真实 Linux TUN UDP/TCP DNS 劫持与 PROXY DoH 出口；RouterOS TUN-off 配置校验通过。
- Batch B 已完成并合并入 dev。没有合并 main，没有推送镜像、创建 Release、部署 Agent、重启服务或操作真实生产设备。


### 15.15.3 Mihomo 固定版本升级至 v1.19.35（2026-12-27）

- 用户明确要求将原固定 Mihomo v1.19.31 升级为 v1.19.35。本次按统一版本策略同步 Agent 标准版与 RouterOS 镜像、Batch B 真实 Core DNS 集成脚本、专项 CI 标题、版本校验测试和 MMDB 兼容说明；不只替换版本文本。
- 官方 MetaCubeX/mihomo v1.19.35 发布资产校验值：Linux AMD64 compatible gzip SHA-256 为 `798912cbd19709af3851cfa774870c60750f6475d78dbf3379b56c68cd81ed6f`；Linux ARM64 gzip SHA-256 为 `c905e5b269be631c0b0335ea23e26693d168f01ffc6bedcd818f6e7fa86fcf94`。下载时继续执行 SHA-256 fail-closed 校验。
- 本次版本升级须以真实 Mihomo v1.19.35 重跑五项 DNS/Core/TUN 集成测试，并通过 Agent runtime、标准版与 RouterOS 镜像构建及 Server/Installer/文档 CI 后，方可合并 dev。未完成 CI 前不得标记升级验收通过。
- 当前目标分支为 `chore/upgrade-mihomo-v1.19.35-20261227`，目标合并分支为 `dev`；不合并 main、不推送镜像、不创建 Release、不部署 Agent、不操作真实设备。


### 15.15.4 Mihomo v1.19.35 首轮 CI 失败原因与断言修复（2026-12-27）

- PR #689 首轮 Mihomo DNS Core integration run `52107353309` 失败，日志明确显示脚本成功下载并启动 Mihomo Meta v1.19.35；失败发生在 `TestMihomoDNSCoreIntegration` 的版本前置断言，测试源码仍硬编码要求输出包含 v1.19.31，尚未进入五项 DNS/Core/TUN 子测试。
- 该问题属于升级版本时遗漏同步的测试断言及注释，不是 Mihomo v1.19.35 的 DNS/TUN 功能回归，也不是下载校验失败。现将 `server/internal/app/mihomo_dns_integration_test.go` 中版本断言与测试说明统一改为 v1.19.35；不修改生产 DNS 逻辑、不删除子测试、不放宽任何 DNS/TUN/PROXY 断言。
- 修复提交后必须针对新的 PR head SHA 重新执行专项 Core DNS/TUN、Agent runtime、标准版与 RouterOS 镜像构建、Installer Validation、Server CI 和文档验证。旧 SHA 上的成功结果不得替代新 SHA 验收；如新一轮再次失败，只依据日志修复真实失败点。
- PR #689 仍以 `dev` 为目标；待所有必需 CI 对最终同一 head SHA 全部通过后再合并。未合并 main、未推送镜像、未创建 Release、未部署 Agent、未操作真实设备。



### 15.15.5 Mihomo v1.19.35 同一 SHA 全量 CI 通过并合并 dev（2026-12-27）

- 最终验收 SHA：`fef6360b83c84207c8facd6f9591f9c794f11914`。以下五条 PR workflow 均针对该同一 SHA completed/success：
  - Mihomo DNS Core integration：run `52107687578`，真实 Mihomo v1.19.35 五项 DNS/Core/TUN 子测试全部通过。
  - S5M-Agent image validation：run `52107687577`，Agent source/lifecycle/Host Isolation contracts、标准版 AMD64/ARM64 构建、RouterOS AMD64/ARM64 构建全部通过；发布/推送相关 jobs 按 PR 事件正常 skipped。
  - S5M-Server CI：run `52107687531`，PostgreSQL 17 全量测试、go vet、管理后台 JS syntax/contract checks、Server build 全部通过。
  - Installer Validation：run `52107687544`，native Server installer、local PostgreSQL 17 runner、Agent runtime 三个 jobs 全部通过。
  - Documentation validation：run `52107687672`，文档链接检查通过。
- 首轮 v1.19.35 Core workflow 失败仅因测试版本断言仍为 v1.19.31；已在 `fef6360...` 修正为 v1.19.35，未修改生产 DNS 逻辑、未删除或放宽集成测试。最终同一 SHA 五条 workflow 全部成功。
- PR #689 已于 2026-12-27 成功 squash 合并至 `dev`，合并提交 `4e4a528403980158bf7cf2dd810a3c671a761a5a`；合并后 GitHub PR 与 Branch API 均确认 merged=true 且 dev HEAD 等于该合并提交。
- 合并后自动触发的 dev push workflows：Agent image validation run `52108240020`、Installer Validation run `52108240011`、S5M-Server CI run `52108240085`。本节更新时三条均 queued，必须继续跟进到 completed；不得用 PR CI 替代合并后 dev push CI。
- 本次仅完成代码合并和 CI 镜像构建验证；不推送 GHCR、不创建 Release、不部署 Agent、不重启服务、不操作真实设备。未合并 main。


### 15.15.6 Mihomo v1.19.35 合并后 dev CI 与 main 验收完成（2026-12-27）

- 更新依据：GitHub Actions 实际运行记录及分支 HEAD 核验；本节覆盖并关闭 15.15.5 中“合并后 dev push workflows queued”的待跟进项。
- PR #689 合并后的 dev push workflows 均已 completed/success，验收 SHA 为 `4e4a528403980158bf7cf2dd810a3c671a761a5a`：
  - Agent image validation：run `52108240020`。
  - Installer Validation：run `52108240011`。
  - S5M-Server CI：run `52108240085`。
- 更新台账后的 dev HEAD `3ead20c5e148c6e799fd2c99986fc038002690dc` 上，五条验证 workflow 均 completed/success：
  - Agent image validation：run `52108729282`。
  - Mihomo DNS Core integration：run `52108729114`。
  - S5M-Server CI：run `52108729193`。
  - Installer Validation：run `52108729100`。
  - Documentation validation：run `52108729250`。
- PR #690 已将已验证的 dev 合并到 main；main HEAD 核验为 `798c3b169d0bbc998e13256cf2abef7283b4cb1f`。合并后 Installer Validation run `52109300668` completed/success，三个 jobs（Agent runtime、native Server installer、local PostgreSQL 17 test runner）全部 success。
- **结论：Mihomo v1.19.35 升级、dev 合并后 CI 和 main 合并后 Installer Validation 均已完成；15.15.5 中的 CI 待办关闭。** 不再重复运行已通过的同 SHA 验证。
- 本轮只核验并记录现有 CI/合并结果；未推送 GHCR、未创建 Release、未部署 Agent、未重启服务、未操作真实设备。Phase 0 控制平面 DNS/路由运行时证据仍属于独立事项，不因本节完成而标记为已解决。


### 15.15.7 最新台账状态纠正与 PR #674 合并事实复核（2026-12-27）

- 复核 GitHub PR API：PR #674 当前为 `state=closed`、`merged=true`，合并时间 `2026-12-27T12:34:44Z`，merge commit `a89c25fef2d264b093e698eec55b135bedf4858d`。此前 15.14.71 中“PR #674 继续 Open/Draft”的记录属于当时状态，不代表当前状态；以本节最新复核为准。
- PR #690 已合并，merge commit `798c3b169d0bbc998e13256cf2abef7283b4cb1f`。GitHub compare 证明 `a89c25fef2d264b093e698eec55b135bedf4858d` 是当前 main HEAD `798c3b169d0bbc998e13256cf2abef7283b4cb1f` 的祖先；PR #674 的合并内容已包含在当前 main 历史中。
- 当前分支 HEAD：dev `b330a9694918ff82b368bf658cea4c1b87bf63b7`；main `798c3b169d0bbc998e13256cf2abef7283b4cb1f`。
- 本次台账复核期间，dev HEAD `b330a9694918ff82b368bf658cea4c1b87bf63b7` 触发 Installer Validation run `52112263563`，查询时仍为 in_progress，Agent runtime、native Server installer、local PostgreSQL 17 test runner 三个 jobs 均在运行；不得提前记为成功。前一中间 SHA `dd64086a3eb83827b455129f8b4be0836b996e4c` 的 run `52112204583` 已 cancelled，不作为验收结果。
- 本节只纠正 PR/分支状态和记录 CI 排队状态；未修改业务代码、未推送镜像、未发布 Release、未部署 Agent、未触碰真实设备。


### 15.15.8 全仓详细审查与 CI 结果补充登记（2026-12-27）

- 本节将本轮针对 `Tony855/S5M-Master` 的仓库级代码审查、CI 复核及尚未解决的质量门禁缺口追加到 dev 正式台账。记录前 dev HEAD 为 `c5a8d22743fc7f902b42ce723ddf87cb215caae5`；main HEAD 为 `798c3b169d0bbc998e13256cf2abef7283b4cb1f`。本次仅更新本台账，不修改业务代码、不创建 PR、不合并 main、不发布镜像、不部署或重启 Agent。

#### A. 本轮 CI 实际结果（已完成，保留 SHA 边界）

- dev 提交 `3ead20c5e148c6e799fd2c99986fc038002690dc` 上五条工作流均已由 GitHub Actions API 复核为 completed/success：
  - S5M-Agent image validation：run `52108729282`。
  - Mihomo DNS Core integration：run `52108729114`。
  - S5M-Server CI：run `52108729193`。
  - Installer Validation：run `52108729100`。
  - Documentation validation：run `52108729250`。
- main 提交 `798c3b169d0bbc998e13256cf2abef7283b4cb1f` 的合并后 Installer Validation：run `52109300668`，completed/success；Agent runtime、native Server installer、local PostgreSQL 17 runner 三个 Job 均 success，Go tests 与 Agent list handler benchmarks 步骤均 success。
- 上述结果不是同一 SHA 的六项检查：五项对应 dev SHA `3ead20c...`，一项对应 main SHA `798c3b...`。不得合并表述为“同一提交六项 CI 全通过”，也不得将其外推为当前 dev HEAD `c5a8d227...` 已完成全量 CI。当前 dev HEAD 的完整 CI 状态须按该 SHA 的实际工作流记录另行确认。
- S5M-Server Image workflow 目前为手动触发工作流；本轮未执行 Server Docker 多架构镜像构建。Server Source Release 依赖正式 Tag，未触发；Source Archive Validation 受文件路径触发条件限制，本轮未触发。未发布 GHCR、未创建 Release。

#### B. 新增/补充待处理问题

| ID | 优先级 | 问题与证据 | 状态 / 后续要求 |
|---|---|---|---|
| AUDIT-GOV-003 | P1 | GitHub Branch API 对 dev 与 main 均返回 `protected=false`。直接读取 branch protection endpoint 返回 403（当前连接无权读取），因此无法核实 required status checks、审批规则及具体 ruleset。 | 待管理员权限下核验并配置。不能仅凭本次 403 推断具体保护规则不存在；应先读取 repository rulesets / branch protection，再明确必要检查与合并门禁。 |
| AUDIT-ID-002 | P2 | `server/internal/app/handlers.go` 的 `handleGenerateAgentToken` 注释仍称新节点使用 11 位十六进制机器码；当前 Agent `readSystemMachineID()` 返回 16 位，fallback 也返回 16 位。Master 输入校验仍允许 1–64 位字母数字/下划线/连字符，未显式区分新生成的 16 位格式与历史绑定机器码。另 `agent/main_test.go` 的 `TestNormalizeMachineID` 对返回值人为截断至 11 位，导致该测试没有直接验证 16 位规范。 | 已确认规则/测试表达不一致，待修复。先梳理新设备创建、旧设备绑定和 Token 轮换完整调用链；保留既有旧机器码绑定，不静默改变身份。统一注释、输入边界与测试，明确验证新设备 16 位小写十六进制，同时覆盖历史机器码兼容。 |
| AUDIT-PERF-002 | P2 | Agent 列表完整 handler 基准包含 settings、注册身份、节点 YAML、hash 计算和 JSON 序列化。已有基准记录（Linux amd64 / Intel Xeon Platinum 8573C）：100 台 1.92 ms/op、468,916 B/op；500 台 6.60 ms/op、2,646,868 B/op；1,000 台 14.21 ms/op、5,713,879 B/op。该结果是基准数据，不等同于生产 PostgreSQL 实际响应时间。 | 待性能专项分析。检查逐设备重复读取、数据库往返次数、YAML/hash 重复计算、序列化及前端重复刷新；先建立查询数/耗时/内存基线，再决定最小化优化，不增加新功能。 |
| AUDIT-CI-003 | P2 | 当前 Server CI 与 Installer Validation 有完整 Go tests、vet、build 和 PostgreSQL 17 验证，但工作流未执行 `go test -race`；WebSocket、Agent session、Apply 锁、授权撤销和数据库恢复包含并发路径。 | 验证覆盖缺口，不代表已发现数据竞争。评估对并发关键包增加可控范围 race detector job；记录运行时长和 flaky 风险。 |
| AUDIT-CI-004 | P2 | `.github/workflows/s5m-server-image.yml` 目前为 workflow_dispatch 手动触发；常规 PR/dev CI 未自动执行 S5M-Server linux/amd64 + linux/arm64 镜像构建。原生 Server build 不能替代 Docker 多架构镜像构建。 | 验证覆盖缺口。评估增加 PR/dev 的 `push=false` 多架构构建验证；发布仍须保持独立、显式授权，不允许普通 CI 推送 GHCR。 |
| AUDIT-SEC-002 | P2 | 当前 CI 未建立统一的 govulncheck / SAST 依赖可达性检查门禁；既有依赖审计中 pgx、x/text、x/crypto 等需结合实际调用图判断，不能仅按版本号认定漏洞可利用。 | 待依赖安全专项。引入 govulncheck 或等效工具，按可达符号核实并分类；不得夸大不可达公告，不在本批直接升级依赖或改变 Go 工具链。 |
| AUDIT-CI-005 | P3 | 本轮 GitHub Actions 日志出现 Node.js 20 action runtime 弃用警告。 | 维护性事项。逐个核对触发警告的 action 及官方兼容版本，升级前验证 pinned SHA、输入输出与工作流行为；不进行无差别批量替换。 |

#### C. 本轮 SmartDNS 搜索结果纠正（不新增为代码缺陷）

- 对当前 dev 的 `scripts/deploy-agent.sh`、`scripts/deploy-s5m-agent.sh`、`agent/cont-init.d/18-mmdb-bootstrap` 逐文件检索，均未发现 `smartdns` / `no-smartdns` 残留；因此此前口头审查中“这两个部署脚本仍保留旧镜像名称/迁移变量”和“18-mmdb-bootstrap 仍有 SmartDNS 字样”的判断不成立，撤销该问题结论。
- 全仓搜索仍会命中历史迁移 SQL、旧协议移除记录、历史架构/审计文档、丢弃旧 Agent heartbeat 字段的兼容清理代码，以及明确禁止 SmartDNS 回归的负向测试。这些命中不能等同于 Agent runtime 依赖，不以“全仓字符串必须为零”作为验收条件。
- 后续 SmartDNS 审查仅针对生产运行路径、镜像内容、服务/健康检查、部署入口和有效配置；历史迁移证据及负向断言按其用途保留。不得为了消除字符串而删除必要的历史迁移或防回归测试。

#### D. 分支保护核验边界

- Branch API 的 `protected=false` 是本轮直接读取到的字段；branch protection 详情接口返回 403，故 required checks 与 ruleset 详情尚未取得。该问题列为待管理员权限复核，不把权限错误写成“已证明没有规则”。
- 本节不自动修改仓库设置，不变更分支保护，不改变 PR/合并策略；须先取得可读的规则配置和用户确认的门禁范围。

#### E. 执行顺序与验收规则

1. 先核验当前 dev HEAD 的工作流实际状态，确保每个结论绑定明确 SHA；docs-only 台账提交触发的工作流也必须单独标明，不得用旧 SHA 结果替代。
2. 批量修正机器码注释与测试表达，保留旧绑定身份兼容；对 Agent 列表先做查询与刷新路径分析，不凭基准数据直接重写架构。
3. 评估 race detector、Server 多架构 publish=false 构建及 govulncheck/SAST 的最小 CI 增量；不得让验证工作流意外发布镜像或创建 Release。
4. 取得权限后复核 branch protection/rulesets；在明确门禁要求前不擅自修改仓库设置。
5. 所有代码修复集中提交到 dev；对最终同一业务 SHA 运行相关 CI，失败按真实日志修复并重跑。验证通过后再依用户明确指示处理后续合并。
6. 不重复审计已关闭项目，不堆叠新功能，不合并 main、不推送镜像、不发布、不部署、不重启或操作真实 Agent。

- 本节登记状态：新增待处理项 7 项（含 1 项仓库门禁权限复核、1 项身份规则一致性、1 项性能专项、3 项 CI/安全验证缺口、1 项 Action 运行时维护）；SmartDNS 旧部署脚本残留说法已纠正，不计入待处理数量。
- 本轮台账更新前 dev HEAD：`c5a8d22743fc7f902b42ce723ddf87cb215caae5`。本节只记录审查发现与执行要求，不代表任何待处理项已修复或验证通过。


### 15.16 Agent WebSocket 配置通知重试与 CI 回归修复（2026-12-30）

- 本阶段继续按已确认的 A+ 架构推进，仅处理 Agent 主 WebSocket 配置通知可靠性与测试验证，不扩展其他功能。
- `agent_websocket_notifications.go` 中保留持久化 Pending Apply snapshot 为唯一权威来源、轻量 `config.available` 通知与 30 秒周期重查。将通知操作抽成内部可注入函数入口，生产路径仍调用 `sendAgentWSConfigAvailable`；该 seam 仅用于对真实 PostgreSQL 瞬时故障进行可控测试，不改变协议或运行时调度。
- CI #52563911348 在修复编译错误后，暴露 `TestAgentWSConfigNotificationLoopRechecksPendingSnapshotAfterRetryInterval` 的测试超时。根因是测试将 WebSocket 客户端连接误设为 Master session 的服务器连接，导致帧方向错误；旧 Session fencing 测试也有相同夹具问题，可能形成假阳性。
- 提交 `0fb3338d9cd3613333d54c427e6f68140ff1b40b` 修复两个测试：分别捕获 Upgrade 后的服务器端 `websocket.Conn`，Master 使用服务端连接写帧，客户端连接接收并断言；并保留 map 初始化修复。
- 在本节新增的 PostgreSQL 瞬时故障回归测试中，先创建真实 Pending Apply snapshot，再在首次通知查询期间临时重命名 `agent_apply_transactions` 表以注入确定性的读取失败，立即恢复表名；随后验证同一在线 Session 的周期重试再次读取原持久化 snapshot 并成功发送相同 request ID、generation 与 SHA-256。测试清理必须恢复原表名；隔离数据库仍由 `openTestStore` 自动销毁。
- CI 边界：`52582709811` 针对提交 `0fb3338d9cd3613333d54c427e6f68140ff1b40b` 运行时，Agent 与 Admin jobs 已通过，Master PostgreSQL 17 全量测试仍在运行；不得把该 run 记为全绿。下一提交触发的新 CI 必须在最终同一 SHA 上验证 Master PostgreSQL 17、Race、govulncheck、Vet、Build、Agent 与 Admin 全部通过。
- 未发布镜像、未创建 Release、未部署或重启 Agent、未操作真实设备。


### 15.17 PostgreSQL 瞬时故障测试编译修正（2026-12-30）

- CI #52583295039 在 PostgreSQL 17 全量测试的编译阶段发现 `agent_websocket_notifications_test.go` 将只返回 `error` 的 `sendAgentWSConfigAvailable` 误按两个返回值接收。
- 已将调用修正为单个 `notifyErr` 接收；生产代码和通知协议不变。
- 该 CI 的 Agent 与 Admin jobs 均通过；Master job 因上述测试编译错误失败。修正后必须以新提交 SHA 重新运行完整三组 CI，不得复用旧 SHA 结果。


### 15.18 A+ 主 WebSocket 异步通知帧严格解析补强（2026-12-30）

- 对 Agent 单 Reader mux 与既有严格 JSON 解码器进行逐路径审查，发现 `config.available` 异步提示帧此前先用宽松的 `json.Unmarshal` 直接解析完整结构，绕过了主 WebSocket 其他响应帧使用的重复 JSON key、未知字段、消息大小及单 JSON 值校验。
- 该提示只用于唤醒 Agent，配置内容仍必须从 Master 持久化 Pending Apply snapshot 拉取；因此该问题不构成绕过配置授权或直接应用任意 YAML 的路径，但属于协议输入校验不一致，可能让歧义/扩展字段帧被接受为有效提示。
- 本批修复：所有文本帧在按 `type` 分流前先执行重复 JSON key 检查，防止重复 discriminator 将异步通知伪装成普通同步响应；确认是 `config.available` 后，再统一调用 `decodeAgentWSJSONStrict`，执行未知字段、3 MiB 上限及 trailing JSON 检查。原有 generation、request ID、SHA-256 格式校验、通知合并队列、单 Reader 结构与持久化 snapshot 权威来源保持不变。
- 新增回归用例覆盖重复 `type` key、未知字段、尾随第二个 JSON 值；现有合法通知合并、无效 generation/digest、响应队列溢出和 Reader 生命周期测试保留。
- 本节代码修复提交后，必须以最终提交 SHA 重新运行 main-branch-validation 的 Master PostgreSQL 17 全量测试、Race、govulncheck、Vet、Build，以及 Agent Race/Build 与 Admin 合约测试；在最终同 SHA 的全部 jobs 完成前不得标记验收通过。
- 本批未改变通知协议字段，不发送 YAML，不修改配置授权/Apply 生命周期语义；未发布镜像、未创建 Release、未部署或重启 Agent、未操作真实设备。

### 15.19 A+ 主 WebSocket 单 Reader 与命令 / 撤权消息职责边界复核（2026-12-30）

- 本轮复核纠正此前阶段性报告中的表述：当前命令与授权撤权不是独立 WebSocket 连接，也没有单独的 WebSocket Reader；Agent 通过唯一认证长连接 `/api/v1/agent/ws` 执行心跳、配置、命令和撤权请求/响应。Master 由 `handleAgentWebSocket` 的单一 `ReadMessage` 循环按消息类型分派，并在同一连接上返回对应响应。
- Agent 在 Welcome 完成后启动唯一 `agentWSReadMux` Reader。该 Reader 只把异步 `config.available` 提示分流到独立合并队列；心跳、配置、命令和撤权等同步请求响应均保留在有界、有序的 `responses` 队列，由当前串行控制循环消费。命令和撤权流程没有另起 Reader，也没有绕过该响应队列直接并发读取 socket。
- 因此，“命令 / 撤权通道不得注册到主连接异步 Reader mux”的架构约束，应准确解释为：不得为这些同步请求/响应再创建并行 Reader 或异步竞争读取；不能误解为必须新增独立 WebSocket 连接。当前实现符合单 Reader 原则，`config.available` 是唯一独立异步提示类型。
- Master 的命令 / Apply / 撤权数据库操作继续通过 per-Agent 锁和现有 Session generation fencing 串行化；会话替换与撤权复核在锁保护下执行。JSON 写入使用连接级写锁；Ping 使用 WebSocket 控制帧路径。不得在没有明确协议迁移设计和兼容测试前拆成多条连接。
- 现有回归覆盖包括：Agent Reader 对 `config.available` 与同步响应的分流、通知合并、响应队列溢出 fail-closed、Reader 生命周期清理；Master 命令/撤权消息类型识别；PostgreSQL 撤权租约、事件投递、clear ACK 重连重放、旧撤权事件未清空时阻止 Fence 清理，以及 Apply snapshot 与撤权 clear ACK 并发测试。
- 本轮没有发现需要改变现有 WebSocket 连接拓扑的代码缺陷，因此不新增第二条连接、不改变协议字段、不修改会话认证或锁顺序。此前“当前实现与独立命令/撤权 WebSocket 架构约束冲突”的阶段性判断撤销，以本节对实际代码和测试的核对为准。
- CI 状态纠正：主分支提交 `249ac6d18d8b40ca421efabda3715280de44cfb9` 的 Main Branch Validation run `52630204440` 已 completed/success，Agent、Admin、Master PostgreSQL 17/Race/Vet/Build 三个 Job 全部通过。该结论只适用于该 SHA；后续提交必须按各自 SHA 单独验收。
- 本轮仅追加架构审计结论与更正记录；未发布镜像、未创建 Release、未部署或重启 Agent、未操作真实设备。


## Mihomo 延迟测量与进程识别默认值

- Master 生成模板、Agent Linux/RouterOS 默认配置和空白管理模板统一启用 `unified-delay: true`。该选项统一延迟测量口径，改善节点间测速可比性，不代表真实转发时延必然下降。
- Agent 配置归一化会检查顶层 `rules`。不存在 `PROCESS-NAME`、`PROCESS-PATH`、`PROCESS-NAME-REGEX` 或 `PROCESS-PATH-REGEX` 规则时，默认使用 `find-process-mode: off`；存在任一进程匹配规则时强制使用 `strict`，避免关闭进程查找导致自定义策略失效。
- 显式 `find-process-mode: always` 且没有进程规则时保留管理员选择。
- RouterOS 专用运行时仍由能力投影强制使用 `tun.stack: gvisor`；本项优化不改变 TUN backend、路由接管或 DNS 分流。


## 13. 后续 DNS 上游策略变更（2027-01-02，按用户新要求执行）

本节是后续明确提出的 DNS 数据面策略变更，**仅就 DNS 上游协议和 DNS 出口策略，覆盖本文第 5、6 节中 DoH/DoT/DoQ 及加密 Bootstrap 的旧目标**；本文关于 v2net Fake-IP 规则、唯一 DIRECT 后缀规则、控制面隔离、RouterOS TUN 边界、不得擅自部署等其他治理约束继续有效。

### 13.1 最终策略

- Mihomo DNS 是唯一解析模式，始终启用；不提供关闭 Mihomo DNS 的第二模式。
- 所有普通 DNS 与域名策略 DNS 上游只允许明文 IP、`udp://`、`tcp://`；禁止 DoH、DoT、DoQ 和域名型 resolver。
- Bootstrap `default-nameserver` 与 `proxy-server-nameserver` 只使用明文字面 IP，始终 DIRECT。
- Master 管理后台新增统一开关 `mihomo_dns_proxy_enabled`，默认 `false`：
  - `false`：普通 nameserver 与全部 nameserver-policy 统一 `#DIRECT`。
  - `true`：普通 nameserver 与全部 nameserver-policy 统一 `#PROXY`。
  - 开启代理 DNS 但没有可用 PROXY 出口时，Agent DNS fail-closed 为 `rcode://refused`，不得静默回退直连。
- 不改变 Fake-IP、DNS hijack、Mihomo DNS 监听、v2net Fake-IP 例外与 DIRECT 路由规则。

### 13.2 Agent 兼容与迁移

- Linux 与 RouterOS 首启模板均使用明文 Bootstrap IP 和明文 DNS policy。
- Agent 校验并保留 Master 下发的 `#DIRECT` / `#PROXY` 选择器；不自行改变 Master 的 DNS 出口决定。
- 已存在的旧配置若含加密普通 DNS，上游迁移时将普通 nameserver 收敛为 `rcode://refused`、移除无效 nameserver-policy；旧加密 Bootstrap 回退到明文 IP 默认池。此迁移不得阻断 Agent 启动，避免 Agent 无法上线接收新的 Master 配置。
- Master 端设置 API 和模板校验拒绝新保存的加密 DNS 上游；新候选配置按全局开关生成。

### 13.3 验收要求

- DNS 设置 API 默认值、校验和持久化；后台开关加载/保存；Agent 配置生成、候选重建、模板发布/应用/回滚均使用同一出口策略。
- 普通 DNS DIRECT/PROXY、Bootstrap 永远 DIRECT、无代理 fail-closed、加密上游拒绝/旧配置安全迁移必须有测试覆盖。
- 该策略变更只提交到 `dev`；不修改 `main`，不发布镜像、不部署、不重启生产 Agent。完整验收以最新 `dev` HEAD 的 Branch Validation、Mihomo DNS Core、Admin Browser Acceptance、Installer、RouterOS installer、Agent image 与 Server multi-architecture 工作流为准。
