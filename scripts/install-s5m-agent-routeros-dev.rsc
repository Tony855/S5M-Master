# S5M-Agent RouterOS dev installer
# Target: MikroTik RouterOS 7.25.3, Container package enabled
# Image: ghcr.io/tony855/s5m-agent-routeros:dev
# Pinned to the separately published dev image.
#
# Network topology: installer-created s5m-agent-Lan bridge with one Agent VETH; physical Ethernet ports are never auto-assigned. Management UI at 192.168.16.254:80.
# Agent default gateway is RouterOS 192.168.16.1; no management bridge/VETH is created.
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
# - WAN is auto-detected from the single active IPv4 default route in the main routing table; ambiguous/missing routes fail before changes.
# - Physical LAN ports are never added automatically; attach intended LAN ports to s5m-agent-Lan yourself after installation.
# - Ensure the GHCR package is public, or configure registry credentials manually.
#
# The installer reuses only exact, ownership-marked S5M-Agent resources left by
# an interrupted run; mismatched or unowned resources are never modified.
# Supported RouterOS architecture-name values: x86_64 (AMD64) and arm64.
# 32-bit x86 and arm are unsupported by the published image and are rejected.

# ===== User-adjustable installation variables =====
# Set requiredVersion to "" to skip exact RouterOS version pinning.
:local requiredVersion "7.25.3"
:local imageVersion "dev"
:local image "ghcr.io/tony855/s5m-agent-routeros:dev"
# "auto" = use flash/ disk when present; otherwise use the built-in root file store.
# Never auto-select usb1, disk1, or any other removable disk.
:local storage "auto"
:local containerName "s5m-agent"
:local lanBridgeName "s5m-agent-Lan"
:local lanVethName "veth-s5m-lan"
# WAN is auto-detected from the active IPv4 default route (main table), not from interface names.
# Detection fails closed unless exactly one active default route resolves to one existing interface.
:local wanInterface ""
:local wanInterface6 ""
:local lanSubnet "192.168.16.0/24"
:local lanIPv6GlobalId [:rndstr from="0123456789abcdef" length=10]
:local lanIPv6Prefix ("fd" . [:pick $lanIPv6GlobalId 0 2] . ":" . [:pick $lanIPv6GlobalId 2 6] . ":" . [:pick $lanIPv6GlobalId 6 10])
:local lanSubnetIPv6 ($lanIPv6Prefix . "::/64")
:local lanRouterIPv4 "192.168.16.1"
:local lanAgentIPv4 "192.168.16.254"
:local lanRouterIPv6 ($lanIPv6Prefix . "::1")
:local lanAgentIPv6 ($lanIPv6Prefix . "::254")
# RouterOS is the dual-stack LAN default gateway; Agent provides LAN DNS and transparent proxy ingress.
:local lanRouterAddress ($lanRouterIPv4 . "/24")
:local lanRouterAddress6 ($lanRouterIPv6 . "/64")
:local lanContainerAddress ($lanAgentIPv4 . "/24," . $lanAgentIPv6 . "/64")
:local lanBridgeComment "S5M-Agent LAN bridge"
:local lanBypassComment "S5M-Agent F LAN anti-bypass"
:local pbrTable "s5m-agent-lan"
:local pbrRouteComment "S5M-Agent F PBR IPv4 Agent default"
:local pbrBlackholeComment "S5M-Agent F PBR IPv4 fail-closed"
:local pbrMangleComment "S5M-Agent F PBR IPv4 LAN ingress"
:local pbrInvalidFilterComment "S5M-Agent F PBR IPv4 invalid drop"
:local pbrAcceptFilterComment "S5M-Agent F PBR IPv4 Agent handoff"
:local pbrRoute6Comment "S5M-Agent F PBR IPv6 Agent default"
:local pbrBlackhole6Comment "S5M-Agent F PBR IPv6 fail-closed"
:local pbrMangle6Comment "S5M-Agent F PBR IPv6 LAN ingress"
:local pbrInvalidFilter6Comment "S5M-Agent F PBR IPv6 invalid drop"
:local pbrAcceptFilter6Comment "S5M-Agent F PBR IPv6 Agent handoff"
:local agentEgress6Comment "S5M-Agent F Agent WAN egress IPv6"
:local agentNat6Comment "S5M-Agent F Agent WAN source NAT IPv6"
:local lanNDComment "S5M-Agent F LAN IPv6 RDNSS"
:local lanIPv6GatewayComment "S5M-Agent F LAN IPv6 gateway"
:local lanIPv6LocalAddressList "s5m-agent-lan-v6-local"
:local lanIPv6LocalAddressComment "S5M-Agent F LAN IPv6 local prefix"
:local mountList "s5m-agent-data"
:local tmpPath "tmp"
:local rootSuffix [:rndstr from="abcdefghijklmnopqrstuvwxyz0123456789" length=8]
:local rootPath ("containers/s5m-agent-" . $rootSuffix)
:local dataPath "s5m-agent/data"
:local storageProbeName ("s5m-agent-write-probe-" . $rootSuffix)
:local storageProbeId ""
:local finalStatus ""
:local existingContainerId ""
:local existingLanBridgeId ""
:local existingLanVethId ""
:local existingLanBridgePortId ""
:local existingLanBridgePortAnyId ""
:local existingAgentEgressId ""
:local existingAgentNatId ""
:local existingLanBypassDropId ""
:local existingLanBypassDrop6Id ""
:local existingLanDhcpNetworkId ""
:local existingLanRouterAddressId ""
:local existingLanRouterAddress6Id ""
:local existingLanNDId ""
:local existingLanIPv6LocalAddressIds ""
:local existingPbrAgentRoute6Id ""
:local existingPbrBlackholeRoute6Id ""
:local existingPbrMangle6Id ""
:local existingPbrInvalidFilter6Id ""
:local existingPbrAcceptFilter6Id ""
:local existingAgentEgress6Id ""
:local existingAgentNat6Id ""
:local existingLanDhcpServerId ""
:local existingPbrTableId ""
:local existingPbrAgentRouteId ""
:local existingPbrBlackholeRouteId ""
:local existingPbrMangleId ""
:local existingPbrInvalidFilterId ""
:local existingPbrAcceptFilterId ""
:local existingMountId ""
# ===============================================

:local currentVersion [/system/resource/get version]
:local architecture [/system/resource/get architecture-name]

:if (($requiredVersion != "") && ($currentVersion != $requiredVersion)) do={
    :error ("RouterOS version mismatch: required " . $requiredVersion . ", current " . $currentVersion)
}

