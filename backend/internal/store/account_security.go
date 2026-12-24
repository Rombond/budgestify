package store

import (
	"context"
	"database/sql"
	"errors"
)

// endSessions deletes a User's sessions in tx, with the push subscriptions and devices they enabled (ADR 0007, 0009):
// only the session of hash only, or every one but keep. Without only, the subscriptions and devices of sessions already
// gone are deleted too. The same channels (ntfy, Telegram) are turned off, not deleted: a User may have typed them long ago.
func endSessions(ctx context.Context, tx *sql.Tx, userID, only, keep string) error {
	cond, arg := `<> ?`, keep
	if only != "" {
		cond, arg = `= ?`, only
	}
	if only == "" { // nor does a native app's login that is about to finish
		if _, err := tx.ExecContext(ctx, `DELETE FROM app_login_codes WHERE user_id = ?`, userID); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE notification_channels SET enabled = ?, last_error = ? WHERE enabled = ? AND user_id = ?
		AND COALESCE(session_id, '') `+cond, false, ChannelSessionsEnded, true, userID, arg); err != nil {
		return err
	}
	for _, q := range []string{
		`DELETE FROM push_devices WHERE user_id = ? AND COALESCE(session_id, '') ` + cond,
		`DELETE FROM push_subscriptions WHERE user_id = ? AND COALESCE(session_id, '') ` + cond,
		`DELETE FROM sessions WHERE user_id = ? AND token_hash ` + cond,
	} {
		if _, err := tx.ExecContext(ctx, q, userID, arg); err != nil {
			return err
		}
	}
	return nil
}

// EndSession ends one session of a User; EndOtherSessions every one but keep ("" for all).
func (s *Store) EndSession(ctx context.Context, userID, tokenHash string) error {
	return s.inTx(ctx, func(tx *sql.Tx) error { return endSessions(ctx, tx, userID, tokenHash, "") })
}

// EndOtherSessions ends every session of a User but keep ("" for all).
func (s *Store) EndOtherSessions(ctx context.Context, userID, keep string) error {
	return s.inTx(ctx, func(tx *sql.Tx) error { return endSessions(ctx, tx, userID, "", keep) })
}

// Sessions lists a User's sessions, latest used first.
func (s *Store) Sessions(ctx context.Context, userID string) ([]Session, error) {
	rows, err := s.read.QueryContext(ctx, `SELECT token_hash, user_id, created_at, last_seen_at, expires_at, user_agent, device_name
		FROM sessions WHERE user_id = ? ORDER BY last_seen_at DESC, created_at DESC, token_hash`, userID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []Session
	for rows.Next() {
		var x Session
		if err := rows.Scan(&x.TokenHash, &x.UserID, &x.CreatedAt, &x.LastSeenAt, &x.ExpiresAt, &x.UserAgent, &x.DeviceName); err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

func setPassword(ctx context.Context, tx *sql.Tx, userID, hash, keep string, now int64) error {
	if err := affected(tx.ExecContext(ctx, `UPDATE users SET password_hash = ?, updated_at = ? WHERE id = ?`, hash, now, userID)); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM password_resets WHERE user_id = ?`, userID); err != nil {
		return err
	}
	return endSessions(ctx, tx, userID, "", keep)
}

// SetPassword changes a User's password, ends every other session than keep and voids their reset links.
func (s *Store) SetPassword(ctx context.Context, userID, hash, keep string, now int64) error {
	return s.inTx(ctx, func(tx *sql.Tx) error { return setPassword(ctx, tx, userID, hash, keep, now) })
}

// RecoverUser gives a User back to their owner: a new password, enabled, every session ended and every identity unlinked.
func (s *Store) RecoverUser(ctx context.Context, userID, hash string, now int64) error {
	return s.inTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `UPDATE users SET disabled_at = NULL WHERE id = ?`, userID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM identities WHERE user_id = ?`, userID); err != nil {
			return err
		}
		return setPassword(ctx, tx, userID, hash, "", now)
	})
}

// CreatePasswordReset stores a reset link, replacing the User's previous ones.
func (s *Store) CreatePasswordReset(ctx context.Context, userID, tokenHash string, expiresAt int64) error {
	return s.inTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM password_resets WHERE user_id = ?`, userID); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO password_resets (token_hash, user_id, expires_at) VALUES (?, ?, ?)`, tokenHash, userID, expiresAt)
		return err
	})
}

// PasswordResetUser is the User of a live reset link (ErrNotFound otherwise, or when they are disabled).
func (s *Store) PasswordResetUser(ctx context.Context, tokenHash string, now int64) (User, error) {
	return scanUser(s.read.QueryRowContext(ctx, `SELECT `+userColsU+` FROM users u JOIN password_resets r ON r.user_id = u.id
		WHERE r.token_hash = ? AND r.expires_at > ? AND u.disabled_at IS NULL`, tokenHash, now))
}

// UsePasswordReset sets the password of a live reset link's User, once, and ends all their sessions.
func (s *Store) UsePasswordReset(ctx context.Context, tokenHash, hash string, now int64) error {
	return s.inTx(ctx, func(tx *sql.Tx) error {
		var user string
		err := tx.QueryRowContext(ctx, `SELECT user_id FROM password_resets WHERE token_hash = ? AND expires_at > ?`, tokenHash, now).Scan(&user)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		return setPassword(ctx, tx, user, hash, "", now)
	})
}

// SetUserDisabled disables a User and ends all their sessions, or enables them again.
func (s *Store) SetUserDisabled(ctx context.Context, userID string, disabled bool, now int64) (User, error) {
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		at := any(nil)
		if disabled {
			at = now
		}
		if err := affected(tx.ExecContext(ctx, `UPDATE users SET disabled_at = ?, updated_at = ? WHERE id = ?`, at, now, userID)); err != nil {
			return err
		}
		if !disabled {
			return nil
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM password_resets WHERE user_id = ?`, userID); err != nil {
			return err
		}
		return endSessions(ctx, tx, userID, "", "")
	})
	if err != nil {
		return User{}, err
	}
	return scanUser(s.read.QueryRowContext(ctx, `SELECT `+userCols+` FROM users WHERE id = ?`, userID))
}

// SetProfile changes a User's display name, language, and personal currency and time zone ("" for the default).
func (s *Store) SetProfile(ctx context.Context, userID, displayName, locale, currency, timezone string, now int64) (User, error) {
	if err := affected(s.write.ExecContext(ctx, `UPDATE users SET display_name = ?, locale = ?, currency = ?, timezone = ?,
		updated_at = ? WHERE id = ?`, displayName, locale, nullable(currency), nullable(timezone), now, userID)); err != nil {
		return User{}, err
	}
	return scanUser(s.read.QueryRowContext(ctx, `SELECT `+userCols+` FROM users WHERE id = ?`, userID))
}
