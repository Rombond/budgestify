package api_test

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Rombond/budgestify/backend/internal/store"
)

const pw2, testPassword = "another-password-2", "correct horse"

func TestChangingThePasswordEndsTheOtherSessions(t *testing.T) {
	e, ann, _ := ledgerUsers(t)
	v1 := "/api/v1"
	login := e.do(ann, "GET", v1+"/me", nil).body["login"].(string)
	phone := e.client()
	e.expect(e.do(phone, "POST", v1+"/auth/login", map[string]any{"login": login, "password": testPassword}), 200, "")
	if n := len(e.do(ann, "GET", v1+"/me/sessions", nil).list); n != 2 {
		t.Fatalf("sessions = %d", n)
	}
	change := func(cur, next string) resp {
		return e.do(ann, "PUT", v1+"/me/password", map[string]any{"currentPassword": cur, "newPassword": next})
	}
	e.expect(change("not-my-password", pw2), 403, "invalid_credentials")
	e.expect(change(testPassword, "short"), 400, "bad_request")
	e.expect(change(testPassword, pw2), 204, "")
	e.expect(e.do(ann, "GET", v1+"/me", nil), 200, "")
	e.expect(e.do(phone, "GET", v1+"/me", nil), 401, "unauthorized")
	e.expect(e.do(phone, "POST", v1+"/auth/login", map[string]any{"login": login, "password": testPassword}), 401, "invalid_credentials")
	e.expect(e.do(phone, "POST", v1+"/auth/login", map[string]any{"login": login, "password": pw2}), 200, "")
	// end that one by its id; someone else's id is unknown
	for _, s := range e.do(ann, "GET", v1+"/me/sessions", nil).list {
		if m := s.(map[string]any); m["current"] != true {
			e.expect(e.do(ann, "DELETE", v1+"/me/sessions/"+m["id"].(string), nil), 204, "")
		}
	}
	e.expect(e.do(phone, "GET", v1+"/me", nil), 401, "unauthorized")
	e.expect(e.do(ann, "DELETE", v1+"/me/sessions/nope", nil), 404, "not_found")
	for range 5 {
		change("wrong-password-x", pw2)
	}
	e.expect(change("wrong-password-x", pw2), 429, "rate_limited")
}

func TestAnAdminDisablesAUserAndResetsAPassword(t *testing.T) {
	e, ann, bob := ledgerUsers(t) // ann is the Admin
	v1 := "/api/v1"
	me := e.do(bob, "GET", v1+"/me", nil).body
	id, login := me["id"].(string), me["login"].(string)
	annID := e.do(ann, "GET", v1+"/me", nil).body["id"].(string)
	e.expect(e.do(bob, "PUT", v1+"/users/"+annID, map[string]any{"disabled": true}), 403, "forbidden")
	e.expect(e.do(ann, "PUT", v1+"/users/"+annID, map[string]any{"disabled": true}), 409, "conflict")

	r := e.do(ann, "POST", v1+"/users/"+id+"/password-reset", nil)
	e.expect(r, 201, "")
	token := r.body["token"].(string)
	anon := e.client()
	use := func(tok string) resp {
		return e.do(anon, "POST", v1+"/auth/password-reset", map[string]any{"token": tok, "password": pw2})
	}
	e.expect(use("unknown"), 403, "reset_invalid")
	e.expect(use(token), 204, "")
	e.expect(use(token), 403, "reset_invalid") // once
	e.expect(e.do(bob, "GET", v1+"/me", nil), 401, "unauthorized")
	in := func(c *http.Client) resp {
		return e.do(c, "POST", v1+"/auth/login", map[string]any{"login": login, "password": pw2})
	}
	e.expect(in(bob), 200, "")
	late := e.do(ann, "POST", v1+"/users/"+id+"/password-reset", nil).body["token"].(string)
	e.clock.advance(25 * time.Hour)
	e.expect(use(late), 403, "reset_invalid")

	e.expect(e.do(ann, "PUT", v1+"/users/"+id, map[string]any{"disabled": true}), 200, "")
	e.expect(e.do(bob, "GET", v1+"/me", nil), 401, "unauthorized")
	e.expect(in(bob), 401, "invalid_credentials")
	e.expect(e.do(ann, "POST", v1+"/users/"+id+"/password-reset", nil), 404, "not_found")
	e.expect(e.do(ann, "PUT", v1+"/users/"+id, map[string]any{"disabled": false}), 200, "")
	e.expect(in(bob), 200, "")
}

// Someone who knows the old password and keeps logging in while the User changes it is put out too.
func TestALoginInFlightDoesNotOutliveAPasswordChange(t *testing.T) {
	e, ann, _ := ledgerUsers(t)
	cur := testPassword
	for _, next := range []string{pw2, "another-password-3", "another-password-4"} {
		var stop atomic.Bool
		var mu sync.Mutex
		var in []app
		var wg sync.WaitGroup
		for range 4 {
			wg.Go(func() {
				for !stop.Load() {
					r := app{e: e}.do("POST", "/auth/app/login", map[string]any{"login": "ann", "password": cur, "deviceName": "x"})
					if r.status != 200 {
						return
					}
					mu.Lock()
					in = append(in, app{e, r.body["token"].(string)})
					mu.Unlock()
				}
			})
		}
		time.Sleep(100 * time.Millisecond)
		r := e.do(ann, "PUT", "/api/v1/me/password", map[string]any{"currentPassword": cur, "newPassword": next})
		time.Sleep(100 * time.Millisecond)
		stop.Store(true)
		wg.Wait()
		e.expect(r, 204, "")
		if len(in) == 0 {
			t.Fatal("no login before the change")
		}
		for _, a := range in {
			e.expect(a.do("GET", "/me", nil), 401, "unauthorized")
		}
		cur = next
		e.clock.advance(16 * time.Minute) // the refused logins no longer count
	}
}

// The same check for every way in: the User is disabled between the login's check and its session.
func TestNoSessionOpensForADisabledUser(t *testing.T) {
	e, ann, bob := ledgerUsers(t)
	id := e.do(bob, "GET", "/api/v1/me", nil).body["id"].(string)
	e.expect(e.do(ann, "PUT", "/api/v1/users/"+id, map[string]any{"disabled": true}), 200, "")
	now := e.clock.now().Unix()
	err := e.st.CreateSession(context.Background(), store.Session{TokenHash: "h", UserID: id, CreatedAt: now, LastSeenAt: now, ExpiresAt: now + 60}, "", "")
	if !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("err = %v", err)
	}
}
