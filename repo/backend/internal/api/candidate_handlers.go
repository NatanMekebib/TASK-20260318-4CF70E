package api

import (
	"bufio"
	"context"
	"database/sql"
	"encoding/csv"
	"encoding/json"
	"errors"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/pharmaops/backend/internal/audit"
	"github.com/pharmaops/backend/internal/crypto"
	"github.com/pharmaops/backend/internal/httpx"
	"github.com/pharmaops/backend/internal/middleware"
)

func registerCandidateRoutes(r *gin.RouterGroup, h *HandlerCtx) {
	g := r.Group("/candidates")
	g.GET("", middleware.RequirePermission("candidates.read"), h.listCandidates)
	g.POST("", middleware.RequirePermission("candidates.write"), h.createCandidate)
	g.GET("/:id", middleware.RequirePermission("candidates.read"), h.getCandidate)
	g.PATCH("/:id", middleware.RequirePermission("candidates.write"), h.updateCandidate)
	g.POST("/import", middleware.RequirePermission("candidates.import"), h.importCandidates)
	g.GET("/:id/similar", middleware.RequirePermission("candidates.read"), h.similarCandidates)
}

type candidateDTO struct {
	ID              int64    `json:"id"`
	Name            string   `json:"name"`
	Email           string   `json:"email,omitempty"`
	Phone           string   `json:"phone,omitempty"`
	IDNumber        string   `json:"id_number,omitempty"`
	Education       string   `json:"education,omitempty"`
	EducationLevel  int      `json:"education_level"`
	YearsExperience int      `json:"years_experience"`
	CurrentTitle    string   `json:"current_title,omitempty"`
	Summary         string   `json:"summary,omitempty"`
	Skills          []string `json:"skills"`
	Tags            []string `json:"tags,omitempty"`
	CustomFields    map[string]any `json:"custom_fields,omitempty"`
	InstitutionID   int64    `json:"institution_id"`
	CanonicalID     *int64   `json:"canonical_id,omitempty"`
	UpdatedAt       time.Time `json:"updated_at"`
}

func (h *HandlerCtx) listCandidates(c *gin.Context) {
	res := middleware.CurrentScope(c)
	clause, args := res.Placeholders()
	limit, offset := pageParams(c)

	q := `SELECT id, name, email, phone_enc, id_number_enc, key_id,
                 education, IFNULL(education_level, 0), IFNULL(years_experience, 0),
                 current_title, IFNULL(summary, ''),
                 skills, IFNULL(tags, JSON_ARRAY()), IFNULL(custom_fields, JSON_OBJECT()),
                 institution_id, canonical_id, updated_at
            FROM candidates
           WHERE institution_id ` + clause + ` AND canonical_id IS NULL`

	search := strings.TrimSpace(c.Query("q"))
	if search != "" {
		q += ` AND (name LIKE ? OR current_title LIKE ? OR JSON_SEARCH(skills, 'one', ?) IS NOT NULL)`
		like := "%" + search + "%"
		args = append(args, like, like, search)
	}
	q += ` ORDER BY updated_at DESC, id ASC LIMIT ? OFFSET ?`
	args = append(args, limit, offset)

	rows, err := h.DB.QueryContext(c.Request.Context(), q, args...)
	if err != nil {
		httpx.Internal(c, err)
		return
	}
	defer rows.Close()

	unmask := res.HasPermission("candidates.unmask")
	out := []candidateDTO{}
	for rows.Next() {
		dto, err := scanCandidate(rows, h.Keystore, unmask)
		if err != nil {
			httpx.Internal(c, err)
			return
		}
		out = append(out, dto)
	}
	httpx.OK(c, gin.H{"items": out, "limit": limit, "offset": offset})
}

func (h *HandlerCtx) getCandidate(c *gin.Context) {
	id, ok := parseID(c, "id")
	if !ok {
		return
	}
	res := middleware.CurrentScope(c)
	clause, args := res.Placeholders()
	row := h.DB.QueryRowContext(c.Request.Context(),
		`SELECT id, name, email, phone_enc, id_number_enc, key_id,
                education, IFNULL(education_level, 0), IFNULL(years_experience, 0),
                current_title, IFNULL(summary, ''),
                skills, IFNULL(tags, JSON_ARRAY()), IFNULL(custom_fields, JSON_OBJECT()),
                institution_id, canonical_id, updated_at
           FROM candidates
          WHERE id = ? AND institution_id `+clause, append([]any{id}, args...)...)
	dto, err := scanCandidate(row, h.Keystore, res.HasPermission("candidates.unmask"))
	if errors.Is(err, sql.ErrNoRows) {
		httpx.NotFound(c, "candidate not found or out of scope")
		return
	}
	if err != nil {
		httpx.Internal(c, err)
		return
	}
	httpx.OK(c, dto)
}

