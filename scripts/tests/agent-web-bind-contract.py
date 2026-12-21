#!/usr/bin/env python3
"""Regression contract for Agent Web/API host bind and saved Docker port mappings."""
from pathlib import Path

one_shot = Path("scripts/deploy-agent.sh").read_text(encoding="utf-8")
manager = Path("scripts/deploy-s5m-agent.sh").read_text(encoding="utf-8")
compose = Path("agent/docker-compose.yml").read_text(encoding="utf-8")

# New one-shot installations default to loopback. Explicit root-owned settings
# remain authoritative and must not be silently widened by normalization.
default_config = one_shot.index('WEB_BIND_IP="127.0.0.1"')
source_config = one_shot.index('source "$CONFIG_FILE"')
normalize_bind = one_shot.index('WEB_PORT="${WEB_PORT:-80}"')
web_publish = one_shot.index('"$WEB_BIND_ADDR:$WEB_PORT:80/tcp"')
assert default_config < source_config < normalize_bind < web_publish
assert 'WEB_BIND_IP="0.0.0.0"' not in one_shot[normalize_bind:web_publish]
assert 'WEB_BIND_ADDR="$WEB_BIND_IP"' in one_shot
assert 'WEB_BIND_IP="${WEB_BIND_IP:-127.0.0.1}"' in one_shot

# Interactive manager: first install is loopback-only. Existing saved port
# bindings remain byte-for-byte authoritative during upgrades.
default_ports = manager.index('"127.0.0.1:80:80/tcp"')
source_ports = manager.index('source "${CONFIG_FILE}"')
preserve_comment = manager.index("Preserve existing saved port bindings exactly.")
legacy_image_migration = manager.index("# Migrate historical Agent image package names")
assert default_ports < source_ports < preserve_comment < legacy_image_migration
assert '"0.0.0.0:80:80/tcp"' not in manager[:source_ports]
assert 'local -a effective_port_map=("${PORT_MAP[@]}")' in manager
assert '"${effective_port_map[@]}"' in manager

# Compose defaults to loopback and still permits an explicit operator override.
assert '${WEB_BIND_IP:-127.0.0.1}' in compose
assert '${WEB_BIND_IP:-0.0.0.0}' not in compose

print("Agent Web bind defaults and saved Docker port-mapping regression contract verified.")
