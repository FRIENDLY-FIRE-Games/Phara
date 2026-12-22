ALTER TABLE phara_tasks ADD COLUMN description text COLLATE pg_catalog.pg_c_utf8 NOT NULL DEFAULT ''
    CHECK (char_length(description) <= 10000);

ALTER TABLE phara_task_versions ADD COLUMN description_change jsonb;

CREATE INDEX phara_tasks_title_trgm ON phara_tasks USING gin (title COLLATE pg_catalog.pg_c_utf8 gin_trgm_ops);
CREATE INDEX phara_tasks_description_trgm ON phara_tasks USING gin (description gin_trgm_ops);

INSERT INTO phara_schema_migrations (version) VALUES (37);
