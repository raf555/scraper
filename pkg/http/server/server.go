package server

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"net/http"

	"github.com/raf555/scraper/pkg/http/server/response"
	"github.com/raf555/scraper/pkg/server"
	"github.com/raf555/salome/melt/log"

	"github.com/gin-contrib/cors"
	"github.com/gin-gonic/gin"
	sloggin "github.com/samber/slog-gin"
	"go.opentelemetry.io/contrib/instrumentation/github.com/gin-gonic/gin/otelgin"
)

type RouterRegistrar interface {
	MustRegisterRoutes(g *gin.Engine, opt *RegisterOptions)
}

type DynamicConfigFunc = func() HTTPServerDynamicConfig

type ServerParams struct {
	Ctx               context.Context
	Name              string
	SrvCfg            server.ServerConfig
	HTTPSrvCfg        HTTPServerConfig
	Slog              *slog.Logger
	Routers           []RouterRegistrar
	DynamicHTTPSrvCfg DynamicConfigFunc
}

func New(params ServerParams) (*http.Server, error) {
	g := gin.New()
	g.ContextWithFallback = true
	g.TrustedPlatform = gin.PlatformCloudflare // this service is run behind CF

	logger := params.Slog.With(slog.String("label", "http_server"), slog.String("name", params.Name))

	// trust our LB
	g.ForwardedByClientIP = true
	if err := g.SetTrustedProxies(params.HTTPSrvCfg.TrustedProxies); err != nil {
		return nil, fmt.Errorf("set trusted proxies: %w", err)
	}

	opt := RegisterOptions{
		ignoreLogsPaths:    map[string]bool{},
		ignoreMetricsPaths: map[string]bool{},
	}

	registerMiddlewares(params.SrvCfg.ServiceName, params.HTTPSrvCfg, params.DynamicHTTPSrvCfg, g, logger, &opt)

	for _, routerer := range params.Routers {
		routerer.MustRegisterRoutes(g, &opt)
	}

	protocols := new(http.Protocols)
	protocols.SetHTTP1(true)
	protocols.SetUnencryptedHTTP2(true)

	return &http.Server{
		Handler:   g,
		ErrorLog:  slog.NewLogLogger(logger.Handler(), slog.LevelError),
		Protocols: protocols,
		BaseContext: func(_ net.Listener) context.Context {
			return context.WithoutCancel(params.Ctx)
		},
	}, nil
}

func registerMiddlewares(svcName string, httpConf HTTPServerConfig, dynamicCfg DynamicConfigFunc, router *gin.Engine, logger *slog.Logger, opt *RegisterOptions) {
	if httpConf.CORSConfig.Enable {
		corsConfig := httpConf.CORSConfig
		corsCfg := cors.DefaultConfig()
		corsCfg.AddAllowHeaders(corsConfig.AllowedHeaders...)
		corsCfg.AllowOrigins = corsConfig.AllowedOrigin
		router.Use(cors.New(corsCfg))
	}

	router.Use(sloggin.NewWithConfig(logger, sloggin.Config{
		Filters: []sloggin.Filter{
			sloggin.IgnorePathContains("/metrics", "/healthz"),
			sloggin.Ignore(func(ctx *gin.Context) bool {
				return ctx.FullPath() == ""
			}),
			sloggin.Ignore(func(ctx *gin.Context) bool {
				return opt.shouldIgnoreLogs(ctx.FullPath())
			}),
		},
		WithUserAgent: true,
		WithClientIP:  true,
	}))

	router.Use(func(ctx *gin.Context) {
		cfg := dynamicCfg()

		if cfg.EnableProtocolLogAttr {
			sloggin.AddCustomAttributes(ctx, slog.GroupAttrs(
				"http_protocol",
				slog.String("proto", ctx.Request.Proto),
				slog.Int("proto_major", ctx.Request.ProtoMajor),
				slog.Int("proto_minor", ctx.Request.ProtoMinor),
				slog.Bool("tls", ctx.Request.TLS != nil),
				slog.Bool("http2", ctx.Request.ProtoMajor == 2),
			))
		}

		if cfg.EnableRequestDebugLogAttr {
			sloggin.AddCustomAttributes(ctx, slog.GroupAttrs(
				"http_request_debug",
				slog.Any("header", ctx.Request.Header),
				slog.String("remote_ip", ctx.RemoteIP()),
				slog.String("client_ip", ctx.ClientIP()),
				slog.Any("trusted_proxies", httpConf.TrustedProxies),
			))
		}
	})

	router.Use(otelgin.Middleware(svcName,
		otelgin.WithGinFilter(
			func(c *gin.Context) bool {
				return c.FullPath() != ""
			},
			func(c *gin.Context) bool {
				// skip prometheus metrics and health check
				return c.FullPath() != "/metrics" && c.FullPath() != "/healthz"
			},
			func(c *gin.Context) bool {
				return !opt.shouldIgnoreMetrics(c.FullPath())
			},
		),
	))

	router.Use(gin.CustomRecovery(func(ctx *gin.Context, err any) {
		// TODO: maybe more info in here
		logger.ErrorContext(ctx, "Panic occurred",
			log.Error(fmt.Errorf("panic recovered: %v", err)),
			slog.String("path", fmt.Sprintf("%s %s", ctx.Request.Method, ctx.Request.URL.String())),
		)
		ctx.JSON(http.StatusInternalServerError, response.ResponseInternalServerError)
	}))

	router.NoMethod(func(ctx *gin.Context) {
		ctx.JSON(http.StatusMethodNotAllowed, response.ResponseMethodNotAllowed)
	})

	router.NoRoute(func(ctx *gin.Context) {
		ctx.JSON(http.StatusNotFound, response.ResponseNotFound)
	})
}
