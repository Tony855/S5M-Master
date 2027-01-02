# Agent authorization revocation protocol v2

Status: normative contract proposal for the coordinated Master/Agent implementation.
Owner: `Tony855/S5M-Master` control plane.
Agent implementation owner: `Tony855/S5M-Master/agent`.
This document is the single protocol source of truth. The Agent repository must link to it rather than maintain a second normative copy.

## 1. Responsibility boundary

- **Master control plane** owns Agent identity records, proxy grants, authorization revisions, revoke epochs, revocation outbox and leases, Apply transactions, and one-time Fence-clear authorization records.
- **Agent execution plane** owns its locally persisted stable identity, event validation, durable Fence state, data-plane shutdown/isolation, isolation evidence, and consumption of a valid Fence-clear authorization.
- **Shared contract** is limited to wire schemas, version negotiation, compatibility fixtures, and conformance tests. Neither repository may copy the other's production business implementation.
- Master CI must not become the source or publisher of Agent runtime images. Agent CI may compile a compatibility fixture only; it must not ship a second Master control plane.

## 2. Version and identity tuple

The v2 protocol version is explicit and mandatory. A v2 event and every receipt/clear authorization bind this tuple:

| Field | Meaning | Validation |
|---|---|---|
| `protocol_version` | Wire contract version | Exactly `2` |
| `event_id` | Immutable UUID for one revoke event | Valid UUID; immutable across retries |
| `agent_id` | Stable Master Agent UUID | Must equal locally persisted Agent UUID |
| `machine_code` | Stable device binding | Exact match with locally persisted value |
| `authorization_revision` | Monotonic grant-set revision | Positive; never decreases |
| `revoke_epoch` | Monotonic revoke generation for this Agent | Positive; never decreases |
| `lease_token` | Current delivery lease credential | Bound to event and Agent; expires |
| `lease_expires_at` | Lease deadline | RFC3339 UTC; checked against trusted local time |

The stable local Agent identity must be provisioned during authenticated registration and stored independently from mutable runtime configuration. An event is rejected before any state change if any identity tuple member differs. A syntactically valid UUID is not proof of identity.

The event's revoked proxy IDs are a canonical, strictly increasing, duplicate-free list. Empty lists are represented as `[]`, not `null`.

## 3. Revocation event and receipt

A revoke event carries the tuple above plus `event_type=authorization_revoked` and the immutable revoked-proxy snapshot. Retries reuse the same event ID and tuple; only lease metadata may be renewed by Master.

An isolation receipt carries:
- `protocol_version=2`;
- the exact event/Agent/machine/revision/epoch tuple;
- the exact lease token accepted for this delivery;
- `isolated=true` only after all required probes pass;
- a SHA-256 digest of canonical, versioned evidence.

Master validates receipt identity, current lease, event state, the structured evidence schema and the SHA-256 recomputed from the canonical evidence payload before recording the ACK. A digest proves payload integrity, not that the underlying machine state is safe; the Agent evidence probes and acceptance tests remain mandatory.

## 4. Durable Agent Fence state

The authoritative local state is one atomically replaced, fsynced record (one file, not independent fence and lifecycle files):

- schema version;
- stable `agent_id` and `machine_code`;
- active Fence tuple: event ID, authorization revision, revoke epoch, revoked proxy IDs;
- monotonic clear watermark: highest cleared revoke epoch, event ID, authorization revision and clear-authorization ID.

The state file is mode `0600`, its parent directory is mode `0700`, and reads reject symlinks, non-regular files, duplicate/unknown JSON members, trailing data, invalid permissions and malformed fields. Atomic replacement includes file fsync, rename and directory fsync.

Fence writes are monotonic and idempotent. Lower epochs, conflicting event IDs at the same epoch, identity mismatch, and a state transition that would move the clear watermark backwards are rejected. Corrupt or missing state after a known registration/revocation fails closed.

## 5. Fence-clear authorization

A Fence can be cleared only by a dedicated Master-issued, one-time authorization delivered over the authenticated Agent control channel. It is not an Apply ACK, Activated message, recovery-ticket ACK, ordinary configuration update, or a generic registration response.

The authorization must bind:
- a unique `clear_authorization_id`;
- stable Agent ID and machine code;
- the exact currently active Fence event ID, revoke epoch and authorization revision being superseded;
- the current Master authorization revision and current grant-set digest;
- the exact successfully committed Apply transaction ID and generation;
- issue and expiry timestamps.

Master creates this authorization in the same serializable transaction that locks the Agent identity, current grants, authorization revision, revoke state/outbox tuple, and Apply transaction. The transaction must prove the current grant set and Apply generation correspond to the same latest authorization revision and that the named Fence is the latest revoke tuple. It persists a one-time authorization record and an outbox delivery intent.

Agent verifies the authenticated sender, local identity, exact active Fence tuple, Apply transaction/generation and expiry. It then atomically updates the single durable state record: remove the active Fence and advance the clear watermark to the exact superseded tuple and clear-authorization ID. Replays, expired authorizations, mismatched tuples, and already-consumed IDs are rejected. A crash must leave either the old active Fence or the fully persisted cleared state; never an ambiguous partially cleared state.

