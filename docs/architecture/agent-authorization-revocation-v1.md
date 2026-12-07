# Agent authorization revocation protocol v1

Status: coordinated implementation contract for Master and S5M-Agent-SmartDNS.
This document specifies the wire and persistence contract; it does not claim that
the current implementation already satisfies it.

## Safety invariants

1. `policy_review_required` is not revocation. It blocks new Apply delivery while
   preserving the last-known-good runtime.
2. `authorization_revoked` is a separate, authenticated control-plane event.
   A lost WebSocket, failed heartbeat, or missing credential is not itself proof
   of a revocation event.
3. Until per-proxy isolation is independently proven, revocation of any grant
   fences the entire Agent managed data plane. This is intentionally
   fail-closed for partial N:M revocations.
4. The Agent persists the revocation fence before attempting data-plane stop.
   It sends a successful revocation ACK only after verifying isolation.
5. The control plane remains available while the managed data plane is fenced.
6. A fence survives process restart, container restart, image upgrade, and
   reconnect. Missing, corrupt, or unsupported fence state is fail-closed for an
   Agent that has ever entered Managed mode.
7. Only a newly authorized, exact Apply transaction followed by successful
   runtime readiness probes and an exact `config.activated` receipt may clear
   the fence. A transport ACK or Apply ACK alone must never clear it.

## Master transaction and durable event

The same database transaction that revokes grants and invalidates pending
Apply transactions must append one immutable outbox event for the affected
stable `agent_id`. The event has a strictly increasing per-Agent `epoch`,
generated while the stable identity row is locked. Credential deletion,
grant revocation, pending Apply invalidation, epoch increment, and outbox
insert either all commit or all roll back.

Required durable fields:

- `event_id`: globally unique UUID; immutable idempotency key.
- `agent_id`: stable Agent identity, not a caller-supplied machine code.
- `epoch`: positive monotonically increasing integer scoped to the Agent.
- `event_type`: `authorization_revoked`.
- `authorization_revision`: revision of the authoritative grant set.
- `revoked_proxy_ids`: sorted unique IDs for audit; empty means all managed
  grants are revoked.
- `created_at`, `delivered_at`, `acknowledged_at`: server timestamps.
- `ack_payload`: immutable validated Agent isolation receipt, when received.

Never delete an unacknowledged event merely because a socket disconnected.
Re-registration of the same machine code resolves the same stable identity but
does not restore any old grant. The outstanding fence is replayed after the
newly authenticated WebSocket session is established.

## WebSocket wire contract

The WebSocket session is already authenticated by the Agent credential. The
server binds the event to that authenticated stable identity; the Agent must
reject a payload whose identity does not match its locally registered identity.

Server-to-Agent event:

```json
{
  "type": "authorization_revoked",
  "protocol": 1,
  "event_id": "uuid",
  "agent_id": "uuid",
  "epoch": 17,
  "authorization_revision": 42,
  "revoked_proxy_ids": [101, 205],
  "action": "isolate_managed_dataplane",
  "issued_at": "RFC3339 timestamp"
}
```

Agent-to-Master acknowledgement (success only after isolation verification):

```json
{
  "type": "authorization_revocation.ack",
  "protocol": 1,
  "event_id": "uuid",
  "agent_id": "uuid",
  "epoch": 17,
  "result": "isolated",
  "isolated_components": ["mihomo", "smartdns_ingress"],
  "runtime_state_sha256": "64 lowercase hex characters",
  "verified_at": "RFC3339 timestamp"
}
```

The `isolated_components` list is capability-aware. No-SmartDNS and RouterOS
images must report the actual components they run; they must not claim a
SmartDNS component that is absent. An unsupported or unverified component
makes the ACK unsuccessful.

## Agent state machine

Persist an independent authorization fence under the durable Agent data
volume, separate from `agent.json` and the replaceable policy config. Use
atomic write + fsync + directory fsync, strict JSON parsing, no-follow reads,
schema versioning, and restrictive file permissions.

