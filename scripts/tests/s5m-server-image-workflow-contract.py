#!/usr/bin/env python3
"""Guard the S5M-Server OCI image build/publish and supply-chain contract."""

from pathlib import Path

workflow = Path(".github/workflows/s5m-server-image.yml").read_text(encoding="utf-8")
dockerfile = Path("server/Dockerfile").read_text(encoding="utf-8")
compose = Path("server/docker-compose.yml").read_text(encoding="utf-8")
deploy = Path("server/DOCKER_DEPLOY.md").read_text(encoding="utf-8")

required = (
    "workflow_dispatch:",
    "version:",
    "publish:",
    "default: false",
    "type: boolean",
    '[[ "$GITHUB_REPOSITORY" == "Tony855/S5M-Master" ]]',
    '[[ "$GITHUB_REF" == "refs/heads/main" ]]',
    "S5M-Server image publication is allowed only from refs/heads/main.",
    "group: s5m-server-image-release",
    "cancel-in-progress: false",
    "context: ./server",
    "file: ./server/Dockerfile",
    "candidate-${{ github.run_id }}-${{ github.run_attempt }}",
    "platforms: linux/amd64,linux/arm64",
    "push: ${{ inputs.publish }}",
    "Verify candidate manifest and both platform images",
    'unique == ["amd64", "arm64"]',
    'docker pull --platform "linux/$arch" "$ref"',
    'actual_revision" == "$EXPECTED_SHA"',
    "org.opencontainers.image.revision",
    "Run S5M-Server AMD64 runtime health smoke test",
    "services:",
    "postgres:",
    "S5M_DATABASE_URL",
    "S5M_DATABASE_ADMIN_URL",
    "/api/v1/health",
    ".State.Health.Status",
    "needs: [build, runtime_smoke]",
    "Promote immutable version and latest aliases with recovery",
    "Refusing to reuse immutable version tag with different source revision",
    "rollback_latest()",
    "trap rollback_latest EXIT",
    "Could not safely inspect latest; refusing publication.",
    "Could not safely inspect immutable version tag $version_ref.",
    "not found|manifest unknown",
    'docker buildx imagetools create --tag "$latest_ref" "$version_ref"',
    "Published digest mismatch",
    "python3 scripts/tests/s5m-server-image-workflow-contract.py",
)
for item in required:
    assert item in workflow, f"image workflow missing contract: {item}"

assert "\n  push:" not in workflow, "image publishing must not run on push"
assert "pull_request:" not in workflow, "image publishing must not run on pull requests"
assert "S5M-Agent" not in workflow, "Server image workflow must not build Agent images"
assert "s5m-agent" not in workflow.lower(), "Server image workflow must not publish Agent image names"

# Candidate build must not directly move public aliases.
build_action = workflow.split("      - name: Build multi-architecture candidate image", 1)[1].split("      - name:", 1)[0]
assert ":latest" not in build_action
assert "ghcr.io/tony855/s5m-server:candidate-" in build_action
assert "ghcr.io/tony855/s5m-server" in compose
assert "S5M_SERVER_IMAGE" in compose
assert "ghcr.io/tony855/s5m-server" in deploy
assert "server/Dockerfile" in deploy

# Both multi-platform base images are pinned by manifest-list digest.
assert "ARG GOLANG_IMAGE=golang:1.27.5-alpine3.25@sha256:8a75a689dd0c842764e6df05ff6d8a06fd2c2824f3668352f747bef28e6b39fa" in dockerfile
assert "ARG ALPINE_IMAGE=alpine:3.25.1@sha256:d9cf96350ec9866cddd85dd2e5aabdde338cd3171de5cac73f2d3f02f3eb21e6" in dockerfile
assert "FROM ${GOLANG_IMAGE} AS builder" in dockerfile
assert "FROM ${ALPINE_IMAGE}" in dockerfile
assert "FROM golang:1.27.5-alpine AS builder" not in dockerfile
assert "FROM alpine:3.21" not in dockerfile and "alpine:3.21@" not in dockerfile

print("S5M-Server image publication and base-image pinning contract verified.")
