# RouterOS F 方案 Dual IPv4+IPv6 数据面实机验收矩阵

> 目标设备：MikroTik RouterOS 7.25.3 x86。  
> 本文是维护窗口验收步骤，不会自动执行任何实机变更。只有完成只读预检、确认备份与维护窗口后，才执行带有明确“故障注入”标记的步骤。

## 1. 固定拓扑与验收边界

| 项目 | 预期值 |
|---|---|
| LAN 网段 | `192.168.16.0/24` |
| RouterOS LAN Bridge | `s5m-agent-Lan` |
| RouterOS LAN 网关 | `192.168.16.1/24` |
| Agent LAN VETH | `veth-s5m-lan` / `192.168.16.254/24` + `fdXX:XXXX:XXXX::254/64` |
| Agent LAN VETH 默认网关 | IPv4 `192.168.16.1`；IPv6 `<实际RouterOS ULA网关>` |
| DHCPv4 option 3 | `192.168.16.1` |
| DHCPv4 DNS | `192.168.16.254` |
| RouterOS LAN ULA | `fdXX:XXXX:XXXX::/64` |
| RouterOS IPv6 LAN gateway | `fdXX:XXXX:XXXX::1/64` |
| Agent IPv6 TUN | `fdfe:dcba:9876:1::1/126` |
| Mihomo DNS listener | `[::]:53`（双栈 wildcard） |
| RouterOS PBR FIB | `s5m-agent-lan` |
| IPv4 PBR 下一跳 | `192.168.16.254@main`，`check-gateway=arp` |
| IPv6 PBR 下一跳 | `<实际Agent ULA地址>@main`，`check-gateway=ping` |
| 失效兜底 | IPv4/IPv6 同一 FIB 内各有 distance 254 blackhole default |

验收范围为 LAN 到 LAN 子网以外的 IPv4/IPv6 unicast 路由流量。TCP、UDP、QUIC、DNS 应进入 Agent/Mihomo；Mihomo 决定 DIRECT / PROXY / REJECT。RouterOS 不做代理策略分流。IPv6 WAN 必须由唯一 active main-table IPv6 default route 独立识别，不假设与 IPv4 WAN 相同。

IPv6 内部链路使用安装器生成并持久复用的 RFC4193 随机 ULA `/64`（格式 `fdXX:XXXX:XXXX::/64`）：RouterOS Bridge 为 `...::1`，Agent VETH 为 `...::254`。以安装器日志 `S5M-Agent LAN ULA prefix selected` 中的实际前缀为准；RouterOS RA/RDNSS 向 LAN 客户端发布 Agent DNS。ISP delegated global prefix（如存在）由 RouterOS 现有 RA/DHCPv6-PD 机制继续管理。IPv6 anti-bypass、PBR、Agent egress/NAT66、TUN 路由必须全部验收；只看到 IPv6 地址或 TUN 日志不算 Dual 通过。

## 2. 阶段 A：只读基线检查（不切流）

1. 从 GitHub Actions artifact 下载 `scripts/routeros-agent-preflight.rsc`。
2. 通过 Winbox Files 上传到 RouterOS 文件区。
3. 在 RouterOS Terminal 执行：

```routeros
/import file-name=routeros-agent-preflight.rsc
```

4. 保存完整终端输出，先检查以下项目：
   - RouterOS 版本为 7.25.3，Container package 已启用。
   - `s5m-agent-Lan` 存在；`veth-s5m-lan` 已加入该 bridge。
   - RouterOS IPv4 地址为 `192.168.16.1/24`；Agent VETH 为 `192.168.16.254/24`，IPv4 gateway 为 `192.168.16.1`。
   - Agent ARP 可解析，三次 ICMP 探测成功，容器状态 healthy。
   - DHCP network entry 下发 gateway `.1`、DNS `.254`。
   - `s5m-agent-lan` 为 FIB；表中只有 S5M primary default 和 blackhole default。
   - primary route active，下一跳为 `.254@main` 且 ARP check；blackhole route 存在。
   - mangle 命中条件严格限定 LAN ingress、LAN 源网段、LAN 子网外目的及 unicast。
   - 两条 S5M forward filter 位于 FastTrack/通用 drop 之前；invalid drop 在 handoff accept 之前。
   - 没有与 S5M 规则冲突的管理员 prerouting mark-routing 规则。
   - RouterOS Bridge ULA 为安装器输出前缀的 `...::1/64`，Agent VETH ULA 为 `...::254/64`，VETH gateway6 为 `...::1`。
   - LAN RA 发布 ULA 前缀，RDNSS DNS 指向实际 Agent ULA `...::254`；DHCPv4 DNS 仍指向 `192.168.16.254`。
   - IPv6 main table 恰有一个 active default route，且已独立识别 IPv6 WAN。
   - IPv6 PBR primary route 下一跳为 Agent ULA、启用 ping gateway check；同表存在 distance 254 blackhole。
   - IPv6 local-prefix address-list `s5m-agent-lan-v6-local` 包含 LAN Bridge 当前所有 advertise=yes 的 ULA/GUA 前缀；IPv6 mangle 仅处理 LAN ingress external unicast，并排除 Agent ULA 源及该列表中的 LAN 本地目的。
   - IPv6 PBR invalid-drop/handoff accept、Agent egress、Agent source NAT66 和 LAN anti-bypass 规则存在、字段正确且顺序正确。
   - IPv4/IPv6 LAN anti-bypass 规则存在且启用。

