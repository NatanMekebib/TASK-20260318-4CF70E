package api

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/pharmaops/backend/internal/audit"
	"github.com/pharmaops/backend/internal/httpx"
	"github.com/pharmaops/backend/internal/middleware"
)

func registerCaseRoutes(r *gin.RouterGroup, h *HandlerCtx) {
	g := r.Group("/cases")
	g.GET("", middleware.RequirePermission("cases.read"), h.listCases)
	g.POST("", middleware.RequirePermission("cases.write"), h.submitCase)
	g.GET("/:id", middleware.RequirePermission("cases.read"), h.getCase)
	g.POST("/:id/assign", middleware.RequirePermission("cases.assign"), h.assignCase)
	g.POST("/:id/transition", middleware.RequirePermission("cases.write"), h.transitionCase)
	g.POST("/:id/attachments", middleware.RequirePermission("cases.write"), h.linkAttachment)
	g.POST("/:id/fees", middleware.RequirePermission("fees.write"), h.recordFee)
	g.GET("/:id/fees", middleware.RequirePermission("fees.read"), h.listFees)
}

type caseDTO struct {
	ID            int64          `json:"id"`
	CaseNumber    string         `json:"case_number"`
	InstitutionID int64          `json:"institution_id"`
	CaseType      string         `json:"case_type"`
	SubjectRef    string         `json:"subject_ref"`
	Title         string         `json:"title"`
	Description   string         `json:"description,omitempty"`
	OccurredAt    time.Time      `json:"occurred_at"`
	Status        string         `json:"status"`
	SubmitterID   int64          `json:"submitter_id"`
	HandlerID     *int64         `json:"handler_id,omitempty"`
	CustomFields  map[string]any `json:"custom_fields,omitempty"`
	Tags          []string       `json:"tags,omitempty"`
	CreatedAt     time.Time      `json:"created_at"`
	UpdatedAt     time.Time      `json:"updated_at"`
}

type caseSubmitRequest struct {
	InstitutionID int64          `json:"institution_id"`
	CaseType      string         `json:"case_type"`
	SubjectRef    string         `json:"subject_ref"`
	Title         string         `json:"title"`
	Description   string         `json:"description"`
	OccurredAt    string         `json:"occurred_at"` // RFC3339
	CustomFields  map[string]any `json:"custom_fields"`
	Tags          []string       `json:"tags"`
}

// dedupWindow is the fixed 5-minute blocker for identical submissions.
const dedupWindow = 5 * time.Minute

func (h *HandlerCtx) listCases(c *gin.Context) {
	res := middleware.CurrentScope(c)
	clause, args := res.Placeholders()
	q := `SELECT id, case_number, institution_id, case_type, subject_ref, title, IFNULL(description, ''),
                 occurred_at, status, submitter_id, handler_id,
                 IFNULL(custom_fields, JSON_OBJECT()), IFNULL(tags, JSON_ARRAY()),
                 created_at, updated_at
            FROM cases
           WHERE institution_id ` + clause
	if s := c.Query("status"); s != "" {
		q += ` AND status = ?`
		args = append(args, s)
	}
	if s := strings.TrimSpace(c.Query("q")); s != "" {
		q += ` AND (title LIKE ? OR subject_ref LIKE ? OR case_number LIKE ?)`
		args = append(args, "%"+s+"%", "%"+s+"%", "%"+s+"%")
	}
	limit, offset := pageParams(c)
	q += ` ORDER BY created_at DESC, id DESC LIMIT ? OFFSET ?`
	args = append(args, limit, offset)
	rows, err := h.DB.QueryContext(c.Request.Context(), q, args...)
	if err != nil {
		httpx.Internal(c, err)
		return
	}
	defer rows.Close()
	out := []caseDTO{}
	for rows.Next() {
		dto, err := scanCase(rows)
		if err != nil {
			httpx.Internal(c, err)
			return
		}
		out = append(out, dto)
	}
	httpx.OK(c, gin.H{"items": out, "limit": limit, "offset": offset})
}

