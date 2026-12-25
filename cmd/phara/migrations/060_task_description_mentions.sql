CREATE TABLE phara_task_description_mentions (
    task_id bigint NOT NULL,
    version bigint NOT NULL,
    start_pos integer NOT NULL CHECK (start_pos >= 0),
    end_pos integer NOT NULL CHECK (end_pos > start_pos AND end_pos <= 10000),
    account_id bigint NOT NULL REFERENCES phara_accounts(id),
    handle_snapshot text NOT NULL CHECK (handle_snapshot ~ '^[a-z0-9][a-z0-9._-]{0,31}$'),
    active boolean NOT NULL DEFAULT true,
    PRIMARY KEY (task_id, version, start_pos),
    FOREIGN KEY (task_id, version) REFERENCES phara_task_versions(task_id,version) ON DELETE CASCADE
);
CREATE UNIQUE INDEX phara_task_description_mentions_active_position ON phara_task_description_mentions(task_id,start_pos) WHERE active;
CREATE INDEX phara_task_description_mentions_active_recipient ON phara_task_description_mentions(account_id,task_id) WHERE active;

ALTER TABLE phara_task_notifications
    ADD COLUMN description_version bigint,
    ADD FOREIGN KEY (task_id,description_version) REFERENCES phara_task_versions(task_id,version) ON DELETE CASCADE,
    DROP CONSTRAINT phara_task_notifications_kind_check,
    ADD CONSTRAINT phara_task_notifications_kind_check CHECK (kind IN ('assigned','status','comment','mention','deadline-soon','deadline-overdue','description-mention')),
    ADD CONSTRAINT phara_task_notifications_description_check CHECK ((kind='description-mention') = (description_version IS NOT NULL));
CREATE UNIQUE INDEX phara_task_description_notification_recipient ON phara_task_notifications(task_id,account_id) WHERE kind='description-mention';
CREATE OR REPLACE VIEW phara_visible_task_notifications AS
SELECT n.id,n.account_id,t.space_id,n.task_id,p.code || '-' || t.number AS number,
       t.title,CASE WHEN m.account_id IS NOT NULL THEN 'mention' ELSE n.kind END AS kind,
       n.created_at,n.read_at,n.comment_id,n.deadline_date,n.description_version
FROM phara_task_notifications n
JOIN phara_tasks t ON t.id=n.task_id
JOIN phara_task_spaces p ON p.space_id=t.space_id
JOIN phara_space_member_access a ON a.space_id=t.space_id AND a.account_id=n.account_id
LEFT JOIN phara_task_comments c ON c.id=n.comment_id
LEFT JOIN phara_task_comment_mentions m ON m.comment_id=n.comment_id AND m.account_id=n.account_id
WHERE c.removed_at IS NULL AND (n.kind<>'mention' OR m.account_id IS NOT NULL)
    AND (n.kind<>'description-mention' OR (NOT t.archived AND EXISTS (
        SELECT 1 FROM phara_task_description_mentions dm WHERE dm.task_id=t.id AND dm.account_id=n.account_id AND dm.active
    )));
INSERT INTO phara_schema_migrations(version) VALUES(60);
