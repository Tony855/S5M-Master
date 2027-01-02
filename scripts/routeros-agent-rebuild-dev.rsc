# S5M-Agent RouterOS dev image rebuild (container-only)
# Target: RouterOS 7.25.x, existing F-scheme single-VETH installation.
# Re-pulls ghcr.io/tony855/s5m-agent-routeros:dev by recreating only the
# container and its unique root-dir. The /data bind mount is never removed.
#
# PRESERVED: /s5m-agent/data, machine-id, agent.json, cache.db, mount-list,
# VETH, Bridge, PBR, NAT, DHCP, firewall rules, IPv4/IPv6 configuration.
# NOT PERFORMED: full uninstall, network migration, WAN/IPv6 changes,
# physical-port attachment, authorization reset, or RouterOS device-mode changes.
#
# Run on RouterOS Terminal:
#   /import file-name=routeros-agent-rebuild-dev.rsc
#
# This script intentionally requires the existing F dual-stack topology.
# It fails before making changes when IPv6 WAN prerequisites are absent.

:local containerName "s5m-agent"
:local image "ghcr.io/tony855/s5m-agent-routeros:dev"
:local mountList "s5m-agent-data"
:local lanBridgeName "s5m-agent-Lan"
:local lanBridgeComment "S5M-Agent LAN bridge"
:local lanVethName "veth-s5m-lan"
:local lanVethComment "S5M-Agent LAN VETH"
:local lanBridgePortComment "S5M-Agent LAN bridge port"
:local agentIPv4 "192.168.16.254"
:local agentIPv6 ""
:local containerIds [/container/find where name=$containerName]
:local mountIds [/container/mounts/find where list=$mountList]
:local bridgeIds [/interface/bridge/find where name=$lanBridgeName]
:local vethIds [/interface/veth/find where name=$lanVethName]
:local portIds [/interface/bridge/port/find where bridge=$lanBridgeName and interface=$lanVethName]

:put "================================================"
:put " S5M-Agent dev image rebuild (container only)"
:put "================================================"

# Complete read-only validation before the first mutation.
:if ([:len $containerIds] != 1) do={ :error ("Expected exactly one existing " . $containerName . " container; found " . [:len $containerIds] . ".") }
:if ([:len $mountIds] != 1) do={ :error ("Expected exactly one persistent mount list " . $mountList . "; found " . [:len $mountIds] . ".") }
:if ([:len $bridgeIds] != 1) do={ :error "Expected exactly one existing S5M LAN bridge; refusing to create or change network resources." }
:if ([:len $vethIds] != 1) do={ :error "Expected exactly one existing S5M LAN VETH; refusing to create or change network resources." }
:if ([:len $portIds] != 1) do={ :error "Expected the existing Agent VETH to be attached to s5m-agent-Lan; refusing network changes." }
:if ([/interface/bridge/get ($bridgeIds->0) comment] != $lanBridgeComment) do={ :error "Existing LAN bridge ownership marker does not match; refusing to touch it." }
:if ([/interface/veth/get ($vethIds->0) comment] != $lanVethComment) do={ :error "Existing LAN VETH ownership marker does not match; refusing to touch it." }
:if ([/interface/bridge/port/get ($portIds->0) comment] != $lanBridgePortComment) do={ :error "Existing Agent VETH bridge-port ownership marker does not match; refusing to touch it." }

:local containerId ($containerIds->0)
:local remoteImage [:tostr [/container/get $containerId remote-image]]
:local containerInterface [:tostr [/container/get $containerId interface]]
:local containerMountLists [:tostr [/container/get $containerId mountlists]]
:local containerRoot [:tostr [/container/get $containerId root-dir]]
:local containerUser [:tostr [/container/get $containerId user]]
:local containerPrivileged [:tostr [/container/get $containerId privileged]]
:local mountSource [:tostr [/container/mounts/get ($mountIds->0) src]]
:local mountDestination [:tostr [/container/mounts/get ($mountIds->0) dst]]
:local expectedMountSource "s5m-agent/data"
:local normalizedMountSource "/s5m-agent/data"

