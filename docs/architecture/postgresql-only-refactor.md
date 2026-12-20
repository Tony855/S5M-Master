> **历史设计记录（已被当前单仓库源码所有权架构取代）**：本文中 S5M-Master 与独立 S5M-Agent-SmartDNS 两套数据库/角色/数据目录的对照仅描述当时的双仓库方案，不适用于当前实现。当前 Agent 源码归属和数据库边界以 [Agent source of truth](../AGENT-SOURCE-OF-TRUTH.md) 与 [PostgreSQL 实现说明](../../server/POSTGRESQL.md) 为准。

# PostgreSQL-only database architecture

## Decision

The S5M-Master management server uses PostgreSQL 17+ as its only supported application database.

- Driver: pgx v5 through database/sql.
- Migrations: repository-owned embedded SQL files, applied in ascending version order by a forward-only runner.
- Migration integrity: SHA-256 checksums prevent edits to already-applied migrations; a PostgreSQL advisory lock serializes concurrent startup.
- Existing SQLite database files are not read, imported, converted, or migrated. Installation always initializes a fresh PostgreSQL database.
- Agent runtime processes and Mihomo do not connect to this database.

## Product isolation

S5M-Master and S5M-Agent-SmartDNS are independent products. They may use the same PostgreSQL server, but never share a database, database role, schema history, product identity, data directory, or backup directory.

| Setting | S5M-Master | S5M-Agent-SmartDNS |
| --- | --- | --- |
| Database | `s5m_master` | `s5m_agent_smartdns` |
| Application role | `s5m_master_app` | `s5m_agent_smartdns_app` |
| Maintenance role | `s5m_master_maintenance` | `s5m_agent_smartdns_maintenance` |
| Native data root | `/var/lib/s5m-master-server` | `/var/lib/s5m-agent-smartdns-server` |
| Environment file | `/etc/s5m-master-server.env` | `/etc/s5m-agent-smartdns-server.env` |
| Mihomo update lock root | `/run/lock/s5m-master-server` | `/run/lock/s5m-agent-smartdns-server` |

Each repository creates and manages only its own database and roles. No cross-database joins or runtime dependencies are introduced.

## Schema ownership

- `server/migrations/00001_initial_schema.sql` is the canonical application schema.
- The migration runner owns the `schema_migrations` table and records each version and checksum.
- All application tables, including template history and product identity, are created by embedded migrations rather than application-startup DDL.
- The `s5m_product_identity` row binds the database to this product and is checked whenever the application opens the database.
- Schema changes are forward-only. An applied migration file is immutable; future changes require a new versioned migration.

## Backup and restore

- Backups use PostgreSQL custom-format `pg_dump` archives with ownership and privilege metadata excluded.
- Restore first loads the archive into a product-scoped temporary database.
- The candidate database must pass migration, connection, product-identity, security-state invalidation, and enabled-admin checks before it can replace the active database.
- The pre-restore database is retained for rollback.
- Temporary and retained database names are derived from the product's configured target database, preventing collisions between the two products.

## Verification and merge gates

CI uses PostgreSQL 17 and a least-privilege application role. Coverage includes migration startup serialization, product-identity rejection, SQL parsing, PostgreSQL-only dependency checks, installer rollback contracts, server tests, race detection, static analysis, and AMD64/ARM64 image validation.

A PR is eligible for squash merge only when all required checks pass for its exact head commit and the merge base is conflict-free. Real production acceptance is not a prerequisite for this software merge; deployment-only checks that were not run must not be represented as passed.
