# Нагрузочная проверка Phara

Сценарий REQ-065 воспроизводит действия 50 пользователей в браузере. Каждый делает одно действие за пять секунд со сдвигом старта. Целевые доли составляют 50% открытий документов, 30% поисков и 20% просмотров обратных ссылок. Сценарий прогревает стенд 60 секунд и затем измеряет задержки 600 секунд. [Профиль приёмки](../../docs/architecture.md#проверка-производительности)

## Подготовка данных

На отдельном стенде разверните приложение и PostgreSQL. Для приёмки нужен Linux-сервер с 2 vCPU, 4 ГБ RAM и SSD, а браузеры запускаются на отдельной машине. В заранее мигрированную пустую базу загрузите данные командой из корня проекта.

```bash
mkdir -p .build
go build -o .build/phara-load-fixture ./cmd/phara-load-fixture
.build/phara-load-fixture -out .build/phara-load-fixture.json
```

Для подключения задайте `DATABASE_URL` или переменные `PGHOST`, `PGDATABASE`, `PGUSER` и `PGPASSWORD`. Соберите статистику PostgreSQL после загрузки командой `VACUUM (ANALYZE)`.

Если PostgreSQL доступен только внутри Compose, выполните на тестовом сервере следующие команды с Linux-сборкой генератора. Затем перенесите JSON на машину, где будут запущены браузеры.

```bash
docker compose cp .build/phara-load-fixture postgres:/tmp/phara-load-fixture
docker compose exec -T postgres sh -ec '
  export PGHOST=127.0.0.1 PGUSER="$POSTGRES_USER" PGDATABASE="$POSTGRES_DB" PGPASSWORD="$POSTGRES_PASSWORD"
  /tmp/phara-load-fixture -out /tmp/phara-load-fixture.json
  psql -X -v ON_ERROR_STOP=1 -c "VACUUM (ANALYZE)"
'
docker compose cp postgres:/tmp/phara-load-fixture.json .build/phara-load-fixture.json
docker compose exec -T postgres rm /tmp/phara-load-fixture.json /tmp/phara-load-fixture
```

Набор включает 10 000 документов в пяти пространствах, из них 2 000 с совместным редактированием. В документах есть ссылки, таблицы и команды. Половина пользователей — читатели, половина — редакторы. JSON содержит токены синтетических сеансов на четыре часа. Храните его отдельно от отчёта, переносите по защищённому каналу и удалите после прогона.

## Запуск браузеров

```bash
npm ci --prefix deploy/load --ignore-scripts
npm exec --prefix deploy/load -- playwright-core install chromium
PHARA_LOAD_URL=https://phara-test.example.org \
  PHARA_LOAD_SERVER_PROFILE='Linux, 2 vCPU, 4 GiB, SSD, Compose' \
  node deploy/load/run.mjs
```

Укажите путь к существующему Chromium или Edge в `PHARA_LOAD_BROWSER`, чтобы использовать его вместо браузера, установленного Playwright. По умолчанию входные данные берутся из `.build/phara-load-fixture.json`, отчёт записывается в `.build/phara-load-report.json`. Пути можно изменить через `PHARA_LOAD_FIXTURE` и `PHARA_LOAD_REPORT`. Для пробного прогона доступны `PHARA_LOAD_USERS`, `PHARA_LOAD_WARMUP` и `PHARA_LOAD_SECONDS`.

Поиск включает точное совпадение команды, совпадение в таблице и запросы с несколькими результатами. Открытие документа измеряется до монтажа редактора или просмотра. Обратные ссылки Phara загружает при открытии документа, поэтому время отсчитывается от того же действия до появления проверяемой ссылки. Отчёт содержит фактическую частоту действий, число ошибок, пропущенные интервалы, p50 и p95. Отдельно приводятся задержка запроса к `/healthz` и задержка запуска действий на стороне генератора.

Ожидаемые пределы p95 составляют 1 000 мс для документов и 500 мс для поиска и обратных ссылок. Код завершения будет ненулевым при превышении пределов, ошибках или пропущенных действиях. Результаты пробного запуска проверяют сценарий. Для приёмки используйте согласованный сервер, отдельный генератор и стандартную длительность.
