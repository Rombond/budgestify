package portfolio_test

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/Rombond/budgestify/backend/internal/ledger"
	"github.com/Rombond/budgestify/backend/internal/money"
	"github.com/Rombond/budgestify/backend/internal/portfolio"
	"github.com/Rombond/budgestify/backend/internal/store"
)

var ctx = context.Background()

type fixture struct {
	t      *testing.T
	st     *store.Store
	led    *ledger.Service
	p      *portfolio.Service
	prices *portfolio.FakePrices
	now    time.Time
}

// newFixture is a portfolio on a real temp SQLite store with users ann, bob and cid, "today" = 2026-11-18, and a
// stored USD->CAD rate of 1.35 on that day (1.30 on 2026-06-30).
func newFixture(t *testing.T) *fixture {
	t.Helper()
	st, err := store.Open(ctx, "sqlite:"+filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	f := &fixture{t: t, st: st, now: time.Date(2026, 11, 18, 12, 0, 0, 0, time.UTC), prices: portfolio.NewFakePrices()}
	for _, login := range []string{"ann", "bob", "cid"} {
		if _, err := st.CreateUser(ctx, store.NewUser{User: store.User{ID: login, Login: login, DisplayName: login,
			Locale: "en", CreatedAt: 1, UpdatedAt: 1}, SkipInvitation: true, OnCreate: ledger.SeedPersonalCategories}); err != nil {
			t.Fatal(err)
		}
	}
	now := func() time.Time { return f.now }
	f.led = ledger.New(st, ledger.Options{Now: now})
	f.p = portfolio.New(st, f.led, portfolio.Options{Prices: f.prices, Now: now})
	f.prices.Now = now
	if err := st.PutFXRates(ctx, []store.FXRateRow{
		{Date: "2026-11-18", From: "USD", To: "CAD", Rate: "1.35", Source: "boc"},
		{Date: "2026-06-30", From: "USD", To: "CAD", Rate: "1.30", Source: "boc"}}); err != nil {
		t.Fatal(err)
	}
	return f
}

func amt(t *testing.T, minor int64, cur string) money.Amount {
	t.Helper()
	a, err := money.New(minor, cur)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func (f *fixture) account(owner, hh, name string, typ ledger.AccountType, sub ledger.InvestmentSubtype, cur string, opening int64) string {
	f.t.Helper()
	a, err := f.led.CreateAccount(ctx, owner, ledger.AccountInput{HouseholdID: hh, Name: name, Type: typ, InvestmentSubtype: sub,
		Currency: cur, OpeningBalance: amt(f.t, opening, cur)})
	if err != nil {
		f.t.Fatal(err)
	}
	return a.ID
}

func (f *fixture) security(symbol, cur, kind string) portfolio.Security {
	f.t.Helper()
	s, err := f.p.CreateSecurity(ctx, "ann", portfolio.SecurityInput{Symbol: symbol, Name: symbol + " Inc", Currency: cur, Kind: kind})
	if err != nil {
		f.t.Fatal(err)
	}
	return s
}

func (f *fixture) buy(actor, acc, sec, date, qty, price string, fees int64) portfolio.Operation {
	f.t.Helper()
	return f.trade(actor, portfolio.Buy, acc, sec, date, qty, price, fees)
}

func (f *fixture) trade(actor string, kind portfolio.OpKind, acc, sec, date, qty, price string, fees int64) portfolio.Operation {
	f.t.Helper()
	cur := "USD"
	in := portfolio.OperationInput{Kind: kind, Date: date, SecurityID: sec, Quantity: qty, Price: price}
	if fees > 0 {
		fa := amt(f.t, fees, cur)
		in.Fees = &fa
	}
	o, err := f.p.RecordOperation(ctx, actor, acc, in)
	if err != nil {
		f.t.Fatal(err)
	}
	return o
}

func eq(t *testing.T, what string, got money.Amount, minor int64, cur string) {
	t.Helper()
	if got.Minor() != minor || got.Currency().Code() != cur {
		t.Errorf("%s = %s, want %d %s", what, got, minor, cur)
	}
}

// --- Replay: average cost

func TestReplayAverageCost(t *testing.T) {
	day := 0
	op := func(kind portfolio.OpKind, qty string, amount, fees int64) portfolio.Operation {
		day++
		return portfolio.Operation{ID: string(kind), SecurityID: "s", Kind: kind, Date: fmt.Sprintf("2026-01-%02d", day), Quantity: qty, Amount: amt(t, amount, "USD"), Fees: amt(t, fees, "USD")}
	}
	hs, err := portfolio.Replay([]portfolio.Operation{
		op(portfolio.Buy, "10", 100000, 500), // 10 x 1000.00 + 5.00 fee: basis 1005.00 -> 100500
		op(portfolio.Buy, "10", 120000, 0),   // basis 220500, 20 held
		op(portfolio.Sell, "5", 65000, 200),  // removes 5/20 of 220500 = 55125; realised 65000-200-55125 = 9675
		op(portfolio.Dividend, "", 1000, 0),  // no effect on the position
		op(portfolio.Split, "2", 0, 0),       // 15 -> 30 units, same basis
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(hs) != 1 || hs[0].Quantity.String() != "30" {
		t.Fatalf("holdings = %+v", hs)
	}
	eq(t, "basis", hs[0].CostBasis, 165375, "USD")
	eq(t, "realised", hs[0].Realized, 9675, "USD")
}

func TestReplaySellingAllClosesThePosition(t *testing.T) {
	buy := portfolio.Operation{SecurityID: "s", Kind: portfolio.Buy, Quantity: "3", Amount: amt(t, 1001, "USD"), Fees: amt(t, 0, "USD")}
	sell := portfolio.Operation{SecurityID: "s", Kind: portfolio.Sell, Quantity: "3", Amount: amt(t, 1500, "USD"), Fees: amt(t, 0, "USD")}
	hs, err := portfolio.Replay([]portfolio.Operation{buy, sell})
	if err != nil {
		t.Fatal(err)
	}
	if !hs[0].Quantity.IsZero() {
		t.Errorf("quantity = %s", hs[0].Quantity)
	}
	eq(t, "basis", hs[0].CostBasis, 0, "USD")
	eq(t, "realised", hs[0].Realized, 499, "USD")
}

func TestReplayRefusesOversell(t *testing.T) {
	buy := portfolio.Operation{SecurityID: "s", Kind: portfolio.Buy, Quantity: "1", Amount: amt(t, 100, "USD"), Fees: amt(t, 0, "USD")}
	sell := portfolio.Operation{SecurityID: "s", Kind: portfolio.Sell, Quantity: "1.5", Amount: amt(t, 100, "USD"), Fees: amt(t, 0, "USD")}
	if _, err := portfolio.Replay([]portfolio.Operation{buy, sell}); !errors.Is(err, portfolio.ErrOversell) {
		t.Fatalf("err = %v", err)
	}
}

// --- Positions and valuation

func TestValuationConvertsAtTheRateOfTheDay(t *testing.T) {
	f := newFixture(t)
	acc := f.account("ann", "", "Broker", ledger.Investment, ledger.NonRegistered, "CAD", 0)
	aapl := f.security("aapl", "USD", "stock")
	f.buy("ann", acc, aapl.ID, "2026-06-30", "10", "100.00", 500)
	f.prices.Set("AAPL", "2026-11-17", "150.00") // latest on or before today, the 18th has none
	f.prices.Set("AAPL", "2026-06-30", "100.00")
	if err := f.p.RefreshPrices(ctx); err != nil {
		t.Fatal(err)
	}

	v, err := f.p.AccountPortfolio(ctx, "ann", acc, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if v.Currency != "CAD" || len(v.Positions) != 1 || v.Incomplete != 0 {
		t.Fatalf("valuation = %+v", v)
	}
	p := v.Positions[0]
	if p.Quantity != "10" || p.Price.Date != "2026-11-17" || p.Price.Price != "150.00" {
		t.Errorf("position = %+v price %+v", p, p.Price)
	}
	eq(t, "cost basis USD", p.CostBasis, 100500, "USD") // 1000.00 + 5.00 fee
	eq(t, "value USD", *p.Value, 150000, "USD")
	eq(t, "gain USD", *p.Gain, 49500, "USD")
	if *p.Return != "0.4925" {
		t.Errorf("return = %s", *p.Return)
	}
	eq(t, "value CAD", *p.ValueRef, 202500, "CAD") // 1500.00 x 1.35
	eq(t, "gain CAD", *p.GainRef, 66825, "CAD")    // 202500 - round(100500 x 1.35 = 135675)
	eq(t, "total value", v.Value, 202500, "CAD")
	eq(t, "total cost", v.Cost, 135675, "CAD")

	// in the past: only the Operations up to the date, priced at that day with that day's rate
	past, err := f.p.AccountPortfolio(ctx, "ann", acc, "2026-06-30", "")
	if err != nil {
		t.Fatal(err)
	}
	eq(t, "value on 2026-06-30", past.Value, 130000, "CAD") // 1000.00 x 1.30
	before, err := f.p.AccountPortfolio(ctx, "ann", acc, "2026-06-29", "")
	if err != nil || len(before.Positions) != 0 {
		t.Fatalf("before the buy: %+v %v", before, err)
	}
}

func TestValuationFallsBackToTheLatestTradeAndFlagsMissingRates(t *testing.T) {
	f := newFixture(t)
	acc := f.account("ann", "", "Broker", ledger.Investment, ledger.NonRegistered, "CAD", 0)
	fund := f.security("fund1", "USD", "fund") // no provider price: the buy's price is used
	f.buy("ann", acc, fund.ID, "2026-11-01", "2", "50.25", 0)
	v, err := f.p.AccountPortfolio(ctx, "ann", acc, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if v.Positions[0].Price.Source != portfolio.SourceOperation {
		t.Errorf("source = %s", v.Positions[0].Price.Source)
	}
	eq(t, "value", *v.Positions[0].Value, 10050, "USD")

	// a currency without any rate: valued in its own currency, left out of the totals
	jpy := f.security("7203", "JPY", "stock")
	if _, err := f.p.RecordOperation(ctx, "ann", acc, portfolio.OperationInput{Kind: portfolio.Buy, Date: "2026-11-02",
		SecurityID: jpy.ID, Quantity: "100", Price: "2500"}); err != nil {
		t.Fatal(err)
	}
	v, _ = f.p.AccountPortfolio(ctx, "ann", acc, "", "")
	if v.Incomplete != 1 {
		t.Errorf("incomplete = %d", v.Incomplete)
	}
	eq(t, "total ignores the JPY position", v.Value, 13568, "CAD") // 100.50 USD x 1.35 = 135.675, half to even
}

// --- Operations

func TestOperationsRecomputePositionsAndRefuseOversell(t *testing.T) {
	f := newFixture(t)
	acc := f.account("ann", "", "Broker", ledger.Investment, ledger.NonRegistered, "CAD", 0)
	s := f.security("VTI", "USD", "etf")
	b := f.buy("ann", acc, s.ID, "2026-01-05", "10", "200", 0)
	f.trade("ann", portfolio.Sell, acc, s.ID, "2026-02-05", "4", "210", 0)

	// editing the buy down to 3 units would leave the sale uncovered
	if _, err := f.p.UpdateOperation(ctx, "ann", acc, b.ID, portfolio.OperationInput{Kind: portfolio.Buy, Date: "2026-01-05",
		SecurityID: s.ID, Quantity: "3", Price: "200"}); !errors.Is(err, portfolio.ErrOversell) || !errors.Is(err, ledger.ErrConflict) {
		t.Fatalf("update: %v", err)
	}
	if err := f.p.DeleteOperation(ctx, "ann", acc, b.ID); !errors.Is(err, ledger.ErrConflict) {
		t.Fatalf("delete: %v", err)
	}
	v, _ := f.p.AccountPortfolio(ctx, "ann", acc, "", "")
	if v.Positions[0].Quantity != "6" {
		t.Errorf("quantity after refusals = %s", v.Positions[0].Quantity)
	}
	ops, err := f.p.Operations(ctx, "ann", acc, portfolio.OperationQuery{})
	if err != nil || len(ops) != 2 || ops[0].Amount.Minor() != 200000 {
		t.Fatalf("ops = %+v %v", ops, err)
	}
}

func TestOperationValidation(t *testing.T) {
	f := newFixture(t)
	acc := f.account("ann", "", "Broker", ledger.Investment, ledger.TFSA, "CAD", 0)
	chq := f.account("ann", "", "Chequing", ledger.Checking, "", "CAD", 0)
	s := f.security("VTI", "USD", "etf")
	cad := amt(t, 100, "CAD")
	cases := map[string]struct {
		acc string
		in  portfolio.OperationInput
		is  error
	}{
		"buy without price":         {acc, portfolio.OperationInput{Kind: portfolio.Buy, Date: "2026-01-05", SecurityID: s.ID, Quantity: "1"}, ledger.ErrInvalid},
		"buy without security":      {acc, portfolio.OperationInput{Kind: portfolio.Buy, Date: "2026-01-05", Quantity: "1", Price: "1"}, ledger.ErrInvalid},
		"future date":               {acc, portfolio.OperationInput{Kind: portfolio.Contribution, Date: "2026-11-19", Amount: &cad}, ledger.ErrInvalid},
		"contribution in USD":       {acc, portfolio.OperationInput{Kind: portfolio.Contribution, Date: "2026-01-05", Amount: ptrAmt(amt(t, 5, "USD"))}, ledger.ErrCurrencyMismatch},
		"contribution with a stock": {acc, portfolio.OperationInput{Kind: portfolio.Contribution, Date: "2026-01-05", SecurityID: s.ID, Amount: &cad}, ledger.ErrInvalid},
		"not an investment account": {chq, portfolio.OperationInput{Kind: portfolio.Contribution, Date: "2026-01-05", Amount: &cad}, ledger.ErrInvalid},
		"unknown account":           {"nope", portfolio.OperationInput{Kind: portfolio.Contribution, Date: "2026-01-05", Amount: &cad}, ledger.ErrNotFound},
		"too many decimals":         {acc, portfolio.OperationInput{Kind: portfolio.Buy, Date: "2026-01-05", SecurityID: s.ID, Quantity: "1.0000000000001", Price: "1"}, ledger.ErrInvalid},
		"split beyond any real one": {acc, portfolio.OperationInput{Kind: portfolio.Split, Date: "2026-01-05", SecurityID: s.ID, Quantity: "999999999999999"}, ledger.ErrInvalid},
		"fees that cannot add up":   {acc, portfolio.OperationInput{Kind: portfolio.Buy, Date: "2026-01-05", SecurityID: s.ID, Quantity: "1", Price: "1", Fees: ptrAmt(amt(t, 9e18, "USD"))}, ledger.ErrInvalid},
	}
	for name, c := range cases {
		if _, err := f.p.RecordOperation(ctx, "ann", c.acc, c.in); !errors.Is(err, c.is) {
			t.Errorf("%s: err = %v, want %v", name, err, c.is)
		}
	}
}

// #187: an Operation whose result cannot be valued is refused, and one stored before that rule leaves its Account
// incomplete instead of failing every list it is in; deleting it is the way back.
func TestAPositionTooLargeToValueFailsNothingElse(t *testing.T) {
	f := newFixture(t)
	h, err := f.led.CreateHousehold(ctx, "ann", ledger.HouseholdInput{Name: "Home", ReferenceCurrency: "CAD"})
	if err != nil {
		t.Fatal(err)
	}
	joint := f.account("ann", h.ID, "Joint", ledger.Investment, ledger.NonRegistered, "CAD", 0)
	other := f.account("ann", h.ID, "Other", ledger.Investment, ledger.NonRegistered, "CAD", 0)
	bad, good := f.security("BAD", "CAD", "stock"), f.security("GOOD", "CAD", "stock")
	bad.ID = f.buy("ann", joint, bad.ID, "2026-11-01", "1", "1", 0).SecurityID // the Household's from here on
	good.ID = f.buy("ann", joint, good.ID, "2026-11-01", "10", "1", 0).SecurityID
	f.buy("ann", other, good.ID, "2026-11-01", "5", "1", 0)
	split := portfolio.OperationInput{Kind: portfolio.Split, Date: "2026-11-02", SecurityID: bad.ID, Quantity: "1000000"}
	var n int
	for ; n < 5; n++ {
		if _, err = f.p.RecordOperation(ctx, "ann", joint, split); err != nil {
			break
		}
	}
	if n != 2 || !errors.Is(err, ledger.ErrInvalid) { // the third makes 10^18 units
		t.Fatalf("%d splits accepted, then %v", n, err)
	}

	row := store.OperationRow{ID: "old", AccountID: joint, SecurityID: bad.ID, Kind: "split", Date: "2026-11-03", Quantity: "999999999999999", Currency: "CAD"}
	if err := f.st.LedgerWrite(ctx, func(l store.Ledger) error {
		if err := l.InsertOperation(ctx, row); err != nil {
			return err
		}
		return l.ReplacePositions(ctx, joint, []store.PositionRow{
			{AccountID: joint, SecurityID: bad.ID, Quantity: "999999999999999000000000000", CostBasisMinor: 100, Currency: "CAD"},
			{AccountID: joint, SecurityID: good.ID, Quantity: "10", CostBasisMinor: 1000, Currency: "CAD"}})
	}); err != nil {
		t.Fatal(err)
	}
	check := func(incomplete bool, worth int64) {
		t.Helper()
		as, err := f.led.Accounts(ctx, "ann")
		if err != nil {
			t.Fatal(err)
		}
		vals, err := f.p.AccountValues(ctx, as)
		if err != nil || vals[joint].Incomplete != incomplete || vals[joint].Value.Minor() != worth || vals[other].Incomplete || vals[other].Value.Minor() != 500 {
			t.Errorf("account values = %+v, %v", vals, err)
		}
		if p, err := f.p.Portfolio(ctx, "ann", h.ID, "", ""); err != nil || (p.Incomplete > 0) != incomplete || p.Value.Minor() != worth+500 {
			t.Errorf("portfolio = %+v, %v", p, err)
		}
		if nw, err := f.p.NetWorth(ctx, "ann", h.ID, "", ""); err != nil || (len(nw.Incomplete) > 0) != incomplete || nw.Total.Minor() != worth+500 {
			t.Errorf("net worth = %+v, %v", nw, err)
		}
		if _, err := f.p.NetWorthHistory(ctx, "ann", h.ID, "2026-10-01", "", portfolio.IntervalDay, ""); err != nil {
			t.Errorf("history: %v", err)
		}
		if _, err := f.p.HoldingDetail(ctx, "ann", bad.ID, "", h.ID, ""); err != nil {
			t.Errorf("holding: %v", err)
		}
	}
	check(true, 1000)
	f.buy("ann", joint, good.ID, "2026-11-04", "1", "1", 0) // the rest of the Account stays usable
	if err := f.p.DeleteOperation(ctx, "ann", joint, "old"); err != nil {
		t.Fatal(err)
	}
	check(false, 1100+100_000_000_000_000)
}

func ptrAmt(a money.Amount) *money.Amount { return &a }

// --- Visibility (ADR 0004)

func TestVisibilityFollowsAccounts(t *testing.T) {
	f := newFixture(t)
	h, err := f.led.CreateHousehold(ctx, "ann", ledger.HouseholdInput{Name: "Home", ReferenceCurrency: "EUR"})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.led.InviteMember(ctx, "ann", h.ID, "bob", ledger.RoleMember, ""); err != nil {
		t.Fatal(err)
	}
	inv, _ := f.led.HouseholdInvitations(ctx, "bob")
	if _, err := f.led.AcceptHouseholdInvitation(ctx, "bob", inv[0].ID); err != nil {
		t.Fatal(err)
	}
	personal := f.account("ann", "", "Ann TFSA", ledger.Investment, ledger.TFSA, "CAD", 0)
	joint := f.account("ann", h.ID, "Joint", ledger.Investment, ledger.NonRegistered, "EUR", 0)
	s := f.security("VTI", "USD", "etf")
	f.buy("ann", personal, s.ID, "2026-01-05", "1", "10", 0)
	buy := portfolio.OperationInput{Kind: portfolio.Buy, Date: "2026-01-05", SecurityID: s.ID, Quantity: "1", Price: "10"}
	if _, err := f.p.RecordOperation(ctx, "bob", joint, buy); !errors.Is(err, ledger.ErrInvalid) {
		t.Errorf("bob used ann's own Security: %v", err)
	}
	bobs, err := f.p.CreateSecurity(ctx, "bob", portfolio.SecurityInput{Symbol: "VTI", Name: "VTI", Currency: "USD", Kind: "etf"})
	if err != nil {
		t.Fatal(err)
	}
	buy.SecurityID = bobs.ID
	if _, err := f.p.RecordOperation(ctx, "bob", joint, buy); err != nil {
		t.Fatalf("a Member records on a joint Account: %v", err)
	}
	// bob and cid never see ann's personal Account; cid sees nothing of the Household either
	for _, who := range []string{"bob", "cid"} {
		if _, err := f.p.AccountPortfolio(ctx, who, personal, "", ""); !errors.Is(err, ledger.ErrNotFound) {
			t.Errorf("%s portfolio of a personal account: %v", who, err)
		}
		if _, err := f.p.Operations(ctx, who, personal, portfolio.OperationQuery{}); !errors.Is(err, ledger.ErrNotFound) {
			t.Errorf("%s operations of a personal account: %v", who, err)
		}
		if err := f.p.DeleteOperation(ctx, who, personal, "x"); !errors.Is(err, ledger.ErrNotFound) {
			t.Errorf("%s delete: %v", who, err)
		}
	}
	if _, err := f.p.AccountPortfolio(ctx, "cid", joint, "", ""); !errors.Is(err, ledger.ErrNotFound) {
		t.Errorf("outsider on a joint account: %v", err)
	}
	if _, err := f.p.Portfolio(ctx, "cid", h.ID, "", ""); !errors.Is(err, ledger.ErrNotFound) {
		t.Errorf("outsider on the household portfolio: %v", err)
	}
	if _, err := f.p.NetWorth(ctx, "cid", h.ID, "", ""); !errors.Is(err, ledger.ErrNotFound) {
		t.Errorf("outsider on the household net worth: %v", err)
	}
	// the Household's tree holds the joint Account only, in its Reference currency; a Member sees it too
	p, err := f.p.Portfolio(ctx, "bob", h.ID, "", "")
	if err != nil || p.Currency != "EUR" || len(p.Accounts) != 1 || p.Accounts[0].AccountID != joint {
		t.Fatalf("household portfolio = %+v %v", p, err)
	}
	if _, err := f.p.Portfolio(ctx, "bob", h.ID, "", "CAD"); !errors.Is(err, ledger.ErrInvalid) {
		t.Errorf("another currency for a household: %v", err)
	}
	mine, _ := f.p.Portfolio(ctx, "ann", "", "", "")
	if len(mine.Accounts) != 1 || mine.Accounts[0].AccountID != personal || mine.Currency != "EUR" {
		t.Errorf("personal portfolio = %+v", mine) // EUR: the currency of ann's first Household
	}
}

// --- Contribution room

func TestContributionRoom(t *testing.T) {
	f := newFixture(t)
	tfsa := f.account("ann", "", "TFSA", ledger.Investment, ledger.TFSA, "CAD", 0)
	rrsp := f.account("ann", "", "RRSP", ledger.Investment, ledger.RRSP, "CAD", 0)
	bobTFSA := f.account("bob", "", "TFSA", ledger.Investment, ledger.TFSA, "CAD", 0)
	contribute := func(who, acc, date string, minor int64) {
		t.Helper()
		if _, err := f.p.RecordOperation(ctx, who, acc, portfolio.OperationInput{Kind: portfolio.Contribution, Date: date, Amount: ptrAmt(amt(t, minor, "CAD"))}); err != nil {
			t.Fatal(err)
		}
	}
	status := func() portfolio.RoomStatus {
		t.Helper()
		rs, err := f.p.ContributionRoom(ctx, "ann", 2026)
		if err != nil || len(rs) != 3 || rs[0].Subtype != ledger.TFSA {
			t.Fatalf("rooms = %+v %v", rs, err)
		}
		return rs[0]
	}
	if r := status(); r.Status != portfolio.RoomUnset || r.Limit != nil {
		t.Errorf("before any limit: %+v", r)
	}
	contribute("ann", tfsa, "2026-02-01", 250000)
	contribute("ann", tfsa, "2025-12-31", 999999) // another year
	contribute("ann", rrsp, "2026-02-01", 111111) // another kind
	contribute("bob", bobTFSA, "2026-02-01", 500000)
	r, err := f.p.SetContributionRoom(ctx, "ann", ledger.TFSA, 2026, amt(t, 700000, "CAD"))
	if err != nil {
		t.Fatal(err)
	}
	eq(t, "used", r.Used, 250000, "CAD")
	eq(t, "remaining", *r.Remaining, 450000, "CAD")
	if r.Status != portfolio.RoomOK {
		t.Errorf("status = %s", r.Status)
	}
	contribute("ann", tfsa, "2026-03-01", 450000)
	if r := status(); r.Status != portfolio.RoomFull || r.Remaining.Minor() != 0 {
		t.Errorf("full: %+v", r)
	}
	contribute("ann", tfsa, "2026-04-01", 10000)
	if r := status(); r.Status != portfolio.RoomOver || r.Remaining.Minor() != -10000 {
		t.Errorf("over: %+v", r)
	}
	if _, err := f.p.SetContributionRoom(ctx, "ann", ledger.NonRegistered, 2026, amt(t, 1, "CAD")); !errors.Is(err, ledger.ErrInvalid) {
		t.Errorf("subtype without room: %v", err)
	}
	if rs, _ := f.p.ContributionRoom(ctx, "bob", 2026); rs[0].Limit != nil || rs[0].Used.Minor() != 500000 {
		t.Errorf("bob sees his own room only: %+v", rs[0])
	}
}

// --- Net worth

func TestNetWorthAssetsInvestmentsLiabilities(t *testing.T) {
	f := newFixture(t)
	f.account("ann", "", "Chequing", ledger.Checking, "", "CAD", 100000)  // asset 1000.00
	f.account("ann", "", "Card", ledger.CreditCard, "", "CAD", -25000)    // liability 250.00
	f.account("ann", "", "Overpaid", ledger.CreditCard, "", "CAD", 5000)  // credit balance: asset 50.00
	f.account("ann", "", "Savings USD", ledger.Savings, "", "USD", 10000) // asset 100.00 USD = 135.00 CAD
	f.account("ann", "", "Old", ledger.Checking, "", "CAD", 9999999)
	old, _ := f.led.Accounts(ctx, "ann")
	for _, a := range old {
		if a.Name == "Old" {
			a.Archived = true
			if _, err := f.led.UpdateAccount(ctx, "ann", a.ID, ledger.AccountInput{Name: a.Name, Type: a.Type, OpeningBalance: a.OpeningBalance, Archived: true}); err != nil {
				t.Fatal(err)
			}
		}
	}
	f.account("ann", "", "Imported TFSA", ledger.Investment, ledger.TFSA, "CAD", 300000) // no operations: its balance
	broker := f.account("ann", "", "Broker", ledger.Investment, ledger.NonRegistered, "CAD", 0)
	s := f.security("AAPL", "USD", "stock")
	f.buy("ann", broker, s.ID, "2026-06-30", "10", "100.00", 500)
	f.prices.Set("AAPL", "2026-11-17", "150.00")
	if err := f.p.RefreshPrices(ctx); err != nil {
		t.Fatal(err)
	}
	f.account("bob", "", "Bob's", ledger.Checking, "", "CAD", 777777) // never counted for ann

	nw, err := f.p.NetWorth(ctx, "ann", "", "", "CAD")
	if err != nil {
		t.Fatal(err)
	}
	eq(t, "assets", nw.Assets, 100000+5000+13500, "CAD")
	eq(t, "investments", nw.Investments, 300000+202500, "CAD")
	eq(t, "liabilities", nw.Liabilities, 25000, "CAD")
	eq(t, "total", nw.Total, 118500+502500-25000, "CAD")
	if len(nw.Incomplete) != 0 {
		t.Errorf("incomplete = %v", nw.Incomplete)
	}

	// another currency is a conversion, not a different truth
	usd, err := f.p.NetWorth(ctx, "ann", "", "", "USD")
	if err != nil {
		t.Fatal(err)
	}
	if usd.Currency != "USD" || len(usd.Incomplete) != 0 {
		t.Errorf("usd = %+v", usd) // the stored USD->CAD rate is inverted
	}
	eq(t, "total in USD", usd.Total, 441481, "USD") // 5960.00 CAD / 1.35
}

func TestNetWorthHistoryFollowsTheLedgerAsItIsNow(t *testing.T) {
	f := newFixture(t)
	f.account("ann", "", "Chequing", ledger.Checking, "", "CAD", 100000)
	f.now = time.Date(2026, 9, 30, 8, 0, 0, 0, time.UTC)
	if err := f.p.Snapshot(ctx); err != nil {
		t.Fatal(err)
	}
	// the opening balance is corrected afterwards: the whole history follows, no month keeps a balance never true
	accs, _ := f.led.Accounts(ctx, "ann")
	if _, err := f.led.UpdateAccount(ctx, "ann", accs[0].ID, ledger.AccountInput{Name: "Chequing", Type: ledger.Checking, OpeningBalance: amt(t, 120000, "CAD")}); err != nil {
		t.Fatal(err)
	}
	f.now = time.Date(2026, 11, 18, 12, 0, 0, 0, time.UTC)
	h, err := f.p.NetWorthHistory(ctx, "ann", "", "2026-08-31", "", "month", "CAD")
	if err != nil {
		t.Fatal(err)
	}
	var dates []string
	for _, p := range h {
		dates = append(dates, p.Date)
	}
	want := []string{"2026-08-31", "2026-09-30", "2026-10-31", "2026-11-18"}
	if len(dates) != len(want) {
		t.Fatalf("dates = %v", dates)
	}
	for i := range want {
		if dates[i] != want[i] {
			t.Fatalf("dates = %v", dates)
		}
	}
	eq(t, "august, computed", h[0].Total, 120000, "CAD")
	eq(t, "september, corrected too", h[1].Total, 120000, "CAD")
	eq(t, "today, computed", h[3].Total, 120000, "CAD")
	if _, err := f.p.NetWorthHistory(ctx, "ann", "", "2026-08-01", "", "day", "CAD"); !errors.Is(err, ledger.ErrTooManyItems) {
		t.Errorf("too many points: %v", err)
	}
	// the snapshot job is idempotent per day
	if err := f.p.Snapshot(ctx); err != nil {
		t.Fatal(err)
	}
	if err := f.p.Snapshot(ctx); err != nil {
		t.Fatal(err)
	}
}

// --- Prices

func TestRefreshPricesFetchesHeldSecuritiesOnly(t *testing.T) {
	f := newFixture(t)
	acc := f.account("ann", "", "Broker", ledger.Investment, ledger.NonRegistered, "CAD", 0)
	held := f.security("HELD", "USD", "stock")
	f.security("IDLE", "USD", "stock")
	boom := f.security("BOOM", "USD", "stock")
	f.buy("ann", acc, held.ID, "2026-11-01", "1", "10", 0)
	f.buy("ann", acc, boom.ID, "2026-11-01", "1", "10", 0)
	f.prices.Set("HELD", "2026-11-03", "11.50")
	f.prices.Set("HELD", "2026-11-19", "99") // after today: ignored
	f.prices.Set("HELD", "2026-10-01", "5")  // before the first operation: the window is fixed, so kept
	f.prices.Set("BOOM", "2026-11-03", "-1") // invalid: skipped

	if err := f.p.RefreshPrices(ctx); err != nil {
		t.Fatal(err)
	}
	for _, c := range f.prices.Calls {
		if c == "IDLE" {
			t.Error("asked the price of a security nobody holds")
		}
	}
	ps, err := f.p.PriceHistory(ctx, "ann", held.ID, "", "")
	if err != nil || len(ps) != 2 || ps[1].Date != "2026-11-03" || ps[1].Price != "11.50" || ps[1].Source != "fake" {
		t.Fatalf("prices = %+v %v", ps, err)
	}
	if ps, _ := f.p.PriceHistory(ctx, "ann", boom.ID, "", ""); len(ps) != 0 {
		t.Errorf("invalid price stored: %+v", ps)
	}
	// a provider failure is reported, and the next refresh still works
	f.prices.Fail = errors.New("offline")
	if err := f.p.RefreshPrices(ctx); err == nil {
		t.Error("failure not reported")
	}
	f.prices.Fail = nil
	f.now = f.now.Add(16 * time.Minute) // past the per-security backoff
	f.prices.Set("HELD", "2026-11-04", "12.00")
	if err := f.p.RefreshPrices(ctx); err != nil {
		t.Fatal(err)
	}
	if ps, _ := f.p.PriceHistory(ctx, "ann", held.ID, "2026-11-04", ""); len(ps) != 1 {
		t.Errorf("after the retry: %+v", ps)
	}
	if _, err := f.p.PriceHistory(ctx, "ann", "nope", "", ""); !errors.Is(err, ledger.ErrNotFound) {
		t.Errorf("unknown security: %v", err)
	}
}

func TestDevPricesAreDeterministic(t *testing.T) {
	f := newFixture(t)
	f.prices = portfolio.DevPrices()
	f.prices.Now = func() time.Time { return f.now }
	sec := portfolio.Security{Symbol: "XYZ"}
	a, _ := f.prices.History(ctx, sec, "2026-11-10")
	b, _ := f.prices.History(ctx, sec, "2026-11-10")
	if len(a) != 9 || a[0] != b[0] || a[8].Date != "2026-11-18" {
		t.Errorf("dev prices = %+v", a)
	}
}

// --- Securities

func TestSecurities(t *testing.T) {
	f := newFixture(t)
	f.security("vfv.to", "CAD", "etf")
	f.security("VFV", "USD", "etf")
	f.security("BTC", "CAD", "crypto")
	if _, err := f.p.CreateSecurity(ctx, "ann", portfolio.SecurityInput{Symbol: "VFV", Name: "dup", Currency: "USD", Kind: "etf"}); !errors.Is(err, ledger.ErrConflict) {
		t.Errorf("duplicate: %v", err)
	}
	if got, err := f.p.SearchSecurities(ctx, "bob", ""); err != nil || len(got) != 0 {
		t.Errorf("bob sees ann's securities: %+v %v", got, err)
	}
	for _, in := range []portfolio.SecurityInput{{Symbol: "A B", Name: "x", Currency: "USD", Kind: "etf"}, {Symbol: "A/../B", Name: "x", Currency: "USD", Kind: "etf"},
		{Symbol: "", Name: "x", Currency: "USD", Kind: "etf"},
		{Symbol: "A", Name: "x", Currency: "usd", Kind: "etf"}, {Symbol: "A", Name: "x", Currency: "USD", Kind: "bond"}} {
		if _, err := f.p.CreateSecurity(ctx, "bob", in); !errors.Is(err, ledger.ErrInvalid) {
			t.Errorf("%+v: %v", in, err)
		}
	}
	got, err := f.p.SearchSecurities(ctx, "ann", "vf")
	if err != nil || len(got) != 2 || got[0].Symbol != "VFV" || got[1].Symbol != "VFV.TO" {
		t.Errorf("search vf = %+v %v", got, err)
	}
	if got, _ := f.p.SearchSecurities(ctx, "ann", "inc"); len(got) != 3 { // names are "<symbol> Inc"
		t.Errorf("search by name = %+v", got)
	}
	if got, _ := f.p.SearchSecurities(ctx, "ann", "%"); len(got) != 0 {
		t.Errorf("wildcards are literal: %+v", got)
	}
}

// #186: a joint Account uses its Household's Securities, one per kind: Members share them, nobody's typed kind changes what
// another holds, and an Account that changes owner keeps its Operations, Prices and value.
func TestSecuritiesBelongToTheOwnerOfTheAccount(t *testing.T) {
	f := newFixture(t)
	h, err := f.led.CreateHousehold(ctx, "ann", ledger.HouseholdInput{Name: "Home", ReferenceCurrency: "CAD"})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.led.InviteMember(ctx, "ann", h.ID, "bob", ledger.RoleMember, ""); err != nil {
		t.Fatal(err)
	}
	invs, _ := f.led.HouseholdInvitations(ctx, "bob")
	if _, err := f.led.AcceptHouseholdInvitation(ctx, "bob", invs[0].ID); err != nil {
		t.Fatal(err)
	}
	joint := f.account("ann", h.ID, "Joint", ledger.Investment, ledger.NonRegistered, "CAD", 0)
	own := f.account("ann", "", "Own", ledger.Investment, ledger.NonRegistered, "CAD", 0)
	typed := func(who, kind string) portfolio.Security {
		t.Helper()
		sec, err := f.p.CreateSecurity(ctx, who, portfolio.SecurityInput{Symbol: "VFV", Name: who + "'s", Currency: "CAD", Kind: kind})
		if err != nil {
			t.Fatal(err)
		}
		return sec
	}
	anns, bobsCash, bobs := typed("ann", "etf"), typed("bob", "cash"), typed("bob", "etf")

	f.buy("bob", joint, bobsCash.ID, "2026-11-01", "1", "1", 0)
	a, b := f.buy("ann", joint, anns.ID, "2026-11-01", "1", "150", 0), f.buy("bob", joint, bobs.ID, "2026-11-02", "1", "150", 0)
	if a.SecurityID != b.SecurityID || a.SecurityID == anns.ID || a.Security.Kind != "etf" || a.Security.Name != "ann's" {
		t.Errorf("the joint account holds %+v and %+v", a.Security, b.Security)
	}
	// ann's own list: hers, and the cash bob put on the joint Account
	if got, err := f.p.SearchSecurities(ctx, "ann", "vfv"); err != nil || len(got) != 2 || got[1].ID != anns.ID {
		t.Errorf("search = %+v %v", got, err)
	}

	f.buy("ann", own, anns.ID, "2026-11-01", "10", "150", 0)
	f.prices.Set("VFV", "2026-11-17", "160")
	if err := f.p.RefreshPrices(ctx); err != nil {
		t.Fatal(err)
	}
	usd := f.security("AAPL", "USD", "stock")
	f.buy("ann", own, usd.ID, "2026-11-01", "1", "100", 0)
	f.prices.Set("AAPL", "2026-11-17", "200")
	if err := f.p.RefreshPrices(ctx); err != nil {
		t.Fatal(err)
	}
	for _, to := range []string{h.ID, ""} {
		if _, err := f.led.MoveAccount(ctx, "ann", own, to); err != nil {
			t.Fatal(err)
		}
		v, err := f.p.AccountPortfolio(ctx, "ann", own, "", "")
		if err != nil || v.Value.Minor() != 160000+27000 || v.Incomplete != 0 {
			t.Errorf("moved to %q: %+v %v", to, v, err)
		}
		for _, p := range v.Positions {
			if (p.Security.ID == anns.ID || p.Security.ID == usd.ID) != (to == "") {
				t.Errorf("moved to %q, it holds %+v", to, p.Security)
			}
		}
		if ops, err := f.p.Operations(ctx, "ann", own, portfolio.OperationQuery{}); err != nil || len(ops) != 2 {
			t.Errorf("operations = %+v %v", ops, err)
		}
	}
}

// --- Investments hook (pending Plaid: fake feed only)

func TestImportOperationsFromAFeedIsIdempotent(t *testing.T) {
	f := newFixture(t)
	acc := f.account("ann", "", "Broker", ledger.Investment, ledger.NonRegistered, "CAD", 0)
	feed := &portfolio.FakeFeed{Ops: map[string][]portfolio.ImportedOperation{"ext-1": {
		{ExternalID: "o1", Kind: portfolio.Buy, Date: "2026-11-02", SecuritySymbol: "msft", SecurityName: "Microsoft", Curr: "USD", Quantity: "2", Price: "400"},
		{ExternalID: "o2", Kind: portfolio.Contribution, Date: "2026-11-03", Amount: ptrAmt(amt(t, 50000, "CAD"))},
	}}}
	n, err := f.p.ImportOperations(ctx, "ann", acc, feed, "ext-1", "2026-01-01")
	if err != nil || n != 2 {
		t.Fatalf("first import: %d %v", n, err)
	}
	n, err = f.p.ImportOperations(ctx, "ann", acc, feed, "ext-1", "2026-01-01")
	if err != nil || n != 0 {
		t.Fatalf("second import: %d %v", n, err)
	}
	v, _ := f.p.AccountPortfolio(ctx, "ann", acc, "", "")
	if len(v.Positions) != 1 || v.Positions[0].Security.Symbol != "MSFT" || v.Positions[0].Quantity != "2" {
		t.Errorf("positions = %+v", v.Positions)
	}
}

func TestReplayOrdersAWholeDayBuysBeforeSales(t *testing.T) {
	sell := portfolio.Operation{ID: "a", SecurityID: "s", Kind: portfolio.Sell, Date: "2026-01-05", Quantity: "1", Amount: amt(t, 100, "USD"), Fees: amt(t, 0, "USD")}
	buy := portfolio.Operation{ID: "b", SecurityID: "s", Kind: portfolio.Buy, Date: "2026-01-05", Quantity: "1", Amount: amt(t, 100, "USD"), Fees: amt(t, 0, "USD")}
	hs, err := portfolio.Replay([]portfolio.Operation{sell, buy}) // entered sale first
	if err != nil || !hs[0].Quantity.IsZero() {
		t.Fatalf("%+v %v", hs, err)
	}
	next := sell
	next.Date = "2026-01-04" // the day before is still an oversell
	if _, err := portfolio.Replay([]portfolio.Operation{next, buy}); !errors.Is(err, portfolio.ErrOversell) {
		t.Errorf("err = %v", err)
	}
}

func TestReplayRefusesOverflowAndRoundsSplits(t *testing.T) {
	big := portfolio.Operation{SecurityID: "s", Kind: portfolio.Buy, Date: "2026-01-01", Quantity: "1", Amount: amt(t, 9000000000000000000, "USD"), Fees: amt(t, 0, "USD")}
	if _, err := portfolio.Replay([]portfolio.Operation{big, big}); !errors.Is(err, ledger.ErrInvalid) {
		t.Errorf("overflow: %v", err)
	}
	buy := portfolio.Operation{SecurityID: "s", Kind: portfolio.Buy, Date: "2026-01-01", Quantity: "1", Amount: amt(t, 100, "USD"), Fees: amt(t, 0, "USD")}
	split := portfolio.Operation{SecurityID: "s", Kind: portfolio.Split, Date: "2026-01-02", Quantity: "0.333333333333", Amount: amt(t, 0, "USD"), Fees: amt(t, 0, "USD")}
	hs, _ := portfolio.Replay([]portfolio.Operation{buy, split, split})
	if got := hs[0].Quantity.String(); got != "0.111111111111" {
		t.Errorf("quantity = %s", got)
	}
}

func TestPermanentProviderFailuresDoNotFailOrRepeatTheRefresh(t *testing.T) {
	f := newFixture(t)
	acc := f.account("ann", "", "Broker", ledger.Investment, ledger.NonRegistered, "CAD", 0)
	good, bad, flaky := f.security("GOOD", "USD", "stock"), f.security("BAD", "USD", "stock"), f.security("FLAKY", "USD", "stock")
	for _, s := range []portfolio.Security{good, bad, flaky} {
		f.buy("ann", acc, s.ID, "2026-11-01", "1", "10", 0)
	}
	f.prices.Set("GOOD", "2026-11-03", "11")
	f.prices.FailFor = map[string]error{"BAD": fmt.Errorf("%w: HTTP 400", portfolio.ErrPermanent), "FLAKY": errors.New("HTTP 503")}
	if err := f.p.RefreshPrices(ctx); err != nil {
		t.Fatalf("a partial failure is each security's own backoff, not the job's: %v", err)
	}
	if ps, _ := f.p.PriceHistory(ctx, "ann", good.ID, "", ""); len(ps) != 1 {
		t.Errorf("the good one was still fetched: %+v", ps)
	}
	f.prices.Calls = nil
	f.prices.FailFor = map[string]error{"BAD": errors.New("never asked")}
	if err := f.p.RefreshPrices(ctx); err != nil {
		t.Errorf("second refresh: %v", err)
	}
	for _, c := range f.prices.Calls {
		if c == "BAD" {
			t.Error("a permanently failing security was asked again at once")
		}
	}
	asked := func(sym string) bool {
		for _, c := range f.prices.Calls {
			if c == sym {
				return true
			}
		}
		return false
	}
	f.prices.FailFor = map[string]error{"FLAKY": errors.New("HTTP 503")}
	f.now = f.now.Add(16 * time.Minute) // FLAKY's first backoff (15 min) is over, BAD's (24 h) is not
	f.prices.Calls = nil
	_ = f.p.RefreshPrices(ctx)
	if !asked("FLAKY") || asked("BAD") {
		t.Errorf("after 16 min: %v", f.prices.Calls)
	}
	f.now = f.now.Add(20 * time.Minute) // the second failure doubled the wait to 30 min
	f.prices.Calls = nil
	_ = f.p.RefreshPrices(ctx)
	if asked("FLAKY") {
		t.Error("the backoff did not grow")
	}
	f.now = f.now.Add(25 * time.Hour)
	f.prices.Calls = nil
	_ = f.p.RefreshPrices(ctx)
	if !asked("BAD") {
		t.Error("the permanent backoff never ends")
	}
}

func TestFirstFetchUsesAFixedWindowNotTheHoldersHistory(t *testing.T) {
	f := newFixture(t)
	acc := f.account("ann", "", "Broker", ledger.Investment, ledger.NonRegistered, "CAD", 0)
	s := f.security("OLD", "USD", "stock")
	f.buy("ann", acc, s.ID, "2026-11-10", "1", "10", 0)
	f.prices.Set("OLD", "2021-12-01", "5") // before the buy, within 5 years
	f.prices.Set("OLD", "2021-11-01", "4") // older than 5 years
	if err := f.p.RefreshPrices(ctx); err != nil {
		t.Fatal(err)
	}
	ps, _ := f.p.PriceHistory(ctx, "ann", s.ID, "", "")
	if len(ps) != 1 || ps[0].Date != "2021-12-01" {
		t.Errorf("prices = %+v", ps)
	}
}

func TestPriceHistoryOnlyForSecuritiesTheActorHolds(t *testing.T) {
	f := newFixture(t)
	acc := f.account("ann", "", "Broker", ledger.Investment, ledger.NonRegistered, "CAD", 0)
	s := f.security("VTI", "USD", "etf")
	if _, err := f.p.PriceHistory(ctx, "ann", s.ID, "", ""); !errors.Is(err, ledger.ErrNotFound) {
		t.Errorf("before holding: %v", err)
	}
	f.buy("ann", acc, s.ID, "2026-11-01", "1", "10", 0)
	if _, err := f.p.PriceHistory(ctx, "ann", s.ID, "", ""); err != nil {
		t.Errorf("holder: %v", err)
	}
	if _, err := f.p.PriceHistory(ctx, "bob", s.ID, "", ""); !errors.Is(err, ledger.ErrNotFound) {
		t.Errorf("another user: %v", err)
	}
}

func TestContributionsToArchivedAccountsStillUseTheRoom(t *testing.T) {
	f := newFixture(t)
	acc := f.account("ann", "", "Old TFSA", ledger.Investment, ledger.TFSA, "CAD", 0)
	if _, err := f.p.RecordOperation(ctx, "ann", acc, portfolio.OperationInput{Kind: portfolio.Contribution, Date: "2026-02-01", Amount: ptrAmt(amt(t, 100000, "CAD"))}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.led.UpdateAccount(ctx, "ann", acc, ledger.AccountInput{Name: "Old TFSA", Type: ledger.Investment, InvestmentSubtype: ledger.TFSA,
		OpeningBalance: amt(t, 0, "CAD"), Archived: true}); err != nil {
		t.Fatal(err)
	}
	rs, _ := f.p.ContributionRoom(ctx, "ann", 2026)
	eq(t, "used", rs[0].Used, 100000, "CAD")
	// and an archived Account takes no more Operations, while it can still be read
	if _, err := f.p.RecordOperation(ctx, "ann", acc, portfolio.OperationInput{Kind: portfolio.Contribution, Date: "2026-02-02", Amount: ptrAmt(amt(t, 1, "CAD"))}); !errors.Is(err, ledger.ErrConflict) {
		t.Errorf("record on archived: %v", err)
	}
	ops, err := f.p.Operations(ctx, "ann", acc, portfolio.OperationQuery{})
	if err != nil || len(ops) != 1 {
		t.Fatalf("read archived: %v %v", ops, err)
	}
	if err := f.p.DeleteOperation(ctx, "ann", acc, ops[0].ID); !errors.Is(err, ledger.ErrConflict) {
		t.Errorf("delete on archived: %v", err)
	}
}

func TestOperationsAreAudited(t *testing.T) {
	f := newFixture(t)
	acc := f.account("ann", "", "Broker", ledger.Investment, ledger.NonRegistered, "CAD", 0)
	o, err := f.p.RecordOperation(ctx, "ann", acc, portfolio.OperationInput{Kind: portfolio.Contribution, Date: "2026-02-01", Amount: ptrAmt(amt(t, 100, "CAD"))})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.p.UpdateOperation(ctx, "ann", acc, o.ID, portfolio.OperationInput{Kind: portfolio.Contribution, Date: "2026-02-01", Amount: ptrAmt(amt(t, 200, "CAD"))}); err != nil {
		t.Fatal(err)
	}
	if err := f.p.DeleteOperation(ctx, "ann", acc, o.ID); err != nil {
		t.Fatal(err)
	}
	rows, err := f.st.LedgerRead().Audit(ctx, "operation", o.ID)
	if err != nil || len(rows) != 3 {
		t.Fatalf("audit = %+v %v", rows, err)
	}
	seen := map[string]bool{}
	for _, r := range rows {
		seen[r.Action] = r.ActorID == "ann" && r.After != ""
	}
	if !seen["create"] || !seen["update"] || !seen["delete"] {
		t.Errorf("actions = %v", seen)
	}
}

func TestSnapshotMonthHistoryCaps(t *testing.T) {
	f := newFixture(t)
	f.account("ann", "", "Chequing", ledger.Checking, "", "CAD", 100)
	if _, err := f.p.NetWorthHistory(ctx, "ann", "", "2016-01-01", "", "month", "CAD"); !errors.Is(err, ledger.ErrTooManyItems) {
		t.Errorf("more than 120 months: %v", err)
	}
	if h, err := f.p.NetWorthHistory(ctx, "ann", "", "2017-01-01", "", "month", "CAD"); err != nil || len(h) == 0 {
		t.Errorf("about 10 years: %d %v", len(h), err)
	}
}

func TestPriceHistoryNeverGoesBackBeyondTheFetchWindow(t *testing.T) {
	f := newFixture(t)
	acc := f.account("ann", "", "Broker", ledger.Investment, ledger.NonRegistered, "CAD", 0)
	s := f.security("OLD", "USD", "stock")
	f.buy("ann", acc, s.ID, "2026-11-10", "1", "10", 0)
	if err := f.st.LedgerWrite(ctx, func(l store.Ledger) error {
		return l.PutPrices(ctx, []store.PriceRow{{SecurityID: s.ID, Date: "2019-05-01", Price: "1", Source: "x"}, {SecurityID: s.ID, Date: "2026-11-01", Price: "2", Source: "x"}})
	}); err != nil {
		t.Fatal(err)
	}
	ps, err := f.p.PriceHistory(ctx, "ann", s.ID, "2000-01-01", "")
	if err != nil || len(ps) != 1 || ps[0].Date != "2026-11-01" {
		t.Errorf("prices = %+v %v", ps, err)
	}
}

func TestOutOfBoundPricesAreDropped(t *testing.T) {
	f := newFixture(t)
	acc := f.account("ann", "", "Broker", ledger.Investment, ledger.NonRegistered, "CAD", 0)
	s := f.security("ODD", "USD", "stock")
	f.buy("ann", acc, s.ID, "2026-11-01", "1", "10", 0)
	f.prices.Set("ODD", "2026-11-02", "1000000000000000") // 1e15
	f.prices.Set("ODD", "2026-11-03", "0.0000000000001")  // 13 decimals
	f.prices.Set("ODD", "2026-11-04", "12.5")
	if err := f.p.RefreshPrices(ctx); err != nil {
		t.Fatal(err)
	}
	ps, _ := f.p.PriceHistory(ctx, "ann", s.ID, "", "")
	if len(ps) != 1 || ps[0].Price != "12.5" {
		t.Errorf("prices = %+v", ps)
	}
}

func TestSecurityCreationIsRateLimitedPerUser(t *testing.T) {
	f := newFixture(t)
	create := func(who string, i int) error {
		_, err := f.p.CreateSecurity(ctx, who, portfolio.SecurityInput{Symbol: fmt.Sprintf("S%d", i), Name: "x", Currency: "USD", Kind: "stock"})
		return err
	}
	for i := 0; i < portfolio.MaxSecuritiesPerHour; i++ {
		if err := create("ann", i); err != nil {
			t.Fatal(err)
		}
	}
	if err := create("ann", 99); !errors.Is(err, ledger.ErrRateLimited) {
		t.Errorf("21st: %v", err)
	}
	if err := create("bob", 100); err != nil {
		t.Errorf("another user: %v", err)
	}
	f.now = f.now.Add(61 * time.Minute)
	if err := create("ann", 101); err != nil {
		t.Errorf("an hour later: %v", err)
	}
}

func TestRefreshAsksAtMostMaxFetchPerRefreshAndRotates(t *testing.T) {
	f := newFixture(t)
	acc := f.account("ann", "", "Broker", ledger.Investment, ledger.NonRegistered, "CAD", 0)
	n := portfolio.MaxFetchPerRefresh + 5
	err := f.st.LedgerWrite(ctx, func(l store.Ledger) error {
		for i := 0; i < n; i++ {
			id := fmt.Sprintf("sec%03d", i)
			if err := l.InsertSecurity(ctx, store.SecurityRow{ID: id, OwnerUserID: "ann", Symbol: fmt.Sprintf("T%03d", i), Name: "x", Currency: "USD", Kind: "stock", CreatedAt: 1}); err != nil {
				return err
			}
			if err := l.InsertOperation(ctx, store.OperationRow{ID: "op" + id, AccountID: acc, SecurityID: id, Kind: "buy", Date: "2026-11-01",
				Quantity: "1", Price: "1", AmountMinor: 100, Currency: "USD", CreatedAt: 1, UpdatedAt: 1}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	f.prices.Generate = func(portfolio.Security, string) (string, bool) { return "", false }
	f.prices.Fail = nil
	_ = f.p.RefreshPrices(ctx)
	if len(f.prices.Calls) != portfolio.MaxFetchPerRefresh {
		t.Fatalf("asked %d", len(f.prices.Calls))
	}
	f.prices.Calls = nil
	_ = f.p.RefreshPrices(ctx)
	if f.prices.Calls[0] != "T200" { // the ones never asked go first
		t.Errorf("second run starts with %s", f.prices.Calls[0])
	}
}
