# Agent Host Isolation safe-disable lifecycle

Status: design only; no disable endpoint or host teardown operation is enabled.
Scope: Linux Docker Agent only. RouterOS remains unsupported.

## Simple disable flow

1. The administrator requests to turn off Host Isolation for one Agent.
2. Master requires that the Agent is currently authenticated, reports Linux Docker, and has no other pending command.
3. The Agent asks the fixed host executor for a read-only Docker publication inspection. The executor returns the immutable container ID, normalized published TCP/UDP bindings, a snapshot SHA-256, and whether any binding is not loopback.
4. Master shows the exact published ports. If any binding is not 127.0.0.1 or ::1—including wildcard and private LAN addresses—the administrator must explicitly confirm that those ports may become reachable without the Host Isolation guard.
5. Master queues one typed disable command containing only the inspected snapshot digest and the explicit confirmation result. No random bearer token, challenge file, expiry timer, or separate token transport is needed.
6. Immediately before changing host state, the executor re-inspects Docker. It rejects if the container ID or publication digest changed, if required confirmation is absent, or if the Agent command is stale/replayed.
7. The executor verifies that the target nftables table and systemd units are exclusively S5M-owned. It removes only those exact S5M resources, verifies the result, and returns evidence. Unknown ownership means refuse and leave protection in place.
8. Master reports disabled only after receiving and durably recording the matching successful Agent acknowledgement. Offline or lost acknowledgement remains pending/unknown.

## Non-negotiable safety rules

- An empty allowlist remains enabled deny-all; it is never interpreted as disable.
- Never accept arbitrary shell commands, executable paths, nftables text, container names, or unit names from the Agent.
- Never flush the whole nftables ruleset or touch Docker chains, SSH rules, or unrelated services.
- Serialize apply, reconcile, and disable operations under the same host lock.
- Recheck Docker publications immediately before teardown; the earlier read-only inspection is not authority to skip the recheck.
- Use the existing Agent command ID and monotonically increasing policy generation for stale/replay rejection. Do not create a second challenge/token subsystem.
- If nftables removal or verification fails, restore the exact previously captured S5M-owned table. If rollback cannot be verified, report a partial failure and never claim disabled.
- Stop only exact S5M-owned units. Do not stop the executor until its final result has been returned.
- Keep the disabled state and generation durable so an older delayed apply cannot silently re-enable an obsolete policy.
- Preserve audit history. Do not delete unrelated files or host firewall state.

## Current implementation boundary

The Linux Docker controller supports a read-only publication inspection. The host executor exposes the typed inspect operation and returns the normalized snapshot without writing challenge state or changing host state. The Master disable endpoint, UI confirmation, executor teardown operation, rollback, and end-to-end acknowledgement are not implemented. Until those pieces are complete, the UI must not offer a working disable switch.

## Acceptance

- Loopback-only publications do not require the external-exposure confirmation.
- Wildcard, blank, public, and private-LAN bindings require explicit confirmation.
- Changed container ID or published bindings between inspection and execution rejects the disable request without changing host state.
- Unknown nftables ownership, unknown systemd state, stale command, or offline Agent never results in a disabled status.
- Tests prove that only the S5M-owned table and exact S5M units are affected and that rollback restores the prior protection.

## nftables ownership marker (implemented prerequisite)

Newly rendered normal and Docker-prestart tables carry the exact table comment
`s5m-agent-host-isolation-owned-v1`. The controller refuses to replace an
existing table unless that exact marker is present, and verifies the marker
again after applying a candidate. A same-named table without the marker,
including a table created by an older S5M build, is treated as unowned: the
controller leaves it untouched and fails closed. This intentionally blocks
automatic legacy-table replacement until a separately tested, strict legacy
migration path exists. It does not enable disable/teardown.
