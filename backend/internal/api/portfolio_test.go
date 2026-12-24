package api_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/Rombond/budgestify/backend/internal/store"
)

var ctx = context.Background()

func (h *sharingHome) invAccount(t *testing.T, c *http.Client, hh, name, subtype, cur string) string {
	t.Helper()
	body := map[string]any{"name": name, "type": "investment", "investmentSubtype": subtype, "currency": cur,
		"openingBalance": map[string]any{"minor": "0", "currency": cur}}
	if hh != "" {
		body["householdId"] = hh
	}
	r := h.e.do(c, "POST", v1+"/accounts", body)
	h.e.expect(r, 201, "")
	return r.body["id"].(string)
}

func (h *sharingHome) security(t *testing.T, symbol, cur string) string {
	t.Helper()
	r := h.e.do(h.ann, "POST", v1+"/securities", map[string]any{"symbol": symbol, "name": symbol + " Corp", "currency": cur, "kind": "stock"})
	h.e.expect(r, 201, "")
	return r.body["id"].(string)
}

func moneyIn(t *testing.T, v any, cur string) string {
	t.Helper()
	m, ok := v.(map[string]any)
	if !ok || m["currency"] != cur {
		t.Fatalf("money = %v, want currency %s", v, cur)
	}
	return m["minor"].(string)
}