- `clear`: no outstanding revocation fence.
- `fenced`: event and epoch durably recorded; managed data plane must not run.
- `isolating`: stop requests are in progress; restart remains fenced.
- `isolated`: every capability-relevant data-plane component is stopped and
  isolation probes passed; only now may the Agent send a success ACK.
- `recovery_pending`: an exact replacement Apply is being evaluated while the
  data plane remains fenced.
- `clear` again only after the exact replacement generation has been applied,
  acknowledged, activated, and its readiness probes pass.

Epoch handling is replay-safe:

- lower epoch: reject as stale and do not alter state;
- same epoch + same event ID: idempotently return the persisted result;
- same epoch + different event ID: reject as conflicting;
- higher epoch: persist the new fence before any stop/ACK operation.

Duplicate delivery must not repeat destructive side effects. A crash at any
point after persisting the fence must resume isolation on restart. A corrupt
fence must never be interpreted as clear.

## Data-plane isolation and startup gates

The service supervisor's actual run entrypoints must enforce the fence, not
only the Agent main process. Before starting any managed data-plane component,
the entrypoint must verify durable lifecycle and authorization state. If fenced,
corrupt, unreadable, or unsupported, the data-plane service exits non-zero and
must not load the last-known-good managed config.

The implementation must enumerate and test each image capability:

- SmartDNS image: Mihomo, SmartDNS ingress, DNS listeners and route/hijack rules.
- No-SmartDNS image: Mihomo and every remaining proxy/DNS data-plane listener.
- RouterOS image: RouterOS-specific managed forwarding and DNS enforcement.

The Agent control-plane process and registration/recovery HTTP surface remain
available. Stopping a container or removing `agent.json` is not sufficient
evidence of isolation.

## Recovery and exact unlock

While fenced, Master may send a recovery Apply only after the database confirms
a new explicit authorization revision for that Agent. The Apply must carry the
revocation `event_id`/epoch it supersedes, a strictly newer config generation,
a unique request ID, and canonical policy/SmartDNS digests.

Agent keeps the fence while staging, applying, and probing the replacement.
After all relevant probes pass, it persists Applied, accepts the matching
Master acknowledgement, persists Activated, and sends the existing
`config.activated` receipt extended with the superseded revocation event ID,
epoch, authorization revision, and exact digest set. Master validates the exact
tuple against the current grant set and only then marks the revocation resolved.
A late or replayed receipt for an older epoch/revision cannot unlock the Agent.

## Required failure and race tests

- revoke commits while socket is disconnected; reconnect replays the outbox;
- revoke races with config request, config ACK, and Activated receipt;
- duplicate event, lower epoch, same epoch/different event ID, and skipped epoch;
- crash after fence persistence, during stop, after isolation, and before ACK;
- restart every image while fenced; old config never starts;
- policy review without revoke preserves the LKG runtime;
- partial N:M revoke fences the whole Agent until a replacement is Activated;
- stale Apply/ACK/Activated cannot clear a newer fence;
- re-register same machine code does not restore old grants;
- a new explicit grant + exact Apply + readiness + Activated clears only the
  matching fence;
- control plane remains reachable throughout isolation and recovery.

## Implementation checkpoint (2026-12-07)

This checkpoint records the verified implementation boundary on the coordinated
PR heads. It is intentionally separate from the target contract above.

### Master persistence currently present

Migration `00006_agent_authorization_revocation_outbox.sql` currently stores
`event_id`, stable `agent_id`, `machine_code`, `event_type`,
`revoke_epoch`, `revoked_proxy_ids`, `delivery_state`, `created_at`, and
`acknowledged_at`. `revoke_epoch` is the wire contract's `epoch`.
The revoke transaction appends the event and revokes credentials/grants in one
transaction. A PostgreSQL test covers rollback atomicity and increasing epochs.

