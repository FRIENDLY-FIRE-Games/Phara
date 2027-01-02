# Presence DND rollback bridge (M074, no schema migration)

The previously live binary rejects any phara_presence_review_choices.mode
other than available or away during ordinary Presence startup, even though
the M072 database constraint already permits dnd. Directly enabling new DND
writes in the first replacement would therefore break old-binary rollback.

This first replacement is a DND-aware rollback bridge:

* PHARA_PRESENCE_DND_ENABLED defaults to 0; exact 1 is the only future opt-in.
  It is an entry/capability gate, not a second persisted status.
* Presence startup still accepts existing durable dnd rows. Authenticated
  snapshots and authorized projections read the real choice; the bridge does
  not migrate, erase, reinterpret, or silently clear any user's status.
* New DND PUT is refused before a DB write or optional signed mutation while
  the flag is off; the same-origin self response does not advertise the DND
  control header. Older clients remain compatible. Existing DND can be exited
  to Available/Away using the normal CAS and, for an enrolled optional
  delivery account, the exact signed owner mutation. If that signed runtime
  authority is absent while its epoch remains active, the existing fallback
  refuses to bypass it rather than erase DND or forge a fence event.
* With explicit flag 1 the new server may enter DND, using the existing M074
  row, availability revision and signed authority. A bridge restart with
  flag 0 reads that same row and allows exit; no rollback data conversion
  is required. Inbox/unread counts and independent voice-only preferences
  are unchanged. Existing optional delivery remains separately activated.

Deployment sequence:
1. Before deploying the bridge while the currently live old binary is still
   an eligible rollback target, verify its exact data invariant:
   no row in phara_presence_review_choices has mode outside available/away.
   Keep the DND entry flag absent or 0. No old-incompatible writes occur.
2. Actually deploy and verify the bridge while retaining a verified
   rollback image/package with this DND-aware startup/read and exit code.
3. Only a separate reviewed successor activation after that point can set
   PHARA_PRESENCE_DND_ENABLED=1. The eligible rollback target is the bridge
   or later DND-aware code, not the pre-bridge binary. Preserve the active
   signed owner runtime configuration if already enrolled. Never restore
   old compatibility by clearing or translating user DND rows.

No alternate existing field is a legitimate substitute: voice-specific DND,
notification delivery flags, quiet schedules and custom labels have distinct
semantics and current code/typed validation. A separate DB migration or
storage layer is unnecessary. No live feature activation or production
database mutation is performed by this source change.