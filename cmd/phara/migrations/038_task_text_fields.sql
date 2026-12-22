ALTER TABLE phara_task_date_fields RENAME TO phara_task_fields;
ALTER TABLE phara_task_fields
    ADD COLUMN value_type text NOT NULL DEFAULT 'date' CHECK (value_type IN ('date', 'text')),
    ADD CHECK (NOT deadline OR value_type = 'date');

CREATE TABLE phara_task_text_values (
    task_id bigint NOT NULL REFERENCES phara_tasks(id) ON DELETE CASCADE,
    field_id bigint NOT NULL REFERENCES phara_task_fields(id) ON DELETE CASCADE,
    value text COLLATE pg_catalog.pg_c_utf8 NOT NULL CHECK (char_length(value) BETWEEN 1 AND 10000),
    PRIMARY KEY (task_id, field_id)
);

CREATE INDEX phara_task_text_values_trgm ON phara_task_text_values USING gin (value gin_trgm_ops);

CREATE VIEW phara_searchable_task_text_fields AS
SELECT t.id AS task_id, f.id AS field_id, f.name, f.position, v.value
FROM phara_task_text_values v
JOIN phara_tasks t ON t.id=v.task_id
JOIN phara_task_fields f ON f.id=v.field_id AND f.space_id=t.space_id AND f.kind=t.kind
WHERE f.value_type='text' AND NOT (f.hidden OR f.archived);

ALTER TABLE phara_task_versions ADD COLUMN text_changes jsonb;

INSERT INTO phara_schema_migrations (version) VALUES (38);