Master marks the one-time authorization consumed only after an authenticated Agent acknowledgement for that exact authorization ID. Lost ACKs are replay-safe; they never cause a different Fence to be cleared.

## 6. Data-plane isolation evidence and platform scope

Process absence alone is insufficient. Evidence is capability-aware: only probes supported by the selected runtime are required, and a required probe that cannot be executed or interpreted must fail closed.

### Linux Docker Agent

The Linux Docker acceptance boundary has two distinct layers:

1. **Agent container namespace:** Mihomo process/service shutdown, configured listener sockets, and enabled TUN interface/routes.
2. **Linux Docker host:** published-port exposure, host ingress, forwarding, DNS interception/redirect, policy routing, nftables/iptables state, residual forwarding paths, and persistence across service restart/reboot.

The currently implemented protocol-v2 evidence proves only the first layer. It records the Agent-container network namespace scope, verifies absence of the configured Mihomo TUN interface and its IPv4/IPv6 routes, and checks that every listener port declared by the active Mihomo configuration is absent from the Agent namespace's TCP/UDP listening sockets. The configured port list is canonical (sorted, unique, bounded) and included in the evidence digest; an unavailable socket probe fails closed.

The second, Linux-host layer is **not currently implemented by the deployment scripts or an in-repository Host ingress controller**. The existing receipt therefore does not prove Linux host firewall state, Docker host port publication restrictions, DNS interception, policy routing, nftables/iptables rules, residual host forwarding, or persistent host firewall service state. Linux Docker Agent does not yet satisfy complete host-network isolation or the full Phase 3 isolation acceptance gate. Mihomo `auto-redirect` remains rejected fail-closed when its firewall ownership cannot be inspected.

### RouterOS Agent

RouterOS is a separate runtime target and is **excluded from the Linux Docker host-isolation layer**. Do not require Linux Docker host ingress, Linux nftables/iptables, Linux host firewall timers, or Linux physical-capture/HMAC evidence for RouterOS.

RouterOS revocation acceptance remains responsible for the RouterOS-supported Agent/Mihomo process lifecycle and configured listener shutdown, plus only the network capabilities actually enabled and supported by the RouterOS target. The RouterOS target now enables a managed Mihomo gVisor TUN, but forces Mihomo auto-route/auto-redirect off and does not use the Linux Docker host-isolation layer. RouterOS revocation acceptance must account for stopping the Mihomo service/TUN interface and removing any RouterOS/Agent-owned steering rules that are introduced; Linux host-firewall probes must not be imposed on RouterOS. This exclusion does not bypass the shared authorization Fence, event identity, durable state, receipt integrity, or fail-closed behavior for required RouterOS probes.

## 7. Lease, retry and replay rules

- Outbox delivery is at-least-once; event identity and tuple remain immutable.
- An expired lease may be reclaimed with a new lease token; an old token cannot ACK a new lease.
- Duplicate event delivery is idempotent and must return the same durable Fence state.
- Older events cannot overwrite newer Fence state.
- The Agent's operational control-plane credential remains valid while a grant revocation is pending. Revoking a proxy grant must not delete or disable the Agent identity credential needed to receive the event and return its isolation receipt.
- The control channel remains available in Locked state for heartbeat, receipt replay and a higher-generation repair.
- Do not add a separate recovery bearer, recovery-ticket database, recovery polling endpoint or second transport. Offline delivery is handled by the existing authenticated control channel and durable Outbox retry.
- A stale Apply may not activate a revoked grant set or clear any Fence.

## 8. Required paired acceptance

Run against exact paired Master and Agent commit SHAs and PostgreSQL 17:

1. grant, revision increment, revoke outbox creation and lease claim;
2. exact identity match and each identity-mismatch rejection;
3. duplicate event, stale event, conflicting same-epoch event and expired lease;
4. offline Agent reconnect, lease renewal, lost ACK and receipt replay;
5. Apply/Revoke races in both commit orders under concurrency pressure;
6. stale Apply rejection and exact one-time Fence-clear authorization;
7. clear authorization replay, expiry, tuple mismatch and crash injection at every durable-write boundary;
8. **Linux Docker:** Agent namespace probes plus host published-port, firewall, forwarding, DNS/policy-route and persistence isolation; **RouterOS:** RouterOS-supported process/listener lifecycle and enabled-capability probes only, with no Linux Host ingress acceptance requirement;
9. PostgreSQL 17 interrupted migration retry and documented forward-recovery/backup-restore path;
10. mixed-version compatibility fixtures and explicit fail-closed behavior for unsupported protocol versions.

## 9. Merge gates

- Keep the broad legacy PRs Draft until their files and workflows are split by repository ownership.
- Merge the Master control-plane implementation first only after its exact-head tests and PG17 acceptance pass.
- Rebase and validate the Agent implementation against the merged Master contract; merge Agent only after paired runtime acceptance passes.
- Any failed gate blocks the next repository merge.
- CI success alone is not cross-repository acceptance.
- Production deployment and image publication require separate explicit approval.
