package api

import (
	"context"
	"database/sql"
	"errors"

	"github.com/gin-gonic/gin"

	"github.com/pharmaops/backend/internal/audit"
	"github.com/pharmaops/backend/internal/auth"
	"github.com/pharmaops/backend/internal/httpx"
	"github.com/pharmaops/backend/internal/middleware"
)

func registerUserRoutes(r *gin.RouterGroup, h *HandlerCtx) {
	g := r.Group("/users")
	g.GET("", middleware.RequirePermission("users.read"), h.listUsers)
	g.POST("", middleware.RequirePermission("users.write"), h.createUser)
	g.PATCH("/:id/password", h.changeOwnPassword)
	g.POST("/:id/roles", middleware.RequirePermission("users.write"), h.assignRoles)
	g.POST("/:id/scopes", middleware.RequirePermission("users.write"), h.assignScopes)

	i := r.Group("/institutions")
	i.GET("", h.listInstitutions)
}

type userRow struct {
	ID          int64    `json:"id"`
	Username    string   `json:"username"`
	DisplayName string   `json:"display_name"`
	Status      string   `json:"status"`
	Institution int64    `json:"primary_institution_id"`
	Roles       []string `json:"roles"`
}

func (h *HandlerCtx) listUsers(c *gin.Context) {
	limit, offset := pageParams(c)
	rows, err := h.DB.QueryContext(c.Request.Context(), `
        SELECT u.id, u.username, u.display_name, u.status,
               IFNULL(u.primary_institution_id, 0),
               GROUP_CONCAT(r.code)
          FROM users u
          LEFT JOIN user_roles ur ON ur.user_id = u.id
          LEFT JOIN roles r ON r.id = ur.role_id
      GROUP BY u.id
      ORDER BY u.id
         LIMIT ? OFFSET ?`, limit, offset)
	if err != nil {
		httpx.Internal(c, err)
		return
	}
	defer rows.Close()
	out := []userRow{}
	for rows.Next() {
		var u userRow
		var roles sql.NullString
		if err := rows.Scan(&u.ID, &u.Username, &u.DisplayName, &u.Status, &u.Institution, &roles); err != nil {
			httpx.Internal(c, err)
			return
		}
		if roles.Valid && roles.String != "" {
			u.Roles = splitComma(roles.String)
		}
		out = append(out, u)
	}
	httpx.OK(c, gin.H{"items": out, "limit": limit, "offset": offset})
}

type createUserRequest struct {
	Username             string   `json:"username"`
	DisplayName          string   `json:"display_name"`
	Password             string   `json:"password"`
	PrimaryInstitutionID int64    `json:"primary_institution_id"`
	Roles                []string `json:"roles"`
}

func (h *HandlerCtx) createUser(c *gin.Context) {
	var req createUserRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		httpx.BadRequest(c, "INVALID_REQUEST", "invalid payload", nil)
		return
	}
	if req.Username == "" || req.DisplayName == "" {
		httpx.Unprocessable(c, "MISSING_REQUIRED_FIELD", "username and display_name are required", nil)
		return
	}
	hash, err := auth.HashPassword(req.Password, h.Cfg.Auth.BcryptCost)
	if err != nil {
		httpx.Unprocessable(c, "WEAK_PASSWORD", err.Error(), nil)
		return
	}

	principal := middleware.CurrentPrincipal(c)
	if req.PrimaryInstitutionID != 0 && !middleware.AssertScope(c, req.PrimaryInstitutionID) {
		return
	}

	tx, err := h.DB.BeginTx(c.Request.Context(), nil)
	if err != nil {
		httpx.Internal(c, err)
		return
	}
	defer tx.Rollback()

	res, err := tx.ExecContext(c.Request.Context(),
		`INSERT INTO users (username, display_name, password_hash, primary_institution_id)
         VALUES (?, ?, ?, ?)`,
		req.Username, req.DisplayName, hash,
		nullableInt64(req.PrimaryInstitutionID))
	if err != nil {
		httpx.Conflict(c, "USERNAME_EXISTS", "username already exists", nil)
		return
	}
	userID, _ := res.LastInsertId()

	if len(req.Roles) > 0 {
		if err := attachRoles(c.Request.Context(), tx, userID, req.Roles); err != nil {
			httpx.BadRequest(c, "INVALID_ROLE", err.Error(), nil)
			return
		}
	}
	_ = principal // reserved for future ownership checks

	if err := tx.Commit(); err != nil {
		httpx.Internal(c, err)
		return
	}

	_ = h.Audit.Record(c.Request.Context(), audit.Event{
		Action:    "user.create",
		Entity:    "user",
		EntityID:  itoa(userID),
		ActorID:   principal.UserID,
		ActorUser: principal.Username,
		RequestID: c.GetString(httpx.RequestIDCtxKey),
		SourceIP:  c.ClientIP(),
	}, []audit.FieldDiff{
		{Field: "username", After: req.Username},
		{Field: "display_name", After: req.DisplayName},
		{Field: "roles", After: req.Roles},
	})

	httpx.Created(c, gin.H{"id": userID})
}

