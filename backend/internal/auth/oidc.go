package auth

import (
	"cmp"
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/google/uuid"
	"golang.org/x/oauth2"
	"golang.org/x/sync/singleflight"

	"github.com/Rombond/budgestify/backend/internal/store"
)

// OIDCConfig configures OIDC login (env BUDGESTIFY_OIDC_*). Off when Issuer is "".
type OIDCConfig struct {
	Issuer, ClientID, ClientSecret, RedirectURL string
	// AutoCreate creates a User on the first login of an unknown subject (no invitation needed).
	AutoCreate bool
}

const (
	oidcFlowTTL = 10 * time.Minute
	// oidcTimeout bounds each call to the provider (discovery, token exchange, keys).
	oidcTimeout = 10 * time.Second

	// appCodeTTL is how long a native app has to exchange its code; appState starts the state of its flows.
	appCodeTTL = 2 * time.Minute
	appState   = "app."

	maxDisplayName = 100
	maxLocale      = 35
)

// ErrOIDCUnavailable means the provider could not be reached (discovery or token endpoint).
var ErrOIDCUnavailable = errors.New("oidc provider unavailable")

// ErrAppCodeInvalid means a native app's login code is unknown, used, expired or another app's.
var ErrAppCodeInvalid = errors.New("invalid app login code")

// oidcClient discovers the provider lazily (first use, retried until it works) so a provider that is down at
// startup does not stop the server. Concurrent first uses share one discovery (singleflight); no lock is held
// during network I/O.
type oidcClient struct {
	cfg      OIDCConfig
	http     *http.Client
	mu       sync.Mutex
	provider *oidc.Provider
	group    singleflight.Group
}

// withClient bounds ctx by oidcTimeout and makes go-oidc and oauth2 use the client with its own timeout.
func (c *oidcClient) withClient(ctx context.Context) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithTimeout(ctx, oidcTimeout)
	return oidc.ClientContext(ctx, c.http), cancel
}

func (c *oidcClient) get(ctx context.Context) (*oidc.Provider, oauth2.Config, error) {
	c.mu.Lock()
	p := c.provider
	c.mu.Unlock()
	if p == nil {
		v, err, _ := c.group.Do("discover", func() (any, error) {
			// detached from the first caller's cancellation, bounded by the timeout
			dctx, cancel := c.withClient(context.WithoutCancel(ctx))
			defer cancel()
			return oidc.NewProvider(dctx, c.cfg.Issuer)
		})
		if err != nil {
			return nil, oauth2.Config{}, errors.Join(ErrOIDCUnavailable, err)
		}
		p = v.(*oidc.Provider)
		c.mu.Lock()
		c.provider = p
		c.mu.Unlock()
	}
	return p, oauth2.Config{ClientID: c.cfg.ClientID, ClientSecret: c.cfg.ClientSecret,
		RedirectURL: c.cfg.RedirectURL, Endpoint: p.Endpoint(),
		Scopes: []string{oidc.ScopeOpenID, "profile", "email"}}, nil
}

// OIDCEnabled reports whether OIDC login is configured.
func (s *Service) OIDCEnabled() bool { return s.oidc != nil }

// OIDCLink starts linking an identity to u, as OIDCBegin, once u has confirmed it is them (see ChangePassword: same errors).
func (s *Service) OIDCLink(ctx context.Context, u User, token, current string) (redirect, state string, err error) {
	if s.oidc == nil {
		return "", "", ErrOIDCDisabled
	}
	if err := s.confirmUser(ctx, u, token, current); err != nil {
		return "", "", err
	}
	return s.OIDCBegin(ctx, &u, "")
}

// OIDCBegin starts an OIDC login. linkTo, when not nil, is the logged-in user the identity will be linked to
// (only through OIDCLink, never a plain login); appChallenge the PKCE challenge of the native app the login is
// for ("" for a browser). Returns the provider URL to redirect to and the state, which the caller must bind to the browser (cookie)
// and pass back to OIDCFinish.
func (s *Service) OIDCBegin(ctx context.Context, linkTo *User, appChallenge string) (redirect, state string, err error) {
	if s.oidc == nil {
		return "", "", ErrOIDCDisabled
	}
	if linkTo != nil {
		if err := s.allowOIDC("oidc-link:"+linkTo.ID, oidcLinksPerUser); err != nil {
			return "", "", err
		}
	}
	_, oc, err := s.oidc.get(ctx)
	if err != nil {
		return "", "", err
	}
	state, err = newToken()
	if err != nil {
		return "", "", err
	}
	if appChallenge != "" {
		state = appState + state
	}
	nonce, err := newToken()
	if err != nil {
		return "", "", err
	}
	verifier := oauth2.GenerateVerifier()
	now := s.now()
	f := store.OIDCFlow{StateHash: hashToken(state), Nonce: nonce, Verifier: verifier, AppChallenge: appChallenge, ExpiresAt: now.Add(oidcFlowTTL).Unix()}
	if linkTo != nil {
		f.LinkUserID = linkTo.ID
	}
	if err := s.st.CreateOIDCFlow(ctx, f, now.Unix(), maxOIDCFlows); err != nil {
		return "", "", err
	}
	return oc.AuthCodeURL(state, oidc.Nonce(nonce), oauth2.S256ChallengeOption(verifier)), state, nil
}

