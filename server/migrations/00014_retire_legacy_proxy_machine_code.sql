-- Retire the legacy per-proxy machine_code selector.
-- Migration 00005 already materialized both ordinary single-Agent grants and
-- legacy GLOBAL grants into explicit proxy_agent_bindings. Keep those edges
-- as the sole authorization source and clear the compatibility column.
UPDATE proxies
   SET machine_code = ''
 WHERE COALESCE(machine_code, '') <> '';
