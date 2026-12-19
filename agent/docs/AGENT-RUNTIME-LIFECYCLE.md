# Unified Agent Runtime Lifecycle

This contract is shared by the SmartDNS, No-SmartDNS, and RouterOS image variants.
The runtime implementation is capability-specific; the lifecycle and downgrade
protections are not.

## Security invariants

1. A clean first install may enter `bootstrap_direct` without Master binding.
2. Bootstrap is an Agent-owned, locally generated mode. A Master payload cannot
   enable, re-enable, or extend Bootstrap privileges.
3. Binding is not policy activation. Managed mode starts only after a complete
   policy generation has been validated, committed, activated, and acknowledged.
4. Once `policy_activated=true`, no error, restart, missing file, or ordinary
   Master command may transition the Agent back to Bootstrap Direct.
5. Every managed policy failure is terminal and fail-stop. The Agent must not
   restore an older configuration, binary, generation, or last-known-good state.
   It preserves the candidate/partial state and diagnostics, enters Locked, and
   keeps the control plane available for an explicit higher-generation repair.
   User traffic must remain fail-closed until that repair is validated and activated.
6. Unknown, corrupt, missing, or downgraded lifecycle state must never grant
   direct egress. It enters a recovery/locked state until a trusted recovery
   action restores a valid state.
7. Bootstrap and Managed state changes are durable, atomic, versioned, and
   covered by crash/fault-injection tests.

## Lifecycle states

- `bootstrap_direct`: clean, never-managed installation; local direct egress
  is allowed by the Agent-generated bootstrap policy.
- `managed_pending`: Agent is bound or has received a policy, but the policy
  is not yet committed and acknowledged. The prior safe mode remains active.
- `managed`: a validated policy generation is active and acknowledged.
- `managed_recovery`: reserved for explicit operator-directed recovery workflows;
  it must never restore a previous configuration automatically.
- `locked`: state or policy integrity cannot be established; no Bootstrap
  fallback is permitted.

Allowed transitions:

```text
clean install -> bootstrap_direct
bootstrap_direct -> managed_pending -> managed
managed -> locked
locked -> managed_pending (only after trusted repair with a valid higher generation)
```

There is deliberately no transition from managed, managed_recovery, or locked
to bootstrap_direct.

## Durable state record

The implementation must persist an Agent-private record under the protected
data directory. The record must include at least:

- schema version and lifecycle state
- immutable `ever_managed` / `policy_activated` latch
- monotonically increasing highest-seen policy generation (never decreases, including after failed apply)
- pending request ID and canonical Mihomo / optional SmartDNS digests
- separate applied, Master-acknowledged, and activated generations
- active policy digest and last-known-good policy digest plus LKG generation
- image capability (`smartdns`, `no_smartdns`, or `routeros`)
- integrity metadata sufficient to reject truncation, unknown fields, symlinks,
  duplicate JSON keys, and unsupported schema versions

The state must be written atomically with file and directory fsync. A policy
generation is not active until the policy files and lifecycle state record are
durably committed and the required readiness checks pass. A failure never
restores an older snapshot; it records a terminal failure and enters Locked.
The activation latch must not be clearable by an ordinary configuration update.

## Apply transaction and acknowledgement ordering

For each non-legacy generation, the Agent must durably record the pending
request ID and both payload digests before changing live files. The state
transitions are strictly ordered:

1. `managed_pending`: reserve a never-before-seen generation and bind it to
   request ID and payload digests.
2. `Applied`: commit the joint config transaction and pass required runtime
   probes. This records `applied_generation`; it does not activate Managed.
3. `Acknowledged`: receive the Master confirmation for the exact request,
   generation, and digest. This records `acknowledged_generation`.
4. `Activated`: after Managed safety/readiness probes pass, persist the active
   generation and LKG digest. This records `activated_generation`.

The Master must persist Applied and Activated as separate states. A successful
WebSocket write, database save, or Agent-local file commit is not a substitute
for the corresponding remote acknowledgement.

