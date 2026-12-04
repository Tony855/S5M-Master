#!/usr/bin/env python3
"""Check the production generator's IPv6 routed-ingress contract."""
from pathlib import Path
import sys

lines = [
    line.strip()
    for line in Path(sys.argv[1]).read_text(encoding="utf-8").splitlines()
    if line.strip() and not line.lstrip().startswith("#")
]
required = (
    "bind 172.31.10.10:6055",
    "bind-tcp 172.31.10.10:6055",
    "bind [fd31:31:10::10]:6055",
    "bind-tcp [fd31:31:10::10]:6055",
    "group-match -client-ip 192.168.60.10/32",
    "group-match -client-ip fd31:50::10/128",
    "proxy-server socks5://127.0.0.1:16002 -name s5m-smartdns-16002",
)
for directive in required:
    if directive not in lines:
        raise SystemExit(f"FAIL: missing production IPv6 fixture directive: {directive}")

group = "s5m-smartdns-group-16002"
blocks = []
active = None
for line in lines:
    if line.startswith("group-begin "):
        active = {"name": line.split()[1], "lines": []}
    elif line == "group-end":
        if active is None:
            raise SystemExit("FAIL: group-end without group-begin")
        blocks.append(active)
        active = None
    elif active is not None:
        active["lines"].append(line)
if active is not None:
    raise SystemExit("FAIL: unterminated group")
matches = [item for item in blocks if item["name"] == group]
if len(matches) != 1 or "group-match -client-ip fd31:50::10/128" not in matches[0]["lines"]:
    raise SystemExit("FAIL: IPv6 /128 source does not select its dedicated production group")
upstreams = [
    line for line in lines
    if line.startswith("server-tls ") and f"-group {group}" in line
]
if len(upstreams) != 4:
    raise SystemExit(f"FAIL: expected four generated IPv6 DoT endpoints, got {len(upstreams)}")
if any("-proxy s5m-smartdns-16002" not in line or "-exclude-default-group" not in line for line in upstreams):
    raise SystemExit("FAIL: IPv6 DoT upstream escaped its assigned SOCKS listener")
print("PASS: production-generated IPv6 /128 mapping binds dual-stack 6055 and pins all four DoT endpoints to the dedicated SOCKS listener.")
