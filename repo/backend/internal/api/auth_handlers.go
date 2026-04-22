package api

import (
	"errors"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/pharmaops/backend/internal/audit"
	"github.com/pharmaops/backend/internal/auth"
	"github.com/pharmaops/backend/internal/httpx"
	"github.com/pharmaops/backend/internal/middleware"
)

type loginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

type loginResponse struct {
	Token     string    `json:"token"`
	ExpiresAt time.Time `json:"expires_at"`
	User      struct {
		ID          int64    `json:"id"`
		Username    string   `json:"username"`
		DisplayName string   `json:"display_name"`
		Roles       []string `json:"roles"`
		Permissions []string `json:"permissions"`
	} `json:"user"`
}

func (h *HandlerCtx) login(c *gin.Context) {
	var req loginRequest
	if err := c.ShouldBindJSON(&req); err != nil || req.Username == "" || req.Password == "" {
		httpx.BadRequest(c, "INVALID_REQUEST", "username and password are required", nil)
		return
	}
	res, err := h.Auth.Login(c.Request.Context(), req.Username, req.Password, c.ClientIP())
	if err != nil {
		switch {
		case errors.Is(err, auth.ErrAccountLocked):
			details := map[string]any{}
			if !res.LockedUntil.IsZero() {
				details["locked_until"] = res.LockedUntil
			}
			httpx.Error(c, http.StatusTooManyRequests, "ACCOUNT_LOCKED", "account is locked, try again later", details)
		case errors.Is(err, auth.ErrAccountDisabled):
			httpx.Forbidden(c, "account disabled")
		case errors.Is(err, auth.ErrInvalidCredentials):
			httpx.Unauthorized(c, "invalid username or password")
		default:
			httpx.Internal(c, err)
		}
		return
	}

	res2, err := h.Resolver.Resolve(c.Request.Context(), res.Claims.UserID)
	if err != nil {
		httpx.Internal(c, err)
		return
	}

	var resp loginResponse
	resp.Token = res.Token
	resp.ExpiresAt = res.Claims.ExpiresAt.Time
	resp.User.ID = res.Claims.UserID
	resp.User.Username = res.Claims.Username
	resp.User.Roles = res.Claims.Roles
	for code := range res2.Permissions {
		resp.User.Permissions = append(resp.User.Permissions, code)
	}
	_ = h.DB.QueryRowContext(c.Request.Context(),
		`SELECT display_name FROM users WHERE id = ?`, res.Claims.UserID).
		Scan(&resp.User.DisplayName)

	_ = h.Audit.Record(c.Request.Context(), audit.Event{
		Action:    "auth.login",
		Entity:    "user",
		EntityID:  itoa(res.Claims.UserID),
		ActorID:   res.Claims.UserID,
		ActorUser: res.Claims.Username,
		RequestID: c.GetString(httpx.RequestIDCtxKey),
		SourceIP:  c.ClientIP(),
	}, nil)

	httpx.OK(c, resp)
}

func (h *HandlerCtx) logout(c *gin.Context) {
	principal := middleware.CurrentPrincipal(c)
	if principal == nil {
		httpx.Unauthorized(c, "no session")
		return
	}
	if err := h.Auth.Logout(c.Request.Context(), principal.JTI, principal.UserID, principal.ExpiresAt); err != nil {
		httpx.Internal(c, err)
		return
	}
	_ = h.Audit.Record(c.Request.Context(), audit.Event{
		Action:    "auth.logout",
		Entity:    "user",
		EntityID:  itoa(principal.UserID),
		ActorID:   principal.UserID,
		ActorUser: principal.Username,
		RequestID: c.GetString(httpx.RequestIDCtxKey),
		SourceIP:  c.ClientIP(),
	}, nil)
	httpx.OK(c, gin.H{"status": "logged_out"})
}

func (h *HandlerCtx) me(c *gin.Context) {
	p := middleware.CurrentPrincipal(c)
	if p == nil {
		httpx.Unauthorized(c, "no session")
		return
	}
	scopeIDs := make([]int64, 0, len(p.ScopeInstitutionIDs))
	for id := range p.ScopeInstitutionIDs {
		scopeIDs = append(scopeIDs, id)
	}
	perms := make([]string, 0, len(p.Permissions))
	for p := range p.Permissions {
		perms = append(perms, p)
	}
	httpx.OK(c, gin.H{
		"id":                     p.UserID,
		"username":               p.Username,
		"display_name":           p.DisplayName,
		"roles":                  p.Roles,
		"permissions":            perms,
		"scope_institution_ids":  scopeIDs,
		"primary_institution_id": p.PrimaryInstitutionID,
		"expires_at":             p.ExpiresAt,
	})
}
