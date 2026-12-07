<div align="center">

# golibinfra

### Инфраструктурные Go-киты с наблюдаемостью из коробки

Общая Go-библиотека стандарта `stit-core`: аутентификация, Postgres, NATS/JetStream, Redis, S3-хранилище, HTTP/gRPC, аудит, фоновые задачи и ИИ-клиенты. Каждый ресурсный кит подключается независимо как `fx`-модуль с инструментацией OpenTelemetry по умолчанию; парная библиотека для Python-сервисов — [`pylibinfra`](https://github.com/stit-core/pylibinfra) с теми же именами китов, переменными окружения и метриками. Репозиторий оснащён мультиагентной обвязкой (`Claude Code, Codex, Antigravity`), строгим гейтом на живых контейнерах и стандартом инженерной дотошности и чистоты ресурсов.

[![License](https://img.shields.io/badge/license-Apache--2.0-2563eb)](LICENSE)
[![Часть stit](https://img.shields.io/badge/stit-открытые_шаблоны-6366f1)](https://github.com/stit-core)
[![Go](https://img.shields.io/badge/Go-1.26+-00ADD8)](#использование-в-проекте)
[![Observability](https://img.shields.io/badge/observability-OTel_by_default-8b5cf6)](#наблюдаемость-opentelemetry)

</div>

```go
import (
	"git.stit.tech/stit-core/golibinfra/healthkit"
	"git.stit.tech/stit-core/golibinfra/httpkit"
	"git.stit.tech/stit-core/golibinfra/pgkit"
	"git.stit.tech/stit-core/golibinfra/testkit"
)
```

## Место в проекте и подключение

В стандарте `stit-core` проект живёт в единой папке `~/git/<org>/`: корень проекта `<org>/harness` (из [`harness-template`](https://github.com/stit-core/harness-template)) объединяет вложенные папки репо, проектирование до кода ведётся в `strategy/` ([`business-strategy-template`](https://github.com/stit-core/business-strategy-template)), а сквозные программы и выкатку координирует хаб `infra/` ([`project-infra-template-compose`](https://github.com/stit-core/project-infra-template-compose)). Библиотека `golibinfra` не форкается: её подключают по тегу `vX.Y.Z` Go-сервисы на базе [`go-backend-template`](https://github.com/stit-core/go-backend-template), тогда как Python-сервисы и боты на [`telegram-bot-template`](https://github.com/stit-core/telegram-bot-template) используют парную [`pylibinfra`](https://github.com/stit-core/pylibinfra). Вместе с клиентскими поверхностями ([`spa-frontend-template`](https://github.com/stit-core/spa-frontend-template), [`seo-frontend-template`](https://github.com/stit-core/seo-frontend-template), [`mobile-template`](https://github.com/stit-core/mobile-template)) они образуют единый контур — см. канон [`docs/reference/ecosystem.md`](https://github.com/stit-core/project-infra-template-compose/blob/main/docs/reference/ecosystem.md), витрину [`stit-core`](https://github.com/stit-core) и живое приложение [`stit-core-app`](https://github.com/stit-core-app).

### Использование в проекте

Разработка ведётся в Gitea (`git.stit.tech/stit-core/golibinfra`), публичное зеркало — [`github.com/stit-core/golibinfra`](https://github.com/stit-core/golibinfra). Внутри контура `git.stit.tech` настройте `GOPRIVATE` и доступ по SSH-ключу (или HTTPS-токену `read:repository` в `~/.netrc` для CI):

```bash
go env -w GOPRIVATE='git.stit.tech/*'
git config --global url."git@git.stit.tech:".insteadOf "https://git.stit.tech/"

go get git.stit.tech/stit-core/golibinfra@vX.Y.Z
go mod tidy
```

Для CI без `ssh-agent`:

```bash
printf 'machine git.stit.tech\nlogin %s\npassword %s\n' "$USER" "$GITEA_TOKEN" >> ~/.netrc
chmod 600 ~/.netrc
```

Модуль требует Go ≥ 1.26.6 (при `GOTOOLCHAIN=auto` нужный тулчейн скачивается автоматически).

### Сборка вне контура stit (с GitHub)

Поскольку `module`-путь в `go.mod` зафиксирован как `git.stit.tech/stit-core/golibinfra`, для сборки внешнего проекта напрямую с публичного зеркала GitHub без правки импортов добавьте `replace` в `go.mod` потребителя:

```bash
go mod edit -replace git.stit.tech/stit-core/golibinfra=github.com/stit-core/golibinfra@vX.Y.Z
go mod tidy
```

## Принципы и гигиена

- **Никакой продуктовой специфики.** Доменные роли, сущности и бизнес-правила живут в сервис-репо; исключения — интеграционные SDK `hubkit` и `amocrmkit`.
- **Без скрытых зависимостей и `fx-first`.** Пакеты подключаются независимо: кит с ресурсом отдаёт `Module` (хранилища — в сабпакете `pgstore`), чистые утилиты (`ptrkit`, `mapkit`, `idkit`, `bizmetric`, `archkit`) и `healthkit` модуля не требуют. Конфиг передаёт вызывающий код (`NewConfig` + `Validate`), поэтому невалидное окружение роняет старт до приёма трафика.
- **Безопасные дефолты.** `Secure`-cookie, обязательный `aud` в SSO (`hubkit/sso`, `oidckit`), таймауты на каждом исходящем вызове, повторы только для идемпотентных операций, маскирование секретов и PII в логах, ошибках и спанах по умолчанию.
- **Инженерная дотошность и ресурсная гигиена.** Киты проверяются не формальными моками, а на живых контейнерах (`testcontainers`) под `-race` и в граничных режимах: холодный старт, отмена контекста, ретраи, конкурентный доступ и корректная остановка. Ждущие `OnStop`-хуки делят бюджет остановки через `internal/stopbudget` (оставляя треть последующим хукам без утечек горутин и соединений), а логи и фоновые циклы остаются чистыми от тихих `WARN`/`ERROR`.

### Наблюдаемость (OpenTelemetry)

Киты с вводом-выводом эмитят метрики и спаны через глобальные провайдеры (`internal/otelkit` поверх `otel.Meter`/`otel.Tracer`), а `logkit` пишет структурный лог в `stdout` и, при подключённом `telemetry`, в OTLP. Без зарегистрированного SDK инструменты работают как **no-op**. Инструменты создаются в конструкторе кита, а observable-колбэки (`pg_pool_*`, метрики очереди `outboxkit`) регистрируются в `OnStart` и снимаются в `OnStop`.

Собираемый пример графа приложения (проверяется тестом `readme_example_test.go`):

```go
fx.New(
  fx.Provide(
    telemetry.NewConfig, logkit.NewConfig, logkit.NewRedactConfig, httpkit.NewConfig,
    pgkit.NewPoolConfig, pgkit.NewMigrateRunnerConfig, natskit.NewConfig,
    cachekit.NewConfig, outboxkit.NewConfig, pgstore.NewConfig,
  ),
  telemetry.Module,     // OTLP-экспортёры; без него всё ниже — no-op
  logkit.Module,        // log_messages_total{level}, slog с trace_id в stdout + OTLP, маскирование секретов
  logkit.FxLogger,      // события fx — в локальный лог: ошибки ERROR, рутина DEBUG
  httpkit.Module,       // http_requests_total, http_request_duration_seconds, server-span
  pgkit.Module,         // pg_pool_*{role}, pg traces
  pgkit.MigrateModule,  // миграции группы pgkit.migrations под advisory-lock
  natskit.Module(""),   // nats_messages_*, nats_handle_duration_seconds, consumer-span
  pgstore.Module,       // репозиторий outbox'а, партиции и retention
  outboxkit.Module,     // outbox_*{instance}; без NATS_JETSTREAM_ENABLED=true старт падает
  cachekit.Module,      // cache_commands_total, cache_command_duration_seconds
  timerkit.Module,      // timer_job_runs_total, timer_job_duration_seconds, спан timerkit.job
  healthkit.ProvideProbe(pgkit.Probe),
  natskit.ProvideProbe(""),
  healthkit.ProvideProbe(cachekit.Probe),
)
```

Имена метрик следуют схеме `<kit_prefix>_<what>_<unit|total>` с конечными множествами значений меток (шаблон маршрута, хост, инстанс, результат). Гистограммы длительности измеряются в секундах по единым шкалам `otelkit.DurationBuckets` (`0.005 … 30`) и `otelkit.LongDurationBuckets` (`0.005 … 600`, используется `anthropickit`). Ключ ошибки в логах всех китов — `error`. Продуктовые метрики создаются через `bizmetric` с проверкой схемы `biz_<domain>_<event>_total|_seconds|<gauge>`:

```go
logins := bizmetric.Counter(meter, "auth", "login_attempts") // → biz_auth_login_attempts_total
logins.Add(ctx, 1, metric.WithAttributes(attribute.String("result", "ok")))
```

Точный перечень метрик, меток и спанов каждого пакета ведётся в его `README.md` (или `docs/observability.md`).

### Стабильность API

Экспортируемые типы, сигнатуры функций, а также поля и `envconfig`-теги публичных конфиг-структур китов входят в публичный контракт. Все `New*Config` и `config.Env` используют единый ридер `internal/envconf`:
- имя переменной берётся из тега `envconfig` (у именованных инстансов — `<PREFIX>_<тег>`, вложенные структуры — без тега);
- пустое значение (`KEY=`) трактуется как незаданная переменная и подставляет `default`, а явное пустое значение задаётся строкой `-`;
- невалидные числа, длительности или списки останавливают старт с `<kit>.ErrConfig` и именем переменной окружения;
- поддерживаются строки, `bool`, десятичные числа, `time.Duration`, срезы из них и типы с `Decode` / `UnmarshalText` (поля без тега допустимы только с `ignored:"true"`).

Полный список переменных описан в документации каждого кита и автоматически сверяется с кодом командой `make envdoc-check`.

## Киты

У каждого кита рядом с кодом лежит собственный `README.md` (назначение, быстрый старт, конфигурация, сигналы наблюдаемости, инварианты), а у крупных пакетов (`amocrmkit`, `anthropickit`, `authnkit`, `grpckit`, `httpkit`, `hubkit`, `natskit`, `outboxkit`, `pgkit`) — каталог `docs/`. Таблица ниже служит компактным индексом всех пакетов.

| Пакет | Ответственность |
|---|---|
| [`pgkit`](pgkit/) | Пул Postgres поверх `pgx`, `Transactor`, миграции с версией на источник и проверкой схемы на старте, опциональная read-replica и health-пробы. |
| [`storagekit`](storagekit/) | S3/MinIO-хранилище: `Storage`, `Presigner`, `URLBuilder`, in-memory адаптер и стартовая проверка бакета. |
| [`httpkit`](httpkit/) | HTTP-сервер на `huma`/`chi`: цепочка защитных и телеметрических middleware, `/health` и `/ready`, защита `Origin` для сессионных cookie, идемпотентность и контракт ошибок `APIError`/`ErrorMap`. |
| [`grpckit`](grpckit/) | gRPC-сервер с цепочкой интерсепторов (request-id, access-log, recovery, auth), OTel-статистикой и `grpc.health.v1` по пробам `healthkit`. |
| [`grpcclient`](grpcclient/) | gRPC-клиент с OTel-статистикой, access-log, сквозным `x-request-id`, дедлайном по умолчанию, TLS и Bearer-аутентификацией. |
| [`natskit`](natskit/) | Pub/sub поверх NATS и JetStream: типизированная JSON-публикация, подписки в жизненном цикле `fx`, ретраи с backoff, DLQ, backpressure и graceful drain. |
| [`httpclient`](httpclient/) | Исходящий HTTP-клиент: повторы идемпотентных запросов с учётом `Retry-After`, circuit breaker на хост, безопасная политика редиректов, OTel-спаны и чтение SSE. |
| [`amocrmkit`](amocrmkit/) | Транспортный клиент amoCRM: REST v4, amoJo Chat (HMAC-SHA1), Drive, координация обновления OAuth2-токенов и лимитер запросов на аккаунт. |
| [`anthropickit`](anthropickit/) | Клиент Anthropic API (`Complete`, `Stream`, `CountTokens`) с нормализованным расчётом `Usage`/`Cost` и `gen_ai.*`-атрибутами спанов. |
| [`cachekit`](cachekit/) | Клиент Redis ≥ 7.0 (`Cache`, JSON-хелперы, инвалидация по тегам, `IdempotencyStore` для `httpkit`) и совместимый по контракту `MemoryCache`. |
| [`healthkit`](healthkit/) | Именованные пробы готовности `Probe{Name, Check}` и группа `healthkit.ProbesGroup` для `/ready` в `httpkit` и health-loop в `grpckit`. |
| [`flagkit`](flagkit/) | Строгий разбор feature-флагов из `FEATURE_FLAGS` с fail-fast валидацией на старте. |
| [`timerkit`](timerkit/) | Периодические фоновые задачи (`timerkit.ProvideJob`) с джиттером, таймаутами, метриками и ожиданием завершения при остановке. |
| [`telemetry`](telemetry/) | Opt-in инициализация OTel SDK: провайдеры и OTLP HTTP-экспортёры трейсов, метрик и логов; без него инструментация китов работает в режиме no-op. |
| [`logkit`](logkit/) | Структурный логгер поверх `slog` (JSON/text в `stdout` + OTel log-bridge) со включённым по умолчанию маскированием PII/секретов и `trace_id`/`request_id` из контекста. |
| [`authnkit`](authnkit/) | Примитивы аутентификации и авторизации: Argon2id с ограниченной очередью, HS256 JWT с ротацией секрета, TOTP с защитой от повтора, одноразовые токены, refresh-сессии (`authnkit/session` + `pgstore`) и RBAC. |
| [`oidckit`](oidckit/) | OIDC BFF (Authorization Code + PKCE S256): верификация токенов через discovery/JWKS, маршруты входа и выхода, подписанная cookie-сессия и `StateStore` в Redis. |
| [`hubkit`](hubkit/) | SDK интеграции с хабом stit: верификация SSO-сессий (`sso`), выпуск токенов (`issuer`), HTTP-клиент (`client`), фоновая синхронизация (`sync`) и миграции проекций (`projection`, `hubclaims`). |
| [`bizmetric`](bizmetric/) | Конструкторы бизнес-метрик (`Counter`, `Histogram`, `Gauge`, `UpDownCounter`), принудительно проверяющие конвенцию имён `biz_<domain>_<event>_*`. |
| [`outboxkit`](outboxkit/) | Transactional outbox поверх Postgres и JetStream: режимы `batch` и `ordered`, управление партициями и сроком хранения, backoff, перевод сбойных сообщений в `dead` и `ReviveDead`. |
| [`auditkit`](auditkit/) | Журнал аудита (`Entry`/`Logger`) с валидацией полей, записью в текущей транзакции из контекста и опциональной очисткой старых записей (`RetentionModule`). |
| [`bruteforcekit`](bruteforcekit/) | Защита от перебора по паре `(subject, IP)` и глобально по `subject`: атомарный учёт попыток, возврат (`Refund`) и фоновая очистка истёкших блокировок. |
| [`clockkit`](clockkit/) | Интерфейс часов `Clock` и детерминированные фейки (`Fixed`, `Tickable`) для тестирования логики, зависящей от времени. |
| [`tzkit`](tzkit/) | Прикладное время: часовой пояс `Zone` (`APP_TZ`), типы `Day` и `WallTime` со схемами `huma`, `pgtype`-интеропом и точными границами суток при переводе стрелок. |
| [`ptrkit`](ptrkit/) | Обобщённые хелперы указателей: `Of`, `OmitZero`, `Deref`. |
| [`mapkit`](mapkit/) | Типобезопасные декодеры значений из `map[string]any` с поддержкой `json.Number` и проверкой границ числовых типов. |
| [`idkit`](idkit/) | Генерация сортируемых по времени идентификаторов UUID v7 (`NewV7`) и проверка канонического формата (`Validate`, `IsV7`). |
| [`archkit`](archkit/) | Автопроверка архитектурной раскладки сервиса (`internal/domain/<d>`, `internal/platform`, `pkg`, изоляция слоёв и собственных SQL-таблиц домена) вызовом `archkit.Check` из теста. |
| [`config`](config/) | Композиция источников переменных окружения (`Source`, `Load`, `Env`, `EnvPrefixed`) для корневого конфига приложения со сводной ошибкой валидации. |
| [`testkit`](testkit/) | Окружения `testcontainers` (`StartPostgres`, `StartNATS`, `StartRedis`, `StartMinIO`, общий режим `TESTKIT_SHARED`), проверка миграций `MigrationLadder` и тестовые сабпакеты `anthropictest`, `audittest`, `authntest`, `bruteforcetest`, `cachetest`, `grpctest`, `handlertest`, `hubtest`, `idempotencytest`, `logtest`, `metrictest`, `natstest`, `oidctest`, `outboxtest`, `pgtest`, `sessiontest`, `storagetest`. |

Внутренние служебные пакеты `internal/otelkit` (обёртки OTel и шкалы бакетов), `internal/envconf` (единый ридер ENV), `internal/requestid` (ключ request-id в контексте), `internal/spanerr` (запись ошибок потребителя в спан под масками логгера), `internal/stopbudget` (деление бюджета остановки `fx`), `internal/clientip` (IP клиента и свёртка IPv6), `internal/jwks` (кэш JWKS с троттлингом), `internal/httpdoer` (общий интерфейс `Doer`), `internal/redact` (очистка URL от секретов), `internal/jsonb` (ограничения Postgres JSONB), `internal/natsname` (валидация имён NATS), `internal/grpcstatus` (классификация кодов gRPC) и `internal/grpclogkit` (мост `grpclog` → `logkit`) наружу не экспортируются.

## Конфигурация и многохостовые подключения

Каждый кит читает адрес своей зависимости из собственной переменной окружения: разное значение означает отдельный хост, поэтому Postgres, NATS, Redis и объектное хранилище разносятся по серверам без правки кода (топологию и отказоустойчивость ведёт хаб `<org>/infra`). Полноту таблицы и совпадение дефолтов с кодом всех китов проверяет `make envdoc-check`.

### Инфраструктура

| Env | Кит | Дефолт | Назначение |
|---|---|---|---|
| `PG_DSN` | `pgkit` | — (обязателен) | Основной Postgres; таймаут подключения на старте — `PG_CONNECT_TIMEOUT` (`10s`) |
| `PG_REPLICA_DSN` | `pgkit` | — (опц.) | Read-replica Postgres (`ReadWriteDB`); пусто — реплика не используется |
| `NATS_URL` | `natskit` | `nats://localhost:4222` | NATS / JetStream; учётные данные в URL маскируются в логах и ошибках |
| `REDIS_URL` | `cachekit` | `redis://localhost:6379/0` | Redis ≥ 7.0 (кэш, идемпотентность, сессии); проверку версии снимает `REDIS_SKIP_VERSION_CHECK=true` |
| `STORAGE_S3_ENDPOINT` | `storagekit` | — (обязателен) | S3 / MinIO: `host[:port]` (TLS) или `scheme://host[:port]`, без TLS — только `http://` |
| `STORAGE_PUBLIC_BASE_URL` | `storagekit` | — (опц.) | Базовый URL публичных ссылок (CDN или хост бакета); пусто — относительный `/<bucket>/<key>` |
| `OTEL_EXPORTER_OTLP_ENDPOINT` | `telemetry` | `http://localhost:4318` | OTLP HTTP-коллектор; токен — `OTEL_TOKEN` (по `http://` вне loopback требует `OTEL_ALLOW_INSECURE_TOKEN=true`) |
| `OTEL_SDK_DISABLED` | `telemetry` | `false` | Выключатель OTel SDK: `true` переводит провайдеры в no-op без запуска экспортёров |

### Адреса самого сервиса

| Env | Кит | Дефолт | Назначение |
|---|---|---|---|
| `HTTP_ADDR` | `httpkit` | `:8080` | Адрес HTTP-сервера (`:0` — свободный порт ОС, `Server.Addr()`) |
| `GRPC_ADDR` | `grpckit` | `:9090` | Адрес gRPC-сервера (HTTP/2) |
| `GRPC_CLIENT_TARGET` | `grpcclient` | — (обязателен) | Адрес целевого gRPC-сервиса (`GRPC_CLIENT_TIMEOUT` = `10s`; токен по plaintext требует `GRPC_CLIENT_ALLOW_INSECURE_TOKEN=true`) |

### Внешние API и SSO

| Env | Кит | Дефолт | Назначение |
|---|---|---|---|
| `ANTHROPIC_BASE_URL` | `anthropickit` | `https://api.anthropic.com` | Хост Anthropic API; ключ — `ANTHROPIC_API_KEY` |
| `HUB_BASE_URL` | `hubkit/client` | — (обязателен) | Базовый URL API хаба (`company-backend`); межсервисный токен — `HUB_SERVICE_TOKEN` |
| `HUB_EMPLOYEE_BASE_URL` | `hubkit/client` | — (опц.) | Отдельный хост `employee-backend`, если вынесен |
| `HUB_TAG_BASE_URL` | `hubkit/client` | — (опц.) | Отдельный хост `tag-backend`, если вынесен |
| `HUB_SSO_JWKS_URL` | `hubkit/sso` | — (обязателен) | JWKS контура сотрудников; требует `HUB_SSO_AUDIENCE` |
| `HUB_SSO_LOGIN_URL` | `hubkit/sso` | `https://id.stit.tech/auth/login` | URL входа неаутентифицированного сотрудника |
| `HUB_SSO_CUSTOMER_JWKS_URL` | `hubkit/sso` | — (опц.) | JWKS контура заказчиков (при включении обязателен `HUB_SSO_CUSTOMER_AUDIENCE`) |
| `HUB_SSO_CUSTOMER_LOGIN_URL` | `hubkit/sso` | `https://hub.stit.tech/customer/login` | URL входа для контура заказчиков |
| `OIDC_ISSUER` | `oidckit` | — (обязателен) | OIDC-провайдер (discovery, token endpoint, JWKS) |
| `OIDC_REDIRECT_URL` | `oidckit` | — (обязателен) | Зарегистрированный у провайдера абсолютный callback-URL |
| `OIDC_POST_LOGIN_URL` | `oidckit` | `/` | Локальный путь редиректа после успешного входа |

У `outboxkit` собственного эндпоинта нет: таблица outbox разделяет базу `PG_DSN`, чтобы события записывались атомарно в одной транзакции с доменными данными.

## Команды, гейты и релиз

```bash
make tools        # установить пиненные версии golangci-lint, govulncheck и apidiff
make hooks        # включить git-хуки scripts/git-hooks (commit-msg и pre-push)
make check        # hooks-check + fmt-check + vet + lint + test-full + build + tidy-check + govulncheck + envdoc-check + plan-check
make test-full    # unit + integration (testcontainers: Postgres/NATS/Redis/MinIO) с -race; без Docker — отказ
make test         # быстрый цикл unit-тестов (-short -race) без контейнеров
make gate-clean   # прогон make check в чистом worktree от HEAD с холодным кешем линтера (перед релизом)
make release-diff PREV=vX.Y.Z  # дифф публичного API (apidiff), переменных окружения, дефолтов и имён метрик
```

Дополнительные цели вне основного гейта: `make coverage`, `make bench`, `make fuzz` (`FUZZTIME=10s`), `make test-timing`.

Гейт `make check` всегда проверяет `./...` на тулчейне не старше директивы `toolchain` в `go.mod`, сверяет версии `golangci-lint` и `govulncheck` с пинами `Makefile`, валидирует `.golangci.yml` по эталону `scripts/linters.txt` и отвергает флаги/переменные окружения, способные ослабить прогон. Хук `pre-push` повторяет `make gate-clean` для каждого отправляемого коммита в изолированном `worktree`, а от случайного обхода хуков в агентской сессии защищают `.claude/settings.json` и `.claude/hooks/guard-bash.sh` (покрыты тестами в `scripts/gate_test.go`).

### Локальная разработка

При одновременной отладке кита и сервиса в соседней рабочей копии используйте локальный `replace` в `go.mod` сервиса (не коммитить; перед слиянием убрать и поднять версию по тегу):

```go
replace git.stit.tech/stit-core/golibinfra => ../golibinfra
```

### Версионирование

Версии оформляются аннотированными git-тегами `vX.Y.Z`:
- **minor** — новая функциональность и breaking-изменения (пока библиотека развивается синхронно с потребителями внутри `stit-core`, несовместимые правки выходят в minor-релизе с `!` в коммите и пошаговой миграцией в секции `Breaking` аннотации тега);
- **patch** — исправления без смены публичных сигнатур, дефолтов, имён метрик и `envconfig`-тегов;
- **major** — смена `module`-пути (`/vN`), зарезервирована на случай раздельного цикла обновлений.

Выпуск версии ведёт скилл `/release` (`make gate-clean` → `make release-diff PREV=<прошлый тег>` → аннотированный тег с секциями `Breaking`, `Поведение`, `Изменения`, `Гейт` → `git push`), после чего потребители обновляются командой `go get git.stit.tech/stit-core/golibinfra@vX.Y.Z && go mod tidy`.

Лицензия — **Apache-2.0** (см. [`LICENSE`](LICENSE)). Вопросы по стандарту и шаблонам — [витрина `stit-core`](https://github.com/stit-core) и Telegram [`@gommgo`](https://t.me/gommgo).
