package redisfx

import (
	"github.com/raf555/scraper/pkg/redis"
	"github.com/raf555/salome/config/v1"
	redispkg "github.com/redis/go-redis/v9"
	"go.opentelemetry.io/otel/metric"
	"go.uber.org/fx"
)

// Module provides *redis.Client, whose metrics label this Redis "main", plus the raw go-redis client and a rate
// limiter on it.
var Module = fx.Module(
	"redis",
	fx.Provide(config.LoadConfigTo[redis.Config], fx.Private),
	fx.Provide(
		fx.Annotate(
			redis.Connect,
			fx.OnStop(func(r redispkg.UniversalClient) error {
				return r.Close()
			}),
		),
	),
	fx.Provide(
		func(client redispkg.UniversalClient, mp metric.MeterProvider) (*redis.Client, error) {
			return redis.New(client, mp, "main")
		},
	),
	fx.Provide(redis.NewRateLimiter),
)
