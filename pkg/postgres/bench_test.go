package postgres_test

import (
	"context"
	"testing"
	"time"

	sdkmetric "go.opentelemetry.io/otel/sdk/metric"

	"github.com/raf555/scraper/pkg/postgres"
)

// BenchmarkQueryOverhead measures what the wrapper adds to every query: reading sqlc's query name and recording the
// metric on a real OTel SDK meter provider. The query itself isn't included.
func BenchmarkQueryOverhead(b *testing.B) {
	db, err := postgres.New(nil, sdkmetric.NewMeterProvider(sdkmetric.WithReader(sdkmetric.NewManualReader())), "bench")
	if err != nil {
		b.Fatalf("postgres.New: %v", err)
	}
	const query = "-- name: ListUsers :many\nSELECT id, name FROM users WHERE team_id = $1 ORDER BY id DESC LIMIT $2"
	ctx := context.Background()

	b.Run("query_name", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			_ = postgres.QueryName(query)
		}
	})
	b.Run("record", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			postgres.Record(ctx, db, "ListUsers", time.Now(), nil)
		}
	})
}
