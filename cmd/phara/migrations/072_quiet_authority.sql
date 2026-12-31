-- Current reviewed predecessor is exact registered Workspace71 (M070 Presence,
-- M071 Board), not the old pre-registration draft. No live execution approved.
DO $$ BEGIN
 IF current_database()<>'phara' OR current_user<>'phara' OR current_user<>session_user
 OR (SELECT array_agg(version ORDER BY version) FROM public.phara_schema_migrations) IS DISTINCT FROM ARRAY(SELECT generate_series(1,71))
 OR NOT EXISTS(SELECT 1 FROM pg_roles r JOIN pg_database d ON d.datdba=r.oid WHERE r.rolname=current_user AND d.datname=current_database() AND r.oid<>10 AND r.rolcanlogin AND NOT (r.rolsuper OR r.rolcreatedb OR r.rolcreaterole OR r.rolreplication OR r.rolbypassrls))
 OR EXISTS(SELECT 1 FROM pg_auth_members WHERE member=current_user::regrole OR roleid=current_user::regrole)
 THEN RAISE EXCEPTION 'exact ordinary-owner Workspace71 predecessor required'; END IF;
END; $$;
-- PROPOSAL ONLY: additive owner schema after exact registered M071 baseline.
-- Execute only in an isolated transactional owner migration rehearsal. No ledger insertion,
-- no ordinary registration, no grants, no readiness advertisement, and no policy initialization.
-- REVIEW M072 candidate: explicit DND constraint widened below; capability remains OFF.
-- Current M070 epoch has additional phase; future manifest must be remeasured, not copied.
DO $$ BEGIN
 IF NOT EXISTS (SELECT 1 FROM public.phara_presence_review_epoch WHERE singleton AND phase IN ('open','retired'))
    OR NOT EXISTS (SELECT 1 FROM public.phara_presence_review_catalog WHERE singleton AND version>0) THEN
   RAISE EXCEPTION 'presence baseline unavailable';
 END IF;
 IF EXISTS (SELECT 1 FROM public.phara_presence_review_choices WHERE mode NOT IN ('available','away')) THEN
   RAISE EXCEPTION 'unexpected prior presence mode';
 END IF;
