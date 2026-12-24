package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
)

// Errors the auth methods return for expected conditions.
var (
	ErrNotFound           = errors.New("not found")
	ErrLoginTaken         = errors.New("login taken")
	ErrInvitationRequired = errors.New("invitation required")
	ErrInvitationInvalid  = errors.New("invitation invalid")
	ErrLastLogin          = errors.New("the only way to log in")
)

// User is a row of users. PasswordHash is "" for an OIDC-only user.
type User struct {
	ID           string
	Login        string
	DisplayName  string
	PasswordHash string
	Locale       string
	IsAdmin      bool
	CreatedAt    int64
	UpdatedAt    int64
	DisabledAt   int64 // 0: can log in
	// Currency and Timezone are the personal tree's; "" for the default (see ledger.PersonalDefaults).
	Currency, Timezone string
}

// NewUser is what CreateUser needs. ID and timestamps are set by the caller.
type NewUser struct {
	User
	// InvitationHash is the SHA-256 of an invitation token, "" for none.
	InvitationHash string
	// SkipInvitation lets a user in without an invitation (OIDC auto-create).
	SkipInvitation bool
	// Identity links an OIDC subject to the new user in the same transaction (zero: none).
	Identity Identity
	// OnCreate, if set, runs in the same transaction once the user is inserted (the ledger seeds the User's
	// personal categories).
	OnCreate func(ctx context.Context, l Ledger, u User) error
}

// Identity links an OIDC issuer and subject to a user. Name is what the provider calls it, for the User to recognise it.
type Identity struct {
	ID, Issuer, Subject, Name string
	CreatedAt                 int64 // set when read
}

// LoginKey is the case-insensitive form of a login, the one uniqueness applies to.
func LoginKey(login string) string { return strings.ToLower(login) }

const (
	userCols = `id, login, display_name, COALESCE(password_hash, ''), locale, is_admin, created_at, updated_at, COALESCE(disabled_at, 0),
		COALESCE(currency, ''), COALESCE(timezone, '')`
	userColsU = `u.id, u.login, u.display_name, COALESCE(u.password_hash, ''), u.locale, u.is_admin, u.created_at, u.updated_at, COALESCE(u.disabled_at, 0),
		COALESCE(u.currency, ''), COALESCE(u.timezone, '')`
)

func scanUser(row interface{ Scan(...any) error }) (User, error) {
	var u User
	err := row.Scan(&u.ID, &u.Login, &u.DisplayName, &u.PasswordHash, &u.Locale, &u.IsAdmin, &u.CreatedAt, &u.UpdatedAt, &u.DisabledAt, &u.Currency, &u.Timezone)
	if errors.Is(err, sql.ErrNoRows) {
		return u, ErrNotFound
	}
	return u, err
}

