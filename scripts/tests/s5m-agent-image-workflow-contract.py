#!/usr/bin/env python3
"""Contract for dev validation and controlled S5M-Agent image builds."""
from pathlib import Path

workflow = Path(".github/workflows/s5m-agent-image.yml").read_text(encoding="utf-8")
dev_workflow = Path(".github/workflows/s5m-agent-dev-image.yml").read_text(encoding="utf-8")
standard = Path("agent/Dockerfile").read_text(encoding="utf-8")
routeros = Path("agent/Dockerfile.routeros").read_text(encoding="utf-8")
downloader = Path("scripts/lib/https-allowlist-download.py").read_text(encoding="utf-8")
routeros_config = Path("agent/default-config-routeros.yaml").read_text(encoding="utf-8")
routeros_normalizer = Path("agent/routeros_config.go").read_text(encoding="utf-8")
routeros_capability = Path("agent/mihomo_status.go").read_text(encoding="utf-8")
routeros_tun_capability = Path("agent/routeros_tun_capability.go").read_text(encoding="utf-8")
server_capability = Path("server/internal/agent/runtime_capabilities.go").read_text(encoding="utf-8")
routeros_tun_smoke = Path("agent/tests/routeros-tun-smoke.sh").read_text(encoding="utf-8")
routeros_network_policy = Path("agent/routeros/network-policy.sh").read_text(encoding="utf-8")
routeros_network_init = Path("agent/routeros/cont-init.d/20-routeros-network-policy").read_text(encoding="utf-8")
routeros_network_service = Path("agent/routeros/services/routeros-network/run").read_text(encoding="utf-8")
routeros_mihomo_dependencies = Path("agent/routeros/services/mihomo/dependencies.d/routeros-network").read_text(encoding="utf-8")

assert "pull_request:" in workflow and "workflow_dispatch:" in workflow
assert "s5m-agent-official-release" in workflow
assert "s5m-agent-validation-{0}" in workflow
assert "cancel-in-progress: ${{ github.event_name != 'workflow_dispatch' }}" in workflow
assert "github.event_name != 'workflow_dispatch'" in workflow, "official releases must never be cancelled by newer runs"
assert "unique ==" in workflow and "amd64" in workflow and "arm64" in workflow
assert "Validate candidate manifests and promote immutable version tags" in workflow
assert "latest moves only after both immutable version tags are verified." in workflow
assert "latest" in workflow and ":stable" not in workflow, "official version releases must not move stable"
trigger_block = workflow.split("on:", 1)[1].split("\npermissions:", 1)[0]
assert not any(line.strip() == "push:" for line in trigger_block.splitlines()), "Agent image validation must not run on ordinary dev pushes"
assert "scripts/tests/s5m-agent-image-workflow-contract.py" in workflow
assert "name: Validate S5M-Agent source, lifecycle, and host-isolation contracts" in workflow
assert "go test ./..." in workflow and "go vet ./..." in workflow
assert "sh agent/tests/mihomo-init-safety.sh" in workflow
assert "needs: validate" in workflow
assert "version:" in workflow and "type: string" in workflow
assert "X.Y.Z or vX.Y.Z" in workflow
assert "publish:" in workflow and "default: true" in workflow
assert "matrix:" in workflow
assert "agent/Dockerfile" in workflow
assert "agent/Dockerfile.routeros" in workflow
assert "linux/amd64,linux/arm64" in workflow
# Agent and RouterOS images use the same pinned Alpine 3.25.1 multi-arch index.
assert "ARG ALPINE_IMAGE=alpine:3.25.1@sha256:d9cf96350ec9866cddd85dd2e5aabdde338cd3171de5cac73f2d3f02f3eb21e6" in standard
assert "ARG ALPINE_IMAGE=alpine:3.25.1@sha256:d9cf96350ec9866cddd85dd2e5aabdde338cd3171de5cac73f2d3f02f3eb21e6" in routeros
assert "alpine:3.24" not in standard and "alpine:3.24" not in routeros

assert "push: false" in workflow
assert "docker buildx build" in workflow and "--push" in workflow
assert "bounded push retries" in workflow
assert "for attempt in 1 2 3" in workflow
assert "--provenance=false" in workflow
assert "Candidate image push failed after three attempts." in workflow
assert "The public version/stable/latest tags are not touched." in workflow
assert "needs: [stage, archives, runtime_smoke]" in workflow
promote_job = workflow.split("\n  promote:\n", 1)[1]
release_job = workflow.split("\n  release:\n", 1)[1].split("\n  promote:\n", 1)[0]
assert "needs: [stage, archives, release, runtime_smoke]" in promote_job
assert "packages: read" in workflow
assert "Existing GitHub Release $TAG will be resumed" in workflow
assert "Existing immutable GHCR tag $ref has revision" in workflow
assert "candidate_digest" in promote_job
assert "Immutable version tag $ref belongs to another source revision." in promote_job
assert "old_latest_digest" in promote_job
assert "rollback_latest" in promote_job
assert "Final digest mismatch" in promote_job
assert "needs: [stage, archives, runtime_smoke]" in release_job
# The promotion gate also waits for runtime_smoke; asserted above.
release_assets = workflow.split('gh release create "$TAG" \\', 1)[1].split("--repo", 1)[0]
for asset in (
    'dist/s5m-agent-"$VERSION"-linux-amd64.tar',
    'dist/s5m-agent-"$VERSION"-linux-arm64.tar',
    'dist/s5m-agent-routeros-"$VERSION"-linux-amd64.tar',
    'dist/s5m-agent-routeros-"$VERSION"-linux-arm64.tar',
):
    assert release_assets.count(asset) == 1, f"Release asset must appear exactly once: {asset}"
