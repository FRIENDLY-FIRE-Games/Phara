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
