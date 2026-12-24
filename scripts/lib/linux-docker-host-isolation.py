#!/usr/bin/env python3
"""Linux Docker Host isolation policy, topology discovery and nftables controller."""
from __future__ import annotations

import argparse
import fcntl
import hashlib
import subprocess
import ipaddress
import json
import os
import stat
import sys
import tempfile
from datetime import datetime, timezone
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

TABLE_NAME = "s5m_agent_host"
TABLE_OWNERSHIP_COMMENT = "s5m-agent-host-isolation-owned-v1"
LOCK_FILE = "/run/lock/s5m-agent-host-isolation.lock"


def _nft_quote(value: str) -> str:
    return json.dumps(value)


def render_nftables(policy: dict[str, Any], mappings: list[dict[str, Any]]) -> tuple[str, str]:
    """Render an isolated inet table protecting only inspected Agent publications."""
    sources = policy["trusted_sources"]
    lines = [
        f"add table inet {TABLE_NAME} {{ comment {_nft_quote(TABLE_OWNERSHIP_COMMENT)}; }}",
        f"add set inet {TABLE_NAME} trusted4 {{ type ipv4_addr; flags interval; }}",
        f"add set inet {TABLE_NAME} trusted6 {{ type ipv6_addr; flags interval; }}",
        f"add chain inet {TABLE_NAME} input_guard {{ type filter hook input priority -10; policy accept; }}",
        f"add chain inet {TABLE_NAME} forward_guard {{ type filter hook forward priority -10; policy accept; }}",
    ]
    for family, values in (("trusted4", sources["ipv4"]), ("trusted6", sources["ipv6"])):
        if values:
            lines.append(f"add element inet {TABLE_NAME} {family} {{ " + ", ".join(values) + " }")

    isolation_enabled = bool(sources["ipv4"] or sources["ipv6"])
    for item in mappings:
        protocol = item["protocol"]
        host_port = item["host_port"]
        host_ip = item["host_ip"]
        # A blank Docker HostIp means wildcard. An explicit wildcard is also
        # family-specific; a concrete address is constrained to that address.
        families: list[int]
        if host_ip in ("", "0.0.0.0"):
            families = [4] if host_ip == "0.0.0.0" else [4, 6]
        elif host_ip == "::":
            families = [6]
        else:
            families = [ipaddress.ip_address(host_ip).version]
        loopback_binding = host_ip in ("127.0.0.1", "::1")
        # An empty dual-stack allowlist is the default-off state. Keep the
        # loopback-only protections, but do not install remote INPUT/FORWARD
        # allow/deny rules that would otherwise lock out every source.
        if not isolation_enabled and not loopback_binding:
            continue
        for family in families:
            addr_match = ""
            if host_ip and host_ip not in ("0.0.0.0", "::"):
                addr_match = ("ip daddr " if family == 4 else "ip6 daddr ") + host_ip + " "
            elif host_ip == "0.0.0.0" and family == 4:
                addr_match = "ip daddr 0.0.0.0/0 "
            elif host_ip == "::" and family == 6:
                addr_match = "ip6 daddr ::/0 "
            source_expr = "ip saddr @trusted4" if family == 4 else "ip6 saddr @trusted6"
            # Loopback publications are local-only: permit packets entering via
            # lo, and explicitly reject packets arriving on any other interface.
            # They must not depend on the remote trusted-source CIDR policy.
            if loopback_binding:
                lines.append(
                    f"add rule inet {TABLE_NAME} input_guard iifname \"lo\" {addr_match}{protocol} dport {host_port} "
                    f"accept comment {_nft_quote('s5m-host-loopback-allow')}"
                )
                lines.append(
                    f"add rule inet {TABLE_NAME} input_guard {addr_match}{protocol} dport {host_port} "
                    f"drop comment {_nft_quote('s5m-host-loopback-deny')}"
                )
                continue
            # INPUT covers docker-proxy/userland-proxy host sockets.
            lines.append(
                f"add rule inet {TABLE_NAME} input_guard {addr_match}{protocol} dport {host_port} "
                f"{source_expr} accept comment {_nft_quote('s5m-host-input-allow')}"
            )
            lines.append(
                f"add rule inet {TABLE_NAME} input_guard {addr_match}{protocol} dport {host_port} "
                f"drop comment {_nft_quote('s5m-host-input-deny')}"
            )

        if loopback_binding:
            continue

        # FORWARD sees the translated container destination, not the host port.
        for address in item["container_addresses"]:
            parsed = ipaddress.ip_address(address)
            source_expr = "ip saddr @trusted4" if parsed.version == 4 else "ip6 saddr @trusted6"
            family_expr = "ip daddr " if parsed.version == 4 else "ip6 daddr "
            match = f"ct status dnat {family_expr}{address} {protocol} dport {item['container_port']}"
            lines.append(
                f"add rule inet {TABLE_NAME} forward_guard {match} {source_expr} accept "
                f"comment {_nft_quote('s5m-host-forward-allow')}"
            )
            lines.append(
                f"add rule inet {TABLE_NAME} forward_guard {match} drop "
                f"comment {_nft_quote('s5m-host-forward-deny')}"
            )

    body = "\n".join(lines) + "\n"
    digest = hashlib.sha256(body.encode("utf-8")).hexdigest()
    return body, digest



