ALTER TABLE phara_agent_pages DROP CONSTRAINT phara_agent_pages_status_check;
ALTER TABLE phara_agent_pages ADD CONSTRAINT phara_agent_pages_status_check CHECK (status IN
    ('waiting', 'queued', 'preparing', 'sent', 'saved', 'unchanged', 'conflict', 'failed', 'interrupted', 'canceled'));

CREATE TABLE phara_agent_prerequisites (
    job_id bigint NOT NULL,
    dependent_key bigint NOT NULL,
    prerequisite_key bigint NOT NULL,
    CHECK (dependent_key <> prerequisite_key),
    PRIMARY KEY (job_id, dependent_key, prerequisite_key),
    FOREIGN KEY (job_id, dependent_key) REFERENCES phara_agent_pages(job_id, target_key) ON DELETE CASCADE,
    FOREIGN KEY (job_id, prerequisite_key) REFERENCES phara_agent_pages(job_id, target_key) ON DELETE CASCADE
);

CREATE INDEX phara_agent_prerequisites_by_required ON phara_agent_prerequisites(job_id, prerequisite_key, dependent_key);

INSERT INTO phara_schema_migrations (version) VALUES (44);