assert "needs: build" in workflow  # release_guard must wait for the image build
assert "needs: [build, release_guard]" in workflow  # staging and offline archives require the release guard
# The promotion gate also waits for runtime_smoke; asserted above.  # promotion requires the published Release and verified candidates
assert "candidate-${{ github.run_id }}-${{ github.run_attempt }}" in workflow
assert "Validate candidate manifests and promote immutable version tags" in workflow
assert "docker buildx imagetools inspect" in workflow
assert "docker buildx imagetools create" in workflow
assert "if: ${{ inputs.publish }}" in workflow
assert '$GITHUB_REF" == "refs/heads/main"' in workflow
assert "allowed only from refs/heads/main" in workflow
assert 'VERSION="${INPUT_VERSION#v}"' in workflow
assert r'"$VERSION" =~ ^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$' in workflow
assert 'echo "version=$VERSION" >> "$GITHUB_OUTPUT"' in workflow
assert "steps.validate.outputs.version" in workflow
assert "ghcr.io/tony855/${{ matrix.image }}:" in workflow
assert "Promote and verify both Agent image variants" in workflow
assert "permissions:\n  contents: read" in workflow
assert "linux/amd64,linux/arm64" in workflow
assert "latest" in workflow and "s5m-agent-routeros" in workflow
assert "Create the published version release after candidate images and all four" in workflow
assert "actions/checkout@" in workflow and "docker/build-push-action@" in workflow
assert "S5M-Agent-SmartDNS" not in workflow
assert "smartdns" not in workflow.lower()
assert 'org.opencontainers.image.source="https://github.com/Tony855/S5M-Master"' in standard
assert 'org.opencontainers.image.source="https://github.com/Tony855/S5M-Master"' in routeros
assert "server/Dockerfile" not in workflow
assert "ghcr.io/tony855/s5m-server" not in workflow

# RouterOS managed gVisor TUN contract and dev publication validation gate.
for required in ("enable: true", "device: mihomo-tun", "stack: gvisor", "auto-route: false", "auto-redirect: false", "auto-detect-interface: false", "strict-route: false"):
    assert required in routeros_config, f"RouterOS default config missing {required}"
for required in ('tun["enable"] = true', 'tun["stack"] = "gvisor"', 'tun["auto-route"] = false', 'tun["auto-redirect"] = false'):
    assert required in routeros_normalizer, f"RouterOS normalizer missing {required}"
assert 'return "routeros_container", routerOSManagedTUNRuntimeProbe()' in routeros_capability
assert 'capability_schema_version' in routeros_capability and 'tun_backend' in routeros_capability
assert 'tun_runtime_state' in routeros_capability and 'ipv6_supported' in routeros_capability
assert 'routerOSManagedIPv6DataplaneProbe' in routeros_capability
assert 'routerOSIPv6PolicyRouteReady' in routeros_tun_capability
assert 'routerOSIPv6MainRouteReady' in routeros_tun_capability
assert 'routerOSManagedIPv6VETHAddressReady' in routeros_tun_capability
assert 'var routerOSManagedTUNRuntimeProbe = func() bool' in routeros_tun_capability
assert 'routerOSManagedTUNLinkUp' in routeros_tun_capability and 'routerOSManagedTUNAddressReady' in routeros_tun_capability
assert 'func validateRouterOSTUNCapability() error' in routeros_normalizer
assert 'if err := validateRouterOSTUNCapability(); err != nil {' in Path("agent/runtime_lifecycle.go").read_text(encoding="utf-8")
assert 'probeLinuxTUNDevice' not in routeros_tun_capability and 'linuxTUNSetIFF' not in routeros_tun_capability, "runtime capability must not probe a second kernel TUN device"
assert 'RouterOS IPv6 dual-stack dataplane is not ready' in server_capability
assert 'routerOSIPv6RuntimeCapabilitySupported' in server_capability
assert 'routerOSRuntimeYAMLRequestsIPv6' in server_capability
# RouterOS F data path exposes Mihomo DNS only on the dedicated LAN VETH and
# hijacks both UDP and TCP port 53 for forwarded clients.
assert 'listen: "[::]:53"' in routeros_config
assert 'ipv6: true' in routeros_config and '  ipv6: true' in routeros_config
assert 'fake-ip-range6: fdfe:dcba:9876::1/64' in routeros_config
assert 'inet6-address:' in routeros_config and 'fdfe:dcba:9876:1::1/126' in routeros_config
assert 'dns-hijack:' in routeros_config and '- any:53' in routeros_config and '- tcp://any:53' in routeros_config
assert 'dns["listen"] = "[::]:53"' in routeros_normalizer
assert 'dns["ipv6"] = true' in routeros_normalizer
assert 'tun["dns-hijack"] = []interface{}{"any:53", "tcp://any:53"}' in routeros_normalizer
assert 'dns-hijack' in server_capability and '192.168.16.254:53' in server_capability
# Container-internal policy routing: IPv4 and IPv6 baseline unreachable, LAN-ingress-only
# rules, forwarding sysctls, and supervised TUN route activation.
for required in ('iif "$LAN_IFACE"', 'lookup "$ROUTE_TABLE"', 'unreachable', 'route replace default dev "$TUN_IFACE"', 'net/ipv4/ip_forward'):
    assert required in routeros_network_policy, f"RouterOS IPv4 policy manager missing {required}"
for required in ('ip -6 rule add', 'ip -6 route replace unreachable default', 'ip -6 route replace default dev', 'net/ipv6/conf/all/forwarding'):
    assert required in routeros_network_policy, f"RouterOS IPv6 policy manager missing {required}"
