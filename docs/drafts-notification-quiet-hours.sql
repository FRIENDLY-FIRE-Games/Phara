-- DRAFT ONLY. Not embedded, numbered or registered as a production migration.
CREATE TABLE phara_draft_notification_quiet_policy (
  singleton boolean PRIMARY KEY DEFAULT true CHECK (singleton),
  version bigint NOT NULL CHECK (version > 0),
  mandatory boolean NOT NULL,
  enabled boolean NOT NULL,
  zone text NOT NULL CHECK (length(zone) BETWEEN 1 AND 64),
  start_minute smallint NOT NULL CHECK (start_minute BETWEEN 0 AND 1439),
  end_minute smallint NOT NULL CHECK (end_minute BETWEEN 0 AND 1439),
  CHECK ((enabled AND start_minute <> end_minute) OR (NOT enabled AND zone = 'UTC' AND start_minute = 0 AND end_minute = 0))
);
INSERT INTO phara_draft_notification_quiet_policy (singleton, version, mandatory, enabled, zone, start_minute, end_minute) VALUES (true, 1, false, false, 'UTC', 0, 0);
CREATE TABLE phara_draft_notification_quiet_preferences (
  account_id bigint PRIMARY KEY REFERENCES phara_accounts(id) ON DELETE CASCADE,
  version bigint NOT NULL CHECK (version > 0),
  overridden boolean NOT NULL,
  enabled boolean NOT NULL,
  zone text NOT NULL CHECK (length(zone) BETWEEN 1 AND 64),
  start_minute smallint NOT NULL CHECK (start_minute BETWEEN 0 AND 1439),
  end_minute smallint NOT NULL CHECK (end_minute BETWEEN 0 AND 1439),
  CHECK ((enabled AND start_minute <> end_minute) OR (NOT enabled AND zone = 'UTC' AND start_minute = 0 AND end_minute = 0)),
  CHECK (overridden OR NOT enabled)
);
