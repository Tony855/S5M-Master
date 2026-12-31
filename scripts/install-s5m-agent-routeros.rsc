# S5M-Agent RouterOS stable installer
# Target: MikroTik RouterOS 7.25.3, Container package enabled
# Image: ghcr.io/tony855/s5m-agent-routeros:stable
# The stable tag is advanced only by the official main-branch release workflow.
#
# Network topology: dedicated bridge + VETH + source NAT.
# Persistent Agent data: flash/s5m-agent/data -> /data inside the container (RouterOS internal flash).
#
# Run in RouterOS Terminal with full policy permissions.
# Before running:
# - Enable Container in /system/device-mode and complete physical confirmation.
# - Install the matching RouterOS container package and reboot if required.
# - Uses the router's built-in flash storage by default (flash/). No external disk is required.
# - If your RouterOS device exposes internal storage under a different path, change only $storage below.
# - Review the variables below before running; the defaults reserve 172.30.250.0/24 for this container.
# - Ensure 172.30.250.0/24 is unused.
# - Ensure the GHCR package is public, or configure registry credentials manually.
#
# This script intentionally refuses to overwrite existing resources.
# Supported RouterOS architectures: x86 (AMD64) and arm64.
# 32-bit arm is unsupported by the published image and is rejected.

# ===== User-adjustable installation variables =====
# Set requiredVersion to "" to skip exact RouterOS version pinning.
:local requiredVersion "7.25.3"
:local image "ghcr.io/tony855/s5m-agent-routeros:stable"
# RouterOS built-in internal flash; no USB/disk1 required.
:local storage "flash"
:local containerName "s5m-agent"
:local bridgeName "br-s5m-agent"
:local vethName "veth-s5m-agent"
# Must not overlap existing LAN, VPN, or container networks.
:local subnet "172.30.250.0/24"
:local gateway "172.30.250.1"
:local containerAddress "172.30.250.2/24"
:local natComment "s5m-agent-routeros-nat"
:local mountList "s5m-agent-data"
# ===============================================

:local currentVersion [/system/resource/get version]
:local architecture [/system/resource/get architecture-name]

:if (($requiredVersion != "") && ($currentVersion != $requiredVersion)) do={
    :error ("RouterOS version mismatch: required " . $requiredVersion . ", current " . $currentVersion)
}

:if (($architecture != "x86") && ($architecture != "arm64")) do={
    :error ("Unsupported architecture: " . $architecture . ". S5M-Agent stable supports x86/AMD64 and arm64; 32-bit arm is not supported.")
}

:if ([:len [/system/package/find where name="container" and disabled=no]] = 0) do={
    :error "Container package is missing or disabled. Install the matching package and reboot."
}
:if ([/system/device-mode/get container] != "yes") do={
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
:if ([:len [/ip/address/find where address=($gateway . "/24")]] > 0) do={
    :error ("Gateway address already exists: " . $gateway . "/24. Check for subnet conflict.")
}
:if ([:len [/ip/firewall/nat/find where comment=$natComment]] > 0) do={
    :error "Installer NAT rule already exists. Inspect the previous installation."
}
:if ([:len [/file/find where name=$storage and type="directory"]] = 0) do={
    :error ("Internal storage directory not found: " . $storage . ". Set the storage variable to the router's existing built-in storage directory.")
}

:log info ("S5M-Agent RouterOS stable install starting; RouterOS=" . $currentVersion . "; architecture=" . $architecture . "; image=" . $image)

# Create persistent storage first. RouterOS creates directories with /file/add.
# Parents are created before children; existing directories are reused.
# A same-named regular file is a hard error rather than being overwritten.
:foreach dir in {"tmp";"containers";"containers/s5m-agent";"s5m-agent";"s5m-agent/data"} do={
    :local dirPath ($storage . "/" . $dir)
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

/container/config/set tmpdir=($storage . "/tmp")

# Dedicated bridge + VETH + outbound NAT.
/interface/bridge/add name=$bridgeName protocol-mode=none comment="S5M-Agent RouterOS bridge"
/ip/address/add address=($gateway . "/24") interface=$bridgeName comment="S5M-Agent container gateway"
/interface/veth/add name=$vethName address=$containerAddress gateway=$gateway comment="S5M-Agent container VETH"
/interface/bridge/port/add bridge=$bridgeName interface=$vethName comment="S5M-Agent container bridge port"
/ip/firewall/nat/add chain=srcnat action=masquerade src-address=$subnet comment=$natComment

# Persist the Agent's /data volume across container upgrades and recreation.
/container/mounts/add list=$mountList src=($storage . "/s5m-agent/data") dst="/data"

# remote-image pulls from GHCR. RouterOS selects the matching AMD64/ARM64 manifest.
/container/add name=$containerName remote-image=$image interface=$vethName root-dir=($storage . "/containers/s5m-agent") mounts=$mountList start-on-boot=yes logging=yes

:log warning "S5M-Agent stable image pull requested. Wait until the container image extraction finishes before starting."
:put "Image: ghcr.io/tony855/s5m-agent-routeros:stable"
:put "Architecture: $architecture"
:put "Check pull state: /container/print detail where name=s5m-agent"
:put "After pull completes, start: /container/start [find where name=s5m-agent]"
:put "Inspect logs: /log/print where topics~\"container\""
:put "Agent Web: http://172.30.250.2/"
:put "Mihomo API is internal only: 127.0.0.1:8088 (inside container)"
:put "Persistent data: $storage/s5m-agent/data -> /data"
:put "Network: br-s5m-agent + veth-s5m-agent + source NAT"
