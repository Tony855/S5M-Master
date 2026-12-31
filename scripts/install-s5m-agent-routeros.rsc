# S5M-Agent RouterOS stable installer
# Target: MikroTik RouterOS 7.25.3, Container package enabled
# Image: ghcr.io/tony855/s5m-agent-routeros:<imageVersion>
# Default imageVersion is stable; set it to an already-published numeric X.Y.Z tag for a pinned install.
# The stable tag is advanced only by the official main-branch release workflow.
#
# Network topology: dedicated bridge + VETH + source NAT.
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
# This script intentionally refuses to overwrite existing resources.
# Supported RouterOS architecture-name values: x86_64 (AMD64) and arm64.
# 32-bit x86 and arm are unsupported by the published image and are rejected.

# ===== User-adjustable installation variables =====
# Set requiredVersion to "" to skip exact RouterOS version pinning.
:local requiredVersion "7.25.3"
:local imageVersion "stable"
:local image "ghcr.io/tony855/s5m-agent-routeros:stable"
:if ($imageVersion != "stable") do={
    :local firstDot [:find $imageVersion "."]
    :if (([:typeof $firstDot] != "num") || ($firstDot = 0) || ($firstDot = ([:len $imageVersion] - 1))) do={
        :error "Invalid imageVersion. Use stable or a published numeric X.Y.Z tag."
    }
    :local secondDot [:find $imageVersion "." ($firstDot + 1)]
    :if (([:typeof $secondDot] != "num") || ($secondDot = ($firstDot + 1)) || ($secondDot = ([:len $imageVersion] - 1))) do={
        :error "Invalid imageVersion. Use stable or a published numeric X.Y.Z tag."
    }
    :local thirdDot [:find $imageVersion "." ($secondDot + 1)]
    :if ([:typeof $thirdDot] = "num") do={
        :error "Invalid imageVersion. Use stable or a published numeric X.Y.Z tag."
    }
    :for i from=0 to=([:len $imageVersion] - 1) do={
        :local ch [:pick $imageVersion $i ($i + 1)]
        :local allowedChar [:find "0123456789." $ch]
        :if ([:typeof $allowedChar] != "num") do={
            :error "Invalid imageVersion. Use stable or a published numeric X.Y.Z tag."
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

:if ([:len [/container/find where name=$containerName]] > 0) do={
    :error ("Container already exists: " . $containerName . ". Refusing to overwrite.")
}
:if ([:len [/interface/bridge/find where name=$bridgeName]] > 0) do={
    :error ("Bridge already exists: " . $bridgeName . ". Refusing to overwrite.")
}
:if ([:len [/interface/veth/find where name=$vethName]] > 0) do={
    :error ("VETH already exists: " . $vethName . ". Refusing to overwrite.")
}
:if ([:len [/container/mounts/find where list=$mountList]] > 0) do={
    :error ("Container mount list already exists: " . $mountList . ". Refusing to overwrite.")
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
    :local existingPrefix [:pick $existingAddress 0 [:len $existingAddress]]
    :if ([$cidrOverlaps $subnet $existingPrefix]) do={
        :error ("Container subnet " . $subnet . " overlaps existing interface address " . $existingAddress . ". Choose a non-conflicting subnet.")
    }
}
:foreach routeId in=[/ip/route/find] do={
    :local existingRoute [/ip/route/get $routeId dst-address]
    :if ([:tostr $existingRoute] != "0.0.0.0/0") do={
        :if ([$cidrOverlaps $subnet [:tostr $existingRoute]]) do={
            :error ("Container subnet " . $subnet . " overlaps existing route " . $existingRoute . ". Choose a non-conflicting subnet.")
        }
    }
}
:if ([:len [/ip/firewall/nat/find where comment=$natComment]] > 0) do={
    :error "Installer NAT rule already exists. Inspect the previous installation."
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
# RouterOS creates root-dir itself during /container/add. Retain stale image
# data for diagnosis; refuse to overwrite a directory that may contain layers.
:if ([:len [/file/find where name=$rootPath]] > 0) do={
    :error ("Container root-dir already exists: " . $rootPath . ". Inspect this exact image directory and confirm no container references it before removing it. Persistent Agent data is stored separately.")
}

:log info ("S5M-Agent RouterOS stable install starting; RouterOS=" . $currentVersion . "; architecture=" . $architecture . "; image=" . $image)

# Create persistent data and temporary directories first.
# RouterOS creates root-dir itself during /container/add, so only its parent is created here.
# Existing persistent data directories are reused; same-named regular files are never overwritten.
:local bridgeId ""
:local gatewayAddressId ""
:local vethId ""
:local bridgePortId ""
:local natId ""
:local mountId ""
:local containerId ""
:local containerCreated false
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
/container/config/set tmpdir=$tmpPath

# Dedicated bridge + VETH + outbound NAT.
:set bridgeId [/interface/bridge/add name=$bridgeName protocol-mode=none comment="S5M-Agent RouterOS bridge"]
:set gatewayAddressId [/ip/address/add address=($gateway . "/" . $subnetPrefixNumber) interface=$bridgeName comment="S5M-Agent container gateway"]
:set vethId [/interface/veth/add name=$vethName address=$containerAddress gateway=$gateway comment="S5M-Agent container VETH"]
:set bridgePortId [/interface/bridge/port/add bridge=$bridgeName interface=$vethName comment="S5M-Agent container bridge port"]
:set natId [/ip/firewall/nat/add chain=srcnat action=masquerade src-address=$subnet comment=$natComment]

# Persist the Agent's /data volume across container upgrades and recreation.
:set mountId [/container/mounts/add list=$mountList src=$dataPath dst="/data"]

# remote-image pulls from GHCR. RouterOS selects the matching AMD64/ARM64 manifest.
# Capture resource diagnostics before the image pull. RouterOS reports these as human-readable values.
:local freeMemory [/system/resource/get free-memory]
:local freeHddSpace [/system/resource/get free-hdd-space]
:put ("Preflight free memory: " . $freeMemory)
:put ("Preflight free RouterOS storage: " . $freeHddSpace)
:put ("Selected unique container root-dir: " . $rootPath)
:put "Note: MikroTik recommends external storage for containers; internal-flash capacity and endurance are device-dependent."

:set containerId [/container/add name=$containerName remote-image=$image interface=$vethName root-dir=$rootPath mountlists=$mountList start-on-boot=yes logging=yes]
:set containerCreated true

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

# RouterOS 7.20+ exposes container lifecycle as flags, not a status property.
# Wait until image download/extraction finishes and the container is stopped.
:local pullComplete false
:for attempt from=1 to=60 do={
    :local containerCount [/container/print count-only where name=$containerName]
    :local extractingCount [/container/print count-only where name=$containerName and extracting]
    :local stoppedCount [/container/print count-only where name=$containerName and stopped]
    :local runningCount [/container/print count-only where name=$containerName and running]
    :local failedCount [/container/print count-only where name=$containerName and failed]
    :put ("Image pull/extraction check (" . $attempt . "/60): container=" . $containerCount . "; extracting=" . $extractingCount . "; stopped=" . $stoppedCount . "; running=" . $runningCount . "; failed=" . $failedCount)
    :if ($containerCount = 0) do={
        :error "Container record disappeared during image pull/extraction. Inspect /container/print detail and RouterOS logs."
    }
    :if ($failedCount > 0) do={
        :error "RouterOS reports image download/extraction failure. Inspect /container/print detail and container logs."
    }
    :if (($extractingCount = 0) && (($stoppedCount > 0) || ($runningCount > 0))) do={
        :set pullComplete true
        :break
    }
    :delay 10s
}
:if (!$pullComplete) do={
    :error "Image pull/extraction did not finish within 10 minutes. No recognized extracting/stopped/running/failed flag was observed; inspect /container/print detail and RouterOS logs. Container and downloaded data were retained."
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
    # Roll back only objects created by this invocation, using captured RouterOS IDs.
    # Keep storage directories and partial image layers for safe diagnosis; never recursively delete user data.
    :local containerCleanupSafe true
    :if ([:len $storageProbeId] = 0) do={
        :set storageProbeId [/file/find where name=$storageProbeName and type="directory"]
    }
    :if ([:len $storageProbeId] > 0) do={
        :onerror cleanupError in={ /file/remove $storageProbeId } do={ :put ("Storage write-probe cleanup: " . $cleanupError) }
    }
    # /container/add may fail after RouterOS has created the row but before it
    # returns an ID. Recover only an exact match of this invocation's tuple.
    :if ((!$containerCreated) && ([:len $containerId] = 0)) do={
        :local partialContainerId [/container/find where name=$containerName]
        :if ([:len $partialContainerId] > 0) do={
            :local partialRoot [/container/get $partialContainerId root-dir]
            :local partialImage [/container/get $partialContainerId remote-image]
            :local partialInterface [/container/get $partialContainerId interface]
            :if (($partialRoot = $rootPath) && ($partialImage = $image) && ($partialInterface = $vethName)) do={
                :set containerId $partialContainerId
                :set containerCreated true
                :put "Recovered partially-created container record matching this install attempt; rollback will handle it."
            } else={
                :set containerCleanupSafe false
                :put "A same-named container exists but does not match this install attempt; refusing to stop or remove it."
            }
        }
    }
    :if ($containerCreated && ([:len $containerId] > 0)) do={
        # Re-read the live row and verify ownership immediately before destructive rollback.
        # The captured ID alone is insufficient if an operator changed the container meanwhile.
        :local liveContainerId [/container/find where name=$containerName]
        :if ([:len $liveContainerId] != 1) do={
            :set containerCleanupSafe false
            :put "Container identity is missing or ambiguous; refusing to stop/remove it or its dependent resources."
        } else={
            :local liveRoot [/container/get $liveContainerId root-dir]
            :local liveImage [/container/get $liveContainerId remote-image]
            :local liveInterface [/container/get $liveContainerId interface]
            :if (($liveRoot != $rootPath) || ($liveImage != $image) || ($liveInterface != $vethName)) do={
                :set containerCleanupSafe false
                :put "Container identity changed during installation; refusing destructive rollback and retaining dependent resources."
            } else={
                :set containerId $liveContainerId
                :onerror cleanupError in={ /container/stop $containerId } do={ :put ("Container stop during rollback: " . $cleanupError) }
                :local containerStopped false
                :for cleanupAttempt from=1 to=15 do={
                    :local stillRunning [/container/print count-only where name=$containerName and running]
                    :local stillStarting [/container/print count-only where name=$containerName and starting]
                    :local stillHealthchecking [/container/print count-only where name=$containerName and starting-with-healthcheck]
                    :local nowStopped [/container/print count-only where name=$containerName and stopped]
                    :put ("Rollback stop wait (" . $cleanupAttempt . "/15): running=" . $stillRunning . "; starting=" . $stillStarting . "; healthcheck=" . $stillHealthchecking . "; stopped=" . $nowStopped)
                    :if (($stillRunning = 0) && ($stillStarting = 0) && ($stillHealthchecking = 0) && ($nowStopped > 0)) do={
                        :set containerStopped true
                        :break
                    }
                    :delay 2s
                }
                :if ($containerStopped) do={
                    :onerror cleanupError in={ /container/remove $containerId } do={ :put ("Container removal during rollback: " . $cleanupError) }
                    :local containerRemoved false
                    :for cleanupAttempt from=1 to=10 do={
                        :if ([/container/print count-only where name=$containerName] = 0) do={
                            :set containerRemoved true
                            :break
                        }
                        :delay 1s
                    }
                    :if (!$containerRemoved) do={
                        :set containerCleanupSafe false
                        :put "Container record remains after rollback removal; dependent resources will be retained."
                    }
                } else={
                    :set containerCleanupSafe false
                    :put "Container did not reach stopped state; retaining container and dependent resources for diagnosis."
                }
            }
        }
    }
    :if ($containerCleanupSafe) do={
        :if ([:len $mountId] > 0) do={
            :local mountRemoved true
            :onerror cleanupError in={ /container/mounts/remove $mountId } do={
                :set mountRemoved false
                :put ("Mount rollback failed; inspect the retained mount list: " . $cleanupError)
            }
        }
        :if ([:len $natId] > 0) do={
            :local natRemoved true
            :onerror cleanupError in={ /ip/firewall/nat/remove $natId } do={
                :set natRemoved false
                :put ("NAT rollback failed; inspect the retained rule: " . $cleanupError)
            }
        }
        # Network objects have dependencies: never remove a parent when its child
        # could not be removed. Keep the remaining chain for manual inspection.
        :local bridgePortRemoved true
        :if ([:len $bridgePortId] > 0) do={
            :onerror cleanupError in={ /interface/bridge/port/remove $bridgePortId } do={
                :set bridgePortRemoved false
                :put ("Bridge-port rollback failed; retaining VETH and bridge: " . $cleanupError)
            }
        }
        :if ($bridgePortRemoved) do={
            :local vethRemoved true
            :if ([:len $vethId] > 0) do={
                :onerror cleanupError in={ /interface/veth/remove $vethId } do={
                    :set vethRemoved false
                    :put ("VETH rollback failed; retaining gateway address and bridge: " . $cleanupError)
                }
            }
            :if ($vethRemoved) do={
                :local gatewayAddressRemoved true
                :if ([:len $gatewayAddressId] > 0) do={
                    :onerror cleanupError in={ /ip/address/remove $gatewayAddressId } do={
                        :set gatewayAddressRemoved false
                        :put ("Gateway-address rollback failed; retaining bridge: " . $cleanupError)
                    }
                }
                :if ($gatewayAddressRemoved && ([:len $bridgeId] > 0)) do={
                    :onerror cleanupError in={ /interface/bridge/remove $bridgeId } do={
                        :put ("Bridge rollback failed; inspect the retained bridge: " . $cleanupError)
                    }
                }
            }
        }
    }
    # Restore the previous global tmpdir only if it still points to this installer's value.
    :if ([/container/config/get value-name=tmpdir] = $tmpPath) do={
        :onerror cleanupError in={ /container/config/set tmpdir=$previousTmpdir } do={ :put ("tmpdir restore failed: " . $cleanupError) }
    }
    :if ($installLockOwned) do={
        :set s5mAgentRouterOSInstallLock false
        :set installLockOwned false
    }
    :put "Rollback attempted for resources created by this run. Storage directories and partial image data were retained; inspect them before retrying."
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
:put "Network: br-s5m-agent + veth-s5m-agent + source NAT"
