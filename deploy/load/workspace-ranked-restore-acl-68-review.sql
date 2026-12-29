-- REVIEW ONLY: append after the unchanged M066 guard in a *disposable* schema68 restore.
-- No dynamic untrusted permissions; exact object list. Future versions refused.
DO $rank_acl$
DECLARE
  owner_oid oid := 'phara'::regrole; expected record; fn pg_proc%ROWTYPE; relation pg_class%ROWTYPE; tr pg_trigger%ROWTYPE;
  rank_fn_oids oid[] := ARRAY[]::oid[]; trigger_columns text;
BEGIN
  IF current_setting('phara.restore_acl_expected_schema')::integer <> 68
     OR (SELECT max(version) FROM public.phara_schema_migrations)<>68 THEN
    RAISE EXCEPTION 'rank schema68 ACL context mismatch';
  END IF;
  FOR expected IN SELECT * FROM (VALUES
    ('phara_rank_rail_visible','public.phara_rank_rail_visible(text[])','text[]','sql','i',true,'2c23b6dc6aee5bb7b4abeeb36e86d7bcf62a8f63ea072ab4d4d4ffdf55ed2885'),
    ('phara_rank_rail_revision','public.phara_rank_rail_revision()','trigger','plpgsql','v',false,'a829e17a0d62ad14afafd47778fa41a23396d34f279cdc6db559f43267781096'),
    ('phara_rank_tree_sync','public.phara_rank_tree_sync()','trigger','plpgsql','v',false,'da643052c84d8187d0921658b11fbc50c3df98167d5b91ba1639325180bd5ac0'),
    ('phara_rank_kanban_status','public.phara_rank_kanban_status()','trigger','plpgsql','v',false,'1764a761f1f852c95cd8e75dd844a9ffe3b7e31f394a0271462c3003938ef2c7'),
    ('phara_rank_kanban_sync','public.phara_rank_kanban_sync()','trigger','plpgsql','v',false,'30f09b6ff8c2c5c40d8a1c6880249e3f14fc61819eb23af0ff3bfe9bb9b01b35')
   ) AS e(name,signature,result_type,language,volatility,is_strict,body_hash)
  LOOP
    SELECT p.* INTO fn FROM pg_proc p JOIN pg_namespace n ON n.oid=p.pronamespace
      WHERE p.oid=to_regprocedure(expected.signature) AND n.nspname='public';
    IF NOT FOUND OR (SELECT count(*) FROM pg_proc WHERE proname=expected.name)<>1
      OR fn.proowner<>owner_oid OR fn.prokind<>'f' OR fn.prorettype<>to_regtype('pg_catalog.'||expected.result_type)
      OR fn.proretset OR fn.prosecdef OR fn.proleakproof OR fn.proisstrict<>expected.is_strict
      OR fn.provolatile::text<>expected.volatility OR fn.proparallel<>'u'
      OR fn.proconfig IS DISTINCT FROM ARRAY['search_path=pg_catalog, public']::text[]
      OR fn.provariadic<>0 OR fn.proallargtypes IS NOT NULL OR fn.proargmodes IS NOT NULL
      OR fn.prolang<>(SELECT oid FROM pg_language WHERE lanname=expected.language)
      OR encode(sha256(convert_to(fn.prosrc,'UTF8')),'hex')<>expected.body_hash THEN
      RAISE EXCEPTION 'rank schema68 function metadata mismatch';
    END IF;
    IF EXISTS(SELECT 1 FROM aclexplode(coalesce(fn.proacl,acldefault('f',fn.proowner))) a
       WHERE a.grantor<>owner_oid OR a.grantee NOT IN(0,owner_oid) OR a.privilege_type<>'EXECUTE' OR (a.grantee=0 AND a.is_grantable))
       OR NOT EXISTS(SELECT 1 FROM aclexplode(coalesce(fn.proacl,acldefault('f',fn.proowner))) a WHERE a.grantee=owner_oid AND a.privilege_type='EXECUTE') THEN
      RAISE EXCEPTION 'rank schema68 unexpected function ACL';
    END IF;
    rank_fn_oids:=array_append(rank_fn_oids,fn.oid);
  END LOOP;
  IF (SELECT count(*) FROM pg_proc WHERE left(proname,11)='phara_rank_')<>5 THEN RAISE EXCEPTION 'rank schema68 function set mismatch'; END IF;
  FOR expected IN SELECT * FROM (VALUES
    ('phara_rank_rail_revision','phara_navigation_preferences','public.phara_rank_rail_revision()',19,''),
    ('phara_rank_tree_folder','phara_folders','public.phara_rank_tree_sync()',21,'parent_id,parent_document_id'),
    ('phara_rank_tree_document','phara_documents','public.phara_rank_tree_sync()',21,'folder_id,parent_document_id'),
    ('phara_rank_kanban_status','phara_task_statuses','public.phara_rank_kanban_status()',5,''),
    ('phara_rank_kanban_task','phara_tasks','public.phara_rank_kanban_sync()',29,'status_id,archived')
   ) AS e(name,table_name,signature,trigger_type,columns)
  LOOP
    SELECT t.* INTO tr FROM pg_trigger t JOIN pg_class c ON c.oid=t.tgrelid JOIN pg_namespace n ON n.oid=c.relnamespace
       WHERE t.tgname=expected.name AND c.relname=expected.table_name AND c.relowner=owner_oid AND n.nspname='public';
    IF NOT FOUND OR (SELECT count(*) FROM pg_trigger WHERE tgname=expected.name)<>1
      OR tr.tgfoid<>to_regprocedure(expected.signature) OR tr.tgtype<>expected.trigger_type OR tr.tgenabled<>'O'
      OR tr.tgisinternal OR tr.tgnargs<>0 OR tr.tgconstraint<>0 OR tr.tgdeferrable OR tr.tginitdeferred OR tr.tgqual IS NOT NULL
      OR tr.tgoldtable IS NOT NULL OR tr.tgnewtable IS NOT NULL THEN RAISE EXCEPTION 'rank schema68 trigger metadata mismatch'; END IF;
    SELECT coalesce(string_agg(a.attname,',' ORDER BY x.ord),'') INTO trigger_columns FROM unnest(string_to_array(tr.tgattr::text,' ')::smallint[]) WITH ORDINALITY AS x(attnum,ord)
      JOIN pg_attribute a ON a.attrelid=tr.tgrelid AND a.attnum=x.attnum AND NOT a.attisdropped;
    IF trigger_columns<>expected.columns THEN RAISE EXCEPTION 'rank schema68 trigger columns mismatch'; END IF;
  END LOOP;
  IF (SELECT count(*) FROM pg_trigger WHERE tgfoid=ANY(rank_fn_oids) OR left(tgname,11)='phara_rank_')<>5 THEN RAISE EXCEPTION 'rank schema68 trigger set mismatch'; END IF;
  FOR expected IN SELECT unnest(ARRAY['phara_tree_rank','phara_kanban_rank','phara_kanban_rank_bucket','phara_navigation_preferences']) AS name LOOP
    SELECT c.* INTO relation FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='public' AND c.relname=expected.name;
    IF NOT FOUND OR relation.relowner<>owner_oid OR relation.relkind<>'r' OR relation.relpersistence<>'p' OR relation.relrowsecurity OR relation.relforcerowsecurity
      OR EXISTS(SELECT 1 FROM aclexplode(coalesce(relation.relacl,acldefault('r',relation.relowner))) a WHERE a.grantee<>owner_oid OR a.grantor<>owner_oid)
      OR EXISTS(SELECT 1 FROM pg_attribute WHERE attrelid=relation.oid AND attnum>0 AND NOT attisdropped AND attacl IS NOT NULL) THEN
      RAISE EXCEPTION 'rank schema68 relation ACL mismatch'; END IF;
  END LOOP;
