> **实施状态说明**：本文最初按 Agent 独立维护的边界编写；该边界已被后续迁回决策取代。当前 Agent 源码、部署、CI 和镜像均归 `S5M-Master/agent`。本文中“Agent independently maintained”及旧双仓库实施步骤均为历史方案，不得覆盖当前架构。SmartDNS 活动运行能力和 Apply V1 已退役；仅保留有明确升级用途的旧数据兼容读取/清理逻辑。

# S5M-Master Modular Architecture and SmartDNS Removal Plan

## Goal

Refactor S5M-Master in the same repository while removing the SmartDNS product capability completely. The supported runtime product is:

- Master control plane
- Agent control/communication contract
- Mihomo proxy kernel and its native DNS capabilities

This is a modularization of the existing control plane, not a new microservice split. Keep the current deployment model, PostgreSQL ownership, Agent-initiated WebSocket transport, per-node configuration ownership, and Mihomo runtime behavior unless a separately tested change is required.

## Non-negotiable boundaries

1. Master owns identity, authorization, node lifecycle, desired state, orchestration, audit, and persistence.
2. Agent is an independently maintained execution plane. Master owns only its protocol contract and control-plane orchestration; it must not embed Agent runtime implementation or image build logic.
3. Mihomo owns proxy execution, TUN, routing, and its native DNS configuration. Master validates and stores complete per-node Mihomo configuration but does not introduce a second DNS runtime.
4. Bootstrap DNS needed by the Agent to reach Master remains. It is not a SmartDNS service and must not be coupled to SmartDNS readiness.
5. Preserve authenticated WebSocket transport, immutable per-Agent Apply snapshots, generation monotonicity, ACK/activation receipts, revocation isolation, and fail-closed semantics.
6. Do not introduce global configuration or proxy many-to-many associations.
7. Keep the current public API and persisted data compatible where possible. Any unavoidable protocol/schema break must have an explicit migration and paired Agent compatibility plan.

## Target Go package boundaries

The current `server/internal/app` package is a large mixed-responsibility package. Extract responsibilities incrementally into cohesive packages. Keep `internal/app` temporarily as the composition root and compatibility facade while callers migrate; do not move every file in one high-risk operation.

- `internal/domain`: stable domain types, identifiers, state enums, validation primitives, and domain errors. No HTTP, SQL, filesystem, or Mihomo process dependencies.
- `internal/agent`: Agent identity lifecycle, registration, authorization/revocation use cases, heartbeat/status processing, WebSocket protocol envelopes, Apply transaction orchestration, command/ACK handling. Depends on domain and repository/service interfaces, not concrete PostgreSQL or HTTP handlers.
- `internal/mihomo`: Mihomo YAML parsing, validation, normalization, template generation, config digesting, local Mihomo API/update orchestration. No SmartDNS types, fields, processes, probes, or dual-config transaction logic.
- `internal/proxy`: proxy resource validation/import, node-proxy bindings, policy projection, and proxy-related use cases. No SmartDNS runtime ownership.
- `internal/monitoring`: overview and traffic telemetry aggregation; distinguish reported signals from verified health.
- `internal/persistence/postgres`: PostgreSQL repositories, migrations, transaction implementations, backup/restore adapters. It implements interfaces consumed by use cases; business rules must not live in SQL adapters.
- `internal/httpapi`: HTTP routing, authentication middleware, request/response DTOs, handler adapters, and WebSocket transport adapters. Handlers should be thin and delegate to use cases.
- `internal/platform`: external process execution, filesystem, clock, ID generation, download allowlists, and other infrastructure adapters.
- `internal/app`: dependency wiring, lifecycle startup/shutdown, configuration loading, and compatibility facade only.
- `web`: browser UI grouped by feature (agents, nodes, proxies, mihomo configuration, monitoring, account/auth) with shared API client, state, and components. Avoid one monolithic feature script; preserve current visual design unless required to remove SmartDNS controls.

Dependency direction:

```
httpapi ───────┐
               v
          application/use cases ─────> domain
               ^       ^
               |       |
       persistence   platform
       (Postgres)    (OS/process/filesystem)

agent / mihomo / proxy / monitoring are cohesive feature packages.
They depend on domain and narrow interfaces; they must not import httpapi or concrete persistence.
app is the composition root that wires adapters and use cases.
```

Avoid creating packages solely to mirror directory names. Extract only when a boundary has a clear owner, stable API, and tests.

## SmartDNS removal scope

Remove SmartDNS-specific runtime concepts from the current Master product contract:

- Remove SmartDNS config generation, validation, snapshots, ingress readiness, routing, Mihomo coupling, and dedicated guards.
- Remove SmartDNS settings, runtime capability projection, status/health UI, API surface, and new Apply payload fields.
- Apply is V2-only: immutable transactions contain only the Mihomo YAML snapshot and digest, with durable ACK and activation receipts. Migration 00011 terminalizes unresolved V1 work; migration 00012 removes all V1-specific Apply protocol, SmartDNS, and ingress-contract columns. No V1 Apply replay or receipt-validation path remains.
- Remove obsolete Master SmartDNS settings, stale pending SmartDNS commands, and persisted SmartDNS-only telemetry through forward-only migrations.
- Remove SmartDNS UI controls, health summaries, status labels, frontend state, fixtures, tests, examples, installer/source-pin checks, and obsolete integration documents.

Retain generic Mihomo-native DNS configuration and validation, Agent Bootstrap DNS, and Master host DNS/network requirements. Search for semantic dependencies, not only the literal string `smartdns`.

## Migration strategy

Work in dependency-ordered batches on the dedicated refactor branch. Batch related removals and tests into coherent commits; run CI after a meaningful batch rather than after every file:

1. Establish architecture and contract tests; inventory all SmartDNS references and classify each as removable, generic DNS, Agent bootstrap, Mihomo DNS, or historical migration data.
2. Remove SmartDNS from the Master-Agent wire contract and Apply transaction model. The supported Apply contract is V2-only; the Agent must send only Mihomo policy digests in ACK and activation receipts.
3. Remove SmartDNS business logic and capability/status projection; preserve generic Mihomo DNS and Bootstrap DNS.
4. Use forward-only PostgreSQL migrations: first terminalize unresolved V1 Apply transactions with fail-closed outcomes, then drop V1-only protocol, SmartDNS, and ingress-contract columns while retaining generic transaction audit history.
5. Remove SmartDNS UI, frontend state, fixtures, docs, installer and CI references.
6. Extract pure Mihomo config logic and domain primitives into packages with focused unit tests.
7. Extract Agent protocol/use cases and repository interfaces; keep WebSocket/HTTP handlers thin.
8. Extract proxy, monitoring, persistence and platform adapters in dependency order.
9. Run full Go tests, PostgreSQL integration tests, frontend contract tests, installer validation, docs validation, static analysis, and race tests where supported.
10. Open a PR with migration notes, compatibility matrix, package dependency map, removed capability inventory, and CI evidence.

## Execution status and acceptance criteria

Completed on this branch:

- [x] Removed Master SmartDNS generation, ingress, routing, readiness, settings/API, capability projection, and runtime UI.
- [x] Removed obsolete Master SmartDNS fixtures, examples, tests, source-pin checks, and integration documentation.
- [x] Added forward-only PostgreSQL cleanup for obsolete SmartDNS settings, pending commands, and persisted telemetry.
- [x] Added Mihomo-native encrypted DNS policy in `internal/mihomodns`, including fail-closed behavior when no authorized proxy group exists.
- [x] Removed Apply protocol-version negotiation and all V1 SmartDNS/ingress payload and receipt compatibility paths.
- [x] Added migration 00011 to terminalize unresolved V1 work and migration 00012 to drop V1-only Apply columns.
- [ ] Latest Installer Validation (including Go tests and PostgreSQL 17 test path) and Documentation validation must be confirmed against the current PR head; earlier validation at `1332043366c645b4e46e12b03ee6d62c1f748e58` is historical and does not certify later commits.

Remaining modularization beyond this SmartDNS-removal batch is intentionally separate work: extracting the wider Agent, proxy, monitoring, persistence, HTTP API, and platform boundaries must not be conflated with this removal PR.

Acceptance criteria:

- No active SmartDNS runtime, API, protocol payload, Apply V1 compatibility path, database setting, UI, deployment, or CI dependency remains in Master. Generic immutable Apply receipts and authorization fencing remain.
- No accidental removal of Agent Bootstrap DNS or Mihomo-native DNS/TUN/routing functionality.
- Agent registration, authorization, revocation, WebSocket reconnect, command delivery, immutable Apply, ACK/activation receipts, and fail-closed behavior pass regression tests.
- Existing PostgreSQL installations upgrade safely; migrations are forward-only and tested from the current schema.
- Packages have one-way dependency direction; no import cycles; HTTP handlers and SQL adapters do not own business policy.
- Existing installation and upgrade workflows continue to work.
- Changes are delivered as small CI-verified commits and merged sequentially; do not repeatedly rerun successful main-branch CI.