任一关键项不符合预期，停止后续步骤，不导入安装器，不切换流量。预检中的 ping 仅证明 ICMP 可达，不代表 TCP/UDP 业务可用。

## 3. 阶段 B：客户端 DHCP 与基础数据面

在一台测试客户端释放并重新获取 DHCP lease，确认：

- IPv4 地址属于 `192.168.16.0/24`。
- 默认网关为 `192.168.16.1`。
- DNS server 为 `192.168.16.254`。

Linux 客户端可使用：

```sh
ip -4 route
resolvectl status
```

Windows 客户端可使用：

```powershell
ipconfig /all
```

先用 DNS UDP 与 TCP 分别验证：

```sh
dig @192.168.16.254 example.com A +time=2 +tries=1
dig +tcp @192.168.16.254 example.com A +time=2 +tries=1
```

然后按测试模板中预先配置的规则分别验证 DIRECT、PROXY、REJECT。使用不同的受控测试域名/目标，不要临时把生产规则改成宽泛直连。

TCP 示例：

```sh
curl -4 -v --connect-timeout 8 https://<DIRECT测试域名>/
curl -4 -v --connect-timeout 8 https://<PROXY测试域名>/
curl -4 -v --connect-timeout 8 https://<REJECT测试域名>/
```

QUIC 示例（客户端 curl 必须编译支持 HTTP/3，目标站点也必须支持）：

```sh
curl -4 --http3-only -v --connect-timeout 8 https://<HTTP3测试域名>/
```

UDP 示例需要一台外部、受控的 iperf3 服务端：

```sh
iperf3 -c <外部测试服务器IPv4> -u -b 1M -t 10
```

对每项业务同时采集三组证据：

1. RouterOS：`S5M-Agent F PBR IPv4 LAN ingress` mangle counter 增长；forward handoff counter 增长。
2. Agent/Mihomo：观察到对应连接，且命中预期 DIRECT / PROXY / REJECT 规则。
3. 客户端：结果与策略一致。REJECT 必须失败；PROXY 应能从代理出口验证；DIRECT 应从直连出口验证。

不能仅凭客户端访问成功判定通过；必须同时核对 RouterOS 计数器与 Mihomo 规则命中。

## 阶段 B2：IPv6 Dual 数据面验收

在支持 IPv6 的测试客户端确认 RA、ULA 和 RDNSS：

```sh
ip -6 addr
ip -6 route
resolvectl status
```

预期客户端具有安装器生成的 ULA `/64` 地址，默认路由指向 RouterOS；RDNSS DNS 为实际 Agent ULA `...::254`。如果 ISP 提供 delegated global prefix，客户端可同时持有 GUA。

验证 Agent DNS 的 AAAA 查询：

```sh
dig -6 @<Agent-ULA-IPv6> example.com AAAA +time=2 +tries=1
dig -6 +tcp @<Agent-ULA-IPv6> example.com AAAA +time=2 +tries=1
```

分别使用受控 DIRECT、PROXY、REJECT 域名验证 IPv6：

```sh
curl -6 -v --connect-timeout 8 https://<DIRECT测试域名>/
curl -6 -v --connect-timeout 8 https://<PROXY测试域名>/
curl -6 -v --connect-timeout 8 https://<REJECT测试域名>/
iperf3 -6 -c <外部IPv6测试服务器> -u -b 1M -t 10
```

同步采集：

