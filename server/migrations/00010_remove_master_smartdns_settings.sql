-- Remove obsolete Master-side SmartDNS runtime settings and pending commands.
-- Historical Apply transaction columns/receipts remain for immutable V1 recovery.
DELETE FROM settings
WHERE starts_with(key, 'smartdns_config_')
   OR starts_with(key, 'smartdns_enabled_')
   OR starts_with(key, 'smartdns_routing_config_')
   OR key IN ('smartdns_routing_config', 'smartdns_routing_migrated_v1');

-- Do not redeliver commands that the SmartDNS-free Master no longer supports.
DELETE FROM settings
WHERE starts_with(key, 'agent_command_')
  AND (
      value LIKE '%set_smartdns_enabled%'
      OR value LIKE '%read_smartdns_config%'
      OR value LIKE '%configure_smartdns%'
  );

-- Remove old SmartDNS-only heartbeat fields from persisted Agent status snapshots.
UPDATE settings
SET value = (
    value::jsonb - ARRAY[
        'smartdns_image_included', 'smartdns_available',
        'smartdns_control_supported', 'smartdns_enabled',
        'smartdns_running', 'smartdns_domestic_listener',
        'smartdns_dns_healthy', 'smartdns_version',
        'smartdns_config_sha256', 'smartdns_last_error'
    ]::text[]
)::text
WHERE starts_with(key, 'agent_status_')
  AND value IS JSON OBJECT;
