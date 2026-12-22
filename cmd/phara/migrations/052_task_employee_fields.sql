ALTER TABLE phara_task_fields DROP CONSTRAINT phara_task_fields_value_type_check,
    DROP CONSTRAINT phara_task_fields_multiple_check;
ALTER TABLE phara_task_fields ADD CHECK (value_type IN ('date', 'text', 'number', 'checkbox', 'list', 'employee')),
    ADD CHECK (NOT multiple OR value_type IN ('list', 'employee')),
    ADD COLUMN watch boolean NOT NULL DEFAULT false CHECK (NOT watch OR value_type = 'employee');

CREATE TABLE phara_task_employee_values (
    task_id bigint NOT NULL REFERENCES phara_tasks(id) ON DELETE CASCADE,
    field_id bigint NOT NULL REFERENCES phara_task_fields(id) ON DELETE CASCADE,
    account_id bigint NOT NULL REFERENCES phara_accounts(id) ON DELETE CASCADE,
    PRIMARY KEY (task_id, field_id, account_id)
);
CREATE INDEX phara_task_employee_values_by_account ON phara_task_employee_values (account_id, task_id);

ALTER TABLE phara_task_versions ADD COLUMN employee_changes jsonb;

CREATE VIEW phara_task_field_watchers AS
    SELECT DISTINCT v.task_id, v.account_id
    FROM phara_task_employee_values v
    JOIN phara_task_fields f ON f.id=v.field_id
    WHERE f.watch AND NOT f.archived;

CREATE OR REPLACE FUNCTION phara_notify_task_followers(task phara_tasks, event_kind text, comment bigint, happened_at timestamptz)
RETURNS void LANGUAGE sql AS $$
    INSERT INTO phara_task_notifications (account_id, task_id, kind, comment_id, created_at)
    SELECT recipient.account_id, task.id, event_kind, comment, happened_at
    FROM (
        SELECT task.author_id AS account_id
        UNION SELECT task.assignee_id
        UNION SELECT account_id FROM phara_task_watchers WHERE task_id = task.id
        UNION SELECT account_id FROM phara_task_field_watchers WHERE task_id = task.id
    ) recipient
    JOIN phara_space_member_access a ON a.space_id = task.space_id AND a.account_id = recipient.account_id
    WHERE NOT EXISTS (
        SELECT 1 FROM phara_task_notification_mutes m
        WHERE m.task_id = task.id AND m.account_id = recipient.account_id AND event_kind IN ('comment', 'status')
    );
$$;

INSERT INTO phara_schema_migrations (version) VALUES (52);
