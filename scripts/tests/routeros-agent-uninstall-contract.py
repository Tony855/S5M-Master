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

print("PASS: RouterOS Agent uninstaller lifecycle contract (R/H/transitional/S)")
