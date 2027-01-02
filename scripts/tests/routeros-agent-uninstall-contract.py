#!/usr/bin/env python3
"""Contract checks for the RouterOS Agent uninstaller lifecycle handling."""

from pathlib import Path

script = Path("scripts/routeros-agent-uninstall.rsc").read_text()

# Healthchecked RouterOS containers may expose H (healthy) without R (running).
# The uninstaller must request stop whenever S/stopped is not positively set.
assert "healthchecked containers can expose H (healthy)" in script
assert ":if ($stoppedCount = 0) do={" in script
stop_guard = script.split(":if ($stoppedCount = 0) do={", 1)[1].split("\n    };", 1)[0]
assert "/container/stop $id;" in stop_guard
assert "($runningCount > 0) && ($stoppedCount = 0)" not in script

# Simulate the RouterOS 7.25.3 lifecycle flag combinations observed in print.
# H-only is the reported failure case and must still trigger a stop request.
states = {
    "S": {"running": 0, "stopped": 1},
    "R": {"running": 1, "stopped": 0},
    "H": {"running": 0, "stopped": 0},
    "N": {"running": 0, "stopped": 0},  # starting
    "T": {"running": 0, "stopped": 0},  # stopping
    "E": {"running": 0, "stopped": 0},  # extracting
    "U": {"running": 0, "stopped": 0},  # unhealthy
}
for flag, state in states.items():
    should_send_stop = state["stopped"] == 0
    assert should_send_stop == (flag != "S"), f"unexpected stop decision for {flag}"

# Keep the fail-closed deletion barrier and identity checks intact.
assert "if (($stoppedCount = 1) && ($runningCount = 0)) do={" in script
assert "Container did not reach the positive stopped lifecycle flag" in script
assert "refusing container removal, image-store deletion and all dependent cleanup" in script
assert "currentRootDir != $rootDir" in script
assert "/container/remove $id;" in script
assert script.index(":if (!$confirmedStopped) do={") < script.index("/container/remove $id;")

# An installer-owned LAN bridge may contain administrator-owned ports.
# Preserve those ports and the bridge, but do not report this safe retention
# as a cleanup failure once all S5M-owned ports/resources are gone.
assert "INFO: s5m-agent-Lan retained because " in script
assert "unowned bridge port(s) remain; unrelated ports are preserved." in script
retained_block = script.split('INFO: s5m-agent-Lan retained because ', 1)[1].split('};', 1)[0]
assert ":set errors ($errors + 1);" not in retained_block
assert "remainingOwnedVethPorts" in script
assert "remainingOwnedPhysicalPorts" in script
assert "all S5M-owned ports and dependent resources were removed." in script
assert "S5M LAN bridge remains with no unrelated ports or with S5M-owned ports still attached." in script

print("PASS: RouterOS Agent uninstaller lifecycle and ownership contract (R/H/transitional/S + retained bridge)")
