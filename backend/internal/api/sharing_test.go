package api_test

import (
	"net/http"
	"testing"
)

// sharingHome is ann and bob in a home Household "Home" (EUR) with a joint Account and a personal Account each.
type sharingHome struct {
	e                     *env
	ann, bob              *http.Client
	annID, bobID, hh      string
	joint, annAcc, bobAcc string
}

func newSharingHome(t *testing.T) *sharingHome {
	t.Helper()
	e, ann, bob := ledgerUsers(t)
	h := &sharingHome{e: e, ann: ann, bob: bob, annID: userID(e, ann), bobID: userID(e, bob)}
	h.hh = h.household(t, map[string]any{"name": "Home", "referenceCurrency": "EUR"})
	e.expect(e.do(ann, "POST", v1+"/households/"+h.hh+"/invitations", map[string]any{"login": "bob"}), 202, "")
	r := e.do(bob, "GET", v1+"/me/household-invitations", nil)
	e.expect(e.do(bob, "POST", v1+"/me/household-invitations/"+r.list[0].(map[string]any)["id"].(string)+"/accept", nil), 200, "")
	h.joint = h.account(t, ann, h.hh, "Joint", "EUR")
	h.annAcc = h.account(t, ann, "", "Ann", "EUR")
	h.bobAcc = h.account(t, bob, "", "Bob", "EUR")
	return h
}

const v1 = "/api/v1"

func (h *sharingHome) household(t *testing.T, body map[string]any) string {
	t.Helper()
	r := h.e.do(h.ann, "POST", v1+"/households", body)
	h.e.expect(r, 201, "")
	return r.body["id"].(string)
}

func (h *sharingHome) account(t *testing.T, c *http.Client, hh, name, cur string) string {
	t.Helper()
	body := map[string]any{"name": name, "type": "checking", "currency": cur,
		"openingBalance": map[string]any{"minor": "0", "currency": cur}}
	if hh != "" {
		body["householdId"] = hh
	}
	r := h.e.do(c, "POST", v1+"/accounts", body)
	h.e.expect(r, 201, "")
	return r.body["id"].(string)
}

// shared records a Shared line of the Household on a personal Account.
func (h *sharingHome) shared(t *testing.T, c *http.Client, acc, minor, date string) string {
	t.Helper()
	r := h.e.do(c, "POST", v1+"/transactions", map[string]any{"accountId": acc, "amount": eurJSON(minor), "date": date,
		"description": "shared " + minor, "shared": true, "householdId": h.hh})
	h.e.expect(r, 201, "")
	return r.body["id"].(string)
}

// nets are the balances of the Household by Member id, in minor units.
func (h *sharingHome) nets(t *testing.T, c *http.Client) (map[string]string, map[string]any) {
	t.Helper()
	r := h.e.do(c, "GET", v1+"/households/"+h.hh+"/balances", nil)
	h.e.expect(r, 200, "")
	out := map[string]string{}
	for _, m := range r.body["members"].([]any) {
		m := m.(map[string]any)
		net := m["net"].(map[string]any)
		if net["currency"] != "EUR" {
			t.Fatalf("net = %v", net)
		}
		out[m["memberId"].(string)] = net["minor"].(string)
	}
	return out, r.body
}

func (h *sharingHome) wantNets(t *testing.T, ann, bob string) {
	t.Helper()
	got, _ := h.nets(t, h.ann)
	if got[h.annID] != ann || got[h.bobID] != bob {
		t.Fatalf("nets = %v, want ann %s bob %s", got, ann, bob)
	}
}

