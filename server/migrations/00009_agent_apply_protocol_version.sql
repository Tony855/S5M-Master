-- Version the immutable Agent Apply contract. Existing rows remain v1 and
-- continue to require the exact SmartDNS digest pair during ACK/activation.
-- New Mihomo-only transactions are v2; legacy digest columns are retained
-- for historical recovery and are written empty for v2 rows.
ALTER TABLE agent_apply_transactions
    ADD COLUMN protocol_version INTEGER NOT NULL DEFAULT 1
        CHECK (protocol_version IN (1, 2));

CREATE INDEX idx_agent_apply_protocol_version
    ON agent_apply_transactions(agent_id, protocol_version, generation DESC);