A failed generation remains consumed. The highest-seen generation must never
be lowered or reused. LKG digests are diagnostic evidence only and are never
used to restore old configuration automatically. A correction is a new, higher
generation; until it is fully validated, acknowledged and activated, the Agent
remains Locked and user traffic remains fail-closed.

## Image-specific behavior

### SmartDNS image

- Bootstrap starts Mihomo and SmartDNS without Master binding or proxy nodes.
- Bootstrap DNS uses explicitly approved direct bootstrap resolvers; it must
  not depend on the proxy route being established.
- SmartDNS may use direct egress only while the durable state is
  `bootstrap_direct` and the Agent-generated bootstrap policy validates.
- Managed SmartDNS startup requires the current ingress/source-IP proof and a
  validated proxy route for the policy generation.
- SmartDNS listeners remain loopback-only unless a separately validated
  ingress contract explicitly authorizes routed access.

### No-SmartDNS image

- SmartDNS must remain absent and must never be started.
- Bootstrap starts Mihomo with the image's native DNS service and an
  Agent-generated direct-egress bootstrap policy.
- Bootstrap DNS must not reference retired SmartDNS listeners.
- Managed DNS and client routing follow the received policy and fail-closed
  validation without introducing a SmartDNS dependency.

### RouterOS image

- SmartDNS remains absent.
- The RouterOS variant must not enable Linux TUN, install host routes, or
  hijack RouterOS DNS as a side effect of Bootstrap.
- Bootstrap preserves RouterOS's existing WAN/NAT/DNS forwarding behavior;
  the container's control-plane lifecycle must not disrupt router forwarding.
- Managed policy is applied only through the existing RouterOS integration
  points, with explicit client/rule scope and fail-stop semantics. Forced-proxy traffic
  must not escape through the WAN when the proxy is unavailable.
- AMD64 and ARM64 are separate required CI targets.

## Master control-plane contract

- Registration/binding establishes identity only; it does not activate policy.
- Draft save, template publish, and per-Agent apply remain distinct operations.
- Each apply carries a monotonically increasing generation and immutable
  digest; Agent ACK reports generation, digest, runtime mode, capability, and
  policy status.
- The Master UI/API must distinguish bound, pending, applied, active, and
  failed states. A publish alone must not be shown as applied.
- Master commands cannot request Bootstrap or clear the Agent's activation
  latch.

## Readiness contract

Container liveness and policy readiness are separate signals.

- Bootstrap readiness requires Agent API, Mihomo, image-specific DNS, and
  direct client egress probes to pass.
- Managed readiness requires the same image-specific service probes plus
  policy digest/generation verification, ingress proof where applicable, and
  managed route/fail-closed validation.
- Registration-pending is not equivalent to DNS-ready.
- Health checks must never report healthy based only on a running process.
- No-SmartDNS and RouterOS must not run SmartDNS probes.

## Required automated test matrix

For all three variants:

- clean unbound install reaches Bootstrap Direct and passes client egress/DNS
  tests without weakening the Managed default policy
- registration/binding alone does not activate Managed
- valid apply commits a generation and receives a matching ACK
- forced-proxy node loss, DNS failure, unknown client identity, missing proxy
  group member, and malformed policy fail closed
- restart/power-loss at every transaction boundary preserves the candidate
  and diagnostics, persists a terminal failure receipt, and remains Locked;
  recovery requires an explicit new higher-generation Apply (no LKG restore)
- corrupt/missing state after a prior Managed activation never reopens Bootstrap
- Master payload cannot clear the activation latch or lower the generation

Additional variant coverage:

- SmartDNS: UDP/TCP, primary/domestic listeners, ingress source-IP proof,
  bootstrap direct upstream and managed proxy upstream
- No-SmartDNS: no SmartDNS binary/process/listener/config reference; Mihomo DNS
  UDP/TCP and IPv4/IPv6 behavior
- RouterOS: no TUN, no container-managed route takeover during Bootstrap,
  WAN forwarding preservation, managed forced-proxy isolation, AMD64/ARM64
  image and runtime smoke tests

Production-device acceptance is intentionally excluded from this change set;
CI must exercise real daemons, network namespaces, route/DNS probes, and
fault-injection fixtures instead.
