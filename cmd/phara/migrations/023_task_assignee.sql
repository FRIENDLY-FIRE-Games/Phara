ALTER TABLE phara_tasks ADD COLUMN assignee_id bigint REFERENCES phara_accounts(id);
CREATE INDEX phara_tasks_by_assignee ON phara_tasks (space_id, assignee_id) WHERE assignee_id IS NOT NULL;

ALTER TABLE phara_task_versions ADD COLUMN assignee_email text;

INSERT INTO phara_schema_migrations (version) VALUES (23);
