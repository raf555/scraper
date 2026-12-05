package mongodb_test

import (
	"context"
	"testing"

	"github.com/raf555/scraper/pkg/mongodb"
	"go.mongodb.org/mongo-driver/v2/mongo"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
)

// BenchmarkTrack measures what the wrapper adds to every operation: timing it and recording the metric on a real OTel
// SDK meter provider. The operation itself isn't included.
func BenchmarkTrack(b *testing.B) {
	// Connect doesn't dial, so the collection exists without a server.
	client, err := mongo.Connect()
	if err != nil {
		b.Fatalf("mongo.Connect: %v", err)
	}
	db, err := mongodb.New(client.Database("bench"), sdkmetric.NewMeterProvider(sdkmetric.WithReader(sdkmetric.NewManualReader())), "bench")
	if err != nil {
		b.Fatalf("mongodb.New: %v", err)
	}
	items := db.Collection("items")
	ctx := context.Background()
	b.ReportAllocs()
	for b.Loop() {
		mongodb.Track(ctx, items, "bench_get", "find_one")(nil)
	}
}
