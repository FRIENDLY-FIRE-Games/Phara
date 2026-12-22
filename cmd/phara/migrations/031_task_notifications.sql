CREATE TABLE phara_task_notifications (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    account_id bigint NOT NULL REFERENCES phara_accounts(id) ON DELETE CASCADE,
    task_id bigint NOT NULL REFERENCES phara_tasks(id) ON DELETE CASCADE,
    kind text NOT NULL CHECK (kind IN ('assigned', 'status', 'comment')),
    comment_id bigint REFERENCES phara_task_comments(id) ON DELETE CASCADE,
    created_at timestamptz NOT NULL,
    read_at timestamptz,
    CHECK ((kind = 'comment') = (comment_id IS NOT NULL))
);

CREATE INDEX phara_task_notifications_by_account ON phara_task_notifications (account_id, id DESC);
CREATE INDEX phara_task_notifications_unread ON phara_task_notifications (account_id) WHERE read_at IS NULL;
CREATE INDEX phara_task_notifications_by_task ON phara_task_notifications (task_id);
CREATE INDEX phara_task_notifications_by_comment ON phara_task_notifications (comment_id) WHERE comment_id IS NOT NULL;

CREATE VIEW phara_visible_task_notifications AS
SELECT n.id, n.account_id, t.space_id, n.task_id, p.code || '-' || t.number AS number,
       t.title, n.kind, n.created_at, n.read_at
FROM phara_task_notifications n
JOIN phara_tasks t ON t.id = n.task_id
JOIN phara_task_spaces p ON p.space_id = t.space_id
JOIN phara_space_member_access a ON a.space_id = t.space_id AND a.account_id = n.account_id
LEFT JOIN phara_task_comments c ON c.id = n.comment_id
WHERE c.removed_at IS NULL;

CREATE FUNCTION phara_notify_task_followers(task phara_tasks, event_kind text, comment bigint, happened_at timestamptz)
RETURNS void LANGUAGE sql AS $$
    INSERT INTO phara_task_notifications (account_id, task_id, kind, comment_id, created_at)
    SELECT recipient.account_id, task.id, event_kind, comment, happened_at
    FROM (
        SELECT task.author_id AS account_id
        UNION SELECT task.assignee_id
        UNION SELECT w.account_id FROM phara_task_watchers w WHERE w.task_id = task.id
    ) recipient
    JOIN phara_space_member_access a ON a.space_id = task.space_id AND a.account_id = recipient.account_id;
$$;

CREATE FUNCTION phara_notify_task_change() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.assignee_id IS DISTINCT FROM OLD.assignee_id AND NEW.assignee_id IS NOT NULL THEN
        INSERT INTO phara_task_notifications (account_id, task_id, kind, created_at)
        SELECT account_id, NEW.id, 'assigned', now() FROM phara_space_member_access
        WHERE account_id = NEW.assignee_id AND space_id = NEW.space_id;
    END IF;
    IF NEW.status_id <> OLD.status_id THEN
        PERFORM phara_notify_task_followers(NEW, 'status', NULL, now());
    END IF;
    RETURN NULL;
END;
$$;

CREATE TRIGGER phara_task_change_notifications AFTER UPDATE OF assignee_id, status_id ON phara_tasks
FOR EACH ROW EXECUTE FUNCTION phara_notify_task_change();

CREATE FUNCTION phara_notify_task_comment() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    PERFORM phara_notify_task_followers(t, 'comment', NEW.id, NEW.created_at)
    FROM phara_tasks t WHERE t.id = NEW.task_id;
    RETURN NULL;
END;
$$;

CREATE TRIGGER phara_task_comment_notifications AFTER INSERT ON phara_task_comments
FOR EACH ROW EXECUTE FUNCTION phara_notify_task_comment();

INSERT INTO phara_schema_migrations (version) VALUES (31);
