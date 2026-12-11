-- Durable, replay-safe revocation delivery over the existing authenticated Agent control channel.
-- No independent recovery bearer, ticket table, endpoint or transport is introduced.
-- Handlers must not claim the protocol is active until lease claiming, ACK
-- verification and Agent isolation receipts are implemented end-to-end.

ALTER TABLE agent_authorization_revocation_outbox
    ADD COLUMN authorization_revision BIGINT NOT NULL DEFAULT 0
        CHECK (authorization_revision >= 0),
    ADD COLUMN lease_token UUID,
    ADD COLUMN lease_expires_at TIMESTAMPTZ,
    ADD COLUMN delivery_attempts INTEGER NOT NULL DEFAULT 0
        CHECK (delivery_attempts >= 0),
    ADD COLUMN last_attempt_at TIMESTAMPTZ,
    ADD COLUMN next_attempt_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    ADD COLUMN ack_payload JSONB,
    ADD COLUMN ack_sha256 BYTEA,
    ADD COLUMN ack_received_at TIMESTAMPTZ,
    ADD CONSTRAINT agent_revocation_outbox_lease_pair_check
        CHECK ((lease_token IS NULL) = (lease_expires_at IS NULL)),
    ADD CONSTRAINT agent_revocation_outbox_ack_digest_check
        CHECK (ack_sha256 IS NULL OR octet_length(ack_sha256) = 32),
    ADD CONSTRAINT agent_revocation_outbox_ack_receipt_check
        CHECK (
            ack_received_at IS NULL
            OR (delivery_state = 'acknowledged' AND ack_payload IS NOT NULL
                AND ack_sha256 IS NOT NULL AND acknowledged_at IS NOT NULL)
        );

CREATE INDEX idx_agent_revocation_outbox_due
    ON agent_authorization_revocation_outbox(next_attempt_at, created_at, event_id)
    WHERE delivery_state = 'pending';

CREATE INDEX idx_agent_revocation_outbox_expired_lease
    ON agent_authorization_revocation_outbox(lease_expires_at)
    WHERE delivery_state = 'pending' AND lease_token IS NOT NULL;

ALTER TABLE agent_identities
    ADD COLUMN authorization_revision BIGINT NOT NULL DEFAULT 0
        CHECK (authorization_revision >= 0);