1. RouterOS `S5M-Agent F PBR IPv6 LAN ingress` mangle、IPv6 handoff filter、Agent IPv6 egress 与 NAT66 counter。
2. Agent：`mihomo-tun` 必须同时具有 `198.18.0.1/30` 和 `fdfe:dcba:9876:1::1/126`；`ip -6 rule show` 有 LAN ingress lookup 与 unreachable 兜底；`ip -6 route show table 2022` 的 active default 指向 `mihomo-tun`；IPv6 forwarding 为 1。
3. Mihomo：对应 IPv6 流命中预期 DIRECT / PROXY / REJECT 规则。
4. 客户端：结果符合策略，PROXY 的出口证据必须能确认流量确实经代理。

仅有 RA、DNS AAAA 解析成功或 IPv6 TUN 地址，不足以证明 IPv6 代理通过；必须有 PBR、TUN、Mihomo 策略、出口和防泄漏的端到端证据。

## 4. 阶段 C：故障注入 — Agent 不可用时 fail-closed

**仅限维护窗口：** 此步骤会中断 LAN 客户端外网访问。

此步骤会中断 LAN 客户端外网访问。先确认有带外管理路径、维护窗口和恢复人员，再由管理员手动执行：

```routeros
/container/stop [find where name="s5m-agent"]
```

随后立即检查：

```routeros
/ip/route/print detail where routing-table="s5m-agent-lan"
/ip/firewall/mangle/print stats detail where comment="S5M-Agent F PBR IPv4 LAN ingress"
/ip/firewall/filter/print stats detail where comment="S5M-Agent F LAN anti-bypass"
```

预期结果：

- Agent primary route 因 ARP gateway check 失败而 inactive。
- 同一 PBR FIB 的 blackhole default 成为有效兜底。
- 客户端 IPv4/IPv6 外网 TCP/UDP/DNS 均失败；不得回退 RouterOS main/WAN 直连。
- IPv6 primary route 因 ping gateway check 失败而 inactive，由同一 PBR FIB 的 IPv6 blackhole default 接管。
- RouterOS LAN→WAN anti-bypass 仍保持启用。
- 不得为了“恢复上网”临时删除 blackhole 或关闭 anti-bypass。

若观察到任何 LAN 客户端流量从 WAN 直出，立即停止验收并保留现场输出；这属于 fail-closed 严重失败。

## 5. 阶段 D：恢复与收敛

管理员手动恢复 Agent：

```routeros
/container/start [find where name="s5m-agent"]
```

等待容器达到 healthy，再运行只读预检脚本。预期：

- Agent ARP/ICMP 可达。
- primary route 恢复 active，blackhole 不再承担默认转发。
- mangle 与 handoff 计数器继续增长。
- DNS、TCP、UDP、QUIC 重新通过阶段 B 的测试。
- IPv6 DNS、TCP/UDP/QUIC 重新通过阶段 B2 的测试，IPv6 primary route 恢复 active。
- Agent 恢复后无需修改 DHCP、清除持久化目录或重建容器数据。

## 6. 通过标准与停止条件

**全部通过才算完成本阶段实机验收：**

- 阶段 A 所有关键基线符合预期。
- DHCPv4 网关/DNS、IPv6 RA/RDNSS 正确。
- TCP、UDP、DNS UDP/TCP、QUIC 业务按 Mihomo 规则正确处理。
- IPv4 与 IPv6 DIRECT / PROXY / REJECT 均有 RouterOS、Agent/Mihomo 与客户端三侧证据。
- DIRECT / PROXY / REJECT 三种策略均有 RouterOS 与 Mihomo 双侧证据。
- Agent 停机时 primary route 失效并由 blackhole 接管，LAN 不发生 WAN 直连泄漏。
- Agent 恢复后路由与业务自动收敛。
- 没有修改或清理 `/s5m-agent/data`。

以下任一情况立即停止：地址冲突、Agent ARP 不稳定、PBR 表出现额外路由、mangle 规则被其他策略覆盖、filter 顺序不正确、Agent 停机时发生 WAN 直连、Mihomo 未收到测试流量、业务回程不对称。

## 7. 回滚边界

不要在 Agent 故障期间执行完整卸载器。卸载器会清理 S5M PBR 与 anti-bypass 资源；若网络尚未恢复到明确批准的旧网关/防火墙设计，直接卸载可能改变防泄漏边界。回滚必须单独制定并经维护窗口批准，按 ownership marker 清理，不删除用户 LAN bridge/用户规则，始终保留 `/s5m-agent/data`。
