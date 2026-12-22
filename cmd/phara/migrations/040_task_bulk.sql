CREATE TABLE phara_task_bulk_runs (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    space_id bigint NOT NULL REFERENCES phara_spaces(id) ON DELETE CASCADE,
    account_id bigint NOT NULL REFERENCES phara_accounts(id) ON DELETE CASCADE,
    action jsonb NOT NULL,
    revision uuid NOT NULL DEFAULT gen_random_uuid(),
    confirmed boolean NOT NULL DEFAULT false,
    running boolean NOT NULL DEFAULT false,
    UNIQUE (space_id, account_id, confirmed)
);

CREATE TABLE phara_task_bulk_items (
    run_id bigint NOT NULL REFERENCES phara_task_bulk_runs(id) ON DELETE CASCADE,
    task_id bigint NOT NULL REFERENCES phara_tasks(id) ON DELETE CASCADE,
    expected_version bigint NOT NULL,
    preview_error text,
    outcome text,
    PRIMARY KEY (run_id, task_id)
);

CREATE INDEX phara_task_bulk_pending ON phara_task_bulk_items (run_id, task_id) WHERE outcome IS NULL;
CREATE INDEX phara_task_bulk_item_task ON phara_task_bulk_items (task_id);

INSERT INTO phara_schema_migrations (version) VALUES (40);
