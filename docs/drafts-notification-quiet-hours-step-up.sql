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
