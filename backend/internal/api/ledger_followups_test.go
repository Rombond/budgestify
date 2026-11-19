package api_test

import (
	"fmt"
	"testing"
)

func TestHouseholdAdminsListAndRevokeInvitationsAndInvitingIsRateLimited(t *testing.T) {
	e, ann, bob := ledgerUsers(t)
	v1 := "/api/v1"
	r := e.do(ann, "POST", v1+"/households", map[string]any{"name": "Home", "referenceCurrency": "EUR"})
	e.expect(r, 201, "")
	hh := r.body["id"].(string)
	invites := v1 + "/households/" + hh + "/invitations"

	e.expect(e.do(ann, "POST", invites, map[string]any{"login": "bob"}), 202, "")
	e.expect(e.do(ann, "POST", invites, map[string]any{"login": "ghost"}), 202, "")
	r = e.do(ann, "GET", invites, nil)
	e.expect(r, 200, "")
	if len(r.list) != 2 || r.list[0].(map[string]any)["inviteeLogin"] != "bob" || r.list[1].(map[string]any)["inviteeLogin"] != "ghost" ||
		r.list[0].(map[string]any)["expiresAt"] == nil {
		t.Fatalf("sent invitations = %v", r.list)
	}
	inv := r.list[0].(map[string]any)["id"].(string)
	e.expect(e.do(bob, "GET", invites, nil), 404, "not_found")
	e.expect(e.do(bob, "DELETE", invites+"/"+inv, nil), 404, "not_found")
	e.expect(e.do(ann, "DELETE", invites+"/"+inv, nil), 204, "")
	e.expect(e.do(ann, "DELETE", invites+"/"+inv, nil), 404, "not_found")
	e.expect(e.do(bob, "POST", v1+"/me/household-invitations/"+inv+"/accept", nil), 404, "not_found")

	for i := range 18 { // two invites already spent above
		e.expect(e.do(ann, "POST", invites, map[string]any{"login": fmt.Sprintf("ghost%d", i)}), 202, "")
	}
	e.expect(e.do(ann, "POST", invites, map[string]any{"login": "bob"}), 429, "rate_limited")
}

func TestCategoriesCarryAKindAndAMemberCannotClearAPersonalCharge(t *testing.T) {
	e, ann, bob := ledgerUsers(t)
	v1 := "/api/v1"
	r := e.do(ann, "POST", v1+"/households", map[string]any{"name": "Home", "referenceCurrency": "EUR"})
	hh := r.body["id"].(string)
	e.expect(e.do(ann, "POST", v1+"/households/"+hh+"/invitations", map[string]any{"login": "bob"}), 202, "")
	r = e.do(bob, "GET", v1+"/me/household-invitations", nil)
	e.expect(e.do(bob, "POST", v1+"/me/household-invitations/"+r.list[0].(map[string]any)["id"].(string)+"/accept", nil), 200, "")

	r = e.do(ann, "POST", v1+"/categories", map[string]any{"name": "Gifts received", "kind": "income"})
	e.expect(r, 201, "")
	if r.body["kind"] != "income" {
		t.Errorf("category = %v", r.body)
	}
	gifts := r.body["id"].(string)
	e.expect(e.do(ann, "POST", v1+"/categories", map[string]any{"name": "x", "parentId": gifts, "kind": "expense"}), 400, "bad_request")
	e.expect(e.do(ann, "POST", v1+"/categories", map[string]any{"name": "x", "kind": "savings"}), 400, "bad_request")
	r = e.do(ann, "POST", v1+"/categories", map[string]any{"name": "Cash", "parentId": gifts})
	e.expect(r, 201, "")
	if r.body["kind"] != "income" {
		t.Errorf("subcategory of an income category = %v", r.body)
	}
	e.expect(e.do(ann, "PUT", v1+"/categories/"+gifts, map[string]any{"name": "Gifts", "kind": "expense"}), 200, "")
	r = e.do(ann, "GET", v1+"/categories", nil)
	for _, c := range r.list {
		c := c.(map[string]any)
		if c["id"] == gifts {
			if kids := c["children"].([]any); len(kids) != 1 || kids[0].(map[string]any)["kind"] != "expense" {
				t.Errorf("changing the kind did not cascade: %v", c)
			}
		}
	}

	r = e.do(ann, "POST", v1+"/accounts", map[string]any{"householdId": hh, "name": "Joint", "type": "checking",
		"currency": "EUR", "openingBalance": eurJSON("0")})
	joint := r.body["id"].(string)
	line := map[string]any{"accountId": joint, "amount": eurJSON("-120"), "date": "2026-11-12", "personalChargeUserId": userID(e, bob)}
	r = e.do(bob, "POST", v1+"/transactions", line)
	e.expect(r, 201, "")
	tx := r.body["id"].(string)
	delete(line, "personalChargeUserId")
	r = e.do(bob, "PUT", v1+"/transactions/"+tx, line)
	e.expect(r, 200, "")
	if r.body["personalChargeUserId"] != userID(e, bob) {
		t.Errorf("omitted charge was not kept: %v", r.body)
	}
	line["personalChargeUserId"] = ""
	e.expect(e.do(bob, "PUT", v1+"/transactions/"+tx, line), 403, "forbidden")
	r = e.do(ann, "PUT", v1+"/transactions/"+tx, line)
	e.expect(r, 200, "")
	if _, ok := r.body["personalChargeUserId"]; ok {
		t.Errorf("admin did not clear the charge: %v", r.body)
	}
}