type candidateWriteRequest struct {
	Name            string         `json:"name"`
	Email           string         `json:"email"`
	Phone           string         `json:"phone"`
	IDNumber        string         `json:"id_number"`
	Education       string         `json:"education"`
	EducationLevel  int            `json:"education_level"`
	YearsExperience int            `json:"years_experience"`
	CurrentTitle    string         `json:"current_title"`
	Summary         string         `json:"summary"`
	Skills          []string       `json:"skills"`
	Tags            []string       `json:"tags"`
	CustomFields    map[string]any `json:"custom_fields"`
	InstitutionID   int64          `json:"institution_id"`
}

func (h *HandlerCtx) createCandidate(c *gin.Context) {
	var req candidateWriteRequest
	if err := c.ShouldBindJSON(&req); err != nil || req.Name == "" || req.InstitutionID == 0 {
		httpx.Unprocessable(c, "MISSING_REQUIRED_FIELD", "name and institution_id are required", nil)
		return
	}
	if !middleware.AssertScope(c, req.InstitutionID) {
		return
	}
	principal := middleware.CurrentPrincipal(c)

	tx, err := h.DB.BeginTx(c.Request.Context(), nil)
	if err != nil {
		httpx.Internal(c, err)
		return
	}
	defer tx.Rollback()

	id, merged, err := upsertCandidate(c.Request.Context(), tx, h.Keystore, req, principal.UserID)
	if err != nil {
		httpx.Internal(c, err)
		return
	}
	if err := tx.Commit(); err != nil {
		httpx.Internal(c, err)
		return
	}

	_ = h.Audit.Record(c.Request.Context(), audit.Event{
		Action:        "candidate.create",
		Entity:        "candidate",
		EntityID:      itoa(id),
		ActorID:       principal.UserID,
		ActorUser:     principal.Username,
		InstitutionID: req.InstitutionID,
		RequestID:     c.GetString(httpx.RequestIDCtxKey),
		SourceIP:      c.ClientIP(),
	}, []audit.FieldDiff{
		{Field: "name", After: req.Name},
		{Field: "skills", After: req.Skills},
	})

	httpx.Created(c, gin.H{"id": id, "merged": merged})
}

func (h *HandlerCtx) updateCandidate(c *gin.Context) {
	id, ok := parseID(c, "id")
	if !ok {
		return
	}
	var req candidateWriteRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		httpx.BadRequest(c, "INVALID_REQUEST", "invalid payload", nil)
		return
	}
	res := middleware.CurrentScope(c)
	clause, args := res.Placeholders()

	var (
		currentName, currentTitle sql.NullString
		currentSkills             []byte
		currentInst               int64
	)
	err := h.DB.QueryRowContext(c.Request.Context(),
		`SELECT name, current_title, skills, institution_id
           FROM candidates
          WHERE id = ? AND institution_id `+clause, append([]any{id}, args...)...).
		Scan(&currentName, &currentTitle, &currentSkills, &currentInst)
	if errors.Is(err, sql.ErrNoRows) {
		httpx.NotFound(c, "candidate not found or out of scope")
		return
	}
	if err != nil {
		httpx.Internal(c, err)
		return
	}
	if req.InstitutionID != 0 && req.InstitutionID != currentInst && !middleware.AssertScope(c, req.InstitutionID) {
		return
	}

	phoneEnc, phoneHash, keyID, err := encryptOptional(h.Keystore, req.Phone)
	if err != nil {
		httpx.Internal(c, err)
		return
	}
	idEnc, idHash, _, err := encryptOptional(h.Keystore, req.IDNumber)
	if err != nil {
		httpx.Internal(c, err)
		return
	}

	skillsJSON, _ := json.Marshal(normalizeSkills(req.Skills))
	tagsJSON, _ := json.Marshal(req.Tags)
	customJSON, _ := json.Marshal(req.CustomFields)

	_, err = h.DB.ExecContext(c.Request.Context(),
		`UPDATE candidates SET name = ?, email = ?, phone_enc = ?, phone_hash = ?,
              id_number_enc = ?, id_number_hash = ?, key_id = COALESCE(?, key_id),
              education = ?, education_level = ?, years_experience = ?, current_title = ?, summary = ?,
              skills = ?, tags = ?, custom_fields = ?
         WHERE id = ?`,
		req.Name, nullIfEmpty(req.Email), phoneEnc, nullIfEmpty(phoneHash),
		idEnc, nullIfEmpty(idHash), nullIfEmpty(keyID),
		nullIfEmpty(req.Education), req.EducationLevel, req.YearsExperience,
		nullIfEmpty(req.CurrentTitle), req.Summary,
		skillsJSON, tagsJSON, customJSON, id,
	)
	if err != nil {
		httpx.Internal(c, err)
		return
	}
	principal := middleware.CurrentPrincipal(c)
	_ = h.Audit.Record(c.Request.Context(), audit.Event{
		Action:        "candidate.update",
		Entity:        "candidate",
		EntityID:      itoa(id),
		ActorID:       principal.UserID,
		ActorUser:     principal.Username,
		InstitutionID: currentInst,
		RequestID:     c.GetString(httpx.RequestIDCtxKey),
		SourceIP:      c.ClientIP(),
	}, []audit.FieldDiff{
		{Field: "name", Before: currentName.String, After: req.Name},
		{Field: "current_title", Before: currentTitle.String, After: req.CurrentTitle},
		{Field: "skills", Before: json.RawMessage(currentSkills), After: req.Skills},
	})
	httpx.OK(c, gin.H{"status": "updated"})
}