func TestPortfolioFlowAndVisibility(t *testing.T) {
	h := newSharingHome(t)
	e := h.e
	if err := e.st.PutFXRates(ctx, []store.FXRateRow{{Date: "2026-11-18", From: "USD", To: "EUR", Rate: "0.90", Source: "ecb"}}); err != nil {
		t.Fatal(err)
	}
	annInv := h.invAccount(t, h.ann, "", "Ann TFSA", "tfsa", "EUR")
	jointInv := h.invAccount(t, h.ann, h.hh, "Joint broker", "non_registered", "EUR")
	aapl := h.security(t, "aapl", "USD")
	e.expect(e.do(h.ann, "POST", v1+"/securities", map[string]any{"symbol": "AAPL", "name": "x", "currency": "USD", "kind": "stock"}), 409, "conflict")
	r := e.do(h.bob, "GET", v1+"/securities?q=aa", nil)
	e.expect(r, 200, "")
	if len(r.list) != 0 {
		t.Fatalf("bob sees ann's security: %v", r.list)
	}
	r = e.do(h.ann, "GET", v1+"/securities?q=aa", nil)
	if len(r.list) != 1 || r.list[0].(map[string]any)["symbol"] != "AAPL" {
		t.Fatalf("search = %v", r.list)
	}

	// record: the amount of a buy is computed, a client-sent one is refused
	op := func(c *http.Client, acc string, body map[string]any) resp {
		return e.do(c, "POST", v1+"/accounts/"+acc+"/operations", body)
	}
	e.expect(op(h.ann, annInv, map[string]any{"kind": "buy", "date": "2026-11-01", "securityId": aapl, "quantity": "10", "price": "100",
		"amount": map[string]any{"minor": "1", "currency": "USD"}}), 400, "bad_request")
	buy := op(h.ann, annInv, map[string]any{"kind": "buy", "date": "2026-11-01", "securityId": aapl, "quantity": "10", "price": "100.50",
		"fees": map[string]any{"minor": "500", "currency": "USD"}})
	e.expect(buy, 201, "")
	if sec, _ := buy.body["security"].(map[string]any); sec["id"] != aapl || sec["symbol"] != "AAPL" {
		t.Errorf("created operation security = %v", buy.body["security"])
	}
	if moneyIn(t, buy.body["amount"], "USD") != "100500" {
		t.Errorf("computed amount = %v", buy.body["amount"])
	}
	e.expect(op(h.ann, annInv, map[string]any{"kind": "sell", "date": "2026-11-02", "securityId": aapl, "quantity": "11", "price": "1"}), 409, "conflict")
	e.expect(op(h.ann, annInv, map[string]any{"kind": "buy", "date": "2026-11-02", "securityId": aapl, "quantity": "1", "price": "1",
		"fees": map[string]any{"minor": "1", "currency": "EUR"}}), 400, "currency_mismatch")
	e.expect(op(h.ann, annInv, map[string]any{"kind": "contribution", "date": "2026-11-03", "amount": eurJSON("200000")}), 201, "")
	e.expect(op(h.ann, annInv, map[string]any{"kind": "contribution", "date": "2026-11-03", "amount": eurJSON("200000"), "extra": 1}), 400, "bad_request")

	e.prices.Set("AAPL", "2026-11-18", "120.00")
	if err := e.portfolio.RefreshPrices(ctx); err != nil {
		t.Fatal(err)
	}
	e.expect(e.do(h.bob, "GET", v1+"/securities/"+aapl+"/prices", nil), 404, "not_found") // bob holds none yet
	pr := e.do(h.ann, "GET", v1+"/securities/"+aapl+"/prices", nil)
	e.expect(pr, 200, "")
	if len(pr.list) != 1 || pr.list[0].(map[string]any)["price"] != "120.00" {
		t.Fatalf("prices = %v", pr.list)
	}
	e.expect(e.do(h.ann, "GET", v1+"/securities/nope/prices", nil), 404, "not_found")

	v := e.do(h.ann, "GET", v1+"/accounts/"+annInv+"/portfolio", nil)
	e.expect(v, 200, "")
	pos := v.body["positions"].([]any)[0].(map[string]any)
	if v.body["currency"] != "EUR" || pos["quantity"] != "10" || moneyIn(t, pos["value"], "USD") != "120000" ||
		moneyIn(t, pos["referenceValue"], "EUR") != "108000" || pos["simpleReturn"] != "0.1881" {
		t.Errorf("valuation = %v", v.body)
	}
	p := e.do(h.ann, "GET", v1+"/portfolio", nil)
	e.expect(p, 200, "")
	if moneyIn(t, p.body["value"], "EUR") != "108000" || len(p.body["accounts"].([]any)) != 1 {
		t.Errorf("personal portfolio = %v", p.body)
	}

	// visibility: bob never sees ann's personal Account; the joint one is shared, the personal one is not in it
	e.expect(e.do(h.bob, "GET", v1+"/accounts/"+annInv+"/portfolio", nil), 404, "not_found")
	e.expect(e.do(h.bob, "GET", v1+"/accounts/"+annInv+"/operations", nil), 404, "not_found")
	e.expect(op(h.bob, annInv, map[string]any{"kind": "contribution", "date": "2026-11-03", "amount": eurJSON("1")}), 404, "not_found")
	e.expect(e.do(h.bob, "DELETE", v1+"/accounts/"+annInv+"/operations/"+buy.body["id"].(string), nil), 404, "not_found")
	e.expect(op(h.bob, jointInv, map[string]any{"kind": "buy", "date": "2026-11-02", "securityId": aapl, "quantity": "1", "price": "10"}), 400, "bad_request") // ann's own
	bobs := e.do(h.bob, "POST", v1+"/securities", map[string]any{"symbol": "AAPL", "name": "Apple", "currency": "USD", "kind": "stock"})
	e.expect(bobs, 201, "")
	joint := op(h.bob, jointInv, map[string]any{"kind": "buy", "date": "2026-11-02", "securityId": bobs.body["id"], "quantity": "1", "price": "10"})
	e.expect(joint, 201, "")
	shared := joint.body["securityId"].(string) // the Household's: ann's own pick below ends up on the same one
	e.expect(e.do(h.bob, "GET", v1+"/securities/"+shared+"/prices", nil), 200, "")
	e.expect(e.do(h.bob, "GET", v1+"/securities/"+aapl+"/prices", nil), 404, "not_found")
	hp := e.do(h.bob, "GET", v1+"/portfolio?householdId="+h.hh, nil)
	e.expect(hp, 200, "")
	if len(hp.body["accounts"].([]any)) != 1 || hp.body["accounts"].([]any)[0].(map[string]any)["accountId"] != jointInv {
		t.Errorf("household portfolio = %v", hp.body)
	}
	e.expect(e.do(h.bob, "GET", v1+"/portfolio?householdId="+h.hh+"&currency=CAD", nil), 400, "bad_request")
	cid := e.client()
	e.expect(e.do(cid, "POST", v1+"/auth/register", reg("cid", "correct horse", e.invite(h.ann, nil))), 201, "")
	e.expect(e.do(cid, "GET", v1+"/portfolio?householdId="+h.hh, nil), 404, "not_found")
	e.expect(e.do(cid, "GET", v1+"/net-worth?householdId="+h.hh, nil), 404, "not_found")
	e.expect(e.do(cid, "GET", v1+"/net-worth/history?householdId="+h.hh, nil), 404, "not_found")
	e.expect(e.do(cid, "GET", v1+"/accounts/"+jointInv+"/portfolio", nil), 404, "not_found")
	e.expect(e.do(cid, "GET", v1+"/accounts/"+jointInv+"/operations", nil), 404, "not_found")
	e.expect(e.do(e.client(), "GET", v1+"/portfolio", nil), 401, "unauthorized")

	// list, update, delete
	ops := e.do(h.bob, "GET", v1+"/accounts/"+jointInv+"/operations", nil)
	e.expect(ops, 200, "")
	if len(ops.list) != 1 {
		t.Fatalf("ops = %v", ops.list)
	}
	if sec, _ := ops.list[0].(map[string]any)["security"].(map[string]any); sec["symbol"] != "AAPL" || sec["currency"] != "USD" {
		t.Errorf("operation security = %v", sec)
	}
	id := ops.list[0].(map[string]any)["id"].(string)
	up := e.do(h.ann, "PUT", v1+"/accounts/"+jointInv+"/operations/"+id, map[string]any{"kind": "buy", "date": "2026-11-02",
		"securityId": aapl, "quantity": "2", "price": "10"})
	e.expect(up, 200, "")
	if moneyIn(t, up.body["amount"], "USD") != "2000" || up.body["securityId"] != shared {
		t.Errorf("updated = %v", up.body)
	}
	e.expect(e.do(h.ann, "PUT", v1+"/accounts/"+annInv+"/operations/"+id, map[string]any{"kind": "buy", "date": "2026-11-02",
		"securityId": aapl, "quantity": "2", "price": "10"}), 404, "not_found") // wrong account for that id
	e.expect(e.do(h.ann, "DELETE", v1+"/accounts/"+jointInv+"/operations/"+id, nil), 204, "")
	e.expect(e.do(h.ann, "DELETE", v1+"/accounts/"+jointInv+"/operations/"+id, nil), 404, "not_found")
	e.expect(e.do(h.ann, "GET", v1+"/accounts/"+h.annAcc+"/operations", nil), 400, "bad_request") // not an investment account
}

