package storage

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// The caller serializes updates per session. Empty ciphertext is a short-lived
// replay marker. Neither the original envelope nor the release key is retained
// once a message is cancelled or processed.
func (s *Store) NativeSchedule(ctx context.Context, instance, ref string) (payload string, finished bool, err error) {
	var sealed string
	err = s.db.QueryRowContext(ctx, `SELECT sealed FROM native_schedules WHERE instance_id=? AND ref=? AND expires_at>?`, instance, ref, time.Now().Unix()).Scan(&sealed)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil || sealed == "" {
		return "", err == nil, err
	}
	payload, err = s.decryptInstanceSecret(instance, "schedule-"+ref, sealed)
	return payload, false, err
}

func (s *Store) SaveNativeSchedule(ctx context.Context, instance, ref, messageRef, payload string, until time.Time) error {
	var sealed string
	if payload != "" {
		var err error
		sealed, err = s.encryptInstanceSecret(instance, "schedule-"+ref, payload)
		if err != nil {
			return err
		}
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO native_schedules(instance_id,ref,message_ref,sealed,expires_at)
VALUES(?,?,?,?,?) ON CONFLICT(instance_id,ref) DO UPDATE SET
message_ref=excluded.message_ref,sealed=excluded.sealed,expires_at=excluded.expires_at`, instance, ref, messageRef, sealed, until.Unix())
	return err
}

func (s *Store) CancelNativeSchedule(ctx context.Context, instance, messageRef string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// Record cancellation even if its envelope has not arrived yet.
	until := time.Now().Add(30 * 24 * time.Hour).Unix()
	if _, err = tx.ExecContext(ctx, `INSERT OR IGNORE INTO native_schedules(instance_id,ref,message_ref,sealed,expires_at) VALUES(?,?,?,'',?)`, instance, messageRef, messageRef, until); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE native_schedules SET sealed='', expires_at=max(expires_at,?) WHERE instance_id=? AND message_ref=?`, until, instance, messageRef); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) PruneNativeSchedules(ctx context.Context, now time.Time) error {
	_, err := s.db.ExecContext(ctx, "DELETE FROM native_schedules WHERE expires_at<=?", now.Unix())
	return err
}
