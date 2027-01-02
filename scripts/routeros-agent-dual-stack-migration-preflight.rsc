# S5M-Agent RouterOS F-scheme IPv4 -> Dual-stack migration preflight
# Target: RouterOS 7.25.3 x86_64, existing S5M-Agent F single-VETH deployment.
#
# READ-ONLY ONLY. This script does not stop/start/recreate the container, alter
# VETH/bridge/address/routes/firewall/DHCP/ND, or touch /s5m-agent/data.
# It establishes whether a later, separately reviewed migration can proceed.
#
# Run in RouterOS Terminal with read permissions for the inspected subsystems.
# Do not use this as an installer or migration/apply script.

:local expectedVersion "7.25.3"
:local containerName "s5m-agent"
:local bridgeName "s5m-agent-Lan"
:local vethName "veth-s5m-lan"
:local bridgeComment "S5M-Agent LAN bridge"
:local vethComment "S5M-Agent LAN VETH"
:local bridgePortComment "S5M-Agent LAN bridge port"
:local routerIPv4 "192.168.16.1/24"
:local agentIPv4 "192.168.16.254"
:local routerIPv4Gateway "192.168.16.1"
:local mountList "s5m-agent-data"
:local pbrTable "s5m-agent-lan"

:put "=== S5M-Agent Dual-stack migration preflight (READ ONLY) ==="
:put ("RouterOS version: " . [/system/resource/get version])
:put ("Architecture: " . [/system/resource/get architecture-name])
:if ([/system/resource/get version] != $expectedVersion) do={
    :error ("Unsupported RouterOS version for this migration preflight: expected " . $expectedVersion)
}
:if (([/system/resource/get architecture-name] != "x86_64") && ([/system/resource/get architecture-name] != "amd64")) do={
    :error "This migration preflight currently targets x86_64 only."
}
:if ([/system/device-mode/get container] != true) do={
    :error "RouterOS Container device-mode is not enabled."
}

# The migration must never race a running Agent. Operator must stop it manually
# in a separately approved maintenance window; this script never does so.
:local containerIds [/container/find where name=$containerName]
:if ([:len $containerIds] != 1) do={
    :error ("Expected exactly one existing S5M-Agent container; found " . [:len $containerIds])
}
:local containerId [:pick $containerIds 0]
:if ([/container/print count-only where name=$containerName and running] > 0) do={
    :error "Agent is running. Preflight is read-only; schedule maintenance and stop it manually before rerunning."
}
:if ([/container/print count-only where name=$containerName and starting] > 0) do={
    :error "Agent is starting; retry only after lifecycle state is stable."
}
:if ([/container/print count-only where name=$containerName and starting-with-healthcheck] > 0) do={
    :error "Agent startup healthcheck is in progress; retry after lifecycle state is stable."
}
:if ([/container/print count-only where name=$containerName and extracting] > 0) do={
    :error "Agent image extraction is in progress; migration is refused."
}
:if ([/container/print count-only where name=$containerName and unhealthy] > 0) do={
    :error "Agent is unhealthy; resolve its health state before considering migration."
}
:if ([/container/print count-only where name=$containerName and stopped] != 1) do={
    :error "Agent must be in the explicit stopped state before a later migration; this preflight will not stop it."
}
:local containerInterface [:tostr [/container/get $containerId interface]]
:local containerMountLists [:tostr [/container/get $containerId mountlists]]
:local containerRoot [:tostr [/container/get $containerId root-dir]]
:put ("Container ID: " . [:tostr $containerId])
:put ("Container interface: " . $containerInterface)
:put ("Container mountlists: " . $containerMountLists)
:put ("Container root-dir (must be preserved): " . $containerRoot)
:if (($containerInterface != $vethName) || ($containerMountLists != $mountList) || ($containerRoot = "")) do={
    :error "Container interface/mount/root-dir does not match the known S5M F deployment; no changes made."
}
:if ([:len [/container/mounts/find where list=$mountList]] != 1) do={
    :error "Expected exactly one existing S5M data mount-list row; refusing ambiguous migration."
}
:local mountIds [/container/mounts/find where list=$mountList]
:local mountId [:pick $mountIds 0]
:local mountSource [:tostr [/container/mounts/get $mountId src]]
:local mountDestination [:tostr [/container/mounts/get $mountId dst]]
:put ("Persistent mount: " . $mountSource . " -> " . $mountDestination)
:if ($mountDestination != "/data") do={
    :error "Existing persistent mount destination is not /data; do not migrate automatically."
}