func TestContributionRoomAndNetWorthEndpoints(t *testing.T) {
	h := newSharingHome(t)
	e := h.e
	tfsa := h.invAccount(t, h.ann, "", "Ann TFSA", "tfsa", "EUR")
	e.expect(e.do(h.ann, "POST", v1+"/accounts/"+tfsa+"/operations", map[string]any{"kind": "contribution", "date": "2026-03-01", "amount": eurJSON("250000")}), 201, "")
	e.expect(e.do(h.ann, "GET", v1+"/contribution-room", nil), 400, "bad_request") // year is required
	r := e.do(h.ann, "GET", v1+"/contribution-room?year=2026", nil)
	e.expect(r, 200, "")
	if len(r.list) != 3 || r.list[0].(map[string]any)["status"] != "unset" || r.list[0].(map[string]any)["subtype"] != "tfsa" {
		t.Fatalf("room = %v", r.list)
	}
	put := e.do(h.ann, "PUT", v1+"/contribution-room/tfsa/2026", map[string]any{"limit": eurJSON("700000")})
	e.expect(put, 200, "")
	if put.body["status"] != "ok" || moneyIn(t, put.body["used"], "EUR") != "250000" || moneyIn(t, put.body["remaining"], "EUR") != "450000" {
		t.Errorf("room = %v", put.body)
	}
	e.expect(e.do(h.ann, "PUT", v1+"/contribution-room/non_registered/2026", map[string]any{"limit": eurJSON("1")}), 400, "bad_request")
	e.expect(e.do(h.ann, "PUT", v1+"/contribution-room/tfsa/2026", map[string]any{"limit": eurJSON("-1")}), 400, "bad_request")
	if r := e.do(h.bob, "GET", v1+"/contribution-room?year=2026", nil); r.list[0].(map[string]any)["status"] != "unset" {
		t.Errorf("bob sees ann's room: %v", r.list)
	}

	// net worth: joint tree = joint accounts only (Home is EUR); personal tree = ann's own
	card := e.do(h.ann, "POST", v1+"/accounts", map[string]any{"name": "Card", "type": "credit_card", "currency": "EUR",
		"openingBalance": eurJSON("-30000")})
	e.expect(card, 201, "")
	nw := e.do(h.ann, "GET", v1+"/net-worth", nil)
	e.expect(nw, 200, "")
	if nw.body["currency"] != "EUR" || moneyIn(t, nw.body["liabilities"], "EUR") != "30000" || moneyIn(t, nw.body["total"], "EUR") != "-30000" {
		t.Errorf("personal net worth = %v", nw.body)
	}
	jn := e.do(h.bob, "GET", v1+"/net-worth?householdId="+h.hh, nil)
	e.expect(jn, 200, "")
	if moneyIn(t, jn.body["total"], "EUR") != "0" {
		t.Errorf("household net worth = %v", jn.body)
	}
	e.expect(e.do(h.bob, "GET", v1+"/net-worth?householdId="+h.hh+"&currency=USD", nil), 400, "bad_request")
	hist := e.do(h.ann, "GET", v1+"/net-worth/history?from=2026-08-31&interval=month", nil)
	e.expect(hist, 200, "")
	if len(hist.list) != 4 || hist.list[3].(map[string]any)["date"] != "2026-11-18" {
		t.Errorf("history = %v", hist.list)
	}
	e.expect(e.do(h.ann, "GET", v1+"/net-worth/history?from=2026-01-01&interval=day", nil), 400, "too_many_items")
	e.expect(e.do(h.ann, "GET", v1+"/net-worth/history?interval=week", nil), 400, "bad_request")
}

