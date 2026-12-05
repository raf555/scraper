package metrix_test

import (
	"sync"
	"sync/atomic"
	"testing"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"

	"github.com/raf555/scraper/pkg/metrix"
)

// TestAttributeCache checks that each key's attributes are built once, even when many goroutines ask at once, and
// that the option carries them.
func TestAttributeCache(t *testing.T) {
	t.Parallel()

	var builds atomic.Int64
	cache := metrix.NewAttributeCache(func(outcome string) []attribute.KeyValue {
		builds.Add(1)
		return []attribute.KeyValue{
			attribute.String("outcome", outcome),
		}
	})

	var wg sync.WaitGroup
	for range 50 {
		wg.Go(func() {
			cache.Option("acked")
			cache.Option("nacked")
		})
	}
	wg.Wait()

	if got := builds.Load(); got != 2 {
		t.Errorf("built %d times, want once per key", got)
	}
	attrs := metric.NewRecordConfig([]metric.RecordOption{cache.Option("acked")}).Attributes()
	if v, ok := attrs.Value("outcome"); !ok || v.AsString() != "acked" {
		t.Errorf("attributes = %v, want outcome=acked", attrs.ToSlice())
	}
}
