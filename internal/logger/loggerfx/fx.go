package loggerfx

import (
	"context"
	"log/slog"

	"github.com/raf555/scraper/internal/contextx"
	"github.com/raf555/scraper/internal/contextx/contextxfx"
	"github.com/raf555/scraper/internal/logger"
	"github.com/raf555/salome/config/v1"
	"github.com/raf555/salome/melt/log"
	"go.uber.org/fx"
)

var Module = fx.Module(
	"logger",
	fx.Provide(config.LoadConfigTo[logger.Config], fx.Private),
	fx.Provide(logger.New),
	contextxfx.Decorator(func(l *slog.Logger) contextx.ContextDecoratorFn {
		return func(ctx context.Context) context.Context {
			return log.WithContext(ctx, l)
		}
	}),
)
