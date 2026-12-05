# scraper

Scraper service. Built on [backend-template-go](https://github.com/raf555/backend-template-go): Uber FX for dependency injection, typed HTTP handlers on Gin, OpenTelemetry, and SSE streaming.

## Requirements

- Go 1.27.4 or newer (see `go.mod`)
- Docker, to build the image locally
- [golangci-lint](https://golangci-lint.run) v2, to run the same lint as CI

## Run

```sh
cp .env.example .env
go run ./cmd/scraper
curl localhost:8888/healthz
```

The app loads `.env` from the working directory. To load a different file, pass `configfx.WithEnvFilename("path/to/file")` to `fxapp.Run` in [cmd/scraper/main.go](cmd/scraper/main.go).

Two groups of settings come from the process environment only, not from `.env`:

| Variable | Effect |
|----------|--------|
| `OTEL_EXPORTER_OTLP_ENDPOINT` | Turns on OpenTelemetry traces and metrics. Leave unset to run with no-op telemetry. The standard `OTEL_*` variables apply. |
| `INFISICAL_*` | Setting `INFISICAL_SITE_URL` makes the app load config from Infisical with Kubernetes auth instead of `.env`. The other three `INFISICAL_*` variables become required. |

Docker:

```sh
docker build --build-arg VERSION=dev -t scraper .
docker run --rm -p 8888:8888 -e SERVICE_NAME=scraper scraper
```

## Development

```sh
go build ./...
go test -race ./...
golangci-lint run
go run golang.org/x/vuln/cmd/govulncheck@latest ./...
```

CI runs these on pushes and pull requests to `main` ([go.yml](.github/workflows/go.yml)).

## Release

Pushing a `v*` tag runs [deploy.yml](.github/workflows/deploy.yml). It builds `ghcr.io/<owner>/scraper` and bumps the image tag in `apps/scraper/values.yaml` of raf555/argocd. The workflow needs the `DEPLOYMENT_TOKEN` Actions secret with write access to raf555/argocd.

```sh
git tag v0.1.0
git push origin v0.1.0
```

The tag becomes the image tag and the value of `version.Version` in the binary.

## Structure

```
cmd/scraper/        entry point
internal/           app-specific code (config, logger, otel, health)
pkg/                reusable packages (http server and client, rate limiter, redis, postgres, mongodb, job, alert, broadcast, fxapp)
```

## Endpoints

| Method | Path | Description |
|--------|------|-------------|
| `GET` | `/healthz` | Health check |

## Adding a controller

1. Create your package under `internal/`:

```go
// internal/myfeature/controller.go
package myfeature

type Controller struct{}

func NewController() *Controller { return &Controller{} }

func (c *Controller) MustRegisterRoutes(g *gin.Engine, opt *server.RegisterOptions) {
    g.GET("/my-route", handler.MakeHandler(c.MyHandler, handler.DefaultRequestBinder[MyRequest]))
}

func (c *Controller) MyHandler(ctx context.Context, req *MyRequest) (*MyResponse, error) {
    // ...
}
```

2. Create an FX module:

```go
// internal/myfeature/myfeaturefx/fx.go
package myfeaturefx

var Module = serverfx.ControllerProviderLegacy(myfeature.NewController)
```

3. Wire it in `cmd/scraper/main.go`:

```go
fxapp.Run(ctx,
    // ...
    myfeaturefx.Module,
    serverfx.ServerInvoker,
)
```

## Handler types

| Function | Use case |
|----------|----------|
| `handler.MakeHandler` | Standard endpoint with request binding |
| `handler.MakeSimpleHandler` | No request params |
| `handler.MakeRedirectHandler` | Redirect with params |
| `handler.MakeSimpleRedirectHandler` | Redirect without params |
| `streamer.Handler` | SSE stream with request binding |
| `streamer.SimpleHandler` | SSE stream without params |

`streamer` is a `*handler.Streamer`. Get one from `handler.StreamerFactory`.

## Datastores

The template ships fx modules for Redis, PostgreSQL and MongoDB. None of them is wired in, so the app starts without any database. To use one, set its variables in `.env` (see [.env.example](.env.example)) and add its module to `fxapp.Run` in [cmd/scraper/main.go](cmd/scraper/main.go).

| Module | Env | Provides |
|--------|-----|----------|
| `redisfx.Module` | `REDIS_URI` | `*redis.Client`, `redis.UniversalClient`, `*redis_rate.Limiter` |
| `postgresfx.Module` | `POSTGRES_URI` | `*postgres.DB`, `*pgxpool.Pool` |
| `postgresfx.ListenerModule` | `POSTGRES_LISTENER_RECONNECT_DELAY` (default `5s`) | Runs `LISTEN` for your handlers; needs `postgresfx.Module` |
| `mongodbfx.Module` | `MONGO_URI`, `MONGO_DB_NAME` | `*mongodb.DB`, `*mongo.Client`, `*mongo.Database` (driver v2) |

Each constructor pings the database at startup, so a bad URI stops the app before it serves traffic. Each module closes its client when the app stops, and every query or command gets an OTel span. The Postgres pool also logs pgx warnings and errors through the app logger.

Each connection carries the workload's name from `CONTAINER_NAME` (`local-<os user>` when unset), as the Redis client name, the Postgres `application_name` and the MongoDB `appName`. Set it in your deployment to see which binary holds which connections in `CLIENT LIST`, `pg_stat_activity` or MongoDB's logs. A name set in the URI wins.

Pool sizes come from the URIs: `pool_min_conns` and `pool_max_conns` for Postgres, `minPoolSize` and `maxPoolSize` for MongoDB, `min_idle_conns` and `pool_size` for Redis.

### Postgres queries

Inject `*postgres.DB` and pass it to sqlc's `New`, since it implements sqlc's `DBTX`. Each query records its duration in the `postgres.query.duration` histogram, labeled by the name sqlc puts in its `-- name: ListUsers :many` comment. For hand-written SQL, use the methods that take the name as an argument:

```go
user, err := db.Get[User](ctx, "GetUser", "SELECT id, email FROM users WHERE id = $1", id)
users, err := db.Select[User](ctx, "ListUsers", "SELECT id, email FROM users")
_, err = db.ExecNamed(ctx, "DeleteOldUsers", "DELETE FROM users WHERE deleted_at < $1", cutoff)
```

`db.Transact(ctx, fn)` runs `fn` in one transaction. Every query inside `fn` that uses the ctx `fn` receives joins it, sqlc queries included, and a nested `Transact` joins the outer one. `postgres.IsErrorDuplicate`, `IsErrorNoRows`, `IsErrorRetryable` and `ErrorConstraint` classify the errors you get back.

### Redis commands

Inject `*redis.Client`. Every method takes an operation name for the `redis.command.duration` histogram, such as `"session_get"`. `Set` and `SetNX` reject a TTL that isn't positive. A missing key from `Get` or `GetJSON` returns `ok == false` instead of an error. The raw `redis.UniversalClient` stays available for commands the wrapper doesn't cover.

### MongoDB operations

Inject `*mongodb.DB` and take a collection from it. Every method takes an operation name for the `mongodb.operation.duration` histogram, and the reads decode into your type:

```go
users := db.Collection("users")
user, ok, err := users.FindOne[User](ctx, "user_get_by_email", bson.M{"email": email})
active, err := users.Find[User](ctx, "user_list_active", bson.M{"active": true})
_, err = users.UpdateOne(ctx, "user_deactivate", bson.M{"_id": id}, bson.M{"$set": bson.M{"active": false}})
```

`FindOne` and `FindOneAndUpdate` return `ok == false` for no match instead of an error. `db.Transact(ctx, fn)` runs `fn` in one transaction, and every operation inside it that uses the ctx `fn` receives joins it. The driver runs `fn` again after a transient error such as a write conflict, so `fn` must be safe to repeat. Transactions need a replica set. `mongodb.IsErrorDuplicate`, `IsErrorTimeout` and `IsErrorRetryable` classify the errors you get back, and `Raw()` gives you the driver's collection for anything else.

### Testing against Redis

`redistest.New(t)` starts an in-process [miniredis](https://github.com/alicebob/miniredis), so Redis tests run with plain `go test`.

### Postgres LISTEN/NOTIFY

Add `postgresfx.ListenerModule` next to `postgresfx.Module`, then register one handler per channel:

```go
postgresfx.ListenerHandler(func(log *slog.Logger) postgres.ChannelHandler {
    return postgres.ChannelHandler{
        Channel: "order_created",
        Handler: pgxlisten.HandlerFunc(func(ctx context.Context, n *pgconn.Notification, _ *pgx.Conn) error {
            log.InfoContext(ctx, "order created", slog.String("payload", n.Payload))
            return nil
        }),
    }
}),
```

The listener opens its own connection with the pool's settings, so it doesn't take a pool slot. It reconnects after `POSTGRES_LISTENER_RECONNECT_DELAY` when the connection drops, and logs the error. On shutdown it closes the connection before the pool closes. Handlers run one at a time on the listener's connection, so hand slow work to a goroutine.

## Rate limiting

[ratelimit](pkg/http/server/middlewares/ratelimit/rate_limiter.go) is a gin middleware backed by Redis through [redis_rate](https://github.com/go-redis/redis_rate).

1. Wire `redisfx.Module` and set `REDIS_URI` (see [Datastores](#datastores)).
2. Inject the `*redis_rate.Limiter` into your controller and put the middleware in front of a route:

```go
g.GET("/my-route",
    ratelimit.MultiRateLimiter(c.limiter,
        ratelimit.NamedLimit{
            Name:    "my_route_ip",
            Enabled: func() bool { return true },
            Limit:   func() redis_rate.Limit { return redis_rate.PerMinute(30) },
            KeyFn:   ratelimit.LimitByIP("ratelimit:my_route"),
        },
        ratelimit.NamedLimit{
            Name:    "my_route_global",
            Enabled: func() bool { return true },
            Limit:   func() redis_rate.Limit { return redis_rate.PerMinute(600) },
            KeyFn:   ratelimit.LimitGlobally("ratelimit:my_route"),
        },
    ),
    handler.MakeHandler(c.MyHandler, handler.DefaultRequestBinder[MyRequest]),
)
```

The middleware checks every enabled limit in parallel and blocks the request if any one of them is exhausted. It sets `X-RateLimit-*` headers from the tightest limit, plus `Retry-After` when it blocks. A blocked request gets 429; a Redis failure gets 503.

`Enabled` and `Limit` run on each request, so you can feed them from dynamic config. To decide yourself what happens to a limited request, use `MultiRateLimiterLax` and read the result in your handler with `ratelimit.RateLimitFromContext`.

## Background jobs

[job](pkg/job/job.go) runs a job with a root span, retries with backoff, logs, the `job.run.duration` histogram, and an alert when the last attempt fails. Wire `alertfx.Module` and `jobfx.Module`, then write a handler with `Run` and `Schedule`:

```go
type SweeperConfig struct {
    Job   job.Config `env:",prefix=SWEEPER_JOB_"`       // SWEEPER_JOB_MODE, SWEEPER_JOB_INTERVAL
    Retry job.Retry  `env:",prefix=SWEEPER_JOB_RETRY_"` // SWEEPER_JOB_RETRY_MAX_ATTEMPTS, SWEEPER_JOB_RETRY_MAX_DELAY
}

type Sweeper struct {
    exec *job.Executor
    cfg  SweeperConfig
    db   *postgres.DB
}

func NewSweeper(deps job.Deps, cfg SweeperConfig, db *postgres.DB) *Sweeper {
    return &Sweeper{
        exec: job.New("session.Sweeper", deps),
        cfg:  cfg,
        db:   db,
    }
}

func (s *Sweeper) Run(ctx context.Context) error {
    return s.exec.Exec(ctx, "DeleteExpired", func(ctx context.Context) error {
        _, err := s.db.ExecNamed(ctx, "DeleteExpiredSessions", "DELETE FROM sessions WHERE expires_at < now()")
        return err
    }, s.cfg.Retry)
}

func (s *Sweeper) Schedule() (job.Mode, time.Duration) {
    return s.cfg.Job.Mode, s.cfg.Job.Interval
}
```

Register it with `jobfx.Provide(func(s *Sweeper) job.Handler { return s })`. With `periodic`, the job runs every interval, starting one interval after startup, until the app stops, and a stop waits for a run in progress. With `once`, it runs one time and shuts the app down, exiting non-zero if the run failed, so the binary fits a Kubernetes CronJob. Give a `once` binary nothing else that should keep running.

## Alerts

`alertfx.Module` provides an `alert.Recorder`. Call `Record(ctx, alert.BusinessAnomaly, "order.negative_total")` where something needs a person's attention, and point alert rules at `triggered_alert_counter`, filtered by its `type` label. Keep the description a fixed string, since it becomes a metric label. In tests, use `alerttest.Recorder` and read what was recorded with `Alerts()`.
