# S5M Agent deployment lifecycle

This document describes the two supported Agent deployment entry points:
- `scripts/deploy-agent.sh`: configured online deployment using the Agent GHCR image.
- `scripts/deploy-s5m-agent.sh`: interactive Agent deployment manager with image selection and full-reset controls.

These scripts manage the Agent container lifecycle. **This repository does not currently include or install an independent Host ingress controller.** The deployment scripts do not provision a host firewall policy, routed Docker ingress, nftables rules, a persistent firewall timer, or physical network-capture/HMAC evidence. Do not treat references to those capabilities in historical architecture notes as implemented deployment behavior.

## Normal replacement

1. Validate the data path, port settings and host prerequisites.
2. Pull and verify the candidate image while the current Agent is still running.
3. Resolve the candidate to an immutable local image ID.
4. Stop and remove the current container. Do not retain it as an executable fallback.
5. Start the candidate with the existing persistent data directory.
6. Verify the container-level health checks implemented by the selected deployment script.

If stop/removal fails, stop the deployment and do not issue an automatic restart. If candidate startup or health validation fails, preserve the candidate container when one exists and retain its logs for diagnosis. A healthy container is not proof that host ingress or firewall policy is safe.

## Published ports and host firewall responsibility

The current deployment defaults publish the Agent registration UI/API on `0.0.0.0:80/tcp` so that first-time registration is reachable. The interactive deployment script also publishes Mihomo's local proxy port on loopback; the configured online deployment script does not publish a proxy port by default and binds it to loopback when explicitly enabled.

Because the registration UI/API is published on all host IPv4 interfaces by default, the host operator must independently restrict access to trusted source CIDRs using the host's firewall or an upstream network control. The deployment scripts do not install or verify that policy. Do not expose port 80 to untrusted networks. A successful container health check does not establish that this restriction exists or persists after reboot.

## Explicit full reset

An explicit full reset requires the path-bound confirmation implemented by the selected deployment script. Existing data is preserved according to that script's backup behavior before a fresh data directory is created. A failure after the destructive transition leaves the deployment stopped or leaves the failed candidate in place with diagnostics; the scripts do not automatically restore an old running container.

## Readiness and revocation evidence boundaries

The deployment scripts do not produce `source_ip_preserved`, `firewall_ready`, `firewall_persistent`, `udp_ready`, or `tcp_ready` evidence. No independent Host ingress controller is included in this repository's current deployment path, and no physical LAN/router acceptance is implied.

Authorization-revocation protocol-v2 evidence is deliberately limited to the Agent container network namespace: Mihomo process/service shutdown, configured listener sockets, and Mihomo TUN interface/routes. It does not prove host firewall state, Docker host port publication restrictions, DNS interception, policy routing, nftables/iptables rules, residual host forwarding, or a persistent host firewall service. Therefore, the current receipt must not be described as complete host-network isolation or full Phase 3 isolation acceptance.

No step in these deployment scripts opens public DNS. That fact does not make the registration UI private; apply the host firewall restriction described above.
