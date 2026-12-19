#!/usr/bin/env python3
"""Guard the manually dispatched S5M-Server OCI image build/publish contract."""

from pathlib import Path

workflow = Path(".github/workflows/s5m-server-image.yml").read_text(encoding="utf-8")
compose = Path("server/docker-compose.yml").read_text(encoding="utf-8")
deploy = Path("server/DOCKER_DEPLOY.md").read_text(encoding="utf-8")

required = (
    "workflow_dispatch:",
    '      version:',
    '      publish:',
    "default: false",
    'type: boolean',
    '[[ "$GITHUB_REPOSITORY" == "Tony855/S5M-Master" ]]',
    'VERSION" =~ ^[0-9]+\\.[0-9]+\\.[0-9]+$',
    "context: ./server",
    "file: ./server/Dockerfile",
    "ghcr.io/tony855/s5m-server:",
    "platforms: ${{ matrix.platform }}",
    "linux/amd64",
    "linux/arm64",
    "push: ${{ inputs.publish }}",
    "if: ${{ inputs.publish }}",
    "packages: write",
    "org.opencontainers.image.source=https://github.com/Tony855/S5M-Master",
)
for item in required:
    assert item in workflow, f"image workflow missing contract: {item}"

assert "push:\\n" not in workflow, "image publishing must not run on push"
assert "pull_request:" not in workflow, "image publishing must not run on pull requests"
assert "S5M-Agent" not in workflow, "Server image workflow must not build Agent images"
assert "s5m-agent" not in workflow.lower(), "Server image workflow must not publish Agent image names"
assert "ghcr.io/tony855/s5m-server" in compose
assert "S5M_SERVER_IMAGE" in compose
assert "ghcr.io/tony855/s5m-server" in deploy
assert "server/Dockerfile" in deploy

print("Manual S5M-Server image build/publish contract passed.")
