-- FIXTURE/REVIEW DRAFT ONLY. Not embedded in cmd/phara/migrations; never run on
-- a real database. Conservative workspace UI-metadata authority, not content ACL.
CREATE SEQUENCE public.phara_workspace_acl_seq_draft AS bigint
    MINVALUE 1 MAXVALUE 9007199254740991 START WITH 2 CACHE 1 NO CYCLE;
CREATE TABLE public.phara_workspace_acl_epoch_draft (
    singleton boolean PRIMARY KEY DEFAULT true CHECK (singleton),
    lineage uuid NOT NULL UNIQUE DEFAULT gen_random_uuid(),
    epoch bigint NOT NULL CHECK (epoch BETWEEN 1 AND 9007199254740991),
    last_xid xid8 -- coalesce changes within one committed transaction; not proof
);
INSERT INTO public.phara_workspace_acl_epoch_draft(epoch) VALUES(1);
REVOKE ALL ON SEQUENCE public.phara_workspace_acl_seq_draft FROM PUBLIC;
REVOKE ALL ON TABLE public.phara_workspace_acl_epoch_draft FROM PUBLIC;

-- Lock before allocating from the non-reusing sequence; transactions serialize
-- committed epoch order. Rollback reverts the row, not the allocated sequence
-- value. A restore/crash causing sequence rewind fails closed rather than reuse.
CREATE FUNCTION public.phara_bump_workspace_acl_epoch_draft() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path=pg_catalog AS $$
DECLARE previous bigint; candidate bigint; previous_xid xid8; xid xid8;
BEGIN
    xid:=pg_current_xact_id();
    SELECT epoch,last_xid INTO STRICT previous,previous_xid
        FROM public.phara_workspace_acl_epoch_draft WHERE singleton FOR UPDATE;
    IF previous_xid IS NOT DISTINCT FROM xid THEN RETURN NULL; END IF;
    candidate:=nextval('public.phara_workspace_acl_seq_draft'::regclass);
    IF candidate<=previous THEN RAISE EXCEPTION 'workspace ACL epoch cannot rewind'; END IF;
    UPDATE public.phara_workspace_acl_epoch_draft SET epoch=candidate,last_xid=xid WHERE singleton;
    RETURN NULL;
END $$;
REVOKE EXECUTE ON FUNCTION public.phara_bump_workspace_acl_epoch_draft() FROM PUBLIC;

-- Privileged explicit incarnation reset after a database restore/rollback.
-- This is NOT a production restore hook. A restored DB without mandatory
-- lineage rotation or an independent high-water anchor cannot safely issue proofs.
CREATE FUNCTION public.phara_rotate_workspace_acl_lineage_draft() RETURNS uuid
LANGUAGE plpgsql SECURITY DEFINER SET search_path=pg_catalog AS $$
DECLARE previous bigint; candidate bigint; replacement uuid;
BEGIN
    SELECT epoch INTO STRICT previous FROM public.phara_workspace_acl_epoch_draft WHERE singleton FOR UPDATE;
    candidate:=nextval('public.phara_workspace_acl_seq_draft'::regclass);
    IF candidate<=previous THEN RAISE EXCEPTION 'workspace ACL epoch cannot rewind'; END IF;
    replacement:=gen_random_uuid();
    UPDATE public.phara_workspace_acl_epoch_draft SET lineage=replacement,epoch=candidate,last_xid=pg_current_xact_id() WHERE singleton;
    RETURN replacement;
END $$;
REVOKE EXECUTE ON FUNCTION public.phara_rotate_workspace_acl_lineage_draft() FROM PUBLIC;

