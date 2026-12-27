# System Console: audit export

The existing metadata-only audit endpoint remains unchanged. Export by filter
uses the server export mode (maximum 1,000 matching events and a bounded scan
of 10,000 rows). Export of the current page refreshes its exact cursor through
the ordinary actor-bound page endpoint (maximum 50 matching events, same scan
bound). The refreshed page is rendered; new events or retention changes may
change the result. Neither scope exports the local stale copy.

Both formats record the snapshot time, scope, complete-filter flag, count,
bounds, cursor, truncation and metadata-only redaction rule. JSON has
`schemaVersion: 1`, an `eventCount` and an `events` array. CSV is a rectangular
table with a `recordType` column: one manifest record (even zero events), then
zero or more event records. Consumers should filter `recordType=event` for the
event rows. All CSV cells are quoted and formula prefixes neutralized.
The filename suffix `-partial` remains a convenience, not the only signal.

The file records the date period, module and whether exact-action or
actor-ID/name filters were applied, but no raw user-entered filter text.
Event labels and IDs are included as existing audit metadata, and may be
sensitive. Arbitrary response fields, raw audit payloads, credential fields and
Messenger content are not exported. Treat downloaded files as administrator
data; do not share them indiscriminately.

A fresh current-admin/MFA actor-bound server recheck is required for each
export. Account/session changes and explicit section departure invalidate
pending work; a late response cannot create a file.
