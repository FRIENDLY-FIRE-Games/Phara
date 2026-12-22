CREATE TABLE phara_task_date_fields (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    space_id bigint NOT NULL REFERENCES phara_spaces(id) ON DELETE CASCADE,
    kind text NOT NULL CHECK (kind IN ('epic', 'task', 'subtask')),
    name text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 100),
    position integer NOT NULL CHECK (position > 0),
    required boolean NOT NULL,
    hidden boolean NOT NULL,
    archived boolean NOT NULL,
    deadline boolean NOT NULL,
    version bigint NOT NULL DEFAULT 1,
    CHECK (NOT (required AND hidden))
);

CREATE INDEX phara_task_date_fields_by_space ON phara_task_date_fields (space_id, kind, position, id);
CREATE UNIQUE INDEX phara_task_date_field_deadline ON phara_task_date_fields (space_id, kind) WHERE deadline;

CREATE TABLE phara_task_date_values (
    task_id bigint NOT NULL REFERENCES phara_tasks(id) ON DELETE CASCADE,
    field_id bigint NOT NULL REFERENCES phara_task_date_fields(id) ON DELETE CASCADE,
    value date NOT NULL CHECK (value BETWEEN DATE '0001-01-01' AND DATE '9999-12-31'),
    PRIMARY KEY (task_id, field_id)
);

CREATE VIEW phara_task_deadlines AS
SELECT t.id AS task_id, v.value AS due_date
FROM phara_tasks t
JOIN phara_task_date_fields f ON f.space_id=t.space_id AND f.kind=t.kind AND f.deadline AND NOT f.archived AND NOT f.hidden
JOIN phara_task_date_values v ON v.task_id=t.id AND v.field_id=f.id;

ALTER TABLE phara_task_versions ADD COLUMN date_changes jsonb;

INSERT INTO phara_schema_migrations (version) VALUES (35);
