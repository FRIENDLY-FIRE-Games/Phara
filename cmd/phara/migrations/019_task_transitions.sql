ALTER TABLE phara_task_spaces
    ADD COLUMN restrict_transitions boolean NOT NULL DEFAULT false,
    ADD COLUMN transitions_version bigint NOT NULL DEFAULT 1 CHECK (transitions_version > 0);

CREATE TABLE phara_task_transitions (
    space_id bigint NOT NULL,
    from_status_id bigint NOT NULL,
    to_status_id bigint NOT NULL,
    PRIMARY KEY (space_id, from_status_id, to_status_id),
    CONSTRAINT phara_task_transition_from_fk FOREIGN KEY (space_id, from_status_id)
        REFERENCES phara_task_statuses(space_id, id) ON DELETE CASCADE,
    CONSTRAINT phara_task_transition_to_fk FOREIGN KEY (space_id, to_status_id)
        REFERENCES phara_task_statuses(space_id, id) ON DELETE CASCADE,
    CHECK (from_status_id <> to_status_id)
);

INSERT INTO phara_schema_migrations (version) VALUES (19);
