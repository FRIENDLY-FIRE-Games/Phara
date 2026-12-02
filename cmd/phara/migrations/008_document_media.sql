CREATE TABLE phara_document_mentions (
    source_id bigint NOT NULL,
    source_version bigint NOT NULL,
    position integer NOT NULL CHECK (position >= 0),
    target_id bigint NOT NULL REFERENCES phara_documents(id) ON DELETE CASCADE,
    quote text NOT NULL,
    PRIMARY KEY (source_id, source_version, position),
    FOREIGN KEY (source_id, source_version) REFERENCES phara_document_versions(document_id, version) ON DELETE CASCADE
);

CREATE INDEX phara_document_mentions_by_target ON phara_document_mentions (target_id, source_id, source_version);

CREATE TABLE phara_document_images (
    id text PRIMARY KEY,
    document_id bigint NOT NULL REFERENCES phara_documents(id) ON DELETE CASCADE,
    uploader_id bigint NOT NULL REFERENCES phara_accounts(id),
    content_type text NOT NULL CHECK (content_type IN ('image/png', 'image/jpeg')),
    size bigint NOT NULL CHECK (size > 0),
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (document_id, id)
);

CREATE TABLE phara_document_version_images (
    document_id bigint NOT NULL,
    version bigint NOT NULL,
    image_id text NOT NULL,
    PRIMARY KEY (document_id, version, image_id),
    FOREIGN KEY (document_id, version) REFERENCES phara_document_versions(document_id, version) ON DELETE CASCADE,
    FOREIGN KEY (document_id, image_id) REFERENCES phara_document_images(document_id, id)
);

CREATE INDEX phara_document_version_images_by_image ON phara_document_version_images (document_id, image_id);

INSERT INTO phara_schema_migrations (version) VALUES (8);