func TestSplitRuleAndBalancesOverHTTP(t *testing.T) {
	h := newSharingHome(t)
	e := h.e
	rule := v1 + "/households/" + h.hh + "/split-rule"

	r := e.do(h.bob, "GET", rule, nil)
	e.expect(r, 200, "")
	if r.body["kind"] != "equal" {
		t.Fatalf("default = %v", r.body)
	}
	e.expect(e.do(h.bob, "PUT", rule, map[string]any{"kind": "equal"}), 403, "forbidden")
	e.expect(e.do(h.ann, "PUT", rule, map[string]any{"kind": "exact_amounts", "shares": []any{}}), 400, "bad_request")
	e.expect(e.do(h.ann, "PUT", rule, map[string]any{"kind": "fixed_shares",
		"shares": []any{map[string]any{"memberId": h.annID, "basisPoints": 5000}}}), 400, "bad_request")
	e.expect(e.do(h.ann, "PUT", rule, map[string]any{"kind": "equal", "memberIds": []string{"nobody"}}), 400, "bad_request")
	// an outsider sees nothing
	out := e.client()
	e.expect(e.do(out, "POST", v1+"/auth/register", reg("cat", "correct horse", e.invite(h.ann, nil))), 201, "")
	e.expect(e.do(out, "GET", rule, nil), 404, "not_found")
	e.expect(e.do(out, "GET", v1+"/households/"+h.hh+"/balances", nil), 404, "not_found")
	e.expect(e.do(out, "GET", v1+"/households/"+h.hh+"/settlements", nil), 404, "not_found")

	// (a) ann paid 90.00 for the Household from her own Account: bob owes half
	paid := h.shared(t, h.ann, h.annAcc, "-9000", "2026-11-18")
	h.wantNets(t, "4500", "-4500")
	_, body := h.nets(t, h.bob)
	sug := body["suggestions"].([]any)
	if len(sug) != 1 || sug[0].(map[string]any)["fromMemberId"] != h.bobID || sug[0].(map[string]any)["toMemberId"] != h.annID ||
		sug[0].(map[string]any)["amount"].(map[string]any)["minor"] != "4500" || body["complete"] != true {
		t.Fatalf("balances = %v", body)
	}
	// a private line, a Shared line on a joint Account and a Transfer create nothing
	e.expect(e.do(h.ann, "POST", v1+"/transactions", map[string]any{"accountId": h.annAcc, "amount": eurJSON("-700"), "date": "2026-11-18"}), 201, "")
	e.expect(e.do(h.ann, "POST", v1+"/transactions", map[string]any{"accountId": h.joint, "amount": eurJSON("-1234"), "date": "2026-11-18"}), 201, "")
	e.expect(e.do(h.ann, "POST", v1+"/transfers", map[string]any{"fromAccountId": h.annAcc, "toAccountId": h.joint,
		"amount": eurJSON("1000"), "date": "2026-11-18"}), 201, "")
	h.wantNets(t, "4500", "-4500")

	// a refund of 10.00 reverses its share
	h.shared(t, h.ann, h.annAcc, "1000", "2026-11-18")
	h.wantNets(t, "4000", "-4000")

	// override of the line: 70 / 30
	sharing := v1 + "/transactions/" + paid + "/sharing"
	r = e.do(h.bob, "GET", sharing, nil)
	e.expect(r, 200, "")
	if r.body["splitRule"] != nil || r.body["paidByMemberId"] != nil {
		t.Fatalf("sharing = %v", r.body)
	}
	e.expect(e.do(h.bob, "PUT", sharing, map[string]any{"splitRule": map[string]any{"kind": "fixed_shares", "shares": []any{
		map[string]any{"memberId": h.annID, "basisPoints": 7000}, map[string]any{"memberId": h.bobID, "basisPoints": 3000}}}}), 200, "")
	h.wantNets(t, "2200", "-2200") // 90.00: ann paid, owes 63.00 -> +27.00; refund 10.00 split equal: -5.00
	e.expect(e.do(h.bob, "PUT", sharing, map[string]any{"splitRule": map[string]any{"kind": "exact_amounts", "shares": []any{
		map[string]any{"memberId": h.annID, "amount": eurJSON("8000")}, map[string]any{"memberId": h.bobID, "amount": eurJSON("500")}}}}), 400, "bad_request")
	e.expect(e.do(h.bob, "PUT", sharing, map[string]any{"splitRule": map[string]any{"kind": "exact_amounts", "shares": []any{
		map[string]any{"memberId": h.annID, "amount": eurJSON("9000")}, map[string]any{"memberId": h.bobID, "amount": eurJSON("0")}}}}), 200, "")
	h.wantNets(t, "-500", "500")                                                                         // ann owes the whole 90.00 herself: +0; the refund reverses 5.00 each
	e.expect(e.do(h.bob, "PUT", sharing, map[string]any{"paidByMemberId": h.bobID}), 400, "bad_request") // not a trip
	e.expect(e.do(h.bob, "DELETE", sharing, nil), 204, "")
	h.wantNets(t, "4000", "-4000")
	// a subset of Members: only ann takes part, so nobody owes
	e.expect(e.do(h.bob, "PUT", sharing, map[string]any{"splitRule": map[string]any{"kind": "equal", "memberIds": []string{h.annID}}}), 200, "")
	h.wantNets(t, "-500", "500")
	e.expect(e.do(h.bob, "DELETE", sharing, nil), 204, "")
	// a private line has no sharing
	priv := e.do(h.ann, "POST", v1+"/transactions", map[string]any{"accountId": h.annAcc, "amount": eurJSON("-5"), "date": "2026-11-18"})
	e.expect(e.do(h.ann, "GET", v1+"/transactions/"+priv.body["id"].(string)+"/sharing", nil), 400, "bad_request")
	e.expect(e.do(h.bob, "GET", v1+"/transactions/"+priv.body["id"].(string)+"/sharing", nil), 404, "not_found")

	// (b) bob's Personal charge of 30.00 on the joint Account: ann is owed it, whatever the default
	r = e.do(h.bob, "POST", v1+"/transactions", map[string]any{"accountId": h.joint, "amount": eurJSON("-3000"), "date": "2026-11-18",
		"personalChargeUserId": h.bobID})
	e.expect(r, 201, "")
	h.wantNets(t, "7000", "-7000")

	// the default rule changes every line without an override
	e.expect(e.do(h.ann, "PUT", rule, map[string]any{"kind": "fixed_shares", "shares": []any{
		map[string]any{"memberId": h.annID, "basisPoints": 2500}, map[string]any{"memberId": h.bobID, "basisPoints": 7500}}}), 200, "")
	// 90.00 paid by ann: bob owes 67.50; refund 10.00: -7.50 -> 60.00; Personal charge: ann gets all 30.00
	h.wantNets(t, "9000", "-9000")
	r = e.do(h.bob, "GET", rule, nil)
	if r.body["kind"] != "fixed_shares" {
		t.Fatalf("rule = %v", r.body)
	}
}

