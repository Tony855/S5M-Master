# S5M-Agent RouterOS Complete Uninstaller
# Target: MikroTik RouterOS 7.25.3 (x86/AMD64 and supported architectures)
#
# Removes only resources created by scripts/install-s5m-agent-routeros.rsc:
#   - Container: s5m-agent
#   - Container mount list: s5m-agent-data
#   - Bridge ports and VLAN rows attached to br-s5m-agent
#   - VETH: veth-s5m-agent
#   - Gateway address attached to br-s5m-agent
#   - Legacy installer NAT rule: s5m-agent-routeros-nat (if present)
#   - F-scheme Agent WAN source NAT: IPv4 and IPv6 NAT66 ownership markers
#   - RouterOS dual-stack IPv4/IPv6 PBR tables, routes, mangle and forward filters
#   - Agent LAN VETH, bridge port, IPv4/IPv6 LAN addresses, RDNSS and S5M-owned anti-bypass rules
#   - Bridge: br-s5m-agent
#
# IMPORTANT:
#   - This removes the container and its configuration.
#   - The ONLY S5M-Agent filesystem data retained is /s5m-agent/data
#     (including all files and subdirectories).
#   - The exact container root-dir referenced by the removed Agent container
#     is removed after container deletion. No wildcard directory cleanup is used.
#   - Only the persistent Agent data volume is retained:
#       s5m-agent/data (or flash/s5m-agent/data when flash storage is selected).
#   - Review the resource names before running on a production router.
#
# Run:
#   /import file-name=routeros-agent-uninstall.rsc

:local containerName "s5m-agent";
:local bridgeName "br-s5m-agent";
:local vethName "veth-s5m-agent";
:local mountList "s5m-agent-data";
:local natComment "s5m-agent-routeros-nat";
:local lanBridgeName "s5m-agent-Lan";
:local lanBridgeComment "S5M-Agent LAN bridge";
:local lanPhysicalPortComment "S5M-Agent LAN physical port";
:local lanVethName "veth-s5m-lan";
:local lanBypassComment "S5M-Agent F LAN anti-bypass";
:local agentEgressComment "S5M-Agent F Agent WAN egress";
:local agentNatComment "S5M-Agent F Agent WAN source NAT";
:local lanDhcpComment "S5M-Agent F LAN DHCP network";
:local lanGatewayComment "S5M-Agent F LAN gateway"
:local lanIPv6GatewayComment "S5M-Agent F LAN IPv6 gateway"
:local lanNDComment "S5M-Agent F LAN IPv6 RDNSS"
:local lanIPv6LocalAddressComment "S5M-Agent F LAN IPv6 local prefix"
:local agentEgress6Comment "S5M-Agent F Agent WAN egress IPv6"
:local agentNat6Comment "S5M-Agent F Agent WAN source NAT IPv6"
:local pbrRoute6Comment "S5M-Agent F PBR IPv6 Agent default"
:local pbrBlackhole6Comment "S5M-Agent F PBR IPv6 fail-closed"
:local pbrMangle6Comment "S5M-Agent F PBR IPv6 LAN ingress"
:local pbrInvalidFilter6Comment "S5M-Agent F PBR IPv6 invalid drop"
:local pbrAcceptFilter6Comment "S5M-Agent F PBR IPv6 Agent handoff";
:local lanBridgePortComment "S5M-Agent LAN bridge port";
:local lanVethComment "S5M-Agent LAN VETH";
:local pbrTable "s5m-agent-lan";
:local pbrRouteComment "S5M-Agent F PBR IPv4 Agent default";
:local pbrBlackholeComment "S5M-Agent F PBR IPv4 fail-closed";
:local pbrMangleComment "S5M-Agent F PBR IPv4 LAN ingress";
:local pbrInvalidFilterComment "S5M-Agent F PBR IPv4 invalid drop";
:local pbrAcceptFilterComment "S5M-Agent F PBR IPv4 Agent handoff";
:local pbrWasOwned false;
:local errors 0;
:local rootDir "";
:local containerCount [:len [/container/find where name=$containerName]];

:if ($containerCount > 1) do={
    :error "Multiple s5m-agent containers found; refusing ambiguous cleanup.";
};

:put "================================================";
:put " S5M-Agent RouterOS Complete Uninstaller";
:put "================================================";

