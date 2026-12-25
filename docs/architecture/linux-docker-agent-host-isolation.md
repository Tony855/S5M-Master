# Linux Docker Agent Host isolation contract

Status: implementation contract for the Linux Docker runtime only.
Owner: `Tony855/S5M-Master`.
Base: `main` at `7b645bc3a1cb9b32660ab65e0365be34abe5eb97`.

This contract does not apply to RouterOS. The Linux Host isolation controller implementation is included in this PR, but this document does not claim real-host acceptance or production verification. The current Agent revocation receipt remains scoped to `agent-container-network-namespace`.

## 1. Security goals

- A new installation exposes the registration UI/API only on loopback.
- A non-loopback published Agent port is permitted only when an explicit, validated trusted-source CIDR policy exists.
- With no trusted CIDRs, remote access to every S5M Agent published port is denied.
- IPv4 and IPv6 have equivalent policy. An unavailable family probe or unsupported Docker network mode is a hard failure, not an implicit allow.
- Only S5M-owned firewall resources may be changed. Never flush global nftables tables, Docker chains, iptables rules, or another administrator's rules.
- A firewall apply, reload, or verification failure must not be reported as ready/safe.
- Container namespace evidence and Linux Host evidence remain separate receipt fields/scopes.
- RouterOS must not install, start, or be gated by this Linux Host controller.

## 2. Docker ingress paths that must be covered

A correct controller must not assume all published traffic traverses one chain:

1. Kernel DNAT path: traffic is translated to the container address and traverses the host `FORWARD` hook. The policy must run after destination translation and before any later accept verdict can bypass it.
2. Userland proxy path: when `docker-proxy` is enabled or selected, a host socket may accept traffic through `INPUT`; filtering only `FORWARD` or `DOCKER-USER` is insufficient.
3. IPv4 and IPv6 must be inspected independently. IPv6 must not inherit an assumed IPv4-only protection.
4. Loopback-bound publications are not remote ingress and must remain loopback-bound; do not widen them during upgrade.
5. The controller must derive current published host addresses, host ports, protocols, container addresses and container ports from Docker's inspected runtime state. Do not rely on stale container IPs or hard-coded port assumptions.

Any runtime topology the controller cannot classify must fail closed for the affected non-loopback publication and report the unsupported condition.

## 3. Policy model

Use a dedicated, clearly named S5M-owned nftables resource in the `inet` family. The implementation must:

- Validate each configured CIDR with a real IP parser; reject hostnames, malformed prefixes, zone identifiers, empty list entries and family mismatches.
- Keep IPv4 and IPv6 trusted sets distinct.
- Match only S5M Agent published sockets/forwarded destinations; never apply a broad host-wide default-drop policy.
- Enforce trusted-source restrictions on both the DNAT/FORWARD and userland-proxy/INPUT paths.
- Preserve existing SSH and unrelated host services. The controller must not guess an SSH port or rewrite unrelated chains.
- Use an atomic nftables batch update. Validate the candidate ruleset before applying it; verify the resulting owned table and effective rules after apply.
- Use a lock so concurrent deploy, restart, monitor and stop operations cannot interleave.
- Treat an empty trusted-source set as deny-all for non-loopback S5M publications, not as allow-all.

Do not use `flush ruleset`, `iptables -F`, or broad deletion of Docker-managed chains. Do not claim that a host firewall protects a port still bound to loopback-only or vice versa; record the actual bind address and policy separately.

## 4. Lifecycle and reconciliation

A one-shot install command is insufficient because Docker can recreate a container and change its IP or published-port state. The implementation must provide:

- A systemd-managed Linux-only controller/monitor that waits for Docker, discovers the current container, applies policy, and monitors Docker lifecycle events.
- Reconciliation after container create/start/restart/die/destroy, network connect/disconnect, and Docker daemon restart.
- A bounded retry strategy with visible unhealthy status; no endless silent retry that leaves the deployment marked ready.
- A periodic health check that compares live Docker publication state with the installed S5M-owned nftables policy.
- Atomic config writes, root ownership and restrictive permissions. Do not source arbitrary shell code as the new trusted-CIDR configuration format.
- Install/upgrade must preserve existing user configuration. Existing non-loopback bindings without an explicit trusted CIDR policy must be reported as unprotected and must not be marked safe.
- The current interactive `do_remove` operation removes only the Agent container and deliberately retains the S5M Host controller, policy, boot guard, and last-known nftables protection. There is no automated Host-controller uninstall operation in this change. Do not manually delete the owned table or boot-guard state while any Agent publication may remain; a separately reviewed cleanup must first prove no S5M publication is exposed and must remove only S5M-owned resources.
- Failure handling must preserve diagnostics and must not claim success if policy apply or verification fails.

## 5. Deployment integration

Both Linux Docker deployment entry points must use the same host-controller interface:

- `scripts/deploy-agent.sh`
- `scripts/deploy-s5m-agent.sh`

The integration is shared through `scripts/lib/s5m-agent-host-isolation-runtime.sh`, is called by both Linux deployment entry points, and must not alter RouterOS-specific deployment paths. It distinguishes the RouterOS image before invoking Linux Host operations. Compose does not install this controller; its loopback default is the safe default, and non-loopback Compose publications require a separately installed and verified Host policy/controller.