:if (($architecture != "x86_64") && ($architecture != "amd64") && ($architecture != "arm64")) do={
    :error ("Unsupported architecture: " . $architecture . ". S5M-Agent dev supports x86/AMD64 and arm64; 32-bit arm is not supported.")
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
    :if (($existingImage != $image) || ($existingInterface != $lanVethName) || ($existingMountLists != $mountList) || (($existingUser != "") && ($existingUser != "0:0")) || (($existingPrivileged != "false") && ($existingPrivileged != "no"))) do={
        :error "Existing S5M-Agent container does not match the dev single-VETH installer; no resources were modified."
    }
    :if ([:len [/container/print count-only where name=$containerName and stopped]] = 0) do={
        :error "Existing S5M-Agent container is not stopped. Stop it manually before rerunning."
    }
    :log info "Existing stopped S5M-Agent container passed single-VETH checks."
}
:set existingLanBridgeId [/interface/bridge/find where name=$lanBridgeName]
:if ([:len $existingLanBridgeId] > 1) do={ :error "Multiple S5M LAN bridges found; refusing ambiguous reuse." }
:if ([:len $existingLanBridgeId] = 1) do={
    :if ([/interface/bridge/get $existingLanBridgeId comment] != $lanBridgeComment) do={
        :error ("Bridge " . $lanBridgeName . " already exists but is not owned by this installer; refusing to modify it.")
    }
}
# Detect WAN from the active IPv4 default route in the main routing table.
# Do not infer WAN from ether names or enumerate physical Ethernet ports.
:local activeDefaultRoutes [/ip/route/find where dst-address="0.0.0.0/0" and routing-table="main" and active=yes]
:if ([:len $activeDefaultRoutes] != 1) do={
    :local routeSummary ""
    :foreach routeId in=$activeDefaultRoutes do={
        :local routeGateway [:tostr [/ip/route/get $routeId immediate-gw]]
        :local routeDistance [:tostr [/ip/route/get $routeId distance]]
        :set routeSummary ($routeSummary . " [id=" . [:tostr $routeId] . " immediate-gw=" . $routeGateway . " distance=" . $routeDistance . "]")
    }
    :error ("WAN auto-detection requires exactly one active IPv4 default route in routing-table=main; found " . [:len $activeDefaultRoutes] . "." . $routeSummary . " Configure one unambiguous active default route, then rerun.")
}
:local activeDefaultRoute [:pick $activeDefaultRoutes 0]
:local immediateGateway [:tostr [/ip/route/get $activeDefaultRoute immediate-gw]]
:if ($immediateGateway = "") do={
    :error ("WAN auto-detection failed: active default route " . [:tostr $activeDefaultRoute] . " has an empty immediate-gw.")
}
:local wanSeparator [:find $immediateGateway "%"]
:if ($wanSeparator != nil) do={
    :set wanInterface [:pick $immediateGateway ($wanSeparator + 1) [:len $immediateGateway]]
} else={
    # Point-to-point interfaces (for example PPP) may appear without an address%interface suffix.
    :set wanInterface $immediateGateway
}
:if (($wanInterface = "") || ([:len [/interface/find where name=$wanInterface]] != 1)) do={
    :error ("WAN auto-detection could not resolve immediate-gw=" . $immediateGateway . " to exactly one RouterOS interface; no network configuration was changed.")
}
:log info ("S5M-Agent WAN auto-detected from active main-table IPv4 default route: " . $wanInterface . " (immediate-gw=" . $immediateGateway . ")")
# IPv6 has its own main-table default route and WAN interface; never assume it
# shares the IPv4 uplink. Dual-stack installation requires one unambiguous route.
:local activeDefaultRoutes6 [/ipv6/route/find where dst-address="::/0" and routing-table="main" and active=yes]
:if ([:len $activeDefaultRoutes6] != 1) do={
    :error ("IPv6 WAN detection requires exactly one active IPv6 default route in routing-table=main; found " . [:len $activeDefaultRoutes6] . ". IPv6 dual-stack setup is refused.")
}
:local activeDefaultRoute6 [:pick $activeDefaultRoutes6 0]
:local immediateGateway6 [:tostr [/ipv6/route/get $activeDefaultRoute6 immediate-gw]]
:if ($immediateGateway6 = "") do={ :error "IPv6 WAN auto-detection failed: active IPv6 default route has empty immediate-gw." }
:local wanSeparator6 [:find $immediateGateway6 "%"]
:if ($wanSeparator6 != nil) do={
    :set wanInterface6 [:pick $immediateGateway6 ($wanSeparator6 + 1) [:len $immediateGateway6]]
} else={
    :set wanInterface6 $immediateGateway6
}
:if (($wanInterface6 = "") || ([:len [/interface/find where name=$wanInterface6]] != 1)) do={
    :error ("IPv6 WAN auto-detection could not resolve immediate-gw=" . $immediateGateway6 . " to exactly one RouterOS interface.")
}
:log info ("S5M-Agent IPv6 WAN auto-detected from active main-table IPv6 default route: " . $wanInterface6 . " (immediate-gw=" . $immediateGateway6 . ")")
# Reuse the previously generated RFC4193 ULA on reruns. New installs receive a
# random 40-bit Global ID; the ULA prefix is stable once the owned bridge address exists.
:local existingULAAddressIds [/ipv6/address/find where comment=$lanIPv6GatewayComment]
:if ([:len $existingULAAddressIds] > 1) do={ :error "Multiple S5M LAN ULA gateway addresses found; refusing ambiguous reuse." }
:if ([:len $existingULAAddressIds] = 1) do={
    :local existingULAAddress [:tostr [/ipv6/address/get ($existingULAAddressIds->0) address]]
    :local ulaSuffixPosition [:find $existingULAAddress "::1/64"]
    :if ([:typeof $ulaSuffixPosition] = "nil") do={ :error ("Existing S5M LAN ULA gateway has an unexpected address: " . $existingULAAddress) }
    :set lanIPv6Prefix [:pick $existingULAAddress 0 $ulaSuffixPosition]
    :set lanSubnetIPv6 ($lanIPv6Prefix . "::/64")
    :set lanRouterIPv6 ($lanIPv6Prefix . "::1")
    :set lanAgentIPv6 ($lanIPv6Prefix . "::254")
    :set lanRouterAddress6 ($lanRouterIPv6 . "/64")
    :set lanContainerAddress ($lanAgentIPv4Address . "," . $lanAgentIPv6 . "/64")
}
:if ([:len $existingULAAddressIds] = 0) do={
    # Recover the chosen ULA from a VETH left behind by an interrupted first install.
    :local existingVethForULA [/interface/veth/find where name=$lanVethName]
    :if ([:len $existingVethForULA] = 1) do={
        :local existingVethAddress [:tostr [/interface/veth/get ($existingVethForULA->0) address]]
        :local vethAddressSeparator [:find $existingVethAddress ","]
        :if ([:typeof $vethAddressSeparator] != "nil") do={
            :local existingVethIPv6 [:pick $existingVethAddress ($vethAddressSeparator + 1) [:len $existingVethAddress]]
            :local ulaAgentSuffixPosition [:find $existingVethIPv6 "::254/64"]
            :if ([:typeof $ulaAgentSuffixPosition] != "nil") do={
                :set lanIPv6Prefix [:pick $existingVethIPv6 0 $ulaAgentSuffixPosition]
                :set lanSubnetIPv6 ($lanIPv6Prefix . "::/64")
                :set lanRouterIPv6 ($lanIPv6Prefix . "::1")
                :set lanAgentIPv6 ($lanIPv6Prefix . "::254")
                :set lanRouterAddress6 ($lanRouterIPv6 . "/64")
                :set lanContainerAddress ($lanAgentIPv4 . "/24," . $lanAgentIPv6 . "/64")
            }
        }
    }
}
:log info ("S5M-Agent LAN ULA prefix selected: " . $lanSubnetIPv6)
# Containers inherit RouterOS DNS unless a container-specific override is configured.
# RouterOS exposes DHCP-learned resolvers separately from manually configured servers.
# Never change global router DNS implicitly; stop before any S5M resource writes only when both are empty.
:local routerDnsServers [/ip/dns/get servers]
:local dynamicRouterDnsServers [/ip/dns/get dynamic-servers]
:if (([:len $routerDnsServers] = 0) && ([:len $dynamicRouterDnsServers] = 0)) do={
    :error "RouterOS has neither static nor DHCP-learned DNS servers. Configure an upstream resolver or a deliberate container DNS override, then rerun; no S5M resources were changed."
}
:if ([:len $routerDnsServers] > 0) do={
    :put ("RouterOS static DNS servers available to the container: " . $routerDnsServers)
}
:if ([:len $dynamicRouterDnsServers] > 0) do={
    :put ("RouterOS DHCP dynamic DNS servers available to the container: " . $dynamicRouterDnsServers)
}
# A non-empty DNS list does not prove the RouterOS resolver can actually resolve.
# Verify both the image registry and the Agent control-plane hostname before any
# S5M resources are changed; this also prevents a DNS-broken install from
# creating a container that cannot pull or register.
:local ghcrDnsAddress ""
:local controllerDnsAddress ""
:onerror ghcrDnsError in={
    :set ghcrDnsAddress [:resolve "ghcr.io"]
} do={
    :error ("RouterOS DNS preflight could not resolve ghcr.io: " . $ghcrDnsError . ". Repair RouterOS WAN/DNS reachability before installation; no S5M resources were changed.")
}
:onerror controllerDnsError in={
    :set controllerDnsAddress [:resolve "bind.v2net.cc"]
} do={
    :error ("RouterOS DNS preflight could not resolve bind.v2net.cc: " . $controllerDnsError . ". Repair RouterOS WAN/DNS reachability before installation; no S5M resources were changed.")
}
:if (($ghcrDnsAddress = "") || ($controllerDnsAddress = "")) do={
    :error "RouterOS DNS preflight returned an empty address for ghcr.io or bind.v2net.cc; no S5M resources were changed."
}
:put ("RouterOS DNS preflight passed: ghcr.io=" . $ghcrDnsAddress . "; bind.v2net.cc=" . $controllerDnsAddress)
:set existingLanVethId [/interface/veth/find where name=$lanVethName]
:if ([:len $existingLanVethId] > 0) do={
    :if (([/interface/veth/get $existingLanVethId comment] != "S5M-Agent LAN VETH") || ([/interface/veth/get $existingLanVethId address] != $lanContainerAddress) || ([/interface/veth/get $existingLanVethId gateway] != $lanRouterIPv4) || ([/interface/veth/get $existingLanVethId gateway6] != $lanRouterIPv6)) do={
        :error ("Existing LAN VETH " . $lanVethName . " must match dual-stack address " . $lanContainerAddress . " with gateway " . $lanRouterIPv4 . " and gateway6 " . $lanRouterIPv6 . "; refusing to modify it.")
    }
}
:set existingLanBridgePortId [/interface/bridge/port/find where bridge=$lanBridgeName and interface=$lanVethName]
:set existingLanBridgePortAnyId [/interface/bridge/port/find where interface=$lanVethName]
:if (([:len $existingLanBridgePortAnyId] > 0) && ([:len $existingLanBridgePortId] = 0)) do={ :error ("LAN VETH " . $lanVethName . " is already attached to a different bridge.") }
:if ([:len $existingLanBridgePortId] > 0) do={
    :if ([/interface/bridge/port/get $existingLanBridgePortId comment] != "S5M-Agent LAN bridge port") do={ :error "Existing LAN bridge port is not S5M-owned." }
}
:set existingLanBypassDropId [/ip/firewall/filter/find where comment=$lanBypassComment]
:if ([:len $existingLanBypassDropId] > 1) do={
    :error "Multiple IPv4 LAN anti-bypass rules use the S5M-Agent comment; refusing ambiguous reuse."
}
:if ([:len $existingLanBypassDropId] = 1) do={
    :if (([/ip/firewall/filter/get $existingLanBypassDropId chain] != "forward") || ([/ip/firewall/filter/get $existingLanBypassDropId action] != "drop") || ([/ip/firewall/filter/get $existingLanBypassDropId in-interface] != $lanBridgeName) || ([/ip/firewall/filter/get $existingLanBypassDropId out-interface] != $wanInterface) || (([:tostr [/ip/firewall/filter/get $existingLanBypassDropId src-address]] != ("!" . $lanAgentIPv4)) && ([:tostr [/ip/firewall/filter/get $existingLanBypassDropId src-address]] != ("!" . $lanAgentIPv4 . "/32"))) || (([:tostr [/ip/firewall/filter/get $existingLanBypassDropId disabled]] != "false") && ([:tostr [/ip/firewall/filter/get $existingLanBypassDropId disabled]] != "no"))) do={
        :error "Existing IPv4 LAN anti-bypass rule does not match the required S5M-Agent policy."
    }
}
:set existingLanBypassDrop6Id [/ipv6/firewall/filter/find where comment=$lanBypassComment]
:if ([:len $existingLanBypassDrop6Id] > 1) do={
    :error "Multiple IPv6 LAN anti-bypass rules use the S5M-Agent comment; refusing ambiguous reuse."
}
:if ([:len $existingLanBypassDrop6Id] = 1) do={
    :if (([/ipv6/firewall/filter/get $existingLanBypassDrop6Id chain] != "forward") || ([/ipv6/firewall/filter/get $existingLanBypassDrop6Id action] != "drop") || ([/ipv6/firewall/filter/get $existingLanBypassDrop6Id in-interface] != $lanBridgeName) || ([/ipv6/firewall/filter/get $existingLanBypassDrop6Id out-interface] != $wanInterface6) || (([:tostr [/ipv6/firewall/filter/get $existingLanBypassDrop6Id src-address]] != ("!" . $lanAgentIPv6 . "/128")) && ([:tostr [/ipv6/firewall/filter/get $existingLanBypassDrop6Id src-address]] != ("!" . $lanAgentIPv6))) || (([:tostr [/ipv6/firewall/filter/get $existingLanBypassDrop6Id disabled]] != "false") && ([:tostr [/ipv6/firewall/filter/get $existingLanBypassDrop6Id disabled]] != "no"))) do={
        :error "Existing IPv6 LAN anti-bypass rule must exclude only the Agent ULA source and match the detected IPv6 WAN."
    }
}
:set existingLanRouterAddressId [/ip/address/find where interface=$lanBridgeName and address=$lanRouterAddress]
:local existingLanRouterAddressAnyId [/ip/address/find where address=$lanRouterAddress]
:if (([:len $existingLanRouterAddressAnyId] > 0) && ([:len $existingLanRouterAddressId] = 0)) do={ :error ("RouterOS LAN gateway address exists outside " . $lanBridgeName . ".") }
:if ([:len $existingLanRouterAddressId] > 1) do={ :error "Multiple RouterOS LAN gateway addresses found." }
:set existingLanRouterAddress6Id [/ipv6/address/find where interface=$lanBridgeName and address=$lanRouterAddress6]
:local existingLanRouterAddress6AnyId [/ipv6/address/find where address=$lanRouterAddress6]
:if (([:len $existingLanRouterAddress6AnyId] > 0) && ([:len $existingLanRouterAddress6Id] = 0)) do={ :error ("RouterOS LAN IPv6 gateway address exists outside " . $lanBridgeName . ".") }
:if ([:len $existingLanRouterAddress6Id] > 1) do={ :error "Multiple RouterOS LAN IPv6 gateway addresses found." }
:set existingLanNDId [/ipv6/nd/find where comment=$lanNDComment]
:if ([:len $existingLanNDId] > 1) do={ :error "Multiple S5M LAN IPv6 ND/RDNSS entries found." }
:set existingLanIPv6LocalAddressIds [/ipv6/firewall/address-list/find where list=$lanIPv6LocalAddressList]
:foreach addressListId in=$existingLanIPv6LocalAddressIds do={
    :if ([/ipv6/firewall/address-list/get $addressListId comment] != $lanIPv6LocalAddressComment) do={
        :error ("IPv6 local-prefix address-list name is already used by a non-S5M entry: " . $lanIPv6LocalAddressList)
    }
}
:if ([:len $existingLanNDId] = 0) do={
    :local existingBridgeND [/ipv6/nd/find where interface=$lanBridgeName]
    :if ([:len $existingBridgeND] > 0) do={ :error "An administrator-owned IPv6 ND entry already exists on the S5M LAN bridge; add the Agent RDNSS address manually before rerunning." }
} else={
    :if (([/ipv6/nd/get $existingLanNDId interface] != $lanBridgeName) || ([:tostr [/ipv6/nd/get $existingLanNDId dns]] != $lanAgentIPv6) || ([:tostr [/ipv6/nd/get $existingLanNDId advertise-dns]] != "yes")) do={
        :error "Existing S5M IPv6 ND entry does not advertise the Agent ULA as RDNSS."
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
:set existingPbrAgentRoute6Id [/ipv6/route/find where comment=$pbrRoute6Comment]
:set existingPbrBlackholeRoute6Id [/ipv6/route/find where comment=$pbrBlackhole6Comment]
:set existingPbrMangle6Id [/ipv6/firewall/mangle/find where comment=$pbrMangle6Comment]
:set existingPbrInvalidFilter6Id [/ipv6/firewall/filter/find where comment=$pbrInvalidFilter6Comment]
:set existingPbrAcceptFilter6Id [/ipv6/firewall/filter/find where comment=$pbrAcceptFilter6Comment]
:set existingAgentEgress6Id [/ipv6/firewall/filter/find where comment=$agentEgress6Comment]
:set existingAgentNat6Id [/ipv6/firewall/nat/find where comment=$agentNat6Comment]
:if (([:len $existingPbrAgentRoute6Id] > 1) || ([:len $existingPbrBlackholeRoute6Id] > 1)) do={ :error "Duplicate S5M IPv6 PBR route ownership markers found." }
:if (([:len $existingPbrMangle6Id] > 1) || ([:len $existingPbrInvalidFilter6Id] > 1) || ([:len $existingPbrAcceptFilter6Id] > 1)) do={ :error "Duplicate S5M IPv6 PBR mangle/filter ownership markers found." }
:if (([:len $existingAgentEgress6Id] > 1) || ([:len $existingAgentNat6Id] > 1)) do={ :error "Duplicate S5M IPv6 Agent egress/NAT ownership markers found." }
:if ([:len $existingPbrTableId] > 1) do={ :error "Multiple S5M PBR routing tables found; refusing ambiguous reuse." }
:if ([:len $existingPbrAgentRouteId] > 1) do={ :error "Multiple S5M Agent default routes found; refusing ambiguous reuse." }
:if ([:len $existingPbrBlackholeRouteId] > 1) do={ :error "Multiple S5M PBR blackhole routes found; refusing ambiguous reuse." }
:if ([:len $existingPbrTableId] = 0) do={
    :if (([:len $existingPbrAgentRouteId] > 0) || ([:len $existingPbrBlackholeRouteId] > 0) || ([:len $existingPbrAgentRoute6Id] > 0) || ([:len $existingPbrBlackholeRoute6Id] > 0)) do={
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
    # RouterOS 7.25.x may normalize gateway=192.168.16.254@main to
    # gateway=192.168.16.254 on readback. Accept only these two exact forms.
    :local existingAgentGateway [:tostr [/ip/route/get $existingPbrAgentRouteId gateway]]
    :local existingAgentDst [:tostr [/ip/route/get $existingPbrAgentRouteId dst-address]]
    :local existingAgentTable [:tostr [/ip/route/get $existingPbrAgentRouteId routing-table]]
    :local existingAgentCheckGateway [:tostr [/ip/route/get $existingPbrAgentRouteId check-gateway]]
    :local existingAgentDistance [:tostr [/ip/route/get $existingPbrAgentRouteId distance]]
    :local existingAgentDisabled [:tostr [/ip/route/get $existingPbrAgentRouteId disabled]]
    :if (($existingAgentDst != "0.0.0.0/0") || (($existingAgentGateway != $lanAgentIPv4) && ($existingAgentGateway != ($lanAgentIPv4 . "@main"))) || ($existingAgentTable != $pbrTable) || ($existingAgentCheckGateway != "arp") || ($existingAgentDistance != "1") || (($existingAgentDisabled = "yes") || ($existingAgentDisabled = "true"))) do={
        :error ("Existing S5M Agent default route does not match the exact fail-closed FIB design: dst=" . $existingAgentDst . "; gateway=" . $existingAgentGateway . "; table=" . $existingAgentTable . "; check-gateway=" . $existingAgentCheckGateway . "; distance=" . $existingAgentDistance . "; disabled=" . $existingAgentDisabled)
    }
    :local existingBlackholeDst [:tostr [/ip/route/get $existingPbrBlackholeRouteId dst-address]]
    :local existingBlackholeType [:tostr [/ip/route/get $existingPbrBlackholeRouteId blackhole]]
    :local existingBlackholeTable [:tostr [/ip/route/get $existingPbrBlackholeRouteId routing-table]]
    :local existingBlackholeDistance [:tostr [/ip/route/get $existingPbrBlackholeRouteId distance]]
    :local existingBlackholeDisabled [:tostr [/ip/route/get $existingPbrBlackholeRouteId disabled]]
    :if (($existingBlackholeDst != "0.0.0.0/0") || (($existingBlackholeType != "true") && ($existingBlackholeType != "yes")) || ($existingBlackholeTable != $pbrTable) || ($existingBlackholeDistance != "254") || (($existingBlackholeDisabled = "yes") || ($existingBlackholeDisabled = "true"))) do={
        :error ("Existing S5M PBR blackhole route does not match the exact fail-closed design: dst=" . $existingBlackholeDst . "; blackhole=" . $existingBlackholeType . "; table=" . $existingBlackholeTable . "; distance=" . $existingBlackholeDistance . "; disabled=" . $existingBlackholeDisabled)
    }
}
:if ([:len $existingPbrTableId] = 1) do={
    :if (([:len $existingPbrAgentRoute6Id] != 1) || ([:len $existingPbrBlackholeRoute6Id] != 1)) do={
        :error "Existing S5M PBR table lacks the complete IPv6 primary/blackhole route pair."
    }
    :local existingV6Routes [/ipv6/route/find where routing-table=$pbrTable]
    :if ([:len $existingV6Routes] != 2) do={ :error "Existing S5M PBR table contains non-S5M IPv6 routes; refusing reuse." }
    :local existingAgent6Dst [:tostr [/ipv6/route/get $existingPbrAgentRoute6Id dst-address]]
    :local existingAgent6Gateway [:tostr [/ipv6/route/get $existingPbrAgentRoute6Id gateway]]
    :local existingAgent6Table [:tostr [/ipv6/route/get $existingPbrAgentRoute6Id routing-table]]
    :local existingAgent6Distance [:tostr [/ipv6/route/get $existingPbrAgentRoute6Id distance]]
    :local existingAgent6CheckGateway [:tostr [/ipv6/route/get $existingPbrAgentRoute6Id check-gateway]]
    :if (($existingAgent6Dst != "::/0") || (($existingAgent6Gateway != $lanAgentIPv6) && ($existingAgent6Gateway != ($lanAgentIPv6 . "@main"))) || ($existingAgent6Table != $pbrTable) || ($existingAgent6Distance != "1") || ($existingAgent6CheckGateway != "ping")) do={
        :error "Existing S5M IPv6 Agent default route differs from the required ULA next-hop policy."
    }
    :local existingBlackhole6Dst [:tostr [/ipv6/route/get $existingPbrBlackholeRoute6Id dst-address]]
    :local existingBlackhole6Type [:tostr [/ipv6/route/get $existingPbrBlackholeRoute6Id blackhole]]
    :local existingBlackhole6Table [:tostr [/ipv6/route/get $existingPbrBlackholeRoute6Id routing-table]]
    :local existingBlackhole6Distance [:tostr [/ipv6/route/get $existingPbrBlackholeRoute6Id distance]]
    :if (($existingBlackhole6Dst != "::/0") || (($existingBlackhole6Type != "true") && ($existingBlackhole6Type != "yes")) || ($existingBlackhole6Table != $pbrTable) || ($existingBlackhole6Distance != "254")) do={
        :error "Existing S5M IPv6 blackhole route differs from the required fail-closed policy."
    }
}
:set existingPbrMangleId [/ip/firewall/mangle/find where comment=$pbrMangleComment]
:set existingPbrInvalidFilterId [/ip/firewall/filter/find where comment=$pbrInvalidFilterComment]
:set existingPbrAcceptFilterId [/ip/firewall/filter/find where comment=$pbrAcceptFilterComment]
:if (([:len $existingPbrMangleId] > 1) || ([:len $existingPbrInvalidFilterId] > 1) || ([:len $existingPbrAcceptFilterId] > 1)) do={
    :error "Duplicate S5M PBR mangle/filter ownership markers found; refusing ambiguous reuse."
}
:if ([:len $existingPbrMangleId] = 1) do={
    # RouterOS 7.25.x reads a typed IPv4 /32 src-address back without /32.
    # Normalize typed fields before comparison and accept only the two exact
    # representations of the Agent-source exclusion.
    :local existingMangleChain [:tostr [/ip/firewall/mangle/get $existingPbrMangleId chain]]
    :local existingMangleAction [:tostr [/ip/firewall/mangle/get $existingPbrMangleId action]]
    :local existingMangleInInterface [:tostr [/ip/firewall/mangle/get $existingPbrMangleId in-interface]]
    :local existingMangleSrcAddress [:tostr [/ip/firewall/mangle/get $existingPbrMangleId src-address]]
    :local existingMangleDstAddress [:tostr [/ip/firewall/mangle/get $existingPbrMangleId dst-address]]
    :local existingMangleDstAddressType [:tostr [/ip/firewall/mangle/get $existingPbrMangleId dst-address-type]]
    :local existingMangleRoutingMark [:tostr [/ip/firewall/mangle/get $existingPbrMangleId new-routing-mark]]
    :local existingManglePassthrough [:tostr [/ip/firewall/mangle/get $existingPbrMangleId passthrough]]
    :local existingMangleDisabled [:tostr [/ip/firewall/mangle/get $existingPbrMangleId disabled]]
    :if (($existingMangleChain != "prerouting") || ($existingMangleAction != "mark-routing") || ($existingMangleInInterface != $lanBridgeName) || (($existingMangleSrcAddress != ("!" . $lanAgentIPv4)) && ($existingMangleSrcAddress != ("!" . $lanAgentIPv4 . "/32"))) || ($existingMangleDstAddress != ("!" . $lanSubnet)) || ($existingMangleDstAddressType != "unicast") || ($existingMangleRoutingMark != $pbrTable) || (($existingManglePassthrough != "false") && ($existingManglePassthrough != "no")) || (($existingMangleDisabled = "yes") || ($existingMangleDisabled = "true"))) do={
        :error ("Existing S5M PBR mangle rule differs from the required LAN IPv4 unicast handoff: chain=" . $existingMangleChain . "; action=" . $existingMangleAction . "; in-interface=" . $existingMangleInInterface . "; src-address=" . $existingMangleSrcAddress . "; dst-address=" . $existingMangleDstAddress . "; dst-address-type=" . $existingMangleDstAddressType . "; new-routing-mark=" . $existingMangleRoutingMark . "; passthrough=" . $existingManglePassthrough . "; disabled=" . $existingMangleDisabled)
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
:if ([:len $existingPbrMangle6Id] = 1) do={
    :local m6Chain [:tostr [/ipv6/firewall/mangle/get $existingPbrMangle6Id chain]]
    :local m6Action [:tostr [/ipv6/firewall/mangle/get $existingPbrMangle6Id action]]
    :local m6In [:tostr [/ipv6/firewall/mangle/get $existingPbrMangle6Id in-interface]]
    :local m6Src [:tostr [/ipv6/firewall/mangle/get $existingPbrMangle6Id src-address]]
    :local m6DstList [:tostr [/ipv6/firewall/mangle/get $existingPbrMangle6Id dst-address-list]]
    :local m6Type [:tostr [/ipv6/firewall/mangle/get $existingPbrMangle6Id dst-address-type]]
    :local m6Mark [:tostr [/ipv6/firewall/mangle/get $existingPbrMangle6Id new-routing-mark]]
    :local m6Pass [:tostr [/ipv6/firewall/mangle/get $existingPbrMangle6Id passthrough]]
    :if (($m6Chain != "prerouting") || ($m6Action != "mark-routing") || ($m6In != $lanBridgeName) || (($m6Src != ("!" . $lanAgentIPv6)) && ($m6Src != ("!" . $lanAgentIPv6 . "/128"))) || ($m6DstList != ("!" . $lanIPv6LocalAddressList)) || ($m6Type != "unicast") || ($m6Mark != $pbrTable) || (($m6Pass != "false") && ($m6Pass != "no"))) do={
        :error "Existing S5M IPv6 mangle rule differs from the required advertised-prefix-excluding PBR policy."
    }
}
:if ([:len $existingPbrInvalidFilter6Id] = 1) do={
    :if (([/ipv6/firewall/filter/get $existingPbrInvalidFilter6Id chain] != "forward") || ([/ipv6/firewall/filter/get $existingPbrInvalidFilter6Id action] != "drop") || ([/ipv6/firewall/filter/get $existingPbrInvalidFilter6Id routing-mark] != $pbrTable) || ([/ipv6/firewall/filter/get $existingPbrInvalidFilter6Id connection-state] != "invalid")) do={
        :error "Existing S5M IPv6 PBR invalid-drop rule differs from the required policy."
    }
}
:if ([:len $existingPbrAcceptFilter6Id] = 1) do={
    :if (([/ipv6/firewall/filter/get $existingPbrAcceptFilter6Id chain] != "forward") || ([/ipv6/firewall/filter/get $existingPbrAcceptFilter6Id action] != "accept") || ([/ipv6/firewall/filter/get $existingPbrAcceptFilter6Id routing-mark] != $pbrTable) || ([/ipv6/firewall/filter/get $existingPbrAcceptFilter6Id in-interface] != $lanBridgeName) || ([/ipv6/firewall/filter/get $existingPbrAcceptFilter6Id out-interface] != $lanBridgeName)) do={
        :error "Existing S5M IPv6 PBR Agent-handoff rule differs from the required policy."
    }
}
:if ([:len $existingAgentEgress6Id] = 1) do={
    :if (([/ipv6/firewall/filter/get $existingAgentEgress6Id chain] != "forward") || ([/ipv6/firewall/filter/get $existingAgentEgress6Id action] != "accept") || (([:tostr [/ipv6/firewall/filter/get $existingAgentEgress6Id src-address]] != $lanAgentIPv6) && ([:tostr [/ipv6/firewall/filter/get $existingAgentEgress6Id src-address]] != ($lanAgentIPv6 . "/128"))) || ([/ipv6/firewall/filter/get $existingAgentEgress6Id out-interface] != $wanInterface6)) do={
        :error "Existing S5M IPv6 Agent egress rule differs from the exact Agent ULA/WAN policy."
    }
}
:if ([:len $existingAgentNat6Id] = 1) do={
    :if (([/ipv6/firewall/nat/get $existingAgentNat6Id chain] != "srcnat") || ([/ipv6/firewall/nat/get $existingAgentNat6Id action] != "masquerade") || (([:tostr [/ipv6/firewall/nat/get $existingAgentNat6Id src-address]] != $lanAgentIPv6) && ([:tostr [/ipv6/firewall/nat/get $existingAgentNat6Id src-address]] != ($lanAgentIPv6 . "/128"))) || ([/ipv6/firewall/nat/get $existingAgentNat6Id out-interface] != $wanInterface6)) do={
        :error "Existing S5M IPv6 Agent source NAT differs from the exact Agent ULA/WAN policy."
    }
}
# Refuse overlapping administrator policy-routing rules. Global mark-routing
# rules and rules matching this LAN bridge could compete with the S5M table.
# Apply the same overlap guard to IPv6 routing marks.
:foreach ruleId in=[/ipv6/firewall/mangle/find where chain=prerouting and action=mark-routing] do={
    :local ruleDisabled [:tostr [/ipv6/firewall/mangle/get $ruleId disabled]]
    :local ruleComment [:tostr [/ipv6/firewall/mangle/get $ruleId comment]]
    :local ruleInterface [:tostr [/ipv6/firewall/mangle/get $ruleId in-interface]]
    :if ((($ruleDisabled = "false") || ($ruleDisabled = "no")) && ($ruleComment != $pbrMangle6Comment) && (($ruleInterface = "") || ($ruleInterface = $lanBridgeName))) do={
        :error ("Conflicting administrator IPv6 prerouting mark-routing rule found (comment=" . $ruleComment . ", in-interface=" . $ruleInterface . "); resolve it before enabling S5M IPv6 LAN handoff.")
    }
}
:foreach ruleId in=[/ip/firewall/mangle/find where chain=prerouting and action=mark-routing] do={
    :local ruleDisabled [:tostr [/ip/firewall/mangle/get $ruleId disabled]]
    :local ruleComment [:tostr [/ip/firewall/mangle/get $ruleId comment]]
    :local ruleInterface [:tostr [/ip/firewall/mangle/get $ruleId in-interface]]
    :if ((($ruleDisabled = "false") || ($ruleDisabled = "no")) && ($ruleComment != $pbrMangleComment) && (($ruleInterface = "") || ($ruleInterface = $lanBridgeName))) do={
        :error ("Conflicting administrator prerouting mark-routing rule found (comment=" . $ruleComment . ", in-interface=" . $ruleInterface . "); resolve it before enabling S5M LAN handoff.")
    }
}
:set existingMountId [/container/mounts/find where list=$mountList]
:set existingAgentEgressId [/ip/firewall/filter/find where comment="S5M-Agent F Agent WAN egress"]
:if ([:len $existingAgentEgressId] > 1) do={ :error "Duplicate S5M-Agent egress allow rules found." }
:if ([:len $existingAgentEgressId] = 1) do={
    # RouterOS may normalize a typed IPv4 /32 firewall address on readback.
    :local existingEgressChain [:tostr [/ip/firewall/filter/get $existingAgentEgressId chain]]
    :local existingEgressAction [:tostr [/ip/firewall/filter/get $existingAgentEgressId action]]
    :local existingEgressSrcAddress [:tostr [/ip/firewall/filter/get $existingAgentEgressId src-address]]
    :local existingEgressOutInterface [:tostr [/ip/firewall/filter/get $existingAgentEgressId out-interface]]
    :local existingEgressDisabled [:tostr [/ip/firewall/filter/get $existingAgentEgressId disabled]]
    :if (($existingEgressChain != "forward") || ($existingEgressAction != "accept") || (($existingEgressSrcAddress != $lanAgentIPv4) && ($existingEgressSrcAddress != ($lanAgentIPv4 . "/32"))) || ($existingEgressOutInterface != $wanInterface) || (($existingEgressDisabled != "false") && ($existingEgressDisabled != "no"))) do={
        :error ("Existing Agent WAN egress rule does not match the exact Agent source/interface policy: chain=" . $existingEgressChain . "; action=" . $existingEgressAction . "; src-address=" . $existingEgressSrcAddress . "; out-interface=" . $existingEgressOutInterface . "; disabled=" . $existingEgressDisabled)
    }
}
:set existingAgentNatId [/ip/firewall/nat/find where comment="S5M-Agent F Agent WAN source NAT"]
:if ([:len $existingAgentNatId] > 1) do={ :error "Duplicate S5M-Agent WAN source NAT rules found; refusing ambiguous reuse." }
:if ([:len $existingAgentNatId] = 1) do={
    :local existingAgentNatChain [:tostr [/ip/firewall/nat/get $existingAgentNatId chain]]
    :local existingAgentNatAction [:tostr [/ip/firewall/nat/get $existingAgentNatId action]]
    :local existingAgentNatSrc [:tostr [/ip/firewall/nat/get $existingAgentNatId src-address]]
    :local existingAgentNatOut [:tostr [/ip/firewall/nat/get $existingAgentNatId out-interface]]
    :local existingAgentNatDisabled [:tostr [/ip/firewall/nat/get $existingAgentNatId disabled]]
    :if (($existingAgentNatChain != "srcnat") || ($existingAgentNatAction != "masquerade") || (($existingAgentNatSrc != $lanAgentIPv4) && ($existingAgentNatSrc != ($lanAgentIPv4 . "/32"))) || ($existingAgentNatOut != $wanInterface) || (($existingAgentNatDisabled != "false") && ($existingAgentNatDisabled != "no"))) do={
        :error ("Existing Agent source NAT does not match the exact Agent/WAN policy: chain=" . $existingAgentNatChain . "; action=" . $existingAgentNatAction . "; src-address=" . $existingAgentNatSrc . "; out-interface=" . $existingAgentNatOut . "; disabled=" . $existingAgentNatDisabled)
    }
}
# Do not silently claim a LAN address already used by a RouterOS interface,
# DHCP lease, or observed ARP neighbor.
:local lanContainerIP [:toip [:pick $lanContainerAddress 0 [:find $lanContainerAddress "/"]]]
:if ([:typeof $lanContainerIP] != "ip") do={ :error ("Invalid LAN Agent address: " . $lanContainerAddress) }
:if ([:len [/ip/address/find where address=$lanAgentIPv4Address]] > 0) do={
    :error ("LAN Agent IPv4 address is already configured on RouterOS: " . $lanAgentIPv4)
}
:if ([:len [/ip/dhcp-server/lease/find where address=$lanContainerIP]] > 0) do={
    :error ("LAN Agent address is already present in a DHCP lease: " . $lanContainerIP)
}
:local existingLanArpIds [/ip/arp/find where address=$lanContainerIP]
:foreach existingLanArpId in=$existingLanArpIds do={
    :local existingLanArpInterface [:tostr [/ip/arp/get $existingLanArpId interface]]
    :local existingLanArpStatus [:tostr [/ip/arp/get $existingLanArpId status]]
    :local existingLanArpMac [:tostr [/ip/arp/get $existingLanArpId mac-address]]
    :local existingLanArpOwnedByAgent false
    # A resolved ARP entry is reusable only when its MAC is exactly the
    # container-side MAC of the already-verified S5M VETH/container pair.
    # Never infer ownership from the bridge name or IP address alone.
    :if (($existingLanArpInterface = $lanBridgeName) && ($existingLanArpStatus = "reachable") && ($existingLanArpMac != "") && ([:len $existingContainerId] = 1) && ([:len $existingLanVethId] = 1) && ([:len $existingLanBridgePortId] = 1)) do={
        :local arpContainerInterface [:tostr [/container/get $existingContainerId interface]]
        :local arpContainerMac [:tostr [/interface/veth/get $existingLanVethId container-mac-address]]
        :local arpVethAddress [:tostr [/interface/veth/get $existingLanVethId address]]
        :local arpVethGateway [:tostr [/interface/veth/get $existingLanVethId gateway]]
        :local arpVethComment [:tostr [/interface/veth/get $existingLanVethId comment]]
        :local arpBridgePortComment [:tostr [/interface/bridge/port/get $existingLanBridgePortId comment]]
        :if (($arpContainerInterface = $lanVethName) && ($arpContainerMac = $existingLanArpMac) && ($arpVethAddress = $lanContainerAddress) && ($arpVethGateway = $lanRouterIPv4) && ($arpVethComment = "S5M-Agent LAN VETH") && ($arpBridgePortComment = "S5M-Agent LAN bridge port")) do={
            :set existingLanArpOwnedByAgent true
            :put ("Reusing verified S5M-Agent ARP entry: address=" . $lanContainerIP . "; container-mac=" . $existingLanArpMac)
        }
    }
    # Before the Agent exists, only MAC-less unresolved neighbors on the
    # managed bridge are tolerated. All other unresolved/resolved entries
    # must be proven to belong to the exact existing Agent pair above.
    :local arpIsUnresolved (($existingLanArpInterface = $lanBridgeName) && (($existingLanArpStatus = "failed") || ($existingLanArpStatus = "incomplete")) && ($existingLanArpMac = ""))
    :if ((!$arpIsUnresolved) && (!$existingLanArpOwnedByAgent)) do={
        :error ("LAN Agent address has a conflicting ARP entry: interface=" . $existingLanArpInterface . "; status=" . $existingLanArpStatus . "; mac-address=" . $existingLanArpMac . "; address=" . $lanContainerIP . "; existing-agent-ownership=" . $existingLanArpOwnedByAgent)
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

:log info ("S5M-Agent RouterOS dev install starting; RouterOS=" . $currentVersion . "; architecture=" . $architecture . "; image=" . $image)

# Create persistent data and temporary directories first.
# RouterOS creates root-dir itself during /container/add, so only its parent is created here.
# Existing persistent data directories are reused; same-named regular files are never overwritten.
:local containerId ""
:local containerAddId ""
:local containerAddError ""
:local mountAddId ""
:local mountAddError ""
:local installLockOwned false
:global s5mAgentRouterOSInstallLock
:local previousTmpdir [/container/config/get value-name=tmpdir]

:onerror installError in={
:if ($s5mAgentRouterOSInstallLock = true) do={
    :error "Another S5M-Agent RouterOS installation is marked active. First verify /system/script/job/print detail shows no running installer job; only then clear the stale global lock with :global s5mAgentRouterOSInstallLock; :set s5mAgentRouterOSInstallLock false. Do not clear it while an installer job is active."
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

# Create the dedicated logical LAN bridge. Physical ports are deliberately left untouched;
# the administrator must explicitly attach intended LAN port(s) after installation.
:if ([:len $existingLanBridgeId] = 0) do={
    /interface/bridge/add name=$lanBridgeName comment=$lanBridgeComment
    :set existingLanBridgeId [/interface/bridge/find where name=$lanBridgeName]
}
# Single Agent VETH on the installer-created LAN bridge.
:if ([:len $existingLanVethId] = 0) do={
    /interface/veth/add name=$lanVethName address=$lanContainerAddress gateway=$lanRouterIPv4 gateway6=$lanRouterIPv6 comment="S5M-Agent LAN VETH"
}
:if ([:len $existingLanBridgePortId] = 0) do={
    /interface/bridge/port/add bridge=$lanBridgeName interface=$lanVethName comment="S5M-Agent LAN bridge port"
}
:if ([:len $existingLanRouterAddressId] = 0) do={
    /ip/address/add address=$lanRouterAddress interface=$lanBridgeName comment="S5M-Agent F LAN gateway"
}
:if ([:len $existingLanRouterAddress6Id] = 0) do={
    /ipv6/address/add address=$lanRouterAddress6 interface=$lanBridgeName advertise=yes comment=$lanIPv6GatewayComment
}
:if ([:len $existingLanNDId] = 0) do={
    /ipv6/nd/add interface=$lanBridgeName dns=$lanAgentIPv6 advertise-dns=yes comment=$lanNDComment
}
# Exclude every currently advertised LAN prefix (ULA and any delegated GUA)
# from IPv6 PBR so local east-west traffic remains on the LAN.
:foreach addressListId in=[/ipv6/firewall/address-list/find where comment=$lanIPv6LocalAddressComment] do={
    /ipv6/firewall/address-list/remove $addressListId
}
:foreach lanAddressId in=[/ipv6/address/find where interface=$lanBridgeName and advertise=yes] do={
    :local lanAdvertisedPrefix [:tostr [/ipv6/address/get $lanAddressId address]]
    :if ([:len $lanAdvertisedPrefix] > 0) do={
        /ipv6/firewall/address-list/add list=$lanIPv6LocalAddressList address=$lanAdvertisedPrefix comment=$lanIPv6LocalAddressComment
    }
}
# Allow Agent-originated WAN traffic and exclude Agent source from PBR.
:if ([:len $existingAgentEgressId] = 0) do={
    /ip/firewall/filter/add chain=forward action=accept src-address=($lanAgentIPv4 . "/32") out-interface=$wanInterface comment="S5M-Agent F Agent WAN egress"
}
:set existingAgentEgressId [/ip/firewall/filter/find where comment="S5M-Agent F Agent WAN egress"]
# Only Agent-originated traffic is source-NATed. LAN client packets retain their
# original source through the LAN->Agent PBR/TUN handoff and are never masqueraded here.
:if ([:len $existingAgentNatId] = 0) do={
    /ip/firewall/nat/add chain=srcnat action=masquerade src-address=($lanAgentIPv4 . "/32") out-interface=$wanInterface comment="S5M-Agent F Agent WAN source NAT"
}
:set existingAgentNatId [/ip/firewall/nat/find where comment="S5M-Agent F Agent WAN source NAT"]
:if ([:len $existingAgentEgress6Id] = 0) do={
    /ipv6/firewall/filter/add chain=forward action=accept src-address=($lanAgentIPv6 . "/128") out-interface=$wanInterface6 comment=$agentEgress6Comment
}
:set existingAgentEgress6Id [/ipv6/firewall/filter/find where comment=$agentEgress6Comment]
:if ([:len $existingAgentNat6Id] = 0) do={
    /ipv6/firewall/nat/add chain=srcnat action=masquerade src-address=($lanAgentIPv6 . "/128") out-interface=$wanInterface6 comment=$agentNat6Comment
}
:set existingAgentNat6Id [/ipv6/firewall/nat/find where comment=$agentNat6Comment]
:local agentNat6Order [/ipv6/firewall/nat/find]
:local agentNat6Position [:find $agentNat6Order $existingAgentNat6Id]
:if ([:typeof $agentNat6Position] = "nil") do={ :error "S5M IPv6 Agent source NAT position could not be resolved." }
:if ($agentNat6Position > 0) do={ /ipv6/firewall/nat/move $existingAgentNat6Id destination=0 }
:if ([:len $existingAgentNatId] != 1) do={ :error "S5M-Agent WAN source NAT was not created as exactly one owned rule." }
:local agentNatOrder [/ip/firewall/nat/find]
:local agentNatPosition [:find $agentNatOrder $existingAgentNatId]
:if ([:typeof $agentNatPosition] = "nil") do={ :error "S5M-Agent WAN source NAT position could not be resolved." }
:if ($agentNatPosition > 0) do={ /ip/firewall/nat/move $existingAgentNatId destination=0 }
:if ([:len $existingLanBypassDropId] = 0) do={
    /ip/firewall/filter/add chain=forward action=drop in-interface=$lanBridgeName src-address=("!" . $lanAgentIPv4 . "/32") out-interface=$wanInterface comment=$lanBypassComment
} else={ :log info "Existing S5M-Agent LAN anti-bypass rule will be ordered with the other IPv4 filter rules." }
:if ([:len $existingLanBypassDrop6Id] = 0) do={
    /ipv6/firewall/filter/add chain=forward action=drop in-interface=$lanBridgeName src-address=("!" . $lanAgentIPv6 . "/128") out-interface=$wanInterface6 comment=$lanBypassComment
}
:set existingLanBypassDrop6Id [/ipv6/firewall/filter/find where comment=$lanBypassComment]
:if ([:len $existingLanBypassDrop6Id] = 0) do={
    :error "S5M-Agent IPv6 LAN anti-bypass rule was not visible after creation."
}
:log info "Verified IPv6 F-scheme LAN anti-bypass rule ownership and source exclusion."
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
:if ([:len $existingPbrAgentRoute6Id] = 0) do={
    /ipv6/route/add dst-address="::/0" gateway=($lanAgentIPv6 . "@main") routing-table=$pbrTable check-gateway=ping distance=1 comment=$pbrRoute6Comment
}
:if ([:len $existingPbrBlackholeRoute6Id] = 0) do={
    /ipv6/route/add dst-address="::/0" blackhole routing-table=$pbrTable distance=254 comment=$pbrBlackhole6Comment
}
:set existingPbrMangleId [/ip/firewall/mangle/find where comment=$pbrMangleComment]
:if ([:len $existingPbrMangleId] = 0) do={
    /ip/firewall/mangle/add chain=prerouting in-interface=$lanBridgeName src-address=("!" . $lanAgentIPv4 . "/32") dst-address=("!" . $lanSubnet) dst-address-type=unicast action=mark-routing new-routing-mark=$pbrTable passthrough=no comment=$pbrMangleComment
}
:if ([:len $existingPbrMangle6Id] = 0) do={
    /ipv6/firewall/mangle/add chain=prerouting in-interface=$lanBridgeName src-address=("!" . $lanAgentIPv6 . "/128") dst-address-list=("!" . $lanIPv6LocalAddressList) dst-address-type=unicast action=mark-routing new-routing-mark=$pbrTable passthrough=no comment=$pbrMangle6Comment
}
:set existingPbrMangle6Id [/ipv6/firewall/mangle/find where comment=$pbrMangle6Comment]
:local pbrMangle6Order [/ipv6/firewall/mangle/find]
:local pbrMangle6Position [:find $pbrMangle6Order $existingPbrMangle6Id]
:if ([:typeof $pbrMangle6Position] = "nil") do={ :error "S5M IPv6 PBR mangle rule position could not be resolved." }
:if ($pbrMangle6Position > 0) do={ /ipv6/firewall/mangle/move $existingPbrMangle6Id destination=0 }
:set existingPbrMangleId [/ip/firewall/mangle/find where comment=$pbrMangleComment]
:if ([:len $existingPbrMangleId] = 0) do={
    :error "S5M-Agent IPv4 PBR mangle rule was not visible after creation."
}
:local pbrMangleOrder [/ip/firewall/mangle/find]
:local pbrManglePosition [:find $pbrMangleOrder $existingPbrMangleId]
:if ([:typeof $pbrManglePosition] = "nil") do={ :error "S5M-Agent IPv4 PBR mangle rule position could not be resolved." }
:if ($pbrManglePosition > 0) do={ /ip/firewall/mangle/move $existingPbrMangleId destination=0 }
# These filter rules must precede FastTrack and generic forward drops.
:if ([:len $existingPbrInvalidFilterId] = 0) do={
    /ip/firewall/filter/add chain=forward action=drop routing-mark=$pbrTable connection-state=invalid comment=$pbrInvalidFilterComment
}
:if ([:len $existingPbrAcceptFilterId] = 0) do={
    /ip/firewall/filter/add chain=forward action=accept routing-mark=$pbrTable in-interface=$lanBridgeName out-interface=$lanBridgeName comment=$pbrAcceptFilterComment
}
:if ([:len $existingPbrInvalidFilter6Id] = 0) do={
    /ipv6/firewall/filter/add chain=forward action=drop routing-mark=$pbrTable connection-state=invalid comment=$pbrInvalidFilter6Comment
}
:if ([:len $existingPbrAcceptFilter6Id] = 0) do={
    /ipv6/firewall/filter/add chain=forward action=accept routing-mark=$pbrTable in-interface=$lanBridgeName out-interface=$lanBridgeName comment=$pbrAcceptFilter6Comment
}
:set existingPbrInvalidFilterId [/ip/firewall/filter/find where comment=$pbrInvalidFilterComment]
:set existingPbrAcceptFilterId [/ip/firewall/filter/find where comment=$pbrAcceptFilterComment]
:local pbrInvalidOrder [/ip/firewall/filter/find]
:local pbrInvalidPosition [:find $pbrInvalidOrder $existingPbrInvalidFilterId]
:if ([:typeof $pbrInvalidPosition] = "nil") do={ :error "S5M-Agent PBR invalid filter rule position could not be resolved." }
:if ($pbrInvalidPosition > 0) do={ /ip/firewall/filter/move $existingPbrInvalidFilterId destination=0 }
:local pbrAcceptOrder [/ip/firewall/filter/find]
:local pbrAcceptPosition [:find $pbrAcceptOrder $existingPbrAcceptFilterId]
:if ([:typeof $pbrAcceptPosition] = "nil") do={ :error "S5M-Agent PBR accept filter rule position could not be resolved." }
:if ($pbrAcceptPosition != 1) do={ /ip/firewall/filter/move $existingPbrAcceptFilterId destination=1 }
:local agentEgressOrder [/ip/firewall/filter/find]
:local agentEgressPosition [:find $agentEgressOrder $existingAgentEgressId]
:if ([:typeof $agentEgressPosition] = "nil") do={ :error "S5M-Agent Agent egress filter rule position could not be resolved." }
:if ($agentEgressPosition != 2) do={ /ip/firewall/filter/move $existingAgentEgressId destination=2 }
:set existingLanBypassDropId [/ip/firewall/filter/find where comment=$lanBypassComment]
:local lanBypassOrder [/ip/firewall/filter/find]
:local lanBypassPosition [:find $lanBypassOrder $existingLanBypassDropId]
:if ([:typeof $lanBypassPosition] = "nil") do={ :error "S5M-Agent LAN anti-bypass filter rule position could not be resolved." }
:if ($lanBypassPosition != 3) do={ /ip/firewall/filter/move $existingLanBypassDropId destination=3 }
:set existingPbrInvalidFilter6Id [/ipv6/firewall/filter/find where comment=$pbrInvalidFilter6Comment]
:set existingPbrAcceptFilter6Id [/ipv6/firewall/filter/find where comment=$pbrAcceptFilter6Comment]
:set existingAgentEgress6Id [/ipv6/firewall/filter/find where comment=$agentEgress6Comment]
:set existingLanBypassDrop6Id [/ipv6/firewall/filter/find where comment=$lanBypassComment]
:local pbrInvalid6Order [/ipv6/firewall/filter/find]
:local pbrInvalid6Position [:find $pbrInvalid6Order $existingPbrInvalidFilter6Id]
:if ([:typeof $pbrInvalid6Position] = "nil") do={ :error "S5M IPv6 invalid-drop filter position could not be resolved." }
:if ($pbrInvalid6Position > 0) do={ /ipv6/firewall/filter/move $existingPbrInvalidFilter6Id destination=0 }
:local pbrAccept6Order [/ipv6/firewall/filter/find]
:local pbrAccept6Position [:find $pbrAccept6Order $existingPbrAcceptFilter6Id]
:if ([:typeof $pbrAccept6Position] = "nil") do={ :error "S5M IPv6 Agent handoff filter position could not be resolved." }
:if ($pbrAccept6Position != 1) do={ /ipv6/firewall/filter/move $existingPbrAcceptFilter6Id destination=1 }
:local agentEgress6Order [/ipv6/firewall/filter/find]
:local agentEgress6Position [:find $agentEgress6Order $existingAgentEgress6Id]
:if ([:typeof $agentEgress6Position] = "nil") do={ :error "S5M IPv6 Agent egress filter position could not be resolved." }
:if ($agentEgress6Position != 2) do={ /ipv6/firewall/filter/move $existingAgentEgress6Id destination=2 }
:local lanBypass6Order [/ipv6/firewall/filter/find]
:local lanBypass6Position [:find $lanBypass6Order $existingLanBypassDrop6Id]
:if ([:typeof $lanBypass6Position] = "nil") do={ :error "S5M IPv6 LAN anti-bypass filter position could not be resolved." }
:if ($lanBypass6Position != 3) do={ /ipv6/firewall/filter/move $existingLanBypassDrop6Id destination=3 }
:log info ("S5M IPv6 LAN PBR ready: table=" . $pbrTable . "; Agent=" . $lanAgentIPv6 . "; IPv6 WAN=" . $wanInterface6 . "; ULA route and blackhole fallback enabled.")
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
:set existingMountId [/container/mounts/find where list=$mountList]
:if ([:len $existingMountId] > 1) do={
    :error ("S5M-Agent mount registration is ambiguous: expected at most one row named " . $mountList . ", found " . [:len $existingMountId] . "; refusing to modify any mount or persistent data.")
}
:log info ("S5M-Agent mount registration preflight: list=" . $mountList . "; existing-count=" . [:len $existingMountId])
:if ([:len $existingMountId] = 0) do={
    :log info ("S5M-Agent mount registration begin: list=" . $mountList . "; source=" . $dataPath . "; destination=/data")
    :onerror mountAddError in={
        :set mountAddId [/container/mounts/add list=$mountList src=$dataPath dst="/data"]
        :log info ("S5M-Agent mount registration returned item ID: " . [:tostr $mountAddId])
    } do={
        :error ("RouterOS failed to add S5M-Agent data mount list '" . $mountList . "': " . $mountAddError . ". No existing data was removed.")
    }
} else={
    :log info "Reusing verified S5M-Agent /data mount."
}
:local verifiedMountIds [/container/mounts/find where list=$mountList]
:log info ("S5M-Agent mount registration verification: list=" . $mountList . "; visible-count=" . [:len $verifiedMountIds])
:if ([:len $verifiedMountIds] != 1) do={
    :error ("S5M-Agent mount registration verification failed: expected exactly one mount-list row named " . $mountList . ", found " . [:len $verifiedMountIds] . "; add-return-id=" . [:tostr $mountAddId] . ".")
}
:local verifiedMountId [:pick $verifiedMountIds 0]
:local verifiedMountSource [:tostr [/container/mounts/get $verifiedMountId src]]
:local expectedMountSourceNow $dataPath
:if ($storage != "") do={ :set expectedMountSourceNow ($storage . "/" . $dataPath) }
:local normalizedExpectedMountSource ("/" . $expectedMountSourceNow)
:if ((($verifiedMountSource != $expectedMountSourceNow) && ($verifiedMountSource != $normalizedExpectedMountSource)) || ([/container/mounts/get $verifiedMountId dst] != "/data")) do={
    :error ("S5M-Agent mount registration mismatch: expected src=" . $expectedMountSourceNow . " dst=/data; actual src=" . $verifiedMountSource . " dst=" . [/container/mounts/get $verifiedMountId dst] . ".")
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

# Match the stable installer’s proven /container/add argument set.
# Leave user and privileged at RouterOS defaults; do not add unverified overrides.
:if ([:len $existingContainerId] = 0) do={
    :log info ("S5M-Agent container registration begin: name=" . $containerName . "; root-dir=" . $rootPath . "; mount-list=" . $mountList . "; interface=" . $lanVethName)
    :onerror containerAddError in={
        :set containerAddId [/container/add name=$containerName remote-image=$image interface=$lanVethName root-dir=$rootPath mountlists=$mountList start-on-boot=yes logging=yes]
        :log info ("S5M-Agent container registration command returned item ID: " . [:tostr $containerAddId])
    } do={
        :put ("RouterOS /container/add failed: " . $containerAddError)
        :log error ("S5M-Agent /container/add failed: " . $containerAddError . "; root-dir=" . $rootPath . "; mount-list=" . $mountList)
        :error ("RouterOS /container/add failed: " . $containerAddError . ". No container/image/data cleanup was attempted.")
    }
    :set containerId $containerAddId
    :put ("RouterOS /container/add returned item ID: " . [:tostr $containerAddId])
    :log info ("S5M-Agent /container/add returned item ID: " . [:tostr $containerAddId])
} else={
    :set containerId $existingContainerId
    :set containerAddId $existingContainerId
    :log info "Reusing existing stopped S5M-Agent container with single LAN VETH."
}


# RouterOS may return from /container/add before the named row is visible to print.
# Confirm the row exists first; never interpret four zero lifecycle counts as success.
:local containerVisible false
:log info ("S5M-Agent container registration verification begin: name=" . $containerName . "; add-id=" . [:tostr $containerAddId])
:for attempt from=1 to=12 do={
    :local containerCount [/container/print count-only where name=$containerName]
    :put ("Container registration check (" . $attempt . "/12): name=" . $containerName . "; returned-id=" . [:tostr $containerAddId] . "; visible-count=" . $containerCount)
    :if ($containerCount > 0) do={
        :set containerVisible true
        :break
    }
    :delay 5s
}
:if (!$containerVisible) do={
    :put ("Container registration timeout: name=" . $containerName . "; /container/add returned ID=" . [:tostr $containerAddId] . "; root-dir=" . $rootPath . "; image=" . $image)
    :put "RouterOS container table at failure (full detail):"
    /container/print detail
    :put "S5M-Agent mount-list definition at failure:"
    /container/mounts/print detail where list=$mountList
    :put ("Mount list row count: " . [:len [/container/mounts/find where list=$mountList]])
    :log error ("S5M-Agent container registration timeout: name=" . $containerName . "; add-id=" . [:tostr $containerAddId] . "; root-dir=" . $rootPath)
    :error "RouterOS did not expose the container record within 60 seconds. Review the add ID, full /container/print detail, mount-list output, and RouterOS container logs; no resources or /s5m-agent/data were removed."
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

# Container health can precede RouterOS VETH/ARP route convergence.
# Keep the fail-closed blackhole enabled while waiting; never infer readiness
# from container health alone and never disable check-gateway=arp.
:local agentPbrRouteReady false
:local activeAgentPbrRoutes [/ip/route/find where comment=$pbrRouteComment and active=yes]
:local agentPbrImmediateGateway ""
:for attempt from=1 to=60 do={
    :set activeAgentPbrRoutes [/ip/route/find where comment=$pbrRouteComment and active=yes]
    :set agentPbrImmediateGateway [:tostr [/ip/route/get $existingPbrAgentRouteId immediate-gw]]
    :put ("Post-healthcheck PBR convergence check (" . $attempt . "/60): active-count=" . [:len $activeAgentPbrRoutes] . "; immediate-gw=" . $agentPbrImmediateGateway)
    :if (([:len $activeAgentPbrRoutes] = 1) && ($agentPbrImmediateGateway != "")) do={
        :set agentPbrRouteReady true
        :break
    }
    :delay 2s
}
:if (!$agentPbrRouteReady) do={
    /ip/route/print detail where comment=$pbrRouteComment
    /ip/arp/print detail where address=$lanAgentIPv4
    /interface/veth/print detail where name=$lanVethName
    /interface/bridge/port/print detail where bridge=$lanBridgeName and interface=$lanVethName
    :error ("Agent container passed its healthcheck but its PBR next-hop did not converge within 120 seconds: active-count=" . [:len $activeAgentPbrRoutes] . "; immediate-gw=" . $agentPbrImmediateGateway . ". Inspect ARP/VETH/bridge diagnostics above; fail-closed blackhole remains enabled.")
}
:put ("PBR next-hop converged: " . $agentPbrImmediateGateway)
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
    :put ("Last /container/add returned item ID: " . [:tostr $containerAddId])
    :put ("Last /container/add error: " . [:tostr $containerAddError])
    :put ("Last /container/mounts/add returned item ID: " . [:tostr $mountAddId])
    :put ("Last /container/mounts/add error: " . [:tostr $mountAddError])
    :put ("Inspect /container/print detail where name=" . $containerName)
    :put ("Inspect LAN bridge=" . $lanBridgeName . ", LAN VETH=" . $lanVethName . ", PBR table=" . $pbrTable . ", mount list=" . $mountList)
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
:put "Agent Web: http://192.168.16.254:80/"
:put "Mihomo API is internal only: 127.0.0.1:8088 (inside container)"
:local storageLabel "built-in root file store"
:if ($storage != "") do={
    :set storageLabel $storage
}
:put ("Selected storage: " . $storageLabel)
:put ("Persistent data: " . $dataPath . " -> /data")
:put "A failed attempt may leave its uniquely named image directory for diagnosis; the next run uses a new root-dir and does not overwrite it."
:put ("Network: single VETH " . $lanBridgeName . "/" . $lanVethName . " at " . $lanAgentIPv4 . "; gateway " . $lanRouterIPv4)
:put ("LAN DHCP gateway: " . $lanRouterIPv4 . "; Agent DNS: " . $lanAgentIPv4 . "; LAN client WAN bypass blocked on " . $wanInterface)