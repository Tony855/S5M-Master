-- Remove obsolete Master-side SmartDNS runtime settings.
-- Historical Apply transaction columns are intentionally retained for V1 recovery.
DELETE FROM settings
WHERE starts_with(key, 'smartdns_config_')
   OR starts_with(key, 'smartdns_enabled_')
   OR starts_with(key, 'smartdns_routing_config_')
   OR key IN ('smartdns_routing_config', 'smartdns_routing_migrated_v1');