func TestIncomeProportionalSplitOverHTTP(t *testing.T) {
	h := newSharingHome(t)
	e := h.e
	income := func(c *http.Client, minor string) {
		e.expect(e.do(c, "POST", v1+"/recurring-charges", map[string]any{"name": "Salary", "amount": eurJSON(minor),
			"schedule": map[string]any{"every": 1, "unit": "month", "start": "2026-01-25"}}), 201, "")
	}
	rule := v1 + "/households/" + h.hh + "/split-rule"
	e.expect(e.do(h.ann, "PUT", rule, map[string]any{"kind": "income_proportional"}), 200, "")
	h.shared(t, h.ann, h.annAcc, "-10000", "2026-11-18")
	// nobody has an income yet: the line cannot be split, and is said so
	_, body := h.nets(t, h.ann)
	un := body["unresolved"].([]any)
	if body["complete"] != false || len(un) != 1 || un[0].(map[string]any)["reason"] != "no_income" {
		t.Fatalf("balances = %v", body)
	}
	income(h.ann, "300000")
	income(h.bob, "100000")
	h.wantNets(t, "2500", "-2500") // bob earns a quarter: owes 25.00 of 100.00
	_, body = h.nets(t, h.ann)
	if body["complete"] != true {
		t.Fatalf("balances = %v", body)
	}
	// an income in a currency with no rate cannot be converted: an error state, not a wrong number
	e.expect(e.do(h.bob, "POST", v1+"/recurring-charges", map[string]any{"name": "Side gig", "amount": map[string]any{"minor": "5000", "currency": "JPY"},
		"schedule": map[string]any{"every": 1, "unit": "month", "start": "2026-01-25"}}), 201, "")
	_, body = h.nets(t, h.ann)
	un = body["unresolved"].([]any)
	if len(un) != 1 || un[0].(map[string]any)["reason"] != "no_rate" {
		t.Fatalf("balances = %v", body)
	}
}

