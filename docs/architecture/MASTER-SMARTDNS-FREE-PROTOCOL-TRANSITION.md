# Master SmartDNS-free and V2-only Apply contract

Status: Implemented in the Master feature branch  
Scope: Master controller, Agent WebSocket contract, PostgreSQL Apply history

## Final contract

The Master does not manage, configure, gate on, or expose SmartDNS runtime state. DNS policy is expressed through Mihomo-native DNS configuration. Agent Bootstrap DNS remains independent of the managed Mihomo policy so initial controller reachability does not depend on an Apply transaction.

The Apply protocol is V2-only:

- The controller stores an immutable per-Agent Mihomo YAML snapshot, SHA-256, request ID, and monotonic generation.
- The Agent reports a durable Apply ACK containing the applied Mihomo SHA-256 and fail-stop/rollback disposition.
- After runtime readiness, the Agent reports a separate activation receipt bound to the same request ID, generation, and digest.
- The controller preserves exact-receipt idempotency, generation fencing, registration checks, authorization revision binding, revocation fencing, and fail-closed behavior.
- SmartDNS YAML, SmartDNS digests, ingress-contract payloads, and Apply protocol-version negotiation are not part of the current contract.
- The WebSocket authorization-revocation protocol version is a separate contract and remains in place.

## Forward-only database transition

Migration 00011 terminalizes unresolved V1 Apply transactions before the application stops reading their legacy fields. Pending V1 work is failed closed; an acknowledged transaction that still awaited activation is marked legacy_unverified. Existing terminal receipt state is not upgraded or replayed as a live Apply.

Migration 00012 then drops the V1-only protocol discriminator, SmartDNS payload and digest columns, ingress-contract column, and SmartDNS-specific applied/activation digest columns. Generic transaction history remains available through the Mihomo policy snapshot, policy digest, request/generation identity, terminal state, rollback/result fields, activation receipt, and authorization revision.

The historical migrations are immutable. New installations apply the complete sequence; existing installations advance through the two forward-only retirement/removal migrations.

## Upgrade requirement

Master and Agent must use the V2-only Apply message contract. Agents must not depend on Master echoing, storing, validating, or acknowledging SmartDNS digest fields. The Master ignores unknown legacy JSON members at the WebSocket decoding boundary, but no V1 transaction compatibility path remains.

## Security invariants

- A pending immutable snapshot cannot be replaced by a different request ID.
- ACK and activation are authenticated against the stable Agent identity and exact generation.
- An ACK digest must match the persisted Mihomo policy digest.
- Activation requires a prior successful ACK and the same policy digest.
- A failed Apply is terminal and cannot be upgraded to success by a later duplicate.
- Revocation invalidates pending Apply work and cannot be cleared without the current authorization revision and a valid activated Apply.
