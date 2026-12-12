-- Bind immutable Apply snapshots to the exact N:M authorization revision used to render them.
ALTER TABLE agent_apply_transactions
    ADD COLUMN authorization_revision BIGINT NOT NULL DEFAULT 0 CHECK (authorization_revision >= 0);

-- One-time, Apply-bound authorization to clear an Agent's durable revocation Fence.
-- The authorization and its exact ACK are durable; delivery uses the existing authenticated WebSocket.
CREATE TABLE agent_authorization_revocation_clear_outbox (
    clear_authorization_id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    agent_id UUID NOT NULL REFERENCES agent_identities(agent_id) ON DELETE RESTRICT,
    machine_code TEXT NOT NULL,
    supersedes_event_id UUID NOT NULL REFERENCES agent_authorization_revocation_outbox(event_id) ON DELETE RESTRICT,
    supersedes_revoke_epoch BIGINT NOT NULL CHECK (supersedes_revoke_epoch > 0),
    supersedes_authorization_revision BIGINT NOT NULL CHECK (supersedes_authorization_revision > 0),
    current_authorization_revision BIGINT NOT NULL CHECK (current_authorization_revision > supersedes_authorization_revision),
    grant_set_sha256 TEXT NOT NULL CHECK (grant_set_sha256 ~ '^[0-9a-f]{64}$'),
    apply_transaction_id UUID NOT NULL REFERENCES agent_apply_transactions(transaction_id) ON DELETE RESTRICT,
    apply_request_id TEXT NOT NULL CHECK (length(apply_request_id) BETWEEN 1 AND 128),
    apply_generation BIGINT NOT NULL CHECK (apply_generation > 0),
    issued_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    expires_at TIMESTAMPTZ NOT NULL DEFAULT (CURRENT_TIMESTAMP + INTERVAL '5 minutes'),
    delivery_state TEXT NOT NULL DEFAULT 'pending' CHECK (delivery_state IN ('pending','acknowledged')),
    ack_payload JSONB,
    ack_sha256 BYTEA,
    acknowledged_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    UNIQUE (supersedes_event_id),
    CHECK (expires_at > issued_at),
    CHECK (ack_sha256 IS NULL OR octet_length(ack_sha256) = 32),
    CHECK (
      (delivery_state='pending' AND ack_payload IS NULL AND ack_sha256 IS NULL AND acknowledged_at IS NULL)
      OR
      (delivery_state='acknowledged' AND ack_payload IS NOT NULL AND ack_sha256 IS NOT NULL AND acknowledged_at IS NOT NULL)
    )
);
CREATE INDEX idx_agent_revocation_clear_pending
    ON agent_authorization_revocation_clear_outbox(machine_code, created_at)
    WHERE delivery_state='pending';
