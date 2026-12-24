package api_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"log/slog"
	"maps"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

// app is a native app: no cookies, the token of its App session.
type app struct {
	e     *env
	token string
}

func (a app) do(method, path string, body any, headers ...string) resp {
	a.e.t.Helper()
	h := map[string]string{}
	if a.token != "" {
		h["Authorization"] = "Bearer " + a.token
	}
	for i := 0; i < len(headers); i += 2 {
		h[headers[i]] = headers[i+1]
	}
	raw := ""
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			a.e.t.Fatal(err)
		}
		raw, h["Content-Type"] = string(b), "application/json"
	}
	return a.e.raw(method, "/api/v1"+path, raw, h)
}

func (e *env) appLogin(login, device string) app {
	e.t.Helper()
	r := app{e: e}.do("POST", "/auth/app/login", map[string]any{"login": login, "password": testPassword, "deviceName": device})
	e.expect(r, 200, "")
	if r.header.Get("Set-Cookie") != "" || r.body["user"].(map[string]any)["login"] != login {
		e.t.Fatalf("app login = %v %v", r.header, r.body)
	}
	return app{e, r.body["token"].(string)}
}

func TestAnAppSessionIsOneDevicesOwn(t *testing.T) {
	e, ann, _ := ledgerUsers(t)
	phone, tablet := e.appLogin("ann", "Phone"), e.appLogin("ann", "Tablet")
	e.expect(phone.do("GET", "/me", nil), 200, "")

	// the browser sees the devices by name and ends one: the others stay
	names := map[string]string{}
	for _, s := range e.do(ann, "GET", "/api/v1/me/sessions", nil).list {
		m := s.(map[string]any)
		name, _ := m["deviceName"].(string)
		names[name] = m["id"].(string)
	}
	if len(names) != 3 || names["Phone"] == "" || names[""] == "" {
		t.Fatalf("sessions = %v", names)
	}
	e.expect(e.do(ann, "DELETE", "/api/v1/me/sessions/"+names["Phone"], nil), 204, "")
	e.expect(phone.do("GET", "/me", nil), 401, "unauthorized")
	e.expect(tablet.do("GET", "/me", nil), 200, "")

	// an app knows which session is its own, and logging in again replaces it
	mine := tablet.do("GET", "/me/sessions", nil).list
	if len(mine) != 2 {
		t.Fatalf("sessions = %v", mine)
	}
	for _, s := range mine {
		if m := s.(map[string]any); (m["current"] == true) != (m["deviceName"] == "Tablet") {
			t.Fatalf("current session = %v", m)
		}
	}
	r := tablet.do("POST", "/auth/app/login", map[string]any{"login": "ann", "password": testPassword, "deviceName": "Tablet"})
	e.expect(r, 200, "")
	e.expect(tablet.do("GET", "/me", nil), 401, "unauthorized")
	tablet.token = r.body["token"].(string)

	e.expect(tablet.do("POST", "/auth/logout", nil), 204, "")
	e.expect(tablet.do("GET", "/me", nil), 401, "unauthorized")
	e.expect(e.do(ann, "GET", "/api/v1/me", nil), 200, "")
}

func TestAppAndBrowserSessionsDoNotMix(t *testing.T) {
	e, ann, _ := ledgerUsers(t)
	phone := e.appLogin("ann", "Phone")
	u, _ := url.Parse(e.url)
	cookie := ann.Jar.Cookies(u)[0]
	asCookie := e.raw("GET", "/api/v1/me", "", map[string]string{"Cookie": cookie.Name + "=" + phone.token})
	e.expect(asCookie, 401, "unauthorized")
	e.expect(app{e, cookie.Value}.do("GET", "/me", nil), 401, "unauthorized")
	// a bad token is never saved by a good cookie
	e.expect(app{e, "nope"}.do("GET", "/me", nil, "Cookie", cookie.Name+"="+cookie.Value), 401, "unauthorized")
	e.expect(e.do(ann, "GET", "/api/v1/me", nil), 200, "")

	e.expect(app{e: e}.do("POST", "/auth/app/login", map[string]any{"login": "ann", "password": "wrong-password", "deviceName": "x"}), 401, "invalid_credentials")
	e.expect(app{e: e}.do("POST", "/auth/app/login", map[string]any{"login": "ann", "password": testPassword, "deviceName": "  "}), 400, "bad_request")
}