assert '/usr/local/bin/s5m-routeros-network-policy init' in routeros_network_init
assert 'keeping the Agent control plane available' in routeros_network_init
assert Path("agent/routeros/services/user/contents.d/routeros-network").exists()
assert 'exec /usr/local/bin/s5m-routeros-network-policy monitor' in routeros_network_service
assert 'before Mihomo' in routeros_mihomo_dependencies
assert 'COPY agent/routeros/network-policy.sh /usr/local/bin/s5m-routeros-network-policy' in routeros
assert '/etc/s6-overlay/s6-rc.d/routeros-network/run' in routeros
assert 'network-policy.sh' in workflow and 'routeros/tests/network-policy.sh' in workflow
assert 'if supported, ok := status["tun_supported"].(bool); !ok || !supported {' in server_capability
assert "go test ./internal/agent" in dev_workflow and "TestApplyAgentRuntimeCapabilities|TestDecodeAgentRuntimeCapabilitySnapshot" in dev_workflow
assert "needs: contract" in dev_workflow and "needs: [prepare, contract]" in dev_workflow
assert "on:\n  workflow_dispatch:" in dev_workflow
assert '[[ "${{ inputs.source_branch }}" == "dev" ]]' in dev_workflow
assert "name: Run RouterOS AMD64 managed-TUN smoke test" in dev_workflow
assert "name: Run RouterOS AMD64 managed-TUN smoke test" in workflow
assert "--device /dev/net/tun --cap-add NET_ADMIN" in workflow
assert "needs: [prepare, build, runtime_smoke]" in dev_workflow
assert "--device /dev/net/tun --cap-add NET_ADMIN" in dev_workflow
assert "s5m-routeros-tun-smoke" in routeros
assert "s5m-routeros-tun-smoke" in routeros_tun_smoke
assert 'device: $DEVICE' in routeros_tun_smoke
assert 'stack: gvisor' in routeros_tun_smoke
assert 'auto-route: false' in routeros_tun_smoke
assert 'auto-redirect: false' in routeros_tun_smoke
assert 'TUN device remained after Mihomo exit' in routeros_tun_smoke
assert 'ipv6: true' in routeros_tun_smoke
assert 'inet6-address:' in routeros_tun_smoke
assert 'fdfe:dcba:9876:1::1/126' in routeros_tun_smoke
assert 'SKIP_SYSTEM_IPV6_CHECK=1' in routeros

# Retry policy remains bounded and does not weaken artifact verification.
assert "Retry-After" in downloader
assert "429" in downloader and "503" in downloader
assert "retry_max_seconds" in downloader
assert "SHA-256 does not match" in downloader
assert "artifact URL is outside the HTTPS host allowlist" in downloader
print("Independent S5M-Agent image workflow contract verified.")
# RouterOS creates the container root-dir itself. The installer must create
# only its parent and must fail closed on a stale pre-existing root-dir.
routeros_installer = Path("scripts/install-s5m-agent-routeros.rsc").read_text(encoding="utf-8")
routeros_preflight = Path("scripts/routeros-agent-preflight.rsc").read_text(encoding="utf-8")
assert "S5M-Agent F READ-ONLY PREFLIGHT BEGIN" in routeros_preflight
assert "S5M-Agent F READ-ONLY PREFLIGHT END" in routeros_preflight
for required in ("192.168.16.1", "192.168.16.254", "s5m-agent-lan", "/ip/route/print detail", "/ip/firewall/mangle/print stats detail", "/ip/firewall/filter/print stats detail", "/ping address=$agentIPv4 count=3"):
    assert required in routeros_preflight, f"RouterOS read-only preflight missing {required}"
for forbidden in ("/ip/route/add", "/ip/route/remove", "/ip/firewall/mangle/add", "/ip/firewall/filter/add", "/container/stop", "/interface/veth/add", "/interface/veth/remove", "/interface/veth/set", "/ipv6/address/add", "/ipv6/address/remove", "/ipv6/address/set", "/ipv6/nd/add", "/ipv6/nd/remove", "/ipv6/nd/set", "/ipv6/firewall/address-list/add", "/ipv6/firewall/address-list/remove", "/ipv6/firewall/filter/add", "/ipv6/firewall/filter/remove", "/ipv6/firewall/nat/add", "/ipv6/firewall/nat/remove"):
    assert forbidden not in routeros_preflight, f"RouterOS preflight must not mutate resources: {forbidden}"
# RouterOS installer defaults to stable but supports a validated, pinned X.Y.Z tag.
assert ':local imageVersion "stable"' in routeros_installer
assert 'if (($imageVersion != "stable") && ($imageVersion != "dev")) do={' in routeros_installer
assert 'Invalid imageVersion. Use stable, dev, or a published numeric X.Y.Z tag.' in routeros_installer
assert ':set image ("ghcr.io/tony855/s5m-agent-routeros:" . $imageVersion)' in routeros_installer
assert ':put ("Image: " . $image)' in routeros_installer
assert ':put "Image: ghcr.io/tony855/s5m-agent-routeros:stable"' not in routeros_installer
routeros_dir_block = routeros_installer.split(':foreach dir in {', 1)[1].split('} do={', 1)[0]
assert '"containers"' in routeros_dir_block
assert '"containers/s5m-agent"' not in routeros_dir_block
assert 'RouterOS creates root-dir as part of /container/add' in routeros_installer
assert 'Container root-dir already exists:' in routeros_installer
assert ':local rootSuffix [:rndstr from="abcdefghijklmnopqrstuvwxyz0123456789" length=8]' in routeros_installer
assert 'containers/s5m-agent-" . $rootSuffix' in routeros_installer
assert 'Selected unique container root-dir:' in routeros_installer
assert 'root-dir=$rootPath mountlists=$mountList' in routeros_installer
assert 'for attempt from=1 to=120' in routeros_installer
assert 'within 240 seconds' in routeros_installer
assert 'and healthy' in routeros_installer and 'and unhealthy' in routeros_installer
routeros_mihomo_service = Path("agent/routeros/services/mihomo/run").read_text(encoding="utf-8")
assert "while ! /usr/local/bin/s5m-mmdb-bootstrap" in routeros_mihomo_service
assert "sleep 30" in routeros_mihomo_service
assert "COPY agent/cont-init.d/18-mmdb-bootstrap /usr/local/bin/s5m-mmdb-bootstrap" in routeros
assert "COPY agent/cont-init.d/18-mmdb-bootstrap /etc/cont-init.d/" not in routeros
assert ':local stoppedChecks 0' in routeros_installer
assert 'stoppedChecks >= 5' in routeros_installer



