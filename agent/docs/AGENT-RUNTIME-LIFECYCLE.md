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
7. State and configuration changes are durable and atomic. Interrupted Apply
   recovery preserves candidate/partial state and diagnostics; it never restores
   an older active policy as a fallback.

## Process supervision

s6 is the sole process supervisor for both the Agent control plane and Mihomo.
The Agent service starts independently and is ordered before the Mihomo service.
The Mihomo service checks the durable startup authorization gate while Pending
or Locked; after authorization it uses `exec` to replace the gate process with
the Mihomo binary. Therefore the PID supervised by `s6-supervise` is Mihomo
itself, not a shell-owned child process.

Apply and authorization-revocation paths stop Mihomo through `s6-svc` while
leaving the Agent control channel running. The exact same service topology and
lifecycle contract are used by the standard and RouterOS images. There is no
second child-process supervisor or periodic process-kill loop inside the
Mihomo service script.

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

A durable journal is written before mutation. V2 Apply follows a strict
fail-stop order:

1. Persist the exact Pending generation/request/digest, stop the Mihomo s6
   service, and wait until the process is down.
2. Stage candidate files and run Mihomo's offline `-t` validation. Never reload
   a candidate while the lifecycle is Pending.
3. Persist Applied and send the existing Applied ACK.
4. Persist the exact Master ACK, then persist Activation authorization.
5. Start Mihomo through s6, verify its live rules API against the staged
   configuration and digest, then send the Activated receipt.
6. On any activation failure, stop Mihomo, persist Locked plus the exact
   failure receipt, and keep the journal until Master acknowledges it.

The journal and transaction sidecars are removed only after the matching
success or failure terminal receipt is durably acknowledged. Startup recovery
preserves candidate/partial files, reconciles interrupted Pending state into a
Locked failure receipt, and never restores an older active policy. Old journal records may contain a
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
