package api_test

import "testing"

func TestCategorisationRulesOverHTTP(t *testing.T) {
	e, ann, bob := ledgerUsers(t)
	v1 := "/api/v1"
	r := e.do(ann, "POST", v1+"/households", map[string]any{"name": "Home", "referenceCurrency": "EUR"})
	hh := r.body["id"].(string)
	e.expect(e.do(ann, "POST", v1+"/households/"+hh+"/invitations", map[string]any{"login": "bob"}), 202, "")
	r = e.do(bob, "GET", v1+"/me/household-invitations", nil)
	e.expect(e.do(bob, "POST", v1+"/me/household-invitations/"+r.list[0].(map[string]any)["id"].(string)+"/accept", nil), 200, "")
	r = e.do(ann, "POST", v1+"/accounts", map[string]any{"householdId": hh, "name": "Joint", "type": "checking",
		"currency": "EUR", "openingBalance": eurJSON("0")})
	joint := r.body["id"].(string)
	r = e.do(ann, "POST", v1+"/categories", map[string]any{"householdId": hh, "name": "Food"})
	e.expect(r, 201, "")
	food := r.body["id"].(string)

	rule := map[string]any{"householdId": hh, "name": "Bakery", "contains": "bakery", "sign": "out",
		"amountMax": eurJSON("5000"), "categoryId": food}
	r = e.do(ann, "POST", v1+"/categorisation-rules", rule)
	e.expect(r, 201, "")
	id := r.body["id"].(string)
	if r.body["position"] != float64(0) || r.body["householdId"] != hh || r.body["amountMax"].(map[string]any)["minor"] != "5000" {
		t.Fatalf("rule = %v", r.body)
	}
	e.expect(e.do(ann, "POST", v1+"/categorisation-rules", map[string]any{"householdId": hh, "name": "x", "categoryId": food}), 400, "bad_request")
	e.expect(e.do(ann, "POST", v1+"/categorisation-rules", map[string]any{"name": "x", "contains": "x", "categoryId": food}), 400, "bad_request")
	e.expect(e.do(ann, "POST", v1+"/categorisation-rules", map[string]any{"name": "x", "contains": "x", "categoryId": "nope"}), 404, "not_found")

	// bob is a Member: he sees and edits it; an outsider would get 404
	r = e.do(bob, "GET", v1+"/categorisation-rules?householdId="+hh, nil)
	e.expect(r, 200, "")
	if len(r.list) != 1 {
		t.Fatalf("bob sees %v", r.list)
	}
	rule["name"] = "Bakery 2"
	e.expect(e.do(bob, "PUT", v1+"/categorisation-rules/"+id, rule), 200, "")

	// a new matching line is categorised; one that does not match is not
	r = e.do(ann, "POST", v1+"/transactions", map[string]any{"accountId": joint, "amount": eurJSON("-450"), "date": "2026-11-02", "description": "Corner Bakery"})
	e.expect(r, 201, "")
	if r.body["categoryId"] != food {
		t.Fatalf("transaction = %v", r.body)
	}
	r = e.do(ann, "POST", v1+"/transactions", map[string]any{"accountId": joint, "amount": eurJSON("-9000"), "date": "2026-11-02", "description": "Bakery supplies"})
	if r.body["categoryId"] != nil {
		t.Fatalf("over the bound but categorised: %v", r.body)
	}
	// re-apply catches lines recorded before the rule, via a second rule edit
	rule["amountMax"] = eurJSON("10000")
	e.expect(e.do(ann, "PUT", v1+"/categorisation-rules/"+id, rule), 200, "")
	r = e.do(ann, "POST", v1+"/categorisation-rules/apply", nil)
	e.expect(r, 200, "")
	if r.body["categorised"] != float64(1) {
		t.Fatalf("apply = %v", r.body)
	}

	r = e.do(ann, "POST", v1+"/categorisation-rules", map[string]any{"householdId": hh, "name": "Second", "contains": "x", "categoryId": food})
	second := r.body["id"].(string)
	e.expect(e.do(ann, "PUT", v1+"/categorisation-rules/order", map[string]any{"householdId": hh, "ruleIds": []string{second}}), 400, "bad_request")
	r = e.do(ann, "PUT", v1+"/categorisation-rules/order", map[string]any{"householdId": hh, "ruleIds": []string{second, id}})
	e.expect(r, 200, "")
	if r.list[0].(map[string]any)["id"] != second {
		t.Fatalf("order = %v", r.list)
	}
	e.expect(e.do(ann, "DELETE", v1+"/categorisation-rules/"+second, nil), 204, "")
	e.expect(e.do(ann, "DELETE", v1+"/categorisation-rules/"+second, nil), 404, "not_found")
	e.expect(e.do(ann, "DELETE", v1+"/transactions/"+r.list[0].(map[string]any)["id"].(string)+"/transfer-link", nil), 404, "not_found")
}
