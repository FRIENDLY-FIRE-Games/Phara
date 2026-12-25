-- Existing plain text and mention indexes remain the searchable, backwards-compatible projection.
ALTER TABLE phara_tasks ADD COLUMN description_body jsonb;
ALTER TABLE phara_task_comments ADD COLUMN body_rich jsonb;
ALTER TABLE phara_tasks ADD CHECK (description_body IS NULL OR jsonb_typeof(description_body)='object');
ALTER TABLE phara_task_comments ADD CHECK (body_rich IS NULL OR jsonb_typeof(body_rich)='object');
INSERT INTO phara_schema_migrations(version) VALUES(63);