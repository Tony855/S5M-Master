#!/usr/bin/env python3
"""Run isolated Mihomo DNS DIRECT-vs-PROXY A/B measurements.

The live /data/config.yaml and the production Mihomo process are never changed.
The test instance runs with TUN disabled, loopback-only listeners, a private
temporary work directory, and is terminated/cleaned up on exit.
"""
from __future__ import annotations

import argparse
import copy
import json
import math
import os
import random
import re
import secrets
import shutil
import socket
import statistics
import subprocess
import sys
import tempfile
import time
import urllib.error
import urllib.parse
import urllib.request
from pathlib import Path

try:
    import yaml
except ImportError:
    print("Missing PyYAML. On Alpine run: apk add --no-cache python3 py3-yaml", file=sys.stderr)
    raise SystemExit(2)


def free_port(kind: str = "tcp", excluded=()) -> int:
    for _ in range(50):
        socktype = socket.SOCK_DGRAM if kind == "udp" else socket.SOCK_STREAM
        with socket.socket(socket.AF_INET, socktype) as sock:
            sock.bind(("127.0.0.1", 0))
            port = int(sock.getsockname()[1])
        if port in excluded:
            continue
        if kind == "udp":
            # Mihomo's DNS listener uses both UDP and TCP on the same port.
            try:
                with socket.socket(socket.AF_INET, socket.SOCK_STREAM) as tcp:
                    tcp.bind(("127.0.0.1", port))
            except OSError:
                continue
        return port
    raise RuntimeError("Could not allocate distinct loopback test ports.")


def api_call(base: str, secret: str, path: str, method: str = "GET", payload=None):
    data = None if payload is None else json.dumps(payload).encode()
    headers = {"Content-Type": "application/json"}
    if secret:
        headers["Authorization"] = "Bearer " + secret
    req = urllib.request.Request(base.rstrip("/") + path, data=data, headers=headers, method=method)
    with urllib.request.urlopen(req, timeout=3) as response:
        raw = response.read()
    return json.loads(raw.decode()) if raw else {}


def local_controller(config: dict) -> tuple[str, str]:
    value = str(config.get("external-controller") or "").strip()
    if not value:
        raise RuntimeError("Active Mihomo has no external-controller; pass --selected-proxy to avoid API discovery.")
    url = value if "://" in value else "http://" + value
    parsed = urllib.parse.urlsplit(url)
    if parsed.scheme != "http" or parsed.hostname not in {"127.0.0.1", "localhost", "::1"} or not parsed.port:
        raise RuntimeError("Active external-controller must be a local HTTP listener for safe selected-node discovery.")
    return f"http://{parsed.netloc}", str(config.get("secret") or "")


def selected_proxy_from_active(config: dict) -> str:
    base, secret = local_controller(config)
    group_names = {
        str(group.get("name")) for group in (config.get("proxy-groups") or [])
        if isinstance(group, dict) and group.get("name")
    }
    current = "PROXY"
    visited = set()
    while current in group_names:
        if current in visited:
            raise RuntimeError(f"Proxy-group selection cycle detected at {current!r}.")
        visited.add(current)
        info = api_call(base, secret, "/proxies/" + urllib.parse.quote(current, safe=""))
        current = str(info.get("now") or "").strip()
        if not current:
            raise RuntimeError(f"Could not resolve the active selection for proxy group {next(iter(visited))!r}.")
    if not current or current.upper() in {"DIRECT", "REJECT"}:
        raise RuntimeError("Could not identify an active leaf outbound node in the PROXY group; pass --selected-proxy explicitly.")
    return current


def set_temp_selection(base: str, secret: str, selected: str):
    info = api_call(base, secret, "/proxies/PROXY")
    members = info.get("all") or []
    if selected not in members:
        raise RuntimeError(
            f"Selected node {selected!r} is not available in the isolated PROXY group. "
            f"Available members: {members[:12]!r}"
        )
    api_call(base, secret, "/proxies/PROXY", "PUT", {"name": selected})
    check = api_call(base, secret, "/proxies/PROXY")
    if check.get("now") != selected:
        raise RuntimeError(f"Isolated PROXY group selected {check.get('now')!r}, expected {selected!r}")


