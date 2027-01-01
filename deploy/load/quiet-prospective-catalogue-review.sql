-- Synthetic-only catalogue + ACL fingerprint of the exact four prospective
-- tables. The surrounding transaction is always rolled back. This is not a
-- registered migration pin or a substitute for paired restore evidence.
SET LOCAL search_path=pg_catalog;
WITH rel AS (
 SELECT c.* FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace
 WHERE n.nspname='public' AND c.relkind='r' AND left(c.relname,length(:'prefix'))=:'prefix'
), exact AS (
 SELECT count(*)=4
 AND array_agg(substring(relname FROM length(:'prefix')+1) ORDER BY relname COLLATE "C")=string_to_array(:'table_names',',')
 AND bool_and(relowner=current_user::regrole AND relpersistence='p' AND NOT relrowsecurity AND NOT relforcerowsecurity AND NOT relispartition)
 AND NOT EXISTS(SELECT 1 FROM rel r JOIN pg_constraint c ON c.conrelid=r.oid WHERE NOT c.convalidated)
 AND NOT EXISTS(SELECT 1 FROM rel r JOIN pg_index i ON i.indrelid=r.oid WHERE NOT i.indisvalid OR NOT i.indisready OR NOT i.indislive)
 AND NOT EXISTS(SELECT 1 FROM rel r CROSS JOIN LATERAL aclexplode(COALESCE(r.relacl,acldefault('r',r.relowner))) a WHERE a.grantee<>r.relowner)
 AND NOT EXISTS(SELECT 1 FROM rel r CROSS JOIN pg_roles u WHERE u.rolname<>current_user AND NOT u.rolsuper AND left(u.rolname,3)<>'pg_' AND (has_table_privilege(u.oid,r.oid,'SELECT,INSERT,UPDATE,DELETE,TRUNCATE,REFERENCES,TRIGGER') OR has_any_column_privilege(u.oid,r.oid,'SELECT,INSERT,UPDATE,REFERENCES')))
 AS ok FROM rel
), catalog AS (
 SELECT 'table|'||relname||'|'||relpersistence::text||'|'||relrowsecurity||'|'||relforcerowsecurity AS line FROM rel
 UNION ALL SELECT 'column|'||r.relname||'|'||a.attnum||'|'||a.attname||'|'||format_type(a.atttypid,a.atttypmod)||'|'||a.attnotnull||'|'||a.attidentity::text||'|'||a.attgenerated::text||'|'||coalesce(pg_get_expr(d.adbin,d.adrelid),'')
 FROM rel r JOIN pg_attribute a ON a.attrelid=r.oid LEFT JOIN pg_attrdef d ON d.adrelid=r.oid AND d.adnum=a.attnum WHERE a.attnum>0 AND NOT a.attisdropped
 UNION ALL SELECT 'constraint|'||r.relname||'|'||c.conname||'|'||pg_get_constraintdef(c.oid,false)||'|'||c.convalidated||'|'||c.condeferrable||'|'||c.condeferred FROM rel r JOIN pg_constraint c ON c.conrelid=r.oid
 UNION ALL SELECT 'index|'||r.relname||'|'||pg_get_indexdef(i.indexrelid)||'|'||i.indisunique||'|'||i.indisprimary FROM rel r JOIN pg_index i ON i.indrelid=r.oid
), acl AS (
 SELECT 'acl|'||r.relname||'|'||u.rolname||'|'||a.privilege_type||'|'||a.is_grantable AS line
 FROM rel r CROSS JOIN LATERAL aclexplode(COALESCE(r.relacl,acldefault('r',r.relowner))) a JOIN pg_roles u ON u.oid=a.grantee
)
SELECT CASE WHEN (SELECT ok FROM exact) THEN
 (SELECT encode(sha256(convert_to(string_agg(line,chr(10) ORDER BY line COLLATE "C"),'UTF8')),'hex') FROM catalog)
 ||'|'||
 (SELECT encode(sha256(convert_to(string_agg(line,chr(10) ORDER BY line COLLATE "C"),'UTF8')),'hex') FROM acl)
 ELSE NULL END;
