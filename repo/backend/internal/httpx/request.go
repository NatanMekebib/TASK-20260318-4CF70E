package httpx

import (
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

const (
	RequestIDHeader  = "X-Request-ID"
	RequestIDCtxKey  = "request_id"
	ActorIDCtxKey    = "actor_id"
	ActorUserCtxKey  = "actor_user"
	ScopeCtxKey      = "scope_resolution"
	PermissionCtxKey = "permissions"
)

// RequestID middleware ensures every request carries a UUID for tracing and audit.
func RequestID() gin.HandlerFunc {
	return func(c *gin.Context) {
		id := c.GetHeader(RequestIDHeader)
		if id == "" {
			id = uuid.NewString()
		}
		c.Set(RequestIDCtxKey, id)
		c.Writer.Header().Set(RequestIDHeader, id)
		c.Next()
	}
}

func ClientIP(c *gin.Context) string {
	return c.ClientIP()
}
