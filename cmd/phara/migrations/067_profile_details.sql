-- Optional work profile; no backfill or reuse of login email.
CREATE TABLE phara_account_profile_details (
    account_id bigint PRIMARY KEY REFERENCES phara_account_profiles(account_id) ON DELETE CASCADE,
    version bigint NOT NULL CHECK (version BETWEEN 1 AND 9007199254740991),
    title text NOT NULL CHECK (char_length(title)<=100),
    team text NOT NULL CHECK (char_length(team)<=100),
    bio text NOT NULL CHECK (char_length(bio)<=500),
    timezone text NOT NULL CHECK (char_length(timezone)<=128),
    status text NOT NULL CHECK (char_length(status)<=100),
    availability text NOT NULL CHECK (availability IN ('','available','away','busy','offline')),
    work_email text NOT NULL CHECK (octet_length(work_email)<=254),
    work_phone text NOT NULL CHECK (char_length(work_phone)<=48),
    work_messenger text NOT NULL CHECK (char_length(work_messenger)<=120),
    work_email_visible boolean NOT NULL DEFAULT false CHECK (NOT work_email_visible OR work_email<>''),
    work_phone_visible boolean NOT NULL DEFAULT false CHECK (NOT work_phone_visible OR work_phone<>''),
    work_messenger_visible boolean NOT NULL DEFAULT false CHECK (NOT work_messenger_visible OR work_messenger<>''),
    updated_at timestamptz NOT NULL DEFAULT now()
);

INSERT INTO phara_schema_migrations(version) VALUES(67);
