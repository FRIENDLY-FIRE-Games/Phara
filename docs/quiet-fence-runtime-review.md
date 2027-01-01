# Signed quiet fence delivery runtime (review-only)

This adds the missing owner-to-writer transport, not global DND/quiet control, optional call/ring delivery, Messenger alert consumption or activation. It preserves ordinary inbox/history/unread and call/session semantics. No schema, deployment pins, Compose, files in live containers, secrets, or production changes.

Owner `PHARA_QUIET_FENCE_DELIVERY_ENABLED=1` requires existing approved `PHARA_WORKSPACE_ALERTS_ENABLED=1` with its exact current owner73 seed/epoch/map and distinct keys. It reads fixed protected CA, client certificate/key and writer SPKI files. It drains one immutable pending event every 2s, ordered global then recipient then generation, with exact current ledger/owner signing and independent writer verification. The database is never held across network I/O. A lost response leaves the event pending, and exact writer replay returns the same signed durable receipt. No successor can bypass an unresolved earlier receipt; no fabricated receipt, auto-opening, or chain reset.

Writer `PHARA_QUIET_FENCE_WRITER_ENABLED=1` requires exact Messenger13 current proven epoch (M012 authority with M013 ordinary schema), same canonical seed digest via `PHARA_QUIET_FENCE_SEED_SHA256`, exact current global projection and target set. Strict independent pins and keys. Bind `PHARA_QUIET_FENCE_WRITER_LISTEN_IP` and `PHARA_QUIET_FENCE_WRITER_SUBNET` to an assigned private IPv4 /29 host; no wildcard/public/loopback/gateway binding. Only private TLS 1.3, normal verified chain and both peer SPKI pins, fixed service hostname messenger:8444 and single POST /internal/quiet-fence/v1/project. The public Messenger router is unchanged.

Fixed protected files under /run/secrets, regular 0400 or 0440, prefix phara_quiet_fence_:

Owner: writer-ca.pem, owner-client-cert.pem, owner-client-key.pem, writer-spki.
Writer: seed.json (canonical), writer-receipt-seed, ring-witness-public, ring-permit-public, owner-ca.pem, owner-spki, writer-server-cert.pem, writer-server-key.pem.
Keys/pins are canonical base64 32 byte values. Seed JSON canonical. No reading these inputs when off.

Focused source tests: TestProspectiveFenceRuntimeStrictWire, TestOrdinaryQuietFenceDeliveryDefaultOff, TestOrdinaryQuietFenceWriterOffAndPins. Tagged TestProspectiveFenceRuntimeActualPairedReview requires a fresh exact marked hosted owner73/writer13 pair and PHARA_QUIET_FENCE_RUNTIME_FIXTURE=1 + PHARA_QUIET_VIRGIN_PAIR_FIXTURE=1. It opens a real virgin epoch through existing signed absence, fresh password/TOTP, actual writer approval/receipt, both actual commits, then real DND and quiet owner policy mutations, actual TLS socket with both independently pinned certs, invalid signature and wrong server SPKI deny, exact lost-response writer replay and owner durable receipt attachment, two events and no fake receipt. Actual fixture is prepared, not executed locally (Go/PostgreSQL unavailable).

Next separate work: verified runtime test, exact writer-receipt health/admission plus real ordinary account policy control and other actual delivery consumers. Do not expose a status choice promising global suppression while calls and other delivery surfaces are not yet coherently bound. This commit exposes no new user policy routes or changes existing DND restrictions.
