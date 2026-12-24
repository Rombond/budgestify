// Package auth owns who a request is: local registration and login (argon2id), OIDC login, server-side
// sessions with idle and absolute expiry, invitations, and failed-login rate limiting. HTTP concerns (cookies,
// CSRF, status codes) stay in internal/api; this package returns domain results and errors.
package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/Rombond/budgestify/backend/internal/store"
)

// Session lifetimes: a session ends after IdleTimeout without use or AbsoluteTimeout after login.
const (
	IdleTimeout     = 14 * 24 * time.Hour
	AbsoluteTimeout = 30 * 24 * time.Hour
	// an App session lives longer: the token is in the device's keystore and the User can end it from their sessions
	AppIdleTimeout     = 90 * 24 * time.Hour
	AppAbsoluteTimeout = 365 * 24 * time.Hour
	touchEvery         = time.Minute // last_seen_at is written at most this often

	DefaultInvitationTTL = 7 * 24 * time.Hour
	MaxInvitationTTL     = 720 * time.Hour
	keepExpiredFor       = 30 * 24 * time.Hour // expired or revoked invitations stay listed this long

	// MaxLoginLen and MaxPasswordLen bound login input (bytes), matching the spec.
	MaxLoginLen    = 191
	MaxPasswordLen = 1024

	loginFailsPerLogin = 5
	loginFailsPerIP    = 20
	loginFailWindow    = 15 * time.Minute
)

// Errors callers map to responses.
var (
	ErrUnauthenticated    = errors.New("not logged in")
	ErrInvalidCredentials = errors.New("invalid login or password")
	ErrLoginTaken         = store.ErrLoginTaken
	ErrInvitationRequired = store.ErrInvitationRequired
	ErrInvitationInvalid  = store.ErrInvitationInvalid
	ErrNotFound           = store.ErrNotFound
	ErrForbidden          = errors.New("admin only")
	ErrOIDCDisabled       = errors.New("oidc not configured")
	ErrOIDCFailed         = errors.New("oidc login failed")
	ErrOIDCAlreadyLinked  = errors.New("the oidc identity belongs to another user")
	ErrOIDCNoAccount      = errors.New("no user for this oidc identity")
	// ErrInvalidInput wraps a registration field that breaks the spec's rules.
	ErrInvalidInput = errors.New("invalid input")
)

var loginPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._@-]{1,63}$`)

func (in RegisterInput) validate() error {
	n := utf8.RuneCountInString
	switch {
	case !loginPattern.MatchString(in.Login):
		return fmt.Errorf("%w: login", ErrInvalidInput)
	case n(strings.TrimSpace(in.DisplayName)) < 1 || n(in.DisplayName) > 100:
		return fmt.Errorf("%w: displayName", ErrInvalidInput)
	case n(in.Password) < 8 || len(in.Password) > 1024:
		return fmt.Errorf("%w: password", ErrInvalidInput)
	case len(in.Locale) > 35:
		return fmt.Errorf("%w: locale", ErrInvalidInput)
	}
	return nil
}

// RateLimitedError is returned by Login when too many attempts failed recently.
type RateLimitedError struct{ RetryAfter time.Duration }

func (e *RateLimitedError) Error() string {
	return fmt.Sprintf("too many failed logins, retry in %s", e.RetryAfter)
}

// User is the logged-in person.
type User = store.User

// Service is the auth module. Build it with New.
type Service struct {
	st      *store.Store
	now     func() time.Time
	oidc    *oidcClient
	limiter *limiter // attempts that each cost a password check
	// cheap counts what costs the caller nothing (reset links, OIDC logins), apart from limiter: such requests must not
	// be able to fill its table and push the counters of real logins out
	cheap        *limiter
	onUserCreate func(ctx context.Context, l store.Ledger, u store.User) error
}

// Options configures New. Now defaults to time.Now; OIDC is off when OIDC.Issuer is "".
type Options struct {
	Now  func() time.Time
	OIDC OIDCConfig
	// OnUserCreate runs in the transaction that creates a User (registration, OIDC auto-create).
	OnUserCreate func(ctx context.Context, l store.Ledger, u store.User) error
}

// New builds the service on st.
func New(st *store.Store, o Options) *Service {
	if o.Now == nil {
		o.Now = time.Now
	}
	s := &Service{st: st, now: o.Now, onUserCreate: o.OnUserCreate, limiter: newLimiter(loginFailWindow, limiterMaxKeys),
		cheap: newLimiter(loginFailWindow, limiterMaxKeys)}
	if o.OIDC.Issuer != "" {
		s.oidc = &oidcClient{cfg: o.OIDC, http: &http.Client{Timeout: oidcTimeout}}
	}
	return s
}

// SetupRequired reports that no user exists yet (the next registration becomes admin).
func (s *Service) SetupRequired(ctx context.Context) (bool, error) {
	n, err := s.st.CountUsers(ctx)
	return n == 0, err
}

// RegisterInput is a local registration.
type RegisterInput struct {
	Login, DisplayName, Password, Locale, Invitation string
}

// Client is what opens a session: a browser, or a native app on the device DeviceName. OldToken is the session it had, if
// any, which the new one replaces.
type Client struct{ OldToken, DeviceName string }

// Register creates a local user (admin if first, else consuming an invitation) and starts a session for c. Returns the
// user and the new session token.
func (s *Service) Register(ctx context.Context, in RegisterInput, c Client) (User, string, error) {
	if err := in.validate(); err != nil {
		return User{}, "", err
	}
	now := s.now().Unix()
	invHash := ""
	if in.Invitation != "" {
		invHash = hashToken(in.Invitation)
	}
	// refuse before the expensive hash; CreateUser re-checks atomically
	if err := s.st.InvitationCheck(ctx, invHash, now); err != nil {
		return User{}, "", err
	}
	hash, err := hashPassword(ctx, in.Password)
	if err != nil {
		return User{}, "", err
	}
	if in.Locale == "" {
		in.Locale = "en"
	}
	nu := store.NewUser{User: store.User{ID: uuid.NewString(), Login: in.Login, DisplayName: in.DisplayName,
		PasswordHash: hash, Locale: in.Locale, CreatedAt: now, UpdatedAt: now}, InvitationHash: invHash,
		OnCreate: s.onUserCreate}
	u, err := s.st.CreateUser(ctx, nu)
	if err != nil {
		return User{}, "", err
	}
	tok, err := s.startSession(ctx, u, c, hash)
	return u, tok, err
}

// Login checks a login and password from client ip and starts a session for c.
// Errors: ErrInvalidCredentials, *RateLimitedError, ErrBusy.
func (s *Service) Login(ctx context.Context, ip, login, password string, c Client) (User, string, error) {
	if len(login) > MaxLoginLen || len(password) > MaxPasswordLen {
		return User{}, "", ErrInvalidCredentials
	}
	now := s.now()
	// the attempt is counted before the password is checked, atomically with the limit check
	wait, release := s.limiter.reserve(now,
		limitedKey{key: "ip:" + ip, max: loginFailsPerIP},
		limitedKey{key: "login:" + hashToken(store.LoginKey(login)), max: loginFailsPerLogin})
	if wait > 0 {
		return User{}, "", &RateLimitedError{RetryAfter: wait}
	}
	u, err := s.st.UserByLogin(ctx, login)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return User{}, "", err
	}
	hash := u.PasswordHash
	if hash == "" {
		hash = dummyHash // same work for unknown logins and OIDC-only users
	}
	ok, err := checkPassword(ctx, hash, password)
	if err != nil {
		if errors.Is(err, ErrBusy) {
			release() // nothing was checked: not an attempt
		}
		return User{}, "", err
	}
	if !ok || u.PasswordHash == "" || u.DisabledAt != 0 { // a disabled User learns nothing more than a wrong password
		return User{}, "", ErrInvalidCredentials
	}
	release()
	tok, err := s.startSession(ctx, u, c, u.PasswordHash)
	if errors.Is(err, store.ErrNotFound) { // changed or disabled since the check
		return User{}, "", ErrInvalidCredentials
	}
	return u, tok, err
}

// Logout ends token's session (no error if there is none).
func (s *Service) Logout(ctx context.Context, token string) error {
	if token == "" {
		return nil
	}
	return s.st.DeleteSession(ctx, hashToken(token))
}

// Authenticate returns the user of a live session. Expired sessions are deleted. ErrUnauthenticated otherwise. app says how
// the token came: an App session only opens with a bearer token, a browser's only with its cookie.
func (s *Service) Authenticate(ctx context.Context, token string, app bool) (User, error) {
	if token == "" {
		return User{}, ErrUnauthenticated
	}
	h := hashToken(token)
	sess, u, err := s.st.SessionUser(ctx, h)
	if errors.Is(err, store.ErrNotFound) {
		return User{}, ErrUnauthenticated
	}
	if err != nil {
		return User{}, err
	}
	if app != (sess.DeviceName != "") {
		return User{}, ErrUnauthenticated
	}
	now := s.now()
	if expired(sess, now) {
		if err := s.st.DeleteSession(ctx, h); err != nil {
			return User{}, err
		}
		return User{}, ErrUnauthenticated
	}
	if now.Sub(time.Unix(sess.LastSeenAt, 0)) >= touchEvery {
		if err := s.st.TouchSession(ctx, h, now.Unix()); err != nil {
			return User{}, err
		}
	}
	return u, nil
}

func expired(sess store.Session, now time.Time) bool {
	idle := IdleTimeout
	if sess.DeviceName != "" {
		idle = AppIdleTimeout
	}
	return !now.Before(time.Unix(sess.ExpiresAt, 0)) || !now.Before(time.Unix(sess.LastSeenAt, 0).Add(idle))
}

// startSession opens a session of u. passwordHash is the one the login was checked against, "" without password:
// store.ErrNotFound when it changed since, or when u was disabled.
func (s *Service) startSession(ctx context.Context, u User, c Client, passwordHash string) (string, error) {
	tok, err := newToken()
	if err != nil {
		return "", err
	}
	now := s.now()
	old, lifetime := SessionID(c.OldToken), AbsoluteTimeout
	if c.DeviceName != "" {
		lifetime = AppAbsoluteTimeout
	}
	err = s.st.CreateSession(ctx, store.Session{TokenHash: hashToken(tok), UserID: u.ID, CreatedAt: now.Unix(),
		LastSeenAt: now.Unix(), ExpiresAt: now.Add(lifetime).Unix(), UserAgent: userAgent(ctx), DeviceName: c.DeviceName}, old, passwordHash)
	return tok, err
}

// InvitationStatus is the state of an invitation.
type InvitationStatus string

// Invitation states.
const (
	InvitationPending InvitationStatus = "pending"
	InvitationUsed    InvitationStatus = "used"
	InvitationExpired InvitationStatus = "expired"
	InvitationRevoked InvitationStatus = "revoked"
)

// Invitation is an invitation as admins see it (never its token, except right after creation).
type Invitation struct {
	ID                   string
	CreatedAt, ExpiresAt time.Time
	Status               InvitationStatus
}

// CreateInvitation makes a single-use invitation valid for ttl (DefaultInvitationTTL when 0). Admin only.
func (s *Service) CreateInvitation(ctx context.Context, actor User, ttl time.Duration) (Invitation, string, error) {
	if !actor.IsAdmin {
		return Invitation{}, "", ErrForbidden
	}
	if ttl == 0 {
		ttl = DefaultInvitationTTL
	}
	if ttl < time.Hour || ttl > MaxInvitationTTL {
		return Invitation{}, "", fmt.Errorf("%w: expiresInHours", ErrInvalidInput)
	}
	tok, err := newToken()
	if err != nil {
		return Invitation{}, "", err
	}
	now := s.now()
	inv := store.Invitation{ID: uuid.NewString(), TokenHash: hashToken(tok), CreatedBy: actor.ID,
		CreatedAt: now.Unix(), ExpiresAt: now.Add(ttl).Unix()}
	if err := s.st.CreateInvitation(ctx, inv); err != nil {
		return Invitation{}, "", err
	}
	return s.view(inv), tok, nil
}

// Users lists every User, oldest first. Admin only.
func (s *Service) Users(ctx context.Context, actor User) ([]User, error) {
	if !actor.IsAdmin {
		return nil, ErrForbidden
	}
	return s.st.Users(ctx)
}

// Invitations lists invitations, newest first. Admin only.
func (s *Service) Invitations(ctx context.Context, actor User) ([]Invitation, error) {
	if !actor.IsAdmin {
		return nil, ErrForbidden
	}
	rows, err := s.st.Invitations(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Invitation, len(rows))
	for i, r := range rows {
		out[i] = s.view(r)
	}
	return out, nil
}

// RevokeInvitation revokes an unused invitation. Admin only; ErrNotFound for an unknown id.
func (s *Service) RevokeInvitation(ctx context.Context, actor User, id string) error {
	if !actor.IsAdmin {
		return ErrForbidden
	}
	return s.st.RevokeInvitation(ctx, id, s.now().Unix())
}

func (s *Service) view(r store.Invitation) Invitation {
	st := InvitationPending
	switch {
	case r.UsedAt != 0:
		st = InvitationUsed
	case r.RevokedAt != 0:
		st = InvitationRevoked
	case r.ExpiresAt <= s.now().Unix():
		st = InvitationExpired
	}
	return Invitation{ID: r.ID, CreatedAt: time.Unix(r.CreatedAt, 0).UTC(), ExpiresAt: time.Unix(r.ExpiresAt, 0).UTC(), Status: st}
}

// Purge deletes expired sessions, OIDC flows and app login codes, and invitations that expired or were revoked over 30 days ago.
// Run it periodically.
func (s *Service) Purge(ctx context.Context) error {
	now := s.now()
	return s.st.Purge(ctx, now.Unix(), now.Add(-IdleTimeout).Unix(), now.Add(-AppIdleTimeout).Unix(), now.Add(-keepExpiredFor).Unix())
}

func newToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// hashToken is what the database stores for a session, invitation or OIDC state token.
// SessionID is the stored id of the session a token opens (its hash), "" for no token.
func SessionID(token string) string {
	if token == "" {
		return ""
	}
	return hashToken(token)
}

func hashToken(tok string) string {
	sum := sha256.Sum256([]byte(tok))
	return hex.EncodeToString(sum[:])
}
