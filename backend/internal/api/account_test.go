package api_test

import (
	"net/http"
	"testing"
	"time"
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
