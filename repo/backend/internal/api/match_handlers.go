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

func registerMatchRoutes(r *gin.RouterGroup, h *HandlerCtx) {
	g := r.Group("/positions/:id/matches")
	g.GET("", middleware.RequirePermission("matches.read"), h.listMatches)
	g.POST("/recompute", middleware.RequirePermission("matches.compute"), h.recomputeMatches)
}

type matchDTO struct {
	CandidateID int64          `json:"candidate_id"`
	Name        string         `json:"name"`
	Score       int            `json:"score"`
	Reasons     []string       `json:"reasons"`
	Features    match.Features `json:"features"`
	UpdatedAt   time.Time      `json:"updated_at"`
}

func (h *HandlerCtx) listMatches(c *gin.Context) {
	id, ok := parseID(c, "id")
	if !ok {
		return
	}
	res := middleware.CurrentScope(c)
	clause, args := res.Placeholders()
	var instID int64
	if err := h.DB.QueryRowContext(c.Request.Context(),
		`SELECT institution_id FROM positions WHERE id = ? AND institution_id `+clause,
		append([]any{id}, args...)...).Scan(&instID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			httpx.NotFound(c, "position not found or out of scope")
			return
		}
		httpx.Internal(c, err)
		return
	}
	limit, offset := pageParams(c)
	rows, err := h.DB.QueryContext(c.Request.Context(),
		`SELECT pm.candidate_id, c.name, pm.score, pm.reasons, pm.features, c.updated_at
           FROM position_matches pm
           JOIN candidates c ON c.id = pm.candidate_id
          WHERE pm.position_id = ?
       ORDER BY pm.score DESC, c.updated_at DESC, pm.candidate_id ASC
          LIMIT ? OFFSET ?`, id, limit, offset)
	if err != nil {
		httpx.Internal(c, err)
		return
	}
	defer rows.Close()
	out := []matchDTO{}
	for rows.Next() {
		var dto matchDTO
		var reasons, features []byte
		if err := rows.Scan(&dto.CandidateID, &dto.Name, &dto.Score, &reasons, &features, &dto.UpdatedAt); err != nil {
			httpx.Internal(c, err)
			return
		}
		_ = json.Unmarshal(reasons, &dto.Reasons)
		_ = json.Unmarshal(features, &dto.Features)
		out = append(out, dto)
	}
	httpx.OK(c, gin.H{"items": out, "limit": limit, "offset": offset})
}

// recomputeMatches re-scores every in-scope, non-canonical candidate against
// the position. Executed synchronously — scales to a few thousand candidates
// which is the intended intranet workload.
func (h *HandlerCtx) recomputeMatches(c *gin.Context) {
	id, ok := parseID(c, "id")
	if !ok {
		return
	}
	res := middleware.CurrentScope(c)
	clause, args := res.Placeholders()

	var (
		reqRaw, niceRaw, weightsRaw []byte
		minEdu, minExp              int
		status                      string
		instID                      int64
	)
	if err := h.DB.QueryRowContext(c.Request.Context(),
		`SELECT required_skills, IFNULL(nice_to_have, JSON_ARRAY()),
                IFNULL(weights, JSON_OBJECT()),
                IFNULL(min_education_level, 0), IFNULL(min_experience_years, 0),
                status, institution_id
           FROM positions WHERE id = ? AND institution_id `+clause,
		append([]any{id}, args...)...).Scan(
		&reqRaw, &niceRaw, &weightsRaw, &minEdu, &minExp, &status, &instID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			httpx.NotFound(c, "position not found or out of scope")
			return
		}
		httpx.Internal(c, err)
		return
	}
	if status != "open" {
		httpx.Conflict(c, "POSITION_NOT_OPEN", "matching is only available for open positions", nil)
		return
	}
	var required, nice []string
	_ = json.Unmarshal(reqRaw, &required)
	_ = json.Unmarshal(niceRaw, &nice)
	var weights match.Weights
	_ = json.Unmarshal(weightsRaw, &weights)

	candClause, candArgs := res.Placeholders()
	rows, err := h.DB.QueryContext(c.Request.Context(),
		`SELECT id, skills, IFNULL(education_level, 0), IFNULL(years_experience, 0), updated_at
           FROM candidates
          WHERE institution_id `+candClause+` AND canonical_id IS NULL`, candArgs...)
	if err != nil {
		httpx.Internal(c, err)
		return
	}
	defer rows.Close()

	tx, err := h.DB.BeginTx(c.Request.Context(), nil)
	if err != nil {
		httpx.Internal(c, err)
		return
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(c.Request.Context(),
		`DELETE FROM position_matches WHERE position_id = ?`, id); err != nil {
		httpx.Internal(c, err)
		return
	}

	count := 0
	now := time.Now().UTC()
	for rows.Next() {
		var candID int64
		var skillsRaw []byte
		var eduLevel, years int
		var updated time.Time
		if err := rows.Scan(&candID, &skillsRaw, &eduLevel, &years, &updated); err != nil {
			httpx.Internal(c, err)
			return
		}
		var skills []string
		_ = json.Unmarshal(skillsRaw, &skills)
		result := match.Score(match.Input{
			RequiredSkills:       required,
			NiceToHave:           nice,
			MinExperienceYears:   minExp,
			MinEducationLevel:    minEdu,
			CandidateSkills:      skills,
			CandidateExperience:  years,
			CandidateEducation:   eduLevel,
			CandidateUpdatedDays: int(now.Sub(updated).Hours() / 24),
		}, weights)
		features, _ := json.Marshal(result.Features)
		reasons, _ := json.Marshal(result.Reasons)
		if _, err := tx.ExecContext(c.Request.Context(),
			`INSERT INTO position_matches (position_id, candidate_id, score, features, reasons)
             VALUES (?, ?, ?, ?, ?)`,
			id, candID, result.Score, features, reasons); err != nil {
			httpx.Internal(c, err)
			return
		}
		count++
	}
	if err := tx.Commit(); err != nil {
		httpx.Internal(c, err)
		return
	}
	principal := middleware.CurrentPrincipal(c)
	_ = h.Audit.Record(c.Request.Context(), audit.Event{
		Action:        "match.recompute",
		Entity:        "position",
		EntityID:      itoa(id),
		ActorID:       principal.UserID,
		ActorUser:     principal.Username,
		InstitutionID: instID,
		RequestID:     c.GetString(httpx.RequestIDCtxKey),
		SourceIP:      c.ClientIP(),
		Metadata:      map[string]any{"candidate_count": count},
	}, nil)
	httpx.OK(c, gin.H{"matched_candidates": count})
}
