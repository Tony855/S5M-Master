# S5M-Agent RouterOS stable installer
# Target: MikroTik RouterOS 7.25.3, Container package enabled
# Image: ghcr.io/tony855/s5m-agent-routeros:<imageVersion>
# Default imageVersion is stable. Set it to dev to test the separately published dev image,
# or to an already-published numeric X.Y.Z tag for a pinned release install.
# The dev tag is advanced only by the dev-image workflow; stable is advanced only by the main release workflow.
#
# Network topology: management bridge/VETH + dedicated LAN VETH on installer-created s5m-agent-Lan.
# LAN Ethernet ports except wanInterface (default ether1) are attached to that bridge.
# Container interface is a RouterOS multi-interface list; management remains the default route.
# Persistent Agent data: auto-detect flash/ when present; otherwise use the device root storage.
# RouterOS devices with a flash disk require persistent files to be placed under flash/.
# On devices without a flash disk entry, the root file store is used.
#
# Run in RouterOS Terminal with full policy permissions.
# Before running:
# - Enable Container in /system/device-mode and complete physical confirmation.
# - Install the matching RouterOS container package and reboot if required.
# - storage="auto" selects the built-in flash disk when present, otherwise the built-in root file store.
# - No USB/disk1 is used. Set storage to a specific built-in disk/directory only if needed.
# - Review the variables below before running; the defaults reserve 172.30.250.0/24 for this container.
# - Ensure 172.30.250.0/24 is unused.
# - Ensure the GHCR package is public, or configure registry credentials manually.
#
# The installer reuses only exact, ownership-marked S5M-Agent resources left by
# an interrupted run; mismatched or unowned resources are never modified.
# Supported RouterOS architecture-name values: x86_64 (AMD64) and arm64.
# 32-bit x86 and arm are unsupported by the published image and are rejected.

# ===== User-adjustable installation variables =====
# Set requiredVersion to "" to skip exact RouterOS version pinning.
:local requiredVersion "7.25.3"
:local imageVersion "stable"
:local image "ghcr.io/tony855/s5m-agent-routeros:stable"
:if (($imageVersion != "stable") && ($imageVersion != "dev")) do={
    :local firstDot [:find $imageVersion "."]
    :if (([:typeof $firstDot] != "num") || ($firstDot = 0) || ($firstDot = ([:len $imageVersion] - 1))) do={
        :error "Invalid imageVersion. Use stable, dev, or a published numeric X.Y.Z tag."
    }
    :local secondDot [:find $imageVersion "." ($firstDot + 1)]
    :if (([:typeof $secondDot] != "num") || ($secondDot = ($firstDot + 1)) || ($secondDot = ([:len $imageVersion] - 1))) do={
        :error "Invalid imageVersion. Use stable, dev, or a published numeric X.Y.Z tag."
    }
    :local thirdDot [:find $imageVersion "." ($secondDot + 1)]
    :if ([:typeof $thirdDot] = "num") do={
        :error "Invalid imageVersion. Use stable, dev, or a published numeric X.Y.Z tag."
    }
    :for i from=0 to=([:len $imageVersion] - 1) do={
        :local ch [:pick $imageVersion $i ($i + 1)]
        :local allowedChar [:find "0123456789." $ch]
        :if ([:typeof $allowedChar] != "num") do={
            :error "Invalid imageVersion. Use stable, dev, or a published numeric X.Y.Z tag."
        }
    }
    :set image ("ghcr.io/tony855/s5m-agent-routeros:" . $imageVersion)
}
# "auto" = use flash/ disk when present; otherwise use the built-in root file store.
# Never auto-select usb1, disk1, or any other removable disk.
:local storage "auto"
:local containerName "s5m-agent"
:local bridgeName "br-s5m-agent"
:local vethName "veth-s5m-agent"
:local lanBridgeName "s5m-agent-Lan"
:local lanBridgeComment "S5M-Agent LAN bridge"
:local lanPhysicalPortComment "S5M-Agent LAN physical port"
:local lanVethName "veth-s5m-lan"
:local wanInterface "ether1"
:local lanSubnet "192.168.16.0/24"
:local lanRouterIPv4 "192.168.16.1"
:local lanAgentIPv4 "192.168.16.254"
# RouterOS is the LAN default gateway; Agent provides LAN DNS and transparent proxy ingress.
:local lanRouterAddress ($lanRouterIPv4 . "/24")
:local lanContainerAddress ($lanAgentIPv4 . "/24")
:local lanBypassComment "S5M-Agent F LAN anti-bypass"
:local pbrTable "s5m-agent-lan"
:local pbrRouteComment "S5M-Agent F PBR IPv4 Agent default"
:local pbrBlackholeComment "S5M-Agent F PBR IPv4 fail-closed"
:local pbrMangleComment "S5M-Agent F PBR IPv4 LAN ingress"
:local pbrInvalidFilterComment "S5M-Agent F PBR IPv4 invalid drop"
:local pbrAcceptFilterComment "S5M-Agent F PBR IPv4 Agent handoff"
:local containerInterfaces ($vethName . "," . $lanVethName)
# Must not overlap existing LAN, VPN, or container networks.
:local subnet "172.30.250.0/24"
:local gateway "172.30.250.1"
:local containerAddress "172.30.250.2/24"
:local natComment "s5m-agent-routeros-nat"
:local mountList "s5m-agent-data"
:local tmpPath "tmp"
:local rootSuffix [:rndstr from="abcdefghijklmnopqrstuvwxyz0123456789" length=8]
:local rootPath ("containers/s5m-agent-" . $rootSuffix)
:local dataPath "s5m-agent/data"
:local storageProbeName ("s5m-agent-write-probe-" . $rootSuffix)
:local storageProbeId ""
:local finalStatus ""
:local existingContainerId ""
:local existingBridgeId ""
:local existingBridgeAddressId ""
:local existingVethId ""
:local existingLanBridgeId ""
:local existingLanVethId ""
:local existingBridgePortId ""
:local existingLanBridgePortId ""
:local existingLanBridgePortAnyId ""
:local existingLanBypassDropId ""
:local existingLanBypassDrop6Id ""
:local existingLanDhcpNetworkId ""
:local existingLanRouterAddressId ""
:local existingLanDhcpServerId ""
:local existingPbrTableId ""
:local existingPbrAgentRouteId ""
:local existingPbrBlackholeRouteId ""
:local existingPbrMangleId ""
:local existingPbrInvalidFilterId ""
:local existingPbrAcceptFilterId ""
:local existingNatId ""
:local existingMountId ""
# ===============================================

:local currentVersion [/system/resource/get version]
:local architecture [/system/resource/get architecture-name]

:if (($requiredVersion != "") && ($currentVersion != $requiredVersion)) do={
    :error ("RouterOS version mismatch: required " . $requiredVersion . ", current " . $currentVersion)
}

:if (($architecture != "x86_64") && ($architecture != "amd64") && ($architecture != "arm64")) do={
    :error ("Unsupported architecture: " . $architecture . ". S5M-Agent stable supports x86/AMD64 and arm64; 32-bit arm is not supported.")
}

