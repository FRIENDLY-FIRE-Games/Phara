ALTER TABLE phara_registration_mail_rate RENAME TO phara_public_mail_rate;

CREATE TABLE phara_account_recovery (
    account_id bigint NOT NULL REFERENCES phara_accounts(id) ON DELETE CASCADE,
    kind text NOT NULL CHECK (kind IN ('password', 'totp')),
    token_hash bytea NOT NULL UNIQUE,
    issued_at timestamptz NOT NULL,
    expires_at timestamptz NOT NULL,
    pending_totp_secret bytea,
    failed_attempts integer NOT NULL DEFAULT 0,
    PRIMARY KEY (account_id, kind),
    CHECK ((kind = 'totp') = (pending_totp_secret IS NOT NULL))
);

CREATE TABLE phara_account_recovery_events (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    account_id bigint NOT NULL REFERENCES phara_accounts(id) ON DELETE CASCADE,
    action text NOT NULL CHECK (action IN ('password_changed', 'totp_requested_console', 'totp_changed')),
    occurred_at timestamptz NOT NULL
);

INSERT INTO phara_schema_migrations (version) VALUES (4);
