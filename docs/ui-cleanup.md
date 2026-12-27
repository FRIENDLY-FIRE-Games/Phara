# Phara interface cleanup

The existing Phara visual language takes priority over generic design guidance. This pass uses the [deslop UI checklist](https://github.com/gwevans/skills/blob/main/skills/deslop-ui/SKILL.md) to reduce redundant interface chrome rather than replace the application design.

| Surface | Changes |
| --- | --- |
| Sign-in and launcher | One wordmark, centered sign-in form, concise headings and service choices. Login, remember-me, MFA, error and trust instructions remain. |
| Workspace navigation and overview | Flat overview modules, no decorative hero gradient, compact page headings and stable sidebar selection. Directory rows open directly; separate editable space emoji remains. |
| Tasks | Less nested board/card chrome, neutral metadata, compact tabs without selection width changes. Status, drop targets, inline controls, filtering, bulk operations, links and timeline remain. No timeline behavior is changed. |
| Documents and shared editor | Flat reading/editing surface, smaller secondary panels, less decorative emphasis on quoted links and code. Tree, inserts, formatting, collaboration and access controls remain. |
| Account and administration | Profile role shown once, clearer primary actions, flatter account/appearance/console panels and consistent section separators. Existing settings and permissions remain. |
| Notifications and emoji | Unread state, links and filtering retain their meaning without duplicate markers; shared emoji picker, custom emoji and selection controls remain. |
| Messenger | Consistent channel pictograms while preserving chosen emoji, quieter metadata and controls, simpler source references, pins, thread and voice surfaces. Privacy labels, message receipts, ACLs and disabled-media states remain. |
| Native shells | Less nested desktop panel chrome, condensed menu copy, stable selected tab styling, Android orange accent matching Phara. Split pane and unread indicators keep functional boundaries. |

Intentional remaining boundaries and colors: actual fields and dialogs, tab and panel separators, keyboard focus, destructive/permission warnings, unread indicators, selected theme preview, status and timeline geometry. No server/API, authorization, schema, native permission or feature gate change is included.

## Verification

- Web TypeScript production build and 42 unit tests passed.
- Compiled browser assets tested with synthetic headless Edge: service launcher (including authentication and mobile paths), messenger navigation/emoji, standalone message actions, integrated message actions including 390 px, thread, pin, quote, revocation and mobile menu.
- Desktop local Node unit suites: 30 passed; native Android Java compilation against SDK 36 and 28 JVM tests passed (existing SDK dependency annotation warnings only).
- `deploy/load/ui-polish.mjs` is an additional synthetic workspace visual-smoke scenario. It expects a disposable loopback HTTP server, seeded fixture, synthetic admin session and explicit `PHARA_LOCAL_SYNTHETIC=1`; `PHARA_LOAD_URL`, `PHARA_LOAD_FIXTURE`, `PHARA_UI_ADMIN_TOKEN`, `PHARA_UI_SCREENSHOTS` and optionally `PHARA_LOAD_BROWSER` configure it. Syntax checked only: the disposable database/browser run was deferred because available host RAM was below the agreed resource guard. This script is not installed into CI by this patch. It must not be used on production or with a real user's credentials.
- The full workspace page-by-page visual pass, signed packaged native apps, and actual Android device interaction are not verified here. No server deployment or production browser access was performed.
