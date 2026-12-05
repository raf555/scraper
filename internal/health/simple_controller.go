package health

import (
	"context"

	"github.com/gin-gonic/gin"
	"github.com/raf555/scraper/pkg/http/server"
	"github.com/raf555/scraper/pkg/http/server/handler"
	"github.com/raf555/scraper/pkg/http/server/response"
)

type SimpleHealthCheckController struct {
}

func NewSimpleHealthCheckController() *SimpleHealthCheckController {
	return &SimpleHealthCheckController{}
}

func (c *SimpleHealthCheckController) MustRegisterRoutes(g *gin.Engine, opt *server.RegisterOptions) {
	g.GET("/healthz",
		handler.MakeSimpleHandler(c.Health),
	)
}

func (c *SimpleHealthCheckController) Health(ctx context.Context) (*response.Base, error) {
	return &response.Base{
		Message: "health check ok",
	}, nil
}
