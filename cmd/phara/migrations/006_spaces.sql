CREATE TABLE phara_spaces (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    name text NOT NULL UNIQUE CHECK (char_length(name) BETWEEN 1 AND 100),
    owner_id bigint NOT NULL REFERENCES phara_accounts(id)
);

CREATE INDEX phara_spaces_by_owner ON phara_spaces (owner_id);

CREATE TABLE phara_space_domains (
    space_id bigint NOT NULL REFERENCES phara_spaces(id) ON DELETE CASCADE,
    domain text NOT NULL,
    PRIMARY KEY (space_id, domain)
);

CREATE TABLE phara_space_teams (
    space_id bigint NOT NULL REFERENCES phara_spaces(id) ON DELETE CASCADE,
    team_id bigint NOT NULL REFERENCES phara_teams(id) ON DELETE CASCADE,
    role text NOT NULL CHECK (role IN ('reader', 'editor')),
    PRIMARY KEY (space_id, team_id)
);

CREATE INDEX phara_space_teams_by_team ON phara_space_teams (team_id, space_id);

CREATE VIEW phara_space_member_access AS
SELECT m.account_id, g.space_id,
       CASE WHEN bool_or(g.role = 'editor') THEN 'editor' ELSE 'reader' END AS role
FROM phara_team_members m
JOIN phara_space_teams g ON g.team_id = m.team_id
JOIN phara_accounts a ON a.id = m.account_id AND a.activated_at IS NOT NULL
JOIN phara_space_domains d ON d.space_id = g.space_id AND d.domain = split_part(a.email, '@', -1)
GROUP BY m.account_id, g.space_id;

ALTER TABLE phara_web_sessions ADD COLUMN mfa_verified boolean NOT NULL DEFAULT false;
UPDATE phara_web_sessions s SET mfa_verified = true
FROM phara_accounts a WHERE a.id = s.account_id AND a.is_first_admin;

ALTER TABLE phara_account_recovery_events ADD COLUMN initiated_by bigint REFERENCES phara_accounts(id) ON DELETE SET NULL;
ALTER TABLE phara_account_recovery_events DROP CONSTRAINT phara_account_recovery_events_action_check;
ALTER TABLE phara_account_recovery_events ADD CHECK (action IN ('password_changed', 'totp_requested_console', 'totp_requested_admin', 'totp_changed'));

INSERT INTO phara_schema_migrations (version) VALUES (6);
