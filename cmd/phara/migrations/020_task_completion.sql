ALTER TABLE phara_task_statuses ADD COLUMN is_completed boolean NOT NULL DEFAULT false;

-- In version 19 every space used the four standard statuses in their original order.
UPDATE phara_task_statuses SET is_completed = true WHERE position = 4;

INSERT INTO phara_schema_migrations (version) VALUES (20);
