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
    ':local wanInterface6 ""',
    ':local lanIPv6GlobalId [:rndstr from="0123456789abcdef" length=10]',
    ':local lanIPv6Prefix ("fd" . [:pick $lanIPv6GlobalId 0 2]',
    ':local lanIPv6GatewayComment "S5M-Agent F LAN IPv6 gateway"',
    'Existing S5M LAN ULA gateway has an unexpected address',
    'Recover the chosen ULA from a VETH left behind by an interrupted first install.',
    'WAN is auto-detected from the single active IPv4 default route in the main routing table; ambiguous/missing routes fail before changes.',
    'IPv6 WAN detection requires exactly one active IPv6 default route',
    '/ipv6/route/find where dst-address="::/0" and routing-table="main" and active=yes',
    'S5M-Agent IPv6 WAN auto-detected from active main-table IPv6 default route:',
    '/ip/route/find where dst-address="0.0.0.0/0" and routing-table="main" and active=yes',
    '/ip/route/get $activeDefaultRoute immediate-gw',
    ':resolve "ghcr.io"',
    ':resolve "bind.v2net.cc"',
    'RouterOS DNS preflight could not resolve ghcr.io',
    'RouterOS DNS preflight could not resolve bind.v2net.cc',
    'no S5M resources were changed',
    ':local existingAgentNatId ""',
    '/ip/firewall/nat/find where comment="S5M-Agent F Agent WAN source NAT"',
    '/ip/firewall/nat/add chain=srcnat action=masquerade src-address=($lanAgentIPv4 . "/32") out-interface=$wanInterface comment="S5M-Agent F Agent WAN source NAT"',
    'Existing Agent source NAT does not match the exact Agent/WAN policy',
    'Only Agent-originated traffic is source-NATed',
    'WAN auto-detection requires exactly one active IPv4 default route',
    'S5M-Agent WAN auto-detected from active main-table IPv4 default route:',
    'Physical ports are deliberately left untouched',
    ':local lanVethName "veth-s5m-lan"',
    ':local lanRouterIPv4 "192.168.16.1"',
    ':local lanAgentIPv4 "192.168.16.254"',
    'gateway=$lanRouterIPv4 gateway6=$lanRouterIPv6 comment="S5M-Agent LAN VETH"',
    '/interface/bridge/port/add bridge=$lanBridgeName interface=$lanVethName',
    'interface=$lanVethName root-dir=$rootPath mountlists=$mountList',
    '/container/mounts/add list=$mountList src=$dataPath dst="/data"',
    'src-address=("!" . $lanAgentIPv4 . "/32") dst-address=("!" . $lanSubnet)',
    'src-address=($lanAgentIPv4 . "/32") out-interface=$wanInterface',
    'src-address=("!" . $lanAgentIPv4 . "/32") out-interface=$wanInterface',
    'blackhole routing-table=$pbrTable distance=254',
    '/ipv6/route/add dst-address="::/0" gateway=($lanAgentIPv6 . "@main") routing-table=$pbrTable check-gateway=ping distance=1',
    '/ipv6/route/add dst-address="::/0" blackhole routing-table=$pbrTable distance=254',
    '/ipv6/firewall/mangle/add chain=prerouting in-interface=$lanBridgeName src-address=("!" . $lanAgentIPv6 . "/128") dst-address-list=("!" . $lanIPv6LocalAddressList) dst-address-type=unicast',
    '/ipv6/firewall/nat/add chain=srcnat action=masquerade src-address=($lanAgentIPv6 . "/128") out-interface=$wanInterface6',
    ':if ($agentNat6Position > 0) do={ /ipv6/firewall/nat/move $existingAgentNat6Id destination=0 }',
    ':if ($pbrMangle6Position > 0) do={ /ipv6/firewall/mangle/move $existingPbrMangle6Id destination=0 }',
    ':if ($pbrInvalid6Position > 0) do={ /ipv6/firewall/filter/move $existingPbrInvalidFilter6Id destination=0 }',
    ':if ($pbrAccept6Position != 1) do={ /ipv6/firewall/filter/move $existingPbrAcceptFilter6Id destination=1 }',
    ':if ($agentEgress6Position != 2) do={ /ipv6/firewall/filter/move $existingAgentEgress6Id destination=2 }',
    ':if ($lanBypass6Position != 3) do={ /ipv6/firewall/filter/move $existingLanBypassDrop6Id destination=3 }',
    'dns=$lanAgentIPv6 advertise-dns=yes',
    ':local lanIPv6LocalAddressList "s5m-agent-lan-v6-local"',
    'dst-address-list=("!" . $lanIPv6LocalAddressList)',
    '/ipv6/firewall/address-list/add list=$lanIPv6LocalAddressList address=$lanAdvertisedPrefix comment=$lanIPv6LocalAddressComment',
    'Exclude every currently advertised LAN prefix (ULA and any delegated GUA)',
    'check-gateway=arp distance=1',
    'Agent Web: http://192.168.16.254:80/',
    'S5M-Agent F Agent WAN source NAT IPv6',
    'S5M-Agent F Agent WAN egress IPv6',
    'S5M-Agent F PBR IPv6 LAN ingress',
    'S5M-Agent F PBR IPv6 fail-closed',
    'S5M-Agent F PBR IPv6 Agent handoff',
    'S5M-Agent F PBR IPv6 invalid drop',
    'start-on-boot=yes',
    'did not pass its startup healthcheck within 240 seconds',
)
for item in required:
    assert item in script, f"RouterOS dev installer contract missing: {item}"

