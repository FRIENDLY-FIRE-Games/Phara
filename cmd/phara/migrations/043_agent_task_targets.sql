ALTER TABLE phara_agent_pages DROP CONSTRAINT phara_agent_pages_pkey;
ALTER TABLE phara_agent_pages ALTER COLUMN document_id DROP NOT NULL;
ALTER TABLE phara_agent_pages ADD COLUMN task_id bigint;
-- Document and task identifiers can coincide, so task targets use the negative key.
ALTER TABLE phara_agent_pages ADD COLUMN target_key bigint GENERATED ALWAYS AS (COALESCE(document_id, -task_id)) STORED;
ALTER TABLE phara_agent_pages ADD CHECK (num_nonnulls(document_id, task_id) = 1 AND COALESCE(document_id, task_id) > 0);
ALTER TABLE phara_agent_pages ADD PRIMARY KEY (job_id, target_key);
DROP INDEX phara_agent_pages_ready;
CREATE INDEX phara_agent_pages_ready ON phara_agent_pages(available_at, job_id, target_key) WHERE status = 'queued';

ALTER TABLE phara_task_versions ADD COLUMN agent_job_id bigint;
INSERT INTO phara_schema_migrations (version) VALUES (43);
