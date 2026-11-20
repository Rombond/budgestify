package api_test

import (
	"net/http"
	"testing"
)

// ledgerUsers registers ann (first User, server admin) and bob (invited), each with their own browser.
func ledgerUsers(t *testing.T) (*env, *http.Client, *http.Client) {
	t.Helper()
	e := newEnv(t, false, false)
	ann, bob := e.client(), e.client()
	e.expect(e.do(ann, "POST", "/api/v1/auth/register", reg("ann", "correct horse", "")), 201, "")
	e.expect(e.do(bob, "POST", "/api/v1/auth/register", reg("bob", "correct horse", e.invite(ann, nil))), 201, "")
	return e, ann, bob
}

func eurJSON(minor string) map[string]any { return map[string]any{"minor": minor, "currency": "EUR"} }

func TestLedgerFlowForTwoMembersOfOneHousehold(t *testing.T) {
	e, ann, bob := ledgerUsers(t)
	v1 := "/api/v1"

	r := e.do(ann, "POST", v1+"/households", map[string]any{"name": "Home", "referenceCurrency": "EUR"})
	e.expect(r, 201, "")
	hh := r.body["id"].(string)
	e.expect(e.do(bob, "GET", v1+"/households/"+hh, nil), 404, "not_found")
	// inviting answers the same for a known and an unknown login; bob joins only by accepting
	e.expect(e.do(ann, "POST", v1+"/households/"+hh+"/invitations", map[string]any{"login": "ghost"}), 202, "")
	e.expect(e.do(ann, "POST", v1+"/households/"+hh+"/invitations", map[string]any{"login": "bob"}), 202, "")
	e.expect(e.do(bob, "GET", v1+"/households/"+hh, nil), 404, "not_found")
	r = e.do(bob, "GET", v1+"/me/household-invitations", nil)
	e.expect(r, 200, "")
	if len(r.list) != 1 || r.list[0].(map[string]any)["householdName"] != "Home" {
		t.Fatalf("bob's invitations = %v", r.list)
	}
	inv := r.list[0].(map[string]any)["id"].(string)
	e.expect(e.do(ann, "POST", v1+"/me/household-invitations/"+inv+"/accept", nil), 404, "not_found")
	e.expect(e.do(bob, "POST", v1+"/me/household-invitations/"+inv+"/accept", nil), 200, "")
	e.expect(e.do(bob, "GET", v1+"/households/"+hh, nil), 200, "")
	// bob is a plain Member: no managing
	e.expect(e.do(bob, "POST", v1+"/households/"+hh+"/invitations", map[string]any{"login": "ann"}), 403, "forbidden")
	// personal categories exist from registration on
	r = e.do(bob, "GET", v1+"/categories", nil)
	e.expect(r, 200, "")
	if len(r.list) == 0 {
		t.Error("bob has no personal categories")
	}

	r = e.do(ann, "POST", v1+"/accounts", map[string]any{"householdId": hh, "name": "Joint", "type": "checking",
		"currency": "EUR", "openingBalance": eurJSON("0")})
	e.expect(r, 201, "")
	joint := r.body["id"].(string)
	r = e.do(ann, "POST", v1+"/accounts", map[string]any{"name": "Ann savings", "type": "investment",
		"investmentSubtype": "tfsa", "currency": "EUR", "openingBalance": eurJSON("150000")})
	e.expect(r, 201, "")
	annSavings := r.body["id"].(string)
	e.expect(e.do(bob, "GET", v1+"/accounts/"+annSavings, nil), 404, "not_found")
	e.expect(e.do(bob, "PUT", v1+"/accounts/"+joint, map[string]any{"name": "Mine", "type": "checking",
		"currency": "EUR", "openingBalance": eurJSON("0")}), 403, "forbidden")
	r = e.do(bob, "GET", v1+"/accounts", nil)
	e.expect(r, 200, "")
	if len(r.list) != 1 || r.list[0].(map[string]any)["name"] != "Joint" {
		t.Errorf("bob's accounts = %v", r.list)
	}

	r = e.do(bob, "GET", v1+"/categories?householdId="+hh, nil)
	e.expect(r, 200, "")
	if len(r.list) == 0 {
		t.Fatal("no seeded categories")
	}
	r = e.do(bob, "POST", v1+"/categories", map[string]any{"householdId": hh, "name": "Pets"})
	e.expect(r, 201, "")
	pets := r.body["id"].(string)

	// create
	r = e.do(bob, "POST", v1+"/transactions", map[string]any{"accountId": joint, "amount": eurJSON("-4250"),
		"date": "2026-11-10", "description": "vet", "shared": true, "categoryId": pets, "tags": []string{"cat"}})
	e.expect(r, 201, "")
	shared := r.body["id"].(string)
	r = e.do(ann, "POST", v1+"/transactions", map[string]any{"accountId": annSavings, "amount": eurJSON("-999"),
		"date": "2026-11-11", "description": "ann only"})
	e.expect(r, 201, "")
	annOnly := r.body["id"].(string)
	e.expect(e.do(ann, "POST", v1+"/transactions", map[string]any{"accountId": annSavings,
		"amount": map[string]any{"minor": "1", "currency": "USD"}, "date": "2026-11-11"}), 400, "currency_mismatch")

	// list
	r = e.do(bob, "GET", v1+"/transactions?householdId="+hh+"&from=2026-11-01&to=2026-11-30", nil)
	e.expect(r, 200, "")
	txs := r.body["transactions"].([]any)
	if len(txs) != 1 {
		t.Fatalf("bob lists %v", txs)
	}
	got := txs[0].(map[string]any)
	if got["shared"] != true || got["amount"].(map[string]any)["minor"] != "-4250" || got["categoryId"] != pets {
		t.Errorf("bob's line = %v", got)
	}
	r = e.do(ann, "GET", v1+"/transactions", nil)
	if n := len(r.body["transactions"].([]any)); n != 2 {
		t.Errorf("ann lists %d lines, want 2", n)
	}
	e.expect(e.do(bob, "GET", v1+"/transactions/"+annOnly, nil), 404, "not_found")
	e.expect(e.do(bob, "GET", v1+"/transactions?accountId="+annSavings, nil), 404, "not_found")

	// update
	r = e.do(ann, "PUT", v1+"/transactions/"+shared, map[string]any{"accountId": joint, "amount": eurJSON("-4500"),
		"date": "2026-11-10", "description": "vet", "shared": true})
	e.expect(r, 200, "")
	e.expect(e.do(bob, "PUT", v1+"/transactions/"+annOnly, map[string]any{"accountId": annSavings,
		"amount": eurJSON("-1"), "date": "2026-11-11"}), 404, "not_found")

	// delete
	e.expect(e.do(bob, "DELETE", v1+"/transactions/"+annOnly, nil), 404, "not_found")
	r = e.do(bob, "DELETE", v1+"/transactions/"+shared, nil)
	e.expect(r, 204, "")
	e.expect(e.do(ann, "GET", v1+"/transactions/"+shared, nil), 404, "not_found")
	r = e.do(ann, "GET", v1+"/transactions/"+shared+"/history", nil)
	e.expect(r, 200, "")
	var actions []string
	for _, h := range r.list {
		m := h.(map[string]any)
		actions = append(actions, m["action"].(string)+":"+m["actorId"].(string))
	}
	if len(actions) != 3 || actions[0] != "delete:"+userID(e, bob) || actions[2] != "create:"+userID(e, bob) {
		t.Errorf("history = %v", actions)
	}
	e.expect(e.do(bob, "GET", v1+"/transactions/"+annOnly+"/history", nil), 404, "not_found")
	r = e.do(bob, "GET", v1+"/accounts/"+joint+"/history", nil)
	e.expect(r, 200, "")
	if len(r.list) != 1 || r.list[0].(map[string]any)["action"] != "create" {
		t.Errorf("joint account history = %v", r.list)
	}
	e.expect(e.do(bob, "GET", v1+"/transactions/"+joint+"/history", nil), 404, "not_found")
	e.expect(e.do(bob, "GET", v1+"/accounts/"+annSavings+"/history", nil), 404, "not_found")

	// every line on the joint account is visible to every Member
	r = e.do(bob, "POST", v1+"/transactions", map[string]any{"accountId": joint, "amount": eurJSON("-120"),
		"date": "2026-11-12", "description": "bob's coffee", "personalChargeUserId": userID(e, bob)})
	e.expect(r, 201, "")
	coffee := r.body["id"].(string)
	r = e.do(ann, "GET", v1+"/transactions/"+coffee, nil)
	e.expect(r, 200, "")
	if r.body["shared"] != true || r.body["personalChargeUserId"] != userID(e, bob) {
		t.Errorf("coffee seen by ann = %v", r.body)
	}
	e.expect(e.do(bob, "DELETE", v1+"/transactions/"+coffee, nil), 204, "")

	// transfer from ann's own account to the joint one; deleting one leg deletes both
	r = e.do(ann, "POST", v1+"/transfers", map[string]any{"fromAccountId": annSavings, "toAccountId": joint,
		"amount": eurJSON("20000"), "date": "2026-11-12", "description": "top-up"})
	e.expect(r, 201, "")
	in := r.body["in"].(map[string]any)
	if r.body["out"].(map[string]any)["amount"].(map[string]any)["minor"] != "-20000" || in["shared"] != true {
		t.Errorf("transfer = %v", r.body)
	}
	e.expect(e.do(bob, "DELETE", v1+"/transactions/"+in["id"].(string), nil), 403, "forbidden") // the other leg is ann's own
	e.expect(e.do(ann, "DELETE", v1+"/transactions/"+in["id"].(string), nil), 204, "")
	r = e.do(ann, "GET", v1+"/transactions", nil)
	if n := len(r.body["transactions"].([]any)); n != 1 {
		t.Errorf("after deleting the transfer ann lists %d lines, want 1", n)
	}
}

