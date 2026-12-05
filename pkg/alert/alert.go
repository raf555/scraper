// Package alert counts events someone should look at. Point alert rules at triggered_alert_counter, filtered by type.
package alert

import (
	"context"
	"fmt"

	"github.com/raf555/scraper/pkg/metrix"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
)

const meterName = "github.com/raf555/scraper/pkg/alert"

// Type is what kind of problem an alert reports. Each type gets its own alert rule and urgency.
type Type string

const (
	// BusinessAnomaly is data that breaks a business rule, like a negative balance.
	BusinessAnomaly Type = "business_anomaly"
	// UnprocessableEvent is an event a consumer skipped because retrying can't fix it.
	UnprocessableEvent Type = "unprocessable_event"
	// IntegrationGap is a change one side made that another side may not see, like a stored row whose event wasn't
	// published.
	IntegrationGap Type = "integration_gap"
	// UnretryableProcess is work that failed after its last retry.
	UnretryableProcess Type = "unretryable_process"
)

// Recorder records an alert. *Counter implements it.
type Recorder interface {
	Record(ctx context.Context, typ Type, description string)
}

// Counter records alerts on an OTel counter.
type Counter struct {
	counter metric.Int64Counter
	attrs   *metrix.AttributeCache[alertAttrs]
}

func New(mp metric.MeterProvider) (*Counter, error) {
	counter, err := mp.Meter(meterName).Int64Counter(
		"triggered_alert_counter",
		metric.WithDescription("Events someone should look at, by alert type and description."),
	)
	if err != nil {
		return nil, fmt.Errorf("creating alert counter: %w", err)
	}

	return &Counter{
		counter: counter,
		attrs: metrix.NewAttributeCache(func(k alertAttrs) []attribute.KeyValue {
			return []attribute.KeyValue{
				attribute.String("type", string(k.typ)),
				attribute.String("description", k.description),
			}
		}),
	}, nil
}

// Record counts one alert. description is a fixed string naming where it happened, like "order.publish_created", so
// the label stays bounded.
func (c *Counter) Record(ctx context.Context, typ Type, description string) {
	c.counter.Add(ctx, 1, c.attrs.Option(alertAttrs{
		typ:         typ,
		description: description,
	}))
}

// alertAttrs are the metric labels of one alert.
type alertAttrs struct {
	typ         Type
	description string
}
