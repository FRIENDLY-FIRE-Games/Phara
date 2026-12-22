CREATE TABLE phara_task_comment_mentions (
    comment_id bigint NOT NULL REFERENCES phara_task_comments(id) ON DELETE CASCADE,
    account_id bigint NOT NULL REFERENCES phara_accounts(id) ON DELETE CASCADE,
    PRIMARY KEY (comment_id, account_id)
);

ALTER TABLE phara_task_notifications
    DROP CONSTRAINT phara_task_notifications_kind_check,
    DROP CONSTRAINT phara_task_notifications_check,
    ADD CONSTRAINT phara_task_notifications_kind_check CHECK (kind IN ('assigned', 'status', 'comment', 'mention')),
    ADD CONSTRAINT phara_task_notifications_comment_check CHECK ((kind IN ('comment', 'mention')) = (comment_id IS NOT NULL));

CREATE UNIQUE INDEX phara_task_notifications_comment_recipient
    ON phara_task_notifications (comment_id, account_id) WHERE comment_id IS NOT NULL;
DROP INDEX phara_task_notifications_by_comment;

CREATE OR REPLACE VIEW phara_visible_task_notifications AS
SELECT n.id, n.account_id, t.space_id, n.task_id, p.code || '-' || t.number AS number,
       t.title, CASE WHEN m.account_id IS NOT NULL THEN 'mention' ELSE n.kind END AS kind,
       n.created_at, n.read_at, n.comment_id
FROM phara_task_notifications n
JOIN phara_tasks t ON t.id = n.task_id
JOIN phara_task_spaces p ON p.space_id = t.space_id
JOIN phara_space_member_access a ON a.space_id = t.space_id AND a.account_id = n.account_id
LEFT JOIN phara_task_comments c ON c.id = n.comment_id
LEFT JOIN phara_task_comment_mentions m ON m.comment_id = n.comment_id AND m.account_id = n.account_id
WHERE c.removed_at IS NULL AND (n.kind <> 'mention' OR m.account_id IS NOT NULL);

INSERT INTO phara_schema_migrations (version) VALUES (33);
