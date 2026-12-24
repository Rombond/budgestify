package api_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"

	"github.com/Rombond/budgestify/backend/internal/api"
	"github.com/Rombond/budgestify/backend/internal/auth"
	"github.com/Rombond/budgestify/backend/internal/connections"
	"github.com/Rombond/budgestify/backend/internal/connector"
	"github.com/Rombond/budgestify/backend/internal/ledger"
	"github.com/Rombond/budgestify/backend/internal/notify"
	"github.com/Rombond/budgestify/backend/internal/portfolio"
	"github.com/Rombond/budgestify/backend/internal/secretbox"
	"github.com/Rombond/budgestify/backend/internal/store"
)

// clock is a settable time source shared by the server and the fake identity provider.
type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *clock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

type env struct {
	t     *testing.T
	url   string
	clock *clock
	idp   *fakeIDP
	// push records Web Push sends; notify is the service behind the API (for Sweep)
	push   *fakeSender
	notify *notify.Service
	// out records channel deliveries (ntfy, Telegram, Push relay); st is the store behind everything
	out *fakeChannels
	st  *store.Store
	// bank is the fake aggregator behind Bank connections; conns the service (for SyncAll)
	bank  *connector.Fake
	conns *connections.Service
	// prices is the fake provider behind the portfolio, which is the service (for RefreshPrices, Snapshot)
	prices    *portfolio.FakePrices
	portfolio *portfolio.Service
}

// newEnv runs the real API router on a temp SQLite store. With oidc, a fake identity provider is configured.
type envCfg struct {
	oidc, autoCreate, trustProxy bool
	noConnections                bool   // the server has no Plaid configuration
	noRelay                      bool   // the server has no Push relay
	issuer                       string // overrides the fake provider's URL (an unreachable provider)
}

func newEnv(t *testing.T, oidc, autoCreate bool) *env {
	t.Helper()
	return newEnvWith(t, envCfg{oidc: oidc, autoCreate: autoCreate})
}

func newEnvWith(t *testing.T, cfg envCfg) *env {
	t.Helper()
	st, err := store.Open(context.Background(), "sqlite:"+filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	e := &env{t: t, clock: &clock{t: time.Date(2026, 11, 18, 12, 0, 0, 0, time.UTC)}}
	var h http.Handler
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { h.ServeHTTP(w, r) }))
	t.Cleanup(srv.Close)
	e.url = srv.URL
	opts := auth.Options{Now: e.clock.now, OnUserCreate: ledger.SeedPersonalCategories}
	if cfg.oidc {
		e.idp = newFakeIDP(t, e.clock)
		issuer := e.idp.url
		if cfg.issuer != "" {
			issuer = cfg.issuer
		}
		opts.OIDC = auth.OIDCConfig{Issuer: issuer, ClientID: "budgestify", ClientSecret: "s3cret",
			RedirectURL: srv.URL + "/api/v1/auth/oidc/callback", AutoCreate: cfg.autoCreate}
	}
	led := ledger.New(st, ledger.Options{Now: e.clock.now})
	e.push = &fakeSender{gone: map[string]bool{}}
	e.out = &fakeChannels{fail: map[string]error{}}
	e.st = st
	chanBox, err3 := secretbox.New(bytes.Repeat([]byte{7}, 32))
	if err3 != nil {
		t.Fatal(err3)
	}
	var err2 error
	e.notify, err2 = notify.New(context.Background(), st, led, notify.Options{Now: e.clock.now,
		NewSender: func(store.VAPIDKeys) notify.Sender { return e.push }, Box: chanBox, Channels: e.out,
		Relay: !cfg.noRelay, Outbound: notify.Outbound{
			Ntfy:    []notify.Origin{{Scheme: "https", Host: "ntfy.example.com", Port: "443"}, {Scheme: "http", Host: "ntfy.lan", Port: "8080"}},
			Private: []notify.Origin{{Scheme: "http", Host: "ntfy.lan", Port: "8080"}}}})
	if err2 != nil {
		t.Fatal(err2)
	}
	e.bank = connector.NewFake()
	box, err2 := secretbox.New(bytes.Repeat([]byte{42}, 32))
	if err2 != nil {
		t.Fatal(err2)
	}
	e.prices = portfolio.NewFakePrices()
	e.prices.Now = e.clock.now
	e.portfolio = portfolio.New(st, led, portfolio.Options{Prices: e.prices, Now: e.clock.now})
	e.conns = connections.New(st, led, e.bank, box, connections.Options{Now: e.clock.now, Holdings: e.portfolio})
	if cfg.noConnections {
		e.conns = nil
	}
	h = api.NewHandler(api.Options{Auth: auth.New(st, opts), Ledger: led, Portfolio: e.portfolio, Notify: e.notify, Connections: e.conns,
		TrustProxy: cfg.trustProxy})
	return e
}

// client is a browser: it keeps cookies and follows redirects.
func (e *env) client() *http.Client {
	jar, _ := cookiejar.New(nil)
	return &http.Client{Jar: jar}
}

type resp struct {
	status int
	header http.Header
	body   map[string]any
	list   []any
}

