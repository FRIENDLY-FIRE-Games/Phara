-- Provisional predecessor guard, after Channel Info11; exact catalogue/ACL pins still unmeasured.
DO $$ BEGIN
 IF current_database()<>'messenger' OR current_user<>'phara_messenger' OR current_user<>session_user
 OR (SELECT array_agg(version ORDER BY version) FROM public.messenger_schema_migrations) IS DISTINCT FROM ARRAY(SELECT generate_series(1,11))
 OR NOT EXISTS(SELECT 1 FROM pg_roles r WHERE r.rolname=current_user AND r.rolcanlogin AND NOT (r.rolsuper OR r.rolcreatedb OR r.rolcreaterole OR r.rolreplication OR r.rolbypassrls))
 OR NOT EXISTS(SELECT 1 FROM pg_database d JOIN pg_roles r ON r.oid=d.datdba WHERE d.datname=current_database() AND r.rolname='phara_messenger_bootstrap')
 THEN RAISE EXCEPTION 'exact ordinary-owner Messenger11 predecessor required'; END IF;
END; $$;

-- REVIEW ONLY: proposed Messenger M012 after separately reviewed Channel Info
-- M011. No registered migration, seed, open state, historical drain or grants.
CREATE TABLE public.messenger_quiet_prospective_epochs (
    delivery_epoch uuid PRIMARY KEY,
    server_scope uuid NOT NULL,
    presence_incarnation uuid NOT NULL,
    predecessor_event uuid NOT NULL REFERENCES public.messenger_draft_quiet_fence_inbox(event_id) ON DELETE RESTRICT,
    predecessor_disposition text NOT NULL CHECK(predecessor_disposition='unconfirmed'),
    approval_nonce uuid NOT NULL UNIQUE,
    owner_approval_sha256 bytea NOT NULL UNIQUE CHECK(octet_length(owner_approval_sha256)=32),
    release_manifest_sha256 bytea NOT NULL CHECK(octet_length(release_manifest_sha256)=32),
    prior_writer_closure_sha256 bytea NOT NULL CHECK(octet_length(prior_writer_closure_sha256)=32),
    policy_snapshot_sha256 bytea NOT NULL CHECK(octet_length(policy_snapshot_sha256)=32),
    writer_instance uuid NOT NULL UNIQUE,
    prepared_at timestamptz NOT NULL,
    expires_at timestamptz NOT NULL CHECK(expires_at>prepared_at AND expires_at<=prepared_at+interval '2 minutes'),
    owner_commit_sha256 bytea UNIQUE CHECK(octet_length(owner_commit_sha256)=32),
    committed_at timestamptz,
    retired_at timestamptz,
    UNIQUE(server_scope,presence_incarnation,delivery_epoch),
    CHECK(delivery_epoch<>presence_incarnation AND delivery_epoch<>approval_nonce AND predecessor_event<>delivery_epoch),
    CHECK((owner_commit_sha256 IS NULL)=(committed_at IS NULL)),
    CHECK(committed_at IS NULL OR (committed_at>=prepared_at AND committed_at<expires_at)),
    CHECK(retired_at IS NULL OR retired_at>=COALESCE(committed_at,prepared_at))
);
CREATE UNIQUE INDEX messenger_quiet_prospective_one_unretired ON public.messenger_quiet_prospective_epochs(server_scope) WHERE retired_at IS NULL;
REVOKE ALL ON public.messenger_quiet_prospective_epochs FROM PUBLIC;

-- Burn a post-boundary attempt before its final local optional WS write.
-- A missing ACK is a durable unconfirmed outcome, not just an empty local map.
-- A new epoch never reuses a dispatch identity or moves old history into it.
CREATE TABLE public.messenger_quiet_prospective_attempts (
    dispatch_id uuid PRIMARY KEY,
    server_scope uuid NOT NULL,
    presence_incarnation uuid NOT NULL,
    delivery_epoch uuid NOT NULL,
    surface text NOT NULL CHECK(surface IN ('in-app','incoming-ring')),
    permit_binding_sha256 bytea NOT NULL UNIQUE CHECK(octet_length(permit_binding_sha256)=32),
    recipient_id bigint NOT NULL CHECK(recipient_id>0),
    receiver_binding_sha256 bytea NOT NULL CHECK(octet_length(receiver_binding_sha256)=32),
    admitted_at timestamptz NOT NULL,
    expires_at timestamptz NOT NULL CHECK(expires_at>admitted_at AND expires_at<=admitted_at+interval '2 seconds'),
    app_ack_sha256 bytea UNIQUE CHECK(octet_length(app_ack_sha256)=32),
    acknowledged_at timestamptz,
    unconfirmed_at timestamptz,
    FOREIGN KEY(server_scope,presence_incarnation,delivery_epoch) REFERENCES public.messenger_quiet_prospective_epochs(server_scope,presence_incarnation,delivery_epoch) ON DELETE RESTRICT,
    CHECK((app_ack_sha256 IS NULL)=(acknowledged_at IS NULL)),
    CHECK(acknowledged_at IS NULL OR (acknowledged_at>=admitted_at AND acknowledged_at<expires_at)),
    CHECK(unconfirmed_at IS NULL OR (acknowledged_at IS NULL AND unconfirmed_at>=admitted_at))
);
REVOKE ALL ON public.messenger_quiet_prospective_attempts FROM PUBLIC;

-- Independent writer fence projection and immutable inbound event identity.
-- Missing/unknown generation denies new optional local admission. No old
-- history replay. A gap cannot be converted into a confirmed applied event.
CREATE TABLE public.messenger_quiet_prospective_policy_fences (
    delivery_epoch uuid NOT NULL REFERENCES public.messenger_quiet_prospective_epochs(delivery_epoch) ON DELETE RESTRICT,
    recipient_id bigint NOT NULL CHECK(recipient_id>=0),
    generation bigint NOT NULL CHECK(generation>0),
    policy_binding_sha256 bytea NOT NULL CHECK(octet_length(policy_binding_sha256)=32),
    phase text NOT NULL CHECK(phase IN ('current','unknown')),
    projected_at timestamptz NOT NULL,
    PRIMARY KEY(delivery_epoch,recipient_id)
);
CREATE TABLE public.messenger_quiet_prospective_fence_events (
    event_id uuid PRIMARY KEY,
    delivery_epoch uuid NOT NULL REFERENCES public.messenger_quiet_prospective_epochs(delivery_epoch) ON DELETE RESTRICT,
    recipient_id bigint NOT NULL CHECK(recipient_id>=0),
    generation bigint NOT NULL CHECK(generation>0),
    policy_binding_sha256 bytea NOT NULL CHECK(octet_length(policy_binding_sha256)=32),
    event_sha256 bytea NOT NULL UNIQUE CHECK(octet_length(event_sha256)=32),
    receipt_sha256 bytea NOT NULL UNIQUE CHECK(octet_length(receipt_sha256)=32),
    received_at timestamptz NOT NULL,
    UNIQUE(delivery_epoch,recipient_id,generation)
);
REVOKE ALL ON public.messenger_quiet_prospective_policy_fences,public.messenger_quiet_prospective_fence_events FROM PUBLIC;
-- Authenticate directional event/epoch/nonce/body before CAS. Lock epoch and
-- projection before local optional write/attempt CAS. Exact current owner
-- signed proof still required per dispatch; replicated map alone cannot allow.

INSERT INTO public.messenger_schema_migrations(version) VALUES(12);