The current schema does **not yet** persist `authorization_revision`,
`delivered_at`, or an immutable `ack_payload`. The outbox has no authenticated
WebSocket sender/replay loop or ACK persistence handler. Consequently, an
outbox row is durable but is not yet delivered to an Agent.

### Agent/runtime currently present

The Agent WebSocket session currently understands welcome, heartbeat, config,
and command messages. It does not yet decode
`authorization_revoked` or send `authorization_revocation.ack`. The legacy
error-string revocation path still removes `agent.json`; that is not a durable
fence and is not isolation proof.

The current PR head includes an independent durable Fence primitive and
service-entrypoint checks in the standard Mihomo, RouterOS Mihomo, and SmartDNS
s6 run scripts. Standard and RouterOS Mihomo wrappers poll the Fence while the
process runs and stop Mihomo when it becomes active. SmartDNS checks the Fence
before start and while running, alongside ingress/upstream proofs. These checks
are meaningful startup/runtime guards, but the current WebSocket session does
not yet receive a revocation event or persist the Fence in response to one.
Consequently, no end-to-end revocation can activate the Fence yet, and no
isolation ACK is emitted. The current Fence checker treats a missing Fence file
as clear; the future event handler must ensure that deletion of a previously
recorded revocation cannot silently restore the clear state, using a separate
durable monotonic revocation latch/epoch. The control-plane Agent service must
remain available while the data plane is fenced.

### Required implementation order

1. Extend the outbox schema and revoke transaction with a monotonic
   authorization revision and immutable delivery/receipt metadata.
2. Add authenticated Master replay and idempotent ACK persistence, serialized
   with session replacement and revocation for the same stable Agent identity.
3. Add Agent strict event decoding and a durable, monotonic fence. Persist the
   fence before stopping services; ACK only after capability-specific probes.
4. Gate every actual Mihomo/SmartDNS/RouterOS s6 run entrypoint on that fence,
   without gating the Agent control plane.
5. Extend Apply/Activated with the exact superseded event/epoch/revision tuple;
   clear only after matching Activated and readiness evidence.
6. Run PostgreSQL 17 migration/rollback tests, per-image restart tests, and
   cross-repository WebSocket/runtime E2E on the same pair of PR heads.

No item above is considered complete solely because this checkpoint documents
it. PRs remain unmergeable until every merge gate below passes.

## Merge gate

Do not merge either repository until the durable outbox, authenticated replay,
Agent fence, actual supervisor-level isolation, all image variants, exact
Activated unlock, PostgreSQL 17 tests, and cross-repository runtime E2E tests
are implemented and green on the same coordinated PR heads.

## Latest coordinated audit (2026-12-07, PR heads 2788eca / 5f6acbb)

This audit supersedes earlier checkpoint wording where the current PR head has
advanced. It is based on the actual changed-file lists and source contents at
the two heads, not on the intended protocol above.

### Verified additions since the previous checkpoint

- Agent has a durable, strict JSON Fence file with no-follow reads, restrictive
  permissions, bounded input, monotonic epoch checks, duplicate-event
  idempotency, stale-epoch rejection, and same-epoch conflict rejection.
- Agent lifecycle state now distinguishes Bootstrap Direct, Managed Pending,
  Managed, Managed Recovery, and Locked. Initialization treats a bound volume
  with missing lifecycle state as Locked instead of granting Bootstrap Direct.
  Managed lifecycle state is validated against the image capability and
  generation/digest ordering.
- Standard Mihomo, SmartDNS, and RouterOS service wrappers contain startup and
  runtime Fence checks.
- Master retains per-Agent WebSocket session-generation serialization and a
  transactional revocation outbox insertion when deleting an Agent credential.
- Both PRs now include broader Apply/registration/activation tests and a
  migration fixture matrix; these are useful groundwork but are not substitutes
  for revocation protocol delivery and runtime E2E.

### Still absent at these exact heads

- Agent `main.go` contains no `authorization_revoked` receive handler and no
  `authorization_revocation.ack` sender. The legacy handshake/error-string
  revocation path is not an isolation receipt.
