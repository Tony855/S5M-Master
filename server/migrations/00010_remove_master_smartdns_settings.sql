-- Remove obsolete Master-side SmartDNS runtime settings.
-- Historical Apply transaction columns are intentionally retained for V1 recovery.
DELETE FROM settings
WHERE key LIKE 'smartdns_config_%'
   OR key LIKE 'smartdns_enabled_%'
   OR key LIKE 'smartdns_routing_config_%'
   OR key IN ('smartdns_routing_config', 'smartdns_routing_migrated_v1');
