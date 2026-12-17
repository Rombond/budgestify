package portfolio_test

import (
	"errors"
	"testing"
	"time"

	"github.com/Rombond/budgestify/backend/internal/connector"
	"github.com/Rombond/budgestify/backend/internal/ledger"
	"github.com/Rombond/budgestify/backend/internal/portfolio"
	"github.com/Rombond/budgestify/backend/internal/store"
)

func TestHoldingDetailTotalsAcrossAccounts(t *testing.T) {
	f := newFixture(t)
	a1 := f.account("ann", "", "Broker", ledger.Investment, ledger.NonRegistered, "CAD", 0)
	a2 := f.account("ann", "", "Other", ledger.Investment, ledger.NonRegistered, "CAD", 0)
	aapl := f.security("AAPL", "USD", "stock")
	msft := f.security("MSFT", "USD", "stock")
	f.buy("ann", a1, aapl.ID, "2026-10-01", "10", "100", 0)
	f.buy("ann", a2, aapl.ID, "2026-10-02", "5", "130", 0)
	f.buy("ann", a1, msft.ID, "2026-10-03", "1", "100", 0)
	f.prices.Set("AAPL", "2026-11-16", "140")
	f.prices.Set("AAPL", "2026-11-17", "150")
	f.prices.Set("MSFT", "2026-11-17", "100")
	if err := f.p.RefreshPrices(ctx); err != nil {
		t.Fatal(err)
	}

	d, err := f.p.HoldingDetail(ctx, "ann", aapl.ID, "", "", "CAD")
	if err != nil {
		t.Fatal(err)
	}
	if d.Quantity != "15" || len(d.Accounts) != 2 || d.Price == nil || d.Price.Price != "150" || d.Price.Date != "2026-11-17" {
		t.Fatalf("detail = %+v", d)
	}
	// cost 10x100 + 5x130 = 1650.00; value 15x150 = 2250.00; average cost 110
	eq(t, "cost", d.CostBasis, 165000, "USD")
	eq(t, "value", *d.Value, 225000, "USD")
	eq(t, "gain", *d.Gain, 60000, "USD")
	if d.AverageCost == nil || *d.AverageCost != "110" {
		t.Errorf("average cost = %v", d.AverageCost)
	}
	if d.Return == nil || *d.Return != "0.3636" {
		t.Errorf("return = %v", d.Return)
	}
	// day change: 15 x (150 - 140)
	if d.DayChange == nil || d.DayChangeRatio == nil || d.DayChange.Minor() != 15000 || *d.DayChangeRatio != "0.0714" {
		t.Errorf("day change = %v %v", d.DayChange, d.DayChangeRatio)
	}
	eq(t, "value in CAD", *d.ValueRef, 303750, "CAD") // 2250 x 1.35
	// weight: 3037.50 of (3037.50 + 135.00)
	if d.Weight == nil || *d.Weight != "0.9574" {
		t.Errorf("weight = %v", d.Weight)
	}
	if len(d.Operations) != 2 {
		t.Errorf("operations = %d", len(d.Operations))
	}
	if d.PriceProvider != "fake" || !d.PricesBackfilled {
		t.Errorf("provider %q backfilled %v", d.PriceProvider, d.PricesBackfilled)
	}

	one, err := f.p.HoldingDetail(ctx, "ann", aapl.ID, a2, "", "")
	if err != nil || one.Quantity != "5" || len(one.Accounts) != 1 || *one.Weight != "1" {
		t.Errorf("one account: %+v %v", one, err)
	}
	if _, err := f.p.HoldingDetail(ctx, "bob", aapl.ID, "", "", "CAD"); !errors.Is(err, ledger.ErrNotFound) {
		t.Errorf("another user: %v", err)
	}
	if _, err := f.p.HoldingDetail(ctx, "ann", aapl.ID, "nope", "", ""); !errors.Is(err, ledger.ErrNotFound) {
		t.Errorf("unknown account: %v", err)
	}
}

