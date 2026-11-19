package api_test

import (
	"net/http"
	"testing"
	"time"
)

// join adds a registered User (login, new client) to the Household as a Member.
func (h *sharingHome) join(t *testing.T, login string) (*http.Client, string) {
	t.Helper()
	e := h.e
	c := e.client()
	e.expect(e.do(c, "POST", v1+"/auth/register", reg(login, "correct horse", e.invite(h.ann, nil))), 201, "")
	e.expect(e.do(h.ann, "POST", v1+"/households/"+h.hh+"/invitations", map[string]any{"login": login}), 202, "")
	r := e.do(c, "GET", v1+"/me/household-invitations", nil)
	e.expect(e.do(c, "POST", v1+"/me/household-invitations/"+r.list[0].(map[string]any)["id"].(string)+"/accept", nil), 200, "")
	return c, userID(e, c)
}

func (h *sharingHome) settle(t *testing.T, c *http.Client, body map[string]any, want int) map[string]any {
	t.Helper()
	r := h.e.do(c, "POST", v1+"/households/"+h.hh+"/settlements", body)
	h.e.expect(r, want, "")
	return r.body
}

func TestBalancesFollowMembershipOverTime(t *testing.T) {
	h := newSharingHome(t) // today is 2026-11-18; bob joined today, ann from the start
	e := h.e
	h.shared(t, h.ann, h.annAcc, "-10000", "2026-11-10") // before bob joined: ann alone
	h.wantNets(t, "0", "0")
	h.shared(t, h.ann, h.annAcc, "-10000", "2026-11-18") // ann and bob
	h.wantNets(t, "5000", "-5000")

	e.clock.advance(24 * time.Hour) // 11-19: cat joins, so older lines never concern them
	_, cat := h.join(t, "cat")
	h.shared(t, h.ann, h.annAcc, "-9000", "2026-11-19")
	got, _ := h.nets(t, h.ann)
	if got[h.annID] != "11000" || got[h.bobID] != "-8000" || got[cat] != "-3000" {
		t.Fatalf("nets = %v", got)
	}

	// bob owes 80.00: he cannot leave until it is settled; ann forgives it, then he leaves
	e.expect(e.do(h.bob, "DELETE", v1+"/households/"+h.hh+"/members/"+h.bobID, nil), 409, "balance_not_settled")
	r := h.settle(t, h.ann, map[string]any{"fromMemberId": h.bobID, "toMemberId": h.annID, "amount": eurJSON("8000")}, 201)
	if r["status"] != "confirmed" {
		t.Fatalf("forgiving = %v", r)
	}
	e.clock.advance(24 * time.Hour) // 11-20
	e.expect(e.do(h.bob, "DELETE", v1+"/households/"+h.hh+"/members/"+h.bobID, nil), 204, "")
	h.shared(t, h.ann, h.annAcc, "-6000", "2026-11-20") // ann and cat only
	got, _ = h.nets(t, h.ann)
	if got[h.annID] != "6000" || got[cat] != "-6000" || len(got) != 2 {
		t.Fatalf("nets after bob left = %v", got) // bob's old lines are unchanged: he is settled and gone
	}
	// a line recorded after bob left never charges him, even dated within his stay
	h.shared(t, h.ann, h.annAcc, "-2000", "2026-11-19")
	got, _ = h.nets(t, h.ann)
	if got[h.annID] != "7000" || got[cat] != "-7000" || len(got) != 2 {
		t.Fatalf("nets = %v", got)
	}
	// nor can a default rule taking effect before a departure rewrite anyone's balance
	rule := v1 + "/households/" + h.hh + "/split-rule"
	body := map[string]any{"kind": "equal"}
	e.expect(e.do(h.ann, "PUT", rule+"?effectiveFrom=2026-11-10", body), 409, "rule_before_departure")
	e.expect(e.do(h.ann, "PUT", rule+"?effectiveFrom=2026-11-20", body), 200, "")
	// a rule naming someone who was not a Member on a line's date leaves the line unresolved
	e.expect(e.do(h.ann, "PUT", rule+"?effectiveFrom=2026-11-20", map[string]any{"kind": "fixed_shares", "shares": []any{
		map[string]any{"memberId": h.annID, "basisPoints": 5000}, map[string]any{"memberId": cat, "basisPoints": 5000}}}), 200, "")
	h.shared(t, h.ann, h.annAcc, "-1000", "2026-11-20")
	_, bal := h.nets(t, h.ann)
	if bal["complete"] != true {
		t.Fatalf("balances = %v", bal)
	}
	h.shared(t, h.ann, h.annAcc, "-1000", "2026-11-21")
	got, _ = h.nets(t, h.ann)
	if got[h.annID] != "8000" || got[cat] != "-8000" {
		t.Fatalf("nets = %v", got)
	}
}

