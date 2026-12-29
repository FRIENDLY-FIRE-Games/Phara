# Native Windows tab drag: shared semantics and delivery gate

**Review + test-only contract, not an activated native adapter.** Based on
#185. The four web/guest adapters are independent of this host chrome.
Do not claim `web/src/universal-drag.ts` runs in Electron's shell or that
the Windows browser synthetic fixture certifies the native compositor.

## Verified current production contract

- `clients/desktop/shell.html` loads a fixed `shell.js` at
  `phara-shell://app/shell.html`. Main registers exactly shell HTML/CSS/JS;
  shell uses its own partition, pinned CSP, context isolation, sandbox,
  no Node integration or insecure content. `shell-preload.cjs` exposes
  frozen `pharaDesktop` only in that exact main frame. All
  `phara-shell:*` invoke handlers call `verifyShell` (exact contents,
  main-frame process/routing ID and URL). Server guests have independent
  origin/profile partitions and a distinct guest preload; they cannot invoke
  the shell routes. Guest URL/TLS/request policies must remain intact.
- Shell `beginGesture` starts a local press; movement >5 CSS px and real held
  evidence activate `setDrag(true,token,splitId,tabId)`. Main admits a
  UUID token only with valid current active server/tab/split, not busy/
  closing/modal; `dragScope` binds server, epoch, account, signed-in state.
  Token-bound preview and release are checked again against current scope.
  `setDrag(false,oldToken)` cannot cancel a different active token.
- Shell capture is intentionally not an ordinary document-only drag. Real
  Windows pointer capture can be lost when crossing native title bar/guest.
  `recoverCapture`, `awaitCaptureRecovery` reject ambiguous unheld movement,
  clear preview on unheld, allow a bounded real-held recovery window, and
  cancel on ambiguous release/timeout. Short click selects once. Main cancels
  on account invalidation, suspend, minimize, operation/scope changes.
- A visible guest WebContentsView may receive actual pre-dispatch mouse
  input even while shell captured. Main's `routeDockMouse` uses Electron
  `before-mouse-event` on the exact native entry; checks live token,
  visible same-server entry, no busy/panel/closing, supported event,
  in-bounds finite native coordinates. It consumes the real mouse event,
  cancels on another down, forwards trusted move/left-up to shell with
  translated content DIP coordinates and same token. Guest JS
  `dispatchEvent` has no route into this channel. Never replace this
  with renderer-posted coordinates, guest IPC, or global synthetic input.
- Existing pure `dock-layout.cjs` validates group/target/index/placement,
  max groups, minimum usable pane geometry, no lost/duplicated tab IDs.
  `main.cjs` `move-tab` validates host token or existing explicit
  keyboard/menu route, active server, fit and live limit, then persists
  via `Registry` (atomic sanitized write); native view identities and
  per-server profile partitions are retained. Splitter resize remains a
  separate live geometry command.
- **Gap:** current `preview-tab` recomputes provisional layout and sets
  `liveTab.layout`; `geometryFor` preferentially uses it,
  `hydrateVisible` may open new guests and `layout()` moves actual
  WebContentsView bounds/visibility before pointerup. Persistent registry
  stays unchanged until release. Existing `desktop-smoke.cjs` deliberately
  asserts live reorder/split/merge geometry plus durable unchanged; it
  does not assert the product's new "stable layout while moving" visual
  requirement. This is a semantic migration, not a bug fix that can be
  accomplished by swapping the threshold or adding CSS.

## Proposed host-safe shared semantics

Use the common V1 semantics (press | drag | compatible/invalid target |
ack | settle/return) and the existing pure dock model. Separate input
transport from visual presentation; share only layout-independent
threshold, slot, preview/return geometry primitives via a reviewed
packaged asset (not browser document-global pointer listeners). Keep
native host token/account/epoch/session and original real DPI/DIP
coordinate path. No new guest command or authority.

1. **Press and capture:** normal tab click, no synthetic drag from
   stationary or unheld movement. Whole native tab label/row except
   actual close/back/menu controls. Retain trusted input/recovery,
   native titlebar temporarily non-draggable only while held, existing
   keyboard/menu order and explicit dock operations. Snapshot source
   slot, strip scroll and committed geometry. Source of truth includes
   actual server/profile/tab ID and epoch/account/signed-in; reject
   stale source/target or changed geometry during gesture. No arbitrary
   client-provided server path or new IPC capability.
2. **Held preview:** one real visual tab clone follows cursor with the
   original grip offset; source tab remains an empty, layout-preserving
   placeholder. Use immutable committed `Dock.computeLayout` geometry;
   compute candidate through `Dock.moveTab`/fit checks without assigning
   `server.layout`, calling `hydrateVisible`, moving guests, or
   reparenting native views. A tab-strip slot outlines exact moving tab
   width; edge docking indicates exact candidate pane split/center
   container. Same-position/no-op, own sole secondary pane edge,
   blocked fit/max/group or outside target produces no valid indicator.
   Autoscroll only strip visible bounds, retain recalculated slot geometry.
   Splitter preview intentionally continues its existing live resizing;
   no generic tab adapter owns splitter input.
