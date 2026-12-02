CREATE EXTENSION IF NOT EXISTS pg_trgm;

CREATE TABLE phara_document_search (
    document_id bigint PRIMARY KEY REFERENCES phara_documents(id) ON DELETE CASCADE,
    title text COLLATE pg_catalog.pg_c_utf8 NOT NULL,
    body text COLLATE pg_catalog.pg_c_utf8 NOT NULL
);

CREATE FUNCTION phara_search_text(node jsonb) RETURNS text
    LANGUAGE sql IMMUTABLE STRICT PARALLEL SAFE
AS $$
    SELECT CASE node->>'type'
        WHEN 'text' THEN node->>'text'
        WHEN 'hardBreak' THEN E'\n'
        ELSE COALESCE((
            SELECT string_agg(phara_search_text(child),
                CASE WHEN node->>'type' IN ('paragraph', 'heading', 'codeBlock') THEN '' ELSE E'\n' END
                ORDER BY position)
            FROM jsonb_array_elements(COALESCE(node->'content', '[]')) WITH ORDINALITY AS n(child, position)
        ), '')
    END
$$;

INSERT INTO phara_document_search (document_id, title, body)
    SELECT d.id, v.title, phara_search_text(v.body)
    FROM phara_documents d JOIN phara_document_versions v ON v.document_id=d.id AND v.version=d.version;

CREATE INDEX phara_document_search_title_trgm ON phara_document_search USING gin (title gin_trgm_ops);
CREATE INDEX phara_document_search_body_trgm ON phara_document_search USING gin (body gin_trgm_ops);

CREATE FUNCTION phara_refresh_document_search(doc_id bigint, doc_version bigint) RETURNS void
    LANGUAGE sql
AS $$
    INSERT INTO phara_document_search (document_id, title, body)
        SELECT document_id, title, phara_search_text(body) FROM phara_document_versions
        WHERE document_id=doc_id AND version=doc_version
    ON CONFLICT (document_id) DO UPDATE SET title=excluded.title, body=excluded.body
    WHERE (phara_document_search.title, phara_document_search.body) IS DISTINCT FROM (excluded.title, excluded.body)
$$;

CREATE FUNCTION phara_index_document_publication() RETURNS trigger
    LANGUAGE plpgsql
AS $$
BEGIN
    PERFORM phara_refresh_document_search(NEW.id, NEW.version);
    RETURN NEW;
END
$$;

CREATE TRIGGER phara_index_document_publication AFTER UPDATE OF version ON phara_documents
    FOR EACH ROW WHEN (OLD.version IS DISTINCT FROM NEW.version)
    EXECUTE FUNCTION phara_index_document_publication();

CREATE FUNCTION phara_index_current_version() RETURNS trigger
    LANGUAGE plpgsql
AS $$
BEGIN
    IF EXISTS (SELECT 1 FROM phara_documents WHERE id=NEW.document_id AND version=NEW.version) THEN
        PERFORM phara_refresh_document_search(NEW.document_id, NEW.version);
    END IF;
    RETURN NEW;
END
$$;

CREATE TRIGGER phara_index_current_version AFTER INSERT OR UPDATE OF title, body ON phara_document_versions
    FOR EACH ROW EXECUTE FUNCTION phara_index_current_version();

INSERT INTO phara_schema_migrations (version) VALUES (12);
