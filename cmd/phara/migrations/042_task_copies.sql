CREATE TABLE phara_task_copies (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    source_task_id bigint REFERENCES phara_tasks(id) ON DELETE SET NULL,
    source_version bigint NOT NULL CHECK (source_version > 0),
    target_task_id bigint UNIQUE REFERENCES phara_tasks(id) ON DELETE SET NULL,
    actor_id bigint NOT NULL REFERENCES phara_accounts(id),
    request_key text NOT NULL,
    request_hash bytea NOT NULL,
    UNIQUE (source_task_id, source_version),
    UNIQUE (source_task_id, actor_id, request_key)
);

INSERT INTO phara_schema_migrations (version) VALUES (42);
