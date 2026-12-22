ALTER TABLE phara_agent_pages DROP CONSTRAINT phara_agent_pages_check;
-- Zero is reserved for the job's creation step. Document identifiers are positive.
ALTER TABLE phara_agent_pages ADD CHECK (num_nonnulls(document_id, task_id) = 1
    AND COALESCE(document_id, task_id) >= 0 AND (task_id IS NULL OR task_id > 0));

ALTER TABLE phara_agent_jobs ADD COLUMN creation_source_id bigint;
ALTER TABLE phara_agent_jobs ADD COLUMN creation_source_version bigint;

CREATE TABLE phara_agent_creation_items (
    job_id bigint NOT NULL REFERENCES phara_agent_jobs(id) ON DELETE CASCADE,
    item_id text NOT NULL,
    proposal jsonb NOT NULL,
    status text NOT NULL DEFAULT 'waiting' CHECK (status IN
        ('waiting','attention','similar','created','used','canceled')),
    task_id bigint,
    candidate_id bigint,
    problem jsonb,
    allow_duplicate boolean NOT NULL DEFAULT false,
    PRIMARY KEY (job_id,item_id)
);

INSERT INTO phara_schema_migrations (version) VALUES (45);
