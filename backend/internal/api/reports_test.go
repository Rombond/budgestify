package api_test

import (
	"net/url"
	"testing"
)

func reportsURL(report, hh, from, to string) string {
	return v1 + "/reports/" + report + "?householdId=" + url.QueryEscape(hh) + "&from=" + from + "&to=" + to
}

// TestReportsOverHTTP: ann and bob share the Home Household (Bob joins on 2026-11-18, so every line is dated
// then); every number is worked out by hand.
func TestReportsOverHTTP(t *testing.T) {
	h := newSharingHome(t)
	e := h.e
	cats := map[string]string{}
	var walk func(list []any)
	walk = func(list []any) {
		for _, c := range list {
			c := c.(map[string]any)
			if k, ok := c["key"].(string); ok {
				cats[k] = c["id"].(string)
			}
			walk(c["children"].([]any))
		}
	}
	walk(e.do(h.ann, "GET", v1+"/categories?householdId="+h.hh, nil).list)
	tx := func(who int, acc, minor, cur, date, cat string, extra map[string]any) {
		t.Helper()
		body := map[string]any{"accountId": acc, "amount": map[string]any{"minor": minor, "currency": cur}, "date": date,
			"categoryId": cats[cat]}
		for k, v := range extra {
			body[k] = v
		}
		client := h.ann
		if who == 1 {
			client = h.bob
		}
		e.expect(e.do(client, "POST", v1+"/transactions", body), 201, "")
	}
	e.expect(e.do(h.ann, "PUT", v1+"/households/"+h.hh+"/fx-rates/USD", map[string]any{"rate": "0.5"}), 200, "")
	tx(0, h.joint, "300000", "EUR", "2026-11-18", "salary", nil)
	tx(0, h.joint, "-40000", "EUR", "2026-11-18", "groceries", nil)
	tx(0, h.account(t, h.ann, "", "Ann USD", "USD"), "-20000", "USD", "2026-11-18", "groceries", map[string]any{"shared": true, "householdId": h.hh}) // 100.00 EUR
	tx(0, h.annAcc, "-5000", "EUR", "2026-11-18", "groceries", map[string]any{"householdId": h.hh})                                                   // ann's private
	tx(1, h.bobAcc, "-7000", "EUR", "2026-11-18", "groceries", map[string]any{"householdId": h.hh})                                                   // bob's private
	tx(0, h.account(t, h.ann, "", "Ann CAD", "CAD"), "-3000", "CAD", "2026-11-18", "groceries", map[string]any{"shared": true, "householdId": h.hh})  // no CAD rate
	e.expect(e.do(h.ann, "POST", v1+"/transfers", map[string]any{"fromAccountId": h.annAcc, "toAccountId": h.joint,
		"amount": eurJSON("1000"), "date": "2026-11-18"}), 201, "")

	// Recurring charges and a Cap for the plan
	monthly := map[string]any{"every": 1, "unit": "month", "start": "2026-11-01"}
	e.expect(e.do(h.ann, "POST", v1+"/recurring-charges", map[string]any{"name": "food", "amount": eurJSON("-40000"),
		"accountId": h.joint, "categoryId": cats["groceries"], "schedule": monthly}), 201, "")
	e.expect(e.do(h.ann, "POST", v1+"/recurring-charges", map[string]any{"name": "pay", "amount": eurJSON("300000"),
		"accountId": h.joint, "categoryId": cats["salary"], "schedule": monthly}), 201, "")
	e.expect(e.do(h.ann, "PUT", v1+"/budget/caps/"+cats["food"], map[string]any{"amount": eurJSON("60000")}), 200, "")

	// spending by category: groceries 400.00 + 100.00 (shared lines only), rolled up into food
	r := e.do(h.bob, "GET", reportsURL("spending-by-category", h.hh, "2026-10", "2026-12"), nil)
	e.expect(r, 200, "")
	months := r.body["months"].([]any)
	if r.body["currency"] != "EUR" || len(months) != 3 {
		t.Fatalf("spending = %v", r.body)
	}
	nov := months[1].(map[string]any)
	if minorOf(nov["income"]) != "300000" || minorOf(nov["expenses"]) != "50000" || len(months[0].(map[string]any)["categories"].([]any)) != 0 {
		t.Fatalf("november = %v", nov)
	}
	var sawFood, sawGroceries bool
	for _, c := range nov["categories"].([]any) {
		c := c.(map[string]any)
		switch c["categoryId"] {
		case cats["food"]:
			sawFood = minorOf(c["own"]) == "0" && minorOf(c["total"]) == "50000"
		case cats["groceries"]:
			sawGroceries = minorOf(c["own"]) == "50000" && minorOf(c["total"]) == "50000"
		}
	}
	if !sawFood || !sawGroceries {
		t.Fatalf("categories = %v", nov["categories"])
	}
	un := r.body["unconverted"].([]any)
	if len(un) != 1 || un[0].(map[string]any)["month"] != "2026-11" || minorOf(un[0].(map[string]any)["amount"]) != "-3000" {
		t.Fatalf("unconverted = %v", un)
	}

	// planned vs actual: food's Cap lifts its plan from 400.00 to 600.00
	r = e.do(h.ann, "GET", reportsURL("planned-vs-actual", h.hh, "2026-11", "2026-12"), nil)
	e.expect(r, 200, "")
	nov = r.body["months"].([]any)[0].(map[string]any)
	if minorOf(nov["plannedIncome"]) != "300000" || minorOf(nov["actualIncome"]) != "300000" ||
		minorOf(nov["plannedExpenses"]) != "60000" || minorOf(nov["actualExpenses"]) != "50000" {
		t.Fatalf("plan november = %v", nov)
	}
	dec := r.body["months"].([]any)[1].(map[string]any)
	if minorOf(dec["plannedExpenses"]) != "60000" || minorOf(dec["actualExpenses"]) != "0" {
		t.Fatalf("plan december = %v", dec)
	}
	for _, row := range nov["rows"].([]any) {
		row := row.(map[string]any)
		if row["categoryId"] == cats["food"] && (minorOf(row["cap"]) != "60000" || minorOf(row["planned"]) != "60000" || minorOf(row["actual"]) != "50000") {
			t.Fatalf("food row = %v", row)
		}
	}

	// savings: equal split of every Shared line; private lines only in their owner's own row
	flow := func(v any, field, want string) {
		t.Helper()
		if got := minorOf(v.(map[string]any)[field]); got != want {
			t.Fatalf("%s = %s, want %s in %v", field, got, want, v)
		}
	}
	member := func(body map[string]any, id string) map[string]any {
		t.Helper()
		for _, m := range body["months"].([]any)[0].(map[string]any)["members"].([]any) {
			if m := m.(map[string]any); m["memberId"] == id {
				return m
			}
		}
		t.Fatalf("no member %s", id)
		return nil
	}
	r = e.do(h.ann, "GET", reportsURL("savings", h.hh, "2026-11", "2026-11"), nil)
	e.expect(r, 200, "")
	household := r.body["months"].([]any)[0].(map[string]any)["household"]
	flow(household, "income", "300000")
	flow(household, "expenses", "50000")
	flow(household, "savings", "250000")
	if household.(map[string]any)["rate"] != "0.8333" {
		t.Fatalf("household = %v", household)
	}
	ann, bob := member(r.body, h.annID), member(r.body, h.bobID)
	flow(ann["shared"], "income", "150000")
	flow(ann["shared"], "expenses", "25000")
	flow(ann["personal"], "expenses", "5000")
	flow(ann["total"], "savings", "120000")
	if ann["total"].(map[string]any)["rate"] != "0.8" {
		t.Fatalf("ann = %v", ann)
	}
	if _, ok := bob["personal"]; ok {
		t.Fatalf("ann sees bob's private lines: %v", bob)
	}
	flow(bob["total"], "expenses", "25000")
	flow(bob["total"], "savings", "125000")
	r = e.do(h.bob, "GET", reportsURL("savings", h.hh, "2026-11", "2026-11"), nil)
	e.expect(r, 200, "")
	ann, bob = member(r.body, h.annID), member(r.body, h.bobID)
	if _, ok := ann["personal"]; ok {
		t.Fatalf("bob sees ann's private lines: %v", ann)
	}
	flow(bob["personal"], "expenses", "7000")
	flow(bob["total"], "expenses", "32000")
	flow(ann["total"], "expenses", "25000")

	// savings rate
	r = e.do(h.ann, "GET", reportsURL("savings-rate", h.hh, "2026-10", "2026-11"), nil)
	e.expect(r, 200, "")
	rm := r.body["months"].([]any)
	if len(rm) != 2 || rm[0].(map[string]any)["rate"] != nil || rm[1].(map[string]any)["rate"] != "0.8333" {
		t.Fatalf("rates = %v", rm)
	}

	// somebody outside the Household learns nothing; bad parameters are refused
	out := e.client()
	e.expect(e.do(out, "POST", v1+"/auth/register", reg("cat", "correct horse", e.invite(h.ann, nil))), 201, "")
	// ... even as a Member of another Household
	e.expect(e.do(out, "POST", v1+"/households", map[string]any{"name": "Elsewhere", "referenceCurrency": "EUR"}), 201, "")
	for _, rep := range []string{"spending-by-category", "planned-vs-actual", "savings", "savings-rate"} {
		e.expect(e.do(out, "GET", reportsURL(rep, h.hh, "2026-11", "2026-11"), nil), 404, "not_found")
		e.expect(e.do(h.ann, "GET", reportsURL(rep, h.hh, "2026-12", "2026-11"), nil), 400, "bad_request")
		e.expect(e.do(h.ann, "GET", reportsURL(rep, h.hh, "2020-01", "2026-11"), nil), 400, "bad_request")
		e.expect(e.do(h.ann, "GET", reportsURL(rep, h.hh, "2026-13", "2026-11"), nil), 400, "bad_request")
		e.expect(e.do(h.ann, "GET", v1+"/reports/"+rep+"?from=2026-11&to=2026-11", nil), 400, "bad_request")
		e.expect(e.do(h.ann, "GET", reportsURL(rep, "nope", "2026-11", "2026-11"), nil), 404, "not_found")
	}
}