func TestEnsureHistoryBackfillsOnceBeyondAConnectorPrice(t *testing.T) {
	f := newFixture(t)
	acc := f.account("ann", "", "Broker", ledger.Investment, ledger.NonRegistered, "CAD", 0)
	sec := f.security("AAPL", "USD", "stock")
	f.buy("ann", acc, sec.ID, "2026-10-01", "1", "100", 0)
	// a Connector snapshot Price is already stored: the refresh alone would only ask for the days after it
	f.prices.Set("AAPL", "2025-01-02", "90")
	f.prices.Set("AAPL", "2026-11-10", "120")

	st, prov, err := f.p.EnsureHistory(ctx, "ann", sec.ID)
	if err != nil || st != portfolio.BackfillReady || prov != "fake" {
		t.Fatalf("%q %q %v", st, prov, err)
	}
	ps, _ := f.p.PriceHistory(ctx, "ann", sec.ID, "", "")
	if len(ps) != 2 {
		t.Fatalf("prices = %+v", ps)
	}
	n := len(f.prices.Calls)
	if st, _, _ := f.p.EnsureHistory(ctx, "ann", sec.ID); st != portfolio.BackfillReady || len(f.prices.Calls) != n {
		t.Errorf("second call fetched again (%d calls, status %q)", len(f.prices.Calls), st)
	}
	if _, _, err := f.p.EnsureHistory(ctx, "bob", sec.ID); !errors.Is(err, ledger.ErrNotFound) {
		t.Errorf("another user: %v", err)
	}

	// a failing provider: unavailable, and the backoff stops a second request
	other := f.security("MSFT", "USD", "stock")
	f.buy("ann", acc, other.ID, "2026-10-01", "1", "100", 0)
	f.prices.Fail = errors.New("offline")
	if st, _, _ := f.p.EnsureHistory(ctx, "ann", other.ID); st != portfolio.BackfillUnavailable {
		t.Errorf("status = %q", st)
	}
	n = len(f.prices.Calls)
	_, _, _ = f.p.EnsureHistory(ctx, "ann", other.ID)
	if len(f.prices.Calls) != n {
		t.Error("asked the provider again during the backoff")
	}
}

