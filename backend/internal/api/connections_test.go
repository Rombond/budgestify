package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Rombond/budgestify/backend/internal/connector"
	"github.com/Rombond/budgestify/backend/internal/money"
)

// Synthetic bank data only: invented names and amounts, shaped like Plaid's.

func cad(t *testing.T, minor int64) money.Amount {
	t.Helper()
	a, err := money.New(minor, "CAD")
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func bankTx(t *testing.T, id, account string, minor int64, date, desc string) connector.Transaction {
	return connector.Transaction{ID: id, AccountID: account, Amount: cad(t, minor), Date: date, Description: desc}
}

// lines are the non-deleted Transactions c sees on an Account, by description.
func lines(t *testing.T, e *env, c *http.Client, account string) map[string]map[string]any {
	t.Helper()
	r := e.do(c, "GET", "/api/v1/transactions?accountId="+account, nil)
	e.expect(r, 200, "")
	out := map[string]map[string]any{}
	for _, x := range r.body["transactions"].([]any) {
		m := x.(map[string]any)
		out[m["description"].(string)] = m
	}
	return out
}

func fmtJSON(v any) string { b, _ := json.Marshal(v); return string(b) }

func contains(s, sub string) bool { return strings.Contains(s, sub) }

func TestBankConnectionLinkMapAndSyncOverHTTP(t *testing.T) {
	e, ann, bob := ledgerUsers(t)
	v1 := "/api/v1"
	e.bank.AddItem("public-ok", "item-1", "Example Credit Union",
		connector.Account{ID: "chq", Name: "Everyday", Mask: "0001", Type: "depository", Subtype: "checking", Currency: "CAD"},
		connector.Account{ID: "card", Name: "Rewards Card", Mask: "0002", Type: "credit", Subtype: "credit card", Currency: "CAD"},
		connector.Account{ID: "eur", Name: "Euro balance", Type: "depository", Currency: "EUR"},
		connector.Account{ID: "coins", Name: "Coins", Type: "investment", Subtype: "crypto exchange"})

	r := e.do(ann, "POST", v1+"/connections/link-token", nil)
	e.expect(r, 200, "")
	if r.body["linkToken"] == "" || r.body["connector"] != "plaid" {
		t.Fatalf("link token = %v", r.body)
	}
	e.expect(e.do(ann, "POST", v1+"/connections", map[string]any{"publicToken": "public-wrong"}), 400, "bad_request")
	r = e.do(ann, "POST", v1+"/connections", map[string]any{"publicToken": "public-ok"})
	e.expect(r, 201, "")
	conn := r.body["id"].(string)
	if r.body["institutionName"] != "Example Credit Union" || r.body["status"] != "ok" || len(r.body["accounts"].([]any)) != 4 ||
		r.body["lastSyncAt"] != nil {
		t.Fatalf("connection = %v", r.body)
	}
	for _, a := range r.body["accounts"].([]any) {
		if m := a.(map[string]any); m["accountId"] != nil || m["ignored"] != false {
			t.Fatalf("new account already mapped: %v", m)
		}
	}
	// never the access token, anywhere
	if s := fmtJSON(r.body); contains(s, "access-") {
		t.Fatalf("access token leaked: %s", s)
	}
	// other Users do not see it
	e.expect(e.do(bob, "GET", v1+"/connections/"+conn, nil), 404, "not_found")
	e.expect(e.do(bob, "POST", v1+"/connections/"+conn+"/sync", nil), 404, "not_found")
	e.expect(e.do(bob, "DELETE", v1+"/connections/"+conn, nil), 404, "not_found")
	r = e.do(bob, "GET", v1+"/connections", nil)
	e.expect(r, 200, "")
	if len(r.list) != 0 {
		t.Fatalf("bob's connections = %v", r.list)
	}

	// manual syncs are rate limited per User: space them out
	sync := func() resp {
		e.clock.advance(2 * time.Minute)
		return e.do(ann, "POST", v1+"/connections/"+conn+"/sync", nil)
	}
	// syncing waits for every account to be mapped
	e.expect(sync(), 409, "conflict")

	// a Household with bob as a plain Member, and a joint CAD Account
	r = e.do(ann, "POST", v1+"/households", map[string]any{"name": "Home", "referenceCurrency": "CAD"})
	hh := r.body["id"].(string)
	e.expect(e.do(ann, "POST", v1+"/households/"+hh+"/invitations", map[string]any{"login": "bob"}), 202, "")
	r = e.do(bob, "GET", v1+"/me/household-invitations", nil)
	e.expect(e.do(bob, "POST", v1+"/me/household-invitations/"+r.list[0].(map[string]any)["id"].(string)+"/accept", nil), 200, "")
	r = e.do(ann, "POST", v1+"/accounts", map[string]any{"householdId": hh, "name": "Joint", "type": "checking",
		"currency": "CAD", "openingBalance": cadJSON("0")})
	joint := r.body["id"].(string)
	r = e.do(ann, "POST", v1+"/accounts", map[string]any{"name": "Ann EUR", "type": "checking", "currency": "EUR",
		"openingBalance": eurJSON("0")})
	annEUR := r.body["id"].(string)
	r = e.do(bob, "POST", v1+"/accounts", map[string]any{"name": "Bob CAD", "type": "checking", "currency": "CAD",
		"openingBalance": cadJSON("0")})
	bobCAD := r.body["id"].(string)

	maps := func(ms ...map[string]any) map[string]any { return map[string]any{"mappings": ms} }
	put := v1 + "/connections/" + conn + "/accounts"
	e.expect(e.do(ann, "PUT", put, maps(map[string]any{"externalId": "chq", "accountId": annEUR})), 400, "currency_mismatch")
	e.expect(e.do(ann, "PUT", put, maps(map[string]any{"externalId": "chq", "accountId": bobCAD})), 404, "not_found")
	e.expect(e.do(ann, "PUT", put, maps(map[string]any{"externalId": "coins", "newAccount": map[string]any{}})), 400, "bad_request")
	e.expect(e.do(ann, "PUT", put, maps(map[string]any{"externalId": "chq", "ignore": true, "accountId": joint})), 400, "bad_request")
	e.expect(e.do(ann, "PUT", put, maps(map[string]any{"externalId": "nope", "ignore": true})), 400, "bad_request")
	r = e.do(ann, "PUT", put, maps(
		map[string]any{"externalId": "chq", "newAccount": map[string]any{}},
		map[string]any{"externalId": "card", "accountId": joint},
		map[string]any{"externalId": "eur", "accountId": annEUR},
		map[string]any{"externalId": "coins", "ignore": true}))
	e.expect(r, 200, "")
	var annChq string
	for _, a := range r.body["accounts"].([]any) {
		if m := a.(map[string]any); m["externalId"] == "chq" {
			annChq = m["accountId"].(string)
		}
	}
	r = e.do(ann, "GET", v1+"/accounts/"+annChq, nil)
	e.expect(r, 200, "")
	if r.body["name"] != "Everyday ··0001" || r.body["type"] != "checking" || r.body["currency"] != "CAD" || r.body["ownerUserId"] == nil {
		t.Fatalf("created account = %v", r.body)
	}

	// changes at the bank: Plaid's sign is inverted, pending lines wait, currency comes from the line
	e.bank.Added("item-1",
		bankTx(t, "t1", "chq", -1234, "2026-11-01", "CORNER BAKERY"), // Plaid +12.34 out
		bankTx(t, "t2", "chq", 250000, "2026-11-02", "PAYROLL ACME"),
		bankTx(t, "t3", "card", -4599, "2026-11-03", "GROCER"),
		connector.Transaction{ID: "t4p", AccountID: "chq", Amount: cad(t, -500), Date: "2026-11-04", Description: "CAFE", Pending: true},
		bankTx(t, "t5", "coins", -1, "2026-11-04", "IGNORED ACCOUNT"))
	r = sync()
	e.expect(r, 200, "")
	if r.body["added"] != float64(3) || r.body["updated"] != float64(0) || r.body["removed"] != float64(0) {
		t.Fatalf("first sync = %v", r.body)
	}
	if c := r.body["connection"].(map[string]any); c["lastSyncAt"] == nil || c["status"] != "ok" {
		t.Fatalf("connection after sync = %v", c)
	}
	mine := lines(t, e, ann, annChq)
	if len(mine) != 2 || mine["CORNER BAKERY"]["amount"].(map[string]any)["minor"] != "-1234" ||
		mine["PAYROLL ACME"]["amount"].(map[string]any)["minor"] != "250000" || mine["CORNER BAKERY"]["ownerUserId"] != userID(e, ann) {
		t.Fatalf("ann's chequing lines = %v", mine)
	}
	// the joint card's line is Shared: bob sees it
	shared := lines(t, e, bob, joint)
	if len(shared) != 1 || shared["GROCER"]["ownerUserId"] != nil || shared["GROCER"]["householdId"] != hh {
		t.Fatalf("joint lines seen by bob = %v", shared)
	}
	// History: the connector made it
	r = e.do(ann, "GET", v1+"/transactions/"+mine["CORNER BAKERY"]["id"].(string)+"/history", nil)
	if len(r.list) != 1 || r.list[0].(map[string]any)["actorId"] != "system:connector" {
		t.Fatalf("history = %v", r.list)
	}

	// syncing again changes nothing (idempotent); then the pending line posts, one is modified, one removed
	r = sync()
	if r.body["added"] != float64(0) || r.body["updated"] != float64(0) {
		t.Fatalf("idempotent sync = %v", r.body)
	}
	e.bank.RemovedTx("item-1", "t4p", "t2")
	e.bank.Added("item-1", bankTx(t, "t4", "chq", -550, "2026-11-05", "CAFE"))
	e.bank.Modified("item-1", bankTx(t, "t1", "chq", -1300, "2026-11-01", "CORNER BAKERY"))
	e.bank.Added("item-1", bankTx(t, "t1", "chq", -1300, "2026-11-01", "CORNER BAKERY")) // replayed: no-op
	r = sync()
	e.expect(r, 200, "")
	if r.body["added"] != float64(1) || r.body["updated"] != float64(1) || r.body["removed"] != float64(1) {
		t.Fatalf("second sync = %v", r.body)
	}
	mine = lines(t, e, ann, annChq)
	if len(mine) != 2 || mine["CAFE"]["amount"].(map[string]any)["minor"] != "-550" ||
		mine["CORNER BAKERY"]["amount"].(map[string]any)["minor"] != "-1300" {
		t.Fatalf("after second sync = %v", mine)
	}
	// a line the User deleted is never brought back
	e.expect(e.do(ann, "DELETE", v1+"/transactions/"+mine["CAFE"]["id"].(string), nil), 204, "")
	e.bank.Modified("item-1", bankTx(t, "t4", "chq", -560, "2026-11-05", "CAFE"))
	r = sync()
	if r.body["skipped"] != float64(1) || len(lines(t, e, ann, annChq)) != 1 {
		t.Fatalf("deleted line revived: %v", r.body)
	}

	// a new account at the bank waits to be mapped
	e.bank.AddAccount("item-1", connector.Account{ID: "sav", Name: "Savings", Type: "depository", Subtype: "savings", Currency: "CAD"})
	e.expect(sync(), 200, "") // the new account waits, the others go on
	e.expect(e.do(ann, "PUT", put, maps(map[string]any{"externalId": "sav", "ignore": true})), 200, "")

	// login required: status changes, update-mode link token, then a good sync clears it
	e.bank.Fail("item-1", connector.ErrLoginRequired)
	e.expect(sync(), 409, "login_required")
	r = e.do(ann, "GET", v1+"/connections/"+conn, nil)
	if r.body["status"] != "login_required" || r.body["errorCode"] != "ITEM_LOGIN_REQUIRED" {
		t.Fatalf("after login required = %v", r.body)
	}
	r = e.do(ann, "POST", v1+"/connections/"+conn+"/link-token", nil)
	e.expect(r, 200, "")
	if tok := r.body["linkToken"].(string); !contains(tok, "-update") {
		t.Fatalf("update link token = %v", tok)
	}
	e.expect(e.do(bob, "POST", v1+"/connections/"+conn+"/link-token", nil), 404, "not_found")
	e.bank.Fail("item-1", connector.ErrRateLimited)
	e.expect(sync(), 429, "rate_limited")
	e.bank.Fail("item-1", &connector.Error{Code: "INSTITUTION_DOWN"})
	e.expect(sync(), 502, "connector_failed")
	if r = e.do(ann, "GET", v1+"/connections/"+conn, nil); r.body["status"] != "error" || r.body["errorCode"] != "INSTITUTION_DOWN" {
		t.Fatalf("after provider error = %v", r.body)
	}
	e.bank.Fail("item-1", nil)
	e.expect(sync(), 200, "")
	if r = e.do(ann, "GET", v1+"/connections/"+conn, nil); r.body["status"] != "ok" || r.body["errorCode"] != nil {
		t.Fatalf("after recovery = %v", r.body)
	}

	// the ledger's rules apply to new Accounts: bob, a plain Member, cannot create a joint one
	e.bank.AddItem("public-bob", "item-bob", "Example Credit Union", connector.Account{ID: "b", Name: "Bob's", Type: "depository", Currency: "CAD"})
	r = e.do(bob, "POST", v1+"/connections", map[string]any{"publicToken": "public-bob"})
	e.expect(r, 201, "")
	e.expect(e.do(bob, "PUT", v1+"/connections/"+r.body["id"].(string)+"/accounts", maps(map[string]any{"externalId": "b",
		"newAccount": map[string]any{"householdId": hh}})), 403, "forbidden")
	e.expect(e.do(bob, "PUT", v1+"/connections/"+r.body["id"].(string)+"/accounts", maps(map[string]any{"externalId": "b",
		"accountId": joint})), 403, "forbidden")

	// unlinking removes the Item at the provider and keeps the imported lines
	e.expect(e.do(ann, "DELETE", v1+"/connections/"+conn, nil), 204, "")
	if len(e.bank.Removed) != 1 || e.bank.Removed[0] != "item-1" {
		t.Fatalf("removed at provider = %v", e.bank.Removed)
	}
	e.expect(e.do(ann, "GET", v1+"/connections/"+conn, nil), 404, "not_found")
	if len(lines(t, e, ann, annChq)) != 1 || len(lines(t, e, bob, joint)) != 1 {
		t.Fatal("imported lines lost on unlink")
	}
}

func TestPeriodicSyncSkipsConnectionsWaitingForTheirUser(t *testing.T) {
	e, ann, _ := ledgerUsers(t)
	v1 := "/api/v1"
	e.bank.AddItem("p1", "item-a", "Bank A", connector.Account{ID: "a", Name: "A", Type: "depository", Currency: "CAD"})
	e.bank.AddItem("p2", "item-b", "Bank B", connector.Account{ID: "b", Name: "B", Type: "depository", Currency: "CAD"})
	e.bank.AddItem("p3", "item-c", "Bank C", connector.Account{ID: "c", Name: "C", Type: "depository", Currency: "CAD"})
	var ids []string
	for _, p := range []string{"p1", "p2", "p3"} {
		r := e.do(ann, "POST", v1+"/connections", map[string]any{"publicToken": p})
		e.expect(r, 201, "")
		ids = append(ids, r.body["id"].(string))
	}
	for i, ext := range []string{"a", "b"} {
		r := e.do(ann, "PUT", v1+"/connections/"+ids[i]+"/accounts", map[string]any{"mappings": []any{
			map[string]any{"externalId": ext, "newAccount": map[string]any{"name": "Acct " + ext}}}})
		e.expect(r, 200, "")
	}
	e.bank.Added("item-a", bankTx(t, "x1", "a", -100, "2026-11-10", "A1"))
	e.bank.Added("item-b", bankTx(t, "y1", "b", -200, "2026-11-10", "B1"))
	e.bank.Added("item-c", bankTx(t, "z1", "c", -300, "2026-11-10", "C1"))
	e.bank.Fail("item-b", connector.ErrLoginRequired)
	if err := e.conns.SyncAll(context.Background()); err != nil {
		t.Fatal(err)
	}
	r := e.do(ann, "GET", v1+"/connections", nil)
	got := map[string]string{}
	for _, c := range r.list {
		m := c.(map[string]any)
		got[m["institutionName"].(string)] = m["status"].(string)
		if m["institutionName"] == "Bank A" && m["lastSyncAt"] == nil {
			t.Fatal("bank A not synced")
		}
		if m["institutionName"] == "Bank C" && m["lastSyncAt"] != nil {
			t.Fatal("bank C synced with an unmapped account")
		}
	}
	if got["Bank A"] != "ok" || got["Bank B"] != "login_required" || got["Bank C"] != "ok" {
		t.Fatalf("statuses = %v", got)
	}
	// login_required is skipped by the periodic sync (no hammering the bank) until the User fixes it
	e.bank.Fail("item-b", nil)
	_ = e.conns.SyncAll(context.Background())
	if r := e.do(ann, "GET", v1+"/connections/"+ids[1], nil); r.body["lastSyncAt"] != nil {
		t.Fatal("login_required connection synced periodically")
	}
}

func TestBankConnectionsAreUnavailableWithoutConfiguration(t *testing.T) {
	e := newEnvWith(t, envCfg{noConnections: true})
	ann := e.client()
	e.expect(e.do(ann, "POST", "/api/v1/auth/register", reg("ann", "correct horse", "")), 201, "")
	e.expect(e.do(ann, "POST", "/api/v1/connections/link-token", nil), 503, "connector_unavailable")
	e.expect(e.do(ann, "GET", "/api/v1/connections", nil), 503, "connector_unavailable")
	e.expect(e.do(e.client(), "GET", "/api/v1/connections", nil), 401, "unauthorized")
}

func TestConnectorHoldingsOverHTTP(t *testing.T) {
	e, ann, bob := ledgerUsers(t)
	v1 := "/api/v1"
	e.bank.AddItem("public-inv", "item-inv", "Example Broker",
		connector.Account{ID: "tfsa", Name: "TFSA", Mask: "4321", Type: "investment", Subtype: "tfsa", Currency: "CAD"})
	r := e.do(ann, "POST", v1+"/connections", map[string]any{"publicToken": "public-inv"})
	e.expect(r, 201, "")
	conn := r.body["id"].(string)
	r = e.do(ann, "PUT", v1+"/connections/"+conn+"/accounts", map[string]any{"mappings": []any{
		map[string]any{"externalId": "tfsa", "newAccount": map[string]any{}}}})
	e.expect(r, 200, "")
	acc := r.body["accounts"].([]any)[0].(map[string]any)["accountId"].(string)
	price := "30.5"
	e.bank.SetHoldings("item-inv", []string{"tfsa"}, connector.Holding{AccountID: "tfsa", Ticker: "XEQT", Name: "Equity ETF", Type: "etf",
		Currency: "CAD", Quantity: "10", Price: price, PriceAsOf: "2026-11-17"})

	e.clock.advance(2 * time.Minute)
	r = e.do(ann, "POST", v1+"/connections/"+conn+"/sync", nil)
	e.expect(r, 200, "")
	c := r.body["connection"].(map[string]any)
	if c["status"] != "ok" {
		t.Fatalf("connection = %v", c)
	}
	// not opted in: nothing was fetched, nothing taken over
	if c["investments"].(map[string]any)["enabled"] != false || c["investments"].(map[string]any)["status"] != "unknown" || e.bank.HoldingsCalls != 0 {
		t.Fatalf("connection = %v", c)
	}
	// update mode with the consent, then the opt-in once Link has finished
	e.expect(e.do(ann, "POST", v1+"/connections/"+conn+"/link-token", map[string]any{"addInvestments": true}), 200, "")
	if n := len(e.bank.LinkOpts); n == 0 || !e.bank.LinkOpts[n-1].Investments {
		t.Fatalf("link options = %+v", e.bank.LinkOpts)
	}
	e.expect(e.do(ann, "POST", v1+"/connections/"+conn+"/link-token", map[string]any{"bogus": 1}), 400, "bad_request")
	e.bank.FailLinkToken(connector.ErrInvestmentsUnavailable)
	e.expect(e.do(ann, "POST", v1+"/connections/"+conn+"/link-token", map[string]any{"addInvestments": true}), 409, "investments_unavailable")
	e.bank.FailLinkToken(nil)
	e.expect(e.do(bob, "POST", v1+"/connections/"+conn+"/investments", nil), 404, "not_found")
	e.bank.GrantInvestments("item-inv")
	e.clock.advance(2 * time.Minute)
	r = e.do(ann, "POST", v1+"/connections/"+conn+"/investments", nil)
	e.expect(r, 200, "")
	if inv := r.body["investments"].(map[string]any); inv["status"] != "ok" || inv["enabled"] != true || inv["syncedAt"] == nil {
		t.Fatalf("connection = %v", r.body)
	}
	v := e.do(ann, "GET", v1+"/accounts/"+acc+"/portfolio", nil)
	e.expect(v, 200, "")
	pos := v.body["positions"].([]any)
	if v.body["positionsSource"] != "connector" || v.body["snapshotDate"] != "2026-11-17" || v.body["positionsSyncedAt"] == nil || len(pos) != 1 ||
		pos[0].(map[string]any)["security"].(map[string]any)["symbol"] != "XEQT" || pos[0].(map[string]any)["price"].(map[string]any)["source"] != "connector" {
		t.Fatalf("portfolio = %v", v.body)
	}
	e.expect(e.do(bob, "GET", v1+"/accounts/"+acc+"/portfolio", nil), 404, "not_found")
	sec := pos[0].(map[string]any)["security"].(map[string]any)["id"].(string)
	e.expect(e.do(bob, "GET", v1+"/securities/"+sec+"/prices", nil), 404, "not_found")
	e.expect(e.do(ann, "POST", v1+"/accounts/"+acc+"/operations", map[string]any{"kind": "buy", "date": "2026-11-01",
		"securityId": sec, "quantity": "1", "price": "30"}), 409, "positions_from_connector")
}

func TestBankBalanceAndAlignOverHTTP(t *testing.T) {
	e, ann, bob := ledgerUsers(t)
	v1 := "/api/v1"
	e.bank.AddItem("public-ok", "item-1", "Example Credit Union",
		connector.Account{ID: "chq", Name: "Everyday", Type: "depository", Currency: "CAD",
			Balance: &connector.Balance{Current: cad(t, 123456)}})
	r := e.do(ann, "POST", v1+"/connections", map[string]any{"publicToken": "public-ok"})
	e.expect(r, 201, "")
	conn := r.body["id"].(string)
	r = e.do(ann, "POST", v1+"/accounts", map[string]any{"name": "Mine", "type": "checking", "currency": "CAD",
		"openingBalance": cadJSON("50000")})
	acc := r.body["id"].(string)
	e.expect(e.do(ann, "POST", v1+"/accounts/"+acc+"/align-balance", nil), 409, "conflict")
	e.expect(e.do(ann, "PUT", v1+"/connections/"+conn+"/accounts", map[string]any{"mappings": []map[string]any{
		{"externalId": "chq", "accountId": acc}}}), 200, "")
	e.clock.advance(2 * time.Minute)
	e.expect(e.do(ann, "POST", v1+"/connections/"+conn+"/sync", nil), 200, "")

	// opening balance was typed (500.00): kept, the drift shows
	r = e.do(ann, "GET", v1+"/accounts/"+acc, nil)
	e.expect(r, 200, "")
	if fmtJSON(r.body["bankBalance"]) != `{"currency":"CAD","minor":"123456"}` ||
		fmtJSON(r.body["drift"]) != `{"currency":"CAD","minor":"-73456"}` || r.body["driftPersistent"] != false || r.body["bankBalanceAsOf"] == nil {
		t.Fatalf("account = %v", r.body)
	}
	e.expect(e.do(bob, "POST", v1+"/accounts/"+acc+"/align-balance", nil), 404, "not_found")
	r = e.do(ann, "POST", v1+"/accounts/"+acc+"/align-balance", nil)
	e.expect(r, 200, "")
	if fmtJSON(r.body["drift"]) != `{"currency":"CAD","minor":"0"}` || fmtJSON(r.body["openingBalance"]) != `{"currency":"CAD","minor":"123456"}` {
		t.Fatalf("aligned = %v", r.body)
	}
}

func TestAnAdminUnlinksTheBanksOfADisabledUser(t *testing.T) {
	e, ann, bob := ledgerUsers(t) // ann is the Admin
	v1 := "/api/v1"
	id := e.do(bob, "GET", v1+"/me", nil).body["id"].(string)
	for _, p := range []string{"1", "2"} {
		e.bank.AddItem("p"+p, "item-"+p, "Bank "+p, connector.Account{ID: "a" + p, Name: "A", Type: "depository", Currency: "CAD"})
		e.expect(e.do(bob, "POST", v1+"/connections", map[string]any{"publicToken": "p" + p}), 201, "")
	}
	unlink := func(c *http.Client, user string) resp {
		return e.do(c, "DELETE", v1+"/users/"+user+"/connections", nil)
	}
	e.expect(unlink(bob, id), 403, "forbidden")
	e.expect(unlink(ann, id), 409, "conflict") // bob can still decide
	e.expect(unlink(ann, "nobody"), 404, "not_found")
	e.expect(e.do(ann, "PUT", v1+"/users/"+id, map[string]any{"disabled": true}), 200, "")
	e.expect(unlink(ann, id), 204, "")
	if rows, err := e.st.BankConnectionsOf(context.Background(), id); err != nil || len(rows) != 0 {
		t.Fatalf("still linked: %d %v", len(rows), err)
	}
	e.expect(unlink(ann, id), 204, "")
}
