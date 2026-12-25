package portfolio_test

import (
	"testing"
	"time"

	"github.com/Rombond/budgestify/backend/internal/connector"
	"github.com/Rombond/budgestify/backend/internal/ledger"
	"github.com/Rombond/budgestify/backend/internal/portfolio"
	"github.com/Rombond/budgestify/backend/internal/store"
)

// Operations tell the whole past: each day is replayed at its own Prices, and a long period is spaced out.
func TestGainHistoryReplaysOperations(t *testing.T) {
	f := newFixture(t)
	inv := f.account("ann", "", "Inv", ledger.Investment, ledger.TFSA, "CAD", 0)
	other := f.account("ann", "", "Other", ledger.Investment, ledger.TFSA, "CAD", 0)
	vfv := f.security("VFV", "CAD", "etf")
	f.buy("ann", inv, vfv.ID, "2026-11-10", "10", "100", 0)
	f.buy("ann", other, vfv.ID, "2026-11-12", "10", "80", 0)
	h, err := f.p.GainHistory(ctx, "ann", "", inv, "", "CAD")
	if err != nil || len(h) != 9 || h[0].Date != "2026-11-10" || h[8].Date != "2026-11-18" {
		t.Fatalf("%+v %v", h, err)
	}
	eq(t, "bought at its price", h[0].Gain, 0, "CAD")
	all, err := f.p.GainHistory(ctx, "ann", "", "", "2026-11-12", "CAD")
	if err != nil || len(all) != 7 {
		t.Fatalf("%+v %v", all, err)
	}
	p, err := f.p.Portfolio(ctx, "ann", "", "", "CAD")
	if err != nil {
		t.Fatal(err)
	}
	last := all[len(all)-1]
	eq(t, "today, as the Portfolio says", last.Gain, p.Gain.Minor(), "CAD")
	eq(t, "cost of both Accounts", last.Cost, 180000, "CAD")

	f.buy("ann", inv, vfv.ID, "2020-01-02", "1", "50", 0)
	if h, err = f.p.GainHistory(ctx, "ann", "", inv, "", "CAD"); err != nil || len(h) > portfolio.MaxGainPoints || len(h) < 60 || h[len(h)-1].Date != "2026-11-18" {
		t.Fatalf("%d points, %v", len(h), err)
	}
	if _, err := f.p.GainHistory(ctx, "bob", "", inv, "", "CAD"); err == nil {
		t.Error("someone else's Account was read")
	}
	if _, err := f.p.GainHistory(ctx, "ann", "", "", "2026-11-19", "CAD"); err == nil {
		t.Error("a day to come was accepted")
	}
}

// A fed Account has the days stored with their cost, whatever it holds since; a day stored before the cost was has no point.
func TestGainHistoryOfAFedAccountOnlyHasTheStoredDays(t *testing.T) {
	f := newFixture(t)
	fed := f.account("ann", "", "Inv", ledger.Investment, ledger.TFSA, "CAD", 0)
	f.now = time.Date(2026, 11, 14, 15, 0, 0, 0, time.UTC)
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
	hold := func(price string) {
		cost := amt(t, 100000, "CAD")
		if _, err := f.p.ApplyHoldings(ctx, "ann", "conn", fed, []connector.Holding{{AccountID: "x", Ticker: "XEQT", Name: "XEQT",
			Type: "etf", Currency: "CAD", Quantity: "100", Price: price, PriceAsOf: f.now.Format(time.DateOnly), CostBasis: &cost}}); err != nil {
			t.Fatal(err)
		}
	}
	hold("9")
	if err := f.st.LedgerWrite(ctx, func(l store.Ledger) error { // as the server did before it kept the cost
		return l.PutAccountValue(ctx, store.AccountValueRow{AccountID: fed, Date: "2026-11-14", Currency: "CAD", Minor: 90000, CreatedAt: 1})
	}); err != nil {
		t.Fatal(err)
	}
	f.now = f.now.AddDate(0, 0, 1)
	hold("8")
	if err := f.p.Snapshot(ctx); err != nil {
		t.Fatal(err)
	}
	f.now = f.now.AddDate(0, 0, 2) // the 16th was missed
	hold("12")
	h, err := f.p.GainHistory(ctx, "ann", "", "", "2026-11-01", "CAD")
	if err != nil || len(h) != 3 {
		t.Fatalf("%+v %v", h, err)
	}
	for i, w := range []struct {
		date, ret string
		gain      int64
	}{{"2026-11-15", "-0.2", -20000}, {"2026-11-16", "-0.2", -20000}, {"2026-11-17", "0.2", 20000}} {
		if h[i].Date != w.date || h[i].Return == nil || *h[i].Return != w.ret {
			t.Errorf("point %d = %+v", i, h[i])
		}
		eq(t, w.date, h[i].Gain, w.gain, "CAD")
	}
}
