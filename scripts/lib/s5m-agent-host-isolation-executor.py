#!/usr/bin/env python3
"""Narrow root-side Unix-socket executor for Linux Docker Agent Host Isolation."""
from __future__ import annotations
import argparse
import hashlib
import ipaddress
import json
import os
import re
import socket
import stat
import struct
import subprocess
import sys
import tempfile
from pathlib import Path
from typing import Any

SOCKET_DIR = Path("/run/s5m-agent-host-isolation/control")
SOCKET_PATH = SOCKET_DIR / "control.sock"
POLICY_PATH = Path("/etc/s5m-agent/host-isolation.json")
STATE_PATH = Path("/var/lib/s5m-agent-host-isolation/applied-policy.json")
CONTROLLER = Path("/usr/lib/s5m-agent/linux-docker-host-isolation.py")
CONTAINER_PATTERN = re.compile(r"^[A-Za-z0-9][A-Za-z0-9_.-]{0,127}$")
MAX_REQUEST = 64 * 1024
SHA256_RE = re.compile(r"^[0-9a-f]{64}$")


class ExecutorError(ValueError):
    pass


def _pairs_no_duplicates(pairs):
    result = {}
    for key, value in pairs:
        if key in result:
            raise ExecutorError("duplicate JSON object member")
        result[key] = value
    return result


def _canonical_policy(raw: Any) -> tuple[dict, str]:
    if not isinstance(raw, dict) or set(raw) != {"version", "trusted_sources"} or isinstance(raw.get("version"), bool) or not isinstance(raw.get("version"), int) or raw.get("version") != 1:
        raise ExecutorError("invalid policy envelope")
    sources = raw.get("trusted_sources")
    if not isinstance(sources, dict) or set(sources) != {"ipv4", "ipv6"}:
        raise ExecutorError("invalid trusted_sources envelope")
    normalized = {}
    for family, version in (("ipv4", 4), ("ipv6", 6)):
        values = sources[family]
        if not isinstance(values, list) or len(values) > 256:
            raise ExecutorError("invalid trusted source list")
        entries = []
        seen = set()
        for value in values:
            if not isinstance(value, str) or not value or value.strip() != value or len(value) > 128:
                raise ExecutorError("invalid trusted source entry")
            try:
                network = ipaddress.ip_network(value, strict=True)
            except ValueError as exc:
                raise ExecutorError("invalid trusted source CIDR") from exc
            if network.version != version or network.prefixlen == 0:
                raise ExecutorError("address family mismatch or forbidden default route")
            if network.version == 6 and network.network_address.ipv4_mapped is not None:
                raise ExecutorError("IPv4-mapped IPv6 is not supported")
            canonical = str(network)
            if canonical in seen:
                raise ExecutorError("duplicate trusted source")
            seen.add(canonical)
            entries.append(canonical)
        normalized[family] = sorted(entries)
    policy = {"version": 1, "trusted_sources": normalized}
    # Match Go encoding/json struct field order, not lexicographic key order.
    canonical_bytes = json.dumps(policy, separators=(",", ":"), ensure_ascii=False).encode()
    return policy, hashlib.sha256(canonical_bytes).hexdigest()


def _read_json(path: Path, require_root: bool = True) -> dict | None:
    try:
        info = path.lstat()
    except FileNotFoundError:
        return None
    if stat.S_ISLNK(info.st_mode) or not stat.S_ISREG(info.st_mode) or (require_root and info.st_uid != 0):
        raise ExecutorError("state or policy path is not a root-owned regular file")
    if stat.S_IMODE(info.st_mode) & 0o022:
        raise ExecutorError("state or policy file is group/world writable")
    try:
        value = json.loads(path.read_text(encoding="utf-8"), object_pairs_hook=_pairs_no_duplicates)
    except (OSError, UnicodeError, json.JSONDecodeError) as exc:
        raise ExecutorError("cannot read valid state JSON") from exc
    if not isinstance(value, dict):
        raise ExecutorError("state JSON must be an object")
    return value


def _atomic_write(path: Path, value: dict, require_root: bool = True) -> None:
    parent = path.parent
    info = parent.lstat()
    if stat.S_ISLNK(info.st_mode) or not stat.S_ISDIR(info.st_mode) or (require_root and info.st_uid != 0):
        raise ExecutorError("destination directory must be a root-owned real directory")
    if stat.S_IMODE(info.st_mode) & 0o022:
        raise ExecutorError("destination directory must not be group/world writable")
    if path.is_symlink():
        raise ExecutorError("refusing symlink destination")
    fd, temporary = tempfile.mkstemp(prefix=".host-policy.", dir=str(parent))
    try:
        with os.fdopen(fd, "w", encoding="utf-8") as stream:
            json.dump(value, stream, separators=(",", ":"), ensure_ascii=False)
            stream.write("\n")
            stream.flush()
            os.fsync(stream.fileno())
        os.chmod(temporary, 0o600)
        if require_root:
            os.chown(temporary, 0, 0)
        os.replace(temporary, path)
        directory_fd = os.open(parent, os.O_RDONLY | getattr(os, "O_DIRECTORY", 0))
        try:
            os.fsync(directory_fd)
        finally:
            os.close(directory_fd)
    except Exception:
        try:
            os.unlink(temporary)
        except OSError:
            pass
        raise