# IPv4 Agent identity must use the declared variable in both ULA reuse and
# address-conflict preflight; an undefined RouterOS local breaks those paths.
assert "$lanAgentIPv4Address" not in script
assert ':set lanContainerAddress ($lanAgentIPv4 . "," . $lanAgentIPv6 . "/64")' in script
assert '[/ip/address/find where address=$lanAgentIPv4]' in script

for forbidden in (
    'ghcr.io/tony855/s5m-agent-routeros:stable',
    'br-s5m-agent',
    'veth-s5m-agent',
    'containerInterfaces',
    '172.30.250.',
    '/container/mounts/remove',
    '/container/remove',
    '/container/stop',
    '172.30.250.2',
):
    assert forbidden not in script, f"Legacy or destructive configuration remains: {forbidden}"

assert 'start-on-boot=yes' in script
assert 'Existing Agent WAN egress rule does not match the exact Agent source/interface policy: chain=' in script
assert 'Existing LAN VETH ' in script or 'must match ' in script
assert 'S5M-Agent F Agent WAN egress' in script
assert 'Duplicate S5M-Agent WAN source NAT rules found' in script
assert 'existingAgentNatChain != "srcnat"' in script
assert 'existingAgentNatAction != "masquerade"' in script
assert 'existingAgentNatSrc != $lanAgentIPv4' in script
assert 'existingAgentNatOut != $wanInterface' in script
assert 'agentNatPosition > 0' in script
assert 'S5M-Agent F Agent WAN source NAT' in script
assert 'src-address=($lanAgentIPv4 . "/32")' in script
# Agent-only source NAT must not rewrite LAN client source addresses.
nat_block = script.split('# Only Agent-originated traffic is source-NATed.', 1)[1].split(':if ([:len $existingLanBypassDropId] = 0)', 1)[0]
assert 'src-address=($lanAgentIPv4 . "/32")' in nat_block
assert 'out-interface=$wanInterface' in nat_block
assert 'src-address=$lanSubnet' not in nat_block
assert 'S5M-Agent F LAN anti-bypass' in script
assert '[:tostr [/ip/firewall/filter/get $existingLanBypassDropId src-address]]' in script
assert '[:tostr [/ip/firewall/filter/get $existingLanBypassDropId src-address]]' in script
assert '[:tostr [/ip/firewall/filter/get $existingLanBypassDropId src-address]] != ("!" . $lanAgentIPv4 . "/32")' in script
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
assert ':local agentNatComment "S5M-Agent F Agent WAN source NAT";' in uninstaller
assert 'where comment=$agentNatComment' in uninstaller
assert '/ip/firewall/nat/remove $id' in uninstaller
assert 'S5M Agent WAN source NAT rule remains' in uninstaller
assert 'where comment=$agentEgressComment' in uninstaller
assert 'where comment=$agentEgress6Comment' in uninstaller
assert '/ipv6/firewall/nat/remove $id' in uninstaller
assert '/ipv6/address/remove $id' in uninstaller
assert '/ipv6/nd/remove $id' in uninstaller
assert '/ipv6/firewall/address-list/remove $id' in uninstaller
assert 'lanIPv6LocalAddressComment' in uninstaller
assert '/ipv6/route/remove $id' in uninstaller
assert '/ipv6/firewall/mangle/remove $id' in uninstaller
assert 'remainingPbrRoutes6' in uninstaller
assert 'ownedAgentRoute6Count' in uninstaller
assert ':local containerAddId ""' in script
assert ':set containerAddId [/container/add ' in script
# Keep the RouterOS /container/add arguments identical to the known-good stable path.
container_add_line = next(line for line in script.splitlines() if ':set containerAddId [/container/add ' in line)
assert 'user=' not in container_add_line
assert 'privileged=' not in container_add_line
assert 'remote-image=$image interface=$lanVethName root-dir=$rootPath mountlists=$mountList start-on-boot=yes logging=yes' in container_add_line
assert 'RouterOS /container/add returned item ID:' in script
assert 'returned-id=' in script
assert 'Container registration timeout: name=' in script
assert '/container/print detail' in script
assert '/container/mounts/print detail where list=$mountList' in script
assert 'no resources or /s5m-agent/data were removed' in script
# Container prerequisites and resource creation must be independently diagnosable.
assert '/ip/dns/get servers' in script
assert '/ip/dns/get dynamic-servers' in script
assert 'RouterOS static DNS servers available to the container:' in script
assert 'RouterOS DHCP dynamic DNS servers available to the container:' in script
assert 'neither static nor DHCP-learned DNS servers' in script
assert ':local ghcrDnsAddress ""' in script
assert ':local controllerDnsAddress ""' in script
assert '[:resolve "ghcr.io"]' in script
assert '[:resolve "bind.v2net.cc"]' in script
assert 'RouterOS DNS preflight passed:' in script
assert 'no S5M resources were changed' in script
# Static and DHCP-learned DNS are both accepted; fail closed only when both are empty.
dns_guard = script.split(':local routerDnsServers [/ip/dns/get servers]', 1)[1].split(':set existingLanVethId', 1)[0]
assert '[:len $routerDnsServers] = 0' in dns_guard
assert '[:len $dynamicRouterDnsServers] = 0' in dns_guard
assert '&&' in dns_guard
assert '/ip/dns/set' not in script
assert ':onerror mountAddError in={' in script
assert ':set mountAddId [/container/mounts/add list=$mountList src=$dataPath dst="/data"]' in script
assert 'expected exactly one mount-list row' in script
assert 'S5M-Agent mount registration mismatch' in script
assert ':onerror containerAddError in={' in script
assert 'RouterOS /container/add failed:' in script
assert 'Last /container/mounts/add returned item ID:' in script
assert 'Last /container/mounts/add error:' in script
# DNS is only inspected; the installer must not silently rewrite router-wide DNS.
assert '/ip/dns/set' not in script
# Uninstaller must verify ownership markers globally, not through dangling interface references.
verify_section = uninstaller.split('# 10. Verify every resource managed by this uninstaller.', 1)[1]
assert verify_section.count('where comment=$lanPhysicalPortComment') >= 1
assert verify_section.count('where comment=$lanBridgePortComment') >= 1
assert verify_section.count('where comment=$lanGatewayComment') >= 1
assert 'where interface=$lanBridgeName' not in verify_section
assert 'where comment=$lanDhcpComment' in verify_section
assert '/ip/dhcp-server/remove' not in uninstaller
print("PASS: S5M-Agent RouterOS dev installer single-VETH contract")


