package handler

import "github.com/gin-gonic/gin"

type (
	handlerOptions struct {
		asIs bool
	}

	HandlerOption func(*gin.Context, *handlerOptions)
)

func resolveOptions(ctx *gin.Context, options ...HandlerOption) *handlerOptions {
	defaultOpt := &handlerOptions{}

	for _, opt := range options {
		opt(ctx, defaultOpt)
	}

	return defaultOpt
}

// WithResponseAsIs makes response returned as-is (if not nil) as provided by handler without the wrapper.
func WithResponseAsIs() HandlerOption {
	return func(ctx *gin.Context, ho *handlerOptions) {
		ho.asIs = true
	}
}
