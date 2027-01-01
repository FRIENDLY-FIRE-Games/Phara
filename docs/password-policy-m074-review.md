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
authorization. The separate successor runtime registers only exact 74/13 admission, with a
separate M074 approval pin and exact owner-schema transaction. Board and rank,
ordinary Presence startup and signed inter-service readiness bind 74/13.
The backup helper retains M073 and adds M074 catalogue, durable settings and
encrypted restore checks. A 73/13 server must finish its separately reviewed
maintenance first; M074 cannot be appended to that authorized transition.
These source changes do not authorize any live operation.

The first focused M074 hosted review (run 53119135606) passed both boundary and
real isolated PostgreSQL application tests with zero skips, including existing
password login after policy change. The new separate current runtime review
additionally requires exact ordinary migration, actual Board/rank/Presence
admission and private readiness. The complete independent paired recovery and
actual ordinary voice fixture reuses the exact prior hosted fixture source;
it must verify both old and target authenticated independent restores, the
new configured minimum and prior password hash, and real decoded audio before
and after with unchanged original ingress and keys. These successor runtime
and recovery proofs must pass before separate M074 maintenance is prepared.
