package api

import (
	"database/sql"
	"encoding/csv"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/pharmaops/backend/internal/httpx"
	"github.com/pharmaops/backend/internal/middleware"
)

func registerAuditRoutes(r *gin.RouterGroup, h *HandlerCtx) {
	g := r.Group("/audit")
	g.GET("/events", middleware.RequirePermission("audit.read"), h.listAuditEvents)
	g.GET("/export", middleware.RequirePermission("audit.export"), h.exportAuditEvents)
}

func (h *HandlerCtx) listAuditEvents(c *gin.Context) {
	q, args := buildAuditQuery(c, false)
	limit, offset := pageParams(c)
	q += ` ORDER BY at DESC, id DESC LIMIT ? OFFSET ?`
	args = append(args, limit, offset)

	rows, err := h.DB.QueryContext(c.Request.Context(), q, args...)
	if err != nil {
		httpx.Internal(c, err)
		return
	}
	defer rows.Close()
	type row struct {
		ID            int64     `json:"id"`
		At            time.Time `json:"at"`
		ActorID       int64     `json:"actor_id,omitempty"`
		ActorUser     string    `json:"actor_user,omitempty"`
		Action        string    `json:"action"`
		Entity        string    `json:"entity"`
		EntityID      string    `json:"entity_id,omitempty"`
		Field         string    `json:"field,omitempty"`
		Before        string    `json:"before,omitempty"`
		After         string    `json:"after,omitempty"`
		InstitutionID int64     `json:"institution_id,omitempty"`
		RequestID     string    `json:"request_id,omitempty"`
		SourceIP      string    `json:"source_ip,omitempty"`
	}
	out := []row{}
	for rows.Next() {
		var r row
		var actorID, instID sql.NullInt64
		var actorUser, entityID, field, before, after, reqID, ip sql.NullString
		if err := rows.Scan(&r.ID, &r.At, &actorID, &actorUser, &r.Action, &r.Entity,
			&entityID, &field, &before, &after, &instID, &reqID, &ip); err != nil {
			httpx.Internal(c, err)
			return
		}
		if actorID.Valid { r.ActorID = actorID.Int64 }
		if actorUser.Valid { r.ActorUser = actorUser.String }
		if entityID.Valid { r.EntityID = entityID.String }
		if field.Valid { r.Field = field.String }
		if before.Valid { r.Before = before.String }
		if after.Valid { r.After = after.String }
		if instID.Valid { r.InstitutionID = instID.Int64 }
		if reqID.Valid { r.RequestID = reqID.String }
		if ip.Valid { r.SourceIP = ip.String }
		out = append(out, r)
	}
	httpx.OK(c, gin.H{"items": out, "limit": limit, "offset": offset})
}

func (h *HandlerCtx) exportAuditEvents(c *gin.Context) {
	q, args := buildAuditQuery(c, true)
	q += ` ORDER BY at DESC, id DESC`
	rows, err := h.DB.QueryContext(c.Request.Context(), q, args...)
	if err != nil {
		httpx.Internal(c, err)
		return
	}
	defer rows.Close()
	filename := fmt.Sprintf("audit-%s.csv", time.Now().UTC().Format("20060102-150405"))
	c.Header("Content-Type", "text/csv")
	c.Header("Content-Disposition", `attachment; filename="`+filename+`"`)
	w := csv.NewWriter(c.Writer)
	defer w.Flush()
	_ = w.Write([]string{"id", "at", "actor_id", "actor_user", "action", "entity",
		"entity_id", "field", "before", "after", "institution_id", "request_id", "source_ip"})
	for rows.Next() {
		var id int64
		var at time.Time
		var actorID, instID sql.NullInt64
		var actorUser, entityID, field, before, after, reqID, ip sql.NullString
		var action, entity string
		if err := rows.Scan(&id, &at, &actorID, &actorUser, &action, &entity,
			&entityID, &field, &before, &after, &instID, &reqID, &ip); err != nil {
			return
		}
		_ = w.Write([]string{
			strconv.FormatInt(id, 10),
			at.Format(time.RFC3339),
			nullIntStr(actorID),
			actorUser.String,
			action, entity,
			entityID.String,
			field.String,
			before.String,
			after.String,
			nullIntStr(instID),
			reqID.String,
			ip.String,
		})
	}
	c.Writer.WriteHeaderNow()
	c.Status(http.StatusOK)
}

// buildAuditQuery constructs the SELECT with scope-aware filtering (Q22).
// The base SELECT matches the columns the reader expects.
func buildAuditQuery(c *gin.Context, _ bool) (string, []any) {
	res := middleware.CurrentScope(c)
	clause, args := res.Placeholders()

	// NULL institution rows (e.g. login events) are visible to all readers
	// but the scoped clause still applies to institution-tagged entries.
	scopeWhere := `(institution_id ` + clause + ` OR institution_id IS NULL)`

	q := `SELECT id, at, actor_id, actor_user, action, entity, entity_id, field,
                 before_val, after_val, institution_id, request_id, source_ip
            FROM audit_events
           WHERE ` + scopeWhere

	if v := strings.TrimSpace(c.Query("entity")); v != "" {
		q += ` AND entity = ?`
		args = append(args, v)
	}
	if v := strings.TrimSpace(c.Query("entity_id")); v != "" {
		q += ` AND entity_id = ?`
		args = append(args, v)
	}
	if v := strings.TrimSpace(c.Query("actor_id")); v != "" {
		q += ` AND actor_id = ?`
		args = append(args, v)
	}
	if v := strings.TrimSpace(c.Query("action")); v != "" {
		q += ` AND action = ?`
		args = append(args, v)
	}
	if v := strings.TrimSpace(c.Query("from")); v != "" {
		if ts, err := time.Parse(time.RFC3339, v); err == nil {
			q += ` AND at >= ?`
			args = append(args, ts)
		}
	}
	if v := strings.TrimSpace(c.Query("to")); v != "" {
		if ts, err := time.Parse(time.RFC3339, v); err == nil {
			q += ` AND at < ?`
			args = append(args, ts)
		}
	}
	return q, args
}

func nullIntStr(n sql.NullInt64) string {
	if !n.Valid {
		return ""
	}
	return strconv.FormatInt(n.Int64, 10)
}
