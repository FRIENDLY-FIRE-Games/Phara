ALTER TABLE phara_task_versions ADD COLUMN status text;

-- Until this migration, cards always retained their initial status.
UPDATE phara_task_versions v
SET status = s.name
FROM phara_tasks t
JOIN phara_task_statuses s ON s.space_id = t.space_id AND s.id = t.status_id
WHERE v.task_id = t.id;

ALTER TABLE phara_task_versions ALTER COLUMN status SET NOT NULL;

INSERT INTO phara_schema_migrations (version) VALUES (18);