type importResult struct {
	Row      int    `json:"row"`
	Status   string `json:"status"` // created, merged, failed
	Message  string `json:"message,omitempty"`
	ID       int64  `json:"id,omitempty"`
	Merged   bool   `json:"merged,omitempty"`
}

func (h *HandlerCtx) importCandidates(c *gin.Context) {
	file, _, err := c.Request.FormFile("file")
	if err != nil {
		httpx.BadRequest(c, "MISSING_FILE", "file field is required", nil)
		return
	}
	defer file.Close()
	instID, _ := strconv.ParseInt(c.PostForm("institution_id"), 10, 64)
	if instID == 0 || !middleware.AssertScope(c, instID) {
		return
	}
	principal := middleware.CurrentPrincipal(c)

	reader := csv.NewReader(bufio.NewReader(file))
	reader.TrimLeadingSpace = true
	headers, err := reader.Read()
	if err != nil {
		httpx.BadRequest(c, "INVALID_CSV", "could not read header", nil)
		return
	}
	colIdx := map[string]int{}
	for i, h := range headers {
		colIdx[strings.ToLower(strings.TrimSpace(h))] = i
	}
	required := []string{"name"}
	for _, r := range required {
		if _, ok := colIdx[r]; !ok {
			httpx.BadRequest(c, "INVALID_CSV", "missing required column: "+r, nil)
			return
		}
	}

	var results []importResult
	rowNum := 1 // header is row 1
	for {
		row, err := reader.Read()
		if err == io.EOF {
			break
		}
		rowNum++
		if err != nil {
			results = append(results, importResult{Row: rowNum, Status: "failed", Message: err.Error()})
			continue
		}
		req := rowToCandidate(row, colIdx, instID)
		if req.Name == "" {
			results = append(results, importResult{Row: rowNum, Status: "failed", Message: "name is required"})
			continue
		}
		tx, err := h.DB.BeginTx(c.Request.Context(), nil)
		if err != nil {
			results = append(results, importResult{Row: rowNum, Status: "failed", Message: err.Error()})
			continue
		}
		id, merged, err := upsertCandidate(c.Request.Context(), tx, h.Keystore, req, principal.UserID)
		if err != nil {
			tx.Rollback()
			results = append(results, importResult{Row: rowNum, Status: "failed", Message: err.Error()})
			continue
		}
		if err := tx.Commit(); err != nil {
			results = append(results, importResult{Row: rowNum, Status: "failed", Message: err.Error()})
			continue
		}
		status := "created"
		if merged {
			status = "merged"
		}
		results = append(results, importResult{Row: rowNum, Status: status, ID: id, Merged: merged})
	}

	created, mergedCount, failed := 0, 0, 0
	for _, r := range results {
		switch r.Status {
		case "created":
			created++
		case "merged":
			mergedCount++
		case "failed":
			failed++
		}
	}

	_ = h.Audit.Record(c.Request.Context(), audit.Event{
		Action:        "candidate.import",
		Entity:        "candidate",
		ActorID:       principal.UserID,
		ActorUser:     principal.Username,
		InstitutionID: instID,
		RequestID:     c.GetString(httpx.RequestIDCtxKey),
		SourceIP:      c.ClientIP(),
		Metadata: map[string]any{
			"created": created,
			"merged":  mergedCount,
			"failed":  failed,
		},
	}, nil)

	httpx.OK(c, gin.H{
		"results": results,
		"summary": gin.H{"created": created, "merged": mergedCount, "failed": failed},
	})
}

