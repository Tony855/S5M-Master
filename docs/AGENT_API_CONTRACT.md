# S5M Agent API contract (current implementation)

This document records the currently implemented controller/Agent contract and distinguishes reported status from verified health.

## Authentication and registration

- Controller UI API uses `Authorization: Bearer <user JWT>`.
- `POST /api/v1/agent/register` is the Agent registration endpoint.
- `GET /api/v1/agents` is an authenticated controller endpoint. It returns a map keyed by machine code. Each value contains `authorized` (boolean) and `last_seen` (Unix seconds). It must not return raw Agent credentials.

## Agent control-plane transport

- Initial registration remains HTTP: `POST /api/v1/agent/register`.
- After registration, the Agent performs a lightweight HTTP GET to `/api/v1/health` only to verify controller reachability. The HTTP response body is not used for Agent status, configuration, or commands; a reachable 4xx/5xx response still proves network connectivity.
- All Agent runtime traffic uses one Agent-initiated, authenticated persistent WebSocket at `GET /api/v1/agent/ws`: status/heartbeat telemetry, configuration hash checks and YAML delivery, command delivery, and command acknowledgements.
- The Agent must not fall back to HTTP heartbeat, configuration polling, command polling, or HTTP command ACK when WebSocket fails. It reconnects with exponential backoff capped at 60 seconds.
- The server validates the Agent bearer token at handshake and revalidates authorization for each message. A newer connection supersedes an older connection for the same machine code.
- Application messages are versioned JSON envelopes with request/command IDs. The server stores command results before clearing pending work; duplicate ACKs for the same completed command are idempotent.
- HTTP Mihomo API requests to `127.0.0.1:8088` are local core operations, not Agent-to-controller transport. Never expose that local API beyond loopback.


## Runtime platform capabilities

- Authenticated Agent heartbeats report `runtime_platform` and `tun_supported` alongside the existing OS and architecture fields.
- The RouterOS image reports `runtime_platform=routeros_container` and `tun_supported=false`; a normal Linux Agent container reports `linux_container` and `tun_supported=true`.
- The controller uses the authenticated, persisted capability report to create a per-node runtime YAML projection. For RouterOS, it forces `tun.enable=false` and removes TUN host-routing/DNS interception options without rewriting the operator's saved node YAML.
- The Agent independently enforces the same RouterOS policy before validation, persistence, and Mihomo reload. This defense-in-depth means a controller regression cannot enable TUN in the RouterOS container.
- When either runtime capability field is present, the Master accepts only a fresh server-stamped heartbeat snapshot with canonical, duplicate-free JSON member names and a consistent `runtime_platform` / `tun_supported` pair; partial, stale, ambiguous, unknown, or contradictory reports fail closed. Legacy Linux heartbeats that predate both fields remain compatible; the RouterOS Agent's local transaction guard remains authoritative and independently forces TUN off.
- The exact controller-delivered YAML bytes remain the source for the WebSocket configuration SHA-256 acknowledgement. The runtime policy must be idempotent so the Agent's local guard does not cause an endless config-sync loop.
- Missing or inconsistent RouterOS capability fields fail closed at delivery; the controller must not silently send a TUN-enabled configuration to a node that identifies itself as RouterOS.

## Current limitations

- `last_seen` records successful authenticated Agent communication. A recent timestamp alone does not prove the Agent process or Mihomo is healthy.
- The Agent downloads and applies the complete node-specific Mihomo YAML, including TUN, DNS, ports, proxies and rules. The controller stores a desired-config SHA-256; the Agent reports the hash of its local config so the UI can show whether the desired configuration has been applied.
- A node without a saved custom YAML receives a generated full configuration when its editor is first opened.
- During a config change, the Agent authenticates the reload request with the currently running Mihomo secret from the previous config when available. This permits the new YAML to rotate the secret without locking out the reload request.
- Controller overview/traffic and controller-side Mihomo update handlers still operate on the controller host's local Mihomo. Per-Agent kernel upgrades use the authenticated command/acknowledgement workflow described below.
- Agent status combines authenticated heartbeats with reported local Mihomo API probes; a heartbeat alone does not prove all subsystems are healthy. The reported `mihomo_healthy` field means the Agent's local API probe succeeded, not that every proxy route or upstream is reachable.