# Verify the bridge/VETH/bridge-port ownership chain without changing it.
:local bridgeIds [/interface/bridge/find where name=$bridgeName]
:local vethIds [/interface/veth/find where name=$vethName]
:local portIds [/interface/bridge/port/find where bridge=$bridgeName and interface=$vethName]
:if (([:len $bridgeIds] != 1) || ([:len $vethIds] != 1) || ([:len $portIds] != 1)) do={
    :error ("Expected one owned bridge, VETH and bridge-port; counts=" . [:len $bridgeIds] . "/" . [:len $vethIds] . "/" . [:len $portIds])
}
:local bridgeId [:pick $bridgeIds 0]
:local vethId [:pick $vethIds 0]
:local portId [:pick $portIds 0]
:local bridgeOwner [:tostr [/interface/bridge/get $bridgeId comment]]
:local vethOwner [:tostr [/interface/veth/get $vethId comment]]
:local portOwner [:tostr [/interface/bridge/port/get $portId comment]]
:local vethAddress [:tostr [/interface/veth/get $vethId address]]
:local vethGateway [:tostr [/interface/veth/get $vethId gateway]]
:local vethGateway6 [:tostr [/interface/veth/get $vethId gateway6]]
:put ("Bridge ownership: " . $bridgeOwner)
:put ("VETH ownership: " . $vethOwner)
:put ("Bridge-port ownership: " . $portOwner)
:put ("VETH address: " . $vethAddress)
:put ("VETH gateway: " . $vethGateway)
:put ("VETH gateway6: " . $vethGateway6)
:if (($bridgeOwner != $bridgeComment) || ($vethOwner != $vethComment) || ($portOwner != $bridgePortComment)) do={
    :error "Bridge/VETH/port ownership comments do not all match S5M; refusing migration."
}
:if (($vethGateway != $routerIPv4Gateway) || ($vethAddress != ($agentIPv4 . "/24"))) do={
    :error ("Existing VETH is not the expected IPv4-only baseline. Expected address=" . $agentIPv4 . "/24 gateway=" . $routerIPv4Gateway)
}
:if ($vethGateway6 != "") do={
    :error "VETH already has gateway6 configured; this is not the expected IPv4-only migration baseline."
}

# RouterOS LAN gateway address must be owned by the S5M bridge.
:local lanGatewayIds [/ip/address/find where interface=$bridgeName and address=$routerIPv4]
:if ([:len $lanGatewayIds] != 1) do={
    :error ("Expected exactly one RouterOS IPv4 LAN gateway " . $routerIPv4 . " on " . $bridgeName)
}
:if ([:len [/ip/address/find where address=$routerIPv4 and interface!=$bridgeName]] > 0) do={
    :error "The expected LAN gateway address also exists on another interface."
}
:if ([:len [/ipv6/address/find where comment="S5M-Agent F LAN IPv6 gateway"]] > 0) do={
    :error "An S5M IPv6 gateway marker already exists; this is not a clean IPv4-only baseline."
}

# Detect WAN exactly as the installer does. IPv6 WAN must be independently
# present and unambiguous; no interface-name guessing is allowed.
:local activeV4 [/ip/route/find where dst-address="0.0.0.0/0" and routing-table="main" and active=yes]
:if ([:len $activeV4] != 1) do={
    :error ("Expected one active IPv4 main-table default route; found " . [:len $activeV4])
}
:local gw4 [:tostr [/ip/route/get [:pick $activeV4 0] immediate-gw]]
:local sep4 [:find $gw4 "%"]
:local wan4 $gw4
:if ([:typeof $sep4] = "num") do={ :set wan4 [:pick $gw4 ($sep4 + 1) [:len $gw4]] }
:if (($gw4 = "") || ([:len [/interface/find where name=$wan4]] != 1)) do={
    :error ("Cannot resolve unique IPv4 WAN interface from immediate-gw=" . $gw4)
}
:local activeV6 [/ipv6/route/find where dst-address="::/0" and routing-table="main" and active=yes]
:if ([:len $activeV6] != 1) do={
    :error ("Expected one active IPv6 main-table default route; found " . [:len $activeV6] . ". Dual-stack migration must not proceed without verified IPv6 WAN.")
}
:local gw6 [:tostr [/ipv6/route/get [:pick $activeV6 0] immediate-gw]]
:local sep6 [:find $gw6 "%"]
:local wan6 $gw6
:if ([:typeof $sep6] = "num") do={ :set wan6 [:pick $gw6 ($sep6 + 1) [:len $gw6]] }
:if (($gw6 = "") || ([:len [/interface/find where name=$wan6]] != 1)) do={
    :error ("Cannot resolve unique IPv6 WAN interface from immediate-gw=" . $gw6)
}
:put ("IPv4 WAN: " . $wan4 . " (immediate-gw=" . $gw4 . ")")
:put ("IPv6 WAN: " . $wan6 . " (immediate-gw=" . $gw6 . ")")

