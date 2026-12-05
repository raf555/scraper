package job

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"
)

// Handler is a domain job handler, like a controller is for HTTP requests.
type Handler interface {
	// Run runs the job once, usually through Executor.Exec.
	Run(ctx context.Context) error
	// Schedule is how NewRunner runs it, usually from the handler's Config.
	Schedule() (Mode, time.Duration)
}

// ErrInvalidSchedule is returned by [NewRunner] for a mode it doesn't know, or a periodic job without an interval.
var ErrInvalidSchedule = errors.New("job: invalid schedule")

// Runner runs a [Handler] on its schedule. jobfx starts it with the app and stops it with the app.
type Runner struct {
	run      func(ctx context.Context) error
	mode     Mode
	interval time.Duration

	stopOnce sync.Once
	stop     chan struct{}
	done     chan struct{}
}

// NewRunner schedules handler. [ModeOnce] runs it once. [ModePeriodic] runs it every interval, starting one interval
// after Run, until Stop. Stop waits for a run in progress to finish in both modes.
func NewRunner(handler Handler) (*Runner, error) {
	mode, interval := handler.Schedule()
	if mode != ModeOnce && (mode != ModePeriodic || interval <= 0) {
		return nil, fmt.Errorf("%w: mode %q, interval %s", ErrInvalidSchedule, mode, interval)
	}

	return &Runner{
		run:      handler.Run,
		mode:     mode,
		interval: interval,
		stop:     make(chan struct{}),
		done:     make(chan struct{}),
	}, nil
}

// Mode is the mode the runner was scheduled with.
func (r *Runner) Mode() Mode {
	return r.mode
}

// Run blocks until the job is done: after its one run in [ModeOnce], returning the run's error, or after Stop in
// [ModePeriodic]. A failed periodic run doesn't stop the runner: [Executor.Exec] already logged and recorded it, and the
// next tick tries again.
func (r *Runner) Run(ctx context.Context) error {
	defer close(r.done)

	if r.mode == ModeOnce {
		return r.run(ctx)
	}

	ticker := time.NewTicker(r.interval)
	defer ticker.Stop()

	for {
		select {
		case <-r.stop:
			return nil
		case <-ticker.C:
			// After a run longer than the interval, the tick and stop are both ready and select picks either.
			select {
			case <-r.stop:
				return nil
			default:
			}
			_ = r.run(ctx) // Executor.Exec already logged and recorded the failure
		}
	}
}

// Stop tells Run to return and waits for it, or for ctx to end.
func (r *Runner) Stop(ctx context.Context) error {
	r.stopOnce.Do(func() {
		close(r.stop)
	})

	select {
	case <-r.done:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("waiting for the job run to finish: %w", ctx.Err())
	}
}
