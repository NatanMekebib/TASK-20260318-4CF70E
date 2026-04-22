package api

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"errors"
	"io"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/pharmaops/backend/internal/audit"
	"github.com/pharmaops/backend/internal/httpx"
	"github.com/pharmaops/backend/internal/middleware"
	"github.com/pharmaops/backend/internal/storage"
)

func registerAttachmentRoutes(r *gin.RouterGroup, h *HandlerCtx) {
	g := r.Group("/attachments")
	g.POST("/uploads", middleware.RequirePermission("attachments.write"), h.initUpload)
	g.PUT("/uploads/:session_id/chunks/:index", middleware.RequirePermission("attachments.write"), h.uploadChunk)
	g.POST("/uploads/:session_id/complete", middleware.RequirePermission("attachments.write"), h.completeUpload)
	g.GET("/uploads/:session_id", middleware.RequirePermission("attachments.write"), h.getUploadStatus)
	g.POST("/:id/download-token", middleware.RequirePermission("attachments.read"), h.createDownloadToken)
}

type initUploadRequest struct {
	OriginalName  string `json:"original_name"`
	DeclaredSize  int64  `json:"declared_size"`
	DeclaredSHA   string `json:"declared_sha256"`
	Purpose       string `json:"purpose"`
	InstitutionID int64  `json:"institution_id"`
}

type initUploadResponse struct {
	SessionID  string `json:"session_id"`
	ChunkSize  int64  `json:"chunk_size"`
	ChunkCount int    `json:"chunk_count"`
	ExpiresAt  time.Time `json:"expires_at"`
	AllowedExtensions []string `json:"allowed_extensions"`
}