# 1. Stop and remove the container before removing dependencies.
:put "[1/10] Stop and remove container...";
:foreach id in=[/container/find where name=$containerName] do={
    :set rootDir [:tostr [/container/get $id root-dir]];
    # Normalize a single leading slash returned by some RouterOS builds.
    :if ([:pick $rootDir 0 1] = "/") do={
        :set rootDir [:pick $rootDir 1 [:len $rootDir]];
    };
    # The installer creates a unique containers/s5m-agent-* root-dir.
    # Support both root storage and the built-in flash/ storage layout.
    :local rootPrefix "containers/s5m-agent-";
    :local flashRootPrefix "flash/containers/s5m-agent-";
    :if (([:pick $rootDir 0 [:len $rootPrefix]] != $rootPrefix) && ([:pick $rootDir 0 [:len $flashRootPrefix]] != $flashRootPrefix)) do={
        :error ("Unexpected container root-dir '" . $rootDir . "'; refusing storage deletion.");
    };
    :local rootSuffix "";
    :if ([:pick $rootDir 0 [:len $rootPrefix]] = $rootPrefix) do={
        :set rootSuffix [:pick $rootDir [:len $rootPrefix] [:len $rootDir]];
    } else={
        :set rootSuffix [:pick $rootDir [:len $flashRootPrefix] [:len $rootDir]];
    };
    :if (([:len $rootSuffix] = 0) || ($rootSuffix ~ "[^A-Za-z0-9_-]")) do={
        :error ("Unsafe container root-dir suffix '" . $rootSuffix . "'; refusing storage deletion.");
    };

    :local runningCount [/container/print count-only where name=$containerName and running];
    :local stoppedCount [/container/print count-only where name=$containerName and stopped];

    # RouterOS 7.25.3 healthchecked containers can expose H (healthy)
    # without exposing R (running). Therefore running=0 is NOT proof
    # that the container is stopped. Only the positive S/stopped flag
    # permits removal; request stop for every other lifecycle state.
    :if ($stoppedCount = 0) do={
        :put ("Container is not confirmed stopped (running=" . $runningCount . "); sending stop request...");
        :onerror stopError in={
            /container/stop $id;
        } do={
            :put ("Stop request returned an error; polling for a confirmed stopped state: " . $stopError);
        };
    };

    # Never reuse the original item ID after a lifecycle transition. RouterOS
    # may recreate/reorder dynamic item IDs while stopping the container.
    # Re-find by the unique name on every poll and require a positive stopped
    # flag before removing either the container record or its image store.
    :local confirmedStopped false;
    :for attempt from=1 to=30 do={
        :local currentIds [/container/find where name=$containerName];
        :if ([:len $currentIds] != 1) do={
            :error "Container record disappeared or became ambiguous while waiting for stop; refusing all dependent cleanup.";
        };
        :set id ($currentIds->0);
        :local currentRootDir [:tostr [/container/get $id root-dir]];
        :if ([:pick $currentRootDir 0 1] = "/") do={
            :set currentRootDir [:pick $currentRootDir 1 [:len $currentRootDir]];
        };
        :if ($currentRootDir != $rootDir) do={
            :error "Container root-dir changed during stop; refusing to remove an unverified image store.";
        };
        :set runningCount [/container/print count-only where name=$containerName and running];
        :set stoppedCount [/container/print count-only where name=$containerName and stopped];
        :put ("Container stop convergence (" . $attempt . "/30): running=" . $runningCount . "; stopped=" . $stoppedCount . "; waiting for explicit S/stopped flag");
        :if (($stoppedCount = 1) && ($runningCount = 0)) do={
            :set confirmedStopped true;
            :break;
        };
        :delay 2s;
    };
    :if (!$confirmedStopped) do={
        /container/print detail where name=$containerName;
        :error "Container did not reach the positive stopped lifecycle flag within 60 seconds; refusing container removal, image-store deletion and all dependent cleanup.";
    };

    # Resolve the current ID one final time and re-check the positive stopped
    # state immediately before remove to close the stale-ID/race window.
    :local finalIds [/container/find where name=$containerName];
    :if ([:len $finalIds] != 1) do={
        :error "Container record is missing or ambiguous immediately before removal.";
    };
    :set id ($finalIds->0);
    :if (([/container/print count-only where name=$containerName and stopped] != 1) || ([/container/print count-only where name=$containerName and running] != 0)) do={
        :error "Container lifecycle changed before removal; refusing to remove a running or transitional container.";
    };
    /container/remove $id;
};
:if ([:len [/container/find where name=$containerName]] > 0) do={
    :put "ERROR: Container still exists. No dependent resources or storage will be removed.";
    :error "S5M-Agent container removal failed.";
};

