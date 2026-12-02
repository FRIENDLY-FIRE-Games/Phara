ALTER TABLE phara_accounts ALTER COLUMN totp_secret DROP NOT NULL;
ALTER TABLE phara_accounts ADD COLUMN registration_domain text;
ALTER TABLE phara_accounts ADD COLUMN activation_issued_at timestamptz;

CREATE TABLE phara_registration_domains (
    domain text PRIMARY KEY
);

CREATE TABLE phara_registration_mail_rate (
    singleton boolean PRIMARY KEY CHECK (singleton),
    window_start timestamptz NOT NULL,
    issued integer NOT NULL
);

INSERT INTO phara_schema_migrations (version) VALUES (3);
