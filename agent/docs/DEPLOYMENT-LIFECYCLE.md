# S5M Agent deployment lifecycle

This document describes the two supported Agent deployment entry points:
- `scripts/deploy-agent.sh`: configured online deployment using the Agent GHCR image.
- `scripts/deploy-s5m-agent.sh`: interactive Agent deployment manager with image selection and full-reset controls.

These scripts manage the Agent container lifecycle. **This repository does not currently include or install an independent Linux Host ingress controller.** The deployment scripts do not provision a host firewall policy, routed Docker ingress, nftables rules, a persistent firewall timer, or physical network-capture/HMAC evidence. Do not treat references to those capabilities in historical architecture notes as implemented deployment behavior.

## Platform boundary: Linux Docker vs RouterOS

| Runtime | Required network-isolation boundary | Host ingress/firewall controller |
|---|---|---|
| Linux Docker Agent | Agent container namespace **and** the Linux Docker host's published-port, forwarding, firewall and persistence boundary | Required for the Linux host-isolation acceptance gate; currently not implemented by these deployment scripts |
| RouterOS Agent | RouterOS-specific Agent/Mihomo process and listener lifecycle, using RouterOS-supported capabilities | **Not required.** Do not apply Linux nftables/iptables, Docker host-ingress, Linux host timer, or Linux physical-capture acceptance requirements to RouterOS |

RouterOS is a separate runtime target, not a Linux Docker host deployment. RouterOS host routing/firewall remain governed by RouterOS configuration and RouterOS-specific acceptance. Inside the Agent's isolated Alpine/Linux container namespace, RouterOS may use a managed Mihomo gVisor TUN after a real `/dev/net/tun` + TUNSETIFF capability probe; this does not authorize Linux host routes, nftables, or iptables commands on the RouterOS host. Excluding RouterOS from the Linux Host ingress controller does not waive Agent authorization-revocation handling, Mihomo process shutdown, or supported listener checks.

## Normal replacement

1. Validate the data path, port settings and host prerequisites for the selected runtime.
2. Pull and verify the candidate image while the current Agent is still running.
3. Resolve the candidate to an immutable local image ID.
4. Stop and remove the current container. Do not retain it as an executable fallback.
5. Start the candidate with the existing persistent data directory.
6. Verify the container-level health checks implemented by the selected deployment script.

If stop/removal fails, stop the deployment and do not issue an automatic restart. If candidate startup or health validation fails, preserve the candidate container when one exists and retain its logs for diagnosis. A healthy container is not proof that Linux host ingress or firewall policy is safe.

## Published ports and Linux host firewall responsibility

New Linux Docker installations now bind the Agent registration UI/API to host loopback by default (`127.0.0.1:80/tcp`). The interactive deployment script also publishes Mihomo's local proxy port on loopback; the configured online deployment script does not publish a proxy port by default and binds it to loopback when explicitly enabled.

An operator may explicitly configure a non-loopback Web bind address for remote registration. Doing so is safe only when an independently enforced host or upstream firewall restricts access to trusted source CIDRs. Existing root-owned deployment settings and saved interactive port mappings are preserved during upgrades; this change does not silently rewrite an existing `0.0.0.0` mapping. Operators with existing public bindings must migrate them to loopback or explicitly protect them before upgrading. The deployment scripts still do not install or verify a host firewall policy. A successful container health check does not establish that remote access is restricted or that firewall rules persist after reboot.

These Linux host publication and firewall requirements do not apply to the RouterOS-native network path. RouterOS must be assessed against its own supported container/network controls; do not require a Linux Host ingress controller for it.

## Explicit full reset

An explicit full reset requires the path-bound confirmation implemented by the selected deployment script. Existing data is preserved according to that script's backup behavior before a fresh data directory is created. A failure after the destructive transition leaves the deployment stopped or leaves the failed candidate in place with diagnostics; the scripts do not automatically restore an old running container.

## Readiness and revocation evidence boundaries

The deployment scripts do not produce `source_ip_preserved`, `firewall_ready`, `firewall_persistent`, `udp_ready`, or `tcp_ready` evidence. No independent Linux Host ingress controller is included in this repository's current deployment path, and no physical LAN/router acceptance is implied.

For Linux Docker Agent, authorization-revocation protocol-v2 evidence currently covers the Agent container network namespace only: Mihomo process/service shutdown, configured listener sockets, and Mihomo TUN interface/routes. It does not prove Linux host firewall state, Docker host port publication restrictions, DNS interception, policy routing, nftables/iptables rules, residual host forwarding, or a persistent host firewall service. Linux Docker Agent therefore does not yet have a complete host-network isolation closure, and its current receipt must not be described as full host isolation or full Phase 3 acceptance.

RouterOS is explicitly excluded from this Linux Host isolation gap and its acceptance gate. Its protocol-v2 evidence and runtime checks must cover only capabilities actually supported by the RouterOS target; RouterOS host firewall/nftables/iptables/Docker-host-controller evidence is not required. Do not infer that the Linux host-isolation gap blocks RouterOS deployment.

No step in these deployment scripts opens public DNS. That fact does not make the Linux registration UI private; apply the Linux host firewall restriction described above.
