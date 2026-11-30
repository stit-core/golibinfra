# Backlog

Кандидаты в работу, ещё не взятые в план: `- **<id>** — что и зачем. Триггер: когда браться.` Форма и жизненный цикл — skill `/plan`.

- **httpkit-route-after-check** — маршрут, добавленный после проверки старта (`OnStart` потребителя
  позже хука сервера, рантайм), проверку публичности не проходит (A4 валидатора B
  `harden-gate-defaults`): `Router()` отдаёт `*chi.Mux`, перехват регистрации ломает API, правило
  «маршруты — в `Invoke`» держат доки httpkit. Триггер: потребитель регистрирует маршрут позже
  `Invoke` или повторный аудит находит такой граф.
- **timerkit-raw-group** — job с сырым тегом группы `timerkit.jobs` обходит маркер модуля (проверку
  `timerkit.Module` в графе); контракт «только `timerkit.ProvideJob`» держит README. Не правило
  раскладки, поэтому не `archkit` (решение владельца: узко). Триггер: сырой тег у потребителя или
  второй кит с той же дырой маркера.
- **bool-default-true-literal** — поля bool с `default:"true"` (`outboxkit/pgstore.RequireTx`, `cachekit.PingOnStart`,
  `storagekit.ProbeOnStart`, `pgkit.OTelTrace`, `natskit.StreamManaged`) в литерале с нулями выключаются — расходится с «ноль
  литерала — значение доки» (по нему снят `STORAGE_S3_USE_SSL`); у `pgstore.Config{}` снят tx-guard (RAPI-01 повторного аудита:
  воспроизведено, minor). Правка — инверсия пяти полей с новыми переменными: breaking, строки аннотации. Триггер: следующий
  breaking-minor или потребитель на литерале конфига.
- **logkit-redact-disabled-literal** — конструктор логгера с `WithRedact(RedactConfig{Disabled: true, …})` не зовёт `Validate`:
  невалидный паттерн или замена у выключенного redact проходит (путь ENV — `NewRedactConfig` — отвергает), против «формат
  проверяется и у выключенного»; README logkit это называет. Правка — отказ конструктора: смена поведения, строка аннотации.
  Триггер: повторный аудит угла 1 или правка `logkit/build.go`.
- **readme-snippet-copies** — `TestReadme_*` logkit, `TestReadmeFlagshipExample` и `TestQuickStartGraphValidates` pgkit держат
  копию сниппета, а не блок README, быстрый старт archkit тест не держит: правку блока в README гейт не видит (у authnkit и
  httpkit блок побайтно равен коду теста). Графам fx нужна сверка опций и старт на пустой базе, сниппеты
  logkit «Без fx» — три фрагмента без проверки ошибок: кодом теста они не собираются, сверка — после их правки. Триггер: правка
  этих сниппетов или повторный аудит угла доков.
- **hubkit-sync-callback-lifecycle** — `hubkit/sync.NewEngine` регистрирует observable-callback движка в конструкторе, снимает его
  `Engine.Close` (`Module` — в `OnStop`): движок графа, не дошедшего до старта, оставляет callback в `MeterProvider` (у pgkit и
  outboxkit callback живёт от `OnStart` до `OnStop`). Кит вне объёма аудита; правка — контракт `NewEngine`/`Close`. Триггер:
  правка `hubkit/sync` или его тесты под `-count>1`.
- **guard-template-parity** — guard сессии (`.claude/hooks/guard-bash.sh`) не видит формы, которые закрыл guard шаблона: имя `git` в
  кавычках и флаг, разорванный кавычками, запись в `.git/config` и снятие секции `core`, `git send-pack`; README § Гейт называет
  их. Триггер: повторный аудит угла 8 или общий guard двух репо.
- **pgkit-query-name-hyphen** — имя запроса для спана и `db.operation.name` (`queryName`, `pgkit/pool.go`) — ведущее слово
  комментария `-- name:` из букв, цифр и `_`: имя с дефисом (`-- name: get-user :one`) обрезается до `get`. Через sqlc
  недостижимо — имя запроса там имя Go-метода; путь — рукописный комментарий. Триггер: запросы с `-- name:` не от sqlc у
  потребителя или правка `queryName`.
