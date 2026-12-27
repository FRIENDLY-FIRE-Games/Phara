# Контрольный список готовности отдельных изменений Phara

**Статус:** план проверок, не разрешение на миграцию, деплой, создание
резервной копии либо изменение production-флагов. Источник проверки — локальные
Git-объекты; фактическое состояние VPS, свежесть точки восстановления, состояние
GitHub PR и подписанных установок в этом проходе не проверялись.

## Точная граница

- Проверенный main: `5d633b8754f260b30da1dcc3d98a851427db39ec39587fcb4f2c75fd80afbf65`
  (merge PR #144), дерево `228bb4cddda1f500f9a33919f3481633797ba51d2e2c73b32599f7a8a19393f9`.
  PR #143 предшествует ему, PR #97 и #100 уже внесли соответственно
  пакетирование локального UI и изолированную репетицию установки.
- Ветка следующего обычного пакета `928f8cff9b3e3bbb66642b6d0726209c20bb2267c9bebfe8b037b3819428a400`
  имеет тот же номер схемы. Она не включает перечисленные ниже черновики.
- Workspace: `cmd/phara/migrate.go`, `schemaVersion=66`, последняя
  `cmd/phara/migrations/066_account_deactivation_revoke.sql`.
  Messenger: отдельная БД, `internal/messenger/store.go`, `schemaVersion=7`,
  последняя `voice_social_migration007.go`.
- Номер Workspace 067 не занят на этих двух деревьях. Это не резервирование
  номера для конкретного черновика: профиль, доски и authority/receipt cache
  конкурируют за следующий номер. M008/M009 мессенджера — отдельная
  последовательность, смешивать DDL или номера нельзя.
- Старые commit ID первоначальных исправлений могут отсутствовать в ancestry
  после объединения патчей. Проверять действительные файлы main: migration066
  отзывает старые human credentials при деактивации, а
  `internal/auth/upload_space*.go` содержит ограничение диска для загрузок.

## Что можно продолжать без production-миграции

| Этап / точный существующий кандидат | Текущая граница | Следующее обязательное действие |
|---|---|---|
| Security auth/CLI — old preview `6250b293ff4af2e70ed3fb4f32a271039090012c1d13178c9c72aa5e56b92c36` | Preview не ancestor, **но его исправления уже внесены в main** как `11fa262` (inactive/ambiguous credentials), `586b0ed` (CLI revocation), `1394664` (authenticated CLI regression), `08645f3` (policy docs). Фактические `internal/auth/http.go`, `recovery.go` и `spaces.go` содержат соответствующие origin/cookie/account guards и revokeAccountAccess. | Не мержить старую ветку повторно. При дальнейших изменениях profile/security сохранять эти проверки, human/service isolation, CLI/session/MFA/recovery regression. |
| Профиль — `39ce89483f38cd8ae34913435b93e6681668eb850373c684ec0d5eede836a0c3`, UI `a5748e7221c9df5725185023cb13daaf33bd3ce96a6035c8e7d8ca7906edf844`, session metadata `6b6c2e12c914a753f15c8200ca09421de00210de1a956cdf484be9b0b886fab2` | `docs/drafts/profile-details.sql` и явная инъекция тестовых маршрутов; отсутствуют в реальном production registration. Существующие avatar/name/handle остаются. | Сначала свести независимые черновики с текущим профилем и UI, capability/legacy behavior, согласие для каждого контакта по умолчанию false, CAS/ACL/logout/deactivation. Read-only session metadata рассматривать отдельно без новой схемы при подтверждении реального контракта. |
| Messenger file UI — `8ab40b51cd92ada69f646f18667d46801bc2b1b3d40dc819a726227c347bb1c3`, Android save — `0b7525f6471ce144d6b78eda73b4b0fcfa24e2c1767d329a2e01bfd8d10dea4a` | Отдельные кандидаты UI/SAF, не из установленного production APK. | Разрешено проверить на актуальном main и новых M007/M009 fixture серверах; при M007 capability отсутствует, UI не должен ошибочно предлагать загрузку, требовать новую БД либо менять обычные JSON сообщения. Не включать неподтверждённое превью или запись файла. |
| Native API-only stage 1 — текущие PR #97/#100 + отдельная репетиция `400a527cee586c3bc21c132a14ea1ddc055276a0fcabf18425c4d76f97cd9ec2` | Код упаковки уже есть; прохождение unit/package CI или обычного legacy release не доказывает установленный локальный UI. | Проверить новый отдельный hosted candidate без production keys. API33 WebView 109 не поддерживал MULTI_PROFILE; API35 preflight лишь capability, закрытый Conscrypt APEX является честным TLS-блокером, не обходить проверку. Windows установленная репетиция должна реально завершить точную TLS acceptance. См. [native-api-only.md](native-api-only.md), candidate docs на указанном ref. |

Эти этапы можно проверять на синтетических данных. Положительные тесты старых
веток не заменяют проверки окончательного дерева на текущем main.

## Production HOLD: сначала отдельное решение о восстановлении

Изменять схемы при слиянии в автоматически развёртываемый main сейчас нельзя.
Отключённый UI/feature flag не останавливает запуск уже зарегистрированной
миграции. Старый бинарник, как правило, отклоняет новую схему; удаление флага не
является откатом DDL. Не добавлять новых production backup, не запускать
`backup create`, не включать таймеры и не изменять существующие ограничения,
как и было согласовано. Текущий обычный деплой требует успешный существующий
backup **status** для Messenger (`deploy/vps.sh`); это не разрешение создать
новую точку или ослабить gate. Создание/настройка отдельного модуля резервных
копий остаётся отдельной задачей.

| Кандидат и исходный контракт | Конкретный блокер перед будущей активацией |
|---|---|
| Messenger M008 `1c0139ea8cd70745c102497f9dee57d56701c9bc736f5ff5c68e2d4b7ea30077`, M009 head `7a637bcd68244042e632d13a4138c3a54b92a876ba8c79ad8ca240080620d6a9` | M009 содержит обе миграции `migration008_attachments.go` и `migration009_attachment_images.go`, не в main. Сверить exact delta и новую schema=9 с текущим M007, не сливать автоматически. Контракт `docs/messenger-message-attachments.md` на M009 прямо требует до миграции аутентичную актуальную M007 recovery point, отдельно actual hosted encrypted/HMAC restore 32 MiB fixture и Go ACL/квоты/idempotency; до uploads — актуальная новая schema recovery и изолированное восстановление, подтверждённый disk probe на том же устройстве, запас диска. Флаг `PHARA_MESSENGER_ATTACHMENTS_ENABLED=false` до отдельного решения. Ограничения 5 MiB/file, 8 MiB/message, 32 MiB DB attachments сохраняются, M009 previews имеют свои канонические лимиты. Прошлая точка или отсутствие нового backup не считаются автоматическим разрешением. После миграции disable flag блокирует новые uploads, не откатывает DDL, существующие законно доступные downloads нужны. |
| Workspace profile details DDL (см. выше) | Номер присвоить только после финального согласования schema66/latest. Отдельная регистрация миграции и маршрутов, подтверждение current recovery, реальный owner/member projection, default private, отсутствие email autofill, скрытые контакты не доступны даже через admin/member route; approve/revoke и concurrent CAS. Не расширять generic Messenger person/mention payload, пока независимая авторизованная façade не проверена. |
| Workspace Board latest `4c41755f5f166fec2ac2ccdc13390f379f3f7700d9bf5ba58fb8287183cd074b` (merge actual 5d633) | DDL `internal/visualboard/sql/*_draft.sql` не миграции; mock/injected routes не production. `bd45b2a` явно выявил unresolved opaque Yjs validation gap — collaborative text persistence не активировать без проверенного trusted canonical text validation. Перед регистрацией DDL нужны действительные migration/ACL/lock/receipt/revoke тесты на целой текущей схеме, источник task/doc ACL и отсутствие private metadata in snapshots/history/export, реальные browser/native UI проверки. Board policy default OFF; лишь отдельный следующий rollout после recovery/restore и feature review. Не заявлять, что все функции Board завершены. |
| Private cache disabled draft `f8f36573104d047ea7b9a77045a58cb60f2e1895e2a73b861b35a3c460c87738`, Android `e66f7a54538e4f99aad922181e1fc01f3cb1d45c416ead5566d0791218acffb9` | Уже поставлен warm-view/revalidation не равен durable private cache. `docs/client-cache-workspace-authority-draft.md`, `docs/client-cache-private-live-provider-fixture.md` и Android counterpart на кандидате показывают отдельные proof/provider fixtures; DDL/route не зарегистрированы. Реальный Windows DPAPI same-process и cross-process/live receipt proof, Android actual WebView/server receipt + Keystore cross-process, exact actor/tab/epoch/lineage, restore/revoke/rejoin/expiry, atomic persistence/crash/purge и host IPC/nav trust должны быть доказаны на итоговом дереве. До этого любые cold-start reads только после свежей online authorization; offline grants выключены, никаких новых signing keys/flags. Если нужен Workspace authority migration — последовательно после других DDL, с текущим recovery и monotone authority lineage. |

**Минимальный порядок будущей приёмки миграции (когда разрешено):** отдельная точная
база и review, полный старый/новый schema regression в одноразовых БД; контролируемое
окно с закрытым входящим write traffic, зарегистрированная и аутентичная пригодная
точка текущей схемы и successful изолированное восстановление с проверкой
инвентаря/ACL, проверка процедуры recovery/forward compatibility, затем только
одна последовательность схем в отдельном PR. Сначала миграция с feature OFF и
health/ready/auth/read/write/upgrade проверками, затем отдельное решение об
активации. Если пользователь не разрешает необходимый способ восстановления,
оставить DDL/feature под HOLD; продолжать безопасные другие задачи, не обходить
backup status и не обещать безусловный откат.

## API-only: отдельный переход, без изменения схемы

Серверный кандидат `a8e11d166d67b35895f5bf693ee90b43857b1bf1f043d25fc2d68a86c28ba81c`
не входит в main. Он старше действующих hardened deploy image receipt/provenance
и gate изменений; переносить **только** reviewed stage-2 delta на свежий main с
проверкой image identities, deploy lock, backup-status, no-prune и API health,
не заменять действующий deploy workflow целиком.

1. Не менять production `PHARA_BUNDLED_UI_RELEASE` и не включать
   `PHARA_API_ONLY_MIGRATION_READY`; текущий web-serving режим сохранить.
2. Actual hosted install acceptance обоих платформ: exact installed bytes,
   обычный TLS, two origins/session isolation, login/update/download/multipart,
   WebSocket, activation/recovery/CLI links, no remote executable UI. Затем
   отдельная поддерживаемая реальная signed stable bundled release при
   работающем сайте (Android 9+ minimum, разовый повторный вход, предупреждение
   Android 8/8.1 и старых клиентов). Ephemeral APK signer не может обновить
   stable установленное приложение.
3. Реальные принятые стабильные обновления и native signed clients с текущим
   сервером, после чего отдельно согласовать окно перехода. Проверить старый
   доступ к updater/first-install и очистку старых WebView/profile/session.
4. Только после этого server stage 2: обратимый transition image с
   `PHARA_WEB_ENABLED=0`, blank GET/HEAD `/` 204, static 404, API/readiness/
   signed release downloads/ws/CLI остаются доступны. Затем отдельно API-only
   Docker target (без UI). Отсутствие сайта не является новой авторизацией.
   Нужен **согласованный** путь возврата transition image по точному CI receipt
   либо его повторная verified сборка: политика удаления obsolete images
   не позволяет предполагать, что старый tag на VPS сохранён автоматически.
   Не сохранять дополнительные rollback images против принятой политики.

## Итог

Сейчас не включать миграции, флаги, новые backup или API-only server switch.
Следующая независимая работа: сохранить уже внесённый no-DDL security/CLI baseline,
проверить read-only session metadata отдельно и продолжать пользовательские интерфейсы,
реальные synthetic acceptance по оставшимся веткам. При каждой передаче
фиксировать exact commit/tree, реальный результат и границы доказательства;
никаких claims о текущем production состоянии на основании локального Git ref.