END; $$;
CREATE TABLE phara_presence_review_fences (
    account_id bigint NOT NULL REFERENCES phara_accounts(id) ON DELETE CASCADE,
    incarnation uuid NOT NULL,
    availability_revision bigint NOT NULL CHECK (availability_revision > 1),
    created_at timestamptz NOT NULL,
    PRIMARY KEY (account_id,incarnation,availability_revision)
);
CREATE TABLE phara_presence_review_notification_permits (
    incarnation uuid NOT NULL,
    dispatch_id uuid NOT NULL,
    surface text NOT NULL CHECK(surface IN ('in-app','push','sound')),
    intent_hash bytea NOT NULL CHECK(octet_length(intent_hash)=32),
    worker_lease uuid NOT NULL,
    reserve_request_id uuid NOT NULL UNIQUE,
    consume_request_id uuid UNIQUE,
    permit_id uuid UNIQUE,
    availability_revision bigint,
    quiet_global bigint,
    quiet_personal bigint,
    authority_revision bigint,
    preferences_revision bigint,
    preference_policy_revision bigint,
    issued_at timestamptz NOT NULL,
    expires_at timestamptz NOT NULL,
    state text NOT NULL CHECK(state IN ('reserved','consumed','denied','obsolete')),
    PRIMARY KEY (incarnation,dispatch_id,surface),
    CHECK (expires_at>=issued_at AND expires_at<=issued_at+interval '2 seconds'),
    CHECK ((permit_id IS NULL)=(availability_revision IS NULL)),
    CHECK ((permit_id IS NULL)=(quiet_global IS NULL)),
    CHECK ((permit_id IS NULL)=(quiet_personal IS NULL)),
    CHECK ((permit_id IS NULL)=(authority_revision IS NULL)),
    CHECK ((permit_id IS NULL)=(preferences_revision IS NULL)),
    CHECK ((permit_id IS NULL)=(preference_policy_revision IS NULL)),
    CHECK (availability_revision IS NULL OR availability_revision>0),
    CHECK (quiet_global IS NULL OR quiet_global>0),
    CHECK (quiet_personal IS NULL OR quiet_personal>=0),
    CHECK (authority_revision IS NULL OR authority_revision>=0),
    CHECK (preferences_revision IS NULL OR preferences_revision>0),
    CHECK (preference_policy_revision IS NULL OR preference_policy_revision>0),
    CHECK (state NOT IN ('reserved','consumed') OR permit_id IS NOT NULL),
    CHECK (state<>'consumed' OR consume_request_id IS NOT NULL)
);
-- REVIEW ONLY: narrow actual owner notification preferences, explicit complete
-- account flags and initialized mandatory policy. Guard row version 0 is not
-- an allowing policy; only a protected typed owner action can initialize it.
CREATE TABLE phara_presence_review_notification_policy (
    singleton boolean PRIMARY KEY CHECK(singleton),
    version bigint NOT NULL CHECK(version>=0),
    initialized boolean NOT NULL,
    mandatory jsonb NOT NULL CHECK(jsonb_typeof(mandatory)='object' AND octet_length(mandatory::text)<=1024),
    CHECK(initialized=(version>0))
);
INSERT INTO phara_presence_review_notification_policy VALUES(true,0,false,'{}');
CREATE TABLE phara_presence_review_notification_preferences (
    account_id bigint PRIMARY KEY REFERENCES phara_accounts(id) ON DELETE CASCADE,
    version bigint NOT NULL CHECK(version>0),
    flags jsonb NOT NULL CHECK(jsonb_typeof(flags)='object' AND octet_length(flags::text)<=1024)
);
-- Private atomic invalidation intent, no preference contents. Actual worker
-- generation fanout/receiver stop remains separate, unregistered.
CREATE TABLE phara_presence_review_notification_pref_fences (
    incarnation uuid NOT NULL,
    kind text NOT NULL CHECK(kind IN ('global','recipient')),
    account_id bigint NOT NULL CHECK((kind='global' AND account_id=0) OR (kind='recipient' AND account_id>0)),
    generation bigint NOT NULL CHECK(generation>0),
    created_at timestamptz NOT NULL,
    PRIMARY KEY(incarnation,kind,account_id,generation)
);
CREATE TABLE phara_presence_review_notification_policy_actions (
    challenge_hash bytea PRIMARY KEY CHECK(octet_length(challenge_hash)=32),
    server_scope uuid NOT NULL,
    incarnation uuid NOT NULL,
    actor_id bigint NOT NULL REFERENCES phara_accounts(id) ON DELETE CASCADE,
    session_hash bytea NOT NULL CHECK(octet_length(session_hash)=32),
    session_epoch bigint NOT NULL CHECK(session_epoch>0),
    authority_revision bigint NOT NULL CHECK(authority_revision>=0),
    purpose text NOT NULL CHECK(purpose='notification.policy.edit.v1'),
    intent_hash bytea NOT NULL CHECK(octet_length(intent_hash)=32),
    issued_at timestamptz NOT NULL,
    expires_at timestamptz NOT NULL CHECK(expires_at>issued_at AND expires_at<=issued_at+interval '2 minutes'),
    state text NOT NULL CHECK(state IN ('prepared','consumed','invalidated'))
);
CREATE INDEX phara_presence_review_notification_policy_actions_actor ON phara_presence_review_notification_policy_actions(actor_id,issued_at);

