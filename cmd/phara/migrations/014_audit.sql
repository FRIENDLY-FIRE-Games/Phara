CREATE TABLE phara_audit_events (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    occurred_at timestamptz NOT NULL,
    actor_id bigint,
    space_id bigint,
    action text NOT NULL,
    origin text NOT NULL CHECK (origin IN ('web', 'cli', 'console')),
    outcome text NOT NULL DEFAULT 'success' CHECK (outcome IN ('success', 'denied')),
    object_kind text,
    object_id bigint,
    related_id bigint,
    role text CHECK (role IN ('reader', 'editor', 'leader', 'member')),
    window_start timestamptz
);

CREATE INDEX phara_audit_events_by_time ON phara_audit_events (occurred_at);
CREATE INDEX phara_audit_events_by_space ON phara_audit_events (space_id, id DESC) WHERE space_id IS NOT NULL;
CREATE UNIQUE INDEX phara_audit_events_autosave ON phara_audit_events
    (actor_id, space_id, object_id, window_start) WHERE window_start IS NOT NULL;

INSERT INTO phara_audit_events (occurred_at, actor_id, action, origin, object_kind, object_id)
SELECT occurred_at, CASE WHEN action = 'totp_requested_console' THEN NULL ELSE COALESCE(initiated_by, account_id) END,
    action, CASE WHEN action = 'totp_requested_console' THEN 'console' ELSE 'web' END, 'account', account_id
FROM phara_account_recovery_events
WHERE occurred_at > now() - interval '90 days'
ORDER BY occurred_at, id;

INSERT INTO phara_schema_migrations (version) VALUES (14);