def apply_request(request: Any, runner=subprocess.run, policy_path: Path = POLICY_PATH,
                  state_path: Path = STATE_PATH, controller: Path = CONTROLLER,
                  require_root: bool = True) -> dict:
    if not isinstance(request, dict) or set(request) != {
        "version", "operation", "generation", "sha256", "enabled", "policy"
    }:
        raise ExecutorError("invalid request fields")
    if isinstance(request["version"], bool) or not isinstance(request["version"], int) or request["version"] != 1 or request["operation"] != "apply_policy":
        raise ExecutorError("unsupported executor protocol or operation")
    if not isinstance(request["enabled"], bool):
        raise ExecutorError("enabled must be a boolean")
    generation = request["generation"]
    if isinstance(generation, bool) or not isinstance(generation, int) or not 1 <= generation <= 2**63 - 1:
        raise ExecutorError("invalid policy generation")
    policy, digest = _canonical_policy(request["policy"])
    supplied = request["sha256"]
    if not isinstance(supplied, str) or not SHA256_RE.fullmatch(supplied) or supplied != digest:
        raise ExecutorError("policy SHA-256 mismatch")

    previous = _read_json(state_path, require_root=require_root)
    previous_generation = 0
    previous_digest = ""
    if previous is not None:
        if set(previous) != {"version", "generation", "sha256"} or previous.get("version") != 1:
            raise ExecutorError("applied-generation journal is invalid")
        previous_generation = previous.get("generation")
        previous_digest = previous.get("sha256")
        if isinstance(previous_generation, bool) or not isinstance(previous_generation, int) or previous_generation < 0:
            raise ExecutorError("applied-generation journal has invalid generation")
        if not isinstance(previous_digest, str) or (previous_generation > 0 and not SHA256_RE.fullmatch(previous_digest)):
            raise ExecutorError("applied-generation journal has invalid digest")
    if generation < previous_generation:
        raise ExecutorError("stale policy generation")
    if generation == previous_generation and previous_digest and previous_digest != digest:
        raise ExecutorError("same generation cannot carry a different policy digest")

    container = os.environ.get("S5M_AGENT_CONTAINER", "s5m-agent")
    if request["enabled"] is False:
        result = runner([sys.executable, str(controller), "--disable", "--container", container],
                        text=True, capture_output=True, check=False, timeout=90)
        if result.returncode != 0:
            raise ExecutorError("host controller failed to disable or verify Host isolation")
        try:
            evidence = json.loads(result.stdout)
        except (TypeError, json.JSONDecodeError) as exc:
            raise ExecutorError("host controller returned invalid disable evidence") from exc
        if not isinstance(evidence, dict) or evidence.get("verified") is not True or evidence.get("disabled") is not True or evidence.get("scope") != "linux-docker-host":
            raise ExecutorError("Host isolation disable evidence is not verified")
        for path in (policy_path, state_path):
            try:
                info = path.lstat()
            except FileNotFoundError:
                continue
            if stat.S_ISLNK(info.st_mode) or not stat.S_ISREG(info.st_mode) or (require_root and info.st_uid != 0):
                raise ExecutorError("refusing to remove unsafe Host isolation state file")
            path.unlink()
        return {"status": "success", "generation": generation, "sha256": digest,
                "verified": True, "scope": "linux-docker-host", "disabled": True}
    if not CONTAINER_PATTERN.fullmatch(container):
        raise ExecutorError("configured Agent container name is invalid")
    _atomic_write(policy_path, policy, require_root=require_root)
    command = [sys.executable, str(controller), "--apply", "--write-evidence",
               "--policy", str(policy_path), "--container", container]
    result = runner(command, text=True, capture_output=True, check=False, timeout=90)
    if result.returncode != 0:
        raise ExecutorError("host controller failed to apply or verify policy")
    try:
        evidence = json.loads(result.stdout)
    except (TypeError, json.JSONDecodeError) as exc:
        raise ExecutorError("host controller returned invalid verification evidence") from exc
    if not isinstance(evidence, dict) or evidence.get("verified") is not True or evidence.get("host_evidence_verified") is not True:
        raise ExecutorError("host firewall state or independent evidence is not verified")
    _atomic_write(state_path, {"version": 1, "generation": generation, "sha256": digest}, require_root=require_root)
    return {"status": "success", "generation": generation, "sha256": digest,
            "verified": True, "scope": "linux-docker-host"}



