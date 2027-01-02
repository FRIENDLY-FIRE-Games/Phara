# Android personal Workspace pages (grouped source review)

Three distinct fixed native listeners only: navigation, first inbox and
unread-only first inbox. A random response correlation ID is the sole
renderer input. Arbitrary paths, query selection, summary, paging and
mutations are never admitted. The exact selected bundled Workspace main
frame, profile CookieManager, canonical host-only Strict Secure HttpOnly
cookie, document generation and current account are bound independently
of renderer hints. The host checks a fresh /api/auth/session before and
after each live read including current admin/tasks-enabled identity flags;
the server's current authorization and exact strong personal page ETag
are required. The exact tag recomputed from account, route, query and raw
JSON bytes must match. Only a fresh authorized 200 with its canonical LF
or exact empty 304 can release data. No old server plain-200 data enters
the cache. Navigation/first inbox/unread have distinct scope and records;
dedicated AES-GCM KeyStore/noBackup AtomicFile namespace, bounded eight
records and 1MiB each. Logout/account/profile removal purge all dedicated
namespaces in the existing worker. Busy/denied requests immediately fall
back to the ordinary live path. No offline grant, no persisted cookie,
receipt or token.

Both Windows and Android native selectors share the same renderer's
current confirmed account, server scope, session generation, response
route and cancellation fence. No production mode change. Local Android
SDK33 stub compile, independently calculated exact Node/server-style
ETag and JDK actual encrypted file/reopen/account/lane/origin/tamper
proof, three renderer correlation/fallback tests and strict TS adapter
all passed. The signed SDK36 synthetic real AndroidKeyStore test now
covers 200/304 across two process starts, stale generation, validator
mismatch, changed account role flags, revoked access, old backend lacking
the tag opt-in and unread-lane malformed result. Fixture source compiled,
not run. The grouped release workflow needs a new exact-source pin after
all Android and server changes are merged. Existing strict publication
pins remain null.
