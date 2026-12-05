package healthfx

import (
	"github.com/raf555/scraper/internal/health"
	"github.com/raf555/scraper/pkg/http/server/serverfx"
)

var SimpleHealthCheckController = serverfx.ControllerProviderLegacy(health.NewSimpleHealthCheckController)