:if ([:len [/system/package/find where name="container" and disabled=no]] = 0) do={
    :error "Container package is missing or disabled. Install the matching package and reboot."
}
:if ([/system/device-mode/get container] != true) do={
    :error "RouterOS Container device-mode is not enabled. Enable it and complete the required physical confirmation first."
}

:set existingContainerId [/container/find where name=$containerName]
:if ([:len $existingContainerId] > 0) do={
    :local existingImage [:tostr [/container/get $existingContainerId remote-image]]
    :local existingInterface [:tostr [/container/get $existingContainerId interface]]
    :local existingMountLists [:tostr [/container/get $existingContainerId mountlists]]
    :local existingUser [:tostr [/container/get $existingContainerId user]]
    :local existingPrivileged [:tostr [/container/get $existingContainerId privileged]]
    :if (($existingImage != $image) || (($existingInterface != $vethName) && ($existingInterface != $containerInterfaces)) || ($existingMountLists != $mountList) || (($existingUser != "") && ($existingUser != "0:0")) || (($existingPrivileged != "false") && ($existingPrivileged != "no"))) do={
        :error ("Existing container configuration mismatch. image=" . $existingImage . "; interface=" . $existingInterface . "; mountlists=" . $existingMountLists . "; user=" . $existingUser . "; privileged=" . $existingPrivileged . ". Expected image=" . $image . "; interface=" . $containerInterfaces . " (legacy management-only " . $vethName . " may be upgraded); mountlists=" . $mountList . "; user empty/default-root or 0:0; privileged=no/false. No resources were modified.")
    }
    :if ($existingInterface = $vethName) do={
        :local existingStoppedCount [/container/print count-only where name=$containerName and stopped]
        :if ($existingStoppedCount = 0) do={
            :error "Existing S5M-Agent container is not stopped. Stop it manually, then rerun this installer to add the LAN VETH; no resources were modified."
        }
    }
    :log info ("Existing S5M-Agent container passed normalized configuration checks: " . $containerName)
}
# Reuse only exact, ownership-marked S5M-Agent resources from an interrupted run.
:set existingBridgeId [/interface/bridge/find where name=$bridgeName]
:if ([:len $existingBridgeId] > 0) do={
    :if (([/interface/bridge/get $existingBridgeId comment] != "S5M-Agent RouterOS bridge") || ([/interface/bridge/get $existingBridgeId protocol-mode] != "none")) do={
        :error ("Existing bridge " . $bridgeName . " is not an exact S5M-Agent match; refusing to modify it.")
    }
}
:set existingVethId [/interface/veth/find where name=$vethName]
:if ([:len $existingVethId] > 0) do={
    :if (([/interface/veth/get $existingVethId comment] != "S5M-Agent container VETH") || ([/interface/veth/get $existingVethId address] != $containerAddress) || ([/interface/veth/get $existingVethId gateway] != $gateway)) do={
        :error ("Existing VETH " . $vethName . " does not exactly match the requested Agent network; refusing to modify it.")
    }
}
# Reuse only an installer-owned LAN bridge. A fresh installation creates it below.
:set existingLanBridgeId [/interface/bridge/find where name=$lanBridgeName]
:if ([:len $existingLanBridgeId] > 1) do={ :error "Multiple S5M-Agent LAN bridges found; refusing ambiguous reuse." }
:if ([:len $existingLanBridgeId] = 1) do={
    :if ([/interface/bridge/get $existingLanBridgeId comment] != $lanBridgeComment) do={
        :error ("LAN bridge " . $lanBridgeName . " already exists but is not owned by this installer; refusing to modify it.")
    }
}
# Preflight every non-WAN Ethernet port before creating or changing resources.
:foreach ethernetId in=[/interface/ethernet/find where name!=$wanInterface] do={
    :local ethernetName [:tostr [/interface/ethernet/get $ethernetId name]]
    :local existingPhysicalPort [/interface/bridge/port/find where interface=$ethernetName]
    :if ([:len $existingPhysicalPort] > 0) do={
        :if (([/interface/bridge/port/get $existingPhysicalPort bridge] != $lanBridgeName) || ([/interface/bridge/port/get $existingPhysicalPort comment] != $lanPhysicalPortComment)) do={
            :error ("LAN Ethernet interface " . $ethernetName . " is already assigned to another or unowned bridge port; refusing to change it.")
        }
    }
}
:set existingLanVethId [/interface/veth/find where name=$lanVethName]
:if ([:len $existingLanVethId] > 0) do={
    :if (([/interface/veth/get $existingLanVethId comment] != "S5M-Agent LAN VETH") || ([/interface/veth/get $existingLanVethId address] != $lanContainerAddress) || ([:tostr [/interface/veth/get $existingLanVethId gateway]] != "")) do={
        :error ("Existing LAN VETH " . $lanVethName . " does not exactly match " . $lanContainerAddress . " without a gateway; refusing to modify it.")
    }
}
:set existingLanBridgePortId [/interface/bridge/port/find where bridge=$lanBridgeName and interface=$lanVethName]
:set existingLanBridgePortAnyId [/interface/bridge/port/find where interface=$lanVethName]
:if (([:len $existingLanBridgePortAnyId] > 0) && ([:len $existingLanBridgePortId] = 0)) do={
    :error ("LAN VETH " . $lanVethName . " is already attached to a different bridge; refusing to move it.")
}
:if ([:len $existingLanBridgePortId] > 0) do={
    :if ([/interface/bridge/port/get $existingLanBridgePortId comment] != "S5M-Agent LAN bridge port") do={
        :error "Existing Agent LAN bridge port is not ownership-marked; refusing to reuse it."
    }
}
:if ([:len [/interface/find where name=$wanInterface]] = 0) do={
    :error ("Required WAN interface " . $wanInterface . " does not exist; refusing to install anti-bypass policy.")
}
:set existingLanBypassDropId [/ip/firewall/filter/find where comment=$lanBypassComment]
:if ([:len $existingLanBypassDropId] > 1) do={
    :error "Multiple IPv4 LAN anti-bypass rules use the S5M-Agent comment; refusing ambiguous reuse."
}
:if ([:len $existingLanBypassDropId] = 1) do={
    :if (([/ip/firewall/filter/get $existingLanBypassDropId chain] != "forward") || ([/ip/firewall/filter/get $existingLanBypassDropId action] != "drop") || ([/ip/firewall/filter/get $existingLanBypassDropId in-interface] != $lanBridgeName) || ([/ip/firewall/filter/get $existingLanBypassDropId out-interface] != $wanInterface) || (([:tostr [/ip/firewall/filter/get $existingLanBypassDropId disabled]] != "false") && ([:tostr [/ip/firewall/filter/get $existingLanBypassDropId disabled]] != "no"))) do={
        :error "Existing IPv4 LAN anti-bypass rule does not match the required S5M-Agent policy."
    }
}
:set existingLanBypassDrop6Id [/ipv6/firewall/filter/find where comment=$lanBypassComment]
:if ([:len $existingLanBypassDrop6Id] > 1) do={
    :error "Multiple IPv6 LAN anti-bypass rules use the S5M-Agent comment; refusing ambiguous reuse."
}
:if ([:len $existingLanBypassDrop6Id] = 1) do={
    :if (([/ipv6/firewall/filter/get $existingLanBypassDrop6Id chain] != "forward") || ([/ipv6/firewall/filter/get $existingLanBypassDrop6Id action] != "drop") || ([/ipv6/firewall/filter/get $existingLanBypassDrop6Id in-interface] != $lanBridgeName) || ([/ipv6/firewall/filter/get $existingLanBypassDrop6Id out-interface] != $wanInterface) || (([:tostr [/ipv6/firewall/filter/get $existingLanBypassDrop6Id disabled]] != "false") && ([:tostr [/ipv6/firewall/filter/get $existingLanBypassDrop6Id disabled]] != "no"))) do={
        :error "Existing IPv6 LAN anti-bypass rule does not match the required S5M-Agent policy."
    }
}
:set existingLanRouterAddressId [/ip/address/find where interface=$lanBridgeName and address=$lanRouterAddress]
:local existingLanRouterAddressAnyId [/ip/address/find where address=$lanRouterAddress]
:if (([:len $existingLanRouterAddressAnyId] > 0) && ([:len $existingLanRouterAddressId] = 0)) do={
    :error ("RouterOS LAN gateway address " . $lanRouterAddress . " already exists outside " . $lanBridgeName . "; refusing to move or duplicate it.")
}
:if ([:len $existingLanRouterAddressId] > 1) do={
    :error "Multiple RouterOS LAN gateway addresses match the S5M address; refusing ambiguous reuse."
}
:if ([:len $existingLanRouterAddressId] = 1) do={
    :if ([/ip/address/get $existingLanRouterAddressId comment] != "S5M-Agent F LAN gateway") do={
        :error "Existing RouterOS LAN gateway address is not S5M-owned; refusing to claim or remove an administrator-owned address."
    }
}
:set existingLanDhcpNetworkId [/ip/dhcp-server/network/find where address=$lanSubnet]
:if ([:len $existingLanDhcpNetworkId] > 1) do={
    :error ("Multiple DHCP network entries match " . $lanSubnet . "; refusing ambiguous reuse.")
}
# Never overwrite an existing administrator-owned DHCP network entry.
# Reuse it only when it already advertises the exact S5M topology.
:if ([:len $existingLanDhcpNetworkId] = 1) do={
    :if (([/ip/dhcp-server/network/get $existingLanDhcpNetworkId gateway] != $lanRouterIPv4) || ([:tostr [/ip/dhcp-server/network/get $existingLanDhcpNetworkId dns-server]] != $lanAgentIPv4)) do={
        :error ("Existing DHCP network " . $lanSubnet . " has administrator-defined gateway/DNS. Set gateway=" . $lanRouterIPv4 . " and dns-server=" . $lanAgentIPv4 . " manually, then rerun; installer will not overwrite it.")
    }
}
:set existingLanDhcpServerId [/ip/dhcp-server/find where interface=$lanBridgeName and disabled=no]

