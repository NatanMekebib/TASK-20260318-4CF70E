package auth

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// Service handles login, logout, lockout enforcement, and token revocation.
type Service struct {
	DB                  *sql.DB
	Secret              []byte
	TokenTTL            time.Duration
	MaxAttempts         int
	LockoutDuration     time.Duration
}

type Principal struct {
	UserID               int64
	Username             string
	DisplayName          string
	Roles                []string
	Permissions          map[string]struct{}
	ScopeInstitutionIDs  map[int64]struct{} // effective set after descendant expansion
	PrimaryInstitutionID int64
	JTI                  string
	ExpiresAt            time.Time
}

var (
	ErrInvalidCredentials = errors.New("invalid credentials")
	ErrAccountLocked      = errors.New("account locked")
	ErrAccountDisabled    = errors.New("account disabled")
	ErrTokenRevoked       = errors.New("token revoked")
)

type LoginResult struct {
	Token       string
	Claims      *Claims
	Principal   *Principal
	LockedUntil time.Time
}

// Login verifies credentials, updates lockout state, and issues a token.
func (s *Service) Login(ctx context.Context, username, password, ip string) (*LoginResult, error) {
	if lockedUntil, locked, err := s.checkLockout(ctx, username); err != nil {
		return nil, err
	} else if locked {
		return &LoginResult{LockedUntil: lockedUntil}, ErrAccountLocked
	}

	var (
		id           int64
		hash, status string
	)
	err := s.DB.QueryRowContext(ctx,
		`SELECT id, password_hash, status FROM users WHERE username = ?`, username).
		Scan(&id, &hash, &status)
	if errors.Is(err, sql.ErrNoRows) {
		s.recordAttempt(ctx, username, false, ip)
		return nil, s.maybeLock(ctx, username, ErrInvalidCredentials)
	}
	if err != nil {
		return nil, fmt.Errorf("auth: load user: %w", err)
	}
	if status != "active" {
		return nil, ErrAccountDisabled
	}
	if err := CheckPassword(hash, password); err != nil {
		s.recordAttempt(ctx, username, false, ip)
		return nil, s.maybeLock(ctx, username, ErrInvalidCredentials)
	}
	s.recordAttempt(ctx, username, true, ip)
	s.clearLockout(ctx, username)

	roles, err := s.loadRoles(ctx, id)
	if err != nil {
		return nil, err
	}
	token, claims, err := IssueToken(s.Secret, id, username, roles, s.TokenTTL)
	if err != nil {
		return nil, err
	}
	return &LoginResult{Token: token, Claims: claims}, nil
}

// Logout revokes the given JTI until the token's natural expiry.
func (s *Service) Logout(ctx context.Context, jti string, userID int64, expiresAt time.Time) error {
	_, err := s.DB.ExecContext(ctx,
		`INSERT IGNORE INTO revoked_tokens (jti, user_id, expires_at) VALUES (?, ?, ?)`,
		jti, userID, expiresAt.UTC())
	return err
}

// IsRevoked checks the revoked_tokens table.
func (s *Service) IsRevoked(ctx context.Context, jti string) (bool, error) {
	var one int
	err := s.DB.QueryRowContext(ctx,
		`SELECT 1 FROM revoked_tokens WHERE jti = ? AND expires_at > UTC_TIMESTAMP(3)`, jti).
		Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

func (s *Service) checkLockout(ctx context.Context, username string) (time.Time, bool, error) {
	var until time.Time
	err := s.DB.QueryRowContext(ctx,
		`SELECT locked_until FROM account_lockouts WHERE username = ?`, username).Scan(&until)
	if errors.Is(err, sql.ErrNoRows) {
		return time.Time{}, false, nil
	}
	if err != nil {
		return time.Time{}, false, err
	}
	if time.Now().UTC().Before(until) {
		return until, true, nil
	}
	return time.Time{}, false, nil
}

func (s *Service) recordAttempt(ctx context.Context, username string, ok bool, ip string) {
	_, _ = s.DB.ExecContext(ctx,
		`INSERT INTO login_attempts (username, succeeded, ip) VALUES (?, ?, ?)`,
		username, boolInt(ok), ip)
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func (s *Service) maybeLock(ctx context.Context, username string, base error) error {
	var recent int
	err := s.DB.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM login_attempts
         WHERE username = ? AND succeeded = 0
           AND at >= UTC_TIMESTAMP(3) - INTERVAL ? MINUTE`,
		username, int(s.LockoutDuration.Minutes())).Scan(&recent)
	if err != nil {
		return base
	}
	if recent >= s.MaxAttempts {
		until := time.Now().UTC().Add(s.LockoutDuration)
		_, _ = s.DB.ExecContext(ctx,
			`INSERT INTO account_lockouts (username, locked_until, reason)
             VALUES (?, ?, 'threshold')
             ON DUPLICATE KEY UPDATE locked_until = VALUES(locked_until)`,
			username, until)
		return ErrAccountLocked
	}
	return base
}

func (s *Service) clearLockout(ctx context.Context, username string) {
	_, _ = s.DB.ExecContext(ctx, `DELETE FROM account_lockouts WHERE username = ?`, username)
}

func (s *Service) loadRoles(ctx context.Context, userID int64) ([]string, error) {
	rows, err := s.DB.QueryContext(ctx, `
        SELECT r.code
          FROM user_roles ur
          JOIN roles r ON r.id = ur.role_id
         WHERE ur.user_id = ?`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var code string
		if err := rows.Scan(&code); err != nil {
			return nil, err
		}
		out = append(out, code)
	}
	return out, rows.Err()
}
