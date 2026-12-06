-- The controller no longer owns a global Mihomo configuration lifecycle.
-- Per-Agent approved YAML and immutable Agent Apply snapshots are authoritative.
DELETE FROM settings WHERE key = 'config_yaml';
DROP TABLE IF EXISTS config_versions;
DROP SEQUENCE IF EXISTS config_versions_version_seq;