- **envconf-anonymous-app-name** — ошибка ридера ENV называет поле как `<тип>.<поле>` (`internal/envconf`): у анонимной
  App-структуры имя типа пустое — `field .DB: envconfig tag on a nested struct`. Поле названо, структура — нет. Триггер:
  правка текстов ошибок `internal/envconf` или потребитель с анонимной App.
- **outbox-backlog-group-by-subject** — снимок очереди outbox (`outboxkit/pgstore.Store.Backlog`) — `GROUP BY subject`: при
  идентификаторе сущности в subject запрос отдаёт строку на сущность за каждый сбор метрик, хотя gauge'и несут серию на
  инстанс (с `WithMetricSubject` — на шаблон). Триггер: потребитель с id в subject и заметной ценой сбора или правка
  `Backlog`.
- **archkit-rule-gaps** — формы нарушений в Go-коде, которых правила `archkit` не видят (правила синтаксические — README
  кита § Инварианты): порт между доменами через функцию-помощник, переменную пакета, встраивание чужого типа, приведение к
  интерфейсу вне пакетов доменов, поле `fx.Out` после объявления и вложенная структура `fx.In` (VGR-09 валидатора g-arch);
  `time.Now` за обёрткой в `pkg/`; `io/ioutil`, `path/filepath` и `embed` в корне домена; generic-примитив в
  `internal/platform/` (перечня пакетов, как у `pkg/`, нет — VGR-06); запись `WithUncheckedPackages` о пакете под другим
  доверенным. Триггер: повторный аудит archkit или такая форма у потребителя.
- **archkit-sql-gaps** — SQL, которого правило своих таблиц `archkit` не видит: секция чужой таблицы (`PARTITION OF`),
  триггер и правило (`CREATE RULE`) над ней, `EXECUTE` в теле функции; `TRUNCATE`/`LOCK`/`COPY` после `BEGIN` или `THEN` в
  теле PL/pgSQL, `RETURN QUERY TABLE t`, `INSERT INTO t TABLE src` (VGR-11 валидатора g-arch); сигнатура функции — текст
  скобок (VGR-10): `DROP FUNCTION f(text)` при именах параметров снимает все перегрузки `f`, `OR REPLACE` той же сигнатуры с
  другим текстом (`DEFAULT`, `IN`) оставляет старое определение — ложный отказ. Триггер: повторный аудит archkit или такая
  форма в миграциях потребителя.
- **archkit-pin-cases** — поведение правил `archkit` верно, но без закрепляющего случая мутанты R16, R24, R25 валидатора
  g-arch выживают (VGR-12): представление над переименованной функцией, type switch `case Port: return v`, `x := r` до
  внутреннего `r := uc` — случаи для `TestOwnTablesThroughSchemaObjects` и `TestIdentityClosures`. Триггер: правка
  `archkit/code.go` или `archkit/tables.go`.
- **natskit-empty-durable** — `SubscribeStream` с пустым `durable` шина принимает и создаёт эфемерный консьюмер, хотя контракт
  метода — durable: позиция между переподключениями и раздел нагрузки между инстансами (`natskit/docs/architecture.md`);
  `natstest` такой вызов отвергает (README testkit: «строже шины» — как и фильтр вне subject'ов стрима, с которым подписка шины
  молчит). Правка — отказ кита: смена поведения, строка аннотации. Триггер: правка `SubscribeStream` или потребитель с пустым
  durable.
- **grpckit-health-test-time-bound** — `TestHealthProbeTimeoutIsIndependentOfInterval` (`grpckit/health_test.go`) отличает дедлайн
  пробы (50 мс) от `GRPC_HEALTH_INTERVAL` (400 мс) по часам процесса: запас 350 мс — допуск по времени, под тяжёлой нагрузкой тест
  может покраснеть без дефекта кита. Триггер: падение этого теста в гейте или pre-push.
- **fx-resources-without-start** — FX-12: граф, собранный без старта или упавший в `fx.New`, оставляет ресурсы конструкторов:
  пул pgkit (3 соединения), соединение natskit (`CONNECTED`), SDK telemetry (горутины и экспорт «мёртвых» провайдеров). В проде
  процесс выходит; задеты тесты потребителя с `fx.New(…).Err()`. Правка — подключение в `OnStart`, а не в конструкторе: смена
  жизненного цикла трёх китов. Триггер: утечки в тестах потребителя или правка конструкторов этих китов.
