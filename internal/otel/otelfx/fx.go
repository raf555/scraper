package otelfx

import (
	"context"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/raf555/scraper/internal/contextx"
	"github.com/raf555/scraper/internal/contextx/contextxfx"
	"github.com/raf555/scraper/internal/version"
	"github.com/raf555/scraper/pkg/server"
	"github.com/raf555/salome/melt/metric"
	"github.com/raf555/salome/melt/otel"
	"github.com/raf555/salome/melt/trace"
	otelmetric "go.opentelemetry.io/otel/metric"
	oteltrace "go.opentelemetry.io/otel/trace"
	"go.uber.org/fx"
)

func init() {
	prometheus.Unregister(collectors.NewGoCollector())
	prometheus.MustRegister(collectors.NewGoCollector(
		collectors.WithGoCollectorRuntimeMetrics(
			collectors.MetricsAll,
		),
	))
}

var Module = fx.Module(
	"otel",

	fx.Provide(
		fx.Annotate(
			func(ctx context.Context, cfg server.ServerConfig) (otel.OpenTelemetry, error) {
				return otel.NewOrNoop(ctx, cfg.ServiceName,
					otel.WithServiceVersion(version.Version),
					otel.WithPrometheusMetricsBridge(prometheus.DefaultGatherer),
				)
			},
			fx.OnStop(func(ctx context.Context, ot otel.OpenTelemetry) error {
				return ot.Shutdown(ctx)
			}),
		),
		func(ot otel.OpenTelemetry) (otelmetric.MeterProvider, oteltrace.TracerProvider) {
			return ot.MeterProvider(), ot.TracerProvider()
		},
	),

	fx.Provide(
		func(cfg server.ServerConfig, mp otelmetric.MeterProvider) (*metric.RecorderProvider, error) {
			return metric.New(cfg.ServiceName, mp)
		},
		func(rp *metric.RecorderProvider) metric.Recorder {
			return rp.DefaultRecorder()
		},

		func(cfg server.ServerConfig, tp oteltrace.TracerProvider) *trace.TracerProvider {
			return trace.New(cfg.ServiceName, tp)
		},
		func(tp *trace.TracerProvider) trace.Tracer {
			return tp.Tracer()
		},
	),

	contextxfx.Decorator(func(m metric.Recorder) contextx.ContextDecoratorFn {
		return func(ctx context.Context) context.Context {
			return metric.WithContext(ctx, m)
		}
	}),
	contextxfx.Decorator(func(t trace.Tracer) contextx.ContextDecoratorFn {
		return func(ctx context.Context) context.Context {
			return trace.WithContext(ctx, t)
		}
	}),
)