# Dev publication is a separate, manually dispatched path. It must derive its
# base from the latest S5M-Agent release and never touch stable/latest tags.
assert "workflow_dispatch:" in dev_workflow
dev_trigger_block = dev_workflow.split("permissions:", 1)[0]
assert "push:" not in dev_trigger_block and "pull_request:" not in dev_trigger_block, "dev image workflow must be manual-only; push/PR checks belong to shared validation gates"
assert 'if: ${{ github.event_name == \'workflow_dispatch\' }}' in dev_workflow, "image build/publish jobs must remain manual-dispatch-only"
assert "refs/heads/dev" in dev_workflow and "ref: dev" in dev_workflow
assert "releases?per_page=100" in dev_workflow and "s5m-agent-" in dev_workflow
version_step = dev_workflow.split("name: Generate automatic dev version", 1)[1].split("\n\n  build:", 1)[0]
assert 'gh api --paginate "repos/$GITHUB_REPOSITORY/releases?per_page=100" | jq -sr' in version_step
assert "jq -sr" in version_step, "version resolver must emit raw text, not a JSON-quoted tag"
assert "--slurp" not in version_step and "--jq" not in version_step, "gh api pagination must not combine unsupported --slurp and --jq flags"
assert "sort_by(.published_at) | last | .tag_name // empty" in version_step
assert "GITHUB_RUN_NUMBER" in dev_workflow and "GITHUB_RUN_ATTEMPT" in dev_workflow
assert "git rev-parse --short=7 HEAD" in dev_workflow
assert "-dev." in dev_workflow
assert "candidate-${GITHUB_RUN_ID}-${GITHUB_RUN_ATTEMPT}" in dev_workflow
assert "needs: [prepare, build]" in dev_workflow
assert "needs: [prepare, build, runtime_smoke]" in dev_workflow
assert "Refuse to publish a stale dev commit" in dev_workflow
assert "ghcr.io/tony855/s5m-agent-routeros" in dev_workflow
assert "image: s5m-agent" in dev_workflow
assert "tags: ghcr.io/tony855/${{ matrix.image }}:" in dev_workflow
assert "ghcr.io/tony855/s5m-agent-routeros:" in dev_workflow
assert ":dev" in dev_workflow
assert ":latest" not in dev_workflow, "dev publication must never move the stable latest tag"

# Manual publication must execute the dev-branch workflow definition itself;
# do not dispatch the older main-branch workflow and merely check out dev source.
assert "workflow_dispatch:" in dev_workflow
assert "source_branch:" in dev_workflow
assert "type: choice" in dev_workflow
assert "default: dev" in dev_workflow
assert "options:" in dev_workflow and "- dev" in dev_workflow
assert '[[ "${{ inputs.source_branch }}" == "dev" ]]' in dev_workflow
assert "Only the dev branch is permitted as the publication source." in dev_workflow
assert '[[ "$GITHUB_REF" == "refs/heads/main" ]]' not in dev_workflow

# RouterOS smoke-test docker run must use one shell continuation backslash.
smoke_run = dev_workflow.split('IMAGE="ghcr.io/tony855/s5m-agent-routeros:$CANDIDATE"', 1)[1].split("\n\n  promote:", 1)[0]
docker_run_lines = [line for line in smoke_run.splitlines() if "docker run --rm" in line or "--device /dev/net/tun" in line]
assert len(docker_run_lines) == 2
assert all(line.endswith("\\") and not line.endswith("\\\\") for line in docker_run_lines), "RouterOS TUN docker run requires exactly one continuation backslash"

# Before publication, verify both Linux architectures and each pulled image's
# OCI source revision against the exact dev commit selected by prepare.
assert "Verify candidate architectures and source revision" in dev_workflow
assert "imagetools inspect --raw" in dev_workflow
assert 'unique == ["amd64", "arm64"]' in dev_workflow
assert 'manifest_digest="$(jq -er --arg arch "$arch"' in dev_workflow
assert 'platform_ref="${ref%:*}@${manifest_digest}"' in dev_workflow
assert 'docker pull "$platform_ref"' in dev_workflow
assert 'docker image inspect "$platform_ref"' in dev_workflow
assert 'expected exactly one linux/' in dev_workflow
assert 'org.opencontainers.image.revision' in dev_workflow
assert 'actual_revision" == "$EXPECTED_SHA"' in dev_workflow
assert 'actual_platform" == "linux/$arch"' in dev_workflow

# Immutable dev-version tags are never overwritten; moving aliases are
# snapshotted and restored if either alias promotion or final verification fails.
assert "Refusing to overwrite existing immutable dev version tag" in dev_workflow
assert "old_dev_digest" in dev_workflow
assert "trap rollback_dev EXIT" in dev_workflow
assert 'ghcr.io/tony855/$image@$old' in dev_workflow
assert "Final dev digest mismatch" in dev_workflow
assert "gh release create" not in dev_workflow, "dev publication must not create a stable GitHub Release"