-- DRAFT ONLY. Not embedded, numbered or registered as a production migration.
CREATE TABLE phara_draft_notification_quiet_policy (
  singleton boolean PRIMARY KEY DEFAULT true CHECK (singleton),
  version bigint NOT NULL CHECK (version > 0),
  mandatory boolean NOT NULL,
  enabled boolean NOT NULL,
  zone text NOT NULL CHECK (length(zone) BETWEEN 1 AND 64),
  start_minute smallint NOT NULL CHECK (start_minute BETWEEN 0 AND 1439),
  end_minute smallint NOT NULL CHECK (end_minute BETWEEN 0 AND 1439),
  CHECK ((enabled AND start_minute <> end_minute) OR (NOT enabled AND zone = 'UTC' AND start_minute = 0 AND end_minute = 0))
);
INSERT INTO phara_draft_notification_quiet_policy (singleton, version, mandatory, enabled, zone, start_minute, end_minute) VALUES (true, 1, false, false, 'UTC', 0, 0);
CREATE TABLE phara_draft_notification_quiet_preferences (
  account_id bigint PRIMARY KEY REFERENCES phara_accounts(id) ON DELETE CASCADE,
  version bigint NOT NULL CHECK (version > 0),
  overridden boolean NOT NULL,
  enabled boolean NOT NULL,
  zone text NOT NULL CHECK (length(zone) BETWEEN 1 AND 64),
  start_minute smallint NOT NULL CHECK (start_minute BETWEEN 0 AND 1439),
  end_minute smallint NOT NULL CHECK (end_minute BETWEEN 0 AND 1439),
  CHECK ((enabled AND start_minute <> end_minute) OR (NOT enabled AND zone = 'UTC' AND start_minute = 0 AND end_minute = 0)),
  CHECK (overridden OR NOT enabled)
);

-- DRAFT ONLY: disposable identity-owner critical-action fixture. Never embed,
-- register, or grant access to PlatformReader. The challenge contains no raw
-- password, TOTP, schedule, cookie, or privileged bearer proof.
CREATE TABLE phara_draft_quiet_step_up_actions (
    challenge_hash bytea PRIMARY KEY CHECK (octet_length(challenge_hash)=32),
    server_scope uuid NOT NULL,
    actor_id bigint NOT NULL REFERENCES phara_accounts(id) ON DELETE CASCADE,
    session_hash bytea NOT NULL CHECK (octet_length(session_hash)=32),
    session_epoch bigint NOT NULL CHECK (session_epoch>0),
    authority_revision bigint NOT NULL CHECK (authority_revision>=0),
    purpose text NOT NULL CHECK (purpose='phara.settings.quiet-hours.mandatory.v1'),
    intent_hash bytea NOT NULL CHECK (octet_length(intent_hash)=32),
    issued_at timestamptz NOT NULL,
    expires_at timestamptz NOT NULL CHECK (expires_at>issued_at AND expires_at<=issued_at+interval '2 minutes'),
    state text NOT NULL CHECK (state IN ('prepared','consumed','invalidated'))
);
CREATE INDEX phara_draft_quiet_step_up_actions_actor ON phara_draft_quiet_step_up_actions(actor_id,issued_at DESC);
CREATE INDEX phara_draft_quiet_step_up_actions_expiry ON phara_draft_quiet_step_up_actions(expires_at);

