ALTER TABLE phara_task_statuses
    ADD COLUMN archived_at timestamptz,
    ALTER COLUMN position DROP NOT NULL,
    ADD CHECK ((position IS NULL) = (archived_at IS NOT NULL)),
    ADD CHECK (archived_at IS NULL OR (NOT is_start AND NOT is_completed));

CREATE INDEX phara_tasks_by_status ON phara_tasks (space_id, status_id);

INSERT INTO phara_schema_migrations (version) VALUES (22);