- **httpkit-idempotency-budget-knob** — бюджет ключей идемпотентности на субъекта — константа (10 000 ответов за окно
  `HTTP_IDEMPOTENCY_TTL`, счёт в памяти процесса): интеграция, которой его мало, получает отказ store на новый ключ. Настройка —
  новая переменная (minor). Триггер: потребитель с клиентом тяжелее бюджета или WARN `key budget of the client is exhausted` в проде.
- **httpkit-raw-route-stream-mark** — RSEC-05, остаток: у маршрута мимо huma поток, которому не ставится дедлайн запроса,
  называет заголовок клиента (`Accept: text/event-stream`, `Upgrade`) — описания у маршрута нет. Пометка маршрута потоком — новый
  экспорт. Триггер: медленный маршрут мимо huma у потребителя или повторный аудит угла 3.
- **httpkit-ratelimit-overflow-bucket** — RSEC-07: после 100 000 bucket'ов лимитера новые клиенты делят один bucket — клиент,
  которого сервис видит впервые, получает 429. Компромисс назван в доке; правка — свёртка ключа до короткого префикса или
  вытеснение молчащих bucket'ов: смена поведения лимитера. Триггер: атака с большого префикса IPv6 или повторный аудит угла 3.
- **httpclient-redirect-scheme-downgrade** — RSEC-04: редирект `https → http` на тот же хост несёт заголовки-секреты, а при
  `HTTPCLIENT_ALLOW_CROSS_HOST_REDIRECTS=true` на чужой хост уходит `Referer` с query. Отказ на понижении схемы — новый sentinel
  (экспорт) и смена поведения. Триггер: upstream с редиректом на `http://` или следующий minor.
- **logkit-open-group-secret** — RSEC-03: `slog.Logger.WithGroup("credentials")` (логгер `NewSlog`) не прячет содержимое открытой
  группы с именем-секретом — атрибутом (`slog.Group`) та же группа заменяется целиком. Правка — handler помнит открытую группу.
  Триггер: потребитель с `WithGroup` или правка `redactHandler`.
- **redact-dsn-error-tail** — RSEC-08: текст ошибки разбора битого `PG_DSN` (pgx цитирует DSN со своей маской) и
  `redact.RequestURL` при `?` или `/` в пароле userinfo оставляют хвост пароля. Только битый конфиг; правка — не цитировать ошибку
  разбора в pgkit и маска userinfo до последнего `@`. Триггер: правка `internal/redact` или повторный аудит угла 3.
- **auditkit-concurrent-index-migration** — RCOR-04: миграция `0002` auditkit — `CREATE INDEX CONCURRENTLY IF NOT EXISTS`: после
  обрыва по `PG_MIGRATE_LOCK_TIMEOUT` повтор «проходит» мимо INVALID-индекса (рецепт снятия — в доке pgkit). Правка миграции —
  отдельный оператор вне транзакции; `CheckSchema` не сверяет `indisvalid`. Триггер: правка миграций auditkit или `CheckSchema`.
- **fx-job-ctor-error-names-kit** — RFX-03: ошибка графа у job-конструкторов (`timerkit.ProvideJob`, pgstore китов) называет
  `reflect.makeFuncStub` и `*pgstore.Store` без кита. Правка — именованные конструкторы с `fx.In`, как у httpkit. Триггер:
  правка `ProvideJob` или жалоба потребителя на текст ошибки графа.
- **httpclient-method-label** — ROBS-05: label `method` и имя спана httpclient — сырой метод запроса: шлюз, проксирующий метод
  клиента, заводит серию на токен. Правка — общий с httpkit `methodLabel` в `internal/` и `other` для неизвестных: смена значений
  сигнала. Триггер: потребитель-шлюз или правка сигналов httpclient.
- **outbox-idle-signal-volume** — ROBS-07: на дефолтах лежащий брокер даёт ERROR `timerkit: job error` на каждый тик outbox
  (3600 в час на инстанс), пустой тик — трассу из пяти спанов. Правка — дроссель повторов и спан только у непустого тика: смена
  сигналов. Триггер: шум в логах или цена трасс у потребителя.
