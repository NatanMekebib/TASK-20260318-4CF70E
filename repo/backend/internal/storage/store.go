package storage

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// Store handles final persistence of assembled uploads into the content-
// addressed uploads directory. The storage path is
// `<uploads>/<aa>/<bb>/<sha256>` where aa/bb are the first four hex chars —
// that keeps directory sizes bounded.
type Store struct {
	UploadsDir string
	ChunksDir  string
	ExportsDir string
}

func New(uploads, chunks, exports string) (*Store, error) {
	for _, d := range []string{uploads, chunks, exports} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			return nil, fmt.Errorf("storage: mkdir %s: %w", d, err)
		}
	}
	return &Store{UploadsDir: uploads, ChunksDir: chunks, ExportsDir: exports}, nil
}

// ChunkPath returns the on-disk path for a specific upload session chunk.
func (s *Store) ChunkPath(sessionID string, idx int) string {
	return filepath.Join(s.ChunksDir, sessionID, fmt.Sprintf("%08d.part", idx))
}

func (s *Store) SessionDir(sessionID string) string {
	return filepath.Join(s.ChunksDir, sessionID)
}

// AssemblePath computes the content-addressed final path for a sha256 hex.
func (s *Store) AssemblePath(sum string) string {
	if len(sum) < 4 {
		return filepath.Join(s.UploadsDir, "short", sum)
	}
	return filepath.Join(s.UploadsDir, sum[:2], sum[2:4], sum)
}

// WriteChunk persists one chunk to disk under the session directory.
func (s *Store) WriteChunk(sessionID string, idx int, body io.Reader) (int64, string, error) {
	dir := s.SessionDir(sessionID)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return 0, "", err
	}
	path := s.ChunkPath(sessionID, idx)
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return 0, "", err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, h), body)
	if err != nil {
		return 0, "", err
	}
	return n, hex.EncodeToString(h.Sum(nil)), nil
}

// Assemble concatenates all chunks into the final file, dedupes by sha256,
// and returns (finalPath, sha256, byteSize).
func (s *Store) Assemble(sessionID string, chunkCount int) (string, string, int64, error) {
	tmp, err := os.CreateTemp(s.UploadsDir, "assemble-*.part")
	if err != nil {
		return "", "", 0, err
	}
	defer func() {
		tmp.Close()
		os.Remove(tmp.Name())
	}()
	h := sha256.New()
	var total int64
	for i := 0; i < chunkCount; i++ {
		part, err := os.Open(s.ChunkPath(sessionID, i))
		if err != nil {
			return "", "", 0, fmt.Errorf("storage: open chunk %d: %w", i, err)
		}
		n, err := io.Copy(io.MultiWriter(tmp, h), part)
		part.Close()
		if err != nil {
			return "", "", 0, err
		}
		total += n
	}
	if err := tmp.Sync(); err != nil {
		return "", "", 0, err
	}
	sum := hex.EncodeToString(h.Sum(nil))
	finalPath := s.AssemblePath(sum)
	if err := os.MkdirAll(filepath.Dir(finalPath), 0o700); err != nil {
		return "", "", 0, err
	}
	if _, err := os.Stat(finalPath); err == nil {
		// dedup hit; discard tmp.
		return finalPath, sum, total, nil
	}
	if err := tmp.Close(); err != nil {
		return "", "", 0, err
	}
	if err := os.Rename(tmp.Name(), finalPath); err != nil {
		return "", "", 0, err
	}
	if err := os.Chmod(finalPath, 0o600); err != nil {
		return "", "", 0, err
	}
	return finalPath, sum, total, nil
}

// PurgeSession removes the on-disk chunk directory for a session. Safe to
// call on a completed or expired session.
func (s *Store) PurgeSession(sessionID string) error {
	dir := s.SessionDir(sessionID)
	if _, err := os.Stat(dir); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return os.RemoveAll(dir)
}