func TestARefusedLoginIsNotLoggedWithItsPassword(t *testing.T) {
	e := newEnv(t, false, false)
	var logs bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	defer slog.SetDefault(old)
	e.expect(app{e: e}.do("POST", "/auth/app/login", map[string]any{"login": "ann", "password": testPassword}), 400, "bad_request")
	if !strings.Contains(logs.String(), "deviceName") || strings.Contains(logs.String(), testPassword) {
		t.Fatalf("logs = %s", logs.String())
	}
}

func TestAnAppSessionOutlivesABrowsers(t *testing.T) {
	e, ann, _ := ledgerUsers(t)
	phone := e.appLogin("ann", "Phone")
	e.clock.advance(80 * 24 * time.Hour)
	e.expect(phone.do("GET", "/me", nil), 200, "")
	e.expect(e.do(ann, "GET", "/api/v1/me", nil), 401, "unauthorized")
	e.clock.advance(91 * 24 * time.Hour)
	e.expect(phone.do("GET", "/me", nil), 401, "unauthorized")

	phone = e.appLogin("ann", "Phone")
	for range 5 {
		e.clock.advance(70 * 24 * time.Hour)
		e.expect(phone.do("GET", "/me", nil), 200, "")
	}
	e.clock.advance(16 * 24 * time.Hour) // a year after login
	e.expect(phone.do("GET", "/me", nil), 401, "unauthorized")
}

func TestAnAppRegistersWithAnInvitation(t *testing.T) {
	e, ann, _ := ledgerUsers(t)
	in := reg("cleo", testPassword, "")
	in["deviceName"] = "Phone"
	e.expect(app{e: e}.do("POST", "/auth/app/register", in), 403, "invitation_required")
	in["invitation"] = e.invite(ann, nil)
	r := app{e: e}.do("POST", "/auth/app/register", in)
	e.expect(r, 201, "")
	e.expect(app{e, r.body["token"].(string)}.do("GET", "/me", nil), 200, "")
}

