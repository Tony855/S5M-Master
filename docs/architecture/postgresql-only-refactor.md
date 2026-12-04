# PostgreSQL-only database refactor

## Decision

This repository's Go management server will use PostgreSQL as its only supported application database.

- PostgreSQL 17+ is the supported database.
- Use the pgx v5 stdlib driver through database/sql, with project-owned PostgreSQL placeholder rebinding and an embedded, forward-only SQL migration runner with advisory locking. Do not use a migration dependency that reintroduces SQLite into the module graph.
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
2. Define the PostgreSQL schema and create ordered embedded SQL migrations. Use PostgreSQL-native types and constraints: BIGINT identity keys, BOOLEAN, TIMESTAMPTZ, JSONB where structured JSON is queried, and indexes/constraints required by the current data model.
3. Replace SQLite-specific storage initialization with validated PostgreSQL DSN configuration, pgx v5 connection pooling, startup ping, bounded pool settings, and migration execution. Startup must fail closed on connection or migration errors.
4. Port every query and transaction to PostgreSQL semantics. Review concurrency-sensitive Agent command queue, revocation, ACK, auth-version, config publication, and restore-security operations for row locking and transaction isolation.
5. Replace database-file backup/restore with PostgreSQL-native `pg_dump` / `pg_restore` workflows. Validate archives before restore and preserve security-state invalidation rules. Do not attempt SQLite import.
6. Replace SQLite unit fixtures with PostgreSQL integration tests using a real PostgreSQL service in CI. Add concurrency/race coverage for critical transactions.
7. Update installer, systemd environment, deployment checks, backup retention, health checks, and operator documentation for PostgreSQL-only operation.
8. Remove all SQLite dependencies and references, then run full Go tests, race tests, vet, installer checks, and AMD64/ARM64 build/runtime workflows.

## Acceptance gates

- No SQLite driver/module or SQLite-only SQL remains in production, tests, scripts, installer, or docs.
- Fresh database bootstrap works solely from embedded PostgreSQL SQL migrations.
- All storage/API behavior tests pass against PostgreSQL, including restart durability and concurrency tests.
- PostgreSQL connection failures and migration failures prevent the server from becoming ready.
- Backup/restore is PostgreSQL-native and has no SQLite compatibility path.
- Existing Agent WebSocket protocol and Agent/Mihomo runtime contracts remain unchanged.
- CI is green for the exact PR head before merge. Real production acceptance is not required for this software merge; any unverified deployment-only checks must be called out rather than claimed as passed.

## Scope guard

This PR is the implementation entry point. The plan is not a claim that the database conversion is already implemented. Keep changes limited to this repository. Do not copy the other repository's application code or merge its database into this one.

## Initial source audit — 2026-12-04

The following SQLite coupling is confirmed on the repository's `main` branch and must be removed, not shimmed:

- `server/go.mod`: direct `modernc.org/sqlite` dependency and SQLite-only transitive dependencies.
- `server/internal/app/store.go` (1,034 lines): SQLite file DSN, WAL/foreign-key/busy-timeout pragmas, single-connection pool, inline schema creation, PRAGMA table introspection, SQLite compatibility migrations, question-mark placeholders, and SQLite-specific `INSERT OR IGNORE` / `sqlite_master` logic.
- `server/internal/app/template.go`: creates three additional tables at application startup, including an `AUTOINCREMENT` history key; this schema must move into the embedded PostgreSQL migration set.
- `server/internal/app/handlers.go` (3,600+ lines): database-file download/restore, temporary SQLite snapshots, `PRAGMA integrity_check`, WAL checkpoint, atomic file replacement, and SQLite-specific rollback assumptions.
- `server/internal/app/router.go`: startup calls `OpenStore(cfg.DBPath)`; health checks ping the database. The new PostgreSQL DSN and migration readiness must be wired here.
- Additional SQL access exists in `agent_websocket.go`, `smartdns_ingress_readiness.go`, and the template subsystem. All SQL callers—not only `store.go`—must be covered.
- Native installer `scripts/server-installer/20-transaction.sh` snapshots `s5m.db` with `sqlite3 .backup`, validates with `PRAGMA quick_check`, and restores the SQLite file plus WAL/SHM sidecars during rollback.
- `scripts/server-installer/30-runtime.sh`, `server/Dockerfile`, `server/docker-compose.yml`, installation docs, and installer-validation assertions hard-code the SQLite path and tools.
- Tests and benchmarks create SQLite files directly, inspect `sqlite_master` / PRAGMA metadata, and assert file-copy backup/restore behavior. Replace these with PostgreSQL-backed tests; do not retain SQLite test fixtures as a compatibility test suite.

### PostgreSQL conversion risks to address

1. **Parameter binding:** the existing SQL uses `?` placeholders. PostgreSQL requires numbered placeholders. Select and test one consistent binding strategy across DB, transaction, prepared-statement, and context-aware calls.
2. **Boolean representation:** SQLite stores `enabled` as integer and code uses `b2i`; migrate to PostgreSQL BOOLEAN and remove integer conversion assumptions.
3. **Time representation:** timestamps are currently formatted as RFC3339 strings. Store native TIMESTAMPTZ and scan/serialize consistently without changing API timestamp contracts.
4. **Concurrency:** current command queue/revocation/ACK correctness depends on SQLite's single-connection serialization and in-process per-Agent locks. PostgreSQL must enforce correctness across multiple server processes using row-level locks, unique constraints, and explicit transaction isolation; process-local locks are not a substitute.
5. **Conditional writes:** node config compare-and-set uses SQLite conflict/upsert semantics. Preserve atomic compare-and-set behavior under concurrent writers.
6. **Backup/restore:** file rename and WAL checkpoint cannot be translated literally. Replace with a PostgreSQL custom-format dump, isolated restore/validation database, security-state invalidation, and controlled restore transaction/swap strategy. Installer rollback must restore database state through PostgreSQL tooling, not copy data-directory files.
7. **Schema ownership:** move all startup-created tables into ordered embedded PostgreSQL migrations. Application startup must not mutate schema outside the migration system.
8. **No legacy import:** do not inspect, convert, attach, or import existing `s5m.db` files. Fresh PostgreSQL bootstrap is the only supported installation path.

The two repositories have similar storage foundations but different application behavior and source revisions. This inventory is not permission to copy one repository's implementation into the other; each PR must independently reconcile its own call sites, workflows, tests, and runtime configuration.
