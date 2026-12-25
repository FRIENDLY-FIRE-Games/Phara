ALTER TABLE phara_login_challenges
    ADD COLUMN remember_me boolean NOT NULL DEFAULT false;

CREATE TABLE phara_auth_settings (
    singleton boolean PRIMARY KEY DEFAULT true CHECK (singleton),
    remember_days integer NOT NULL DEFAULT 30 CHECK (remember_days BETWEEN 1 AND 365)
);
INSERT INTO phara_auth_settings (singleton) VALUES (true);
INSERT INTO phara_schema_migrations (version) VALUES (53);