func TestADefaultNamingSomeoneNotYetAMemberLeavesTheLineUnresolved(t *testing.T) {
	h := newSharingHome(t) // 2026-11-18
	e := h.e
	e.clock.advance(24 * time.Hour)
	_, cat := h.join(t, "cat") // 11-19
	e.expect(e.do(h.ann, "PUT", v1+"/households/"+h.hh+"/split-rule?effectiveFrom=2020-01-01", map[string]any{"kind": "fixed_shares", "shares": []any{
		map[string]any{"memberId": h.annID, "basisPoints": 5000}, map[string]any{"memberId": cat, "basisPoints": 5000}}}), 200, "")
	h.shared(t, h.ann, h.annAcc, "-1000", "2026-11-18")
	_, bal := h.nets(t, h.ann)
	un := bal["unresolved"].([]any)
	if bal["complete"] != false || len(un) != 1 || un[0].(map[string]any)["reason"] != "invalid_rule" {
		t.Fatalf("balances = %v", bal)
	}
	h.shared(t, h.ann, h.annAcc, "-1000", "2026-11-19")
	if got, _ := h.nets(t, h.ann); got[cat] != "-500" {
		t.Fatalf("nets = %v", got)
	}
}

func TestAnIncompleteLineOnlyBlocksThoseItInvolves(t *testing.T) {
	h := newSharingHome(t)
	e := h.e
	cad := h.account(t, h.ann, "", "Ann CAD", "CAD")
	e.expect(e.do(h.ann, "POST", v1+"/transactions", map[string]any{"accountId": cad, "amount": map[string]any{"minor": "-2000", "currency": "CAD"},
		"date": "2026-11-18", "shared": true, "householdId": h.hh}), 201, "")
	e.clock.advance(24 * time.Hour)
	_, cat := h.join(t, "cat") // joins the day after the line
	e.expect(e.do(h.bob, "DELETE", v1+"/households/"+h.hh+"/members/"+h.bobID, nil), 409, "balance_not_settled")
	e.expect(e.do(h.ann, "DELETE", v1+"/households/"+h.hh+"/members/"+cat, nil), 204, "")
}

