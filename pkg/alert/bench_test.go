package alert_test

import (
	"context"
	"testing"

	sdkmetric "go.opentelemetry.io/otel/sdk/metric"

	"github.com/raf555/scraper/pkg/alert"
)

// BenchmarkRecord measures one alert on a real OTel SDK meter provider.
func BenchmarkRecord(b *testing.B) {
	mp := sdkmetric.NewMeterProvider(sdkmetric.WithReader(sdkmetric.NewManualReader()))
	counter, err := alert.New(mp)
	if err != nil {
		b.Fatalf("alert.New: %v", err)
	}
	ctx := context.Background()
	b.ReportAllocs()
	for b.Loop() {
		counter.Record(ctx, alert.UnretryableProcess, "job.bench")
	}
}
