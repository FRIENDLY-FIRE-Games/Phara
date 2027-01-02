# Bounded Visual Board native cache (review)

The existing read-only Board runtime exposes one additional opted-in fixed route
`GET /api/spaces/{space}/board/cache-snapshot`, with `X-Phara-Board-Page-Cache: 1`.
No migration, live editing/admission, collaboration lease, history, comments,
undo/operation receipts, source references or media bytes are added. It is
registered only with the existing verified Board read runtime. A complete small
scene is eligible: a structural page of at most 200 objects and one page each
of labels and lines (32 each), no continuation, 384 KiB aggregate upper bound.
Every read uses the current authenticated repository/session/space policy;
all pages must match one board ID/generation/revision and the final current
structural/ACL projection must exactly equal the first. Otherwise no validator
or scene is issued (409 ordinary paged fallback); revoke remains 401/404.
The conditional tag covers the authorized account, selected space, fixed path,
effective current edit/read projection and all exact response bytes including
board generation/revision and access. It is not an entitlement or edit lease.
A matching 304 occurs only after fresh full authorized reads.

Windows (DPAPI wrapper) and Android (nonexportable AndroidKeyStore) reuse the
existing host-only library representation record and global bounded eight-slot
quota, with separate `phara-board-page-v1` tag/AAD purpose and fixed route.
Only authenticated current selected Workspace native guest/profile/server/account
and space can request a zero-argument `readBoard`; no arbitrary URL, board ID,
board revision, cursor, caller role or body. Android exact nativeInstance;
Windows exact assigned guest/mainframe/partition and if a nativeInstance is
present it must match the assigned tab. Stable one-slot-per-space namespace
replaces the full current generation/revision on a changed 200; no historical
board generations are retained in a space slot. Both providers independently
validate exact DTO, IDs/graph, geometry, bounded presentation, no partial
scene or hidden extra fields and recompute the tag. Current live session and
cookie checks pre/post; denied/large/malformed responses discard the slot.
Existing account/server/profile invalidation and encryption quota remain.
No private browser persistence, offline authorization, or pre-auth paint.

Actual read-only Board view requests this fixed native lane once. Existing
StructuralBoardClient and PresentationProjection still validate complete current
scene before mounting. Live collaboration path never reads it; ordinary
browser/unsupported/package mode0/large boards retain existing paged path.
This first slice does not claim delta transfer for changed small scenes or
persistence of arbitrarily many pages; unchanged complete scene gets exact 304.

Local evidence: focused current handler conditional, ACL denial, account,
changed and mixed revision, large fallback; actual native broker encrypted
file reopening/correlated scope tests with synthetic crypto provider; Android
selection/DTO compile against installed SDK33 and renderer closed-lane test.
Future signed ordinary package fixtures add Board read+restart/denial DPAPI
and real AndroidKeyStore complete record/restart/purge to the existing
combined suites, not a second installer. They are not yet executed.
Before release, run one protected combined exact product check and real
isolated authenticated 74/13 Board fixture (actual seeded small board, current
same bound actor 200/304, changed label/geometry/generation and revoke, oversized
paged fallback), then exact installed Windows/Android current-source backend
compatibility. Verify real renderer small-scene reopen, current access, no
private display after revoke, no effect on live editing. Never treat a cached
scene as an offline grant. No server, schema, package or feature activation
performed by this source review.
