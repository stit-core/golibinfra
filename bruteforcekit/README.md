# bruteforcekit

Guard против brute-force на аутентификационные эндпоинты (login, OTP, reset). Кит
ведёт счётчик попыток по паре `(subject, ip)`, где `subject` — это логин / email /
`phone:+…`, а `ip` — адрес клиента, и после `MaxFailures` попыток без успеха
выставляет блокировку на заданное окно; второй счётчик — на `subject` по всем
адресам: после `SubjectMaxFailures` попыток он блокируется коротко, и перебор аккаунта
со многих адресов не обходит предел. Сервис учитывает попытку до проверки
пароля (`Attempt`), сообщает об успехе (`RecordSuccess`) и возвращает попытку,
которая до проверки не дошла (`Refund`: хэшер перегружен — `authnkit.ErrBusy`), а
чистка протухших строк живёт отдельно (`Cleaner.Cleanup`) и работает job'ом.

Core-абстракции (`Guard`, `Cleaner`) отделены от persistence: интерфейсы живут в
корневом пакете, реализация на Postgres — в подпакете `pgstore`. Это даёт
подменить хранилище в тестах или под другой backend, не трогая вызывающий код.

## Импорт

```go
import "git.stit.tech/stit-core/golibinfra/bruteforcekit"
import "git.stit.tech/stit-core/golibinfra/bruteforcekit/pgstore"
```

