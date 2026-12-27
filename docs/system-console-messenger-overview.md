# Messenger overview in the System Console

The browser reads `GET /api/messenger/v1/admin/overview` through the same
same-origin gateway and exact current-account binding as Messenger itself.
The independent Messenger process verifies the signed service capability,
server/database scope, local revocations, and the platform identity service.
The platform service must confirm a current human MFA administrator both
before and after the read. No Workspace database access is granted to Messenger.

The response is a single aggregate snapshot: non-archived channels in total
(including direct channels without a separate breakdown), retained non-deleted
messages in total, and retained messages created in the trailing 7, 30 and 90
days. It does not expose content, names, member identities, channel identities,
individual activity, or a filter for narrow groups. These are retained-message
counts, not historical activity logs or online-user counts.

The transaction is read-only and repeatable-read. It examines at most 50,001
rows from each of the two tables, with a 1.2-second statement timeout,
200-millisecond lock timeout, 4.5-second request deadline, and a single
process-local aggregate admission slot plus a short cooldown. If the bound is
exceeded, the corresponding counters are omitted rather than approximated.
A database/identity outage or failed authorization does not return a snapshot.
The console marks missing data as unavailable and clears the values on scope
or view change. The existing independent registry remains the source of module
readiness; this endpoint is not a VPS CPU/disk or media-health measurement.

Verification: unit tests cover zero, bounded exact counts, cap and malformed
snapshots; a disposable PostgreSQL platform contract covers actual capability
admission, cross-scope and duplicate account binding, non-MFA denial, exact
counts excluding a deleted private fixture message, lock timeout, old revoked
ticket, and MFA revocation between the initial and final identity checks.
The hosted browser fixture checks exact UI values and removes them on
unavailability. No production migration is required.
