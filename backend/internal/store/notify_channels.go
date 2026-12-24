package store

import (
	"context"
	"database/sql"
	"errors"
)

// NotificationChannel is a row of notification_channels. Secret is sealed (never the plain token); Target is the
// ntfy topic or the Telegram chat id.
type NotificationChannel struct {
	ID, UserID, Kind, Name            string
	Enabled                           bool
	ServerURL, Target, Secret, Locale string
	Failures                          int
	LastSuccessAt                     int64
	LastError                         string
	CreatedAt, UpdatedAt              int64
	SessionID                         string // written only: the session that adds or changes it
}

// ChannelSessionsEnded is the last_error of a channel that endSessions turned off.
const ChannelSessionsEnded = "sessions ended"

const channelCols = `id, user_id, kind, name, enabled, server_url, target, secret, locale, failures, last_success_at,
	last_error, created_at, updated_at`

func scanChannel(sc interface{ Scan(...any) error }) (NotificationChannel, error) {
	var c NotificationChannel
	err := sc.Scan(&c.ID, &c.UserID, &c.Kind, &c.Name, &c.Enabled, &c.ServerURL, &c.Target, &c.Secret, &c.Locale,
		&c.Failures, &c.LastSuccessAt, &c.LastError, &c.CreatedAt, &c.UpdatedAt)
	return c, err
}

// InsertNotificationChannel stores c; ErrTooMany when its User already has max channels.
func (s *Store) InsertNotificationChannel(ctx context.Context, c NotificationChannel, max int) error {
	return s.inWrite(ctx, func(tx *sql.Tx) error {
		var n int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM notification_channels WHERE user_id = ?`, c.UserID).Scan(&n); err != nil {
			return err
		}
		if n >= max {
			return ErrTooMany
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO notification_channels (`+channelCols+`, session_id) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 0, 0, '', ?, ?, ?)`,
			c.ID, c.UserID, c.Kind, c.Name, c.Enabled, c.ServerURL, c.Target, c.Secret, c.Locale, c.CreatedAt, c.UpdatedAt, nullable(c.SessionID))
		return err
	})
}

