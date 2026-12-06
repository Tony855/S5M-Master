-- Existing acknowledged transactions predate the activation receipt protocol.
-- Preserve them as legacy-unverified rather than falsely claiming activation.
-- New transactions use pending and become activated only after an authenticated
-- Agent receipt bound to the immutable request, generation and digest pair.
ALTER TABLE agent_apply_transactions
    ADD COLUMN activation_state TEXT NOT NULL DEFAULT 'legacy_unverified'
        CHECK (activation_state IN ('legacy_unverified', 'pending', 'activated')),
    ADD COLUMN activation_sha256 TEXT NOT NULL DEFAULT ''
        CHECK (activation_sha256 = '' OR activation_sha256 ~ '^[0-9a-f]{64}$'),
    ADD COLUMN activation_smartdns_sha256 TEXT NOT NULL DEFAULT ''
        CHECK (activation_smartdns_sha256 = '' OR activation_smartdns_sha256 ~ '^[0-9a-f]{64}$'),
    ADD COLUMN activated_at TIMESTAMPTZ;

ALTER TABLE agent_apply_transactions
    ALTER COLUMN activation_state SET DEFAULT 'pending';

CREATE INDEX idx_agent_apply_activation_pending
    ON agent_apply_transactions(agent_id, generation DESC)
    WHERE apply_state = 'acknowledged' AND activation_state = 'pending';