- Master `agent_websocket.go` contains no revocation outbox claim/replay sender
  and no `authorization_revocation.ack` receive/persist handler. The
  `DeleteAgentBinding` transaction writes an outbox row, but no WebSocket
  delivery path consumes it.
- Migration 00006 has no immutable ACK payload or delivery timestamp/replay
  lease fields, and does not persist the authoritative authorization revision.
- Agent Fence checking currently interprets a missing Fence file as clear.
  Lifecycle Locked state helps with lost lifecycle state, but the data-plane
  Fence checker itself does not bind a previously recorded revocation epoch to
  an independent non-deletable/monotonic latch. This remains a fail-open
  deletion/recovery concern until a durable latch is implemented and tested.
- The Fence event schema currently carries event ID, revoke epoch, and proxy
  IDs only. It does not validate stable Agent identity or authorization
  revision, and it has no exact recovery Apply supersession tuple.
- No verified isolation ACK currently proves all capability-relevant DNS,
  ingress, routing, and proxy listeners are stopped. Existing process polling
  is a guard, not a completed cross-image isolation proof.

### Acceptance impact

The new lifecycle and Fence primitives are real implementation progress, but
they do not close revocation gate 1. Gates 2-4 remain open pending PostgreSQL 17
historical upgrade/failure tests, revoke/Apply/Activated race and N:M pressure
tests, and a real cross-repository WebSocket + runtime E2E that proves replay,
isolation, ACK durability, restart safety, and exact recovery. Neither PR may
be merged or marked ready until all gates pass on coordinated current heads.


## Transport integration audit (2026-12-07, coordinated PR heads e46f83d6 / 332c6674)

The current Agent WebSocket client uses a sequential request/response protocol:
heartbeat -> heartbeat ACK -> config request -> one config response -> command
request -> one command response -> optional command ACK -> sleep/repeat. The
Master handler mirrors this by processing each received frame and writing the
corresponding response. This matters for revocation delivery: an unsolicited
server push can arrive while the Agent is decoding a heartbeat ACK, config
response, or command response. Those typed decoders currently expect the
corresponding response type and will reject an interleaved revocation event.

Therefore the event implementation must not simply add a server-side
WriteJSON(authorization_revoked) call. Before enabling delivery, introduce a
single typed WebSocket frame dispatcher on the Agent that can safely consume
and process authorization_revoked while waiting for any ordinary response,
then continue waiting for the original response without losing or reordering
it. Alternatively, explicitly define a single serialized poll/response slot
for revocation and prove its latency bound; do not mix unsolicited writes with
existing response writes. The Master must serialize all writes per connection
and preserve the per-Agent command/session lock ordering already used by
heartbeat, config, command ACK, session replacement, and credential revocation.

The dispatcher must validate the full event envelope (protocol version, UUIDs,
stable Agent identity, positive epoch, authorization revision, sorted unique
positive proxy IDs, action, timestamp bounds), reject duplicate JSON keys and
unknown fields, and bind the event to the active connection generation. It must
persist the fence before any response ACK. A stale connection must never ACK an
event on behalf of the current session.

The server-side delivery transaction must atomically claim or lease one
unacknowledged event for the authenticated agent_id, write it through the
connection's serialized writer, and release/retry the lease on disconnect or
write failure. Delivery is at-least-once; event ID + epoch make Agent handling
idempotent. ACK persistence must lock the same stable Agent identity and event
row, validate exact event ID/epoch/identity and the capability-specific
isolation receipt, then store the immutable ACK payload and acknowledged time.
A successful socket write is not delivery acknowledgement.

No implementation or test result is implied by this transport audit. It adds a
specific integration constraint to the existing contract so the Master and
Agent changes can be implemented together without introducing concurrent
WebSocket reader/writer races or silently dropping ordinary responses.


## Exact-head checkpoint (2026-12-07, before documentation sync)

