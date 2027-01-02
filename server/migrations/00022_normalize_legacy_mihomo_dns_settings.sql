-- Normalize legacy Master-managed DNS settings before the plaintext-only
-- resolver validators are used by candidate generation. Preserve valid custom
-- plaintext pools; replace only values containing unsupported/non-IP endpoints.
UPDATE settings
SET value = '223.5.5.5' || E'\n' || '223.6.6.6'
WHERE key = 'bootstrap_dns'
  AND EXISTS (
      SELECT 1
      FROM regexp_split_to_table(value, E'[,;\\s]+') AS endpoint
      WHERE endpoint = ''
         OR endpoint !~ '^[0-9A-Fa-f:.]+$'
  );

UPDATE settings
SET value = '223.5.5.5' || E'\n' || '223.6.6.6'
WHERE key = 'mihomo_dns_nameservers'
  AND EXISTS (
      SELECT 1
      FROM regexp_split_to_table(value, E'[,;\\s]+') AS raw_endpoint
      CROSS JOIN LATERAL (
          SELECT regexp_replace(raw_endpoint, '^(udp|tcp)://', '', 'i') AS endpoint
      ) AS parsed
      WHERE raw_endpoint = ''
         OR parsed.endpoint !~ '^\\[?[0-9A-Fa-f:.]+\\]?(:[0-9]{1,5})?$'
  );

-- The DNS egress switch was introduced with the plaintext-only policy.
-- Missing/invalid historical values must retain the secure DIRECT default.
INSERT INTO settings(key, value)
VALUES ('mihomo_dns_proxy_enabled', 'false')
ON CONFLICT(key) DO UPDATE
SET value = 'false'
WHERE lower(trim(settings.value)) NOT IN ('true', 'false');
