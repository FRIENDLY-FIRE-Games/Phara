# Live Workspace published manual reader document cache

Only the ordinary manual published document detail for a current `reader`
space member is eligible. `canEdit=false`, positive current version/generation,
non-null publication, no personal draft/retained draft/collaborative revision,
exact `/api/spaces/<id>/documents/<id>` (no query) are required. The existing
`libraryRoute` current authenticated account, current `libraryRole`, live
`documentState` exact document/space/visibility query and **existing audit
write** still finish successfully before any validator is considered. The
ordinary transaction is unchanged, including audit deduplication semantics.
No alternate endpoint, version reconstruction, draft or editor authority.

Opt-in exact `X-Phara-Document-Page-Cache: 1`; separate
`ETag: "phara-document-page-v1-<sha256 hex>"`, `Cache-Control: no-store`.
Same authorized response bytes bind account/space/role/path and exact current
published version/generation/body, including folder metadata. Only exact
matching fresh server result returns 304/no body. New version, body,
visibility, role, account or path uses normal full authorized response or
denial. Editor, collaborative mode, draft, retained generations, HEAD,
noncanonical query and oversized response are never eligible.

The existing bounded task/folder memory lifecycle is reused with a separate
reader-document store (eight entries/2 MiB logical cap). Exact typed manual
reader DTO shape and matching document id must pass before storing. Current
verified reader role, account/server/origin/session and mounted navigation
request are needed, and only a fresh exact 304 releases a clone. Existing
Library request guards, mention/detail fetches, draft/dirty checks and editor
lifecycle remain authoritative. Explicit read-only open and existing manual
reader mounted revalidation use this cache; existing mounted editor behavior
is unchanged, and a changed version is returned by the live request and
applied on explicit reopen through the existing document selection flow.
Known successful document/folder/tree mutations clear that space's cached
published entries; external publication or removal is reflected by a new
live result. Account/scope change, membership/role loss, pagehide and pending
request supersession clear/fence snapshots. No cache reads before live auth,
no persistence, no collaborative/current editor content, no private drafts,
no offline grant, and no document media or attachment-byte cache.

Focused local Go and web model tests verify strict eligible DTO, updated
version and separate tag families. Existing browser acceptance now includes
the actual published manual reader (seeded document 4) and matching live
304 with the same mounted node; editor/collaborative document 5 unchanged.
Actual PostgreSQL document-read audit, draft/publication/version/revoke
acceptance is a separate narrow test-only fixture if approved. No real user
or production data was tested by these source changes.