func TestLeavingIsBlockedWhileNamedOrIncomplete(t *testing.T) {
	h := newSharingHome(t)
	e := h.e
	leave := func(c *http.Client, id string, want int, code string) {
		t.Helper()
		e.expect(e.do(c, "DELETE", v1+"/households/"+h.hh+"/members/"+id, nil), want, code)
	}
	rule := v1 + "/households/" + h.hh + "/split-rule"
	e.expect(e.do(h.ann, "PUT", rule, map[string]any{"kind": "fixed_shares", "shares": []any{
		map[string]any{"memberId": h.annID, "basisPoints": 5000}, map[string]any{"memberId": h.bobID, "basisPoints": 5000}}}), 200, "")
	leave(h.bob, h.bobID, 409, "named_in_rule")
	e.expect(e.do(h.ann, "PUT", rule, map[string]any{"kind": "equal"}), 200, "")

	r := e.do(h.ann, "POST", v1+"/recurring-charges", map[string]any{"name": "Netflix", "amount": eurJSON("-1000"), "accountId": h.annAcc,
		"householdId": h.hh, "shared": true, "schedule": map[string]any{"every": 1, "unit": "month", "start": "2026-11-18"}})
	e.expect(r, 201, "")
	charge := v1 + "/recurring-charges/" + r.body["id"].(string) + "/split-rule"
	e.expect(e.do(h.ann, "PUT", charge, map[string]any{"kind": "equal", "memberIds": []string{h.bobID}}), 200, "")
	leave(h.bob, h.bobID, 409, "named_in_rule")
	e.expect(e.do(h.ann, "DELETE", charge, nil), 204, "")

	// a line left out of the balances blocks everyone
	cad := h.account(t, h.ann, "", "Ann CAD", "CAD")
	e.expect(e.do(h.ann, "POST", v1+"/transactions", map[string]any{"accountId": cad, "amount": map[string]any{"minor": "-2000", "currency": "CAD"},
		"date": "2026-11-18", "shared": true, "householdId": h.hh}), 201, "")
	leave(h.bob, h.bobID, 409, "balance_not_settled")
}

func TestSharingOfTripLinesIsRestricted(t *testing.T) {
	h := newSharingHome(t)
	e := h.e
	trip := h.household(t, map[string]any{"name": "Trip", "referenceCurrency": "EUR", "kind": "trip"})
	h.hh = trip
	bob := h.bobID
	e.expect(e.do(h.ann, "POST", v1+"/households/"+trip+"/invitations", map[string]any{"login": "bob"}), 202, "")
	r := e.do(h.bob, "GET", v1+"/me/household-invitations", nil)
	e.expect(e.do(h.bob, "POST", v1+"/me/household-invitations/"+r.list[len(r.list)-1].(map[string]any)["id"].(string)+"/accept", nil), 200, "")
	cash := h.account(t, h.ann, trip, "Cash", "EUR")

	// on a Member's personal Account the payer is the Account's User: no override of it
	own := h.shared(t, h.ann, h.annAcc, "-3000", "2026-11-18")
	e.expect(e.do(h.bob, "PUT", v1+"/transactions/"+own+"/sharing", map[string]any{"paidByMemberId": bob}), 400, "bad_request")
	e.expect(e.do(h.ann, "PUT", v1+"/transactions/"+own+"/sharing", map[string]any{"paidByMemberId": h.annID}), 400, "bad_request")

	// a joint line: its recorder or an admin sets the payer, no other Member
	annLine := e.do(h.ann, "POST", v1+"/transactions", map[string]any{"accountId": cash, "amount": eurJSON("-4000"), "date": "2026-11-18"}).body["id"].(string)
	bobLine := e.do(h.bob, "POST", v1+"/transactions", map[string]any{"accountId": cash, "amount": eurJSON("-2000"), "date": "2026-11-18"}).body["id"].(string)
	e.expect(e.do(h.bob, "PUT", v1+"/transactions/"+annLine+"/sharing", map[string]any{"paidByMemberId": bob}), 403, "forbidden")
	e.expect(e.do(h.bob, "PUT", v1+"/transactions/"+bobLine+"/sharing", map[string]any{"paidByMemberId": bob}), 200, "")
	e.expect(e.do(h.ann, "PUT", v1+"/transactions/"+bobLine+"/sharing", map[string]any{"paidByMemberId": h.annID}), 200, "") // an admin
	e.expect(e.do(h.bob, "DELETE", v1+"/transactions/"+bobLine+"/sharing", nil), 204, "")                                    // its recorder
	e.expect(e.do(h.bob, "PUT", v1+"/transactions/"+bobLine+"/sharing", map[string]any{"splitRule": map[string]any{"kind": "equal"}}), 200, "")

	// a Personal charge is shared by the other Members: no payer, no override
	pc := e.do(h.bob, "POST", v1+"/transactions", map[string]any{"accountId": cash, "amount": eurJSON("-3000"), "date": "2026-11-18",
		"personalChargeUserId": bob}).body["id"].(string)
	e.expect(e.do(h.bob, "PUT", v1+"/transactions/"+pc+"/sharing", map[string]any{"paidByMemberId": bob}), 400, "bad_request")
	e.expect(e.do(h.bob, "PUT", v1+"/transactions/"+pc+"/sharing", map[string]any{"splitRule": map[string]any{"kind": "equal"}}), 400, "bad_request")

	// every change is in the History of the Household's sharing
	r = e.do(h.bob, "GET", v1+"/households/"+trip+"/sharing-history", nil)
	e.expect(r, 200, "")
	if len(r.list) != 4 || r.list[0].(map[string]any)["entityType"] != "household_sharing" {
		t.Fatalf("history = %v", r.list)
	}
	e.expect(e.do(h.ann, "GET", v1+"/households/"+h.household(t, map[string]any{"name": "x", "referenceCurrency": "EUR"})+"/sharing-history", nil), 200, "")
}

