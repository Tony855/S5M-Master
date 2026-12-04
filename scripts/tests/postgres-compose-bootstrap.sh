#!/usr/bin/env bash
set -Eeuo pipefail

repo_root="$(cd "$(dirname "$0")/../.." && pwd)"
env_dir="$(mktemp -d)"
env_file="$env_dir/compose.env"
project="s5m-master-pg-ci"
app_user="s5m_master_app"
maintenance_user="s5m_master_maintenance"
database_name="s5m_master"
app_password="s5m-app-ci-password"
admin_password="s5m-maintenance-ci-password"
bootstrap_password="s5m-bootstrap-ci-password"

cat > "$env_file" <<EOF
S5M_DATABASE_PASSWORD=$app_password
S5M_DATABASE_ADMIN_PASSWORD=$admin_password
S5M_DATABASE_BOOTSTRAP_PASSWORD=$bootstrap_password
S5M_ADMIN_PASSWORD=s5m-admin-ci-password
S5M_JWT_SECRET=s5m-ci-jwt-secret-at-least-32-characters
EOF

compose=(docker compose --project-name "$project" --env-file "$env_file" -f "$repo_root/server/docker-compose.yml")
cleanup() {
  "${compose[@]}" down --volumes --remove-orphans >/dev/null 2>&1 || true
  rm -rf "$env_dir"
}
trap cleanup EXIT

"${compose[@]}" up -d --wait postgres
container="$("${compose[@]}" ps -q postgres)"
test -n "$container"

echo "Checking mounted PostgreSQL initialization script:"
docker exec "$container" sh -lc 'ls -la /docker-entrypoint-initdb.d && test -f /docker-entrypoint-initdb.d/10-create-app-db.sh'

app_attrs="$(docker exec -e PGPASSWORD="$admin_password" "$container" psql -h 127.0.0.1 -U "$maintenance_user" -d postgres -Atc "SELECT rolcanlogin || ':' || rolsuper || ':' || rolcreatedb || ':' || rolcreaterole || ':' || rolreplication || ':' || rolbypassrls || ':' || rolinherit FROM pg_roles WHERE rolname='$app_user'")"
maintenance_attrs="$(docker exec "$container" psql -U "$maintenance_user" -d postgres -Atc "SELECT rolcanlogin || ':' || rolsuper || ':' || rolcreatedb || ':' || rolcreaterole || ':' || rolreplication || ':' || rolbypassrls || ':' || rolinherit FROM pg_roles WHERE rolname='$maintenance_user'")"
membership="$(docker exec "$container" psql -U "$maintenance_user" -d postgres -Atc "SELECT pg_has_role('$maintenance_user','$app_user','MEMBER')")"
membership_admin_option="$(docker exec "$container" psql -U "$maintenance_user" -d postgres -Atc "SELECT admin_option FROM pg_auth_members WHERE roleid=(SELECT oid FROM pg_roles WHERE rolname='$app_user') AND member=(SELECT oid FROM pg_roles WHERE rolname='$maintenance_user')")"
# Apply the repository's canonical PostgreSQL schema as the application role.
docker exec -i -e PGPASSWORD="$app_password" "$container" psql -h 127.0.0.1 -U "$app_user" -d "$database_name" -v ON_ERROR_STOP=1 < "$repo_root/server/migrations/00001_initial_schema.sql" >/dev/null
owner="$(docker exec "$container" psql -U "$maintenance_user" -d postgres -Atc "SELECT pg_get_userbyid(datdba) FROM pg_database WHERE datname='$database_name'")"
product_identity="$(docker exec -e PGPASSWORD="$app_password" "$container" psql -h 127.0.0.1 -U "$app_user" -d "$database_name" -Atc "SELECT product_id FROM s5m_product_identity WHERE singleton=TRUE")"

printf 'app role attributes: %s\n' "$app_attrs"
printf 'maintenance role attributes: %s\n' "$maintenance_attrs"
printf 'maintenance membership: %s\n' "$membership"
printf 'maintenance membership admin option: %s\n' "$membership_admin_option"
printf 'database owner: %s\n' "$owner"

[[ "$app_attrs" == "true:false:false:false:false:false:true" ]]
[[ "$maintenance_attrs" == "true:false:true:false:false:false:true" ]]
[[ "$membership" == "t" ]]
[[ "$membership_admin_option" == "f" ]]
[[ "$owner" == "$app_user" ]]
[[ "$product_identity" == "s5m_master" ]]

connected_user="$(docker exec -e PGPASSWORD="$app_password" "$container" psql -h 127.0.0.1 -U "$app_user" -d "$database_name" -Atc "SELECT current_user")"
[[ "$connected_user" == "$app_user" ]]

# Verify the actual custom-format backup/restore flow with the non-superuser
# application and maintenance roles, not just the ability to create a database.
docker exec -e PGPASSWORD="$app_password" "$container" psql -h 127.0.0.1 -U "$app_user" -d "$database_name" -v ON_ERROR_STOP=1 -c "CREATE TABLE public.restore_probe_data(id INTEGER PRIMARY KEY, value TEXT NOT NULL); INSERT INTO public.restore_probe_data VALUES (1, 'postgresql-restore-ok')" >/dev/null
docker exec -e PGPASSWORD="$app_password" "$container" pg_dump -h 127.0.0.1 -U "$app_user" -d "$database_name" --format=custom --no-owner --no-privileges -f /tmp/s5m-restore-probe.dump
docker exec -e PGPASSWORD="$admin_password" "$container" psql -h 127.0.0.1 -U "$maintenance_user" -d postgres -v ON_ERROR_STOP=1 -c "CREATE DATABASE s5m_restore_probe OWNER $app_user" >/dev/null
docker exec -e PGPASSWORD="$app_password" "$container" pg_restore --exit-on-error --no-owner --no-privileges -h 127.0.0.1 -U "$app_user" -d s5m_restore_probe /tmp/s5m-restore-probe.dump
restored_value="$(docker exec -e PGPASSWORD="$app_password" "$container" psql -h 127.0.0.1 -U "$app_user" -d s5m_restore_probe -Atc "SELECT value FROM public.restore_probe_data WHERE id=1")"
[[ "$restored_value" == "postgresql-restore-ok" ]]
docker exec -e PGPASSWORD="$admin_password" "$container" psql -h 127.0.0.1 -U "$maintenance_user" -d postgres -v ON_ERROR_STOP=1 -c "ALTER DATABASE s5m_restore_probe RENAME TO s5m_restore_probe_renamed" >/dev/null
docker exec -e PGPASSWORD="$admin_password" "$container" psql -h 127.0.0.1 -U "$maintenance_user" -d postgres -v ON_ERROR_STOP=1 -c "DROP DATABASE s5m_restore_probe_renamed" >/dev/null
docker exec "$container" rm -f /tmp/s5m-restore-probe.dump

echo "PostgreSQL Compose bootstrap and restore-role checks passed for $database_name."