func TestAccountBalance(t *testing.T) {
	h := newSharingHome(t)
	e := h.e
	chq := h.account(t, h.ann, "", "Chequing", "EUR") // opens at 0
	tx := func(minor string) {
		e.expect(e.do(h.ann, "POST", v1+"/transactions", map[string]any{"accountId": chq, "date": "2026-11-10",
			"amount": map[string]any{"minor": minor, "currency": "EUR"}}), 201, "")
	}
	tx("10000")
	tx("-2550")
	r := e.do(h.ann, "GET", v1+"/accounts/"+chq, nil)
	e.expect(r, 200, "")
	if got := moneyIn(t, r.body["balance"], "EUR"); got != "7450" {
		t.Fatalf("balance = %s, want 7450", got)
	}
	list := e.do(h.ann, "GET", v1+"/accounts", nil)
	e.expect(list, 200, "")
	found := false
	for _, a := range list.list {
		if m := a.(map[string]any); m["id"] == chq {
			found = moneyIn(t, m["balance"], "EUR") == "7450"
		}
	}
	if !found {
		t.Fatalf("list = %v", list.list)
	}

	// an investment Account with Positions is valued by them at its latest known Price
	inv := h.invAccount(t, h.ann, "", "TFSA", "tfsa", "EUR")
	sec := e.do(h.ann, "POST", v1+"/securities", map[string]any{"symbol": "XEQ", "name": "x", "currency": "EUR", "kind": "etf"})
	e.expect(sec, 201, "")
	e.expect(e.do(h.ann, "POST", v1+"/accounts/"+inv+"/operations", map[string]any{"kind": "buy", "date": "2026-11-01",
		"securityId": sec.body["id"], "quantity": "10", "price": "100"}), 201, "")
	r = e.do(h.ann, "GET", v1+"/accounts/"+inv, nil)
	e.expect(r, 200, "")
	if got := moneyIn(t, r.body["balance"], "EUR"); got != "100000" {
		t.Fatalf("balance at the buy price = %s, want 100000", got)
	}
	e.prices.Set("XEQ", "2026-11-18", "120.00")
	if err := e.portfolio.RefreshPrices(ctx); err != nil {
		t.Fatal(err)
	}
	r = e.do(h.ann, "GET", v1+"/accounts/"+inv, nil)
	e.expect(r, 200, "")
	if got := moneyIn(t, r.body["balance"], "EUR"); got != "120000" {
		t.Fatalf("valued balance = %s, want 120000", got)
	}
}

