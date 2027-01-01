-- REVIEW-ONLY M013. The Go wrapper checks exact measured M012 ordinary
-- catalogue/ACL before this statement and binds the expected server scope.
-- This file is not a registered ordinary migration.
DO $$ BEGIN
 IF current_database()<>'messenger' OR current_user<>'phara_messenger' OR current_user<>session_user
 OR (SELECT array_agg(version ORDER BY version) FROM public.messenger_schema_migrations) IS DISTINCT FROM ARRAY(SELECT generate_series(1,12))
 OR NOT EXISTS(SELECT 1 FROM pg_roles r WHERE r.rolname=current_user AND r.oid<>10 AND r.rolcanlogin AND NOT (r.rolsuper OR r.rolcreatedb OR r.rolcreaterole OR r.rolreplication OR r.rolbypassrls))
 OR EXISTS(SELECT 1 FROM pg_auth_members WHERE member=current_user::regrole OR roleid=current_user::regrole)
 OR NOT EXISTS(SELECT 1 FROM pg_roles WHERE rolname='phara_messenger_bootstrap' AND rolcanlogin AND rolsuper AND rolname<>current_user)
 OR NOT EXISTS(SELECT 1 FROM pg_database d JOIN pg_roles r ON r.oid=d.datdba WHERE d.datname=current_database() AND r.rolname='phara_messenger_bootstrap')
 OR (SELECT count(*) FROM public.messenger_platform_config)<>1
 OR NOT EXISTS(SELECT 1 FROM public.messenger_platform_config WHERE singleton AND server_scope<>'00000000-0000-0000-0000-000000000000'::uuid AND server_scope::text=current_setting('phara.discussions_m013.expected_scope',true))
 OR to_regclass('public.messenger_discussion_follows') IS NOT NULL
 OR to_regclass('public.messenger_draft_discussion_follows') IS NOT NULL
 THEN RAISE EXCEPTION 'exact ordinary-owner Messenger12 predecessor and scope required'; END IF;
END; $$;

CREATE TABLE public.messenger_discussion_follows (
 membership_id bigint NOT NULL,
 channel_id uuid NOT NULL,
 account_id bigint NOT NULL CHECK(account_id>0),
 root_id uuid NOT NULL,
 followed_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(membership_id,root_id),
 FOREIGN KEY(membership_id,channel_id,account_id) REFERENCES public.messenger_channel_members(id,channel_id,account_id),
 FOREIGN KEY(channel_id,root_id) REFERENCES public.messenger_messages(channel_id,id)
);
CREATE INDEX messenger_discussion_follows_account ON public.messenger_discussion_follows(account_id,channel_id,root_id);
REVOKE ALL ON public.messenger_discussion_follows FROM PUBLIC;
INSERT INTO public.messenger_schema_migrations(version) VALUES(13);