// Users lists every user, oldest first.
func (s *Store) Users(ctx context.Context) ([]User, error) {
	rows, err := s.read.QueryContext(ctx, `SELECT `+userCols+` FROM users ORDER BY created_at, id`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []User
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

// CountUsers is the number of users.
func (s *Store) CountUsers(ctx context.Context) (int, error) {
	var n int
	err := s.read.QueryRowContext(ctx, `SELECT count(*) FROM users`).Scan(&n)
	return n, err
}

// CreateUser inserts a user, atomically with the registration rule: on an empty server the user becomes admin
// and needs no invitation; otherwise it needs a pending invitation (marked used here) unless SkipInvitation.
// IsAdmin is set by this rule, never by the caller. Returns the stored user.
func (s *Store) CreateUser(ctx context.Context, n NewUser) (User, error) {
	u := n.User
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		var count int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM users`).Scan(&count); err != nil {
			return err
		}
		u.IsAdmin = count == 0
		// the invitation first: without a valid one, nothing is learnt about which logins exist
		if count > 0 && !n.SkipInvitation {
			if n.InvitationHash == "" {
				return ErrInvitationRequired
			}
			res, err := tx.ExecContext(ctx, `UPDATE invitations SET used_at = ?, used_by = NULL WHERE token_hash = ?
				AND used_at IS NULL AND revoked_at IS NULL AND expires_at > ?`, u.CreatedAt, n.InvitationHash, u.CreatedAt)
			if err != nil {
				return err
			}
			if k, err := res.RowsAffected(); err != nil || k != 1 {
				return errors.Join(ErrInvitationInvalid, err)
			}
		}
		var taken int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM users WHERE login_key = ?`, LoginKey(u.Login)).Scan(&taken); err != nil {
			return err
		}
		if taken > 0 {
			return ErrLoginTaken
		}
		var hash any
		if u.PasswordHash != "" {
			hash = u.PasswordHash
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO users (id, login, login_key, display_name, password_hash, locale,
			is_admin, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`, u.ID, u.Login, LoginKey(u.Login),
			u.DisplayName, hash, u.Locale, u.IsAdmin, u.CreatedAt, u.UpdatedAt); err != nil {
			return err
		}
		if count > 0 && !n.SkipInvitation {
			if _, err := tx.ExecContext(ctx, `UPDATE invitations SET used_by = ? WHERE token_hash = ?`, u.ID, n.InvitationHash); err != nil {
				return err
			}
		}
		if n.Identity.Subject != "" {
			if err := insertIdentity(ctx, tx, u.ID, n.Identity, u.CreatedAt); err != nil {
				return err
			}
		}
		if n.OnCreate != nil {
			return n.OnCreate(ctx, Ledger{q: tx}, u)
		}
		return nil
	})
	return u, err
}

func insertIdentity(ctx context.Context, tx *sql.Tx, userID string, id Identity, now int64) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO identities (id, user_id, issuer, subject, name, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
		id.ID, userID, id.Issuer, id.Subject, id.Name, now)
	return err
}

// InvitationCheck reports whether registering now needs an invitation and, if so, whether invitationHash is a
// pending one. A cheap pre-check (no write) so callers can refuse before expensive work; CreateUser re-checks
// atomically.
func (s *Store) InvitationCheck(ctx context.Context, invitationHash string, now int64) error {
	n, err := s.CountUsers(ctx)
	if err != nil || n == 0 {
		return err
	}
	if invitationHash == "" {
		return ErrInvitationRequired
	}
	var k int
	if err := s.read.QueryRowContext(ctx, `SELECT count(*) FROM invitations WHERE token_hash = ? AND used_at IS NULL
		AND revoked_at IS NULL AND expires_at > ?`, invitationHash, now).Scan(&k); err != nil {
		return err
	}
	if k == 0 {
		return ErrInvitationInvalid
	}
	return nil
}

// Purge deletes expired sessions (absolute, or idle since before idleBefore, appIdleBefore for App sessions), expired
// OIDC flows and app login codes, and invitations that expired or were revoked before keepUntil (used ones are kept).
func (s *Store) Purge(ctx context.Context, now, idleBefore, appIdleBefore, keepUntil int64) error {
	return s.inTx(ctx, func(tx *sql.Tx) error {
		for _, q := range []struct {
			sql  string
			args []any
		}{
			{`DELETE FROM sessions WHERE expires_at <= ? OR (device_name = '' AND last_seen_at <= ?) OR last_seen_at <= ?`,
				[]any{now, idleBefore, appIdleBefore}},
			{`DELETE FROM app_login_codes WHERE expires_at <= ?`, []any{now}},
			{`DELETE FROM password_resets WHERE expires_at <= ?`, []any{now}},
			{`DELETE FROM oidc_flows WHERE expires_at <= ?`, []any{now}},
			{`DELETE FROM invitations WHERE used_at IS NULL AND (expires_at <= ? OR revoked_at <= ?)`, []any{keepUntil, keepUntil}},
		} {
			if _, err := tx.ExecContext(ctx, q.sql, q.args...); err != nil {
				return err
			}
		}
		return nil
	})
}

// LinkIdentity links an OIDC subject to an existing user.
func (s *Store) LinkIdentity(ctx context.Context, userID string, id Identity, now int64) error {
	return s.inTx(ctx, func(tx *sql.Tx) error { return insertIdentity(ctx, tx, userID, id, now) })
}

// UserByLogin finds a user by login, ignoring case.
func (s *Store) UserByLogin(ctx context.Context, login string) (User, error) {
	return scanUser(s.read.QueryRowContext(ctx, `SELECT `+userCols+` FROM users WHERE login_key = ?`, LoginKey(login)))
}

// UserByIdentity finds the user linked to an OIDC issuer and subject.
func (s *Store) UserByIdentity(ctx context.Context, issuer, subject string) (User, error) {
	return scanUser(s.read.QueryRowContext(ctx, `SELECT `+userColsU+` FROM users u JOIN identities i
		ON i.user_id = u.id WHERE i.issuer = ? AND i.subject = ?`, issuer, subject))
}

// NameIdentity keeps the name of an identity as the provider last gave it.
func (s *Store) NameIdentity(ctx context.Context, id Identity) error {
	_, err := s.write.ExecContext(ctx, `UPDATE identities SET name = ? WHERE issuer = ? AND subject = ? AND name <> ?`,
		id.Name, id.Issuer, id.Subject, id.Name)
	return err
}

// Identities lists a User's identities, oldest first.
func (s *Store) Identities(ctx context.Context, userID string) ([]Identity, error) {
	rows, err := s.read.QueryContext(ctx, `SELECT id, issuer, subject, name, created_at FROM identities WHERE user_id = ?
		ORDER BY created_at, id`, userID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []Identity
	for rows.Next() {
		var i Identity
		if err := rows.Scan(&i.ID, &i.Issuer, &i.Subject, &i.Name, &i.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, i)
	}
	return out, rows.Err()
}

// UnlinkIdentity removes one of a User's identities (ErrNotFound for any other). ErrLastLogin, and nothing is removed, when
// the User has no password and would be left without an identity of issuer, the provider in use.
func (s *Store) UnlinkIdentity(ctx context.Context, userID, id, issuer string) error {
	return s.inTx(ctx, func(tx *sql.Tx) error {
		if err := affected(tx.ExecContext(ctx, `DELETE FROM identities WHERE id = ? AND user_id = ?`, id, userID)); err != nil {
			return err
		}
		// a native app's login that this identity started must not finish
		if _, err := tx.ExecContext(ctx, `DELETE FROM app_login_codes WHERE user_id = ?`, userID); err != nil {
			return err
		}
		var ways int
		if err := tx.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM identities WHERE user_id = ? AND issuer = ?) +
			(SELECT count(*) FROM users WHERE id = ? AND password_hash IS NOT NULL)`, userID, issuer, userID).Scan(&ways); err != nil {
			return err
		}
		if ways == 0 {
			return ErrLastLogin
		}
		return nil
	})
}

