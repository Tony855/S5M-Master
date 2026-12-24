CREATE TABLE IF NOT EXISTS agent_host_isolation_audit (
    id BIGSERIAL PRIMARY KEY,
    machine_code TEXT NOT NULL,
    actor_username TEXT NOT NULL,
    action TEXT NOT NULL CHECK (action IN ('policy_updated','policy_retry','apply_succeeded','apply_failed')),
    generation BIGINT NOT NULL CHECK (generation > 0),
    policy_sha256 CHAR(64) NOT NULL,
    before_state JSONB,
    after_state JSONB NOT NULL,
    result_status TEXT NOT NULL DEFAULT '',
    result_message TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_agent_host_isolation_audit_machine_created
    ON agent_host_isolation_audit(machine_code, created_at DESC, id DESC);

CREATE INDEX IF NOT EXISTS idx_agent_host_isolation_audit_created
    ON agent_host_isolation_audit(created_at DESC, id DESC);
