package api

import (
	"database/sql"

	"github.com/pharmaops/backend/internal/audit"
	"github.com/pharmaops/backend/internal/auth"
	"github.com/pharmaops/backend/internal/config"
	"github.com/pharmaops/backend/internal/crypto"
	"github.com/pharmaops/backend/internal/scope"
)

// HandlerCtx bundles dependencies passed to every handler. Grouping them keeps
// handler signatures lightweight without resorting to package-level globals.
type HandlerCtx struct {
	Cfg      *config.Config
	DB       *sql.DB
	Keystore *crypto.Keystore
	Auth     *auth.Service
	Resolver *scope.Resolver
	Audit    *audit.Recorder
}