func (h *HandlerCtx) initUpload(c *gin.Context) {
	var req initUploadRequest
	if err := c.ShouldBindJSON(&req); err != nil || req.OriginalName == "" || req.DeclaredSize <= 0 {
		httpx.Unprocessable(c, "INVALID_UPLOAD",
			"original_name and declared_size are required", nil)
		return
	}
	if req.InstitutionID != 0 && !middleware.AssertScope(c, req.InstitutionID) {
		return
	}
	if req.DeclaredSize > h.Cfg.Storage.MaxFileSizeBytes {
		httpx.Unprocessable(c, "FILE_TOO_LARGE",
			"file exceeds maximum allowed size",
			map[string]any{"max_bytes": h.Cfg.Storage.MaxFileSizeBytes})
		return
	}
	ext := strings.ToLower(filepath.Ext(req.OriginalName))
	if !storage.ExtensionAllowed(ext) {
		httpx.Unprocessable(c, "DISALLOWED_EXTENSION",
			"file extension is not allowed",
			map[string]any{"allowed": storage.AllowedExtensions()})
		return
	}
	chunkSize := h.Cfg.Storage.ChunkSizeBytes
	chunkCount := int((req.DeclaredSize + chunkSize - 1) / chunkSize)
	if chunkCount < 1 {
		chunkCount = 1
	}
	sessionID := uuid.NewString()
	expires := time.Now().UTC().Add(h.Cfg.ChunkTTL())
	mask := make([]byte, (chunkCount+7)/8)
	principal := middleware.CurrentPrincipal(c)
	if _, err := h.DB.ExecContext(c.Request.Context(),
		`INSERT INTO upload_sessions (id, user_id, institution_id, purpose, original_name,
                                      declared_size, declared_sha256, chunk_size, chunk_count,
                                      received_mask, expires_at)
         VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		sessionID, principal.UserID, nullableInt64(req.InstitutionID),
		nullIfEmpty(req.Purpose), req.OriginalName,
		req.DeclaredSize, nullIfEmpty(req.DeclaredSHA), chunkSize, chunkCount,
		mask, expires); err != nil {
		httpx.Internal(c, err)
		return
	}
	httpx.Created(c, initUploadResponse{
		SessionID:         sessionID,
		ChunkSize:         chunkSize,
		ChunkCount:        chunkCount,
		ExpiresAt:         expires,
		AllowedExtensions: storage.AllowedExtensions(),
	})
}

func (h *HandlerCtx) uploadChunk(c *gin.Context) {
	sessionID := c.Param("session_id")
	idx, err := strconv.Atoi(c.Param("index"))
	if err != nil || idx < 0 {
		httpx.BadRequest(c, "INVALID_CHUNK_INDEX", "chunk index must be non-negative integer", nil)
		return
	}
	sess, err := h.loadUploadSession(c.Request.Context(), sessionID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			httpx.NotFound(c, "upload session not found")
			return
		}
		httpx.Internal(c, err)
		return
	}
	principal := middleware.CurrentPrincipal(c)
	if sess.userID != principal.UserID {
		httpx.Forbidden(c, "upload session belongs to another user")
		return
	}
	if idx >= sess.chunkCount {
		httpx.BadRequest(c, "INVALID_CHUNK_INDEX", "index out of range", nil)
		return
	}
	if sess.status != "in_progress" {
		httpx.Conflict(c, "SESSION_CLOSED", "upload session is "+sess.status, nil)
		return
	}
	if time.Now().UTC().After(sess.expiresAt) {
		httpx.Conflict(c, "SESSION_EXPIRED", "upload session expired", nil)
		return
	}

	store, err := storage.New(h.Cfg.Storage.UploadsDir, h.Cfg.Storage.ChunksDir, h.Cfg.Storage.ExportsDir)
	if err != nil {
		httpx.Internal(c, err)
		return
	}

	// Inspect magic bytes when uploading the first chunk.
	bodyReader := c.Request.Body
	if idx == 0 {
		head := make([]byte, 16)
		n, err := io.ReadFull(bodyReader, head)
		if err != nil && err != io.ErrUnexpectedEOF && err != io.EOF {
			httpx.BadRequest(c, "READ_BODY", err.Error(), nil)
			return
		}
		ext := strings.ToLower(filepath.Ext(sess.originalName))
		if err := storage.ValidateMagic(ext, head[:n]); err != nil {
			httpx.Unprocessable(c, "MAGIC_MISMATCH",
				"file content does not match extension "+ext, nil)
			return
		}
		bodyReader = &prefixReader{prefix: head[:n], rest: bodyReader}
	}

	n, _, err := store.WriteChunk(sessionID, idx, bodyReader)
	if err != nil {
		httpx.Internal(c, err)
		return
	}

	mask := setBit(sess.receivedMask, idx)
	if _, err := h.DB.ExecContext(c.Request.Context(),
		`UPDATE upload_sessions SET received_mask = ? WHERE id = ?`, mask, sessionID); err != nil {
		httpx.Internal(c, err)
		return
	}
	httpx.OK(c, gin.H{"chunk_index": idx, "bytes": n, "received": countBits(mask), "total": sess.chunkCount})
}

func (h *HandlerCtx) completeUpload(c *gin.Context) {
	sessionID := c.Param("session_id")
	sess, err := h.loadUploadSession(c.Request.Context(), sessionID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			httpx.NotFound(c, "upload session not found")
			return
		}
		httpx.Internal(c, err)
		return
	}
	principal := middleware.CurrentPrincipal(c)
	if sess.userID != principal.UserID {
		httpx.Forbidden(c, "upload session belongs to another user")
		return
	}
	if sess.status != "in_progress" {
		httpx.Conflict(c, "SESSION_CLOSED", "session already "+sess.status, nil)
		return
	}
	if got := countBits(sess.receivedMask); got != sess.chunkCount {
		httpx.Conflict(c, "INCOMPLETE_UPLOAD",
			"not all chunks have been received",
			map[string]any{"received": got, "total": sess.chunkCount})
		return
	}

	store, err := storage.New(h.Cfg.Storage.UploadsDir, h.Cfg.Storage.ChunksDir, h.Cfg.Storage.ExportsDir)
	if err != nil {
		httpx.Internal(c, err)
		return
	}
	path, sum, size, err := store.Assemble(sessionID, sess.chunkCount)
	if err != nil {
		httpx.Internal(c, err)
		return
	}
	if sess.declaredSha256.Valid && sess.declaredSha256.String != "" && sess.declaredSha256.String != sum {
		httpx.Conflict(c, "SHA_MISMATCH",
			"declared sha256 does not match assembled file",
			map[string]any{"declared": sess.declaredSha256.String, "actual": sum})
		return
	}

	tx, err := h.DB.BeginTx(c.Request.Context(), nil)
	if err != nil {
		httpx.Internal(c, err)
		return
	}
	defer tx.Rollback()

	var existingID int64
	err = tx.QueryRowContext(c.Request.Context(),
		`SELECT id FROM attachments WHERE sha256 = ?`, sum).Scan(&existingID)
	attachmentID := existingID
	if errors.Is(err, sql.ErrNoRows) {
		res, err := tx.ExecContext(c.Request.Context(),
			`INSERT INTO attachments (sha256, byte_size, content_type, original_name, storage_path,
                                      uploaded_by, institution_id)
             VALUES (?, ?, ?, ?, ?, ?, ?)`,
			sum, size, guessContentType(sess.originalName), sess.originalName, path,
			sess.userID, sess.institutionID)
		if err != nil {
			httpx.Internal(c, err)
			return
		}
		attachmentID, _ = res.LastInsertId()
	} else if err != nil {
		httpx.Internal(c, err)
		return
	}

	if _, err := tx.ExecContext(c.Request.Context(),
		`UPDATE upload_sessions SET status = 'completed', completed_at = UTC_TIMESTAMP(3) WHERE id = ?`,
		sessionID); err != nil {
		httpx.Internal(c, err)
		return
	}
	if err := tx.Commit(); err != nil {
		httpx.Internal(c, err)
		return
	}
	_ = store.PurgeSession(sessionID)

	_ = h.Audit.Record(c.Request.Context(), audit.Event{
		Action:    "attachment.upload",
		Entity:    "attachment",
		EntityID:  itoa(attachmentID),
		ActorID:   principal.UserID,
		ActorUser: principal.Username,
		RequestID: c.GetString(httpx.RequestIDCtxKey),
		SourceIP:  c.ClientIP(),
		Metadata: map[string]any{
			"sha256":        sum,
			"original_name": sess.originalName,
			"byte_size":     size,
		},
	}, nil)

	httpx.OK(c, gin.H{
		"attachment_id": attachmentID,
		"sha256":        sum,
		"byte_size":     size,
		"deduped":       existingID != 0,
	})
}

func (h *HandlerCtx) getUploadStatus(c *gin.Context) {
	sess, err := h.loadUploadSession(c.Request.Context(), c.Param("session_id"))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			httpx.NotFound(c, "upload session not found")
			return
		}
		httpx.Internal(c, err)
		return
	}
	principal := middleware.CurrentPrincipal(c)
	if sess.userID != principal.UserID {
		httpx.Forbidden(c, "upload session belongs to another user")
		return
	}
	received := []int{}
	for i := 0; i < sess.chunkCount; i++ {
		if bit(sess.receivedMask, i) {
			received = append(received, i)
		}
	}
	httpx.OK(c, gin.H{
		"session_id": sess.id,
		"chunk_size": sess.chunkSize,
		"chunk_count": sess.chunkCount,
		"received_indexes": received,
		"expires_at": sess.expiresAt,
		"status": sess.status,
	})
}

func (h *HandlerCtx) createDownloadToken(c *gin.Context) {
	id, ok := parseID(c, "id")
	if !ok {
		return
	}
	var exists int
	if err := h.DB.QueryRowContext(c.Request.Context(),
		`SELECT 1 FROM attachments WHERE id = ?`, id).Scan(&exists); err != nil {
		httpx.NotFound(c, "attachment not found")
		return
	}
	principal := middleware.CurrentPrincipal(c)
	tokenBytes := make([]byte, 32)
	if _, err := rand.Read(tokenBytes); err != nil {
		httpx.Internal(c, err)
		return
	}
	token := base64.RawURLEncoding.EncodeToString(tokenBytes)
	expires := time.Now().UTC().Add(10 * time.Minute)
	if _, err := h.DB.ExecContext(c.Request.Context(),
		`INSERT INTO attachment_downloads (attachment_id, user_id, token, expires_at)
         VALUES (?, ?, ?, ?)`, id, principal.UserID, token, expires); err != nil {
		httpx.Internal(c, err)
		return
	}
	httpx.OK(c, gin.H{
		"token":      token,
		"expires_at": expires,
		"url":        "/api/v1/auth/redeem?token=" + token,
	})
}

// redeemDownload validates a signed token (created via createDownloadToken)
// and streams the attachment. Every redemption writes an audit entry.
func (h *HandlerCtx) redeemDownload(c *gin.Context) {
	token := strings.TrimSpace(c.Query("token"))
	if token == "" {
		httpx.BadRequest(c, "MISSING_TOKEN", "token query parameter required", nil)
		return
	}
	var (
		downloadID int64
		attID      int64
		userID     int64
		expires    time.Time
		redeemed   sql.NullTime
		path       string
		name       string
		ctype      string
	)
	err := h.DB.QueryRowContext(c.Request.Context(), `
        SELECT ad.id, ad.attachment_id, ad.user_id, ad.expires_at, ad.redeemed_at,
               a.storage_path, a.original_name, a.content_type
          FROM attachment_downloads ad
          JOIN attachments a ON a.id = ad.attachment_id
         WHERE ad.token = ?`, token).Scan(&downloadID, &attID, &userID, &expires, &redeemed, &path, &name, &ctype)
	if errors.Is(err, sql.ErrNoRows) {
		httpx.NotFound(c, "token not found")
		return
	}
	if err != nil {
		httpx.Internal(c, err)
		return
	}
	if time.Now().UTC().After(expires) {
		httpx.Forbidden(c, "token expired")
		return
	}
	if redeemed.Valid {
		httpx.Forbidden(c, "token already redeemed")
		return
	}
	if _, err := h.DB.ExecContext(c.Request.Context(),
		`UPDATE attachment_downloads SET redeemed_at = UTC_TIMESTAMP(3) WHERE id = ?`, downloadID); err != nil {
		httpx.Internal(c, err)
		return
	}
	_ = h.Audit.Record(c.Request.Context(), audit.Event{
		Action:    "attachment.download",
		Entity:    "attachment",
		EntityID:  itoa(attID),
		ActorID:   userID,
		RequestID: c.GetString(httpx.RequestIDCtxKey),
		SourceIP:  c.ClientIP(),
	}, nil)
	c.Header("Content-Disposition", `attachment; filename="`+name+`"`)
	c.Header("Content-Type", ctype)
	c.File(path)
}

type uploadSession struct {
	id             string
	userID         int64
	institutionID  int64
	originalName   string
	declaredSize   int64
	declaredSha256 sql.NullString
	chunkSize      int64
	chunkCount     int
	receivedMask   []byte
	status         string
	expiresAt      time.Time
}

func (h *HandlerCtx) loadUploadSession(ctx context.Context, id string) (*uploadSession, error) {
	s := &uploadSession{id: id}
	var instID sql.NullInt64
	err := h.DB.QueryRowContext(ctx, `
        SELECT user_id, institution_id, original_name, declared_size, declared_sha256,
               chunk_size, chunk_count, received_mask, status, expires_at
          FROM upload_sessions WHERE id = ?`, id).Scan(
		&s.userID, &instID, &s.originalName, &s.declaredSize, &s.declaredSha256,
		&s.chunkSize, &s.chunkCount, &s.receivedMask, &s.status, &s.expiresAt)
	if err != nil {
		return nil, err
	}
	if instID.Valid {
		s.institutionID = instID.Int64
	}
	return s, nil
}

type prefixReader struct {
	prefix []byte
	rest   io.Reader
}

func (p *prefixReader) Read(b []byte) (int, error) {
	if len(p.prefix) > 0 {
		n := copy(b, p.prefix)
		p.prefix = p.prefix[n:]
		return n, nil
	}
	return p.rest.Read(b)
}

func setBit(mask []byte, idx int) []byte {
	out := make([]byte, len(mask))
	copy(out, mask)
	byteIdx := idx / 8
	if byteIdx >= len(out) {
		tmp := make([]byte, byteIdx+1)
		copy(tmp, out)
		out = tmp
	}
	out[byteIdx] |= 1 << (uint(idx) % 8)
	return out
}

func bit(mask []byte, idx int) bool {
	byteIdx := idx / 8
	if byteIdx >= len(mask) {
		return false
	}
	return mask[byteIdx]&(1<<(uint(idx)%8)) != 0
}

func countBits(mask []byte) int {
	n := 0
	for _, b := range mask {
		for b != 0 {
			n += int(b & 1)
			b >>= 1
		}
	}
	return n
}

func guessContentType(name string) string {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".pdf":
		return "application/pdf"
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".gif":
		return "image/gif"
	case ".webp":
		return "image/webp"
	case ".csv":
		return "text/csv"
	case ".txt":
		return "text/plain"
	case ".docx":
		return "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
	case ".xlsx":
		return "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
	case ".zip":
		return "application/zip"
	default:
		return "application/octet-stream"
	}
}

