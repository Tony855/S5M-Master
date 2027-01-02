# S5M-Agent RouterOS F-scheme live WAN source-NAT reconciliation
# Target: RouterOS 7.25.3
#
# Purpose:
#   Repair the missing Agent-only WAN source-NAT rule on an already-running
#   F-scheme installation without stopping/recreating the container or touching
#   /s5m-agent/data, VETH, bridge, routes, DHCP, or unrelated firewall rules.
#
# Scope:
#   The only resource this script may create/move is the exact owned rule:
#   S5M-Agent F Agent WAN source NAT
#
# Run only after reviewing the detected WAN and ownership checks:
#   /import file-name=s5m-agent-routeros-f-wan-nat.rsc

:local containerName "s5m-agent"
:local lanBridgeName "s5m-agent-Lan"
:local lanBridgeComment "S5M-Agent LAN bridge"
:local lanVethName "veth-s5m-lan"
:local lanVethComment "S5M-Agent LAN VETH"
:local lanBridgePortComment "S5M-Agent LAN bridge port"
:local lanAgentIPv4 "192.168.16.254"
:local lanContainerAddress "192.168.16.254/24"
# This live repair owns IPv4 Agent source NAT only. IPv6 NAT66 is installed by
# the dual-stack RouterOS installer and is intentionally not modified here.
:local lanRouterIPv4 "192.168.16.1"
:local agentEgressComment "S5M-Agent F Agent WAN egress"
:local agentNatComment "S5M-Agent F Agent WAN source NAT"
:local wanInterface ""

# Require one unambiguous active IPv4 main-table default route.
:local activeDefaultRoutes [/ip/route/find where dst-address="0.0.0.0/0" and routing-table="main" and active=yes]
:if ([:len $activeDefaultRoutes] != 1) do={
    :error ("WAN detection requires exactly one active IPv4 default route in main; found " . [:len $activeDefaultRoutes] . ". No changes were made.")
}
:local activeDefaultRoute [:pick $activeDefaultRoutes 0]
:local immediateGateway [:tostr [/ip/route/get $activeDefaultRoute immediate-gw]]
:if ($immediateGateway = "") do={
    :error "WAN detection failed: active default route has an empty immediate-gw. No changes were made."
}
:local wanSeparator [:find $immediateGateway "%"]
:if ($wanSeparator != nil) do={
    :set wanInterface [:pick $immediateGateway ($wanSeparator + 1) [:len $immediateGateway]]
} else={
    :set wanInterface $immediateGateway
}
:if (($wanInterface = "") || ([:len [/interface/find where name=$wanInterface]] != 1)) do={
    :error ("WAN detection could not resolve immediate-gw=" . $immediateGateway . " to exactly one interface. No changes were made.")
}

# Prove that this is the existing F-scheme Agent installation.
:local bridgeIds [/interface/bridge/find where name=$lanBridgeName]
:if ([:len $bridgeIds] != 1) do={ :error "Expected exactly one S5M LAN bridge; no changes were made." }
:local bridgeId [:pick $bridgeIds 0]
:if ([/interface/bridge/get $bridgeId comment] != $lanBridgeComment) do={
    :error "s5m-agent-Lan is not marked as S5M-owned; no changes were made."
}
:local vethIds [/interface/veth/find where name=$lanVethName]
:if ([:len $vethIds] != 1) do={ :error "Expected exactly one S5M LAN VETH; no changes were made." }
:local vethId [:pick $vethIds 0]
:if (([/interface/veth/get $vethId comment] != $lanVethComment) || ([/interface/veth/get $vethId address] != $lanContainerAddress) || ([/interface/veth/get $vethId gateway] != $lanRouterIPv4)) do={
    :error "S5M LAN VETH ownership/address/gateway mismatch; no changes were made."
}
:local bridgePortIds [/interface/bridge/port/find where bridge=$lanBridgeName and interface=$lanVethName]
:if ([:len $bridgePortIds] != 1) do={ :error "S5M LAN VETH is not attached exactly once to s5m-agent-Lan; no changes were made." }
:if ([/interface/bridge/port/get [:pick $bridgePortIds 0] comment] != $lanBridgePortComment) do={
    :error "S5M LAN bridge port is not marked as S5M-owned; no changes were made."
}
:local containerIds [/container/find where name=$containerName]
:if ([:len $containerIds] != 1) do={ :error "Expected exactly one s5m-agent container; no changes were made." }
:if ([/container/get [:pick $containerIds 0] interface] != $lanVethName) do={
    :error "s5m-agent is not attached to veth-s5m-lan; no changes were made."
}
:local runningContainerIds [/container/find where name=$containerName and running]
:local healthyContainerIds [/container/find where name=$containerName and healthy]
:if (([:len $runningContainerIds] != 1) && ([:len $healthyContainerIds] != 1)) do={
    :error "s5m-agent must already be running or healthy for this live network-only repair; no changes were made."
}