# Registration must reuse one verified mount-list row and fail closed on duplicates.
mount_find = script.index(':set existingMountId [/container/mounts/find where list=$mountList]')
mount_add = script.index(':set mountAddId [/container/mounts/add list=$mountList src=$dataPath dst="/data"]')
assert mount_find < mount_add
assert 'mount registration is ambiguous' in script
assert 'S5M-Agent mount registration preflight:' in script
assert 'S5M-Agent mount registration returned item ID:' in script
assert 'S5M-Agent mount registration verification:' in script
assert 'S5M-Agent container registration begin:' in script
assert 'S5M-Agent container registration verification begin:' in script

# The global lock must be acquired once and released on both success and failure.
assert ':set s5mAgentRouterOSInstallLock true' in script
error_handler = script.split('} do={\n    :log error ("S5M-Agent RouterOS installation failed:', 1)[1]
assert ':set s5mAgentRouterOSInstallLock false' in error_handler
success_release = script.split(':if ($installLockOwned) do={', 2)[2]
assert ':set s5mAgentRouterOSInstallLock false' in success_release
assert 'Do not clear it while an installer job is active.' in script

# Empty RouterOS firewall tables cannot use place-before=0 as an insertion anchor.
# Add rules without an anchor, resolve their IDs, then move them into final order.
for line in script.splitlines():
    if any(path in line and '/add ' in line for path in (
        '/ip/firewall/filter', '/ip/firewall/mangle', '/ipv6/firewall/filter', '/ip/firewall/nat'
    )):
        assert 'place-before=' not in line, f"Empty-table-unsafe firewall insertion: {line}"