## Unified data/config directory

- Agent uses `MIHOMO_HOME` as the single Mihomo data directory; it defaults to `/data`, and the main config is always `${MIHOMO_HOME}/config.yaml`.
- Controller stores application backups under `S5M_BACKUP`; PostgreSQL stores per-Agent policy YAML and immutable Apply history through `S5M_DATABASE_URL` and `S5M_DATABASE_ADMIN_URL`. The controller no longer owns a global Mihomo `config.yaml` and no longer uses `S5M_CONFIG` or `MIHOMO_CONFIG_PATH`. Each Agent manages its own Mihomo configuration under `MIHOMO_HOME`. The retired `S5M_DB` SQLite path is unsupported.
- `/data/s5m-next/config.yaml` is not an active default path. The Agent entrypoint only checks it for a one-time migration when the new `/data/config.yaml` does not exist.

## UI behavior

The machine-code page uses the existing `s5m_next_token` browser storage key and sends the Bearer token to the authenticated endpoint. Agent online status must be based on the controller's persisted timestamp of the latest authenticated WebSocket heartbeat, not on configuration requests or the last config pull. Configuration retrieval is a separate operation and must never refresh the Agent heartbeat timestamp.

The combined Agent + SmartDNS image healthcheck verifies the Agent HTTP API, Mihomo process, and SmartDNS process. The Agent heartbeat reports SmartDNS binary availability, process state, version, config SHA-256, and a real local DNS probe. A missing/non-executable SmartDNS binary and config/version/process/probe failures must produce an actionable `smartdns_last_error`; a running process alone does not imply DNS health.


## Complete per-Agent Mihomo configuration and kernel update workflow

- `GET/PUT /api/v1/nodes/{code}/config` stores and retrieves a complete node-specific Mihomo YAML. The editor exposes the full YAML plus quick controls for `tun.enable`, `dns.enable`, and `dns.nameserver`.
- Agent pulls the full YAML and validates size limits, YAML parsing, non-empty secret, correctly shaped `tun`/`dns` blocks, and local Mihomo `-t` before applying. If live apply, reload, or readiness validation fails, Agent stops the transaction, preserves the candidate/partial state and diagnostics, records a terminal failed Apply receipt, and remains Locked; it never restores the previous file or automatically reloads an older configuration. A repair must be delivered as a new higher-generation Apply.
- Proxy authorization, shared routing, or proxy-mode changes recompute a per-Agent candidate and mark an existing approved YAML as `needs_review`; they never overwrite the approved YAML or auto-Apply it. The administrator must review and explicitly save the complete node YAML to clear the review gate. First registration may still create an initial baseline.
- An administrator can queue a per-Agent Mihomo update with a version tag and SHA-256 of the matching official GitHub release `.gz` asset. Agent downloads only from the official MetaCubeX/Mihomo release URL, verifies the supplied digest, tests the candidate binary and current config, atomically installs the candidate, requests Mihomo restart, and polls the local `/version` API for up to 30 seconds. Because Mihomo can replace its own process with `exec` and close the HTTP connection before a response reaches Agent, a restart-request transport error is not treated as proof of failure: Agent checks the live version first. If installation, restart, or version verification fails, Agent reports the exact failed stage and preserves the candidate/diagnostics; it does not restore an older binary. A restart with an incomplete update must remain not-ready rather than silently restoring a `.previous` kernel.
- The SHA-256 is for the compressed release asset and must match the Agent architecture: amd64 uses `mihomo-linux-amd64-compatible-<version>.gz`; arm64 uses `mihomo-linux-arm64-<version>.gz`. Never use a checksum for another architecture or asset.
- Kernel update commands require a dedicated Agent JWT and an authenticated controller administrator. Pending commands are acknowledged and retained as the latest result in the controller's Agent list.