:if ($remoteImage != $image) do={ :error ("Existing container image is not the dev image: " . $remoteImage . ". No changes made.") }
:if ($containerInterface != $lanVethName) do={ :error ("Existing container interface mismatch: " . $containerInterface . ". No changes made.") }
:if ($containerMountLists != $mountList) do={ :error ("Existing container mount-list mismatch: " . $containerMountLists . ". No changes made.") }
:if (($containerUser != "") && ($containerUser != "0:0")) do={ :error ("Unexpected container user: " . $containerUser . ". No changes made.") }
:if (($containerPrivileged != "false") && ($containerPrivileged != "no")) do={ :error ("Unexpected privileged setting: " . $containerPrivileged . ". No changes made.") }
:if ((($mountSource != $expectedMountSource) && ($mountSource != $normalizedMountSource) && ($mountSource != "flash/s5m-agent/data") && ($mountSource != "/flash/s5m-agent/data")) || ($mountDestination != "/data")) do={
    :error ("Persistent data mount mismatch: src=" . $mountSource . " dst=" . $mountDestination . ". Refusing to rebuild.")
}
:if ([:len $containerRoot] = 0) do={ :error "Container root-dir is empty; refusing to guess which image storage to remove." }
:local rootPrefix "containers/s5m-agent-"
:local flashRootPrefix "flash/containers/s5m-agent-"
:if (([:pick $containerRoot 0 [:len $rootPrefix]] != $rootPrefix) && ([:pick $containerRoot 0 [:len $flashRootPrefix]] != $flashRootPrefix)) do={
    :error ("Container root-dir is outside the dedicated S5M image store: " . $containerRoot)
}
:if ([:len [/file/find where name=$mountSource and type="directory"]] = 0) do={
    :if ([:len [/file/find where name=$expectedMountSource and type="directory"]] = 0) do={
        :if ([:len [/file/find where name="flash/s5m-agent/data" and type="directory"]] = 0) do={
            :error ("Persistent data directory could not be verified for mount source " . $mountSource . ".")
        }
    }
}

# Dual-stack is an explicit F-scheme requirement. Do not infer or invent an IPv6 WAN.
:local activeIPv6DefaultRoutes [/ipv6/route/find where dst-address="::/0" and routing-table="main" and active=yes]
:if ([:len $activeIPv6DefaultRoutes] != 1) do={
    :error ("Rebuild requires exactly one active IPv6 main-table default route; found " . [:len $activeIPv6DefaultRoutes] . ". Configure/verify IPv6 WAN separately; no resources were changed.")
}
:local activeIPv4DefaultRoutes [/ip/route/find where dst-address="0.0.0.0/0" and routing-table="main" and active=yes]
:if ([:len $activeIPv4DefaultRoutes] != 1) do={
    :error ("Rebuild requires exactly one active IPv4 main-table default route; found " . [:len $activeIPv4DefaultRoutes] . ". No resources were changed.")
}

:put ("Verified image: " . $image)
:put ("Verified persistent mount: " . $mountSource . " -> /data")
:put ("Verified container image store: " . $containerRoot)
:put "Network topology and persistent data will be retained."

# Stop and wait on RouterOS lifecycle flags; do not rely on a fixed sleep.
:local stoppedCount [/container/print count-only where name=$containerName and stopped]
:local runningCount [/container/print count-only where name=$containerName and running]
:local healthyCount [/container/print count-only where name=$containerName and healthy]
:if (($runningCount > 0) || ($healthyCount > 0)) do={
    :put "Stopping the existing Agent container..."
    /container/stop $containerId
}
:local isStopped false
:for attempt from=1 to=30 do={
    :set stoppedCount [/container/print count-only where name=$containerName and stopped]
    :set runningCount [/container/print count-only where name=$containerName and running]
    :put ("Stop convergence (" . $attempt . "/30): stopped=" . $stoppedCount . "; running=" . $runningCount)
    :if (($stoppedCount = 1) && ($runningCount = 0)) do={ :set isStopped true; :break }
    :delay 2s
}
:if (!$isStopped) do={
    :put "Container state after stop timeout:"
    /container/print detail where name=$containerName
    :error "Agent did not reach the stopped state within 60 seconds. No container, image store, mount, data, or network resource was removed."
}

# Remove only the verified container record and its exact image root-dir.
# The separate bind-mounted /data directory is deliberately untouched.
:put "Removing the stopped container record..."
/container/remove $containerId
:if ([:len [/container/find where name=$containerName]] != 0) do={
    :error "Container record still exists after removal; refusing to touch image storage or persistent data."
}
:local rootIds [/file/find where name=$containerRoot]
:if ([:len $rootIds] > 1) do={ :error "Multiple image-store entries match the exact root-dir; refusing ambiguous deletion." }
:if ([:len $rootIds] = 1) do={ /file/remove ($rootIds->0) }
:if ([:len [/file/find where name=$containerRoot]] > 0) do={
    :error ("Old image store remains at " . $containerRoot . "; persistent data and network resources were retained.")
}

