package mongodbfx

import (
	"context"

	"github.com/raf555/scraper/pkg/mongodb"
	"github.com/raf555/salome/config/v1"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.uber.org/fx"
)

var Module = fx.Module(
	"mongodb",
	fx.Provide(config.LoadConfigTo[mongodb.Config], fx.Private),
	fx.Provide(
		fx.Annotate(
			mongodb.New,
			fx.OnStop(func(ctx context.Context, c *mongo.Client) error {
				return c.Disconnect(ctx)
			}),
		),
	),
)
