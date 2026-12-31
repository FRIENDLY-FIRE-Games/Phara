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
