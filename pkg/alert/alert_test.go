package alert_test

import (
	"maps"
	"testing"

	"go.opentelemetry.io/otel/attribute"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"

	"github.com/raf555/scraper/pkg/alert"
)

// TestCounterRecord checks that every alert is counted under its type and description.
func TestCounterRecord(t *testing.T) {
	t.Parallel()

	reader := sdkmetric.NewManualReader()
	counter, err := alert.New(sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader)))
	if err != nil {
		t.Fatalf("alert.New() error = %v", err)
	}
	ctx := t.Context()
	counter.Record(ctx, alert.UnretryableProcess, "job.sync")
	counter.Record(ctx, alert.UnretryableProcess, "job.sync")
	counter.Record(ctx, alert.BusinessAnomaly, "order.total")

	var rm metricdata.ResourceMetrics
	if err := reader.Collect(ctx, &rm); err != nil {
		t.Fatalf("reader.Collect: %v", err)
	}
	got := map[string]int64{}
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			sum, ok := m.Data.(metricdata.Sum[int64])
			if m.Name != "triggered_alert_counter" || !ok {
				continue
			}
			for _, dp := range sum.DataPoints {
				typ, _ := dp.Attributes.Value(attribute.Key("type"))
				desc, _ := dp.Attributes.Value(attribute.Key("description"))
				got[typ.AsString()+" "+desc.AsString()] = dp.Value
			}
		}
	}
	want := map[string]int64{
		"unretryable_process job.sync": 2,
		"business_anomaly order.total": 1,
	}
	if !maps.Equal(got, want) {
		t.Errorf("counts = %v, want %v", got, want)
	}
}
