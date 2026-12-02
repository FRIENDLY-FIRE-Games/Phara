ALTER TABLE phara_document_versions ADD COLUMN restored_from bigint;

ALTER TABLE phara_document_versions ADD CHECK (restored_from > 0 AND restored_from < version);
ALTER TABLE phara_document_versions ADD FOREIGN KEY (document_id, restored_from)
    REFERENCES phara_document_versions (document_id, version);

INSERT INTO phara_schema_migrations (version) VALUES (9);
