CREATE TABLE phara_task_notification_mutes (
    task_id bigint NOT NULL REFERENCES phara_tasks(id) ON DELETE CASCADE,
    account_id bigint NOT NULL REFERENCES phara_accounts(id) ON DELETE CASCADE,
    PRIMARY KEY (task_id, account_id)
);

CREATE OR REPLACE FUNCTION phara_notify_task_followers(task phara_tasks, event_kind text, comment bigint, happened_at timestamptz)
RETURNS void LANGUAGE sql AS $$
    INSERT INTO phara_task_notifications (account_id, task_id, kind, comment_id, created_at)
    SELECT recipient.account_id, task.id, event_kind, comment, happened_at
    FROM (
        SELECT task.author_id AS account_id
        UNION SELECT task.assignee_id
        UNION SELECT w.account_id FROM phara_task_watchers w WHERE w.task_id = task.id
    ) recipient
    JOIN phara_space_member_access a ON a.space_id = task.space_id AND a.account_id = recipient.account_id
    WHERE NOT EXISTS (
        SELECT 1 FROM phara_task_notification_mutes m
        WHERE m.task_id = task.id AND m.account_id = recipient.account_id AND event_kind IN ('comment', 'status')
    );
$$;

INSERT INTO phara_schema_migrations (version) VALUES (32);
