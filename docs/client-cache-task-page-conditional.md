# Live Workspace task-page conditional cache

The existing task list endpoint now supports an opt-in exact representation
validator after its normal current authenticated account, role, space,
query/filter, board and field authorization transaction. No authorization
shortcut or new offline grant is added. Existing requests are unchanged.
The task UI retains up to eight previously fetched task page DTO snapshots
in current tab memory (2 MiB logical cap); repeated normal task-list GETs
with the same bound session/account/server/origin/query use a validator.
Only a fresh exact 304 releases that snapshot, not an earlier space or
session proof. Changed representation returns the ordinary full 200.

This reduces repeat payload transfer on visited task pages, not server
query latency; the existing mounted workspace can still remain usable
while a background live revalidation is pending. No cached detached
content is rendered before the exact task-list server response. Full
JSON is still queried/serialized on the server for current authorization
and exactness; the client clones its snapshot so edits/pagination cannot
mutate the previously verified bytes. No persistent data or new UI
state authority is introduced; task details, documents, messages, native
storage and offline restoration remain separate work.

Protocol: exact GET `/api/spaces/<positive-id>/tasks?<raw query>` with
`X-Phara-Task-Page-Cache: 1`; role reader/editor, JSON <=1 MiB, strong
`ETag: "phara-task-page-v1-<sha256 hex>"`, `Cache-Control: no-store`.
The digest binds namespace, decimal account/space, exact current role,
escaped path, raw query and authorized JSON bytes, separated by NUL for
metadata. Body is those exact JSON bytes plus LF. A matching single
`If-None-Match` only after that same live query returns 304 with no body;
weak/wildcard/multiple validators are not matches. This validator is not
permission, identity proof, session grant, or an offline authorization.
The actual renderer additionally requires exact currently verified
session epoch, origin, account, server scope and mounted space request;
late same-query or changed scope results cannot republish. Logout, pagehide,
space revocation and missing current membership clear corresponding memory.
No Store API, native key, disk, service-worker or browser cache changes.

Focused local helper and Go checks are separate from the existing protected
browser/PG acceptance, which now includes the real authorized endpoint 304
and an old validator with a different or denied account. No real user data
or actual server was used. The existing browser fixture is extended to
exercise the actual task refresh and matching validator (no new full CI job).
