package api_test

import (
	"testing"
)

func cadJSON(minor string) map[string]any { return map[string]any{"minor": minor, "currency": "CAD"} }

func minorOf(v any) string { return v.(map[string]any)["minor"].(string) }

// TestEquityLeftToLiveCapsAndScenarioOverHTTP runs a sample Household budget end to end: a CAD Household's
// Shared charges, a matched rent payment and 120 of other spending.
func TestEquityLeftToLiveCapsAndScenarioOverHTTP(t *testing.T) {
	e, ann, bob := ledgerUsers(t)
	v1 := "/api/v1"
	r := e.do(ann, "POST", v1+"/households", map[string]any{"name": "Sample", "referenceCurrency": "CAD"})
	hh := r.body["id"].(string)
	r = e.do(ann, "POST", v1+"/accounts", map[string]any{"householdId": hh, "name": "Joint", "type": "checking",
		"currency": "CAD", "openingBalance": cadJSON("0")})
	joint := r.body["id"].(string)
	monthly := func(day string) map[string]any {
		return map[string]any{"every": 1, "unit": "month", "start": "2026-01-" + day}
	}
	charges := map[string]string{}
	for _, c := range []struct {
		name, minor string
		sched       map[string]any
	}{
		{"salary-a", "400000", monthly("28")}, {"salary-b", "300000", monthly("28")},
		{"rent", "-240000", monthly("01")}, {"insurance", "-30000", monthly("05")}, {"food", "-70000", monthly("01")},
		{"hosting", "-2995", map[string]any{"every": 1, "unit": "year", "start": "2026-03-15"}},
		{"plates", "-36000", map[string]any{"every": 1, "unit": "year", "start": "2026-11-10"}},
	} {
		r = e.do(ann, "POST", v1+"/recurring-charges", map[string]any{"name": c.name, "amount": cadJSON(c.minor),
			"accountId": joint, "schedule": c.sched})
		e.expect(r, 201, "")
		charges[c.name] = r.body["id"].(string)
	}
	r = e.do(ann, "POST", v1+"/transactions", map[string]any{"accountId": joint, "amount": cadJSON("-240000"), "date": "2026-11-01"})
	e.expect(e.do(ann, "PUT", v1+"/recurring-charges/"+charges["rent"]+"/due-items/2026-11-01/match",
		map[string]any{"transactionId": r.body["id"]}), 200, "")
	e.expect(e.do(ann, "POST", v1+"/transactions", map[string]any{"accountId": joint, "amount": cadJSON("-12000"),
		"date": "2026-11-12"}), 201, "")

	r = e.do(ann, "GET", v1+"/budget/left-to-live?householdId="+hh+"&month=2026-11", nil)
	e.expect(r, 200, "")
	tot := r.body["totals"].([]any)
	if len(tot) != 1 {
		t.Fatalf("totals = %v", tot)
	}
	got := tot[0].(map[string]any)
	for field, want := range map[string]string{"income": "700000", "charges": "343250", "spentOutsideCharges": "12000",
		"leftToLive": "344750", "cashCharges": "376000", "cashLeftToLive": "312000"} {
		if minorOf(got[field]) != want {
			t.Errorf("%s = %s, want %s", field, minorOf(got[field]), want)
		}
	}
	e.expect(e.do(bob, "GET", v1+"/budget/left-to-live?householdId="+hh+"&month=2026-11", nil), 404, "not_found")
	e.expect(e.do(ann, "GET", v1+"/budget/left-to-live?householdId="+hh+"&month=2026-13", nil), 400, "bad_request")

	// Caps: the seeded Food category, in the Reference currency
	r = e.do(ann, "GET", v1+"/categories?householdId="+hh, nil)
	var food string
	for _, c := range r.list {
		if c := c.(map[string]any); c["key"] == "food" {
			food = c["id"].(string)
		}
	}
	if food == "" {
		t.Fatalf("no food category in %v", r.list)
	}
	e.expect(e.do(ann, "PUT", v1+"/budget/caps/"+food, map[string]any{"amount": eurJSON("1")}), 400, "bad_request")
	e.expect(e.do(bob, "PUT", v1+"/budget/caps/"+food, map[string]any{"amount": cadJSON("1")}), 404, "not_found")
	r = e.do(ann, "PUT", v1+"/budget/caps/"+food, map[string]any{"amount": cadJSON("60000")})
	e.expect(r, 200, "")
	e.expect(e.do(ann, "PUT", v1+"/households/"+hh, map[string]any{"name": "Sample", "referenceCurrency": "EUR"}), 409, "caps_exist")
	r = e.do(ann, "GET", v1+"/budget/caps?householdId="+hh+"&month=2026-11", nil)
	e.expect(r, 200, "")
	if r.body["currency"] != "CAD" || len(r.body["statuses"].([]any)) != 1 || len(r.body["unconverted"].([]any)) != 0 {
		t.Fatalf("caps = %v", r.body)
	}
	r = e.do(ann, "GET", v1+"/budget/caps/"+food+"/history", nil)
	if len(r.list) != 1 || r.list[0].(map[string]any)["entityType"] != "cap" {
		t.Fatalf("cap history = %v", r.list)
	}

	// Scenario "One salary": one salary gone, food down to 500, pharmacy 40 added
	r = e.do(ann, "POST", v1+"/budget/scenarios", map[string]any{"householdId": hh, "name": "One salary",
		"removeChargeIds": []string{charges["salary-b"]},
		"lines": []any{
			map[string]any{"chargeId": charges["food"], "name": "food", "kind": "charge", "amount": cadJSON("50000"), "schedule": monthly("01")},
			map[string]any{"name": "pharmacy", "kind": "charge", "amount": cadJSON("4000"), "schedule": monthly("01")},
		}})
	e.expect(r, 201, "")
	scen := r.body["id"].(string)
	e.expect(e.do(ann, "POST", v1+"/budget/scenarios", map[string]any{"householdId": hh, "name": "x",
		"removeChargeIds": []string{"nope"}}), 404, "not_found")
	r = e.do(ann, "GET", v1+"/budget/scenarios/"+scen+"/evaluate?month=2026-11", nil)
	e.expect(r, 200, "")
	sum := r.body["totals"].([]any)[0].(map[string]any)
	delta := r.body["delta"].([]any)[0].(map[string]any)
	if minorOf(sum["leftToLive"]) != "60750" || minorOf(delta["leftToLive"]) != "-284000" || minorOf(sum["cashLeftToLive"]) != "28000" {
		t.Fatalf("evaluation = %v", r.body)
	}
	r = e.do(ann, "GET", v1+"/budget/scenarios?householdId="+hh, nil)
	if len(r.list) != 1 {
		t.Fatalf("scenarios = %v", r.list)
	}
	e.expect(e.do(ann, "DELETE", v1+"/budget/scenarios/"+scen, nil), 204, "")
	e.expect(e.do(ann, "GET", v1+"/budget/scenarios/"+scen, nil), 404, "not_found")
	r = e.do(ann, "GET", v1+"/budget/scenarios/"+scen+"/history", nil)
	if len(r.list) != 2 || r.list[0].(map[string]any)["entityType"] != "scenario" {
		t.Fatalf("scenario history = %v", r.list)
	}
}

