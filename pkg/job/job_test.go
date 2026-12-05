package job_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"slices"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/raf555/scraper/pkg/alert"
	"github.com/raf555/scraper/pkg/alert/alerttest"
	"github.com/raf555/scraper/pkg/job"
	metricnoop "go.opentelemetry.io/otel/metric/noop"
	tracenoop "go.opentelemetry.io/otel/trace/noop"
)

func TestExecutorExec(t *testing.T) {
	t.Parallel()

	errFlaky := errors.New("flaky")

	tests := []struct {
		name         string
		failures     int32
		panics       bool
		policy       job.Retry
		wantErr      bool
		wantAttempts int32
	}{
		{
			name:         "succeeds first time",
			wantAttempts: 1,
		},
		{
			name:     "succeeds on the third attempt",
			failures: 2,
			policy: job.Retry{
				MaxAttempts: 3,
				MaxDelay:    time.Second,
			},
			wantAttempts: 3,
		},
		{
			name:     "gives up after the last attempt",
			failures: 5,
			policy: job.Retry{
				MaxAttempts: 2,
			},
			wantErr:      true,
			wantAttempts: 2,
		},
		{
			name:         "recovers a panic",
			panics:       true,
			wantErr:      true,
			wantAttempts: 1,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			// synctest makes the backoff waits instant.
			synctest.Test(t, func(t *testing.T) {
				var attempts atomic.Int32
				fn := func(context.Context) error {
					n := attempts.Add(1)
					if tt.panics {
						panic("boom")
					}
					if n <= tt.failures {
						return errFlaky
					}
					return nil
				}

				err := job.New("test", newDeps(t, &alerttest.Recorder{})).Exec(t.Context(), "Run", fn, tt.policy)
				if (err != nil) != tt.wantErr {
					t.Fatalf("Exec() error = %v, want error %v", err, tt.wantErr)
				}
				if got := attempts.Load(); got != tt.wantAttempts {
					t.Fatalf("attempts = %d, want %d", got, tt.wantAttempts)
				}
			})
		})
	}
}

// TestExecutorExecStopsRetryingOnCancel checks that a canceled ctx ends the backoff instead of waiting it out.
func TestExecutorExecStopsRetryingOnCancel(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		var attempts atomic.Int32
		err := job.New("test", newDeps(t, &alerttest.Recorder{})).Exec(ctx, "Run", func(context.Context) error {
			attempts.Add(1)
			cancel()
			return errors.New("down")
		}, job.Retry{
			MaxAttempts: 5,
		})
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("Exec() error = %v, want context.Canceled", err)
		}
		if got := attempts.Load(); got != 1 {
			t.Fatalf("attempts = %d, want 1", got)
		}
	})
}

// TestExecutorExecAlertsOnFailure checks that a run failing after its last retry records an unretryable_process alert.
func TestExecutorExecAlertsOnFailure(t *testing.T) {
	t.Parallel()

	alerter := &alerttest.Recorder{}
	err := job.New("group", newDeps(t, alerter)).Exec(t.Context(), "Run", func(context.Context) error {
		return errors.New("down")
	}, job.Retry{})
	if err == nil {
		t.Fatal("Exec() error = nil, want the run's error")
	}

	want := []alerttest.Alert{
		{
			Type:        alert.UnretryableProcess,
			Description: "job.group/Run",
		},
	}
	if got := alerter.Alerts(); !slices.Equal(got, want) {
		t.Fatalf("alerts = %v, want %v", got, want)
	}
}

func TestPeriodicRunnerStops(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		var runs atomic.Int32
		runner, err := job.NewRunner(&countingHandler{
			runs:     &runs,
			mode:     job.ModePeriodic,
			interval: time.Minute,
		})
		if err != nil {
			t.Fatalf("NewRunner() error = %v", err)
		}

		done := make(chan error, 1)
		go func() {
			done <- runner.Run(context.Background())
		}()

		time.Sleep(3*time.Minute + time.Second)
		if err := runner.Stop(t.Context()); err != nil {
			t.Fatalf("Stop() error = %v", err)
		}
		if err := <-done; err != nil {
			t.Fatalf("Run() error = %v, want nil after Stop", err)
		}
		if got := runs.Load(); got != 3 {
			t.Fatalf("runs = %d, want 3, one per interval", got)
		}
	})
}