This checkpoint was revalidated against Agent PR #431 HEAD
`b1a890eaeffd56f460a3e0cef7259757b2328017` and Master PR #380 HEAD
`79380e869308f72169a2d0cbfb8605adaf352c01`. It pins the findings to these
exact source revisions.

### Transport and Agent findings

- The Agent client still performs sequential typed request/response reads.
  Its heartbeat ACK, config response, and command response paths do not
  dispatch an interleaved `authorization_revoked` event.
- `main.go` still identifies revocation by matching the error text
  `agent authorization revoked`, then removes `agent.json`. This is neither
  an authenticated event envelope nor a durable revocation receipt.
- `authorization_revocation_fence.go` persists event ID, epoch, and proxy
  IDs with strict file validation, but `checkAuthorizationRevocationFence`
  treats a missing fence file as clear. The event schema does not bind stable
  Agent identity or authorization revision.
- Existing s6 entrypoint checks are useful guards, but there is no event path
  that activates the fence and no capability-complete isolation ACK path.

### Master findings

- `agent_websocket.go` still dispatches heartbeat, config, and command
  messages only. It has no `authorization_revoked` delivery frame and no
  `authorization_revocation.ack` receive/persist handler.
- Migration `00006_agent_authorization_revocation_outbox.sql` and
  `DeleteAgentBinding` provide transactional durable outbox insertion and
  monotonic revoke epochs. They do not yet provide delivery leases/replay,
  authorization revision, immutable ACK payload, or delivery timestamp.
- The outbox is durable storage, not yet a functioning delivery channel.
  A WebSocket write must not be treated as an ACK.

### Current verification boundary

- Agent PR #431: 8/8 pull-request workflows completed successfully on the
  exact HEAD above.
- Master PR #380: 7/7 pull-request workflows completed successfully on the
  exact HEAD above.
- These checks do not cover cross-repository revoke delivery, authenticated
  isolation receipt, historical migration fixture/failure recovery,
  revoke-versus-Apply-versus-Activated stress race, or full runtime E2E.
  All four formal acceptance gates remain open.

### Next implementation sequence

1. Implement a single serialized WebSocket frame contract first. Do not add
   an unsolicited Master writer while the Agent still has typed sequential
   reads.
2. Add Master outbox claim/lease/replay and authenticated idempotent ACK
   persistence, fenced by stable Agent identity and revoke epoch.
3. Add Agent event validation and an independent durable monotonic latch;
   persist before isolation, and ACK only after capability-specific probes.
4. Extend exact Apply/Activated recovery binding and test all three image
   variants, PostgreSQL 17 migration recovery, N:M races, and real cross-repo
   runtime E2E on coordinated heads.

This is a documentation-only synchronization. It does not claim that protocol
implementation or any formal acceptance gate has advanced. Both PRs remain
Draft/Open and must not be merged.


## Revocation-only recovery transport decision (2026-12-07)

### Problem closed by this design

Deleting the ordinary Agent credential and immediately closing its WebSocket makes
the current session unusable for delivering the durable revoke event. A pending
outbox row alone cannot reach an offline Agent, and allowing the deleted
ordinary credential to reconnect would accidentally restore ordinary
authorization. The transport therefore needs a separate, narrowly scoped
recovery identity.

### Required identity split

An Agent has two independent credentials with disjoint authority:

1. **Operational credential** — authenticates normal heartbeat, config, command,
   Apply, and Activated traffic. Revoking a binding invalidates this credential
   immediately.
2. **Revocation-only ticket** — provisioned during an authenticated enrollment
   and stored in a dedicated root-owned Agent state file, separate from
   agent.json. The server stores only a cryptographic hash plus a ticket
   generation and stable agent_id. This ticket may authenticate only the
   revocation recovery endpoint; it must never authorize telemetry, config
   delivery, commands, registration, Apply, or ordinary WebSocket operations.