// A Position with no known cost (a Connector's) counts in the quantity and value, never in the average cost.
func TestHoldingAverageCostOnlyOverPositionsWithACost(t *testing.T) {
	f := newFixture(t)
	ops := f.account("ann", "", "Broker", ledger.Investment, ledger.NonRegistered, "USD", 0)
	fed := f.account("ann", "", "Bank", ledger.Investment, ledger.NonRegistered, "USD", 0)
	aapl := f.security("AAPL", "USD", "stock")
	f.buy("ann", ops, aapl.ID, "2026-10-01", "10", "100", 0)
	if err := f.st.InsertBankConnection(ctx, store.BankConnectionRow{ID: "conn", UserID: "ann", Provider: "fake", ItemID: "item",
		AccessToken: "x", InstitutionName: "Bank", Status: "ok", CreatedAt: 1, UpdatedAt: 1,
		Accounts: []store.BankAccountRow{{ExternalID: "x", Name: "Inv", Type: "investment", Currency: "USD"}}}, 10); err != nil {
		t.Fatal(err)
	}
	if err := f.st.LedgerWrite(ctx, func(l store.Ledger) error {
		return l.MapBankAccounts(ctx, "conn", []store.BankAccountRow{{ExternalID: "x", AccountID: fed}}, 1)
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.p.ApplyHoldings(ctx, "ann", "conn", fed, []connector.Holding{{AccountID: "x", Ticker: "AAPL", Name: "Apple",
		Type: "equity", Currency: "USD", Quantity: "30", Price: "150", PriceAsOf: "2026-11-17"}}); err != nil {
		t.Fatal(err)
	}
	f.prices.Set("AAPL", "2026-11-16", "140")
	f.prices.Set("AAPL", "2026-11-17", "150")
	if err := f.p.RefreshPrices(ctx); err != nil {
		t.Fatal(err)
	}
	d, err := f.p.HoldingDetail(ctx, "ann", aapl.ID, "", "", "USD")
	if err != nil {
		t.Fatal(err)
	}
	if d.Quantity != "40" || !d.CostUnknown {
		t.Fatalf("detail = %+v", d)
	}
	eq(t, "cost", d.CostBasis, 100000, "USD")
	if d.AverageCost == nil || *d.AverageCost != "100" {
		t.Errorf("average cost = %v, want 1000 / 10", d.AverageCost)
	}
	// the day change covers all 40 units: 40 x (150 - 140)
	if d.DayChange == nil || d.DayChange.Minor() != 40000 {
		t.Errorf("day change = %v", d.DayChange)
	}
}

// Past Positions of a fed Account are not kept: the value stored each day is what the history shows, even once the bank
// reports other quantities. The cash next to it always follows the ledger.
func TestNetWorthHistoryKeepsTheStoredValueOfAFedAccount(t *testing.T) {
	f := newFixture(t)
	fed := f.account("ann", "", "Inv", ledger.Investment, ledger.TFSA, "CAD", 0)
	f.now = time.Date(2026, 11, 16, 15, 0, 0, 0, time.UTC)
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
	hold := func(day, qty string) {
		if _, err := f.p.ApplyHoldings(ctx, "ann", "conn", fed, []connector.Holding{{AccountID: "x", Ticker: "XEQT", Name: "XEQT",
			Type: "etf", Currency: "CAD", Quantity: qty, Price: "10", PriceAsOf: day}}); err != nil {
			t.Fatal(err)
		}
		if err := f.p.Snapshot(ctx); err != nil {
			t.Fatal(err)
		}
	}
	hold("2026-11-16", "30")
	f.now = f.now.AddDate(0, 0, 1)
	hold("2026-11-17", "50")
	f.account("ann", "", "Found later", ledger.Checking, "", "CAD", 7000)
	h, err := f.p.NetWorthHistory(ctx, "ann", "", "2026-11-16", "", "day", "CAD")
	if err != nil || len(h) != 2 {
		t.Fatalf("%+v %v", h, err)
	}
	eq(t, "the day before", h[0].Total, 30000+7000, "CAD")
	eq(t, "today", h[1].Total, 50000+7000, "CAD")
}

func TestContributionRoomProposesWhatTheLedgerKnows(t *testing.T) {
	f := newFixture(t)
	chq, tfsa := f.account("ann", "", "Chequing", ledger.Checking, "", "CAD", 0), f.account("ann", "", "TFSA", ledger.Investment, ledger.TFSA, "CAD", 0)
	move := func(day string, minor int64) {
		if _, err := f.led.Transfer(ctx, "ann", ledger.TransferInput{FromAccountID: chq, ToAccountID: tfsa, Amount: amt(t, minor, "CAD"), Date: ledger.Date(day)}); err != nil {
			t.Fatal(err)
		}
	}
	move("2026-03-01", 150000)
	move("2026-04-01", 50000)
	contribute := func(day string, minor int64) {
		a := amt(t, minor, "CAD")
		if _, err := f.p.RecordOperation(ctx, "ann", tfsa, portfolio.OperationInput{Kind: portfolio.Contribution, Date: day, Amount: &a}); err != nil {
			t.Fatal(err)
		}
	}
	status := func() portfolio.RoomStatus {
		all, err := f.p.ContributionRoom(ctx, "ann", 2026)
		if err != nil {
			t.Fatal(err)
		}
		return all[0]
	}
	contribute("2026-04-03", 50000) // the second one, recorded two days later
	if s := status(); len(s.ToConfirm) != 1 || s.ToConfirm[0].Date != "2026-03-01" || s.Used.Minor() != 50000 || s.WithToConfirm.Minor() != 200000 {
		t.Fatalf("status = %+v", s)
	}
	contribute("2026-03-01", 150000)
	if s := status(); len(s.ToConfirm) != 0 || s.Used.Minor() != 200000 || s.WithToConfirm != nil {
		t.Errorf("once confirmed = %+v", s)
	}
}

// Unlinking a bank, or linking it again after a Plaid failure, must not erase the past of an investment Account:
// the value stored each day is still its history (issue #147).
func TestNetWorthHistoryKeepsStoredValuesAcrossUnlinkAndRelink(t *testing.T) {
	f := newFixture(t)
	fed := f.account("ann", "", "Inv", ledger.Investment, ledger.TFSA, "CAD", 0)
	at := func(day string) {
		d, err := time.Parse(time.DateOnly, day)
		if err != nil {
			t.Fatal(err)
		}
		f.now = time.Date(d.Year(), d.Month(), d.Day(), 12, 0, 0, 0, time.UTC)
	}
	link := func(connID string) {
		if err := f.st.InsertBankConnection(ctx, store.BankConnectionRow{ID: connID, UserID: "ann", Provider: "fake", ItemID: connID + "-item",
			AccessToken: "x", InstitutionName: "Bank", Status: "ok", CreatedAt: 1, UpdatedAt: 1,
			Accounts: []store.BankAccountRow{{ExternalID: "x", Name: "Inv", Type: "investment", Currency: "CAD"}}}, 10); err != nil {
			t.Fatal(err)
		}
		if err := f.st.LedgerWrite(ctx, func(l store.Ledger) error {
			return l.MapBankAccounts(ctx, connID, []store.BankAccountRow{{ExternalID: "x", AccountID: fed}}, 1)
		}); err != nil {
			t.Fatal(err)
		}
	}
	feed := func(connID, day string) {
		at(day)
		if _, err := f.p.ApplyHoldings(ctx, "ann", connID, fed, []connector.Holding{{AccountID: "x", Ticker: "XEQT",
			Name: "XEQT", Type: "etf", Currency: "CAD", Quantity: "100", Price: "10", PriceAsOf: day}}); err != nil {
			t.Fatal(err)
		}
		if err := f.p.Snapshot(ctx); err != nil {
			t.Fatal(err)
		}
	}
	read := func() []portfolio.NetWorth {
		h, err := f.p.NetWorthHistory(ctx, "ann", "", "2026-11-13", "", "day", "CAD")
		if err != nil || len(h) != 4 {
			t.Fatalf("%+v %v", h, err)
		}
		return h
	}
	wanted := []int64{100000, 100000, 100000} // 100 x 10.00 on each of the three fed days

	link("conn1")
	feed("conn1", "2026-11-13")
	feed("conn1", "2026-11-14")
	feed("conn1", "2026-11-15")
	at("2026-11-16") // today, after the fed days

	h := read()
	for i, w := range wanted {
		eq(t, "fed "+h[i].Date, h[i].Investments, w, "CAD")
	}

	// the bank is unlinked: the stored values still show for the days before today
	if err := f.p.ReleaseAccount(ctx, fed); err != nil {
		t.Fatal(err)
	}
	h = read()
	for i, w := range wanted {
		eq(t, "unlinked "+h[i].Date, h[i].Investments, w, "CAD")
	}

	// linked again with a second connection: the days before the new feed keep their stored value
	link("conn2")
	feed("conn2", "2026-11-16")
	h = read()
	for i, w := range []int64{100000, 100000, 100000, 100000} {
		eq(t, "relinked "+h[i].Date, h[i].Investments, w, "CAD")
	}
}

// A day the server was off, between two that have a stored value, takes the earlier one rather than 0, whatever the
// range asked for; after the last stored value of an unlinked Account, its Operations count again (issue #147).
func TestNetWorthHistoryFillsAMissingDayFromTheLatestStored(t *testing.T) {
	f := newFixture(t)
	fed := f.account("ann", "", "Inv", ledger.Investment, ledger.TFSA, "CAD", 0)
	at := func(day string) {
		d, err := time.Parse(time.DateOnly, day)
		if err != nil {
			t.Fatal(err)
		}
		f.now = time.Date(d.Year(), d.Month(), d.Day(), 12, 0, 0, 0, time.UTC)
	}
	link := func(connID string) {
		if err := f.st.InsertBankConnection(ctx, store.BankConnectionRow{ID: connID, UserID: "ann", Provider: "fake", ItemID: connID + "-item",
			AccessToken: "x", InstitutionName: "Bank", Status: "ok", CreatedAt: 1, UpdatedAt: 1,
			Accounts: []store.BankAccountRow{{ExternalID: "x", Name: "Inv", Type: "investment", Currency: "CAD"}}}, 10); err != nil {
			t.Fatal(err)
		}
		if err := f.st.LedgerWrite(ctx, func(l store.Ledger) error {
			return l.MapBankAccounts(ctx, connID, []store.BankAccountRow{{ExternalID: "x", AccountID: fed}}, 1)
		}); err != nil {
			t.Fatal(err)
		}
	}
	feed := func(connID, day string) {
		at(day)
		if _, err := f.p.ApplyHoldings(ctx, "ann", connID, fed, []connector.Holding{{AccountID: "x", Ticker: "XEQT",
			Name: "XEQT", Type: "etf", Currency: "CAD", Quantity: "100", Price: "10", PriceAsOf: day}}); err != nil {
			t.Fatal(err)
		}
		if err := f.p.Snapshot(ctx); err != nil {
			t.Fatal(err)
		}
	}

	link("gapconn")
	feed("gapconn", "2026-11-13")
	feed("gapconn", "2026-11-15") // 11-14 was missed
	at("2026-11-18")

	if err := f.p.ReleaseAccount(ctx, fed); err != nil {
		t.Fatal(err)
	}
	f.buy("ann", fed, f.security("VFV", "CAD", "etf").ID, "2026-11-16", "5", "10", 0)

	h, err := f.p.NetWorthHistory(ctx, "ann", "", "2026-11-13", "", "day", "CAD")
	if err != nil || len(h) != 6 {
		t.Fatalf("%+v %v", h, err)
	}
	for i, w := range []int64{100000, 100000, 100000} {
		eq(t, "gap "+h[i].Date, h[i].Investments, w, "CAD")
	}
	for _, n := range h[3:] {
		if n.Investments != h[5].Investments {
			t.Errorf("%s = %v, want the Operations as today: %v", n.Date, n.Investments, h[5].Investments)
		}
	}
	// a range that is only the missing day
	h, err = f.p.NetWorthHistory(ctx, "ann", "", "2026-11-14", "2026-11-14", "day", "CAD")
	if err != nil || len(h) != 1 {
		t.Fatalf("%+v %v", h, err)
	}
	eq(t, "gap alone", h[0].Investments, 100000, "CAD")
}
