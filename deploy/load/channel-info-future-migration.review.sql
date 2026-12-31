-- REVIEW ONLY: not under registered migrations; no numbered ledger insertion.
-- One future additive Messenger migration, current exact schema10. Do not execute live.
BEGIN;
SET LOCAL search_path=public,pg_catalog;
DO $$ BEGIN
 IF current_database()<>'messenger' OR current_user<>'phara_messenger' OR current_user<>session_user
 OR (SELECT array_agg(version ORDER BY version) FROM public.messenger_schema_migrations) IS DISTINCT FROM ARRAY(SELECT generate_series(1,10))
 OR NOT EXISTS(SELECT 1 FROM pg_roles WHERE rolname=current_user AND rolcanlogin AND NOT (rolsuper OR rolcreatedb OR rolcreaterole OR rolreplication OR rolbypassrls))
 OR NOT EXISTS(SELECT 1 FROM pg_database d JOIN pg_roles r ON r.oid=d.datdba WHERE d.datname=current_database() AND r.rolname='phara_messenger_bootstrap')
 OR to_regclass('public.messenger_channel_personal_preferences') IS NOT NULL OR to_regclass('public.messenger_channel_info_metadata') IS NOT NULL
 THEN RAISE EXCEPTION 'exact ordinary-owner Messenger10 predecessor required'; END IF;
END; $$;
CREATE TABLE messenger_channel_personal_preferences (
 membership_id bigint PRIMARY KEY REFERENCES messenger_channel_members(id) ON DELETE CASCADE,
 version bigint NOT NULL CHECK(version BETWEEN 1 AND 9007199254740991),
 favorite boolean NOT NULL,
 mute_requested boolean NOT NULL,
 updated_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
ALTER TABLE messenger_channels ADD CONSTRAINT messenger_channels_info_identity UNIQUE(id,kind,visibility);
CREATE TABLE messenger_channel_info_metadata (
 channel_id uuid PRIMARY KEY,
 kind text NOT NULL CHECK(kind IN ('text','voice')),
 visibility text NOT NULL CHECK(visibility IN ('public','private')),
 version bigint NOT NULL CHECK(version BETWEEN 1 AND 9007199254740991),
 header text NOT NULL CHECK(char_length(header)<=240 AND header !~ '[[:cntrl:]]'),
 handle text NOT NULL CHECK(handle='' OR handle ~ '^[a-z][a-z0-9_]{2,31}$'),
 public_handle text GENERATED ALWAYS AS (CASE WHEN visibility='public' AND handle<>'' THEN handle ELSE NULL END) STORED,
 FOREIGN KEY(channel_id,kind,visibility) REFERENCES messenger_channels(id,kind,visibility) ON DELETE CASCADE,
 CONSTRAINT messenger_channel_info_metadata_public_handle UNIQUE(public_handle)
);

REVOKE ALL ON public.messenger_channel_personal_preferences,public.messenger_channel_info_metadata FROM PUBLIC;
-- No default data or effective mute grant. Existing channels remain unchanged.
-- Deliberately no numbered INSERT into messenger_schema_migrations.
-- Roll out only after independent exact catalog/ACL/backup/restore checks and reviewed registered migration.
ROLLBACK;
