package api_test

import (
	"fmt"
	"testing"
)

func TestRecurringChargeDueItemsAndMatchingOverHTTP(t *testing.T) {
	e, ann, bob := ledgerUsers(t) // today is 2026-11-18
	v1 := "/api/v1"
	r := e.do(ann, "POST", v1+"/households", map[string]any{"name": "Home", "referenceCurrency": "EUR"})
	hh := r.body["id"].(string)
	r = e.do(ann, "POST", v1+"/accounts", map[string]any{"householdId": hh, "name": "Joint", "type": "checking",
		"currency": "EUR", "openingBalance": eurJSON("0")})
	joint := r.body["id"].(string)

	rent := map[string]any{"name": "Rent", "amount": eurJSON("-90000"), "accountId": joint,
		"schedule": map[string]any{"every": 1, "unit": "month", "start": "2026-09-05"}}
	r = e.do(ann, "POST", v1+"/recurring-charges", rent)
	e.expect(r, 201, "")
	if r.body["shared"] != true || r.body["householdId"] != hh || r.body["graceDays"] != float64(3) ||
		r.body["schedule"].(map[string]any)["dayMode"] != "fixed" {
		t.Fatalf("charge = %v", r.body)
	}
	charge := r.body["id"].(string)
	e.expect(e.do(bob, "GET", v1+"/recurring-charges/"+charge, nil), 404, "not_found")
	e.expect(e.do(ann, "POST", v1+"/recurring-charges", map[string]any{"name": "x", "amount": eurJSON("-1"),
		"schedule": map[string]any{"every": 1, "unit": "week", "dayMode": "last_day", "start": "2026-01-01"}}), 400, "bad_request")
	e.expect(e.do(ann, "POST", v1+"/recurring-charges", map[string]any{"name": "x", "amount": eurJSON("-1"),
		"householdId": "nope", "schedule": map[string]any{"every": 1, "unit": "week", "start": "2026-01-01"}}), 404, "not_found")

	r = e.do(ann, "GET", v1+"/due-items?from=2026-10-01&to=2026-12-31", nil)
	e.expect(r, 200, "")
	got := ""
	for _, it := range r.list {
		it := it.(map[string]any)
		got += it["date"].(string) + ":" + it["state"].(string) + " "
	}
	if want := "2026-10-05:overdue 2026-11-05:overdue 2026-12-05:upcoming "; got != want {
		t.Fatalf("due items = %s, want %s", got, want)
	}
	e.expect(e.do(ann, "GET", v1+"/due-items?from=2026-01-01&to=2027-12-31", nil), 400, "bad_request")
	e.expect(e.do(ann, "GET", v1+"/due-items?from=2026-10-01", nil), 400, "bad_request")

	r = e.do(ann, "POST", v1+"/transactions", map[string]any{"accountId": joint, "amount": eurJSON("-93000"), "date": "2026-11-06"})
	paid := r.body["id"].(string)
	item := v1 + "/recurring-charges/" + charge + "/due-items/2026-11-05"
	r = e.do(ann, "GET", item+"/suggestions", nil)
	e.expect(r, 200, "")
	if len(r.list) != 1 || r.list[0].(map[string]any)["transaction"].(map[string]any)["id"] != paid {
		t.Fatalf("suggestions = %v", r.list)
	}
	e.expect(e.do(ann, "PUT", v1+"/recurring-charges/"+charge+"/due-items/2026-11-04/match", map[string]any{"transactionId": paid}), 404, "not_found")
	e.expect(e.do(bob, "PUT", item+"/match", map[string]any{"transactionId": paid}), 404, "not_found")
	r = e.do(ann, "PUT", item+"/match", map[string]any{"transactionId": paid})
	e.expect(r, 200, "")
	if r.body["state"] != "matched" || r.body["transactionId"] != paid {
		t.Fatalf("match = %v", r.body)
	}
	e.expect(e.do(ann, "PUT", v1+"/recurring-charges/"+charge+"/due-items/2026-10-05/match", map[string]any{"transactionId": paid}), 409, "conflict")
	e.expect(e.do(ann, "PUT", item+"/skip", nil), 409, "conflict")
	e.expect(e.do(ann, "DELETE", item+"/match", nil), 200, "")
	r = e.do(ann, "PUT", item+"/skip", nil)
	e.expect(r, 200, "")
	if r.body["state"] != "skipped" {
		t.Fatalf("skip = %v", r.body)
	}
	e.expect(e.do(ann, "DELETE", item+"/skip", nil), 200, "")
	e.expect(e.do(ann, "DELETE", item+"/skip", nil), 409, "conflict")

	r = e.do(ann, "GET", v1+"/recurring-charges/"+charge+"/history", nil)
	e.expect(r, 200, "")
	if len(r.list) != 5 || r.list[0].(map[string]any)["action"] != "unskip" || r.list[0].(map[string]any)["entityType"] != "recurring_charge" {
		t.Fatalf("history = %v", r.list)
	}

	// bob joins: he sees and may edit the Shared charge, but only its creator moves it
	e.expect(e.do(ann, "POST", v1+"/households/"+hh+"/invitations", map[string]any{"login": "bob"}), 202, "")
	r = e.do(bob, "GET", v1+"/me/household-invitations", nil)
	e.expect(e.do(bob, "POST", v1+"/me/household-invitations/"+r.list[0].(map[string]any)["id"].(string)+"/accept", nil), 200, "")
	rent["graceDays"] = 5
	r = e.do(bob, "PUT", v1+"/recurring-charges/"+charge, rent)
	e.expect(r, 200, "")
	if r.body["graceDays"] != float64(5) {
		t.Errorf("update = %v", r.body)
	}
	r = e.do(bob, "POST", v1+"/accounts", map[string]any{"name": "Bob's", "type": "checking", "currency": "EUR", "openingBalance": eurJSON("0")})
	rent["accountId"] = r.body["id"].(string)
	e.expect(e.do(bob, "PUT", v1+"/recurring-charges/"+charge, rent), 403, "forbidden")
	r = e.do(bob, "GET", v1+"/recurring-charges", nil)
	if len(r.list) != 1 {
		t.Errorf("bob's charges = %v", r.list)
	}
	e.expect(e.do(bob, "DELETE", v1+"/recurring-charges/"+charge, nil), 204, "")
	e.expect(e.do(ann, "GET", v1+"/recurring-charges/"+charge, nil), 404, "not_found")
}

