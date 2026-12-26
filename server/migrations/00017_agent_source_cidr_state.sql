CREATE TABLE agent_source_cidr_state (
    agent_id UUID PRIMARY KEY
        REFERENCES agent_identities(agent_id) ON DELETE CASCADE,
    revision BIGINT NOT NULL DEFAULT 1 CHECK (revision > 0),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

INSERT INTO agent_source_cidr_state(agent_id)
SELECT agent_id FROM agent_identities
ON CONFLICT(agent_id) DO NOTHING;
