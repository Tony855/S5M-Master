-- Monotonic authorization-set revision on the stable Agent identity.
-- Every grant-set replacement and credential revocation increments this value
-- in the same transaction as the binding/outbox mutation.
ALTER TABLE agent_identities
    ADD COLUMN authorization_revision BIGINT NOT NULL DEFAULT 0
        CHECK (authorization_revision >= 0);

-- Existing outbox rows predate authoritative revisions. They remain historical
-- records and are not eligible for a new receiver/ACK protocol based on revision.
