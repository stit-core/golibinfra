# golibinfra — гайд для агентов

Набор инфраструктурных Go-библиотек («китов») для сервисов `stit-core`: наблюдаемость,
аутентификация, Postgres, NATS/JetStream, Redis, объектное хранилище, аудит, HTTP/gRPC
и ИИ-клиенты. Не сервис и не стек — модули, которые бизнес-репозитории импортируют по тегу
(`go get git.stit.tech/stit-core/golibinfra@vX.Y.Z`).

Этот файл (`CLAUDE.md`, симлинк `AGENTS.md`) — **ядро (always-on) + роутер** для агентов
(`Claude Code, Codex, Antigravity`). Документация для людей — корневой `README.md` и
`README.md` каждого кита рядом с кодом (у крупных китов — `docs/`). Контекстные правила —
`.claude/rules/` (`.agents/rules/`). Скиллы — `.claude/skills/` (`.agents/skills/`). Планы —
`.claude/plans/` (скилл `/plan`).

## Место в проекте

В стандарте `stit-core` проект живёт в единой папке `~/git/<org>/` (корень проекта из
`harness-template`, проектирование до кода в `strategy/`, программы и выкатка через хаб
`infra/`). Рядом с форкаемыми шаблонами развиваются две общие библиотеки — `golibinfra` (Go)
и парная `pylibinfra` (Python-аналог с теми же именами китов, переменными окружения и
метриками). `golibinfra` не форкается: `<org>/backend` (форк `go-backend-template`) и
Go-сервисы импортируют модуль по тегу. Отсюда уходит только релизный тег (`/release`):
обновление зависимости и миграцию по аннотации тега делает потребитель своей обвязкой,
выкатку образа через хаб — `<org>/infra` (`make bump`).

Сюда приходят сопровождать библиотеку напрямую или выносить переиспользуемый примитив из
сервис-репо: когда нужного строительного блока нет в китах, план заводят здесь, а после
тега потребитель поднимает версию `golibinfra`. Гейт репозитория — `make check`. Канон
экосистемы — `docs/reference/ecosystem.md` в `project-infra-template-compose`.

## Маршрут задачи

Маршрут определяется первой подходящей строкой сверху.

| Задача | Маршрут | Пример |
|---|---|---|
| Упало или баг | регрессионный тест, воспроизводящий дефект → фикс до первопричины одним коммитом | красный `make check`, гонка в ките, дефолт не по доке |
| Больше одного коммита; breaking для потребителя (сигнатуры, дефолты, имена метрик, `envconfig`-теги); миграция кита; вход, сессии, токены, маски логов; фаза программы из хаба | `/plan` — план в `.claude/plans/` (бэклог — `backlog.md`), шаги идут по этой же таблице | `Revoke` отдаёт владельца сессии; колонка в схеме outbox |
| Новый кит | `/add-kit` — scaffold по конвенциям: `Module`/`fx`, наблюдаемость, `envconfig`, `README.md` кита, строка в корневом `README.md`, сабпакет `testkit` | «нужен переиспользуемый кит для X» |
| Выпуск версии | `/release` — `make gate-clean` → `make release-diff` → аннотированный тег с release notes → `push` → инструкция потребителю | «релизим vX.Y.Z» |
| Точечная правка существующего кита в один коммит | напрямую; меняется поведение — сначала тест | опция конструктора, уточнение `README.md` кита |

## Команды и гейт

```bash
make check        # hooks-check + fmt-check + vet + lint + test-full + build + tidy-check + govulncheck + envdoc-check + plan-check
make test-full    # unit + integration (testcontainers: Postgres/NATS/Redis/MinIO) -race; без Docker — FAIL
make test         # быстрый цикл: unit -short -race, без контейнеров
make gate-clean   # make check в чистом worktree от HEAD — перед тегом
make release-diff PREV=vX.Y.Z  # что изменилось с тега: API (apidiff), env-теги и дефолты, имена метрик
make tools        # golangci-lint, govulncheck и apidiff пиненных версий
make hooks        # один раз: core.hooksPath=scripts/git-hooks — commit-msg и pre-push
make coverage     # покрытие -short + сводка; ещё есть bench, fuzz и test-timing (вне гейта)
```

