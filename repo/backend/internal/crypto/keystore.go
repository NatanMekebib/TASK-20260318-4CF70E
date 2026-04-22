package crypto

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// Keystore holds AES-256-GCM keys indexed by key_id. It supports rotation:
// new ciphertext always uses the latest key, but decryption resolves the
// stored key_id. The file is JSON at path, chmod 0600.
type Keystore struct {
	mu       sync.RWMutex
	path     string
	active   string
	keys     map[string][]byte
}

type storedKey struct {
	ID        string    `json:"id"`
	Key       string    `json:"key"` // base64
	CreatedAt time.Time `json:"created_at"`
}

type storedFile struct {
	Active string      `json:"active"`
	Keys   []storedKey `json:"keys"`
}

func LoadOrCreate(path string) (*Keystore, error) {
	if path == "" {
		return nil, errors.New("crypto: data key file path is empty")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("crypto: mkdir: %w", err)
	}
	ks := &Keystore{path: path, keys: make(map[string][]byte)}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		if err := ks.rotateLocked(); err != nil {
			return nil, err
		}
		if err := ks.saveLocked(); err != nil {
			return nil, err
		}
		return ks, nil
	}
	if err != nil {
		return nil, fmt.Errorf("crypto: read key file: %w", err)
	}
	var sf storedFile
	if err := json.Unmarshal(data, &sf); err != nil {
		return nil, fmt.Errorf("crypto: parse key file: %w", err)
	}
	if len(sf.Keys) == 0 || sf.Active == "" {
		return nil, errors.New("crypto: key file is empty")
	}
	for _, k := range sf.Keys {
		raw, err := base64.StdEncoding.DecodeString(k.Key)
		if err != nil {
			return nil, fmt.Errorf("crypto: decode key %s: %w", k.ID, err)
		}
		if len(raw) != 32 {
			return nil, fmt.Errorf("crypto: key %s is not 32 bytes", k.ID)
		}
		ks.keys[k.ID] = raw
	}
	if _, ok := ks.keys[sf.Active]; !ok {
		return nil, fmt.Errorf("crypto: active key %s missing", sf.Active)
	}
	ks.active = sf.Active
	return ks, nil
}

func (k *Keystore) Rotate() error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if err := k.rotateLocked(); err != nil {
		return err
	}
	return k.saveLocked()
}

func (k *Keystore) rotateLocked() error {
	raw := make([]byte, 32)
	if _, err := io.ReadFull(rand.Reader, raw); err != nil {
		return fmt.Errorf("crypto: rand: %w", err)
	}
	id := fmt.Sprintf("k%d", time.Now().UTC().Unix())
	k.keys[id] = raw
	k.active = id
	return nil
}

func (k *Keystore) saveLocked() error {
	sf := storedFile{Active: k.active}
	for id, raw := range k.keys {
		sf.Keys = append(sf.Keys, storedKey{
			ID:        id,
			Key:       base64.StdEncoding.EncodeToString(raw),
			CreatedAt: time.Now().UTC(),
		})
	}
	data, err := json.MarshalIndent(sf, "", "  ")
	if err != nil {
		return err
	}
	tmp := k.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return fmt.Errorf("crypto: write: %w", err)
	}
	return os.Rename(tmp, k.path)
}

// Encrypt returns key_id + ciphertext(nonce||ct||tag).
func (k *Keystore) Encrypt(plaintext []byte) (keyID string, ciphertext []byte, err error) {
	k.mu.RLock()
	activeID := k.active
	key := k.keys[activeID]
	k.mu.RUnlock()
	if key == nil {
		return "", nil, errors.New("crypto: no active key")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", nil, err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", nil, err
	}
	ct := gcm.Seal(nonce, nonce, plaintext, nil)
	return activeID, ct, nil
}

// Decrypt accepts the stored key_id + ciphertext.
func (k *Keystore) Decrypt(keyID string, ciphertext []byte) ([]byte, error) {
	k.mu.RLock()
	key := k.keys[keyID]
	k.mu.RUnlock()
	if key == nil {
		return nil, fmt.Errorf("crypto: unknown key_id %q", keyID)
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	if len(ciphertext) < gcm.NonceSize() {
		return nil, errors.New("crypto: ciphertext too short")
	}
	nonce := ciphertext[:gcm.NonceSize()]
	body := ciphertext[gcm.NonceSize():]
	return gcm.Open(nil, nonce, body, nil)
}

// ActiveKeyID exposes the current key id for callers that persist it
// alongside ciphertext.
func (k *Keystore) ActiveKeyID() string {
	k.mu.RLock()
	defer k.mu.RUnlock()
	return k.active
}

// HashForIndex computes a deterministic SHA-256 digest of a sensitive value,
// for exact-match lookups (phone/id collision detection) without exposing
// the plaintext. Callers should normalize first (trim, lowercase as fit).
func HashForIndex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}