- **state-change-info-logs** — ROBS-08: применённые на старте миграции, дроп партиций outbox и retention аудита не оставляют
  записи в логе (только метрика или ничего). Правка — INFO в трёх китах, двум из них нужен логгер. Триггер: разбор инцидента по
  логам или правка этих путей.
- **kit-form-leftovers** — RAPI-05, остаток: `Server.API()` — алиас `BindAPI()`, `SecuritySchemeGroup` в единственном числе,
  `natskit.ProvideConfig(name)` вне формы `Provide<Thing>(ctor)`, `logkit.ServiceConfig` без `Validate`,
  `NewRedactHandler(inner, cfg)` — конфиг вторым. Переименования — breaking. Триггер: следующий breaking-minor.
- **httpkit-idempotency-no-subject-signal** — запрос с `Idempotency-Key`, чей extractor не положил субъекта, идёт без
  дедупликации молча: в `http_idempotency_total{result="skipped"}` он не отличим от тела больше лимита и несохранённого ответа.
  Отдельный сигнал (значение `result` или WARN раз на схему) — смена сигналов. Контракт такой схеме 409, 422 и 503
  `Idempotency` объявляет, хотя дедупликации у неё нет (VGK-07 валидатора g-kits, края названы в доках httpkit): признак
  `SecuritySchemeEntry` «кладёт субъекта» сделал бы объявление точным — новый экспорт. Триггер: сервис подключил
  `IdempotencyStore` и не получил дедупликации.
- **natskit-durable-filter-across-buses** — правило «один durable — один фильтр» держит одна шина: два инстанса шины одного
  процесса на том же сервере, как и два процесса, второй фильтр принимают, и подписка первого получает чужие сообщения (проба
  валидатора V-N2c). Триггер: сервис с двумя инстансами шины на одном сервере NATS.
- **natskit-dlq-cause-past-max-deliver** — копия в DLQ, записанная на доставке сверх `MaxDeliver` (после отказа DLQ или падений
  процесса), несёт причину кита, а не последнюю ошибку обработчика: та остаётся в записи лога `dlq publish failed`. Память о
  причине между доставками — состояние в процессе. Триггер: разбор DLQ, которому не хватает причины в заголовке.
- **gate-path-forgery** — подставной бинарь в `PATH` (`make`, `go`, `git`) обходит pre-push и подделывает шаги гейта (проба
  валидатора V-PP): версию по build info гейт сверяет только у `golangci-lint`, `govulncheck` и `apidiff`. Окружение, собранное под
  подделку, README § Гейт называет правкой гейта. Триггер: требование к гейту держать и подготовленное окружение.
- **plan-handoff-subheadings** — `validate-plan.sh --handoff` (разделы `## Handoff` активных планов для релиза) выбрасывает
  строки `###`: подразделы Handoff (аннотация тега, «Потребителю») выходят одним блоком без заголовков (VGR-08 валидатора
  g-arch) — аннотацию по такому плану собирают из файла плана. Триггер: релиз по плану с подразделами Handoff или правка
  `validate-plan.sh`.
- **httpkit-auth-unavailable-scheme** — `503 AUTH_UNAVAILABLE` отдаёт не каждая схема, а extractor, который знает
  недоступный бэкенд: у всех операций под `Security` описание было бы ложным (локальный JWT шаблона его не отдаёт),
  поэтому кит его не пишет — объявляет владелец схемы правилом таблицы (`Err: httpkit.ErrAuthUnavailable`); `hubkit/sso`
  (extractor с JWKS) своим операциям его не объявляет. Триггер: правка `hubkit/sso` или сервис с hub-сессией
  генерирует клиента по контракту.
- **httpkit-multipart-body-limit** — multipart-операция на тело сверх лимита отвечает `422 VALIDATION_FAILED`
  (`cannot read multipart form`), а не `413 BODY_TOO_LARGE`, как прочие: форму huma разбирает сама и кладёт ошибку
  чтения в валидацию, поэтому 413 у неё в контракте нет. Правка — превышение лимита тела — 413 у любой операции
  huma. Триггер: потребитель с multipart-загрузкой.
- **httpkit-idempotency-nil-body** — на сервере с `IdempotencyStore` запрос с субъектом и nil-телом падает паникой в
  `limitedBody.Read` (так шлёт `humatest` без тела; у настоящего сервера тело не nil): тест потребителя с идемпотентностью
  получает панику вместо ответа. Триггер: первый потребитель с `IdempotencyStore` в тестах на `humatest` или правка
  идемпотентности.
