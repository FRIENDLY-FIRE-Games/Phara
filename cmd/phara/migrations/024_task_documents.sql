ALTER TABLE phara_tasks ADD UNIQUE (space_id, id);
ALTER TABLE phara_documents ADD UNIQUE (space_id, id);

CREATE TABLE phara_task_documents (
    space_id bigint NOT NULL,
    task_id bigint NOT NULL,
    document_id bigint NOT NULL,
    PRIMARY KEY (task_id, document_id),
    FOREIGN KEY (space_id, task_id) REFERENCES phara_tasks(space_id, id) ON DELETE CASCADE,
    FOREIGN KEY (space_id, document_id) REFERENCES phara_documents(space_id, id) ON DELETE CASCADE
);
CREATE INDEX phara_task_documents_by_document ON phara_task_documents (document_id, task_id);

ALTER TABLE phara_task_versions ADD COLUMN document_change jsonb;

INSERT INTO phara_schema_migrations (version) VALUES (24);
