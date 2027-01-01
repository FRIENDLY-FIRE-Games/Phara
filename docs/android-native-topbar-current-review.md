# Android native topbar one-row / anchored context review

Current reviewed base 9e7403ae. The ordinary Android shell has one
44dp row: vector centered vertical dots, horizontally scrollable equal
width top tabs, and trailing 44dp plus outside overflow. No separate
server row. Server selector is top of a focusable touch-modal native
PopupWindow anchored under the dots. Its server list expands in the same
content, with static server-stack icon, chevron and full accessible names.
Current server, add/remove and existing refresh/update/version controls
remain accessible even at startup/error; security trust/removal dialogs
remain separate. Actual server changes call existing prepareLeave on
the currently visible tab before mutating registry. Explicit permitted
transition uses existing selectServer/activate; denial leaves prior state.
New server trust still requires HTTPS ServerProbe and explicit confirmation
before any addition; existing remove protocol remains guarded.

Opening/expanding/dismissing popup does not call screen, detachVisible,
showLive, activate, view.onPause or revokeVoice. No guest permission handler
changed. Only native drag visuals are canceled. Focusable touch-modal popup
handles outside/Back dismiss with anchor focus return; activity lifecycle,
inset/geometry or invalidated server/tab/generation closes stale popup.
Actual account/tab/server changes retain the existing media revocation.
Runtime focus/non-click-through and voice continuity require actual tests,
not just source inspection.

The tab minimum reserves 44dp label and close touch targets plus fixed 99+
badge width even when unread is zero. At zero the badge is GONE, so the
weighted title takes all space up to close; on unread it becomes visible
in exactly the fixed slot. Overall width, close and plus geometry do not
depend on badge status/count. New title widget tests actual text layout
width and fades only the trailing edge when clipped. No badge cache,
account-binding or drag-order policy change.

Local evidence: pure Java17 scope/layout/no-drift/clipped-width assertions
and new UI classes compilation against the actually installed SDK33
android.jar, MainActivity Java17 syntax via compiler parser. Added JUnit
TopBarContextPolicyTest for hosted/full Android tests. This is not a full
Android build or UI fixture. SDK36 and exact AndroidX WebKit are not
available in the checked local SDK/cache; no install or license action.
Existing API33 emulator/provider is not established as capable of actual
full current package acceptance. Need official signed test package CI,
actual emulator/physical Android one-row geometry, scroll/long drag,
TalkBack, Back/outside no-click-through, popup live web/audio continuity,
guard decline/allow, server security dialogs, insets/rotation and badge
zero-to-visible transitions. No device claim or production action.
