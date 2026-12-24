# Agent Host Isolation safe-disable lifecycle

Status: staged design; no disable endpoint or host teardown operation is enabled.
Scope: Linux Docker Agent only. RouterOS remains unsupported.

## Safety invariants

- Clearing IPv4/IPv6 trusted-source entries is still an enabled deny-all policy. It is never a disable request.
- Disable is a separate audited lifecycle operation. A normal policy update cannot invoke it.
- Offline, stale-heartbeat, unbound, rootless Docker, malformed Docker inspection, or unknown runtime capability means reject; never infer that teardown is safe.
- The executor must not accept arbitrary shell, nftables text, paths, unit names, or container names from the Agent.
- Only the dedicated S5M table and S5M-owned systemd units may be changed. Never flush the ruleset, alter Docker chains, touch SSH rules, or stop unrelated services.
- If teardown cannot prove ownership of every object it will remove, it must leave the last-known guard in place and fail.

## Two-step confirmation protocol

1. Admin requests a disable preflight. Master requires a fresh authenticated Linux Docker heartbeat and no pending Agent command.
2. Agent sends a typed `host_isolation.prepare_disable` request to the fixed host executor.
3. Executor inspects the configured Agent container directly through Docker. Inspection must identify exactly one running container and normalize every published TCP/UDP binding. Unknown or malformed port data rejects the preflight.
4. Executor classifies only `127.0.0.1` and `::1` as loopback-only. Wildcards, blank HostIp, and every other concrete address (including RFC1918 LAN addresses) are treated as externally reachable. The preflight returns the exact normalized bindings and a digest over the immutable container ID plus normalized bindings.
5. Executor persists a root-owned, mode-0600, single-use challenge with a cryptographically random token, expiry no longer than 120 seconds, container ID, bindings digest, and whether explicit exposure confirmation is required. The challenge is not a reusable bearer credential and is invalidated after use or expiry.
6. Master displays the inspected binding list. If any non-loopback binding exists, the administrator must perform a separate second confirmation that explicitly acknowledges the listed ports may become reachable without the S5M Host guard. The confirmation is bound to the challenge ID and digest; a generic `enabled=false` or an unbound boolean is insufficient.
7. Agent sends `host_isolation.disable` with the challenge token, challenge ID, exact digest, and the explicit exposure acknowledgement when required.
8. Executor re-inspects Docker immediately before teardown. Container ID and normalized binding digest must still match the challenge. Any changed publication, stopped/recreated container, missing confirmation, or expired/replayed challenge rejects without changing firewall or systemd state.

## Agent-to-Master challenge transport constraints

The challenge token is a short-lived bearer secret. It must never be written to the Agent command journal, command-result settings, ordinary logs, audit snapshots, or retry payloads. The current generic command journal persists its returned config/result so that command replay can be acknowledged; therefore the prepare command must not be wired into that generic result path while the raw token is present.

The prepare flow must use a dedicated non-journaled response envelope with all of the following properties:

- The Agent command itself contains only a typed operation and protocol version; no arbitrary container name, path, command, or token destination is accepted.
- The executor response is strictly size-bounded and schema-validated. The Agent forwards the raw token only over the already-authenticated TLS Agent channel to the matching Master command acknowledgement.
- The Agent process must not persist the raw response in its command journal, local files, diagnostic output, or error strings. If the Master ACK is lost, the Agent must not replay the same token from durable storage; Master must expire the challenge and issue a fresh prepare request.
- Master stores only SHA-256(token), challenge ID, Agent identity, actor, policy generation, immutable container ID, publication digest, expiry and confirmation requirement. The raw token is returned to the initiating authenticated administrator once and is never included in audit data.
- Master acknowledgement handling must bind the result to the exact pending command ID and Agent identity. Duplicate, stale, cross-Agent, expired and mismatched-generation results are rejected.
- A prepare result is metadata only. It must not change desired/applied policy state or be represented as disabled/applied.

Until this dedicated ephemeral transport and Master-side durable challenge record exist, the prepare operation remains executor-local and the Master UI must not advertise a usable disable workflow.

## Teardown ordering

- Serialize under the same host lock as apply/reconcile.
- Verify the current nftables table is wholly S5M-owned before deletion. The verifier must validate the table identity, expected chain/set names, and every rule ownership marker; an unknown rule or object means refuse.
- If a non-loopback publication exists, require the explicit second confirmation above. This acknowledges exposure; it does not weaken the ownership checks.
- Remove only `inet s5m_agent_host` using an nftables check-then-apply batch. Never use `flush ruleset`, `flush table`, wildcard deletion, or a shell command assembled from request data.
- Verify that the S5M table is absent. If verification fails, restore the exact previously captured S5M table and report failure. If restoration cannot be verified, report a critical partial failure and do not claim disabled.
- Disable/stop only the exact S5M-owned boot-guard, event-watcher, reconcile timer/service units. Preserve prior unit state for rollback; do not disable the executor until its final response has been returned and durably acknowledged.
- Remove only S5M-owned publication bindings, challenge, policy, applied-generation and reconcile/evidence files after successful firewall and unit verification. Use exact fixed paths and reject symlinks/non-regular files. Preserve audit history and unrelated files.
- Persist a durable disabled tombstone/generation so a delayed old apply command cannot silently reinstall an older policy. A future enable must use a strictly newer generation and explicit enable operation.
- Return verified teardown evidence; Master records the admin request, second confirmation, challenge digest, observed bindings, result and Agent ACK in the durable audit log.

## Failure behavior

- Any preflight or reinspection failure: no state change.
- nftables candidate check failure: no state change.
- nftables apply or absence verification failure: restore exact prior owned table; report failed.
- systemd teardown failure after table removal: restore prior table and prior S5M unit states where possible; if any rollback step fails, report partial failure and retain all remaining protection.
- Agent offline or ACK lost: Master remains pending/unknown, never disabled. Host executor challenge expiry prevents delayed replay.
- No disable action is considered successful until the executor has verified table absence and required unit states and Master has durably recorded the matching ACK.

## Current implementation in this stage

The controller now has a read-only --inspect-disable preflight. The root executor accepts a typed prepare_disable socket operation, validates the inspection envelope, and persists a 120-second challenge with a random ID, a SHA-256 hash of the challenge token (the raw token is returned only to the caller), immutable container ID, publication digest and explicit-confirmation requirement. New prepare requests replace the prior challenge, invalidating an earlier token. No disable/consume operation exists yet, so the challenge cannot currently be used to tear down protection. It inspects the exact running Docker Agent container, returns the immutable container ID and normalized published bindings, classifies wildcard and every non-loopback bind—including private LAN addresses—as externally reachable, and computes a canonical SHA-256 digest over the container ID plus publication snapshot. It explicitly reports mutated_host_state=false. Unit tests cover IPv4/IPv6 loopback, wildcard, private-address, empty cases, and stable digest behavior. This is preparatory only: Master API/UI orchestration, challenge consumption/replay enforcement, firewall deletion, service teardown, verified disable ACK, and production host operation remain unimplemented.
