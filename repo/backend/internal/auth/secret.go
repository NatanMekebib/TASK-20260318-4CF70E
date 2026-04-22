package auth

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"io"
	"os"
	"path/filepath"
)

// LoadOrCreateSecret reads or generates a 64-byte JWT signing secret, stored
// base64-encoded at path with 0600 permissions.
func LoadOrCreateSecret(path string) ([]byte, error) {
	if path == "" {
		return nil, errors.New("auth: jwt secret path empty")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		raw := make([]byte, 64)
		if _, err := io.ReadFull(rand.Reader, raw); err != nil {
			return nil, err
		}
		encoded := []byte(base64.StdEncoding.EncodeToString(raw))
		if err := os.WriteFile(path, encoded, 0o600); err != nil {
			return nil, err
		}
		return raw, nil
	}
	if err != nil {
		return nil, err
	}
	return base64.StdEncoding.DecodeString(string(data))
}
