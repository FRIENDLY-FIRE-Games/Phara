# Password policy: M074 owner review

The system console's "Вход и сеансы" section exposes an administrator-only
minimum password length of 8–256 Unicode code points; 15 remains the default
and 1024 bytes remains the hard existing upper bound. The UI warns below 15.
Only successful account activation and password-reset completion create a
password hash (invites, registration and all recovery-link variants converge
on those routes). The server reads the current setting under the same row
lock as each new password write; existing passwords and login remain unchanged.
The public hint returns only the current integer without caching. No earlier
schema silently enables configuration; M073 continues to enforce 15.

The existing typed settings table has no generic settings store. M074 is a
separate additive owner-only migration, retaining prior M073 SQL and admission.
The exact proposed migration and successor owner check are in internal/schema74.
The successor copies the previously admitted queries with only their M074 ledger
expectations changed, retaining previous catalogue pins, and adds a bounded
column/ACL/default check. The migration pin identifies reviewed bytes, not
authorization. The guarded forward function is not called by current ordinary
startup, migration registry, backups, or deployment. M074 must be separately
measured and incorporated into ordinary registry/backup/restore/Board/presence
admission before production; current paired 73/13 release is independent.
No live database operation is authorized by this source.

The dedicated hosted test requires fresh isolated original M073 Workspace,
normal phara owner, random disposable credential and exact catalogue. It exercises
the actual registered HTTP routes and guarded migration; no real mail is sent.
This candidate also includes focused Go boundary tests. Local TypeScript and
console-model tests passed; the hosted PostgreSQL proof is pending.