func userID(e *env, c *http.Client) string {
	r := e.do(c, "GET", "/api/v1/me", nil)
	return r.body["id"].(string)
}

func TestAccountAppearanceAndMovingAnAccountIntoAHousehold(t *testing.T) {
	e, ann, bob := ledgerUsers(t)
	v1 := "/api/v1"
	hh := e.do(ann, "POST", v1+"/households", map[string]any{"name": "Home", "referenceCurrency": "EUR"}).body["id"].(string)
	e.expect(e.do(ann, "POST", v1+"/households/"+hh+"/invitations", map[string]any{"login": "bob"}), 202, "")
	inv := e.do(bob, "GET", v1+"/me/household-invitations", nil).list[0].(map[string]any)["id"].(string)
	e.expect(e.do(bob, "POST", v1+"/me/household-invitations/"+inv+"/accept", nil), 200, "")

	r := e.do(ann, "POST", v1+"/accounts", map[string]any{"name": "Wallet", "type": "cash", "currency": "EUR",
		"openingBalance": eurJSON("0"), "color": "#ABCDEF", "icon": "gift"})
	e.expect(r, 201, "")
	if r.body["color"] != "#abcdef" || r.body["icon"] != "gift" {
		t.Errorf("appearance = %v %v", r.body["color"], r.body["icon"])
	}
	id := r.body["id"].(string)
	e.expect(e.do(ann, "POST", v1+"/accounts", map[string]any{"name": "x", "type": "cash", "currency": "EUR",
		"openingBalance": eurJSON("0"), "icon": "nope"}), 400, "")

	e.expect(e.do(bob, "POST", v1+"/accounts/"+id+"/move", map[string]any{"householdId": hh}), 404, "not_found")
	r = e.do(ann, "POST", v1+"/accounts/"+id+"/move", map[string]any{"householdId": hh})
	e.expect(r, 200, "")
	if r.body["householdId"] != hh || r.body["ownerUserId"] != nil {
		t.Errorf("moved = %v", r.body)
	}
	e.expect(e.do(bob, "GET", v1+"/accounts/"+id, nil), 200, "")
	e.expect(e.do(bob, "POST", v1+"/accounts/"+id+"/move", map[string]any{}), 403, "forbidden")
	e.expect(e.do(ann, "POST", v1+"/accounts/"+id+"/move", map[string]any{"householdId": hh}), 409, "conflict")
	r = e.do(ann, "POST", v1+"/accounts/"+id+"/move", map[string]any{})
	e.expect(r, 200, "")
	if r.body["householdId"] != nil || r.body["ownerUserId"] == nil {
		t.Errorf("back = %v", r.body)
	}
	e.expect(e.do(bob, "GET", v1+"/accounts/"+id, nil), 404, "not_found")
}

func TestOnlyAnAdminListsUsers(t *testing.T) {
	e, ann, bob := ledgerUsers(t)
	e.expect(e.do(bob, "GET", "/api/v1/users", nil), 403, "forbidden")
	r := e.do(ann, "GET", "/api/v1/users", nil)
	e.expect(r, 200, "")
	// both registered within the same second: the order between them is not guaranteed, so look them up
	admins := map[string]any{}
	for _, u := range r.list {
		admins[u.(map[string]any)["login"].(string)] = u.(map[string]any)["isAdmin"]
	}
	if len(r.list) != 2 || admins["ann"] != true || admins["bob"] != false {
		t.Errorf("users = %v", r.list)
	}
}