def load_prestart_bindings(path: str | os.PathLike[str]) -> list[dict[str, Any]]:
    """Load root-owned exact host publication bindings before Docker starts."""
    bindings_path = Path(path)
    try:
        info = bindings_path.lstat()
    except OSError as exc:
        raise PolicyError(f"cannot stat prestart bindings file: {exc}") from exc
    if stat.S_ISLNK(info.st_mode) or not stat.S_ISREG(info.st_mode):
        raise PolicyError("prestart bindings must be a regular non-symlink file")
    if info.st_uid != 0 or stat.S_IMODE(info.st_mode) & 0o022:
        raise PolicyError("prestart bindings must be root-owned and not group/world writable")
    try:
        raw = json.loads(bindings_path.read_text(encoding="utf-8"))
    except (OSError, UnicodeError, json.JSONDecodeError) as exc:
        raise PolicyError(f"cannot read valid prestart bindings JSON: {exc}") from exc
    if not isinstance(raw, dict) or set(raw) != {"version", "bindings"} or raw["version"] != 1:
        raise PolicyError("prestart bindings schema must contain only version=1 and bindings")
    if not isinstance(raw["bindings"], list):
        raise PolicyError("prestart bindings must be an array")
    normalized: list[dict[str, Any]] = []
    seen: set[tuple[str, int, str]] = set()
    for item in raw["bindings"]:
        if not isinstance(item, dict) or set(item) != {"host_ip", "host_port", "protocol"}:
            raise PolicyError("each prestart binding must contain host_ip, host_port and protocol")
        host_ip, port, protocol = item["host_ip"], item["host_port"], item["protocol"]
        if not isinstance(host_ip, str) or protocol not in {"tcp", "udp"}:
            raise PolicyError("invalid prestart host binding")
        if host_ip:
            try:
                host_ip = str(ipaddress.ip_address(host_ip))
            except ValueError as exc:
                raise PolicyError(f"invalid prestart host address: {host_ip!r}") from exc
        if isinstance(port, bool) or not isinstance(port, int) or not 1 <= port <= 65535:
            raise PolicyError("prestart host port must be an integer from 1 to 65535")
        key = (host_ip, port, protocol)
        if key in seen:
            continue
        seen.add(key)
        normalized.append({"host_ip": host_ip, "host_port": port, "protocol": protocol})
    if not normalized:
        raise PolicyError("prestart bindings must not be empty")
    return sorted(normalized, key=lambda x: (x["protocol"], x["host_ip"], x["host_port"]))


def render_prestart_nftables(policy: dict[str, Any],
                             bindings: list[dict[str, Any]]) -> tuple[str, str]:
    """Protect planned Docker host ports before the container has an IP address."""
    if not bindings:
        raise PolicyError("refusing to render an empty prestart publication guard")
    lines = [
        f"add table inet {TABLE_NAME} {{ comment {_nft_quote(TABLE_OWNERSHIP_COMMENT)}; }}",
        f"add set inet {TABLE_NAME} trusted4 {{ type ipv4_addr; flags interval; }}",
        f"add set inet {TABLE_NAME} trusted6 {{ type ipv6_addr; flags interval; }}",
        f"add chain inet {TABLE_NAME} input_guard {{ type filter hook input priority -10; policy accept; }}",
        f"add chain inet {TABLE_NAME} forward_guard {{ type filter hook forward priority -10; policy accept; }}",
    ]
    for family, values in (("trusted4", policy["trusted_sources"]["ipv4"]),
                           ("trusted6", policy["trusted_sources"]["ipv6"])):
        if values:
            lines.append(f"add element inet {TABLE_NAME} {family} {{ " + ", ".join(values) + " }")

    sources = policy["trusted_sources"]
    isolation_enabled = bool(sources["ipv4"] or sources["ipv6"])
    for item in bindings:
        host_ip, host_port, protocol = item["host_ip"], item["host_port"], item["protocol"]
        if host_ip not in ("127.0.0.1", "::1") and not isolation_enabled:
            continue
        if host_ip in ("127.0.0.1", "::1"):
            family = 4 if ":" not in host_ip else 6
            addr_match = ("ip daddr " if family == 4 else "ip6 daddr ") + host_ip + " "
            lines.append(
                f"add rule inet {TABLE_NAME} input_guard iifname \"lo\" {addr_match}{protocol} dport {host_port} "
                f"accept comment {_nft_quote('s5m-host-prestart-loopback-allow')}"
            )
            lines.append(
                f"add rule inet {TABLE_NAME} input_guard {addr_match}{protocol} dport {host_port} "
                f"drop comment {_nft_quote('s5m-host-prestart-loopback-deny')}"
            )
            continue

        if host_ip in ("", "0.0.0.0", "::"):
            families = [4, 6] if host_ip == "" else ([4] if host_ip == "0.0.0.0" else [6])
        else:
            families = [ipaddress.ip_address(host_ip).version]
        for family in families:
            if host_ip and host_ip not in ("0.0.0.0", "::"):
                addr_match = ("ip daddr " if family == 4 else "ip6 daddr ") + host_ip + " "
            elif host_ip == "0.0.0.0" and family == 4:
                addr_match = "ip daddr 0.0.0.0/0 "
            elif host_ip == "::" and family == 6:
                addr_match = "ip6 daddr ::/0 "
            else:
                addr_match = ""
            source_expr = "ip saddr @trusted4" if family == 4 else "ip6 saddr @trusted6"
            family_expr = "meta nfproto ipv4 " if family == 4 else "meta nfproto ipv6 "
            lines.append(
                f"add rule inet {TABLE_NAME} input_guard {addr_match}{protocol} dport {host_port} "
                f"{source_expr} accept comment {_nft_quote('s5m-host-prestart-input-allow')}"
            )
            lines.append(
                f"add rule inet {TABLE_NAME} input_guard {addr_match}{protocol} dport {host_port} "
                f"drop comment {_nft_quote('s5m-host-prestart-input-deny')}"
            )
            original_address = ""
            if host_ip and host_ip not in ("0.0.0.0", "::"):
                original_address = ("ct original ip daddr " if family == 4
                                    else "ct original ip6 daddr ") + host_ip + " "
            lines.append(
                f"add rule inet {TABLE_NAME} forward_guard {family_expr}ct status dnat "
                f"ct original protocol {protocol} ct original proto-dst {host_port} "
                f"{original_address}{source_expr} accept "
                f"comment {_nft_quote('s5m-host-prestart-forward-allow')}"
            )
            lines.append(
                f"add rule inet {TABLE_NAME} forward_guard {family_expr}ct status dnat "
                f"ct original protocol {protocol} ct original proto-dst {host_port} "
                f"{original_address}drop comment {_nft_quote('s5m-host-prestart-forward-deny')}"
            )
    body = "\n".join(lines) + "\n"
    return body, hashlib.sha256(body.encode("utf-8")).hexdigest()

