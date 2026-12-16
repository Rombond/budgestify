package store

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
)

// VAPIDKeys is the server's VAPID key pair (base64url, unpadded). The private key is never logged.
type VAPIDKeys struct {
	Public, Private string
}

// VAPIDKeys reads the stored key pair, or stores generate()'s when none is stored yet (once, in one write
// transaction, so concurrent starts agree).
func (s *Store) VAPIDKeys(ctx context.Context, now int64, generate func() (VAPIDKeys, error)) (VAPIDKeys, error) {
	var k VAPIDKeys
	err := s.inWrite(ctx, func(tx *sql.Tx) error {
		err := tx.QueryRowContext(ctx, `SELECT public_key, private_key FROM push_vapid WHERE id = 1`).Scan(&k.Public, &k.Private)
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if k, err = generate(); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO push_vapid (id, public_key, private_key, created_at) VALUES (1, ?, ?, ?)`,
			k.Public, k.Private, now)
		return err
	})
	return k, err
}

func (s *Store) inWrite(ctx context.Context, fn func(*sql.Tx) error) error {
	tx, err := s.write.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if err := fn(tx); err != nil {
		_ = tx.Rollback()
		return err
	}
	return tx.Commit()
}

// PushSubscription is a row of push_subscriptions. SessionID is the session that last enabled it ("" once
// that session is gone); Locale "" on a refresh keeps the stored one.
type PushSubscription struct {
	ID, UserID, Endpoint, EndpointHash, P256dh, Auth, Locale, SessionID string
	Failures                                                            int
	LastSuccessAt, CreatedAt, UpdatedAt                                 int64
}

// ErrTooMany is returned when a per-User cap is reached.
var ErrTooMany = errors.New("too many")

// PutPushSubscription stores a subscription for p.UserID in p.SessionID.
//   - refreshOnly: the endpoint must already be p.UserID's (ErrNotFound otherwise); its keys, locale and session
//     are updated.
//   - otherwise it is inserted, or refreshed when already the User's, or moved from another User only when
//     p256dh and auth match the stored ones (ErrConflict otherwise).
//
// A User already at max subscriptions (this endpoint not counted) gets ErrTooMany.
func (s *Store) PutPushSubscription(ctx context.Context, p PushSubscription, max int, refreshOnly bool) error {
	return s.inWrite(ctx, func(tx *sql.Tx) error {
		var owner, p256dh, auth string
		err := tx.QueryRowContext(ctx, `SELECT user_id, p256dh, auth FROM push_subscriptions WHERE endpoint_hash = ?`,
			p.EndpointHash).Scan(&owner, &p256dh, &auth)
		exists := err == nil
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		switch {
		case refreshOnly && owner != p.UserID:
			return ErrNotFound
		case exists && owner != p.UserID && (p256dh != p.P256dh || auth != p.Auth):
			return ErrConflict
		}
		var n int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM push_subscriptions WHERE user_id = ? AND endpoint_hash <> ?`,
			p.UserID, p.EndpointHash).Scan(&n); err != nil {
			return err
		}
		if n >= max {
			return ErrTooMany
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO push_subscriptions (id, user_id, endpoint, endpoint_hash, p256dh, auth,
			locale, session_id, failures, last_success_at, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, 0, 0, ?, ?)
			ON CONFLICT (endpoint_hash) DO UPDATE SET user_id = excluded.user_id, p256dh = excluded.p256dh,
			auth = excluded.auth, locale = CASE WHEN ? = '' THEN push_subscriptions.locale ELSE excluded.locale END,
			session_id = excluded.session_id, updated_at = excluded.updated_at`, p.ID, p.UserID, p.Endpoint,
			p.EndpointHash, p.P256dh, p.Auth, cmp.Or(p.Locale, "en"), nullable(p.SessionID), p.CreatedAt, p.UpdatedAt,
			p.Locale)
		return err
	})
}

// DeleteSessionPushSubscriptions removes the subscriptions a session enabled (explicit logout).
func (s *Store) DeleteSessionPushSubscriptions(ctx context.Context, sessionID string) error {
	_, err := s.write.ExecContext(ctx, `DELETE FROM push_subscriptions WHERE session_id = ?`, sessionID)
	return err
}

// DeletePushSubscription removes a User's subscription by endpoint hash (userID "" for any User: the push
// service said it is gone).
func (s *Store) DeletePushSubscription(ctx context.Context, userID, endpointHash string) error {
	q, args := `DELETE FROM push_subscriptions WHERE endpoint_hash = ?`, []any{endpointHash}
	if userID != "" {
		q, args = q+` AND user_id = ?`, append(args, userID)
	}
	_, err := s.write.ExecContext(ctx, q, args...)
	return err
}

// PushSent records a send: success resets the failure count; a failure increments it.
func (s *Store) PushSent(ctx context.Context, id string, ok bool, now int64) error {
	q := `UPDATE push_subscriptions SET failures = failures + 1 WHERE id = ?`
	args := []any{id}
	if ok {
		q, args = `UPDATE push_subscriptions SET failures = 0, last_success_at = ? WHERE id = ?`, []any{now, id}
	}
	_, err := s.write.ExecContext(ctx, q, args...)
	return err
}

// DropFailingPushSubscriptions deletes subscriptions with at least maxFailures consecutive failures and either
// a last success before successBefore, or no success ever and a creation before createdBefore.
func (s *Store) DropFailingPushSubscriptions(ctx context.Context, maxFailures int, successBefore, createdBefore int64) error {
	_, err := s.write.ExecContext(ctx, `DELETE FROM push_subscriptions WHERE failures >= ? AND (
		(last_success_at > 0 AND last_success_at < ?) OR (last_success_at = 0 AND created_at < ?))`,
		maxFailures, successBefore, createdBefore)
	return err
}

// PushSubscriptions lists a User's subscriptions (userID "" for every User's), by User then creation.
func (s *Store) PushSubscriptions(ctx context.Context, userID string) ([]PushSubscription, error) {
	q, args := `SELECT id, user_id, endpoint, endpoint_hash, p256dh, auth, locale, session_id, failures,
		last_success_at, created_at, updated_at FROM push_subscriptions`, []any{}
	if userID != "" {
		q, args = q+` WHERE user_id = ?`, append(args, userID)
	}
	rows, err := s.read.QueryContext(ctx, q+` ORDER BY user_id, created_at, id`, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []PushSubscription
	for rows.Next() {
		var p PushSubscription
		var session sql.NullString
		if err := rows.Scan(&p.ID, &p.UserID, &p.Endpoint, &p.EndpointHash, &p.P256dh, &p.Auth, &p.Locale,
			&session, &p.Failures, &p.LastSuccessAt, &p.CreatedAt, &p.UpdatedAt); err != nil {
			return nil, err
		}
		p.SessionID = session.String
		out = append(out, p)
	}
	return out, rows.Err()
}

// NotificationPrefs is a User's alert preferences.
type NotificationPrefs struct {
	DueItems, CapOver, Coherence bool
	CapNear                      bool // a Cap at 80 %
	Connections                  bool // a Bank connection needs its User
	MutedHouseholds              []string
}

// NotificationPrefs reads a User's preferences (every kind on when none are stored).
func (s *Store) NotificationPrefs(ctx context.Context, userID string) (NotificationPrefs, error) {
	p := NotificationPrefs{DueItems: true, CapOver: true, Coherence: true, Connections: true, CapNear: true, MutedHouseholds: []string{}}
	err := s.read.QueryRowContext(ctx, `SELECT due_items, cap_over, coherence, connections, cap_near FROM notification_prefs WHERE user_id = ?`,
		userID).Scan(&p.DueItems, &p.CapOver, &p.Coherence, &p.Connections, &p.CapNear)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return p, err
	}
	rows, err := s.read.QueryContext(ctx, `SELECT household_id FROM notification_muted_households WHERE user_id = ?
		ORDER BY household_id`, userID)
	if err != nil {
		return p, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var h string
		if err := rows.Scan(&h); err != nil {
			return p, err
		}
		p.MutedHouseholds = append(p.MutedHouseholds, h)
	}
	return p, rows.Err()
}

// PutNotificationPrefs replaces a User's preferences.
func (s *Store) PutNotificationPrefs(ctx context.Context, userID string, p NotificationPrefs, now int64) error {
	return s.inWrite(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `INSERT INTO notification_prefs (user_id, due_items, cap_over, coherence, connections, cap_near, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?) ON CONFLICT (user_id) DO UPDATE SET due_items = excluded.due_items,
			cap_over = excluded.cap_over, coherence = excluded.coherence, connections = excluded.connections, cap_near = excluded.cap_near, updated_at = excluded.updated_at`,
			userID, p.DueItems, p.CapOver, p.Coherence, p.Connections, p.CapNear, now); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM notification_muted_households WHERE user_id = ?`, userID); err != nil {
			return err
		}
		for _, h := range p.MutedHouseholds {
			if _, err := tx.ExecContext(ctx, `INSERT INTO notification_muted_households (user_id, household_id) VALUES (?, ?)`,
				userID, h); err != nil {
				return err
			}
		}
		return nil
	})
}