# Recreate under the same root-dir and mount list. /container/add pulls the
# current remote-image manifest and extracts it into the now-empty image store.
:put ("Pulling fresh image " . $image . " into the existing root-dir...")
:local newContainerId ""
:onerror addError in={
    :set newContainerId [/container/add name=$containerName remote-image=$image interface=$lanVethName root-dir=$containerRoot mountlists=$mountList start-on-boot=yes logging=yes]
} do={
    :put ("Fresh image registration failed: " . $addError)
    :error ("New container was not created. Persistent /data and all network resources remain. Inspect /container/print and RouterOS logs.")
}
:local visible false
:for attempt from=1 to=12 do={
    :if ([:len [/container/find where name=$containerName]] = 1) do={ :set visible true; :break }
    :delay 5s
}
:if (!$visible) do={ :error "New container record did not become visible within 60 seconds; persistent data and network resources remain." }
:set newContainerId [/container/find where name=$containerName]

:local pullComplete false
:for attempt from=1 to=60 do={
    :local count [/container/print count-only where name=$containerName]
    :local extracting [/container/print count-only where name=$containerName and extracting]
    :local stopped [/container/print count-only where name=$containerName and stopped]
    :local running [/container/print count-only where name=$containerName and running]
    :local starting [/container/print count-only where name=$containerName and starting]
    :local healthcheck [/container/print count-only where name=$containerName and starting-with-healthcheck]
    :local healthy [/container/print count-only where name=$containerName and healthy]
    :local unhealthy [/container/print count-only where name=$containerName and unhealthy]
    :local failed [/container/print count-only where name=$containerName and failed]
    :put ("Fresh image extraction (" . $attempt . "/60): container=" . $count . "; extracting=" . $extracting . "; stopped=" . $stopped . "; running=" . $running . "; starting=" . $starting . "; healthcheck=" . $healthcheck . "; healthy=" . $healthy . "; unhealthy=" . $unhealthy . "; failed=" . $failed)
    :if ($count = 0) do={ :error "New container record disappeared during image pull/extraction." }
    :if ($failed > 0) do={ :error "RouterOS reports fresh image pull/extraction failure; inspect container logs. Persistent data and network resources remain." }
    :if (($extracting = 0) && (($stopped > 0) || ($running > 0) || ($starting > 0) || ($healthcheck > 0) || ($healthy > 0) || ($unhealthy > 0))) do={ :set pullComplete true; :break }
    :delay 10s
}
:if (!$pullComplete) do={ :error "Fresh image pull/extraction timed out after 10 minutes; inspect /container/print detail and logs." }

:set stoppedCount [/container/print count-only where name=$containerName and stopped]
:if ($stoppedCount > 0) do={ /container/start $newContainerId }

:local healthyReady false
:for attempt from=1 to=120 do={
    :local healthy [/container/print count-only where name=$containerName and healthy]
    :local unhealthy [/container/print count-only where name=$containerName and unhealthy]
    :local running [/container/print count-only where name=$containerName and running]
    :local stopped [/container/print count-only where name=$containerName and stopped]
    :put ("New Agent healthcheck (" . $attempt . "/120): healthy=" . $healthy . "; unhealthy=" . $unhealthy . "; running=" . $running . "; stopped=" . $stopped)
    :if ($unhealthy > 0) do={ :error "Fresh Agent container healthcheck is unhealthy; persistent data and network resources remain." }
    :if ($healthy > 0) do={ :set healthyReady true; :break }
    :if (($stopped > 0) && ($running = 0)) do={ :error "Fresh Agent container stopped before becoming healthy; inspect /container/print detail and logs." }
    :delay 2s
}
:if (!$healthyReady) do={ :error "Fresh Agent did not pass its startup healthcheck within 240 seconds; inspect /container/print detail and logs." }

:put "================================================"
:put "SUCCESS: Fresh S5M-Agent dev image is healthy."
:put ("Management UI: http://" . $agentIPv4 . ":80/")
:put ("Persistent mount retained: " . $mountSource . " -> /data")
:put "machine-id, agent.json, cache.db and all /data contents were preserved."
:put "Existing VETH, Bridge, PBR, NAT, DHCP and firewall resources were not modified."
:put "================================================"