func (h *HandlerCtx) submitCase(c *gin.Context) {
	var req caseSubmitRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		httpx.BadRequest(c, "INVALID_REQUEST", "invalid payload", nil)
		return
	}
	missing := []string{}
	if req.InstitutionID == 0 { missing = append(missing, "institution_id") }
	if req.CaseType == "" { missing = append(missing, "case_type") }
	if req.SubjectRef == "" { missing = append(missing, "subject_ref") }
	if req.Title == "" { missing = append(missing, "title") }
	if req.OccurredAt == "" { missing = append(missing, "occurred_at") }
	if len(missing) > 0 {
		httpx.Unprocessable(c, "MISSING_REQUIRED_FIELD",
			"required case fields are missing", map[string]any{"fields": missing})
		return
	}
	occurred, err := time.Parse(time.RFC3339, req.OccurredAt)
	if err != nil {
		httpx.Unprocessable(c, "INVALID_DATE", "occurred_at must be RFC3339", nil)
		return
	}
	if !middleware.AssertScope(c, req.InstitutionID) {
		return
	}
	principal := middleware.CurrentPrincipal(c)

	var instCode string
	if err := h.DB.QueryRowContext(c.Request.Context(),
		`SELECT code FROM institutions WHERE id = ?`, req.InstitutionID).Scan(&instCode); err != nil {
		httpx.Unprocessable(c, "UNKNOWN_INSTITUTION", "institution not found", nil)
		return
	}
	fingerprint := caseFingerprint(principal.UserID, req.CaseType, req.SubjectRef, instCode)

	// Dedup: any existing case from the same submitter with this fingerprint
	// whose dedup_window_end is still in the future blocks the submission.
	var dupID int64
	err = h.DB.QueryRowContext(c.Request.Context(),
		`SELECT id FROM cases
          WHERE submitter_id = ? AND dedup_fingerprint = ?
            AND dedup_window_end > UTC_TIMESTAMP(3)
          LIMIT 1`, principal.UserID, fingerprint).Scan(&dupID)
	if err == nil && dupID != 0 {
		httpx.Conflict(c, "DUPLICATE_SUBMISSION",
			"an identical case was submitted within the dedup window",
			map[string]any{"case_id": dupID, "window_seconds": int(dedupWindow.Seconds())})
		return
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		httpx.Internal(c, err)
		return
	}

	tx, err := h.DB.BeginTx(c.Request.Context(), nil)
	if err != nil {
		httpx.Internal(c, err)
		return
	}
	defer tx.Rollback()

	number, err := nextCaseNumber(c.Request.Context(), tx, instCode, time.Now().UTC())
	if err != nil {
		httpx.Internal(c, err)
		return
	}

	custom, _ := json.Marshal(req.CustomFields)
	tags, _ := json.Marshal(req.Tags)
	deadline := time.Now().UTC().Add(dedupWindow)

	res, err := tx.ExecContext(c.Request.Context(),
		`INSERT INTO cases (case_number, institution_id, institution_code, case_type, subject_ref,
                            title, description, occurred_at, status, submitter_id,
                            dedup_fingerprint, dedup_window_end, custom_fields, tags)
         VALUES (?, ?, ?, ?, ?, ?, ?, ?, 'submitted', ?, ?, ?, ?, ?)`,
		number, req.InstitutionID, instCode, req.CaseType, req.SubjectRef,
		req.Title, nullIfEmpty(req.Description), occurred, principal.UserID,
		fingerprint, deadline, custom, tags)
	if err != nil {
		httpx.Internal(c, err)
		return
	}
	caseID, _ := res.LastInsertId()

	if _, err := tx.ExecContext(c.Request.Context(),
		`INSERT INTO case_history (case_id, actor_id, action, to_status, note)
         VALUES (?, ?, 'submit', 'submitted', ?)`,
		caseID, principal.UserID, nullIfEmpty(req.Description)); err != nil {
		httpx.Internal(c, err)
		return
	}
	if err := tx.Commit(); err != nil {
		httpx.Internal(c, err)
		return
	}

	_ = h.Audit.Record(c.Request.Context(), audit.Event{
		Action:        "case.submit",
		Entity:        "case",
		EntityID:      itoa(caseID),
		ActorID:       principal.UserID,
		ActorUser:     principal.Username,
		InstitutionID: req.InstitutionID,
		RequestID:     c.GetString(httpx.RequestIDCtxKey),
		SourceIP:      c.ClientIP(),
	}, []audit.FieldDiff{
		{Field: "case_number", After: number},
		{Field: "case_type", After: req.CaseType},
		{Field: "subject_ref", After: req.SubjectRef},
	})

	httpx.Created(c, gin.H{"id": caseID, "case_number": number})
}

