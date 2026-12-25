CREATE TABLE phara_task_board_fields (
    space_id bigint PRIMARY KEY REFERENCES phara_spaces(id) ON DELETE CASCADE,
    fields text[] NOT NULL CHECK (cardinality(fields) <= 128),
    version bigint NOT NULL CHECK (version > 0)
);

INSERT INTO phara_schema_migrations (version) VALUES (58);