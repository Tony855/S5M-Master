# S5M-Agent RouterOS existing-container upgrade
# Target: ghcr.io/tony855/s5m-agent-routeros:2.0.1
#
# Run from RouterOS Terminal or import this .rsc file.
# This script upgrades an EXISTING container only. It does not create a
# container or modify VETH, IP, routes, NAT, mounts, env lists or root-dir.
#
# IMPORTANT:
# - Confirm the target image tag exists in GHCR before running.
# - Make sure the container's persistent data is backed up separately.
# - RouterOS /container/update replaces the container image and may restart it.

:local containerName "s5m-agent"
:local targetImage "ghcr.io/tony855/s5m-agent-routeros:2.0.1"
:local backupName "s5m-agent-before-2.0.1"

:log warning "[S5M-Agent] Starting RouterOS image upgrade"

# 1. Require exactly one existing container with the expected name.
:local containerIds [/container find where name=$containerName]
:if ([:len $containerIds] != 1) do={
    :log error "[S5M-Agent] Expected exactly one s5m-agent container; aborting."
    :error "S5M-Agent container missing or duplicated. No upgrade performed."
}

:local containerId [:pick $containerIds 0]
:local oldImage [/container get $containerId remote-image]
:if ([:len $oldImage] = 0) do={
    :log error "[S5M-Agent] Existing remote-image is empty; aborting."
    :error "Cannot read current remote-image. No upgrade performed."
}

# 2. Record the existing image reference and RouterOS configuration.
:log warning ("[S5M-Agent] Previous image: " . $oldImage)
:log warning ("[S5M-Agent] Target image: " . $targetImage)
:log warning ("[S5M-Agent] Free storage bytes: " . [/system/resource get free-hdd-space])

:do {
    /system/backup/save name=$backupName
    /export file=$backupName
} on-error={
    :log error "[S5M-Agent] RouterOS configuration backup failed; aborting."
    :error "RouterOS configuration backup failed. No image change performed."
}

# 3. Change only the image reference, then ask RouterOS to update it.
# Do not remove/recreate the container: its existing settings remain attached.
:do {
    /container/set $containerId remote-image=$targetImage
    /container/update $containerId
} on-error={
    :log error "[S5M-Agent] Update command failed. Existing container was not removed."
    :log warning ("[S5M-Agent] Previous image reference was: " . $oldImage)
    :log warning "[S5M-Agent] Inspect container status and logs before attempting recovery."
    :error "Image update failed. Existing container and data were not deliberately deleted."
}

# 4. Report current state. Image extraction may continue asynchronously.
:log warning "[S5M-Agent] Update request submitted. Verify extraction and health before use."
:put "===== S5M-Agent container ====="
/container/print detail where name=$containerName
:put "===== RouterOS container logs ====="
/log/print where topics~"container"
:put "===== RouterOS configuration backups ====="
/file/print where name~$backupName

:put ("Previous image: " . $oldImage)
:put ("Requested image: " . $targetImage)
:put "Wait for image download/extraction to finish, then verify the container and Agent registration."
