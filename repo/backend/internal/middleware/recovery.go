package middleware

import (
	"fmt"
	"log"
	"runtime/debug"

	"github.com/gin-gonic/gin"

	"github.com/pharmaops/backend/internal/httpx"
)

// Recovery converts panics into JSON 500s. Always mounted first so downstream
// middleware (auth, audit) don't crash the process.
func Recovery() gin.HandlerFunc {
	return func(c *gin.Context) {
		defer func() {
			if r := recover(); r != nil {
				log.Printf("panic on %s %s: %v\n%s", c.Request.Method, c.Request.URL.Path, r, debug.Stack())
				httpx.Internal(c, fmt.Errorf("%v", r))
			}
		}()
		c.Next()
	}
}

// AccessLog writes a compact line per request.
func AccessLog() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Next()
		req := c.Request
		log.Printf("%s %s %d req_id=%s ip=%s",
			req.Method, req.URL.Path, c.Writer.Status(),
			c.GetString(httpx.RequestIDCtxKey), c.ClientIP())
	}
}