Версия модуля — см. [`../README.md`](../README.md#использование-в-проекте) (§ Использование в проекте).

## Быстрый старт

### fx-проводка

`pgstore.Module` отдаёт `*pgstore.Store` как `bruteforcekit.Guard` и
`bruteforcekit.Cleaner`, регистрирует миграции кита для
`pgkit.MigrateModule` и cleanup-job в группе `timerkit.JobsGroup`. Ему нужны `*pgkit.DB`
(из `pgkit.Module`), `bruteforcekit.Config` (конфиг кит **не** провайдит сам:
`fx.Provide(bruteforcekit.NewConfig)`) и `timerkit.Module` — без него граф не
собирается (`missing type: timerkit.scheduler`): cleanup-job, который никто не
запускает, оставил бы таблицу расти.

```go
import (
    "context"
    "errors"
    "fmt"

    "go.uber.org/fx"

    "git.stit.tech/stit-core/golibinfra/authnkit"
    "git.stit.tech/stit-core/golibinfra/bruteforcekit"
    "git.stit.tech/stit-core/golibinfra/bruteforcekit/pgstore"
    "git.stit.tech/stit-core/golibinfra/httpkit"
    "git.stit.tech/stit-core/golibinfra/logkit"
    "git.stit.tech/stit-core/golibinfra/pgkit"
    "git.stit.tech/stit-core/golibinfra/timerkit"
)

func app() *fx.App {
    return fx.New(
        fx.Provide(
            logkit.NewConfig,             // LOG_*
            pgkit.NewPoolConfig,          // PG_*
            pgkit.NewMigrateRunnerConfig, // PG_MIGRATIONS_PATH, PG_MIGRATE_TIMEOUT
            bruteforcekit.NewConfig,      // BRUTEFORCE_*
        ),
        logkit.Module, // logkit.Logger: маски LOG_REDACT_* и OTel-sink графа
        pgkit.Module,
        pgkit.MigrateModule, // применяет pgstore.Migrations
        timerkit.Module,     // запускает cleanup-job кита
        pgstore.Module,      // *pgstore.Store как Guard и Cleaner

        fx.Provide(NewAuthService),
        fx.Invoke(func(*AuthService) {}),
    )
}
```

### Прямой вызов

`NewStore` валидирует `Config` и возвращает ошибку: нулевой конфиг —
`bruteforcekit.ErrConfig`, а не guard, который молча никогда не блокирует.

```go
cfg, err := bruteforcekit.NewConfig()
if err != nil { /* ... */ }

guard, err := pgstore.NewStore(cfg, db) // bruteforcekit.Config, *pgkit.DB
if err != nil { /* ... */ }
```

### Поток вызовов на login

`Attempt` — до проверки пароля и вне транзакции: он атомарно учитывает попытку
своим коммитом и отвечает, можно ли проверять секрет. Успех — `RecordSuccess`
(можно и в транзакции логина); неудача ничего не требует — попытка уже учтена.
Проверка не состоялась — хэшер отказал по перегрузке (`authnkit.ErrBusy`), — `Refund`
возвращает попытку: иначе пользователь, повторяющий отказ 503, за секунды сжёг бы
бюджет пары и получил блокировку, не проверив пароль ни разу.

```go
type AuthService struct {
    guard bruteforcekit.Guard
    users UserRepo
}

func NewAuthService(guard bruteforcekit.Guard, users UserRepo) *AuthService {
    return &AuthService{guard: guard, users: users}
}

func (s *AuthService) Login(ctx context.Context, email, ip, password string) error {
    lock, err := s.guard.Attempt(ctx, email, ip)
    if err != nil {
        return err
    }
    if lock != nil {
        return fmt.Errorf("locked for %s", lock.RetryAfter) // 429 с Retry-After: блокировка пары или subject'а
    }

    ok, err := s.users.CheckPassword(ctx, email, password)
    switch {
    case errors.Is(err, authnkit.ErrBusy): // пароль не проверен: попытку вернуть, ответ 503
        return errors.Join(err, s.guard.Refund(ctx, email, ip))
    case err != nil:
        return err
    case !ok:
        return ErrInvalidCredentials // попытка уже учтена
    }

    return s.guard.RecordSuccess(ctx, email, ip) // успех сбрасывает окно
}
```

`ip` берётся из транспорта — `httpkit.ClientIPFrom(ctx)`:

```go
ip := httpkit.ClientIPFrom(ctx)
if err := auth.Login(ctx, email, ip, password); err != nil {
    if errors.Is(err, bruteforcekit.ErrInvalidKey) || errors.Is(err, bruteforcekit.ErrInTx) {
        /* баг проводки, 500 */
    }
}
```

## Требования к `ip`

Сила guard'а равна доверию к `ip`: если сервис берёт адрес из подделываемого
заголовка, атакующий подставляет новый IP на каждую попытку, каждая попытка
попадает в новую строку и блокировка не наступает никогда.

- **Источник — только доверенный адрес.** `httpkit.ClientIPFrom(ctx)` отдаёт
  peer-адрес соединения, а запись `X-Forwarded-For` — лишь при
  `HTTP_TRUST_PROXY_HOPS=N` конфига `httpkit`, то есть когда сервис стоит **за** N
  доверенными прокси: берётся N-я справа запись, которую дописали они. Публичный
  сервис без прокси оставляет `0`.
- **Канонизация — на стороне кита.** `Config.NormalizeKey` приводит адрес к
  канонической форме (`netip`): `::1` и `0:0:0:0:0:0:0:1`, `2001:DB8::1` и
  `2001:db8::1`, `::ffff:203.0.113.7` и `203.0.113.7` — один бакет счётчика;
  зона (`fe80::1%eth0`) отбрасывается. Приводить адрес заранее не нужно.
- **IPv6 агрегируется до `/64`.** Провайдер выдаёт клиенту целую подсеть,
  поэтому по умолчанию (`BRUTEFORCE_IPV6_PREFIX=64`) все адреса одной `/64`
  попадают в общий бакет, и перебор адресов подсети не обходит блокировку;
  `128` (`FullIPv6Prefix`) ведёт счётчик на полный адрес. На IPv4 параметр не
  влияет. Ту же свёртку `/64` делает ключ лимитера `httpkit`.
- **Пустой или неразбираемый `ip` — ошибка.** `Attempt` и `RecordSuccess`
  возвращают `bruteforcekit.ErrInvalidKey`, не выполняя запрос:
  «ip забыли передать» — баг проводки, а не бакет `""` на все адреса subject'а.
  Адрес с портом (`203.0.113.7:443`) и CIDR (`203.0.113.0/24`) тоже отвергаются.

## Требования к `subject`

- Непустой, в UTF-8 и без NUL — иначе `ErrInvalidKey` до запроса: такое Postgres
  `TEXT` не хранит, и сервис отдал бы 500 вместо «неверные учётные данные».
- Длиннее `bruteforcekit.MaxSubjectLen` (255 байт — больше любого логина, email — до
  254) subject учитывается по SHA-256 (ключ `SHA256:<hex>`): длинный ввод атакующего
  не раздувает строку счётчика и не обходит учёт, отсекать его в адаптере не нужно.
- Длину и форму значения (`email ≤ 254`, `phone:+…`) валидирует caller в DTO
  (например, `maxLength` у huma), кит только отсекает заведомо непригодные ключи.
- Кит нормализует subject: обрезает пробелы по краям и приводит к нижнему
  регистру (`strings.ToLower`), поэтому `User@Example.com ` и `user@example.com`
  — один бакет, и варианты регистра не дают новых попыток. Пустой после обрезки
  subject — `ErrInvalidKey`. Остальную канонизацию формы (`phone:+…`) делает
  caller.

## Конфигурация

`bruteforcekit.Config` (`config.go`) — **part of public API**: имена полей и
envconfig-теги менять = breaking change; выпускается minor-релизом, помечается
`!` в Conventional Commit и строкой миграции в аннотации тега (см. [корневой
README § Версионирование](../README.md#версионирование)). `NewConfig()`
читает ENV ридером китов (корневой README § Стабильность API) и валидирует значения
(`Config.Validate`); любое нарушение — ошибка, обёрнутая `bruteforcekit.ErrConfig`. Нулевой `Config`
отвергается.

| Env | Поле | Тип | Default | Назначение |
|---|---|---|---|---|
| `BRUTEFORCE_MAX_FAILURES` | `MaxFailures` | `int` (`>= 1`) | `5` | Порог: при достижении этого числа неудач в текущем окне пара `(subject, ip)` блокируется; `1` — блокировка с первой неудачи |
| `BRUTEFORCE_LOCK_DURATION` | `LockDuration` | `time.Duration` (`> 0`) | `15m` | Длительность блокировки от момента достижения порога (`locked_until = NOW() + LockDuration`) |
| `BRUTEFORCE_SUBJECT_MAX_FAILURES` | `SubjectMaxFailures` | `int` (`>= 1` или `-1`) | `20` | Попытки одного `subject` по всем адресам в окне, после которых он блокируется на `SubjectLockDuration`; `-1` (`SubjectBudgetOff`) — без бюджета субъекта, `0` — ошибка |
| `BRUTEFORCE_SUBJECT_LOCK_DURATION` | `SubjectLockDuration` | `time.Duration` (`> 0`) | `1m` | Блокировка субъекта; короткая: держать чужой аккаунт закрытым атакующий может лишь непрерывным потоком неудач |
| `BRUTEFORCE_CLEANUP_RETENTION` | `CleanupRetention` | `time.Duration` (`>= LockDuration`, `>= SubjectLockDuration`) | `24h` | Возраст строки по `last_attempt`, после которого `Cleanup` удаляет её (только если она не под активной блокировкой); меньше блокировки — ошибка: недобранное окно сбрасывалось бы быстрее, чем кончается lock |
| `BRUTEFORCE_CLEANUP_INTERVAL` | `CleanupInterval` | `time.Duration` (`> 0`) | `5m` | Период cleanup-job'а, который `pgstore.Module` кладёт в группу `timerkit.JobsGroup`; он же дедлайн одного прогона |
| `BRUTEFORCE_IPV6_PREFIX` | `IPv6Prefix` | `int` (`[1, 128]`) | `64` | Длина префикса, до которой агрегируются IPv6-адреса; `64` — бакет на `/64`-подсеть, `128` — без агрегации |

## Observability

`pgstore.Store` эмитит через глобальные OTel-провайдеры (`otel.Meter`,
scope `git.stit.tech/stit-core/golibinfra/bruteforcekit`); без зарегистрированного
`MeterProvider` инструменты — no-op.

| Метрика | Тип | Labels | Смысл |
|---|---|---|---|
| `bruteforce_checks_total` | counter | `result=allowed\|locked` | Результат `Attempt`: попытка пропущена к проверке секрета или упёрлась в блокировку |
| `bruteforce_locks_total` | counter | `scope=pair\|subject` | Переход пары или subject'а в заблокированное состояние: блокировку выставила попытка, на которой счётчик окна достиг порога. Попытки под активной блокировкой счётчик не двигают — одно событие на окно |
| `bruteforce_cleanup_deleted_total` | counter | — | Строки, удалённые `Cleanup` (суммарно по батчам) |

Ошибки ключа (`ErrInvalidKey`) и базы в счётчики не попадают: их видно по
ошибкам вызывающего кода. Спанов кит не заводит — per-query спаны даёт `otelpgx`
из `pgkit`, метрики пула — `pg_pool_*`.

Всплеск `bruteforce_locks_total` — security-сигнал (`scope="subject"` — перебор аккаунта со
многих адресов, `scope="pair"` — с одного или поломанный клиент), рост
`bruteforce_checks_total{result="locked"}` при плоском `bruteforce_locks_total` —
заблокированные пользователи, которые продолжают стучаться. Блокировку, которую снял
`Refund`, счётчик не вычитает и возвраты не считает: их темп виден по отказам хэшера
(`authn_password_busy_total`).

## API

### `LockState`

```go
type LockState struct {
    Until       time.Time
    RetryAfter  time.Duration
    FailedCount int
    Scope       LockScope // ScopePair | ScopeSubject
}
```

Возвращается из `Attempt` указателем: `nil` — попытка разрешена, ненулевой
`*LockState` — пара (`ScopePair`) или subject на всех адресах (`ScopeSubject`)
заблокированы до `Until`; отвечать на обе одинаково. `RetryAfter` — остаток по часам
базы: `Retry-After` ответа не зависит от часов сервиса. `FailedCount` — попытки текущего
окна без успешного входа на момент ответа.

### `Guard`

Core-интерфейс request-path (`guard.go`); реализуется `pgstore.Store`.

```go
type Guard interface {
    Attempt(ctx context.Context, subject, ip string) (*LockState, error)
    RecordSuccess(ctx context.Context, subject, ip string) error
    Refund(ctx context.Context, subject, ip string) error
}
```

- `Attempt` — один оператор до проверки секрета: строка субъекта `(subject, '')`
  блокируется `FOR UPDATE`, затем upsert пары `(subject, ip)` и строки субъекта. Строки
  субъекта ещё нет — оператор ничего не пишет, `Attempt` создаёт её пустой и повторяет:
  порядок блокировок у всех операций один (строка субъекта, затем пары), и они не
  встают в цикл ожиданий (`deadlock detected`). Пока
  активной блокировки нет, upsert инкрементит `failed_count` (или ставит `1`, если
  предыдущая блокировка истекла, — новое окно) и `last_attempt`; попытка, на
  которой счётчик достигает порога (`MaxFailures` пары, `SubjectMaxFailures`
  субъекта), выставляет `locked_until` и сама ещё проходит. Под активной блокировкой
  (`locked_until > NOW()` по часам базы) строки не пишутся: под блокировкой субъекта
  не учитывается и пара, под блокировкой пары — и субъект, — `Attempt` отдаёт
  `*LockState`. Попытки одного subject'а со всех адресов идут по очереди на строке
  субъекта: из N одновременных проходят не больше `MaxFailures` пары и
  `SubjectMaxFailures` субъекта. Внутри транзакции вызывающего (`pgkit.InTx`) —
  `bruteforcekit.ErrInTx` без запроса: откат на неверном пароле снял бы учёт.
- `RecordSuccess` — обнуляет строку субъекта (`failed_count = 0`, без блокировки) и
  удаляет строку `(subject, ip)`, двумя операторами в том же порядке: история попыток
  пары, окно субъекта и блокировка, выставленная последней попыткой окна, снимаются;
  пустую строку субъекта следующей попытке не создавать, старую уберёт `Cleanup`.
- `Refund` — возврат попытки, которую `Attempt` разрешил, а секрет не проверили
  (перегрузка хэшера — `authnkit.ErrBusy`): `failed_count` строки субъекта и пары — минус
  один, не ниже нуля (возврат, опоздавший к параллельному успешному входу, запаса окну не
  даёт), и блокировка, которую эта попытка поставила на пороге, снимается
  (счётчик ниже порога — `locked_until = NULL`). Двумя операторами в порядке `Attempt`
  (субъект, затем пара), как `RecordSuccess`; истёкшую блокировку не трогает — следующая
  попытка откроет новое окно, а не продолжит старое на пороге; строку, стёртую успехом,
  не создаёт. Только после разрешённого `Attempt` и до проверки секрета: возврат
  проверенной попытки дал бы перебору лишнюю. В транзакции допустим — откат оставляет
  попытку учтённой.

### `Cleaner`

```go
type Cleaner interface {
    Cleanup(ctx context.Context) error
}
```

Maintenance-путь, отдельный от `Guard`: его реализуют хранилища — `pgstore.Store` и
фейк с той же политикой в памяти `bruteforcetest.Counting`; остальные фейки
и адаптеры вокруг `Guard` — нет. `Cleanup` удаляет строки, которые
разблокированы (`locked_until IS NULL` или уже в прошлом) **и** старше
`CleanupRetention` по `last_attempt`, батчами по 5000 строк до исчерпания. Строку,
занятую идущей попыткой, пропускает (`SKIP LOCKED`), а не ждёт: её уберёт следующий
прогон. Идемпотентен.

### `pgstore.Store`

```go
func pgstore.NewStore(cfg bruteforcekit.Config, db *pgkit.DB) (*Store, error)
```

Реализация `Guard` и `Cleaner` на одной таблице `bruteforce_attempts` с
составным первичным ключом `(subject, ip)`; окно субъекта — строка `(subject, '')`
(пустой `ip` `NormalizeKey` отвергает, с парой она не совпадёт). Конструктор валидирует `cfg`
(`ErrConfig`). `pgstore.Module` провайдит `*Store` под обоими интерфейсами,
кладёт `pgstore.Migrations` в группу `pgkit.migrations` и `CleanupJob` — в
группу `timerkit.JobsGroup` (`"timerkit.jobs"`).

### `pgstore.CleanupJob`

```go
func pgstore.CleanupJob(s *Store, cfg bruteforcekit.Config) timerkit.Job
```

Job `bruteforcekit.cleanup` с интервалом и таймаутом `CleanupInterval`; первый
прогон — через интервал после старта. `Module` регистрирует его сам с зависимостью от
optional `pgkit.Migrated`: хук job'ов встаёт за миграциями при любом порядке модулей.

### Миграции

`pgstore.Migrations` — `pgkit.Source{Name: "bruteforcekit"}` (таблица версий
`schema_migrations_bruteforcekit`) с `migrations/*.sql` (embed).
`pgkit.MigrateModule` применяет его на старте автоматически, после чего `Module` сверяет
схему (`pgkit.CheckSchemaOnStart`): источник не применён — старт падает с `pgkit.ErrSchema`
и именем источника. Без fx — `pgkit.MigrateUpAll(ctx, dsn, cfg.LockTimeout,
pgstore.Migrations, ...)`. Таблица:

```sql
CREATE TABLE bruteforce_attempts (
    subject        TEXT        NOT NULL,
    ip             TEXT        NOT NULL,
    failed_count   INT         NOT NULL DEFAULT 0,
    locked_until   TIMESTAMPTZ,
    last_attempt   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (subject, ip)
);
CREATE INDEX bruteforce_attempts_last_attempt_idx ON bruteforce_attempts (last_attempt);
```

`Attempt` и `RecordSuccess` ходят по первичному ключу; индекс по `last_attempt`
обслуживает выборку батча в `Cleanup`.

## Тестирование

Интеграционные тесты (`pgstore/*_test.go`) поднимают реальный Postgres через
`testkit.StartPostgres(t, testkit.WithMigrations(pgstore.Migrations))`. Гейт
держит сам helper (`testkit.RequireDocker`): под `-short` тест пропускается,
собственного `testing.Short()` в тесте нет. Полный прогон требует Docker: без
него тест падает.

Покрытие: обратимость миграций (`testkit.MigrationLadder`: down `0002`
возвращает `bruteforce_attempts_locked_idx`), блокировка после `MaxFailures`
попыток и после единственной при `MaxFailures=1`, попытка под блокировкой строку
не пишет, независимость бакетов, бюджет субъекта (IPv4 и `/64` одной `/48`, под
одновременными попытками, выключенный, сброс успехом), `RetryAfter` по часам базы, длинный
subject по SHA-256, переучёт попытки при снятой между запросами блокировке, блокировка по
часам базы, сброс после
`RecordSuccess` (и на последней попытке окна), новое окно после истечения
блокировки, сохранение активной блокировки при поднятии порога и блокировка при
понижении, нормализация subject'а, канонизация `ip` и агрегация `/64`,
атомарность `Attempt` под конкурентными попытками
(`TestStore_ConcurrentAttempts`: из 50 проходят `MaxFailures`; бюджет субъекта 2 при
четырёх первых попытках разом), без дедлоков при `Attempt`, `RecordSuccess` (и в транзакции
вызывающего) и `Cleanup` вперемешку, `Attempt` в
транзакции (`ErrInTx`, строки нет) и откат успеха (счётчик остаётся), возврат попытки
(контракт `bruteforcetest.RunContract`, истёкшая блокировка, откат и коммит транзакции, поток
попыток и возвратов одной пары — `TestStore_RefundConcurrent`), `Cleanup`
(свежие и заблокированные строки, батчи, индекс миграции `0002`), метрики, отказ
`NewStore`/`Module` на невалидном конфиге, `NewConfig` с `ENV` и `NormalizeKey`.

Для юнит-тестов вызывающего кода без БД `bruteforcekit.Guard` подменяется
фейками из [`testkit/bruteforcetest`](../testkit/bruteforcetest/): `Permissive`
(всегда пропускает), `Locked{Until}` (всегда заблокирован, блокировка пары), `Recorder`
(запоминает пары `subject`/`ip` — `Attempts()`, `Successes()`, `Refunds()`), `Counting` (та
же политика в памяти, с бюджетом субъекта и возвратом: `N` попыток → lock, часы теста через
`clockkit.Tickable`). `bruteforcetest.RunContract(t, newGuard)` — общий контракт учёта и
возврата попыток: его проходят и `Counting`, и `pgstore.Store`, и на сломанном возврате
(ничего не возвращает, возвращает две или уводит счётчик ниже нуля) он краснеет.

Контракт фейки держат наравне с `pgstore`: пустой `subject`, `subject` с NUL или не в
UTF-8, пустой либо неразбираемый `ip` — `ErrInvalidKey` из любого метода,
`Attempt` внутри транзакции (фейк `pgtest` помечает ctx) — `ErrInTx`, и в
историю `Recorder` такой вызов не попадает. Проводка, которая отдаёт
guard'у пустой `ip`, падает в юнит-тесте, а не на проде. Ключ, как `pgstore`,
сворачивает только `Counting` (subject в нижнем регистре, IPv6 по
`Config.IPv6Prefix`) — у остальных фейков конфига нет, и `Recorder` хранит пару
как есть.

## Инварианты и подводные камни

- **Два счётчика: пара `(subject, ip)` и subject на всех адресах.** Пара блокируется
  строго (`MaxFailures`, `LockDuration`): неудачи одного логина с разных IP — разные
  строки. Субъект — коротко (`SubjectMaxFailures`, `SubjectLockDuration`): перебор
  аккаунта со многих адресов (одна `/48` даёт 65 536 бакетов `/64`) упирается в его
  бюджет, а держать чужой аккаунт закрытым можно лишь непрерывным потоком неудач. Цена на
  дефолтах (20 попыток, блокировка 1m): 20 неверных попыток с четырёх адресов закрывают
  владельцу вход на минуту, удерживать блокировку — 20 запросов в минуту; распределённый
  перебор при этом — не больше 28 800 попыток в сутки на аккаунт. Мягкая реакция вместо
  отказа (CAPTCHA, step-up) — у потребителя, по `LockState.Scope == ScopeSubject`. Лимит
  «M попыток на IP» против разных логинов — задача rate-limiter'а (`httpkit`).
- **Попытка учитывается до проверки секрета, своим коммитом.** `Attempt` —
  единственный вход request-path, и неудача ничего не требует от сервиса. В
  транзакции вызывающего (`Transactor.WithTx`) `Attempt` отвечает `ErrInTx`:
  откат на неверном пароле снял бы учёт, и перебор шёл бы без предела.
  `RecordSuccess` в транзакции допустим — её откат оставляет счётчик
  (fail-closed); без успеха окно пары продолжает копиться.
- **Параллельные попытки не обходят порог.** `Attempt` — один оператор: строка
  субъекта берётся `FOR UPDATE` первой, затем upsert строки пары. Одновременные
  попытки одного subject'а со всех адресов идут по очереди на строке субъекта (при
  `SubjectBudgetOff` — попытки пары на строке пары), и к проверке секрета успевают
  пройти не больше `MaxFailures` пары и `SubjectMaxFailures` субъекта, остальные
  получают `*LockState`. Лимит на параллельные запросы в целом — задача
  rate-limiter'а (`httpkit`), а не guard'а.
- **Окно закрывается блокировкой.** Попытка, на которой `failed_count` достигает
  `MaxFailures`, блокирует пару на `LockDuration`; попытки под активной
  блокировкой строку не трогают — ни счётчик, ни срок не растут. Как только
  блокировка истекла, следующая попытка открывает **новое** окно
  (`failed_count = 1`) — один раз попавший под lock пользователь не
  блокируется навсегда одной ошибкой в сутки.
- **Смена порога.** Изменённый `BRUTEFORCE_MAX_FAILURES` не снимает активные
  блокировки: строка, у которой `locked_until` в будущем, остаётся
  заблокированной до конца окна. После понижения порога попытка, чей счётчик
  его превысил, блокируется сразу.
- **`RecordSuccess` обнуляет историю.** Успешный вход удаляет строку пары
  `(subject, ip)` с накопленными неудачами и обнуляет окно субъекта (`failed_count = 0`,
  без блокировки) — строка субъекта остаётся до `Cleanup`. Частичный декремент — только
  `Refund` попытки, не дошедшей до проверки секрета.
- **Возврат — только непроверенной попытки.** `Refund` зовут на отказ проверки, а не на
  неверный пароль: тогда к проверке доходит не больше `MaxFailures` попыток окна, сколько бы
  отказов перегрузки ни было между ними, и под потоком, который держит хэшер полным,
  честный пользователь не блокируется своими повторами 503. Под одновременными попытками
  и возвратами одной пары `Attempt` перечитывает строку, если блокировка снялась между
  upsert'ом и чтением, — до 16 раз.
- **Unlock — пассивный, по времени.** Явного «разблокировать» нет: `Attempt`
  снова пропускает, как только `locked_until` оказывается в прошлом, а блокировку,
  поставленную попыткой без проверки секрета, снимает её `Refund`. Сама строка
  при этом остаётся до `Cleanup` (строка пары — или до `RecordSuccess`).
- **Скользящего окна нет.** Внутри окна неудачи не «истекают» сами: счётчик
  обнуляют `RecordSuccess`, истечение блокировки и `Cleanup` по
  `CleanupRetention`.
- **Cleanup-job обязателен.** Рост таблицы attacker-driven: строка заводится на
  каждую новую пару `(subject, ip)`, включая несуществующие subject'ы. Поэтому
  `pgstore.Module` без `timerkit.Module` в графе не собирается.
- **Всё время — часы базы.** `locked_until`, `last_attempt` и их сравнение в
  `Attempt`/`Cleanup` считаются через `NOW()` Postgres; рассинхрон часов между
  инстансами сервиса на блокировки не влияет. Внутри `pgkit.Transactor.WithTx`
  `NOW()` — момент начала транзакции.
- **`Cleanup` не трогает активные блокировки.** Удаляются только разблокированные
  строки старше `CleanupRetention`; заблокированная строка переживает `Cleanup`
  независимо от возраста.
- **core+pgstore split.** Интерфейсы и `Config` — в `bruteforcekit`, SQL и fx —
  в `pgstore`. Корневой пакет `Module` не экспортирует; единственный fx-вход —
  `pgstore.Module`, а `bruteforcekit.Config` приложение провайдит явно (кит его
  сам в граф не кладёт).