# Stable is a separate manually invoked promotion of an already-published
# immutable version. It must validate both architectures before moving aliases.
stable_workflow = Path(".github/workflows/s5m-agent-stable.yml").read_text(encoding="utf-8")
assert "workflow_dispatch:" in stable_workflow
assert "inputs:" in stable_workflow and "version:" in stable_workflow
assert "required: true" in stable_workflow and "type: string" in stable_workflow
assert "refs/heads/main" in stable_workflow
assert "INPUT_VERSION" in stable_workflow and "X.Y.Z or vX.Y.Z" in stable_workflow
assert 'echo "version=$VERSION" >> "$GITHUB_OUTPUT"' in stable_workflow
stable_output_lines = [line.strip() for line in stable_workflow.splitlines()]
assert stable_output_lines.count('echo "version=$VERSION" >> "$GITHUB_OUTPUT"') == 1, "stable version output must appear exactly once with balanced shell quotes"
assert "s5m-agent s5m-agent-routeros" in stable_workflow
assert "imagetools inspect --raw" in stable_workflow
assert 'unique == ["amd64", "arm64"]' in stable_workflow
assert '--tag "ghcr.io/tony855/$image:stable"' in stable_workflow
assert '"ghcr.io/tony855/$image:$VERSION"' in stable_workflow
assert ":latest" not in stable_workflow, "manual stable promotion must not move latest"
assert "docker buildx build" not in stable_workflow, "stable promotion must reuse an existing version"
assert "gh release view" in stable_workflow
assert "permissions:\n  contents: read" in stable_workflow
assert "    permissions:\n      contents: read\n      packages: write" in stable_workflow
assert "isDraft" in stable_workflow and "isPrerelease" in stable_workflow
assert "Verify Release assets and checksums" in stable_workflow
assert "sha256sum --check SHA256SUMS" in stable_workflow
assert "selected_digest" in stable_workflow
assert "old_stable_digest" in stable_workflow
assert "rollback_stable" in stable_workflow
assert "Stable digest mismatch" in stable_workflow
# First-time bootstrap and interrupted-bootstrap retry are explicitly supported.
assert "missing_stable" in stable_workflow and "missing_count" in stable_workflow
assert "Bootstrapping missing stable aliases" in stable_workflow
assert "Refusing mixed-state bootstrap" in stable_workflow
assert "not found|manifest unknown" in stable_workflow
assert "Could not safely determine whether" in stable_workflow
assert "missing_stable[$image]" in stable_workflow and '== "true"' in stable_workflow
# Missing tags are not silently treated as old digests; ordinary promotion
# requires both old manifests before installing its rollback trap.
assert stable_workflow.index("old_stable_digest[$image]=") < stable_workflow.index("trap rollback_stable EXIT")
assert stable_workflow.index("missing_count=$((missing_count + 1))") < stable_workflow.index("Bootstrapping missing stable aliases")
assert "Existing stable alias is required for safe rollback" not in stable_workflow


# RouterOS installer must accept RouterOS's native x86_64 architecture-name
# while rejecting legacy 32-bit x86; the published image is AMD64/ARM64 only.
routeros_installer = Path("scripts/install-s5m-agent-routeros.rsc").read_text(encoding="utf-8")
routeros_uninstaller = Path("scripts/routeros-agent-uninstall.rsc").read_text(encoding="utf-8")
assert '($architecture != "x86_64")' in routeros_installer
assert '($architecture != "amd64")' in routeros_installer
assert '($architecture != "arm64")' in routeros_installer
assert '($architecture != "x86")' not in routeros_installer
assert "32-bit x86 and arm are unsupported" in routeros_installer

# RouterOS device-mode properties are booleans internally even though the CLI
# renders enabled values as "yes". Guard against comparing the property to a string.
assert "[/system/device-mode/get container] != true" in routeros_installer
assert '[/system/device-mode/get container] != "yes"' not in routeros_installer
# RouterOS container creation accepts the mount-list reference as mountlists=.
# The singular/plural CLI names are not interchangeable with "mounts=".
assert "root-dir=$rootPath mountlists=$mountList" in routeros_installer
assert 'user="0:0" privileged=no' in routeros_installer, "RouterOS Agent must retain root UID without RouterOS privileged mode"
assert 'mountlists=$mountList user="0:0" privileged=yes' not in routeros_installer, "RouterOS privileged=yes changes effective UID and breaks s6-overlay"
assert "root-dir=$rootPath mounts=$mountList" not in routeros_installer
assert "/container/mounts/add list=$mountList src=$dataPath dst=\"/data\"" in routeros_installer

# RouterOS 7.20+ removed the container status property; lifecycle is exposed
# through flags (extracting/stopped/running/starting/starting-with-healthcheck/healthy/unhealthy/failed).
routeros_lifecycle = routeros_installer.split("# RouterOS 7.25.x exposes lifecycle and health as independent flags.", 1)[1]
assert "/container/get $containerId status" not in routeros_installer
assert "where name=$containerName and extracting" in routeros_lifecycle
assert "where name=$containerName and stopped" in routeros_lifecycle
assert "where name=$containerName and running" in routeros_lifecycle
assert "where name=$containerName and failed" in routeros_lifecycle
assert "where name=$containerName and starting" in routeros_lifecycle
assert "where name=$containerName and starting-with-healthcheck" in routeros_lifecycle
assert "where name=$containerName and healthy" in routeros_lifecycle
assert "where name=$containerName and unhealthy" in routeros_lifecycle
assert ' :set finalStatus "running"' in routeros_lifecycle or ':set finalStatus "running"' in routeros_lifecycle

# RouterOS config/get requires the explicit value-name argument. The device
# confirmed this syntax for tmpdir; reject positional-property regressions.
assert routeros_installer.count("/container/config/get value-name=tmpdir") == 3
assert "/container/config/get tmpdir" not in routeros_installer

# Avoid nested escaped quotes in RouterOS user-facing script strings.
assert 'Inspect /container/print detail and RouterOS container logs.' in routeros_installer
assert 'Inspect logs with /log/print and filter for container events.' in routeros_installer
assert 'topics~' not in routeros_installer

# RouterOS installer waits for the container row itself to become visible
# before interpreting lifecycle flags; zero lifecycle counts alone are not success.
assert "Container registration check (" in routeros_installer
assert "where name=$containerName]" in routeros_installer
assert 'container=" . $containerCount' in routeros_installer
assert "Container record disappeared during image pull/extraction." in routeros_installer
assert "No recognized lifecycle flag was observed" in routeros_installer

# Keep the exact RouterOS fetch/import commands in the operator deployment manual.
routeros_manual = Path("docs/ROUTEROS_NATIVE_AGENT_CN.md").read_text(encoding="utf-8")
assert 'main/scripts/install-s5m-agent-routeros.rsc' in routeros_manual
assert 'dst-path=install-s5m-agent-routeros-main.rsc' in routeros_manual
assert '/import file-name=install-s5m-agent-routeros-main.rsc' in routeros_manual
assert 'Container status: running' in routeros_manual
assert '/container/print detail where name="s5m-agent"' in routeros_manual