def make_test_config(original: dict, config_dir: Path, mode: str, resolver: str,
                     selected: str, dns_port: int, mixed_port: int,
                     controller_port: int, controller_secret: str) -> dict:
    cfg = copy.deepcopy(original)
    groups = cfg.get("proxy-groups") or []
    group = next((item for item in groups if item.get("name") == "PROXY"), None)
    if not isinstance(group, dict):
        raise RuntimeError("A proxy group named PROXY is required for a controlled #PROXY comparison.")
    # Flatten nested selectors to the exact leaf selected by the live instance.
    # This keeps the same outbound node in both isolated test processes.
    cfg["proxy-groups"] = [{"name": "PROXY", "type": "select", "proxies": [selected]}]

    providers = cfg.get("proxy-providers") or {}
    if not isinstance(providers, dict):
        raise RuntimeError("proxy-providers must be a mapping.")
    for provider_name, provider in providers.items():
        if not isinstance(provider, dict):
            raise RuntimeError(f"proxy-provider {provider_name!r} is not a mapping.")
        path = str(provider.get("path") or "").strip()
        if path:
            resolved = Path(path)
            if not resolved.is_absolute():
                resolved = (config_dir / resolved).resolve()
            if not resolved.is_file():
                raise RuntimeError(f"Cached proxy-provider file is missing: {resolved}")
            provider["path"] = str(resolved)
        health = provider.get("health-check")
        if isinstance(health, dict):
            health["enable"] = False

    # All proxy-provider cache paths are now absolute. Use a private Mihomo home.
    cfg["allow-lan"] = False
    cfg["bind-address"] = "127.0.0.1"
    cfg["mode"] = "rule"
    cfg["log-level"] = "error"
    cfg["mixed-port"] = mixed_port
    for key in ("port", "socks-port", "redir-port", "tproxy-port", "listeners"):
        cfg.pop(key, None)
    cfg["external-controller"] = f"127.0.0.1:{controller_port}"
    cfg["secret"] = controller_secret

    tun = cfg.get("tun")
    if isinstance(tun, dict):
        tun["enable"] = False
        tun.pop("dns-hijack", None)
    else:
        cfg["tun"] = {"enable": False}

    dns = cfg.get("dns")
    if not isinstance(dns, dict):
        raise RuntimeError("The current Mihomo config has no dns mapping.")
    dns["enable"] = True
    dns["listen"] = f"127.0.0.1:{dns_port}"
    dns["enhanced-mode"] = "redir-host"
    dns["nameserver"] = [f"{resolver}#{mode}"]
    dns["respect-rules"] = False
    for key in ("nameserver-policy", "fallback", "fallback-filter",
                "direct-nameserver", "direct-nameserver-follow-policy"):
        dns.pop(key, None)

    # Test traffic is explicitly routed to the same currently selected proxy node.
    # DNS upstream routing is independently forced by #DIRECT or #PROXY above.
    cfg["rules"] = ["MATCH,PROXY"]
    cfg.pop("rule-providers", None)
    profile = cfg.get("profile")
    if not isinstance(profile, dict):
        profile = {}
        cfg["profile"] = profile
    profile["store-selected"] = False
    profile["store-fake-ip"] = False

    # No geo/rule data is needed by the single MATCH rule in this isolated test.
    for key in ("geox-url", "geo-auto-update", "geo-update-interval",
                "geodata-mode", "geodata-loader"):
        cfg.pop(key, None)
    return cfg


def process_cpu_ticks(pid: int) -> int:
    raw = Path(f"/proc/{pid}/stat").read_text()
    tail = raw[raw.rfind(")") + 2:].split()
    # tail starts at field 3 (state); utime/stime are fields 14 and 15.
    return int(tail[11]) + int(tail[12])


def percentile(values: list[float], pct: float):
    if not values:
        return None
    ordered = sorted(values)
    index = max(0, min(len(ordered) - 1, math.ceil(pct * len(ordered)) - 1))
    return round(ordered[index], 2)


def dig_sample(domain: str, dns_port: int) -> tuple[float | None, str]:
    cmd = ["dig", "+time=4", "+tries=1", "+noall", "+comments", "+stats",
           "@127.0.0.1", "-p", str(dns_port), domain, "A"]
    try:
        result = subprocess.run(cmd, capture_output=True, text=True, timeout=6)
    except subprocess.TimeoutExpired:
        return None, "timeout"
    output = result.stdout + result.stderr
    status = re.search(r"status:\s*([A-Z]+)", output)
    query_time = re.search(r"Query time:\s*(\d+)\s*msec", output)
    if result.returncode != 0 or not status or status.group(1) not in {"NOERROR", "NXDOMAIN"}:
        return None, (status.group(1) if status else "no-response")
    if not query_time:
        return None, "missing-query-time"
    return float(query_time.group(1)), status.group(1)


