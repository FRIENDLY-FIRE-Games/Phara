-- PROPOSED M070 ONLY. NOT embedded, not numbered/registered, not executable deploy approval.
CREATE TABLE phara_presence_review_epoch (
    singleton boolean PRIMARY KEY CHECK (singleton),
    incarnation uuid NOT NULL,
    phase text NOT NULL CHECK(phase IN ('open','retired'))
);
CREATE TABLE phara_presence_review_catalog (
    singleton boolean PRIMARY KEY CHECK (singleton),
    version bigint NOT NULL CHECK (version > 0)
);
INSERT INTO phara_presence_review_catalog VALUES (true,1);
CREATE TABLE phara_presence_review_templates (
    id uuid PRIMARY KEY,
    name text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 40),
    emoji text NOT NULL CHECK (octet_length(emoji) BETWEEN 1 AND 128),
    enabled boolean NOT NULL,
    version bigint NOT NULL CHECK (version > 0)
);
CREATE TABLE phara_presence_review_choices (
    account_id bigint PRIMARY KEY REFERENCES phara_accounts(id) ON DELETE CASCADE,
    mode text NOT NULL DEFAULT 'available' CHECK (mode IN ('available','away')),
    label_id uuid REFERENCES phara_presence_review_templates(id),
    version bigint NOT NULL DEFAULT 1 CHECK (version > 0),
    availability_revision bigint NOT NULL DEFAULT 1 CHECK (availability_revision BETWEEN 1 AND version)
);
-- Volatile status data. Approved backup/recovery must explicitly exclude and
-- invalidate these tables before admission; unlogged does NOT imply backup exclusion.
CREATE UNLOGGED TABLE phara_presence_review_activity (
    account_id bigint PRIMARY KEY REFERENCES phara_accounts(id) ON DELETE CASCADE,
    incarnation uuid NOT NULL,
    last_activity timestamptz,
    last_confirmed timestamptz
);
CREATE UNLOGGED TABLE phara_presence_review_leases (
    id uuid PRIMARY KEY,
    connection_id uuid NOT NULL UNIQUE,
    account_id bigint NOT NULL REFERENCES phara_accounts(id) ON DELETE CASCADE,
    incarnation uuid NOT NULL,
    session_id uuid NOT NULL,
    session_epoch bigint NOT NULL CHECK (session_epoch > 0),
    sequence bigint NOT NULL DEFAULT 0 CHECK (sequence BETWEEN 0 AND 9007199254740991),
    confirmed_at timestamptz NOT NULL,
    expires_at timestamptz NOT NULL CHECK (expires_at > confirmed_at)
);
CREATE INDEX phara_presence_review_leases_account ON phara_presence_review_leases(account_id,incarnation,expires_at);
-- Durable coarse last-confirmed checkpoint: only an actual owner confirmed
-- heartbeat timestamp, never estimated disconnect/expiry, no activity history.
-- Old incarnation is withheld unless separately reviewed recovery rebinds it.
CREATE TABLE phara_presence_review_checkpoint (
    account_id bigint PRIMARY KEY REFERENCES phara_accounts(id) ON DELETE CASCADE,
    incarnation uuid NOT NULL,
    confirmed_at timestamptz NOT NULL
);
-- Typed protected admin catalogue challenge, no raw password/TOTP/handle.
-- Shared existing owner credential throttle/replay/audit transaction. Unregistered.
CREATE TABLE phara_presence_review_catalog_actions (
    challenge_hash bytea PRIMARY KEY CHECK(octet_length(challenge_hash)=32),
    server_scope uuid NOT NULL,
    incarnation uuid NOT NULL,
    actor_id bigint NOT NULL REFERENCES phara_accounts(id) ON DELETE CASCADE,
    session_hash bytea NOT NULL CHECK(octet_length(session_hash)=32),
    session_epoch bigint NOT NULL CHECK(session_epoch>0),
    authority_revision bigint NOT NULL CHECK(authority_revision>=0),
    purpose text NOT NULL CHECK(purpose='presence.catalogue.edit.v1'),
    intent_hash bytea NOT NULL CHECK(octet_length(intent_hash)=32),
    issued_at timestamptz NOT NULL,
    expires_at timestamptz NOT NULL CHECK(expires_at>issued_at AND expires_at<=issued_at+interval '2 minutes'),
    state text NOT NULL CHECK(state IN ('prepared','consumed','invalidated'))
);
CREATE INDEX phara_presence_review_catalog_actions_actor ON phara_presence_review_catalog_actions(actor_id,issued_at);
-- Opaque hashed per-current-session connection handle; volatile, never backed up.
CREATE UNLOGGED TABLE phara_presence_review_connection_handles (
    handle_hash bytea PRIMARY KEY CHECK(octet_length(handle_hash)=32),
    lease_id uuid NOT NULL UNIQUE REFERENCES phara_presence_review_leases(id) ON DELETE CASCADE
);

-- REVIEW ONLY: no numbered migration, grant or ordinary route. Exact owner
-- signed direct projection request dedupe and coarse per-viewer rate budget;
-- no bearer token, schedule, target, activity or response body retained.
CREATE TABLE phara_presence_review_direct_requests (
    incarnation uuid NOT NULL,
    request_id uuid NOT NULL,
    viewer_id bigint NOT NULL CHECK(viewer_id>0),
    expires_at timestamptz NOT NULL,
    PRIMARY KEY (incarnation,request_id)
);
CREATE INDEX phara_presence_review_direct_requests_viewer ON phara_presence_review_direct_requests(viewer_id,expires_at);
CREATE INDEX phara_presence_review_direct_requests_expiry ON phara_presence_review_direct_requests(expires_at);
CREATE TABLE phara_presence_review_direct_budget (
    incarnation uuid NOT NULL,
    viewer_id bigint NOT NULL CHECK(viewer_id>0),
    window_start timestamptz NOT NULL,
    count integer NOT NULL CHECK(count BETWEEN 1 AND 20),
    PRIMARY KEY (incarnation,viewer_id)
);

INSERT INTO phara_presence_review_epoch(singleton,incarnation,phase) VALUES(true,gen_random_uuid(),'open');

INSERT INTO public.phara_schema_migrations(version) VALUES (70);
