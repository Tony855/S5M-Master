-- Retire unresolved V1 Apply work before the controller switches to the
-- single Mihomo-only V2 protocol. Never rewrite protocol_version: this records
-- an explicit terminal outcome for old immutable snapshots and preserves the
-- generation history. Agents must request a fresh V2 snapshot after migration.
UPDATE agent_apply_transactions
SET apply_state = 'failed',
    activation_state = CASE
        WHEN activation_state = 'pending' THEN 'legacy_unverified'
        ELSE activation_state
    END,
    rollback_state = 'not_attempted',
    result_message = 'V1 Apply retired during Mihomo-only protocol upgrade; request a fresh V2 snapshot',
    updated_at = CURRENT_TIMESTAMP
WHERE protocol_version = 1
  AND (
      apply_state = 'pending'
      OR (apply_state = 'acknowledged' AND activation_state = 'pending')
  );

-- V1 rows that were already terminal remain immutable historical records.
-- A subsequent migration removes the now-unused V1 payload and digest columns
-- after the application no longer reads or writes them.