def curl_sample(url: str, mixed_port: int, index: int) -> tuple[float | None, str]:
    target = url + ("&" if "?" in url else "?") + f"s5m_ab={index}_{secrets.token_hex(3)}"
    cmd = ["curl", "--silent", "--show-error", "--output", "/dev/null",
           "--write-out", "%{time_total}", "--proxy", f"http://127.0.0.1:{mixed_port}",
           "--noproxy", "", "--connect-timeout", "8", "--max-time", "20", target]
    env = os.environ.copy()
    for key in ("HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "http_proxy", "https_proxy", "all_proxy"):
        env.pop(key, None)
    try:
        result = subprocess.run(cmd, capture_output=True, text=True, timeout=23, env=env)
    except subprocess.TimeoutExpired:
        return None, "timeout"
    if result.returncode != 0:
        return None, (result.stderr.strip() or f"curl-exit-{result.returncode}")[:180]
    try:
        return float(result.stdout.strip()) * 1000.0, "ok"
    except ValueError:
        return None, "invalid-curl-timing"


def run_mode(mode: str, original: dict, config_dir: Path, selected: str,
             resolver: str, args, temp_root: Path) -> dict:
    work = Path(tempfile.mkdtemp(prefix=f"{mode.lower()}-", dir=temp_root))
    dns_port = free_port("udp")
    mixed_port = free_port("tcp", {dns_port})
    api_port = free_port("tcp", {dns_port, mixed_port})
    api_secret = secrets.token_urlsafe(24)
    config = make_test_config(original, config_dir, mode, resolver, selected,
                              dns_port, mixed_port, api_port, api_secret)
    config_path = work / "config.yaml"
    config_path.write_text(yaml.safe_dump(config, sort_keys=False), encoding="utf-8")
    os.chmod(config_path, 0o600)

    check = subprocess.run([args.mihomo, "-d", str(work), "-t", "-f", str(config_path)],
                           capture_output=True, text=True, timeout=20)
    if check.returncode:
        raise RuntimeError(f"{mode} temporary Mihomo config validation failed: {(check.stdout + check.stderr)[-2500:]}")

    log_path = work / "mihomo.log"
    log_handle = log_path.open("w", encoding="utf-8")
    proc = subprocess.Popen([args.mihomo, "-d", str(work), "-f", str(config_path)],
                            stdout=log_handle, stderr=subprocess.STDOUT, text=True)
    try:
        api_base = f"http://127.0.0.1:{api_port}"
        deadline = time.monotonic() + 15
        last_error = None
        while time.monotonic() < deadline:
            if proc.poll() is not None:
                raise RuntimeError(f"{mode} Mihomo exited early: {log_path.read_text(errors='replace')[-2500:]}")
            try:
                api_call(api_base, api_secret, "/version")
                break
            except Exception as exc:
                last_error = exc
                time.sleep(0.2)
        else:
            raise RuntimeError(f"{mode} Mihomo API did not become ready: {last_error}; logs={log_path.read_text(errors='replace')[-2000:]}")
        set_temp_selection(api_base, api_secret, selected)

        cpu_start = process_cpu_ticks(proc.pid)
        wall_start = time.monotonic()
        dns_times, dns_errors = [], {}
        for i in range(args.samples):
            domain = f"s5m-{mode.lower()}-{i}-{secrets.token_hex(4)}.example.com"
            elapsed, status = dig_sample(domain, dns_port)
            if elapsed is None:
                dns_errors[status] = dns_errors.get(status, 0) + 1
            else:
                dns_times.append(elapsed)

        request_times, request_errors = [], {}
        for i in range(args.http_samples):
            elapsed, status = curl_sample(args.url, mixed_port, i)
            if elapsed is None:
                request_errors[status] = request_errors.get(status, 0) + 1
            else:
                request_times.append(elapsed)

        wall_elapsed = max(time.monotonic() - wall_start, 0.001)
        cpu_end = process_cpu_ticks(proc.pid)
        ticks_per_second = os.sysconf("SC_CLK_TCK")
        cpu_seconds = max(0, cpu_end - cpu_start) / ticks_per_second
        return {
            "mode": mode,
            "resolver": resolver,
            "proxy_node": selected,
            "dns": {
                "success": len(dns_times), "failed": sum(dns_errors.values()),
                "errors": dns_errors, "p50_ms": percentile(dns_times, 0.50),
                "p95_ms": percentile(dns_times, 0.95),
                "mean_ms": round(statistics.mean(dns_times), 2) if dns_times else None,
            },
            "https": {
                "success": len(request_times), "failed": sum(request_errors.values()),
                "errors": request_errors, "p50_ms": percentile(request_times, 0.50),
                "p95_ms": percentile(request_times, 0.95),
            },
            "mihomo_cpu": {
                "cpu_seconds": round(cpu_seconds, 3),
                "wall_seconds": round(wall_elapsed, 3),
                "one_core_percent": round(cpu_seconds / wall_elapsed * 100.0, 2),
            },
        }
    finally:
        if proc.poll() is None:
            proc.terminate()
            try:
                proc.wait(timeout=5)
            except subprocess.TimeoutExpired:
                proc.kill()
                proc.wait(timeout=3)
        log_handle.close()
        shutil.rmtree(work, ignore_errors=True)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--config", default="/data/config.yaml")
    parser.add_argument("--mihomo", default="/usr/local/bin/mihomo")
    parser.add_argument("--resolver", default="223.5.5.5")
    parser.add_argument("--selected-proxy", default="")
    parser.add_argument("--samples", type=int, default=30)
    parser.add_argument("--http-samples", type=int, default=10)
    parser.add_argument("--url", default="https://www.cloudflare.com/cdn-cgi/trace")
    parser.add_argument("--output", default="")
    args = parser.parse_args()

    if not (1 <= args.samples <= 200 and 1 <= args.http_samples <= 50):
        parser.error("--samples must be 1..200 and --http-samples must be 1..50")
    for command in ("dig", "curl"):
        if shutil.which(command) is None:
            raise RuntimeError(f"Required command is missing: {command}")
    if not os.path.isfile(args.mihomo) or not os.access(args.mihomo, os.X_OK):
        raise RuntimeError(f"Mihomo binary is not executable: {args.mihomo}")

    config_path = Path(args.config)
    if not config_path.is_file() or config_path.is_symlink():
        raise RuntimeError(f"Config must be an existing regular non-symlink file: {config_path}")
    original = yaml.safe_load(config_path.read_text(encoding="utf-8"))
    if not isinstance(original, dict):
        raise RuntimeError("Current Mihomo config root must be a YAML mapping.")

    groups = original.get("proxy-groups") or []
    proxy_group = next((g for g in groups if isinstance(g, dict) and g.get("name") == "PROXY"), None)
    if not isinstance(proxy_group, dict):
        raise RuntimeError("Current config must contain a proxy group named PROXY.")
    selected = args.selected_proxy.strip() or selected_proxy_from_active(original)
    group_names = {
        str(group.get("name")) for group in groups
        if isinstance(group, dict) and group.get("name")
    }
    if selected in group_names or selected.upper() in {"DIRECT", "REJECT"}:
        raise RuntimeError("--selected-proxy must name a leaf proxy node, not a proxy group or DIRECT/REJECT.")

    temp_root = Path(tempfile.mkdtemp(prefix="s5m-dns-ab-"))
    try:
        order = ["DIRECT", "PROXY"]
        random.SystemRandom().shuffle(order)
        results = []
        for mode in order:
            results.append(run_mode(mode, original, config_path.resolve().parent,
                                    selected, args.resolver, args, temp_root))
        report = {
            "test": "isolated-mihomo-dns-direct-vs-proxy",
            "live_config_modified": False,
            "production_mihomo_restarted": False,
            "tun_enabled_in_test_instances": False,
            "resolver": args.resolver,
            "proxy_node": selected,
            "order": order,
            "results": results,
        }
        rendered = json.dumps(report, ensure_ascii=False, indent=2)
        print(rendered)
        if args.output:
            output = Path(args.output)
            output.write_text(rendered + "\n", encoding="utf-8")
            os.chmod(output, 0o600)
    finally:
        shutil.rmtree(temp_root, ignore_errors=True)


if __name__ == "__main__":
    try:
        main()
    except Exception as exc:
        print(f"DNS A/B test aborted safely: {exc}", file=sys.stderr)
        raise SystemExit(1)
