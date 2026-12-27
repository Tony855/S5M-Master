-- Introduce stable template identities and per-profile immutable versions.
-- The legacy global template is preserved as the "default" profile. This is
-- intentionally additive: application handlers switch to the new model in a
-- later change after migration compatibility tests are in place.

CREATE TABLE mihomo_template_profiles (
    template_id TEXT PRIMARY KEY
        CHECK (template_id ~ '^[a-z0-9][a-z0-9._-]{0,63}$'),
    display_name TEXT NOT NULL CHECK (length(BTRIM(display_name)) BETWEEN 1 AND 128),
    platform_scope TEXT NOT NULL DEFAULT 'any'
        CHECK (platform_scope IN ('any', 'linux_container', 'routeros_container')),
    draft_yaml TEXT NOT NULL DEFAULT '',
    current_version INTEGER NOT NULL DEFAULT 0 CHECK (current_version >= 0),
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE mihomo_template_profile_versions (
    template_id TEXT NOT NULL REFERENCES mihomo_template_profiles(template_id) ON DELETE RESTRICT,
    version INTEGER NOT NULL CHECK (version > 0),
    yaml_text TEXT NOT NULL,
    sha256 TEXT NOT NULL CHECK (sha256 ~ '^[0-9a-f]{64}$'),
    note TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (template_id, version)
);

-- Preserve the legacy global draft/current pointer and all immutable versions.
INSERT INTO mihomo_template_profiles (
    template_id, display_name, platform_scope, draft_yaml, current_version
)
SELECT
    'default',
    '默认模板',
    'any',
    COALESCE((SELECT value FROM settings WHERE key = 'mihomo_template_draft'), ''),
    CASE
        WHEN (SELECT value FROM settings WHERE key = 'mihomo_template_current_version') ~ '^[0-9]+$'
        THEN (SELECT value::INTEGER FROM settings WHERE key = 'mihomo_template_current_version')
        ELSE 0
    END;

INSERT INTO mihomo_template_profile_versions (
    template_id, version, yaml_text, sha256, note, created_at
)
SELECT 'default', version, yaml_text, sha256, note, created_at
FROM mihomo_template_versions;

-- Only legacy template-sourced bindings acquire a template identity.
-- Independent/unknown sources remain unbound and are not swept into the
-- default profile's future manual batch-apply selection.
ALTER TABLE node_template_bindings
    ADD COLUMN template_id TEXT NULL
        REFERENCES mihomo_template_profiles(template_id) ON DELETE RESTRICT;

UPDATE node_template_bindings
SET template_id = 'default'
WHERE source = 'template';

CREATE INDEX idx_node_template_bindings_template
    ON node_template_bindings(template_id, template_version)
    WHERE template_id IS NOT NULL;
