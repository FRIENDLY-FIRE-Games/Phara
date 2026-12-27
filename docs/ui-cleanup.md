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
- `deploy/load/ui-polish.mjs` runs in the existing encrypted-recovery/browser workspace smoke using the same synthetic load fixture (ordinary editor session for task/document views; short-lived hashed admin session for administration, cleaned up in `finally`). It requires hosted CI, the exact loopback origin, and `PHARA_LOCAL_SYNTHETIC=1`. Screenshots remain under `RUNNER_TEMP` and are not uploaded automatically. Syntax checked locally; hosted execution is pending.
- The full workspace page-by-page visual pass, signed packaged native apps, and actual Android device interaction are not verified here. No server deployment or production browser access was performed.


## Live personal settings, first webview slice

The personal-settings gear and profile/appearance account-menu actions open one modal over the **current authenticated webview** in workspace or messenger. It reuses the actual profile name/tag/avatar forms and versioned existing profile endpoints, and the existing local origin/account-email theme choice. Closing or navigating back restores the current view and opener focus without navigating, recreating the editor/chat or requesting voice leave; session loss closes the modal and clears its identity state. The search lists only existing visible controls. The administration control remains separate and retains the existing server-admin gate; the standalone service entry is described below. Existing account settings/CLI/update routes remain accessible from their existing menu, and old direct profile/appearance links remain supported.

This is not yet a native host-wide overlay across several Electron WebContentsViews; Android hardware Back/host lifecycle changes remain later scope. There is no new DB preference store, cross-device synchronization, hypothetical notification or security policy form, or change to profile authorization. The broader typed-settings fixture remains synthetic and is not exposed as live controls. Hosted regression scripts exercise actual compiled workspace/messenger overlay, bound profile saves, existing avatar operations, mobile Back, and active simulated voice with an unsent draft; native whole-app/capture and real account checks remain separate.

### Системная консоль как отдельный сервис

- Последняя плитка launcher — «Системная консоль» — доступна только при подтверждённом положительном ID аккаунта и строгом `admin: true` из существующего `/api/auth/session`. Перед открытием проверка повторяется; смена аккаунта/роли закрывает старую сессию UI. Владелец пространства без серверной роли не получает доступа. Старая кнопка в шапке workspace/messenger удалена; шестерёнка по-прежнему открывает личный overlay.
- Фиксированный маршрут `/?service=system-console` использует прежние реальные административные панели и API. Серверные проверки прав остаются обязательными. Прямой вход обычного пользователя возвращает launcher. Нативный launcher открывает сервис в текущей выбранной вкладке (создайте новую вкладку через «+», чтобы прежняя осталась нетронутой); Back возвращает launcher. Native Windows/Android сохраняют фиксированный тип/название, ID вкладки, без ID пространства/emoji и без workspace badge; это метаданные, а не разрешение. Маршрут повторно проверяется после восстановления.
- Новые настройки, дашборды, интеграции, инфраструктурное редактирование и системные команды не добавлены. Имеющаяся консоль сохраняет реальные формы. Web/desktop/JVM unit проверяют маршрут и роль; hosted compiled browser fixture проверяет также tile, direct/reload, смену роли, legacy account menu и native context. Физические Windows/Android, пакетные сборки и серверные данные проверяются отдельным CI, не локально.

### Обзор и навигация системной консоли

- Обзор открывается первым при отсутствии сохранённого раздела. Последний открытый раздел — только разрешённый enum и локальная настройка по аккаунту/серверу (origin), без данных администратора; при выходе или отзыве роли DOM обзора очищается. Для остальных пользователей плитка и маршрут по-прежнему недоступны.
- Сворачиваемые категории с иконками, поиск по фиксированным названиям и описаниям реально имеющихся настроек; результат открывает нужный раздел и раскрывает категорию, у поля подсветка/фокус, доступны клавиатура и мобильная версия. Значения форм, токены, имена пользователей и содержимое журнала не индексируются.
- Обзор использует уже загруженные авторизованные ответы существующих API: список пространств/команд для администратора, число настроенных доменов регистрации, срок «Запомнить меня», а также подтверждённую доступность workspace/messenger из реестра сервисов. Это текущий снимок при загрузке и существующих изменениях, не 7/30/90-дневная статистика; отдельная кнопка обновляет доступность сервисов. Неполученные/некорректные данные скрыты, не подменены нулём или мнимой метрикой. Общие счетчики пользователей, задач, документов, сообщений, диск/health и графики пока не добавлены: соответствующих агрегатных API нет, не сканируем содержимое.
- Browser fixture проверяет реальные формы, изменение политики Remember Me с обновлением обзора, восстановление последнего раздела, сворачивание, поиск и keyboard jump, ширину 390 px, некорректный реестр и отрицательные роли. Local проверки не включают браузер/реальный сервер; требуется hosted CI.