// UpdateNotificationChannel replaces the editable fields of a User's channel (ErrNotFound for another's) and
// resets its failure state.
func (s *Store) UpdateNotificationChannel(ctx context.Context, c NotificationChannel) error {
	r, err := s.write.ExecContext(ctx, `UPDATE notification_channels SET name = ?, enabled = ?, server_url = ?,
		target = ?, secret = ?, locale = ?, failures = 0, last_error = '', updated_at = ?, session_id = ? WHERE id = ? AND user_id = ?`,
		c.Name, c.Enabled, c.ServerURL, c.Target, c.Secret, c.Locale, c.UpdatedAt, nullable(c.SessionID), c.ID, c.UserID)
	if err != nil {
		return err
	}
	if n, _ := r.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// SetNotificationChannelSecret re-seals a secret (key rotation).
func (s *Store) SetNotificationChannelSecret(ctx context.Context, id, sealed string) error {
	_, err := s.write.ExecContext(ctx, `UPDATE notification_channels SET secret = ? WHERE id = ?`, sealed, id)
	return err
}

// DeleteNotificationChannel removes a User's channel (ErrNotFound for another's).
func (s *Store) DeleteNotificationChannel(ctx context.Context, userID, id string) error {
	r, err := s.write.ExecContext(ctx, `DELETE FROM notification_channels WHERE id = ? AND user_id = ?`, id, userID)
	if err != nil {
		return err
	}
	if n, _ := r.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// NotificationChannel reads one of a User's channels (ErrNotFound otherwise).
func (s *Store) NotificationChannel(ctx context.Context, userID, id string) (NotificationChannel, error) {
	c, err := scanChannel(s.read.QueryRowContext(ctx, `SELECT `+channelCols+` FROM notification_channels
		WHERE id = ? AND user_id = ?`, id, userID))
	if errors.Is(err, sql.ErrNoRows) {
		return c, ErrNotFound
	}
	return c, err
}

// NotificationChannels lists a User's channels (userID "" for every User's), by User then creation.
func (s *Store) NotificationChannels(ctx context.Context, userID string) ([]NotificationChannel, error) {
	q, args := `SELECT `+channelCols+` FROM notification_channels`, []any{}
	if userID != "" {
		q, args = q+` WHERE user_id = ?`, append(args, userID)
	}
	rows, err := s.read.QueryContext(ctx, q+` ORDER BY user_id, created_at, id`, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []NotificationChannel
	for rows.Next() {
		c, err := scanChannel(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// NotificationChannelSent records a send: success clears the error; a failure counts and keeps its short code.
func (s *Store) NotificationChannelSent(ctx context.Context, id string, errCode string, now int64) error {
	q, args := `UPDATE notification_channels SET failures = 0, last_error = '', last_success_at = ? WHERE id = ?`, []any{now, id}
	if errCode != "" {
		q, args = `UPDATE notification_channels SET failures = failures + 1, last_error = ? WHERE id = ?`, []any{errCode, id}
	}
	_, err := s.write.ExecContext(ctx, q, args...)
	return err
}

// PushDevice is a row of push_devices: a native app device token for the Push relay.
type PushDevice struct {
	ID, UserID, Platform, Token, TokenHash, Locale, SessionID string
	Failures                                                  int
	LastSuccessAt, CreatedAt, UpdatedAt                       int64
	Sandbox                                                   bool // Apple's sandbox push service
}

// PutPushDevice stores d, or refreshes it when its token is already registered (moving it to d.UserID: the
// holder of the token is the device). ErrTooMany when d.UserID already has max other devices.
func (s *Store) PutPushDevice(ctx context.Context, d PushDevice, max int) error {
	return s.inWrite(ctx, func(tx *sql.Tx) error {
		var n int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM push_devices WHERE user_id = ? AND token_hash <> ?`,
			d.UserID, d.TokenHash).Scan(&n); err != nil {
			return err
		}
		if n >= max {
			return ErrTooMany
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO push_devices (id, user_id, platform, token, token_hash, locale,
			session_id, failures, last_success_at, created_at, updated_at, sandbox) VALUES (?, ?, ?, ?, ?, ?, ?, 0, 0, ?, ?, ?)
			ON CONFLICT (token_hash) DO UPDATE SET user_id = excluded.user_id, platform = excluded.platform,
			locale = excluded.locale, session_id = excluded.session_id, failures = 0, updated_at = excluded.updated_at,
			sandbox = excluded.sandbox`,
			d.ID, d.UserID, d.Platform, d.Token, d.TokenHash, d.Locale, nullable(d.SessionID), d.CreatedAt, d.UpdatedAt, d.Sandbox)
		return err
	})
}

// DeletePushDevice removes a device by token hash (userID "" for any User: the relay said it is gone).
func (s *Store) DeletePushDevice(ctx context.Context, userID, tokenHash string) error {
	q, args := `DELETE FROM push_devices WHERE token_hash = ?`, []any{tokenHash}
	if userID != "" {
		q, args = q+` AND user_id = ?`, append(args, userID)
	}
	_, err := s.write.ExecContext(ctx, q, args...)
	return err
}

// PushDevices lists a User's devices (userID "" for every User's), by User then creation.
func (s *Store) PushDevices(ctx context.Context, userID string) ([]PushDevice, error) {
	q, args := `SELECT id, user_id, platform, token, token_hash, locale, session_id, failures, last_success_at,
		created_at, updated_at, sandbox FROM push_devices`, []any{}
	if userID != "" {
		q, args = q+` WHERE user_id = ?`, append(args, userID)
	}
	rows, err := s.read.QueryContext(ctx, q+` ORDER BY user_id, created_at, id`, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []PushDevice
	for rows.Next() {
		var d PushDevice
		var session sql.NullString
		if err := rows.Scan(&d.ID, &d.UserID, &d.Platform, &d.Token, &d.TokenHash, &d.Locale, &session, &d.Failures,
			&d.LastSuccessAt, &d.CreatedAt, &d.UpdatedAt, &d.Sandbox); err != nil {
			return nil, err
		}
		d.SessionID = session.String
		out = append(out, d)
	}
	return out, rows.Err()
}

// HasNotificationSecrets reports whether any channel holds a sealed secret (the sealing key must then exist).
func (s *Store) HasNotificationSecrets(ctx context.Context) (bool, error) {
	var n int
	err := s.read.QueryRowContext(ctx, `SELECT count(*) FROM notification_channels WHERE secret <> ''`).Scan(&n)
	return n > 0, err
}

// PushDeviceSucceeded records an accepted relay send: the failure count resets.
func (s *Store) PushDeviceSucceeded(ctx context.Context, id string, now int64) error {
	_, err := s.write.ExecContext(ctx, `UPDATE push_devices SET failures = 0, last_success_at = ? WHERE id = ?`, now, id)
	return err
}

// PushDeviceFailed counts one device-specific failed send (never relay-wide trouble).
func (s *Store) PushDeviceFailed(ctx context.Context, id string) error {
	_, err := s.write.ExecContext(ctx, `UPDATE push_devices SET failures = failures + 1 WHERE id = ?`, id)
	return err
}

// DropFailingPushDevices deletes devices with at least maxFailures counted failures and either a last success
// before successBefore, or no success ever and a creation before createdBefore.
func (s *Store) DropFailingPushDevices(ctx context.Context, maxFailures int, successBefore, createdBefore int64) error {
	_, err := s.write.ExecContext(ctx, `DELETE FROM push_devices WHERE failures >= ? AND (
		(last_success_at > 0 AND last_success_at < ?) OR (last_success_at = 0 AND created_at < ?))`,
		maxFailures, successBefore, createdBefore)
	return err
}

// DeleteSessionPushDevices removes the devices a session registered (explicit logout).
func (s *Store) DeleteSessionPushDevices(ctx context.Context, sessionID string) error {
	_, err := s.write.ExecContext(ctx, `DELETE FROM push_devices WHERE session_id = ?`, sessionID)
	return err
}

// DisabledUsers is the set of disabled Users: no alert is computed for them.
func (s *Store) DisabledUsers(ctx context.Context) (map[string]bool, error) {
	rows, err := s.read.QueryContext(ctx, `SELECT id FROM users WHERE disabled_at IS NOT NULL`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := map[string]bool{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = true
	}
	return out, rows.Err()
}