# Reserve one RouterOS v7 FIB table. An existing table is accepted only when
# both exact S5M-owned routes prove that it belongs to this installer.
:set existingPbrTableId [/routing/table/find where name=$pbrTable]
:set existingPbrAgentRouteId [/ip/route/find where comment=$pbrRouteComment]
:set existingPbrBlackholeRouteId [/ip/route/find where comment=$pbrBlackholeComment]
:if ([:len $existingPbrTableId] > 1) do={ :error "Multiple S5M PBR routing tables found; refusing ambiguous reuse." }
:if ([:len $existingPbrAgentRouteId] > 1) do={ :error "Multiple S5M Agent default routes found; refusing ambiguous reuse." }
:if ([:len $existingPbrBlackholeRouteId] > 1) do={ :error "Multiple S5M PBR blackhole routes found; refusing ambiguous reuse." }
:if ([:len $existingPbrTableId] = 0) do={
    :if (([:len $existingPbrAgentRouteId] > 0) || ([:len $existingPbrBlackholeRouteId] > 0)) do={
        :error "S5M PBR routes exist without their reserved routing table; inspect manually before retrying."
    }
} else={
    :if (([:tostr [/routing/table/get $existingPbrTableId fib]] != "yes") && ([/routing/table/get $existingPbrTableId fib] != true)) do={
        :error "Existing s5m-agent-lan routing table is not a FIB table."
    }
    :if (([:len $existingPbrAgentRouteId] != 1) || ([:len $existingPbrBlackholeRouteId] != 1)) do={
        :error "Existing s5m-agent-lan table lacks the complete pair of ownership-marked S5M routes; refusing to claim a partial or user-created table."
    }
    :local existingPbrTableRoutes [/ip/route/find where routing-table=$pbrTable]
    :if ([:len $existingPbrTableRoutes] != 2) do={
        :error "Existing s5m-agent-lan table contains routes beyond the exact S5M primary/blackhole pair; refusing to route through user-defined entries."
    }
    :if (([/ip/route/get $existingPbrAgentRouteId dst-address] != "0.0.0.0/0") || ([/ip/route/get $existingPbrAgentRouteId gateway] != ($lanAgentIPv4 . "@main")) || ([/ip/route/get $existingPbrAgentRouteId routing-table] != $pbrTable) || ([/ip/route/get $existingPbrAgentRouteId check-gateway] != "arp") || ([/ip/route/get $existingPbrAgentRouteId distance] != 1) || (([:tostr [/ip/route/get $existingPbrAgentRouteId disabled]] = "yes") || ([:tostr [/ip/route/get $existingPbrAgentRouteId disabled]] = "true"))) do={
        :error "Existing S5M Agent default route does not match the exact fail-closed FIB design."
    }
    :if (([/ip/route/get $existingPbrBlackholeRouteId dst-address] != "0.0.0.0/0") || (([:tostr [/ip/route/get $existingPbrBlackholeRouteId blackhole]] != "true") && ([:tostr [/ip/route/get $existingPbrBlackholeRouteId blackhole]] != "yes")) || ([/ip/route/get $existingPbrBlackholeRouteId routing-table] != $pbrTable) || ([/ip/route/get $existingPbrBlackholeRouteId distance] != 254) || (([:tostr [/ip/route/get $existingPbrBlackholeRouteId disabled]] = "yes") || ([:tostr [/ip/route/get $existingPbrBlackholeRouteId disabled]] = "true"))) do={
        :error "Existing S5M PBR blackhole route does not match the exact fail-closed design."
    }
}
:set existingPbrMangleId [/ip/firewall/mangle/find where comment=$pbrMangleComment]
:set existingPbrInvalidFilterId [/ip/firewall/filter/find where comment=$pbrInvalidFilterComment]
:set existingPbrAcceptFilterId [/ip/firewall/filter/find where comment=$pbrAcceptFilterComment]
:if (([:len $existingPbrMangleId] > 1) || ([:len $existingPbrInvalidFilterId] > 1) || ([:len $existingPbrAcceptFilterId] > 1)) do={
    :error "Duplicate S5M PBR mangle/filter ownership markers found; refusing ambiguous reuse."
}
:if ([:len $existingPbrMangleId] = 1) do={
    :if (([/ip/firewall/mangle/get $existingPbrMangleId chain] != "prerouting") || ([/ip/firewall/mangle/get $existingPbrMangleId action] != "mark-routing") || ([/ip/firewall/mangle/get $existingPbrMangleId in-interface] != $lanBridgeName) || ([/ip/firewall/mangle/get $existingPbrMangleId src-address] != $lanSubnet) || ([/ip/firewall/mangle/get $existingPbrMangleId dst-address] != ("!" . $lanSubnet)) || ([/ip/firewall/mangle/get $existingPbrMangleId dst-address-type] != "unicast") || ([/ip/firewall/mangle/get $existingPbrMangleId new-routing-mark] != $pbrTable) || (([:tostr [/ip/firewall/mangle/get $existingPbrMangleId passthrough]] != "false") && ([:tostr [/ip/firewall/mangle/get $existingPbrMangleId passthrough]] != "no")) || (([:tostr [/ip/firewall/mangle/get $existingPbrMangleId disabled]] = "yes") || ([:tostr [/ip/firewall/mangle/get $existingPbrMangleId disabled]] = "true"))) do={
        :error "Existing S5M PBR mangle rule differs from the required LAN IPv4 unicast handoff."
    }
}
:if ([:len $existingPbrInvalidFilterId] = 1) do={
    :if (([/ip/firewall/filter/get $existingPbrInvalidFilterId chain] != "forward") || ([/ip/firewall/filter/get $existingPbrInvalidFilterId action] != "drop") || ([/ip/firewall/filter/get $existingPbrInvalidFilterId routing-mark] != $pbrTable) || ([/ip/firewall/filter/get $existingPbrInvalidFilterId connection-state] != "invalid") || (([:tostr [/ip/firewall/filter/get $existingPbrInvalidFilterId disabled]] = "yes") || ([:tostr [/ip/firewall/filter/get $existingPbrInvalidFilterId disabled]] = "true"))) do={
        :error "Existing S5M PBR invalid-drop filter rule differs from the required policy."
    }
}
:if ([:len $existingPbrAcceptFilterId] = 1) do={
    :if (([/ip/firewall/filter/get $existingPbrAcceptFilterId chain] != "forward") || ([/ip/firewall/filter/get $existingPbrAcceptFilterId action] != "accept") || ([/ip/firewall/filter/get $existingPbrAcceptFilterId routing-mark] != $pbrTable) || ([/ip/firewall/filter/get $existingPbrAcceptFilterId in-interface] != $lanBridgeName) || ([/ip/firewall/filter/get $existingPbrAcceptFilterId out-interface] != $lanBridgeName) || (([:tostr [/ip/firewall/filter/get $existingPbrAcceptFilterId disabled]] = "yes") || ([:tostr [/ip/firewall/filter/get $existingPbrAcceptFilterId disabled]] = "true"))) do={
        :error "Existing S5M PBR Agent-handoff filter rule differs from the required policy."
    }
}
# Refuse overlapping administrator policy-routing rules. Global mark-routing
# rules and rules matching this LAN bridge could compete with the S5M table.
:foreach ruleId in=[/ip/firewall/mangle/find where chain=prerouting and action=mark-routing] do={
    :local ruleDisabled [:tostr [/ip/firewall/mangle/get $ruleId disabled]]
    :local ruleComment [:tostr [/ip/firewall/mangle/get $ruleId comment]]
    :local ruleInterface [:tostr [/ip/firewall/mangle/get $ruleId in-interface]]
    :if ((($ruleDisabled = "false") || ($ruleDisabled = "no")) && ($ruleComment != $pbrMangleComment) && (($ruleInterface = "") || ($ruleInterface = $lanBridgeName))) do={
        :error ("Conflicting administrator prerouting mark-routing rule found (comment=" . $ruleComment . ", in-interface=" . $ruleInterface . "); resolve it before enabling S5M LAN handoff.")
    }
}
:set existingMountId [/container/mounts/find where list=$mountList]
:set existingNatId [/ip/firewall/nat/find where comment=$natComment]
:if ([:len $existingNatId] > 1) do={
    :error "Multiple NAT rules use the S5M-Agent ownership comment; refusing ambiguous reuse."
}
:if ([:len $existingNatId] = 1) do={
    :if (([/ip/firewall/nat/get $existingNatId chain] != "srcnat") || ([/ip/firewall/nat/get $existingNatId action] != "masquerade") || ([/ip/firewall/nat/get $existingNatId src-address] != $subnet)) do={
        :error "Existing S5M-Agent NAT comment is attached to a different rule; refusing to modify it."
    }
}
:set existingBridgePortId [/interface/bridge/port/find where bridge=$bridgeName and interface=$vethName]
:if ([:len $existingBridgePortId] > 0) do={
    :if ([/interface/bridge/port/get $existingBridgePortId comment] != "S5M-Agent container bridge port") do={
        :error "Existing bridge port does not carry the S5M-Agent ownership comment; refusing to reuse it."
    }
}
# Do not silently claim a LAN address already used by a RouterOS interface,
# DHCP lease, or observed ARP neighbor.
:local lanContainerIP [:toip [:pick $lanContainerAddress 0 [:find $lanContainerAddress "/"]]]
:if ([:typeof $lanContainerIP] != "ip") do={ :error ("Invalid LAN Agent address: " . $lanContainerAddress) }
:if ([:len [/ip/address/find where address=$lanContainerAddress]] > 0) do={
    :error ("LAN Agent address is already configured on RouterOS: " . $lanContainerAddress)
}
:if ([:len [/ip/dhcp-server/lease/find where address=$lanContainerIP]] > 0) do={
    :error ("LAN Agent address is already present in a DHCP lease: " . $lanContainerIP)
}
:if ([:len [/ip/arp/find where address=$lanContainerIP]] > 0) do={
    :error ("LAN Agent address is already present in the ARP table: " . $lanContainerIP . "; verify ownership before proceeding.")
}
:local subnetSlash [:find $subnet "/"]
:if ([:typeof $subnetSlash] != "num") do={
    :error "Invalid container subnet: expected an IPv4 CIDR such as 172.30.250.0/24."
}
:local subnetPrefixNumber [:tonum [:pick $subnet ($subnetSlash + 1) [:len $subnet]]]
:if (($subnetPrefixNumber < 1) || ($subnetPrefixNumber > 30)) do={
    :error "Invalid container subnet prefix. Use an IPv4 prefix from /1 through /30."
}
:local subnetAddress [:toip [:pick $subnet 0 $subnetSlash]]
:if ([:typeof $subnetAddress] != "ip") do={
    :error ("Invalid IPv4 subnet address: " . $subnet)
}
:local subnetMask (255.255.255.255 << (32 - $subnetPrefixNumber))
:local subnetCanonical ($subnetAddress & $subnetMask)
:if ($subnetCanonical != $subnetAddress) do={
    :error ("Container subnet must use its network address: " . $subnetCanonical . "/" . $subnetPrefixNumber)
}
:local gatewayIP [:toip $gateway]
:if ([:typeof $gatewayIP] != "ip") do={
    :error ("Invalid IPv4 gateway address: " . $gateway)
}
:local containerSlash [:find $containerAddress "/"]
:if ([:typeof $containerSlash] != "num") do={
    :error "Invalid containerAddress: expected an IPv4 address with CIDR prefix."
}
:local containerIP [:toip [:pick $containerAddress 0 $containerSlash]]
:if ([:typeof $containerIP] != "ip") do={
    :error ("Invalid IPv4 container address: " . $containerAddress)
}
:local containerPrefixNumber [:tonum [:pick $containerAddress ($containerSlash + 1) [:len $containerAddress]]]
:if ($containerPrefixNumber != $subnetPrefixNumber) do={
    :error "containerAddress prefix must match the configured subnet prefix."
}
:if ((($gatewayIP & $subnetMask) != $subnetAddress) || (($containerIP & $subnetMask) != $subnetAddress)) do={
    :error "Gateway and container VETH addresses must both belong to the configured container subnet."
}
:if (($gatewayIP = $containerIP) || ($gatewayIP = $subnetAddress) || ($containerIP = $subnetAddress) || ($gatewayIP = ($subnetAddress | (~$subnetMask))) || ($containerIP = ($subnetAddress | (~$subnetMask)))) do={
    :error "Gateway and container VETH addresses must be distinct usable host addresses, not network or broadcast addresses."
}
:set existingBridgeAddressId [/ip/address/find where interface=$bridgeName and address=($gateway . "/" . $subnetPrefixNumber)]
:if ([:len $existingBridgeAddressId] > 0) do={
    :if ([/ip/address/get $existingBridgeAddressId comment] != "S5M-Agent container gateway") do={
        :error "Existing bridge gateway address does not carry the S5M-Agent ownership comment; refusing to reuse it."
    }
}
# Compare IPv4 CIDR ranges by applying each network mask to the other
# network address; this avoids runtime ip-prefix parsing and "in" semantics.
:local cidrOverlaps do={
    :local firstText [:tostr $1]
    :local secondText [:tostr $2]
    :local firstColon [:find $firstText ":"]
    :local secondColon [:find $secondText ":"]
    :if (([:typeof $firstColon] = "num") || ([:typeof $secondColon] = "num")) do={
        :return false
    }
    :local firstSlash [:find $firstText "/"]
    :local secondSlash [:find $secondText "/"]
    :if (([:typeof $firstSlash] != "num") || ([:typeof $secondSlash] != "num")) do={
        :return false
    }
    :local firstPrefix [:tonum [:pick $firstText ($firstSlash + 1) [:len $firstText]]]
    :local secondPrefix [:tonum [:pick $secondText ($secondSlash + 1) [:len $secondText]]]
    :if (($firstPrefix < 0) || ($firstPrefix > 32) || ($secondPrefix < 0) || ($secondPrefix > 32)) do={
        :return false
    }
    :local firstIP [:toip [:pick $firstText 0 $firstSlash]]
    :local secondIP [:toip [:pick $secondText 0 $secondSlash]]
    :if (([:typeof $firstIP] != "ip") || ([:typeof $secondIP] != "ip")) do={
        :return false
    }
    :local firstMask (255.255.255.255 << (32 - $firstPrefix))
    :local secondMask (255.255.255.255 << (32 - $secondPrefix))
    :local firstNetwork ($firstIP & $firstMask)
    :local secondNetwork ($secondIP & $secondMask)
    # Two canonical IPv4 CIDR ranges overlap iff either network address,
    # masked with the other range's mask, equals the other's network address.
    :return (((($firstNetwork & $secondMask) = $secondNetwork)) || ((($secondNetwork & $firstMask) = $firstNetwork)))
}
:if ([:len [/ip/address/find where address=$containerAddress]] > 0) do={
    :error ("Container address already exists: " . $containerAddress)
}
:foreach addressId in=[/ip/address/find] do={
    :local existingAddress [/ip/address/get $addressId address]
    :local existingInterface [/ip/address/get $addressId interface]
    :local isInstallerGatewayAddress false
    :if (($existingInterface = $bridgeName) && ($existingAddress = ($gateway . "/" . $subnetPrefixNumber)) && ([/ip/address/get $addressId comment] = "S5M-Agent container gateway")) do={
        :set isInstallerGatewayAddress true
    }
    :local existingPrefix [:pick $existingAddress 0 [:len $existingAddress]]
    :if ((!$isInstallerGatewayAddress) && ([$cidrOverlaps $subnet $existingPrefix])) do={
        :error ("Container subnet " . $subnet . " overlaps existing interface address " . $existingAddress . ". Choose a non-conflicting subnet.")
    }
}
:foreach routeId in=[/ip/route/find] do={
    :local existingRoute [/ip/route/get $routeId dst-address]
    :local isInstallerConnectedRoute false
    :if (([:len $existingBridgeAddressId] > 0) && ([:tostr $existingRoute] = $subnet)) do={
        :set isInstallerConnectedRoute true
    }
    :if (([:tostr $existingRoute] != "0.0.0.0/0") && (!$isInstallerConnectedRoute)) do={
        :if ([$cidrOverlaps $subnet [:tostr $existingRoute]]) do={
            :error ("Container subnet " . $subnet . " overlaps existing route " . $existingRoute . ". Choose a non-conflicting subnet.")
        }
    }
}
:if ($storage = "auto") do={
    :if ([:len [/file/find where name="flash" and type="disk"]] > 0) do={
        :set storage "flash"
        :log info "Detected RouterOS built-in flash disk; persistent files will be stored under flash/."
    } else={
        :set storage ""
        :log info "No built-in flash disk detected; using the built-in root file store. No removable disk will be selected."
    }
} else={
    :if ([:len [/file/find where name=$storage and type="disk"]] = 0) do={
        :if ([:len [/file/find where name=$storage and type="directory"]] = 0) do={
            :error ("Configured built-in storage path not found: " . $storage . ". Set storage=auto or choose an existing built-in disk/directory.")
        }
    }
}

