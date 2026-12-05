// Package metrix holds helpers for recording OpenTelemetry metrics on hot paths.
package metrix

import (
	"sync"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
)

// AttributeCache builds one attribute set per key and reuses it, so a hot path records a metric without building its
// attributes on every call. Nothing is evicted, so keys must come from a bounded set, like fixed operation names and
// outcomes.
type AttributeCache[K comparable] struct {
	build func(key K) []attribute.KeyValue

	mu   sync.RWMutex
	opts map[K]metric.MeasurementOption
}

// NewAttributeCache returns a cache that builds a key's attributes with build the first time the key is asked for.
func NewAttributeCache[K comparable](build func(key K) []attribute.KeyValue) *AttributeCache[K] {
	return &AttributeCache[K]{
		build: build,
		opts:  map[K]metric.MeasurementOption{},
	}
}

// Option returns key's attributes as a measurement option, for a Record or an Add.
func (c *AttributeCache[K]) Option(key K) metric.MeasurementOption {
	c.mu.RLock()
	opt, ok := c.opts[key]
	c.mu.RUnlock()
	if ok {
		return opt
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	if built, ok := c.opts[key]; ok {
		return built
	}
	opt = metric.WithAttributeSet(attribute.NewSet(c.build(key)...))
	c.opts[key] = opt
	return opt
}

// Milliseconds returns d in fractional milliseconds, the unit of the duration histograms in this module.
func Milliseconds(d time.Duration) float64 {
	return float64(d) / float64(time.Millisecond)
}
