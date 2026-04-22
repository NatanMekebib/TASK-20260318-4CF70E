package middleware

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/gin-gonic/gin"
)

// ServeSPA serves static files from dir and falls back to index.html so that
// Vue Router history-mode URLs resolve correctly. /api/* is left to Gin.
func ServeSPA(dir string) gin.HandlerFunc {
	indexPath := filepath.Join(dir, "index.html")
	return func(c *gin.Context) {
		if c.IsAborted() {
			return
		}
		p := c.Request.URL.Path
		if strings.HasPrefix(p, "/api/") || p == "/healthz" {
			c.Next()
			return
		}
		if c.Request.Method != http.MethodGet {
			c.Next()
			return
		}
		candidate := filepath.Join(dir, filepath.Clean("/"+p))
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			c.File(candidate)
			c.Abort()
			return
		}
		c.File(indexPath)
		c.Abort()
	}
}