func (h *HandlerCtx) getCase(c *gin.Context) {
	id, ok := parseID(c, "id")
	if !ok {
		return
	}
	res := middleware.CurrentScope(c)
	clause, args := res.Placeholders()
	row := h.DB.QueryRowContext(c.Request.Context(),
		`SELECT id, case_number, institution_id, case_type, subject_ref, title, IFNULL(description, ''),
                occurred_at, status, submitter_id, handler_id,
                IFNULL(custom_fields, JSON_OBJECT()), IFNULL(tags, JSON_ARRAY()),
                created_at, updated_at
           FROM cases
          WHERE id = ? AND institution_id `+clause, append([]any{id}, args...)...)
	dto, err := scanCase(row)
	if errors.Is(err, sql.ErrNoRows) {
		httpx.NotFound(c, "case not found or out of scope")
		return
	}
	if err != nil {
		httpx.Internal(c, err)
		return
	}
	history, err := h.loadCaseHistory(c.Request.Context(), id)
	if err != nil {
		httpx.Internal(c, err)
		return
	}
	httpx.OK(c, gin.H{"case": dto, "history": history})
}

type caseHistoryRow struct {
	ID         int64     `json:"id"`
	ActorID    int64     `json:"actor_id"`
	ActorUser  string    `json:"actor_user,omitempty"`
	Action     string    `json:"action"`
	FromStatus string    `json:"from_status,omitempty"`
	ToStatus   string    `json:"to_status,omitempty"`
	Note       string    `json:"note,omitempty"`
	CreatedAt  time.Time `json:"created_at"`
}

