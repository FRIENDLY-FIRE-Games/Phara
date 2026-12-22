ALTER TABLE phara_tasks
    ADD COLUMN kind text NOT NULL DEFAULT 'task' CHECK (kind IN ('epic', 'task', 'subtask')),
    ADD COLUMN parent_id bigint,
    ADD CHECK (kind <> 'epic' OR parent_id IS NULL),
    ADD CHECK (kind <> 'subtask' OR parent_id IS NOT NULL),
    ADD CHECK (parent_id IS DISTINCT FROM id),
    ADD FOREIGN KEY (space_id, parent_id) REFERENCES phara_tasks(space_id, id);

CREATE INDEX phara_tasks_by_parent ON phara_tasks (space_id, parent_id, number) WHERE parent_id IS NOT NULL;

ALTER TABLE phara_task_versions ADD COLUMN parent_change jsonb;

INSERT INTO phara_schema_migrations (version) VALUES (26);
