# Workspace explicit description/document mention alert source review

Base exact 18985c7a. No ordinary startup broker/route/browser mount; no
schema, deployment or pins changes.

Existing task comment mention INSERT/ID-rotating UPDATE remains unchanged.
The source collector now distinguishes explicit task description mentions
and document person mentions. Existing INSERT .. ON CONFLICT DO NOTHING
statements are executed unchanged in ordinary nil collector mode. With an
explicit review broker, only actual RETURNING final row ID/account/DB-stored
created_at gives source. No row => no event. Both description and document
notification uniqueness deliberately retains first row for the lifetime of
task/document+account: remove/re-add can make old inbox row visible again
but no new optional alert. Never re-key it or replay historical unread.
Comment re-add retains its existing actual ID rotation behavior.

Explicit successful top-level transaction hooks (no nested preview capture):
- Web task create/edit/copy and CLI task create/edit, including exact
  idempotent retry: only newly inserted row can be offered.
- Web manual document publish, collaborative update/new publication or
  coalesced checkpoint, manual-to-collaborative transition publication.
- CLI actual shared markdown publication and explicit publish. Draft
  creation/save, history restoration and duplicate publication never
  fabricate source; only actual committed INSERT can be offered.
- Agent auto work and task bulk/savepoints not opted in: must separately
  verify their outer commit/preview/error/rollback boundaries. Existing
  normal notification rows and ACL/read behavior remain untouched.

Generic broker and socket dispatch still reserve one signed permit from
actual visible unread event and exact current DND/quiet policy. At final
write after reservation, private source kind selects matching exact current
source locks: space/team ACL, task shared lock and current active
description mention with original notification description_version; or
document shared lock and current published version mention with original
notification publication_version. Both recheck exact currently visible
unread row/recipient/timestamp and actual source metadata; document remains
independent of task feature gate. Existing earlier comment lock order
unchanged. No optional alert when source hidden/removed/revoked/read/archived
or stale/tampered. Ordinary inbox is unaffected; broker loses optional
events on contention/offline/unsupported kind or elapsed freshness.

SQL-trigger sources intentionally **not** broadened here:
- M031 phara_notify_task_change: assignment INSERT, status -> followers.
- M031 phara_notify_task_comment: ordinary follower comment source.
- M052 current phara_notify_task_followers (replaces M032), includes
  watcher/employee field/ACL/mute logic, returns void.
- M036 phara_emit_task_deadline_notifications called by actual
  internal/auth/task_deadline_notifications.go startup + minute worker;
  current SQL returns no actual row IDs to Go.
These database trigger/function writers cannot expose exact post-commit
INSERT identities to the current Go producer without a separately reviewed
transaction-safe SQL change or explicit returned mutation contract. Do not
infer by xmin/transaction timestamps, select recent inbox history, count
diff, regenerate deadlines, or duplicate follower logic. Any future DDL
requires new exact schema approval, not modification of existing 73/13.
Actual comment explicit mention coverage may re-key existing follower row;
that is its existing actual SQL semantics, not an ordinary follower hook.

Hosted focused tests prepared (no local Go installed):
- go test ./internal/auth -run '^TestWorkspaceAlertExplicitSourceKindsReview$' -count=1
- On separate exact73 empty synthetic owner fixture with local Unix socket,
  ordinary phara role, marker DB comment
  phara-workspace-alert-explicit-sources-synthetic-fixture:
  PHARA_WORKSPACE_ALERT_EXPLICIT_SOURCES_PG_FIXTURE=1 go test ./internal/auth -run '^TestWorkspaceAlertExplicitMentionSourcesActualPostgresReview$' -count=1
  Real registered ordinary HTTP task create/edit, manual draft/save/publish,
  actual producer rollback, source broker commit-only, unchanged/re-add no
  replay, actual current ACL/unread/mention visibility, task-disable independent
  documents and strict source-kind/timestamp. Synthetic broker slot only,
  no permit, actual receiver/transport or receipt claim. Re-run existing
  comment source and broker/socket regressions too, and full authenticated
  paired browser tests for new surfaces separately before any activation.
