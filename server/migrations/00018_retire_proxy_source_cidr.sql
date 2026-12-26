-- All runtime readers/writers have moved to device-owned source pools and
-- per-device/proxy allocations. Preserve old non-default values in
-- legacy_proxy_source_cidr_archive (migration 00016) before removing the
-- obsolete proxy-level field.
ALTER TABLE proxies DROP COLUMN IF EXISTS source_cidr;
