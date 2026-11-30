# httpkit

HTTP-сервер на [huma/v2](https://github.com/danielgtaylor/huma) поверх
[chi](https://github.com/go-chi/chi) с готовой middleware-цепочкой и единым
контрактом ошибок. Один `Server` несёт `*chi.Mux` (транспорт) и `huma.API`
(типобезопасные операции + OpenAPI). Из коробки: `RequestID`, `ClientIP` (IP клиента в ctx —
`ClientIPFrom`, доверие прокси — `HTTP_TRUST_PROXY_HOPS`), `OTel`,
`AccessLog`, `Metrics`, `Recovery`, `SecurityHeaders`, `CORS`, `RateLimit`, опц. проверка
Origin (сервис называет cookie сессии — `httpkit.SessionCookies`: изменяющий запрос с ними
проходит только с `Origin` из `HTTP_CORS_ORIGINS`, иначе `403 ORIGIN_NOT_ALLOWED` до auth и
хендлера; вход — операция `httpkit.IssuesSession` — отказывает чужому `Origin` и без cookie), `MaxBody` (поднятый лимит операции поднимает и его), дедлайн запроса
(`HTTP_REQUEST_TIMEOUT`), HEAD на GET-маршрутах, опц. `Idempotency`, `HumaAuth`. Любой
ответ-ошибка — `APIError` (`application/problem+json`: `title`, `status`, `detail`,
машинный `code`, `request_id`, `errors[]` полей): хендлер, валидация, auth, неизвестный
маршрут и метод, лимиты, дедлайн, panic; тексты кита (`title`, `detail`, `errors[].message`) —
русские, для человека, который систему не строил; 5xx — без текста причины (она в логе с тем же
`request_id`), 429 — с `Retry-After`, 401 — с `WWW-Authenticate`; panic после начала
ответа обрывает соединение. В OpenAPI операции — коды её таблицы `ErrorMap.Declare` и ответы,
которые кит отдаёт сам, там, где он их отдаёт: 401 с `WWW-Authenticate`, `429 RATE_LIMITED` с
`Retry-After`, `503 REQUEST_TIMEOUT` дедлайна, `413 BODY_TOO_LARGE`, `403 ORIGIN_NOT_ALLOWED`
проверки Origin и ответы `Idempotency` (409, 422, 503 при `HTTP_IDEMPOTENCY_FAIL_CLOSED`). При схеме
безопасности в графе открытость операции явная — `Security` или `httpkit.Public`; дубли маршрутов (и маршрут мимо huma на
пути операции), забытая пометка и маршрут мимо huma — ошибка старта (`CheckRoutes`). `/health` и `/ready` (по пробам из
fx-группы `healthkit.probes`; panic пробы — проба `down`) регистрируются автоматически.
Остановка: `/ready` отвечает 503 на паузе дренажа (`HTTP_SHUTDOWN_DRAIN_DELAY`), запросы
дорабатывают `HTTP_SHUTDOWN_TIMEOUT`, на дедлайне их ctx отменяется, а соединения
закрываются — хукам после HTTP остаётся треть бюджета `fx.StopTimeout`. Подкоманда
проверки здоровья для образа без shell — `Healthcheck`. RED-метрики и server-span — по
умолчанию.

## Импорт

```go
import "git.stit.tech/stit-core/golibinfra/httpkit"
```

## Быстрый старт

`Module` провайдит `*Server` и `huma.API`, собирает цепочку из `Config`,
регистрирует `/health` + `/ready` и привязывает lifecycle: порт занимается
синхронно в `OnStart` (занятый адрес — ошибка старта), graceful shutdown в
`OnStop`, падение `Serve` гасит приложение. HTTP начинает слушать после `OnStart`
всех `fx.Module` графа и гасится до их `OnStop`, где бы `Module` ни стоял среди
модулей; условие — `Module` на верхнем уровне `fx.New`, а корневой `fx.Invoke`,
который строит зависимости (в том числе регистрирует роуты с хендлерами) или сам
вешает хук, — до него или внутри `fx.Module`. `Config` регистрирует caller.

```go
userErrors := httpkit.NewErrorMap(
    httpkit.ErrorRule{Err: ErrUserNotFound, Status: http.StatusNotFound, Code: "USER_NOT_FOUND", Detail: "Пользователь не найден. Проверьте, что он не удален."},
)

app := fx.New(
    logkit.Module, // logkit.Logger
    fx.Provide(logkit.NewConfig, logkit.NewRedactConfig, httpkit.NewConfig, pgkit.NewPoolConfig), // LOG_*, HTTP_* и PG_* из ENV
    pgkit.Module,                        // *pgkit.DB — её берёт проба
    healthkit.ProvideProbe(pgkit.Probe), // проба в /ready
    fx.Invoke(func(api huma.API) { // корневой Invoke — до httpkit.Module
        huma.Register(api, userErrors.Declare(huma.Operation{ // коды — в openapi.json
            OperationID: "getUser", Method: http.MethodGet, Path: "/users/{id}",
        }), func(ctx context.Context, in *GetUserInput) (*GetUserOutput, error) {
            u, err := svc.Get(ctx, in.ID)
            if err != nil {
                return nil, userErrors.Map(err) // несопоставленная → 500 без причины + лог
            }
            return &GetUserOutput{Body: u}, nil
        })
    }),
    httpkit.Module, // *Server + huma.API; HTTP стартует последним
)
app.Run()
```

Без fx — `NewServer`, ту же сборку зовёт `Module`: цепочка middleware кита из `Config`,
`HumaAuth` в `BindAPI` (схемы с extractor'ами — `WithSecuritySchemes`), невалидный `Config` — `ErrConfig`;
проверку старта `Module` делает `s.CheckRoutes()`:

```go
s, err := httpkit.NewServer(cfg, log, httpkit.WithSecuritySchemes(bearer)) // bearer — SecuritySchemeEntry с Extract
if err != nil {
    return err
}
api := s.BindAPI()
httpkit.RegisterHealth(api, cfg.ReadyProbeTimeout, log, pgkit.Probe(db))
huma.Register(api, httpkit.Public(huma.Operation{Method: http.MethodGet, Path: "/ping"}), handler) // при схеме — Security или Public
if err := s.CheckRoutes(); err != nil {
    return err
}
_ = s.Serve()
```

## Документация

- [docs/architecture.md](docs/architecture.md) — huma + chi, ленивый `BindAPI`,
  точки расширения, порядок middleware и почему он такой, wrapper ответа
  (`Flush`/`Hijack`), контракт ошибок, auth, проверка Origin, идемпотентность, health.
- [docs/configuration.md](docs/configuration.md) — справочник ENV: `Config`,
  `CORSConfig`, `RateLimitConfig`, `MaxBodyConfig`, `SecurityHeadersConfig`,
  `IdempotencyConfig`, правила `Validate`.
- [docs/observability.md](docs/observability.md) — метрики, labels, спаны, логи.
- [docs/usage.md](docs/usage.md) — рецепты: роуты, `ErrorMap`,
  идемпотентность, CORS/RateLimit за прокси, auth, сессия в cookie, свои middleware и
  `huma.Config`, readiness, SSE/WebSocket.
- [docs/testing.md](docs/testing.md) — `testkit/handlertest`, тесты middleware,
  метрик и fx-проводки.
