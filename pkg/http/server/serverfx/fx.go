package serverfx

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/raf555/scraper/pkg/http/server"
	"github.com/raf555/scraper/pkg/http/server/handler"
	serverpkg "github.com/raf555/scraper/pkg/server"
	salomeconfig "github.com/raf555/salome/config/v1"
	"github.com/raf555/salome/melt/log"

	"go.uber.org/fx"
)

var ServerDependency = fx.Provide(handler.NewStreamerFactory)

var ServerInvoker = ServerInvokerWithNameGroup[server.HTTPServerConfig, server.HTTPServerDynamicConfig]("default", server.ControllerGroupNameDefault)

func ServerInvokerWithNameGroup[
	CFG server.HTTPServerConfiguration,
	DCFG server.HTTPServerDynamicConfiguration,
](name string, controllerGroup server.ControllerGroupName) fx.Option {
	if name == "" {
		name = "default"
	}

	return fx.Module(
		"http_server_"+name,
		fx.Provide(salomeconfig.LoadConfigTo[CFG], fx.Private),
		fx.Provide(salomeconfig.LoadDynamicConfigTo[DCFG], fx.Private),
		fx.Provide(
			fx.Annotate(
				func(ctx context.Context, srvCfg serverpkg.ServerConfig, cfg CFG, dcfg salomeconfig.DynamicConfigGetter[DCFG], logger *slog.Logger, routers []server.RouterRegistrar) (*http.Server, error) {
					return server.New(server.ServerParams{
						Ctx:        ctx,
						Name:       name,
						SrvCfg:     srvCfg,
						HTTPSrvCfg: cfg.Config(),
						Slog:       logger,
						Routers:    routers,
						DynamicHTTPSrvCfg: func() server.HTTPServerDynamicConfig {
							return dcfg.Get().Config()
						},
					})
				},
				fx.ParamTags("", "", "", "", "", fmt.Sprintf(`group:"%s"`, controllerGroup)),
				fx.OnStop(func(ctx context.Context, dcfg salomeconfig.DynamicConfigGetter[DCFG], s *http.Server) error {
					delay := dcfg.Get().Config().ShutdownDrainDelay
					if delay > 0 {
						select {
						case <-time.After(delay):
						case <-ctx.Done():
						}
					}
					return s.Shutdown(ctx)
				}),
			),
			fx.Private,
		),
		fx.Invoke(func(ctx context.Context, lc fx.Lifecycle, conf CFG, logger *slog.Logger, hs *http.Server, shutdowner fx.Shutdowner) {
			// Listen on start so a failed fx build never opens the port.
			lc.Append(fx.StartHook(func(startCtx context.Context) error {
				port := conf.Config().HTTPServerPort
				s, err := serverpkg.New(port)
				if err != nil {
					return fmt.Errorf("serverpkg.New: %w", err)
				}

				go func() {
					err := s.ServeHTTP(hs)
					if err != nil {
						logger.ErrorContext(ctx, "http server exited unexpectedly", log.Error(err), slog.String("name", name))
						_ = shutdowner.Shutdown(fx.ExitCode(1))
					}
				}()

				logger.InfoContext(startCtx, "listening http...", slog.String("port", port), slog.String("name", name))

				return nil
			}))
		}),
	)
}