Зелёный `make check` обязателен перед заявлением о готовности: он всегда проверяет `./...`
(включая интеграционные тесты на `testcontainers` и `govulncheck`, поэтому нужны Docker и
сеть) и завершается строкой `✓ check clean (./...)`. Гейт защищён от подмены флагов и
переменных `make`/`GOFLAGS`/окружения оболочки, хранит кеш линтера в `.cache/golangci-lint`,
требует активных git-хуков (`make hooks`) и пиненных версий инструментов (`make tools`).
`make lint` сверяет схему `.golangci.yml` и набор включённых линтеров с эталоном
`scripts/linters.txt` (`//nolint` с выключенным линтером тоже отказ). Перед выпуском тега
обязателен `make gate-clean` — чистый прогон `HEAD` в отдельном `worktree` с холодным кешем.

## Карта пакетов

Полный индекс — `README.md § Киты`; единый источник истины по каждому киту — его
собственный `README.md` рядом с кодом (и `docs/` у крупных китов). Кратко:

- **Фундамент:** `logkit` (`slog` + PII-redact по умолчанию + `trace_id`, JSON/text в
  `stdout` + OTel log-bridge; события `fx` — `FxLogger`), `telemetry` (opt-in OTel
  bootstrap: провайдеры + OTLP-экспортёры; требует в графе `logkit.Config`), `config`
  (композиция ENV-источников для App-конфига), `clockkit` (`Now`/`Since`/`After`/`NewTimer`
  + фейки), `timerkit` (периодические задачи через `timerkit.ProvideJob` и
  `timerkit.JobsGroup`; требует `timerkit.Module`), `flagkit`, `tzkit` (`Zone`/`Day`/
  `WallTime`), `idkit` (UUID v7 + `Validate`), `ptrkit`, `mapkit`, `bizmetric` (конвенция
  `biz_*`), `healthkit` (`Probe{Name, Check}` + `WithTimeout` для `/ready`).
- **Транспорт:** `httpkit` (`huma`/`chi`-сервер + цепочка middleware + контракт ошибок
  `APIError`/`ErrorMap`), `httpclient` (повторы + circuit breaker на хост + политика
  редиректов + SSE), `grpckit` (gRPC-сервер) и `grpcclient` (gRPC-клиент).
- **Данные и шина:** `pgkit` (`pgx` pool + миграции + `Transactor`), `natskit`
  (NATS/JetStream), `outboxkit` (transactional outbox), `cachekit` (Redis ≥ 7.0 +
  `IdempotencyStore`), `storagekit` (S3/MinIO), `auditkit`, `bruteforcekit`.
- **Аутентификация и интеграции:** `authnkit` (Argon2id/JWT/TOTP/одноразовые токены/RBAC,
  refresh-сессии — `authnkit/session` + `session/pgstore`), `oidckit` (OIDC BFF),
  `hubkit` (SDK хаба: `sso`/`issuer`/`client`/`sync`/`projection`/`hubclaims`),
  `anthropickit` (клиент Anthropic с `Usage`+`Cost`), `amocrmkit` (транспорт к amoCRM).
- **Архитектура сервиса:** `archkit` (автопроверка раскладки `internal/domain/<d>`,
  `internal/platform` и `pkg` одним вызовом `archkit.Check` из теста потребителя).
- **Тесты:** `testkit` (`testcontainers`, проверка миграций `MigrationLadder`) + сабпакеты
  `testkit/<name>test` (`anthropictest`, `audittest`, `authntest`, `bruteforcetest`,
  `cachetest`, `grpctest`, `handlertest`, `hubtest`, `idempotencytest`, `logtest`,
  `metrictest`, `natstest`, `oidctest`, `outboxtest`, `pgtest`, `sessiontest`,
  `storagetest`).
- **Служебное:** `internal/otelkit` (scope, версия, `Must`, шкалы `DurationBuckets` и
  `LongDurationBuckets`), `internal/envconf` (единый ридер ENV), `internal/requestid`
  (ключ request-id в `ctx`), `internal/spanerr` (запись ошибки потребителя в спан под
  масками логгера), `internal/stopbudget` (две трети остатка бюджета остановки `fx` для
  ждущих `OnStop`), `internal/clientip` (IP клиента и свёртка IPv6), `internal/jwks`
  (кэш JWKS с троттлингом), `internal/httpdoer` (общий `Doer`), `internal/redact`
  (очистка URL от секретов), `internal/jsonb` (ограничения Postgres JSONB),
  `internal/natsname` (валидация имён NATS), `internal/grpcstatus` (классификация кодов
  gRPC), `internal/grpclogkit` (мост `grpclog` → `logkit`). Наружу не экспортируются.

## Инварианты наблюдаемости

