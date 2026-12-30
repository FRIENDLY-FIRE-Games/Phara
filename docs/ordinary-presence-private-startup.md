# Ordinary Presence and selected-DM private startup (review only)

Current code bases owner M070 proposed, Board M071 reserved, Settings M072+
and Messenger M010+ not assigned. Current ordinary managed deployment 69/9
is untouched. Exact combined release must repin both
presence.DirectOwnerReleaseSchema and DirectMessengerReleaseSchema to the
approved actual contiguous ledgers and verify complete catalog/ACL/backup/
restore before activation. Current owner startup freezes exact incarnation;
recovery phase or new incarnation withholds old capability. Existing
Workspace/Messenger self-only menu is independent of private DM or mention
readiness.

## Concrete startup and topology

The existing app joins default; Messenger joins messenger-control and
messenger-data; direct app access therefore requires explicit separate
internal presence-control network. Source-only compose.presence-private.review.yaml
adds only app+Messenger, preserving all existing network memberships.
No Caddy, PlatformReader, database or extra service joins it. No ports
published; fixed app:8443. Caddy continues rejecting /internal/* and public
Messenger same-origin gateway continues authenticating cookie and injecting
current capability header. No browser raw private token, private URL or
global presence lookup.

Owner actual private HTTP server descriptor uses dedicated verified
TLS1.3, explicit serverAuth DNS app certificate, independent client-auth
peer SPKI for direct vs audience, two-second header/read, three-second
write, 16KiB headers, fixed finite routes. Existing ordinary cmd startup
calls a compile-gated default-OFF loader; no private credential reads or
listener when PHARA_PRESENCE_PRIVATE_ENABLED=0. When a later grouped release
explicitly approves listener code, loader creates the exact server and
supervises listener shutdown; unexpected listener failure cancels current
app lifetime. No ordinary public mux or Caddy route.

Direct owner current readiness is actual challenge-bound RawStd directional
HMAC within the DirectKeys family under distinct domain, mTLS peer +
current exact owner scope/incarnation/open phase/ledger, no account data.
The owner advertises direct:true only after actual authenticated current
Messenger challenge response, no later than its original 2s expiry.
Replay cannot freshen this deadline. Messenger ordinary before-Handler
constructor independently proves current local Store.Ready and exact
private peer signed response; only then mounts actual selected private DM
read HTTP path in ordinary Handler. Session capability is independently
current on each authenticated session response (no cached positive).
Every actual DM read still checks current local session and ACL before/
after signed owner projection and real owner current scope/incarnation;
health never authorizes data. The owner direct descriptor can expire; both
client descriptors must be present. No continuous status from stale proof.
The compiled owner and Messenger listener/startup approval flags are false
in this source until grouped review, so no environment override activates it.

Audience owner path is separate from DirectKeys, own HMAC/Ed25519 proof +
dedicated Messenger client SPKI. It is not general mention readiness.
All-only requires actual current humans/member snapshot, @here needs actual
owner presence. The combined Settings worker private route has its own
purpose keys and ready gates; no general notification or global DND
activation from direct health. Leave audience provider and special
mentions flags OFF until actual independent worker/current app complete.

## Minimal one-time root install recipe, ONLY after grouped approval

This is recipe, not a performed install. Current source/Compose flags
remain default0, no key generated/read or host route changed. First:
approved encrypted backup and independent restore, exact new owner/Messenger
schema/ACL/voice lifecycle pins and actual local synthetic current app/mTLS
proof, approved compatible release. Use exact existing server scope and
fresh current owner epoch returned after migration; never derive incarnation
from timestamp or another server. Confirm managed Voice allows only the
additional exact isolated internal network and no host port.

On authorized Linux root, create separate protected directories outside
repo, only UID/GID10001 app+Messenger runtime readable; no secret in Git/
Compose variables/logs. Example direct-only provisioning (audience/worker
disabled; their distinct credentials later on separate approval):

    umask 077
    sudo install -d -m 0700 /etc/phara/presence-control/ca
    sudo install -d -o 10001 -g 10001 -m 0700 /etc/phara/presence-control/owner /etc/phara/presence-control/messenger
    cd /etc/phara/presence-control/ca

Use root shell and private /etc/phara/presence-control/ca only. Generate a
dedicated CA root (do not mount root private key), app server leaf and
Messenger direct client leaf; exact OpenSSL commands for the direct-only
private PKI on a standard OpenSSL host:

    openssl genpkey -algorithm ED25519 -out ca.key
    openssl req -new -x509 -key ca.key -out ca.pem -days 365 -subj '/CN=Phara presence control CA' -addext 'basicConstraints=critical,CA:TRUE' -addext 'keyUsage=critical,keyCertSign,cRLSign'
    openssl genpkey -algorithm ED25519 -out app.key
    openssl req -new -key app.key -out app.csr -subj '/CN=app'
    printf '%s\n' 'basicConstraints=critical,CA:FALSE' 'keyUsage=critical,digitalSignature' 'extendedKeyUsage=serverAuth' 'subjectAltName=DNS:app' > app.ext
    openssl x509 -req -in app.csr -CA ca.pem -CAkey ca.key -CAcreateserial -out app.pem -days 90 -extfile app.ext
    openssl genpkey -algorithm ED25519 -out direct.key
    openssl req -new -key direct.key -out direct.csr -subj '/CN=Phara Messenger direct presence'
    printf '%s\n' 'basicConstraints=critical,CA:FALSE' 'keyUsage=critical,digitalSignature' 'extendedKeyUsage=clientAuth' > direct.ext
    openssl x509 -req -in direct.csr -CA ca.pem -CAkey ca.key -CAserial ca.srl -out direct.pem -days 90 -extfile direct.ext
    openssl rand -base64 32 > direct-request
    openssl rand -base64 32 > direct-response
    openssl x509 -in app.pem -pubkey -noout | openssl pkey -pubin -outform DER | openssl dgst -sha256 -binary | openssl base64 -A > owner-spki
    openssl x509 -in direct.pem -pubkey -noout | openssl pkey -pubin -outform DER | openssl dgst -sha256 -binary | openssl base64 -A > direct-peer-spki

Verify chain, DNS and intended EKU before install (openssl verify -purpose
sslserver -verify_hostname app -CAfile ca.pem app.pem; openssl verify
-purpose sslclient -CAfile ca.pem direct.pem), check no reuse with current
platform/gateway/webhook or any other future purpose. Keep CA private
material restricted root only. Copy only runtime required files:

    O=/etc/phara/presence-control/owner
    M=/etc/phara/presence-control/messenger
    install -o 10001 -g 10001 -m 0400 app.pem "$O/phara_presence_app-cert.pem"
    install -o 10001 -g 10001 -m 0400 app.key "$O/phara_presence_app-key.pem"
    install -o 10001 -g 10001 -m 0400 ca.pem "$O/phara_presence_peer-ca.pem"
    install -o 10001 -g 10001 -m 0400 direct-peer-spki "$O/phara_presence_direct-peer-spki"
    install -o 10001 -g 10001 -m 0400 direct.pem "$M/phara_presence_direct-client-cert.pem"
    install -o 10001 -g 10001 -m 0400 direct.key "$M/phara_presence_direct-client-key.pem"
    install -o 10001 -g 10001 -m 0400 ca.pem "$M/phara_presence_owner-ca.pem"
    install -o 10001 -g 10001 -m 0400 owner-spki "$M/phara_presence_owner-spki"
    for k in direct-request direct-response; do
      install -o 10001 -g 10001 -m 0400 "$k" "$O/phara_presence_$k"
      install -o 10001 -g 10001 -m 0400 "$k" "$M/phara_presence_$k"
    done

Source loader allows only fixed names under /run/secrets, regular files,
0400/0440, bounded read, no symlink/arbitrary path or secret logs. Scratch
image runs UID10001. No system trust installation. Compose read-only bind
mounts each dedicated directory, no automatic host path creation. For
audience later, add its independently generated client cert/key, distinct
request HMAC and owner Ed25519 seed + public proof key under exact allowed
names; do not share direct secret or client leaf. Worker keys separate.

Set protected existing public platform signing verification input and exact
incarnation, not arbitrary trust or credentials. Example environment names
for later source overlay invocation after explicit reviewed binary pins:
PHARA_PRESENCE_OWNER_SECRET_DIR=/etc/phara/presence-control/owner,
PHARA_PRESENCE_MESSENGER_SECRET_DIR=/etc/phara/presence-control/messenger,
PHARA_PRESENCE_CONTROL_INCARNATION=<verified current owner UUID>.
Preserve existing platform scope/current & previous public signing keys.
Start with PHARA_PRESENCE_ENABLED=0, PHARA_PRESENCE_PRIVATE_ENABLED=0,
PHARA_PRESENCE_DIRECT_PROVIDER_ENABLED=0, PHARA_PRESENCE_DIRECT_ENABLED=0,
PHARA_PRESENCE_AUDIENCE_PROVIDER_ENABLED=0 and channel mentions OFF.
Use reviewed exact Compose file list plus this optional overlay only in
explicit release, not automatic current deploy. Inspect resolved network
membership without printing secrets, and no new host port. Verify health,
old client and voice behavior with release OFF. Approved later direct/self
activation only after actual gates and compile pins reviewed: owner self
1, private listener 1, direct provider 1, Messenger direct 1; audience
provider0 and global mentions/DND0. Verify actual scoped mTLS health,
direct/own capabilities and genuine current authorized user-only DM
status/last-seen; foreign/old epoch, ACL revoke, certificate wrong peer,
recovery, timeout and private path publicly404. On failure stop feature
OFF, no unapproved old-image downgrade or destructive restore. Renew
certificates before expiry by coordinated protected restart; no silent
trust broadening or share/copy keys into source.

Current implementation source only; actual credentials, overlay
activation, schema and real listener not created here.
