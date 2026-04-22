package api

import (
	"strconv"

	"github.com/gin-gonic/gin"

	"github.com/pharmaops/backend/internal/httpx"
)

func itoa(v int64) string { return strconv.FormatInt(v, 10) }

func parseID(c *gin.Context, name string) (int64, bool) {
	raw := c.Param(name)
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || id <= 0 {
		httpx.BadRequest(c, "INVALID_ID", "invalid "+name, nil)
		return 0, false
	}
	return id, true
}

func parseInt(c *gin.Context, q string, def int) int {
	raw := c.Query(q)
	if raw == "" {
		return def
	}
	v, err := strconv.Atoi(raw)
	if err != nil {
		return def
	}
	return v
}

func pageParams(c *gin.Context) (limit, offset int) {
	limit = parseInt(c, "limit", 25)
	if limit < 1 || limit > 200 {
		limit = 25
	}
	offset = parseInt(c, "offset", 0)
	if offset < 0 {
		offset = 0
	}
	return
}