func TestChargeSplitRuleAndConversionOverHTTP(t *testing.T) {
	h := newSharingHome(t)
	e := h.e
	// a Shared charge with its own rule: a Transaction that settles one of its Due items follows it
	r := e.do(h.ann, "POST", v1+"/recurring-charges", map[string]any{"name": "Netflix", "amount": eurJSON("-1000"), "accountId": h.annAcc,
		"householdId": h.hh, "shared": true, "schedule": map[string]any{"every": 1, "unit": "month", "start": "2026-11-18"}})
	e.expect(r, 201, "")
	charge := r.body["id"].(string)
	cr := v1 + "/recurring-charges/" + charge + "/split-rule"
	r = e.do(h.bob, "GET", cr, nil)
	e.expect(r, 200, "")
	if r.body["rule"] != nil {
		t.Fatalf("override = %v", r.body)
	}
	e.expect(e.do(h.bob, "PUT", cr, map[string]any{"kind": "exact_amounts", "shares": []any{}}), 400, "bad_request")
	e.expect(e.do(h.bob, "PUT", cr, map[string]any{"kind": "fixed_shares", "shares": []any{
		map[string]any{"memberId": h.annID, "basisPoints": 0}, map[string]any{"memberId": h.bobID, "basisPoints": 10000}}}), 200, "")
	tx := h.shared(t, h.ann, h.annAcc, "-1000", "2026-11-18")
	e.expect(e.do(h.ann, "PUT", v1+"/recurring-charges/"+charge+"/due-items/2026-11-18/match", map[string]any{"transactionId": tx}), 200, "")
	h.wantNets(t, "1000", "-1000") // bob owes all of it
	e.expect(e.do(h.ann, "DELETE", cr, nil), 204, "")
	h.wantNets(t, "500", "-500")

	// a USD line converts at the Household's forced rate, per line
	e.expect(e.do(h.ann, "PUT", v1+"/households/"+h.hh+"/fx-rates/USD", map[string]any{"rate": "0.5"}), 200, "")
	usd := h.account(t, h.ann, "", "Ann USD", "USD")
	r = e.do(h.ann, "POST", v1+"/transactions", map[string]any{"accountId": usd, "amount": map[string]any{"minor": "-2000", "currency": "USD"},
		"date": "2026-11-18", "shared": true, "householdId": h.hh})
	e.expect(r, 201, "")
	h.wantNets(t, "1000", "-1000") // 20.00 USD = 10.00 EUR: bob owes 5.00 more
	// no rate for CAD: listed apart, not counted
	cad := h.account(t, h.ann, "", "Ann CAD", "CAD")
	r = e.do(h.ann, "POST", v1+"/transactions", map[string]any{"accountId": cad, "amount": map[string]any{"minor": "-2000", "currency": "CAD"},
		"date": "2026-11-18", "shared": true, "householdId": h.hh})
	cadTx := r.body["id"].(string)
	_, body := h.nets(t, h.ann)
	un := body["unconverted"].([]any)
	if body["complete"] != false || len(un) != 1 || un[0].(map[string]any)["transactionId"] != cadTx || un[0].(map[string]any)["reason"] != "no_rate" {
		t.Fatalf("balances = %v", body)
	}
	h.wantNets(t, "1000", "-1000")
}

