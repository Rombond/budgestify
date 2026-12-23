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

func TestCategorySuggestionsOverHTTP(t *testing.T) {
	e, ann, bob := ledgerUsers(t)
	v1 := "/api/v1"
	r := e.do(ann, "POST", v1+"/accounts", map[string]any{"name": "Mine", "type": "checking", "currency": "EUR", "openingBalance": eurJSON("0")})
	acc := r.body["id"].(string)
	r = e.do(ann, "POST", v1+"/categories", map[string]any{"name": "Coffee"})
	coffee := r.body["id"].(string)
	post := func(desc, cat string) map[string]any {
		b := map[string]any{"accountId": acc, "amount": eurJSON("-450"), "date": "2026-11-02", "description": desc}
		if cat != "" {
			b["categoryId"] = cat
		}
		r := e.do(ann, "POST", v1+"/transactions", b)
		e.expect(r, 201, "")
		return r.body
	}
	for i := 0; i < 2; i++ {
		post("SQ *BLUE BOTTLE", coffee)
	}
	if b := post("Blue Bottle #4", ""); b["merchantKey"] != "BLUE BOTTLE" || b["merchant"] != "Blue Bottle" || b["categorySource"] != nil {
		t.Fatalf("line = %v", b)
	}
	r = e.do(ann, "GET", v1+"/categorisation/suggestions", nil)
	e.expect(r, 200, "")
	groups := r.body["groups"].([]any)
	if r.body["uncategorised"] != float64(1) || len(groups) != 1 {
		t.Fatalf("suggestions = %v", r.body)
	}
	g := groups[0].(map[string]any)
	s := g["suggestion"].(map[string]any)
	if g["merchantKey"] != "BLUE BOTTLE" || g["sign"] != "out" || s["categoryId"] != coffee || s["source"] != "learned" || s["reason"] != "merchant_history" {
		t.Fatalf("group = %v", g)
	}
	r = e.do(ann, "GET", v1+"/categorisation/suggest?accountId="+acc+"&amount=-100&description=blue+bottle+coffee", nil)
	e.expect(r, 200, "")
	if alt, _ := r.body["alternatives"].([]any); r.body["merchantKey"] != "BLUE BOTTLE COFFEE" || len(alt) != 1 || alt[0].(map[string]any)["reason"] != "similar_merchant" {
		t.Fatalf("suggest = %v", r.body) // a longer name of a known Merchant: the prefix guess, after the reading of "coffee"
	}
	r = e.do(ann, "GET", v1+"/categorisation/suggest?accountId="+acc+"&amount=-100&description=Blue+Bottle", nil)
	if s, _ := r.body["suggestion"].(map[string]any); s == nil || s["categoryId"] != coffee {
		t.Fatalf("suggest = %v", r.body)
	}
	e.expect(e.do(bob, "GET", v1+"/categorisation/suggest?accountId="+acc+"&description=x", nil), 404, "not_found")
	e.expect(e.do(ann, "GET", v1+"/categorisation/suggest?accountId="+acc, nil), 400, "")
	e.expect(e.do(ann, "GET", v1+"/categorisation/suggestions?householdId=nope", nil), 404, "not_found")

	r = e.do(ann, "GET", v1+"/categorisation/suggestions?countOnly=true", nil)
	e.expect(r, 200, "")
	if r.body["uncategorised"] != float64(1) || len(r.body["groups"].([]any)) != 0 {
		t.Fatalf("countOnly = %v", r.body)
	}
	e.expect(e.do(ann, "POST", v1+"/categorisation/runs", map[string]any{"mode": "rules", "replaceUser": true}), 400, "bad_request")

	// runs: accept the group, list, undo
	run := map[string]any{"mode": "groups", "groups": []map[string]any{{"merchantKey": "BLUE BOTTLE", "sign": "out", "categoryId": coffee}}}
	r = e.do(ann, "POST", v1+"/categorisation/runs", run)
	e.expect(r, 200, "")
	runID, _ := r.body["runId"].(string)
	if runID == "" || r.body["categorised"] != float64(1) || r.body["skipped"] != float64(0) {
		t.Fatalf("run = %v", r.body)
	}
	r = e.do(ann, "POST", v1+"/categorisation/runs", run)
	if _, has := r.body["runId"]; has || r.body["categorised"] != float64(0) {
		t.Fatalf("empty run = %v", r.body)
	}
	e.expect(e.do(ann, "POST", v1+"/categorisation/runs", map[string]any{"mode": "groups"}), 400, "bad_request")
	e.expect(e.do(bob, "POST", v1+"/categorisation/runs/"+runID+"/undo", nil), 404, "not_found")
	r = e.do(ann, "GET", v1+"/categorisation/runs", nil)
	e.expect(r, 200, "")
	if len(r.list) != 1 || r.list[0].(map[string]any)["id"] != runID || r.list[0].(map[string]any)["undoneAt"] != nil {
		t.Fatalf("runs = %v", r.list)
	}
	r = e.do(ann, "POST", v1+"/categorisation/runs/"+runID+"/undo", nil)
	e.expect(r, 200, "")
	if r.body["reverted"] != float64(1) || r.body["keptChanged"] != float64(0) {
		t.Fatalf("undo = %v", r.body)
	}
	e.expect(e.do(ann, "POST", v1+"/categorisation/runs/"+runID+"/undo", nil), 409, "conflict")
	for i := 0; i < 5; i++ { // 429 after 5 scans (rules, suggestions) a minute; the group runs above did not count
		e.expect(e.do(ann, "POST", v1+"/categorisation/runs", map[string]any{"mode": "rules"}), 200, "")
	}
	e.expect(e.do(ann, "POST", v1+"/categorisation/runs", map[string]any{"mode": "rules"}), 429, "rate_limited")
}

