-- Current reviewed predecessor exact Messenger9 under its ordinary table owner,
-- database bootstrap remains separate. No live execution approved.
DO $$ BEGIN
 IF current_database()<>'messenger' OR current_user<>'phara_messenger' OR current_user<>session_user
 OR (SELECT array_agg(version ORDER BY version) FROM public.messenger_schema_migrations) IS DISTINCT FROM ARRAY(SELECT generate_series(1,9))
 OR NOT EXISTS(SELECT 1 FROM pg_roles r WHERE r.rolname=current_user AND r.rolcanlogin AND NOT (r.rolsuper OR r.rolcreatedb OR r.rolcreaterole OR r.rolreplication OR r.rolbypassrls))
 OR NOT EXISTS(SELECT 1 FROM pg_database d JOIN pg_roles r ON r.oid=d.datdba WHERE d.datname=current_database() AND r.rolname='phara_messenger_bootstrap')
 THEN RAISE EXCEPTION 'exact ordinary-owner Messenger9 predecessor required'; END IF;
END; $$;
-- PROPOSAL ONLY: additive receiver schema after current Messenger M009.
-- Isolated transactional rehearsal only; no migration registration, grants or active context seed.
-- Separate from the special-mention message rate/outbox/dispatch migration.
-- REVIEW ONLY, UNREGISTERED Messenger-side quiet barrier.
-- No owner schedule, mandatory flag, credential, sender identity or grants.
-- Explicit operator-reviewed incarnation/version reconciliation initializes
-- context; receipt/webhook must never learn a new incarnation automatically.
CREATE TABLE messenger_draft_quiet_fence_context (
  singleton boolean PRIMARY KEY DEFAULT true CHECK (singleton),
  server_scope uuid NOT NULL UNIQUE,
  incarnation uuid NOT NULL UNIQUE,
  global_generation bigint NOT NULL CHECK (global_generation>0),
  phase text NOT NULL CHECK (phase IN ('open','pending','unknown')),
  event_id uuid
);
CREATE TABLE messenger_draft_quiet_fence_recipient (
  recipient_id bigint PRIMARY KEY CHECK (recipient_id>0),
  own_generation bigint NOT NULL CHECK (own_generation>=0),
  phase text NOT NULL CHECK (phase IN ('open','pending','unknown')),
  event_id uuid
);
CREATE TABLE messenger_draft_quiet_fence_inbox (
  event_id uuid PRIMARY KEY,
  server_scope uuid NOT NULL,
  incarnation uuid NOT NULL,
  kind text NOT NULL CHECK (kind IN ('global','recipient')),
  recipient_id bigint NOT NULL CHECK ((kind='global' AND recipient_id=0) OR (kind='recipient' AND recipient_id>0)),
  generation bigint NOT NULL CHECK (generation>0),
  body_hash bytea NOT NULL CHECK (octet_length(body_hash)=32),
  received_at timestamptz NOT NULL DEFAULT clock_timestamp(),
  deadline timestamptz NOT NULL,
  drain_state text NOT NULL CHECK (drain_state IN ('pending','acked','unconfirmed','superseded')),
  required integer NOT NULL DEFAULT 0 CHECK (required BETWEEN 0 AND 320),
  acknowledged integer NOT NULL DEFAULT 0 CHECK (acknowledged BETWEEN 0 AND required),
  terminal_at timestamptz,
  UNIQUE(incarnation,kind,recipient_id,generation),
  CHECK ((drain_state='pending')=(terminal_at IS NULL)),
  CHECK (drain_state<>'acked' OR (required>0 AND acknowledged=required))
);
CREATE TABLE messenger_draft_quiet_fence_nonces (
  key_id text NOT NULL,
  nonce uuid NOT NULL,
  event_id uuid NOT NULL,
  body_hash bytea NOT NULL CHECK (octet_length(body_hash)=32),
  expires_at timestamptz NOT NULL,
  PRIMARY KEY(key_id,nonce)
);
CREATE INDEX messenger_draft_quiet_fence_nonce_expiry ON messenger_draft_quiet_fence_nonces(expires_at);
CREATE TABLE messenger_draft_quiet_receiver_leases (
  connection_id uuid PRIMARY KEY,
  instance_id uuid NOT NULL,
  recipient_id bigint NOT NULL CHECK (recipient_id>0),
  session_id uuid NOT NULL,
  session_epoch bigint NOT NULL CHECK (session_epoch>0),
  lease_id uuid NOT NULL UNIQUE,
  lease_until timestamptz NOT NULL,
  global_generation bigint NOT NULL CHECK (global_generation>0),
  own_generation bigint NOT NULL CHECK (own_generation>=0),
  state text NOT NULL CHECK (state IN ('active','blocked','closed'))
);
CREATE INDEX messenger_draft_quiet_receiver_live ON messenger_draft_quiet_receiver_leases(recipient_id,lease_until)
  WHERE state IN ('active','blocked');
-- Snapshot exact peers at durable fence receipt. Do NOT FK to live leases:
-- disconnect/expiration must not erase a required ACK.
CREATE TABLE messenger_draft_quiet_fence_expected (
  event_id uuid NOT NULL REFERENCES messenger_draft_quiet_fence_inbox(event_id) ON DELETE CASCADE,
  connection_id uuid NOT NULL,
  instance_id uuid NOT NULL,
  recipient_id bigint NOT NULL CHECK (recipient_id>0),
  session_id uuid NOT NULL,
  session_epoch bigint NOT NULL CHECK (session_epoch>0),
  lease_id uuid NOT NULL,
  fence_nonce uuid NOT NULL UNIQUE,
  acknowledged_at timestamptz,
  PRIMARY KEY(event_id,connection_id)
);

-- REVIEW ONLY: separate Messenger private one-use local writer claim.
-- Owner consume and this claim are independent transactions. A failed write
-- burns the dispatch; never replay optional audio or claim exactly-once sound.
CREATE TABLE messenger_draft_quiet_writer_claims (
  dispatch_id uuid PRIMARY KEY,
  server_scope uuid NOT NULL,
  incarnation uuid NOT NULL,
  recipient_id bigint NOT NULL CHECK (recipient_id>0),
  session_id uuid NOT NULL,
  session_epoch bigint NOT NULL CHECK (session_epoch>0),
  connection_id uuid NOT NULL,
  instance_id uuid NOT NULL,
  lease_id uuid NOT NULL,
  global_generation bigint NOT NULL CHECK (global_generation>0),
  own_generation bigint NOT NULL CHECK (own_generation>=0),
  claimed_at timestamptz NOT NULL DEFAULT clock_timestamp()
);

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

-- Paired target ledger only. No context or receiver initialized, no data
-- modification to messages, membership, read state, or existing calls.
INSERT INTO public.messenger_schema_migrations(version) VALUES(10);
