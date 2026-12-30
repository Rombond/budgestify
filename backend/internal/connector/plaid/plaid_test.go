package plaid_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/Rombond/budgestify/backend/internal/connector"
	"github.com/Rombond/budgestify/backend/internal/connector/plaid"
)

// fakePlaid answers each path with a canned body (synthetic fixtures in testdata) and records request bodies.
type fakePlaid struct {
	t       *testing.T
	answers map[string]func() (int, string)
	got     map[string]map[string]any
}

func newFake(t *testing.T) (*fakePlaid, *plaid.Client) {
	f := &fakePlaid{t: t, answers: map[string]func() (int, string){}, got: map[string]map[string]any{}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		f.got[r.URL.Path] = body
		if r.Header.Get("Plaid-Version") == "" || r.Header.Get("Content-Type") != "application/json" {
			t.Errorf("%s: headers %v", r.URL.Path, r.Header)
		}
		status, out := http.StatusNotFound, `{}`
		if a, ok := f.answers[r.URL.Path]; ok {
			status, out = a()
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(out))
	}))
	t.Cleanup(srv.Close)
	c, err := plaid.New(plaid.Config{ClientID: "cid", Secret: "sec", Env: "sandbox", BaseURL: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	return f, c
}

func file(t *testing.T, name string) func() (int, string) {
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return func() (int, string) { return 200, string(b) }
}

func TestLinkTokenAndExchangeSendCredentialsAndModes(t *testing.T) {
	f, c := newFake(t)
	ctx := context.Background()
	f.answers["/link/token/create"] = func() (int, string) { return 200, `{"link_token":"link-sandbox-1"}` }
	tok, err := c.LinkToken(ctx, "user-1", "", connector.LinkOptions{})
	if err != nil || tok != "link-sandbox-1" {
		t.Fatalf("link token = %q, %v", tok, err)
	}
	b := f.got["/link/token/create"]
	if b["client_id"] != "cid" || b["secret"] != "sec" || b["access_token"] != nil ||
		b["user"].(map[string]any)["client_user_id"] != "user-1" || b["products"].([]any)[0] != "transactions" {
		t.Fatalf("link body = %v", b)
	}
	if _, err := c.LinkToken(ctx, "user-1", "access-x", connector.LinkOptions{}); err != nil {
		t.Fatal(err)
	}
	if b := f.got["/link/token/create"]; b["access_token"] != "access-x" || b["products"] != nil {
		t.Fatalf("update-mode body = %v", b)
	}
	f.answers["/item/public_token/exchange"] = func() (int, string) { return 200, `{"access_token":"access-1","item_id":"item-1"}` }
	it, err := c.Exchange(ctx, "public-1")
	if err != nil || it.ID != "item-1" || it.AccessToken != "access-1" || f.got["/item/public_token/exchange"]["public_token"] != "public-1" {
		t.Fatalf("exchange = %+v, %v", it, err)
	}
}

func TestHostedLinkAsksForPlaidsPageAndReadsItsOutcome(t *testing.T) {
	f, c := newFake(t)
	ctx := context.Background()
	f.answers["/link/token/create"] = func() (int, string) {
		return 200, `{"link_token":"link-1","hosted_link_url":"https://secure.plaid.example/hl/1"}`
	}
	l, err := c.HostedLink(ctx, "user-1", "", connector.LinkOptions{ReturnTo: "app://back"})
	if err != nil || l.Token != "link-1" || l.URL != "https://secure.plaid.example/hl/1" {
		t.Fatalf("hosted link = %+v, %v", l, err)
	}
	if h, _ := f.got["/link/token/create"]["hosted_link"].(map[string]any); h["completion_redirect_uri"] != "app://back" {
		t.Fatalf("hosted_link = %v", h)
	}
	for body, want := range map[string]connector.HostedResult{
		`{"link_token":"link-1"}`: {},
		`{"link_sessions":[{"link_session_id":"s","started_at":"2026-12-28T00:00:00Z"}]}`:                                                                                {},
		`{"link_sessions":[{"finished_at":"2026-12-28T00:01:00Z","results":{"item_add_results":[]}}]}`:                                                                   {Finished: true},
		`{"link_sessions":[{"finished_at":"2026-12-28T00:01:00Z"},{"finished_at":"2026-12-28T00:02:00Z","results":{"item_add_results":[{"public_token":"public-1"}]}}]}`: {Finished: true, PublicTokens: []string{"public-1"}},
	} {
		f.answers["/link/token/get"] = func() (int, string) { return 200, body }
		got, err := c.HostedResult(ctx, "link-1")
		if err != nil || got.Finished != want.Finished || !slices.Equal(got.PublicTokens, want.PublicTokens) {
			t.Errorf("%s = %+v, %v", body, got, err)
		}
	}
}

func TestAccountsAndSyncTranslateToLedgerConventions(t *testing.T) {
	f, c := newFake(t)
	ctx := context.Background()
	f.answers["/accounts/get"] = file(t, "accounts_get.json")
	accs, err := c.Accounts(ctx, "access-1")
	if err != nil || accs.InstitutionName != "Example Credit Union" || len(accs.List) != 4 {
		t.Fatalf("accounts = %+v, %v", accs, err)
	}
	if a := accs.List[0]; a.ID != "acc-chq" || a.Currency != "CAD" || a.Mask != "0001" || a.Type != "depository" || a.Subtype != "checking" {
		t.Fatalf("account = %+v", a)
	}
	if accs.List[2].Currency != "" {
		t.Fatalf("crypto account currency = %q", accs.List[2].Currency)
	}

	// balances (ADR 0018): a deposit account keeps Plaid's sign, a card's current is a debt so it is negated;
	// available and limit stay as given; a crypto account (no ISO currency) has none
	if b := accs.List[0].Balance; b == nil || b.Current.Minor() != 12050 || b.Current.Currency().Code() != "CAD" ||
		b.Available == nil || b.Available.Minor() != 12050 || b.Limit != nil || !b.AsOf.IsZero() {
		t.Fatalf("chequing balance = %+v", b)
	}
	if b := accs.List[3].Balance; b == nil || b.Current.Minor() != -49975 || b.Available == nil || b.Available.Minor() != 150025 ||
		b.Limit == nil || b.Limit.Minor() != 200000 || !b.AsOf.Equal(time.Date(2026, 11, 20, 10, 30, 0, 0, time.UTC)) {
		t.Fatalf("card balance = %+v", b)
	}
	if accs.List[2].Balance != nil {
		t.Fatalf("crypto balance = %+v", accs.List[2].Balance)
	}

	f.answers["/transactions/sync"] = file(t, "transactions_sync.json")
	p, err := c.Sync(ctx, "access-1", "cursor-1", nil)
	if err != nil {
		t.Fatal(err)
	}
	if b := f.got["/transactions/sync"]; b["cursor"] != "cursor-1" || b["access_token"] != "access-1" {
		t.Fatalf("sync body = %v", b)
	}
	if !p.HistoryComplete {
		t.Fatal("HISTORICAL_UPDATE_COMPLETE should be a complete history")
	}
	if !p.HasMore || p.NextCursor != "cursor-2" || len(p.Removed) != 1 || p.Removed[0] != "tx-old" {
		t.Fatalf("page = %+v", p)
	}
	// tx-4 has no ISO currency: passed on as unsupported, to be counted
	if len(p.Added) != 4 || p.Added[3].Unsupported != connector.SkipNoCurrency || p.Added[0].Unsupported != "" {
		t.Fatalf("added = %+v", p.Added)
	}
	want := []struct {
		id    string
		minor int64
		pend  bool
	}{{"tx-1", -1234, false}, {"tx-2", 250000, false}, {"tx-3p", -510, true}}
	for i, w := range want {
		a := p.Added[i]
		if a.ID != w.id || a.Amount.Minor() != w.minor || a.Amount.Currency().Code() != "CAD" || a.Pending != w.pend {
			t.Fatalf("added[%d] = %+v (%v)", i, a, a.Amount)
		}
	}
	if a := p.Added[0]; a.Date != "2026-10-02" || a.Description != "CORNER BAKERY #12" || a.AccountID != "acc-chq" {
		t.Fatalf("added[0] = %+v", a)
	}
	if m := p.Modified[0]; m.Amount.Minor() != -10 || m.Amount.Currency().Code() != "EUR" || m.Description != "Shop" {
		t.Fatalf("modified = %+v", m)
	}
	if _, err := c.Sync(ctx, "access-1", "", nil); err != nil || f.got["/transactions/sync"]["cursor"] != nil {
		t.Fatalf("first sync sends no cursor: %v %v", f.got["/transactions/sync"], err)
	}
}

func TestErrorsMapToConnectorErrors(t *testing.T) {
	f, c := newFake(t)
	ctx := context.Background()
	for body, want := range map[string]error{
		`{"error_type":"ITEM_ERROR","error_code":"ITEM_LOGIN_REQUIRED","error_message":"secret detail"}`:  connector.ErrLoginRequired,
		`{"error_type":"RATE_LIMIT_EXCEEDED","error_code":"TRANSACTIONS_SYNC_LIMIT"}`:                     connector.ErrRateLimited,
		`{"error_type":"TRANSACTIONS_ERROR","error_code":"TRANSACTIONS_SYNC_MUTATION_DURING_PAGINATION"}`: connector.ErrCursorReset,
		`{"error_type":"INVALID_INPUT","error_code":"INVALID_ACCESS_TOKEN"}`:                              connector.ErrItemGone,
	} {
		f.answers["/transactions/sync"] = func() (int, string) { return 400, body }
		if _, err := c.Sync(ctx, "access-1", "", nil); !errors.Is(err, want) {
			t.Fatalf("%s → %v, want %v", body, err, want)
		}
	}
	f.answers["/item/remove"] = func() (int, string) {
		return 500, `{"error_type":"API_ERROR","error_code":"INTERNAL_SERVER_ERROR","error_message":"echo access-1"}`
	}
	err := c.Remove(ctx, "access-1")
	var ce *connector.Error
	if !errors.As(err, &ce) || ce.Code != "INTERNAL_SERVER_ERROR" || err.Error() != "connector error INTERNAL_SERVER_ERROR" {
		t.Fatalf("remove error = %v", err)
	}
	f.answers["/item/remove"] = func() (int, string) { return 429, `` }
	if err := c.Remove(ctx, "access-1"); !errors.Is(err, connector.ErrRateLimited) {
		t.Fatalf("429 = %v", err)
	}
	if _, err := plaid.New(plaid.Config{Env: "development"}); err == nil {
		t.Fatal("unknown env accepted")
	}
}

func TestSyncDecodesMerchantAndPersonalFinanceCategory(t *testing.T) {
	f, c := newFake(t)
	f.answers["/transactions/sync"] = file(t, "transactions_sync_enriched.json")
	p, err := c.Sync(context.Background(), "access-1", "", nil)
	if err != nil || len(p.Added) != 3 {
		t.Fatalf("sync = %+v, %v", p, err)
	}
	opts, _ := f.got["/transactions/sync"]["options"].(map[string]any)
	if opts["include_original_description"] != true || len(opts) != 1 {
		t.Fatalf("options = %v: want only include_original_description (include_personal_finance_category is deprecated)", opts)
	}
	a := p.Added[0]
	if a.MerchantName != "IGA" || a.MerchantEntityID != "ent-iga" || a.CategoryPrimary != "FOOD_AND_DRINK" ||
		a.CategoryDetailed != "FOOD_AND_DRINK_GROCERIES" || a.CategoryConfidence != "VERY_HIGH" || a.CategoryVersion != "v2" || a.Description != "IGA EXTRA MARCHE 8421 LAVAL QC" {
		t.Fatalf("added[0] = %+v", a)
	}
	if b := p.Added[1]; b.MerchantName != "" || b.CategoryPrimary != "" || b.CategoryConfidence != "" {
		t.Fatalf("added[1] = %+v", b)
	}
	if c := p.Added[2]; c.OriginalDescription != "VIREMENT EnLigne Internet 012345 PCA Birthday gift + note" ||
		c.Description != "Transfer - EnLigne - Internet /to 012345 PCA" || p.Added[1].OriginalDescription != "" {
		t.Fatalf("original description: added[2] = %+v", c)
	}
}

func TestLinkTokenInvestmentsIsAnAdditionalConsentNeverAProduct(t *testing.T) {
	f, c := newFake(t)
	f.answers["/link/token/create"] = func() (int, string) { return 200, `{"link_token":"l"}` }
	for _, access := range []string{"", "access-x"} {
		if _, err := c.LinkToken(context.Background(), "u", access, connector.LinkOptions{Investments: true}); err != nil {
			t.Fatal(err)
		}
		b := f.got["/link/token/create"]
		if acp, _ := b["additional_consented_products"].([]any); len(acp) != 1 || acp[0] != "investments" {
			t.Fatalf("access %q: body = %v", access, b)
		}
		if ps, _ := b["products"].([]any); access == "" && (len(ps) != 1 || ps[0] != "transactions") || access != "" && ps != nil {
			t.Fatalf("access %q: products = %v", access, ps)
		}
	}
}

func TestHoldingsDecodeFixture(t *testing.T) {
	f, c := newFake(t)
	f.answers["/investments/holdings/get"] = file(t, "holdings_get.json")
	snap, err := c.Holdings(context.Background(), "access-1", []string{"acc-tfsa"})
	if err != nil {
		t.Fatal(err)
	}
	if o := f.got["/investments/holdings/get"]["options"].(map[string]any)["account_ids"].([]any); len(o) != 1 || o[0] != "acc-tfsa" {
		t.Fatalf("options = %v", f.got["/investments/holdings/get"])
	}
	if len(snap.AccountIDs) != 1 || snap.AccountIDs[0] != "acc-tfsa" || len(snap.Holdings) != 5 {
		t.Fatalf("snapshot = %+v", snap)
	}
	x := snap.Holdings[0]
	if x.Ticker != "XEQT" || x.ISIN != "CA46435G1054" || x.Type != "etf" || x.Currency != "CAD" || x.Quantity != "200" ||
		x.Price != "31.425" || x.PriceAsOf != "2026-11-19" || x.CostBasis == nil || x.CostBasis.Minor() != 550010 {
		t.Fatalf("xeqt = %+v", x)
	}
	// no institution price: the security's close price and its date; no cost basis: nil, never zero
	v := snap.Holdings[1]
	if v.CUSIP != "92206R105" || v.Price != "117.65" || v.PriceAsOf != "2026-11-18" || v.CostBasis != nil || v.Quantity != "25.5" {
		t.Fatalf("vfv = %+v", v)
	}
	if c := snap.Holdings[2]; !c.Cash || c.Ticker != "CUR:CAD" {
		t.Fatalf("cash = %+v", c)
	}
	// a cash-equivalent fund is an ordinary security with its own price, not cash
	if m := snap.Holdings[3]; m.Cash || m.Ticker != "PSA" || m.Price != "50.01" {
		t.Fatalf("money market = %+v", m)
	}
	// unofficial currency only: unsupported, only counted
	if b := snap.Holdings[4]; b.Unsupported != connector.SkipNoCurrency {
		t.Fatalf("btc = %+v", b)
	}
}

func TestHoldingsErrorsAreMapped(t *testing.T) {
	f, c := newFake(t)
	cases := map[string]error{
		"ADDITIONAL_CONSENT_REQUIRED": connector.ErrConsentRequired,
		"PRODUCTS_NOT_SUPPORTED":      connector.ErrProductsNotSupported,
		"PRODUCT_NOT_READY":           connector.ErrNotReady,
		"ITEM_LOGIN_REQUIRED":         connector.ErrLoginRequired,
		"INVALID_PRODUCT":             connector.ErrInvestmentsUnavailable,
	}
	for code, want := range cases {
		f.answers["/investments/holdings/get"] = func() (int, string) { return 400, `{"error_type":"ITEM_ERROR","error_code":"` + code + `"}` }
		if _, err := c.Holdings(context.Background(), "access-1", nil); !errors.Is(err, want) {
			t.Errorf("%s: err = %v, want %v", code, err, want)
		}
	}
}

func TestHoldingsRetriesWithoutAnInvalidAccountID(t *testing.T) {
	f, c := newFake(t)
	calls := 0
	f.answers["/investments/holdings/get"] = func() (int, string) {
		calls++
		if f.got["/investments/holdings/get"]["options"] != nil {
			return 400, `{"error_type":"INVALID_REQUEST","error_code":"INVALID_ACCOUNT_ID"}`
		}
		b, _ := os.ReadFile("testdata/holdings_get.json")
		return 200, string(b)
	}
	snap, err := c.Holdings(context.Background(), "access-1", []string{"acc-tfsa", "acc-gone"})
	if err != nil || calls != 2 || len(snap.AccountIDs) != 1 || snap.AccountIDs[0] != "acc-tfsa" || len(snap.Holdings) != 5 {
		t.Fatalf("calls = %d, snapshot = %+v, err = %v", calls, snap, err)
	}
	// only the wanted accounts come back
	snap, err = c.Holdings(context.Background(), "access-1", []string{"acc-other", "acc-gone"})
	if err != nil || len(snap.AccountIDs) != 0 || len(snap.Holdings) != 0 {
		t.Fatalf("unwanted accounts leaked: %+v, %v", snap, err)
	}
}

func TestInvalidProductIsInvestmentsUnavailableOnlyWhereInvestmentsWasAsked(t *testing.T) {
	f, c := newFake(t)
	f.answers["/link/token/create"] = func() (int, string) {
		return 400, `{"error_type":"INVALID_REQUEST","error_code":"INVALID_PRODUCT"}`
	}
	if _, err := c.LinkToken(context.Background(), "u", "access-x", connector.LinkOptions{Investments: true}); !errors.Is(err, connector.ErrInvestmentsUnavailable) {
		t.Fatalf("investments link: %v", err)
	}
	_, err := c.LinkToken(context.Background(), "u", "", connector.LinkOptions{})
	var ce *connector.Error
	if errors.Is(err, connector.ErrInvestmentsUnavailable) || !errors.As(err, &ce) || ce.Code != "INVALID_PRODUCT" {
		t.Fatalf("plain link: %v", err)
	}
}

// Only HISTORICAL_UPDATE_COMPLETE is a complete history (ADR 0018): others, and an absent status, are not.
func TestSyncReportsWhetherHistoryIsComplete(t *testing.T) {
	f, c := newFake(t)
	for status, want := range map[string]bool{"HISTORICAL_UPDATE_COMPLETE": true, "INITIAL_UPDATE_COMPLETE": false, "NOT_READY": false, "": false} {
		body := `{"added":[],"modified":[],"removed":[],"next_cursor":"c","has_more":false,"transactions_update_status":"` + status + `"}`
		f.answers["/transactions/sync"] = func() (int, string) { return 200, body }
		p, err := c.Sync(context.Background(), "access-1", "", nil)
		if err != nil || p.HistoryComplete != want {
			t.Fatalf("%q → %v, %v", status, p.HistoryComplete, err)
		}
	}
}

func TestMovementsDecodeFixture(t *testing.T) {
	f, c := newFake(t)
	f.answers["/investments/transactions/get"] = file(t, "investment_transactions_get.json")
	ms, err := c.Movements(context.Background(), "access-1", []string{"acc-tfsa"}, "2025-01-01", "2026-11-18")
	if err != nil {
		t.Fatal(err)
	}
	if o := f.got["/investments/transactions/get"]["options"].(map[string]any); o["async_update"] != true || len(o["account_ids"].([]any)) != 1 {
		t.Fatalf("options = %v", o)
	}
	if len(ms) != 4 { // the deposit says nothing of a Security
		t.Fatalf("%d movements: %+v", len(ms), ms)
	}
	if b := ms[0]; b.Kind != connector.MovementBuy || b.Quantity != "0.0004" || b.Price != "343.52123084849995" || b.Amount != "0.14" || b.Security.Ticker != "ACME" {
		t.Errorf("reinvested = %+v", b)
	}
	if d := ms[1]; d.Kind != connector.MovementDividend || d.Amount != "0.14" || d.Quantity != "" {
		t.Errorf("dividend = %+v", d)
	}
	if s := ms[2]; s.Kind != connector.MovementSell || s.Quantity != "2" || s.Fees != "1.5" {
		t.Errorf("sale = %+v", s)
	}
	if o := ms[3]; o.Kind != connector.MovementOther {
		t.Errorf("transfer = %+v", o)
	}
}