def inspect_disable_request(request: Any, runner=subprocess.run, controller: Path = CONTROLLER) -> dict:
    """Return a read-only Docker publication snapshot; never persist challenge state."""
    if not isinstance(request, dict) or set(request) != {"version", "operation"}:
        raise ExecutorError("invalid disable inspection request fields")
    if isinstance(request["version"], bool) or not isinstance(request["version"], int) or request["version"] != 1 or request["operation"] != "inspect_disable":
        raise ExecutorError("unsupported disable inspection protocol or operation")
    container = os.environ.get("S5M_AGENT_CONTAINER", "s5m-agent")
    if not CONTAINER_PATTERN.fullmatch(container):
        raise ExecutorError("configured Agent container name is invalid")
    result = runner([sys.executable, str(controller), "--inspect-disable", "--container", container],
                    text=True, capture_output=True, check=False, timeout=30)
    if result.returncode != 0:
        raise ExecutorError("read-only Docker disable inspection failed")
    try:
        inspection = json.loads(result.stdout)
    except (TypeError, json.JSONDecodeError) as exc:
        raise ExecutorError("Docker disable inspection returned invalid JSON") from exc
    if (not isinstance(inspection, dict) or inspection.get("version") != 1 or
            inspection.get("scope") != "linux-docker-host" or
            inspection.get("mutated_host_state") is not False or
            not isinstance(inspection.get("container"), dict) or
            not isinstance(inspection["container"].get("id"), str) or
            not re.fullmatch(r"[0-9a-fA-F]{64}", inspection["container"]["id"]) or
            not SHA256_RE.fullmatch(str(inspection.get("snapshot_sha256", ""))) or
            not isinstance(inspection.get("requires_confirmation"), bool) or
            not isinstance(inspection.get("published_bindings"), list)):
        raise ExecutorError("Docker disable inspection evidence is incomplete")
    return {
        "status": "inspected", "container": inspection["container"],
        "published_bindings": inspection["published_bindings"],
        "snapshot_sha256": inspection["snapshot_sha256"],
        "requires_confirmation": inspection["requires_confirmation"],
        "scope": "linux-docker-host", "mutated_host_state": False,
    }

def dispatch_request(request: Any, runner=subprocess.run, **kwargs) -> dict:
    if isinstance(request, dict) and request.get("operation") == "inspect_disable":
        return inspect_disable_request(request, runner=runner, **{
            key: value for key, value in kwargs.items() if key == "controller"
        })
    return apply_request(request, runner=runner, **{
        key: value for key, value in kwargs.items()
        if key in {"policy_path", "state_path", "controller", "require_root"}
    })
def _handle_client(connection: socket.socket, runner=subprocess.run) -> None:
    credentials = connection.getsockopt(socket.SOL_SOCKET, socket.SO_PEERCRED, struct.calcsize("3i"))
    _pid, uid, _gid = struct.unpack("3i", credentials)
    if uid != 0:
        raise ExecutorError("peer must be container root on a rootful Docker host")
    connection.settimeout(95)
    chunks = []
    total = 0
    while True:
        chunk = connection.recv(min(8192, MAX_REQUEST + 1 - total))
        if not chunk:
            break
        chunks.append(chunk)
        total += len(chunk)
        if total > MAX_REQUEST:
            raise ExecutorError("request exceeds size limit")
    if not chunks:
        raise ExecutorError("empty request")
    request = json.loads(b"".join(chunks), object_pairs_hook=_pairs_no_duplicates)
    response = dispatch_request(request, runner=runner)
    connection.sendall(json.dumps(response, separators=(",", ":")).encode() + b"\n")


def serve(socket_path: Path = SOCKET_PATH) -> int:
    socket_path.parent.parent.mkdir(mode=0o700, parents=True, exist_ok=True)
    parent_root = socket_path.parent.parent.lstat()
    if stat.S_ISLNK(parent_root.st_mode) or not stat.S_ISDIR(parent_root.st_mode) or parent_root.st_uid != 0:
        raise ExecutorError("runtime directory must be root-owned and non-symlink")
    socket_path.parent.mkdir(mode=0o700, exist_ok=True)
    parent = socket_path.parent.lstat()
    if stat.S_ISLNK(parent.st_mode) or not stat.S_ISDIR(parent.st_mode) or parent.st_uid != 0:
        raise ExecutorError("socket directory must be root-owned and non-symlink")
    os.chmod(socket_path.parent, 0o700)
    if socket_path.exists() or socket_path.is_symlink():
        if socket_path.is_symlink() or not socket_path.is_socket():
            raise ExecutorError("refusing unsafe existing socket path")
        socket_path.unlink()
    server = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM)
    try:
        server.bind(str(socket_path))
        os.chmod(socket_path, 0o600)
        os.chown(socket_path, 0, 0)
        server.listen(8)
        while True:
            connection, _ = server.accept()
            with connection:
                try:
                    _handle_client(connection)
                except Exception as exc:
                    safe = str(exc).replace("\n", " ")[:256]
                    try:
                        connection.sendall(json.dumps({"status": "failed", "message": safe}).encode() + b"\n")
                    except OSError:
                        pass
    finally:
        server.close()
        try:
            socket_path.unlink()
        except OSError:
            pass


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--socket", default=str(SOCKET_PATH))
    args = parser.parse_args()
    if os.geteuid() != 0:
        print("host-isolation-executor: must run as root", file=sys.stderr)
        return 1
    try:
        return serve(Path(args.socket))
    except (ExecutorError, OSError) as exc:
        print("host-isolation-executor: " + str(exc), file=sys.stderr)
        return 1


if __name__ == "__main__":
    raise SystemExit(main())
