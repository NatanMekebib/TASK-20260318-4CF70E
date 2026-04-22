package api

import (
	"database/sql"
	"errors"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/pharmaops/backend/internal/audit"
	"github.com/pharmaops/backend/internal/httpx"
	"github.com/pharmaops/backend/internal/middleware"
)

func registerQualificationRoutes(r *gin.RouterGroup, h *HandlerCtx) {
	g := r.Group("/qualifications")
	g.GET("", middleware.RequirePermission("qualifications.read"), h.listQualifications)
	g.POST("", middleware.RequirePermission("qualifications.write"), h.createQualification)
	g.GET("/:id", middleware.RequirePermission("qualifications.read"), h.getQualification)
	g.PATCH("/:id", middleware.RequirePermission("qualifications.write"), h.updateQualification)
	g.POST("/:id/renew", middleware.RequirePermission("qualifications.write"), h.renewQualification)
	g.POST("/:id/revoke", middleware.RequirePermission("qualifications.write"), h.revokeQualification)
}

type qualificationDTO struct {
	ID            int64     `json:"id"`
	PartyID       int64     `json:"party_id"`
	InstitutionID int64     `json:"institution_id"`
	Type          string    `json:"qualification_type"`
	Identifier    string    `json:"identifier"`
	IssuedAt      *time.Time `json:"issued_at,omitempty"`
	ExpiresAt     time.Time `json:"expires_at"`
	Status        string    `json:"status"`
	DaysUntilExpiry int     `json:"days_until_expiry"`
	AttachmentID  *int64    `json:"attachment_id,omitempty"`
	Notes         string    `json:"notes,omitempty"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

type qualificationWriteRequest struct {
	PartyID       int64     `json:"party_id"`
	InstitutionID int64     `json:"institution_id"`
	Type          string    `json:"qualification_type"`
	Identifier    string    `json:"identifier"`
	IssuedAt      *string   `json:"issued_at"`
	ExpiresAt     string    `json:"expires_at"`
	AttachmentID  *int64    `json:"attachment_id"`
	Notes         string    `json:"notes"`
}

func (h *HandlerCtx) listQualifications(c *gin.Context) {
	res := middleware.CurrentScope(c)
	clause, args := res.Placeholders()
	q := `SELECT id, party_id, institution_id, qualification_type, identifier, issued_at, expires_at,
                 status, attachment_id, IFNULL(notes, ''), created_at, updated_at
            FROM qualifications
           WHERE institution_id ` + clause
	if status := c.Query("status"); status != "" {
		q += ` AND status = ?`
		args = append(args, status)
	}
	if partyID := c.Query("party_id"); partyID != "" {
		q += ` AND party_id = ?`
		args = append(args, partyID)
	}
	limit, offset := pageParams(c)
	q += ` ORDER BY expires_at ASC, id ASC LIMIT ? OFFSET ?`
	args = append(args, limit, offset)
	rows, err := h.DB.QueryContext(c.Request.Context(), q, args...)
	if err != nil {
		httpx.Internal(c, err)
		return
	}
	defer rows.Close()
	reminderDays := h.Cfg.Scheduler.ExpiryReminderWindowDays
	out := []qualificationDTO{}
	now := time.Now().UTC()
	for rows.Next() {
		dto, err := scanQualification(rows)
		if err != nil {
			httpx.Internal(c, err)
			return
		}
		dto.DaysUntilExpiry = int(dto.ExpiresAt.Sub(now).Hours() / 24)
		// Read-time correction (Q9): a qualification past its expiry must not
		// advertise as active even if the scheduler hasn't yet flipped it.
		if dto.Status == "active" && now.After(dto.ExpiresAt) {
			dto.Status = "expired"
		} else if dto.Status == "active" && dto.DaysUntilExpiry <= reminderDays {
			dto.Status = "expiring_soon"
		}
		out = append(out, dto)
	}
	httpx.OK(c, gin.H{"items": out, "limit": limit, "offset": offset, "reminder_window_days": reminderDays})
}

func (h *HandlerCtx) createQualification(c *gin.Context) {
	var req qualificationWriteRequest
	if err := c.ShouldBindJSON(&req); err != nil || req.PartyID == 0 || req.InstitutionID == 0 || req.Type == "" || req.Identifier == "" || req.ExpiresAt == "" {
		httpx.Unprocessable(c, "MISSING_REQUIRED_FIELD",
			"party_id, institution_id, qualification_type, identifier, expires_at are required", nil)
		return
	}
	if !middleware.AssertScope(c, req.InstitutionID) {
		return
	}
	expires, err := time.Parse("2006-01-02", req.ExpiresAt)
	if err != nil {
		httpx.Unprocessable(c, "INVALID_DATE", "expires_at must be YYYY-MM-DD", nil)
		return
	}
	var issuedSQL any
	if req.IssuedAt != nil && *req.IssuedAt != "" {
		issued, err := time.Parse("2006-01-02", *req.IssuedAt)
		if err != nil {
			httpx.Unprocessable(c, "INVALID_DATE", "issued_at must be YYYY-MM-DD", nil)
			return
		}
		issuedSQL = issued
	}
	res, err := h.DB.ExecContext(c.Request.Context(),
		`INSERT INTO qualifications (party_id, institution_id, qualification_type, identifier,
                                     issued_at, expires_at, attachment_id, notes)
         VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		req.PartyID, req.InstitutionID, req.Type, req.Identifier,
		issuedSQL, expires, req.AttachmentID, nullIfEmpty(req.Notes))
	if err != nil {
		httpx.Internal(c, err)
		return
	}
	id, _ := res.LastInsertId()
	principal := middleware.CurrentPrincipal(c)
	_ = h.Audit.Record(c.Request.Context(), audit.Event{
		Action:        "qualification.create",
		Entity:        "qualification",
		EntityID:      itoa(id),
		ActorID:       principal.UserID,
		ActorUser:     principal.Username,
		InstitutionID: req.InstitutionID,
		RequestID:     c.GetString(httpx.RequestIDCtxKey),
		SourceIP:      c.ClientIP(),
	}, []audit.FieldDiff{
		{Field: "qualification_type", After: req.Type},
		{Field: "identifier", After: req.Identifier},
		{Field: "expires_at", After: req.ExpiresAt},
	})
	httpx.Created(c, gin.H{"id": id})
}