// Session is a row of sessions.
type Session struct {
	TokenHash  string
	UserID     string
	CreatedAt  int64
	LastSeenAt int64
	ExpiresAt  int64
	UserAgent  string
	DeviceName string // set for an App session, "" for a browser's
}

// CreateSession stores a session, deleting the session replacedHash (if any) in the same transaction. ErrNotFound when
// the User was disabled meanwhile, or when their password is no longer passwordHash, the one the login was checked
// against ("" for a login without password): a login in flight never outlives the password change meant to end it.
func (s *Store) CreateSession(ctx context.Context, sess Session, replacedHash, passwordHash string) error {
	return s.inTx(ctx, func(tx *sql.Tx) error {
		u, err := scanUser(tx.QueryRowContext(ctx, `SELECT `+userCols+` FROM users WHERE id = ? AND disabled_at IS NULL`, sess.UserID))
		if err != nil {
			return err
		}
		if passwordHash != "" && u.PasswordHash != passwordHash {
			return ErrNotFound
		}
		if replacedHash != "" {
			// a native app's devices follow their session, like logout (Web Push keeps its subscriptions)
			if _, err := tx.ExecContext(ctx, `DELETE FROM push_devices WHERE session_id = ?`, replacedHash); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `DELETE FROM sessions WHERE token_hash = ?`, replacedHash); err != nil {
				return err
			}
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO sessions (token_hash, user_id, created_at, last_seen_at, expires_at,
			user_agent, device_name) VALUES (?, ?, ?, ?, ?, ?, ?)`, sess.TokenHash, sess.UserID, sess.CreatedAt, sess.LastSeenAt, sess.ExpiresAt,
			sess.UserAgent, sess.DeviceName)
		return err
	})
}

// SessionUser returns a session and its user.
func (s *Store) SessionUser(ctx context.Context, tokenHash string) (Session, User, error) {
	var sess Session
	row := s.read.QueryRowContext(ctx, `SELECT s.token_hash, s.user_id, s.created_at, s.last_seen_at, s.expires_at, s.device_name, `+
		userColsU+` FROM sessions s JOIN users u ON u.id = s.user_id WHERE s.token_hash = ? AND u.disabled_at IS NULL`, tokenHash)
	var u User
	err := row.Scan(&sess.TokenHash, &sess.UserID, &sess.CreatedAt, &sess.LastSeenAt, &sess.ExpiresAt, &sess.DeviceName,
		&u.ID, &u.Login, &u.DisplayName, &u.PasswordHash, &u.Locale, &u.IsAdmin, &u.CreatedAt, &u.UpdatedAt, &u.DisabledAt, &u.Currency, &u.Timezone)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return sess, u, err
}

// TouchSession records use of a session.
func (s *Store) TouchSession(ctx context.Context, tokenHash string, now int64) error {
	_, err := s.write.ExecContext(ctx, `UPDATE sessions SET last_seen_at = ? WHERE token_hash = ?`, now, tokenHash)
	return err
}

// DeleteSession ends a session (no error if it does not exist).
func (s *Store) DeleteSession(ctx context.Context, tokenHash string) error {
	_, err := s.write.ExecContext(ctx, `DELETE FROM sessions WHERE token_hash = ?`, tokenHash)
	return err
}

// Invitation is a row of invitations. UsedAt and RevokedAt are 0 when unset.
type Invitation struct {
	ID        string
	TokenHash string
	CreatedBy string
	CreatedAt int64
	ExpiresAt int64
	UsedAt    int64
	RevokedAt int64
}

// CreateInvitation stores an invitation.
func (s *Store) CreateInvitation(ctx context.Context, inv Invitation) error {
	return s.inTx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO invitations (id, token_hash, created_by, created_at, expires_at)
			VALUES (?, ?, ?, ?, ?)`, inv.ID, inv.TokenHash, inv.CreatedBy, inv.CreatedAt, inv.ExpiresAt)
		return err
	})
}

