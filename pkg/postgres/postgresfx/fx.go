package postgresfx

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/raf555/scraper/pkg/postgres"
	"github.com/raf555/salome/config/v1"
	"go.opentelemetry.io/otel/metric"
	"go.uber.org/fx"
)

const listenerHandlersGroup = `group:"postgres.listener_handlers"`

// Module provides *postgres.DB, whose metrics label this database "main", and the *pgxpool.Pool under it.
var Module = fx.Module(
	"postgres",
	fx.Provide(config.LoadConfigTo[postgres.Config], fx.Private),
	fx.Provide(
		fx.Annotate(
			postgres.NewPool,
			fx.OnStop(func(p *pgxpool.Pool) {
				p.Close()
			}),
		),
	),
	fx.Provide(
		func(pool *pgxpool.Pool, mp metric.MeterProvider) (*postgres.DB, error) {
			return postgres.New(pool, mp, "main")
		},
	),
)

// ListenerModule runs a [postgres.Listener] for the app's lifetime with every
// handler provided through [ListenerHandler]. It needs [Module].
var ListenerModule = fx.Module(
	"postgres_listener",
	fx.Provide(config.LoadConfigTo[postgres.ListenerConfig], fx.Private),
	fx.Provide(
		fx.Annotate(
			postgres.NewListener,
			fx.ParamTags(``, ``, ``, ``, listenerHandlersGroup),
			fx.OnStart(func(l *postgres.Listener) {
				l.Start()
			}),
			fx.OnStop(func(ctx context.Context, l *postgres.Listener) error {
				return l.Stop(ctx)
			}),
		),
	),
	fx.Invoke(func(*postgres.Listener) {}),
)

// ListenerHandler adds a handler to [ListenerModule]. constructor must return
// [postgres.ChannelHandler], optionally with an error.
func ListenerHandler(constructor any) fx.Option {
	return fx.Provide(
		fx.Annotate(
			constructor,
			fx.ResultTags(listenerHandlersGroup),
		),
	)
}
