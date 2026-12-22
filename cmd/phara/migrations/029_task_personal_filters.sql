ALTER TABLE phara_tasks ADD COLUMN author_id bigint REFERENCES phara_accounts(id);

UPDATE phara_tasks t
SET author_id=v.author_id
FROM phara_task_versions v
WHERE v.task_id=t.id AND v.version=1;

ALTER TABLE phara_tasks ALTER COLUMN author_id SET NOT NULL;
CREATE INDEX phara_tasks_by_author ON phara_tasks (space_id, author_id, archived, number);

CREATE TABLE phara_task_watchers (
    task_id bigint NOT NULL REFERENCES phara_tasks(id) ON DELETE CASCADE,
    account_id bigint NOT NULL REFERENCES phara_accounts(id) ON DELETE CASCADE,
    PRIMARY KEY (task_id, account_id)
);

CREATE INDEX phara_task_watchers_by_account ON phara_task_watchers (account_id, task_id);

INSERT INTO phara_schema_migrations (version) VALUES (29);
