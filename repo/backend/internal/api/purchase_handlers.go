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

func registerPurchaseRoutes(r *gin.RouterGroup, h *HandlerCtx) {
	g := r.Group("/purchases")
	g.GET("", middleware.RequirePermission("purchases.read"), h.listPurchases)
	g.POST("", middleware.RequirePermission("purchases.write"), h.recordPurchase)

	r.GET("/medications", middleware.RequirePermission("purchases.read"), h.listMedications)
}

type purchaseDTO struct {
	ID                int64     `json:"id"`
	PartyID           int64     `json:"party_id"`
	MedicationID      int64     `json:"medication_id"`
	SKU               string    `json:"sku"`
	ControlledClass   string    `json:"controlled_class_code,omitempty"`
	Quantity          int       `json:"quantity"`
	PrescriptionID    *int64    `json:"prescription_attachment_id,omitempty"`
	PurchasedAt       time.Time `json:"purchased_at"`
	InstitutionID     int64     `json:"institution_id"`
	RecordedBy        int64     `json:"recorded_by"`
}

type purchaseRequest struct {
	PartyID                  int64  `json:"party_id"`
	SKU                      string `json:"sku"`
	Quantity                 int    `json:"quantity"`
	PrescriptionAttachmentID *int64 `json:"prescription_attachment_id"`
	InstitutionID            int64  `json:"institution_id"`
}

func (h *HandlerCtx) listPurchases(c *gin.Context) {
	res := middleware.CurrentScope(c)
	clause, args := res.Placeholders()
	q := `SELECT id, party_id, medication_id, sku, controlled_class_code, quantity,
                 prescription_attachment_id, purchased_at, institution_id, recorded_by
            FROM purchases
           WHERE institution_id ` + clause
	if party := c.Query("party_id"); party != "" {
		q += ` AND party_id = ?`
		args = append(args, party)
	}
	limit, offset := pageParams(c)
	q += ` ORDER BY purchased_at DESC, id DESC LIMIT ? OFFSET ?`
	args = append(args, limit, offset)
	rows, err := h.DB.QueryContext(c.Request.Context(), q, args...)
	if err != nil {
		httpx.Internal(c, err)
		return
	}
	defer rows.Close()
	out := []purchaseDTO{}
	for rows.Next() {
		var dto purchaseDTO
		var controlled sql.NullString
		var rxID sql.NullInt64
		if err := rows.Scan(&dto.ID, &dto.PartyID, &dto.MedicationID, &dto.SKU,
			&controlled, &dto.Quantity, &rxID, &dto.PurchasedAt, &dto.InstitutionID, &dto.RecordedBy); err != nil {
			httpx.Internal(c, err)
			return
		}
		if controlled.Valid {
			dto.ControlledClass = controlled.String
		}
		if rxID.Valid {
			v := rxID.Int64
			dto.PrescriptionID = &v
		}
		out = append(out, dto)
	}
	httpx.OK(c, gin.H{"items": out, "limit": limit, "offset": offset})
}

