#!/usr/bin/env python3
"""Validate the production SmartDNS generator contract exported by Go tests.

This is intentionally a structural contract check. It does not claim that a
real SOCKS tunnel, TLS handshake, or upstream DNS transaction succeeded.
"""
from pathlib import Path
import re
import sys

path = Path(sys.argv[1])
config = path.read_text(encoding="utf-8")
lines = [line.strip() for line in config.splitlines() if line.strip() and not line.lstrip().startswith("#")]

required = (
    "bind 127.0.0.1:6053",
    "bind-tcp 127.0.0.1:6053",
    "bind 127.0.0.1:6054 -group china-dot",
    "bind-tcp 127.0.0.1:6054 -group china-dot",
    "bind 172.31.0.10:6055",
    "bind-tcp 172.31.0.10:6055",
    "bind [fd31:31:1::10]:6055",
    "bind-tcp [fd31:31:1::10]:6055",
)
for directive in required:
    if directive not in lines:
        raise SystemExit(f"FAIL: missing production directive: {directive}")

# The production generator does not implement per-client domestic-domain
# overrides. Reject the hand-maintained fixture's extra directive family.
for forbidden in ("domain-set ", "client-rules ", "nameserver ", "address "):
    if any(line.startswith(forbidden) for line in lines):
        raise SystemExit(f"FAIL: non-production fixture directive found: {forbidden.strip()}")

expected_clients = {
    "192.168.50.10/32": ("s5m-smartdns-group-16000", "s5m-smartdns-16000"),
    "192.168.50.20/32": ("s5m-smartdns-group-16001", "s5m-smartdns-16001"),
    "fd31:50::10/128": ("s5m-smartdns-group-16002", "s5m-smartdns-16002"),
}
groups = {}
active = None
for line in lines:
    if line.startswith("group-begin "):
        if active is not None:
            raise SystemExit("FAIL: nested or unterminated group")
        active = {"name": line.split()[1], "lines": []}
    elif line == "group-end":
        if active is None:
            raise SystemExit("FAIL: group-end without group-begin")
        groups[active["name"]] = active["lines"]
        active = None
    elif active is not None:
        active["lines"].append(line)
if active is not None:
    raise SystemExit("FAIL: unterminated production client group")

if set(groups) != {value[0] for value in expected_clients.values()}:
    raise SystemExit(f"FAIL: unexpected production client groups: {sorted(groups)}")

for cidr, (group_name, proxy_name) in expected_clients.items():
    block = groups[group_name]
    if f"group-match -client-ip {cidr}" not in block:
        raise SystemExit(f"FAIL: {group_name} does not match {cidr}")
    proxy_lines = [line for line in lines if line.startswith("proxy-server ") and f"-name {proxy_name}" in line]
    if len(proxy_lines) != 1 or f"socks5://127.0.0.1:{proxy_name.rsplit('-', 1)[1]}" not in proxy_lines[0]:
        raise SystemExit(f"FAIL: missing or mismatched SOCKS mapping for {cidr}")
    # Production emits server-tls declarations before group-begin; the
    # group name on each declaration is the association, not textual nesting.
    upstreams = [
        line for line in lines
        if line.startswith("server-tls ") and f"-group {group_name}" in line
    ]
    if len(upstreams) != 4:
        raise SystemExit(f"FAIL: expected four generated DoT endpoints for {cidr}, got {len(upstreams)}")
    for line in upstreams:
        if f"-proxy {proxy_name}" not in line or "-exclude-default-group" not in line:
            raise SystemExit(f"FAIL: client DoT endpoint escapes its assigned group/proxy: {line}")

print("PASS: production SmartDNS config has dual-stack 6055 ingress and exact IPv4/IPv6 per-client SOCKS/DoT mappings.")
print("LIMIT: structural validation only; no daemon load, successful SOCKS tunnel, TLS verification, or DNS transaction is proven.")