func TestSettlementLifecycleOverHTTP(t *testing.T) {
	h := newSharingHome(t)
	e := h.e
	h.shared(t, h.ann, h.annAcc, "-10000", "2026-11-18") // bob owes ann 50.00
	st := v1 + "/households/" + h.hh + "/settlements"
	pay := func(c *http.Client, from, to, minor string) map[string]any {
		body := map[string]any{"toMemberId": to, "amount": eurJSON(minor)}
		if from != "" {
			body["fromMemberId"] = from
		}
		r := e.do(c, "POST", st, body)
		e.expect(r, 201, "")
		return r.body
	}

	e.expect(e.do(h.bob, "POST", st, map[string]any{"toMemberId": h.bobID, "amount": eurJSON("1000")}), 400, "bad_request")
	e.expect(e.do(h.bob, "POST", st, map[string]any{"toMemberId": "nobody", "amount": eurJSON("1000")}), 400, "bad_request")
	e.expect(e.do(h.bob, "POST", st, map[string]any{"toMemberId": h.annID, "amount": eurJSON("0")}), 400, "bad_request")
	e.expect(e.do(h.bob, "POST", st, map[string]any{"toMemberId": h.annID, "amount": eurJSON("-5")}), 400, "bad_request")

	s := pay(h.bob, "", h.annID, "2000")
	id := s["id"].(string)
	if s["status"] != "paid" || s["fromMemberId"] != h.bobID || s["date"] != "2026-11-18" {
		t.Fatalf("settlement = %v", s)
	}
	h.wantNets(t, "3000", "-3000") // paid counts already
	e.expect(e.do(h.bob, "POST", v1+"/settlements/"+id+"/confirm", nil), 403, "forbidden")
	// cancelling clears its effect
	e.expect(e.do(h.ann, "POST", v1+"/settlements/"+id+"/cancel", nil), 200, "")
	h.wantNets(t, "5000", "-5000")
	e.expect(e.do(h.ann, "POST", v1+"/settlements/"+id+"/confirm", nil), 409, "conflict")
	e.expect(e.do(h.ann, "POST", v1+"/settlements/"+id+"/cancel", nil), 409, "conflict")

	s = pay(h.bob, "", h.annID, "5000")
	id = s["id"].(string)
	out := e.client()
	e.expect(e.do(out, "POST", v1+"/auth/register", reg("cat", "correct horse", e.invite(h.ann, nil))), 201, "")
	e.expect(e.do(out, "POST", v1+"/settlements/"+id+"/confirm", nil), 404, "not_found")
	r := e.do(h.ann, "POST", v1+"/settlements/"+id+"/confirm", nil)
	e.expect(r, 200, "")
	if r.body["status"] != "confirmed" {
		t.Fatalf("settlement = %v", r.body)
	}
	h.wantNets(t, "0", "0")
	e.expect(e.do(h.bob, "POST", v1+"/settlements/"+id+"/cancel", nil), 403, "forbidden") // only the creditor reopens it
	_, body := h.nets(t, h.bob)
	if len(body["suggestions"].([]any)) != 0 {
		t.Fatalf("suggestions = %v", body["suggestions"])
	}
	r = e.do(h.bob, "GET", st, nil)
	e.expect(r, 200, "")
	if len(r.list) != 2 || r.list[0].(map[string]any)["id"] != id {
		t.Fatalf("settlements = %v", r.list)
	}
}

func TestSettlementMatchesATransactionOverHTTP(t *testing.T) {
	h := newSharingHome(t)
	e := h.e
	h.shared(t, h.ann, h.annAcc, "-10000", "2026-11-18")
	st := v1 + "/households/" + h.hh + "/settlements"
	r := e.do(h.bob, "POST", st, map[string]any{"toMemberId": h.annID, "amount": eurJSON("5000")})
	e.expect(r, 201, "")
	id := r.body["id"].(string)
	in := func(c *http.Client, acc, minor, date string, extra map[string]any) string {
		body := map[string]any{"accountId": acc, "amount": eurJSON(minor), "date": date}
		for k, v := range extra {
			body[k] = v
		}
		r := e.do(c, "POST", v1+"/transactions", body)
		e.expect(r, 201, "")
		return r.body["id"].(string)
	}
	match := v1 + "/settlements/" + id + "/match"
	other := h.household(t, map[string]any{"name": "Other", "referenceCurrency": "EUR"})
	bad := map[string]string{
		"amount":        in(h.ann, h.annAcc, "4999", "2026-11-18", nil),
		"date":          in(h.ann, h.annAcc, "5000", "2026-11-24", nil),
		"outflow":       in(h.ann, h.annAcc, "-5000", "2026-11-18", nil),
		"another house": in(h.ann, h.annAcc, "5000", "2026-11-18", map[string]any{"householdId": other}),
		"a Shared line": h.shared(t, h.ann, h.annAcc, "5000", "2026-11-18"), // counted as a refund already
		"joint account": in(h.ann, h.joint, "5000", "2026-11-18", nil),
	}
	for name, tx := range bad {
		if r := e.do(h.ann, "PUT", match, map[string]any{"transactionId": tx}); r.status != 400 {
			t.Errorf("%s: status %d", name, r.status)
		}
	}
	onBob := in(h.bob, h.bobAcc, "5000", "2026-11-18", nil)
	e.expect(e.do(h.ann, "PUT", match, map[string]any{"transactionId": "nope"}), 404, "not_found")
	e.expect(e.do(h.ann, "PUT", match, map[string]any{"transactionId": onBob}), 404, "not_found")   // ann cannot see it
	e.expect(e.do(h.bob, "PUT", match, map[string]any{"transactionId": onBob}), 400, "bad_request") // not the creditor's line
	// the debtor cannot prove it with a line of the creditor's he sees, nor at creation
	e.expect(e.do(h.bob, "PUT", match, map[string]any{"transactionId": bad["a Shared line"]}), 400, "bad_request")
	e.expect(e.do(h.bob, "POST", st, map[string]any{"toMemberId": h.annID, "amount": eurJSON("5000"), "transactionId": bad["a Shared line"]}), 400, "bad_request")
	h.wantNets(t, "-2500", "2500") // the Shared inflow of 50.00 is a refund; the paid 50.00 counts; nothing is confirmed

	good := in(h.ann, h.annAcc, "5000", "2026-11-20", nil)
	r = e.do(h.ann, "PUT", match, map[string]any{"transactionId": good})
	e.expect(r, 200, "")
	if r.body["status"] != "confirmed" || r.body["transactionId"] != good {
		t.Fatalf("settlement = %v", r.body)
	}
	e.expect(e.do(h.ann, "PUT", match, map[string]any{"transactionId": good}), 409, "conflict") // no longer paid
	// a second Settlement cannot reuse the line
	r = e.do(h.bob, "POST", st, map[string]any{"toMemberId": h.annID, "amount": eurJSON("5000")})
	e.expect(e.do(h.ann, "PUT", v1+"/settlements/"+r.body["id"].(string)+"/match", map[string]any{"transactionId": good}), 409, "conflict")
}

