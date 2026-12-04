#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "$0")/../.."

scan_paths=(
  server
  scripts/server-installer
  scripts/tests
  docs
  .github/workflows
)

pattern='github\.com/jmoiron/sqlx|github\.com/pressly/goose|modernc\.org/sqlite|github\.com/mattn/go-sqlite3|sqlite_master|PRAGMA[[:space:]]|AUTOINCREMENT|INSERT[[:space:]]+OR[[:space:]]+(IGNORE|REPLACE)|last_insert_rowid|LastInsertId|sqlite3[[:space:]]+\.backup'

if grep -R -nE --exclude=assert-postgresql-only.sh "$pattern" "${scan_paths[@]}"; then
  echo "SQLite runtime, SQL, or migration coupling remains in PostgreSQL-only paths." >&2
  exit 1
fi

if grep -nE 'modernc\\.org/|github\\.com/mattn/go-sqlite3|github\\.com/ncruces/go-sqlite3' server/go.mod server/go.sum; then
  echo "Obsolete SQLite Go module checksums or dependencies remain." >&2
  exit 1
fi

if grep -R -nF "WITH ADMIN OPTION" scripts/server-installer server/postgres/init; then
  echo "Unnecessary PostgreSQL role ADMIN OPTION grant remains." >&2
  exit 1
fi

installer_roles="scripts/server-installer/00-preflight.sh"
grep -Fq "ALTER ROLE %I WITH LOGIN INHERIT NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS PASSWORD %L" "$installer_roles"
grep -Fq "ALTER ROLE %I WITH LOGIN INHERIT NOSUPERUSER CREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS PASSWORD %L" "$installer_roles"
grep -Fq "GRANT %I TO %I" "$installer_roles"
compose_roles="server/postgres/init/10-create-app-db.sh"
grep -Fq "CREATE ROLE %I LOGIN INHERIT NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS PASSWORD %L" "$compose_roles"
grep -Fq "CREATE ROLE %I LOGIN INHERIT NOSUPERUSER CREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS PASSWORD %L" "$compose_roles"

echo "PostgreSQL-only dependency, SQL, and installer role guard passed."