// TestPeriodicRunnerNoRunAfterStop stops the runner during a run longer than the interval, so the next tick is
// ready when the run returns. It repeats because select picks between ready cases at random.
func TestPeriodicRunnerNoRunAfterStop(t *testing.T) {
	t.Parallel()

	for range 20 {
		synctest.Test(t, func(t *testing.T) {
			var runs atomic.Int32
			runner, err := job.NewRunner(&slowHandler{
				runs:     &runs,
				duration: 2 * time.Minute,
				interval: time.Minute,
			})
			if err != nil {
				t.Fatalf("NewRunner() error = %v", err)
			}

			done := make(chan error, 1)
			go func() {
				done <- runner.Run(context.Background())
			}()

			time.Sleep(time.Minute + 30*time.Second)
			if err := runner.Stop(t.Context()); err != nil {
				t.Fatalf("Stop() error = %v", err)
			}
			if err := <-done; err != nil {
				t.Fatalf("Run() error = %v, want nil after Stop", err)
			}
			if got := runs.Load(); got != 1 {
				t.Fatalf("runs = %d, want 1, no run after Stop", got)
			}
		})
	}
}

// TestOnceRunnerReturnsRunError checks that a once runner runs the job one time and returns its error.
func TestOnceRunnerReturnsRunError(t *testing.T) {
	t.Parallel()

	var runs atomic.Int32
	runner, err := job.NewRunner(&countingHandler{
		runs: &runs,
		mode: job.ModeOnce,
	})
	if err != nil {
		t.Fatalf("NewRunner() error = %v", err)
	}
	if err := runner.Run(t.Context()); err == nil {
		t.Error("Run() error = nil, want the run's error")
	}
	if got := runs.Load(); got != 1 {
		t.Errorf("runs = %d, want 1", got)
	}
}

func TestNewRunnerSchedule(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		mode     job.Mode
		interval time.Duration
		wantErr  bool
	}{
		{
			name: "once",
			mode: job.ModeOnce,
		},
		{
			name:     "periodic",
			mode:     job.ModePeriodic,
			interval: time.Minute,
		},
		{
			name:    "periodic without an interval",
			mode:    job.ModePeriodic,
			wantErr: true,
		},
		{
			name:    "no mode",
			wantErr: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var runs atomic.Int32
			_, err := job.NewRunner(&countingHandler{
				runs:     &runs,
				mode:     tt.mode,
				interval: tt.interval,
			})
			if (err != nil) != tt.wantErr || tt.wantErr && !errors.Is(err, job.ErrInvalidSchedule) {
				t.Errorf("NewRunner() error = %v, want error %v", err, tt.wantErr)
			}
		})
	}
}

func newDeps(t *testing.T, alerter alert.Recorder) job.Deps {
	t.Helper()

	deps, err := job.NewDeps(
		tracenoop.NewTracerProvider().Tracer("test"),
		slog.New(slog.NewTextHandler(io.Discard, nil)),
		metricnoop.NewMeterProvider(),
		alerter,
	)
	if err != nil {
		t.Fatalf("job.NewDeps: %v", err)
	}
	return deps
}

// countingHandler fails every run, which must not stop a periodic runner.
type countingHandler struct {
	runs     *atomic.Int32
	mode     job.Mode
	interval time.Duration
}

func (h *countingHandler) Run(context.Context) error {
	h.runs.Add(1)
	return errors.New("a failed run doesn't stop the runner")
}

func (h *countingHandler) Schedule() (job.Mode, time.Duration) {
	return h.mode, h.interval
}

type slowHandler struct {
	runs     *atomic.Int32
	duration time.Duration
	interval time.Duration
}

func (h *slowHandler) Run(context.Context) error {
	h.runs.Add(1)
	time.Sleep(h.duration)
	return nil
}

func (h *slowHandler) Schedule() (job.Mode, time.Duration) {
	return job.ModePeriodic, h.interval
}
