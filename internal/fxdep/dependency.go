package fxdep

import (
	"github.com/raf555/scraper/internal/config/configfx"
	"github.com/raf555/scraper/internal/contextx/contextxfx"
	"github.com/raf555/scraper/internal/logger/loggerfx"
	"github.com/raf555/scraper/internal/otel/otelfx"
	"go.uber.org/fx"
)

// KitchenSink holds a common dependency for the application.
var KitchenSink = fx.Options(
	configfx.Module,
	loggerfx.Module,
	otelfx.Module,
	contextxfx.ContextDecoratorOption,
)