// Invitations lists every invitation, newest first.
func (s *Store) Invitations(ctx context.Context) ([]Invitation, error) {
	rows, err := s.read.QueryContext(ctx, `SELECT id, token_hash, COALESCE(created_by, ''), created_at, expires_at,
		COALESCE(used_at, 0), COALESCE(revoked_at, 0) FROM invitations ORDER BY created_at DESC, id`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []Invitation
	for rows.Next() {
		var i Invitation
		if err := rows.Scan(&i.ID, &i.TokenHash, &i.CreatedBy, &i.CreatedAt, &i.ExpiresAt, &i.UsedAt, &i.RevokedAt); err != nil {
			return nil, err
		}
		out = append(out, i)
	}
	return out, rows.Err()
}

// RevokeInvitation marks an unused invitation revoked. ErrNotFound if there is no such invitation.
func (s *Store) RevokeInvitation(ctx context.Context, id string, now int64) error {
	return s.inTx(ctx, func(tx *sql.Tx) error {
		var n int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM invitations WHERE id = ?`, id).Scan(&n); err != nil {
			return err
		}
		if n == 0 {
			return ErrNotFound
		}
		_, err := tx.ExecContext(ctx, `UPDATE invitations SET revoked_at = ? WHERE id = ? AND revoked_at IS NULL
			AND used_at IS NULL`, now, id)
		return err
	})
}

// OIDCFlow is an OIDC login in progress.
type OIDCFlow struct {
	StateHash  string
	Nonce      string
	Verifier   string
	LinkUserID string
	// AppChallenge is the PKCE challenge of the native app that started the flow, "" for a browser's.
	AppChallenge string
	ExpiresAt    int64
}

// CreateOIDCFlow stores a flow and deletes expired ones. At most keep logins in progress are kept, the oldest going first;
// the flows that link an identity, which need a session, are neither counted nor deleted.
func (s *Store) CreateOIDCFlow(ctx context.Context, f OIDCFlow, now int64, keep int) error {
	return s.inTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM oidc_flows WHERE expires_at <= ?`, now); err != nil {
			return err
		}
		var link any
		if f.LinkUserID != "" {
			link = f.LinkUserID
		} else if _, err := tx.ExecContext(ctx, `DELETE FROM oidc_flows WHERE link_user_id IS NULL AND state_hash NOT IN (
			SELECT state_hash FROM oidc_flows WHERE link_user_id IS NULL ORDER BY expires_at DESC, state_hash LIMIT ?)`, keep-1); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO oidc_flows (state_hash, nonce, verifier, link_user_id, app_challenge, expires_at)
			VALUES (?, ?, ?, ?, ?, ?)`, f.StateHash, f.Nonce, f.Verifier, link, nullable(f.AppChallenge), f.ExpiresAt)
		return err
	})
}

// TakeOIDCFlow returns and deletes a flow (single use). ErrNotFound if missing or expired.
func (s *Store) TakeOIDCFlow(ctx context.Context, stateHash string, now int64) (OIDCFlow, error) {
	var f OIDCFlow
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		err := tx.QueryRowContext(ctx, `SELECT state_hash, nonce, verifier, COALESCE(link_user_id, ''), COALESCE(app_challenge, ''), expires_at
			FROM oidc_flows WHERE state_hash = ?`, stateHash).Scan(&f.StateHash, &f.Nonce, &f.Verifier, &f.LinkUserID, &f.AppChallenge, &f.ExpiresAt)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM oidc_flows WHERE state_hash = ?`, stateHash); err != nil {
			return err
		}
		if f.ExpiresAt <= now {
			return ErrNotFound
		}
		return nil
	})
	if errors.Is(err, ErrNotFound) {
		return OIDCFlow{}, err
	}
	return f, err
}

