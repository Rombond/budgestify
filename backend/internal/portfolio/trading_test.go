package portfolio_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/Rombond/budgestify/backend/internal/connector"
	"github.com/Rombond/budgestify/backend/internal/ledger"
	"github.com/Rombond/budgestify/backend/internal/money"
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
	secs, err := f.st.LedgerRead().SecuritiesBySymbol(ctx, "ann", "", "AMZN", "CAD")
	if err != nil || len(secs) != 1 {
		t.Fatal(secs, err)
	}
	sec := secs[0]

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

// A Connector labels a US share's price and cost CAD when both are in USD: 10 shares bought for 1000 USD and worth 900 are
// a loss of 10 %, not a gain on 1000 CAD. A price that is really in CAD leaves the cost in CAD.
func TestACostLabelledWithTheAccountsCurrencyIsReadInTheTradingOne(t *testing.T) {
	f := newFixture(t)
	prov := &listingPrices{pts: []portfolio.PricePoint{{Date: "2026-11-16", Price: "135", TradingPrice: "90", TradingCurrency: "USD"}}}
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
	snapshot := func(price string) {
		t.Helper()
		cost, err := money.New(100000, "CAD")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := p.ApplyHoldings(ctx, "ann", "conn", fed, []connector.Holding{{AccountID: "x", Ticker: "AMZN", Name: "Amazon",
			Type: "equity", Currency: "CAD", Quantity: "10", Price: price, PriceAsOf: "2026-11-16", CostBasis: &cost}}); err != nil {
			t.Fatal(err)
		}
	}
	check := func(when string, cost, gain int64, ret string) {
		t.Helper()
		v, err := p.AccountPortfolio(ctx, "ann", fed, "", "CAD")
		if err != nil || len(v.Positions) != 1 {
			t.Fatal(v, err)
		}
		x := v.Positions[0]
		if x.CostBasis.Minor() != cost || x.CostBasis.Currency().Code() != "CAD" || x.Gain == nil || x.Gain.Minor() != gain || *x.Return != ret || v.Gain.Minor() != gain {
			t.Errorf("%s: %+v, total gain %v", when, x, v.Gain)
		}
		d, err := p.HoldingDetail(ctx, "ann", x.Security.ID, "", "", "CAD")
		if err != nil || d.CostBasis.Minor() != cost || d.Gain.Minor() != gain || d.Incomplete {
			t.Errorf("%s, detail: %+v %v", when, d, err)
		}
	}
	snapshot("90.5") // the trading currency is not known yet: the refresh that finds it corrects the cost
	if err := p.RefreshPrices(ctx); err != nil {
		t.Fatal(err)
	}
	check("after the refresh", 150000, -15000, "-0.1")
	snapshot("90.5")
	check("after a later snapshot", 150000, -15000, "-0.1")
	snapshot("134.8")
	check("a price really in CAD", 100000, 35000, "0.35")
}

// listings is a provider whose Security moves from one listing to another in the same currency.
type listings struct {
	symbol, price string
	tentative     bool
	since         []string
}

func (*listings) Name() string { return "yahoo" }
func (l *listings) History(_ context.Context, sec portfolio.Security, since string) ([]portfolio.PricePoint, error) {
	l.since = append(l.since, since)
	*sec.Answer = portfolio.Answer{Symbol: l.symbol, Tentative: l.tentative}
	out := []portfolio.PricePoint{}
	for _, d := range []string{"2026-06-01", "2026-11-16", "2026-11-17"} {
		if d >= since {
			out = append(out, portfolio.PricePoint{Date: d, Price: l.price})
		}
	}
	return out, nil
}

// A homonym on the TSX answered at first (the ISIN search had failed), then the right listing in the same currency: its
// whole history replaces the other's.
func TestTwoListingsInOneCurrencyNeverJoin(t *testing.T) {
	f := newFixture(t)
	src := &listings{symbol: "ABC.TO", price: "10", tentative: true}
	p := portfolio.New(f.st, f.led, portfolio.Options{Prices: src, Now: func() time.Time { return f.now }})
	acc := f.account("ann", "", "Inv", ledger.Investment, ledger.TFSA, "CAD", 0)
	sec := f.security("ABC", "CAD", "stock")
	f.buy("ann", acc, sec.ID, "2026-05-01", "1", "10", 0)
	prices := func() (out []string) {
		list, err := p.PriceHistory(ctx, "ann", sec.ID, "", "")
		if err != nil {
			t.Fatal(err)
		}
		for _, x := range list {
			out = append(out, x.Price)
		}
		return out
	}
	refresh := func() {
		f.now = f.now.Add(7 * time.Hour)
		if err := p.RefreshPrices(ctx); err != nil {
			t.Fatal(err)
		}
	}
	refresh()
	src.symbol, src.price, src.tentative = "ABC.V", "4", false
	refresh()
	if got := prices(); !slices.Equal(got, []string{"4", "4", "4"}) {
		t.Fatalf("prices = %v", got)
	}
	src.since = nil
	refresh()
	if len(src.since) != 1 || src.since[0] < "2026-11-01" {
		t.Errorf("a known listing is fetched again from %v", src.since)
	}
	if got := prices(); len(got) != 3 {
		t.Errorf("prices = %v", got)
	}
}
