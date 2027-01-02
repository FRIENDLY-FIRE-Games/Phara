# Ordinary manual DND and persistent status (M074 source review)

Rollout amendment: see presence-dnd-rollback-bridge.md. New DND entry and the self control header are OFF by default; the first DND-aware server is a rollback bridge. Existing DND is still read and can be exited.

M072 already widened the durable owner choice constraint to available, away,
dnd. M074 retains that table, version, availability revision and account
foreign key. This feature therefore needs no new migration, data conversion,
new role, storage or account capability. Historical M070/M071 checks are
unchanged; schema74 exact catalogue and ACL checks still run.

The current bound self-session CAS now accepts indefinite manual DND, as
already defined in the presence model. Switching into/out of DND advances the
availability revision; Away and Available retain existing manual/auto-away
behavior. Account revocation or lease expiry does not reset a durable user
choice; Offline is still derived from real lease state. The old session cannot
clear the choice. Own, selected-DM and authorized member projections retain
unknown and offline semantics, and DND is only painted while current presence
is proven. A current Online-only mention audience does not include DND.

Without optional delivery authority, the ordinary owner choice transaction
locks the existing prospective epoch admission namespace shared, matching
the existing exclusive owner admission lock. A pending epoch or an enrolled
account under an active committed epoch cannot take this fallback: that would
bypass the signed generation. With the verified runtime configuration, DND
entry and exit instead use the existing actual signed policy mutation
transaction, with the durable choice and immutable owner fence event changed
together. The existing prospective optional permit decision denies DND
irrespective of quiet schedule and does not issue new optional permits.
Schedule editing remains independent; leaving DND does not clear a quiet
schedule.

Existing inbox/unread/badge history is not deleted, hidden or marked read.
Ordinary delivery presently consists of inbox content/counters; the separately
configured signed Workspace alert / special mention optional surfaces are
interruptions and remain subject to current owner policy. Their live delivery
remains disabled until actual protected runtime activation. Existing same-room
ring permit remains subject to DND; the separately planned actual incoming
account-wide call signal is not implemented. Android's system-required
screen-sharing notice is not a social interruption and remains unchanged.

Web/native-embedded menus keep the old exact snapshot JSON. The new source
reads a narrowly scoped response header X-Phara-Presence-DND: 1 after successful
authenticated self snapshot; only then does the new client expose the DND
button. Old clients ignore the header, old servers omit it, and requests from
a previous account/epoch cannot advertise the new capability.

No production activation or migration performed. The existing focused hosted
M074 PG policy fixture extends its tests with a real persisted DND choice,
Service restart, stale CAS, revoked session, fresh login, manual Away restart
and denial of an enrolled-account bypass while the runtime is off.