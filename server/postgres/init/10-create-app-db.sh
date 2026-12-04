#!/usr/bin/env bash
set -Eeuo pipefail

: "${S5M_APP_USER:?S5M_APP_USER is required}"
: "${S5M_DATABASE_PASSWORD:?S5M_DATABASE_PASSWORD is required}"
: "${S5M_APP_DATABASE:?S5M_APP_DATABASE is required}"
: "${S5M_MAINTENANCE_USER:?S5M_MAINTENANCE_USER is required}"

psql --set ON_ERROR_STOP=1 \
  --username "$POSTGRES_USER" \
  --dbname "$POSTGRES_DB" \
  --set=app_user="$S5M_APP_USER" \
  --set=app_password="$S5M_DATABASE_PASSWORD" \
  --set=app_database="$S5M_APP_DATABASE" \
  --set=maintenance_user="$S5M_MAINTENANCE_USER" <<'SQL'
SELECT format('CREATE ROLE %I LOGIN PASSWORD %L', :'app_user', :'app_password') \gexec
SELECT format('GRANT %I TO %I WITH ADMIN OPTION', :'app_user', :'maintenance_user') \gexec
SELECT format('CREATE DATABASE %I OWNER %I', :'app_database', :'app_user') \gexec
SELECT format('ALTER ROLE %I NOSUPERUSER CREATEDB', :'maintenance_user') \gexec
SQL