func (e *env) do(c *http.Client, method, path string, body any) resp {
	e.t.Helper()
	var rd *bytes.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	} else {
		rd = bytes.NewReader(nil)
	}
	req, _ := http.NewRequest(method, e.url+path, rd)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := c.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	if cc := res.Header.Get("Cache-Control"); strings.HasPrefix(res.Request.URL.String(), e.url+"/api") && cc != "no-store" {
		e.t.Errorf("%s %s = %d with Cache-Control %q, want no-store", method, path, res.StatusCode, cc)
	}
	r := resp{status: res.StatusCode, header: res.Header}
	raw := new(bytes.Buffer)
	_, _ = raw.ReadFrom(res.Body)
	if json.Unmarshal(raw.Bytes(), &r.body) != nil {
		_ = json.Unmarshal(raw.Bytes(), &r.list)
	}
	return r
}

// raw sends body as is with the given headers (no cookie jar, no redirects).
func (e *env) raw(method, path, body string, headers map[string]string) resp {
	e.t.Helper()
	req, _ := http.NewRequest(method, e.url+path, strings.NewReader(body))
	for k, v := range headers {
		if k == "Host" {
			req.Host = v
		}
		req.Header.Set(k, v)
	}
	res, err := http.DefaultTransport.RoundTrip(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	r := resp{status: res.StatusCode, header: res.Header}
	b := new(bytes.Buffer)
	_, _ = b.ReadFrom(res.Body)
	if json.Unmarshal(b.Bytes(), &r.body) != nil {
		_ = json.Unmarshal(b.Bytes(), &r.list)
	}
	return r
}

func (r resp) code() string { s, _ := r.body["code"].(string); return s }

func (e *env) expect(r resp, status int, code string) {
	e.t.Helper()
	if r.status != status || (code != "" && r.code() != code) {
		e.t.Fatalf("got %d %v, want %d %s", r.status, r.body, status, code)
	}
}

func reg(login, password, invitation string) map[string]any {
	m := map[string]any{"login": login, "displayName": login, "password": password}
	if invitation != "" {
		m["invitation"] = invitation
	}
	return m
}

func (e *env) invite(admin *http.Client, body any) string {
	e.t.Helper()
	tok, _ := e.inviteWithID(admin, body)
	return tok
}

func (e *env) inviteWithID(admin *http.Client, body any) (token, id string) {
	e.t.Helper()
	r := e.do(admin, "POST", "/api/v1/invitations", body)
	e.expect(r, 201, "")
	return r.body["token"].(string), r.body["id"].(string)
}

func TestFirstUserBecomesAdminThenRegistrationNeedsInvite(t *testing.T) {
	e := newEnv(t, false, false)
	admin := e.client()
	r := e.do(admin, "POST", "/api/v1/auth/register", reg("Alice", "correct horse", ""))
	e.expect(r, 201, "")
	if r.body["isAdmin"] != true {
		t.Fatalf("first user isAdmin = %v", r.body["isAdmin"])
	}
	e.expect(e.do(admin, "GET", "/api/v1/me", nil), 200, "")

	bob := e.client()
	e.expect(e.do(bob, "POST", "/api/v1/auth/register", reg("bob", "correct horse", "")), 403, "invitation_required")
	e.expect(e.do(bob, "POST", "/api/v1/auth/register", reg("bob", "correct horse", "made-up")), 403, "invitation_invalid")

	tok := e.invite(admin, nil)
	r = e.do(bob, "POST", "/api/v1/auth/register", reg("bob", "correct horse", tok))
	e.expect(r, 201, "")
	if r.body["isAdmin"] != false {
		t.Fatalf("invited user isAdmin = %v", r.body["isAdmin"])
	}
	// single use
	e.expect(e.do(e.client(), "POST", "/api/v1/auth/register", reg("carol", "correct horse", tok)), 403, "invitation_invalid")
	// a non-admin cannot invite
	e.expect(e.do(bob, "POST", "/api/v1/invitations", nil), 403, "forbidden")
	// logins are unique ignoring case
	tok2 := e.invite(admin, nil)
	e.expect(e.do(e.client(), "POST", "/api/v1/auth/register", reg("ALICE", "correct horse", tok2)), 409, "login_taken")
}

func TestExpiredAndRevokedInvitations(t *testing.T) {
	e := newEnv(t, false, false)
	admin := e.client()
	e.expect(e.do(admin, "POST", "/api/v1/auth/register", reg("alice", "correct horse", "")), 201, "")
	short := e.invite(admin, map[string]any{"expiresInHours": 1})
	revoked, id := e.inviteWithID(admin, nil)
	e.expect(e.do(admin, "DELETE", "/api/v1/invitations/"+id, nil), 204, "")
	e.expect(e.do(admin, "DELETE", "/api/v1/invitations/nope", nil), 404, "not_found")
	e.clock.advance(61 * time.Minute)

	e.expect(e.do(e.client(), "POST", "/api/v1/auth/register", reg("bob", "correct horse", short)), 403, "invitation_invalid")
	e.expect(e.do(e.client(), "POST", "/api/v1/auth/register", reg("bob", "correct horse", revoked)), 403, "invitation_invalid")
	statuses := map[string]bool{}
	list := e.do(admin, "GET", "/api/v1/invitations", nil)
	e.expect(list, 200, "")
	for _, i := range list.list {
		statuses[i.(map[string]any)["status"].(string)] = true
	}
	if !statuses["expired"] || !statuses["revoked"] {
		t.Fatalf("statuses = %v, want expired and revoked", statuses)
	}
}

func TestLoginLogoutAndMe(t *testing.T) {
	e := newEnv(t, false, false)
	e.expect(e.do(e.client(), "POST", "/api/v1/auth/register", reg("alice", "correct horse", "")), 201, "")

	c := e.client()
	e.expect(e.do(c, "GET", "/api/v1/me", nil), 401, "unauthorized")
	e.expect(e.do(c, "POST", "/api/v1/auth/login", map[string]any{"login": "alice", "password": "wrong horse"}), 401, "invalid_credentials")
	e.expect(e.do(c, "POST", "/api/v1/auth/login", map[string]any{"login": "nobody", "password": "wrong horse"}), 401, "invalid_credentials")
	r := e.do(c, "POST", "/api/v1/auth/login", map[string]any{"login": "Alice", "password": "correct horse"})
	e.expect(r, 200, "")
	if sc := r.header.Get("Set-Cookie"); !containsAll(sc, "budgestify_session=", "HttpOnly", "SameSite=Lax") {
		t.Fatalf("Set-Cookie = %q", sc)
	}
	me := e.do(c, "GET", "/api/v1/me", nil)
	e.expect(me, 200, "")
	if me.body["login"] != "alice" || me.body["hasPassword"] != true {
		t.Fatalf("me = %v", me.body)
	}
	e.expect(e.do(c, "POST", "/api/v1/auth/logout", nil), 204, "")
	e.expect(e.do(c, "GET", "/api/v1/me", nil), 401, "unauthorized")
}

// The browser keeps nothing of the API, whatever the answer: after a logout, the next person could read it there.
func TestAnswersAreNeverStored(t *testing.T) {
	e := newEnv(t, true, false)
	c := e.client()
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	e.expect(e.do(c, "POST", "/api/v1/auth/register", reg("alice", "correct horse", "")), 201, "")
	for _, tc := range []struct {
		method, path string
		headers      map[string]string
		status       int
	}{
		{"GET", "/api/v1/me", nil, 401},
		{"GET", "/api/v1/transactions?limit=x", nil, 400},
		{"POST", "/api/v1/auth/logout", map[string]string{"Origin": "https://evil.example"}, 403},
		{"GET", "/api", nil, 404},
		{"GET", "/api/v1/nothing", nil, 404},
		{"DELETE", "/api/v1/health", nil, 405},
		{"GET", "/api/v1/auth/oidc/login", nil, 302},
	} {
		req, _ := http.NewRequest(tc.method, e.url+tc.path, nil)
		for k, v := range tc.headers {
			req.Header.Set(k, v)
		}
		res, err := (&http.Client{CheckRedirect: c.CheckRedirect}).Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		if cc := res.Header.Get("Cache-Control"); res.StatusCode != tc.status || cc != "no-store" {
			t.Errorf("%s %s = %d with Cache-Control %q, want %d with no-store", tc.method, tc.path, res.StatusCode, cc, tc.status)
		}
	}
	e.expect(e.do(c, "GET", "/api/v1/me", nil), 200, "") // do checks the header of every answer
	out := e.do(c, "POST", "/api/v1/auth/logout", nil)
	e.expect(out, 204, "")
	if got := out.header.Get("Clear-Site-Data"); got != `"cache"` {
		t.Errorf("logout: Clear-Site-Data = %q", got)
	}
}

func TestLoginRotatesSession(t *testing.T) {
	e := newEnv(t, false, false)
	c := e.client()
	e.expect(e.do(c, "POST", "/api/v1/auth/register", reg("alice", "correct horse", "")), 201, "")
	u, _ := url.Parse(e.url)
	before := c.Jar.Cookies(u)[0].Value
	e.expect(e.do(c, "POST", "/api/v1/auth/login", map[string]any{"login": "alice", "password": "correct horse"}), 200, "")
	if c.Jar.Cookies(u)[0].Value == before {
		t.Fatal("login kept the old session token")
	}
	// the old token no longer works
	old := e.client()
	old.Jar.SetCookies(u, []*http.Cookie{{Name: api.SessionCookie, Value: before}})
	e.expect(e.do(old, "GET", "/api/v1/me", nil), 401, "unauthorized")
}

func TestCrossOriginWriteIsRefused(t *testing.T) {
	e := newEnv(t, false, false)
	req, _ := http.NewRequest("POST", e.url+"/api/v1/auth/logout", nil)
	req.Header.Set("Origin", "https://evil.example")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != 403 {
		t.Fatalf("status = %d, want 403", res.StatusCode)
	}
}

func TestLoginRateLimit(t *testing.T) {
	e := newEnv(t, false, false)
	e.expect(e.do(e.client(), "POST", "/api/v1/auth/register", reg("alice", "correct horse", "")), 201, "")
	c := e.client()
	for range 5 {
		e.expect(e.do(c, "POST", "/api/v1/auth/login", map[string]any{"login": "alice", "password": "bad password"}), 401, "invalid_credentials")
	}
	r := e.do(c, "POST", "/api/v1/auth/login", map[string]any{"login": "alice", "password": "correct horse"})
	e.expect(r, 429, "rate_limited")
	if r.header.Get("Retry-After") != "900" {
		t.Fatalf("Retry-After = %q, want 900", r.header.Get("Retry-After"))
	}
	e.clock.advance(15 * time.Minute)
	e.expect(e.do(c, "POST", "/api/v1/auth/login", map[string]any{"login": "alice", "password": "correct horse"}), 200, "")

	// per IP: 20 failures over different logins block every login from that IP
	for i := range 20 {
		e.do(c, "POST", "/api/v1/auth/login", map[string]any{"login": "x" + string(rune('a'+i)), "password": "bad password"})
	}
	e.expect(e.do(c, "POST", "/api/v1/auth/login", map[string]any{"login": "alice", "password": "correct horse"}), 429, "rate_limited")
}

func TestSessionExpiry(t *testing.T) {
	e := newEnv(t, false, false)
	c := e.client()
	e.expect(e.do(c, "POST", "/api/v1/auth/register", reg("alice", "correct horse", "")), 201, "")

	// idle: 14 days without use
	e.clock.advance(14*24*time.Hour - time.Minute)
	e.expect(e.do(c, "GET", "/api/v1/me", nil), 200, "")
	e.clock.advance(14 * 24 * time.Hour)
	e.expect(e.do(c, "GET", "/api/v1/me", nil), 401, "unauthorized")

	// absolute: 30 days after login even when used every day
	e.expect(e.do(c, "POST", "/api/v1/auth/login", map[string]any{"login": "alice", "password": "correct horse"}), 200, "")
	for range 29 {
		e.clock.advance(24 * time.Hour)
		e.expect(e.do(c, "GET", "/api/v1/me", nil), 200, "")
	}
	e.clock.advance(24 * time.Hour)
	e.expect(e.do(c, "GET", "/api/v1/me", nil), 401, "unauthorized")
}

func TestOIDCAutoCreate(t *testing.T) {
	e := newEnv(t, true, true)
	e.idp.subject, e.idp.username = "sub-1", "alice"
	c := e.client()
	e.do(c, "GET", "/api/v1/auth/oidc/login", nil) // provider round trip, ends on the web app
	me := e.do(c, "GET", "/api/v1/me", nil)
	e.expect(me, 200, "")
	if me.body["login"] != "alice" || me.body["hasPassword"] != false || me.body["isAdmin"] != true {
		t.Fatalf("me = %v", me.body)
	}
	// the same subject logs into the same user
	c2 := e.client()
	e.do(c2, "GET", "/api/v1/auth/oidc/login", nil)
	if e.do(c2, "GET", "/api/v1/me", nil).body["id"] != me.body["id"] {
		t.Fatal("second OIDC login made another user")
	}
	// a new subject with a taken username gets a suffixed login and no admin
	e.idp.subject = "sub-2"
	c3 := e.client()
	e.do(c3, "GET", "/api/v1/auth/oidc/login", nil)
	if m := e.do(c3, "GET", "/api/v1/me", nil).body; m["login"] != "alice-2" || m["isAdmin"] != false {
		t.Fatalf("second user = %v", m)
	}
}

func TestOIDCWithoutAutoCreate(t *testing.T) {
	e := newEnv(t, true, false)
	e.idp.subject, e.idp.username = "sub-1", "alice"
	c := e.client()
	c.CheckRedirect = func(req *http.Request, _ []*http.Request) error {
		if req.URL.Path == "/login" {
			return http.ErrUseLastResponse
		}
		return nil
	}
	r := e.do(c, "GET", "/api/v1/auth/oidc/login", nil)
	if r.status != 302 || r.header.Get("Location") != "/login?error=oidc_no_account" {
		t.Fatalf("unknown subject: %d %s", r.status, r.header.Get("Location"))
	}
	e.expect(e.do(c, "GET", "/api/v1/me", nil), 401, "unauthorized")

	// a GET login with a session never links
	e.expect(e.do(c, "POST", "/api/v1/auth/register", reg("alice", "correct horse", "")), 201, "")
	r = e.do(c, "GET", "/api/v1/auth/oidc/login", nil)
	if r.header.Get("Location") != "/login?error=oidc_no_account" {
		t.Fatalf("GET login with a session: %d %s", r.status, r.header.Get("Location"))
	}
	// the explicit link: POST returns the provider URL, the browser follows it
	link := e.do(c, "POST", "/api/v1/auth/oidc/link", map[string]any{"currentPassword": testPassword})
	e.expect(link, 200, "")
	if to := followToApp(t, c, link.body["url"].(string)); to != "/settings/security?linked=1" {
		t.Fatalf("link ends on %s", to)
	}
	fresh := e.client()
	e.do(fresh, "GET", "/api/v1/auth/oidc/login", nil)
	if m := e.do(fresh, "GET", "/api/v1/me", nil); m.status != 200 || m.body["login"] != "alice" {
		t.Fatalf("linked login: %d %v", m.status, m.body)
	}
}

// followToApp follows the provider round trip from url and returns the web app location it ends on.
func followToApp(t *testing.T, c *http.Client, url string) string {
	t.Helper()
	cc := *c
	cc.CheckRedirect = func(req *http.Request, _ []*http.Request) error {
		if !strings.HasPrefix(req.URL.Path, "/api/") && req.URL.Path != "/authorize" {
			return http.ErrUseLastResponse
		}
		return nil
	}
	res, err := cc.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	return res.Header.Get("Location")
}

func TestOIDCLinkFailureReturnsToSecuritySettings(t *testing.T) {
	e := newEnv(t, true, false)
	e.idp.subject, e.idp.badNonce = "sub-1", true
	c := e.client()
	e.expect(e.do(c, "POST", "/api/v1/auth/register", reg("alice", "correct horse", "")), 201, "")
	link := e.do(c, "POST", "/api/v1/auth/oidc/link", map[string]any{"currentPassword": testPassword})
	e.expect(link, 200, "")
	if to := followToApp(t, c, link.body["url"].(string)); to != "/settings/security?error=oidc_failed" {
		t.Fatalf("failed link ends on %s", to)
	}
}

func TestOIDCCallbackNeedsTheBrowserThatStartedIt(t *testing.T) {
	e := newEnv(t, true, true)
	e.idp.subject = "sub-1"
	attacker := e.client()
	attacker.CheckRedirect = func(req *http.Request, _ []*http.Request) error {
		if req.URL.Path == "/api/v1/auth/oidc/callback" {
			return http.ErrUseLastResponse // keep the callback URL instead of following it
		}
		return nil
	}
	r := e.do(attacker, "GET", "/api/v1/auth/oidc/login", nil)
	callback := r.header.Get("Location")
	if callback == "" {
		t.Fatalf("no callback redirect: %d", r.status)
	}
	victim := e.client()
	victim.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	u, _ := url.Parse(callback)
	r = e.do(victim, "GET", u.RequestURI(), nil)
	if r.header.Get("Location") != "/login?error=oidc_failed" {
		t.Fatalf("callback without state cookie: %d %s", r.status, r.header.Get("Location"))
	}
}

func TestLogoutEndsTheTokenForGood(t *testing.T) {
	e := newEnv(t, false, false)
	c := e.client()
	e.expect(e.do(c, "POST", "/api/v1/auth/register", reg("alice", "correct horse", "")), 201, "")
	u, _ := url.Parse(e.url)
	tok := c.Jar.Cookies(u)[0].Value
	e.expect(e.do(c, "POST", "/api/v1/auth/logout", nil), 204, "")
	replay := e.raw("GET", "/api/v1/me", "", map[string]string{"Cookie": api.SessionCookie + "=" + tok})
	e.expect(replay, 401, "unauthorized")
}

func TestConcurrentWrongLoginsAreLimited(t *testing.T) {
	e := newEnv(t, false, false)
	e.expect(e.do(e.client(), "POST", "/api/v1/auth/register", reg("alice", "correct horse", "")), 201, "")
	var wrong, limited atomic.Int32
	var wg sync.WaitGroup
	for range 40 {
		wg.Go(func() {
			r := e.raw("POST", "/api/v1/auth/login", `{"login":"alice","password":"bad password"}`,
				map[string]string{"Content-Type": "application/json"})
			switch r.status {
			case 401:
				wrong.Add(1)
			case 429:
				limited.Add(1)
			}
		})
	}
	wg.Wait()
	if wrong.Load() != 5 || limited.Load() != 35 {
		t.Fatalf("401s = %d, 429s = %d; want 5 and 35", wrong.Load(), limited.Load())
	}
}

func TestOversizedInputIsRefused(t *testing.T) {
	e := newEnv(t, false, false)
	js := map[string]string{"Content-Type": "application/json"}
	big := `{"login":"alice","password":"` + strings.Repeat("a", 70<<10) + `"}`
	if r := e.raw("POST", "/api/v1/auth/login", big, js); r.status != 413 {
		t.Fatalf("70 KiB body = %d, want 413", r.status)
	}
	e.expect(e.raw("POST", "/api/v1/auth/login", `{"login":"`+strings.Repeat("a", 192)+`","password":"x"}`, js), 400, "bad_request")
	e.expect(e.raw("POST", "/api/v1/auth/login", `{"login":"alice","password":"`+strings.Repeat("a", 1025)+`"}`, js), 400, "bad_request")
}

func TestRequestsAreValidatedAgainstTheSpec(t *testing.T) {
	e := newEnv(t, false, false)
	admin := e.client()
	e.expect(e.do(admin, "POST", "/api/v1/auth/register", reg("alice", "correct horse", "")), 201, "")
	js := map[string]string{"Content-Type": "application/json"}
	e.expect(e.raw("POST", "/api/v1/auth/login", `{"login":"alice","password":"x","admin":true}`, js), 400, "bad_request")
	e.expect(e.raw("POST", "/api/v1/auth/login", `{"login":"alice","password":"correct horse"}`,
		map[string]string{"Content-Type": "text/plain"}), 400, "bad_request")
	for _, h := range []string{`{"expiresInHours":0}`, `{"expiresInHours":721}`, `{"expiresInHours":9223372036854775807}`} {
		e.expect(e.do(admin, "POST", "/api/v1/invitations", json.RawMessage(h)), 400, "bad_request")
	}
}

func TestRegistrationChecksTheInvitationBeforeTheLogin(t *testing.T) {
	e := newEnv(t, false, false)
	e.expect(e.do(e.client(), "POST", "/api/v1/auth/register", reg("alice", "correct horse", "")), 201, "")
	e.expect(e.do(e.client(), "POST", "/api/v1/auth/register", reg("alice", "correct horse", "")), 403, "invitation_required")
	e.expect(e.do(e.client(), "POST", "/api/v1/auth/register", reg("alice", "correct horse", "bogus")), 403, "invitation_invalid")
}

func TestOriginAndRefererChecks(t *testing.T) {
	e := newEnv(t, false, false)
	host := strings.TrimPrefix(e.url, "http://")
	for _, tc := range []struct {
		header, value string
		status        int
	}{
		{"Origin", e.url, 204},
		{"Origin", "https://" + host, 403}, // same host, other scheme
		{"Origin", "https://evil.example", 403},
		{"Referer", e.url + "/settings", 204},
		{"Referer", "https://evil.example/x", 403},
	} {
		if r := e.raw("POST", "/api/v1/auth/logout", "", map[string]string{tc.header: tc.value}); r.status != tc.status {
			t.Errorf("%s %s = %d, want %d", tc.header, tc.value, r.status, tc.status)
		}
	}
}

func TestDefaultPortsAreNormalised(t *testing.T) {
	e := newEnvWith(t, envCfg{trustProxy: true})
	r := e.raw("POST", "/api/v1/auth/logout", "", map[string]string{"Origin": "https://budget.example",
		"Host": "budget.example:443", "X-Forwarded-Proto": "https"})
	if r.status != 204 {
		t.Fatalf("https origin vs host:443 = %d, want 204", r.status)
	}
}

func TestSecureCookieUsesHostPrefix(t *testing.T) {
	e := newEnvWith(t, envCfg{trustProxy: true})
	r := e.raw("POST", "/api/v1/auth/register", `{"login":"alice","displayName":"Alice","password":"correct horse"}`,
		map[string]string{"Content-Type": "application/json", "X-Forwarded-Proto": "https"})
	e.expect(r, 201, "")
	if sc := r.header.Get("Set-Cookie"); !containsAll(sc, "__Host-budgestify_session=", "Secure", "Path=/") {
		t.Fatalf("Set-Cookie = %q", sc)
	}
}

func TestOIDCNonceMismatchIsRefused(t *testing.T) {
	e := newEnv(t, true, true)
	e.idp.subject, e.idp.badNonce = "sub-1", true
	c := e.client()
	c.CheckRedirect = func(req *http.Request, _ []*http.Request) error {
		if req.URL.Path == "/login" {
			return http.ErrUseLastResponse
		}
		return nil
	}
	r := e.do(c, "GET", "/api/v1/auth/oidc/login", nil)
	if r.header.Get("Location") != "/login?error=oidc_failed" {
		t.Fatalf("bad nonce: %d %s", r.status, r.header.Get("Location"))
	}
	e.expect(e.do(c, "GET", "/api/v1/me", nil), 401, "unauthorized")
}

func TestOIDCProviderDownRedirectsToUnavailable(t *testing.T) {
	down := httptest.NewServer(http.NotFoundHandler())
	down.Close()
	e := newEnvWith(t, envCfg{oidc: true, autoCreate: true, issuer: down.URL})
	r := e.raw("GET", "/api/v1/auth/oidc/login", "", nil)
	if r.status != 302 || r.header.Get("Location") != "/login?error=oidc_unavailable" {
		t.Fatalf("provider down: %d %s", r.status, r.header.Get("Location"))
	}
}

func TestOIDCClaimsAreLengthCapped(t *testing.T) {
	e := newEnv(t, true, true)
	e.idp.subject, e.idp.username, e.idp.name = "sub-1", "alice", strings.Repeat("N", 500)
	c := e.client()
	e.do(c, "GET", "/api/v1/auth/oidc/login", nil)
	me := e.do(c, "GET", "/api/v1/me", nil)
	e.expect(me, 200, "")
	if n, l := len(me.body["displayName"].(string)), len(me.body["locale"].(string)); n > 100 || l > 35 {
		t.Fatalf("displayName %d chars, locale %d chars", n, l)
	}
}

func containsAll(s string, subs ...string) bool {
	for _, x := range subs {
		if !bytes.Contains([]byte(s), []byte(x)) {
			return false
		}
	}
	return true
}

// fakeIDP is an OIDC provider: discovery, an authorize endpoint that logs in `subject` at once, a token endpoint
// that checks the PKCE verifier, and RS256-signed ID tokens.
type fakeIDP struct {
	t                 *testing.T
	url               string
	clock             *clock
	key               *rsa.PrivateKey
	subject, username string
	name              string
	badNonce          bool
	mu                sync.Mutex
	codes             map[string]grant
}

type grant struct{ nonce, challenge, subject, username, name, clientID string }

func newFakeIDP(t *testing.T, c *clock) *fakeIDP {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeIDP{t: t, clock: c, key: key, codes: map[string]grant{}}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /.well-known/openid-configuration", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"issuer": f.url, "authorization_endpoint": f.url + "/authorize",
			"token_endpoint": f.url + "/token", "jwks_uri": f.url + "/jwks",
			"id_token_signing_alg_values_supported": []string{"RS256"}, "response_types_supported": []string{"code"},
			"subject_types_supported": []string{"public"}})
	})
	mux.HandleFunc("GET /jwks", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: &key.PublicKey, KeyID: "k1", Algorithm: "RS256", Use: "sig"}}})
	})
	mux.HandleFunc("GET /authorize", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("code_challenge_method") != "S256" || q.Get("nonce") == "" || q.Get("state") == "" {
			http.Error(w, "missing pkce, nonce or state", 400)
			return
		}
		code := rand.Text()
		f.mu.Lock()
		f.codes[code] = grant{nonce: q.Get("nonce"), challenge: q.Get("code_challenge"), subject: f.subject,
			username: f.username, name: f.name, clientID: q.Get("client_id")}
		if f.badNonce {
			g := f.codes[code]
			g.nonce = "not-the-nonce"
			f.codes[code] = g
		}
		f.mu.Unlock()
		back, _ := url.Parse(q.Get("redirect_uri"))
		back.RawQuery = url.Values{"code": {code}, "state": {q.Get("state")}}.Encode()
		http.Redirect(w, r, back.String(), http.StatusFound)
	})
	mux.HandleFunc("POST /token", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		f.mu.Lock()
		g, ok := f.codes[r.Form.Get("code")]
		delete(f.codes, r.Form.Get("code"))
		f.mu.Unlock()
		sum := sha256.Sum256([]byte(r.Form.Get("code_verifier")))
		if !ok || base64.RawURLEncoding.EncodeToString(sum[:]) != g.challenge {
			http.Error(w, `{"error":"invalid_grant"}`, 400)
			return
		}
		signer, _ := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: f.key},
			(&jose.SignerOptions{}).WithType("JWT").WithHeader("kid", "k1"))
		now := f.clock.now()
		idt, err := jwt.Signed(signer).Claims(jwt.Claims{Issuer: f.url, Subject: g.subject, Audience: jwt.Audience{g.clientID},
			IssuedAt: jwt.NewNumericDate(now), Expiry: jwt.NewNumericDate(now.Add(5 * time.Minute))}).
			Claims(map[string]any{"nonce": g.nonce, "preferred_username": g.username, "name": g.name,
				"locale": strings.Repeat("x", 100)}).Serialize()
		if err != nil {
			t.Error(err)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "at", "token_type": "Bearer", "id_token": idt, "expires_in": 300})
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	f.url = srv.URL
	return f
}

