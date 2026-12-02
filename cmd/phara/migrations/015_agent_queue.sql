CREATE TABLE phara_agent_jobs (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    actor_id bigint NOT NULL REFERENCES phara_accounts(id),
    provider text NOT NULL,
    instruction text NOT NULL,
    source_ids bigint[] NOT NULL,
    request_key text,
    fingerprint bytea NOT NULL,
    created_at timestamptz NOT NULL,
    canceled_at timestamptz,
    completed_at timestamptz,
    UNIQUE (actor_id, request_key)
);

CREATE INDEX phara_agent_jobs_completed ON phara_agent_jobs(completed_at) WHERE completed_at IS NOT NULL;

CREATE TABLE phara_agent_pages (
    job_id bigint NOT NULL REFERENCES phara_agent_jobs(id) ON DELETE CASCADE,
    document_id bigint NOT NULL,
    space_id bigint NOT NULL,
    status text NOT NULL DEFAULT 'queued' CHECK (status IN
        ('queued', 'preparing', 'sent', 'saved', 'unchanged', 'conflict', 'failed', 'interrupted', 'canceled')),
    attempt integer NOT NULL DEFAULT 1 CHECK (attempt > 0),
    automatic_retry boolean NOT NULL DEFAULT false,
    available_at timestamptz NOT NULL,
    version bigint,
    reason text,
    skipped jsonb NOT NULL DEFAULT '[]',
    PRIMARY KEY (job_id, document_id)
);

CREATE INDEX phara_agent_pages_ready ON phara_agent_pages(available_at, job_id, document_id) WHERE status = 'queued';
CREATE INDEX phara_agent_pages_by_space ON phara_agent_pages(space_id, job_id);

ALTER TABLE phara_document_versions ADD COLUMN agent_job_id bigint;
ALTER TABLE phara_cli_codes ADD COLUMN mfa_verified boolean NOT NULL DEFAULT false;
ALTER TABLE phara_cli_connections ADD COLUMN mfa_verified boolean NOT NULL DEFAULT false;
ALTER TABLE phara_audit_events DROP CONSTRAINT phara_audit_events_origin_check;
ALTER TABLE phara_audit_events ADD CONSTRAINT phara_audit_events_origin_check
    CHECK (origin IN ('web', 'cli', 'console', 'agent'));

INSERT INTO phara_schema_migrations (version) VALUES (15);