func TestADueItemListingOver5000ItemsIsRefused(t *testing.T) {
	e, ann, _ := ledgerUsers(t)
	v1 := "/api/v1"
	for i := range 13 { // 13 daily charges over 400 days: 5200 Due items
		e.expect(e.do(ann, "POST", v1+"/recurring-charges", map[string]any{"name": fmt.Sprintf("Daily %d", i),
			"amount": eurJSON("-100"), "schedule": map[string]any{"every": 1, "unit": "day", "start": "2026-01-01"}}), 201, "")
	}
	e.expect(e.do(ann, "GET", v1+"/due-items?from=2026-01-01&to=2027-02-04", nil), 400, "too_many_items")
	r := e.do(ann, "GET", v1+"/due-items?from=2026-01-01&to=2026-12-31", nil) // 13 × 365 = 4745
	e.expect(r, 200, "")
	if len(r.list) != 13*365 {
		t.Errorf("items = %d", len(r.list))
	}
}

func TestOutsidersGet404OnDueItemsAndSchedulesStayWithin1900To2200(t *testing.T) {
	e, ann, bob := ledgerUsers(t)
	v1 := "/api/v1"
	gym := map[string]any{"name": "Gym", "amount": eurJSON("-3000"), "archived": true,
		"schedule": map[string]any{"every": 1, "unit": "month", "start": "1900-01-15"}}
	r := e.do(ann, "POST", v1+"/recurring-charges", gym)
	e.expect(r, 201, "")
	charge := r.body["id"].(string)
	item := v1 + "/recurring-charges/" + charge + "/due-items/2026-11-15"
	e.expect(e.do(bob, "GET", item+"/suggestions", nil), 404, "not_found")
	e.expect(e.do(bob, "PUT", item+"/skip", nil), 404, "not_found")
	e.expect(e.do(bob, "GET", v1+"/recurring-charges/"+charge+"/history", nil), 404, "not_found")
	e.expect(e.do(bob, "GET", v1+"/due-items?from=2026-11-01&to=2026-11-30&chargeId="+charge, nil), 404, "not_found")
	e.expect(e.do(ann, "PUT", item+"/skip", nil), 200, "")

	// omitted archived keeps it; archived charges are listed only on request
	delete(gym, "archived")
	r = e.do(ann, "PUT", v1+"/recurring-charges/"+charge, gym)
	e.expect(r, 200, "")
	if r.body["archived"] != true {
		t.Errorf("archived cleared: %v", r.body)
	}
	r = e.do(ann, "GET", v1+"/recurring-charges", nil)
	if len(r.list) != 0 {
		t.Errorf("archived listed: %v", r.list)
	}
	r = e.do(ann, "GET", v1+"/recurring-charges?includeArchived=true", nil)
	if len(r.list) != 1 {
		t.Errorf("includeArchived: %v", r.list)
	}

	gym["schedule"] = map[string]any{"every": 1, "unit": "month", "start": "1899-12-31"}
	e.expect(e.do(ann, "POST", v1+"/recurring-charges", gym), 400, "bad_request")
	e.expect(e.do(ann, "GET", v1+"/due-items?from=2201-01-01&to=2201-01-31", nil), 400, "bad_request")
}

