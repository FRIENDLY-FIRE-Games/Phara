CREATE TABLE phara_accounts (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    email text NOT NULL UNIQUE,
    is_first_admin boolean NOT NULL DEFAULT false,
    password_hash bytea,
    totp_secret bytea NOT NULL,
    last_totp_step bigint NOT NULL DEFAULT -1,
    activation_hash bytea UNIQUE,
    activation_expires_at timestamptz,
    activated_at timestamptz,
    failed_attempts integer NOT NULL DEFAULT 0,
    attempts_reset_at timestamptz
);

CREATE UNIQUE INDEX phara_one_first_admin ON phara_accounts (is_first_admin) WHERE is_first_admin;

CREATE TABLE phara_login_challenges (
    token_hash bytea PRIMARY KEY,
    account_id bigint NOT NULL REFERENCES phara_accounts(id) ON DELETE CASCADE,
    expires_at timestamptz NOT NULL
);

CREATE TABLE phara_web_sessions (
    token_hash bytea PRIMARY KEY,
    account_id bigint NOT NULL REFERENCES phara_accounts(id) ON DELETE CASCADE,
    expires_at timestamptz NOT NULL
);

INSERT INTO phara_schema_migrations (version) VALUES (2);
