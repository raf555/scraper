package redis

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/raf555/scraper/pkg/pod"
	"github.com/redis/go-redis/extra/redisotel/v9"
	"github.com/redis/go-redis/v9"
)

type Config struct {
	URI string `env:"REDIS_URI,required"`
}

// Connect opens a single-node client from the URI, adds OTel tracing and pool metrics, and pings it. Wrap the result
// in [New] for per-operation metrics.
func Connect(ctx context.Context, cfg Config) (redis.UniversalClient, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	opt, err := redis.ParseURL(cfg.URI)
	if err != nil {
		return nil, fmt.Errorf("parsing redis uri: %w", err)
	}
	// CLIENT LIST then shows which workload holds each connection. A client_name in the URI wins.
	opt.ClientName = cmp.Or(opt.ClientName, pod.ContainerName())

	client := redis.NewClient(opt)

	if err := redisotel.InstrumentTracing(client,
		redisotel.WithCommandFilter(otelFilter),
		redisotel.WithCommandsFilter(func(cmds []redis.Cmder) bool {
			return slices.ContainsFunc(cmds, otelFilter)
		}),
	); err != nil {
		_ = client.Close()
		return nil, fmt.Errorf("instrumenting redis tracing: %w", err)
	}

	if err := redisotel.InstrumentMetrics(client); err != nil {
		_ = client.Close()
		return nil, fmt.Errorf("instrumenting redis metrics: %w", err)
	}

	if err := client.Ping(ctx).Err(); err != nil {
		_ = client.Close()
		return nil, fmt.Errorf("pinging redis: %w", err)
	}

	return client, nil
}

// otelFilter reports whether a command gets no span: pings, plus what redisotel already skips, like AUTH.
func otelFilter(cmd redis.Cmder) bool {
	if strings.ToLower(cmd.Name()) == "ping" {
		return true
	}

	return redisotel.DefaultCommandFilter(cmd)
}
