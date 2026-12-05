package redisfx

import (
	"github.com/raf555/scraper/pkg/redis"
	"github.com/raf555/salome/config/v1"
	redispkg "github.com/redis/go-redis/v9"
	"go.uber.org/fx"
)

var Module = fx.Module(
	"redis",
	fx.Provide(config.LoadConfigTo[redis.Config], fx.Private),
	fx.Provide(
		fx.Annotate(
			redis.New,
			fx.OnStop(func(r redispkg.UniversalClient) error {
				return r.Close()
			}),
		),
	),
	fx.Provide(redis.NewRateLimiter),
)