- **httpkit-422-validation-code** — описание 422 операции перечисляет коды таблицы и `IDEMPOTENCY_KEY_REUSED`, а `422
  VALIDATION_FAILED` валидации huma (параметры, тело, multipart-форма сверх лимита) — нет: со store у записи под `Security`
  422 описан как `Unprocessable Entity: IDEMPOTENCY_KEY_REUSED` (VGK-08 валидатора g-kits). Правка — кит дописывает
  `VALIDATION_FAILED` в 422 операции, у которой huma проверяет вход, как 413: смена контракта, строка Breaking. Триггер:
  потребитель генерирует клиента по кодам 422 или следующий breaking-minor httpkit.
- **httpkit-body-read-error-400** — тело, оборванное клиентом (ошибка чтения, не таймаут), huma отвечает `500 INTERNAL` со
  строкой ERROR `handler error` — с `Idempotency-Key` и без него: `Idempotency` ошибку чтения не перехватывает, тело идёт к
  операции (рекомендация валидатора g-kits). Ошибка клиента попадает в 5xx метрик и ERROR лога. Правка — ошибка чтения тела
  операции huma — 400 без ERROR: смена ответа и сигналов, строка аннотации. Триггер: шум 5xx или ERROR `handler error` от
  обрывов клиентов или правка разбора тела в httpkit.
- **bruteforcekit-refund-ticket** — `Guard.Refund(ctx, subject, ip)` возвращает попытку по ключу, без доказательства, что её
  разрешил `Attempt`: двойной возврат, возврат после отказа `Attempt` (под блокировкой) и с чужим ключом машина не ловит —
  правило держат доки и тесты потребителя. Билет от `Attempt`, который принимает `Refund`, закрыл бы эти три (но не возврат
  проверенной попытки) ценой сигнатуры `Attempt` у каждого вызывающего — сейчас не нужен (валидатор g-auth, § 9.3).
  Триггер: второй потребитель `Refund` или ошибка возврата у потребителя.
- **reaudit-v150** — повторный аудит оценил `v1.4.0`: API 9, корректность 9, доки 8.5, безопасность 8, fx 8, тесты 8,
  гейт 8, observability 7; его находки medium закрыты в `v1.5.0`, остальные — пункты этого бэклога с ID вида `RSEC-07`.
  На `v1.5.0` оценки не подтверждены: углы не переоценивались, доводку круга и релиз независимый валидатор не проверял.
  До 9 по углу — переоценка свежим аудитором той же рубрикой и экспериментами. Триггер: следующий заход на качество китов.
- **natskit-close-status-race** — `TestConn_CloseGivesUpAfterDrainTimeout` (`natskit/close_test.go`) под нагрузкой
  гейта раз увидел после `Close` статус `DRAINING_PUBS` вместо `CLOSED` (в одиночку — 30 из 30 зелёные):
  `CloseContext` на исчерпанном бюджете зовёт `nc.Close()` поверх фонового drain nats.go, и тот успевает
  переписать статус. Триггер: повтор падения в гейте или pre-push.
- **archkit-no-domains** — `archkit.Check` дерево без доменов не проверяет (`no Go packages under internal/domain`):
  сервис до первого домена и форк шаблона после prune доменов идентичности гоняют `TestLayout` по копии с
  доменом-заглушкой. Опция кита для дерева без доменов. Триггер: следующий minor archkit.
- **httpkit-uuid-format** — `format: uuid` схемы huma пропускает URN, фигурные скобки и верхний регистр: канон
  потребителя — `idkit.Validate` в сущности или policy; строгий формат в ките отдал бы 422 без кода сервиса.
  Триггер: следующий minor httpkit.
- **httpkit-error-detail** — `Detail` правила `ErrorMap` статичен: ответ не называет, что именно мешает (шаг,
  объект); `Detail` из типизированной ошибки (`errors.As` к типу с `Detail()`). Триггер: следующий minor httpkit.
- **httpkit-cookie-helper** — безопасную cookie (HttpOnly, Secure вне dev, SameSite) каждый сервис со своей cookie
  собирает сам под форму gosec G124; хелпер кита держал бы атрибуты в одном месте. Триггер: второй потребитель со
  своей cookie.
