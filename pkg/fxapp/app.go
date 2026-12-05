package fxapp

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/raf555/scraper/pkg/channel"
	"github.com/raf555/salome/melt/log"

	"go.uber.org/fx"
	"go.uber.org/fx/fxevent"
)

var errUnexpectedExit = errors.New("unexpected exit")

var (
	startTimeout = 30 * time.Second
	stopTimeout  = 30 * time.Second
)

func Run(ctx context.Context, options ...fx.Option) error {
	app, runErr := runContainer(ctx, true, options...)
	if runErr != nil && !errors.Is(runErr, errUnexpectedExit) {
		return fmt.Errorf("failed to run application: %w", runErr)
	}

	if err := stopContainer(ctx, app); err != nil {
		return fmt.Errorf("failed to stop application: %w", err)
	}

	// must be unexpected exit
	if runErr != nil {
		return runErr
	}

	log.FromContext(ctx).InfoContext(ctx, "shutdown successful")

	return nil
}

func ShortRun(ctx context.Context, options ...fx.Option) error {
	app, runErr := runContainer(ctx, false, options...)
	if runErr != nil && !errors.Is(runErr, errUnexpectedExit) {
		return fmt.Errorf("failed to start application: %w", runErr)
	}

	if err := stopContainer(ctx, app); err != nil {
		return fmt.Errorf("failed to stop application: %w", err)
	}

	// must be unexpected exit
	if runErr != nil {
		return runErr
	}

	log.FromContext(ctx).InfoContext(ctx, "shutdown successful")

	return nil
}

func runContainer(ctx context.Context, waitSig bool, options ...fx.Option) (*fx.App, error) {
	containerCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	closingCh := make(chan struct{})
	defer close(closingCh)

	options = append([]fx.Option{
		fx.WithLogger(func(l *slog.Logger) fxevent.Logger {
			// return &fxevent.SlogLogger{
			// 	Logger: l,
			// }
			return fxevent.NopLogger
		}),
		fx.Supply(
			fx.Annotate(
				containerCtx,
				fx.As(new(context.Context)),
				fx.OnStop(cancel),
			),
		),
		fx.Supply(
			channel.ClosingCh(closingCh),
		),
		fx.StartTimeout(startTimeout),
		fx.StopTimeout(stopTimeout),
	}, options...)

	app := fx.New(options...)
	if err := app.Err(); err != nil {
		return nil, fmt.Errorf("failed building app: %w", err)
	}

	if err := app.Start(ctx); err != nil {
		return nil, fmt.Errorf("failed starting app: %w", err)
	}

	if waitSig {
		sig := <-app.Wait()
		log.FromContext(ctx).InfoContext(ctx, "application is shutting down from signal", slog.Any("sig", sig))
		if sig.ExitCode != 0 {
			return app, fmt.Errorf("%w: %d", errUnexpectedExit, sig.ExitCode)
		}
	} else {
		log.FromContext(ctx).InfoContext(ctx, "application is shutting down")
	}

	return app, nil
}

func stopContainer(ctx context.Context, app *fx.App) error {
	ctx, done := context.WithTimeout(context.WithoutCancel(ctx), stopTimeout)
	defer done()

	if err := app.Stop(ctx); err != nil {
		return err
	}

	return nil
}