# Remove only the exact container store discovered from the Agent container.
# The bind-mounted /s5m-agent/data directory is a different path and is never
# passed to /file/remove.
:if ([:len $rootDir] > 0) do={
    :local storeIds [/file/find where name=$rootDir];
    :if ([:len $storeIds] > 1) do={
        :error "Multiple matching container stores found; refusing ambiguous deletion.";
    };
    :if ([:len $storeIds] = 1) do={
        /file/remove ($storeIds->0);
    };
};
:if (([:len $rootDir] > 0) && ([:len [/file/find where name=$rootDir]] > 0)) do={
    :error "Agent container root-dir remains; refusing to continue cleanup.";
};

# 2. Remove the dedicated mount-list entry.
:put "[2/10] Remove container mount list...";
:foreach id in=[/container/mounts/find where list=$mountList] do={
    /container/mounts/remove $id;
};

# 3. Remove VLAN rows and ports associated with the dedicated bridge.
:put "[3/10] Remove Bridge VLAN rows and ports...";
:foreach id in=[/interface/bridge/vlan/find where bridge=$bridgeName] do={
    /interface/bridge/vlan/remove $id;
};
:foreach id in=[/interface/bridge/port/find where bridge=$bridgeName] do={
    /interface/bridge/port/remove $id;
};

# 4. Remove the dedicated VETH.
:put "[4/10] Remove VETH...";
:foreach id in=[/interface/veth/find where name=$vethName] do={
    /interface/veth/remove $id;
};

# 5. Remove gateway addresses attached to the dedicated bridge only.
:put "[5/10] Remove Bridge gateway address...";
:foreach id in=[/ip/address/find where interface=$bridgeName] do={
    /ip/address/remove $id;
};

# 6. Remove the exact NAT rule created by the installer.
:put "[6/10] Remove installer NAT rule...";
:foreach id in=[/ip/firewall/nat/find where comment=$natComment] do={
    /ip/firewall/nat/remove $id;
};
:foreach id in=[/ip/firewall/nat/find where comment=$agentNatComment] do={
    /ip/firewall/nat/remove $id;
};

# 7. Remove RouterOS IPv4 PBR resources by exact ownership markers.
# Never delete unrelated routes or a routing table that still contains user routes.
:put "[7/10] Remove S5M IPv4 PBR resources...";
:local ownedAgentRouteCount [:len [/ip/route/find where comment=$pbrRouteComment]];
:local ownedBlackholeRouteCount [:len [/ip/route/find where comment=$pbrBlackholeComment]];
:local ownedAgentRoute6Count [:len [/ipv6/route/find where comment=$pbrRoute6Comment]];
:local ownedBlackholeRoute6Count [:len [/ipv6/route/find where comment=$pbrBlackhole6Comment]];
:if (($ownedAgentRouteCount = 1) && ($ownedBlackholeRouteCount = 1) && ((($ownedAgentRoute6Count = 1) && ($ownedBlackholeRoute6Count = 1)) || (($ownedAgentRoute6Count = 0) && ($ownedBlackholeRoute6Count = 0)))) do={
    :set pbrWasOwned true;
};
:foreach id in=[/ip/firewall/mangle/find where comment=$pbrMangleComment] do={
    /ip/firewall/mangle/remove $id;
};
:foreach id in=[/ip/firewall/filter/find where comment=$pbrInvalidFilterComment] do={
    /ip/firewall/filter/remove $id;
};
:foreach id in=[/ip/firewall/filter/find where comment=$pbrAcceptFilterComment] do={
    /ip/firewall/filter/remove $id;
};
:foreach id in=[/ip/route/find where comment=$pbrRouteComment] do={
    /ip/route/remove $id;
};
:foreach id in=[/ip/route/find where comment=$pbrBlackholeComment] do={
    /ip/route/remove $id;
};
:foreach id in=[/ipv6/firewall/mangle/find where comment=$pbrMangle6Comment] do={ /ipv6/firewall/mangle/remove $id; };
:foreach id in=[/ipv6/firewall/filter/find where comment=$pbrInvalidFilter6Comment] do={ /ipv6/firewall/filter/remove $id; };
:foreach id in=[/ipv6/firewall/filter/find where comment=$pbrAcceptFilter6Comment] do={ /ipv6/firewall/filter/remove $id; };
:foreach id in=[/ipv6/route/find where comment=$pbrRoute6Comment] do={ /ipv6/route/remove $id; };
:foreach id in=[/ipv6/route/find where comment=$pbrBlackhole6Comment] do={ /ipv6/route/remove $id; };
:local pbrTableId [/routing/table/find where name=$pbrTable];
:if ([:len $pbrTableId] > 0) do={
    :local remainingPbrRoutes [/ip/route/find where routing-table=$pbrTable];
    :local remainingPbrRoutes6 [/ipv6/route/find where routing-table=$pbrTable];
    :if (($pbrWasOwned = true) && ([:len $remainingPbrRoutes] = 0) && ([:len $remainingPbrRoutes6] = 0)) do={
        /routing/table/remove $pbrTableId;
    } else={
        :put "WARNING: Reserved PBR table was retained because ownership was incomplete or unrelated routes remain.";
        :set errors ($errors + 1);
    };
};