assert ':set existingLanBypassDrop6Id [/ipv6/firewall/filter/find where comment=$lanBypassComment]' in script
assert ':local lanBypass6Position [:find $lanBypass6Order $existingLanBypassDrop6Id]' in script
assert ':if ($lanBypass6Position != 3) do={ /ipv6/firewall/filter/move $existingLanBypassDrop6Id destination=3 }' in script
assert ':set existingPbrMangleId [/ip/firewall/mangle/find where comment=$pbrMangleComment]' in script
assert ':local pbrManglePosition [:find $pbrMangleOrder $existingPbrMangleId]' in script
assert ':if ($pbrManglePosition > 0) do={ /ip/firewall/mangle/move $existingPbrMangleId destination=0 }' in script
assert ':local pbrInvalidPosition [:find $pbrInvalidOrder $existingPbrInvalidFilterId]' in script
assert ':if ($pbrInvalidPosition > 0) do={ /ip/firewall/filter/move $existingPbrInvalidFilterId destination=0 }' in script
assert ':local pbrAcceptPosition [:find $pbrAcceptOrder $existingPbrAcceptFilterId]' in script
assert ':if ($pbrAcceptPosition != 1) do={ /ip/firewall/filter/move $existingPbrAcceptFilterId destination=1 }' in script
assert ':local agentEgressPosition [:find $agentEgressOrder $existingAgentEgressId]' in script
assert ':if ($agentEgressPosition != 2) do={ /ip/firewall/filter/move $existingAgentEgressId destination=2 }' in script
assert ':if ($agentNatPosition > 0) do={ /ip/firewall/nat/move $existingAgentNatId destination=0 }' in script
assert ':local lanBypassPosition [:find $lanBypassOrder $existingLanBypassDropId]' in script
assert ':if ($lanBypassPosition != 3) do={ /ip/firewall/filter/move $existingLanBypassDropId destination=3 }' in script
# Every move is guarded by a freshly resolved position so an already-correct rule is never moved before itself.
for rule_id in (
    '$existingLanBypassDrop6Id', '$existingPbrMangleId', '$existingPbrMangle6Id', '$existingAgentNat6Id', '$existingPbrInvalidFilter6Id', '$existingPbrAcceptFilter6Id', '$existingAgentEgress6Id',
    '$existingPbrInvalidFilterId', '$existingPbrAcceptFilterId',
    '$existingAgentEgressId', '$existingLanBypassDropId', '$existingAgentNatId',
):
    move_lines = [line.strip() for line in script.splitlines() if '/move ' in line and rule_id in line]
    assert len(move_lines) == 1, f"Expected one guarded move for {rule_id}: {move_lines}"
    move_line = move_lines[0]
    assert move_line.startswith(':if ('), f"Unconditional firewall move for {rule_id}: {move_line}"
# LAN bypass IPv4 is ordered once with the complete filter sequence, not moved early and then again.

# The outer :onerror must enclose mount/container registration, image pull, and health checks.
outer_error_start = script.index(':onerror installError in={')
outer_error_handler = script.index('} do={\n    :log error ("S5M-Agent RouterOS installation failed: " . $installError)')
assert script.index(':set finalStatus "running"') < outer_error_handler
assert outer_error_handler > script.index('Container registration timeout: name=')
assert script.index('Container did not pass its startup healthcheck') < outer_error_handler

# Check RouterOS block delimiters while ignoring comments and quoted string contents.
depth = 0
for line_number, line in enumerate(script.splitlines(), start=1):
    line = line.split("#", 1)[0]
    in_string = False
    escaped = False
    for char in line:
        if in_string:
            if escaped:
                escaped = False
            elif char == "\\":
                escaped = True
            elif char == '"':
                in_string = False
        elif char == '"':
            in_string = True
        elif char == "{":
            depth += 1
        elif char == "}":
            depth -= 1
            assert depth >= 0, f"RouterOS block closes before opening at line {line_number}"
assert depth == 0, f"RouterOS installer has {depth} unclosed block(s)"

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