// A Recurring charge is planned as income or expense by its category's kind, not by its sign.
func TestPlannedChargesFollowTheirCategoryKind(t *testing.T) {
	h := newSharingHome(t)
	var salary string
	var walk func(list []any)
	walk = func(list []any) {
		for _, c := range list {
			c := c.(map[string]any)
			if c["key"] == "salary" {
				salary = c["id"].(string)
			}
			walk(c["children"].([]any))
		}
	}
	walk(h.e.do(h.ann, "GET", v1+"/categories?householdId="+h.hh, nil).list)
	h.e.expect(h.e.do(h.ann, "POST", v1+"/recurring-charges", map[string]any{"name": "clawback", "amount": eurJSON("-5000"),
		"accountId": h.joint, "categoryId": salary,
		"schedule": map[string]any{"every": 1, "unit": "month", "start": "2026-11-01"}}), 201, "")
	r := h.e.do(h.ann, "GET", reportsURL("planned-vs-actual", h.hh, "2026-11", "2026-11"), nil)
	h.e.expect(r, 200, "")
	m := r.body["months"].([]any)[0].(map[string]any)
	if minorOf(m["plannedIncome"]) != "5000" || minorOf(m["plannedExpenses"]) != "0" {
		t.Fatalf("month = %v", m)
	}
}