// The provider's session is someone else's, who already has a User here: linking must not log this browser in as them.
func TestOIDCLinkNeverSwitchesUser(t *testing.T) {
	e := newEnv(t, true, true)
	ann, bob := e.client(), e.client()
	e.expect(e.do(ann, "POST", "/api/v1/auth/register", reg("ann", "correct horse", "")), 201, "")
	e.idp.subject, e.idp.username = "sub-bob", "bob"
	e.do(bob, "GET", "/api/v1/auth/oidc/login", nil) // bob's User, from his identity
	link := e.do(ann, "POST", "/api/v1/auth/oidc/link", map[string]any{"currentPassword": testPassword})
	e.expect(link, 200, "")
	if to := followToApp(t, ann, link.body["url"].(string)); to != "/settings/security?error=oidc_already_linked" {
		t.Errorf("the link ends on %s", to)
	}
	if m := e.do(ann, "GET", "/api/v1/me", nil); m.body["login"] != "ann" {
		t.Errorf("ann is now %v", m.body["login"])
	}
}

func TestLoginLimitCountsAnIPv6NetworkAsOneClient(t *testing.T) {
	e := newEnvWith(t, envCfg{trustProxy: true})
	login := func(ip string, i int) resp {
		return e.raw("POST", "/api/v1/auth/login", fmt.Sprintf(`{"login":"nobody%d","password":"wrong horse"}`, i),
			map[string]string{"Content-Type": "application/json", "X-Forwarded-For": ip})
	}
	for i := range 20 {
		e.expect(login(fmt.Sprintf("2001:db8:1:2::%x", i+1), i), 401, "invalid_credentials")
	}
	e.expect(login("2001:db8:1:2:ffff::1", 20), 429, "rate_limited")
	e.expect(login("2001:db8:1:3::1", 21), 401, "invalid_credentials") // another network

	for i := range 20 { // IPv4 stays per address, however it is written
		e.expect(login("::ffff:192.0.2.1", 30+i), 401, "invalid_credentials")
	}
	e.expect(login("192.0.2.1", 50), 429, "rate_limited")
	e.expect(login("::ffff:192.0.2.2", 51), 401, "invalid_credentials")
}

