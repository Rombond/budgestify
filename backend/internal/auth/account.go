package auth

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Rombond/budgestify/backend/internal/money"
	"github.com/Rombond/budgestify/backend/internal/store"
)

// PasswordResetTTL is how long an Admin's reset link works; recentLogin how fresh a session must be for a User who has
// no password (OIDC) to set a first one.
const (
	PasswordResetTTL = 24 * time.Hour
	recentLogin      = 15 * time.Minute
)

// Errors of the account operations.
var (
	ErrRecentLoginRequired = errors.New("log in again first")
	ErrResetInvalid        = errors.New("the reset link is unknown, used or expired")
	ErrNotDisabled         = errors.New("the user is not disabled")
	ErrLastLogin           = store.ErrLastLogin
	ErrSelf                = errors.New("an admin cannot disable themselves")
)

type agentKey struct{}

// WithUserAgent carries the client's User-Agent to the session a request opens.
func WithUserAgent(ctx context.Context, agent string) context.Context {
	return context.WithValue(ctx, agentKey{}, agent)
}

func userAgent(ctx context.Context) string {
	a, _ := ctx.Value(agentKey{}).(string)
	a = strings.ToValidUTF8(a, "")
	for len(a) > 191 {
		_, n := utf8.DecodeLastRuneInString(a)
		a = a[:len(a)-n]
	}
	return a
}

func validPassword(p string) error {
	if utf8.RuneCountInString(p) < 8 || len(p) > MaxPasswordLen {
		return fmt.Errorf("%w: password", ErrInvalidInput)
	}
	return nil
}

// Session is one of a User's open sessions. ID never reveals the token nor its stored hash.
type Session struct {
	ID                  string
	CreatedAt, LastSeen time.Time
	UserAgent           string
	DeviceName          string // of an App session
	Current             bool
}

func publicSessionID(tokenHash string) string { return hashToken("session-id:" + tokenHash)[:32] }

// Sessions lists u's live sessions, latest used first; token is the one asking.
func (s *Service) Sessions(ctx context.Context, u User, token string) ([]Session, error) {
	rows, err := s.st.Sessions(ctx, u.ID)
	if err != nil {
		return nil, err
	}
	now, out := s.now(), []Session{}
	for _, r := range rows {
		if expired(r, now) {
			continue
		}
		out = append(out, Session{ID: publicSessionID(r.TokenHash), CreatedAt: time.Unix(r.CreatedAt, 0).UTC(),
			LastSeen: time.Unix(r.LastSeenAt, 0).UTC(), UserAgent: r.UserAgent, DeviceName: r.DeviceName, Current: r.TokenHash == hashToken(token)})
	}
	return out, nil
}

// EndSession ends one of u's sessions (ErrNotFound for any other id).
func (s *Service) EndSession(ctx context.Context, u User, id string) error {
	rows, err := s.st.Sessions(ctx, u.ID)
	if err != nil {
		return err
	}
	for _, r := range rows {
		if publicSessionID(r.TokenHash) == id {
			return s.st.EndSession(ctx, u.ID, r.TokenHash)
		}
	}
	return ErrNotFound
}

// EndOtherSessions ends every session of u but token's.
func (s *Service) EndOtherSessions(ctx context.Context, u User, token string) error {
	return s.st.EndOtherSessions(ctx, u.ID, hashToken(token))
}

// ChangePassword sets u's password and ends their other sessions. current is checked under the login limit
// (ErrInvalidCredentials, *RateLimitedError); a User without password needs a session opened less than recentLogin ago
// instead (ErrRecentLoginRequired).
func (s *Service) ChangePassword(ctx context.Context, u User, token, current, next string) error {
	if err := validPassword(next); err != nil {
		return err
	}
	if err := s.confirmUser(ctx, u, token, current); err != nil {
		return err
	}
	hash, err := hashPassword(ctx, next)
	if err != nil {
		return err
	}
	return s.st.SetPassword(ctx, u.ID, hash, hashToken(token), s.now().Unix())
}

// confirmUser checks that whoever holds token's session is u, before a change of how u logs in: their password, or a session
// opened less than recentLogin ago when they have none. Errors as ChangePassword.
func (s *Service) confirmUser(ctx context.Context, u User, token, current string) error {
	now := s.now()
	if u.PasswordHash == "" {
		sess, _, err := s.st.SessionUser(ctx, hashToken(token))
		if err != nil {
			return err
		}
		if now.Sub(time.Unix(sess.CreatedAt, 0)) > recentLogin {
			return ErrRecentLoginRequired
		}
	} else {
		if len(current) > MaxPasswordLen {
			return ErrInvalidCredentials
		}
		wait, release := s.limiter.reserve(now, limitedKey{key: "change:" + u.ID, max: loginFailsPerLogin})
		if wait > 0 {
			return &RateLimitedError{RetryAfter: wait}
		}
		ok, err := checkPassword(ctx, u.PasswordHash, current)
		if err != nil {
			if errors.Is(err, ErrBusy) {
				release()
			}
			return err
		}
		if !ok {
			return ErrInvalidCredentials
		}
		release()
	}
	return nil
}

// Identity is an OIDC identity that logs in as a User.
type Identity struct {
	ID, Issuer, Name string
	CreatedAt        time.Time
}

