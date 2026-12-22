ALTER TABLE phara_agent_creation_items DROP CONSTRAINT phara_agent_creation_items_status_check;
ALTER TABLE phara_agent_creation_items ADD CONSTRAINT phara_agent_creation_items_status_check CHECK (status IN
    ('waiting','attention','similar','skip-proposed','skipped','parent-required','created','used','canceled'));
ALTER TABLE phara_agent_creation_items ADD COLUMN parent_task_id bigint CHECK (parent_task_id > 0);

INSERT INTO phara_schema_migrations (version) VALUES (46);