# RouterOS installer hardening: overlapping CIDRs, health-only success,
# install mutex, and explicit no-automatic-rollback failure retention.
assert "local cidrOverlaps do={" in routeros_installer
assert "foreach addressId in=[/ip/address/find]" in routeros_installer
assert "foreach routeId in=[/ip/route/find]" in routeros_installer
assert "Another S5M-Agent RouterOS installation is already running" in routeros_installer
assert "/interface/bridge/add name=$bridgeName" in routeros_installer
assert "/ip/address/add address=($gateway . \"/\" . $subnetPrefixNumber)" in routeros_installer
assert "/interface/veth/add name=$vethName" in routeros_installer
assert "/interface/bridge/port/add bridge=$bridgeName" in routeros_installer
assert "/ip/firewall/nat/add chain=srcnat" in routeros_installer
assert '/container/mounts/add list=$mountList src=$dataPath dst="/data"' in routeros_installer
assert "No automatic backup or rollback" in routeros_installer
# Interrupted RouterOS installs are resumable only when every existing resource
# is marked as S5M-Agent-owned and its complete configuration matches.
for required in (
    'existingContainerId [/container/find where name=$containerName]',
    'existingUser != "") && ($existingUser != "0:0"',
    'existingPrivileged != "false") && ($existingPrivileged != "no"',
    'Existing container configuration mismatch. image=',
    'Existing S5M-Agent container passed normalized configuration checks:',
    'Reusing verified existing S5M-Agent container with both F-scheme VETH interfaces.',
    ':set rootPath [/container/get $existingContainerId root-dir]',
    'Existing S5M-Agent container has no readable root-dir',
    'existingBridgeId [/interface/bridge/find where name=$bridgeName]',
    'existingVethId [/interface/veth/find where name=$vethName]',
    'Existing VETH ',
    'existingBridgeAddressId [/ip/address/find',
    'existingBridgePortId [/interface/bridge/port/find',
    'existingNatId [/ip/firewall/nat/find where comment=$natComment]',
    'expectedMountSource',
    'normalizedMountSource ("/" . $expectedMountSource)',
    'isInstallerGatewayAddress',
    'existingInterface = $bridgeName',
    'Reusing verified S5M-Agent VETH:',
    'Reusing verified S5M-Agent source NAT rule.',
    'if ([:len $existingVethId] = 0) do={',
    'if ([:len $existingMountId] = 0) do={',
):
    assert required in routeros_installer, f"RouterOS resume contract missing: {required}"
assert 'Bridge already exists: ' not in routeros_installer
assert 'VETH already exists: ' not in routeros_installer
assert 'Container mount list already exists: ' not in routeros_installer

assert "No resources were automatically stopped or removed" in routeros_installer
assert "container/config/set tmpdir=$previousTmpdir" in routeros_installer
for forbidden in (
    "/container/stop ",
    "/container/remove ",
    "/container/mounts/remove ",
    "/ip/firewall/nat/remove ",
    "/interface/bridge/port/remove ",
    "/interface/veth/remove ",
    "/ip/address/remove ",
    "/interface/bridge/remove ",
):
    assert forbidden not in routeros_installer, f"automatic rollback command remains: {forbidden}"

# The selected RouterOS store must pass a real create/find/remove probe before
# installer state is mutated; free-space is reported but no guessed threshold is enforced.
assert "s5m-agent-write-probe-" in routeros_installer
assert "/file/add name=$storageProbeName type=directory" in routeros_installer
assert "Storage write probe could not be verified" in routeros_installer
assert "/file/remove $storageProbeId" in routeros_installer


# The user-editable IPv4 subnet, gateway, and VETH address must form one
# canonical subnet; do not silently accept host bits or mismatched prefixes.
assert "Invalid container subnet prefix. Use an IPv4 prefix from /1 through /30." in routeros_installer
assert "Container subnet must use its network address:" in routeros_installer
assert "containerAddress prefix must match the configured subnet prefix." in routeros_installer
assert "Gateway and container VETH addresses must both belong to the configured container subnet." in routeros_installer
assert 'address=($gateway . "/" . $subnetPrefixNumber)' in routeros_installer
assert 'if ($storage != "") do={' in routeros_installer


# CIDR overlap is evaluated with IPv4 masks, avoiding RouterOS parser/
# ip-prefix containment ambiguities observed on the target RouterOS device.
assert '($firstNetwork & $secondMask) = $secondNetwork' in routeros_installer
assert '($secondNetwork & $firstMask) = $firstNetwork' in routeros_installer
assert '[[:parse (":return " . $firstNetwork . "/" . $firstPrefix)]]' not in routeros_installer
assert 'firstNetworkHost in $secondRangePrefix' not in routeros_installer
assert '[:toip ($firstNetwork . "/32")]' not in routeros_installer
assert '[:toip ($firstNetwork . "/" . $firstPrefix)]' not in routeros_installer
assert 'Invalid IPv4 subnet address:' in routeros_installer
assert 'Invalid IPv4 gateway address:' in routeros_installer
assert 'Invalid IPv4 container address:' in routeros_installer
assert 'address=($gateway . "/24")' not in routeros_installer


# Keep the non-destructive RouterOS CIDR self-test aligned with the installer.
routeros_cidr_selftest = Path("scripts/tests/routeros-cidr-selftest.rsc").read_text(encoding="utf-8")
for required in (
    '($firstNetwork & $secondMask) = $secondNetwork',
    '($secondNetwork & $firstMask) = $firstNetwork',
    '172.30.0.0/16" "172.30.250.0/24',
    '172.30.250.0/24" "172.30.0.0/16',
    '172.30.250.0/24" "172.30.250.128/25',
    '172.30.250.0/24" "172.30.251.0/24',
    '192.168.1.0/24" "192.168.1.10/32',
    'PASS: all S5M-Agent RouterOS IPv4 CIDR overlap self-tests passed.',
):
    assert required in routeros_cidr_selftest, f"RouterOS CIDR self-test missing: {required}"


