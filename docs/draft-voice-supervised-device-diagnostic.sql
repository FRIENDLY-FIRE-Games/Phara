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