func TestStaleSharingGoesWhenALineMoves(t *testing.T) {
	h := newSharingHome(t)
	e := h.e
	other := h.household(t, map[string]any{"name": "Other", "referenceCurrency": "EUR"})
	tx := h.shared(t, h.ann, h.annAcc, "-4000", "2026-11-18")
	sharing := v1 + "/transactions/" + tx + "/sharing"
	e.expect(e.do(h.ann, "PUT", sharing, map[string]any{"splitRule": map[string]any{"kind": "equal", "memberIds": []string{h.annID}}}), 200, "")
	h.wantNets(t, "0", "0")
	move := map[string]any{"accountId": h.annAcc, "amount": eurJSON("-4000"), "date": "2026-11-18", "shared": true, "householdId": other}
	e.expect(e.do(h.ann, "PUT", v1+"/transactions/"+tx, move), 200, "")
	move["householdId"] = h.hh
	e.expect(e.do(h.ann, "PUT", v1+"/transactions/"+tx, move), 200, "")
	r := e.do(h.ann, "GET", sharing, nil)
	if r.body["splitRule"] != nil {
		t.Fatalf("the override came back with the line: %v", r.body)
	}
	h.wantNets(t, "2000", "-2000")
	// a line that stops being Shared forgets it too
	e.expect(e.do(h.ann, "PUT", sharing, map[string]any{"splitRule": map[string]any{"kind": "equal", "memberIds": []string{h.annID}}}), 200, "")
	move["shared"] = false
	e.expect(e.do(h.ann, "PUT", v1+"/transactions/"+tx, move), 200, "")
	move["shared"] = true
	e.expect(e.do(h.ann, "PUT", v1+"/transactions/"+tx, move), 200, "")
	h.wantNets(t, "2000", "-2000")
}