func TestAccountBalanceCountsOnlyVisibleLines(t *testing.T) {
	h := newSharingHome(t)
	e := h.e
	line := func(minor string, shared bool) {
		body := map[string]any{"accountId": h.bobAcc, "date": "2026-11-18", "amount": eurJSON(minor)}
		if shared {
			body["shared"], body["householdId"] = true, h.hh
		}
		e.expect(e.do(h.bob, "POST", v1+"/transactions", body), 201, "")
	}
	line("-1000", false)
	line("-3000", true)
	bal := func() string {
		r := e.do(h.bob, "GET", v1+"/accounts/"+h.bobAcc, nil)
		e.expect(r, 200, "")
		return moneyIn(t, r.body["balance"], "EUR")
	}
	if got := bal(); got != "-4000" {
		t.Fatalf("balance = %s, want -4000", got)
	}
	// bob paid the shared 30.00: ann owes him half; once forgiven he can leave, and the Household's line leaves his view
	r := h.settle(t, h.ann, map[string]any{"fromMemberId": h.annID, "toMemberId": h.bobID, "amount": eurJSON("1500")}, 201)
	e.expect(e.do(h.bob, "POST", v1+"/settlements/"+r["id"].(string)+"/confirm", nil), 200, "")
	e.clock.advance(24 * time.Hour)
	e.expect(e.do(h.bob, "DELETE", v1+"/households/"+h.hh+"/members/"+h.bobID, nil), 204, "")
	if got := bal(); got != "-1000" {
		t.Fatalf("balance after leaving = %s, want -1000 (the Household's line is no longer his to see)", got)
	}
}

func TestInvestmentBalanceFollowsTheNetWorthRule(t *testing.T) {
	h := newSharingHome(t)
	e := h.e
	// a joint USD Account in a EUR Household is valued in its own currency
	inv := h.invAccount(t, h.ann, h.hh, "Joint USD", "non_registered", "USD")
	sec := e.do(h.ann, "POST", v1+"/securities", map[string]any{"symbol": "UUU", "name": "u", "currency": "USD", "kind": "stock"})
	e.expect(sec, 201, "")
	op := func(body map[string]any) {
		e.expect(e.do(h.ann, "POST", v1+"/accounts/"+inv+"/operations", body), 201, "")
	}
	bal := func() (string, bool) {
		r := e.do(h.ann, "GET", v1+"/accounts/"+inv, nil)
		e.expect(r, 200, "")
		return moneyIn(t, r.body["balance"], "USD"), r.body["balanceIncomplete"].(bool)
	}
	op(map[string]any{"kind": "buy", "date": "2026-11-01", "securityId": sec.body["id"], "quantity": "2", "price": "50"})
	e.prices.Set("UUU", "2026-11-18", "60.00")
	if err := e.portfolio.RefreshPrices(ctx); err != nil {
		t.Fatal(err)
	}
	if got, inc := bal(); got != "12000" || inc {
		t.Fatalf("joint USD balance = %s incomplete=%v, want 12000", got, inc)
	}
	// a Position in another currency with no rate: partial value, flagged
	eur := e.do(h.ann, "POST", v1+"/securities", map[string]any{"symbol": "EEE", "name": "e", "currency": "GBP", "kind": "stock"})
	e.expect(eur, 201, "")
	op(map[string]any{"kind": "buy", "date": "2026-11-02", "securityId": eur.body["id"], "quantity": "1", "price": "10"})
	if got, inc := bal(); got != "12000" || !inc {
		t.Fatalf("with a rate-less position: %s incomplete=%v, want 12000 and incomplete", got, inc)
	}
	// everything sold: worth zero, not the ledger balance
	op(map[string]any{"kind": "sell", "date": "2026-11-03", "securityId": eur.body["id"], "quantity": "1", "price": "10"})
	op(map[string]any{"kind": "sell", "date": "2026-11-03", "securityId": sec.body["id"], "quantity": "2", "price": "55"})
	if got, inc := bal(); got != "0" || inc {
		t.Fatalf("all sold: %s incomplete=%v, want 0", got, inc)
	}
}