func (h *HandlerCtx) loadCaseHistory(ctx context.Context, caseID int64) ([]caseHistoryRow, error) {
	rows, err := h.DB.QueryContext(ctx,
		`SELECT ch.id, ch.actor_id, IFNULL(u.username, ''), ch.action,
                IFNULL(ch.from_status, ''), IFNULL(ch.to_status, ''), IFNULL(ch.note, ''), ch.created_at
           FROM case_history ch
      LEFT JOIN users u ON u.id = ch.actor_id
          WHERE ch.case_id = ?
       ORDER BY ch.created_at ASC, ch.id ASC`, caseID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []caseHistoryRow
	for rows.Next() {
		var r caseHistoryRow
		if err := rows.Scan(&r.ID, &r.ActorID, &r.ActorUser, &r.Action, &r.FromStatus, &r.ToStatus, &r.Note, &r.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

type assignRequest struct {
	HandlerID int64 `json:"handler_id"`
	Note      string `json:"note,omitempty"`
}

func (h *HandlerCtx) assignCase(c *gin.Context) {
	id, ok := parseID(c, "id")
	if !ok {
		return
	}
	var req assignRequest
	if err := c.ShouldBindJSON(&req); err != nil || req.HandlerID == 0 {
		httpx.BadRequest(c, "INVALID_REQUEST", "handler_id is required", nil)
		return
	}
	res := middleware.CurrentScope(c)
	clause, args := res.Placeholders()
	var from string
	var prevHandler sql.NullInt64
	var instID int64
	if err := h.DB.QueryRowContext(c.Request.Context(),
		`SELECT status, handler_id, institution_id FROM cases WHERE id = ? AND institution_id `+clause,
		append([]any{id}, args...)...).Scan(&from, &prevHandler, &instID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			httpx.NotFound(c, "case not found or out of scope")
			return
		}
		httpx.Internal(c, err)
		return
	}
	if from != "submitted" && from != "assigned" && from != "in_progress" {
		httpx.Conflict(c, "ILLEGAL_TRANSITION", "cannot (re)assign case in status "+from, nil)
		return
	}
	to := "assigned"
	tx, err := h.DB.BeginTx(c.Request.Context(), nil)
	if err != nil {
		httpx.Internal(c, err)
		return
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(c.Request.Context(),
		`UPDATE cases SET status = ?, handler_id = ? WHERE id = ?`, to, req.HandlerID, id); err != nil {
		httpx.Internal(c, err)
		return
	}
	principal := middleware.CurrentPrincipal(c)
	if _, err := tx.ExecContext(c.Request.Context(),
		`INSERT INTO case_history (case_id, actor_id, action, from_status, to_status, note, metadata)
         VALUES (?, ?, 'assign', ?, ?, ?, JSON_OBJECT('handler_id', ?))`,
		id, principal.UserID, from, to, nullIfEmpty(req.Note), req.HandlerID); err != nil {
		httpx.Internal(c, err)
		return
	}
	if err := tx.Commit(); err != nil {
		httpx.Internal(c, err)
		return
	}
	_ = h.Audit.Record(c.Request.Context(), audit.Event{
		Action:        "case.assign",
		Entity:        "case",
		EntityID:      itoa(id),
		ActorID:       principal.UserID,
		ActorUser:     principal.Username,
		InstitutionID: instID,
		RequestID:     c.GetString(httpx.RequestIDCtxKey),
		SourceIP:      c.ClientIP(),
	}, []audit.FieldDiff{
		{Field: "status", Before: from, After: to},
		{Field: "handler_id", Before: prevHandler, After: req.HandlerID},
	})
	httpx.OK(c, gin.H{"status": to})
}

var caseTransitions = map[string]map[string]bool{
	"submitted":    {"in_progress": true, "rejected": true, "assigned": true},
	"assigned":     {"in_progress": true, "rejected": true, "assigned": true},
	"in_progress":  {"pending_info": true, "resolved": true, "rejected": true, "assigned": true},
	"pending_info": {"in_progress": true},
	"resolved":     {"closed": true},
	"closed":       {"reopened": true},
	"reopened":     {"in_progress": true},
	"rejected":     {},
}

type caseTransitionRequest struct {
	To     string `json:"to"`
	Reason string `json:"reason,omitempty"`
	Note   string `json:"note,omitempty"`
}

func (h *HandlerCtx) transitionCase(c *gin.Context) {
	id, ok := parseID(c, "id")
	if !ok {
		return
	}
	var req caseTransitionRequest
	if err := c.ShouldBindJSON(&req); err != nil || req.To == "" {
		httpx.BadRequest(c, "INVALID_REQUEST", "to is required", nil)
		return
	}
	res := middleware.CurrentScope(c)
	clause, args := res.Placeholders()
	var from string
	var instID int64
	if err := h.DB.QueryRowContext(c.Request.Context(),
		`SELECT status, institution_id FROM cases WHERE id = ? AND institution_id `+clause,
		append([]any{id}, args...)...).Scan(&from, &instID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			httpx.NotFound(c, "case not found or out of scope")
			return
		}
		httpx.Internal(c, err)
		return
	}
	if req.To == "rejected" && req.Reason == "" {
		httpx.Unprocessable(c, "REASON_REQUIRED", "rejection reason is required", nil)
		return
	}
	allowed, ok := caseTransitions[from]
	if !ok || !allowed[req.To] {
		httpx.Conflict(c, "ILLEGAL_TRANSITION", "transition "+from+" → "+req.To+" is not allowed", nil)
		return
	}
	principal := middleware.CurrentPrincipal(c)
	if req.To == "closed" || req.To == "reopened" {
		if !middleware.CurrentScope(c).HasPermission("cases.close") {
			httpx.Forbidden(c, "cases.close permission required")
			return
		}
	}

	tx, err := h.DB.BeginTx(c.Request.Context(), nil)
	if err != nil {
		httpx.Internal(c, err)
		return
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(c.Request.Context(),
		`UPDATE cases SET status = ? WHERE id = ?`, req.To, id); err != nil {
		httpx.Internal(c, err)
		return
	}
	meta := map[string]any{}
	if req.Reason != "" {
		meta["reason"] = req.Reason
	}
	metaBytes, _ := json.Marshal(meta)
	if _, err := tx.ExecContext(c.Request.Context(),
		`INSERT INTO case_history (case_id, actor_id, action, from_status, to_status, note, metadata)
         VALUES (?, ?, 'transition', ?, ?, ?, ?)`,
		id, principal.UserID, from, req.To, nullIfEmpty(req.Note), metaBytes); err != nil {
		httpx.Internal(c, err)
		return
	}
	if err := tx.Commit(); err != nil {
		httpx.Internal(c, err)
		return
	}
	_ = h.Audit.Record(c.Request.Context(), audit.Event{
		Action:        "case.transition",
		Entity:        "case",
		EntityID:      itoa(id),
		ActorID:       principal.UserID,
		ActorUser:     principal.Username,
		InstitutionID: instID,
		RequestID:     c.GetString(httpx.RequestIDCtxKey),
		SourceIP:      c.ClientIP(),
		Metadata:      meta,
	}, []audit.FieldDiff{{Field: "status", Before: from, After: req.To}})
	httpx.OK(c, gin.H{"status": req.To})
}

type linkAttachmentRequest struct {
	AttachmentID int64 `json:"attachment_id"`
}

func (h *HandlerCtx) linkAttachment(c *gin.Context) {
	id, ok := parseID(c, "id")
	if !ok {
		return
	}
	var req linkAttachmentRequest
	if err := c.ShouldBindJSON(&req); err != nil || req.AttachmentID == 0 {
		httpx.BadRequest(c, "INVALID_REQUEST", "attachment_id is required", nil)
		return
	}
	res := middleware.CurrentScope(c)
	clause, args := res.Placeholders()
	var instID int64
	if err := h.DB.QueryRowContext(c.Request.Context(),
		`SELECT institution_id FROM cases WHERE id = ? AND institution_id `+clause,
		append([]any{id}, args...)...).Scan(&instID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			httpx.NotFound(c, "case not found or out of scope")
			return
		}
		httpx.Internal(c, err)
		return
	}
	principal := middleware.CurrentPrincipal(c)
	if _, err := h.DB.ExecContext(c.Request.Context(),
		`INSERT IGNORE INTO case_attachments (case_id, attachment_id, linked_by)
         VALUES (?, ?, ?)`, id, req.AttachmentID, principal.UserID); err != nil {
		httpx.Internal(c, err)
		return
	}
	_ = h.Audit.Record(c.Request.Context(), audit.Event{
		Action:        "case.attach",
		Entity:        "case",
		EntityID:      itoa(id),
		ActorID:       principal.UserID,
		ActorUser:     principal.Username,
		InstitutionID: instID,
		RequestID:     c.GetString(httpx.RequestIDCtxKey),
		SourceIP:      c.ClientIP(),
	}, []audit.FieldDiff{{Field: "attachment_id", After: req.AttachmentID}})
	httpx.OK(c, gin.H{"status": "linked"})
}

type feeRequest struct {
	Amount   float64 `json:"amount"`
	Currency string  `json:"currency"`
	Status   string  `json:"status"`
}

func (h *HandlerCtx) recordFee(c *gin.Context) {
	id, ok := parseID(c, "id")
	if !ok {
		return
	}
	var req feeRequest
	if err := c.ShouldBindJSON(&req); err != nil || req.Amount <= 0 {
		httpx.Unprocessable(c, "INVALID_FEE", "amount must be positive", nil)
		return
	}
	if req.Currency == "" {
		req.Currency = "USD"
	}
	if req.Status == "" {
		req.Status = "pending"
	}
	res := middleware.CurrentScope(c)
	clause, args := res.Placeholders()
	var instID int64
	if err := h.DB.QueryRowContext(c.Request.Context(),
		`SELECT institution_id FROM cases WHERE id = ? AND institution_id `+clause,
		append([]any{id}, args...)...).Scan(&instID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			httpx.NotFound(c, "case not found or out of scope")
			return
		}
		httpx.Internal(c, err)
		return
	}
	principal := middleware.CurrentPrincipal(c)
	result, err := h.DB.ExecContext(c.Request.Context(),
		`INSERT INTO case_fees (case_id, amount, currency, status, recorded_by)
         VALUES (?, ?, ?, ?, ?)`,
		id, req.Amount, strings.ToUpper(req.Currency), req.Status, principal.UserID)
	if err != nil {
		httpx.Internal(c, err)
		return
	}
	feeID, _ := result.LastInsertId()
	_ = h.Audit.Record(c.Request.Context(), audit.Event{
		Action:        "fee.create",
		Entity:        "case_fee",
		EntityID:      itoa(feeID),
		ActorID:       principal.UserID,
		ActorUser:     principal.Username,
		InstitutionID: instID,
		RequestID:     c.GetString(httpx.RequestIDCtxKey),
		SourceIP:      c.ClientIP(),
	}, []audit.FieldDiff{
		{Field: "amount", After: req.Amount},
		{Field: "currency", After: req.Currency},
		{Field: "status", After: req.Status},
	})
	httpx.Created(c, gin.H{"id": feeID})
}

func (h *HandlerCtx) listFees(c *gin.Context) {
	id, ok := parseID(c, "id")
	if !ok {
		return
	}
	res := middleware.CurrentScope(c)
	clause, args := res.Placeholders()
	var instID int64
	if err := h.DB.QueryRowContext(c.Request.Context(),
		`SELECT institution_id FROM cases WHERE id = ? AND institution_id `+clause,
		append([]any{id}, args...)...).Scan(&instID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			httpx.NotFound(c, "case not found or out of scope")
			return
		}
		httpx.Internal(c, err)
		return
	}
	rows, err := h.DB.QueryContext(c.Request.Context(),
		`SELECT id, amount, currency, status, created_at, updated_at
           FROM case_fees WHERE case_id = ? ORDER BY created_at ASC`, id)
	if err != nil {
		httpx.Internal(c, err)
		return
	}
	defer rows.Close()
	type row struct {
		ID        int64     `json:"id"`
		Amount    float64   `json:"amount"`
		Currency  string    `json:"currency"`
		Status    string    `json:"status"`
		CreatedAt time.Time `json:"created_at"`
		UpdatedAt time.Time `json:"updated_at"`
	}
	out := []row{}
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.ID, &r.Amount, &r.Currency, &r.Status, &r.CreatedAt, &r.UpdatedAt); err != nil {
			httpx.Internal(c, err)
			return
		}
		out = append(out, r)
	}
	httpx.OK(c, gin.H{"items": out})
}