func (h *HandlerCtx) getQualification(c *gin.Context) {
	id, ok := parseID(c, "id")
	if !ok {
		return
	}
	res := middleware.CurrentScope(c)
	clause, args := res.Placeholders()
	row := h.DB.QueryRowContext(c.Request.Context(),
		`SELECT id, party_id, institution_id, qualification_type, identifier, issued_at, expires_at,
                status, attachment_id, IFNULL(notes, ''), created_at, updated_at
           FROM qualifications
          WHERE id = ? AND institution_id `+clause, append([]any{id}, args...)...)
	dto, err := scanQualification(row)
	if errors.Is(err, sql.ErrNoRows) {
		httpx.NotFound(c, "qualification not found or out of scope")
		return
	}
	if err != nil {
		httpx.Internal(c, err)
		return
	}
	httpx.OK(c, dto)
}

func (h *HandlerCtx) updateQualification(c *gin.Context) {
	id, ok := parseID(c, "id")
	if !ok {
		return
	}
	var req qualificationWriteRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		httpx.BadRequest(c, "INVALID_REQUEST", "invalid payload", nil)
		return
	}
	res := middleware.CurrentScope(c)
	clause, args := res.Placeholders()
	var instID int64
	if err := h.DB.QueryRowContext(c.Request.Context(),
		`SELECT institution_id FROM qualifications WHERE id = ? AND institution_id `+clause,
		append([]any{id}, args...)...).Scan(&instID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			httpx.NotFound(c, "qualification not found or out of scope")
			return
		}
		httpx.Internal(c, err)
		return
	}
	var (
		expires *time.Time
		issued  *time.Time
	)
	if req.ExpiresAt != "" {
		t, err := time.Parse("2006-01-02", req.ExpiresAt)
		if err != nil {
			httpx.Unprocessable(c, "INVALID_DATE", "expires_at must be YYYY-MM-DD", nil)
			return
		}
		expires = &t
	}
	if req.IssuedAt != nil && *req.IssuedAt != "" {
		t, err := time.Parse("2006-01-02", *req.IssuedAt)
		if err != nil {
			httpx.Unprocessable(c, "INVALID_DATE", "issued_at must be YYYY-MM-DD", nil)
			return
		}
		issued = &t
	}
	if _, err := h.DB.ExecContext(c.Request.Context(),
		`UPDATE qualifications
            SET qualification_type = COALESCE(NULLIF(?, ''), qualification_type),
                identifier         = COALESCE(NULLIF(?, ''), identifier),
                issued_at          = COALESCE(?, issued_at),
                expires_at         = COALESCE(?, expires_at),
                attachment_id      = COALESCE(?, attachment_id),
                notes              = COALESCE(NULLIF(?, ''), notes)
          WHERE id = ?`,
		req.Type, req.Identifier, issued, expires, req.AttachmentID, req.Notes, id); err != nil {
		httpx.Internal(c, err)
		return
	}
	principal := middleware.CurrentPrincipal(c)
	_ = h.Audit.Record(c.Request.Context(), audit.Event{
		Action:        "qualification.update",
		Entity:        "qualification",
		EntityID:      itoa(id),
		ActorID:       principal.UserID,
		ActorUser:     principal.Username,
		InstitutionID: instID,
		RequestID:     c.GetString(httpx.RequestIDCtxKey),
		SourceIP:      c.ClientIP(),
	}, []audit.FieldDiff{
		{Field: "qualification_type", After: req.Type},
		{Field: "expires_at", After: req.ExpiresAt},
	})
	httpx.OK(c, gin.H{"status": "updated"})
}

