# httpkit — архитектура

## Два слоя: chi + huma

`Server` несёт оба слоя:

- **`*chi.Mux`** (`Router()`) — транспорт: маршрутизация, точка крепления
  net/http-middleware (`router.Use`).
- **`huma.API`** (`API()`/`BindAPI()`) — типобезопасные операции с
  автогенерацией OpenAPI и валидацией ввода/вывода. Поверх chi через
  `humachi.New`.

Бизнес-роуты регистрируются на `huma.API` (`huma.Get`/`huma.Register`),
инфраструктурные middleware — на `*chi.Mux`. Auth-middleware живёт на уровне
huma (`api.UseMiddleware`), потому что ему нужен доступ к `Operation().Security`.

`*http.Server` собирается в `NewServer` из `Config` (`Addr`, `ReadTimeout`,
`ReadHeaderTimeout`, `WriteTimeout`, `IdleTimeout`); handler — chi router.
`ErrorLog` сервера направлен в `logkit` (логгер `NewServer`), поэтому ошибки
net/http (`TLS handshake error`, `Accept error`) идут в тот же sink, что и
остальные логи сервиса.

## Старт и остановка

`Listen()` занимает порт синхронно и идемпотентно; `Serve()` обслуживает
соединения до `Stop(ctx)` (graceful `Shutdown`). `Module` вызывает `Listen` в
`OnStart` — занятый порт или невалидный адрес валят старт приложения, а не
превращаются в строку лога при уже «запущенном» fx-графе; фактический адрес
пишется в лог (`http server listening`, важно при `HTTP_ADDR=:0`). Ошибка
`Serve` после старта гасит приложение через `fx.Shutdowner`: процесс с мёртвым
listener'ом не должен выглядеть живым. `Addr()` отдаёт фактический адрес.

### Порядок хуков

