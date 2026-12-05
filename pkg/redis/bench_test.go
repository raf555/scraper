package redis_test

import (
	"context"
	"testing"

	sdkmetric "go.opentelemetry.io/otel/sdk/metric"

	"github.com/raf555/scraper/pkg/redis"
)

// BenchmarkTrack measures what the wrapper adds to every Redis command: timing it and recording the metric on a real
// OTel SDK meter provider. The command itself isn't included.
func BenchmarkTrack(b *testing.B) {
	client, err := redis.New(nil, sdkmetric.NewMeterProvider(sdkmetric.WithReader(sdkmetric.NewManualReader())), "bench")
	if err != nil {
		b.Fatalf("redis.New: %v", err)
	}
	ctx := context.Background()
	b.ReportAllocs()
	for b.Loop() {
		redis.Track(ctx, client, "bench_get", "get")(nil)
	}
}
