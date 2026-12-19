# SmartDNS Removal and Modularization — Baseline Inventory

Branch: `refactor/remove-smartdns-master-agent-mihomo`
Baseline: `fbb51b280b390691172b1e41e857de0ec0dd8b1e`
Inventory revision: `0e2401ac4ac0f06cc7deb108911aa2e73f3ea5d4` plus source inspection.

This document records the source-level coupling discovered before implementation. It is deliberately an inventory, not a claim that SmartDNS has already been removed.

## 1. Runtime and configuration coupling

| Area | Current location | Required treatment |
|---|---|---|
| Mihomo base YAML | `server/internal/app/configgen.go` | Remove loopback SmartDNS resolvers (6053/6054), SmartDNS-specific nameserver policy and comments. Keep Mihomo-native DNS, DoH, bootstrap resolver behavior, IPv4/IPv6, TUN DNS hijack and validation. |
| Runtime YAML normalization | `server/internal/app/configgen.go` | Remove SmartDNS process-routing assumptions and health-dependent DNS rewriting. Replace with an explicit Mihomo-native DNS policy; never leave a dead loopback resolver. |
| SmartDNS generation | `smartdns_config.go`, `smartdns_mihomo.go`, `smartdns_ingress_readiness.go`, `smartdns_snapshot_validation.go`, `smartdns_routing.go` and matching tests | Remove SmartDNS implementation and tests after callers and persisted settings have been migrated. Preserve generic proxy/Mihomo validation that is not SmartDNS-specific. |
| Agent capability projection | `agent_runtime_capabilities.go`, `agent_websocket.go`, `agent_status.go`, `configgen.go` | Remove SmartDNS capability gating and fields from Master-owned runtime projection. Preserve runtime platform/TUN capabilities, heartbeat freshness, authentication and Agent liveness. |
| Apply protocol | `agent_websocket.go`, `store.go`, protocol docs | Remove SmartDNS digest/YAML/ACK/activation fields as one versioned contract change. Preserve immutable per-Agent snapshots, monotonic generation, request identity, exact Mihomo digest, ACK/activation receipts, fail-closed behavior and revocation fencing. |
| SmartDNS commands | `agent_websocket.go`, `handlers.go`, store command helpers | Remove SmartDNS read/config/enable/routing commands and endpoints. Keep generic command delivery/ACK and Mihomo update commands. |
| Admin UI | `server/web/app.js`, `server/web/index.html`, `server/web/app.css` | Remove SmartDNS editor, status, controls, routing state, event handlers, display fields and fixtures. Keep the per-node Mihomo YAML editor and native DNS controls. |
| Documentation and scripts | `docs/*`, `scripts/*`, CI workflows | Remove active SmartDNS install/build/health/source-pin/documentation assumptions. Retain only historical migration notes where needed to explain upgrades. |

## 2. Persistence and migration constraints

- Existing migrations `00002_agent_apply_transactions.sql` and `00004_agent_apply_activation_receipts.sql` add SmartDNS digest columns to immutable Apply history.
- These migrations are already checksummed and applied migrations must not be edited or deleted.
- Removal must use a new forward-only migration. Before dropping any columns, inspect all SQL readers/writers, backup/restore paths, and supported Agent versions. If historical transaction rows or backups need the old columns, preserve them as deprecated history until a documented retention/compatibility policy allows removal.
- SmartDNS settings are stored in the generic settings table under keys such as `smartdns_config_*`, `smartdns_enabled_*`, and `smartdns_routing_config_*`. A migration must remove or quarantine these keys deliberately; generic settings and Agent configuration must remain intact.

## 3. Contract facts that must remain true

- The Master and Agent communicate over the authenticated Agent-initiated WebSocket.
- Apply is per Agent, immutable, generation-monotonic and digest-verified.
- ACK and activation receipt are separate durable transitions; duplicate exact messages are idempotent and conflicting/stale/cross-Agent messages fail closed.
- Agent authentication, registration, heartbeat, command ACK, revocation and reconnect semantics are not SmartDNS features and must remain.
- Mihomo owns proxy execution, TUN, routing and native DNS in the target design.
- Agent Bootstrap DNS is independent of SmartDNS and must not be removed or gated on a SmartDNS capability/readiness report.
- No global config is introduced; node configuration remains per Agent/node.

## 4. Safe implementation sequence

1. Freeze the current Master–Agent contract and add tests for the SmartDNS-free Mihomo payload, Bootstrap independence, and the existing Apply/ACK/activation invariants.
2. Define a new protocol schema/version in Master and Agent together. Do not silently stop sending fields while deployed Agents still require the old atomic SmartDNS pair.
3. Change Mihomo config generation to native DNS with explicit bootstrap resolvers and no 6053/6054 references; test DNS/TUN behavior and no resolver loops.
4. Remove SmartDNS runtime orchestration, status projection, commands, API endpoints and settings writes.
5. Add a forward-only migration and verify upgrade/backup/restore behavior against databases containing historical Apply rows and SmartDNS settings.
6. Remove frontend, docs, installer, image checks and CI references.
7. Extract modules incrementally, with compatibility facades and tests at each boundary.

## 5. Modularization guardrails

- `internal/domain`: domain types and invariants only.
- `internal/agent`: registration, authentication/revocation, heartbeat, WebSocket protocol and Apply use cases; depends on domain and repository/transport interfaces.
- `internal/mihomo`: YAML parse/validate/normalize, template, digest and kernel-update policy; no SmartDNS dependency.
- `internal/proxy`: proxy resources, node bindings and policy projection.
- `internal/monitoring`: telemetry aggregation and freshness semantics; reported telemetry must not be mislabeled as verified health.
- `internal/persistence/postgres`: repositories, migrations and transaction implementations.
- `internal/httpapi`: thin HTTP/WebSocket adapters, DTOs and middleware.
- `internal/platform`: process, filesystem, clock and other infrastructure adapters.
- `internal/app`: composition root only; avoid a second business-logic home.
- `web`: feature-grouped UI modules with a shared API/event client.

Dependencies point inward toward domain contracts. Avoid package cycles, broad rewrites, UI redesign, and simultaneous edits to the same files across parallel work.

## 6. Explicitly out of scope for deletion

- Mihomo DNS configuration and native DoH/DoT support.
- Agent Bootstrap DNS used to reach the Master before managed configuration is available.
- TUN, DNS hijack, proxy routing, proxy resource authorization and node-specific approved YAML.
- Agent registration/authentication, WebSocket transport, telemetry, command ACK, Apply generations, activation receipts and authorization revocation.
