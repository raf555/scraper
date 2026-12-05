package mongodb

import (
	"context"
	"fmt"
	"time"

	"github.com/raf555/scraper/pkg/pod"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
	"go.mongodb.org/mongo-driver/v2/mongo/readpref"
	"go.opentelemetry.io/contrib/instrumentation/go.mongodb.org/mongo-driver/v2/mongo/otelmongo"
)

type Config struct {
	URI          string `env:"MONGO_URI,required"`
	DatabaseName string `env:"MONGO_DB_NAME,required"`
}

// Connect connects to MongoDB, pings the primary, and returns the client with the configured database. Each command
// gets an OTel span. Wrap the database in [New] for per-operation metrics.
//
// Pool sizing comes from the URI, e.g. ?minPoolSize=1&maxPoolSize=10.
func Connect(ctx context.Context, cfg Config) (*mongo.Client, *mongo.Database, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	opts := options.Client().
		ApplyURI(cfg.URI).
		SetMonitor(otelmongo.NewMonitor())
	// The server's logs and currentOp then show which workload sent each command. An appName in the URI wins.
	if opts.AppName == nil {
		opts.SetAppName(pod.ContainerName())
	}

	client, err := mongo.Connect(opts)
	if err != nil {
		return nil, nil, fmt.Errorf("connecting to mongodb: %w", err)
	}

	if err := client.Ping(ctx, readpref.Primary()); err != nil {
		_ = client.Disconnect(ctx)
		return nil, nil, fmt.Errorf("pinging mongodb: %w", err)
	}

	return client, client.Database(cfg.DatabaseName), nil
}