// Identities lists the identities that log in as u, oldest first.
func (s *Service) Identities(ctx context.Context, u User) ([]Identity, error) {
	rows, err := s.st.Identities(ctx, u.ID)
	if err != nil {
		return nil, err
	}
	out := make([]Identity, len(rows))
	for i, r := range rows {
		out[i] = Identity{ID: r.ID, Issuer: r.Issuer, Name: r.Name, CreatedAt: time.Unix(r.CreatedAt, 0).UTC()}
	}
	return out, nil
}

// UnlinkIdentity removes one of u's identities: ErrNotFound for any other id, ErrLastLogin when u could not log in any more.
func (s *Service) UnlinkIdentity(ctx context.Context, u User, id string) error {
	issuer := ""
	if s.oidc != nil {
		issuer = s.oidc.cfg.Issuer
	}
	return s.st.UnlinkIdentity(ctx, u.ID, id, issuer)
}

// UpdateProfile changes u's display name, language, and personal currency and time zone ("" for the default).
func (s *Service) UpdateProfile(ctx context.Context, u User, displayName, locale, currency, timezone string) (User, error) {
	displayName = strings.TrimSpace(displayName)
	if n := utf8.RuneCountInString(displayName); n < 1 || n > 100 {
		return User{}, fmt.Errorf("%w: displayName", ErrInvalidInput)
	}
	if locale == "" || len(locale) > 35 {
		return User{}, fmt.Errorf("%w: locale", ErrInvalidInput)
	}
	if currency != "" {
		if _, err := money.ParseCurrency(currency); err != nil {
			return User{}, fmt.Errorf("%w: currency", ErrInvalidInput)
		}
	}
	if timezone != "" {
		if _, err := time.LoadLocation(timezone); err != nil || timezone == "Local" || len(timezone) > 64 {
			return User{}, fmt.Errorf("%w: timezone", ErrInvalidInput)
		}
	}
	return s.st.SetProfile(ctx, u.ID, displayName, locale, currency, timezone, s.now().Unix())
}

// SetDisabled disables a User (all their sessions end, they cannot log in) or enables them again. Admin only, and never
// oneself, so the server always keeps an Admin who can log in.
func (s *Service) SetDisabled(ctx context.Context, actor User, userID string, disabled bool) (User, error) {
	switch {
	case !actor.IsAdmin:
		return User{}, ErrForbidden
	case userID == actor.ID && disabled:
		return User{}, ErrSelf
	}
	return s.st.SetUserDisabled(ctx, userID, disabled, s.now().Unix())
}

// CheckDisabled makes sure actor may act for a User who no longer can: Admin only, ErrNotFound for an unknown User,
// ErrNotDisabled for one who can still log in and decide.
func (s *Service) CheckDisabled(ctx context.Context, actor User, userID string) error {
	if !actor.IsAdmin {
		return ErrForbidden
	}
	users, err := s.st.Users(ctx)
	if err != nil {
		return err
	}
	for _, u := range users {
		if u.ID == userID {
			if u.DisabledAt == 0 {
				return ErrNotDisabled
			}
			return nil
		}
	}
	return ErrNotFound
}

// CreatePasswordReset makes a single-use link with which a User sets a new password. Admin only.
func (s *Service) CreatePasswordReset(ctx context.Context, actor User, userID string) (token string, expires time.Time, err error) {
	if !actor.IsAdmin {
		return "", expires, ErrForbidden
	}
	users, err := s.st.Users(ctx)
	if err != nil {
		return "", expires, err
	}
	found := false
	for _, u := range users {
		found = found || (u.ID == userID && u.DisabledAt == 0)
	}
	if !found {
		return "", expires, ErrNotFound
	}
	if token, err = newToken(); err != nil {
		return "", expires, err
	}
	expires = s.now().Add(PasswordResetTTL)
	return token, expires.UTC(), s.st.CreatePasswordReset(ctx, userID, hashToken(token), expires.Unix())
}

// ResetPassword sets the password of a reset link's User and ends all their sessions.
func (s *Service) ResetPassword(ctx context.Context, ip, token, next string) error {
	if err := validPassword(next); err != nil {
		return err
	}
	now := s.now()
	wait, release := s.cheap.reserve(now, limitedKey{key: "reset:" + ip, max: loginFailsPerIP})
	if wait > 0 {
		return &RateLimitedError{RetryAfter: wait}
	}
	// refuse before the expensive hash; UsePasswordReset checks again in its transaction
	if _, err := s.st.PasswordResetUser(ctx, hashToken(token), now.Unix()); errors.Is(err, store.ErrNotFound) {
		return ErrResetInvalid
	} else if err != nil {
		return err
	}
	release()
	hash, err := hashPassword(ctx, next)
	if err != nil {
		return err
	}
	if err := s.st.UsePasswordReset(ctx, hashToken(token), hash, now.Unix()); errors.Is(err, store.ErrNotFound) {
		return ErrResetInvalid
	} else if err != nil {
		return err
	}
	return nil
}

// GeneratePassword gives a User a new random password, enables them, ends all their sessions and unlinks their identities:
// the way back in of an Admin who is locked out, from the server's command line.
func (s *Service) GeneratePassword(ctx context.Context, login string) (string, error) {
	u, err := s.st.UserByLogin(ctx, login)
	if err != nil {
		return "", err
	}
	tok, err := newToken()
	if err != nil {
		return "", err
	}
	password := tok[:20]
	hash, err := hashPassword(ctx, password)
	if err != nil {
		return "", err
	}
	return password, s.st.RecoverUser(ctx, u.ID, hash, s.now().Unix())
}