# RouterOS 7.25.x normalizes the typed gateway property on readback; both
# exact textual forms represent the same Agent next hop resolved via main.
assert '[:tostr [/ip/route/get $existingPbrAgentRouteId gateway]]' in script
assert '($existingAgentGateway != $lanAgentIPv4) && ($existingAgentGateway != ($lanAgentIPv4 . "@main"))' in script
assert 'Existing S5M Agent default route does not match the exact fail-closed FIB design: dst=' in script
assert '[:tostr [/ip/route/get $existingPbrBlackholeRouteId distance]]' in script
# An inactive ARP-checked route is expected before container creation/start;
# liveness is checked only after the Agent passes its startup healthcheck.
assert script.index('Container did not pass its startup healthcheck within 240 seconds') < script.index('Container health can precede RouterOS VETH/ARP route convergence.') < script.index(':set finalStatus "running"')
assert 'where comment=$pbrRouteComment and active=yes' in script
assert 'PBR next-hop did not converge within 120 seconds' in script
assert 'fail-closed blackhole remains enabled' in script

# RouterOS 7.25.x normalizes typed IPv4 /32 mangle source exclusions on readback.
assert '[:tostr [/ip/firewall/mangle/get $existingPbrMangleId src-address]]' in script
assert '($existingMangleSrcAddress != ("!" . $lanAgentIPv4)) && ($existingMangleSrcAddress != ("!" . $lanAgentIPv4 . "/32"))' in script
assert '[:tostr [/ip/firewall/mangle/get $existingPbrMangleId dst-address]]' in script
assert 'Existing S5M PBR mangle rule differs from the required LAN IPv4 unicast handoff: chain=' in script
assert 'existingManglePassthrough != "false"' in script
assert 'existingMangleDisabled = "true"' in script

# RouterOS typed IPv4 /32 Agent WAN egress source may be read back without /32.
assert '[:tostr [/ip/firewall/filter/get $existingAgentEgressId src-address]]' in script
assert 'existingEgressSrcAddress != $lanAgentIPv4' in script
assert 'existingEgressSrcAddress != ($lanAgentIPv4 . "/32")' in script
assert 'Existing Agent WAN egress rule does not match the exact Agent source/interface policy: chain=' in script
assert 'existingEgressOutInterface' in script
assert 'existingEgressDisabled' in script

# Unresolved MAC-less neighbors are tolerated only on the managed bridge.
# A reachable entry is reusable only when its MAC and all ownership links match
# the exact pre-existing S5M container -> VETH -> bridge-port relationship.
assert ':local existingLanArpIds [/ip/arp/find where address=$lanContainerIP]' in script
assert '[/ip/arp/get $existingLanArpId interface]' in script
assert '[/ip/arp/get $existingLanArpId status]' in script
assert '[/ip/arp/get $existingLanArpId mac-address]' in script
assert 'existingLanArpInterface = $lanBridgeName' in script
assert 'existingLanArpStatus = "reachable"' in script
assert '[:len $existingContainerId] = 1' in script
assert '[:len $existingLanVethId] = 1' in script
assert '[:len $existingLanBridgePortId] = 1' in script
assert '[/container/get $existingContainerId interface]' in script
assert '[/interface/veth/get $existingLanVethId container-mac-address]' in script
assert 'arpContainerMac = $existingLanArpMac' in script
assert 'arpVethAddress = $lanContainerAddress' in script
assert 'arpVethGateway = $lanRouterIPv4' in script
assert 'gateway6] != $lanRouterIPv6' in script
assert ':rndstr from="0123456789abcdef" length=10' in script
assert 'existingULAAddress' in script and 'lanSubnetIPv6' in script
assert 'lanAgentIPv6 . "/64"' in script and 'lanRouterIPv6 . "/64"' in script
assert 'arpVethComment = "S5M-Agent LAN VETH"' in script
assert 'arpBridgePortComment = "S5M-Agent LAN bridge port"' in script
assert 'existingLanArpOwnedByAgent true' in script
assert 'arpIsUnresolved' in script
assert 'LAN Agent address has a conflicting ARP entry:' in script


# Container health may precede RouterOS ARP/VETH route convergence.
# Wait for the ARP-checked Agent route to become active; keep blackhole fail-closed.
assert "Container health can precede RouterOS VETH/ARP route convergence." in script
assert ":for attempt from=1 to=60 do={" in script
assert ":delay 2s" in script
assert "agentPbrRouteReady true" in script
assert "PBR convergence check (" in script
assert "did not converge within 120 seconds" in script
assert "/ip/arp/print detail where address=$lanAgentIPv4" in script
assert "fail-closed blackhole remains enabled" in script
assert script.index("Container did not pass its startup healthcheck within 240 seconds") < script.index("Container health can precede RouterOS VETH/ARP route convergence.") < script.index(":set finalStatus \"running\"")


