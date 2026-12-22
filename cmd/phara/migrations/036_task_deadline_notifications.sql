ALTER TABLE phara_task_notifications
    ADD COLUMN deadline_date date,
    DROP CONSTRAINT phara_task_notifications_kind_check,
    ADD CONSTRAINT phara_task_notifications_kind_check
        CHECK (kind IN ('assigned', 'status', 'comment', 'mention', 'deadline-soon', 'deadline-overdue')),
    ADD CONSTRAINT phara_task_notifications_deadline_check
        CHECK ((kind IN ('deadline-soon', 'deadline-overdue')) = (deadline_date IS NOT NULL));

CREATE UNIQUE INDEX phara_task_notification_deadline_event
    ON phara_task_notifications (task_id, deadline_date, kind) WHERE deadline_date IS NOT NULL;

CREATE INDEX phara_task_date_values_by_field_and_date ON phara_task_date_values (field_id, value, task_id);

CREATE OR REPLACE VIEW phara_task_deadlines AS
SELECT t.id AS task_id, v.value AS due_date, t.space_id, t.status_id, t.archived,
       COALESCE(t.assignee_id, t.author_id) AS recipient_id
FROM phara_tasks t
JOIN phara_task_date_fields f ON f.space_id=t.space_id AND f.kind=t.kind AND f.deadline AND NOT f.archived AND NOT f.hidden
JOIN phara_task_date_values v ON v.task_id=t.id AND v.field_id=f.id;

CREATE OR REPLACE VIEW phara_visible_task_notifications AS
SELECT n.id, n.account_id, t.space_id, n.task_id, p.code || '-' || t.number AS number,
       t.title, CASE WHEN m.account_id IS NOT NULL THEN 'mention' ELSE n.kind END AS kind,
       n.created_at, n.read_at, n.comment_id, n.deadline_date
FROM phara_task_notifications n
JOIN phara_tasks t ON t.id = n.task_id
JOIN phara_task_spaces p ON p.space_id = t.space_id
JOIN phara_space_member_access a ON a.space_id = t.space_id AND a.account_id = n.account_id
LEFT JOIN phara_task_comments c ON c.id = n.comment_id
LEFT JOIN phara_task_comment_mentions m ON m.comment_id = n.comment_id AND m.account_id = n.account_id
WHERE c.removed_at IS NULL AND (n.kind <> 'mention' OR m.account_id IS NOT NULL);

CREATE FUNCTION phara_emit_task_deadline_notifications(checked_at timestamptz)
RETURNS void LANGUAGE sql AS $$
    INSERT INTO phara_task_notifications (account_id, task_id, kind, created_at, deadline_date)
    SELECT d.recipient_id, d.task_id, event.kind, checked_at, d.due_date
    FROM phara_spaces s
    CROSS JOIN LATERAL (SELECT checked_at AT TIME ZONE s.time_zone AS local_time) c
    CROSS JOIN LATERAL (VALUES (c.local_time::date + 1, 'deadline-soon'),
                               (c.local_time::date - 1, 'deadline-overdue')) event(due_date, kind)
    JOIN phara_task_deadlines d ON d.space_id = s.id AND d.due_date = event.due_date AND NOT d.archived
    JOIN phara_task_statuses st ON st.space_id = d.space_id AND st.id = d.status_id AND NOT st.is_completed
    JOIN phara_space_member_access a ON a.space_id = d.space_id AND a.account_id = d.recipient_id
    WHERE c.local_time::time >= time '09:00'
      AND NOT EXISTS (SELECT 1 FROM phara_task_notifications n
          WHERE n.task_id = d.task_id AND n.deadline_date = d.due_date AND n.kind = event.kind)
    ORDER BY d.task_id, event.kind
    ON CONFLICT (task_id, deadline_date, kind) WHERE deadline_date IS NOT NULL DO NOTHING;
$$;

INSERT INTO phara_schema_migrations (version) VALUES (36);