// SentAlertKeys is the subset of keys already sent to a User.
func (s *Store) SentAlertKeys(ctx context.Context, userID string) (map[string]bool, error) {
	rows, err := s.read.QueryContext(ctx, `SELECT alert_key FROM sent_alerts WHERE user_id = ?`, userID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := map[string]bool{}
	for rows.Next() {
		var k string
		if err := rows.Scan(&k); err != nil {
			return nil, err
		}
		out[k] = true
	}
	return out, rows.Err()
}

// MarkAlertSent records an alert as sent; false when it already was (another sweep won).
func (s *Store) MarkAlertSent(ctx context.Context, userID, key string, now int64) (bool, error) {
	r, err := s.write.ExecContext(ctx, `INSERT INTO sent_alerts (user_id, alert_key, sent_at) VALUES (?, ?, ?)
		ON CONFLICT (user_id, alert_key) DO NOTHING`, userID, key, now)
	if err != nil {
		return false, err
	}
	n, err := r.RowsAffected()
	return n == 1, err
}

// PurgeSentAlerts forgets alerts sent before before.
func (s *Store) PurgeSentAlerts(ctx context.Context, before int64) error {
	_, err := s.write.ExecContext(ctx, `DELETE FROM sent_alerts WHERE sent_at < ?`, before)
	return err
}
