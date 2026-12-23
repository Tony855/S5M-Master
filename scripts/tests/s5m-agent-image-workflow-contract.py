#!/usr/bin/env python3
"""Contract for the independent, manually triggered S5M-Agent image workflow."""
from pathlib import Path

workflow = Path(".github/workflows/s5m-agent-image.yml").read_text(encoding="utf-8")
standard = Path("agent/Dockerfile").read_text(encoding="utf-8")
routeros = Path("agent/Dockerfile.routeros").read_text(encoding="utf-8")

assert "workflow_dispatch:" in workflow
assert "version:" in workflow and "type: string" in workflow
assert "X.Y.Z or vX.Y.Z" in workflow
assert "publish:" in workflow and "default: false" in workflow
assert "matrix:" in workflow
assert "agent/Dockerfile" in workflow
assert "agent/Dockerfile.routeros" in workflow
assert "linux/amd64,linux/arm64" in workflow
assert "push: ${{ inputs.publish }}" in workflow
assert 'PUBLISH: ${{ inputs.publish }}' in workflow
assert '$GITHUB_REF" != "refs/heads/main"' in workflow
assert "allowed only from refs/heads/main" in workflow
assert 'VERSION="${VERSION#v}"' in workflow
assert '"$VERSION" =~ ^(0|[1-9][0-9]*)\\.(0|[1-9][0-9]*)\\.(0|[1-9][0-9]*)assert 'echo "version=$VERSION" >> "$GITHUB_OUTPUT"' in workflow
assert "steps.validate.outputs.version" in workflow
assert "ghcr.io/tony855/${{ matrix.image }}:${{ steps.validate.outputs.version }}" in workflow
assert "actions/checkout@" in workflow and "docker/build-push-action@" in workflow
assert "S5M-Agent-SmartDNS" not in workflow
assert "smartdns" not in workflow.lower()
assert 'org.opencontainers.image.source="https://github.com/Tony855/S5M-Master"' in standard
assert 'org.opencontainers.image.source="https://github.com/Tony855/S5M-Master"' in routeros
assert "server/Dockerfile" not in workflow
assert "ghcr.io/tony855/s5m-server" not in workflow
print("Independent S5M-Agent image workflow contract verified.")
 in workflow
assert 'echo "version=$VERSION" >> "$GITHUB_OUTPUT"' in workflow
assert "steps.validate.outputs.version" in workflow
assert "ghcr.io/tony855/${{ matrix.image }}:${{ steps.validate.outputs.version }}" in workflow
assert "actions/checkout@" in workflow and "docker/build-push-action@" in workflow
assert "S5M-Agent-SmartDNS" not in workflow
assert "smartdns" not in workflow.lower()
assert 'org.opencontainers.image.source="https://github.com/Tony855/S5M-Master"' in standard
assert 'org.opencontainers.image.source="https://github.com/Tony855/S5M-Master"' in routeros
assert "server/Dockerfile" not in workflow
assert "ghcr.io/tony855/s5m-server" not in workflow
print("Independent S5M-Agent image workflow contract verified.")