# The live F-scheme NAT repair is intentionally narrower than the installer:
# it must not restart the Agent or mutate any resource other than its one owned NAT rule.
repair = Path("scripts/s5m-agent-routeros-f-wan-nat.rsc").read_text(encoding="utf-8")
for item in (
    ':local containerName "s5m-agent"',
    ':local lanBridgeName "s5m-agent-Lan"',
    ':local lanVethName "veth-s5m-lan"',
    ':local lanAgentIPv4 "192.168.16.254"',
    '/ip/route/find where dst-address="0.0.0.0/0" and routing-table="main" and active=yes',
    'WAN detection requires exactly one active IPv4 default route',
    'S5M-Agent F Agent WAN egress',
    'S5M-Agent F Agent WAN source NAT',
    '/ip/firewall/nat/add chain=srcnat action=masquerade src-address=($lanAgentIPv4 . "/32") out-interface=$wanInterface',
    '/ip/firewall/nat/move $natId destination=0',
    'No container restart/recreation',
    '[/container/find where name=$containerName and running]',
    '[/container/find where name=$containerName and healthy]',
    's5m-agent must already be running or healthy for this live network-only repair',
):
    assert item in repair, f"Live F-scheme NAT repair contract missing: {item}"
for forbidden in (
    '/container/stop',
    '/container/remove',
    '/container/mounts/remove',
    '/ip/firewall/nat/remove',
    '/ip/firewall/filter/remove',
    '/ip/route/add',
    '/ip/route/remove',
    '/ip/dns/set',
    '/interface/veth/remove',
    '/interface/bridge/remove',
    '/ip/address/remove',
):
    assert forbidden not in repair, f"Live NAT repair must not mutate unrelated resources: {forbidden}"
assert 'Duplicate S5M Agent WAN source-NAT rules found' in repair
assert 'Existing S5M Agent WAN source-NAT rule conflicts' in repair
assert 'egressDisabled = "yes"' in repair
assert 'natDisabled = "yes"' in repair


# The separate IPv4-only installer is an explicit opt-in. It must never
# create IPv6 addressing, routing, PBR, firewall, NAT, or RA/RDNSS state.
ipv4_only = Path("scripts/install-s5m-agent-routeros-dev-ipv4.rsc").read_text(encoding="utf-8")
for item in (
    ':local lanContainerAddress ($lanAgentIPv4 . "/24")',
    '/interface/veth/add name=$lanVethName address=$lanContainerAddress gateway=$lanRouterIPv4 comment="S5M-Agent LAN VETH"',
    '/ip/route/add dst-address=0.0.0.0/0 gateway=($lanAgentIPv4 . "@main") routing-table=$pbrTable check-gateway=arp distance=1',
    '/ip/firewall/mangle/add chain=prerouting',
    '/ip/firewall/nat/add chain=srcnat action=masquerade src-address=($lanAgentIPv4 . "/32") out-interface=$wanInterface',
    'Network mode: IPv4-only',
    'Persistent data: ',
    'start-on-boot=yes',
):
    assert item in ipv4_only, f"IPv4-only installer contract missing: {item}"
for forbidden in (
    '/ipv6/',
    'gateway6=',
    'IPv6 WAN detection requires',
    'lanRouterIPv6',
    'lanAgentIPv6',
    'dns=$lanAgentIPv6',
    'dst-address="::/0"',
):
    assert forbidden not in ipv4_only, f"IPv4-only installer must not configure IPv6: {forbidden}"
assert 'IPv6 dual-stack setup is refused' in script
assert 'gateway6=$lanRouterIPv6' in script
assert 'IPv6 WAN detection requires exactly one active IPv6 default route' in script

# Validate RouterOS block delimiters in the dedicated IPv4-only script.
depth = 0
for line_number, line in enumerate(ipv4_only.splitlines(), start=1):
    line = line.split("#", 1)[0]
    in_string = False
    escaped = False
    for char in line:
        if in_string:
            if escaped:
                escaped = False
            elif char == "\\\\":
                escaped = True
            elif char == '"':
                in_string = False
        elif char == '"':
            in_string = True
        elif char == "{":
            depth += 1
        elif char == "}":
            depth -= 1
            assert depth >= 0, f"IPv4-only RouterOS installer block closes before opening at line {line_number}"
assert depth == 0, f"IPv4-only RouterOS installer has {depth} unclosed block(s)"
print("PASS: explicit IPv4-only RouterOS installer contract")
