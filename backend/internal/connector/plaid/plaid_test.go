package plaid_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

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
	tok, err := c.LinkToken(ctx, "user-1", "")
	if err != nil || tok != "link-sandbox-1" {
		t.Fatalf("link token = %q, %v", tok, err)
	}
	b := f.got["/link/token/create"]
	if b["client_id"] != "cid" || b["secret"] != "sec" || b["access_token"] != nil ||
		b["user"].(map[string]any)["client_user_id"] != "user-1" || b["products"].([]any)[0] != "transactions" {
		t.Fatalf("link body = %v", b)
	}
	if _, err := c.LinkToken(ctx, "user-1", "access-x"); err != nil {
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

func TestAccountsAndSyncTranslateToLedgerConventions(t *testing.T) {
	f, c := newFake(t)
	ctx := context.Background()
	f.answers["/accounts/get"] = file(t, "accounts_get.json")
	accs, err := c.Accounts(ctx, "access-1")
	if err != nil || accs.InstitutionName != "Example Credit Union" || len(accs.List) != 3 {
		t.Fatalf("accounts = %+v, %v", accs, err)
	}
	if a := accs.List[0]; a.ID != "acc-chq" || a.Currency != "CAD" || a.Mask != "0001" || a.Type != "depository" || a.Subtype != "checking" {
		t.Fatalf("account = %+v", a)
	}
	if accs.List[2].Currency != "" {
		t.Fatalf("crypto account currency = %q", accs.List[2].Currency)
	}

	f.answers["/transactions/sync"] = file(t, "transactions_sync.json")
	p, err := c.Sync(ctx, "access-1", "cursor-1")
	if err != nil {
		t.Fatal(err)
	}
	if b := f.got["/transactions/sync"]; b["cursor"] != "cursor-1" || b["access_token"] != "access-1" {
		t.Fatalf("sync body = %v", b)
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
	if _, err := c.Sync(ctx, "access-1", ""); err != nil || f.got["/transactions/sync"]["cursor"] != nil {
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
		if _, err := c.Sync(ctx, "access-1", ""); !errors.Is(err, want) {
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
	p, err := c.Sync(context.Background(), "access-1", "")
	if err != nil || len(p.Added) != 2 {
		t.Fatalf("sync = %+v, %v", p, err)
	}
	if _, deprecated := f.got["/transactions/sync"]["options"]; deprecated {
		t.Fatalf("the deprecated include_personal_finance_category option is sent: %v", f.got["/transactions/sync"])
	}
	a := p.Added[0]
	if a.MerchantName != "IGA" || a.MerchantEntityID != "ent-iga" || a.CategoryPrimary != "FOOD_AND_DRINK" ||
		a.CategoryDetailed != "FOOD_AND_DRINK_GROCERIES" || a.CategoryConfidence != "VERY_HIGH" || a.CategoryVersion != "v2" || a.Description != "IGA EXTRA MARCHE 8421 LAVAL QC" {
		t.Fatalf("added[0] = %+v", a)
	}
	if b := p.Added[1]; b.MerchantName != "" || b.CategoryPrimary != "" || b.CategoryConfidence != "" {
		t.Fatalf("added[1] = %+v", b)
	}
}
