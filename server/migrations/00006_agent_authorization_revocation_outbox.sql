-- Durable authorization-revocation state and delivery outbox.
-- The outbox row is committed in the same transaction as credential and grant
-- revocation, so a controller restart cannot lose the revoke notification.
CREATE TABLE agent_authorization_revocation_state (
    agent_id UUID PRIMARY KEY REFERENCES agent_identities(agent_id) ON DELETE RESTRICT,
    revoke_epoch BIGINT NOT NULL DEFAULT 0 CHECK (revoke_epoch >= 0),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE agent_authorization_revocation_outbox (
    event_id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    agent_id UUID NOT NULL REFERENCES agent_identities(agent_id) ON DELETE RESTRICT,
    machine_code TEXT NOT NULL,
    event_type TEXT NOT NULL CHECK (event_type = 'authorization_revoked'),
    revoke_epoch BIGINT NOT NULL CHECK (revoke_epoch > 0),
    revoked_proxy_ids JSONB NOT NULL DEFAULT '[]'::jsonb
        CHECK (jsonb_typeof(revoked_proxy_ids) = 'array'),
    delivery_state TEXT NOT NULL DEFAULT 'pending'
        CHECK (delivery_state IN ('pending', 'acknowledged')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    acknowledged_at TIMESTAMPTZ,
    UNIQUE (agent_id, revoke_epoch),
    CHECK (
        (delivery_state = 'pending' AND acknowledged_at IS NULL)
        OR
        (delivery_state = 'acknowledged' AND acknowledged_at IS NOT NULL)
    )
);

CREATE INDEX idx_agent_authorization_revocation_outbox_pending
    ON agent_authorization_revocation_outbox(created_at, event_id)
    WHERE delivery_state = 'pending';
