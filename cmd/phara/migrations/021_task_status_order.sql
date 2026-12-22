ALTER TABLE phara_task_statuses DROP CONSTRAINT phara_task_statuses_space_id_position_key;
ALTER TABLE phara_task_statuses ADD CONSTRAINT phara_task_statuses_space_id_position_key
    UNIQUE (space_id, position) DEFERRABLE INITIALLY IMMEDIATE;

ALTER TABLE phara_task_versions ADD COLUMN status_id bigint;

-- Status names were fixed before this migration, so old snapshots can be matched by name.
UPDATE phara_task_versions v
SET status_id = s.id
FROM phara_tasks t
JOIN phara_task_statuses s ON s.space_id = t.space_id
WHERE v.task_id = t.id AND v.status = s.name;

ALTER TABLE phara_task_versions ALTER COLUMN status_id SET NOT NULL;

INSERT INTO phara_schema_migrations (version) VALUES (21);
