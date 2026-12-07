# Agent authorization revocation protocol

Audit date: 2026-12-08

This document is the Master-side contract for the cross-repository authorization revocation implementation. It is an acceptance gate, not evidence that the runtime protocol is complete.

## Existing transport constraint

The Agent WebSocket protocol currently has one sequential request/response reader: heartbeat/ACK, configuration request/response, and command exchange. Do not send unsolicited server-push frames until a single-reader multiplexing design is implemented and tested. The first revocation transport should be an explicit authenticated Agent poll/request with a correlated response, so the existing reader ownership remains unambiguous.

## Transactional revoke

The credential/grant revoke transaction must:
1. Lock the stable Agent identity and active grants.
2. Increment a monotonic authorization revision and revoke epoch.
3. Revoke all active proxy grants and invalidate pending Apply/activation work.
4. Insert one immutable outbox event containing event UUID, stable Agent identity, machine code, event type, epoch, revision, and sorted proxy IDs.
5. Commit all state atomically. A failed transaction must leave no partial revoke and no deliverable event.

## Outbox delivery state machine

Outbox rows require pending/leased/acknowledged states, lease token, lease expiry, attempt count, last/next attempt timestamps, and persisted ACK receipt/digest. Claim with row-level locking and skip-locked semantics. A dispatcher may deliver only a currently owned lease. Expired leases must be reclaimable. Retry uses bounded exponential backoff with jitter and must survive controller restart.

ACK acceptance is conditional on the authenticated Agent identity plus exact event ID, epoch, authorization revision, active lease token, and receipt digest. Duplicate valid ACK is idempotent. Stale lease ACK, wrong identity, wrong epoch/revision, unknown event, or altered receipt must not transition the row to acknowledged.

## Agent receipt contract

Agent must persist its monotonic fence before stopping data-plane services, stop and verify all affected service paths, then return a durable receipt containing event ID, epoch, revision, stopped-service set, and canonical SHA-256 digest. Master stores the complete receipt and its digest before acknowledging the outbox row.

## Concurrency and recovery

Revoke wins races against pending Apply snapshots. No pre-revoke Apply may activate after the revoke commits. Re-registration cannot inherit old grants or clear the fence. Recovery is a separate operator-authorized operation with a newer authorization revision; reconnect or ordinary Apply is not recovery authorization.

## Acceptance tests

- PostgreSQL 17 transaction rollback and concurrent revoke.
- Concurrent dispatchers, lease expiry/reclaim, restart and bounded retry.
- Duplicate event delivery and duplicate ACK idempotency.
- Stale lease token, wrong Agent identity, wrong event/epoch/revision and digest tampering.
- Agent crash at every boundary: before fence, after fence, during service stop, after isolation before ACK.
- Apply/Revoke race, re-registration, multiple proxy grants and no-grant Agent.
- Standard Mihomo, SmartDNS, RouterOS and no-SmartDNS service variants.
- Mixed-version handshake and unsupported capability rejection.

No merge is permitted until the Agent and Master implementations pass this shared matrix and post-merge tests.