func TestNetWorthHistoryAllStartsAtTheFirstData(t *testing.T) {
	h := newSharingHome(t)
	e := h.e
	e.expect(e.do(h.ann, "POST", v1+"/transactions", map[string]any{"accountId": h.annAcc, "date": "2026-08-20", "amount": eurJSON("1000")}), 201, "")
	r := e.do(h.ann, "GET", v1+"/net-worth/history?all=true&interval=month", nil)
	e.expect(r, 200, "")
	if first := r.list[0].(map[string]any)["date"]; first != "2026-08-31" {
		t.Fatalf("first point = %v, want the end of the month of the first transaction", first)
	}
	if n := len(r.list); n != 4 { // Aug, Sep, Oct month ends, then today
		t.Fatalf("%d points, want 4", n)
	}
}

func TestHoldingDetailAndBackfillEndpoints(t *testing.T) {
	h := newSharingHome(t)
	e := h.e
	if err := e.st.PutFXRates(ctx, []store.FXRateRow{{Date: "2026-11-18", From: "USD", To: "EUR", Rate: "0.90", Source: "ecb"}}); err != nil {
		t.Fatal(err)
	}
	acc := h.invAccount(t, h.ann, "", "Ann TFSA", "tfsa", "EUR")
	aapl := h.security(t, "AAPL", "USD")
	e.expect(e.do(h.ann, "POST", v1+"/accounts/"+acc+"/operations", map[string]any{"kind": "buy", "date": "2026-11-01",
		"securityId": aapl, "quantity": "10", "price": "100"}), 201, "")
	e.prices.Set("AAPL", "2026-11-17", "110.00")
	e.prices.Set("AAPL", "2026-11-18", "120.00")

	e.expect(e.do(h.ann, "POST", v1+"/securities/"+aapl+"/prices/backfill", nil), 200, "")
	e.expect(e.do(h.bob, "POST", v1+"/securities/"+aapl+"/prices/backfill", nil), 404, "not_found")

	d := e.do(h.ann, "GET", v1+"/holdings/"+aapl, nil)
	e.expect(d, 200, "")
	if d.body["quantity"] != "10" || d.body["averageCost"] != "100" || d.body["simpleReturn"] != "0.2" ||
		moneyIn(t, d.body["referenceValue"], "EUR") != "108000" || moneyIn(t, d.body["dayChange"], "USD") != "10000" ||
		d.body["pricesBackfilled"] != true || len(d.body["operations"].([]any)) != 1 {
		t.Errorf("holding = %v", d.body)
	}
	e.expect(e.do(h.ann, "GET", v1+"/holdings/"+aapl+"?accountId="+acc, nil), 200, "")
	e.expect(e.do(h.bob, "GET", v1+"/holdings/"+aapl, nil), 404, "not_found")
	e.expect(e.do(h.ann, "GET", v1+"/holdings/nope", nil), 404, "not_found")
}
