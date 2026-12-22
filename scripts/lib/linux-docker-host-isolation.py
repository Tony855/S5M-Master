#!/usr/bin/env python3
"""Strict, side-effect-free primitives for Linux Docker Host isolation.

This module deliberately does not mutate firewall state. Enforcement is added
only after topology discovery and policy validation can be tested independently.
"""
from __future__ import annotations

import argparse
import ipaddress
import json
import os
import stat
import sys
from pathlib import Path
from typing import Any


class PolicyError(ValueError):
    pass


def load_policy(path: str | os.PathLike[str]) -> dict[str, Any]:
    policy_path = Path(path)
    try:
        info = policy_path.lstat()
    except OSError as exc:
        raise PolicyError(f"cannot stat policy file: {exc}") from exc
    if stat.S_ISLNK(info.st_mode) or not stat.S_ISREG(info.st_mode):
        raise PolicyError("policy must be a regular non-symlink file")
    if info.st_uid != 0:
        raise PolicyError("policy file must be owned by root")
    if stat.S_IMODE(info.st_mode) & 0o022:
        raise PolicyError("policy file must not be group/world writable")
    try:
        raw = json.loads(policy_path.read_text(encoding="utf-8"))
    except (OSError, UnicodeError, json.JSONDecodeError) as exc:
        raise PolicyError(f"cannot read valid JSON policy: {exc}") from exc
    if not isinstance(raw, dict) or set(raw) != {"version", "trusted_sources"}:
        raise PolicyError("policy keys must be exactly: version, trusted_sources")
    if raw["version"] != 1:
        raise PolicyError("unsupported policy version")
    sources = raw["trusted_sources"]
    if not isinstance(sources, dict) or set(sources) != {"ipv4", "ipv6"}:
        raise PolicyError("trusted_sources must contain exactly ipv4 and ipv6 arrays")
    normalized: dict[str, list[str]] = {"ipv4": [], "ipv6": []}
    for key, version in (("ipv4", 4), ("ipv6", 6)):
        values = sources[key]
        if not isinstance(values, list):
            raise PolicyError(f"trusted_sources.{key} must be an array")
        seen: set[str] = set()
        for value in values:
            if not isinstance(value, str) or not value or value.strip() != value:
                raise PolicyError(f"invalid CIDR entry in trusted_sources.{key}")
            try:
                network = ipaddress.ip_network(value, strict=True)
            except ValueError as exc:
                raise PolicyError(f"invalid CIDR {value!r}: {exc}") from exc
            if network.version != version:
                raise PolicyError(f"address family mismatch for {value!r}")
            if network.prefixlen == 0:
                raise PolicyError("default routes (/0) are not accepted as trusted sources")
            canonical = str(network)
            if canonical in seen:
                raise PolicyError(f"duplicate trusted source: {canonical}")
            seen.add(canonical)
            normalized[key].append(canonical)
    return {"version": 1, "trusted_sources": normalized}


def normalize_docker_inspect(document: Any) -> list[dict[str, Any]]:
    """Normalize Docker inspect JSON without assuming container IP addresses."""
    if not isinstance(document, list) or len(document) != 1:
        raise PolicyError("Docker inspect must return exactly one container")
    item = document[0]
    if not isinstance(item, dict):
        raise PolicyError("invalid Docker inspect response")
    state = item.get("State")
    settings = item.get("NetworkSettings")
    if not isinstance(state, dict) or state.get("Running") is not True:
        raise PolicyError("Agent container is not running")
    if not isinstance(settings, dict):
        raise PolicyError("Docker network settings are unavailable")
    networks = settings.get("Networks")
    ports = settings.get("Ports")
    if not isinstance(networks, dict) or not isinstance(ports, dict):
        raise PolicyError("Docker network or published-port topology is unavailable")

    addresses: list[str] = []
    for network in networks.values():
        if not isinstance(network, dict):
            raise PolicyError("unclassifiable Docker network entry")
        for field, version in (("IPAddress", 4), ("GlobalIPv6Address", 6)):
            address = network.get(field) or ""
            if address:
                try:
                    parsed = ipaddress.ip_address(address)
                except ValueError as exc:
                    raise PolicyError(f"invalid container address {address!r}") from exc
                if parsed.version != version:
                    raise PolicyError(f"container address family mismatch: {address!r}")
                addresses.append(str(parsed))
    if not addresses:
        raise PolicyError("no container addresses discovered")

    mappings: list[dict[str, Any]] = []
    for key, bindings in ports.items():
        if not isinstance(key, str) or "/" not in key:
            raise PolicyError("invalid Docker container port key")
        container_port_text, protocol = key.rsplit("/", 1)
        if protocol not in {"tcp", "udp"} or not container_port_text.isdigit():
            raise PolicyError(f"unsupported Docker port mapping: {key!r}")
        container_port = int(container_port_text)
        if not 1 <= container_port <= 65535:
            raise PolicyError(f"invalid container port: {key!r}")
        if bindings is None:
            continue
        if not isinstance(bindings, list):
            raise PolicyError(f"invalid published bindings for {key!r}")
        for binding in bindings:
            if not isinstance(binding, dict):
                raise PolicyError(f"invalid published binding for {key!r}")
            host_ip = binding.get("HostIp", "")
            host_port = binding.get("HostPort", "")
            if not isinstance(host_ip, str) or not isinstance(host_port, str) or not host_port.isdigit():
                raise PolicyError(f"invalid host binding for {key!r}")
            if host_ip:
                try:
                    host_addr = ipaddress.ip_address(host_ip)
                except ValueError as exc:
                    raise PolicyError(f"invalid published host address {host_ip!r}") from exc
                host_ip = str(host_addr)
            port = int(host_port)
            if not 1 <= port <= 65535:
                raise PolicyError(f"invalid published host port {host_port!r}")
            mappings.append({
                "host_ip": host_ip, "host_port": port,
                "container_port": container_port, "protocol": protocol,
                "container_addresses": sorted(set(addresses)),
            })
    return sorted(mappings, key=lambda x: (x["protocol"], x["host_ip"], x["host_port"], x["container_port"]))


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--policy", default="/etc/s5m-agent/host-isolation.json")
    parser.add_argument("--validate-policy", action="store_true")
    args = parser.parse_args()
    if not sys.platform.startswith("linux"):
        print("SKIP: Linux Docker Host controller is not supported on this platform")
        return 0
    try:
        policy = load_policy(args.policy)
        if args.validate_policy:
            print(json.dumps(policy, sort_keys=True))
            return 0
    except PolicyError as exc:
        print(f"host-isolation: unsafe or unavailable policy: {exc}", file=sys.stderr)
        return 1
    print("host-isolation: policy validated; enforcement is not enabled", file=sys.stderr)
    return 2


if __name__ == "__main__":
    raise SystemExit(main())