type changePasswordRequest struct {
	Current string `json:"current_password"`
	New     string `json:"new_password"`
}

func (h *HandlerCtx) changeOwnPassword(c *gin.Context) {
	id, ok := parseID(c, "id")
	if !ok {
		return
	}
	principal := middleware.CurrentPrincipal(c)
	if principal.UserID != id && !middleware.CurrentScope(c).HasPermission("users.write") {
		httpx.Forbidden(c, "cannot change another user's password")
		return
	}
	var req changePasswordRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		httpx.BadRequest(c, "INVALID_REQUEST", "invalid payload", nil)
		return
	}
	if principal.UserID == id {
		var hash string
		if err := h.DB.QueryRowContext(c.Request.Context(),
			`SELECT password_hash FROM users WHERE id = ?`, id).Scan(&hash); err != nil {
			httpx.Internal(c, err)
			return
		}
		if err := auth.CheckPassword(hash, req.Current); err != nil {
			httpx.Unauthorized(c, "current password is incorrect")
			return
		}
	}
	newHash, err := auth.HashPassword(req.New, h.Cfg.Auth.BcryptCost)
	if err != nil {
		httpx.Unprocessable(c, "WEAK_PASSWORD", err.Error(), nil)
		return
	}
	if _, err := h.DB.ExecContext(c.Request.Context(),
		`UPDATE users SET password_hash = ? WHERE id = ?`, newHash, id); err != nil {
		httpx.Internal(c, err)
		return
	}
	_ = h.Audit.Record(c.Request.Context(), audit.Event{
		Action:    "user.password_change",
		Entity:    "user",
		EntityID:  itoa(id),
		ActorID:   principal.UserID,
		ActorUser: principal.Username,
		RequestID: c.GetString(httpx.RequestIDCtxKey),
		SourceIP:  c.ClientIP(),
	}, nil)
	httpx.OK(c, gin.H{"status": "password_updated"})
}

type assignRolesRequest struct {
	Roles []string `json:"roles"`
}

func (h *HandlerCtx) assignRoles(c *gin.Context) {
	id, ok := parseID(c, "id")
	if !ok {
		return
	}
	var req assignRolesRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		httpx.BadRequest(c, "INVALID_REQUEST", "invalid payload", nil)
		return
	}
	tx, err := h.DB.BeginTx(c.Request.Context(), nil)
	if err != nil {
		httpx.Internal(c, err)
		return
	}
	defer tx.Rollback()
	var beforeRaw sql.NullString
	if err := tx.QueryRowContext(c.Request.Context(),
		`SELECT GROUP_CONCAT(r.code)
           FROM user_roles ur JOIN roles r ON r.id = ur.role_id
          WHERE ur.user_id = ?`, id).Scan(&beforeRaw); err != nil && !errors.Is(err, sql.ErrNoRows) {
		httpx.Internal(c, err)
		return
	}
	if _, err := tx.ExecContext(c.Request.Context(),
		`DELETE FROM user_roles WHERE user_id = ?`, id); err != nil {
		httpx.Internal(c, err)
		return
	}
	if len(req.Roles) > 0 {
		if err := attachRoles(c.Request.Context(), tx, id, req.Roles); err != nil {
			httpx.BadRequest(c, "INVALID_ROLE", err.Error(), nil)
			return
		}
	}
	if err := tx.Commit(); err != nil {
		httpx.Internal(c, err)
		return
	}
	principal := middleware.CurrentPrincipal(c)
	before := []string{}
	if beforeRaw.Valid && beforeRaw.String != "" {
		before = splitComma(beforeRaw.String)
	}
	_ = h.Audit.Record(c.Request.Context(), audit.Event{
		Action:    "user.roles",
		Entity:    "user",
		EntityID:  itoa(id),
		ActorID:   principal.UserID,
		ActorUser: principal.Username,
		RequestID: c.GetString(httpx.RequestIDCtxKey),
		SourceIP:  c.ClientIP(),
	}, []audit.FieldDiff{{Field: "roles", Before: before, After: req.Roles}})
	httpx.OK(c, gin.H{"status": "updated"})
}

