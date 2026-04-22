package api

import (
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/pharmaops/backend/internal/audit"
	"github.com/pharmaops/backend/internal/httpx"
	"github.com/pharmaops/backend/internal/match"
	"github.com/pharmaops/backend/internal/middleware"
)

func registerPositionRoutes(r *gin.RouterGroup, h *HandlerCtx) {
	g := r.Group("/positions")
	g.GET("", middleware.RequirePermission("positions.read"), h.listPositions)
	g.POST("", middleware.RequirePermission("positions.write"), h.createPosition)
	g.GET("/:id", middleware.RequirePermission("positions.read"), h.getPosition)
	g.PATCH("/:id", middleware.RequirePermission("positions.write"), h.updatePosition)
	g.POST("/:id/transition", middleware.RequirePermission("positions.write"), h.transitionPosition)
	g.GET("/:id/similar", middleware.RequirePermission("positions.read"), h.similarPositions)
}

type positionDTO struct {
	ID                 int64          `json:"id"`
	Code               string         `json:"code"`
	Title              string         `json:"title"`
	Description        string         `json:"description,omitempty"`
	RequiredSkills     []string       `json:"required_skills"`
	NiceToHave         []string       `json:"nice_to_have,omitempty"`
	MinEducationLevel  int            `json:"min_education_level"`
	MinExperienceYears int            `json:"min_experience_years"`
	Weights            match.Weights  `json:"weights"`
	Status             string         `json:"status"`
	InstitutionID      int64          `json:"institution_id"`
	UpdatedAt          time.Time      `json:"updated_at"`
}

type positionWriteRequest struct {
	Code               string        `json:"code"`
	Title              string        `json:"title"`
	Description        string        `json:"description"`
	RequiredSkills     []string      `json:"required_skills"`
	NiceToHave         []string      `json:"nice_to_have"`
	MinEducationLevel  int           `json:"min_education_level"`
	MinExperienceYears int           `json:"min_experience_years"`
	Weights            match.Weights `json:"weights"`
	InstitutionID      int64         `json:"institution_id"`
}

func (h *HandlerCtx) listPositions(c *gin.Context) {
	res := middleware.CurrentScope(c)
	clause, args := res.Placeholders()
	status := c.Query("status")
	q := `SELECT id, code, title, IFNULL(description, ''),
                 required_skills, IFNULL(nice_to_have, JSON_ARRAY()),
                 IFNULL(min_education_level, 0), IFNULL(min_experience_years, 0),
                 IFNULL(weights, JSON_OBJECT()), status, institution_id, updated_at
            FROM positions
           WHERE institution_id ` + clause
	if status != "" {
		q += ` AND status = ?`
		args = append(args, status)
	}
	limit, offset := pageParams(c)
	q += ` ORDER BY updated_at DESC, id ASC LIMIT ? OFFSET ?`
	args = append(args, limit, offset)
	rows, err := h.DB.QueryContext(c.Request.Context(), q, args...)
	if err != nil {
		httpx.Internal(c, err)
		return
	}
	defer rows.Close()
	out := []positionDTO{}
	for rows.Next() {
		dto, err := scanPosition(rows)
		if err != nil {
			httpx.Internal(c, err)
			return
		}
		out = append(out, dto)
	}
	httpx.OK(c, gin.H{"items": out, "limit": limit, "offset": offset})
}

