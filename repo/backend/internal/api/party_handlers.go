package api

import (
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/pharmaops/backend/internal/audit"
	"github.com/pharmaops/backend/internal/crypto"
	"github.com/pharmaops/backend/internal/httpx"
	"github.com/pharmaops/backend/internal/middleware"
)

func registerPartyRoutes(r *gin.RouterGroup, h *HandlerCtx) {
	g := r.Group("/parties")
	g.GET("", middleware.RequirePermission("parties.read"), h.listParties)
	g.POST("", middleware.RequirePermission("parties.write"), h.createParty)
	g.GET("/:id", middleware.RequirePermission("parties.read"), h.getParty)
	g.PATCH("/:id", middleware.RequirePermission("parties.write"), h.updateParty)
}

type partyDTO struct {
	ID            int64          `json:"id"`
	PartyType     string         `json:"party_type"`
	Name          string         `json:"name"`
	ExternalCode  string         `json:"external_code,omitempty"`
	ContactName   string         `json:"contact_name,omitempty"`
	ContactPhone  string         `json:"contact_phone,omitempty"`
	IDNumber      string         `json:"id_number,omitempty"`
	Status        string         `json:"status"`
	Tags          []string       `json:"tags,omitempty"`
	CustomFields  map[string]any `json:"custom_fields,omitempty"`
	InstitutionID int64          `json:"institution_id"`
	UpdatedAt     time.Time      `json:"updated_at"`
}

type partyWriteRequest struct {
	PartyType     string         `json:"party_type"`
	Name          string         `json:"name"`
	ExternalCode  string         `json:"external_code"`
	ContactName   string         `json:"contact_name"`
	ContactPhone  string         `json:"contact_phone"`
	IDNumber      string         `json:"id_number"`
	Tags          []string       `json:"tags"`
	CustomFields  map[string]any `json:"custom_fields"`
	InstitutionID int64          `json:"institution_id"`
}

