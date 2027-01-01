# S5M-Agent RouterOS F-scheme read-only preflight
# Target: RouterOS 7.25.3
# Expected topology:
#   LAN bridge: s5m-agent-Lan / 192.168.16.1/24
#   Agent LAN VETH: veth-s5m-lan / 192.168.16.254/24
#   PBR FIB: s5m-agent-lan
#
# SAFETY:
# - This script is diagnostic only. It does not add, set, move, enable,
#   disable, remove, stop, start, or reset any RouterOS resource.
# - It performs one bounded ICMP ping to the Agent LAN VETH.
# - Review the output before any maintenance-window change or traffic test.

:local lanBridgeName "s5m-agent-Lan"
:local lanVethName "veth-s5m-lan"
:local agentContainerName "s5m-agent"
:local routerIPv4 "192.168.16.1"
:local agentIPv4 "192.168.16.254"
:local lanSubnet "192.168.16.0/24"
:local pbrTable "s5m-agent-lan"

:put "===== S5M-Agent F READ-ONLY PREFLIGHT BEGIN ====="
:put "No RouterOS configuration will be changed by this script."
:put ("Expected LAN=" . $lanSubnet . " RouterOS=" . $routerIPv4 . " Agent=" . $agentIPv4)
:put ("Expected bridge=" . $lanBridgeName . " Agent LAN VETH=" . $lanVethName . " PBR table=" . $pbrTable)

:put "----- RouterOS identity/version -----"
/system/resource/print
/system/package/print where name="container"
/system/device-mode/print

:put "----- LAN bridge and Agent VETH -----"
/interface/bridge/print detail where name=$lanBridgeName
/interface/bridge/port/print detail where bridge=$lanBridgeName
/interface/veth/print detail where name=$lanVethName
/interface/bridge/port/print detail where interface=$lanVethName
/ip/address/print detail where interface=$lanBridgeName
:put ("Agent VETH ARP entries for " . $agentIPv4)
/ip/arp/print detail where address=$agentIPv4
:put ("Bounded ICMP reachability probe to Agent " . $agentIPv4)
/ping address=$agentIPv4 count=3

:put "----- Agent container state -----"
/container/print detail where name=$agentContainerName
:put "----- DHCP server and LAN network option -----"
/ip/dhcp-server/print detail where interface=$lanBridgeName
/ip/dhcp-server/network/print detail where address=$lanSubnet
/ip/dhcp-server/lease/print detail where address=$agentIPv4

:put "----- RouterOS PBR FIB and routes -----"
/routing/table/print detail where name=$pbrTable
/ip/route/print detail where routing-table=$pbrTable
:put "----- PBR mangle rule and packet counters -----"
/ip/firewall/mangle/print stats detail where comment="S5M-Agent F PBR IPv4 LAN ingress"
:put "----- Forward filter order, FastTrack, and PBR counters -----"
/ip/firewall/filter/print stats detail where chain=forward
:put "----- S5M PBR forward filter ownership markers -----"
/ip/firewall/filter/print stats detail where comment="S5M-Agent F PBR IPv4 invalid drop"
/ip/firewall/filter/print stats detail where comment="S5M-Agent F PBR IPv4 Agent handoff"
:put "----- LAN anti-bypass rules -----"
/ip/firewall/filter/print stats detail where comment="S5M-Agent F LAN anti-bypass"
/ipv6/firewall/filter/print stats detail where comment="S5M-Agent F LAN anti-bypass"

:put "----- Potential competing prerouting policy-routing rules -----"
/ip/firewall/mangle/print detail where chain=prerouting and action=mark-routing

:put "===== S5M-Agent F READ-ONLY PREFLIGHT END ====="
:put "This output is not proof of TCP/UDP/QUIC forwarding. Complete the separate packet-path acceptance matrix."