func challengeOf(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

// appFlow runs an app's OIDC login in c, redirects only, and returns where it stops: the page that asks the person to
// confirm, or the app on a failure.
func appFlow(t *testing.T, e *env, c *http.Client, verifier string) *url.URL {
	t.Helper()
	cc := *c
	cc.CheckRedirect = func(req *http.Request, _ []*http.Request) error {
		if req.URL.Scheme == "budgestify" || req.URL.Path == "/app-login" {
			return http.ErrUseLastResponse
		}
		return nil
	}
	res, err := cc.Get(e.url + "/api/v1/auth/oidc/login?appChallenge=" + challengeOf(verifier))
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	to, err := url.Parse(res.Header.Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	return to
}

// loginBrowser is appFlow confirmed by the person: the address the app is called back at.
func loginBrowser(t *testing.T, e *env, c *http.Client, verifier string) *url.URL {
	t.Helper()
	at := appFlow(t, e, c, verifier)
	if at.Path != "/app-login" {
		t.Fatalf("the login ends on %v", at)
	}
	r := e.do(c, "POST", "/api/v1/auth/oidc/app", map[string]any{"state": at.Query().Get("state")})
	e.expect(r, 200, "")
	to, err := url.Parse(r.body["url"].(string))
	if err != nil || to.Scheme != "budgestify" || to.Host != "auth" {
		t.Fatalf("back to %v (%v)", to, err)
	}
	return to
}

// Any app on the phone can start the flow with a challenge of its own, and a provider that remembers the person answers
// with redirects only: no code may leave before the person confirms, in the browser that logged in.
func TestAnAppOIDCLoginWaitsForThePerson(t *testing.T) {
	e := newEnv(t, true, true)
	browser, verifier := e.client(), strings.Repeat("v", 43)
	at := appFlow(t, e, browser, verifier)
	if at.Path != "/app-login" || at.Query().Get("code") != "" {
		t.Fatalf("redirects alone end on %v", at)
	}
	state := at.Query().Get("state")
	confirm := func(c *http.Client, state string) resp {
		return e.do(c, "POST", "/api/v1/auth/oidc/app", map[string]any{"state": state})
	}
	exchange := func(code string) resp {
		return app{e: e}.do("POST", "/auth/app/oidc", map[string]any{"code": code, "verifier": verifier, "deviceName": "x"})
	}
	e.expect(exchange(state), 403, "app_code_invalid")
	e.expect(confirm(e.client(), state), 403, "app_code_invalid") // another browser, or the app itself
	u, _ := url.Parse(e.url)
	cookie := ""
	for _, c := range browser.Jar.Cookies(u) {
		cookie += c.Name + "=" + c.Value + "; "
	}
	e.expect(e.raw("POST", "/api/v1/auth/oidc/app", `{"state":"`+state+`"}`, map[string]string{"Cookie": cookie,
		"Content-Type": "application/json", "Origin": "https://evil.example"}), 403, "csrf")

	// a second flow took the browser over: the page of the first cannot confirm it
	second := appFlow(t, e, browser, strings.Repeat("w", 43)).Query().Get("state")
	e.expect(confirm(browser, state), 403, "app_code_invalid")
	e.expect(confirm(browser, second), 200, "")
	e.expect(confirm(browser, second), 403, "app_code_invalid") // once

	late := appFlow(t, e, browser, verifier).Query().Get("state")
	e.clock.advance(11 * time.Minute)
	e.expect(confirm(browser, late), 403, "app_code_invalid")
}

func TestAnAppLogsInWithOIDC(t *testing.T) {
	e := newEnv(t, true, true)
	browser, verifier := e.client(), strings.Repeat("v", 43)
	finish := func(code, verifier string) resp {
		return app{e: e}.do("POST", "/auth/app/oidc", map[string]any{"code": code, "verifier": verifier, "deviceName": "Phone"})
	}
	code := loginBrowser(t, e, browser, verifier).Query().Get("code")
	e.expect(e.do(browser, "GET", "/api/v1/me", nil), 401, "unauthorized") // the login browser gets no session
	r := finish(code, verifier)
	e.expect(r, 200, "")
	phone := app{e, r.body["token"].(string)}
	e.expect(phone.do("GET", "/me", nil), 200, "")
	e.expect(finish(code, verifier), 403, "app_code_invalid") // once
	e.expect(phone.do("POST", "/auth/oidc/link", nil), 403, "forbidden")

	// an app that caught the code does not have the verifier; its try spends the code
	code = loginBrowser(t, e, browser, verifier).Query().Get("code")
	e.expect(finish(code, strings.Repeat("w", 43)), 403, "app_code_invalid")
	e.expect(finish(code, verifier), 403, "app_code_invalid")

	code = loginBrowser(t, e, browser, verifier).Query().Get("code")
	e.clock.advance(3 * time.Minute)
	e.expect(finish(code, verifier), 403, "app_code_invalid")
}

func TestAFailedAppOIDCLoginGoesBackToTheApp(t *testing.T) {
	e := newEnv(t, true, false) // unknown identities get no User
	e.expect(e.do(e.client(), "POST", "/api/v1/auth/register", reg("ann", testPassword, "")), 201, "")
	if got := appFlow(t, e, e.client(), strings.Repeat("v", 43)); got.String() != "budgestify://auth?error=oidc_no_account" {
		t.Fatalf("back to %v", got)
	}
}

func TestAnEntrySentTwiceIsRecordedOnce(t *testing.T) {
	e, _, _ := ledgerUsers(t)
	ann, bob := e.appLogin("ann", "Phone"), e.appLogin("bob", "Phone")
	account := func(a app) string {
		r := a.do("POST", "/accounts", map[string]any{"name": "Everyday", "type": "checking", "currency": "EUR", "openingBalance": eurJSON("0")})
		e.expect(r, 201, "")
		return r.body["id"].(string)
	}
	everyday, savings := account(ann), account(ann)
	key := "Idempotency-Key"
	const k1, k2, k3 = "11111111-aaaa-4aaa-8aaa-000000000001", "11111111-aaaa-4aaa-8aaa-000000000002", "11111111-aaaa-4aaa-8aaa-000000000003"
	coffee := map[string]any{"accountId": everyday, "amount": eurJSON("-450"), "date": "2026-11-17", "description": "Coffee"}
	count := func() int { return len(ann.do("GET", "/transactions", nil).body["transactions"].([]any)) }

	// ten sends at once, as after a bad connection
	ids, mu := map[any]bool{}, sync.Mutex{}
	var wg sync.WaitGroup
	for range 10 {
		wg.Go(func() {
			r := ann.do("POST", "/transactions", coffee, key, k1)
			mu.Lock()
			defer mu.Unlock()
			ids[r.body["id"]] = r.status == 201
		})
	}
	wg.Wait()
	if len(ids) != 1 || ids[nil] || count() != 1 {
		t.Fatalf("ids = %v, lines = %d", ids, count())
	}
	id := ""
	for v := range ids {
		id = v.(string)
	}

	// weeks later it is still the same line, as it is now
	e.clock.advance(60 * 24 * time.Hour)
	edited := maps.Clone(coffee)
	edited["note"] = "with Alex"
	e.expect(ann.do("PUT", "/transactions/"+id, edited), 200, "")
	r := ann.do("POST", "/transactions", coffee, key, k1)
	e.expect(r, 201, "")
	if r.body["id"] != id || r.body["note"] != "with Alex" {
		t.Fatalf("replay = %v", r.body)
	}

	e.expect(ann.do("POST", "/transactions", edited, key, k1), 409, "key_reused")
	e.expect(ann.do("POST", "/transactions", coffee, key, "short"), 400, "bad_request")
	// without a key, or with another one, it is another coffee; another User's key is their own
	e.expect(ann.do("POST", "/transactions", coffee), 201, "")
	e.expect(ann.do("POST", "/transactions", coffee, key, k2), 201, "")
	theirs := maps.Clone(coffee)
	theirs["accountId"] = account(bob)
	e.expect(bob.do("POST", "/transactions", theirs, key, k1), 201, "")
	if count() != 3 {
		t.Fatalf("lines = %d", count())
	}
	// a refused entry does not use its key
	bad := maps.Clone(coffee)
	bad["accountId"] = "nope"
	e.expect(ann.do("POST", "/transactions", bad, key, k3), 404, "not_found")

	move := map[string]any{"fromAccountId": everyday, "toAccountId": savings, "amount": eurJSON("1000"), "date": "2026-11-17"}
	first := ann.do("POST", "/transfers", move, key, k3)
	e.expect(first, 201, "")
	again := ann.do("POST", "/transfers", move, key, k3)
	e.expect(again, 201, "")
	leg := func(r resp, side string) any { return r.body[side].(map[string]any)["id"] }
	if again.body["id"] != first.body["id"] || leg(again, "out") != leg(first, "out") || leg(again, "in") != leg(first, "in") || count() != 5 {
		t.Fatalf("transfer = %v then %v", first.body, again.body)
	}
	e.expect(ann.do("POST", "/transactions", coffee, key, k3), 409, "key_reused")

	// deleted since: never brought back
	e.expect(ann.do("DELETE", "/transactions/"+id, nil), 204, "")
	e.expect(ann.do("POST", "/transactions", coffee, key, k1), 409, "already_recorded")
}
