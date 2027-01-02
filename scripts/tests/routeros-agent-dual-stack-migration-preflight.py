#!/usr/bin/env python3
"""Static safety contract for the read-only RouterOS Dual-stack migration preflight."""
from pathlib import Path
import re

script = Path("scripts/routeros-agent-dual-stack-migration-preflight.rsc").read_text(encoding="utf-8")

required = (
    "READ-ONLY ONLY",
    ':local containerName "s5m-agent"',
    ':local bridgeName "s5m-agent-Lan"',
    ':local vethName "veth-s5m-lan"',
    ':local routerIPv4Gateway "192.168.16.1"',
    ':local agentIPv4 "192.168.16.254"',
    'where name=$containerName and stopped',
    'Agent must be in the explicit stopped state',
    '[/container/get $containerId root-dir]',
    '[/container/mounts/get $mountId src]',
    '[/container/mounts/get $mountId dst]',
    'S5M-Agent LAN bridge',
    'S5M-Agent LAN VETH',
    'S5M-Agent LAN bridge port',
    'gateway6',
    'routing-table="main" and active=yes',
    'Dual-stack migration must not proceed without verified IPv6 WAN.',
    'S5M-Agent F PBR IPv4 Agent default',
    'S5M-Agent F PBR IPv4 fail-closed',
    'S5M-Agent F PBR IPv4 LAN ingress',
    'S5M-Agent F PBR IPv4 invalid drop',
    'S5M-Agent F PBR IPv4 Agent handoff',
    'S5M-Agent F LAN anti-bypass',
    'S5M-Agent F Agent WAN egress',
    'S5M-Agent F Agent WAN source NAT',
    'PREFLIGHT PASSED (READ ONLY)',
    'No ULA was allocated and no configuration was changed.',
)
for item in required:
    assert item in script, f"Migration preflight contract missing: {item}"

# This artifact is deliberately a read-only gate. Mutations belong in a
# separately reviewed apply script after live preflight evidence is available.
forbidden_commands = (
    r"(?m)^\s*/container/(?:stop|start|remove)\b",
    r"(?m)^\s*/interface/veth/(?:add|set|remove)\b",
    r"(?m)^\s*/interface/bridge/(?:add|set|remove)\b",
    r"(?m)^\s*/interface/bridge/port/(?:add|set|remove)\b",
    r"(?m)^\s*/ip/address/(?:add|set|remove)\b",
    r"(?m)^\s*/ipv6/address/(?:add|set|remove)\b",
    r"(?m)^\s*/ip/route/(?:add|set|remove)\b",
    r"(?m)^\s*/ipv6/route/(?:add|set|remove)\b",
    r"(?m)^\s*/ip/firewall/[^\s]*/(?:add|set|remove|move)\b",
    r"(?m)^\s*/ipv6/firewall/[^\s]*/(?:add|set|remove|move)\b",
    r"(?m)^\s*/ipv6/nd/(?:add|set|remove)\b",
    r"(?m)^\s*/ip/dhcp-server/(?:add|set|remove)\b",
    r"(?m)^\s*/container/mounts/(?:add|set|remove)\b",
    r"(?m)^\s*/file/(?:add|set|remove)\b",
)
for pattern in forbidden_commands:
    assert not re.search(pattern, script), f"Read-only preflight contains a mutation command: {pattern}"

assert "/container/config/set" not in script
assert "/s5m-agent/data" not in script
print("PASS: RouterOS Dual-stack migration preflight is read-only and ownership-gated")
