-- Provisional predecessor guard; exact catalogue/ACL pins still unmeasured.
DO $$ BEGIN
 IF current_database()<>'phara' OR current_user<>'phara' OR current_user<>session_user
 OR (SELECT array_agg(version ORDER BY version) FROM public.phara_schema_migrations) IS DISTINCT FROM ARRAY(SELECT generate_series(1,72))
 OR NOT EXISTS(SELECT 1 FROM pg_roles r JOIN pg_database d ON d.datdba=r.oid WHERE r.rolname=current_user AND d.datname=current_database() AND r.oid<>10 AND r.rolcanlogin AND NOT (r.rolsuper OR r.rolcreatedb OR r.rolcreaterole OR r.rolreplication OR r.rolbypassrls))
 OR EXISTS(SELECT 1 FROM pg_auth_members WHERE member=current_user::regrole OR roleid=current_user::regrole)
 THEN RAISE EXCEPTION 'exact ordinary-owner Workspace72 predecessor required'; END IF;
END; $$;

-- REVIEW ONLY: proposed Workspace M073, not registered. Exact predecessor pins
-- and ACL/catalogue measurements remain necessary. No default seed/open/write.
CREATE TABLE public.phara_quiet_prospective_epochs (
    delivery_epoch uuid PRIMARY KEY,
    server_scope uuid NOT NULL,
    presence_incarnation uuid NOT NULL,
    predecessor_event uuid NOT NULL REFERENCES public.phara_draft_quiet_fence_outbox(event_id) ON DELETE RESTRICT,
    predecessor_disposition text NOT NULL CHECK(predecessor_disposition='unconfirmed'),
    approval_nonce uuid NOT NULL UNIQUE,
    actor_id bigint NOT NULL CHECK(actor_id>0),
    session_hash bytea NOT NULL CHECK(octet_length(session_hash)=32),
    session_epoch bigint NOT NULL CHECK(session_epoch>0),
    authority_revision bigint NOT NULL CHECK(authority_revision>=0),
    challenge_hash bytea NOT NULL UNIQUE CHECK(octet_length(challenge_hash)=32),
    intent_hash bytea NOT NULL CHECK(octet_length(intent_hash)=32),
    release_manifest_sha256 bytea NOT NULL CHECK(octet_length(release_manifest_sha256)=32),
    prior_writer_closure_sha256 bytea NOT NULL CHECK(octet_length(prior_writer_closure_sha256)=32),
    policy_snapshot_sha256 bytea NOT NULL CHECK(octet_length(policy_snapshot_sha256)=32),
    approved_at timestamptz NOT NULL,
    expires_at timestamptz NOT NULL CHECK(expires_at>approved_at AND expires_at<=approved_at+interval '2 minutes'),
    writer_receipt_sha256 bytea UNIQUE CHECK(octet_length(writer_receipt_sha256)=32),
    committed_at timestamptz,
    retired_at timestamptz,
    UNIQUE(server_scope,presence_incarnation,delivery_epoch),
    CHECK(delivery_epoch<>presence_incarnation AND delivery_epoch<>approval_nonce AND predecessor_event<>delivery_epoch),
    CHECK((writer_receipt_sha256 IS NULL)=(committed_at IS NULL)),
    CHECK(committed_at IS NULL OR (committed_at>=approved_at AND committed_at<expires_at)),
    CHECK(retired_at IS NULL OR retired_at>=COALESCE(committed_at,approved_at))
);
CREATE UNIQUE INDEX phara_quiet_prospective_one_unretired ON public.phara_quiet_prospective_epochs(server_scope) WHERE retired_at IS NULL;
REVOKE ALL ON public.phara_quiet_prospective_epochs FROM PUBLIC;

-- Additional mandatory binding of new permits to a new interval. The old
-- authority row is not updated/relabelled. A dispatch identity can never be
-- reused in another epoch. This is supplementary, NOT permission to dispatch.
CREATE TABLE public.phara_quiet_prospective_permit_epochs (
    dispatch_id uuid PRIMARY KEY,
    server_scope uuid NOT NULL,
    presence_incarnation uuid NOT NULL,
    delivery_epoch uuid NOT NULL,
    surface text NOT NULL CHECK(surface IN ('in-app','incoming-ring')),
    permit_binding_sha256 bytea NOT NULL UNIQUE CHECK(octet_length(permit_binding_sha256)=32),
    issued_at timestamptz NOT NULL,
    expires_at timestamptz NOT NULL CHECK(expires_at>issued_at AND expires_at<=issued_at+interval '2 seconds'),
    FOREIGN KEY(server_scope,presence_incarnation,delivery_epoch) REFERENCES public.phara_quiet_prospective_epochs(server_scope,presence_incarnation,delivery_epoch) ON DELETE RESTRICT
);
REVOKE ALL ON public.phara_quiet_prospective_permit_epochs FROM PUBLIC;

-- The new interval has its own generation namespaces. No existing generation2
-- or effective permit/receiver state is copied or reopened. Initial mapping is
-- an actual locked current-policy projection; no startup/default rows.
CREATE TABLE public.phara_quiet_prospective_policy_fences (
    delivery_epoch uuid NOT NULL REFERENCES public.phara_quiet_prospective_epochs(delivery_epoch) ON DELETE RESTRICT,
    recipient_id bigint NOT NULL CHECK(recipient_id>=0), -- 0 is global
    generation bigint NOT NULL CHECK(generation>0),
    policy_binding_sha256 bytea NOT NULL CHECK(octet_length(policy_binding_sha256)=32),
    projected_at timestamptz NOT NULL,
    PRIMARY KEY(delivery_epoch,recipient_id)
);
CREATE TABLE public.phara_quiet_prospective_fence_events (
    event_id uuid PRIMARY KEY,
    delivery_epoch uuid NOT NULL REFERENCES public.phara_quiet_prospective_epochs(delivery_epoch) ON DELETE RESTRICT,
    recipient_id bigint NOT NULL CHECK(recipient_id>=0),
    generation bigint NOT NULL CHECK(generation>0),
    policy_binding_sha256 bytea NOT NULL CHECK(octet_length(policy_binding_sha256)=32),
    event_sha256 bytea NOT NULL UNIQUE CHECK(octet_length(event_sha256)=32),
    occurred_at timestamptz NOT NULL,
    writer_receipt_sha256 bytea UNIQUE CHECK(octet_length(writer_receipt_sha256)=32),
    received_at timestamptz,
    UNIQUE(delivery_epoch,recipient_id,generation),
    CHECK((writer_receipt_sha256 IS NULL)=(received_at IS NULL)),
    CHECK(received_at IS NULL OR received_at>=occurred_at)
);
REVOKE ALL ON public.phara_quiet_prospective_policy_fences,public.phara_quiet_prospective_fence_events FROM PUBLIC;
-- Owner policy mutation locks exact current epoch and per-target mapping, CAS
-- generation+1 with current policy version and inserts the event in the same
-- transaction. Missing/mismatched map denies permit. No cross-database commit.

INSERT INTO public.phara_schema_migrations(version) VALUES(73);
