# Live Workspace folder listing conditional cache

The existing authorized `/api/spaces/<id>/library` route now optionally
returns a strong representation validator for the exact root or
`?folder=<positive-id>` selector only. Current `requireAccount`, current
member role, exact folder lookup and child/list visibility are checked in a
single read-only repeatable-read transaction before minting the validator.
The ordinary folder response semantics, including visibility of published
documents and an editor's own drafts only, are unchanged. No document body,
draft/editor, media or collaboration content is cached by this change.

Protocol: `X-Phara-Folder-Page-Cache: 1` opt-in exactly once; ETag
`"phara-folder-page-v1-<sha256 hex>"`, full current account/space/role/path/
exact raw query and authorized JSON bytes; `Cache-Control: no-store`.
Same exact live representation alone returns 304 and no body. A changed
folder, member role, visible document, scope or selector returns a full
response, with no tag for a noncanonical selector or denied request. Task
validator protocol and digest bytes are unchanged, namespace separate.

The existing bounded task snapshot lifecycle is reused with a separate
folder-only store (maximum eight entries and 2 MiB logical size per store).
The exact existing `validFolderContents` must validate the DTO before any
snapshot is stored. Only a fresh matched 304 under the current mounted
account/server/origin/session/request may release a clone. Existing folder
navigation/request identity and mounted keyed DOM/focus/scroll reconciliation
still apply. Successful known library mutations invalidate that space's
folder snapshots; external changes are detected by the new authorized tag.
Scope/logout/revocation/member omission and same-query late responses clear
or fence both stores. No disk/browser/service-worker/persistence/offline
authority or private pre-auth rendering. It reduces repeat list payloads;
current authorization and serialization still happen on each request.

Local Go helper and TypeScript/web tests verify the two independent protocol
namespaces, current exact route/DTO, stale result fencing and unchanged
mounted reconciliation. Existing actual browser acceptance is extended to
require matching live folder 304/no-store, then real moved-child full 200 and
stale/revoked clearing. No extra hosted job or real user content is involved.