func TestOIDCLoginsAreLimitedPerClient(t *testing.T) {
	e := newEnvWith(t, envCfg{oidc: true, trustProxy: true})
	start := func(ip, query string) string {
		r := e.raw("GET", "/api/v1/auth/oidc/login"+query, "", map[string]string{"X-Forwarded-For": ip})
		e.expect(r, 302, "")
		return r.header.Get("Location")
	}
	for i := range 30 {
		if to := start(fmt.Sprintf("2001:db8::%x", i+1), ""); !strings.HasPrefix(to, e.idp.url) {
			t.Fatalf("login %d went to %q", i, to)
		}
	}
	if to := start("2001:db8::ffff", ""); to != "/login?error=rate_limited" {
		t.Fatalf("past the limit: %q", to)
	}
	if to := start("2001:db8::ffff", "?appChallenge="+strings.Repeat("a", 43)); to != "budgestify://auth?error=rate_limited" {
		t.Fatalf("past the limit, from an app: %q", to)
	}
	if to := start("192.0.2.1", ""); !strings.HasPrefix(to, e.idp.url) {
		t.Fatalf("another client went to %q", to)
	}
	e.clock.advance(15 * time.Minute)
	if to := start("2001:db8::1", ""); !strings.HasPrefix(to, e.idp.url) {
		t.Fatalf("after the window: %q", to)
	}
}