# Resolve root-dir only after storage auto-detection. The old preflight checked
# the root store path even when the effective path was flash/containers/....
# RouterOS creates root-dir as part of /container/add; it must not pre-exist.
:set rootPath ("containers/s5m-agent-" . $rootSuffix)
:if ($storage != "") do={
    :set rootPath ($storage . "/containers/s5m-agent-" . $rootSuffix)
}
:local expectedMountSource "s5m-agent/data"
:if ($storage != "") do={
    :set expectedMountSource ($storage . "/s5m-agent/data")
}
:if ([:len $existingMountId] > 0) do={
    :local actualMountSource [/container/mounts/get $existingMountId src]
    :local normalizedMountSource ("/" . $expectedMountSource)
    :if ((( $actualMountSource != $expectedMountSource) && ($actualMountSource != $normalizedMountSource)) || ([/container/mounts/get $existingMountId dst] != "/data")) do={
        :error ("Existing mount list " . $mountList . " does not match expected /data path " . $expectedMountSource . "; refusing to modify it.")
    }
}
# RouterOS creates root-dir itself during /container/add. Retain stale image
# data for diagnosis; refuse to overwrite a directory that may contain layers.
:if ([:len $existingContainerId] > 0) do={
    :set rootPath [/container/get $existingContainerId root-dir]
    :if ([:len $rootPath] = 0) do={
        :error "Existing S5M-Agent container has no readable root-dir; refusing to guess or replace its image storage."
    }
    :log info ("Reusing existing S5M-Agent container root-dir: " . $rootPath)
} else={
    :if ([:len [/file/find where name=$rootPath]] > 0) do={
        :error ("Container root-dir already exists: " . $rootPath . ". Inspect this exact image directory and confirm no container references it before removing it. Persistent Agent data is stored separately.")
    }
}