The revocation-only ticket must be created before a binding can be considered
fully enrolled. If the Agent's durable lifecycle record says a ticket is
required but the ticket file is missing, malformed, symlinked, or has loose
permissions, the Agent must remain Locked and must not start managed dataplane
services. Ticket rotation/replacement is an explicit authenticated enrollment
operation, not an implicit consequence of reconnecting.

### Revocation transaction and delivery

The Master revoke transaction must atomically:

- lock the stable Agent identity and current authorization revision;
- snapshot the active proxy grants and advance the monotonic revoke epoch;
- invalidate pending and acknowledged-but-not-activated Apply transactions;
- invalidate the operational credential;
- create the immutable outbox event and retain the revocation-only ticket hash;
- mark the Agent authorization as revoked.

The normal operational WebSocket session is then detached/closed. It is never
reused as an ordinary authorized session after revocation.

The Agent reconnects to a dedicated revocation-only WebSocket endpoint using
the revocation-only ticket. The endpoint accepts only a bounded protocol:
revoke.poll / authorization_revoked / authorization_revocation.ack.
It cannot dispatch any existing operational message handlers. Delivery is
at-least-once with a lease; disconnect, process restart, or failed writes leave
the event pending for replay. A successful frame write is not an ACK.

The server must compare the presented ticket hash, ticket generation, and
stable Agent identity before exposing an event. The event binds protocol
version, event UUID, stable Agent UUID, machine code, revoke epoch,
authorization revision, sorted unique proxy IDs, action, and creation time.
Unknown fields, duplicate JSON keys, invalid UUIDs, stale epochs, and identity
mismatches are rejected.

### Agent isolation and ACK

On receiving a valid event, the Agent must:

1. validate the complete envelope and its stable identity;
2. atomically persist a monotonic revocation latch before acknowledging anything;
3. activate the fail-closed lifecycle state;
4. stop every capability-relevant managed dataplane component for the image
   (Mihomo, SmartDNS ingress/upstream, RouterOS equivalents, and any enabled
   routing/DNS listener);
5. run explicit process, listener, route, and DNS-ingress probes for that
   image capability set;
6. create a canonical immutable isolation receipt bound to event UUID,
   Agent UUID, revoke epoch, authorization revision, image capability set,
   probe results, and latch digest;
7. send the receipt as authorization_revocation.ack over the recovery-only
   channel.

The Master validates and stores the exact ACK payload once, together with
acknowledged time, under a transaction locking the Agent identity and outbox
event. A duplicate identical ACK is idempotent; a different payload for the
same event is rejected and surfaced as an integrity conflict. The recovery-only
ticket is consumed/rotated only after the event is durably acknowledged.

### Recovery and concurrency fence

An ACK does not restore authorization. The Agent remains Locked until a new
explicit enrollment/authorization and Apply sequence completes. The only
unlock tuple is the exact current Agent UUID, authorization revision, new
Apply request ID, config generation and digest, successful capability-specific
readiness probes, and matching Activated receipt. Any later revoke epoch or
authorization revision invalidates the tuple.

Revoke, ticket rotation, Apply preparation, Apply ACK, Activated ACK, and
re-enrollment must serialize on the same stable Agent identity in PostgreSQL.
The transaction that records a revoke must invalidate all older pending or
not-yet-activated Apply tuples. A stale socket, old ticket generation, or
replayed ACK cannot mutate the current authorization state.

### Implementation boundary

This section is a protocol decision, not an implementation claim. The current
PR heads do not yet provision or validate a revocation-only ticket, expose a
recovery-only endpoint, persist the canonical isolation receipt, or complete
capability-specific probes. Gate 1 remains open until these pieces are
implemented and exercised in cross-repository runtime tests. The ordinary
WebSocket reader/writer must still be made safe for the active-session
delivery path; it must not be bypassed with concurrent writes.

## Recovery transport persistence schema (2026-12-07)

The Master repository adds migration `00007_agent_authorization_recovery_transport.sql` as the persistence foundation for the recovery-only transport:

