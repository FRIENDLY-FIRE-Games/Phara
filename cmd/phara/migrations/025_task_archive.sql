ALTER TABLE phara_tasks ADD COLUMN archived boolean NOT NULL DEFAULT false;
CREATE INDEX phara_tasks_by_archive ON phara_tasks (space_id, archived, number);

ALTER TABLE phara_task_versions ADD COLUMN archive_change boolean;

INSERT INTO phara_schema_migrations (version) VALUES (25);
