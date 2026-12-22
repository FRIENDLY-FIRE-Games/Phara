CREATE TABLE phara_task_attachment_files (
    id text PRIMARY KEY CHECK (id ~ '^[A-Za-z0-9_-]{43}$'),
    name text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 255),
    size bigint NOT NULL CHECK (size >= 0),
    preview boolean NOT NULL
);

ALTER TABLE phara_task_comments ADD UNIQUE (task_id, id);

CREATE TABLE phara_task_attachments (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    task_id bigint NOT NULL REFERENCES phara_tasks(id) ON DELETE CASCADE,
    comment_id bigint,
    file_id text NOT NULL REFERENCES phara_task_attachment_files(id),
    FOREIGN KEY (task_id, comment_id) REFERENCES phara_task_comments(task_id, id) ON DELETE CASCADE
);

CREATE INDEX phara_task_attachments_by_task ON phara_task_attachments(task_id, comment_id, id);
CREATE INDEX phara_task_attachments_by_file ON phara_task_attachments(file_id);
ALTER TABLE phara_task_versions ADD COLUMN attachment_change jsonb;

CREATE VIEW phara_attachment_inventory AS
    SELECT id, size FROM phara_document_images
    UNION ALL
    SELECT id, size FROM phara_task_attachment_files f
    WHERE EXISTS (SELECT 1 FROM phara_task_attachments a WHERE a.file_id=f.id);

INSERT INTO phara_schema_migrations (version) VALUES (41);