- `agent_authorization_recovery_tickets` stores one active ticket generation per stable Agent identity, only as a 32-byte SHA-256 digest. Consumed and revoked generations remain auditable; the raw ticket must never be stored in PostgreSQL or returned again after enrollment.
- The revocation outbox gains authorization revision, lease token/expiry, attempt counters and scheduling timestamps so a future worker can claim pending events with bounded leases and replay expired claims.
- The outbox gains canonical ACK payload, SHA-256 digest and receipt timestamp columns. Existing legacy acknowledged rows are intentionally retained without fabricated receipt payloads; only new ACK handling may populate the immutable receipt tuple.
- Partial indexes support due-event and expired-lease scans. Lease ownership is represented by a fresh opaque UUID, not by a process name.

This migration is a schema foundation, not a claim that recovery transport is operational. Ticket issuance/rotation, atomic lease claim and retry, recovery-only endpoint authorization, ACK canonicalization/verification, exact Agent identity and authorization-revision matching, and Agent-side isolation receipts remain implementation and test gates. The Agent repository does not receive this Master database migration: it must persist the raw ticket in its own root-owned protected file and maintain its durable local revocation latch independently.


## Schema follow-up audit (2026-12-07, coordinated PR heads)

The Master PR now also contains migration
`00007_agent_authorization_recovery_transport.sql`. This advances the durable
schema beyond the earlier 00006-only checkpoint:

- The Master outbox now has authorization-revision, lease token/expiry,
  delivery-attempt/retry timestamps, immutable ACK payload/hash/received-time
  columns.
- The Master database now has generation-scoped revocation-only ticket hashes
  with active/consumed/revoked states and a one-active-ticket constraint.

A further source audit found an additional revoke-path gap: `ReplaceProxyAgentBindings`
and `ReplaceProxyAgentBindingsBatch` advance `authorization_revision` for old
and new identities, but do not append a revocation outbox event for an Agent
whose previously active proxy grant is removed. The revision bump alone does
not stop an already-Activated runtime. A grant-set reduction must atomically
snapshot the removed proxy IDs, increment that Agent's revoke epoch, append an
outbox event, and invalidate pending/not-yet-activated Apply state. Newly added
grants should remain a policy-review/new-Apply path rather than being mislabeled
as revocation. For any removed grant, the current safety contract still fences
the entire Agent dataplane until an exact replacement Apply is Activated.

These are schema primitives only. The current coordinated PR heads still do
not implement the corresponding operational protocol:

- `DeleteAgentBinding` now increments `agent_identities.authorization_revision`
  while the stable identity row is locked and inserts that returned revision
  into the outbox row in the same transaction as credential deletion, grant
  revocation, revoke-epoch increment, and pending Apply invalidation. This
  closes the earlier zero-default-only concern for this credential-deletion
  path. It does not yet establish revision fencing across every grant-replacement,
  re-enrollment, recovery-ticket, and Apply/Activated transition; those paths
  still need one stable-identity serialization contract and race tests.
- No Master WebSocket claim/lease/replay sender consumes pending outbox rows;
  no authenticated ACK handler validates and persists the immutable receipt.
- No enrollment path provisions a revocation-only ticket to a root-owned Agent
  file, and no dedicated recovery-only endpoint validates its hash/generation
  while denying ordinary operations.
- Agent `main.go` still has no strict `authorization_revoked` event handler
  or `authorization_revocation.ack` sender. The existing Fence primitive is
  not connected to a delivery path and still treats a missing fence file as
  clear; an independent monotonic latch is still required.
- The existing sequential typed WebSocket request/response reads still need a
  serialized frame-dispatch/poll design before server delivery is enabled.

Accordingly, migration 00007 closes part of the schema-design gap, not the
delivery, isolation, receipt, or recovery gates. PostgreSQL 17 schema tests
must assert the new constraints and failure/retry behavior, and coordinated
Master/Agent runtime E2E is still required. The four formal acceptance gates
remain open; neither PR is ready to merge.
