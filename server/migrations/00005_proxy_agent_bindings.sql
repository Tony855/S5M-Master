-- Migration 00002 historically seeded identities from allocated credentials,
-- which can exist before an Agent has actually registered. Keep identity and
-- registration state separate: only a successful registration may set
-- registered_at. Existing registrations are conservatively proven by the
-- authenticated Agent last-seen marker written by the WebSocket heartbeat.
CREATE TABLE IF NOT EXISTS agent_identities (
    agent_id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    machine_code TEXT NOT NULL UNIQUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    registered_at TIMESTAMPTZ
);
ALTER TABLE agent_identities
    ADD COLUMN IF NOT EXISTS registered_at TIMESTAMPTZ;

INSERT INTO agent_identities(machine_code)
SELECT substring(key FROM length('agent_machine_') + 1)
  FROM settings
 WHERE left(key, length('agent_machine_')) = 'agent_machine_'
   AND length(substring(key FROM length('agent_machine_') + 1)) > 0
   AND BTRIM(value) <> ''
ON CONFLICT(machine_code) DO NOTHING;

-- Recover historical registration proof without treating preallocated tokens
-- as registered Agents. Token allocation alone never sets agent_lastseen_*.
UPDATE agent_identities a
   SET registered_at = COALESCE(a.registered_at, a.created_at)
 WHERE a.registered_at IS NULL
   AND EXISTS (
       SELECT 1
         FROM settings s
        WHERE s.key = 'agent_lastseen_' || a.machine_code
          AND BTRIM(s.value) <> ''
   );

-- Explicit many-to-many proxy authorization.
-- This is an additive migration: legacy machine_code remains untouched until
-- every reader/writer has moved to proxy_agent_bindings in a later change.
--
-- Fail closed rather than silently dropping a legacy association whose Agent
-- identity cannot be proven from the registered per-Agent credentials.
DO $$
DECLARE
    unresolved_count BIGINT;
BEGIN
    SELECT COUNT(*)
      INTO unresolved_count
      FROM proxies p
      LEFT JOIN agent_identities a
        ON a.machine_code = p.machine_code
       AND a.registered_at IS NOT NULL
     WHERE BTRIM(COALESCE(p.machine_code, '')) NOT IN ('', '__GLOBAL__')
       AND a.agent_id IS NULL;

    IF unresolved_count > 0 THEN
        RAISE EXCEPTION
            'proxy authorization migration blocked: % proxy rows reference unknown machine_code values',
            unresolved_count;
    END IF;
END
$$;

CREATE TABLE proxy_agent_bindings (
    proxy_id BIGINT NOT NULL REFERENCES proxies(id) ON DELETE CASCADE,
    agent_id UUID NOT NULL REFERENCES agent_identities(agent_id) ON DELETE RESTRICT,
    state TEXT NOT NULL DEFAULT 'active'
        CHECK (state IN ('active', 'revoked')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    revoked_at TIMESTAMPTZ,
    PRIMARY KEY (proxy_id, agent_id),
    CHECK (
        (state = 'active' AND revoked_at IS NULL)
        OR
        (state = 'revoked' AND revoked_at IS NOT NULL)
    )
);

-- Preserve ordinary single-Agent grants as explicit relations.
INSERT INTO proxy_agent_bindings(proxy_id, agent_id, state)
SELECT p.id, a.agent_id, 'active'
  FROM proxies p
  JOIN agent_identities a
    ON a.machine_code = p.machine_code
   AND a.registered_at IS NOT NULL
 WHERE BTRIM(COALESCE(p.machine_code, '')) NOT IN ('', '__GLOBAL__')
ON CONFLICT (proxy_id, agent_id) DO NOTHING;

-- Legacy GLOBAL means every Agent registered at migration time, not future
-- Agents. Future Agents receive no implicit grant.
INSERT INTO proxy_agent_bindings(proxy_id, agent_id, state)
SELECT p.id, a.agent_id, 'active'
  FROM proxies p
 CROSS JOIN agent_identities a
 WHERE p.machine_code = '__GLOBAL__'
   AND a.registered_at IS NOT NULL
ON CONFLICT (proxy_id, agent_id) DO NOTHING;

CREATE INDEX idx_proxy_agent_bindings_agent_state
    ON proxy_agent_bindings(agent_id, state, proxy_id);
CREATE INDEX idx_proxy_agent_bindings_proxy_state
    ON proxy_agent_bindings(proxy_id, state, agent_id);