END $rank_acl$;
REVOKE EXECUTE ON FUNCTION public.phara_rank_rail_visible(text[]) FROM PUBLIC;
REVOKE EXECUTE ON FUNCTION public.phara_rank_rail_revision() FROM PUBLIC;
REVOKE EXECUTE ON FUNCTION public.phara_rank_tree_sync() FROM PUBLIC;
REVOKE EXECUTE ON FUNCTION public.phara_rank_kanban_status() FROM PUBLIC;
REVOKE EXECUTE ON FUNCTION public.phara_rank_kanban_sync() FROM PUBLIC;
DO $rank_acl$
BEGIN
  IF (SELECT count(*) FROM pg_proc p JOIN pg_namespace n ON n.oid=p.pronamespace CROSS JOIN LATERAL aclexplode(coalesce(p.proacl,acldefault('f',p.proowner))) a
      WHERE n.nspname='public' AND left(p.proname,11)='phara_rank_' AND a.grantee=p.proowner AND a.grantor=p.proowner AND a.privilege_type='EXECUTE')<>5
      OR EXISTS(SELECT 1 FROM pg_proc p JOIN pg_namespace n ON n.oid=p.pronamespace CROSS JOIN LATERAL aclexplode(coalesce(p.proacl,acldefault('f',p.proowner))) a
      WHERE n.nspname='public' AND left(p.proname,11)='phara_rank_' AND (a.grantee<>p.proowner OR a.grantor<>p.proowner OR a.privilege_type<>'EXECUTE')) THEN
      RAISE EXCEPTION 'rank schema68 ACL postcondition mismatch'; END IF;
END $rank_acl$;