def nft_table_has_s5m_ownership(output: str) -> bool:
    """Require the exact marker on the nft JSON table object, not a chain or rule."""
    if not isinstance(output, str) or not output.strip():
        return False
    try:
        document = json.loads(output)
    except (TypeError, json.JSONDecodeError):
        return False
    if not isinstance(document, dict) or not isinstance(document.get("nftables"), list):
        return False
    tables = []
    for entry in document["nftables"]:
        if not isinstance(entry, dict) or not isinstance(entry.get("table"), dict):
            continue
        table = entry["table"]
        if table.get("family") == "inet" and table.get("name") == TABLE_NAME:
            tables.append(table)
    return len(tables) == 1 and tables[0].get("comment") == TABLE_OWNERSHIP_COMMENT

def nft_table_is_legacy_s5m_owned(output: str) -> bool:
    """Recognize only the complete, unmarked legacy S5M table shape for safe upgrade."""
    if not isinstance(output, str) or not output.strip():
        return False
    try:
        document = json.loads(output)
    except (TypeError, json.JSONDecodeError):
        return False
    entries = document.get("nftables") if isinstance(document, dict) else None
    if not isinstance(entries, list):
        return False

    tables = []
    objects = []
    for entry in entries:
        if not isinstance(entry, dict):
            return False
        for kind, value in entry.items():
            if kind == "metainfo":
                continue
            if not isinstance(value, dict):
                return False
            if value.get("family") == "inet" and value.get("table") == TABLE_NAME:
                objects.append((kind, value))
            elif kind == "table" and value.get("family") == "inet" and value.get("name") == TABLE_NAME:
                tables.append(value)
    if len(tables) != 1 or tables[0].get("comment") is not None:
        return False

    chains = {}
    sets = {}
    rules = []
    for kind, value in objects:
        if kind == "chain":
            name = value.get("name")
            if name in chains:
                return False
            chains[name] = value
        elif kind == "set":
            name = value.get("name")
            if name in sets:
                return False
            sets[name] = value
        elif kind == "rule":
            rules.append(value)
        else:
            return False

    if set(chains) != {"input_guard", "forward_guard"}:
        return False
    for name, hook in (("input_guard", "input"), ("forward_guard", "forward")):
        chain = chains[name]
        if (chain.get("type") != "filter" or chain.get("hook") != hook or
                chain.get("prio") != -10 or chain.get("policy") != "accept"):
            return False
    if set(sets) != {"trusted4", "trusted6"}:
        return False
    flags4 = sets["trusted4"].get("flags")
    flags6 = sets["trusted6"].get("flags")
    if (sets["trusted4"].get("type") != "ipv4_addr" or
            not isinstance(flags4, list) or "interval" not in flags4):
        return False
    if (sets["trusted6"].get("type") != "ipv6_addr" or
            not isinstance(flags6, list) or "interval" not in flags6):
        return False

    allowed_comments = {
        "s5m-host-input-allow", "s5m-host-input-deny",
        "s5m-host-forward-allow", "s5m-host-forward-deny",
        "s5m-host-loopback-allow", "s5m-host-loopback-deny",
        "s5m-host-prestart-input-allow", "s5m-host-prestart-input-deny",
        "s5m-host-prestart-forward-allow", "s5m-host-prestart-forward-deny",
        "s5m-host-prestart-loopback-allow", "s5m-host-prestart-loopback-deny",
    }
    observed = set()
    for rule in rules:
        if rule.get("chain") not in {"input_guard", "forward_guard"}:
            return False
        comment = rule.get("comment")
        if comment not in allowed_comments:
            return False
        if comment.startswith("s5m-host-input-") and rule.get("chain") != "input_guard":
            return False
        if comment.startswith("s5m-host-forward-") and rule.get("chain") != "forward_guard":
            return False
        if comment.startswith("s5m-host-loopback-") and rule.get("chain") != "input_guard":
            return False
        observed.add(comment)
    return bool(rules) and {
        "s5m-host-input-allow", "s5m-host-input-deny",
        "s5m-host-forward-allow", "s5m-host-forward-deny",
    }.issubset(observed)


