package jobfx_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/raf555/scraper/pkg/job"
	"github.com/raf555/scraper/pkg/job/jobfx"
	"go.uber.org/fx"
	"go.uber.org/fx/fxtest"
)

// TestProvideOnceShutsDown checks that a once job shuts the app down when it returns, with an exit code that says
// whether it failed.
func TestProvideOnceShutsDown(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		err      error
		wantCode int
	}{
		{
			name: "succeeded",
		},
		{
			name:     "failed",
			err:      errors.New("down"),
			wantCode: 1,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			app := fxtest.New(t,
				fx.Supply(fx.Annotate(t.Context(), fx.As(new(context.Context)))),
				fx.Supply(onceHandler{
					err: tt.err,
				}),
				jobfx.Provide(func(h onceHandler) job.Handler {
					return h
				}),
			)
			app.RequireStart()
			defer app.RequireStop()

			select {
			case sig := <-app.Wait():
				if sig.ExitCode != tt.wantCode {
					t.Errorf("exit code = %d, want %d", sig.ExitCode, tt.wantCode)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("app didn't shut down after the once job returned")
			}
		})
	}
}

type onceHandler struct {
	err error
}

func (h onceHandler) Run(context.Context) error {
	return h.err
}

func (onceHandler) Schedule() (job.Mode, time.Duration) {
	return job.ModeOnce, 0
}
