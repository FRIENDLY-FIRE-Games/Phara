CREATE TABLE phara_cli_task_create_requests (
    account_id bigint NOT NULL REFERENCES phara_accounts(id) ON DELETE CASCADE,
    space_id bigint NOT NULL REFERENCES phara_spaces(id) ON DELETE CASCADE,
    request_key text NOT NULL,
    request_hash bytea NOT NULL,
    task_id bigint REFERENCES phara_tasks(id) ON DELETE CASCADE,
    PRIMARY KEY (account_id, space_id, request_key)
);

CREATE INDEX phara_cli_task_create_requests_by_task ON phara_cli_task_create_requests (task_id);

INSERT INTO phara_schema_migrations (version) VALUES (39);