// OIDCFinish completes a login: browserState is the state bound to the browser, state and code come from the
// provider's redirect. Starts a session replacing oldToken's; for a native app's flow (AppState) it leaves that session
// alone and returns none: the login waits for ConfirmAppOIDC. Errors: ErrOIDCFailed, ErrOIDCNoAccount.
// linking reports whether the flow was started by OIDCBegin with a User to link (known once the flow is found,
// so also on most errors).
func (s *Service) OIDCFinish(ctx context.Context, browserState, state, code, oldToken string) (u User, session string, linking bool, err error) {
	if s.oidc == nil {
		return User{}, "", linking, ErrOIDCDisabled
	}
	if state == "" || code == "" || browserState != state {
		return User{}, "", linking, ErrOIDCFailed
	}
	now := s.now()
	flow, err := s.st.TakeOIDCFlow(ctx, hashToken(state), now.Unix())
	if errors.Is(err, store.ErrNotFound) {
		return User{}, "", false, ErrOIDCFailed
	}
	if err != nil {
		return User{}, "", false, err
	}
	linking = flow.LinkUserID != ""
	p, oc, err := s.oidc.get(ctx)
	if err != nil {
		return User{}, "", linking, err
	}
	cctx, cancel := s.oidc.withClient(ctx)
	defer cancel()
	tok, err := oc.Exchange(cctx, code, oauth2.VerifierOption(flow.Verifier))
	if err != nil {
		var re *oauth2.RetrieveError
		if errors.As(err, &re) {
			return User{}, "", linking, errors.Join(ErrOIDCFailed, err) // the provider answered: refused
		}
		return User{}, "", linking, errors.Join(ErrOIDCUnavailable, err)
	}
	raw, ok := tok.Extra("id_token").(string)
	if !ok {
		return User{}, "", linking, ErrOIDCFailed
	}
	idt, err := p.Verifier(&oidc.Config{ClientID: s.oidc.cfg.ClientID, Now: s.now}).Verify(cctx, raw)
	if err != nil || idt.Nonce != flow.Nonce {
		return User{}, "", linking, errors.Join(ErrOIDCFailed, err)
	}
	var claims struct {
		PreferredUsername string `json:"preferred_username"`
		Name              string `json:"name"`
		Email             string `json:"email"`
		Locale            string `json:"locale"`
	}
	if err := idt.Claims(&claims); err != nil {
		return User{}, "", linking, errors.Join(ErrOIDCFailed, err)
	}
	if flow.LinkUserID != "" {
		// the browser must still be logged in as the User who asked for the link
		_, cur, err := s.st.SessionUser(ctx, hashToken(oldToken))
		if errors.Is(err, store.ErrNotFound) || (err == nil && cur.ID != flow.LinkUserID) {
			return User{}, "", linking, ErrOIDCFailed
		}
		if err != nil {
			return User{}, "", linking, err
		}
	}
	ident := store.Identity{ID: uuid.NewString(), Issuer: idt.Issuer, Subject: idt.Subject,
		Name: truncate(cmp.Or(claims.PreferredUsername, claims.Email, claims.Name), maxDisplayName)}
	u, err = s.st.UserByIdentity(ctx, idt.Issuer, idt.Subject)
	switch {
	case err == nil && flow.LinkUserID != "" && u.ID != flow.LinkUserID:
		// never log this browser in as someone else: the current session stays
		return User{}, "", linking, ErrOIDCAlreadyLinked
	case err == nil:
		if ident.Name != "" {
			if err := s.st.NameIdentity(ctx, ident); err != nil {
				return User{}, "", linking, err
			}
		}
	case !errors.Is(err, store.ErrNotFound):
		return User{}, "", linking, err
	case flow.LinkUserID != "":
		if err := s.st.LinkIdentity(ctx, flow.LinkUserID, ident, now.Unix()); err != nil {
			return User{}, "", linking, err
		}
		if u, err = s.st.UserByIdentity(ctx, idt.Issuer, idt.Subject); err != nil {
			return User{}, "", linking, err
		}
	case s.oidc.cfg.AutoCreate:
		if u, err = s.createOIDCUser(ctx, ident, claims.PreferredUsername, claims.Email, claims.Name, claims.Locale); err != nil {
			return User{}, "", linking, err
		}
	default:
		return User{}, "", linking, ErrOIDCNoAccount
	}
	if u.DisabledAt != 0 {
		return User{}, "", linking, ErrOIDCNoAccount
	}
	if flow.AppChallenge != "" {
		err = s.st.CreateAppLoginCode(ctx, store.AppLoginCode{CodeHash: pendingAppLogin(state), UserID: u.ID,
			Challenge: flow.AppChallenge, ExpiresAt: flow.ExpiresAt})
		return u, "", linking, err
	}
	session, err = s.startSession(ctx, u, Client{OldToken: oldToken}, "")
	if errors.Is(err, store.ErrNotFound) {
		return User{}, "", linking, ErrOIDCNoAccount
	}
	return u, session, linking, err
}