def apply_nftables(script: str, runner=subprocess.run) -> str:
    """Atomically replace the S5M-owned table and restore its prior guard on verify failure."""
    if not sys.platform.startswith("linux"):
        raise PolicyError("Linux nftables controller cannot run on this platform")
    lock_path = Path(LOCK_FILE)
    lock_path.parent.mkdir(parents=True, exist_ok=True)
    with lock_path.open("w", encoding="ascii") as lock:
        fcntl.flock(lock.fileno(), fcntl.LOCK_EX)
        exists = runner(["nft", "list", "table", "inet", TABLE_NAME],
                        text=True, capture_output=True, check=False)
        previous_table = exists.stdout if exists.returncode == 0 else ""
        if exists.returncode == 0:
            ownership = runner(["nft", "-j", "list", "table", "inet", TABLE_NAME],
                               text=True, capture_output=True, check=False)
            if ownership.returncode != 0 or not (
                nft_table_has_s5m_ownership(ownership.stdout) or
                nft_table_is_legacy_s5m_owned(ownership.stdout)
            ):
                raise PolicyError(
                    "refusing to replace unowned or legacy nftables table; "
                    "S5M ownership could not be established safely"
                )
        elif exists.returncode != 1:
            raise PolicyError("cannot determine ownership table state: " + (exists.stderr or "").strip())
        batch = script
        if exists.returncode == 0:
            batch = f"delete table inet {TABLE_NAME}\n" + batch
        checked = runner(["nft", "-c", "-f", "-"], input=batch,
                         text=True, capture_output=True, check=False)
        if checked.returncode != 0:
            raise PolicyError("nftables candidate check failed: " + (checked.stderr or "").strip())
        applied = runner(["nft", "-f", "-"], input=batch,
                         text=True, capture_output=True, check=False)
        if applied.returncode != 0:
            raise PolicyError("nftables atomic apply failed: " + (applied.stderr or "").strip())
        verified = runner(["nft", "-a", "list", "table", "inet", TABLE_NAME],
                          text=True, capture_output=True, check=False)

        def restore_previous_guard() -> bool:
            if not previous_table.strip():
                return False
            restore_batch = f"delete table inet {TABLE_NAME}\n" + previous_table
            restore_check = runner(["nft", "-c", "-f", "-"], input=restore_batch,
                                   text=True, capture_output=True, check=False)
            if restore_check.returncode != 0:
                return False
            restore_apply = runner(["nft", "-f", "-"], input=restore_batch,
                                   text=True, capture_output=True, check=False)
            return restore_apply.returncode == 0

        verification_error = ""
        if verified.returncode != 0:
            verification_error = "nftables post-apply verification failed: " + (verified.stderr or "").strip()
        else:
            ownership = runner(["nft", "-j", "list", "table", "inet", TABLE_NAME],
                               text=True, capture_output=True, check=False)
            if ownership.returncode != 0 or not nft_table_has_s5m_ownership(ownership.stdout):
                verification_error = "nftables post-apply verification failed: S5M table-level ownership marker is missing"
            for required in ("input_guard", "forward_guard", "trusted4", "trusted6"):
                if required not in verified.stdout:
                    verification_error = "nftables post-apply verification missing " + required
                    break
            if not verification_error:
                for marker in ("s5m-host-input-allow", "s5m-host-input-deny",
                               "s5m-host-forward-allow", "s5m-host-forward-deny",
                               "s5m-host-loopback-allow", "s5m-host-loopback-deny",
                               "s5m-host-prestart-input-allow", "s5m-host-prestart-input-deny",
                               "s5m-host-prestart-forward-allow", "s5m-host-prestart-forward-deny",
                               "s5m-host-prestart-loopback-allow", "s5m-host-prestart-loopback-deny"):
                    expected = script.count(marker)
                    if expected and verified.stdout.count(marker) < expected:
                        verification_error = "nftables post-apply verification missing rules: " + marker
                        break
        if not verification_error and not _rules_are_verified(script, verified.stdout):
            verification_error = "nftables post-apply verification failed: trusted sets or live rule coverage differ from candidate"
        if verification_error:
            if previous_table.strip() and not restore_previous_guard():
                raise PolicyError(verification_error + "; previous S5M guard restoration also failed")
            raise PolicyError(verification_error + ("; previous S5M guard restored" if previous_table.strip()
                                                    else "; no previous S5M guard existed"))
        return verified.stdout

def discover_container(container: str, runner=subprocess.run) -> list[dict[str, Any]]:
    result = runner(["docker", "inspect", container], text=True,
                    capture_output=True, check=False)
    if result.returncode != 0:
        raise PolicyError("Docker inspect failed: " + (result.stderr or "").strip())
    try:
        document = json.loads(result.stdout)
    except json.JSONDecodeError as exc:
        raise PolicyError("Docker inspect returned malformed JSON") from exc
    return normalize_docker_inspect(document)



DEFAULT_EVIDENCE_PATH = "/var/lib/s5m-agent/host-isolation-evidence.json"
DEFAULT_RECONCILE_STATE = "/var/lib/s5m-agent-host-isolation/last-reconcile.json"
RECONCILE_MAX_AGE_SECONDS = 120
HOST_EVIDENCE_SCOPE = "linux-docker-host"


def inspect_container_snapshot(container: str, runner=subprocess.run) -> tuple[dict[str, Any], list[dict[str, Any]]]:
    result = runner(["docker", "inspect", container], text=True,
                    capture_output=True, check=False)
    if result.returncode != 0:
        raise PolicyError("Docker inspect failed for Host evidence: " + (result.stderr or "").strip())
    try:
        document = json.loads(result.stdout)
    except json.JSONDecodeError as exc:
        raise PolicyError("Docker inspect returned malformed Host evidence JSON") from exc
    mappings = normalize_docker_inspect(document)
    item = document[0]
    container_id = item.get("Id")
    name = item.get("Name")
    image_id = item.get("Image")
    if not isinstance(container_id, str) or len(container_id) != 64 or any(ch not in "0123456789abcdef" for ch in container_id.lower()):
        raise PolicyError("Docker immutable container ID is unavailable or malformed")
    if not isinstance(name, str) or not name:
        raise PolicyError("Docker container name is unavailable")
    if not isinstance(image_id, str) or not image_id.startswith("sha256:") or len(image_id) != 71:
        raise PolicyError("Docker immutable image ID is unavailable or malformed")
    return {"id": container_id.lower(), "name": name.lstrip("/"),
            "image_id": image_id, "state": "running"}, mappings


def _nft_set_members(output: str, name: str) -> set[str] | None:
    token = f"set {name} {{"
    start = output.find(token)
    if start < 0:
        return None
    opening = output.find("{", start)
    depth = 0
    closing = -1
    for index in range(opening, len(output)):
        if output[index] == "{":
            depth += 1
        elif output[index] == "}":
            depth -= 1
            if depth == 0:
                closing = index
                break
    if closing < 0:
        return None
    block = output[opening + 1:closing]
    marker = "elements ="
    element_start = block.find(marker)
    if element_start < 0:
        return set()
    brace_start = block.find("{", element_start + len(marker))
    brace_end = block.find("}", brace_start + 1)
    if brace_start < 0 or brace_end < 0:
        return None
    return {item.strip() for item in block[brace_start + 1:brace_end].split(",") if item.strip()}


