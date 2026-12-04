# PostgreSQL-only database refactor

## Decision

This repository's Go management server will use PostgreSQL as its only supported application database.

- PostgreSQL 17+ is the supported database.
- Use pgx v5 as the PostgreSQL driver and Goose for versioned SQL migrations.
- SQLite is retired completely: no SQLite runtime driver, SQLite schema, compatibility mode, fallback mode, import path, or SQLite data migration.
- Existing SQLite files and their contents are intentionally abandoned. A fresh PostgreSQL database is initialized from the repository's canonical migrations.
- Agent runtime processes and Mihomo do not connect to PostgreSQL. Only this repository's management server accesses its own database.

## Isolation

The two S5M repositories are separate products and must keep independent data stores:

| Repository | Dedicated database |
| --- | --- |
| Tony855/S5M-Master | `s5m_master` |
| Tony855/S5M-Agent-SmartDNS | `s5m_agent_smartdns` |

The databases may be hosted by one PostgreSQL service, but must not share application tables, migration history, database credentials, or runtime ownership. No cross-database joins or runtime dependency are introduced.

## Implementation sequence

1. Inventory every database call, schema object, SQLite-specific SQL expression, backup/restore path, installer setting, test fixture, benchmark, and documentation reference.
2. Define the PostgreSQL schema and create ordered Goose migrations. Use PostgreSQL-native types and constraints: BIGINT identity keys, BOOLEAN, TIMESTAMPTZ, JSONB where structured JSON is queried, and explicit foreign keys/indexes.
3. Replace SQLite-specific storage initialization with validated PostgreSQL DSN configuration, pgx v5 connection pooling, startup ping, bounded pool settings, and migration execution. Startup must fail closed on connection or migration errors.
4. Port every query and transaction to PostgreSQL semantics. Review concurrency-sensitive Agent command queue, revocation, ACK, auth-version, config publication, and restore-security operations for row locking and transaction isolation.
5. Replace database-file backup/restore with PostgreSQL-native `pg_dump` / `pg_restore` workflows. Validate archives before restore and preserve security-state invalidation rules. Do not attempt SQLite import.
6. Replace SQLite unit fixtures with PostgreSQL integration tests using a real PostgreSQL service in CI. Add concurrency/race coverage for critical transactions.
7. Update installer, systemd environment, deployment checks, backup retention, health checks, and operator documentation for PostgreSQL-only operation.
8. Remove all SQLite dependencies and references, then run full Go tests, race tests, vet, installer checks, and AMD64/ARM64 build/runtime workflows.

## Acceptance gates

- No SQLite driver/module or SQLite-only SQL remains in production, tests, scripts, installer, or docs.
- Fresh database bootstrap works solely from Goose migrations.
- All storage/API behavior tests pass against PostgreSQL, including restart durability and concurrency tests.
- PostgreSQL connection failures and migration failures prevent the server from becoming ready.
- Backup/restore is PostgreSQL-native and has no SQLite compatibility path.
- Existing Agent WebSocket protocol and Agent/Mihomo runtime contracts remain unchanged.
- CI is green for the exact PR head before merge. Real production acceptance is not required for this software merge; any unverified deployment-only checks must be called out rather than claimed as passed.

## Scope guard

This PR is the implementation entry point. The plan is not a claim that the database conversion is already implemented. Keep changes limited to this repository. Do not copy the other repository's application code or merge its database into this one.
