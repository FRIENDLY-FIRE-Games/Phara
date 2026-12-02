ALTER TABLE phara_documents ADD COLUMN generation bigint NOT NULL DEFAULT 1 CHECK (generation > 0);

CREATE TABLE phara_collaboration_sessions (
    document_id bigint NOT NULL REFERENCES phara_documents(id) ON DELETE CASCADE,
    account_id bigint NOT NULL REFERENCES phara_accounts(id) ON DELETE CASCADE,
    client_id uuid NOT NULL,
    seen_at timestamptz NOT NULL,
    PRIMARY KEY (document_id, account_id, client_id)
);

CREATE TABLE phara_retained_document_drafts (
    document_id bigint NOT NULL REFERENCES phara_documents(id) ON DELETE CASCADE,
    author_id bigint NOT NULL REFERENCES phara_accounts(id) ON DELETE CASCADE,
    generation bigint NOT NULL,
    title text NOT NULL,
    body jsonb NOT NULL,
    retained_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (document_id, author_id, generation)
);

INSERT INTO phara_schema_migrations (version) VALUES (11);