// AppState reports whether a state belongs to a native app's flow, so that even a failure can go back to the app.
func AppState(state string) bool { return strings.HasPrefix(state, appState) }

// pendingAppLogin is the key of an app's login that waits for its confirmation. The hash of a code never has this form.
func pendingAppLogin(state string) string { return "pending:" + hashToken(state) }

// ConfirmAppOIDC returns the code of an app's login once the person has confirmed it in the browser they logged in with:
// browserState is the state bound to that browser, state the one of the page they confirmed. Any app can start a flow with a
// challenge of its own, and the provider may let it through without showing anything. ErrAppCodeInvalid otherwise; once only.
func (s *Service) ConfirmAppOIDC(ctx context.Context, browserState, state string) (string, error) {
	if state == "" || browserState != state {
		return "", ErrAppCodeInvalid
	}
	now := s.now()
	lc, u, err := s.st.TakeAppLoginCode(ctx, pendingAppLogin(state), now.Unix())
	if errors.Is(err, store.ErrNotFound) {
		return "", ErrAppCodeInvalid
	}
	if err != nil {
		return "", err
	}
	code, err := newToken()
	if err != nil {
		return "", err
	}
	return code, s.st.CreateAppLoginCode(ctx, store.AppLoginCode{CodeHash: hashToken(code), UserID: u.ID,
		Challenge: lc.Challenge, ExpiresAt: now.Add(appCodeTTL).Unix()})
}

// AppOIDCLogin exchanges the code of a finished OIDC flow for an App session. verifier must match the challenge the app
// started with: another app that caught the code cannot use it. ErrAppCodeInvalid otherwise; a code is spent by any try.
func (s *Service) AppOIDCLogin(ctx context.Context, code, verifier string, c Client) (User, string, error) {
	lc, u, err := s.st.TakeAppLoginCode(ctx, hashToken(code), s.now().Unix())
	if errors.Is(err, store.ErrNotFound) {
		return User{}, "", ErrAppCodeInvalid
	}
	if err != nil {
		return User{}, "", err
	}
	if subtle.ConstantTimeCompare([]byte(oauth2.S256ChallengeFromVerifier(verifier)), []byte(lc.Challenge)) != 1 {
		return User{}, "", ErrAppCodeInvalid
	}
	tok, err := s.startSession(ctx, u, c, "")
	if errors.Is(err, store.ErrNotFound) {
		return User{}, "", ErrAppCodeInvalid
	}
	return u, tok, err
}

var loginChars = regexp.MustCompile(`[^A-Za-z0-9._@-]+`)

// createOIDCUser makes a passwordless user, its login derived from the claims (suffixed -2, -3… if taken).
func (s *Service) createOIDCUser(ctx context.Context, ident store.Identity, username, email, name, locale string) (User, error) {
	base := ""
	for _, c := range []string{username, email} {
		if base = strings.Trim(loginChars.ReplaceAllString(c, ""), "._@-"); len(base) >= 2 {
			break
		}
	}
	if len(base) < 2 {
		base = "user"
	}
	base = base[:min(len(base), 60)]
	name, locale = truncate(strings.TrimSpace(name), maxDisplayName), truncate(locale, maxLocale)
	if name == "" {
		name = base
	}
	if locale == "" {
		locale = "en"
	}
	now := s.now().Unix()
	for i := 1; i <= 50; i++ {
		login := base
		if i > 1 {
			login = fmt.Sprintf("%s-%d", base, i)
		}
		u, err := s.st.CreateUser(ctx, store.NewUser{User: store.User{ID: uuid.NewString(), Login: login,
			DisplayName: name, Locale: locale, CreatedAt: now, UpdatedAt: now}, SkipInvitation: true, Identity: ident,
			OnCreate: s.onUserCreate})
		if !errors.Is(err, store.ErrLoginTaken) {
			return u, err
		}
	}
	return User{}, store.ErrLoginTaken
}

// truncate cuts s to at most n runes.
func truncate(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}
