// Package job runs jobs with a root span, retries, logs, metrics and an alert on failure. A domain job handler calls
// an [Executor], and [NewRunner] schedules the handler once or on an interval.
package job

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/raf555/scraper/pkg/alert"
	"github.com/raf555/scraper/pkg/metrix"
	"github.com/raf555/salome/melt/log"
	"github.com/raf555/salome/melt/trace"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
	oteltrace "go.opentelemetry.io/otel/trace"
)

const meterName = "github.com/raf555/scraper/pkg/job"

// ErrPanicked is returned by [Executor.Exec] when the job panicked.
var ErrPanicked = errors.New("job: panicked")

// Config is how a job is scheduled. Embed it in the config of the domain that owns the job with a prefix, e.g.
// `env:",prefix=SWEEPER_JOB_"` reads SWEEPER_JOB_MODE and SWEEPER_JOB_INTERVAL.
type Config struct {
	// Mode is read by NewRunner: once runs the job and exits, for a Kubernetes CronJob. periodic runs it every
	// Interval until the app stops.
	Mode Mode `env:"MODE" validate:"oneof=once periodic"`
	// Interval is how often a periodic job runs.
	Interval time.Duration `env:"INTERVAL" validate:"required_if=Mode periodic,gte=0"`
}

// Retry is how one run of a job is retried. Exec takes it per run, so it can come from dynamic config.
type Retry struct {
	// MaxAttempts is how many times one run is tried. 0 or 1 means no retry.
	MaxAttempts uint `env:"MAX_ATTEMPTS"`
	// MaxDelay caps the backoff between attempts, which starts at 100ms and doubles. 0 leaves it uncapped.
	MaxDelay time.Duration `env:"MAX_DELAY"`
}

// Mode is how [NewRunner] schedules a job.
type Mode string

const (
	ModeOnce     Mode = "once"
	ModePeriodic Mode = "periodic"
)

// firstRetryDelay is the backoff before the second attempt.
const firstRetryDelay = 100 * time.Millisecond

// Deps is what every job run needs from the app.
type Deps struct {
	Tracer   trace.Tracer
	Logger   *slog.Logger
	Duration metric.Float64Histogram
	Alerter  alert.Recorder
}

// NewDeps builds the job.run.duration histogram on mp.
func NewDeps(tracer trace.Tracer, logger *slog.Logger, mp metric.MeterProvider, alerter alert.Recorder) (Deps, error) {
	duration, err := mp.Meter(meterName).Float64Histogram(
		"job.run.duration",
		metric.WithDescription("Time taken by one run of a job, retries included, by job name."),
		metric.WithUnit("ms"),
	)
	if err != nil {
		return Deps{}, fmt.Errorf("creating job duration histogram: %w", err)
	}

	return Deps{
		Tracer:   tracer,
		Logger:   logger,
		Duration: duration,
		Alerter:  alerter,
	}, nil
}

// Executor runs the jobs of one job handler.
type Executor struct {
	group string
	deps  Deps
	attrs *metrix.AttributeCache[runAttrs]
}

// New returns an [Executor] for a job handler. group names it in spans and metrics, e.g. "session.SweeperHandler".
func New(group string, deps Deps) *Executor {
	return &Executor{
		group: group,
		deps:  deps,
		attrs: metrix.NewAttributeCache(func(k runAttrs) []attribute.KeyValue {
			return []attribute.KeyValue{
				// Not "job": Prometheus sets that label from the scrape target, and a metric with both gets dropped.
				attribute.String("job_name", k.name),
				attribute.Bool("success", k.success),
			}
		}),
	}
}

// Exec runs fn once, retrying it as policy says. name must be a fixed string. With the group it names the span, the
// metric and the alert. A job starts a new trace, since nothing upstream is waiting on it. fn gets a ctx carrying the
// job's span, and a logger with the job name for [log.FromContext]. A panic ends the run without another attempt.
func (e *Executor) Exec(ctx context.Context, name string, fn func(ctx context.Context) error, policy Retry) (err error) {
	start := time.Now()
	fullName := e.group + "/" + name
	deps := e.deps

	ctx = trace.WithContext(ctx, deps.Tracer)
	ctx, span := deps.Tracer.Start(ctx, "job/"+fullName, oteltrace.WithNewRoot())
	defer span.End()

	logger := deps.Logger.With(slog.String("job", fullName))
	ctx = log.WithContext(ctx, logger)

	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("%w: %s: %v", ErrPanicked, fullName, p)
		}
		if err != nil {
			span.RecordError(err)
			logger.ErrorContext(ctx, "job failed", log.Error(err))
			deps.Alerter.Record(ctx, alert.UnretryableProcess, "job."+fullName)
		} else {
			logger.InfoContext(ctx, "job succeeded")
		}
		deps.Duration.Record(ctx, metrix.Milliseconds(time.Since(start)), e.attrs.Option(runAttrs{
			name:    fullName,
			success: err == nil,
		}))
	}()

	attempts := max(policy.MaxAttempts, 1)
	delay := firstRetryDelay
	for attempt := uint(1); ; attempt++ {
		err := fn(ctx)
		if err == nil {
			return nil
		}
		if attempt == attempts {
			return fmt.Errorf("attempt %d of %d: %w", attempt, attempts, err)
		}
		logger.WarnContext(ctx, "job attempt failed", log.Error(err), slog.Uint64("attempt", uint64(attempt)))

		if policy.MaxDelay > 0 {
			delay = min(delay, policy.MaxDelay)
		}
		if waitErr := sleep(ctx, delay); waitErr != nil {
			return fmt.Errorf("attempt %d of %d, retry stopped: %w", attempt, attempts, errors.Join(err, waitErr))
		}
		delay *= 2
	}
}

// sleep waits for d, or returns ctx's cause if it ends first.
func sleep(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()

	select {
	case <-timer.C:
		return nil
	case <-ctx.Done():
		return context.Cause(ctx)
	}
}

// runAttrs are the metric labels of one job run.
type runAttrs struct {
	name    string
	success bool
}
