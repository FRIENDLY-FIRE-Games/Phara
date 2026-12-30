#!/bin/sh
set -eu
# Explicit operator-only bootstrap/rotation via the PostgreSQL container's
# local Unix socket. Ordinary Compose never invokes this administrative path.
[ "${PGUSER:-}" = phara_cluster_admin ] && [ "${PGDATABASE:-}" = phara ] && [ "${PGHOST:-}" = /var/run/postgresql ] || { echo 'explicit local cluster admin required' >&2; exit 1; }
[ "${#PHARA_PLATFORM_DB_PASSWORD}" -ge 24 ] || { echo 'platform DB password too short' >&2; exit 1; }
[ "$PHARA_PLATFORM_DB_PASSWORD" != "${POSTGRES_PASSWORD:-}" ] || { echo 'platform runtime password must differ from bootstrap' >&2; exit 1; }
psql -X --no-password --set=ON_ERROR_STOP=1 <<'SQL'
BEGIN;
DO $$
BEGIN
 IF current_database()<>'phara' OR current_user<>'phara_cluster_admin' OR session_user<>current_user
 OR inet_client_addr() IS NOT NULL OR NOT EXISTS(SELECT 1 FROM pg_roles WHERE rolname=current_user AND rolcanlogin AND rolsuper)
 THEN RAISE EXCEPTION 'explicit local cluster admin context required'; END IF;
END $$;
\getenv role_password PHARA_PLATFORM_DB_PASSWORD
SELECT format('CREATE ROLE phara_platform LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT NOREPLICATION NOBYPASSRLS PASSWORD %L', :'role_password')
WHERE NOT EXISTS(SELECT 1 FROM pg_roles WHERE rolname='phara_platform') \gexec
ALTER ROLE phara_platform NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT NOREPLICATION NOBYPASSRLS;
SELECT format('ALTER ROLE phara_platform PASSWORD %L', :'role_password') \gexec
GRANT CONNECT ON DATABASE phara TO phara_platform;
GRANT USAGE ON SCHEMA public TO phara_platform;
GRANT SELECT (id,activated_at,is_first_admin) ON phara_accounts TO phara_platform;
GRANT SELECT (token_hash,account_id,expires_at,mfa_verified,platform_session_id,platform_session_epoch) ON phara_web_sessions TO phara_platform;
GRANT SELECT (account_id) ON phara_service_accounts TO phara_platform;
GRANT SELECT (account_id,handle,display_name,avatar_revision) ON phara_account_profiles TO phara_platform;
GRANT SELECT (id) ON phara_teams TO phara_platform;
GRANT SELECT (public_id,name,archived) ON phara_custom_emojis TO phara_platform;
GRANT SELECT ON phara_schema_migrations,phara_platform_aggregate_versions,phara_platform_config,phara_platform_outbox TO phara_platform;
GRANT UPDATE (capture_enabled) ON phara_platform_config TO phara_platform;
GRANT UPDATE (lease_id,lease_until,attempts,next_attempt_at,delivered_at,dead_at) ON phara_platform_outbox TO phara_platform;
DO $$
BEGIN
 IF EXISTS(SELECT 1 FROM pg_auth_members m JOIN pg_roles r ON r.oid=m.member WHERE r.rolname='phara_platform')
 OR has_column_privilege('phara_platform','phara_accounts','password_hash','SELECT')
 OR has_table_privilege('phara_platform','phara_tasks','SELECT')
 OR has_table_privilege('phara_platform','phara_accounts','UPDATE')
 OR has_schema_privilege('phara_platform','public','CREATE')
 THEN RAISE EXCEPTION 'platform role has unexpected privileges'; END IF;
END $$;

COMMIT;
SQL
