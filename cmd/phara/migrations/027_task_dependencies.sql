CREATE TABLE phara_task_dependencies (
    space_id bigint NOT NULL,
    blocker_id bigint NOT NULL,
    blocked_id bigint NOT NULL,
    PRIMARY KEY (space_id, blocker_id, blocked_id),
    FOREIGN KEY (space_id, blocker_id) REFERENCES phara_tasks(space_id, id) ON DELETE CASCADE,
    FOREIGN KEY (space_id, blocked_id) REFERENCES phara_tasks(space_id, id) ON DELETE CASCADE,
    CHECK (blocker_id <> blocked_id)
);

CREATE INDEX phara_task_dependencies_by_blocked ON phara_task_dependencies (space_id, blocked_id, blocker_id);

ALTER TABLE phara_task_versions ADD COLUMN dependency_change jsonb;

INSERT INTO phara_schema_migrations (version) VALUES (27);
