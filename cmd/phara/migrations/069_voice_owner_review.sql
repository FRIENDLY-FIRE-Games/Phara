-- PROPOSED LOCAL REVIEW M069; compiled only with phara_voice_m069_review. No normal release registration.
-- REVIEW ONLY. Disposable synthetic schema proposal; no migration number,
-- embedding, provisioning, role grants or startup DDL. Keep auth owner only.
-- An approved row is not a live permit. Prepare, continuous live claim/revoke,
-- actual independently verified receipts and restore invalidation are NOT implemented.
CREATE TABLE phara_draft_voice_canary_owner_actions (
    permit_id uuid PRIMARY KEY,
    challenge_hash bytea UNIQUE NOT NULL CHECK(octet_length(challenge_hash)=32),
    server_scope uuid NOT NULL,
    actor_id bigint NOT NULL REFERENCES phara_accounts(id) ON DELETE CASCADE,
    session_hash bytea NOT NULL CHECK(octet_length(session_hash)=32),
    session_epoch bigint NOT NULL CHECK(session_epoch>0),
    authority_revision bigint NOT NULL CHECK(authority_revision>=0),
    purpose text NOT NULL CHECK(purpose='phara.messenger.voice-canary-approve.v1'),
    intent_hash bytea NOT NULL CHECK(octet_length(intent_hash)=32),
    channel_id uuid NOT NULL,
    account_a bigint NOT NULL CHECK(account_a>0),
    account_b bigint NOT NULL CHECK(account_b>account_a),
    manifest_sha256 text NOT NULL CHECK(manifest_sha256 ~ '^[0-9a-f]{64}$'),
    membership_sha256 text NOT NULL CHECK(membership_sha256 ~ '^[0-9a-f]{64}$'),
    maintenance_sha256 text NOT NULL CHECK(maintenance_sha256 ~ '^[0-9a-f]{64}$'),
    start_unix bigint NOT NULL CHECK(start_unix>0),
    end_unix bigint NOT NULL CHECK(end_unix>start_unix AND end_unix-start_unix<=3600),
    issued_at timestamptz NOT NULL,
    expires_at timestamptz NOT NULL CHECK(expires_at>issued_at AND expires_at<=issued_at+interval '2 minutes'),
    approved_at timestamptz,
    claim_nonce_sha256 text UNIQUE CHECK(claim_nonce_sha256 ~ '^[0-9a-f]{64}$'),
    claimed_at timestamptz,
    claim_lease_until timestamptz,
    observer_sha256 text CHECK(observer_sha256 ~ '^[0-9a-f]{64}$'),
    state text NOT NULL CHECK(state IN ('prepared','approved','claimed','revoked','expired')),
    CHECK((state='prepared' AND approved_at IS NULL) OR (state IN ('approved','claimed') AND approved_at IS NOT NULL) OR state IN ('revoked','expired')),
    CHECK(approved_at IS NULL OR (approved_at>=issued_at AND approved_at<expires_at AND EXTRACT(EPOCH FROM approved_at)<=start_unix)),
    CHECK((claim_nonce_sha256 IS NULL AND claimed_at IS NULL AND claim_lease_until IS NULL AND observer_sha256 IS NULL AND state<>'claimed') OR
      (claim_nonce_sha256 IS NOT NULL AND claimed_at IS NOT NULL AND claim_lease_until IS NOT NULL AND observer_sha256 IS NOT NULL AND approved_at IS NOT NULL AND state IN ('claimed','revoked','expired') AND EXTRACT(EPOCH FROM claimed_at)>=start_unix AND claim_lease_until>claimed_at AND claim_lease_until<=claimed_at+interval '60 seconds' AND EXTRACT(EPOCH FROM claim_lease_until)<=end_unix))
);
CREATE UNIQUE INDEX phara_draft_voice_canary_one_pending_or_approved_scope ON phara_draft_voice_canary_owner_actions(server_scope) WHERE state IN ('prepared','approved','claimed');
CREATE INDEX phara_draft_voice_canary_actor_issued ON phara_draft_voice_canary_owner_actions(actor_id,issued_at DESC);
-- Future continuous claim status/renewal, restore fence and registered schema remain separate.

