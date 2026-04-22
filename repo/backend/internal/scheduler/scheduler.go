package scheduler

import (
	"context"
	"database/sql"
	"log"
	"os"
	"path/filepath"
	"time"

	"github.com/pharmaops/backend/internal/config"
	"github.com/pharmaops/backend/internal/crypto"
)

// Scheduler runs the in-process cron jobs the design requires. It tolerates
// job failures — each run is a best-effort transaction, errors are logged,
// and the next tick will retry.
type Scheduler struct {
	Cfg      *config.Config
	DB       *sql.DB
	Keystore *crypto.Keystore
}

func New(cfg *config.Config, db *sql.DB, ks *crypto.Keystore) *Scheduler {
	return &Scheduler{Cfg: cfg, DB: db, Keystore: ks}
}

func (s *Scheduler) Run(ctx context.Context) {
	interval := time.Duration(s.Cfg.Scheduler.TickSeconds) * time.Second
	if interval <= 0 {
		interval = 60 * time.Second
	}
	log.Printf("scheduler: starting (tick=%s)", interval)

	s.runOnce(ctx)
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			log.Printf("scheduler: stopping")
			return
		case <-t.C:
			s.runOnce(ctx)
		}
	}
}

func (s *Scheduler) runOnce(ctx context.Context) {
	s.run("qualifications:auto-deactivate", s.expireQualifications)(ctx)
	s.run("qualifications:expiring-soon", s.markExpiringSoon)(ctx)
	s.run("auth:purge-revoked-tokens", s.purgeRevokedTokens)(ctx)
	s.run("uploads:purge-stale-chunks", s.purgeStaleChunks)(ctx)
	s.run("uploads:purge-stale-sessions", s.purgeStaleSessions)(ctx)
	s.run("downloads:purge-stale-tokens", s.purgeStaleDownloadTokens)(ctx)
	s.run("cases:release-dedup-windows", s.releaseDedupWindows)(ctx)
	s.run("lockouts:purge-expired", s.purgeExpiredLockouts)(ctx)
}

func (s *Scheduler) run(name string, fn func(context.Context) error) func(context.Context) {
	return func(ctx context.Context) {
		if err := fn(ctx); err != nil {
			log.Printf("scheduler: %s failed: %v", name, err)
		}
	}
}

// expireQualifications flips active/expiring_soon rows whose expires_at has
// passed to 'expired' (Q9).
func (s *Scheduler) expireQualifications(ctx context.Context) error {
	_, err := s.DB.ExecContext(ctx,
		`UPDATE qualifications
            SET status = 'expired'
          WHERE status IN ('active','expiring_soon')
            AND expires_at < UTC_DATE()`)
	return err
}

// markExpiringSoon flips rows inside the reminder window to expiring_soon.
// The reminder window is configurable per institution (Q8); rows falling
// back within it after a renew also get relabeled.
func (s *Scheduler) markExpiringSoon(ctx context.Context) error {
	defaultDays := s.Cfg.Scheduler.ExpiryReminderWindowDays
	_, err := s.DB.ExecContext(ctx, `
        UPDATE qualifications q
          JOIN institutions i ON i.id = q.institution_id
             SET q.status = 'expiring_soon'
           WHERE q.status = 'active'
             AND q.expires_at >= UTC_DATE()
             AND q.expires_at < DATE_ADD(UTC_DATE(),
                                         INTERVAL IFNULL(i.reminder_window_days, ?) DAY)`,
		defaultDays)
	return err
}

func (s *Scheduler) purgeRevokedTokens(ctx context.Context) error {
	_, err := s.DB.ExecContext(ctx,
		`DELETE FROM revoked_tokens WHERE expires_at < UTC_TIMESTAMP(3)`)
	return err
}

func (s *Scheduler) purgeStaleSessions(ctx context.Context) error {
	_, err := s.DB.ExecContext(ctx,
		`UPDATE upload_sessions SET status = 'expired'
          WHERE status = 'in_progress' AND expires_at < UTC_TIMESTAMP(3)`)
	return err
}

func (s *Scheduler) purgeStaleChunks(ctx context.Context) error {
	rows, err := s.DB.QueryContext(ctx,
		`SELECT id FROM upload_sessions
          WHERE status IN ('expired','completed','canceled')
            AND (completed_at < UTC_TIMESTAMP(3) - INTERVAL 1 DAY
                 OR expires_at < UTC_TIMESTAMP(3) - INTERVAL 1 DAY)`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return err
		}
		dir := filepath.Join(s.Cfg.Storage.ChunksDir, id)
		_ = os.RemoveAll(dir)
	}
	return rows.Err()
}

func (s *Scheduler) purgeStaleDownloadTokens(ctx context.Context) error {
	_, err := s.DB.ExecContext(ctx,
		`DELETE FROM attachment_downloads WHERE expires_at < UTC_TIMESTAMP(3) - INTERVAL 1 DAY`)
	return err
}

func (s *Scheduler) releaseDedupWindows(ctx context.Context) error {
	// dedup_window_end is only meaningful until it expires; clearing it
	// keeps the UNIQUE index short and avoids surprising hits after a
	// legitimately separate resubmission.
	_, err := s.DB.ExecContext(ctx,
		`UPDATE cases SET dedup_window_end = NULL
          WHERE dedup_window_end IS NOT NULL
            AND dedup_window_end < UTC_TIMESTAMP(3) - INTERVAL 1 HOUR`)
	return err
}

func (s *Scheduler) purgeExpiredLockouts(ctx context.Context) error {
	_, err := s.DB.ExecContext(ctx,
		`DELETE FROM account_lockouts WHERE locked_until < UTC_TIMESTAMP(3)`)
	return err
}
