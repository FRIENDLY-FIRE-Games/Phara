CREATE TABLE IF NOT EXISTS phara_schema_migrations (
    version integer PRIMARY KEY CHECK (version > 0),
    applied_at timestamptz NOT NULL DEFAULT now()
);

INSERT INTO phara_schema_migrations (version)
VALUES (1)
ON CONFLICT (version) DO NOTHING;
