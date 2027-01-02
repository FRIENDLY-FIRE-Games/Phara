# Grouped durable client cache acceptance

One coordinated product release, with independent server and native client
version numbers. A successful source review or synthetic fixture is not a
successful installer publication.

## Behavior

- Store previously authorized task pages, detached task cards, selected library
  folders/documents and versions, eligible server-saved manual drafts, joined
  channel lists and Messenger history, personal Workspace navigation and first
  inbox/unread inbox pages in the native client, scoped to
  current server instance, HTTPS origin, profile and account.
- Windows uses the application-private SID-only directory, DPAPI-wrapped
  encryption keys and bounded authenticated records. The native host derives
  routes from the current verified assigned frame; detached task selection is
  typed and confined to the actual selected workspace. No arbitrary renderer
  file, URL, bearer, cookie, message body or receipt proof can be stored.
- Conditional GET prevents re-downloading unchanged representations. Messenger
  after the first snapshot retrieves ordered events only, merges additions and
  removals, and requests compact fresh current receipt metadata. A cursor reset,
  changed membership, rejected representation or unsupported server falls back
  to a complete authorized read, never to an unverified stale display.
- Android uses the exact WebView profile and AndroidKeyStore, and needs the
  installer-authenticated bundled page and real package proof. Remote mode0,
  unsupported providers, unknown authentication, and unsigned/development
  packages must not gain private persistence.
- Task board pages carry bounded changed-row hints and reconstruct the exact
  current full ETag on both platforms. No offline authorization grant,
  unsaved/mounted editor snapshot, queued
  offline mutation, credentials, receipt capability, attachment binary or
  arbitrary service-worker private response cache. Notification summary and pagination endpoints are ordinary live reads.
  A full unchanged 304 is not a per-record incremental update.

## Release gates (all in one work window)

1. Land one integrated candidate on a protected review branch, run the ordinary
   required core/database checks and native package jobs against its exact
   source. Run the combined package restart fixture once per platform, not a
   separate rebuild for each cache feature.
2. Build the actual server artifact from protected main. The compact Messenger
   cache-access route and root library conditional response have no schema
   migration. New client code is compatible with the original 74/13 server
   by refusing an unsupported cache path; do not claim delta persistence on
   that older server. Prepare exact current same-schema deployment and
   independent health/marker/ledger receipt for the new server source.
3. Prove actual signed packaged Windows behavior with the real DPAPI and
   ordinary main/preload process restart, and Android exact official API36
   installed signed package/provider/AndroidKeyStore process restart.
   Independently verify the exact same bundled UI against the actual new
   authenticated backend; use the official immutable image and isolated
   fixture, including revoked access. Do not equate synthetic provider or
   build-only workflow success with deployment.
4. Only after immutable actual successful evidence, register reviewed source
   and run pins and the fresh exact current server observation. Source-only
   gate changes do not replace evidence or remove standard signing, catalog,
   authorization, repository protection or mirror checks.
5. Publish the exact Windows and Android packages together with the new
   compatible server in the coordinated release window; verify actual catalog,
   release files and current server health. No intermediate cache releases.

The existing package/workflow release gates remain fail closed until actual
evidence exists. Local test output only establishes local implementation.