# 8. Remove only LAN resources carrying the installer's exact ownership markers.
# The installer-created s5m-agent-Lan bridge is removed only after all owned ports are gone.
:put "[8/10] Remove S5M-owned LAN resources...";
:foreach id in=[/ip/firewall/filter/find where comment=$agentEgressComment] do={
    /ip/firewall/filter/remove $id;
};
:foreach id in=[/ipv6/firewall/filter/find where comment=$agentEgress6Comment] do={ /ipv6/firewall/filter/remove $id; };
:foreach id in=[/ipv6/firewall/nat/find where comment=$agentNat6Comment] do={ /ipv6/firewall/nat/remove $id; };
:foreach id in=[/ip/firewall/filter/find where comment=$lanBypassComment] do={
    /ip/firewall/filter/remove $id;
};
:foreach id in=[/ipv6/firewall/filter/find where comment=$lanBypassComment] do={
    /ipv6/firewall/filter/remove $id;
};
:foreach id in=[/ip/dhcp-server/network/find where comment=$lanDhcpComment] do={
    /ip/dhcp-server/network/remove $id;
};
:foreach id in=[/interface/bridge/port/find where comment=$lanPhysicalPortComment] do={
    # Ownership comment is authoritative even when RouterOS has lost the referenced Bridge ID.
    /interface/bridge/port/remove $id;
};
:foreach id in=[/interface/bridge/port/find where interface=$lanVethName and comment=$lanBridgePortComment] do={
    # Also remove an owned VETH port whose bridge reference is dangling.
    /interface/bridge/port/remove $id;
};
:foreach id in=[/ip/address/find where comment=$lanGatewayComment] do={
    # The exact S5M comment permits cleanup even if interface=*N is invalid.
    /ip/address/remove $id;
};
:foreach id in=[/ipv6/address/find where comment=$lanIPv6GatewayComment] do={ /ipv6/address/remove $id; };
:foreach id in=[/ipv6/nd/find where comment=$lanNDComment] do={ /ipv6/nd/remove $id; };
:foreach id in=[/ipv6/firewall/address-list/find where comment=$lanIPv6LocalAddressComment] do={ /ipv6/firewall/address-list/remove $id; };
:foreach id in=[/interface/veth/find where name=$lanVethName and comment=$lanVethComment] do={
    /interface/veth/remove $id;
};

# 9. Remove the installer-created LAN bridge only when no unrelated ports remain.
:if ([:len [/interface/bridge/find where name=$lanBridgeName and comment=$lanBridgeComment]] > 0) do={
    :if ([:len [/interface/bridge/port/find where bridge=$lanBridgeName]] = 0) do={
        /interface/bridge/remove [/interface/bridge/find where name=$lanBridgeName and comment=$lanBridgeComment];
    } else={
        :put ("INFO: s5m-agent-Lan retained because " . [:len [/interface/bridge/port/find where bridge=$lanBridgeName]] . " unowned bridge port(s) remain; unrelated ports are preserved.");
    };
};
# 9. Remove the legacy dedicated bridge after its ports are gone.
:put "[9/10] Remove Bridge...";
:if ([:len [/interface/bridge/port/find where bridge=$bridgeName]] > 0) do={
    :put "ERROR: Bridge still has ports; refusing to remove it.";
    :set errors ($errors + 1);
} else={
    :foreach id in=[/interface/bridge/find where name=$bridgeName] do={
        /interface/bridge/remove $id;
    };
};