func TestPersonalChargeRefundThreeWayFXAndGuestRemoval(t *testing.T) {
	h := newSharingHome(t)
	e := h.e
	// a refund of a Personal charge reverses it
	pc := func(minor string) {
		e.expect(e.do(h.bob, "POST", v1+"/transactions", map[string]any{"accountId": h.joint, "amount": eurJSON(minor), "date": "2026-11-18",
			"personalChargeUserId": h.bobID}), 201, "")
	}
	pc("-3000")
	h.wantNets(t, "3000", "-3000")
	pc("1000")
	h.wantNets(t, "2000", "-2000")

	trip := h.household(t, map[string]any{"name": "Trip", "referenceCurrency": "EUR", "kind": "trip"})
	h.hh = trip
	e.expect(e.do(h.ann, "POST", v1+"/households/"+trip+"/invitations", map[string]any{"login": "bob"}), 202, "")
	r := e.do(h.bob, "GET", v1+"/me/household-invitations", nil)
	e.expect(e.do(h.bob, "POST", v1+"/me/household-invitations/"+r.list[len(r.list)-1].(map[string]any)["id"].(string)+"/accept", nil), 200, "")
	zoe := e.do(h.ann, "POST", v1+"/households/"+trip+"/guests", map[string]any{"name": "Zoe"}).body["id"].(string)
	e.expect(e.do(h.ann, "PUT", v1+"/households/"+trip+"/fx-rates/USD", map[string]any{"rate": "0.9"}), 200, "")
	usd := h.account(t, h.ann, "", "Ann USD", "USD")
	e.expect(e.do(h.ann, "POST", v1+"/transactions", map[string]any{"accountId": usd, "amount": map[string]any{"minor": "-1001", "currency": "USD"},
		"date": "2026-11-18", "shared": true, "householdId": trip}), 201, "")
	got, _ := h.nets(t, h.ann)
	// 10.01 USD = 9.009 EUR -> 901 cents, shared three ways: 301 / 300 / 300, always summing to zero
	var sum int64
	for _, v := range got {
		n := int64(0)
		for _, c := range v {
			if c == '-' {
				continue
			}
			n = n*10 + int64(c-'0')
		}
		if v[0] == '-' {
			n = -n
		}
		sum += n
	}
	if sum != 0 || len(got) != 3 || (got[h.annID] != "600" && got[h.annID] != "601") {
		t.Fatalf("nets = %v", got)
	}
	_ = zoe

	// a line left out of the balances keeps a Guest from being removed, even with a zero balance of their own
	cad := h.account(t, h.ann, "", "Ann CAD", "CAD")
	e.expect(e.do(h.ann, "POST", v1+"/transactions", map[string]any{"accountId": cad, "amount": map[string]any{"minor": "-500", "currency": "CAD"},
		"date": "2026-11-18", "shared": true, "householdId": trip}), 201, "")
	e.expect(e.do(h.ann, "DELETE", v1+"/households/"+trip+"/guests/"+zoe, nil), 409, "balance_not_settled")
}

func TestSettlingWithAFormerMember(t *testing.T) {
	h := newSharingHome(t)
	e := h.e
	line := h.shared(t, h.bob, h.bobAcc, "-10000", "2026-11-18") // bob paid: ann owes 50.00
	h.wantNets(t, "-5000", "5000")
	h.settle(t, h.bob, map[string]any{"fromMemberId": h.annID, "toMemberId": h.bobID, "amount": eurJSON("5000")}, 201) // bob forgives
	h.wantNets(t, "0", "0")
	e.clock.advance(24 * time.Hour)
	e.expect(e.do(h.bob, "DELETE", v1+"/households/"+h.hh+"/members/"+h.bobID, nil), 204, "")
	// no one can create a debt towards someone who left
	h.settle(t, h.ann, map[string]any{"toMemberId": h.bobID, "amount": eurJSON("100")}, 400)
	// the line is edited after he left: he no longer shares it, so he is owed all of it, less what he forgave
	e.expect(e.do(h.ann, "PUT", v1+"/transactions/"+line, map[string]any{"accountId": h.bobAcc, "amount": eurJSON("-12000"),
		"date": "2026-11-18", "shared": true, "householdId": h.hh}), 200, "")
	r := e.do(h.ann, "GET", v1+"/households/"+h.hh+"/balances", nil)
	var bob map[string]any
	for _, m := range r.body["members"].([]any) {
		if m.(map[string]any)["memberId"] == h.bobID {
			bob = m.(map[string]any)
		}
	}
	if bob == nil || bob["former"] != true || bob["net"].(map[string]any)["minor"] != "7000" || bob["name"] != "bob" {
		t.Fatalf("bob = %v", bob)
	}
	h.settle(t, h.ann, map[string]any{"toMemberId": h.bobID, "amount": eurJSON("7001")}, 400) // more than he is owed
	s := h.settle(t, h.ann, map[string]any{"toMemberId": h.bobID, "amount": eurJSON("7000")}, 201)
	id := s["id"].(string)
	// ann is the payer: she cannot confirm for bob, an admin who is not a party can
	e.expect(e.do(h.ann, "POST", v1+"/settlements/"+id+"/confirm", nil), 403, "forbidden")
	e.clock.advance(time.Hour)
	cat, catID := h.join(t, "cat")
	e.expect(e.do(cat, "POST", v1+"/settlements/"+id+"/confirm", nil), 403, "forbidden") // a plain Member cannot
	_ = catID
	e.expect(e.do(h.ann, "PUT", v1+"/households/"+h.hh+"/members/"+catID, map[string]any{"role": "admin"}), 200, "")
	e.expect(e.do(cat, "POST", v1+"/settlements/"+id+"/confirm", nil), 200, "")
	if got, _ := h.nets(t, h.ann); len(got) != 2 || got[h.annID] != "0" {
		t.Fatalf("nets = %v", got)
	}
}