func rowToCandidate(row []string, idx map[string]int, instID int64) candidateWriteRequest {
	pick := func(col string) string {
		if i, ok := idx[col]; ok && i < len(row) {
			return strings.TrimSpace(row[i])
		}
		return ""
	}
	yrs, _ := strconv.Atoi(pick("years_experience"))
	lvl, _ := strconv.Atoi(pick("education_level"))
	skills := strings.Split(pick("skills"), ";")
	tags := strings.Split(pick("tags"), ";")
	return candidateWriteRequest{
		Name:            pick("name"),
		Email:           pick("email"),
		Phone:           pick("phone"),
		IDNumber:        pick("id_number"),
		Education:       pick("education"),
		EducationLevel:  lvl,
		YearsExperience: yrs,
		CurrentTitle:    pick("current_title"),
		Summary:         pick("summary"),
		Skills:          trimAll(skills),
		Tags:            trimAll(tags),
		InstitutionID:   instID,
	}
}

func trimAll(in []string) []string {
	out := make([]string, 0, len(in))
	for _, s := range in {
		t := strings.TrimSpace(s)
		if t != "" {
			out = append(out, t)
		}
	}
	return out
}

// upsertCandidate implements Q5: dedup precedence id_number > phone_number.
// If an existing row matches, the existing row is updated (merged) and
// its id is returned with merged=true. Otherwise a new row is created.
func upsertCandidate(ctx context.Context, tx *sql.Tx, ks *crypto.Keystore, req candidateWriteRequest, actor int64) (int64, bool, error) {
	normSkills := normalizeSkills(req.Skills)
	skillsJSON, _ := json.Marshal(normSkills)
	tagsJSON, _ := json.Marshal(req.Tags)
	customJSON, _ := json.Marshal(req.CustomFields)

	phoneEnc, phoneHash, keyID, err := encryptOptional(ks, req.Phone)
	if err != nil {
		return 0, false, err
	}
	idEnc, idHash, idKeyID, err := encryptOptional(ks, req.IDNumber)
	if err != nil {
		return 0, false, err
	}
	if idKeyID != "" {
		keyID = idKeyID
	}

	var matchID int64
	if idHash != "" {
		_ = tx.QueryRowContext(ctx,
			`SELECT id FROM candidates WHERE id_number_hash = ? AND canonical_id IS NULL LIMIT 1`,
			idHash).Scan(&matchID)
	}
	if matchID == 0 && phoneHash != "" {
		_ = tx.QueryRowContext(ctx,
			`SELECT id FROM candidates WHERE phone_hash = ? AND canonical_id IS NULL LIMIT 1`,
			phoneHash).Scan(&matchID)
	}

	if matchID != 0 {
		if _, err := tx.ExecContext(ctx,
			`UPDATE candidates
                SET name = ?,
                    email = COALESCE(?, email),
                    phone_enc = COALESCE(?, phone_enc),
                    phone_hash = COALESCE(?, phone_hash),
                    id_number_enc = COALESCE(?, id_number_enc),
                    id_number_hash = COALESCE(?, id_number_hash),
                    key_id = COALESCE(?, key_id),
                    education = COALESCE(?, education),
                    education_level = GREATEST(IFNULL(education_level,0), ?),
                    years_experience = GREATEST(IFNULL(years_experience,0), ?),
                    current_title = COALESCE(?, current_title),
                    summary = COALESCE(NULLIF(?, ''), summary),
                    skills = ?,
                    tags = COALESCE(NULLIF(?, JSON_ARRAY()), tags),
                    custom_fields = COALESCE(NULLIF(?, JSON_OBJECT()), custom_fields)
              WHERE id = ?`,
			req.Name,
			nullIfEmpty(req.Email),
			phoneEnc, nullIfEmpty(phoneHash),
			idEnc, nullIfEmpty(idHash),
			nullIfEmpty(keyID),
			nullIfEmpty(req.Education),
			req.EducationLevel, req.YearsExperience,
			nullIfEmpty(req.CurrentTitle), req.Summary,
			skillsJSON, tagsJSON, customJSON,
			matchID); err != nil {
			return 0, false, err
		}
		_, _ = tx.ExecContext(ctx,
			`INSERT INTO candidate_merges (survivor_id, absorbed_id, reason, merged_by)
             VALUES (?, ?, ?, ?)`,
			matchID, matchID, "auto:phone_or_id", nullableInt64(actor))
		return matchID, true, nil
	}

	res, err := tx.ExecContext(ctx,
		`INSERT INTO candidates
            (name, email, phone_enc, phone_hash, id_number_enc, id_number_hash, key_id,
             education, education_level, years_experience, current_title, summary,
             skills, tags, custom_fields, institution_id)
         VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		req.Name, nullIfEmpty(req.Email),
		phoneEnc, nullIfEmpty(phoneHash),
		idEnc, nullIfEmpty(idHash), nullIfEmpty(keyID),
		nullIfEmpty(req.Education), req.EducationLevel, req.YearsExperience,
		nullIfEmpty(req.CurrentTitle), req.Summary,
		skillsJSON, tagsJSON, customJSON, req.InstitutionID,
	)
	if err != nil {
		return 0, false, err
	}
	id, _ := res.LastInsertId()
	return id, false, nil
}

func (h *HandlerCtx) similarCandidates(c *gin.Context) {
	id, ok := parseID(c, "id")
	if !ok {
		return
	}
	res := middleware.CurrentScope(c)
	clause, args := res.Placeholders()
	var skillsJSON []byte
	var institutionID int64
	if err := h.DB.QueryRowContext(c.Request.Context(),
		`SELECT skills, institution_id FROM candidates WHERE id = ? AND institution_id `+clause,
		append([]any{id}, args...)...).Scan(&skillsJSON, &institutionID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			httpx.NotFound(c, "candidate not found or out of scope")
			return
		}
		httpx.Internal(c, err)
		return
	}
	var anchor []string
	_ = json.Unmarshal(skillsJSON, &anchor)
	similars, err := findSimilarCandidates(c.Request.Context(), h, anchor, id, res)
	if err != nil {
		httpx.Internal(c, err)
		return
	}
	httpx.OK(c, gin.H{"items": similars})
}

func scanCandidate(row interface{ Scan(...any) error }, ks *crypto.Keystore, unmask bool) (candidateDTO, error) {
	var (
		dto        candidateDTO
		email      sql.NullString
		phoneEnc   []byte
		idEnc      []byte
		keyID      sql.NullString
		education  sql.NullString
		curTitle   sql.NullString
		summary    string
		skillsJSON []byte
		tagsJSON   []byte
		customJSON []byte
		canonical  sql.NullInt64
	)
	if err := row.Scan(&dto.ID, &dto.Name, &email, &phoneEnc, &idEnc, &keyID,
		&education, &dto.EducationLevel, &dto.YearsExperience,
		&curTitle, &summary, &skillsJSON, &tagsJSON, &customJSON,
		&dto.InstitutionID, &canonical, &dto.UpdatedAt); err != nil {
		return dto, err
	}
	if email.Valid {
		if unmask {
			dto.Email = email.String
		} else {
			dto.Email = crypto.MaskEmail(email.String)
		}
	}
	if len(phoneEnc) > 0 && keyID.Valid {
		plain, err := ks.Decrypt(keyID.String, phoneEnc)
		if err == nil {
			if unmask {
				dto.Phone = string(plain)
			} else {
				dto.Phone = crypto.MaskPhone(string(plain))
			}
		}
	}
	if len(idEnc) > 0 && keyID.Valid {
		plain, err := ks.Decrypt(keyID.String, idEnc)
		if err == nil {
			if unmask {
				dto.IDNumber = string(plain)
			} else {
				dto.IDNumber = crypto.MaskIDNumber(string(plain))
			}
		}
	}
	dto.Education = education.String
	dto.CurrentTitle = curTitle.String
	dto.Summary = summary
	_ = json.Unmarshal(skillsJSON, &dto.Skills)
	_ = json.Unmarshal(tagsJSON, &dto.Tags)
	_ = json.Unmarshal(customJSON, &dto.CustomFields)
	if canonical.Valid {
		v := canonical.Int64
		dto.CanonicalID = &v
	}
	return dto, nil
}

func encryptOptional(ks *crypto.Keystore, plain string) (cipher []byte, hash, keyID string, err error) {
	if plain == "" {
		return nil, "", "", nil
	}
	normalized := strings.TrimSpace(plain)
	hash = crypto.HashForIndex(strings.ToLower(normalized))
	var ct []byte
	keyID, ct, err = ks.Encrypt([]byte(normalized))
	if err != nil {
		return nil, "", "", err
	}
	return ct, hash, keyID, nil
}

func nullIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func normalizeSkills(in []string) []string {
	seen := map[string]struct{}{}
	out := []string{}
	for _, s := range in {
		t := strings.ToLower(strings.TrimSpace(s))
		if t == "" {
			continue
		}
		if _, ok := seen[t]; ok {
			continue
		}
		seen[t] = struct{}{}
		out = append(out, t)
	}
	return out
}

