CREATE TABLE phara_task_comments (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    task_id bigint NOT NULL REFERENCES phara_tasks(id) ON DELETE CASCADE,
    author_id bigint NOT NULL REFERENCES phara_accounts(id),
    request_id text NOT NULL CHECK (char_length(request_id) BETWEEN 1 AND 64),
    body text NOT NULL CHECK (char_length(body) BETWEEN 1 AND 4000),
    version bigint NOT NULL DEFAULT 1 CHECK (version > 0),
    created_at timestamptz NOT NULL,
    edited_at timestamptz,
    removed_kind text CHECK (removed_kind IN ('removed', 'hidden')),
    removed_at timestamptz,
    removed_by bigint REFERENCES phara_accounts(id),
    CHECK ((removed_kind IS NULL) = (removed_at IS NULL) AND (removed_kind IS NULL) = (removed_by IS NULL)),
    UNIQUE (task_id, author_id, request_id)
);

CREATE INDEX phara_task_comments_by_task ON phara_task_comments (task_id, id);

INSERT INTO phara_schema_migrations (version) VALUES (30);
