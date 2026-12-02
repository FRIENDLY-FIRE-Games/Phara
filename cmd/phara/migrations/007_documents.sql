CREATE TABLE phara_folders (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    space_id bigint NOT NULL REFERENCES phara_spaces(id) ON DELETE CASCADE,
    parent_id bigint,
    name text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 100),
    UNIQUE (space_id, id),
    UNIQUE NULLS NOT DISTINCT (space_id, parent_id, name),
    FOREIGN KEY (space_id, parent_id) REFERENCES phara_folders(space_id, id)
);

CREATE TABLE phara_documents (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    space_id bigint NOT NULL REFERENCES phara_spaces(id) ON DELETE CASCADE,
    folder_id bigint,
    version bigint NOT NULL DEFAULT 0 CHECK (version >= 0),
    FOREIGN KEY (space_id, folder_id) REFERENCES phara_folders(space_id, id)
);

CREATE INDEX phara_documents_by_folder ON phara_documents (space_id, folder_id, id);

CREATE TABLE phara_document_versions (
    document_id bigint NOT NULL REFERENCES phara_documents(id) ON DELETE CASCADE,
    version bigint NOT NULL CHECK (version > 0),
    title text NOT NULL CHECK (char_length(title) BETWEEN 1 AND 100),
    body jsonb NOT NULL,
    author_id bigint NOT NULL REFERENCES phara_accounts(id),
    published_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (document_id, version)
);

CREATE TABLE phara_document_drafts (
    document_id bigint NOT NULL REFERENCES phara_documents(id) ON DELETE CASCADE,
    author_id bigint NOT NULL REFERENCES phara_accounts(id) ON DELETE CASCADE,
    base_version bigint NOT NULL CHECK (base_version >= 0),
    revision bigint NOT NULL CHECK (revision > 0),
    title text NOT NULL CHECK (char_length(title) BETWEEN 1 AND 100),
    body jsonb NOT NULL,
    PRIMARY KEY (document_id, author_id)
);

INSERT INTO phara_schema_migrations (version) VALUES (7);
