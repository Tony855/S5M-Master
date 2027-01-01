#!/usr/bin/env python3
"""Static contract for the dedicated S5M-Agent RouterOS dev installer."""
from pathlib import Path

script = Path("scripts/install-s5m-agent-routeros-dev.rsc").read_text(encoding="utf-8")

required = (
    ':local image "ghcr.io/tony855/s5m-agent-routeros:dev"',
    ':local lanBridgeName "s5m-agent-Lan"',
    ':local lanBridgeComment "S5M-Agent LAN bridge"',
    '/interface/bridge/add name=$lanBridgeName comment=$lanBridgeComment',
    ':local wanInterface ""',
    'WAN is auto-detected from the single active IPv4 default route in the main routing table; ambiguous/missing routes fail before changes.',
    '/ip/route/find where dst-address="0.0.0.0/0" and routing-table="main" and active=yes',
    '/ip/route/get $activeDefaultRoute immediate-gw',
    'WAN auto-detection requires exactly one active IPv4 default route',
    'S5M-Agent WAN auto-detected from active main-table IPv4 default route:',
    'Physical ports are deliberately left untouched',
    ':local lanVethName "veth-s5m-lan"',
    ':local lanRouterIPv4 "192.168.16.1"',
    ':local lanAgentIPv4 "192.168.16.254"',
    'gateway=$lanRouterIPv4 comment="S5M-Agent LAN VETH"',
    '/interface/bridge/port/add bridge=$lanBridgeName interface=$lanVethName',
    'interface=$lanVethName root-dir=$rootPath mountlists=$mountList',
    '/container/mounts/add list=$mountList src=$dataPath dst="/data"',
    'src-address=("!" . $lanAgentIPv4 . "/32") dst-address=("!" . $lanSubnet)',
    'src-address=($lanAgentIPv4 . "/32") out-interface=$wanInterface',
    'src-address=("!" . $lanAgentIPv4 . "/32") out-interface=$wanInterface',
    'blackhole routing-table=$pbrTable distance=254',
    'check-gateway=arp distance=1',
    'Agent Web: http://192.168.16.254:80/',
    'start-on-boot=yes',
    'did not pass its startup healthcheck within 240 seconds',
)
for item in required:
    assert item in script, f"RouterOS dev installer contract missing: {item}"

for forbidden in (
    'ghcr.io/tony855/s5m-agent-routeros:stable',
    'br-s5m-agent',
    'veth-s5m-agent',
    'containerInterfaces',
    '172.30.250.',
    '/ip/firewall/nat/add',
    '/container/mounts/remove',
    '/container/remove',
    '/container/stop',
    '172.30.250.2',
):
    assert forbidden not in script, f"Legacy or destructive configuration remains: {forbidden}"

assert 'start-on-boot=yes' in script
assert 'Existing Agent WAN egress rule does not match the exact Agent source/interface policy.' in script
assert 'Existing LAN VETH ' in script or 'must match ' in script
assert 'S5M-Agent F Agent WAN egress' in script
assert 'S5M-Agent F LAN anti-bypass' in script
assert 'S5M-Agent F PBR IPv4 fail-closed' in script
assert 'No resources were automatically stopped or removed' in script
assert 's5m-agent/data' in script
uninstaller = Path('scripts/routeros-agent-uninstall.rsc').read_text(encoding='utf-8')
assert ':local lanBridgeName "s5m-agent-Lan";' in uninstaller
assert 'where comment=$lanPhysicalPortComment' in uninstaller
assert 'where interface=$lanVethName and comment=$lanBridgePortComment' in uninstaller
assert 'where comment=$lanGatewayComment' in uninstaller
assert 'interface=*N is invalid' in uninstaller
assert 'S5M-Agent LAN bridge' in uninstaller
assert 'S5M-Agent F Agent WAN egress' in uninstaller
assert 'where comment=$agentEgressComment' in uninstaller
assert ':local containerAddId ""' in script
assert ':set containerAddId [/container/add ' in script
assert 'RouterOS /container/add returned item ID:' in script
assert 'returned-id=' in script
assert 'Container registration timeout: name=' in script
assert '/container/print detail' in script
assert '/container/mounts/print detail where list=$mountList' in script
assert 'no resources or /s5m-agent/data were removed' in script
print("PASS: S5M-Agent RouterOS dev installer single-VETH contract")

# WAN is detected from the active IPv4 default route, never from an ether-name convention; physical Ethernet ports must never be auto-enumerated.
assert ':local wanInterface ""' in script
assert 'active=yes' in script
assert 'immediate-gw' in script
assert 'exactly one active IPv4 default route' in script
assert 'WAN auto-detection could not resolve' in script
assert '/interface/ethernet/find' not in script
assert '/interface/bridge/port/add bridge=$lanBridgeName interface=$ethernetName' not in script
assert '/interface/ethernet/find' not in script
print("PASS: S5M-Agent RouterOS dev installer auto-detects WAN and leaves physical ports untouched")
