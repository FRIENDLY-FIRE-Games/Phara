ALTER TABLE phara_documents ADD COLUMN mode text NOT NULL DEFAULT 'manual'
    CHECK (mode IN ('manual', 'collaborative'));

CREATE TABLE phara_collaborative_documents (
    document_id bigint PRIMARY KEY REFERENCES phara_documents(id) ON DELETE CASCADE,
    revision bigint NOT NULL DEFAULT 1 CHECK (revision > 0),
    checkpoint bytea NOT NULL CHECK (octet_length(checkpoint) BETWEEN 1 AND 2097152),
    saved_window timestamptz
);

INSERT INTO phara_schema_migrations (version) VALUES (10);