# Require the already-owned Agent WAN forward permission. Do not rewrite filter rules.
:local egressIds [/ip/firewall/filter/find where comment=$agentEgressComment]
:if ([:len $egressIds] != 1) do={
    :error "Expected exactly one S5M Agent WAN egress filter rule; no NAT changes were made."
}
:local egressId [:pick $egressIds 0]
:local egressSrc [:tostr [/ip/firewall/filter/get $egressId src-address]]
:local egressDisabled [:tostr [/ip/firewall/filter/get $egressId disabled]]
:if (([/ip/firewall/filter/get $egressId chain] != "forward") || ([/ip/firewall/filter/get $egressId action] != "accept") || (($egressSrc != $lanAgentIPv4) && ($egressSrc != ($lanAgentIPv4 . "/32"))) || ([/ip/firewall/filter/get $egressId out-interface] != $wanInterface) || (($egressDisabled = "yes") || ($egressDisabled = "true"))) do={
    :error "Existing S5M Agent WAN egress filter rule does not match the detected WAN and Agent source; no NAT changes were made."
}

# Reuse only one exact S5M-owned NAT rule. Refuse duplicates or conflicting fields.
:local natIds [/ip/firewall/nat/find where comment=$agentNatComment]
:if ([:len $natIds] > 1) do={ :error "Duplicate S5M Agent WAN source-NAT rules found; no changes were made." }
:local natId ""
:if ([:len $natIds] = 1) do={
    :set natId [:pick $natIds 0]
    :local natSrc [:tostr [/ip/firewall/nat/get $natId src-address]]
    :local natDisabled [:tostr [/ip/firewall/nat/get $natId disabled]]
    :if (([/ip/firewall/nat/get $natId chain] != "srcnat") || ([/ip/firewall/nat/get $natId action] != "masquerade") || (($natSrc != $lanAgentIPv4) && ($natSrc != ($lanAgentIPv4 . "/32"))) || ([/ip/firewall/nat/get $natId out-interface] != $wanInterface) || (($natDisabled = "yes") || ($natDisabled = "true"))) do={
        :error "Existing S5M Agent WAN source-NAT rule conflicts with the required Agent-only policy; no changes were made."
    }
} else={
    /ip/firewall/nat/add chain=srcnat action=masquerade src-address=($lanAgentIPv4 . "/32") out-interface=$wanInterface comment=$agentNatComment
    :set natIds [/ip/firewall/nat/find where comment=$agentNatComment]
    :if ([:len $natIds] != 1) do={ :error "Could not verify exactly one newly created S5M Agent source-NAT rule." }
    :set natId [:pick $natIds 0]
}

# Put only this verified Agent-specific rule before broader srcnat rules.
:local natOrder [/ip/firewall/nat/find]
:local natPosition [:find $natOrder $natId]
:if ([:typeof $natPosition] = "nil") do={ :error "Could not resolve S5M Agent source-NAT rule position." }
:if ($natPosition > 0) do={
    /ip/firewall/nat/move $natId destination=0
}

:put "SUCCESS: S5M-Agent WAN source NAT is verified and ordered first."
:put ("Agent source: " . $lanAgentIPv4 . "/32")
:put ("Detected WAN: " . $wanInterface . " (immediate-gw=" . $immediateGateway . ")")
:put "No container restart/recreation, VETH/bridge/route/DHCP changes, or persistent-data changes were performed."
