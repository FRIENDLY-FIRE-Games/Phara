ALTER TABLE phara_agent_jobs ADD COLUMN attachment_source_ids bigint[] NOT NULL DEFAULT '{}';

INSERT INTO phara_schema_migrations (version) VALUES (47);
