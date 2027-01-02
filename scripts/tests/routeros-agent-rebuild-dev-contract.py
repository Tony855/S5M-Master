#!/usr/bin/env python3
"""Static safety contract for the RouterOS dev container-only image rebuild."""
from pathlib import Path

script = Path("scripts/routeros-agent-rebuild-dev.rsc").read_text(encoding="utf-8")
uninstaller = Path("scripts/routeros-agent-uninstall.rsc").read_text(encoding="utf-8")

required = (
    ':local image "ghcr.io/tony855/s5m-agent-routeros:dev"',
    ':local containerName "s5m-agent"',
    ':local mountList "s5m-agent-data"',
    ':local lanBridgeName "s5m-agent-Lan"',
    ':local lanVethName "veth-s5m-lan"',
    'remote-image=$image interface=$lanVethName root-dir=$containerRoot mountlists=$mountList start-on-boot=yes logging=yes',
    '/container/stop $containerId',
    '/container/print count-only where name=$containerName and stopped',
    '/container/remove $containerId',
    '/file/remove ($rootIds->0)',
    '/container/add name=$containerName remote-image=$image',
    'Persistent data mount mismatch',
    'machine-id, agent.json, cache.db and all /data contents were preserved.',
    'Existing VETH, Bridge, PBR, NAT, DHCP and firewall resources were not modified.',
)
for item in required:
    assert item in script, f"Rebuild contract missing: {item}"

for forbidden in (
    '/container/mounts/remove',
    '/interface/veth/remove',
    '/interface/bridge/remove',
    '/interface/bridge/port/remove',
    '/ip/route/remove',
    '/ipv6/route/remove',
    '/ip/firewall/',
    '/ipv6/firewall/',
    '/ip/address/remove',
    '/ipv6/address/remove',
    '/ip/dhcp-server/',
    '/container/config/set',
    '/file/remove $mountSource',
    '/file/remove $expectedMountSource',
):
    assert forbidden not in script, f"Rebuild must not modify persistent/network resource: {forbidden}"

assert 'where name=$containerName and running' in script
assert 'where name=$containerName and stopped' in script
assert 'if (!$isStopped)' in script
assert 'if (!$healthyReady)' in script
assert 'start-on-boot=yes' in script
assert 'privileged=yes' not in script

# The full uninstaller must confirm a positive stopped flag before removal.
stop_section = uninstaller.split('# 1. Stop and remove the container before removing dependencies.', 1)[1].split('# Remove only the exact container store', 1)[0]
assert '/container/print count-only where name=$containerName and running' in stop_section
assert '/container/print count-only where name=$containerName and stopped' in stop_section
assert 'for attempt from=1 to=30' in stop_section
assert 'if (!$confirmedStopped)' in stop_section
assert '/container/remove $id' in stop_section
assert '/container/find where name=$containerName and running=yes' not in stop_section
assert ':onerror stopError in={' in stop_section
assert ':local currentIds [/container/find where name=$containerName]' in stop_section
assert ':local finalIds [/container/find where name=$containerName]' in stop_section
assert 'Container root-dir changed during stop' in stop_section
assert 'lifecycle changed before removal' in stop_section
assert 'rootSuffix ~ "[^A-Za-z0-9_-]"' in stop_section
assert 'within 60 seconds; refusing container removal, image-store deletion and all dependent cleanup' in stop_section
assert '/container/remove $id' in stop_section

# The uninstaller may remove only the validated image store, never the persistent data volume.
assert '/file/remove ($storeIds->0)' in uninstaller
assert '/file/remove $dataPath' not in uninstaller
assert '/file/remove $mountSource' not in uninstaller

# Check RouterOS brace balance, ignoring quoted strings and comments.
for label, source in (("rebuild", script), ("uninstaller", uninstaller)):
    depth = 0
    for line_number, line in enumerate(source.splitlines(), start=1):
        line = line.split("#", 1)[0]
        in_string = False
        escaped = False
        for char in line:
            if in_string:
                if escaped:
                    escaped = False
                elif char == "\\":
                    escaped = True
                elif char == '"':
                    in_string = False
            elif char == '"':
                in_string = True
            elif char == "{":
                depth += 1
            elif char == "}":
                depth -= 1
                assert depth >= 0, f"{label}: unexpected closing brace at line {line_number}"
    assert depth == 0, f"{label}: {depth} unclosed block(s)"

print("PASS: RouterOS dev image rebuild and uninstaller safety contracts")
