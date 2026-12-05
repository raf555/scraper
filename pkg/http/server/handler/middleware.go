package handler

import (
	"context"

	"github.com/gin-gonic/gin"
)

type MiddlewareController interface {
	Next()
}

type Middleware[req any] = func(context.Context, *req, MiddlewareController)

func MakeMiddleware[reqT any](
	handler Middleware[reqT],
	requestBinder RequestBinder[reqT],
	opts ...HandlerOption,
) gin.HandlerFunc {
	return func(ctx *gin.Context) {
		wrappedCtx := &ginCtx{ctx}

		req, err := requestBinder(wrappedCtx)
		if err != nil {
			sendResponse(wrappedCtx, (*struct{})(nil), err)
			ctx.Abort()
			return
		}

		handler(wrappedCtx, req, wrappedCtx)
	}
}
