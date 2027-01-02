# Ordinary optional delivery protected transport review

This explicitly selected overlay is separate from the virgin-admission overlay
and leaves all optional flags off by default. It mounts sixteen owner inputs
and fourteen writer inputs individually, read-only, with host path creation
disabled. No external ports, Caddy routes, private key provisioning, runtime
account actions, or live activation. The existing scoped 8443 Presence service
remains on its previous network; Messenger continues resolving app to that
existing private endpoint for Presence.

Ordinary quiet fence and mention clients now bind to a reviewed numeric IPv4
peer in the exact private runtime /29. Both startup paths inspect the assigned
local interface and reject gateway/network/broadcast, local peer aliases and
other conflicting addresses. The transport permits only messenger:8444 or
app:8445 respectively; TLS still uses the original DNS service name and
standard TLS1.3 chain, SAN, leaf SPKI and dedicated client proof. Existing
fixture transports without the new field retain their old behavior. Ordinary
startup with flag enabled requires the precise local and peer inputs.

The overlay is a review input, not a deployment recipe or approval. The
operator still needs actual independently reviewed per-role files, authentic
MFA authority for virgin admission, exact committed seed provisioning for both
roles, collision review for the private /29 and protected runtime acceptance.
For the explicit seed command only, mount the independently provisioned
role-owned 0700 /etc/phara/quiet-runtime/{owner,writer}/provisioned directory at
/run/phara-quiet-seed-provision (writable). Never attach that writable directory
to ordinary delivery containers; they mount only the resulting seed.json
read-only. Existing roles do not get new privileges.

Remaining feature gaps: new-user population after the initial epoch/non-virgin
rotation, ordinary persisted DND handling across restart, truthful general
quiet control, browser/native normal signed optional receiver delivery proof and
actual account-wide incoming invitation transport. The existing verified
prospective permit denies optional delivery under DND/quiet and existing
authorized all/here audience selection is not admin-only. This is not a claim
of released or available global DND, call suppression, or special mentions.
No production service has been touched.