package mongodbfx

import (
	"context"

	"github.com/raf555/scraper/pkg/mongodb"
	"github.com/raf555/salome/config/v1"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.opentelemetry.io/otel/metric"
	"go.uber.org/fx"
)

// Module provides *mongodb.DB, whose metrics label this database "main", plus the driver's *mongo.Client and
// *mongo.Database under it.
var Module = fx.Module(
	"mongodb",
	fx.Provide(config.LoadConfigTo[mongodb.Config], fx.Private),
	fx.Provide(
		fx.Annotate(
			mongodb.Connect,
			fx.OnStop(func(ctx context.Context, c *mongo.Client) error {
				return c.Disconnect(ctx)
			}),
		),
	),
	fx.Provide(
		func(db *mongo.Database, mp metric.MeterProvider) (*mongodb.DB, error) {
			return mongodb.New(db, mp, "main")
		},
	),
)