Киты эмитят метрики и спаны через глобальные провайдеры (`otelkit.Meter`/`otelkit.Tracer`);
без зарегистрированного SDK инструменты работают как no-op (см. `README.md § Принципы и гигиена`).

- Имена метрик — `<kit_prefix>_<what>_<unit|total>`, метки — конечные множества (шаблон маршрута, а не путь; хост, а не URL).
- Инструменты создаются в конструкторе кита, а не на уровне пакета (`TestInstrumentsAreNotPackageLevel` в `internal/otelkit` блокирует инициализацию в `var`, `init()` и `sync.Once*`). В тестах запись метрик проверяется через `testkit/metrictest`.
- Колбэки observable-инструментов (`RegisterCallback`) `Module` регистрирует в `OnStart` и снимает в `OnStop` того же хука (`pg_pool_*`, метрики очереди `outboxkit`); внутри колбэка запрещён ввод-вывод — отдаётся только снимок из памяти.
- Ключ ошибки в записи лога — `error` во всех китах (`TestLogErrorKeyIsError` в `logkit`).
- **`biz_<domain>_<event>_total|_seconds|<gauge>`** — единственная схема бизнес-метрик, принудительно проверяемая в `bizmetric` (`panic` при нарушении).
- Гистограммы длительности — в секундах (`WithUnit("s")`) с общими границами `otelkit.DurationBuckets()` или `otelkit.LongDurationBuckets()` (для многоминутных операций). Своих границ киты не заводят.
- Health-пробы — `healthkit.Probe{Name, Check}` с именем модуля (`<kit>`, `<kit>/<sub>`, `<kit>:<instance>`), регистрируются через `healthkit.ProvideProbe` в группу `healthkit.ProbesGroup`.
- Ошибки кода потребителя записываются в спан через `spanerr.Record(span, err, log)` под масками логгера, а не сырым `span.RecordError(err)`.
- Ждущий `OnStop` берёт две трети остатка бюджета остановки через `stopbudget.Share(ctx)`, а по исчерпании пишет `WARN` и возвращает `nil`, оставляя бюджет последующим хукам.
- Имена `fx`-групп — `<kit>.<thing>` (константа `<Thing>Group`), имена `fx.Module` — `<kit>`, `<kit>/<sub>` или `<kit>:<instance>`.

## Стиль и конвенции кода

- **`gofumpt` + `golangci-lint`** (`.golangci.yml`).
- **`fx-first` и единая форма API.** Кит с ресурсом отдаёт `Module` (у хранилищ — `pgstore.Module`, дополнительно `MigrateModule`, `FactoryModule`). Регистрация в группу — `Provide<Thing>(ctor, anns…)` и `Supply<Thing>(v)`; упорядоченные списки — одно значение графа (`httpkit.Middlewares`, `httpclient.Options`). Сигнатура конструктора — `(cfg, зависимости…, log, opts…)` (впереди только `ctx` и имя инстанса); функция над готовым объектом принимает его первым аргументом; `nil`-логгер заменяется на `logkit.Nop()`. Тестовые хелперы живут в `testkit/<name>test` (в самом ките допустимы только in-memory адаптеры двойного назначения, фейки `clockkit` и `pgkit.WithTestTx`).
- **Конфиг передаёт вызывающий код.** `Module` не читает ENV сам (`fx.Provide(<kit>.NewConfig)`). Каждый конфиг реализует `Validate() error` на value-приёмнике с сентинелом `<kit>.ErrConfig` и точным именем ENV-переменной в тексте ошибки (`TestKitConfigs_ValidateErrorNamesVariable`); `Validate` вызывается и в `New*Config`, и в конструкторах `New*`. Zero-value `Config` либо безопасен, либо отвергается `Validate`.
- **`envconfig`-теги — часть публичного API.** Порядок тегов: `envconfig`, затем `default`. Все конфиги читаются через `internal/envconf` и перечисляются в `internal/envconf/kits_test.go`.
- **Документация и язык.** Однострочный русский doc-comment обязателен на каждом экспорте (начинается с имени символа); комментарии внутри функций — только короткие пояснения WHY (`.claude/rules/comments.md`). Пользовательские ответы API (`httpkit/texts.go`, описания шаблонов `tzkit`) — на ясном русском языке; тексты логов и ошибок Go — на английском с префиксом кита (`errors.New("<kit>: …")`).
- **Минимум зависимостей.** Перед добавлением пакета проверяются `stdlib` и текущие зависимости `go.mod`; любая новая внешняя зависимость предварительно согласуется с владельцем.

## Дотошность и гигиена

