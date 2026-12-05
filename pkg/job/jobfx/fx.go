// Package jobfx provides what job handlers need, and runs the job handlers a binary schedules for the app's lifetime.
package jobfx

import (
	"context"
	"fmt"

	"github.com/raf555/scraper/pkg/job"
	"go.uber.org/fx"
)

// Module provides [job.Deps], which job handlers pass to [job.New]. It needs alertfx.Module.
var Module = fx.Module(
	"job",
	fx.Provide(job.NewDeps),
)

type runnerParams struct {
	fx.In

	Ctx        context.Context //nolint:containedctx // the app's ctx, which runs outlive the start hook's
	Lifecycle  fx.Lifecycle
	Shutdowner fx.Shutdowner
}

// Provide schedules the job handler newHandler builds, see [job.NewRunner]. The runner starts with the app and stops
// with it. When a [job.ModeOnce] run returns, the app shuts down with exit code 0, or 1 if the run failed, so give
// that binary nothing else that should keep running.
func Provide[T any](newHandler func(T) job.Handler) fx.Option {
	return fx.Invoke(func(deps T, params runnerParams) error {
		runner, err := job.NewRunner(newHandler(deps))
		if err != nil {
			return fmt.Errorf("scheduling job: %w", err)
		}

		params.Lifecycle.Append(fx.Hook{
			OnStart: func(context.Context) error {
				go func() {
					err := runner.Run(params.Ctx)
					if runner.Mode() != job.ModeOnce {
						return
					}
					code := 0
					if err != nil {
						code = 1
					}
					_ = params.Shutdowner.Shutdown(fx.ExitCode(code)) // fails only when the app is already stopping
				}()
				return nil
			},
			OnStop: runner.Stop,
		})
		return nil
	})
}
