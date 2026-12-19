# Agent Policy Identity, Authorization, and Apply Contract

This contract is shared by S5M-Master and S5M-Agent-SmartDNS. The two repositories
must implement the same identity and wire semantics before either side is merged.

## 1. One stable Agent identity

- Every registered Agent instance has one immutable internal `agent_id`.
- `machine_code` remains a unique compatibility/display key; it is not the
  relational identity for new policy, authorization, snapshot, or ACK records.
- Registration authenticates and resolves the Agent to exactly one `agent_id`.
- Every policy draft, validation result, immutable snapshot, apply request, and
  ACK is scoped to that same `agent_id`.

## 2. Proxy authorization is not policy editing

- Proxy-to-Agent authorization is an explicit many-to-many relation.
- An Agent may be authorized for multiple proxies; one proxy may be authorized
  for multiple Agents.
- Existing `proxies.machine_code` and `__GLOBAL__` semantics are legacy input
  to be audited and migrated explicitly; do not silently reinterpret or delete
  them.
- Authorization controls the candidate resource set. It does not mutate the
  currently active policy or silently rewrite an Agent's stored YAML.
- A grant/revoke marks affected Agent policies as requiring revalidation.
- A revoked proxy cannot be referenced by a newly validated/published snapshot.
  Emergency revocation is a separate immediate safety control.

## 3. Policy editor inherits the selected Agent

After an administrator selects an Agent once, the editor loads that Agent's
identity, image capabilities, current lifecycle state, authorized proxies,
policy draft, and current generation. The proxy selector is populated from the
authorization relation. The editor must not accept arbitrary proxy IDs outside
that set.

The selected `agent_id` is carried server-side through save and validation;
client-supplied machine codes are never trusted as authorization proof.

## 4. Apply inherits the policy owner

- A normal Apply targets the Agent that owns the validated policy snapshot.
- The UI must not ask the administrator to select that same target again.
- Explicit batch Apply may add other target Agents, but each target must undergo
  independent authorization, capability, and policy validation.
- Never copy Agent A's final YAML/snapshot/generation directly to Agent B.
  Generate a target-specific immutable snapshot for every Agent.

## 5. Immutable snapshot and idempotent Apply

Each target-specific apply record binds:
- `agent_id`
- monotonically increasing `generation`
- unique `request_id` (idempotency key)
- canonical policy SHA-256
- optional SmartDNS companion SHA-256
- image capability and schema version

The Master persists desired, applied, active, acknowledged, and failure state
separately. A database write or successful WebSocket send is not an Apply ACK.

## 6. ACK semantics

- `applied`: the Agent has validated and transactionally committed the exact
  generation and digest, and required runtime probes have passed.
- `activated`: the Agent has activated the Managed policy and its safety /
  fail-closed probes have passed.
- The Agent ACK must match the authenticated Agent identity, request ID,
  generation, policy digest, and companion digest.
- Wrong-Agent, stale-generation, wrong-digest, unknown-request, and conflicting
  duplicate ACKs are rejected. Identical duplicate ACKs are idempotent.
- Applied and Activated are distinct persisted transitions. Neither side may
  infer Activated from Applied.

## 7. Required verification before merge

- Migration tests for fresh PostgreSQL and upgrades with legacy proxy ownership.
- Authorization matrix tests (one-to-many, many-to-one, revoked and disabled).
- Policy editor/API tests proving the selected Agent identity is inherited.
- Apply tests proving default target inheritance and per-target batch snapshots.
- Protocol tests for identity mismatch, generation replay/downgrade, request
  replay, hash mismatch, duplicate/conflicting ACK, reconnect and timeout.
- SmartDNS, No-SmartDNS, RouterOS capability compatibility tests.
- Both repositories' CI must pass on the final PR heads. No image publication or
  deployment is part of this change until the complete acceptance matrix passes.
