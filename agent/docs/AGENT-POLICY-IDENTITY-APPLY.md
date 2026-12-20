# Agent Policy Identity, Authorization, and Apply Contract

S5M-Master is the single development, CI, and release source for the Server
control plane and Agent execution plane. The Agent runs Mihomo on the remote
node; the Server does not own or run a local Mihomo/SmartDNS dataplane.

## 1. One stable Agent identity

- Every registered Agent instance has one immutable internal `agent_id`.
- `machine_code` remains a unique compatibility/display key; it is not the
  relational identity for new policy, authorization, snapshot, or ACK records.
- Registration authenticates and resolves the Agent to exactly one `agent_id`.
- Every policy draft, validation result, immutable snapshot, Apply request, and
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

After an administrator selects an Agent, the editor loads that Agent's
identity, image capability, current lifecycle state, authorized proxies,
policy draft, and current generation. The proxy selector is populated from
the authorization relation. Arbitrary proxy IDs outside that set are rejected.

The selected `agent_id` is carried server-side through save and validation;
client-supplied machine codes are never trusted as authorization proof.

## 4. Apply inherits the policy owner

- Normal Apply targets the Agent that owns the validated policy snapshot.
- The UI must not ask the administrator to select that same target again.
- Explicit batch Apply may add other target Agents, but each target undergoes
  independent authorization, capability, and policy validation.
- Never copy Agent A's final YAML, snapshot, or generation directly to Agent B.
  Generate a target-specific immutable snapshot for every Agent.

## 5. Immutable V2 snapshot and idempotent Apply

Each target-specific Apply record binds:
- `agent_id`;
- monotonically increasing, non-zero `generation`;
- unique `request_id` (idempotency key);
- canonical Mihomo policy SHA-256;
- image capability and schema version.

There is no SmartDNS companion payload or digest. The Agent applies Mihomo
configuration, managed routes, and controller policy identity as one durable
configuration transaction.

The Master persists desired, applied, active, acknowledged, and failure state
separately. A database write or successful WebSocket send is not an Apply ACK.

## 6. ACK semantics

- `applied`: the Agent has validated and transactionally committed the exact
  generation and policy digest, and required runtime probes have passed.
- `activated`: the Agent has activated the Managed policy and its
  fail-closed checks have passed.
- ACKs must match authenticated Agent identity, request ID, generation, and
  canonical policy digest.
- Wrong-Agent, stale-generation, wrong-digest, unknown-request, and conflicting
  duplicate ACKs are rejected. Identical duplicate ACKs are idempotent.
- Applied and Activated are distinct persisted transitions. Neither side may
  infer Activated from Applied.

Generation-zero legacy Apply is rejected; the Agent accepts the V2 generation
contract only.

## 7. Required verification before merge

- Migration tests for fresh PostgreSQL and upgrades with legacy proxy ownership.
- Authorization matrix tests (one-to-many, many-to-one, revoked and disabled).
- Policy editor/API tests proving selected Agent identity is inherited.
- Apply tests proving default target inheritance and per-target batch snapshots.
- Protocol tests for identity mismatch, generation replay/downgrade, request
  replay, hash mismatch, duplicate/conflicting ACK, reconnect and timeout.
- Mihomo configuration transaction, crash recovery, and RouterOS capability
  tests.
- CI must pass on final PR heads. Image publication and deployment are not part
  of this change until the complete validation matrix passes.