def _rules_are_verified(script: str, output: str) -> bool:
    for required in ("input_guard", "forward_guard", "trusted4", "trusted6"):
        if required not in output:
            return False
    for family in ("trusted4", "trusted6"):
        expected: set[str] = set()
        prefix = f"add element inet {TABLE_NAME} {family} {{"
        for line in script.splitlines():
            if line.startswith(prefix) and "}" in line:
                body = line.split("{", 1)[1].rsplit("}", 1)[0]
                expected.update(item.strip() for item in body.split(",") if item.strip())
        actual = _nft_set_members(output, family)
        if actual is None or actual != expected:
            return False
    for marker in ("s5m-host-input-allow", "s5m-host-input-deny",
                   "s5m-host-forward-allow", "s5m-host-forward-deny",
                   "s5m-host-loopback-allow", "s5m-host-loopback-deny",
                   "s5m-host-prestart-input-allow", "s5m-host-prestart-input-deny",
                   "s5m-host-prestart-forward-allow", "s5m-host-prestart-forward-deny",
                   "s5m-host-prestart-loopback-allow", "s5m-host-prestart-loopback-deny"):
        expected = script.count(marker)
        if expected and output.count(marker) < expected:
            return False
    return True


def _systemd_unit_state(unit: str, runner=subprocess.run) -> dict[str, bool]:
    active = runner(["systemctl", "is-active", "--quiet", unit],
                    text=True, capture_output=True, check=False).returncode == 0
    enabled = runner(["systemctl", "is-enabled", "--quiet", unit],
                     text=True, capture_output=True, check=False).returncode == 0
    return {"active": active, "enabled": enabled}




def record_reconcile(container: str, path: str | os.PathLike[str] = DEFAULT_RECONCILE_STATE,
                     now: datetime | None = None) -> str:
    timestamp = (now or datetime.now(timezone.utc)).astimezone(timezone.utc).isoformat().replace("+00:00", "Z")
    target = Path(path)
    target.parent.mkdir(parents=True, exist_ok=True, mode=0o700)
    parent_info = target.parent.lstat()
    if stat.S_ISLNK(parent_info.st_mode) or not stat.S_ISDIR(parent_info.st_mode):
        raise PolicyError("Host reconcile state directory must be a real directory")
    if os.geteuid() == 0 and (parent_info.st_uid != 0 or stat.S_IMODE(parent_info.st_mode) & 0o022):
        raise PolicyError("Host reconcile state directory must be root-owned and not group/world writable")
    fd, temporary = tempfile.mkstemp(prefix=".last-reconcile.", dir=str(target.parent))
    try:
        with os.fdopen(fd, "w", encoding="utf-8") as stream:
            json.dump({"version": 1, "container": container, "reconciled_at": timestamp,
                       "verified": True}, stream, sort_keys=True, separators=(",", ":"))
            stream.write("\n")
            stream.flush()
            os.fsync(stream.fileno())
        os.chmod(temporary, 0o600)
        if os.geteuid() == 0:
            os.chown(temporary, 0, 0)
        os.replace(temporary, target)
    except Exception:
        try: os.unlink(temporary)
        except OSError: pass
        raise
    return timestamp


def _marker_lines(output: str, marker: str) -> list[str]:
    needle = 'comment "' + marker + '"'
    return [line for line in output.splitlines() if needle in line]


def binding_rule_coverage(mapping: dict[str, Any], output: str,
                         policy: dict[str, Any] | None = None) -> dict[str, Any]:
    protocol, port = mapping["protocol"], mapping["host_port"]
    loopback = mapping["host_ip"] in ("127.0.0.1", "::1")
    if (not loopback and policy is not None and
            not (policy["trusted_sources"]["ipv4"] or policy["trusted_sources"]["ipv6"])):
        # Default-off means no remote INPUT/FORWARD rules are expected. This is
        # verified as an intentional policy state, not as missing rule coverage.
        return {"input_allow": True, "input_deny": True,
                "forward_allow": True, "forward_deny": True,
                "isolation_enabled": False, "verified": True}
    allow_marker = "s5m-host-loopback-allow" if loopback else "s5m-host-input-allow"
    deny_marker = "s5m-host-loopback-deny" if loopback else "s5m-host-input-deny"
    allow_lines, deny_lines = _marker_lines(output, allow_marker), _marker_lines(output, deny_marker)
    def has_port(lines: list[str], number: int) -> bool:
        return any(f"{protocol} dport {number}" in line for line in lines)
    input_allow_ok = has_port(allow_lines, port)
    input_deny_ok = has_port(deny_lines, port)
    if loopback:
        input_allow_ok = any(has_port([line], port) and 'iifname "lo"' in line
                             and mapping["host_ip"] in line for line in allow_lines)
        input_deny_ok = any(has_port([line], port) and mapping["host_ip"] in line for line in deny_lines)
        forward_allow_ok = forward_deny_ok = True
    else:
        host_ip = mapping["host_ip"]
        if not host_ip:
            input_allow_ok = (any(has_port([line], port) and "ip saddr @trusted4" in line for line in allow_lines)
                              and any(has_port([line], port) and "ip6 saddr @trusted6" in line for line in allow_lines))
            input_deny_ok = (any(has_port([line], port) and "ip saddr @trusted4" in line for line in deny_lines)
                             and any(has_port([line], port) and "ip6 saddr @trusted6" in line for line in deny_lines))
        elif host_ip == "0.0.0.0":
            input_allow_ok = any(has_port([line], port) and "ip daddr 0.0.0.0/0" in line
                                 and "ip saddr @trusted4" in line for line in allow_lines)
            input_deny_ok = any(has_port([line], port) and "ip daddr 0.0.0.0/0" in line
                                for line in deny_lines)
        elif host_ip == "::":
            input_allow_ok = any(has_port([line], port) and "ip6 daddr ::/0" in line
                                 and "ip6 saddr @trusted6" in line for line in allow_lines)
            input_deny_ok = any(has_port([line], port) and "ip6 daddr ::/0" in line
                                for line in deny_lines)
        else:
            family = ipaddress.ip_address(host_ip).version
            source_match = "ip saddr @trusted4" if family == 4 else "ip6 saddr @trusted6"
            input_allow_ok = any(has_port([line], port) and host_ip in line and source_match in line
                                 for line in allow_lines)
            input_deny_ok = any(has_port([line], port) and host_ip in line for line in deny_lines)
        forward_allow = _marker_lines(output, "s5m-host-forward-allow")
        forward_deny = _marker_lines(output, "s5m-host-forward-deny")
        addresses = mapping["container_addresses"]
        forward_allow_ok = bool(addresses) and all(
            any(has_port([line], mapping["container_port"]) and address in line for line in forward_allow)
            for address in addresses)
        forward_deny_ok = bool(addresses) and all(
            any(has_port([line], mapping["container_port"]) and address in line for line in forward_deny)
            for address in addresses)
    return {"input_allow": input_allow_ok, "input_deny": input_deny_ok,
            "forward_allow": forward_allow_ok, "forward_deny": forward_deny_ok,
            "isolation_enabled": True,
            "verified": all((input_allow_ok, input_deny_ok, forward_allow_ok, forward_deny_ok))}