fx выполняет `OnStart` в порядке добавления хуков, `OnStop` — в обратном; хук
добавляет конструктор или Invoke, который первым построил зависимость. `Module` —
это `fx.Module("httpkit", …)` и `fx.Invoke`, который вешает хук сервера на уровне,
куда включён `Module`, а fx выполняет Invoke всех `fx.Module` раньше Invoke их
уровня. Когда добавляется хук сервера, хуки пула, шины, кэша и доменов уже в
списке: HTTP начинает слушать после их `OnStart` и перестаёт принимать запросы до
их `OnStop`, поэтому запрос в полёте на остановке дорабатывает при живых
ресурсах. Остановка HTTP берёт не больше двух третей остатка бюджета
`fx.StopTimeout`: на дедлайне ctx хендлеров отменяется, а соединения закрываются,
и хуки после HTTP получают свою треть (порядок остановки — [configuration.md §
Остановка](configuration.md#остановка)). Место `Module` среди модулей не важно,
два условия:

- `Module` — на верхнем уровне `fx.New`: внутри чужого `fx.Module` Invoke сервера
  выполнится раньше Invoke соседних модулей;
- корневой `fx.Invoke`, который строит зависимости с хуком или вешает хук сам
  (`lc.Append` воркера), стоит до `Module` или живёт внутри `fx.Module`: Invoke
  одного уровня идут в порядке опций. Это касается и регистрации роутов:
  зависимость с хуком, которую первыми берут хендлеры (клиент внешнего API),
  строит Invoke регистрации — после `Module` её хук встал бы после хука сервера.

## Ленивый BindAPI — порядок имеет значение

`huma.API` создаётся не в `NewServer`, а лениво в `BindAPI()`: `humachi.New`
сразу регистрирует `/openapi.json` и `/docs`, после чего chi запрещает
`router.Use(...)`. Контракт:

1. `NewServer(cfg, log, opts...)` — проверка `Config` и схем, router + `*http.Server`, цепочка кита
   (таблица ниже) и middleware из `WithMiddleware` внутри неё. Эту же функцию зовёт `Module`.
2. `router.Use(middleware...)` — до `BindAPI` можно добавить ещё middleware внутрь цепочки.
3. `BindAPI()` — создаёт `huma.API` и ставит лимит тела операции и `HumaAuth` первыми
   huma-middleware.
4. `huma.Register` / `huma.Get`; `api.UseMiddleware(...)` для huma-уровня.

`BindAPI` идемпотентен и безопасен из нескольких горутин, `API()` — алиас. `Module` соблюдает
порядок сам.

### Точки расширения

- `WithSecuritySchemes(entries...)` / `ProvideSecurityScheme(ctor)` (fx-группа
  `httpkit.security_scheme`) — `components.securitySchemes`; дефолтных схем httpkit не
  выставляет.
- `WithMiddleware(mw...)` / значение `httpkit.Middlewares` в графе — chi-middleware
  потребителя в порядке слайса (первый — внешний); в `Module` они встают
  **внутрь** цепочки кита, поэтому их panic ловит `Recovery`, а их ответы попадают
  в метрики и access-log. Значение одно на граф: зависимые middleware (аудит после
  tenant) упорядочивает приложение, а не порядок сборки графа.
- `WithHumaConfig(fn)` / значение `httpkit.HumaConfigs` в графе — правки
  `huma.Config` до создания API (`Servers`, `DocsRenderer`, `Transformers`, свои
  `OnAddOperation`) в порядке слайса, после правок кита: хук потребителя видит
  операцию, которую кит уже поправил (лимит тела). Описание ошибок (коды `Declare` и
  ответы кита — § Контракт ошибок) кит ставит последним хуком — оно видит и
  `Security`, и лимит тела, выставленные хуком потребителя. Правки хуков исполняет и хендлер
  операции, в том числе из группы huma (§ Аутентификация).
- `WithPublicRoutes(paths...)` / значение `httpkit.PublicRoutes` в графе — пути chi
  маршрутов мимо `huma.Register`, открытых без аутентификации (§ Аутентификация).
- `WithSessionCookies(names...)` / значение `httpkit.SessionCookies` в графе — cookie сессии
  сервиса: изменяющий запрос с ними проходит только с `Origin` из `HTTP_CORS_ORIGINS`
  (§ Проверка Origin).
- `HTTP_DOCS_ENABLED=true` — `/docs`, `/openapi.*` и `/schemas/*` (по умолчанию их нет: это карта
  всех операций без аутентификации).

## Конвейер middleware и порядок

chi применяет middleware в порядке регистрации: первый в списке — внешний,
запрос идёт сверху вниз, ответ — снизу вверх.

| # | Middleware | Условие | Зачем именно здесь |
|---|---|---|---|
| 1 | `RequestID` | всегда | `X-Request-ID` в ctx до всего остального: он попадает в каждую строку лога и в атрибут спана |
| 2 | `ClientIP` | всегда | IP клиента в ctx (`ClientIPFrom`, `HTTP_TRUST_PROXY_HOPS`) до спана: ключ лимитера, `client.address`, аудит и антибрутфорс видят один адрес; `r.WithContext` выше `OTel` не трогает объект запроса otelhttp |
| 3 | `OTel` | всегда | server-span; всё ниже работает внутри спана, поэтому `trace_id` есть в access-log и panic-log. `traceparent` клиента — ссылка на спане нового корня, baggage не читается (клиент не выбирает trace_id и сэмплирование); `HTTP_TRUST_TRACE_CONTEXT=true` за доверенным краем — спан продолжает трассу клиента. Без SDK-провайдера трасс (`OTEL_SDK_DISABLED=true`) спана нет: контекст клиента без доверия дальше `OTel` не идёт, с доверием — идёт как пришёл, и `trace_id` в логах есть только у такого запроса |
| 4 | `AccessLog` | всегда | строка на запрос с `route`, `status`, `bytes`, `duration_ms` |
| 5 | `Metrics` | всегда | RED на chi route-pattern; имя спана и `client.address`; ниже него — всё, что может ответить клиенту |
| 6 | `Recovery` | всегда | ловит panic из всего, что ниже: 500 + `http_panics_total`; после записанного заголовка — обрыв соединения (`http.ErrAbortHandler`): усечённый ответ не выглядит полным; свой `http.ErrAbortHandler` хендлера пробрасывает |
| 7 | `SecurityHeaders` | всегда | заголовки на любой ответ, включая 429 и 413 |
| 8 | `CORS` | если `CORS.Origins` не пуст | preflight отвечает 204 до лимитера и тела |
| 9 | `RateLimit` | если `RateLimit.RPS > 0` | bucket на клиента (IPv6 — по `/64`); дешёвый отказ до тяжёлой работы |
| 10 | проверка Origin | если есть `SessionCookies` | изменяющий запрос с cookie сессии без `Origin` из `HTTP_CORS_ORIGINS` — `403 ORIGIN_NOT_ALLOWED` до тела, `HumaAuth` и хендлера; после лимитера — отказ расходует bucket клиента (§ Проверка Origin) |
| 11 | `MaxBody` | если `MaxBody.MaxBytes > 0` | `MaxBytesReader` до чтения тела хендлером; лимит фиксируется на первом чтении — операция huma ставит свой `MaxBodyBytes` |
| 12 | дедлайн запроса | если `RequestTimeout > 0`; GET-поток (операция SSE, upgrade мимо huma) — без него | ctx с дедлайном и `503 REQUEST_TIMEOUT` за не начатый к нему ответ, запись хендлера после него отбрасывается; над `Idempotency` — она видит ответ хендлера и держит резерв до его возврата ([configuration.md § Дедлайн запроса](configuration.md#дедлайн-запроса)) |
| 13 | HEAD как GET | всегда | HEAD без своего маршрута идёт в GET-маршрут (RFC 9110 §9.1), тело net/http не отправляет |
| 14 | middleware потребителя | `WithMiddleware`, в графе — значение `httpkit.Middlewares` | ближе всего к хендлеру, в порядке слайса |

Лимит тела операции, `HumaAuth` и `Idempotency` (если есть `IdempotencyStore`) — отдельный
слой на `huma.API`, в этом порядке, до middleware huma потребителя: идемпотентность знает
операцию и субъекта. Между ним и цепочкой, на маршруте операции, — проверка Origin операции
`IssuesSession` (§ Проверка Origin): после маршрутизации и middleware потребителя, до тела и
`HumaAuth`.

Почему так: `RequestID`, `ClientIP` и `OTel` — первыми, чтобы контекст запроса был полным у
всех остальных. `AccessLog` и `Metrics` — **над** `Recovery`, `CORS`,
`RateLimit` и проверкой Origin: иначе panic-запросы (самые тяжёлые 500-е), 429, 403 и
preflight отвечали бы выше них и не попадали ни в `http_requests_total`, ни в access-log.
Обе записи сделаны через `defer`, поэтому запрос учитывается и когда снизу
прилетела panic. Дальше — от дешёвого отказа к дорогой работе: заголовки,
preflight, лимитер, проверка Origin, лимит тела, идемпотентность.

### Зависимости через fx

- `logkit.Logger` — обязателен (`Recovery`, `AccessLog`, `HumaAuth`, `/ready`,
  причины 5xx, `ErrorLog`).
- `IdempotencyStore` (`optional`) — есть в графе → `Idempotency` с
  `Config.Idempotency` (`HTTP_IDEMPOTENCY_*`) в цепочке huma после `HumaAuth`.
- `[]SecuritySchemeEntry` (группа `httpkit.security_scheme`) → OpenAPI и extractor'ы
  `HumaAuth` (`Extract`; у схемы операции его нет — старт падает с `ErrAuthNotConfigured`). Дубль имени и
  схема без `Name` или `Scheme` — ошибка сборки графа (`ErrConfig`): из группы значения
  приходят в случайном порядке, и в OpenAPI попала бы случайная из двух.
- `Middlewares` (`optional`) → цепочка в порядке слайса.
- `HumaConfigs` (`optional`) → правки huma в порядке слайса.
- `PublicRoutes` (`optional`) → открытые маршруты мимо `huma.Register`.
- `SessionCookies` (`optional`) → проверка Origin; имя, которого не бывает у cookie, — ошибка
  сборки графа (`ErrConfig`), а без адреса в `HTTP_CORS_ORIGINS` — ошибка старта (§ Проверка Origin).
- `[]healthkit.Probe` (группа `healthkit.probes`) → `/ready`; две пробы с одним именем —
  ошибка сборки графа (`ErrConfig`). Тип именованный:
  `httpkit.Probe` — alias `healthkit.Probe`, а `pgkit.Probe`, `natskit.Probe`,
  `cachekit.Probe` возвращают его же. Регистрация — `healthkit.ProvideProbe(ctor)`.

## Wrapper ответа

Все middleware оборачивают `http.ResponseWriter` одним типом: он считает статус
и байты, повторный `WriteHeader` игнорирует, реализует `Unwrap()` для
`http.ResponseController`, `Flush()` для SSE/chunked и `Hijack()` для
WebSocket-upgrade. Повторное оборачивание того же writer'а не создаёт новый слой.

## RequestID

Принимает `X-Request-ID` клиента только печатным ASCII без пробелов длиной до
128 байт (id попадает в каждую строку лога), иначе генерирует UUIDv7
(`idkit.NewV7`). Ключ ctx — `internal/requestid`, общий с `httpclient`
(прокидывает заголовок дальше) и `grpckit` (интерсептор пишет тот же ключ).
`init()` регистрирует `logkit.RegisterAttr`: любой ctx-scoped лог-вызов получает
`request_id` автоматически.

## Контракт ошибок

Любой ответ-ошибка сервера — `APIError` с `Content-Type: application/problem+json`
(RFC 9457):

```json
{"title":"Данные не прошли проверку","status":422,
 "detail":"Данные не прошли проверку. Исправьте указанные поля и повторите запрос.",
 "code":"VALIDATION_FAILED","request_id":"01a0…","errors":[
   {"location":"body.password","code":"INVALID","message":"число знаков: не меньше 12"}]}
```

- **Язык.** `title`, `detail` и `errors[].message` кита — русские, для человека, который систему не
  строил (`texts.go`; правило — `CLAUDE.md` § Стиль и конвенции кода). `title` — по статусу (`400 Запрос составлен
  неверно`, `404 Не найдено`, `422 Данные не прошли проверку`, `500 Ошибка в работе системы`); статус вне
  таблицы — по классу (`Запрос не выполнен`, `Ошибка в работе системы`), вне 400–599 — текст net/http.
  Сообщения huma (`validation.Msg*` и разбор параметров и тела) переводит таблица `fieldTexts`: шаблон
  huma → русский текст с подстановкой значений, шаблон берётся из самой huma, и тест
  `TestFieldTexts_CoverEveryHumaMessage` называет сообщение, которого в таблице нет после обновления
  huma. Текст потребителя (`Detail` правила `ErrorMap`, `huma.Error4xx("…")`, `Resolve`, `patternDescription`
  схемы — huma подставляет его в «значение должно соответствовать: …») кит не трогает: потребитель пишет его
  по тому же правилу. `code`, статус и форма тела от языка не зависят.

- `code` — стабильный машинный код: свой у операции (`404 USER_NOT_FOUND`) или
  общий кита по статусу — `400 BAD_REQUEST`, `401 UNAUTHORIZED`, `404 NOT_FOUND`,
  `405 METHOD_NOT_ALLOWED`, `413 BODY_TOO_LARGE`, `422 VALIDATION_FAILED`,
  `429 RATE_LIMITED`, `500 INTERNAL`, `503 UNAVAILABLE`, `503 REQUEST_TIMEOUT` (дедлайн
  запроса; прочие статусы — текст статуса: `502 BAD_GATEWAY`).
- `request_id` равен `X-Request-ID` ответа и полю `request_id` строк лога запроса.
- Других полей нет: `$schema` в теле и `Link` в ответе huma не ставит — его link-трансформер
  снят (ссылка строилась бы из `X-Forwarded-Host` клиента и без docs вела бы в 404).
- `errors[]` — ошибки мест запроса `{location, code, message}`: у валидации huma
  (`code` — `INVALID`) и у `422 IDEMPOTENCY_KEY_REUSED` (`header.Idempotency-Key`).
  Значение поля клиенту не возвращается: в нём бывает пароль. Сообщения huma,
  которые цитируют ввод, по-русски его не несут — форматы (email, uri, uuid,
  regex, duration: `нужен адрес электронной почты, например name@example.com`)
  и ошибка `UnmarshalText` параметра (`значение указано неверно`); синтаксис JSON
  тела — без символа, на котором разбор остановился. Исключение — ошибку
  `UnmarshalText`/`UnmarshalJSON` типа поля, которую ловит не схема, а разбор
  тела (`netip.Prefix`), huma отдаёт как есть. Строковое поле, где бывает
  пароль, проверяет схема, а не декодер. Имена из запроса возвращаются: `location`
  называет его ключ, и лишний тоже (`body.<ключ>`, `лишнее поле: такого поля в запросе
  нет`), а `415` — его `Content-Type` (`формат данных не поддерживается: …`).
- 5xx, собранная китом, — только `title`, `status`, `code` и `request_id`: текст
  причины и `detail` уходят в лог строкой `handler error` (`operation`, `status`,
  `code`, `error`).
- `Retry-After` в секундах (вверх) — из метода `RetryAfter() time.Duration` в
  цепочке причины; у 429 — не меньше секунды, даже без такой причины. Свой
  `Retry-After` хендлера (`huma.ErrorWithHeaders`) кит не перетирает.

Откуда берётся форма:

- **Ошибки huma.** Импорт `httpkit` в `init()` подменяет `huma.NewError` и
  `huma.NewErrorWithContext`: валидация, 5xx хендлера и `huma.Error4xx/5xx` —
  тоже `APIError`, во всём процессе, включая `humatest` в тестах потребителя.
  Нейтрализация 5xx не зависит от `Server` и опций.
- **Ответы huma.** Transformer сервера (`BindAPI`) видит каждое тело до записи
  статуса: ставит `request_id` и `Retry-After` в копию ошибки (общий
  package-level `APIError` не мутируется) и пишет причину 5xx в логгер
  `NewServer` (с `logkit.Nop()` причина теряется).
- **Ответы мимо huma** — `Recovery` (500), `RateLimit` (429), проверка Origin (403),
  `Idempotency`, `HumaAuth` и маршрутизатор: неизвестный путь — `404 NOT_FOUND`, метод —
  `405 METHOD_NOT_ALLOWED` с `Allow`. Их пишет кит сам той же формой.

`APIError` реализует `error`, `huma.StatusError` и `huma.ContentTypeFilter`;
`huma.ErrorWithHeaders` дописывает к нему заголовки. Конструкторы —
`Error(code, status, detail)` и хелперы `BadRequest`…`Internal`, `Unavailable`.

Доменные ошибки переводит `ErrorMap` — одна таблица правил `ErrorRule` на домен
или операцию (`NewErrorMap` отвергает сломанную таблицу паникой): `Map` в
хендлере, `Declare` при регистрации операции (статусы — в `op.Errors`, коды — в
`op.Metadata`, откуда `OnAddOperation` сервера переносит их в описание ответа
статуса), `Unmapped` — в тесте полноты. `Map` сохраняет доменную ошибку причиной
`APIError`: из неё берётся `Retry-After`.

Ответы, которые кит отдаёт сам, операция объявляет в OpenAPI сама — там и тогда, где он их
отдаёт; коды того же статуса из `Declare` идут первыми, код кита — после них и без повтора:

- `401 UNAUTHORIZED` (`HumaAuth`) — у операции huma с обязательной аутентификацией: `Security`
  без пустой альтернативы, в том числе выставленный хуком потребителя; коды 401 из `Declare` —
  свои коды extractor'а — в тот же ответ. Заголовок `WWW-Authenticate` — вызов схем операции
  (он же — пример в OpenAPI), необязательный: свой 401 хендлера его не несёт. При
  необязательной аутентификации (`{}`) и у маршрута мимо huma 401 кит не отдаёт.
- `403 ORIGIN_NOT_ALLOWED` (проверка Origin) при `SessionCookies` — у каждой операции
  изменяющего метода (не `GET`, `HEAD`, `OPTIONS`, `TRACE`), и у описанной в OpenAPI мимо
  `huma.Register`: проверка стоит в цепочке кита, а cookie браузер прикладывает к запросу любого
  пути (§ Проверка Origin); коды 403 из `Declare` (`FORBIDDEN` домена) — в тот же ответ, первыми.
- `429 RATE_LIMITED` (`RateLimit`) при `HTTP_RATE_LIMIT_RPS > 0` — у каждой операции, и у
  `/health`, `/ready`, и у описанной в OpenAPI мимо `huma.Register`. У любого 429 операции —
  обязательный `Retry-After` (целые секунды, от 1): кит ставит его на каждый ответ 429.
- `503 REQUEST_TIMEOUT` (дедлайн запроса) при `HTTP_REQUEST_TIMEOUT > 0` — у каждой операции,
  кроме потока SSE (ответ `text/event-stream`); у ответа операции со своим телом того же статуса
  (503 `/ready`, § Health / readiness) `APIError` описан рядом с ним.
- `413 BODY_TOO_LARGE` — у операции huma с телом при лимите тела (`MaxBodyBytes > 0`); у операции
  группы huma с префиксом — и при лимите, с которым тело читает сама huma
  ([configuration.md § MaxBodyConfig](configuration.md#maxbodyconfig)). У multipart-формы
  превышение — `422 VALIDATION_FAILED`: форму huma разбирает сама; у маршрута мимо huma на
  превышение отвечает его хендлер (`IsMaxBodyError`).
- Ответы `Idempotency` — при `IdempotencyStore` в графе у операции huma `POST`, `PUT` или `PATCH` со
  схемой в `Security` (субъекта ключа кладёт extractor схемы, § Идемпотентность): `409
  IDEMPOTENCY_IN_PROGRESS`, `422 IDEMPOTENCY_KEY_REUSED` и при `HTTP_IDEMPOTENCY_FAIL_CLOSED=true`
  — `503 IDEMPOTENCY_UNAVAILABLE`. Заголовок ключа кит в OpenAPI не описывает: операция, которой
  клиент шлёт ключ, объявляет его своим входом (`header:"Idempotency-Key"`). Схема в `Security` —
  статическая замена условия «субъект в ctx», и у неё два края. Схема, extractor которой субъекта не
  кладёт, получает эти ответы в контракте, а дедупликации у неё нет: её extractor кладёт субъекта
  (`ContextWithSubject` — условие подключения store). Субъект, которого кладёт middleware потребителя
  (`WithMiddleware`), включает дедупликацию и у публичной операции, а ответов в контракте у неё нет:
  их объявляет таблица операции, как свой лимитер — свой 429 (ниже).

`503 AUTH_UNAVAILABLE` отдаёт не каждая схема, а extractor, который знает недоступный бэкенд
(JWKS, хаб): его объявляет владелец схемы правилом таблицы операций схемы —
`ErrorRule{Err: httpkit.ErrAuthUnavailable, Status: 503, Code: "AUTH_UNAVAILABLE"}`. Так же
свой лимитер потребителя (`RateLimit` на части путей) объявляет свой 429: при включённом
лимитере сервера код не повторится, а при выключенном 429 в контракте останется.

Вне контракта — ответы самого `net/http` на битый протокол (400, 431): их пишет
`http.Server` до цепочки. Повтор с `Idempotency-Key` воспроизводит тело оригинала
целиком, с его `request_id`: строки лога ответа — у исходного запроса.

## Аутентификация

`HumaAuth(schemes, log)` проверяет операции с непустым `Operation().Security` extractor'ами их
схем (`SecuritySchemeEntry.Extract`): операция открыта, если прошла одна из её альтернатив
целиком — каждая схема альтернативы, в порядке имён, и личность в ctx — от неё; Bearer не
открывает операцию под `AdminKey`. Пустая альтернатива (`Security: [{bearer}, {}]`) открывает
операцию и без credentials — необязательная аутентификация OpenAPI; она идёт последней, где
бы ни стояла: прошедшие схему credentials дают личность, отказ бэкенда схемы — 503, остальное —
запрос без личности. Чтобы забытый `Security` не открывал операцию молча, открытость явная:
когда в `components.securitySchemes` есть схема, у каждой операции — `Security` со схемой из
`components` или пометка `httpkit.Public(op)` (в `Operation.Metadata`); пустой `Security`
публичным не считается, а `Security` из одних `{}` — ошибка старта: открытая операция —
только `Public`. Так сделаны `/health` и `/ready`. Без схем в графе (сервис без
аутентификации) пометка не нужна.

Ошибка extractor'а не уходит клиенту: `401 UNAUTHORIZED` (причина — в лог на
DEBUG), `*APIError` от extractor'а сохраняет свой статус и код, а ошибка,
обёрнутая в `httpkit.ErrAuthUnavailable` (JWKS/хаб/сессионный store недоступны),
даёт `503 AUTH_UNAVAILABLE` — деградация зависимости не должна разлогинивать
пользователя. 401 несёт `WWW-Authenticate` (RFC 9110 §11.6.1) со схемами операции из
`components`: `http` — своей схемой (`Bearer`, `Basic`), `oauth2` и `openIdConnect` —
`Bearer`, `apiKey` — именем схемы; альтернативы — через запятую. Вызов считает хук кита
`OnAddOperation`; у операции чужого API (`HumaAuth` на своём huma) — имена схем.

Гейт fail-closed, проверка — на `OnStart` сервера, когда все Invoke уже
зарегистрировали операции. Видит она каждую операцию `huma.Register`, в том числе
скрытую (`Hidden`) и из группы huma: API сервера — `huma.OperationDocumenter`, а
`OnAddOperation` и `OpenAPI().Paths` скрытых не видят. Хендлер исполняет ту же копию
операции, что видят проверка и OpenAPI: группа huma с префиксом отдаёт хендлеру свою копию
без правок хуков `OnAddOperation`, и кит ставит вместо неё копию из OpenAPI — `Security`
хука закрывает и операцию группы, вызов 401 и лимит тела кита — по её схемам и
`MaxBodyBytes`. `CheckRoutes` возвращает
`ErrRoutes` с именами операций и маршрутов: два одинаковых METHOD+path (`/users/{id}` и
`/users/{userID}` для chi — один маршрут, второй молча заменил бы первый), маршрут мимо
`huma.Register` на METHOD+path операции — в любом порядке: chi оставляет маршруту последний
хендлер, и чужой открыл бы операцию мимо `HumaAuth` (хендлер операции кит ставит своего
типа и по нему отличает), `Public` с `Security`, `Security` из одних `{}`, `IssuesSession` у
безопасного метода (§ Проверка Origin); при схеме в
графе — операция без `Security` и без `Public`, схема в `Security` вне `components`, маршрут
мимо `huma.Register` (`Router().Get`, `Mount`, `api.Adapter().Handle` — middleware API huma, а с
ним `HumaAuth`, вешает только `huma.Register`), путь которого не в `PublicRoutes`, и строка
`PublicRoutes` без такого маршрута. Маршруты документации huma (`/docs`, `/openapi.*`,
`/schemas/*`) — свои у кита. Маршрут, добавленный после проверки — в `OnStart` позже хука
сервера или из хендлера, — она не видит: маршруты регистрируют в Invoke или конструкторе.
Схема в `Security` вне `components` — ошибка проверки и без схем в графе (OpenAPI был бы
невалиден). Затем, если у схемы операции нет `Extract`, `Module` не стартует с
`ErrAuthNotConfigured` и парами «операция (схема)». Без fx `CheckRoutes` зовут сами, а
`HumaAuth` на операции, которую открыть нечем, отвечает `500 AUTH_NOT_CONFIGURED` со строкой
`auth not configured` и `operation` в логе. Свой `Router().NotFound` маршрутом не считается:
проверка его не видит, и он отвечает без аутентификации — контент там не отдают.

Middleware работает с `huma.Context` (`*http.Request` достаётся из адаптера или
собирается из полей контекста), поэтому один и тот же гейт тестируется и на
prod-адаптере chi, и на `testkit/handlertest`.

## Проверка Origin

Cookie сессии браузер прикладывает и к запросу со страницы соседнего адреса того же сайта:
`app.`, `api.` и `files.` одного домена — один сайт, такой запрос — same-site, и `SameSite`
cookie его не отсекает. Изменяющий запрос без preflight браузер шлёт и без `Content-Type`
(тело — `Blob` без типа), а huma читает такое тело как JSON: CORS запрос не останавливает, он
запрещает только чтение ответа. Сервис, у которого сессия в cookie, называет их значением
`httpkit.SessionCookies` (без fx — `WithSessionCookies`), и цепочка кита пропускает
изменяющий запрос с любой из них только с `Origin` из `HTTP_CORS_ORIGINS`:

- изменяющий запрос — любой метод, кроме безопасных `GET`, `HEAD`, `OPTIONS` и `TRACE`
  (RFC 9110 §9.2.1), в том числе метод, которого кит не знает; безопасный метод данных не
  меняет — `GET` с побочным эффектом и upgrade WebSocket (`GET`) проверка не закрывает;
- запрос с cookie — в нём есть cookie с одним из имён, хоть и пустая: имя ищется в каждой части
  каждой строки `Cookie` без предела их числа — поиск не уже ни одного из тех, кто cookie читает
  (`r.Cookie` extractor'а при частях сверх `GODEBUG` `httpcookiemaxnum` не видит ни одной, вход huma
  `cookie:"…"` предела не знает); запроса без них (`Authorization:
  Bearer`, сервис) проверка не касается, а запроса с cookie и `Authorization` — касается:
  cookie в нём есть;
- `Origin` сверяется точным совпадением с записью списка без пробелов вокруг, как у CORS:
  другая схема, порт, регистр или хвостовой `/` — отказ; `*` и `null` адресов не разрешают
  (`null` браузер шлёт за непрозрачный адрес: sandbox-iframe, `file:`, обычная форма страницы с
  `Referrer-Policy: no-referrer`); без `Origin` — отказ: браузер шлёт его в каждом изменяющем
  запросе;
- отказ — `403 ORIGIN_NOT_ALLOWED` problem+json с `request_id` до тела, `HumaAuth`,
  extractor'а схемы, идемпотентности и хендлера, на любом пути: у операции huma, у маршрута
  мимо huma и у пути без маршрута (там — вместо `404`); WARN `session cookie refused: origin is
  not allowed` с методом и `Origin` и `http_origin_rejections_total{path, reason}`
  ([observability.md](observability.md)); в OpenAPI этот 403 — у каждой операции изменяющего
  метода (§ Контракт ошибок);
- в цепочке — после `RateLimit` (§ Конвейер middleware и порядок): отказ расходует bucket
  клиента, как любой запрос.

Вход идёт без cookie сессии и сам их ставит: форма страницы соседнего адреса с учётными данными
нарушителя вошла бы в браузере пользователя под чужой учётной записью, и то, что пользователь
введёт дальше, ушло бы нарушителю (подделка входа). Операцию huma, которая выдаёт сессию запросу
без неё (вход, регистрация со входом), сервис помечает `httpkit.IssuesSession(op)`, и изменяющий
запрос к ней с `Origin`, которого нет в списке, получает тот же отказ и без cookie:

- метка — в `Metadata` операции, проверка стоит на её маршруте, после маршрутизации: путь, который
  middleware потребителя переписал до неё (`StripSlashes`), проверку не обходит; метку несёт
  операция `huma.Register` (и группы huma) и маршрут `api.Adapter().Handle`, маршрут chi
  (`Router()`) — нет; метка у безопасного метода — ошибка `CheckRoutes`: переход по ссылке браузер
  шлёт без `Origin`, и подделку такого входа проверка не отличит;
- `Origin` чужой — нет в списке, `null` и `*` тоже (`null` шлёт и обычная форма своей страницы с
  `Referrer-Policy: no-referrer`); без `Origin` и без cookie сессии запрос проходит, только если
  такое тело браузер без preflight не шлёт: `Content-Type` разбирается строго (`mime`), и пустой,
  битый, `text/plain`, `application/x-www-form-urlencoded` и `multipart/form-data` — отказ. JSON без
  `Origin` шлёт клиент вне браузера (мобильное приложение, скрипт), а простое тело без `Origin` — и
  браузер, который не ставит `Origin` обычному `POST` (Firefox до 70, Edge до 79); нестрогий разбор
  открыл бы дыру: Firefox считает простым и `text/plain +json;`, а huma читает такое тело как JSON;
- отказ — тот же `403 ORIGIN_NOT_ALLOWED` после middleware потребителя, но до тела, `HumaAuth`,
  идемпотентности и хендлера, WARN `session issuer refused: origin is not allowed` и
  `http_origin_rejections_total` с `reason` `not_allowed` (чужой `Origin`) или `missing` (без него);
  запрос с cookie сессии к такой операции проверяется, как любой, — правилом выше;
- без `SessionCookies` метка ничего не меняет: сессии в cookie нет, и браузер не сохранит чужую.

Сессию нарушителя страница соседнего адреса ставит и без входа — своей cookie с `Domain` родителя
(cookie tossing): браузер шлёт её сервису, и запрос со страницы SPA проходит проверку уже с чужой
сессией. Это закрывают только имена cookie сессии с префиксом `__Host-` (RFC 6265bis: без `Domain`,
`Path=/`, `Secure`) — такую cookie сосед не поставит; cookie, которую сервис сам ставит с `Domain`
родителя (одна сессия на поддомены), префикса не принимает, и от подмены её проверка Origin не
защищает.

Список — тот же, что у CORS: адрес, которому сервис разрешил читать свои ответы, и только он
меняет данные с cookie сессии. Свой адрес сервиса (SPA на одном адресе с API) — тоже запись
списка: браузер шлёт `Origin` и в изменяющем запросе своего адреса. Без адреса в
`HTTP_CORS_ORIGINS` (пусто или только `*` и `null`) `Module` не стартует — `ErrConfig` на
`OnStart` с именами cookie: каждый изменяющий запрос с ними получал бы 403. Граф без старта
(сборка спецификации, проверка маршрутов) собирается и без адреса; сервер без fx и API теста
хендлера (`handlertest.WithSessionCookies`, [testing.md](testing.md)) стартовой проверки не
делают и отвечают такому запросу 403. Имя, которого не бывает у cookie (пустое, с
пробелом, `=`, `;`, `,`, не ASCII), — `ErrConfig` `NewServer`: запрос такую cookie не принёс бы,
и проверка молча не действовала бы.

## Идемпотентность

`Idempotency` буферизует тело запроса и ответа, резервирует ключ в
`IdempotencyStore` и воспроизводит сохранённый ответ на повтор. Модель:

- **Fingerprint** — метод + путь + канонизированный query + тело: `?dry_run=true`
  и «боевой» запрос с одним ключом дают `422`, а не чужой ответ.
- **Scope ключа** — субъект запроса (`httpkit.ContextWithSubject` в extractor'е схемы): он
  устойчив к ротации короткоживущего токена между попытками. Запрос без субъекта — аноним с
  любыми `Authorization` и `Cookie` и клиент, чей extractor субъекта не положил, — идёт без
  дедупликации (`result=skipped`) и в store не пишет: общий scope отдал бы сохранённый ответ
  одного клиента другому, а scope по credentials менялся бы с каждым токеном.
- **Бюджет субъекта** — не больше 10 000 сохранённых ответов на субъекта за окно `TTL`, счёт в
  памяти процесса: новый ключ сверх него — отказ store этому клиенту, а не всем.
- **Replay — после аутентификации.** `Idempotency` стоит в цепочке huma после `HumaAuth`:
  у защищённой операции отозванная сессия получает 401, а не сохранённый ответ, extractor
  зовётся один раз на запрос, а replay учитывается метриками по маршруту операции.
  Идемпотентность — у операций huma; маршрутам мимо huma её нет.
- **Запись не зависит от клиента.** `Set`/`Release` идут с
  `context.WithoutCancel` и `StoreTimeout`: клиент отвалился по таймауту —
  результат всё равно сохранён, и его ретрай получает replay, а не второе
  выполнение.
- **Резерв и запись — только у владельца.** `Reserve` возвращает токен;
  `Set(ctx, key, token, …)` кладёт ответ, а `Release(ctx, key, token)` удаляет
  резерв, лишь пока ключ держит этот токен. Запрос, переживший `ReserveTTL`, не
  затирает резерв повтора, который уже занял ключ, и не открывает дорогу третьему
  запросу параллельно со вторым: его ответ не сохраняется — строка
  `idempotency reservation expired before the response` и `result=skipped`. Panic
  в хендлере освобождает ключ через `defer`, иначе ретраи получали бы `409` до
  конца `ReserveTTL`.
- Ответы `5xx`, ответы больше `MaxBodyBytes` и «не выполнено, повторите» — `408`, `409`,
  `425`, `429` — не сохраняются: повтор с тем же ключом исполняет запрос заново, а не
  получает отказ на `HTTP_IDEMPOTENCY_TTL`. Ошибка store —
  строка `idempotency store failed` в логе и fail-open (`HTTP_IDEMPOTENCY_FAIL_CLOSED=true`
  → `503`).
- **Тело, которое не легло в буфер, — без идемпотентности.** Тело больше `MaxBodyBytes`, сверх
  лимита тела операции или с ошибкой чтения идёт дальше без дедупликации (`result=skipped`):
  прочитанное `Idempotency` и ошибку чтения получает операция и отвечает, как без ключа — `413`,
  у multipart-формы — `422`, у операции без тела — своим ответом.

## Health / readiness

`RegisterHealth(api, probeTimeout, log, probes...)`:

- `GET /health` — liveness, всегда `{"status":"ok"}`.
- `GET /ready` — прогоняет пробы **параллельно**, каждую под своим таймаутом
  (`HTTP_READY_PROBE_TIMEOUT`): латентность readiness — максимум по пробам, а не
  сумма. Тело перечисляет пробы по имени со статусом `ok`/`down`, а текст ошибки
  уходит только в лог (`readiness probe failed`) — в нём бывают DSN и внутренние
  адреса. Panic пробы — тоже `down` и ERROR `readiness probe panicked` со стеком
  (`healthkit.Probe.Run` превращает его в `*healthkit.PanicError`): пробы идут в
  своих горутинах, и `Recovery` их не видит.
- С начала остановки `/ready` отвечает `503 {"status":"draining"}` без проб: флаг
  остановки сервер кладёт в базовый ctx запросов, поэтому так отвечает `/ready`,
  зарегистрированный и без fx, на API этого сервера.
- В OpenAPI у `/ready` ответ 503 — тело готовности `ReadyBody` (`application/json`,
  описание перечисляет его `status`: `draining`, `unhealthy`), а при дедлайне запроса рядом —
  `APIError` дедлайна (`503 REQUEST_TIMEOUT`, `application/problem+json`): `Service Unavailable:
  draining, unhealthy, REQUEST_TIMEOUT`.
