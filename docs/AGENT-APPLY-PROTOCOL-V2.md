# Agent Apply Protocol v2 (Master contract)

This document defines the S5M-Master controller's current Mihomo-only Apply wire contract. Apply has no protocol negotiation and no legacy V1 payload path.

## Identity and target binding

- The authenticated WebSocket credential resolves to exactly one stable Agent identity (`agent_id`); `machine_code` is a compatibility/display key, not an operator-selectable Apply target.
- A policy draft and every Apply transaction belong to exactly one Agent identity.
- The authenticated session identity is authoritative. A payload cannot nominate another target.
- Batch Apply creates an independent transaction, generation, request ID, and immutable payload snapshot for each Agent.

## Explicit administrator Apply boundary

- Saving or editing a node configuration persists only its per-Agent draft. It does not allocate a generation or create an Apply transaction.
- The administrator's separate **应用配置** action is the only path that calls the snapshot-creation operation. It validates the current authorization revision and stores the exact Mihomo YAML, request ID, generation, digest, and authorization revision.
- Candidate construction captures the Agent authorization revision before reading active proxy bindings. PostgreSQL checks that revision again while locking the stable Agent identity; a concurrent authorization change rejects the candidate instead of binding stale YAML to a newer revision.
- Agent `config.request` never creates a transaction. It can redeliver the exact pending snapshot only for the same request ID, return `config.unchanged` for the exact active digest, or return `config.not_approved` when no approved snapshot is available.
- `config.not_approved` includes the request `id`, a machine-readable `code`, and a bounded `message`. The Agent keeps Bootstrap Direct or its existing active generation and waits for an administrator-approved Apply.

## Master to Agent: `config.sync`

Required fields:

| Field | Type | Meaning |
|---|---|---|
| `type` | string | `config.sync` |
| `id` | string | Unique request/transaction ID |
| `config_generation` | uint64 | Strictly increasing generation for this Agent |
| `sha256` | lowercase hex SHA-256 | Digest of the exact Mihomo YAML bytes |
| `yaml` | string | Exact Mihomo YAML bytes represented as UTF-8 |

The payload contains only the complete Mihomo YAML snapshot and its digest. There are no optional SmartDNS payloads, per-client DNS ingress contracts, or Apply protocol-version negotiation fields.

Reject empty IDs, zero generations, malformed digests, missing or oversized payloads, and any payload whose digest does not match its exact bytes.

## Durable transaction and generation rules

Before delivery, Master persists an immutable snapshot bound to the authenticated Agent identity, request ID, generation, policy digest, and authorization revision.

- A generation must be strictly greater than the last issued generation for that Agent.
- A failed, expired, or interrupted generation is never reused.
- Idempotent retries reuse the exact request ID, generation, and snapshot; they do not create a different payload under an existing transaction identity.
- Registration state and current authorization revision are checked before delivery and when accepting receipts.
- Authorization revocation fencing remains independent of Apply payload format.

## Agent to Master: `config.ack`

Required fields:

| Field | Type | Meaning |
|---|---|---|
| `type` | string | `config.ack` |
| `id` | string | Exact transaction ID |
| `config_generation` | uint64 | Exact generation received |
| `apply_state` | enum | `applied`, `failed`, or `unchanged` |
| `applied_sha256` | string | Actual local Mihomo digest; empty on failure when unavailable |
| `rollback_state` | enum | `none` on success; `not_attempted` on fail-stop failure |
| `message` | string | Bounded, sanitized diagnostic |

Master authenticates the socket identity and matches the exact pending Agent, request ID, generation, and Mihomo digest before persisting the ACK transactionally. Duplicate ACKs are idempotent only when every immutable result field matches. Conflicting, stale, future, replayed, or cross-Agent ACKs are rejected and audited.

## Master response: `config.acknowledged`

Master responds only after durable ACK persistence:

- `type`: `config.acknowledged`
- `id`: exact request ID
- `config_generation`: exact generation
- `ok`: boolean
- `message`: bounded diagnostic

A missing or invalid response leaves the transaction pending for exact retry after reconnect. It must not silently mark the policy Managed.

## Agent to Master: `config.activated`

After the acknowledged generation has been durably activated as Managed and runtime readiness gates still pass, the Agent sends:

| Field | Type | Meaning |
|---|---|---|
| `type` | string | `config.activated` |
| `id` | string | Exact request ID |
| `config_generation` | uint64 | Exact activated generation |
| `applied_sha256` | lowercase hex SHA-256 | Exact active Mihomo digest |

The receipt is sent only after local activation is durably recorded. It cannot substitute for `config.ack` or advance a pending or failed Apply. Master verifies the authenticated Agent identity, request ID, generation, digest, and prior acknowledged state. Exact duplicates are idempotent; stale, replayed, cross-Agent, wrong-digest, and out-of-order receipts are rejected.

## Master response: `config.activated.acknowledged`

Master responds only after persisting the activation receipt:

- `type`: `config.activated.acknowledged`
- `id`: exact request ID
- `config_generation`: exact generation
- `ok`: boolean

The Agent clears its durable activation-receipt retry latch only after validating this exact response. A lost response requires retrying the same receipt after reconnect. Receipt acknowledgement must never unlock a Locked runtime.

If the exact acknowledged transaction was durably invalidated before activation (for example, because its policy inputs changed and a review gate invalidated the unresolved snapshot), Master returns `config.activated.rejected` with the exact request ID, generation, digest, `ok=false`, and `code=apply_invalidated`. The Agent accepts this only when it matches its persisted activation-receipt latch, enters Locked, and then clears that obsolete retry latch. A mismatched rejection is not accepted, and a rejection never transitions the Agent to Managed.


## State, failure, and recovery

- **Applied**: local transaction and readiness probes succeeded.
- **Acknowledged**: Master durably recorded the exact Applied result.
- **Activated**: the Agent durably activated the acknowledged generation as its Managed policy.
- **Managed** is permitted only when Applied, Acknowledged, and Activated refer to the same generation and the active digest equals the verified active snapshot digest.
- A failed Apply is terminal and fail-stop. Do not restore an older config or binary; preserve candidate/partial state and diagnostics, enter Locked/not-ready, and report `rollback_state=not_attempted`.
- After any failed Apply, including after a prior Managed activation, remain Locked/not-ready. No last-known-good restoration, generation rewind, or implicit unrestricted DIRECT fallback is permitted.
- A later operator-approved correction is a new transaction with a higher generation and a new request ID.

## Required Master-side integration coverage

1. Valid first Bootstrap-to-Managed Apply.
2. Valid Managed-to-new-Managed Apply.
3. Applied ACK followed by Master persistence failure.
4. Duplicate identical ACK and conflicting duplicate ACK.
5. Wrong Agent identity, request ID, generation, or digest.
6. Generation replay and downgrade.
7. Disconnect before Apply, after Apply, after ACK send, and after Master persistence.
8. Restart with a pending transaction and recovery from corrupt transaction state.
9. Failed Apply at each transaction boundary remains Locked/not-ready and never restores an older generation or unrestricted DIRECT fallback.
10. Activation receipt lost after local activation; reconnect retries the same request ID, generation, and digest.
11. Locked runtime can retry a historical activation receipt without becoming Managed or being unlocked.

The Master Apply contract is Mihomo-only V2. Independent Agent implementation and release artifacts are maintained outside this repository's scope.