# Existing S5M-Agent NAT rules must be reused only after exact ownership/config checks.
assert ':set existingNatId [/ip/firewall/nat/find where comment=$natComment]' in routeros_installer
assert 'Multiple NAT rules use the S5M-Agent ownership comment; refusing ambiguous reuse.' in routeros_installer
assert 'Existing S5M-Agent NAT comment is attached to a different rule; refusing to modify it.' in routeros_installer
assert 'Installer NAT rule already exists. Inspect the previous installation.' not in routeros_installer
assert ':log info "Reusing verified S5M-Agent source NAT rule."' in routeros_installer

# F topology must keep the control-plane VETH isolated and add a second
# no-default-gateway VETH to the LAN bridge. Existing legacy containers may be
# upgraded only from the exact prior single-VETH interface configuration.
assert ':local lanBridgeName "s5m-agent-Lan"' in routeros_installer
assert ':local lanVethName "veth-s5m-lan"' in routeros_installer
assert len("veth-s5m-lan") <= 15, "LAN VETH name must fit Linux IFNAMSIZ"
assert ':set existingLanBridgePortAnyId [/interface/bridge/port/find where interface=$lanVethName]' in routeros_installer
assert 'is already attached to a different bridge; refusing to move it.' in routeros_installer
assert ':local lanAgentIPv4 "192.168.16.254"' in routeros_installer
assert ':local lanContainerAddress ($lanAgentIPv4 . "/24")' in routeros_installer
assert ':local containerInterfaces ($vethName . "," . $lanVethName)' in routeros_installer
assert 'Existing LAN VETH ' in routeros_installer
assert 'S5M-Agent LAN VETH' in routeros_installer
assert 'S5M-Agent LAN bridge port' in routeros_installer
assert '/interface/bridge/port/add bridge=$lanBridgeName interface=$lanVethName' in routeros_installer
assert ':local lanBridgeComment "S5M-Agent LAN bridge"' in routeros_installer
assert ':local lanPhysicalPortComment "S5M-Agent LAN physical port"' in routeros_installer
assert '/interface/bridge/add name=$lanBridgeName comment=$lanBridgeComment' in routeros_installer
assert '/interface/ethernet/find where name!=$wanInterface' in routeros_installer
assert '/interface/bridge/port/add bridge=$lanBridgeName interface=$ethernetName comment=$lanPhysicalPortComment' in routeros_installer
assert 'Required LAN bridge ' not in routeros_installer
assert 'bridge1-Lan' not in routeros_installer
assert '/container/add name=$containerName remote-image=$image interface=$containerInterfaces' in routeros_installer
assert '/container/set $existingContainerId interface=$containerInterfaces' in routeros_installer
assert 'if ([/container/get $existingContainerId interface] = $vethName)' in routeros_installer
assert 'Existing S5M-Agent container is not stopped.' in routeros_installer
assert '/container/stop' not in routeros_installer, "installer must not stop a running production container automatically"
assert 'gateway=$gateway comment="S5M-Agent container VETH"' in routeros_installer
assert '/interface/veth/add name=$lanVethName address=$lanContainerAddress comment="S5M-Agent LAN VETH"' in routeros_installer
assert 'Do not silently claim a LAN address already used' in routeros_installer
# F-scheme gateway handoff and anti-bypass must be explicit and idempotent.
assert ':local lanSubnet "192.168.16.0/24"' in routeros_installer
assert ':local lanRouterIPv4 "192.168.16.1"' in routeros_installer
assert ':local lanAgentIPv4 "192.168.16.254"' in routeros_installer
assert 'gateway=$lanRouterIPv4 dns-server=$lanAgentIPv4' in routeros_installer
assert '/ip/firewall/filter/add chain=forward action=drop in-interface=$lanBridgeName out-interface=$wanInterface' in routeros_installer
assert '/ipv6/firewall/filter/add chain=forward action=drop in-interface=$lanBridgeName out-interface=$wanInterface' in routeros_installer
assert 'Existing IPv4 LAN anti-bypass rule does not match' in routeros_installer
assert 'Existing IPv6 LAN anti-bypass rule does not match' in routeros_installer
assert '/ip/firewall/filter/move $existingLanBypassDropId destination=0' in routeros_installer
assert '/ipv6/firewall/filter/move $existingLanBypassDrop6Id destination=0' in routeros_installer

# Administrator-owned DHCP network entries must never be overwritten. Existing
# values are reused only when already exact; newly created rows have ownership.
assert "Never overwrite an existing administrator-owned DHCP network entry." in routeros_installer
assert "installer will not overwrite it." in routeros_installer
assert "/ip/dhcp-server/network/set $existingLanDhcpNetworkId" not in routeros_installer
assert '/ip/dhcp-server/network/add address=$lanSubnet gateway=$lanRouterIPv4 dns-server=$lanAgentIPv4 comment="S5M-Agent F LAN DHCP network"' in routeros_installer
assert 'Existing RouterOS LAN gateway address is not S5M-owned' in routeros_installer

# The complete uninstaller removes only explicitly owned LAN objects; it must
# never remove the user's LAN bridge or unmarked DHCP/address/firewall objects.
for owned in (
    'S5M-Agent F LAN anti-bypass',
    'S5M-Agent F LAN DHCP network',
    'S5M-Agent F LAN gateway',
    'S5M-Agent LAN bridge port',
    'S5M-Agent LAN VETH',
):
    assert owned in routeros_uninstaller, f"uninstaller ownership marker missing: {owned}"
for cleanup in (
    '/ip/firewall/filter/remove $id',
    '/ipv6/firewall/filter/remove $id',
    '/ip/dhcp-server/network/remove $id',
    '/interface/bridge/port/remove $id',
    '/ip/address/remove $id',
    '/interface/veth/remove $id',
):
    assert cleanup in routeros_uninstaller, f"uninstaller cleanup missing: {cleanup}"
