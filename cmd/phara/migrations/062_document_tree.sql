-- Keep the existing primary keys and folder relations; document parents are
-- additive. A node has at most one parent, and every parent belongs to its space.
ALTER TABLE phara_folders DROP CONSTRAINT phara_folders_space_id_parent_id_name_key,
    ADD COLUMN parent_document_id bigint,
    ADD CHECK (parent_id IS NULL OR parent_document_id IS NULL),
    ADD FOREIGN KEY (space_id,parent_document_id) REFERENCES phara_documents(space_id,id);
ALTER TABLE phara_documents ADD COLUMN parent_document_id bigint,
    ADD CHECK (folder_id IS NULL OR parent_document_id IS NULL),
    ADD CHECK (parent_document_id IS NULL OR parent_document_id<>id),
    ADD FOREIGN KEY (space_id,parent_document_id) REFERENCES phara_documents(space_id,id);
CREATE INDEX phara_folders_by_parent ON phara_folders(space_id,parent_id,id);
CREATE INDEX phara_folders_by_document ON phara_folders(space_id,parent_document_id,id) WHERE parent_document_id IS NOT NULL;
CREATE INDEX phara_documents_by_document ON phara_documents(space_id,parent_document_id,id) WHERE parent_document_id IS NOT NULL;
INSERT INTO phara_schema_migrations(version) VALUES(62);
