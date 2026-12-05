package alertfx

import (
	"github.com/raf555/scraper/pkg/alert"
	"go.uber.org/fx"
)

// Module provides *alert.Counter, also as [alert.Recorder].
var Module = fx.Module(
	"alert",
	fx.Provide(
		fx.Annotate(
			alert.New,
			fx.As(fx.Self()),
			fx.As(new(alert.Recorder)),
		),
	),
)
