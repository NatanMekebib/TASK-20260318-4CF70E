package middleware

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/pharmaops/backend/internal/auth"
	"github.com/pharmaops/backend/internal/httpx"
	"github.com/pharmaops/backend/internal/scope"
)

// Authenticator verifies JWT, rejects revoked tokens, loads the effective
// scope + permission resolution, and stashes it on the context.
func Authenticator(authSvc *auth.Service, resolver *scope.Resolver, db *sql.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		raw := extractBearer(c.GetHeader("Authorization"))
		if raw == "" {
			httpx.Unauthorized(c, "missing bearer token")
			return
		}
		claims, err := auth.ParseToken(authSvc.Secret, raw)
		if err != nil {
			httpx.Unauthorized(c, "invalid token")
			return
		}
		if claims.ExpiresAt == nil || claims.ExpiresAt.Time.Before(time.Now().UTC()) {
			httpx.Unauthorized(c, "token expired")
			return
		}
		revoked, err := authSvc.IsRevoked(c.Request.Context(), claims.ID)
		if err != nil {
			httpx.Internal(c, err)
			return
		}
		if revoked {
			httpx.Unauthorized(c, "token revoked")
			return
		}

		principal, err := loadPrincipal(c.Request.Context(), db, resolver, claims)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				httpx.Unauthorized(c, "user not found")
				return
			}
			httpx.Internal(c, err)
			return
		}

		c.Set(httpx.ActorIDCtxKey, principal.UserID)
		c.Set(httpx.ActorUserCtxKey, principal.Username)
		c.Set(httpx.PermissionCtxKey, principal.Permissions)
		c.Set(httpx.ScopeCtxKey, &scope.Resolution{
			UserID:         principal.UserID,
			Permissions:    principal.Permissions,
			Roles:          principal.Roles,
			InstitutionIDs: principal.ScopeInstitutionIDs,
		})
		c.Set("principal", principal)
		c.Next()
	}
}

// RequirePermission blocks the request unless the principal holds `code`.
func RequirePermission(code string) gin.HandlerFunc {
	return func(c *gin.Context) {
		res := CurrentScope(c)
		if res == nil || !res.HasPermission(code) {
			httpx.Forbidden(c, "missing permission: "+code)
			return
		}
		c.Next()
	}
}

// AssertScope enforces that `instID` is within the current scope (detail/
// write endpoints use this). List endpoints should use the scope resolution
// directly to append a WHERE institution_id IN (...) predicate.
func AssertScope(c *gin.Context, instID int64) bool {
	res := CurrentScope(c)
	if res == nil || !res.Allows(instID) {
		httpx.Forbidden(c, "institution out of scope")
		return false
	}
	return true
}

// CurrentScope returns the scope.Resolution attached by Authenticator.
func CurrentScope(c *gin.Context) *scope.Resolution {
	v, ok := c.Get(httpx.ScopeCtxKey)
	if !ok {
		return nil
	}
	res, _ := v.(*scope.Resolution)
	return res
}

// CurrentPrincipal returns the logged-in user.
func CurrentPrincipal(c *gin.Context) *auth.Principal {
	v, ok := c.Get("principal")
	if !ok {
		return nil
	}
	p, _ := v.(*auth.Principal)
	return p
}

func extractBearer(h string) string {
	if h == "" {
		return ""
	}
	parts := strings.SplitN(h, " ", 2)
	if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
		return ""
	}
	return strings.TrimSpace(parts[1])
}

func loadPrincipal(ctx context.Context, db *sql.DB, resolver *scope.Resolver, claims *auth.Claims) (*auth.Principal, error) {
	var (
		display   string
		status    string
		primary   sql.NullInt64
	)
	err := db.QueryRowContext(ctx,
		`SELECT display_name, status, primary_institution_id FROM users WHERE id = ?`,
		claims.UserID).Scan(&display, &status, &primary)
	if err != nil {
		return nil, err
	}
	if status != "active" {
		return nil, auth.ErrAccountDisabled
	}
	res, err := resolver.Resolve(ctx, claims.UserID)
	if err != nil {
		return nil, err
	}
	return &auth.Principal{
		UserID:               claims.UserID,
		Username:             claims.Username,
		DisplayName:          display,
		Roles:                res.Roles,
		Permissions:          res.Permissions,
		ScopeInstitutionIDs:  res.InstitutionIDs,
		PrimaryInstitutionID: primary.Int64,
		JTI:                  claims.ID,
		ExpiresAt:            claims.ExpiresAt.Time,
	}, nil
}

// ContentTypeJSON rejects mutating requests with unexpected content types.
func ContentTypeJSON() gin.HandlerFunc {
	return func(c *gin.Context) {
		m := c.Request.Method
		if m == http.MethodGet || m == http.MethodDelete || m == http.MethodOptions {
			c.Next()
			return
		}
		ct := c.GetHeader("Content-Type")
		if ct == "" || strings.HasPrefix(ct, "application/json") || strings.HasPrefix(ct, "multipart/form-data") || strings.HasPrefix(ct, "application/octet-stream") {
			c.Next()
			return
		}
		httpx.BadRequest(c, "UNSUPPORTED_CONTENT_TYPE", "unsupported content type", map[string]any{"got": ct})
	}
}