func TestCashflowOverHTTP(t *testing.T) {
	e, ann, bob := ledgerUsers(t)
	v1 := "/api/v1"
	r := e.do(ann, "POST", v1+"/households", map[string]any{"name": "Flow", "referenceCurrency": "CAD"})
	hh := r.body["id"].(string)
	r = e.do(ann, "POST", v1+"/accounts", map[string]any{"householdId": hh, "name": "Joint", "type": "checking",
		"currency": "CAD", "openingBalance": cadJSON("0")})
	joint := r.body["id"].(string)
	cats := map[string]string{}
	for _, c := range e.do(ann, "GET", v1+"/categories?householdId="+hh, nil).list {
		c := c.(map[string]any)
		if k, ok := c["key"].(string); ok {
			cats[k] = c["id"].(string)
		}
	}
	for _, l := range []struct{ minor, cat string }{{"300000", "salary"}, {"-50000", "groceries"}, {"-20000", "groceries"}} {
		e.expect(e.do(ann, "POST", v1+"/transactions", map[string]any{"accountId": joint, "amount": cadJSON(l.minor),
			"date": "2026-11-05", "categoryId": cats[l.cat]}), 201, "")
	}
	r = e.do(bob, "GET", v1+"/budget/cashflow?householdId="+hh+"&month=2026-11", nil)
	e.expect(r, 404, "not_found")
	r = e.do(ann, "GET", v1+"/budget/cashflow?householdId="+hh+"&month=2026-11", nil)
	e.expect(r, 200, "")
	if r.body["currency"] != "CAD" || minorOf(r.body["income"]) != "300000" || minorOf(r.body["expenses"]) != "70000" {
		t.Fatalf("cashflow = %v", r.body)
	}
	nodes, links := r.body["nodes"].([]any), r.body["links"].([]any)
	if len(nodes) != 4 || len(links) != 3 {
		t.Fatalf("nodes = %v, links = %v", nodes, links)
	}
	last := links[2].(map[string]any)
	if last["source"] != "budget" || last["target"] != "savings" || minorOf(last["amount"]) != "230000" {
		t.Fatalf("savings link = %v", last)
	}
	e.expect(e.do(ann, "GET", v1+"/budget/cashflow?householdId="+hh+"&month=2026-13", nil), 400, "bad_request")
	r = e.do(ann, "GET", v1+"/budget/cashflow?householdId="+hh+"&month=2025-01", nil)
	e.expect(r, 200, "")
	if r.body["currency"] != "CAD" || minorOf(r.body["income"]) != "0" || len(r.body["nodes"].([]any)) != 0 {
		t.Fatalf("empty month = %v", r.body)
	}
}
