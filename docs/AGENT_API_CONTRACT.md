# S5M Agent API contract (current implementation)

This document records the currently implemented controller/Agent contract and distinguishes reported status from verified health.

## Authentication and registration

- Controller UI API uses `Authorization: Bearer <user JWT>`.
- `POST /api/v1/agent/register` is the Agent registration endpoint.
- Newly provisioned Agents use a 16-character lowercase hexadecimal machine code. Existing bound Agents retain their previously persisted 11-character machine code across upgrades; the Agent must never silently change the identity associated with an issued dedicated credential.
- `GET /api/v1/agents` is an authenticated controller endpoint. It returns a map keyed by machine code. Each value contains `authorized` (boolean) and `last_seen` (Unix seconds). It must not return raw Agent credentials.

## Agent control-plane transport

- Initial registration remains HTTP: `POST /api/v1/agent/register`.
- After registration, the Agent performs a lightweight HTTP GET to `/api/v1/health` only to verify controller reachability. The HTTP response body is not used for Agent status, configuration, or commands; a reachable 4xx/5xx response still proves network connectivity.
- All Agent runtime traffic uses one Agent-initiated, authenticated persistent WebSocket at `GET /api/v1/agent/ws`: status/heartbeat telemetry, configuration hash checks and YAML delivery, command delivery, and command acknowledgements.
- The Agent must not fall back to HTTP heartbeat, configuration polling, command polling, or HTTP command ACK when WebSocket fails. It reconnects with exponential backoff capped at 60 seconds.
- The server validates the Agent bearer token at handshake and revalidates authorization for each message. A newer connection supersedes an older connection for the same machine code.
- The Agent UI reports the control plane as connected only after the Master has accepted, persisted, and acknowledged the first authenticated WebSocket heartbeat. A successful WebSocket upgrade or `welcome` frame alone is a pending connection, not an online state.
- Application messages are versioned JSON envelopes with request/command IDs. The server stores command results before clearing pending work; duplicate ACKs for the same completed command are idempotent.
- Telemetry frames are one-way stream messages and do not receive per-frame responses. Invalid telemetry is logged and discarded; it must never enqueue an unsolicited `error` frame that could be consumed as the response to a later heartbeat, config, or command exchange.
- HTTP Mihomo API requests to `127.0.0.1:8088` are local core operations, not Agent-to-controller transport. Never expose that local API beyond loopback.


## Runtime platform capabilities

- Authenticated Agent heartbeats report `runtime_platform` and `tun_supported` alongside OS and architecture. RouterOS reports capability schema v2 with `tun_backend=gvisor`, `tun_runtime_state=active|inactive`, `ipv6_supported`, and `ipv6_tun_address_present`.
- For RouterOS, `tun_supported=true` means the actual Mihomo-managed `mihomo-tun` interface is present, has the UP flag, and owns the expected IPv4 address `198.18.0.1/30`. The Agent does not create a second temporary kernel TUN device or use `/dev/net/tun` + `TUNSETIFF` as a proxy for the gVisor runtime.
- The controller accepts schema v2 only when platform, backend, runtime state, `tun_supported`, and IPv6 evidence are mutually consistent. Legacy snapshots without schema v2 retain the previous freshness/type checks for compatibility, but cannot authorize IPv6. Partial, stale, ambiguous, unknown, or contradictory reports fail closed.
- `ipv6_supported=true` is emitted only when the Agent verifies its generated RFC4193 ULA /64 address on the VETH, Mihomo gVisor TUN IPv6 address (`fdfe:dcba:9876:1::1/126`), LAN-ingress IPv6 policy rule, IPv6 default route through the TUN, and kernel IPv6 forwarding. The RouterOS installer separately owns the IPv6 LAN PBR, a local-prefix address list built from advertised bridge ULA/GUA prefixes, RDNSS, Agent egress/NAT66 and anti-bypass firewall rules.
- The controller uses the authenticated, persisted capability report to create a per-node runtime YAML projection. For RouterOS, it requires a fresh positive live-TUN report, forces `tun.enable=true`, `device=mihomo-tun`, `stack=gvisor`, disables automatic host-route/redirect installation, and directs UDP/TCP DNS hijack to the managed TUN. If the YAML requests IPv6, the controller additionally requires the complete schema-v2 IPv6 capability; otherwise it rejects Apply instead of silently projecting to IPv4-only. It does not rewrite the operator's saved node YAML.
- The Agent independently requires the same live managed gVisor interface before accepting a replacement RouterOS runtime configuration. IPv6 is retained only while the VETH/TUN/PBR/forwarding probe is healthy; a missing route, address or forwarding flag causes the configuration transaction to fail closed.
- RouterOS dual-stack DNS uses the Agent's ULA listener via Router Advertisements (RDNSS) and a dual-stack wildcard DNS listener. IPv4 DHCP DNS remains `192.168.16.254`.
- The exact controller-delivered YAML bytes remain the source for the WebSocket configuration SHA-256 acknowledgement. The runtime policy must be idempotent so the Agent's local guard does not cause an endless config-sync loop.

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

