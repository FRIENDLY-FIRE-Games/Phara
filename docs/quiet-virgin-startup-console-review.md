# Default-off virgin epoch startup and owner console (review-only)

Exact verified parent efea2da996538da2fe9ddebe9e256e3e9e0d6fb928990047b66424fe693133bb; actual owner HTTPS/operator run 53145929798 PASS. This successor adds protected normal startup inputs and owner console status only. No schema, Compose/Caddy, production values, key generation, live mount, restart or delivery activation. No browser seed/key export, reconstruction, clipboard or file download.

## Separate explicit maintenance mode

- Owner `PHARA_QUIET_VIRGIN_OWNER_ENABLED=1` requires already enabled ordinary Presence (exact current owner74), HTTPS, exact current scope/incarnation and no Workspace alert/fence/mention/quiet runtime. Existing owner user session must be current first admin with MFA verified. Writer `PHARA_QUIET_VIRGIN_WRITER_ENABLED=1` requires exact current writer13 and no signed fence/mention runtime. Invalid flag fails startup. Default 0 reads no new files, opens no listener and advertises no owner capability. Ordinary Board/Presence, messages, discussions, history, calls remain unchanged.
- Both use `PHARA_QUIET_VIRGIN_EPOCH_PIN_SHA256`: canonical lower-case hex **domain-separated** SHA256 over exact `VirginEpochPin` JSON (domain `phara-prospective-virgin-epoch-operator-config-v1\0`). Pin JSON binds actual current scope, presence incarnation, explicitly selected new epoch and writer instance, independently approved owner and writer public signing identities, exact release manifest SHA256. Use same pin bytes both services; separate future approved provisioning tool must record actual independently verified values, never auto generate/reopen an epoch. Public ticket keys remain tied to existing current/previous Messenger verifier. Signatures and roles independently checked.
- Writer dedicated private assigned non-gateway address/subnet `PHARA_QUIET_VIRGIN_WRITER_LISTEN_IP` and `PHARA_QUIET_VIRGIN_WRITER_SUBNET` (nonoverlapping canonical assigned RFC1918 IPv4 /29, no wildcard/loopback/public/host exposure). Private fixed `messenger:8446` mTLS1.3, owner can resolve exact dedicated interface; separate TLS client/server certs with verified chains and peer SPKI. No public Caddy routes to writer. This is separate from signed fence writer 8444 and mention owner 8445, not a simultaneous delivery mode.

Fixed regular 0400/0440 individual read-only mounts, no symlinks, under /run/secrets with prefix `phara_virgin_epoch_`, readable only to role-specific UID/GID 10001, no secret env or CLI args:

| Owner app | Messenger writer |
| --- | --- |
| pin.json | pin.json |
| owner-signing-seed | writer-receipt-seed |
| ring-witness-seed | ring-witness-public |
| ring-permit-public | ring-permit-public |
| writer-ca.pem | owner-ca.pem |
| writer-spki | owner-spki |
| owner-client-cert.pem | writer-server-cert.pem |
| owner-client-key.pem | writer-server-key.pem |

Key/pin bytes canonical base64 32 byte values, distinct per role except intended shared public identities/pairs. Owner/writer signing identities and ring witness/permit identities are retained for subsequent exact committed seed runtime; admission TLS identity is separate from later runtime transports and platform ticket keys. Protect independently approved values; do not generate or install them here. The private listener binds only the supplied assigned interface. No existing public routes change.

## Console scope and activation boundary

Only genuine current MFA owner session receives version1 exact scope/account/incarnation/epoch/writer/manifest/pin digest capability from normal authenticated session endpoint. System console / login & sessions shows deliberate Prepare, signed snapshot digest + target count + expiry/release, fresh password/TOTP explicit approval, exact same challenge Resume for pending/unknown result. No automatic action, no persisted browser credentials/challenge, clear on session/view invalidation; current route checks exact same origin and live owner identity every time. On 200 only confirmed real durable owner and writer commits; 202 pending conspicuous, no fake delivery. Browser console discards seed material and reports status/digest only. Canonical seed secure provisioning remains a separate reviewed operator mechanism; no file export or new key exposure. No global DND, @all/@here alerts or incoming calls are activated by this operation. Disable operator mode after genuine committed proof, separately verify both exact durable rows and configure prior delivery runtime only after protected seed provisioning.

Tests: local TypeScript, focused 10 Node console/quiet policy tests including two new capability/status parser tests (no seed material in output). Added strict canonical pin/default-off owner and writer startup tests. Extended the real tagged `TestProspectiveVirginOperatorActualHTTPSPair` on current fresh 74/13 to require actual normal session owner capability and deny foreign account, preserving real TLS/operator proof, actual durable receipt/seed and negative checks. Exact hosted Go and actual tagged proof pending; no browser/device claim. Actual top-level protected files and assigned interface mounts still require a separately approved isolated Compose acceptance before production.
