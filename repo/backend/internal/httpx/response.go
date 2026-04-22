package httpx

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

type ErrorPayload struct {
	Code    string         `json:"code"`
	Message string         `json:"message"`
	Details map[string]any `json:"details,omitempty"`
}

func Error(c *gin.Context, status int, code, message string, details map[string]any) {
	c.AbortWithStatusJSON(status, gin.H{"error": ErrorPayload{
		Code:    code,
		Message: message,
		Details: details,
	}})
}

func OK(c *gin.Context, payload any) {
	c.JSON(http.StatusOK, payload)
}

func Created(c *gin.Context, payload any) {
	c.JSON(http.StatusCreated, payload)
}

// Common error helpers.
func BadRequest(c *gin.Context, code, msg string, details map[string]any) {
	Error(c, http.StatusBadRequest, code, msg, details)
}

func Unauthorized(c *gin.Context, msg string) {
	Error(c, http.StatusUnauthorized, "UNAUTHORIZED", msg, nil)
}

func Forbidden(c *gin.Context, msg string) {
	Error(c, http.StatusForbidden, "FORBIDDEN", msg, nil)
}

func NotFound(c *gin.Context, msg string) {
	Error(c, http.StatusNotFound, "NOT_FOUND", msg, nil)
}

func Conflict(c *gin.Context, code, msg string, details map[string]any) {
	Error(c, http.StatusConflict, code, msg, details)
}

func Unprocessable(c *gin.Context, code, msg string, details map[string]any) {
	Error(c, http.StatusUnprocessableEntity, code, msg, details)
}

func Internal(c *gin.Context, err error) {
	Error(c, http.StatusInternalServerError, "INTERNAL", "internal error", map[string]any{"cause": err.Error()})
}
