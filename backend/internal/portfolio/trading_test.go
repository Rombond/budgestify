package portfolio_test

import (
	"context"
	"testing"
	"time"

	"github.com/Rombond/budgestify/backend/internal/connector"
	"github.com/Rombond/budgestify/backend/internal/ledger"
	"github.com/Rombond/budgestify/backend/internal/portfolio"
	"github.com/Rombond/budgestify/backend/internal/store"
)

// listingPrices answers whatever points it holds, and records the Security it was asked about.
type listingPrices struct {
	pts   []portfolio.PricePoint
	asked []portfolio.Security
}

func (*listingPrices) Name() string { return "yahoo" }

func (p *listingPrices) History(_ context.Context, sec portfolio.Security, since string) ([]portfolio.PricePoint, error) {
	p.asked = append(p.asked, sec)
	var out []portfolio.PricePoint
	for _, x := range p.pts {
		if x.Date >= since {
			out = append(out, x)
		}
	}
	return out, nil
}

// ADR 0019 addendum: a US share a Connector reports in CAD. The provider's US listing sets the trading currency and
// drops the Connector Prices (no longer stored); when another listing answers later, the history of the first is
// dropped and fetched again over the whole window, so two listings never join on the chart or in the day change.
func TestTradingCurrencyReplacesConnectorPricesAndAListingChangeRefetches(t *testing.T) {
	f := newFixture(t)
	prov := &listingPrices{}
	p := portfolio.New(f.st, f.led, portfolio.Options{Prices: prov, Now: func() time.Time { return f.now }})
	fed := f.account("ann", "", "Demo Broker", ledger.Investment, ledger.NonRegistered, "CAD", 0)
	if err := f.st.InsertBankConnection(ctx, store.BankConnectionRow{ID: "conn", UserID: "ann", Provider: "fake", ItemID: "item",
		AccessToken: "x", InstitutionName: "Bank", Status: "ok", CreatedAt: 1, UpdatedAt: 1,
		Accounts: []store.BankAccountRow{{ExternalID: "x", Name: "Inv", Type: "investment", Currency: "CAD"}}}, 10); err != nil {
		t.Fatal(err)
	}
	if err := f.st.LedgerWrite(ctx, func(l store.Ledger) error {
		return l.MapBankAccounts(ctx, "conn", []store.BankAccountRow{{ExternalID: "x", AccountID: fed}}, 1)
	}); err != nil {
		t.Fatal(err)
	}
	snapshot := func(date string) {
		t.Helper()
		if _, err := p.ApplyHoldings(ctx, "ann", "conn", fed, []connector.Holding{{AccountID: "x", Ticker: "AMZN", Name: "Amazon",
			Type: "equity", Currency: "CAD", Quantity: "2", Price: "130.03", PriceAsOf: date}}); err != nil {
			t.Fatal(err)
		}
	}
	snapshot("2026-11-16")
	sec, err := f.st.LedgerRead().SecurityBySymbol(ctx, "AMZN", "CAD")
	if err != nil {
		t.Fatal(err)
	}

	prov.pts = []portfolio.PricePoint{
		{Date: "2026-11-16", Price: "207", TradingPrice: "150", TradingCurrency: "USD"},
		{Date: "2026-11-17", Price: "210", TradingPrice: "152", TradingCurrency: "USD"},
	}
	if err := p.RefreshPrices(ctx); err != nil {
		t.Fatal(err)
	}
	if prov.asked[0].RefPrice != "130.03" {
		t.Errorf("the provider was not given the Connector's Price: %+v", prov.asked[0])
	}
	l := f.st.LedgerRead()
	if got, _ := l.Security(ctx, sec.ID); got.TradingCurrency != "USD" {
		t.Fatalf("trading currency = %q", got.TradingCurrency)
	}
	ps, _ := l.Prices(ctx, sec.ID, "", "")
	if len(ps) != 2 || ps[0].Source != "yahoo" || ps[0].Price != "207" || ps[1].TradingPrice != "152" {
		t.Fatalf("prices = %+v (the Connector's Price must be gone)", ps)
	}

	// a later snapshot stores no Connector Price, but still dates the feed
	snapshot("2026-11-17") // before today: the feed keeps the snapshot's date
	if ps, _ := l.Prices(ctx, sec.ID, "", ""); len(ps) != 2 {
		t.Errorf("a Connector Price came back: %+v", ps)
	}
	if feed, err := l.Feed(ctx, fed); err != nil || feed.AsOf != "2026-11-17" {
		t.Errorf("feed = %+v %v", feed, err)
	}
	d, err := p.HoldingDetail(ctx, "ann", sec.ID, "", "", "CAD")
	if err != nil || d.Price == nil || d.Price.TradingPrice != "152" || d.PrevPrice == nil || d.PrevPrice.TradingPrice != "150" {
		t.Fatalf("detail = %+v %v", d, err)
	}

	// another listing answers, in the held currency: the first listing's history goes, and the next refresh
	// fetches the whole window again
	prov.pts = []portfolio.PricePoint{{Date: "2026-11-01", Price: "40"}, {Date: "2026-11-17", Price: "41"}}
	f.now = f.now.Add(2 * 24 * time.Hour)
	if err := p.RefreshPrices(ctx); err != nil {
		t.Fatal(err)
	}
	if got, _ := l.Security(ctx, sec.ID); got.TradingCurrency != "" {
		t.Fatalf("trading currency = %q", got.TradingCurrency)
	}
	if ps, _ := l.Prices(ctx, sec.ID, "", ""); len(ps) != 1 || ps[0].Price != "41" || ps[0].TradingPrice != "" {
		t.Fatalf("prices = %+v, want only the new listing's", ps)
	}
	if done, _ := l.PriceBackfilled(ctx, sec.ID, "yahoo"); done {
		t.Error("still marked backfilled: the new listing's history would never be fetched")
	}
	f.now = f.now.Add(2 * 24 * time.Hour)
	if err := p.RefreshPrices(ctx); err != nil {
		t.Fatal(err)
	}
	if ps, _ := l.Prices(ctx, sec.ID, "", ""); len(ps) != 2 {
		t.Errorf("the whole window was not fetched again: %+v", ps)
	}
}
