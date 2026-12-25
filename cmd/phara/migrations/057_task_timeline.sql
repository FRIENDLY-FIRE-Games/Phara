ALTER TABLE phara_tasks
    ADD COLUMN timeline_start date CHECK (timeline_start BETWEEN DATE '0001-01-01' AND DATE '9999-12-31'),
    ADD COLUMN timeline_end date CHECK (timeline_end BETWEEN DATE '0001-01-01' AND DATE '9999-12-31'),
    ADD CHECK (timeline_start IS NULL OR timeline_end IS NULL OR timeline_start<=timeline_end);
ALTER TABLE phara_task_versions ADD COLUMN timeline_change jsonb;

-- Keep existing visible deadline fields authoritative.
CREATE OR REPLACE VIEW phara_task_deadlines AS
SELECT t.id AS task_id, CASE WHEN f.id IS NULL THEN t.timeline_end ELSE v.value END AS due_date,
       t.space_id,t.status_id,t.archived,COALESCE(t.assignee_id,t.author_id) AS recipient_id
FROM phara_tasks t
LEFT JOIN phara_task_fields f ON f.space_id=t.space_id AND f.kind=t.kind AND f.value_type='date'
    AND f.deadline AND NOT f.archived AND NOT f.hidden
LEFT JOIN phara_task_date_values v ON v.task_id=t.id AND v.field_id=f.id
WHERE (f.id IS NULL AND t.timeline_end IS NOT NULL) OR v.value IS NOT NULL;

INSERT INTO phara_schema_migrations (version) VALUES (57);