assert 'where interface=$lanVethName and comment=$lanBridgePortComment' in routeros_uninstaller
assert 'where comment=$lanGatewayComment' in routeros_uninstaller
assert 'where comment=$lanPhysicalPortComment' in routeros_uninstaller
assert 'where comment=$lanBridgePortComment' in routeros_uninstaller
assert 'where name=$lanVethName and comment=$lanVethComment' in routeros_uninstaller
assert '/interface/bridge/remove' in routeros_uninstaller
assert 'where name=$lanBridgeName and comment=$lanBridgeComment' in routeros_uninstaller, "uninstaller must require exact S5M LAN bridge ownership"
assert 'where name=$lanBridgeName]' not in routeros_uninstaller, "uninstaller must not remove a LAN bridge without its ownership marker"
assert 'where interface=$lanBridgeName]' not in routeros_uninstaller, "uninstaller must not remove all addresses on the user's LAN bridge"
assert '/s5m-agent/data' in routeros_uninstaller

# RouterOS host-side PBR must route LAN external IPv4 unicast to the Agent,
# with an ARP-checked next hop and a blackhole fallback in its own FIB table.
for required in (
    ':local pbrTable "s5m-agent-lan"',
    '/routing/table/add name=$pbrTable fib',
    'gateway=($lanAgentIPv4 . "@main") routing-table=$pbrTable check-gateway=arp distance=1',
    'blackhole routing-table=$pbrTable distance=254',
    'existingPbrTableRoutes [/ip/route/find where routing-table=$pbrTable]',
    '[:len $existingPbrTableRoutes] != 2',
    'chain=prerouting in-interface=$lanBridgeName src-address=$lanSubnet',
    'dst-address=("!" . $lanSubnet) dst-address-type=unicast action=mark-routing',
    'new-routing-mark=$pbrTable passthrough=no',
    'Existing S5M Agent default route does not match',
    'Existing S5M PBR blackhole route does not match',
    'Existing S5M PBR mangle rule differs',
    'Conflicting administrator prerouting mark-routing rule found',
    'connection-state=invalid comment=$pbrInvalidFilterComment',
    'routing-mark=$pbrTable in-interface=$lanBridgeName out-interface=$lanBridgeName',
    '/ip/firewall/filter/move $existingPbrInvalidFilterId destination=0',
    '/ip/firewall/filter/move $existingPbrAcceptFilterId destination=1',
):
    assert required in routeros_installer, f"RouterOS PBR install contract missing {required}"
for required in (
    'S5M-Agent F PBR IPv4 Agent default',
    'S5M-Agent F PBR IPv4 fail-closed',
    'S5M-Agent F PBR IPv4 LAN ingress',
    'S5M-Agent F PBR IPv4 invalid drop',
    'S5M-Agent F PBR IPv4 Agent handoff',
    '/ip/firewall/mangle/remove $id',
    '/ip/route/remove $id',
    '/routing/table/remove $pbrTableId',
    'remainingPbrRoutes',
):
    assert required in routeros_uninstaller, f"RouterOS PBR uninstall contract missing {required}"
assert 'where routing-table=$pbrTable' in routeros_uninstaller
assert 'where comment=$pbrRouteComment' in routeros_uninstaller
assert 'where comment=$pbrBlackholeComment' in routeros_uninstaller


# Official release recovery is allowed only for the same source commit.
official_smoke = workflow.split('IMAGE="ghcr.io/tony855/s5m-agent-routeros:candidate-', 1)[1].split("\n\n  archives:", 1)[0]
official_docker_run = [line for line in official_smoke.splitlines() if "docker run --rm" in line or "--device /dev/net/tun" in line]
assert len(official_docker_run) == 2
assert all(line.endswith("\\") and not line.endswith("\\\\") for line in official_docker_run), "official RouterOS TUN docker run requires one continuation backslash"
assert "permit only same-commit recovery" in workflow
assert 'git fetch --depth=1 origin "refs/tags/$TAG:refs/tags/$TAG"' in workflow
assert 'tag_commit" == "$GITHUB_SHA"' in workflow
assert 'GH_TOKEN: ${{ secrets.GITHUB_TOKEN }}' in workflow
assert 'gh release upload "$TAG"' in workflow and "--clobber" in workflow
assert "EXPECTED_SHA: ${{ github.sha }}" in promote_job
assert "Immutable version tag $ref belongs to another source revision." in promote_job
assert "Could not safely inspect $ref; refusing latest promotion." in promote_job

# First-time dev publication and interrupted bootstrap are explicitly resumable.
dev_promote = dev_workflow.split("\n  promote:\n", 1)[1]
assert "missing_dev" in dev_promote and "missing_count" in dev_promote
assert "Bootstrapping" in dev_promote
assert "Legacy aliases may lack OCI revision labels" in dev_promote
assert "preserving any existing alias digest for rollback" in dev_promote
assert 'revision="$(docker image inspect "ghcr.io/tony855/$image:dev"' not in dev_promote
assert "old_dev_digest[$image]=" in dev_promote
assert "not found|manifest unknown" in dev_promote
assert "trap rollback_dev EXIT" in dev_promote
assert "Always converge both aliases to this exact candidate" in dev_promote
assert 'if [[ -n "$old" ]]' in dev_promote
assert "a partially created alias may need a retry" in dev_promote
assert 'if [[ "$missing_count" -eq 0 ||' not in dev_promote, "bootstrap must verify both dev aliases against the exact candidate digest"
assert 'docker buildx imagetools create \\\n              --tag "ghcr.io/tony855/$image:dev" \\\n              "ghcr.io/tony855/$image:$CANDIDATE"' in dev_promote
assert "Could not safely inspect" in dev_promote
assert "Could not safely inspect immutable dev version tag" in dev_promote

# Stable promotion's missing/mixed-state bootstrap policy is contract-tested.
assert "missing_stable" in stable_workflow and "missing_count" in stable_workflow
assert "Bootstrapping missing stable aliases" in stable_workflow
assert "Refusing mixed-state bootstrap" in stable_workflow
assert "not found|manifest unknown" in stable_workflow
assert "trap rollback_stable EXIT" in stable_workflow