- **Глубокое многошаговое мышление до действий:** краткость относится только к ответам человеку, никогда — к внутреннему размышлению (`thinking`); перед планом, правкой кита, миграцией и тестами прокручивать систему целиком, альтернативы, контрпримеры, гонки и крайние случаи до полной непротиворечивости.
- **Верификация реального поведения и граничных режимов:** не останавливаться на первой правдоподобной гипотезе или формальной компиляции. Проверять киты на живых контейнерах (`testcontainers`) под `-race` и в граничных режимах: холодный старт и битый конфиг, таймауты и отмена контекста (`ctx.Done()`), повторы и идемпотентность, конкурентный доступ, корректная остановка в пределах `stopbudget`.
- **Сверка сквозь слои до первопричины:** при расхождении или падении сверять контракт сквозь весь контур (код кита ↔ SQL-миграции/схема ↔ `envconfig`-теги и дефолты ↔ документация кита и корневая таблица ↔ тесты потребителя), устраняя первопричину, а не симптом.
- **Чистая архитектура без хвостов:** не оставлять мёртвый код, лишние обёртки, устаревшие опции и выполненные пункты планов/бэклога — при замене решения старый код и хвосты удаляются тем же коммитом; ручные правки в обход Git и гейта запрещены.
- **Чистота логов и уборка ресурсов:** проверять тестовые и фоновые прогоны на отсутствие тихих `WARN`/`ERROR`, лишних ретраев, утечек горутин и незакрытых соединений; гарантированно убирать за собой временные файлы, контейнеры и отработанные `git worktree` (в том числе при ошибке).

## Git-процесс

- **Conventional Commits:** `feat|fix|refactor|docs|test|chore` в формате `<type>(<scope>)?: <subject>` (scope строчными, subject ≤ 72 символов, breaking — `!` вместе с футером `BREAKING CHANGE:`; проверяется хуком `commit-msg`). Merge-коммиты запрещены.
- **Версионирование:** линейная история и аннотированные теги `vX.Y.Z` (секции `Breaking`, `Поведение`, `Изменения`, `Гейт`). Внутри `v1` breaking-изменения выходят в minor-релизе; patch содержит только обратно совместимые исправления.
- Коммит и `push` выполняются только по явному поручению пользователя; `pre-push` прогоняет полный `make check` в свежем `worktree`.

## Границы

### Делать всегда
- Перед сдачей задачи — зелёный `make check`; перед тегом — `make gate-clean`.
- Новый кит заводить через `/add-kit` с собственным `README.md`, строкой в `README.md § Киты` и записью в карте пакетов (`TestDocsNameEveryPackage`), а состав шагов гейта держать синхронным с `TestDocsListGateSteps`.
- При изменении конфигов, метрик или атрибутов спанов обновлять документацию кита и корневую таблицу `README.md § Конфигурация и многохостовые подключения` (`make envdoc-check`, `httpkit/signals_test.go`).
- Каждый багфикс сопровождать регрессионным тестом, каждый `Module` — тестом `fx.ValidateApp`, каждый источник миграций `pgkit.Source` — лесенкой `testkit.MigrationLadder` и стартовой проверкой `pgkit.CheckSchemaOnStart`.

### Сначала спросить пользователя
- Изменение конвенции бизнес-метрик (`bizmetric`, `biz_*`).
- Добавление новой зависимости в `go.mod`.
- Удаление кита или изменение его публичных границ.
- Любая правка, ослабляющая гейт (`Makefile`, `scripts/`, `.golangci.yml`, `.claude/settings.json`, `.claude/hooks/`).

### Не делать
- Тег `:latest` в примерах и тестах (`TestImageTagsArePinned`).
- Вызовы `fmt.Print*`, `log.*` или `slog.Default()` в коде китов в обход `logkit.Logger` (блокируется `forbidigo`).
- Продуктовую бизнес-логику конкретного сервиса внутри общей библиотеки.
- Вызовы `http.DefaultClient` без таймаута и `context.Background()` там, где доступен контекст запроса.
- Обход git-хуков и гейта (`--no-verify`, `git commit -n`, подмена `core.hooksPath`, правка хуков). Случайные обходы в сессии блокируют `permissions.deny` в `.claude/settings.json` и `.claude/hooks/guard-bash.sh`.

## Forward-only

Все тексты и комментарии в репозитории описывают только актуальное устройство без конструкций «было/стало» и исторических ремарок (`.claude/rules/forward-only.md`). История живёт в `git log` и аннотациях релизных тегов.