def _read_reconcile_state(path: str | os.PathLike[str], now: datetime) -> tuple[dict[str, Any] | None, bool]:
    target = Path(path)
    try:
        info = target.lstat()
        if stat.S_ISLNK(info.st_mode) or not stat.S_ISREG(info.st_mode):
            return None, False
        if os.geteuid() == 0 and (info.st_uid != 0 or stat.S_IMODE(info.st_mode) & 0o022):
            return None, False
        state = json.loads(target.read_text(encoding="utf-8"))
        if not isinstance(state, dict) or set(state) != {"version", "container", "reconciled_at", "verified"}:
            return None, False
        if state["version"] != 1 or state["verified"] is not True or not isinstance(state["container"], str):
            return None, False
        parsed = datetime.fromisoformat(state["reconciled_at"].replace("Z", "+00:00"))
        age = (now - parsed.astimezone(timezone.utc)).total_seconds()
        return state, 0 <= age <= RECONCILE_MAX_AGE_SECONDS
    except (OSError, ValueError, TypeError, KeyError, json.JSONDecodeError):
        return None, False


def build_host_evidence(container: str, policy: dict[str, Any], runner=subprocess.run,
                        now: datetime | None = None, policy_path: str = "/etc/s5m-agent/host-isolation.json",
                        reconcile_state_path: str = DEFAULT_RECONCILE_STATE) -> dict[str, Any]:
    observed, mappings = inspect_container_snapshot(container, runner=runner)
    script, digest = render_nftables(policy, mappings)
    nft = runner(["nft", "-a", "list", "table", "inet", TABLE_NAME],
                 text=True, capture_output=True, check=False)
    nft_verified = nft.returncode == 0 and _rules_are_verified(script, nft.stdout)
    coverage = [binding_rule_coverage(item, nft.stdout if nft.returncode == 0 else "", policy) for item in mappings]
    bindings_verified = all(item["verified"] for item in coverage)
    docker = runner(["docker", "info"], text=True, capture_output=True, check=False)
    docker_connected = docker.returncode == 0
    units = {
        "events_service": _systemd_unit_state("s5m-agent-host-isolation-events.service", runner),
        "reconcile_timer": _systemd_unit_state("s5m-agent-host-isolation-reconcile.timer", runner),
        "boot_guard": _systemd_unit_state("s5m-agent-host-isolation-boot-guard.service", runner),
    }
    current = (now or datetime.now(timezone.utc)).astimezone(timezone.utc)
    reconcile_state, reconcile_fresh = _read_reconcile_state(reconcile_state_path, current)
    try:
        policy_sha256 = hashlib.sha256(Path(policy_path).read_bytes()).hexdigest()
    except OSError:
        policy_sha256 = ""
    failures = []
    if not docker_connected:
        failures.append("docker_daemon_unavailable")
    if not nft_verified:
        failures.append("owned_nftables_table_or_rule_coverage_unverified")
    if not bindings_verified:
        failures.append("published_binding_rule_coverage_unverified")
    if not policy_sha256:
        failures.append("host_policy_hash_unavailable")
    if not reconcile_fresh or not reconcile_state or reconcile_state.get("container") != observed["name"]:
        failures.append("last_reconcile_missing_stale_or_wrong_container")
    for name, state in units.items():
        if name == "boot_guard" and not mappings:
            continue
        if not state["active"] or not state["enabled"]:
            failures.append(name + "_not_active_and_enabled")
    bindings = []
    for mapping, result in zip(mappings, coverage):
        loopback = mapping["host_ip"] in ("127.0.0.1", "::1")
        bindings.append({**mapping,
            "ingress_coverage": ["input"] if loopback else ["input", "forward"],
            "rule_coverage": result})
    timestamp = current.isoformat().replace("+00:00", "Z")
    return {
        "version": 1, "scope": HOST_EVIDENCE_SCOPE, "generated_at": timestamp,
        "container": observed, "published_bindings": bindings,
        "trusted_sources": policy["trusted_sources"],
        "isolation_enabled": bool(policy["trusted_sources"]["ipv4"] or policy["trusted_sources"]["ipv6"]),
        "policy_sha256": policy_sha256,
        "docker_daemon": {"connected": docker_connected},
        "last_reconcile": {
            "container": reconcile_state.get("container") if reconcile_state else None,
            "reconciled_at": reconcile_state.get("reconciled_at") if reconcile_state else None,
            "fresh": reconcile_fresh, "max_age_seconds": RECONCILE_MAX_AGE_SECONDS},
        "boot_guard_required": bool(mappings),
        "nftables": {"family": "inet", "table": TABLE_NAME,
            "chains": ["input_guard", "forward_guard"], "rules_sha256": digest,
            "verified": nft_verified, "published_bindings_covered": bindings_verified,
            "observed_rules_sha256": hashlib.sha256(nft.stdout.encode("utf-8")).hexdigest() if nft.returncode == 0 else None},
        "systemd": units,
        "health": {"verified": not failures, "failure_reasons": failures},
    }