:log info ("S5M-Agent RouterOS stable install starting; RouterOS=" . $currentVersion . "; architecture=" . $architecture . "; image=" . $image)

# Create persistent data and temporary directories first.
# RouterOS creates root-dir itself during /container/add, so only its parent is created here.
# Existing persistent data directories are reused; same-named regular files are never overwritten.
:local containerId ""
:local installLockOwned false
:global s5mAgentRouterOSInstallLock
:local previousTmpdir [/container/config/get value-name=tmpdir]

:onerror installError in={
:if ($s5mAgentRouterOSInstallLock = true) do={
    :error "Another S5M-Agent RouterOS installation is already running. Wait for it to finish; if it was interrupted, reboot or clear the documented stale lock before retrying."
}
:set s5mAgentRouterOSInstallLock true
:set installLockOwned true
:if ($storage != "") do={
    :set storageProbeName ($storage . "/" . $storageProbeName)
}
# Prove the selected built-in store accepts directory creation and removal
# before creating persistent data or changing the global container tmpdir.
/file/add name=$storageProbeName type=directory
:set storageProbeId [/file/find where name=$storageProbeName and type="directory"]
:if ([:len $storageProbeId] = 0) do={
    :error ("Storage write probe could not be verified: " . $storageProbeName)
}
/file/remove $storageProbeId
:set storageProbeId ""
:foreach dir in {"tmp";"containers";"s5m-agent";"s5m-agent/data"} do={
    :local dirPath $dir
    :if ($storage != "") do={
        :set dirPath ($storage . "/" . $dir)
    }
    :if ([:len [/file/find where name=$dirPath and type="directory"]] = 0) do={
        :if ([:len [/file/find where name=$dirPath]] > 0) do={
            :error ("Storage path exists but is not a directory: " . $dirPath)
        }
        /file/add name=$dirPath type=directory
        :if ([:len [/file/find where name=$dirPath and type="directory"]] = 0) do={
            :error ("Failed to create storage directory: " . $dirPath)
        }
        :log info ("Created S5M-Agent storage directory: " . $dirPath)
    } else={
        :log info ("Reusing S5M-Agent storage directory: " . $dirPath)
    }
}

:set tmpPath "tmp"
:set rootPath ("containers/s5m-agent-" . $rootSuffix)
:set dataPath "s5m-agent/data"
:if ($storage != "") do={
    :set tmpPath ($storage . "/tmp")
    :set rootPath ($storage . "/containers/s5m-agent-" . $rootSuffix)
    :set dataPath ($storage . "/s5m-agent/data")
}
:if ([:len $existingContainerId] > 0) do={
    :set rootPath [/container/get $existingContainerId root-dir]
}
/container/config/set tmpdir=$tmpPath

# Dedicated bridge + VETH + outbound NAT. Reuse exact S5M-owned resources
# left by an interrupted run; retain all newly created resources on failure.
:if ([:len $existingBridgeId] = 0) do={
    /interface/bridge/add name=$bridgeName protocol-mode=none comment="S5M-Agent RouterOS bridge"
} else={
    :log info ("Reusing verified S5M-Agent bridge: " . $bridgeName)
}
:if ([:len $existingBridgeAddressId] = 0) do={
    /ip/address/add address=($gateway . "/" . $subnetPrefixNumber) interface=$bridgeName comment="S5M-Agent container gateway"
} else={
    :log info "Reusing verified S5M-Agent bridge gateway address."
}
:if ([:len $existingVethId] = 0) do={
    /interface/veth/add name=$vethName address=$containerAddress gateway=$gateway comment="S5M-Agent container VETH"
} else={
    :log info ("Reusing verified S5M-Agent VETH: " . $vethName)
}
# Create the dedicated LAN bridge and attach all Ethernet ports except the configured WAN.
# The bridge is separate from the Agent management bridge/VETH.
:if ([:len $existingLanBridgeId] = 0) do={
    /interface/bridge/add name=$lanBridgeName comment=$lanBridgeComment
    :set existingLanBridgeId [/interface/bridge/find where name=$lanBridgeName]
}
:foreach ethernetId in=[/interface/ethernet/find where name!=$wanInterface] do={
    :local ethernetName [:tostr [/interface/ethernet/get $ethernetId name]]
    :local existingPhysicalPort [/interface/bridge/port/find where interface=$ethernetName]
    :if ([:len $existingPhysicalPort] = 0) do={
        /interface/bridge/port/add bridge=$lanBridgeName interface=$ethernetName comment=$lanPhysicalPortComment
    }
}
:if ([:len $existingLanVethId] = 0) do={
    /interface/veth/add name=$lanVethName address=$lanContainerAddress comment="S5M-Agent LAN VETH"
} else={
    :log info ("Reusing verified S5M-Agent LAN VETH: " . $lanVethName)
}
:if ([:len $existingLanBridgePortId] = 0) do={
    /interface/bridge/port/add bridge=$lanBridgeName interface=$lanVethName comment="S5M-Agent LAN bridge port"
} else={
    :log info "Reusing verified S5M-Agent LAN bridge port."
}
:if ([:len $existingLanRouterAddressId] = 0) do={
    /ip/address/add address=$lanRouterAddress interface=$lanBridgeName comment="S5M-Agent F LAN gateway"
} else={
    :log info "Reusing verified RouterOS LAN gateway address."
}
:if ([:len $existingBridgePortId] = 0) do={
    /interface/bridge/port/add bridge=$bridgeName interface=$vethName comment="S5M-Agent container bridge port"
} else={
    :log info "Reusing verified S5M-Agent bridge port."
}
:if ([:len $existingNatId] = 0) do={
    /ip/firewall/nat/add chain=srcnat action=masquerade src-address=$subnet comment=$natComment
} else={
    :log info "Reusing verified S5M-Agent source NAT rule."
}
# Prevent RouterOS from forwarding any LAN client directly to WAN. The Agent's
# Mihomo egress uses the isolated management bridge and is not matched here.
:if ([:len $existingLanBypassDropId] = 0) do={
    /ip/firewall/filter/add chain=forward action=drop in-interface=$lanBridgeName out-interface=$wanInterface comment=$lanBypassComment place-before=0
} else={
    /ip/firewall/filter/move $existingLanBypassDropId destination=0
    :log info "Reusing and moving verified IPv4 F-scheme LAN anti-bypass rule to the first position."
}
:if ([:len $existingLanBypassDrop6Id] = 0) do={
    /ipv6/firewall/filter/add chain=forward action=drop in-interface=$lanBridgeName out-interface=$wanInterface comment=$lanBypassComment place-before=0
} else={
    /ipv6/firewall/filter/move $existingLanBypassDrop6Id destination=0
    :log info "Reusing and moving verified IPv6 F-scheme LAN anti-bypass rule to the first position."
}
# RouterOS IPv4 policy routing: route LAN external unicast traffic to Agent.
# The primary next-hop is ARP-checked via main; the higher-distance blackhole
# prevents lookup from falling through to main/WAN when the Agent is absent.
:if ([:len $existingPbrTableId] = 0) do={
    /routing/table/add name=$pbrTable fib
}
:if ([:len $existingPbrAgentRouteId] = 0) do={
    /ip/route/add dst-address=0.0.0.0/0 gateway=($lanAgentIPv4 . "@main") routing-table=$pbrTable check-gateway=arp distance=1 comment=$pbrRouteComment
}
:if ([:len $existingPbrBlackholeRouteId] = 0) do={
    /ip/route/add dst-address=0.0.0.0/0 blackhole routing-table=$pbrTable distance=254 comment=$pbrBlackholeComment
}
:set existingPbrMangleId [/ip/firewall/mangle/find where comment=$pbrMangleComment]
:if ([:len $existingPbrMangleId] = 0) do={
    /ip/firewall/mangle/add chain=prerouting in-interface=$lanBridgeName src-address=$lanSubnet dst-address=("!" . $lanSubnet) dst-address-type=unicast action=mark-routing new-routing-mark=$pbrTable passthrough=no comment=$pbrMangleComment place-before=0
} else={
    /ip/firewall/mangle/move $existingPbrMangleId destination=0
}
# These filter rules must precede FastTrack and generic forward drops.
:if ([:len $existingPbrInvalidFilterId] = 0) do={
    /ip/firewall/filter/add chain=forward action=drop routing-mark=$pbrTable connection-state=invalid comment=$pbrInvalidFilterComment place-before=0
}
:if ([:len $existingPbrAcceptFilterId] = 0) do={
    /ip/firewall/filter/add chain=forward action=accept routing-mark=$pbrTable in-interface=$lanBridgeName out-interface=$lanBridgeName comment=$pbrAcceptFilterComment place-before=0
}
:set existingPbrInvalidFilterId [/ip/firewall/filter/find where comment=$pbrInvalidFilterComment]
:set existingPbrAcceptFilterId [/ip/firewall/filter/find where comment=$pbrAcceptFilterComment]
/ip/firewall/filter/move $existingPbrInvalidFilterId destination=0
/ip/firewall/filter/move $existingPbrAcceptFilterId destination=1
:log info ("S5M IPv4 LAN PBR ready: table=" . $pbrTable . "; Agent=" . $lanAgentIPv4 . "; external unicast only; blackhole fallback enabled.")

:if ([:len $existingLanDhcpNetworkId] > 0) do={
    :log info ("Reusing existing DHCP network already configured for RouterOS gateway " . $lanRouterIPv4 . " and Agent DNS " . $lanAgentIPv4)
} else={
    :if ([:len $existingLanDhcpServerId] > 0) do={
        /ip/dhcp-server/network/add address=$lanSubnet gateway=$lanRouterIPv4 dns-server=$lanAgentIPv4 comment="S5M-Agent F LAN DHCP network"
        :log info ("Created LAN DHCP network with RouterOS gateway " . $lanRouterIPv4)
    } else={
        :log warning ("No DHCP server is attached to " . $lanBridgeName . "; configure IPv4 gateway " . $lanRouterIPv4 . " and DNS " . $lanAgentIPv4)
    }
}
:if ([:len $existingMountId] = 0) do={
    /container/mounts/add list=$mountList src=$dataPath dst="/data"
} else={
    :log info "Reusing verified S5M-Agent /data mount."
}


# Persist the Agent's /data volume across container upgrades and recreation.

# remote-image pulls from GHCR. RouterOS selects the matching AMD64/ARM64 manifest.
# Capture resource diagnostics before the image pull. RouterOS reports these as human-readable values.
:local freeMemory [/system/resource/get free-memory]
:local freeHddSpace [/system/resource/get free-hdd-space]
:put ("Preflight free memory: " . $freeMemory)
:put ("Preflight free RouterOS storage: " . $freeHddSpace)
:put ("Selected unique container root-dir: " . $rootPath)
:put "Note: MikroTik recommends external storage for containers; internal-flash capacity and endurance are device-dependent."

# RouterOS privileged=yes changes the container's effective UID on RouterOS 7.25.3
# (observed euid=32768), which prevents s6-overlay from starting because /run
# is no longer owned by root. Keep privileged mode disabled; the container
# already starts as UID/GID 0 with user="0:0" and privileged=no.
:if ([:len $existingContainerId] = 0) do={
    :set containerId [/container/add name=$containerName remote-image=$image interface=$containerInterfaces root-dir=$rootPath mountlists=$mountList user="0:0" privileged=no start-on-boot=yes logging=yes]
} else={
    :set containerId $existingContainerId
    :if ([/container/get $existingContainerId interface] = $vethName) do={
        # Upgrade only the exact, ownership-checked legacy interface list.
        # Preflight requires the existing container to be stopped; this installer
        # never stops a running production container automatically.
        /container/set $existingContainerId interface=$containerInterfaces
        :log info ("Upgraded stopped S5M-Agent container to management + LAN VETH: " . $containerInterfaces)
    } else={
        :log info "Reusing verified existing S5M-Agent container with both F-scheme VETH interfaces."
    }
}

# RouterOS may return from /container/add before the named row is visible to print.
# Confirm the row exists first; never interpret four zero lifecycle counts as success.
:local containerVisible false
:for attempt from=1 to=12 do={
    :local containerCount [/container/print count-only where name=$containerName]
    :put ("Container registration check (" . $attempt . "/12): container=" . $containerCount)
    :if ($containerCount > 0) do={
        :set containerVisible true
        :break
    }
    :delay 5s
}
:if (!$containerVisible) do={
    :error "RouterOS did not expose the newly added container record within 60 seconds. Inspect /container/print detail and RouterOS logs; existing storage and image data were retained."
}
# Refresh the item ID from the confirmed RouterOS container record.
:set containerId [/container/find where name=$containerName]
:if ([:len $containerId] = 0) do={
    :error "Container record disappeared after creation. Inspect /container/print detail before retrying."
}

# RouterOS 7.25.x exposes lifecycle and health as independent flags.
# The image may auto-start before this loop observes a stopped/running state;
# a healthy container is also definitive proof that extraction has completed.
# Include transitional and unhealthy states as extraction-complete signals so
# startup diagnostics, rather than the image-pull timeout, report health errors.
:local pullComplete false
:for attempt from=1 to=60 do={
    :local containerCount [/container/print count-only where name=$containerName]
    :local extractingCount [/container/print count-only where name=$containerName and extracting]
    :local stoppedCount [/container/print count-only where name=$containerName and stopped]
    :local runningCount [/container/print count-only where name=$containerName and running]
    :local startingCount [/container/print count-only where name=$containerName and starting]
    :local healthcheckCount [/container/print count-only where name=$containerName and starting-with-healthcheck]
    :local healthyCount [/container/print count-only where name=$containerName and healthy]
    :local unhealthyCount [/container/print count-only where name=$containerName and unhealthy]
    :local failedCount [/container/print count-only where name=$containerName and failed]
    :put ("Image pull/extraction check (" . $attempt . "/60): container=" . $containerCount . "; extracting=" . $extractingCount . "; stopped=" . $stoppedCount . "; running=" . $runningCount . "; starting=" . $startingCount . "; healthcheck=" . $healthcheckCount . "; healthy=" . $healthyCount . "; unhealthy=" . $unhealthyCount . "; failed=" . $failedCount)
    :if ($containerCount = 0) do={
        :error "Container record disappeared during image pull/extraction. Inspect /container/print detail and RouterOS logs."
    }
    :if ($failedCount > 0) do={
        :error "RouterOS reports image download/extraction failure. Inspect /container/print detail and container logs."
    }
    :if (($extractingCount = 0) && (($stoppedCount > 0) || ($runningCount > 0) || ($startingCount > 0) || ($healthcheckCount > 0) || ($healthyCount > 0) || ($unhealthyCount > 0))) do={
        :set pullComplete true
        :break
    }
    :delay 10s
}
:if (!$pullComplete) do={
    :error "Image pull/extraction did not finish within 10 minutes. No recognized lifecycle flag was observed; inspect /container/print detail and RouterOS logs. Container and downloaded data were retained."
}

# tmpdir is global RouterOS configuration. Restore the operator's previous
# setting immediately after image extraction; it is not needed at runtime.
:if ([/container/config/get value-name=tmpdir] = $tmpPath) do={
    /container/config/set tmpdir=$previousTmpdir
}

:local stoppedCount [/container/print count-only where name=$containerName and stopped]
:if ($stoppedCount > 0) do={
    /container/start $containerId
}
:local started false
:local stoppedChecks 0
:for attempt from=1 to=120 do={
    :local runningCount [/container/print count-only where name=$containerName and running]
    :local healthyCount [/container/print count-only where name=$containerName and healthy]
    :local startingCount [/container/print count-only where name=$containerName and starting]
    :local healthcheckCount [/container/print count-only where name=$containerName and starting-with-healthcheck]
    :local unhealthyCount [/container/print count-only where name=$containerName and unhealthy]
    :local stoppedNow [/container/print count-only where name=$containerName and stopped]
    :put ("Container startup check (" . $attempt . "/120): running=" . $runningCount . "; healthy=" . $healthyCount . "; starting=" . $startingCount . "; healthcheck=" . $healthcheckCount . "; unhealthy=" . $unhealthyCount . "; stopped=" . $stoppedNow)
    :if ($unhealthyCount > 0) do={
        :error "Container healthcheck became unhealthy. Inspect /container/print detail and RouterOS container logs."
    }
    :if ($healthyCount > 0) do={
        :set started true
        :break
    }
    :if (($runningCount > 0) && ($healthyCount = 0)) do={
        :put "Container process is running but its healthcheck has not passed; continuing to wait."
    }
    :if (($stoppedNow > 0) && ($startingCount = 0) && ($healthcheckCount = 0) && ($runningCount = 0)) do={
        :set stoppedChecks ($stoppedChecks + 1)
    } else={
        :set stoppedChecks 0
    }
    :if ($stoppedChecks >= 5) do={
        :error "Container remained stopped for 10 seconds after start and did not enter a startup state. Inspect /container/print detail and RouterOS container logs."
    }
    :delay 2s
}
:if (!$started) do={
    :error "Container did not pass its startup healthcheck within 240 seconds. Inspect /container/print detail, healthcheck-status, and RouterOS container logs."
}
:set finalStatus "running"

} do={
    :log error ("S5M-Agent RouterOS installation failed: " . $installError)
    # No automatic backup or rollback: keep all created resources and partial image data.
    # Restore only the global temporary setting and release this installer's in-memory lock.
    :if ([/container/config/get value-name=tmpdir] = $tmpPath) do={
        :onerror cleanupError in={ /container/config/set tmpdir=$previousTmpdir } do={ :put ("tmpdir restore failed: " . $cleanupError) }
    }
    :if ($installLockOwned) do={
        :set s5mAgentRouterOSInstallLock false
        :set installLockOwned false
    }
    :put "Installation failed. No resources were automatically stopped or removed; created resources and partial image data were retained."
    :put ("Inspect /container/print detail where name=" . $containerName)
    :put ("Inspect management bridge=" . $bridgeName . ", management VETH=" . $vethName . ", LAN bridge=" . $lanBridgeName . ", LAN VETH=" . $lanVethName . ", NAT comment=" . $natComment . ", mount list=" . $mountList)
    :put ("Inspect persistent data and image root-dir: " . $rootPath . "; data: " . $dataPath)
    :error $installError
}

:if ($installLockOwned) do={
    :set s5mAgentRouterOSInstallLock false
    :set installLockOwned false
}
:put ("Image: " . $image)
:put ("Architecture: " . $architecture)
:put ("Container status: " . $finalStatus)
:put "Inspect logs with /log/print and filter for container events."
:put "Agent Web: http://172.30.250.2/"
:put "Mihomo API is internal only: 127.0.0.1:8088 (inside container)"
:local storageLabel "built-in root file store"
:if ($storage != "") do={
    :set storageLabel $storage
}
:put ("Selected storage: " . $storageLabel)
:put ("Persistent data: " . $dataPath . " -> /data")
:put "A failed attempt may leave its uniquely named image directory for diagnosis; the next run uses a new root-dir and does not overwrite it."
:put ("Network: " . $bridgeName . "/" . $vethName . " management + " . $lanBridgeName . "/" . $lanVethName . " LAN; container interfaces=" . $containerInterfaces)
:put ("LAN DHCP gateway: " . $lanRouterIPv4 . "; IPv4/IPv6 LAN-to-WAN bypass blocked on " . $wanInterface)
