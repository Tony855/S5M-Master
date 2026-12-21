#!/usr/bin/env python3
"""Regression contract for Agent Web/API host bind and saved Docker port mappings."""
from pathlib import Path

one_shot = Path("scripts/deploy-agent.sh").read_text(encoding="utf-8")
manager = Path("scripts/deploy-s5m-agent.sh").read_text(encoding="utf-8")

# One-shot installer: generated default remains reachable for first registration,
# but the sourced root-owned configuration must remain authoritative afterwards.
default_config = one_shot.index('WEB_BIND_IP="0.0.0.0"')
source_config = one_shot.index('source "$CONFIG_FILE"')
normalize_bind = one_shot.index('WEB_PORT="${WEB_PORT:-80}"')
web_publish = one_shot.index('"$WEB_BIND_ADDR:$WEB_PORT:80/tcp"')
assert default_config < source_config < normalize_bind < web_publish
assert 'WEB_BIND_IP="0.0.0.0"' not in one_shot[normalize_bind:web_publish]
assert 'WEB_BIND_ADDR="$WEB_BIND_IP"' in one_shot

# Interactive manager: default install is still reachable, but an existing
# root-owned PORT_MAP is loaded and retained byte-for-byte on upgrade.
default_ports = manager.index('"0.0.0.0:80:80/tcp"')
source_ports = manager.index('source "${CONFIG_FILE}"')
preserve_comment = manager.index("Preserve existing saved port bindings exactly.")
legacy_image_migration = manager.index("# Migrate historical Agent image package names")
assert default_ports < source_ports < preserve_comment < legacy_image_migration
assert "LEGACY_PORTS_MIGRATED" not in manager
assert 'PORT_MAP[$port_index]="0.0.0.0:80:80/tcp"' not in manager
assert 'local -a effective_port_map=("${PORT_MAP[@]}")' in manager
assert '"${effective_port_map[@]}"' in manager

print("Agent Web bind configuration and saved port-mapping regression contract verified.")