func (e *env) link(c *http.Client) {
	e.t.Helper()
	r := e.do(c, "POST", "/api/v1/auth/oidc/link", map[string]any{"currentPassword": testPassword})
	e.expect(r, 200, "")
	if to := followToApp(e.t, c, r.body["url"].(string)); to != "/settings/security?linked=1" {
		e.t.Fatalf("the link ends on %s", to)
	}
}

// Whoever holds a session for a minute must not leave with a way to log in that every recovery keeps.
func TestALinkedIdentityIsConfirmedShownAndRemoved(t *testing.T) {
	e := newEnv(t, true, false)
	ann := e.client()
	e.expect(e.do(ann, "POST", "/api/v1/auth/register", reg("ann", testPassword, "")), 201, "")
	e.expect(e.do(ann, "POST", "/api/v1/auth/oidc/link", nil), 403, "invalid_credentials")
	e.expect(e.do(ann, "POST", "/api/v1/auth/oidc/link", map[string]any{"currentPassword": "not my password"}), 403, "invalid_credentials")

	// loginAs is a login at the provider as subject, in a new browser
	loginAs := func(subject string) (*http.Client, int) {
		e.idp.subject = subject
		c := e.client()
		followToApp(t, c, e.url+"/api/v1/auth/oidc/login")
		return c, e.do(c, "GET", "/api/v1/me", nil).status
	}
	e.idp.subject, e.idp.username = "sub-ann", "ann@idp"
	e.link(ann)
	e.idp.subject, e.idp.username = "sub-eve", "eve@idp"
	e.clock.advance(time.Minute)
	e.link(ann)
	// a password change keeps both, and the User sees which one is not theirs
	e.expect(e.do(ann, "PUT", "/api/v1/me/password", map[string]any{"currentPassword": testPassword, "newPassword": pw2}), 204, "")
	eve, status := loginAs("sub-eve")
	if status != 200 {
		t.Fatalf("eve = %d", status)
	}
	list := e.do(ann, "GET", "/api/v1/me/identities", nil).list
	if len(list) != 2 || list[0].(map[string]any)["name"] != "ann@idp" || list[1].(map[string]any)["name"] != "eve@idp" {
		t.Fatalf("identities = %v", list)
	}
	id := list[1].(map[string]any)["id"].(string)
	other := e.client()
	e.expect(e.do(other, "POST", "/api/v1/auth/register", reg("bob", testPassword, e.invite(ann, nil))), 201, "")
	e.expect(e.do(other, "DELETE", "/api/v1/me/identities/"+id, nil), 404, "not_found")
	e.expect(e.do(ann, "DELETE", "/api/v1/me/identities/"+id, nil), 204, "")
	e.expect(e.do(ann, "DELETE", "/api/v1/me/sessions", nil), 204, "")
	e.expect(e.do(eve, "GET", "/api/v1/me", nil), 401, "unauthorized")
	if _, status := loginAs("sub-eve"); status != 401 {
		t.Fatalf("an unlinked identity logs in: %d", status)
	}

	// the command-line reset leaves the new password as the only way in
	password, err := auth.New(e.st, auth.Options{Now: e.clock.now}).GeneratePassword(context.Background(), "ann")
	if err != nil {
		t.Fatal(err)
	}
	if _, status := loginAs("sub-ann"); status != 401 {
		t.Fatalf("an identity outlives the command-line reset: %d", status)
	}
	e.expect(e.do(ann, "POST", "/api/v1/auth/login", map[string]any{"login": "ann", "password": password}), 200, "")
}