-- REVIEW ONLY, UNREGISTERED owner-side durable quiet generation/outbox.
-- No migration number, default insert, grant, trigger, production route or
-- ordinary platform outbox change. Explicit reviewed initialization must bind
-- current scope, fresh incarnation, and exact current policy/own versions.
CREATE TABLE phara_draft_quiet_fence_context (
  singleton boolean PRIMARY KEY DEFAULT true CHECK (singleton),
  server_scope uuid NOT NULL UNIQUE,
  incarnation uuid NOT NULL UNIQUE,
  global_generation bigint NOT NULL CHECK (global_generation>0),
  phase text NOT NULL CHECK (phase IN ('open','unknown'))
);
CREATE TABLE phara_draft_quiet_fence_recipient (
  recipient_id bigint PRIMARY KEY CHECK (recipient_id>0),
  own_generation bigint NOT NULL CHECK (own_generation>0)
);
CREATE TABLE phara_draft_quiet_fence_outbox (
  event_id uuid PRIMARY KEY,
  server_scope uuid NOT NULL,
  incarnation uuid NOT NULL,
  kind text NOT NULL CHECK (kind IN ('global','recipient')),
  recipient_id bigint NOT NULL CHECK ((kind='global' AND recipient_id=0) OR (kind='recipient' AND recipient_id>0)),
  generation bigint NOT NULL CHECK (generation>0),
  occurred_at timestamptz NOT NULL DEFAULT clock_timestamp(),
  next_attempt_at timestamptz NOT NULL DEFAULT clock_timestamp(),
  attempts integer NOT NULL DEFAULT 0 CHECK (attempts>=0),
  lease_id uuid,
  lease_until timestamptz,
  inbox_received_at timestamptz,
  dead_at timestamptz,
  drain_state text NOT NULL DEFAULT 'pending' CHECK (drain_state IN ('pending','acked','unconfirmed','superseded')),
  drain_required integer NOT NULL DEFAULT 0 CHECK (drain_required BETWEEN 0 AND 320),
  drain_acknowledged integer NOT NULL DEFAULT 0 CHECK (drain_acknowledged BETWEEN 0 AND drain_required),
  drain_terminal_at timestamptz,
  UNIQUE (incarnation,kind,recipient_id,generation),
  CHECK ((lease_id IS NULL)=(lease_until IS NULL)),
  CHECK (inbox_received_at IS NULL OR dead_at IS NULL),
  CHECK ((drain_state='pending')=(drain_terminal_at IS NULL)),
  CHECK (drain_state<>'acked' OR (drain_required>0 AND drain_acknowledged=drain_required))
);
CREATE INDEX phara_draft_quiet_fence_outbox_pending ON phara_draft_quiet_fence_outbox(next_attempt_at,event_id)
  WHERE inbox_received_at IS NULL AND dead_at IS NULL;
-- Authenticated reverse receipt replay binding only, never raw credential or
-- private schedule. Distinct directional key/endpoint review required.
CREATE TABLE phara_draft_quiet_fence_receipt_nonces (
  key_id text NOT NULL,
  nonce uuid NOT NULL,
  event_id uuid NOT NULL,
  body_hash bytea NOT NULL CHECK (octet_length(body_hash)=32),
  expires_at timestamptz NOT NULL,
  PRIMARY KEY(key_id,nonce)
);
CREATE INDEX phara_draft_quiet_fence_receipt_expiry ON phara_draft_quiet_fence_receipt_nonces(expires_at);

-- REVIEW ONLY: unregistered owner-private per-incarnation transient permit.
-- Never grant to phara_platform reader or Messenger. No schedule, sender,
-- password, ticket, credential or browser identifier is retained. Do not cascade delete a burned dispatch on account removal; owner current-account checks still gate every request.
CREATE TABLE phara_draft_quiet_durable_permits (
    dispatch_id uuid PRIMARY KEY,
    server_scope uuid NOT NULL,
    incarnation uuid NOT NULL,
    recipient_id bigint NOT NULL CHECK (recipient_id>0),
    session_id uuid NOT NULL,
    session_epoch bigint NOT NULL CHECK (session_epoch>0),
    authority_revision bigint NOT NULL CHECK (authority_revision>=0),
    connection_id uuid NOT NULL,
    instance_id uuid NOT NULL,
    lease_id uuid NOT NULL,
    global_generation bigint NOT NULL CHECK (global_generation>0),
    own_generation bigint NOT NULL CHECK (own_generation>=0),
    created_at timestamptz NOT NULL,
    expires_at timestamptz NOT NULL CHECK (expires_at>created_at AND expires_at<=created_at+interval '1 second'),
    state text NOT NULL CHECK (state IN ('reserved','consumed','denied')),
    terminal_at timestamptz,
    CHECK ((state='reserved')=(terminal_at IS NULL))
);
CREATE INDEX phara_draft_quiet_durable_permit_expiry ON phara_draft_quiet_durable_permits(expires_at);

