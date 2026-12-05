package handler

import (
	"context"

	"github.com/gin-gonic/gin"
)

type GinMinimalContext interface {
	context.Context

	ShouldBindJSON(obj any) error
	ShouldBindQuery(obj any) error
	ShouldBindUri(obj any) error
	ShouldBindHeader(obj any) error
}

type ginCtx struct {
	*gin.Context
}
