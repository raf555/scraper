package main

import (
	"context"

	"github.com/raf555/scraper/internal/fxdep"
	"github.com/raf555/scraper/internal/health/healthfx"
	"github.com/raf555/scraper/pkg/fxapp"
	"github.com/raf555/scraper/pkg/http/server/serverfx"
)

func main() {
	err := fxapp.Run(context.Background(),
		fxdep.KitchenSink,
		serverfx.ServerDependency,
		healthfx.SimpleHealthCheckController,
		serverfx.ServerInvoker,
	)

	if err != nil {
		panic("main: " + err.Error())
	}
}
