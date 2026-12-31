# MikroTik RouterOS 7.25.3 - Alpine Linux container installer
# Install topology: dedicated Bridge + VETH + NAT
# Image: Docker Hub official Alpine multi-architecture image (alpine:3.22)
#
# Run from RouterOS Terminal as an administrator with full policy permissions.
#
# REQUIRED BEFORE RUNNING:
# 1) RouterOS must be exactly 7.25.3 (this script will refuse other versions).
# 2) Install and enable the matching "container" package for this architecture.
# 3) Enable container in /system/device-mode and complete the required physical confirmation.
# 4) Attach/mount external storage. Change "disk1" below if your disk has another name.
# 5) Check that 172.30.250.0/24 is unused on this router and connected networks.
#
# This script does not upgrade RouterOS and cannot bypass device-mode confirmation.
# It refuses to overwrite resources with the names used below.

:local requiredVersion "7.25.3"
:local image "alpine:3.22"
:local storage "disk1"
:local containerName "alpine"
:local bridgeName "br-containers"
:local vethName "veth-alpine"
:local subnet "172.30.250.0/24"
:local gateway "172.30.250.1"
:local containerAddress "172.30.250.2/24"
:local natComment "alpine-container-installer-nat"

:local currentVersion [/system/resource/get version]
:local architecture [/system/resource/get architecture-name]

:if ($currentVersion != $requiredVersion) do={
    :error ("RouterOS version mismatch: required " . $requiredVersion . ", current " . $currentVersion)
}

:if (($architecture != "arm") && ($architecture != "arm64") && ($architecture != "x86")) do={
    :error ("Unsupported container architecture: " . $architecture)
}

:if ([:len [/system/package/find where name="container" and disabled=no]] = 0) do={
    :error "Container package is missing or disabled. Install the matching package and reboot."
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
:if ([:len [/ip/address/find where address=($gateway . "/24")]] > 0) do={
    :error ("Gateway address already exists: " . $gateway . "/24. Check for subnet conflict.")
}
:if ([:len [/ip/firewall/nat/find where comment=$natComment]] > 0) do={
    :error "Installer NAT rule already exists. Inspect the previous installation."
}
:if ([:len [/file/find where name=$storage]] = 0) do={
    :error ("Storage path not found: " . $storage . ". Mount a disk or edit the storage variable.")
}

:log info ("Alpine installation starting; version=" . $currentVersion . "; architecture=" . $architecture . "; image=" . $image)

# Prepare storage directories.
/file/make-directory ($storage . "/tmp")
/file/make-directory ($storage . "/containers")
/file/make-directory ($storage . "/containers/alpine")

# Set Docker Hub registry and extraction temp directory.
/container/config/set registry-url=https://registry-1.docker.io tmpdir=($storage . "/tmp")

# Create dedicated L2 network and outbound NAT.
/interface/bridge/add name=$bridgeName protocol-mode=none comment="Alpine container bridge"
/ip/address/add address=($gateway . "/24") interface=$bridgeName comment="Alpine container gateway"
/interface/veth/add name=$vethName address=$containerAddress gateway=$gateway comment="Alpine container VETH"
/interface/bridge/port/add bridge=$bridgeName interface=$vethName comment="Alpine container port"
/ip/firewall/nat/add chain=srcnat action=masquerade src-address=$subnet comment=$natComment

# RouterOS pulls and extracts the image. It does not start automatically until requested.
/container/add name=$containerName remote-image=$image interface=$vethName root-dir=($storage . "/containers/alpine") start-on-boot=yes logging=yes

:log warning "Alpine image pull requested. Wait for status=stopped before starting the container."
:put "Check image pull: /container/print detail where name=alpine"
:put "After status=stopped, start: /container/start [find where name=alpine]"
:put "Inspect logs: /log/print where topics~\"container\""
:put "Container address: 172.30.250.2/24; gateway: 172.30.250.1"
:put "Network: br-containers + veth-alpine + source NAT"