func TestTheOnlyWayToLogInIsNotUnlinked(t *testing.T) {
	e := newEnv(t, true, true)
	e.idp.subject, e.idp.username = "sub-1", "alice"
	c := e.client()
	e.do(c, "GET", "/api/v1/auth/oidc/login", nil)
	id := e.do(c, "GET", "/api/v1/me/identities", nil).list[0].(map[string]any)["id"].(string)
	e.expect(e.do(c, "DELETE", "/api/v1/me/identities/"+id, nil), 409, "last_login_method")
	if n := len(e.do(c, "GET", "/api/v1/me/identities", nil).list); n != 1 {
		t.Fatalf("identities = %d", n)
	}
	// without password, linking needs a recent login
	e.expect(e.do(c, "POST", "/api/v1/auth/oidc/link", nil), 200, "")
	e.clock.advance(16 * time.Minute)
	e.expect(e.do(c, "POST", "/api/v1/auth/oidc/link", nil), 403, "recent_login_required")

	e.do(c, "GET", "/api/v1/auth/oidc/login", nil)
	e.expect(e.do(c, "PUT", "/api/v1/me/password", map[string]any{"newPassword": testPassword}), 204, "")
	e.expect(e.do(c, "DELETE", "/api/v1/me/identities/"+id, nil), 204, "")
}