func (h *HandlerCtx) listParties(c *gin.Context) {
	res := middleware.CurrentScope(c)
	clause, args := res.Placeholders()
	ptype := c.Query("type")
	q := `SELECT id, party_type, name, IFNULL(external_code, ''), IFNULL(contact_name, ''),
                 contact_phone_enc, id_number_enc, key_id,
                 status, IFNULL(tags, JSON_ARRAY()), IFNULL(custom_fields, JSON_OBJECT()),
                 institution_id, updated_at
            FROM parties
           WHERE institution_id ` + clause
	if ptype != "" {
		q += ` AND party_type = ?`
		args = append(args, ptype)
	}
	if s := strings.TrimSpace(c.Query("q")); s != "" {
		q += ` AND (name LIKE ? OR external_code LIKE ?)`
		args = append(args, "%"+s+"%", "%"+s+"%")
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
	unmask := res.HasPermission("parties.unmask")
	out := []partyDTO{}
	for rows.Next() {
		dto, err := scanParty(rows, h.Keystore, unmask)
		if err != nil {
			httpx.Internal(c, err)
			return
		}
		out = append(out, dto)
	}
	httpx.OK(c, gin.H{"items": out, "limit": limit, "offset": offset})
}

func (h *HandlerCtx) createParty(c *gin.Context) {
	var req partyWriteRequest
	if err := c.ShouldBindJSON(&req); err != nil || req.Name == "" || req.InstitutionID == 0 {
		httpx.Unprocessable(c, "MISSING_REQUIRED_FIELD", "name and institution_id are required", nil)
		return
	}
	if req.PartyType != "client" && req.PartyType != "supplier" {
		httpx.Unprocessable(c, "INVALID_PARTY_TYPE", "party_type must be client or supplier", nil)
		return
	}
	if !middleware.AssertScope(c, req.InstitutionID) {
		return
	}
	phoneEnc, phoneHash, keyID, err := encryptOptional(h.Keystore, req.ContactPhone)
	if err != nil {
		httpx.Internal(c, err)
		return
	}
	idEnc, idHash, idKeyID, err := encryptOptional(h.Keystore, req.IDNumber)
	if err != nil {
		httpx.Internal(c, err)
		return
	}
	if idKeyID != "" {
		keyID = idKeyID
	}
	tags, _ := json.Marshal(req.Tags)
	custom, _ := json.Marshal(req.CustomFields)
	res, err := h.DB.ExecContext(c.Request.Context(),
		`INSERT INTO parties (party_type, name, external_code, contact_name,
                              contact_phone_enc, contact_phone_hash,
                              id_number_enc, id_number_hash, key_id,
                              institution_id, tags, custom_fields)
         VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		req.PartyType, req.Name, nullIfEmpty(req.ExternalCode), nullIfEmpty(req.ContactName),
		phoneEnc, nullIfEmpty(phoneHash), idEnc, nullIfEmpty(idHash), nullIfEmpty(keyID),
		req.InstitutionID, tags, custom)
	if err != nil {
		httpx.Internal(c, err)
		return
	}
	id, _ := res.LastInsertId()
	principal := middleware.CurrentPrincipal(c)
	_ = h.Audit.Record(c.Request.Context(), audit.Event{
		Action:        "party.create",
		Entity:        "party",
		EntityID:      itoa(id),
		ActorID:       principal.UserID,
		ActorUser:     principal.Username,
		InstitutionID: req.InstitutionID,
		RequestID:     c.GetString(httpx.RequestIDCtxKey),
		SourceIP:      c.ClientIP(),
	}, []audit.FieldDiff{
		{Field: "name", After: req.Name},
		{Field: "party_type", After: req.PartyType},
	})
	httpx.Created(c, gin.H{"id": id})
}

func (h *HandlerCtx) getParty(c *gin.Context) {
	id, ok := parseID(c, "id")
	if !ok {
		return
	}
	res := middleware.CurrentScope(c)
	clause, args := res.Placeholders()
	row := h.DB.QueryRowContext(c.Request.Context(),
		`SELECT id, party_type, name, IFNULL(external_code, ''), IFNULL(contact_name, ''),
                contact_phone_enc, id_number_enc, key_id,
                status, IFNULL(tags, JSON_ARRAY()), IFNULL(custom_fields, JSON_OBJECT()),
                institution_id, updated_at
           FROM parties
          WHERE id = ? AND institution_id `+clause, append([]any{id}, args...)...)
	dto, err := scanParty(row, h.Keystore, res.HasPermission("parties.unmask"))
	if errors.Is(err, sql.ErrNoRows) {
		httpx.NotFound(c, "party not found or out of scope")
		return
	}
	if err != nil {
		httpx.Internal(c, err)
		return
	}
	httpx.OK(c, dto)
}

func (h *HandlerCtx) updateParty(c *gin.Context) {
	id, ok := parseID(c, "id")
	if !ok {
		return
	}
	var req partyWriteRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		httpx.BadRequest(c, "INVALID_REQUEST", "invalid payload", nil)
		return
	}
	res := middleware.CurrentScope(c)
	clause, args := res.Placeholders()
	var currentInst int64
	var currentName string
	if err := h.DB.QueryRowContext(c.Request.Context(),
		`SELECT name, institution_id FROM parties WHERE id = ? AND institution_id `+clause,
		append([]any{id}, args...)...).Scan(&currentName, &currentInst); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			httpx.NotFound(c, "party not found or out of scope")
			return
		}
		httpx.Internal(c, err)
		return
	}
	phoneEnc, phoneHash, keyID, err := encryptOptional(h.Keystore, req.ContactPhone)
	if err != nil {
		httpx.Internal(c, err)
		return
	}
	idEnc, idHash, idKeyID, err := encryptOptional(h.Keystore, req.IDNumber)
	if err != nil {
		httpx.Internal(c, err)
		return
	}
	if idKeyID != "" {
		keyID = idKeyID
	}
	tags, _ := json.Marshal(req.Tags)
	custom, _ := json.Marshal(req.CustomFields)
	if _, err := h.DB.ExecContext(c.Request.Context(),
		`UPDATE parties SET name = ?, external_code = ?, contact_name = ?,
              contact_phone_enc = ?, contact_phone_hash = ?,
              id_number_enc = ?, id_number_hash = ?, key_id = COALESCE(?, key_id),
              tags = ?, custom_fields = ?
         WHERE id = ?`,
		req.Name, nullIfEmpty(req.ExternalCode), nullIfEmpty(req.ContactName),
		phoneEnc, nullIfEmpty(phoneHash),
		idEnc, nullIfEmpty(idHash), nullIfEmpty(keyID),
		tags, custom, id); err != nil {
		httpx.Internal(c, err)
		return
	}
	principal := middleware.CurrentPrincipal(c)
	_ = h.Audit.Record(c.Request.Context(), audit.Event{
		Action:        "party.update",
		Entity:        "party",
		EntityID:      itoa(id),
		ActorID:       principal.UserID,
		ActorUser:     principal.Username,
		InstitutionID: currentInst,
		RequestID:     c.GetString(httpx.RequestIDCtxKey),
		SourceIP:      c.ClientIP(),
	}, []audit.FieldDiff{{Field: "name", Before: currentName, After: req.Name}})
	httpx.OK(c, gin.H{"status": "updated"})
}

func scanParty(row interface{ Scan(...any) error }, ks *crypto.Keystore, unmask bool) (partyDTO, error) {
	var (
		dto       partyDTO
		phoneEnc  []byte
		idEnc     []byte
		keyID     sql.NullString
		tagsJSON  []byte
		customJSON []byte
	)
	if err := row.Scan(&dto.ID, &dto.PartyType, &dto.Name, &dto.ExternalCode, &dto.ContactName,
		&phoneEnc, &idEnc, &keyID,
		&dto.Status, &tagsJSON, &customJSON, &dto.InstitutionID, &dto.UpdatedAt); err != nil {
		return dto, err
	}
	if len(phoneEnc) > 0 && keyID.Valid {
		if plain, err := ks.Decrypt(keyID.String, phoneEnc); err == nil {
			if unmask {
				dto.ContactPhone = string(plain)
			} else {
				dto.ContactPhone = crypto.MaskPhone(string(plain))
			}
		}
	}
	if len(idEnc) > 0 && keyID.Valid {
		if plain, err := ks.Decrypt(keyID.String, idEnc); err == nil {
			if unmask {
				dto.IDNumber = string(plain)
			} else {
				dto.IDNumber = crypto.MaskIDNumber(string(plain))
			}
		}
	}
	_ = json.Unmarshal(tagsJSON, &dto.Tags)
	_ = json.Unmarshal(customJSON, &dto.CustomFields)
	return dto, nil
}