def persist_host_evidence(evidence: dict[str, Any], path: str | os.PathLike[str] = DEFAULT_EVIDENCE_PATH,
                          require_root: bool = True) -> str:
    if evidence.get("scope") != HOST_EVIDENCE_SCOPE or evidence.get("version") != 1:
        raise PolicyError("refusing to persist evidence outside the linux-docker-host scope")
    if require_root and os.geteuid() != 0:
        raise PolicyError("Host evidence must be persisted by root")
    target = Path(path)
    parent = target.parent
    parent.mkdir(parents=True, exist_ok=True)
    parent_info = parent.lstat()
    if stat.S_ISLNK(parent_info.st_mode) or not stat.S_ISDIR(parent_info.st_mode):
        raise PolicyError("Host evidence directory must be a real directory")
    if require_root and (parent_info.st_uid != 0 or stat.S_IMODE(parent_info.st_mode) & 0o022):
        raise PolicyError("Host evidence directory must be root-owned and not group/world writable")
    if target.exists() or target.is_symlink():
        if target.is_symlink() or not target.is_file():
            raise PolicyError("Host evidence destination must be a regular non-symlink file")
    fd, temporary = tempfile.mkstemp(prefix=".host-evidence.", dir=str(parent))
    try:
        with os.fdopen(fd, "w", encoding="utf-8") as stream:
            json.dump(evidence, stream, sort_keys=True, separators=(",", ":"))
            stream.write("\n")
            stream.flush()
            os.fsync(stream.fileno())
        os.chmod(temporary, 0o600)
        if require_root:
            os.chown(temporary, 0, 0)
        os.replace(temporary, target)
    except Exception:
        try:
            os.unlink(temporary)
        except OSError:
            pass
        raise
    return str(target)

def persist_published_bindings(mappings: list[dict[str, Any]]) -> None:
    """Keep the boot guard's bindings aligned with the currently inspected container."""
    target = Path("/var/lib/s5m-agent-host-isolation/published-bindings.json")
    parent = target.parent
    parent.mkdir(mode=0o700, parents=True, exist_ok=True)
    parent_info = parent.lstat()
    if (stat.S_ISLNK(parent_info.st_mode) or not stat.S_ISDIR(parent_info.st_mode) or
            parent_info.st_uid != 0 or stat.S_IMODE(parent_info.st_mode) & 0o022):
        raise PolicyError("S5M publication state directory must be root-owned, private and non-symlink")
    try:
        existing_info = target.lstat()
    except FileNotFoundError:
        existing_info = None
    if existing_info is not None and (
        stat.S_ISLNK(existing_info.st_mode) or not stat.S_ISREG(existing_info.st_mode) or
        existing_info.st_uid != 0 or stat.S_IMODE(existing_info.st_mode) & 0o022
    ):
        raise PolicyError("refusing to replace unsafe S5M publication state file")
    bindings = sorted({
        (item["host_ip"], item["host_port"], item["protocol"])
        for item in mappings
    })
    if not bindings:
        if existing_info is None:
            return
        target.unlink()
        return
    payload = {"version": 1, "bindings": [
        {"host_ip": host_ip, "host_port": host_port, "protocol": protocol}
        for host_ip, host_port, protocol in bindings
    ]}
    fd, temporary = tempfile.mkstemp(prefix=".published-bindings.", dir=str(parent))
    try:
        with os.fdopen(fd, "w", encoding="utf-8") as stream:
            json.dump(payload, stream, sort_keys=True, separators=(",", ":"))
            stream.write("\n")
            stream.flush()
            os.fsync(stream.fileno())
        os.chmod(temporary, 0o600)
        os.chown(temporary, 0, 0)
        os.replace(temporary, target)
    except Exception:
        try:
            os.unlink(temporary)
        except OSError:
            pass
        raise


def enable_host_isolation_units(runner=subprocess.run) -> None:
    """Restore only S5M monitoring units when an administrator re-enables isolation."""
    units = [
        "s5m-agent-host-isolation-events.service",
        "s5m-agent-host-isolation-reconcile.timer",
    ]
    bindings = Path("/var/lib/s5m-agent-host-isolation/published-bindings.json")
    for unit in units:
        result = runner(["systemctl", "enable", "--now", unit],
                        text=True, capture_output=True, check=False)
        if result.returncode != 0:
            raise PolicyError("cannot enable S5M isolation unit " + unit +
                              ": " + (result.stderr or "").strip())
    boot_guard = ["systemctl", "enable", "--now", "s5m-agent-host-isolation-boot-guard.service"] if bindings.exists() else ["systemctl", "disable", "--now", "s5m-agent-host-isolation-boot-guard.service"]
    result = runner(boot_guard, text=True, capture_output=True, check=False)
    if result.returncode != 0:
        raise PolicyError("cannot reconcile S5M boot guard: " + (result.stderr or "").strip())