-- Exact visibility-affecting columns, not private content. Row predicates avoid
-- no-op updates and INSERT ... ON CONFLICT body autosaves falsely invalidating
-- every workspace. One epoch per committed ACL-changing transaction; TRUNCATE
-- is a separate statement trigger. All identifiers below are fixed reviewed names.
DO $$
DECLARE relation_name text; columns_list text[]; update_columns text; changed text;
BEGIN
    FOR relation_name, columns_list IN SELECT * FROM (VALUES
      ('phara_platform_config', ARRAY['server_scope']),
      ('phara_accounts', ARRAY['id','email','activated_at','is_first_admin']),
      ('phara_service_accounts', ARRAY['account_id']),
      ('phara_service_space_grants', ARRAY['space_id','account_id','role']),
      ('phara_teams', ARRAY['id']),
      ('phara_team_members', ARRAY['team_id','account_id','is_leader']),
      ('phara_spaces', ARRAY['id','owner_id']),
      ('phara_space_domains', ARRAY['space_id','domain']),
      ('phara_space_teams', ARRAY['space_id','team_id','role']),
      ('phara_folders', ARRAY['id','space_id','parent_id','parent_document_id']),
      ('phara_documents', ARRAY['id','space_id','folder_id','parent_document_id','version','mode','generation']),
      ('phara_document_versions', ARRAY['document_id','version']),
      ('phara_document_drafts', ARRAY['document_id','author_id']),
      ('phara_retained_document_drafts', ARRAY['document_id','author_id','generation']),
      ('phara_task_spaces', ARRAY['space_id']),
      ('phara_task_statuses', ARRAY['space_id','id','archived_at','is_start','is_completed']),
      ('phara_tasks', ARRAY['id','space_id','status_id','parent_id','kind','archived','author_id','assignee_id']),
      ('phara_task_views', ARRAY['id','space_id','owner_id','version','settings','is_default'])
    ) AS acl_tables(name, columns) LOOP
        SELECT string_agg(format('%I',c),', '),string_agg(format('OLD.%I IS DISTINCT FROM NEW.%I',c,c),' OR ')
            INTO update_columns,changed FROM unnest(columns_list) AS c;
        EXECUTE format('CREATE TRIGGER phara_workspace_acl_rows_draft AFTER INSERT OR DELETE ON public.%I FOR EACH ROW EXECUTE FUNCTION public.phara_bump_workspace_acl_epoch_draft()',relation_name);
        EXECUTE format('CREATE TRIGGER phara_workspace_acl_update_draft AFTER UPDATE OF %s ON public.%I FOR EACH ROW WHEN (%s) EXECUTE FUNCTION public.phara_bump_workspace_acl_epoch_draft()',update_columns,relation_name,changed);
        EXECUTE format('CREATE TRIGGER phara_workspace_acl_truncate_draft AFTER TRUNCATE ON public.%I FOR EACH STATEMENT EXECUTE FUNCTION public.phara_bump_workspace_acl_epoch_draft()',relation_name);
        EXECUTE format('ALTER TABLE public.%I ENABLE ALWAYS TRIGGER phara_workspace_acl_rows_draft',relation_name);
        EXECUTE format('ALTER TABLE public.%I ENABLE ALWAYS TRIGGER phara_workspace_acl_update_draft',relation_name);
        EXECUTE format('ALTER TABLE public.%I ENABLE ALWAYS TRIGGER phara_workspace_acl_truncate_draft',relation_name);
    END LOOP;
END $$;

-- A bounded one-latest receipt per account, not a document/body/cache store.
-- Profile/tab/server/derived-session identity and exact selected object IDs
-- + canonically computed digest only, so a fresh live read can recheck every ID
-- before exposing expected digest to a future trusted main broker. No raw UUID
-- of phara_web_sessions, cookie/hash, token, renderer digest, titles or content.
CREATE TABLE public.phara_workspace_restoration_receipt_draft (
    account_id bigint PRIMARY KEY REFERENCES public.phara_accounts(id) ON DELETE CASCADE,
    server_scope uuid NOT NULL,
    profile_id uuid NOT NULL,
    tab_id uuid NOT NULL,
    session_binding uuid NOT NULL,
    session_epoch bigint NOT NULL CHECK (session_epoch BETWEEN 1 AND 9007199254740991),
    session_expires_at timestamptz NOT NULL,
    epoch_lineage uuid NOT NULL,
    permission_epoch bigint NOT NULL CHECK (permission_epoch BETWEEN 1 AND 9007199254740991),
    space_id bigint NOT NULL REFERENCES public.phara_spaces(id) ON DELETE CASCADE,
    view_kind text NOT NULL CHECK (view_kind IN ('overview','documents','tasks')),
    document_id bigint CHECK (document_id BETWEEN 1 AND 9007199254740991),
    folder_id bigint CHECK (folder_id BETWEEN 1 AND 9007199254740991),
    task_id bigint CHECK (task_id BETWEEN 1 AND 9007199254740991),
    task_layout text,
    metadata_digest bytea NOT NULL CHECK (octet_length(metadata_digest)=32),
    enrolled_at timestamptz NOT NULL,
    expires_at timestamptz NOT NULL CHECK (expires_at>enrolled_at AND expires_at<=session_expires_at AND expires_at<=enrolled_at+interval '24 hours'),
    CHECK (account_id BETWEEN 1 AND 9007199254740991 AND space_id BETWEEN 1 AND 9007199254740991),
    CHECK ((view_kind='overview' AND document_id IS NULL AND folder_id IS NULL AND task_id IS NULL AND task_layout IS NULL)
        OR (view_kind='documents' AND (document_id IS NULL OR folder_id IS NULL) AND task_id IS NULL AND task_layout IS NULL)
        OR (view_kind='tasks' AND document_id IS NULL AND folder_id IS NULL AND task_layout IS NOT NULL AND task_layout IN ('table','board','timeline','links')))
);
REVOKE ALL ON public.phara_workspace_restoration_receipt_draft FROM PUBLIC;