Host Isolation inbound filtering is disabled by default so a fresh Agent can expose its registration page without an empty allowlist locking out every source. Once an administrator enables Host Isolation, require at least one trusted CIDR and enforce it on the published INPUT/FORWARD paths. The default-off state must not silently install deny-all rules.

## 6. Evidence boundary

Add a separate Linux Host evidence object. It must identify:

- scope `linux-docker-host`;
- observed container identity and immutable container ID;
- published host bindings and protocols;
- container addresses and mapped ports;
- Docker ingress path classification (DNAT/FORWARD and/or userland-proxy/INPUT);
- trusted IPv4/IPv6 CIDRs (or explicit empty sets);
- owned nftables table identity, canonical desired-rules digest and observed live-rules snapshot digest;
- exact IPv4/IPv6 trusted-set membership comparison against the configured policy;
- successful live ruleset verification time;
- controller service active state and persistence configuration;
- health-check result and any unsupported/unknown conditions;
- SHA-256 of the exact root-owned Host policy file;
- Docker daemon connectivity observed independently from container inspection;
- last successful reconcile timestamp, target container identity and freshness window;
- per-publication INPUT/FORWARD rule coverage, including address family, protocol and host/container ports;
- whether a boot-time publication guard is required and whether its systemd unit is active and enabled.

A successful container-namespace probe must never imply Host evidence. A missing policy hash, unavailable Docker daemon, missing/stale reconcile timestamp, uncovered published binding, stale container ID, unknown publication path, nft failure, or inactive required persistence service means Host isolation is unverified and the aggregate Linux Host acceptance must fail closed.

## 7. Required tests before merge

Unit/contract tests must cover at least:

- IPv4 and IPv6 CIDR parsing, normalization, duplicate removal and invalid input rejection.
- Empty trusted set denies remote publications.
- Multiple networks, multiple container addresses, TCP and UDP mappings, host-port remapping and specific-address bindings.
- DNAT/FORWARD and userland-proxy/INPUT classification.
- Loopback-only publications remain local and are not widened.
- Container recreation/IP change, Docker restart and event reconnect reconcile the live policy.
- Missing Docker, missing nft, unsupported network mode, malformed inspect JSON, nft check/apply failure and post-apply drift all fail closed.
- Atomic update does not destroy unrelated nftables tables/chains.
- Concurrent apply/monitor serialization.
- Install, upgrade, safe Agent-container removal, and config-preservation behavior; Host-controller uninstall remains a separate reviewed operation.
- RouterOS path never invokes the Linux Host controller.
- Host evidence is separate from Agent container namespace evidence and cannot be synthesized from it.

Integration acceptance must run on a Linux Docker host with IPv4 and IPv6 enabled, both Docker ingress modes where supported, and verify remote trusted/untrusted source behavior. CI mocks alone are not sufficient for the final host-isolation acceptance claim.

## 8. Merge and rollout gates

1. Controller, config schema, lifecycle integration, and mocked regression tests are implemented in this Draft PR.
2. Run exact-Head CI and review the generated nftables rules and systemd units.
3. Run Linux Docker integration acceptance separately before declaring Host isolation production-verified.
4. Until those gates pass, state that implementation exists but real Host isolation acceptance is outstanding; do not claim production readiness.
5. Do not deploy, publish images, or perform production firewall changes without separate explicit approval.


## Lifecycle reconciliation

The Linux deployment package will install a Docker event watcher and periodic systemd reconciliation. The watcher reconciles at startup and after Agent container create/start/restart/die/destroy and filtered network connect/disconnect events, then reconnects with bounded backoff when the Docker event stream ends. The Docker event stream subscribes only to container and network object types (the repeated Docker `type` filters are ORed). Container events are correlated by exact configured name or cached immutable container ID; network connect/disconnect events are correlated by `Actor.Attributes.container` against that immutable ID. The watcher never treats an unrelated network event as an Agent lifecycle event. A 30-second systemd timer recovers missed events.

Failed inspect, policy validation, nftables candidate check, apply, or post-apply verification means Host-isolation health is failed. The controller intentionally leaves the last-known S5M-owned rules in place when a container stops or disappears; it must not remove protection during teardown. A later successful reconcile atomically replaces the table. The shared installer installs the controller, event watcher, reconcile service/timer, and boot guard. Both Linux deployment entry points call the shared prepare/reconcile integration; exact-Head CI and real Linux Host acceptance remain separate gates.


## Pre-start publication guard

Host Isolation is disabled by default. A fresh install or ordinary update does not install a firewall policy, create a publication guard, or start firewall reconciliation monitors. The fixed root executor is installed so an administrator can enable the feature later from Master.

Only when a prior administrator-enabled policy is detected do deployment scripts install a temporary S5M-owned port guard before stopping/replacing the existing container. The guard is generated from a root-owned, strict JSON list of the intended host bind address, host port and transport protocol. Its FORWARD rules match the conntrack original tuple (DNAT status, original L4 protocol, original destination port, and original destination address when the binding is address-specific); they do not require a container IP. INPUT rules independently cover userland-proxy host sockets. Loopback bindings remain local-only. Empty or malformed bindings fail closed.

For an enabled policy, the pre-start guard replaces the owned table atomically and remains installed if container creation, startup, or readiness fails. After Docker reports the container running, the normal topology-based controller replaces the temporary guard with exact container-address/port rules. Both Linux deployment entry points preserve this guarded upgrade path only for an already-enabled policy. This is implementation evidence, not a production acceptance claim.
