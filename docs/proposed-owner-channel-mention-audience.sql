-- Current reviewed predecessor is exact registered Workspace71 (M070 Presence,
-- M071 Board), not the old pre-registration draft. No live execution approved.
DO $$ BEGIN
 IF current_database()<>'phara' OR current_user<>'phara' OR current_user<>session_user
 OR (SELECT array_agg(version ORDER BY version) FROM public.phara_schema_migrations) IS DISTINCT FROM ARRAY(SELECT generate_series(1,71))
 OR NOT EXISTS(SELECT 1 FROM pg_roles r JOIN pg_database d ON d.datdba=r.oid WHERE r.rolname=current_user AND d.datname=current_database() AND r.oid<>10 AND r.rolcanlogin AND NOT (r.rolsuper OR r.rolcreatedb OR r.rolcreaterole OR r.rolreplication OR r.rolbypassrls))
 OR EXISTS(SELECT 1 FROM pg_auth_members WHERE member=current_user::regrole OR roleid=current_user::regrole)
 THEN RAISE EXCEPTION 'exact ordinary-owner Workspace71 predecessor required'; END IF;
END; $$;
-- PROPOSED owner M072+ (not assigned; M070 Presence, M071 Board reserved).
CREATE TABLE phara_presence_review_channel_audience_nonces (
 scope uuid NOT NULL,incarnation uuid NOT NULL,challenge uuid NOT NULL,
 expires_at timestamptz NOT NULL,
 PRIMARY KEY(scope,incarnation,challenge)
);
CREATE INDEX phara_presence_review_channel_audience_nonce_expiry ON phara_presence_review_channel_audience_nonces(expires_at);
