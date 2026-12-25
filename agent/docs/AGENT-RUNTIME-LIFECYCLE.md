# Unified Agent Runtime Lifecycle

The Agent image contains the Go Agent control plane and Mihomo dataplane. There
are no SmartDNS image variants or SmartDNS runtime services. The RouterOS image
uses the same Agent policy lifecycle with its platform-specific Mihomo setup.

## Security invariants

1. A clean first install may enter `bootstrap_direct` using an Agent-generated
   bootstrap policy.
2. Binding establishes identity only; it does not activate policy.
3. Every managed policy requires a non-zero, monotonically increasing V2
   generation and an immutable request ID and policy digest.
4. Once `policy_activated=true`, ordinary commands, errors, restarts, or
   missing files cannot return the Agent to Bootstrap Direct.
5. Failed Apply is terminal and fail-closed. The Agent records the failure,
   enters Locked, and requires an explicit higher-generation repair.
6. Unknown, corrupt, missing, or downgraded lifecycle state never grants direct
   egress. A bound volume without trustworthy state remains Locked.
7. State and configuration changes are durable and atomic. Failed or interrupted
   Apply recovery never restores or reloads an older policy. It preserves the
   candidate/partial files and diagnostics, durably records the failed generation,
   keeps the runtime Locked, and only then cleans transaction-owned journal files.

## Lifecycle states

- `bootstrap_direct`: clean, never-managed installation.
- `managed_pending`: a V2 policy generation is reserved but not fully activated.
- `managed`: a validated, acknowledged and activated generation is active.
- `managed_recovery`: reserved for explicit operator-directed recovery.
- `locked`: policy integrity or Apply outcome cannot be established; user
  traffic remains fail-closed.

Allowed transitions:

```text
clean install -> bootstrap_direct
bootstrap_direct -> managed_pending -> managed
managed -> locked
locked -> managed_pending (trusted higher-generation repair only)
```

There is no transition from Managed, Managed Recovery, or Locked to Bootstrap.

## Durable lifecycle state

The Agent persists a protected, versioned record containing the lifecycle
mode, immutable activation latch, highest-seen generation, pending request
identity, applied/acknowledged/activated generations, policy digests, failure
receipt, lock reason, and current image capability.

The record is written atomically. Duplicate JSON keys, unknown fields,
symlinks, malformed digests, unsupported schema versions, and invalid
generation ordering are rejected. Existing schema-v2 records are migrated by
dropping retired SmartDNS-only fields while preserving V2 generation,
activation, failure receipt, and Locked state.

## V2 Apply and acknowledgement ordering

1. Reserve a non-zero generation, request ID, and canonical Mihomo policy
   digest in durable lifecycle state.
2. Apply Mihomo YAML and managed routes through the durable configuration
   transaction. The transaction also records the controller policy identity.
3. Report Applied only after the candidate configuration passes runtime
   validation and reload.
4. Accept the Master acknowledgement only for the exact Agent, request ID,
   generation, and digest.
5. Activate Managed and persist the activation receipt only after the
   corresponding safety checks succeed.

A failed generation remains consumed. A correction uses a higher generation.
The Agent never restores a last-known-good policy automatically. The
last-known-good digest is diagnostic evidence only.

## Configuration transaction and crash recovery

The transaction owns only:
- Mihomo configuration;
- managed-route CIDR state;
- controller policy identity/hash.

A durable journal is written before mutation. A failed transaction does not
restore snapshots or reload the prior policy; it retains candidate/partial state
and the journal until the failure receipt is durable. Startup recovery
terminalizes an interrupted generation as failed/Locked before cleaning its
journal and sidecars. It never reloads an older policy. Old journal records may contain a
retired SmartDNS snapshot; the reader validates and ignores that field so an
upgraded volume can recover safely. It does not start SmartDNS, restore
SmartDNS configuration, or delete legacy SmartDNS files.

## Runtime and readiness

- Agent API and Mihomo are the only managed runtime services.
- DNS service and DNS readiness are provided by Mihomo.
- Bootstrap and Managed readiness use Mihomo DNS probes and the applicable
  policy, route, and fail-closed checks.
- Registration pending is not equivalent to policy readiness.
- RouterOS must not enable Linux TUN or take over host routes as a side effect
  of Bootstrap; its WAN/NAT/DNS forwarding behavior remains intact.

## Legacy-volume migration

On startup, the one-time Mihomo config migration preserves user policy and
secrets while removing retired SmartDNS listeners, process rules, and proxy
group references from old persisted Mihomo YAML. It keeps a pre-migration
backup and is idempotent. This is data cleanup for upgraded volumes, not a
SmartDNS runtime or service dependency.

## Verification

CI covers V2 generation replay/downgrade, exact request identity, separate
Applied/Activated receipts, fail-closed Locked behavior, durable Mihomo
transaction rollback/recovery, legacy schema migration, and RouterOS runtime
contracts. Production-device acceptance and image publication are outside
this PR's validation scope.