-- REVIEW ONLY: exact shape of the tagged owner app binding/presentation
-- fixture from cache dad3764. No numbered migration, grants or runtime route.
-- Raw browser handle/ticket, schedule and message text are never persisted.
CREATE UNLOGGED TABLE phara_presence_review_app_socket_bindings (
    id uuid PRIMARY KEY,
    challenge uuid NOT NULL UNIQUE,
    handle_hash bytea NOT NULL REFERENCES phara_presence_review_connection_handles(handle_hash) ON DELETE CASCADE,
    lease_id uuid NOT NULL REFERENCES phara_presence_review_leases(id) ON DELETE CASCADE,
    dispatch_id uuid NOT NULL,
    worker_lease uuid NOT NULL,
    permit_id uuid NOT NULL,
    consume_request_id uuid NOT NULL,
    expires_at timestamptz NOT NULL
);
CREATE TABLE phara_presence_review_app_presentations (
    incarnation uuid NOT NULL,
    dispatch_id uuid NOT NULL,
    surface text NOT NULL CHECK(surface='in-app'),
    challenge uuid NOT NULL UNIQUE,
    binding_hash bytea NOT NULL CHECK(octet_length(binding_hash)=32),
    admit_request uuid NOT NULL UNIQUE,
    ack_request uuid UNIQUE,
    state text NOT NULL CHECK(state IN ('admitted','accepted','obsolete')),
    PRIMARY KEY (incarnation,dispatch_id,surface),
    FOREIGN KEY (incarnation,dispatch_id,surface) REFERENCES phara_presence_review_notification_permits(incarnation,dispatch_id,surface),
    CHECK (state<>'accepted' OR ack_request IS NOT NULL)
);

-- REVIEW ONLY: explicit effective fence mode, same durable quiet wire/outbox
-- receiver generation but orthogonal actual policy revisions. No defaults or
-- grants; initialize from exact identity-owner scope/incarnation and actual
-- quiet/prefs revision state in reviewed migration before admitting traffic.
-- Old quiet-only owner binaries MUST stay blocked on this effective mode.
CREATE TABLE phara_presence_review_effective_global (
 singleton boolean PRIMARY KEY CHECK(singleton),
 server_scope uuid NOT NULL,
 incarnation uuid NOT NULL,
 quiet_revision bigint NOT NULL CHECK(quiet_revision>0),
 preference_policy_revision bigint NOT NULL CHECK(preference_policy_revision>=0),
 generation bigint NOT NULL CHECK(generation>0)
);
CREATE TABLE phara_presence_review_effective_recipient (
 incarnation uuid NOT NULL,
 account_id bigint NOT NULL CHECK(account_id>0),
 quiet_revision bigint NOT NULL CHECK(quiet_revision>=0),
 availability_revision bigint NOT NULL CHECK(availability_revision>0),
 preference_revision bigint NOT NULL CHECK(preference_revision>=0),
 generation bigint NOT NULL CHECK(generation>=0),
 PRIMARY KEY(incarnation,account_id)
);
CREATE TABLE phara_presence_review_effective_permits (
 incarnation uuid NOT NULL,
 dispatch_id uuid NOT NULL,
 surface text NOT NULL CHECK(surface IN ('in-app','push','sound')),
 global_generation bigint NOT NULL CHECK(global_generation>0),
 recipient_generation bigint NOT NULL CHECK(recipient_generation>0),
 PRIMARY KEY(incarnation,dispatch_id,surface),
 FOREIGN KEY(incarnation,dispatch_id,surface) REFERENCES phara_presence_review_notification_permits(incarnation,dispatch_id,surface) ON DELETE CASCADE
);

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

-- Preserve existing valid choices, versions, labels, and availability revision.
-- This is storage capability, never feature activation. A separate exact
-- target readiness/receiver gate must precede any DND API/menu advertisement.
ALTER TABLE public.phara_presence_review_choices
 DROP CONSTRAINT phara_presence_review_choices_mode_check;
ALTER TABLE public.phara_presence_review_choices
 ADD CONSTRAINT phara_presence_review_choices_mode_check CHECK(mode IN ('available','away','dnd'));
INSERT INTO public.phara_schema_migrations(version) VALUES(72);
