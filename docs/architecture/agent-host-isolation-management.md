# Agent Host Isolation management contract

Status: implementation contract; not production acceptance.
Scope: `Tony855/S5M-Master`, Linux Docker Agent only. RouterOS is excluded.

## Existing implementation reused

The Linux Host controller and its installer are already present:

- `scripts/lib/linux-docker-host-isolation.py`
- `scripts/lib/install-s5m-agent-host-isolation.py`
- Policy path: `/etc/s5m-agent/host-isolation.json`
- Policy shape: `{"version":1,"trusted_sources":{"ipv4":[],"ipv6":[]}}`

The controller strictly validates IPv4/IPv6 CIDRs, rejects duplicates, family mismatches and `/0`, and manages only the S5M-owned nftables table. Empty trusted-source arrays mean deny all remote sources. The UI/API must preserve these semantics.

## UI contract

Entry point: Node device management -> selected Linux Docker Agent -> Security -> Host access allowlist.

- One independent policy per Agent machine code.
- IPv4 and IPv6 are separate lists; each entry is a canonical IP/CIDR.
- Multiline paste accepts one address/CIDR per line and classifies the address family automatically.
- Validate syntax, prefix, family and duplicates before submission. Reject hostnames, blank entries and default routes.
- Support add, remove and bulk remove; show the complete current list and unsaved changes.
- Hide this feature for RouterOS and unknown runtime platforms. Do not infer Linux Docker from OS text alone; require an authenticated, fresh runtime-platform capability.
- Display desired state separately from observed Agent state: desired generation/digest, pending command, last acknowledgement, applied generation/digest, last reconcile time, health and sanitized error.
- An offline Agent must show pending/not applied, never success.

## Control-plane contract

- Admin-only read and write endpoints; validate the authenticated Agent identity and current binding on every mutation.
- Persist per-node desired policy, monotonically increasing generation, canonical SHA-256, actor, timestamp and operation result. Never use a global policy.
- Serialize policy mutations with Agent command delivery and binding revocation using the existing per-node command lock.
- Use the existing authenticated Agent-initiated WebSocket command/ACK channel. A command carries an immutable policy snapshot, generation and digest. The Agent must reject stale generations and verify the digest before execution.
- ACK is durable and idempotent by command ID. The desired policy remains distinct from the last successfully applied policy.
- Audit every create/update/remove/enable/disable action with machine code, actor, before/after digest, generation, result and timestamp. Never log credentials or bearer tokens.

## Agent execution contract

- Linux Docker only. Invoke the existing Host controller through a narrowly scoped, typed interface; do not introduce a second firewall manager.
- Write the root-owned JSON policy atomically with restrictive permissions, validate it, apply it, and verify the live S5M-owned nftables table before reporting success.
- On failure, retain the last-known effective protection and report a failed ACK with a sanitized diagnostic. Do not acknowledge desired state as applied.
- Reconcile the persisted desired generation after restart and report observed state through authenticated status/ACK.
- Do not clear the firewall table or stop the boot guard as a shortcut for disabling the feature.
- A disable request is a distinct lifecycle operation, not an empty allowlist. Before removing S5M-owned protection, inspect current Docker publications and require an explicit, separately confirmed unsafe-exposure acknowledgement if any non-loopback Agent publication remains. Never touch SSH or unrelated firewall resources.
- If teardown cannot be proven safe, reject disable and keep the last-known protection.

## Current implementation boundary\n\nThe first backend slice now provides strict CIDR normalization, per-Agent desired-state persistence, optimistic generation checks, admin-only HTTP route registration, and generic-settings redaction. The API explicitly reports `pending_agent_protocol`; it does not claim that a firewall policy was delivered or applied. Durable audit storage, authenticated Agent command execution/ACK, observed-state persistence, safe-disable execution, and the management UI remain outstanding.\n\n## Rollout and acceptance gates

1. Add backend persistence, strict DTO validation, generation/digest handling, admin-only endpoints and audit tests.
2. Add Agent command execution, durable journal/replay behavior, restart reconciliation and Linux-only runtime tests.
3. Add the per-device UI, bulk CIDR editor, status projection and responsive tests.
4. Run exact-Head CI; do not merge on partial checks.
5. Perform separate Linux Docker host acceptance for IPv4/IPv6, trusted/untrusted sources, INPUT and FORWARD paths, restart/recreation and safe-disable behavior. CI mocks do not constitute host acceptance.
6. No production deployment or production firewall changes are included without separate explicit approval.