def disable_host_isolation(runner=subprocess.run) -> dict[str, Any]:
    """Stop only S5M Host-isolation units and remove only its marked nftables table."""
    def table_exists_and_is_owned() -> bool:
        exists = runner(["nft", "list", "table", "inet", TABLE_NAME],
                        text=True, capture_output=True, check=False)
        if exists.returncode == 0:
            ownership = runner(["nft", "-j", "list", "table", "inet", TABLE_NAME],
                               text=True, capture_output=True, check=False)
            if ownership.returncode != 0 or not nft_table_has_s5m_ownership(ownership.stdout):
                raise PolicyError("refusing to delete nftables table without S5M ownership marker")
            return True
        if exists.returncode == 1 and "No such file or directory" in (exists.stderr or ""):
            return False
        raise PolicyError("cannot determine S5M nftables table state: " +
                          (exists.stderr or "").strip())

    # Check ownership before touching any service, so a foreign/legacy table
    # cannot cause S5M units to be stopped as a side effect.
    table_exists_and_is_owned()
    units = (
        "s5m-agent-host-isolation-reconcile.timer",
        "s5m-agent-host-isolation-events.service",
        "s5m-agent-host-isolation-boot-guard.service",
    )
    for unit in units:
        stopped = runner(["systemctl", "disable", "--now", unit],
                         text=True, capture_output=True, check=False)
        if stopped.returncode != 0:
            raise PolicyError("cannot stop/disable S5M isolation unit " + unit +
                              ": " + (stopped.stderr or "").strip())
    stopped = runner(["systemctl", "stop", "s5m-agent-host-isolation-reconcile.service"],
                     text=True, capture_output=True, check=False)
    if stopped.returncode != 0:
        raise PolicyError("cannot stop S5M isolation reconcile service: " +
                          (stopped.stderr or "").strip())

    lock_path = Path(LOCK_FILE)
    lock_path.parent.mkdir(parents=True, exist_ok=True)
    with lock_path.open("w", encoding="ascii") as lock:
        fcntl.flock(lock.fileno(), fcntl.LOCK_EX)
        if table_exists_and_is_owned():
            removed = runner(["nft", "delete", "table", "inet", TABLE_NAME],
                             text=True, capture_output=True, check=False)
            if removed.returncode != 0:
                raise PolicyError("cannot remove S5M nftables table: " +
                                  (removed.stderr or "").strip())
            remaining = runner(["nft", "list", "table", "inet", TABLE_NAME],
                               text=True, capture_output=True, check=False)
            if remaining.returncode != 1 or "No such file or directory" not in (remaining.stderr or ""):
                raise PolicyError("S5M nftables table still exists or its removal cannot be verified")
    return {"scope": HOST_EVIDENCE_SCOPE, "verified": True,
            "disabled": True, "nftables_table_removed": True}


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--policy", default="/etc/s5m-agent/host-isolation.json")
    parser.add_argument("--validate-policy", action="store_true")
    parser.add_argument("--apply", action="store_true")
    parser.add_argument("--disable", action="store_true", help="disable S5M Host isolation and remove only its owned nftables table")
    parser.add_argument("--write-evidence", action="store_true", help="persist independent Linux Docker Host evidence")
    parser.add_argument("--evidence-file", default=DEFAULT_EVIDENCE_PATH)
    parser.add_argument("--apply-prestart", action="store_true", help="install a port guard before Docker creates the container")
    parser.add_argument("--bindings-file", help="root-owned JSON host publication bindings for --apply-prestart")
    parser.add_argument("--container", default=os.environ.get("S5M_AGENT_CONTAINER", "s5m-agent"))
    args = parser.parse_args()
    if not sys.platform.startswith("linux"):
        print("SKIP: Linux Docker Host controller is not supported on this platform")
        return 0
    try:
        if args.disable:
            result = disable_host_isolation()
            print(json.dumps(result, sort_keys=True))
            return 0
        policy = load_policy(args.policy)
        if args.validate_policy:
            print(json.dumps(policy, sort_keys=True))
            return 0
        if args.apply_prestart:
            if not args.bindings_file:
                raise PolicyError("--apply-prestart requires --bindings-file")
            bindings = load_prestart_bindings(args.bindings_file)
            script, digest = render_prestart_nftables(policy, bindings)
            apply_nftables(script)
            print(json.dumps({"scope": "linux-docker-host", "stage": "prestart",
                              "protected_bindings": len(bindings), "rules_sha256": digest,
                              "verified": True}, sort_keys=True))
            return 0
        if args.apply:
            mappings = discover_container(args.container)
            script, digest = render_nftables(policy, mappings)
            apply_nftables(script)
            persist_published_bindings(mappings)
            enable_host_isolation_units()
            record_reconcile(args.container)
            result = {"scope": HOST_EVIDENCE_SCOPE, "container": args.container,
                      "published_mappings": len(mappings), "rules_sha256": digest,
                      "verified": True}
            if args.write_evidence:
                evidence = build_host_evidence(args.container, policy, policy_path=args.policy)
                path = persist_host_evidence(evidence, args.evidence_file)
                result["host_evidence_path"] = path
                result["host_evidence_verified"] = evidence["health"]["verified"]
                if not evidence["health"]["verified"]:
                    raise PolicyError("Host evidence is incomplete: " + ", ".join(evidence["health"]["failure_reasons"]))
            print(json.dumps(result, sort_keys=True))
            return 0
        if args.write_evidence:
            evidence = build_host_evidence(args.container, policy)
            path = persist_host_evidence(evidence, args.evidence_file)
            print(json.dumps({"scope": HOST_EVIDENCE_SCOPE, "host_evidence_path": path,
                              "verified": evidence["health"]["verified"]}, sort_keys=True))
            if not evidence["health"]["verified"]:
                raise PolicyError("Host evidence is incomplete: " + ", ".join(evidence["health"]["failure_reasons"]))
            return 0
    except (PolicyError, OSError) as exc:
        print(f"host-isolation: unsafe or unavailable policy: {exc}", file=sys.stderr)
        return 1
    print("host-isolation: use --apply to reconcile the inspected Linux Docker container", file=sys.stderr)
    return 2


if __name__ == "__main__":
    raise SystemExit(main())
