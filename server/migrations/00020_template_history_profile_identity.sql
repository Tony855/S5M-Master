-- Preserve the template profile identity associated with each rollback snapshot.
-- Existing template-sourced history belongs to the migrated legacy default profile.
ALTER TABLE node_template_history
    ADD COLUMN previous_template_id TEXT NULL
        REFERENCES mihomo_template_profiles(template_id) ON DELETE RESTRICT;

UPDATE node_template_history
SET previous_template_id = 'default'
WHERE previous_source = 'template';
