# Review-only prospective ring receiver v2

Current ordinary `/voice/events` accepts v1 only and remains unchanged. This
source is intentionally unreachable by ordinary startup or routes, with no
provider/listener/config/key installation or capability advertisement. No
schema write or migration. It is an initial receiver negotiation, not a drift
from active audio or chat, not a ring permit, not a delivery/stop ACK and not
physical/native device silence.

The eventual serial v2 socket reader must first perform existing ordinary
`authorize`, `socialCurrent` and exact hub subscription binding. It must choose
server-owned opaque connection/challenge, write the frame, consume canonical
exact same-connection echo once, then retrieve the separate purpose-bound
private owner proof. The latter must independently use the actual current
account/session/epoch, opaque device/activity lease with exact current owner
and current delivery epoch, not browser clientId or claimed ready boolean.
The pinned owner Ed25519 key comes from verified dedicated private authority,
not the socket. `confirmRingReceiverV2Peer` rechecks ticket signature and exact
scope/subject/session, revocation, actual identity introspection,
current active call participant and exact still-current hub subscription.
Its one-use confirmation is sticky on failure; proof signature, full identity,
challenge and observed-after-echo timestamps, and unchanged two-second
maximum are conjuncts. An exact pure signature test is not a real owner signer.

The ordinary code does not currently have owner device lease signer or private
receiver transport on this route. No actual positive handshake or recipient
readiness is claimed. Next implementation must use one bounded reader + one
serial writer, exact same server connection across fresh monotonic heartbeat
challenges, terminate on replacement/disconnect/expiry/current revocation, and
bind the independently renewed opaque device lease to the prospective epoch
(M073/M012 separate proposal). Heartbeat proof is independent of every
one-use ring permit and does not renew delivery. A final ring requires fresh
owner DND/quiet decision and recipient policy/session in addition to this
negotiation, separate durable attempt commit before socket write, then the
actual exact application acceptance path. Do not select v2 by default or
regard legacy v1 as current-ready. Gate the actual private provider+receiver
once in a real isolated dual PG/WS proof, after measured schema and protected
current setup. Existing scoped DND, messages, unread and ongoing SFU remain
untouched. No duplicated historical stop ACK test.

## Reconciled current live M072/M011 — owner proof boundary (unregistered)

The shared proof DTO/signing domain now lives in quietdelivery. The proposed owner adapter first validates the purpose-bound TLS1.3 peer SPKI and canonical exact private request, then the current signed Messenger ticket, current committed M073 delivery epoch, account, active web session and exact opaque owner-generated presence handle/lease under DB locks. The proof expiry is bounded by the challenge, owner lease, web session, ticket and two-second proof TTL. No raw handle or ticket is emitted in a proof. Exact ordinary role/ledger checks fail closed at the current M072 schema. No runtime registration or private listener/config key provisioning was added. This is connection witness only, not a notification decision, permit or delivery ACK. Future measured M073 catalogue/ACL, authenticated service request/response transport, live v2 serial reader and proof/ACK gate remain prerequisites. Pure tests target expiry, signature and request binding; they do not prove a running M073 provider.
