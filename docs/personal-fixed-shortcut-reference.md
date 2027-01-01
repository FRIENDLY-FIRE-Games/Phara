# Fixed key reference in Personal Settings

The existing Device → Keyboard shortcuts page keeps its four configurable, account-local shortcuts and portable import/export unchanged. Beneath them is a searchable, read-only reference of **nine existing fixed, context-specific keyboard behaviors** (no new bindings, no changes to editor or task actions). The existing settings search includes these static rows by title/description and jumps to/highlights/focuses the matching row; it does not search saved values or add a new search.

Source map and acceptance:
- `live-account-overlay.ts`: Ctrl/Cmd+F focuses search within open settings; arrows/Enter choose result; Esc clears active search. New compiled service-launcher contract tests search jump, focus and actual Ctrl+F, and mobile reference/overflow while retaining exactly four remap fields.
- `task-workspace-tabs.ts`: Alt+Left/Right reorder a focused task tab; Delete hides a focused tab except last allowed. Existing task-workflow real browser checks reorder; new fixture checks Delete and restore through tab picker, retaining original close-button check.
- `sidebar-layout.ts`, `task-dock.ts`, `messenger/pane-resize.ts`: focused separator arrow/Home/End and larger Shift steps where actually implemented. Existing sidebar-navigation, task-dock and messenger-pane-resize browser contracts exercise actual separators.
- `messenger/composer.ts`: Ctrl/Cmd+Enter sends; ordinary Enter observes its existing preference and editing context. Existing messenger-chat/actions real synthetic send checks.
- `rich-editor.ts`: Ctrl/Cmd+Shift+/ opens actual document/task-editor help. Existing shared-rich-editor browser check. No duplicate formatting list; no claim in message composer (its supported profile excludes the help binding).

No new API, storage/schema, account metadata, native bridge or permissions. Do not expose MFA/security status: existing own account session DTO intentionally does not include that field. Existing client cache recovery and CLI revocation already exposed in their legitimate surfaces; no speculative session metadata/cache actions added.

Local validation compiles the actual shared UI and synthetic fixture, runs existing web tests and parses changed hosted fixtures. Hosted browser execution remains acceptance gate.
