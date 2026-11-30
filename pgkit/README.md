# pgkit

Фасад поверх [pgx/v5](https://github.com/jackc/pgx): пул соединений (`pgxpool` с
сессионными таймаутами), `*pgkit.DB` для запросов, `Transactor` с проброской
транзакции через `context`, migrate-runner (advisory-lock + независимые
источники миграций поверх
[golang-migrate](https://github.com/golang-migrate/migrate)), маппинг pg-ошибок в
булевы предикаты, health-пробы (`healthkit.Probe`) и опциональная
read-replica (`ReadWriteDB`). Из коробки: метрики `pg_pool_*` (label `role`)
через глобальный OTel Meter и спаны через
[otelpgx](https://github.com/exaring/otelpgx).

Кит даёт сервису соединение, надёжность пула и атомарность записи; SQL, схема и
доменные репозитории — на стороне потребителя.

## Импорт

```go
import "git.stit.tech/stit-core/golibinfra/pgkit"
```

Версия и `go get` — см. [корневой README § Использование в проекте](../README.md#использование-в-проекте).

## Быстрый старт

```go
fx.New(
    logkit.Module,       // логгер пула: WARN, если остановку держит занятое соединение
    pgkit.Module,        // *pgxpool.Pool, *pgkit.DB, pgkit.Transactor, *pgkit.ReadWriteDB
    pgkit.MigrateModule, // миграции китов (группа pgkit.migrations) + PG_MIGRATIONS_PATH в OnStart
    fx.Provide(pgkit.NewPoolConfig, pgkit.NewMigrateRunnerConfig, logkit.NewConfig),
    healthkit.ProvideProbe(pgkit.Probe), // SELECT 1 в /ready

    // Запрос — в OnStart: Invoke идёт при сборке графа, когда миграции ещё не применены.
    // Зависимость от pgkit.Migrated ставит хук после них.
    fx.Invoke(func(lc fx.Lifecycle, db *pgkit.DB, tx pgkit.Transactor, _ pgkit.Migrated) {
        lc.Append(fx.Hook{OnStart: func(ctx context.Context) error {
            return tx.WithTx(ctx, func(ctx context.Context) error {
                _, err := db.Exec(ctx, `INSERT INTO users(email) VALUES ($1)`, "a@b.c")
                return err // ошибка или panic → Rollback, nil → Commit
            })
        }})
    }),
)
```

Минимальный ENV: `PG_DSN`; каталог миграций приложения — `PG_MIGRATIONS_PATH` (default
`/migrations`, без своих миграций — `-`; каталога нет или в нём нет `*.up.sql` — ошибка старта
с именем каталога и переменной). Таблицу `users` создаёт
миграция из него: хук сниппета идёт после миграций и на пустой базе, его ошибка — ошибка старта.
`Module` сам Config'и не провайдит — их регистрирует
caller (`NewPoolConfig`/`NewMigrateRunnerConfig` или App-структура), и каждый из
них валидирует прочитанное (`errors.Is(err, pgkit.ErrConfig)`).
`fx.Provide(pgkit.NewReplicaConfig)` нужен только там, где есть реплика:
`ReplicaConfig` — опциональная зависимость. Запрос внутри `WithTx` атомарно идёт
в транзакцию из `ctx`; вне неё — в пул.

> Прямые конструкторы (`NewPool`, `NewDB`, `NewPoolTransactor`,
> `NewReadWriteDB`) доступны для тестов и не-fx-кода, но менее идиоматичны.

## Документация

- [docs/architecture.md](docs/architecture.md) — устройство пула, `DB`-фасада,
  `Transactor`, migrate-runner'а (advisory-lock + таблица версий на источник),
  read-replica и маппинга ошибок; проектные решения (WHY).
- [docs/configuration.md](docs/configuration.md) — полный справочник ENV
  (`PoolConfig` + `ReplicaConfig` + `MigrateRunnerConfig`) и тюнинг пула.
- [docs/observability.md](docs/observability.md) — метрики `pg_pool_*` (9 шт.),
  label `role`, спаны `otelpgx`, health-пробы (единый источник правды).
- [docs/usage.md](docs/usage.md) — рецепты: fx Module, транзакции, обработка
  pg-ошибок, миграции (киты + приложение), read-replica, health-пробы.
- [docs/testing.md](docs/testing.md) — интеграционные тесты через
  `testkit.StartPostgres`, in-memory миграции, проверка метрик пула.

## Инварианты

- Нули размеров и таймаутов пула в `PoolConfig` означают дефолт pgxpool, а не
  «выключено»: `PoolConfig{DSN: dsn}` — рабочий пул. Ноль сессионного таймаута
  (`StatementTimeout`, `IdleInTxSessionTimeout`, `LockTimeout`) — без лимита: он уходит
  в соединение и перекрывает настройку роли и базы.
- `Validate` у всех трёх конфигов валит старт с `pgkit.ErrConfig`, а не первый
  запрос.
- Ошибка `fn` из `WithTx` не оборачивается; ошибка отката присоединяется через
  `errors.Join` и никогда не подменяет причину. Вложенный `WithTxOptions` идёт во внешней
  транзакции, а строже её (изоляция выше или `ReadOnly` внутри `ReadWrite`) —
  `pgkit.ErrNestedTxStricter`.
- Миграции идут под advisory-lock'ом: из одновременно стартующих инстансов
  применяет ровно один. Дедлайн прогона у прямых `MigrateUp*` ставит
  вызывающий, у `MigrateModule` — `PG_MIGRATE_TIMEOUT`; он прерывает и идущий оператор.
  Оператор миграции ждёт блокировку не дольше lock timeout (`PG_MIGRATE_LOCK_TIMEOUT`) и столько
  же держит за собой запросы к таблице.
- Хук `OnStart`, которому нужна схема, зависит от `pgkit.Migrated`, а не от
  позиции модуля в `fx.New`. Хранилище кита со своими миграциями сверяет их на старте
  (`pgkit.CheckSchemaOnStart`): без миграций — `pgkit.ErrSchema` с именем источника.
- Остановка пула ждёт занятые соединения две трети остатка бюджета `OnStop`, затем пишет WARN
  с их числом: треть остаётся хукам после пула.
