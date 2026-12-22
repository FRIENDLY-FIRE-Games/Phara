ALTER TABLE phara_agent_jobs ADD COLUMN attachment_input_ids bigint[] NOT NULL DEFAULT '{}';

INSERT INTO phara_schema_migrations (version) VALUES (48);