## UI behavior

The machine-code page uses the existing `s5m_next_token` browser storage key and sends the Bearer token to the authenticated endpoint. Agent online status must be based on the controller's persisted timestamp of the latest authenticated WebSocket heartbeat, not on configuration requests or the last config pull. Configuration retrieval is a separate operation and must never refresh the Agent heartbeat timestamp.

The Master does not manage, configure, gate on, or expose SmartDNS runtime state. Legacy SmartDNS heartbeat fields are discarded. The Apply contract is V2-only: each immutable transaction contains the Mihomo YAML snapshot and SHA-256, with durable ACK and post-readiness activation receipts. Migration 00011 terminalizes unresolved V1 transactions; migration 00012 removes the V1 protocol discriminator and SmartDNS/ingress-specific payload and digest columns. Agent Bootstrap DNS remains independent, while runtime DNS policy is expressed through Mihomo-native DNS configuration.


## Complete per-Agent Mihomo configuration and kernel update workflow

- `GET/PUT /api/v1/nodes/{code}/config` stores and retrieves a complete node-specific Mihomo YAML draft. The editor exposes the full YAML plus quick controls for `tun.enable`, `dns.enable`, and `dns.nameserver`.
- Saving a node YAML validates and persists the draft only; it does not create an Apply transaction or generation. The node configuration page has a separate **应用配置** action. That action validates the saved draft against the current Agent runtime capabilities and active proxy bindings, then creates one immutable per-Agent snapshot with request ID, generation, SHA-256, and authorization revision.
- Agent `config.request` is read-only with respect to Apply creation: it redelivers only the exact pending snapshot for the matching request ID, reports the active generation unchanged when the local digest matches, or returns typed `config.not_approved`. It never creates a new generation or applies a saved draft implicitly.
- Agent replaces its local configuration only after size limits, YAML parsing, non-empty secret, correctly shaped `tun`/`dns` blocks, and local Mihomo `-t` validation. It retains the previous file and attempts rollback if reload fails.
- Proxy authorization, shared routing, or proxy-mode changes recompute a per-Agent candidate and mark an existing approved YAML as `needs_review`; they never overwrite the approved YAML or auto-Apply it. The administrator must review, save, and separately Apply the complete node YAML to clear the review gate. First registration may still create an initial baseline.
- An administrator can queue a per-Agent Mihomo update with a version tag and SHA-256 of the matching official GitHub release `.gz` asset. Agent downloads only from the official MetaCubeX/Mihomo release URL, verifies the supplied digest, tests the binary and current config, replaces the binary, requests Mihomo restart, and polls the local `/version` API for up to 30 seconds. Because Mihomo can replace its own process with `exec` and close the HTTP connection before a response reaches Agent, a restart-request transport error is not treated as proof of failure: Agent always checks the live version first. It removes the old kernel backup only after the running API reports the requested version; failed health checks trigger restoration of the old binary and a restart attempt. The command result reports success/failure. If the container restarts while an upgrade is incomplete, `entrypoint.sh` detects the leftover `.previous` backup and restores the old kernel before launching Mihomo.
- The SHA-256 is for the compressed release asset and must match the Agent architecture: amd64 uses `mihomo-linux-amd64-compatible-<version>.gz`; arm64 uses `mihomo-linux-arm64-<version>.gz`. Never use a checksum for another architecture or asset.
- Kernel update commands require a dedicated Agent JWT and an authenticated controller administrator. Pending commands are acknowledged and retained as the latest result in the controller's Agent list.