- **httpkit-redirect-operation** — канона операции-редиректа нет: браузерный переход 302 (вход и возврат из IdP)
  отдаёт ошибку редиректом, а ответ `default` тесты операций потребителя не пускают. Триггер: второй потребитель с
  браузерным переходом.
- **natskit-retry** — ожидаемый повтор (событие пришло раньше записи, которую ждёт обработчик) пишет ERROR
  `natskit: jetstream handler error` на каждую доставку: `natskit.Retry(err)` — NAK с задержкой и WARN, ERROR —
  только «message dead». Триггер: следующий minor natskit.
- **pgkit-jsonb** — тип `jsonb` (Valuer и Scanner без непокрываемой ветки ошибки `json.Marshal`) и непустой срез
  параметра вместо nil потребитель пишет в каждом сервисе. Триггер: следующий minor pgkit.
- **kit-schema-snapshot** — чтение таблицы кита через sqlc (`audit_log` auditkit) требует снимка схемы кита в
  сервисе: кит отдаёт `schema.sql` или чтение журнала. Триггер: второй потребитель, который читает таблицу кита.
- **oidckit-relying-party** — BFF поверх `oidckit` держит свой слой: scopes конфигом, ID-токен и
  `end_session_endpoint` из discovery наружу, ленивый discovery с коротким отказом (сервис стартует без IdP), сеанс
  BFF в Redis. Триггер: второй потребитель со входом через внешний IdP.
- **no-error-funcs** — функции китов, чья ошибка не бывает (`oidckit.RandomToken`, `oidckit.PKCE`), отдают её в
  сигнатуре: при 100 % покрытия потребитель не исполнит ветку отказа и обходит кит (`authnkit.NewToken`). Правка
  сигнатур — breaking. Триггер: следующий breaking-minor.
- **httpkit-origin-upgrade** — upgrade WebSocket — `GET`, и проверка Origin с cookie сессии (`SessionCookies`) его не
  касается: страница соседнего адреса того же сайта открывает сокет с cookie сессии (CSWSH), `Origin` у upgrade
  сверяет обработчик маршрута. Триггер: потребитель с WebSocket под cookie сессии.
- **oidckit-logout-same-site** — `POST /auth/logout` BFF пускает `Sec-Fetch-Site: same-site`: страница соседнего адреса
  того же сайта выходит из чужой сессии; закрывает это `SessionCookies` сервиса с `CookieConfig.SessionCookieName()`.
  Триггер: потребитель oidckit без `SessionCookies` или аудит oidckit.
- **oidckit-bff-texts-ru** — ответы BFF `oidckit` (`huma.Error4xx` в `oidckit/bff.go`: «missing code or state»,
  «unknown or expired state», «no sso session», «cross-site logout» …) английские, а тексты ответов API китов —
  русские (CLAUDE.md § Стиль, «Язык»): oidckit вне объёма аудита и в перевод `httpkit` не вошёл. Перевести — по
  таблице `httpkit/texts.go`, с тестом, что ответы BFF без латиницы. Триггер: сервис подключает BFF `oidckit` или
  аудит oidckit.
- **lint-cache-toolchain** — тёплый кеш golangci-lint checkout'а (`.cache/golangci-lint`) после смены toolchain
  (go1.26.10 → go1.26.11) дал 11 ложных SA5011 в тестах (`t.Fatalf` не признан завершающим), `golangci-lint cache
  clean` — 0 issues; вердикт pre-push и `make gate-clean` — с холодным кешем, их это не задевает. В ключ кеша — версия
  toolchain (или чистка кеша lint при её смене). Триггер: следующая смена toolchain.
- **grpckit-accesslog-health** — access-log `grpckit` пишет каждый health-вызов оркестратора (`/grpc.health.v1.Health/`),
  а снять их сервису нечем: интерсептор потребителя стоит внутри access-log, `otelgrpc.WithFilter` снимает трассы, а не
  записи лога; `grpckit/docs/observability.md` отсылает к фильтру сборщика логов. Правка — опция фильтра методов
  access-log или уровень `Debug` у health: смена вывода логов, строка `Поведение`. Триггер: шум health в логах
  gRPC-сервиса потребителя или правка `grpckit/interceptors.go`.
