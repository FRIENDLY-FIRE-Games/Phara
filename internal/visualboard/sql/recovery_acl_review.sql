-- REVIEW ONLY: exact six trigger functions in the schema-67 synthetic pilot
-- recovery fixture. Not a migration or production restore hook. Caller must
-- run a single transaction on the labelled disposable restored database only.
SET LOCAL search_path=pg_catalog;
DO $review$
DECLARE
    expected text[] := ARRAY[
        'phara_board_claim_sequence',
        'phara_board_require_receipt_targets',
        'phara_board_presentation_guard',
        'phara_board_policy_history_immutable',
        'phara_board_runtime_epoch_monotonic',
        'phara_board_require_runtime_authority'];
    owner_oid oid;
    ref_oid oid;
    probe_oid oid;
BEGIN
    IF current_database() <> 'phara' OR current_user <> 'phara' OR session_user <> 'phara'
       OR current_setting('phara.board_acl_review_fixture', true) IS DISTINCT FROM 'disposable-board-recovery-only' THEN
        RAISE EXCEPTION 'Board ACL review: fixture/role mismatch';
    END IF;
    SELECT oid INTO owner_oid FROM pg_roles WHERE rolname='phara' AND NOT rolsuper
        AND NOT rolcreaterole AND NOT rolcreatedb AND NOT rolreplication AND NOT rolbypassrls;
    IF owner_oid IS NULL OR NOT EXISTS(SELECT 1 FROM pg_database WHERE datname=current_database() AND datdba=owner_oid)
        OR (SELECT max(version) FROM public.phara_schema_migrations) IS DISTINCT FROM 67
        OR (SELECT count(*) FROM public.phara_accounts) <> 2
        OR (SELECT count(*) FROM public.phara_accounts WHERE email IN ('board-fixture@example.test','reader-fixture@example.test')) <> 2 THEN
        RAISE EXCEPTION 'Board ACL review: fixture identity mismatch';
    END IF;
    SELECT oid INTO probe_oid FROM pg_roles WHERE rolname='phara_board_acl_probe' AND NOT rolcanlogin AND NOT rolsuper
        AND NOT rolinherit AND NOT rolcreaterole AND NOT rolcreatedb AND NOT rolreplication AND NOT rolbypassrls;
    IF probe_oid IS NULL OR EXISTS(SELECT 1 FROM pg_auth_members WHERE roleid=probe_oid OR member=probe_oid) THEN
        RAISE EXCEPTION 'Board ACL review: probe role mismatch';
    END IF;
    -- Enumerate across every schema to reject unexpected Board-named functions,
    -- overloads or misplaced definitions, instead of revoking by broad pattern.
    IF (SELECT count(*) FROM pg_proc WHERE left(proname, length('phara_board_'))='phara_board_') <> cardinality(expected)
        OR (SELECT count(DISTINCT p.proname) FROM pg_proc p JOIN pg_namespace n ON n.oid=p.pronamespace
            WHERE n.nspname='public' AND p.proname=ANY(expected) AND p.pronargs=0) <> cardinality(expected) THEN
        RAISE EXCEPTION 'Board ACL review: function set mismatch';
    END IF;
    IF EXISTS(SELECT 1 FROM pg_proc p JOIN pg_namespace n ON n.oid=p.pronamespace JOIN pg_language l ON l.oid=p.prolang
        WHERE left(p.proname,length('phara_board_'))='phara_board_' AND
        (n.nspname<>'public' OR NOT (p.proname=ANY(expected)) OR p.pronargs<>0 OR p.prokind<>'f'
        OR p.prorettype<>'pg_catalog.trigger'::regtype OR p.proowner<>owner_oid OR p.prosecdef OR l.lanname<>'plpgsql'
        OR cardinality(p.proconfig) IS DISTINCT FROM 1 OR replace(p.proconfig[1],' ','') IS DISTINCT FROM 'search_path=public,pg_catalog')) THEN
        RAISE EXCEPTION 'Board ACL review: function metadata mismatch';
    END IF;
    IF EXISTS(SELECT 1 FROM pg_proc p CROSS JOIN LATERAL aclexplode(coalesce(p.proacl,acldefault('f',p.proowner))) a
       WHERE p.proname=ANY(expected) AND (a.grantor<>owner_oid OR a.grantee NOT IN (0,owner_oid)
            OR a.privilege_type<>'EXECUTE' OR (a.grantee=0 AND a.is_grantable))) THEN
        RAISE EXCEPTION 'Board ACL review: unexpected function ACL';
    END IF;
    SELECT c.oid INTO ref_oid FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace
       WHERE n.nspname='public' AND c.relname='phara_board_references' AND c.relkind='r' AND c.relowner=owner_oid;
    IF ref_oid IS NULL OR EXISTS(SELECT 1 FROM pg_class c CROSS JOIN LATERAL aclexplode(coalesce(c.relacl,acldefault('r',c.relowner))) a
       WHERE c.oid=ref_oid AND (a.grantee<>owner_oid OR a.grantor<>owner_oid))
       OR EXISTS(SELECT 1 FROM pg_attribute c CROSS JOIN LATERAL aclexplode(c.attacl) a
           WHERE c.attrelid=ref_oid AND c.attnum>0 AND NOT c.attisdropped AND (a.grantee<>owner_oid OR a.grantor<>owner_oid)) THEN
        RAISE EXCEPTION 'Board ACL review: reference table not private';
    END IF;
END $review$;

-- Reviewed exact schema-qualified zero-argument signatures. No grants, role
-- creation, default privilege mutation, ownership changes or broad revocations.
REVOKE EXECUTE ON FUNCTION public.phara_board_claim_sequence() FROM PUBLIC;
REVOKE EXECUTE ON FUNCTION public.phara_board_require_receipt_targets() FROM PUBLIC;
REVOKE EXECUTE ON FUNCTION public.phara_board_presentation_guard() FROM PUBLIC;
REVOKE EXECUTE ON FUNCTION public.phara_board_policy_history_immutable() FROM PUBLIC;
REVOKE EXECUTE ON FUNCTION public.phara_board_runtime_epoch_monotonic() FROM PUBLIC;
REVOKE EXECUTE ON FUNCTION public.phara_board_require_runtime_authority() FROM PUBLIC;

DO $review$
BEGIN
    IF EXISTS(SELECT 1 FROM pg_proc p CROSS JOIN LATERAL aclexplode(coalesce(p.proacl,acldefault('f',p.proowner))) a
         WHERE left(p.proname,length('phara_board_'))='phara_board_' AND a.grantee<>p.proowner)
       OR EXISTS(SELECT 1 FROM pg_proc p WHERE left(p.proname,length('phara_board_'))='phara_board_'
         AND NOT has_function_privilege(current_user,p.oid,'EXECUTE')) THEN
        RAISE EXCEPTION 'Board ACL review: postcondition mismatch';
    END IF;
END $review$;
