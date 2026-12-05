package handler

import "github.com/gin-gonic/gin"

func ComposeHandlers(handlers ...gin.HandlerFunc) gin.HandlerFunc {
	if len(handlers) == 0 {
		return func(c *gin.Context) {}
	}

	return func(c *gin.Context) {
		for _, h := range handlers {
			h(c)
			if c.IsAborted() {
				return
			}
		}
	}
}
