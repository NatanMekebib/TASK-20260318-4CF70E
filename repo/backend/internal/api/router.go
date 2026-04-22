package api

import (
	"database/sql"
	"net/http"
	"os"
	"time"

	"github.com/gin-contrib/cors"
	"github.com/gin-gonic/gin"

	"github.com/pharmaops/backend/internal/audit"
	"github.com/pharmaops/backend/internal/auth"
	"github.com/pharmaops/backend/internal/config"
	"github.com/pharmaops/backend/internal/crypto"
	"github.com/pharmaops/backend/internal/httpx"
	"github.com/pharmaops/backend/internal/middleware"
	"github.com/pharmaops/backend/internal/scope"
)

// Dependencies groups the long-lived singletons shared by handlers.
type Dependencies struct {
	Config    *config.Config
	DB        *sql.DB
	Keystore  *crypto.Keystore
	JWTSecret []byte
}

// NewRouter assembles middleware + module routes. The frontend SPA (if built)
// is served from the directory referenced by config.Server.StaticDir.
func NewRouter(d *Dependencies) *gin.Engine {
	if gin.Mode() != gin.DebugMode {
		gin.SetMode(gin.ReleaseMode)
	}
	r := gin.New()
	r.Use(middleware.Recovery())
	r.Use(httpx.RequestID())
	r.Use(middleware.AccessLog())
	r.Use(cors.New(cors.Config{
		AllowAllOrigins:  false,
		AllowOriginFunc:  func(origin string) bool { return true },
		AllowMethods:     []string{"GET", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"},
		AllowHeaders:     []string{"Authorization", "Content-Type", "X-Request-ID"},
		ExposeHeaders:    []string{"X-Request-ID"},
		AllowCredentials: true,
		MaxAge:           12 * time.Hour,
	}))
	r.Use(middleware.ContentTypeJSON())

	authSvc := &auth.Service{
		DB:              d.DB,
		Secret:          d.JWTSecret,
		TokenTTL:        d.Config.TokenTTL(),
		MaxAttempts:     d.Config.Auth.LoginMaxAttempts,
		LockoutDuration: d.Config.LockoutDuration(),
	}
	resolver := scope.New(d.DB)
	recorder := audit.New(d.DB)

	// Shared handler context bundle.
	ctx := &HandlerCtx{
		Cfg:      d.Config,
		DB:       d.DB,
		Keystore: d.Keystore,
		Auth:     authSvc,
		Resolver: resolver,
		Audit:    recorder,
	}

	r.GET("/healthz", func(c *gin.Context) { c.JSON(http.StatusOK, gin.H{"status": "ok"}) })

	v1 := r.Group("/api/v1")
	v1.POST("/auth/login", ctx.login)
	v1.GET("/auth/redeem", ctx.redeemDownload) // signed-URL download (public-to-api, token-gated)

	authed := v1.Group("")
	authed.Use(middleware.Authenticator(authSvc, resolver, d.DB))
	authed.POST("/auth/logout", ctx.logout)
	authed.GET("/auth/me", ctx.me)

	registerUserRoutes(authed, ctx)
	registerCandidateRoutes(authed, ctx)
	registerPositionRoutes(authed, ctx)
	registerMatchRoutes(authed, ctx)
	registerPartyRoutes(authed, ctx)
	registerQualificationRoutes(authed, ctx)
	registerPurchaseRoutes(authed, ctx)
	registerCaseRoutes(authed, ctx)
	registerAttachmentRoutes(authed, ctx)
	registerAuditRoutes(authed, ctx)

	// SPA static assets (optional: empty path disables).
	if dir := d.Config.Server.StaticDir; dir != "" {
		if _, err := os.Stat(dir); err == nil {
			r.Use(middleware.ServeSPA(dir))
		}
	}

	return r
}
