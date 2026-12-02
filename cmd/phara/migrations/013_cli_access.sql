CREATE TABLE phara_cli_codes (
    code_hash bytea PRIMARY KEY,
    account_id bigint NOT NULL REFERENCES phara_accounts(id) ON DELETE CASCADE,
    challenge text NOT NULL,
    redirect_uri text NOT NULL,
    expires_at timestamptz NOT NULL
);

CREATE TABLE phara_service_accounts (
    account_id bigint PRIMARY KEY REFERENCES phara_accounts(id) ON DELETE CASCADE,
    name text NOT NULL UNIQUE CHECK (char_length(name) BETWEEN 1 AND 100)
);

CREATE TABLE phara_cli_connections (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    account_id bigint NOT NULL REFERENCES phara_accounts(id) ON DELETE CASCADE,
    token_hash bytea NOT NULL UNIQUE,
    created_at timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz
);
CREATE INDEX phara_cli_connections_by_account ON phara_cli_connections (account_id);

CREATE TABLE phara_service_space_grants (
    space_id bigint NOT NULL REFERENCES phara_spaces(id) ON DELETE CASCADE,
    account_id bigint NOT NULL REFERENCES phara_service_accounts(account_id) ON DELETE CASCADE,
    role text NOT NULL CHECK (role IN ('reader','editor')),
    PRIMARY KEY (space_id,account_id)
);

CREATE OR REPLACE VIEW phara_space_member_access AS
SELECT m.account_id, g.space_id,
       CASE WHEN bool_or(g.role = 'editor') THEN 'editor' ELSE 'reader' END AS role
FROM phara_team_members m
JOIN phara_space_teams g ON g.team_id = m.team_id
JOIN phara_accounts a ON a.id = m.account_id AND a.activated_at IS NOT NULL
JOIN phara_space_domains d ON d.space_id = g.space_id AND d.domain = split_part(a.email, '@', -1)
GROUP BY m.account_id, g.space_id
UNION ALL
SELECT account_id, space_id, role FROM phara_service_space_grants;

INSERT INTO phara_schema_migrations (version) VALUES (13);
