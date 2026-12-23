#!/usr/bin/env python3
"""Regression contract for Agent Web all-interface binding and loopback-only Mihomo API."""
from pathlib import Path

one_shot = Path("scripts/deploy-agent.sh").read_text(encoding="utf-8")
manager = Path("scripts/deploy-s5m-agent.sh").read_text(encoding="utf-8")
compose = Path("agent/docker-compose.yml").read_text(encoding="utf-8")
runtime = Path("scripts/lib/s5m-agent-host-isolation-runtime.sh").read_text(encoding="utf-8")

# One-shot install and upgrade default/migrate Agent Web to all IPv4 interfaces.
assert 'WEB_BIND_IP="0.0.0.0"' in one_shot
assert 'WEB_BIND_IP="${WEB_BIND_IP:-0.0.0.0}"' in one_shot
assert 'if [[ "$WEB_BIND_IP" == "127.0.0.1" ]]' in one_shot
assert 'args+=(-p "$WEB_BIND_ADDR:$WEB_PORT:80/tcp")' in one_shot
assert 's5m_host_isolation_prepare ' in one_shot
assert 's5m_host_isolation_reconcile ' in one_shot

# Interactive manager defaults to public IPv4 and migrates only the former
# default mapping in existing saved configs; Mihomo's 7890 mappings stay loopback.
assert '"0.0.0.0:80:80/tcp"' in manager
assert '"127.0.0.1:7890:7890/tcp"' in manager
assert '"127.0.0.1:7890:7890/udp"' in manager
assert '"127.0.0.1:80:80/tcp"' in manager
assert 'PORT_MAP[$((port_i + 1))]="0.0.0.0:80:80/tcp"' in manager
assert 'WEB_BIND_MIGRATED="true"' in manager
assert 'LEGACY_IMAGE_MIGRATED' in manager and 'WEB_BIND_MIGRATED' in manager
assert 's5m_host_isolation_prepare ' in manager
assert 's5m_host_isolation_reconcile ' in manager

# Accumulated Docker health logs concatenate retries; use a stable substring marker.
assert manager.count('Registration pending: Agent is not bound') >= 2
assert 'health_last_line' not in manager

# Compose explicitly defaults to all IPv4 interfaces; it has no managed Host guard.
assert '${WEB_BIND_IP:-0.0.0.0}' in compose
assert '127.0.0.1' not in compose

# Do not weaken the separate Host publication guard.
assert 's5m_host_isolation_prepare()' in runtime
assert 's5m_host_isolation_reconcile()' in runtime

print("Agent Web 0.0.0.0 bind, legacy mapping migration and Mihomo loopback isolation verified.")
