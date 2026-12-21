-- Record a durable terminal receipt when an Agent restarts after Apply ACK
-- but before its post-readiness Activated receipt. This is distinct from a
-- successful activation and must never be treated as an active policy.
ALTER TABLE agent_apply_transactions
    DROP CONSTRAINT IF EXISTS agent_apply_transactions_activation_state_check;

ALTER TABLE agent_apply_transactions
    ADD CONSTRAINT agent_apply_transactions_activation_state_check
    CHECK (activation_state IN ('legacy_unverified', 'pending', 'activated', 'failed'));

ALTER TABLE agent_apply_transactions
    ADD COLUMN activation_failure_message TEXT NOT NULL DEFAULT '';
ALTER TABLE agent_apply_transactions
    ADD COLUMN activation_failure_applied_sha256 TEXT NOT NULL DEFAULT ''
        CHECK (activation_failure_applied_sha256 = '' OR activation_failure_applied_sha256 ~ '^[0-9a-f]{64}$');

-- Normalize failed Apply rows created before activation failure became explicit.
UPDATE agent_apply_transactions
SET activation_state = 'failed',
    activation_failure_message = COALESCE(result_message, ''),
    activation_failure_applied_sha256 = COALESCE(applied_sha256, '')
WHERE apply_state = 'failed' AND activation_state = 'pending';
