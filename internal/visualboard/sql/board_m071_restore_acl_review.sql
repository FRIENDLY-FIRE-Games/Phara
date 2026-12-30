-- REVIEW ONLY. Exact six Board trigger function ACL corrections after
-- pg_dump --no-privileges in labelled disposable M071 recovery only.
-- Caller first validates exact Board catalog pin and prior Presence/Voice/rank/
-- M066 recovery checks, then runs this single transaction and the owner ACL
-- query at expected71. Not a managed restore hook or production approval.
SET LOCAL search_path=pg_catalog;
DO $board_m071_restore$
DECLARE
    expected constant text[] := ARRAY[
      'phara_board_claim_sequence','phara_board_require_receipt_targets',
      'phara_board_presentation_guard','phara_board_policy_history_immutable',
      'phara_board_runtime_epoch_monotonic','phara_board_require_runtime_authority'];
    owner_oid oid;
    ref_oid oid;
BEGIN
    SELECT oid INTO owner_oid FROM pg_roles WHERE rolname=current_user AND NOT rolsuper
      AND NOT rolcreaterole AND NOT rolcreatedb AND NOT rolreplication AND NOT rolbypassrls;
    IF current_setting('phara.board_m071_restore_review',true) IS DISTINCT FROM 'isolated-m071-recovery-only'
       OR current_user<>session_user OR owner_oid IS NULL
       OR NOT EXISTS(SELECT 1 FROM pg_database WHERE datname=current_database() AND datdba=owner_oid)
       OR (SELECT array_agg(version ORDER BY version) FROM public.phara_schema_migrations)
           IS DISTINCT FROM ARRAY(SELECT generate_series(1,71)) THEN
        RAISE EXCEPTION 'Board M071 ACL review requires exact isolated recovery context';
    END IF;
    IF (SELECT count(*) FROM pg_proc WHERE left(proname,length('phara_board_'))='phara_board_')<>cardinality(expected)
       OR (SELECT count(DISTINCT p.proname) FROM pg_proc p JOIN pg_namespace n ON n.oid=p.pronamespace
           WHERE n.nspname='public' AND p.proname=ANY(expected) AND p.pronargs=0)<>cardinality(expected)
       OR EXISTS(SELECT 1 FROM pg_proc p JOIN pg_namespace n ON n.oid=p.pronamespace JOIN pg_language l ON l.oid=p.prolang
           WHERE left(proname,length('phara_board_'))='phara_board_' AND
             (n.nspname<>'public' OR NOT(p.proname=ANY(expected)) OR p.pronargs<>0 OR p.prokind<>'f'
              OR p.prorettype<>'pg_catalog.trigger'::regtype OR p.proowner<>owner_oid OR p.prosecdef OR l.lanname<>'plpgsql'
              OR cardinality(p.proconfig) IS DISTINCT FROM 1 OR replace(p.proconfig[1],' ','') IS DISTINCT FROM 'search_path=public,pg_catalog')) THEN
        RAISE EXCEPTION 'Board M071 exact trigger function metadata mismatch';
    END IF;
    IF EXISTS(SELECT 1 FROM pg_proc p CROSS JOIN LATERAL aclexplode(coalesce(p.proacl,acldefault('f',p.proowner))) a
        WHERE p.proname=ANY(expected) AND (a.grantor<>owner_oid OR a.grantee NOT IN(0,owner_oid)
             OR a.privilege_type<>'EXECUTE' OR (a.grantee=0 AND a.is_grantable))) THEN
        RAISE EXCEPTION 'Board M071 unexpected trigger function ACL';
    END IF;
    SELECT c.oid INTO ref_oid FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace
       WHERE n.nspname='public' AND c.relname='phara_board_references' AND c.relkind='r' AND c.relowner=owner_oid;
    IF ref_oid IS NULL OR EXISTS(SELECT 1 FROM pg_class c CROSS JOIN LATERAL aclexplode(coalesce(c.relacl,acldefault('r',c.relowner))) a
       WHERE c.oid=ref_oid AND (a.grantee<>owner_oid OR a.grantor<>owner_oid))
       OR EXISTS(SELECT 1 FROM pg_attribute c CROSS JOIN LATERAL aclexplode(c.attacl) a
           WHERE c.attrelid=ref_oid AND c.attnum>0 AND NOT c.attisdropped AND (a.grantee<>owner_oid OR a.grantor<>owner_oid)) THEN
        RAISE EXCEPTION 'Board M071 private reference table ACL mismatch';
    END IF;
END $board_m071_restore$;

REVOKE EXECUTE ON FUNCTION public.phara_board_claim_sequence() FROM PUBLIC;
REVOKE EXECUTE ON FUNCTION public.phara_board_require_receipt_targets() FROM PUBLIC;
REVOKE EXECUTE ON FUNCTION public.phara_board_presentation_guard() FROM PUBLIC;
REVOKE EXECUTE ON FUNCTION public.phara_board_policy_history_immutable() FROM PUBLIC;
REVOKE EXECUTE ON FUNCTION public.phara_board_runtime_epoch_monotonic() FROM PUBLIC;
REVOKE EXECUTE ON FUNCTION public.phara_board_require_runtime_authority() FROM PUBLIC;

DO $board_m071_verify$
BEGIN
 IF EXISTS(SELECT 1 FROM pg_proc p CROSS JOIN LATERAL aclexplode(coalesce(p.proacl,acldefault('f',p.proowner))) a
           WHERE left(p.proname,length('phara_board_'))='phara_board_' AND a.grantee=0) THEN
   RAISE EXCEPTION 'Board M071 PUBLIC trigger execution remains';
 END IF;
END $board_m071_verify$;
-- Full owner ACL query at expected71 and exact catalog parity after this is mandatory.
