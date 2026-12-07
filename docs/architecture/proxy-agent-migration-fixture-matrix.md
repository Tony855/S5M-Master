# PostgreSQL authorization migration fixture matrix

Status: required test plan for Master and S5M-Agent-SmartDNS migrations.
This file is a test contract, not evidence that the fixtures have already run.

## Historical baseline

Construct a disposable PostgreSQL 17 database at the exact schema immediately
before the target authorization migration. Do not create the target tables in
the fixture. Seed legacy `settings`, `proxies`, identity, and any prior
binding rows using the historical schema rather than the current schema.

## Required fixture populations

1. Registered Agent A: non-empty allocated credential and authenticated
   `agent_lastseen_<machine_code>` proof.
2. Preallocated Agent B: non-empty credential but no last-seen proof.
3. Ordinary proxy rows: one referencing registered A and one referencing B.
4. GLOBAL proxy row: `machine_code='__GLOBAL__'`.
5. Empty and NULL machine-code proxy rows.
6. Unknown non-empty machine code with no matching credential/identity.
7. Existing identity rows with and without `registered_at`, where the
   historical migration sequence permits them.
8. For Agent's two-stage path, include the state after 00003 but before 00006:
   preallocated credentials may have provisional active grants that 00006 must
   revoke while preserving proven registered grants.

## Expected results

- A is marked registered only when authenticated last-seen proof exists.
- B is never treated as registered based only on token allocation.
- A's ordinary legacy association is active.
- B's ordinary association blocks the migration (or is revoked by the later
  registration-proof migration, according to the exact historical stage).
- GLOBAL grants are copied only to Agents proven registered at migration time.
- A later registration receives no implicit GLOBAL grant.
- Empty/NULL machine code creates no grant.
- Unknown non-empty machine code aborts the migration and leaves no partial
  schema or authorization changes.
- Existing revoked rows remain revoked; rerunning migration never resurrects
  them or duplicates grants.

## Failure injection and restart

Inject failure at these boundaries in a disposable database:

1. immediately after the migration's first DDL statement;
2. after identity backfill;
3. after registration proof recovery;
4. after ordinary binding copy;
5. after GLOBAL binding copy;
6. after indexes are created but before migration version is recorded.

For each point, terminate the migration process/connection, restart the normal
migration runner, and assert:

- the migration runner's transaction semantics leave either the complete
  migration or the exact pre-migration state;
- the schema migration version is recorded exactly once;
- no partially authorized rows are visible;
- retry is deterministic and idempotent;
- an intentionally unresolved unknown machine code continues to block safely
  until the fixture is corrected;
- database advisory lock is released after failure.

For the Agent 00003 + 00006 path, run the 00003 migration, inject/retain the
historical intermediate state, then run 00006 and verify all unproven grants
are revoked. Also test a failure and restart during 00006.

## Runner assertions

Run with both the admin and application PostgreSQL roles. Verify the
application role has only the required DDL/DML privileges and cannot bypass
authorization checks. Use isolated database names and bounded cleanup timeouts.
Test PostgreSQL 17 explicitly. A test skipped because database URLs are absent
does not count as a passing migration fixture test.

## Completion evidence

Attach the fixture matrix result, exact migration versions, SQL assertions,
failure injection point, recovery attempt, and final row counts to both PRs.