type assignScopesRequest struct {
	InstitutionIDs []int64 `json:"institution_ids"`
}

func (h *HandlerCtx) assignScopes(c *gin.Context) {
	id, ok := parseID(c, "id")
	if !ok {
		return
	}
	var req assignScopesRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		httpx.BadRequest(c, "INVALID_REQUEST", "invalid payload", nil)
		return
	}
	tx, err := h.DB.BeginTx(c.Request.Context(), nil)
	if err != nil {
		httpx.Internal(c, err)
		return
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(c.Request.Context(),
		`DELETE FROM scope_grants WHERE user_id = ?`, id); err != nil {
		httpx.Internal(c, err)
		return
	}
	principal := middleware.CurrentPrincipal(c)
	for _, inst := range req.InstitutionIDs {
		if _, err := tx.ExecContext(c.Request.Context(),
			`INSERT IGNORE INTO scope_grants (user_id, institution_id, granted_by) VALUES (?, ?, ?)`,
			id, inst, principal.UserID); err != nil {
			httpx.Internal(c, err)
			return
		}
	}
	if err := tx.Commit(); err != nil {
		httpx.Internal(c, err)
		return
	}
	_ = h.Audit.Record(c.Request.Context(), audit.Event{
		Action:    "user.scopes",
		Entity:    "user",
		EntityID:  itoa(id),
		ActorID:   principal.UserID,
		ActorUser: principal.Username,
		RequestID: c.GetString(httpx.RequestIDCtxKey),
		SourceIP:  c.ClientIP(),
	}, []audit.FieldDiff{{Field: "institution_ids", After: req.InstitutionIDs}})
	httpx.OK(c, gin.H{"status": "updated"})
}

type institutionRow struct {
	ID       int64  `json:"id"`
	ParentID *int64 `json:"parent_id,omitempty"`
	Code     string `json:"code"`
	Name     string `json:"name"`
	Kind     string `json:"kind"`
}

func (h *HandlerCtx) listInstitutions(c *gin.Context) {
	rows, err := h.DB.QueryContext(c.Request.Context(),
		`SELECT id, parent_id, code, name, kind FROM institutions ORDER BY id`)
	if err != nil {
		httpx.Internal(c, err)
		return
	}
	defer rows.Close()
	out := []institutionRow{}
	for rows.Next() {
		var r institutionRow
		var parent sql.NullInt64
		if err := rows.Scan(&r.ID, &parent, &r.Code, &r.Name, &r.Kind); err != nil {
			httpx.Internal(c, err)
			return
		}
		if parent.Valid {
			v := parent.Int64
			r.ParentID = &v
		}
		out = append(out, r)
	}
	httpx.OK(c, gin.H{"items": out})
}

func attachRoles(ctx context.Context, tx *sql.Tx, userID int64, codes []string) error {
	for _, code := range codes {
		var rid int64
		if err := tx.QueryRowContext(ctx, `SELECT id FROM roles WHERE code = ?`, code).Scan(&rid); err != nil {
			return errors.New("unknown role: " + code)
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT IGNORE INTO user_roles (user_id, role_id) VALUES (?, ?)`,
			userID, rid); err != nil {
			return err
		}
	}
	return nil
}

func splitComma(s string) []string {
	var out []string
	start := 0
	for i := 0; i <= len(s); i++ {
		if i == len(s) || s[i] == ',' {
			if i > start {
				out = append(out, s[start:i])
			}
			start = i + 1
		}
	}
	return out
}

func nullableInt64(v int64) any {
	if v == 0 {
		return nil
	}
	return v
}
