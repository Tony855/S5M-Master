-- Durable Agent identity and immutable Apply snapshots. Existing machine_code
-- credentials remain the authentication input; this table gives each registered
-- Agent a stable UUID that is never derived from a mutable display identifier.
CREATE TABLE agent_identities (
    agent_id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    machine_code TEXT NOT NULL UNIQUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

-- Preserve identities for all currently registered dedicated Agent credentials.
INSERT INTO agent_identities(machine_code)
SELECT substring(key FROM length('agent_machine_') + 1)
FROM settings
WHERE left(key, length('agent_machine_')) = 'agent_machine_'
  AND length(substring(key FROM length('agent_machine_') + 1)) > 0
  AND BTRIM(value) <> ''
ON CONFLICT(machine_code) DO NOTHING;

CREATE TABLE agent_apply_transactions (
    transaction_id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    agent_id UUID NOT NULL REFERENCES agent_identities(agent_id) ON DELETE RESTRICT,
    generation BIGINT NOT NULL CHECK (generation > 0),
    request_id TEXT NOT NULL CHECK (length(request_id) BETWEEN 1 AND 128),
    policy_yaml TEXT NOT NULL,
    policy_sha256 TEXT NOT NULL CHECK (policy_sha256 ~ '^[0-9a-f]{64}$'),
    smartdns_yaml TEXT NOT NULL DEFAULT '',
    smartdns_sha256 TEXT NOT NULL DEFAULT '' CHECK (smartdns_sha256 = '' OR smartdns_sha256 ~ '^[0-9a-f]{64}    apply_state TEXT NOT NULL CHECK (apply_state IN ('pending', 'acknowledged', 'failed')),
    applied_sha256 TEXT NOT NULL DEFAULT '',
    applied_smartdns_sha256 TEXT NOT NULL DEFAULT '',
    rollback_state TEXT NOT NULL DEFAULT '',
    result_message TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    UNIQUE(agent_id, generation),
    UNIQUE(agent_id, request_id)
);

-- Only one unresolved transaction may exist per Agent. Failed and acknowledged
-- transactions are immutable history and permit a strictly newer generation.
CREATE UNIQUE INDEX idx_agent_apply_one_pending
    ON agent_apply_transactions(agent_id)
    WHERE apply_state = 'pending';
CREATE INDEX idx_agent_apply_history
    ON agent_apply_transactions(agent_id, generation DESC);
),
    ingress_contract JSONB NOT NULL DEFAULT '{}'::jsonb,
    apply_state TEXT NOT NULL CHECK (apply_state IN ('pending', 'acknowledged', 'failed')),
    applied_sha256 TEXT NOT NULL DEFAULT '',
    applied_smartdns_sha256 TEXT NOT NULL DEFAULT '',
    rollback_state TEXT NOT NULL DEFAULT '',
    result_message TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    UNIQUE(agent_id, generation),
    UNIQUE(agent_id, request_id)
);

-- Only one unresolved transaction may exist per Agent. Failed and acknowledged
-- transactions are immutable history and permit a strictly newer generation.
CREATE UNIQUE INDEX idx_agent_apply_one_pending
    ON agent_apply_transactions(agent_id)
    WHERE apply_state = 'pending';
CREATE INDEX idx_agent_apply_history
    ON agent_apply_transactions(agent_id, generation DESC);
