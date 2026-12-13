# Agent authorization revocation protocol v2

Status: normative contract proposal for the coordinated Master/Agent implementation.
Owner: `Tony855/S5M-Master` control plane.
Agent implementation owner: `Tony855/S5M-Agent-SmartDNS`.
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

## 6. Data-plane isolation evidence

Process absence alone is insufficient. Evidence must be runtime-capability aware and include successful checks for:

- Mihomo and SmartDNS process identity (including command line);
- owned listening sockets/ports and listeners bound to wildcard addresses;
- TUN interfaces and associated routes;
- DNS interception / redirect rules;
- policy routing rules and routes;
- nftables and iptables rules/chains affecting forwarding or redirection;
- residual forwarding paths and service supervisor restart state.

The probe set must be explicit for SmartDNS, No-SmartDNS and RouterOS. A capability not present in an image is reported as `not_applicable` with the detected capability manifest; a failed or uninspectable required probe is not isolated. Evidence includes probe name, result, capability, timestamp and bounded diagnostic code, but no secrets.

The currently implemented protocol-v2 evidence proves that the Mihomo/SmartDNS services and processes have stopped, records the Agent-container network namespace scope, verifies absence of the configured Mihomo TUN interface and its IPv4/IPv6 routes, and checks that every listener port declared by the active Mihomo and SmartDNS configurations is absent from the Agent namespace's TCP/UDP listening sockets. The configured port list is canonical (sorted, unique, bounded) and included in the evidence digest; an unavailable socket probe fails closed. This still does **not** prove DNS redirect/interception rules, policy-routing rules, nftables/iptables state, residual forwarding paths, or host-owned ingress resources. Mihomo `auto-redirect` remains rejected fail-closed because its firewall state is not yet inspected. Therefore this evidence subset does not satisfy the full Phase 3 isolation acceptance gate; additional capability-aware probes and tests remain required.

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
8. process, listener, TUN, DNS, policy-route and firewall isolation on SmartDNS, No-SmartDNS and RouterOS;
9. PostgreSQL 17 interrupted migration retry and documented forward-recovery/backup-restore path;
10. mixed-version compatibility fixtures and explicit fail-closed behavior for unsupported protocol versions.

## 9. Merge gates

- Keep the broad legacy PRs Draft until their files and workflows are split by repository ownership.
- Merge the Master control-plane implementation first only after its exact-head tests and PG17 acceptance pass.
- Rebase and validate the Agent implementation against the merged Master contract; merge Agent only after paired runtime acceptance passes.
- Any failed gate blocks the next repository merge.
- CI success alone is not cross-repository acceptance.
- Production deployment and image publication require separate explicit approval.