func TestTripWithGuestsOverHTTP(t *testing.T) {
	h := newSharingHome(t)
	e := h.e
	trip := h.household(t, map[string]any{"name": "Lisbon", "referenceCurrency": "EUR", "kind": "trip"})
	h.hh = trip
	e.expect(e.do(h.ann, "POST", v1+"/households/"+trip+"/invitations", map[string]any{"login": "bob"}), 202, "")
	r := e.do(h.bob, "GET", v1+"/me/household-invitations", nil)
	e.expect(e.do(h.bob, "POST", v1+"/me/household-invitations/"+r.list[len(r.list)-1].(map[string]any)["id"].(string)+"/accept", nil), 200, "")
	r = e.do(h.bob, "GET", v1+"/households/"+trip, nil)
	if r.body["kind"] != "trip" {
		t.Fatalf("household = %v", r.body)
	}
	e.expect(e.do(h.ann, "PUT", v1+"/households/"+trip, map[string]any{"name": "Lisbon", "referenceCurrency": "EUR", "kind": "home"}), 400, "bad_request")
	e.expect(e.do(h.ann, "PUT", v1+"/households/"+trip, map[string]any{"name": "Lisbon 2", "referenceCurrency": "EUR"}), 200, "")
	gs := v1 + "/households/" + trip + "/guests"
	e.expect(e.do(h.bob, "POST", gs, map[string]any{"name": "Zoe"}), 403, "forbidden")
	r = e.do(h.ann, "POST", gs, map[string]any{"name": "Zoe"})
	e.expect(r, 201, "")
	zoe := r.body["id"].(string)
	e.expect(e.do(h.ann, "POST", gs, map[string]any{"name": ""}), 400, "bad_request")
	r = e.do(h.bob, "GET", gs, nil)
	e.expect(r, 200, "")
	if len(r.list) != 1 || r.list[0].(map[string]any)["name"] != "Zoe" {
		t.Fatalf("guests = %v", r.list)
	}
	// a home Household takes no Guest
	e.expect(e.do(h.ann, "POST", v1+"/households/"+newHome(t, h)+"/guests", map[string]any{"name": "Zoe"}), 400, "bad_request")

	cash := h.account(t, h.ann, trip, "Cash", "EUR")
	// Zoe paid 90.00 in cash: a Shared line on the trip's joint Account, paid by the Guest, split three ways
	r = e.do(h.ann, "POST", v1+"/transactions", map[string]any{"accountId": cash, "amount": eurJSON("-9000"), "date": "2026-11-18", "description": "dinner"})
	e.expect(r, 201, "")
	tx := r.body["id"].(string)
	got, _ := h.nets(t, h.ann)
	if len(got) != 3 || got[h.annID] != "0" {
		t.Fatalf("nets before = %v", got) // nobody paid yet: no balance
	}
	sharing := v1 + "/transactions/" + tx + "/sharing"
	e.expect(e.do(h.ann, "PUT", sharing, map[string]any{"paidByMemberId": "nobody"}), 400, "bad_request")
	e.expect(e.do(h.bob, "PUT", sharing, map[string]any{"paidByMemberId": zoe}), 403, "forbidden") // bob neither recorded it nor is an admin
	e.expect(e.do(h.ann, "PUT", sharing, map[string]any{"paidByMemberId": zoe}), 200, "")
	got, body := h.nets(t, h.ann)
	if got[zoe] != "6000" || got[h.annID] != "-3000" || got[h.bobID] != "-3000" {
		t.Fatalf("nets = %v", got)
	}
	var zoeBal map[string]any
	for _, m := range body["members"].([]any) {
		if m.(map[string]any)["memberId"] == zoe {
			zoeBal = m.(map[string]any)
		}
	}
	if zoeBal["guest"] != true || zoeBal["name"] != "Zoe" {
		t.Fatalf("zoe = %v", zoeBal)
	}

	// Zoe cannot be removed with a balance
	e.expect(e.do(h.ann, "DELETE", gs+"/"+zoe, nil), 409, "balance_not_settled")
	// an admin settles for her: ann pays Zoe 30.00, bob pays Zoe 30.00, the admin confirms for Zoe
	st := v1 + "/households/" + trip + "/settlements"
	members := v1 + "/households/" + trip + "/members/" + h.bobID
	e.expect(e.do(h.ann, "POST", st, map[string]any{"toMemberId": zoe, "amount": eurJSON("6001")}), 400, "bad_request") // more than she is owed
	e.expect(e.do(h.ann, "PUT", members, map[string]any{"role": "admin"}), 200, "")
	for _, c := range []struct{ from, other *http.Client }{{h.ann, h.bob}, {h.bob, h.ann}} {
		r = e.do(c.from, "POST", st, map[string]any{"toMemberId": zoe, "amount": eurJSON("3000")})
		e.expect(r, 201, "")
		id := r.body["id"].(string)
		e.expect(e.do(c.from, "POST", v1+"/settlements/"+id+"/confirm", nil), 403, "forbidden") // no proxy for the other side of one's own payment
		e.expect(e.do(c.other, "POST", v1+"/settlements/"+id+"/confirm", nil), 200, "")
	}
	e.expect(e.do(h.ann, "PUT", members, map[string]any{"role": "member"}), 200, "")
	e.expect(e.do(h.ann, "POST", st, map[string]any{"toMemberId": zoe, "amount": eurJSON("1")}), 400, "bad_request") // she is owed nothing now
	// the Guest as payer of a Settlement: only an admin records it
	e.expect(e.do(h.bob, "POST", st, map[string]any{"fromMemberId": zoe, "toMemberId": h.annID, "amount": eurJSON("1")}), 403, "forbidden")
	got, _ = h.nets(t, h.ann)
	if got[zoe] != "0" {
		t.Fatalf("nets = %v", got)
	}
	e.expect(e.do(h.bob, "DELETE", gs+"/"+zoe, nil), 403, "forbidden")
	e.expect(e.do(h.ann, "DELETE", gs+"/"+zoe, nil), 204, "")
	e.expect(e.do(h.ann, "DELETE", gs+"/"+zoe, nil), 404, "not_found")
	r = e.do(h.bob, "GET", gs, nil)
	if len(r.list) != 0 {
		t.Fatalf("guests = %v", r.list)
	}
	// a removed Guest is no payer any more
	e.expect(e.do(h.ann, "PUT", sharing, map[string]any{}), 200, "")
	e.expect(e.do(h.ann, "PUT", sharing, map[string]any{"paidByMemberId": zoe}), 400, "bad_request")
}

func newHome(t *testing.T, h *sharingHome) string {
	t.Helper()
	return h.household(t, map[string]any{"name": "Other home", "referenceCurrency": "EUR"})
}
