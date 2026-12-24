# Agent Host Isolation disable

Scope: Linux Docker Agent only. RouterOS is excluded.

## Behavior

1. The administrator turns off Host Isolation in the existing per-Agent settings.
2. Master queues the existing `host_isolation.apply` command with `enabled=false` and a new generation.
3. The Agent asks the fixed root executor to disable Host Isolation.
4. The executor stops and disables only the four `s5m-agent-host-isolation-*` reconcile, events and boot-guard units.
5. The controller removes only `inet s5m_agent_host`, and only when its table-level S5M ownership marker matches. A missing table is an idempotent success; an unowned table is left untouched and reported as failure.
6. The executor removes the S5M policy and applied-generation files only after verified teardown, then returns the matching generation and policy digest.
7. Master reports the setting disabled only after the matching Agent acknowledgement is verified.

No Docker publication preflight, confirmation snapshot, separate disable command type, or new state machine is used.

The controller never runs `flush ruleset` and never deletes another nftables table or service.
