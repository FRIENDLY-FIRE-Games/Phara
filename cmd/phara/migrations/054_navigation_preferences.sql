CREATE TABLE phara_navigation_preferences (
    account_id bigint PRIMARY KEY REFERENCES phara_accounts(id) ON DELETE CASCADE,
    visible_tabs text[] NOT NULL DEFAULT ARRAY['overview','documents','tasks']::text[],
    recent_spaces bigint[] NOT NULL DEFAULT '{}'::bigint[],
    CHECK (cardinality(visible_tabs) <= 6),
    CHECK (cardinality(recent_spaces) <= 5)
);
INSERT INTO phara_schema_migrations (version) VALUES (54);