func TestDefaultRuleVersionsAndSettlementDetails(t *testing.T) {
	h := newSharingHome(t)
	e := h.e
	rule := v1 + "/households/" + h.hh + "/split-rule"
	h.shared(t, h.ann, h.annAcc, "-10000", "2026-11-18")
	h.wantNets(t, "5000", "-5000")
	e.expect(e.do(h.ann, "PUT", rule+"?effectiveFrom=2026-11-19", map[string]any{"kind": "fixed_shares", "shares": []any{
		map[string]any{"memberId": h.annID, "basisPoints": 2500}, map[string]any{"memberId": h.bobID, "basisPoints": 7500}}}), 200, "")
	h.wantNets(t, "5000", "-5000") // a new default never rewrites the past
	if r := e.do(h.bob, "GET", rule+"?date=2026-11-18", nil); r.body["kind"] != "equal" {
		t.Fatalf("rule = %v", r.body)
	}
	if r := e.do(h.bob, "GET", rule+"?date=2026-11-19", nil); r.body["kind"] != "fixed_shares" {
		t.Fatalf("rule = %v", r.body)
	}
	e.expect(e.do(h.bob, "GET", rule+"?date=nope", nil), 400, "bad_request")
	h.shared(t, h.ann, h.annAcc, "-10000", "2026-11-19")
	h.wantNets(t, "12500", "-12500")

	// forgiving, reopening, overpaying, dating
	s := h.settle(t, h.bob, map[string]any{"toMemberId": h.annID, "amount": eurJSON("13000")}, 201)
	r := e.do(h.ann, "GET", v1+"/households/"+h.hh+"/balances", nil)
	for _, m := range r.body["members"].([]any) {
		m := m.(map[string]any)
		if (m["memberId"] == h.bobID) != (m["overpaid"] == true) {
			t.Fatalf("overpaid = %v", m)
		}
	}
	id := s["id"].(string)
	e.expect(e.do(h.ann, "POST", v1+"/settlements/"+id+"/confirm", nil), 200, "")
	e.expect(e.do(h.bob, "POST", v1+"/settlements/"+id+"/cancel", nil), 403, "forbidden")
	r = e.do(h.ann, "POST", v1+"/settlements/"+id+"/cancel", nil)
	e.expect(r, 200, "")
	if r.body["status"] != "cancelled" {
		t.Fatalf("settlement = %v", r.body)
	}
	h.wantNets(t, "12500", "-12500")
	h.settle(t, h.bob, map[string]any{"toMemberId": h.annID, "amount": eurJSON("100"), "date": "2026-11-19"}, 400) // in the future
	d := h.settle(t, h.bob, map[string]any{"toMemberId": h.annID, "amount": eurJSON("100"), "date": "2026-11-10"}, 201)
	if d["date"] != "2026-11-10" {
		t.Fatalf("settlement = %v", d)
	}
	// the window of a match is around the Settlement's date
	near := e.do(h.ann, "POST", v1+"/transactions", map[string]any{"accountId": h.annAcc, "amount": eurJSON("100"), "date": "2026-11-18"}).body["id"].(string)
	e.expect(e.do(h.ann, "PUT", v1+"/settlements/"+d["id"].(string)+"/match", map[string]any{"transactionId": near}), 400, "bad_request")
}
