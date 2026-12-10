# S5M Agent Docker deployment lifecycle

This document describes the managed lifecycle in `scripts/deploy-s5m-agent.sh`. It applies to the repository-managed Docker deployment path; it does not change the host ingress controller's independent readiness contract.

## Normal replacement

1. Validate the data path, ingress options, port conflicts and host prerequisites.
2. Pull and verify the candidate image while the current Agent is still running.
3. Resolve the candidate to an immutable local image ID.
4. Stop and remove the current container. Do not rename or retain it as an executable fallback.
5. Start the candidate with the existing persistent data directory.
6. Verify container health and port-publication restrictions.
7. Provision the routed Docker ingress and let the host controller generate fresh readiness evidence.

If stop/removal fails, stop the deployment and do not issue an automatic restart. If candidate startup, health validation, or ingress provisioning fails, preserve the candidate container when one exists and retain its logs for diagnosis. The deployment is not ready; no previous container is started or restored.

## Explicit full reset

An explicit `WIPE_DATA=true` operation requires exact path-bound confirmation. Before the old container is removed or the data directory is changed, the deployer creates a root-owned mode-0600 archive of the previous `DATA_DIR` and verifies that it is readable. The archive is retained permanently as a manual diagnostic/data artifact. The deployer never extracts, restores, or automatically deletes it.

After the archive is verified, the old container is stopped and removed, the data directory is recreated, and the candidate starts. Any failure after this transition leaves the deployment stopped or leaves the failed candidate in place with diagnostics. The archive remains available for an explicitly initiated manual recovery procedure; the deployment code never performs that recovery automatically.

## Readiness is independent

Container health is not ingress readiness. The deployer does not set `source_ip_preserved`, `firewall_ready`, `firewall_persistent`, `udp_ready`, or `tcp_ready`. Those values must come from the host controller's verified physical capture/HMAC, live routed Docker network, exact nftables state, active host timer and Agent-side interface/socket observations.

No step in this lifecycle opens public DNS. Host publication remains loopback-only; source-CIDR firewall rules and the Master ingress readiness gate remain mandatory. Docker source-IP experiments are CI evidence only and do not replace physical LAN/router IPv4/IPv6 UDP/TCP, real proxy CONNECT/DoT or external egress-IP field acceptance.