// recordPurchase implements the sequence diagram: resolve medication,
// validate prescription attachment if required, enforce the per-class
// 7-day window (Q10), then insert.
func (h *HandlerCtx) recordPurchase(c *gin.Context) {
	var req purchaseRequest
	if err := c.ShouldBindJSON(&req); err != nil || req.PartyID == 0 || req.SKU == "" || req.Quantity <= 0 || req.InstitutionID == 0 {
		httpx.Unprocessable(c, "MISSING_REQUIRED_FIELD",
			"party_id, sku, quantity, institution_id are required", nil)
		return
	}
	if !middleware.AssertScope(c, req.InstitutionID) {
		return
	}
	var (
		medID        int64
		controlled   sql.NullString
		requiresRx   bool
		minDays      int
	)
	if err := h.DB.QueryRowContext(c.Request.Context(),
		`SELECT id, controlled_class_code, requires_prescription, min_days_between_purchases
           FROM medications WHERE sku = ?`, req.SKU).
		Scan(&medID, &controlled, &requiresRx, &minDays); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			httpx.NotFound(c, "medication not found")
			return
		}
		httpx.Internal(c, err)
		return
	}
	if requiresRx {
		if req.PrescriptionAttachmentID == nil || *req.PrescriptionAttachmentID == 0 {
			httpx.Unprocessable(c, "PRESCRIPTION_REQUIRED", "prescription attachment is required", nil)
			return
		}
		var exists int
		if err := h.DB.QueryRowContext(c.Request.Context(),
			`SELECT 1 FROM attachments WHERE id = ?`, *req.PrescriptionAttachmentID).Scan(&exists); err != nil {
			httpx.Unprocessable(c, "PRESCRIPTION_INVALID", "prescription attachment not found", nil)
			return
		}
	}
	if minDays > 0 && controlled.Valid {
		window := time.Duration(minDays) * 24 * time.Hour
		var last sql.NullTime
		if err := h.DB.QueryRowContext(c.Request.Context(),
			`SELECT MAX(purchased_at) FROM purchases
              WHERE party_id = ? AND controlled_class_code = ?`,
			req.PartyID, controlled.String).Scan(&last); err != nil && !errors.Is(err, sql.ErrNoRows) {
			httpx.Internal(c, err)
			return
		}
		if last.Valid && time.Since(last.Time) < window {
			nextAllowed := last.Time.Add(window)
			httpx.Conflict(c, "PURCHASE_RESTRICTED",
				"another purchase in this controlled class is not yet allowed",
				map[string]any{"next_eligible_at": nextAllowed.UTC()})
			return
		}
	}
	principal := middleware.CurrentPrincipal(c)
	res, err := h.DB.ExecContext(c.Request.Context(),
		`INSERT INTO purchases (party_id, medication_id, sku, controlled_class_code, quantity,
                                prescription_attachment_id, institution_id, recorded_by)
         VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		req.PartyID, medID, req.SKU, controlled, req.Quantity,
		req.PrescriptionAttachmentID, req.InstitutionID, principal.UserID)
	if err != nil {
		httpx.Internal(c, err)
		return
	}
	id, _ := res.LastInsertId()
	_ = h.Audit.Record(c.Request.Context(), audit.Event{
		Action:        "purchase.record",
		Entity:        "purchase",
		EntityID:      itoa(id),
		ActorID:       principal.UserID,
		ActorUser:     principal.Username,
		InstitutionID: req.InstitutionID,
		RequestID:     c.GetString(httpx.RequestIDCtxKey),
		SourceIP:      c.ClientIP(),
	}, []audit.FieldDiff{
		{Field: "sku", After: req.SKU},
		{Field: "party_id", After: req.PartyID},
		{Field: "quantity", After: req.Quantity},
	})
	httpx.Created(c, gin.H{"id": id})
}

func (h *HandlerCtx) listMedications(c *gin.Context) {
	rows, err := h.DB.QueryContext(c.Request.Context(),
		`SELECT id, sku, name, IFNULL(controlled_class_code, ''), requires_prescription, min_days_between_purchases
           FROM medications ORDER BY sku`)
	if err != nil {
		httpx.Internal(c, err)
		return
	}
	defer rows.Close()
	type med struct {
		ID                         int64  `json:"id"`
		SKU                        string `json:"sku"`
		Name                       string `json:"name"`
		ControlledClassCode        string `json:"controlled_class_code,omitempty"`
		RequiresPrescription       bool   `json:"requires_prescription"`
		MinDaysBetweenPurchases    int    `json:"min_days_between_purchases"`
	}
	out := []med{}
	for rows.Next() {
		var m med
		if err := rows.Scan(&m.ID, &m.SKU, &m.Name, &m.ControlledClassCode, &m.RequiresPrescription, &m.MinDaysBetweenPurchases); err != nil {
			httpx.Internal(c, err)
			return
		}
		out = append(out, m)
	}
	httpx.OK(c, gin.H{"items": out})
}
