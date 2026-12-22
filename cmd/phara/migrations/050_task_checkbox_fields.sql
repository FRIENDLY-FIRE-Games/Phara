ALTER TABLE phara_task_fields DROP CONSTRAINT phara_task_fields_value_type_check;
ALTER TABLE phara_task_fields ADD CHECK (value_type IN ('date', 'text', 'number', 'checkbox'));

CREATE TABLE phara_task_checkbox_values (
    task_id bigint NOT NULL REFERENCES phara_tasks(id) ON DELETE CASCADE,
    field_id bigint NOT NULL REFERENCES phara_task_fields(id) ON DELETE CASCADE,
    value boolean NOT NULL,
    PRIMARY KEY (task_id, field_id)
);

ALTER TABLE phara_task_versions ADD COLUMN checkbox_changes jsonb;

INSERT INTO phara_schema_migrations (version) VALUES (50);