type renewRequest struct {
	ExpiresAt string `json:"expires_at"`
	Note      string `json:"note,omitempty"`
}

func (h *HandlerCtx) renewQualification(c *gin.Context) {
	id, ok := parseID(c, "id")
	if !ok {
		return
	}
	var req renewRequest
	if err := c.ShouldBindJSON(&req); err != nil || req.ExpiresAt == "" {
		httpx.BadRequest(c, "INVALID_REQUEST", "expires_at is required", nil)
		return
	}
	expires, err := time.Parse("2006-01-02", req.ExpiresAt)
	if err != nil {
		httpx.Unprocessable(c, "INVALID_DATE", "expires_at must be YYYY-MM-DD", nil)
		return
	}
	res := middleware.CurrentScope(c)
	clause, args := res.Placeholders()
	var (
		prevExpires time.Time
		prevStatus  string
		instID      int64
	)
	if err := h.DB.QueryRowContext(c.Request.Context(),
		`SELECT expires_at, status, institution_id FROM qualifications
          WHERE id = ? AND institution_id `+clause, append([]any{id}, args...)...).
		Scan(&prevExpires, &prevStatus, &instID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			httpx.NotFound(c, "qualification not found or out of scope")
			return
		}
		httpx.Internal(c, err)
		return
	}
	if _, err := h.DB.ExecContext(c.Request.Context(),
		`UPDATE qualifications SET expires_at = ?, status = 'active' WHERE id = ?`, expires, id); err != nil {
		httpx.Internal(c, err)
		return
	}
	principal := middleware.CurrentPrincipal(c)
	_ = h.Audit.Record(c.Request.Context(), audit.Event{
		Action:        "qualification.renew",
		Entity:        "qualification",
		EntityID:      itoa(id),
		ActorID:       principal.UserID,
		ActorUser:     principal.Username,
		InstitutionID: instID,
		RequestID:     c.GetString(httpx.RequestIDCtxKey),
		SourceIP:      c.ClientIP(),
		Metadata:      map[string]any{"note": req.Note},
	}, []audit.FieldDiff{
		{Field: "expires_at", Before: prevExpires.Format("2006-01-02"), After: expires.Format("2006-01-02")},
		{Field: "status", Before: prevStatus, After: "active"},
	})
	httpx.OK(c, gin.H{"status": "renewed"})
}

type revokeRequest struct {
	Reason string `json:"reason"`
}

func (h *HandlerCtx) revokeQualification(c *gin.Context) {
	id, ok := parseID(c, "id")
	if !ok {
		return
	}
	var req revokeRequest
	if err := c.ShouldBindJSON(&req); err != nil || req.Reason == "" {
		httpx.Unprocessable(c, "REASON_REQUIRED", "reason is required", nil)
		return
	}
	res := middleware.CurrentScope(c)
	clause, args := res.Placeholders()
	var prevStatus string
	var instID int64
	if err := h.DB.QueryRowContext(c.Request.Context(),
		`SELECT status, institution_id FROM qualifications WHERE id = ? AND institution_id `+clause,
		append([]any{id}, args...)...).Scan(&prevStatus, &instID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			httpx.NotFound(c, "qualification not found or out of scope")
			return
		}
		httpx.Internal(c, err)
		return
	}
	if _, err := h.DB.ExecContext(c.Request.Context(),
		`UPDATE qualifications SET status = 'revoked', notes = CONCAT_WS('; ', IFNULL(notes, ''), ?) WHERE id = ?`,
		"revoked: "+req.Reason, id); err != nil {
		httpx.Internal(c, err)
		return
	}
	principal := middleware.CurrentPrincipal(c)
	_ = h.Audit.Record(c.Request.Context(), audit.Event{
		Action:        "qualification.revoke",
		Entity:        "qualification",
		EntityID:      itoa(id),
		ActorID:       principal.UserID,
		ActorUser:     principal.Username,
		InstitutionID: instID,
		RequestID:     c.GetString(httpx.RequestIDCtxKey),
		SourceIP:      c.ClientIP(),
		Metadata:      map[string]any{"reason": req.Reason},
	}, []audit.FieldDiff{{Field: "status", Before: prevStatus, After: "revoked"}})
	httpx.OK(c, gin.H{"status": "revoked"})
}

func scanQualification(row interface{ Scan(...any) error }) (qualificationDTO, error) {
	var (
		dto          qualificationDTO
		issued       sql.NullTime
		attachmentID sql.NullInt64
		notes        string
	)
	if err := row.Scan(&dto.ID, &dto.PartyID, &dto.InstitutionID, &dto.Type, &dto.Identifier,
		&issued, &dto.ExpiresAt, &dto.Status, &attachmentID, &notes, &dto.CreatedAt, &dto.UpdatedAt); err != nil {
		return dto, err
	}
	if issued.Valid {
		dto.IssuedAt = &issued.Time
	}
	if attachmentID.Valid {
		v := attachmentID.Int64
		dto.AttachmentID = &v
	}
	dto.Notes = notes
	return dto, nil
}
