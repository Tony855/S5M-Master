-- Record the Agent's second-phase receipt independently from the controller's
-- durable Applied acknowledgement. Existing acknowledged transactions remain
-- activation-pending until the Agent proves local Managed activation.
ALTER TABLE agent_apply_transactions
    ADD COLUMN activation_state TEXT NOT NULL DEFAULT 'pending'
        CHECK (activation_state IN ('pending', 'activated')),
    ADD COLUMN activation_sha256 TEXT NOT NULL DEFAULT ''
        CHECK (activation_sha256 = '' OR activation_sha256 ~ '^[0-9a-f]{64}$'),
    ADD COLUMN activation_smartdns_sha256 TEXT NOT NULL DEFAULT ''
        CHECK (activation_smartdns_sha256 = '' OR activation_smartdns_sha256 ~ '^[0-9a-f]{64}$'),
    ADD COLUMN activated_at TIMESTAMPTZ;

CREATE INDEX idx_agent_apply_activation_pending
    ON agent_apply_transactions(agent_id, generation DESC)
    WHERE apply_state = 'acknowledged' AND activation_state = 'pending';
