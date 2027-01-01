# RouterOS F 方案 IPv4 数据面实机验收矩阵

> 目标设备：MikroTik RouterOS 7.25.3 x86。  
> 本文是维护窗口验收步骤，不会自动执行任何实机变更。只有完成只读预检、确认备份与维护窗口后，才执行带有明确“故障注入”标记的步骤。

## 1. 固定拓扑与验收边界

| 项目 | 预期值 |
|---|---|
| LAN 网段 | `192.168.16.0/24` |
| RouterOS LAN Bridge | `bridge1-Lan` |
| RouterOS LAN 网关 | `192.168.16.1/24` |
| Agent LAN VETH | `veth-s5m-lan` / `192.168.16.254/24` |
| Agent LAN VETH 默认网关 | 不设置 |
| DHCPv4 option 3 | `192.168.16.1` |
| DHCPv4 DNS | `192.168.16.254` |
| Mihomo DNS listener | `192.168.16.254:53` |
| RouterOS PBR FIB | `s5m-agent-lan` |
| PBR 下一跳 | `192.168.16.254@main`，`check-gateway=arp` |
| 失效兜底 | 同一 FIB 内 distance 254 blackhole default |

当前只验收 LAN 到 LAN 子网以外的 IPv4 unicast 路由流量。TCP、UDP、QUIC、DNS 应进入 Agent/Mihomo；Mihomo 决定 DIRECT / PROXY / REJECT。RouterOS 不做代理策略分流。

不在本阶段验收或宣称支持：同 LAN 二层 east-west、广播/组播、IPv6 透明代理、RA、DHCPv6-PD、IPv6 DNS。IPv6 anti-bypass drop 是防泄漏措施，不代表 IPv6 代理已实现。

## 2. 阶段 A：只读基线检查（不切流）

1. 从 GitHub Actions artifact 下载 `scripts/routeros-agent-preflight.rsc`。
2. 通过 Winbox Files 上传到 RouterOS 文件区。
3. 在 RouterOS Terminal 执行：

```routeros
/import file-name=routeros-agent-preflight.rsc
```

4. 保存完整终端输出，先检查以下项目：
   - RouterOS 版本为 7.25.3，Container package 已启用。
   - `bridge1-Lan` 存在；`veth-s5m-lan` 已加入该 bridge。
   - RouterOS 地址为 `192.168.16.1/24`；Agent VETH 地址为 `192.168.16.254/24` 且无默认网关。
   - Agent ARP 可解析，三次 ICMP 探测成功，容器状态 healthy。
   - DHCP network entry 下发 gateway `.1`、DNS `.254`。
   - `s5m-agent-lan` 为 FIB；表中只有 S5M primary default 和 blackhole default。
   - primary route active，下一跳为 `.254@main` 且 ARP check；blackhole route 存在。
   - mangle 命中条件严格限定 LAN ingress、LAN 源网段、LAN 子网外目的及 unicast。
   - 两条 S5M forward filter 位于 FastTrack/通用 drop 之前；invalid drop 在 handoff accept 之前。
   - 没有与 S5M 规则冲突的管理员 prerouting mark-routing 规则。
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

## 4. 阶段 C：故障注入 — Agent 不可用时 fail-closed

<badge color="warning">仅限维护窗口</badge>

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
- 客户端 IPv4 外网 TCP/UDP/DNS 均失败；不得回退 RouterOS main/WAN 直连。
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
- Agent 恢复后无需修改 DHCP、清除持久化目录或重建容器数据。

## 6. 通过标准与停止条件

**全部通过才算完成本阶段实机验收：**

- 阶段 A 所有关键基线符合预期。
- DHCP 网关/DNS 正确。
- TCP、UDP、DNS UDP/TCP、QUIC 业务按 Mihomo 规则正确处理。
- DIRECT / PROXY / REJECT 三种策略均有 RouterOS 与 Mihomo 双侧证据。
- Agent 停机时 primary route 失效并由 blackhole 接管，LAN 不发生 WAN 直连泄漏。
- Agent 恢复后路由与业务自动收敛。
- 没有修改或清理 `/s5m-agent/data`。

以下任一情况立即停止：地址冲突、Agent ARP 不稳定、PBR 表出现额外路由、mangle 规则被其他策略覆盖、filter 顺序不正确、Agent 停机时发生 WAN 直连、Mihomo 未收到测试流量、业务回程不对称。

## 7. 回滚边界

不要在 Agent 故障期间执行完整卸载器。卸载器会清理 S5M PBR 与 anti-bypass 资源；若网络尚未恢复到明确批准的旧网关/防火墙设计，直接卸载可能改变防泄漏边界。回滚必须单独制定并经维护窗口批准，按 ownership marker 清理，不删除用户 LAN bridge/用户规则，始终保留 `/s5m-agent/data`。