func TestMerchantRulesPreviewAndAlwaysOverHTTP(t *testing.T) {
	e, ann, bob := ledgerUsers(t)
	v1 := "/api/v1"
	r := e.do(ann, "POST", v1+"/accounts", map[string]any{"name": "Mine", "type": "checking", "currency": "EUR", "openingBalance": eurJSON("0")})
	acc := r.body["id"].(string)
	r = e.do(ann, "POST", v1+"/categories", map[string]any{"name": "Food"})
	food := r.body["id"].(string)
	for i := 0; i < 2; i++ {
		e.expect(e.do(ann, "POST", v1+"/transactions", map[string]any{"accountId": acc, "amount": eurJSON("-450"), "date": "2026-11-02", "description": "IGA #12"}), 201, "")
	}

	r = e.do(ann, "POST", v1+"/categorisation-rules/preview", map[string]any{"merchantKey": "iga", "sign": "out"})
	e.expect(r, 200, "")
	if r.body["matches"] != float64(2) || r.body["uncategorised"] != float64(2) || len(r.body["samples"].([]any)) != 2 {
		t.Fatalf("preview = %v", r.body)
	}
	e.expect(e.do(ann, "POST", v1+"/categorisation-rules/preview", map[string]any{}), 400, "bad_request")
	e.expect(e.do(ann, "POST", v1+"/categorisation-rules/preview", map[string]any{"householdId": "nope", "merchantKey": "iga"}), 404, "not_found")

	r = e.do(ann, "POST", v1+"/categorisation/runs", map[string]any{"mode": "groups",
		"groups": []any{map[string]any{"merchantKey": "IGA", "sign": "out", "categoryId": food, "createRule": true}}})
	e.expect(r, 200, "")
	if r.body["categorised"] != float64(2) || r.body["rulesCreated"] != float64(1) {
		t.Fatalf("run = %v", r.body)
	}
	r = e.do(ann, "GET", v1+"/categorisation-rules", nil)
	if len(r.list) != 1 || r.list[0].(map[string]any)["merchantKey"] != "IGA" {
		t.Fatalf("rules = %v", r.list)
	}
	r = e.do(ann, "GET", v1+"/categorisation-rules/suggestions", nil)
	e.expect(r, 200, "")
	if len(r.list) != 0 {
		t.Fatalf("suggested = %v", r.list)
	}
	r = e.do(bob, "GET", v1+"/categorisation-rules/suggestions", nil)
	e.expect(r, 200, "")
}

func TestCategorisationSettingsOverHTTP(t *testing.T) {
	e, ann, bob := ledgerUsers(t)
	v1 := "/api/v1"
	r := e.do(ann, "GET", v1+"/categorisation/settings", nil)
	e.expect(r, 200, "")
	if r.body["autoApply"] != "all" {
		t.Fatalf("default = %v", r.body)
	}
	r = e.do(ann, "POST", v1+"/households", map[string]any{"name": "Home", "referenceCurrency": "EUR"})
	hh := r.body["id"].(string)
	e.expect(e.do(ann, "PUT", v1+"/categorisation/settings", map[string]any{"autoApply": "high"}), 200, "")
	e.expect(e.do(ann, "PUT", v1+"/categorisation/settings?householdId="+hh, map[string]any{"autoApply": "high"}), 200, "")
	e.expect(e.do(ann, "PUT", v1+"/categorisation/settings", map[string]any{"autoApply": "always"}), 400, "")
	r = e.do(ann, "GET", v1+"/categorisation/settings?householdId="+hh, nil)
	if r.body["autoApply"] != "high" || r.body["householdId"] != hh {
		t.Fatalf("household = %v", r.body)
	}
	// bob's own setting is untouched, and he cannot read or change ann's household's
	if r = e.do(bob, "GET", v1+"/categorisation/settings", nil); r.body["autoApply"] != "all" {
		t.Fatalf("bob = %v", r.body)
	}
	e.expect(e.do(bob, "GET", v1+"/categorisation/settings?householdId="+hh, nil), 404, "not_found")
	e.expect(e.do(bob, "PUT", v1+"/categorisation/settings?householdId="+hh, map[string]any{"autoApply": "off"}), 404, "not_found")
}