func (h *HandlerCtx) createPosition(c *gin.Context) {
	var req positionWriteRequest
	if err := c.ShouldBindJSON(&req); err != nil || req.Code == "" || req.Title == "" || req.InstitutionID == 0 {
		httpx.Unprocessable(c, "MISSING_REQUIRED_FIELD", "code, title, institution_id are required", nil)
		return
	}
	if !middleware.AssertScope(c, req.InstitutionID) {
		return
	}
	skills, _ := json.Marshal(normalizeSkills(req.RequiredSkills))
	nice, _ := json.Marshal(normalizeSkills(req.NiceToHave))
	weights, _ := json.Marshal(req.Weights)
	res, err := h.DB.ExecContext(c.Request.Context(),
		`INSERT INTO positions (code, title, description, required_skills, nice_to_have,
                               min_education_level, min_experience_years, weights, institution_id)
         VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		req.Code, req.Title, nullIfEmpty(req.Description),
		skills, nice, req.MinEducationLevel, req.MinExperienceYears, weights, req.InstitutionID)
	if err != nil {
		httpx.Conflict(c, "POSITION_EXISTS", "position code already exists", nil)
		return
	}
	id, _ := res.LastInsertId()
	principal := middleware.CurrentPrincipal(c)
	_ = h.Audit.Record(c.Request.Context(), audit.Event{
		Action:        "position.create",
		Entity:        "position",
		EntityID:      itoa(id),
		ActorID:       principal.UserID,
		ActorUser:     principal.Username,
		InstitutionID: req.InstitutionID,
		RequestID:     c.GetString(httpx.RequestIDCtxKey),
		SourceIP:      c.ClientIP(),
	}, []audit.FieldDiff{
		{Field: "code", After: req.Code},
		{Field: "title", After: req.Title},
		{Field: "required_skills", After: req.RequiredSkills},
	})
	httpx.Created(c, gin.H{"id": id})
}

func (h *HandlerCtx) getPosition(c *gin.Context) {
	id, ok := parseID(c, "id")
	if !ok {
		return
	}
	res := middleware.CurrentScope(c)
	clause, args := res.Placeholders()
	row := h.DB.QueryRowContext(c.Request.Context(),
		`SELECT id, code, title, IFNULL(description, ''),
                required_skills, IFNULL(nice_to_have, JSON_ARRAY()),
                IFNULL(min_education_level, 0), IFNULL(min_experience_years, 0),
                IFNULL(weights, JSON_OBJECT()), status, institution_id, updated_at
           FROM positions
          WHERE id = ? AND institution_id `+clause, append([]any{id}, args...)...)
	dto, err := scanPosition(row)
	if errors.Is(err, sql.ErrNoRows) {
		httpx.NotFound(c, "position not found or out of scope")
		return
	}
	if err != nil {
		httpx.Internal(c, err)
		return
	}
	httpx.OK(c, dto)
}

func (h *HandlerCtx) updatePosition(c *gin.Context) {
	id, ok := parseID(c, "id")
	if !ok {
		return
	}
	var req positionWriteRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		httpx.BadRequest(c, "INVALID_REQUEST", "invalid payload", nil)
		return
	}
	res := middleware.CurrentScope(c)
	clause, args := res.Placeholders()
	var currentInst int64
	if err := h.DB.QueryRowContext(c.Request.Context(),
		`SELECT institution_id FROM positions WHERE id = ? AND institution_id `+clause,
		append([]any{id}, args...)...).Scan(&currentInst); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			httpx.NotFound(c, "position not found or out of scope")
			return
		}
		httpx.Internal(c, err)
		return
	}
	skills, _ := json.Marshal(normalizeSkills(req.RequiredSkills))
	nice, _ := json.Marshal(normalizeSkills(req.NiceToHave))
	weights, _ := json.Marshal(req.Weights)
	if _, err := h.DB.ExecContext(c.Request.Context(),
		`UPDATE positions SET title = ?, description = ?, required_skills = ?, nice_to_have = ?,
              min_education_level = ?, min_experience_years = ?, weights = ?
         WHERE id = ?`,
		req.Title, nullIfEmpty(req.Description), skills, nice,
		req.MinEducationLevel, req.MinExperienceYears, weights, id); err != nil {
		httpx.Internal(c, err)
		return
	}
	principal := middleware.CurrentPrincipal(c)
	_ = h.Audit.Record(c.Request.Context(), audit.Event{
		Action:        "position.update",
		Entity:        "position",
		EntityID:      itoa(id),
		ActorID:       principal.UserID,
		ActorUser:     principal.Username,
		InstitutionID: currentInst,
		RequestID:     c.GetString(httpx.RequestIDCtxKey),
		SourceIP:      c.ClientIP(),
	}, []audit.FieldDiff{
		{Field: "title", After: req.Title},
		{Field: "required_skills", After: req.RequiredSkills},
	})
	httpx.OK(c, gin.H{"status": "updated"})
}

var positionTransitions = map[string]map[string]bool{
	"draft":    {"open": true, "archived": true},
	"open":     {"closed": true, "archived": true},
	"closed":   {"open": true, "archived": true},
	"archived": {},
}

type transitionRequest struct {
	To   string `json:"to"`
	Note string `json:"note,omitempty"`
}

func (h *HandlerCtx) transitionPosition(c *gin.Context) {
	id, ok := parseID(c, "id")
	if !ok {
		return
	}
	var req transitionRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		httpx.BadRequest(c, "INVALID_REQUEST", "invalid payload", nil)
		return
	}
	res := middleware.CurrentScope(c)
	clause, args := res.Placeholders()
	var (
		from       string
		instID     int64
	)
	if err := h.DB.QueryRowContext(c.Request.Context(),
		`SELECT status, institution_id FROM positions WHERE id = ? AND institution_id `+clause,
		append([]any{id}, args...)...).Scan(&from, &instID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			httpx.NotFound(c, "position not found or out of scope")
			return
		}
		httpx.Internal(c, err)
		return
	}
	allowed, ok := positionTransitions[from]
	if !ok || !allowed[req.To] {
		httpx.Conflict(c, "ILLEGAL_TRANSITION", "transition "+from+" → "+req.To+" is not allowed", nil)
		return
	}
	if _, err := h.DB.ExecContext(c.Request.Context(),
		`UPDATE positions SET status = ? WHERE id = ?`, req.To, id); err != nil {
		httpx.Internal(c, err)
		return
	}
	principal := middleware.CurrentPrincipal(c)
	_ = h.Audit.Record(c.Request.Context(), audit.Event{
		Action:        "position.transition",
		Entity:        "position",
		EntityID:      itoa(id),
		ActorID:       principal.UserID,
		ActorUser:     principal.Username,
		InstitutionID: instID,
		RequestID:     c.GetString(httpx.RequestIDCtxKey),
		SourceIP:      c.ClientIP(),
		Metadata:      map[string]any{"note": req.Note},
	}, []audit.FieldDiff{{Field: "status", Before: from, After: req.To}})
	httpx.OK(c, gin.H{"status": req.To})
}

func (h *HandlerCtx) similarPositions(c *gin.Context) {
	id, ok := parseID(c, "id")
	if !ok {
		return
	}
	res := middleware.CurrentScope(c)
	clause, args := res.Placeholders()
	var skills []byte
	if err := h.DB.QueryRowContext(c.Request.Context(),
		`SELECT required_skills FROM positions WHERE id = ? AND institution_id `+clause,
		append([]any{id}, args...)...).Scan(&skills); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			httpx.NotFound(c, "position not found or out of scope")
			return
		}
		httpx.Internal(c, err)
		return
	}
	var anchor []string
	_ = json.Unmarshal(skills, &anchor)
	items, err := findSimilarPositions(c.Request.Context(), h, anchor, id, res)
	if err != nil {
		httpx.Internal(c, err)
		return
	}
	httpx.OK(c, gin.H{"items": items})
}

func scanPosition(row interface{ Scan(...any) error }) (positionDTO, error) {
	var (
		dto       positionDTO
		desc      string
		skills    []byte
		nice      []byte
		weightsJS []byte
	)
	if err := row.Scan(&dto.ID, &dto.Code, &dto.Title, &desc,
		&skills, &nice, &dto.MinEducationLevel, &dto.MinExperienceYears,
		&weightsJS, &dto.Status, &dto.InstitutionID, &dto.UpdatedAt); err != nil {
		return dto, err
	}
	dto.Description = desc
	_ = json.Unmarshal(skills, &dto.RequiredSkills)
	_ = json.Unmarshal(nice, &dto.NiceToHave)
	_ = json.Unmarshal(weightsJS, &dto.Weights)
	if (dto.Weights == match.Weights{}) {
		dto.Weights = match.DefaultWeights()
	}
	return dto, nil
}