-- REVIEW ONLY. Separate auth-owned one-use diagnostic challenge. Not an
-- observer authority, not a live claim and not a registered migration/route.
-- No raw device key, public addresses, session, token, or measurement stored.
CREATE TABLE phara_draft_voice_supervised_device_diagnostics (
    permit_id uuid PRIMARY KEY REFERENCES phara_draft_voice_canary_owner_actions(permit_id) ON DELETE CASCADE,
    challenge_sha256 text UNIQUE NOT NULL CHECK(challenge_sha256 ~ '^[0-9a-f]{64}$'),
    instance_nonce_sha256 text NOT NULL CHECK(instance_nonce_sha256 ~ '^[0-9a-f]{64}$'),
    challenge_nonce text UNIQUE NOT NULL CHECK(challenge_nonce ~ '^[0-9a-f]{64}$'),
    device_key_sha256 text NOT NULL CHECK(device_key_sha256 ~ '^[0-9a-f]{64}$'),
    issued_unix bigint NOT NULL CHECK(issued_unix>0),
    expires_unix bigint NOT NULL CHECK(expires_unix>issued_unix AND expires_unix-issued_unix<=60),
    consumed_unix bigint,
    evidence_sha256 text CHECK(evidence_sha256 ~ '^[0-9a-f]{64}$'),
    CHECK((consumed_unix IS NULL AND evidence_sha256 IS NULL) OR
          (consumed_unix IS NOT NULL AND evidence_sha256 IS NOT NULL AND consumed_unix>=issued_unix AND consumed_unix<expires_unix))
);
-- Restore/recovery must invalidate pending rows with their owner permits;
-- no replay or restarting this diagnostic after expiry/consumption.

-- REVIEW ONLY. Auth-owned immutable process binding, no migration number,
-- registration, provisioning or public route. Included in future encrypted
-- owner backup. Terminally revoke parent permit on restore, keep old nonce
-- and audit evidence; no resume or automatic runtime rebind.
CREATE TABLE phara_draft_voice_runtime_bindings (
    permit_id uuid PRIMARY KEY REFERENCES phara_draft_voice_canary_owner_actions(permit_id) ON DELETE CASCADE,
    server_scope uuid NOT NULL,
    intent_sha256 text NOT NULL CHECK(intent_sha256 ~ '^[0-9a-f]{64}$'),
    manifest_sha256 text NOT NULL CHECK(manifest_sha256 ~ '^[0-9a-f]{64}$'),
    instance_nonce_sha256 text UNIQUE NOT NULL CHECK(instance_nonce_sha256 ~ '^[0-9a-f]{64}$'),
    runtime_public_key bytea NOT NULL CHECK(octet_length(runtime_public_key)=32),
    runtime_key_sha256 text NOT NULL CHECK(runtime_key_sha256 ~ '^[0-9a-f]{64}$'),
    authority_ipv4 inet NOT NULL CHECK(family(authority_ipv4)=4 AND masklen(authority_ipv4)=32),
    runtime_ipv4 inet NOT NULL CHECK(family(runtime_ipv4)=4 AND masklen(runtime_ipv4)=32 AND runtime_ipv4<>authority_ipv4),
    authority_cert_sha256 text NOT NULL CHECK(authority_cert_sha256 ~ '^[0-9a-f]{64}$'),
    runtime_cert_sha256 text NOT NULL CHECK(runtime_cert_sha256 ~ '^[0-9a-f]{64}$' AND runtime_cert_sha256<>authority_cert_sha256),
    issued_unix bigint NOT NULL CHECK(issued_unix>0),
    expires_unix bigint NOT NULL CHECK(expires_unix>issued_unix AND expires_unix-issued_unix<=3600)
);
-- Parent permit is authoritative terminal state. No registration from a
-- request-provided runtime public key without dedicated reviewed owner+peer
-- transport approval. No broad grants, passwords/private keys or raw sessions.


INSERT INTO phara_schema_migrations(version) VALUES(69);
