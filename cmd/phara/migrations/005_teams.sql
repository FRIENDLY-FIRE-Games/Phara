CREATE TABLE phara_teams (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    name text NOT NULL UNIQUE CHECK (char_length(name) BETWEEN 1 AND 100)
);

CREATE TABLE phara_team_members (
    team_id bigint NOT NULL REFERENCES phara_teams(id) ON DELETE CASCADE,
    account_id bigint NOT NULL REFERENCES phara_accounts(id) ON DELETE CASCADE,
    is_leader boolean NOT NULL DEFAULT false,
    PRIMARY KEY (team_id, account_id)
);

CREATE INDEX phara_team_members_by_account ON phara_team_members (account_id, team_id);

INSERT INTO phara_schema_migrations (version) VALUES (5);