// AppLoginCode lets the native app holding the verifier of Challenge open an App session of UserID, once. The same row, under
// a key no code has (see auth.pendingAppLogin), is a login still to be confirmed.
type AppLoginCode struct {
	CodeHash  string
	UserID    string
	Challenge string
	ExpiresAt int64
}

// CreateAppLoginCode stores a code.
func (s *Store) CreateAppLoginCode(ctx context.Context, c AppLoginCode) error {
	_, err := s.write.ExecContext(ctx, `INSERT INTO app_login_codes (code_hash, user_id, challenge, expires_at) VALUES (?, ?, ?, ?)`,
		c.CodeHash, c.UserID, c.Challenge, c.ExpiresAt)
	return err
}

// TakeAppLoginCode deletes a code and returns it with its User. ErrNotFound if missing, expired, or the User is disabled.
func (s *Store) TakeAppLoginCode(ctx context.Context, codeHash string, now int64) (AppLoginCode, User, error) {
	c := AppLoginCode{CodeHash: codeHash}
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		return tx.QueryRowContext(ctx, `DELETE FROM app_login_codes WHERE code_hash = ? RETURNING user_id, challenge, expires_at`,
			codeHash).Scan(&c.UserID, &c.Challenge, &c.ExpiresAt)
	})
	if errors.Is(err, sql.ErrNoRows) || (err == nil && c.ExpiresAt <= now) {
		return AppLoginCode{}, User{}, ErrNotFound
	}
	if err != nil {
		return AppLoginCode{}, User{}, err
	}
	u, err := scanUser(s.read.QueryRowContext(ctx, `SELECT `+userCols+` FROM users WHERE id = ? AND disabled_at IS NULL`, c.UserID))
	return c, u, err
}

// inTx runs fn in a write transaction, committed if fn returns nil.
func (s *Store) inTx(ctx context.Context, fn func(*sql.Tx) error) error {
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