# Confirm the IPv4 PBR baseline is complete before considering an IPv6 overlay.
:local tableIds [/routing/table/find where name=$pbrTable]
:local route4Ids [/ip/route/find where comment="S5M-Agent F PBR IPv4 Agent default"]
:local blackhole4Ids [/ip/route/find where comment="S5M-Agent F PBR IPv4 fail-closed"]
:local mangle4Ids [/ip/firewall/mangle/find where comment="S5M-Agent F PBR IPv4 LAN ingress"]
:local invalid4Ids [/ip/firewall/filter/find where comment="S5M-Agent F PBR IPv4 invalid drop"]
:local accept4Ids [/ip/firewall/filter/find where comment="S5M-Agent F PBR IPv4 Agent handoff"]
:local bypass4Ids [/ip/firewall/filter/find where comment="S5M-Agent F LAN anti-bypass"]
:local egress4Ids [/ip/firewall/filter/find where comment="S5M-Agent F Agent WAN egress"]
:local nat4Ids [/ip/firewall/nat/find where comment="S5M-Agent F Agent WAN source NAT"]
:put ("IPv4 PBR ownership counts: table=" . [:len $tableIds] . "; agent-route=" . [:len $route4Ids] . "; blackhole=" . [:len $blackhole4Ids] . "; mangle=" . [:len $mangle4Ids] . "; invalid=" . [:len $invalid4Ids] . "; handoff=" . [:len $accept4Ids] . "; bypass=" . [:len $bypass4Ids] . "; egress=" . [:len $egress4Ids] . "; NAT=" . [:len $nat4Ids])
:if (([:len $tableIds] != 1) || ([:len $route4Ids] != 1) || ([:len $blackhole4Ids] != 1) || ([:len $mangle4Ids] != 1) || ([:len $invalid4Ids] != 1) || ([:len $accept4Ids] != 1) || ([:len $bypass4Ids] != 1) || ([:len $egress4Ids] != 1) || ([:len $nat4Ids] != 1)) do={
    :error "IPv4 F-scheme baseline is incomplete or ambiguous; migration is refused."
}
:if ([:len [/ipv6/firewall/mangle/find where comment="S5M-Agent F PBR IPv6 LAN ingress"]] > 0) do={
    :error "IPv6 PBR marker already exists; this is not a clean IPv4-only baseline."
}
:if ([:len [/ipv6/firewall/filter/find where comment="S5M-Agent F PBR IPv6 invalid drop"]] > 0) do={
    :error "IPv6 PBR filter marker already exists; inspect partial prior migration."
}

:put "=== PREFLIGHT PASSED (READ ONLY) ==="
:put ("Preserve container ID=" . [:tostr $containerId] . "; root-dir=" . $containerRoot . "; mount=" . $mountSource . " -> /data")
:put ("Preserve VETH=" . $vethName . "; bridge=" . $bridgeName . "; physical bridge ports are not inspected or modified.")
:put ("WAN selection: IPv4=" . $wan4 . "; IPv6=" . $wan6)
:put "No ULA was allocated and no configuration was changed."
:put "This is not an apply script. A separately reviewed migration script must add the ULA/VETH gateway6, ND/RDNSS, local-prefix exclusions, IPv6 PBR, anti-bypass, Agent egress/NAT, and validate them before service restart."
