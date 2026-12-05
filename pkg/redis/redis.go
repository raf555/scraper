package redis

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/redis/go-redis/extra/redisotel/v9"
	"github.com/redis/go-redis/v9"
)

type Config struct {
	URI string `env:"REDIS_URI,required"`
}

func New(config Config) (redis.UniversalClient, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	opt, err := redis.ParseURL(config.URI)
	if err != nil {
		return nil, err
	}

	client := redis.NewClient(opt)

	if err := client.Ping(ctx).Err(); err != nil {
		return nil, err
	}

	if err := redisotel.InstrumentTracing(client,
		redisotel.WithCommandFilter(otelFilter),
		redisotel.WithCommandsFilter(func(cmds []redis.Cmder) bool {
			return slices.ContainsFunc(cmds, otelFilter)
		}),
	); err != nil {
		return nil, err
	}

	if err := redisotel.InstrumentMetrics(client); err != nil {
		return nil, err
	}

	return client, nil
}

func otelFilter(cmd redis.Cmder) bool {
	if strings.ToLower(cmd.Name()) == "ping" {
		return true
	}

	return redisotel.DefaultCommandFilter(cmd)
}
