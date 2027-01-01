# Workspace optional alert opt-in (review only)

The normal Workspace startup remains off unless `PHARA_WORKSPACE_ALERTS_ENABLED=1` is set explicitly. No production deployment pins, new schema, container mounts, secrets, or live activation are included. Off reads no new files, exposes no capability or socket, and retains ordinary inbox/notification counts and voice behavior.

On requires the exact ordinary owner schema 73, ordinary Presence, the actual committed unretired owner epoch with verified writer receipt and unconfirmed terminal predecessor, current canonical policy map, and exact target set. The separately approved `PHARA_WORKSPACE_ALERT_SEED_SHA256` pins the domain-separated seed digest; `PHARA_WORKSPACE_ALERT_PUBLIC_KEY` pins a canonical base64 Ed25519 verification key. Fixed files under /run/secrets, regular 0400 or 0440:

- phara_workspace_alert_seed.json (canonical seed JSON)
- phara_workspace_alert_alert-signing-seed
- phara_workspace_alert_fence-owner-seed
- phara_workspace_alert_ring-witness-seed
- phara_workspace_alert_ring-permit-public

Key files contain canonical base64 32-byte values; all roles are distinct from each other and current/previous ticket keys. Existing ticket verifier configuration is reused. Startup fails closed if any input differs, rather than automatically opening/retiring/admitting an epoch. No keys are obtained from browser frames.

The normal authenticated session endpoint admits only the current account and current owner map and exposes a narrow optional capability. The normal route is same-origin and authenticated with an exact live presence lease, session and scope. The Workspace client mounts the receiver only from that authenticated capability; scope/account/key/incarnation/epoch and lifecycle changes destroy the local receiver. In-app alert display is an optional foreground attempt with verified transient same-socket ACK, not a durable delivery receipt or replay service. The ordinary inbox remains unchanged. Includes verified explicit task/comment/document mention post-commit source paths, not trigger-generated follower/deadline/assignment notifications.

Available/Away for an epoch-admitted account advances the immutable owner policy event atomically with the existing presence write. It does not activate ordinary DND/quiet control, writer transport, ringing, or Messenger/native delivery. Missing recipient seed follows ordinary presence but receives no optional alert. A pending owner writer receipt is not fabricated.

Focused tests: TestOrdinaryWorkspaceAlertDefaultOff, TestOrdinaryWorkspaceAlertConfigPins, web/workspace-alert-chrome.test.mjs. The separate hosted runner deploy/load/workspace-alert-browser-optin-pair-hosted.sh requires an isolated fresh exact owner 73/writer 13 pair and explicitly marked hosted fixture with PHARA_WORKSPACE_ALERT_OPTIN_FIXTURE=1; it exercises actual normal registered routes, ordinary Away mutation, authenticated capability and real same-connection browser DOM/ACK and inbox preservation. This fixture is prepared, not executed locally (Go/PostgreSQL unavailable).

Local verification: full TypeScript noEmit PASS, 12 focused Node presence/capability tests PASS, existing actual local Edge renderer/socket/lifecycle fixtures PASS, opt-in browser runner JavaScript syntax and exact hosted shell transform/syntax PASS. The Go compilation/actual paired opt-in test remains a hosted gate.
