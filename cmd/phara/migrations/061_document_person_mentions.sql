CREATE TABLE phara_document_person_scope (
    singleton boolean PRIMARY KEY DEFAULT true CHECK (singleton),
    scope uuid NOT NULL DEFAULT gen_random_uuid()
);
INSERT INTO phara_document_person_scope DEFAULT VALUES;

CREATE TABLE phara_document_person_mentions (
    document_id bigint NOT NULL,
    version bigint NOT NULL,
    position integer NOT NULL CHECK (position >= 0),
    account_id bigint NOT NULL CHECK (account_id > 0),
    handle_snapshot text NOT NULL CHECK (handle_snapshot ~ '^[a-z0-9][a-z0-9._-]{0,31}$'),
    PRIMARY KEY (document_id, version, position),
    FOREIGN KEY (document_id, version) REFERENCES phara_document_versions(document_id, version) ON DELETE CASCADE
);
CREATE INDEX phara_document_person_mentions_by_account ON phara_document_person_mentions(account_id, document_id, version);

CREATE TABLE phara_document_person_notifications (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    document_id bigint NOT NULL REFERENCES phara_documents(id) ON DELETE CASCADE,
    account_id bigint NOT NULL REFERENCES phara_accounts(id) ON DELETE CASCADE,
    publication_version bigint NOT NULL,
    position integer NOT NULL CHECK (position >= 0),
    created_at timestamptz NOT NULL DEFAULT now(),
    read_at timestamptz,
    UNIQUE(document_id, account_id),
    FOREIGN KEY (document_id, publication_version) REFERENCES phara_document_versions(document_id, version) ON DELETE CASCADE
);
CREATE INDEX phara_document_person_notifications_inbox ON phara_document_person_notifications(account_id, created_at DESC, id DESC);
CREATE VIEW phara_visible_document_person_notifications AS
SELECT n.*, d.space_id, v.title
FROM phara_document_person_notifications n
JOIN phara_documents d ON d.id=n.document_id
JOIN phara_document_versions v ON v.document_id=d.id AND v.version=d.version
JOIN phara_space_member_access a ON a.space_id=d.space_id AND a.account_id=n.account_id
WHERE EXISTS (SELECT 1 FROM phara_document_person_mentions m WHERE m.document_id=d.id AND m.version=d.version AND m.account_id=n.account_id);

CREATE OR REPLACE FUNCTION phara_search_text(node jsonb) RETURNS text
    LANGUAGE sql IMMUTABLE STRICT PARALLEL SAFE AS $$
    SELECT CASE node->>'type'
        WHEN 'text' THEN node->>'text'
        WHEN 'hardBreak' THEN E'\n'
        WHEN 'userMention' THEN '@' || (node->'attrs'->>'handleSnapshot')
        ELSE COALESCE((SELECT string_agg(phara_search_text(child),
            CASE WHEN node->>'type' IN ('paragraph', 'heading', 'codeBlock') THEN '' ELSE E'\n' END ORDER BY position)
            FROM jsonb_array_elements(COALESCE(node->'content','[]')) WITH ORDINALITY AS n(child, position)), '')
    END
$$;
INSERT INTO phara_schema_migrations(version) VALUES (61);