// nextCaseNumber reserves and returns the next case number for (inst, day),
// under a row lock so concurrent submissions receive distinct serials.
func nextCaseNumber(ctx context.Context, tx *sql.Tx, instCode string, now time.Time) (string, error) {
	day := now.UTC().Format("2006-01-02")
	if _, err := tx.ExecContext(ctx,
		`INSERT IGNORE INTO case_number_sequences (institution_code, day, next_serial)
         VALUES (?, ?, 1)`, instCode, day); err != nil {
		return "", err
	}
	var serial int
	if err := tx.QueryRowContext(ctx,
		`SELECT next_serial FROM case_number_sequences
          WHERE institution_code = ? AND day = ? FOR UPDATE`, instCode, day).Scan(&serial); err != nil {
		return "", err
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE case_number_sequences SET next_serial = next_serial + 1
          WHERE institution_code = ? AND day = ?`, instCode, day); err != nil {
		return "", err
	}
	yyyymmdd := now.UTC().Format("20060102")
	return fmt.Sprintf("%s-%s-%06d", yyyymmdd, instCode, serial), nil
}

// caseFingerprint implements Q12: sha256 over a canonical field tuple. The
// submitter_id, case_type, subject_ref and institution_code uniquely identify
// "the same" case within the dedup window.
func caseFingerprint(submitterID int64, caseType, subjectRef, instCode string) string {
	var b strings.Builder
	b.WriteString(strconv.FormatInt(submitterID, 10))
	b.WriteString("|")
	b.WriteString(caseType)
	b.WriteString("|")
	b.WriteString(subjectRef)
	b.WriteString("|")
	b.WriteString(instCode)
	sum := sha256.Sum256([]byte(b.String()))
	return hex.EncodeToString(sum[:])
}

func scanCase(row interface{ Scan(...any) error }) (caseDTO, error) {
	var (
		dto        caseDTO
		desc       string
		handlerID  sql.NullInt64
		customJSON []byte
		tagsJSON   []byte
	)
	if err := row.Scan(&dto.ID, &dto.CaseNumber, &dto.InstitutionID, &dto.CaseType, &dto.SubjectRef,
		&dto.Title, &desc, &dto.OccurredAt, &dto.Status, &dto.SubmitterID, &handlerID,
		&customJSON, &tagsJSON, &dto.CreatedAt, &dto.UpdatedAt); err != nil {
		return dto, err
	}
	dto.Description = desc
	if handlerID.Valid {
		v := handlerID.Int64
		dto.HandlerID = &v
	}
	_ = json.Unmarshal(customJSON, &dto.CustomFields)
	_ = json.Unmarshal(tagsJSON, &dto.Tags)
	return dto, nil
}
