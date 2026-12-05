package postgres

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/exaring/otelpgx"
	"github.com/jackc/pgx/v5/multitracer"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/tracelog"
	"github.com/raf555/scraper/pkg/pod"
)

type Config struct {
	URI string `env:"POSTGRES_URI,required"`
}

// NewPool connects to Postgres and pings it. Each query gets an OTel span,
// and pgx warnings and errors go to logger.
//
// Pool sizing comes from the URI, e.g. ?pool_min_conns=1&pool_max_conns=10.
func NewPool(ctx context.Context, cfg Config, logger *slog.Logger) (*pgxpool.Pool, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	pgCfg, err := pgxpool.ParseConfig(cfg.URI)
	if err != nil {
		return nil, fmt.Errorf("parsing postgres uri: %w", err)
	}
	// pg_stat_activity then shows which workload holds each connection. An application_name in the URI wins.
	if _, ok := pgCfg.ConnConfig.RuntimeParams["application_name"]; !ok {
		pgCfg.ConnConfig.RuntimeParams["application_name"] = pod.ContainerName()
	}

	pgCfg.ConnConfig.Tracer = multitracer.New(
		&tracelog.TraceLog{
			Logger:   slogLogger(logger.With(slog.String("label", "postgres"))),
			LogLevel: tracelog.LogLevelWarn,
		},
		otelpgx.NewTracer(),
	)

	pool, err := pgxpool.NewWithConfig(ctx, pgCfg)
	if err != nil {
		return nil, fmt.Errorf("creating postgres pool: %w", err)
	}

	if err := otelpgx.RecordStats(pool); err != nil {
		pool.Close()
		return nil, fmt.Errorf("recording postgres pool stats: %w", err)
	}

	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("pinging postgres: %w", err)
	}

	return pool, nil
}

func slogLogger(l *slog.Logger) tracelog.Logger {
	return tracelog.LoggerFunc(func(ctx context.Context, level tracelog.LogLevel, msg string, data map[string]any) {
		attrs := make([]slog.Attr, 0, len(data))
		for k, v := range data {
			attrs = append(attrs, slog.Any(k, v))
		}
		l.LogAttrs(ctx, slogLevel(level), msg, attrs...)
	})
}

func slogLevel(level tracelog.LogLevel) slog.Level {
	switch level {
	case tracelog.LogLevelTrace, tracelog.LogLevelDebug:
		return slog.LevelDebug
	case tracelog.LogLevelInfo:
		return slog.LevelInfo
	case tracelog.LogLevelWarn:
		return slog.LevelWarn
	default:
		return slog.LevelError
	}
}