# 10. Verify every resource managed by this uninstaller.
:put "[10/10] Verify cleanup...";
:if ([:len [/container/find where name=$containerName]] > 0) do={
    :put "ERROR: Container remains.";
    :set errors ($errors + 1);
};
:if ([:len [/container/mounts/find where list=$mountList]] > 0) do={
    :put "ERROR: Mount list remains.";
    :set errors ($errors + 1);
};
:if ([:len [/interface/bridge/vlan/find where bridge=$bridgeName]] > 0) do={
    :put "ERROR: Bridge VLAN rows remain.";
    :set errors ($errors + 1);
};
:if ([:len [/interface/bridge/port/find where bridge=$bridgeName]] > 0) do={
    :put "ERROR: Bridge ports remain.";
    :set errors ($errors + 1);
};
:if ([:len [/interface/veth/find where name=$vethName]] > 0) do={
    :put "ERROR: VETH remains.";
    :set errors ($errors + 1);
};
:if ([:len [/ip/address/find where interface=$bridgeName]] > 0) do={
    :put "ERROR: IP address remains on dedicated Bridge.";
    :set errors ($errors + 1);
};
:if ([:len [/ip/firewall/nat/find where comment=$natComment]] > 0) do={
    :put "ERROR: Installer NAT rule remains.";
    :set errors ($errors + 1);
};
:if ([:len [/interface/bridge/find where name=$bridgeName]] > 0) do={
    :put "ERROR: Bridge remains.";
    :set errors ($errors + 1);
};
:if ([:len [/interface/veth/find where name=$lanVethName and comment=$lanVethComment]] > 0) do={
    :put "ERROR: S5M LAN VETH remains.";
    :set errors ($errors + 1);
};
:if (([:len [/interface/bridge/port/find where comment=$lanBridgePortComment]] > 0) || ([:len [/interface/bridge/port/find where comment=$lanPhysicalPortComment]] > 0)) do={
    :put "ERROR: S5M LAN bridge ports remain.";
    :set errors ($errors + 1);
};
:if ([:len [/ip/address/find where comment=$lanGatewayComment]] > 0) do={
    :put "ERROR: S5M LAN gateway address remains.";
    :set errors ($errors + 1);
};
:local remainingLanBridgeIds [/interface/bridge/find where name=$lanBridgeName and comment=$lanBridgeComment];
:if ([:len $remainingLanBridgeIds] > 0) do={
    :local remainingLanBridgePorts [/interface/bridge/port/find where bridge=$lanBridgeName];
    :local remainingOwnedVethPorts [/interface/bridge/port/find where bridge=$lanBridgeName and comment=$lanBridgePortComment];
    :local remainingOwnedPhysicalPorts [/interface/bridge/port/find where bridge=$lanBridgeName and comment=$lanPhysicalPortComment];
    :if (([:len $remainingLanBridgePorts] > 0) && ([:len $remainingOwnedVethPorts] = 0) && ([:len $remainingOwnedPhysicalPorts] = 0)) do={
        :put ("INFO: S5M LAN bridge preserved with " . [:len $remainingLanBridgePorts] . " unowned port(s); all S5M-owned ports and dependent resources were removed.");
    } else={
        :put "ERROR: S5M LAN bridge remains with no unrelated ports or with S5M-owned ports still attached.";
        :set errors ($errors + 1);
    };
};
:if ([:len [/ip/firewall/filter/find where comment=$agentEgressComment]] > 0) do={
    :put "ERROR: S5M Agent WAN egress allow rule remains.";
    :set errors ($errors + 1);
};
:if ([:len [/ipv6/firewall/filter/find where comment=$agentEgress6Comment]] > 0) do={ :put "ERROR: S5M IPv6 Agent egress rule remains."; :set errors ($errors + 1); };
:if ([:len [/ipv6/firewall/nat/find where comment=$agentNat6Comment]] > 0) do={ :put "ERROR: S5M IPv6 Agent NAT66 rule remains."; :set errors ($errors + 1); };
:if ([:len [/ipv6/address/find where comment=$lanIPv6GatewayComment]] > 0) do={ :put "ERROR: S5M LAN IPv6 gateway address remains."; :set errors ($errors + 1); };
:if ([:len [/ipv6/nd/find where comment=$lanNDComment]] > 0) do={ :put "ERROR: S5M LAN IPv6 RDNSS entry remains."; :set errors ($errors + 1); };
:if ([:len [/ipv6/firewall/address-list/find where comment=$lanIPv6LocalAddressComment]] > 0) do={ :put "ERROR: S5M LAN IPv6 local-prefix address-list entries remain."; :set errors ($errors + 1); };
:if ([:len [/ipv6/route/find where comment=$pbrRoute6Comment]] > 0) do={ :put "ERROR: S5M IPv6 Agent default route remains."; :set errors ($errors + 1); };
:if ([:len [/ipv6/route/find where comment=$pbrBlackhole6Comment]] > 0) do={ :put "ERROR: S5M IPv6 PBR blackhole route remains."; :set errors ($errors + 1); };
:if ([:len [/ipv6/firewall/mangle/find where comment=$pbrMangle6Comment]] > 0) do={ :put "ERROR: S5M IPv6 PBR mangle rule remains."; :set errors ($errors + 1); };
:if ([:len [/ipv6/firewall/filter/find where comment=$pbrInvalidFilter6Comment]] > 0) do={ :put "ERROR: S5M IPv6 PBR invalid-drop filter remains."; :set errors ($errors + 1); };
:if ([:len [/ipv6/firewall/filter/find where comment=$pbrAcceptFilter6Comment]] > 0) do={ :put "ERROR: S5M IPv6 PBR handoff filter remains."; :set errors ($errors + 1); };
:if ([:len [/ip/firewall/nat/find where comment=$agentNatComment]] > 0) do={
    :put "ERROR: S5M Agent WAN source NAT rule remains.";
    :set errors ($errors + 1);
};
:if ([:len [/ip/firewall/filter/find where comment=$lanBypassComment]] > 0) do={
    :put "ERROR: S5M IPv4 LAN anti-bypass rule remains.";
    :set errors ($errors + 1);
};
:if ([:len [/ipv6/firewall/filter/find where comment=$lanBypassComment]] > 0) do={
    :put "ERROR: S5M IPv6 LAN anti-bypass rule remains.";
    :set errors ($errors + 1);
};
:if ([:len [/ip/dhcp-server/network/find where comment=$lanDhcpComment]] > 0) do={
    :put "ERROR: S5M-created DHCP network entry remains.";
    :set errors ($errors + 1);
};
:if ([:len [/ip/route/find where comment=$pbrRouteComment]] > 0) do={
    :put "ERROR: S5M Agent default route remains.";
    :set errors ($errors + 1);
};
:if ([:len [/ip/route/find where comment=$pbrBlackholeComment]] > 0) do={
    :put "ERROR: S5M PBR blackhole route remains.";
    :set errors ($errors + 1);
};
:if ([:len [/ip/firewall/mangle/find where comment=$pbrMangleComment]] > 0) do={
    :put "ERROR: S5M PBR mangle rule remains.";
    :set errors ($errors + 1);
};
:if ([:len [/ip/firewall/filter/find where comment=$pbrInvalidFilterComment]] > 0) do={
    :put "ERROR: S5M PBR invalid-drop filter remains.";
    :set errors ($errors + 1);
};
:if ([:len [/ip/firewall/filter/find where comment=$pbrAcceptFilterComment]] > 0) do={
    :put "ERROR: S5M PBR handoff filter remains.";
    :set errors ($errors + 1);
};
:if ([:len [/routing/table/find where name=$pbrTable]] > 0) do={
    :put "ERROR: S5M PBR routing table remains or was retained for safety.";
    :set errors ($errors + 1);
};

:put "------------------------------------------------";
:if ($errors = 0) do={
    :put "SUCCESS: All S5M-Agent configuration resources removed.";
    :put "SUCCESS: Only the persistent S5M-Agent data volume was retained.";
    :put "The exact container image/root-dir was removed; unrelated files were not targeted.";
} else={
    :put ("FAILED: " . $errors . " verification check(s) failed.");
    :error "S5M-Agent cleanup incomplete; inspect the errors above.";
};
:put "================================================";
:put "Uninstaller finished.";