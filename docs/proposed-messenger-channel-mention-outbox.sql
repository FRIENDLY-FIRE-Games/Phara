-- Current reviewed predecessor exact Messenger9 under its ordinary table owner,
-- database bootstrap remains separate. No live execution approved.
DO $$ BEGIN
 IF current_database()<>'messenger' OR current_user<>'phara_messenger' OR current_user<>session_user
 OR (SELECT array_agg(version ORDER BY version) FROM public.messenger_schema_migrations) IS DISTINCT FROM ARRAY(SELECT generate_series(1,9))
 OR NOT EXISTS(SELECT 1 FROM pg_roles r WHERE r.rolname=current_user AND r.rolcanlogin AND NOT (r.rolsuper OR r.rolcreatedb OR r.rolcreaterole OR r.rolreplication OR r.rolbypassrls))
 OR NOT EXISTS(SELECT 1 FROM pg_database d JOIN pg_roles r ON r.oid=d.datdba WHERE d.datname=current_database() AND r.rolname='phara_messenger_bootstrap')
 THEN RAISE EXCEPTION 'exact ordinary-owner Messenger9 predecessor required'; END IF;
END; $$;
-- PROPOSED Messenger M010+ (number not assigned); no automatic migration or dispatch approval.
-- Unnumbered disposable REVIEW fixture only. Never embedded or run on ordinary schema.
CREATE TABLE messenger_channel_mention_review_rate (
 scope uuid NOT NULL, incarnation uuid NOT NULL, author_id bigint NOT NULL CHECK(author_id>0),
 bucket text NOT NULL CHECK(bucket='global' OR bucket ~ '^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$'),
 window_started timestamptz NOT NULL,last_at timestamptz NOT NULL CHECK(last_at>=window_started),
 count integer NOT NULL CHECK(count BETWEEN 1 AND 5),
 PRIMARY KEY(scope,incarnation,author_id,bucket)
);
CREATE TABLE messenger_channel_mention_review_intent (
 scope uuid NOT NULL,incarnation uuid NOT NULL,channel_id uuid NOT NULL,message_id uuid NOT NULL,
 message_version bigint NOT NULL CHECK(message_version=1),
 sender_id bigint NOT NULL CHECK(sender_id>0),
 recipient_id bigint NOT NULL CHECK(recipient_id>0 AND recipient_id<>sender_id),membership_id bigint NOT NULL CHECK(membership_id>0),
 reasons smallint NOT NULL CHECK(reasons BETWEEN 1 AND 7),
 dispatch_id uuid NOT NULL UNIQUE,
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(scope,incarnation,channel_id,message_id,recipient_id),
 FOREIGN KEY(channel_id,message_id) REFERENCES messenger_messages(channel_id,id),
 FOREIGN KEY(membership_id,channel_id,recipient_id) REFERENCES messenger_channel_members(id,channel_id,account_id)
);
-- A later reviewed owner permit can bind a single surface presentation/ACK.
-- No ordinary worker/route may interpret these rows as permission to notify.
CREATE TABLE messenger_channel_mention_review_dispatch (
 dispatch_id uuid NOT NULL REFERENCES messenger_channel_mention_review_intent(dispatch_id),
 surface text NOT NULL CHECK(surface='in-app'),
 state text NOT NULL DEFAULT 'pending' CHECK(state IN('pending','suppressed','consumed','app-accepted')),
 lease_id uuid,lease_until timestamptz,permit_digest bytea,acknowledged_at timestamptz,
 PRIMARY KEY(dispatch_id,surface),
 CHECK((lease_id IS NULL)=(lease_until IS NULL)),
 CHECK(permit_digest IS NULL OR octet_length(permit_digest)=32),
 CHECK(state NOT IN('consumed','app-accepted') OR (lease_id IS NOT NULL AND permit_digest IS NOT NULL)),
 CHECK((state='app-accepted')=(acknowledged_at IS NOT NULL))
);

-- Bounded worker poll and expired-lease scans, no historical send replay.
CREATE INDEX messenger_channel_mention_review_intent_poll ON messenger_channel_mention_review_intent(scope,incarnation,created_at,dispatch_id);
CREATE INDEX messenger_channel_mention_review_dispatch_expiry ON messenger_channel_mention_review_dispatch(lease_until,dispatch_id) WHERE state IN('pending','consumed');
