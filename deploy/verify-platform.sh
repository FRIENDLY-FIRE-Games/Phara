#!/bin/sh
# Ordinary/repeated platform-init is a read-only admission check. No bootstrap
# credential, role management, grant mutation or password rotation is allowed.
set -eu
[ "${PGUSER:-}" = phara_platform ] && [ "${PGDATABASE:-}" = phara ] && [ "${PGHOST:-}" = postgres ] || { echo 'platform verification requires runtime identity' >&2; exit 1; }
result=$(psql -XAtq --no-password --set=ON_ERROR_STOP=1 <<'SQL'
BEGIN ISOLATION LEVEL REPEATABLE READ READ ONLY;
SET LOCAL search_path=pg_catalog;
\getenv expected_scope PHARA_PLATFORM_SCOPE
WITH full_access(relation,privilege) AS (VALUES
 ('phara_schema_migrations','SELECT'),('phara_platform_aggregate_versions','SELECT'),
 ('phara_platform_config','SELECT'),('phara_platform_outbox','SELECT')),
 column_access(relation,column_name,privilege) AS (VALUES
 ('phara_accounts','id','SELECT'),('phara_accounts','activated_at','SELECT'),('phara_accounts','is_first_admin','SELECT'),
 ('phara_web_sessions','token_hash','SELECT'),('phara_web_sessions','account_id','SELECT'),('phara_web_sessions','expires_at','SELECT'),
 ('phara_web_sessions','mfa_verified','SELECT'),('phara_web_sessions','platform_session_id','SELECT'),('phara_web_sessions','platform_session_epoch','SELECT'),
 ('phara_service_accounts','account_id','SELECT'),('phara_account_profiles','account_id','SELECT'),
 ('phara_account_profiles','handle','SELECT'),('phara_account_profiles','display_name','SELECT'),('phara_account_profiles','avatar_revision','SELECT'),
 ('phara_teams','id','SELECT'),('phara_custom_emojis','public_id','SELECT'),('phara_custom_emojis','name','SELECT'),('phara_custom_emojis','archived','SELECT'),
 ('phara_platform_config','capture_enabled','UPDATE'),('phara_platform_outbox','lease_id','UPDATE'),('phara_platform_outbox','lease_until','UPDATE'),
 ('phara_platform_outbox','attempts','UPDATE'),('phara_platform_outbox','next_attempt_at','UPDATE'),('phara_platform_outbox','delivered_at','UPDATE'),('phara_platform_outbox','dead_at','UPDATE')),
 rel AS (SELECT c.oid,c.relname FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='public' AND c.relkind IN('r','p','v','m','f')),
 cols AS (SELECT r.oid,r.relname,a.attnum,a.attname FROM rel r JOIN pg_attribute a ON a.attrelid=r.oid WHERE a.attnum>0 AND NOT a.attisdropped),
 table_ops(privilege) AS (VALUES ('SELECT'),('INSERT'),('UPDATE'),('DELETE'),('TRUNCATE'),('REFERENCES'),('TRIGGER'),('MAINTAIN')),
 column_ops(privilege) AS (VALUES ('SELECT'),('INSERT'),('UPDATE'),('REFERENCES'))
SELECT current_database()='phara' AND current_user='phara_platform' AND session_user=current_user
 AND current_setting('transaction_read_only')='on'
 AND (SELECT count(*) FROM public.phara_platform_config WHERE singleton AND server_scope::text=:'expected_scope')=1
 AND EXISTS(SELECT 1 FROM pg_roles WHERE rolname=current_user AND rolcanlogin AND NOT rolsuper AND NOT rolcreatedb AND NOT rolcreaterole AND NOT rolinherit AND NOT rolreplication AND NOT rolbypassrls)
 AND NOT EXISTS(SELECT 1 FROM pg_auth_members WHERE member=current_user::regrole)
 AND has_database_privilege(current_database(),'CONNECT') AND NOT has_database_privilege(current_database(),'CREATE')
 AND has_schema_privilege('public','USAGE') AND NOT has_schema_privilege('public','CREATE')
 AND NOT EXISTS(SELECT 1 FROM full_access e WHERE NOT EXISTS(SELECT 1 FROM rel r WHERE r.relname=e.relation AND has_table_privilege(r.oid,e.privilege)))
 AND NOT EXISTS(SELECT 1 FROM column_access e WHERE NOT EXISTS(SELECT 1 FROM cols c WHERE c.relname=e.relation AND c.attname=e.column_name AND has_column_privilege(c.oid,c.attnum,e.privilege)))
 AND NOT EXISTS(SELECT 1 FROM rel r CROSS JOIN table_ops p
   WHERE has_table_privilege(r.oid,p.privilege) IS DISTINCT FROM EXISTS(SELECT 1 FROM full_access e WHERE e.relation=r.relname AND e.privilege=p.privilege)
      OR has_table_privilege(r.oid,p.privilege||' WITH GRANT OPTION'))
 AND NOT EXISTS(SELECT 1 FROM cols c CROSS JOIN column_ops p
   WHERE has_column_privilege(c.oid,c.attnum,p.privilege) IS DISTINCT FROM
     (EXISTS(SELECT 1 FROM full_access e WHERE e.relation=c.relname AND e.privilege=p.privilege)
      OR EXISTS(SELECT 1 FROM column_access e WHERE e.relation=c.relname AND e.column_name=c.attname AND e.privilege=p.privilege))
      OR has_column_privilege(c.oid,c.attnum,p.privilege||' WITH GRANT OPTION'));
COMMIT;
SQL
) || { echo 'platform runtime verification unavailable; explicit database administrator provisioning required' >&2; exit 1; }
[ "$result" = t ] || { echo 'platform runtime ACL mismatch; explicit database administrator review required' >&2; exit 1; }