func TestProvisionFromOverHTTPSpreadsALeftToLiveCharge(t *testing.T) {
	e, ann, _ := ledgerUsers(t)
	v1 := "/api/v1"
	e.expect(e.do(ann, "POST", v1+"/accounts", map[string]any{"name": "Mine", "type": "checking", "currency": "EUR", "openingBalance": eurJSON("0")}), 201, "")
	one := func(provisionFrom any) map[string]any {
		b := map[string]any{"name": "Tyres", "amount": eurJSON("-120000"),
			"schedule": map[string]any{"every": 1, "unit": "year", "start": "2026-12-01", "count": 1}}
		if provisionFrom != nil {
			b["provisionFrom"] = provisionFrom
		}
		return b
	}
	for _, bad := range []any{"2026-12-02", "1899-12-31", "2026-02-30", "soon"} {
		e.expect(e.do(ann, "POST", v1+"/recurring-charges", one(bad)), 400, "bad_request")
	}
	r := e.do(ann, "POST", v1+"/recurring-charges", one("2026-09-10"))
	e.expect(r, 201, "")
	if r.body["provisionFrom"] != "2026-09-10" {
		t.Fatalf("charge = %v", r.body)
	}
	id := r.body["id"].(string)
	charges := func(month string) string {
		r := e.do(ann, "GET", v1+"/budget/left-to-live?month="+month, nil)
		e.expect(r, 200, "")
		tot := r.body["totals"].([]any)
		if len(tot) == 0 {
			return ""
		}
		return minorOf(tot[0].(map[string]any)["charges"])
	}
	// Sep..Dec: 4 months of 300.00; the cash view keeps the whole payment in December
	for month, want := range map[string]string{"2026-08": "", "2026-09": "30000", "2026-11": "30000", "2026-12": "30000", "2027-01": ""} {
		if got := charges(month); got != want {
			t.Errorf("%s charges = %q, want %q", month, got, want)
		}
	}
	// replacing without it clears it: December alone
	e.expect(e.do(ann, "PUT", v1+"/recurring-charges/"+id, one(nil)), 200, "")
	if got := charges("2026-11"); got != "" {
		t.Errorf("after clearing, November charges = %q", got)
	}
}

func TestChargeSuggestionsOverHTTP(t *testing.T) {
	e, ann, bob := ledgerUsers(t)
	v1 := "/api/v1"
	r := e.do(ann, "POST", v1+"/accounts", map[string]any{"name": "Mine", "type": "checking", "currency": "EUR", "openingBalance": eurJSON("0")})
	acc := r.body["id"].(string)
	for _, d := range []string{"2026-07-05", "2026-08-05", "2026-09-05", "2026-10-05", "2026-11-05"} {
		e.expect(e.do(ann, "POST", v1+"/transactions", map[string]any{"accountId": acc, "amount": eurJSON("-1699"), "date": d, "description": "NETFLIX"}), 201, "")
	}
	r = e.do(ann, "GET", v1+"/recurring-charges/suggestions", nil)
	e.expect(r, 200, "")
	if len(r.list) != 1 {
		t.Fatalf("suggestions = %v", r.list)
	}
	s := r.list[0].(map[string]any)
	if s["merchantKey"] != "NETFLIX" || s["amountFixed"] != true || s["pastLines"] != float64(5) || s["schedule"].(map[string]any)["unit"] != "month" {
		t.Fatalf("suggestion = %v", s)
	}
	if r = e.do(bob, "GET", v1+"/recurring-charges/suggestions", nil); len(r.list) != 0 {
		t.Fatalf("bob sees %v", r.list)
	}

	body := map[string]any{"scope": s["scope"], "merchantKey": "NETFLIX", "sign": "out", "accountId": acc, "matchPast": true,
		"charge": map[string]any{"name": "Streaming", "amount": s["amount"], "accountId": acc, "schedule": s["schedule"], "graceDays": s["graceDays"]}}
	r = e.do(ann, "POST", v1+"/recurring-charges/suggestions/accept", body)
	e.expect(r, 201, "")
	if r.body["matched"] != float64(5) || r.body["runId"] == nil || r.body["ruleCreated"] != false {
		t.Fatalf("accept = %v", r.body)
	}
	body["createRule"] = true
	e.expect(e.do(ann, "POST", v1+"/recurring-charges/suggestions/accept", body), 400, "bad_request")

	e.expect(e.do(bob, "POST", v1+"/recurring-charges/suggestions/dismiss", map[string]any{"scope": "personal", "merchantKey": "X", "sign": "out", "accountId": acc}), 404, "not_found")
	e.expect(e.do(ann, "POST", v1+"/recurring-charges/suggestions/dismiss", map[string]any{"scope": "personal", "merchantKey": "X", "sign": "out", "accountId": acc}), 204, "")
}
