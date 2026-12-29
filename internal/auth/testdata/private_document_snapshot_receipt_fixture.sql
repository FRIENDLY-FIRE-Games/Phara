-- Test-only, distinct from the workspace UI receipt. Never register as migration.
-- One latest receipt per account. No document title/body, token, raw session UUID,
-- guest digest, URL, attachment or mention contents are stored.
CREATE TABLE public.phara_private_document_snapshot_receipt_fixture (
    account_id bigint PRIMARY KEY REFERENCES public.phara_accounts(id) ON DELETE CASCADE,
    server_scope uuid NOT NULL,
    profile_id uuid NOT NULL,
    tab_id uuid NOT NULL,
    session_binding uuid NOT NULL,
    session_epoch bigint NOT NULL CHECK (session_epoch BETWEEN 1 AND 9007199254740991),
    session_expires_at timestamptz NOT NULL,
    authority_lineage uuid NOT NULL,
    authority_epoch bigint NOT NULL CHECK (authority_epoch BETWEEN 1 AND 9007199254740991),
    space_id bigint NOT NULL REFERENCES public.phara_spaces(id) ON DELETE CASCADE,
    document_id bigint NOT NULL REFERENCES public.phara_documents(id) ON DELETE CASCADE,
    document_version bigint NOT NULL CHECK (document_version BETWEEN 1 AND 9007199254740991),
    payload_digest bytea NOT NULL CHECK (octet_length(payload_digest)=32),
    enrolled_at timestamptz NOT NULL,
    expires_at timestamptz NOT NULL CHECK (expires_at>enrolled_at AND expires_at<=session_expires_at AND expires_at<=enrolled_at+interval '24 hours'),
    CHECK (account_id BETWEEN 1 AND 9007199254740991 AND space_id BETWEEN 1 AND 9007199254740991 AND document_id BETWEEN 1 AND 9007199254740991)
);
REVOKE ALL ON public.phara_private_document_snapshot_receipt_fixture FROM PUBLIC;