3. **Native visual bridge is a separate gate:** shell HTML lives
   *behind* native guest WebContentsViews. Its CSS preview cannot be
   assumed visible over guest content; do not hide guest, move bounds,
   take screenshots or capture actual document content to fake stability.
   Evaluate a host-owned native compositor/transparent child overlay
   with a fixed local static asset and **input passthrough**, staying
   in the same window/DIP region. It receives only bounded sanitized
   tab caption/icon and opaque preview/slot/target rectangles and
   phase from trusted main (no guest page text/images, cookies, URL
   secrets or account data). Overlay is non-focusable, no preload
   invoke bridge, no network/permissions or external navigation, no
   Node integration, context isolated/sandboxed and exact package/CSP
   allowlist. It must not be accepted by `verifyShell` and cannot send
   shell/guest commands. Prefer native drawing/presentation without a
   privileged renderer if it can meet visual and input tests. Prove real
   Windows input passthrough (including a native release delivered to
   the original guest), high DPI/window movement and compositor layering
   before choosing implementation. Do not weaken TLS, origin,
   `webSecurity`, trusted event or capture checks to make it work.
4. **Release:** recompute target at the real final coordinates. Require
   held evidence, unambiguous recovery, current token/scope, live source,
   compatible target and current fit under host authority. Claim release
   once before asynchronous work; later guest/shell/replayed release
   cannot move again. Existing `move-tab` IPC is the domain command;
   update durable layout once after validation. Candidate is not installed
   as live registry/guest geometry before durable ACK; stage sanitized
   registry snapshot/atomic write, preserve old committed geometry if
   persistence fails, and only publish acknowledged candidate for still
   current scope. Design requires exact cancellation/compensation if
   session invalidates during an awaited write: serial registry queue,
   no stale snapshot overriding cleared display/session fields, and
   authoritative state wins before any new visual. Existing native
   `activate` currently mutates registry then awaits persist; this
   ordering is an explicit host refactor/test gate, not implemented here.
5. **Cancel:** Esc, out-of-bounds, blocked/no-op, untrusted or ambiguous
   release, capture timeout, wrong token, focus/suspend/minimize,
   source removed/session changed, rejected disk operation: no durable
   reorder and no guest layout movement. Preview returns to the live
   original slot (~180ms or immediate with reduced motion), restores
   source, focus and native titlebar; no hanging overlay/capture.
   Scope/authority loss removes any stale visual immediately, not a
   lingering animation. No post-success generic Undo. Existing native
   dirty-page checks, guest partition/identity, update and logout guards
   stay authoritative.

## Test-only native contract harness

`clients/desktop/native-dock-drag-contract.test.cjs` exercises a proposed
stable-preview host contract using actual `Dock.moveTab`, `Dock.fits`,
`Dock.computeLayout`, `Registry.save/load` and `verifyShell`, with synthetic
host authority, geometry, explicit ACK gate, scope, and guest pre-dispatch
input stand-ins. It proves exact order/fit, immutable guest geometry and
durable snapshot during visual preview, cancel, current-token release,
one persisted write after ACK, rejected/stale ACK, hidden/wrong-server/
synthetic guest release rejection and real-domain persistence reload.
The stand-ins are not production IPC nor evidence of physical input or
compositor transparency. The new file is test-only and not in packaged
asset allowlist; normal Windows CI runs it via existing `*.test.cjs`.

## Required actual Windows acceptance before activation

Run a new **isolated** variant of existing `desktop-smoke.cjs` with the
candidate host overlay on pinned Electron and actual HTTPS fixture
certificates. Keep existing test and behavior unchanged until the new
implementation is approved. No TLS bypass/new guest route. Assert:

- Pending stationery/tiny movement and click exactly once; real held
  origin and trusted token; source/neighbor bounding boxes and DOM identity
  stable under:pointer movement, guest notifications, and strip scroll
  (except specified scrolling). Visible tab clone follows original grip
  across shell and **native guest pixels**; slot/pane target visibly
  matches final persisted order. Measure overlay bounds and actual
  screenshot pixels from synthetic fixture only, not a real user's page.
- Existing actual capture loss/recovery across temporarily non-draggable
  title bar, real guest `before-mouse-event` mouseup while view remains
  at original bounds, stale token/duplicate release and guest JS
  dispatch denial. Overlay must be input-transparent in actual Windows,
  not just a DOM `pointer-events:none` declaration. Check no focus theft
  or guest command, no OS window drag until settlement; restore native
  caption and capture/focus.
- For reorder, four docking edges, center merge, undock, nested panes:
  before pointerup real visible guest WebContentsView bounds and IDs
  remain equal to committed geometry, registry bytes/layout unchanged.
  After valid pointerup actual durable commit once, correct native view
  bounds and same WebContents identities, retained dirty editor/unsent
  guest state and partition. Replace current `waitLiveGeometry` tab
  assertions only for this new variant; keep live splitter assertions.
- Blocked small window/max groups, own secondary sole-tab edge, Esc,
  invalid/no-op, unheld timeout, another down, display resize/DPI change,
  server/account/session invalidation, overlay compositor failure and
  injected registry write failure: no stale/durable change, no hanging
  overlay or lost capture. Verify recovery after a failed candidate, and
  that an old ACK cannot override newer scope/display. Keyboard/menu
  equivalents and reduced-motion behavior preserved.
- Packaging tests prove any overlay assets are immutable, fixed-origin,
  CSP-allowlisted and included only in reviewed Windows installer,
  navigation/network denied and no privileged preload/invoke surface.
  Re-run exact native update signature/HTTPS isolation and bundled UI
  smoke. Actual physical Windows (different DPI, mouse/pen, touch if
  supported, native title bar/guest boundary) remains required; Android
  WebView guest adapters need real device acceptance separately.

No production shell/main/preload/registry/layout, overlay asset, manifest,
IPC, TLS, feature flag, release or deployment is changed by this review.
