package connections_test

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/Rombond/budgestify/backend/internal/connections"
	"github.com/Rombond/budgestify/backend/internal/connector"
	"github.com/Rombond/budgestify/backend/internal/ledger"
	"github.com/Rombond/budgestify/backend/internal/portfolio"
	"github.com/Rombond/budgestify/backend/internal/secretbox"
	"github.com/Rombond/budgestify/backend/internal/store"
)

// Holdings snapshots (ADR 0017): synthetic data only.

type holdingsFixture struct {
	*fixture
	pf   *portfolio.Service
	conn connections.Connection
	acct string // the TFSA Account the bank's investment account maps to
	item string
}

func newHoldingsFixture(t *testing.T) *holdingsFixture {
	t.Helper()
	f := newFixture(t)
	pf := portfolio.New(f.st, f.led, portfolio.Options{Now: f.clock})
	box, err := secretbox.New(key(1))
	if err != nil {
		t.Fatal(err)
	}
	f.svc = connections.New(f.st, f.led, f.bank, box, connections.Options{Now: f.clock, Holdings: pf})
	h := &holdingsFixture{fixture: f, pf: pf, item: "item-inv"}
	f.bank.AddItem("public-inv", h.item, "Example Broker",
		connector.Account{ID: "tfsa", Name: "TFSA", Mask: "4321", Type: "investment", Subtype: "tfsa", Currency: "CAD"},
		connector.Account{ID: "chq", Name: "Cash", Type: "depository", Subtype: "checking", Currency: "CAD"})
	c := ok[connections.Connection](t)(f.svc.Create(ctx, "ann", "public-inv"))
	chq := f.account("ann", "", "Chequing")
	c = ok[connections.Connection](t)(f.svc.MapAccounts(ctx, "ann", c.ID, []connections.Mapping{
		{ExternalID: "tfsa", New: &connections.NewAccount{}}, {ExternalID: "chq", AccountID: chq.ID}}))
	for _, a := range c.Accounts {
		if a.ExternalID == "tfsa" {
			h.acct = a.AccountID
		}
	}
	h.conn = c
	return h
}

func hold(ticker, name, typ, qty, price, date string, cost int64) connector.Holding {
	h := connector.Holding{AccountID: "tfsa", Ticker: ticker, Name: name, Type: typ, Currency: "CAD", Quantity: qty, Price: price, PriceAsOf: date}
	if cost >= 0 {
		c := cad(cost)
		h.CostBasis = &c
	}
	return h
}

func (h *holdingsFixture) snapshot(hs ...connector.Holding) {
	h.bank.SetHoldings(h.item, []string{"tfsa"}, hs...)
}

// enable is the User's opt-in: the consent link finished (granted), then EnableInvestments.
func (h *holdingsFixture) enable() connections.Connection {
	h.t.Helper()
	h.bank.GrantInvestments(h.item)
	h.advance(2 * time.Minute)
	return ok[connections.Connection](h.t)(h.svc.EnableInvestments(ctx, "ann", h.conn.ID))
}

func (h *holdingsFixture) valuation(user string) (portfolio.Valuation, error) {
	return h.pf.AccountPortfolio(ctx, user, h.acct, "", "CAD")
}

func (h *holdingsFixture) positions(user string) map[string]portfolio.PositionValue {
	h.t.Helper()
	v := ok[portfolio.Valuation](h.t)(h.valuation(user))
	out := map[string]portfolio.PositionValue{}
	for _, p := range v.Positions {
		out[p.Security.Symbol] = p
	}
	return out
}

func TestMappedTFSAIsCreatedAsRegisteredInvestmentAccount(t *testing.T) {
	h := newHoldingsFixture(t)
	a := ok[ledger.Account](t)(h.led.Account(ctx, "ann", h.acct))
	if a.Type != ledger.Investment || a.InvestmentSubtype != ledger.TFSA || a.HouseholdID != "" {
		t.Fatalf("account = %+v", a)
	}
}

func TestNothingIsFetchedNorTakenOverWithoutTheUsersOptIn(t *testing.T) {
	h := newHoldingsFixture(t)
	h.bank.GrantInvestments(h.item) // even a consented Item is not asked about holdings
	h.snapshot(hold("XEQT", "Equity ETF", "etf", "10", "30", "2026-11-17", 29000))
	res := ok[connections.SyncResult](t)(h.sync("ann", h.conn.ID))
	h.advance(48 * time.Hour)
	ok[struct{}](t)(struct{}{}, h.svc.SyncAll(ctx))
	if h.bank.HoldingsCalls != 0 || res.Investments.Enabled || res.Investments.Status != connections.InvestmentsUnknown {
		t.Fatalf("calls = %d, investments = %+v", h.bank.HoldingsCalls, res.Investments)
	}
	if v := ok[portfolio.Valuation](t)(h.valuation("ann")); v.Source != portfolio.PositionsFromOperations || len(v.Positions) != 0 {
		t.Fatalf("valuation = %+v", v)
	}
	// new links never ask for the Investments consent; only the explicit update-mode link does
	ok[string](t)(h.svc.LinkToken(ctx, "ann"))
	ok[string](t)(h.svc.UpdateLinkToken(ctx, "ann", h.conn.ID, false))
	ok[string](t)(h.svc.UpdateLinkToken(ctx, "ann", h.conn.ID, true))
	if o := h.bank.LinkOpts; len(o) < 3 || o[len(o)-3].Investments || o[len(o)-2].Investments || !o[len(o)-1].Investments {
		t.Fatalf("link options = %+v", o)
	}
}

func TestConsentRequiredIsRecordedRetriedDailyAndNeverBreaksTheTransactionSync(t *testing.T) {
	h := newHoldingsFixture(t)
	h.snapshot(hold("XEQT", "Equity ETF", "etf", "10", "30", "2026-11-17", 29000))
	// opted in but the login has not consented (the link was abandoned): reported, nothing else
	h.advance(2 * time.Minute)
	c := ok[connections.Connection](t)(h.svc.EnableInvestments(ctx, "ann", h.conn.ID))
	if !c.Investments.Enabled || c.Investments.Status != connections.InvestmentsConsentRequired || c.Status != connections.StatusOK {
		t.Fatalf("after enable = %+v", c)
	}
	res := ok[connections.SyncResult](t)(h.sync("ann", h.conn.ID))
	if res.Status != connections.StatusOK || res.ErrorCode != "" || res.Investments.Status != connections.InvestmentsConsentRequired {
		t.Fatalf("after sync = %+v", res.Connection)
	}
	if len(h.positions("ann")) != 0 {
		t.Fatal("positions without consent")
	}
	if cs := ok[[]connections.Connection](t)(h.svc.Connections(ctx, "ann")); len(cs) != 1 {
		t.Fatalf("connections = %d", len(cs)) // no new Item
	}
	// the periodic sync asks again once a day, not more
	before := h.bank.HoldingsCalls
	h.advance(2 * time.Hour)
	ok[struct{}](t)(struct{}{}, h.svc.SyncAll(ctx))
	if h.bank.HoldingsCalls != before {
		t.Fatal("asked again within the day")
	}
	h.bank.GrantInvestments(h.item)
	h.advance(25 * time.Hour)
	ok[struct{}](t)(struct{}{}, h.svc.SyncAll(ctx))
	if h.bank.HoldingsCalls != before+1 || len(h.positions("ann")) != 1 {
		t.Fatalf("calls = %d, positions = %v", h.bank.HoldingsCalls, h.positions("ann"))
	}
	// re-running the opt-in resets the state to unknown before asking
	if c := h.enable(); c.Investments.Status != connections.InvestmentsOK {
		t.Fatalf("after re-enable = %+v", c.Investments)
	}
}

func TestProductNotSupportedIsRecorded(t *testing.T) {
	h := newHoldingsFixture(t)
	h.bank.NoInvestments(h.item)
	h.advance(2 * time.Minute)
	c := ok[connections.Connection](t)(h.svc.EnableInvestments(ctx, "ann", h.conn.ID))
	if c.Investments.Status != connections.InvestmentsNotSupported || c.Status != connections.StatusOK {
		t.Fatalf("connection = %+v", c)
	}
	before := h.bank.HoldingsCalls
	h.advance(48 * time.Hour)
	ok[struct{}](t)(struct{}{}, h.svc.SyncAll(ctx))
	if h.bank.HoldingsCalls != before {
		t.Fatal("periodic sync retried an unsupported institution")
	}
}

func TestInvestmentsUnavailableAtPlaidIsAClearError(t *testing.T) {
	h := newHoldingsFixture(t)
	h.bank.FailLinkToken(connector.ErrInvestmentsUnavailable)
	if _, err := h.svc.UpdateLinkToken(ctx, "ann", h.conn.ID, true); !errors.Is(err, connections.ErrInvestmentsUnavailable) {
		t.Fatalf("err = %v", err)
	}
	// the connection itself is untouched
	if c := ok[connections.Connection](t)(h.svc.Connection(ctx, "ann", h.conn.ID)); c.Status != connections.StatusOK || c.Investments.Enabled {
		t.Fatalf("connection = %+v", c)
	}
}

func TestHoldingsReconcilePositionsAndPrices(t *testing.T) {
	h := newHoldingsFixture(t)
	xeqt := hold("xeqt", "Equity ETF", "etf", "10", "30.5", "2026-11-17", 29000)
	xeqt.ISIN = "CA46435G1054"
	h.snapshot(xeqt,
		hold("VFV", "S&P 500 ETF", "etf", "5", "100", "2026-11-17", -1), // cost unknown
		connector.Holding{AccountID: "tfsa", Ticker: "CUR:CAD", Name: "Cash", Type: "cash", Cash: true, Currency: "CAD", Quantity: "250", Price: "1"},
		hold("???", "no usable symbol", "equity", "1", "1", "2026-11-17", 100),
		hold("BAD", "bad quantity", "equity", "-1", "1", "2026-11-17", 100),
		connector.Holding{AccountID: "tfsa", Ticker: "BTC", Currency: "", Quantity: "1", Unsupported: connector.SkipNoCurrency})
	c := h.enable()
	if c.Investments.Status != connections.InvestmentsOK || c.Investments.Skipped != 3 {
		t.Fatalf("investments = %+v", c.Investments)
	}
	ps := h.positions("ann")
	if len(ps) != 3 {
		t.Fatalf("positions = %v", ps)
	}
	x := ps["XEQT"]
	if x.Quantity != "10" || x.CostBasis.Minor() != 29000 || x.Value == nil || x.Value.Minor() != 30500 || x.Gain == nil || x.Gain.Minor() != 1500 ||
		x.Price == nil || x.Price.Source != "connector" || x.Price.Date != "2026-11-17" || x.Security.ISIN != "CA46435G1054" || x.Security.Kind != "etf" {
		t.Fatalf("xeqt = %+v", x)
	}
	v := ps["VFV"]
	if !v.CostUnknown || v.Gain != nil || v.Return != nil || v.Value == nil || v.Value.Minor() != 50000 {
		t.Fatalf("vfv = %+v", v)
	}
	if c := ps["CASH-CAD"]; c.Security.Kind != "cash" || c.Value == nil || c.Value.Minor() != 25000 || c.Gain != nil {
		t.Fatalf("cash = %+v", c)
	}
	val := ok[portfolio.Valuation](t)(h.valuation("ann"))
	if val.Source != portfolio.PositionsFromConnector || val.SyncedAt.IsZero() || val.SnapshotDate != "2026-11-17" ||
		val.Value.Minor() != 30500+50000+25000 || val.Cost.Minor() != 29000 || val.Gain.Minor() != 1500 { // cash: value only
		t.Fatalf("valuation = %+v", val)
	}
	// idempotent: the same snapshot again changes nothing
	h.advance(time.Hour)
	ok[connections.SyncResult](t)(h.sync("ann", h.conn.ID))
	if got := h.positions("ann"); len(got) != 3 || got["XEQT"].Quantity != "10" {
		t.Fatalf("after second sync = %v", got)
	}
	// changed quantity and price, VFV sold out, a new holding, an overdrawn cash balance kept as a liability
	h.snapshot(hold("XEQT", "Equity ETF", "etf", "12", "31", "2026-11-17", 35000), hold("ZAG", "Bond ETF", "etf", "3", "14", "2026-11-17", 4000),
		connector.Holding{AccountID: "tfsa", Ticker: "CUR:CAD", Name: "Cash", Type: "cash", Cash: true, Currency: "CAD", Quantity: "-40", Price: "1"})
	h.advance(time.Hour)
	ok[connections.SyncResult](t)(h.sync("ann", h.conn.ID))
	ps = h.positions("ann")
	if len(ps) != 3 || ps["VFV"].Quantity != "" || ps["XEQT"].Quantity != "12" || ps["XEQT"].CostBasis.Minor() != 35000 ||
		ps["XEQT"].Value.Minor() != 37200 || ps["ZAG"].Quantity != "3" || ps["CASH-CAD"].Quantity != "-40" || ps["CASH-CAD"].Value.Minor() != -4000 {
		t.Fatalf("after reconcile = %v", ps)
	}
	// the Security keeps its identity (ISIN kept) and is ann's: with an identifier or not, bob learns nothing of it by
	// searching or typing it, and what bob types changes nothing for ann (#186)
	secs := ok[[]portfolio.Security](t)(h.pf.SearchSecurities(ctx, "ann", "XEQT"))
	if len(secs) != 1 || secs[0].ISIN != "CA46435G1054" {
		t.Fatalf("securities = %+v", secs)
	}
	if secs := ok[[]portfolio.Security](t)(h.pf.SearchSecurities(ctx, "bob", "")); len(secs) != 0 {
		t.Fatalf("bob lists what ann holds: %+v", secs)
	}
	for _, sym := range []string{"XEQT", "ZAG"} {
		got := ok[portfolio.Security](t)(h.pf.CreateSecurity(ctx, "bob", portfolio.SecurityInput{Symbol: sym, Name: "BOB WAS HERE", Currency: "CAD", Kind: "stock"}))
		if got.ID == ps[sym].Security.ID || got.Kind != "stock" || got.ISIN != "" {
			t.Fatalf("bob's own = %+v, ann's %+v", got, ps[sym].Security)
		}
	}
	if after := h.positions("ann"); after["ZAG"].Security != ps["ZAG"].Security || after["XEQT"].Security != ps["XEQT"].Security {
		t.Fatalf("ann's securities changed: %+v", after)
	}
}

// #186: a typed kind never decides what a bank's holding is worth, whoever typed it.
func TestABanksKindWinsOverATypedOne(t *testing.T) {
	h := newHoldingsFixture(t)
	for _, who := range []string{"bob", "ann"} {
		ok[portfolio.Security](t)(h.pf.CreateSecurity(ctx, who, portfolio.SecurityInput{Symbol: "XEQT", Name: "Mine", Currency: "CAD", Kind: "cash"}))
	}
	h.snapshot(hold("XEQT", "Equity ETF", "etf", "10", "30", "2026-11-17", 29000))
	h.enable()
	p := h.positions("ann")["XEQT"]
	if p.Value == nil || p.Value.Minor() != 30000 || p.Security.Kind != "etf" || p.Security.Name != "Mine" {
		t.Fatalf("position = %+v", p)
	}
	if secs := ok[[]portfolio.Security](t)(h.pf.SearchSecurities(ctx, "bob", "")); len(secs) != 1 || secs[0].Kind != "cash" {
		t.Fatalf("bob's = %+v", secs)
	}
}

func TestMoreThanMaxHoldingsHasItsOwnFailureCode(t *testing.T) {
	h := newHoldingsFixture(t)
	var hs []connector.Holding
	for i := 0; i <= portfolio.MaxHoldingsPerAccount; i++ {
		hs = append(hs, hold(fmt.Sprintf("T%d", i), "x", "equity", "1", "1", "2026-11-17", 100))
	}
	h.snapshot(hs...)
	if c := h.enable(); c.Investments.Status != connections.InvestmentsError || c.Investments.ErrorCode != "TOO_MANY_HOLDINGS" {
		t.Fatalf("investments = %+v", c.Investments)
	}
}

func TestOperationsThatMoveFedPositionsAreRefusedOthersAreNot(t *testing.T) {
	h := newHoldingsFixture(t)
	h.snapshot(hold("XEQT", "Equity ETF", "etf", "10", "30", "2026-11-17", 29000))
	// a manual buy before the feed: kept as an Operation, ignored for Positions afterwards (no double count)
	sec := ok[portfolio.Security](t)(h.pf.CreateSecurity(ctx, "ann", portfolio.SecurityInput{Symbol: "XEQT", Name: "Equity ETF", Currency: "CAD", Kind: "etf"}))
	ok[portfolio.Operation](t)(h.pf.RecordOperation(ctx, "ann", h.acct, portfolio.OperationInput{Kind: portfolio.Buy, Date: "2026-11-01",
		SecurityID: sec.ID, Quantity: "3", Price: "29"}))
	h.enable()
	if p := h.positions("ann")["XEQT"]; p.Quantity != "10" {
		t.Fatalf("manual buy double counted: %+v", p)
	}
	// before the day the feed began, the Operations decide (no history from the Connector)
	past := ok[portfolio.Valuation](t)(h.pf.AccountPortfolio(ctx, "ann", h.acct, "2026-11-10", "CAD"))
	if len(past.Positions) != 1 || past.Positions[0].Quantity != "3" {
		t.Fatalf("before fed_since = %+v", past.Positions)
	}
	_, err := h.pf.RecordOperation(ctx, "ann", h.acct, portfolio.OperationInput{Kind: portfolio.Buy, Date: "2026-11-02", SecurityID: sec.ID, Quantity: "1", Price: "30"})
	if !errors.Is(err, portfolio.ErrConnectorPositions) || !errors.Is(err, ledger.ErrConflict) {
		t.Fatalf("buy on a fed account: %v", err)
	}
	amt := cad(50000)
	ok[portfolio.Operation](t)(h.pf.RecordOperation(ctx, "ann", h.acct, portfolio.OperationInput{Kind: portfolio.Contribution, Date: "2026-11-03", Amount: &amt}))
	if p := h.positions("ann")["XEQT"]; p.Quantity != "10" {
		t.Fatalf("contribution moved positions: %+v", p)
	}
}

func TestHoldingsFailureNeverMarksTheTransactionSyncAndKeepsPositions(t *testing.T) {
	h := newHoldingsFixture(t)
	h.snapshot(hold("XEQT", "Equity ETF", "etf", "10", "30", "2026-11-17", 29000))
	h.enable()
	h.bank.FailHoldings(h.item, &connector.Error{Code: "INTERNAL_SERVER_ERROR"})
	h.bank.Added(h.item, tx("t1", "chq", -500, "2026-11-10", "COFFEE"))
	res := ok[connections.SyncResult](t)(h.sync("ann", h.conn.ID))
	if res.Status != connections.StatusOK || res.ErrorCode != "" || res.Added != 1 ||
		res.Investments.Status != connections.InvestmentsError || res.Investments.ErrorCode != "INTERNAL_SERVER_ERROR" {
		t.Fatalf("connection = %+v", res)
	}
	if p := h.positions("ann")["XEQT"]; p.Quantity != "10" {
		t.Fatalf("positions lost on failure: %+v", p)
	}
	h.bank.FailHoldings(h.item, nil)
	res = ok[connections.SyncResult](t)(h.sync("ann", h.conn.ID))
	if res.Investments.Status != connections.InvestmentsOK || res.Investments.ErrorCode != "" {
		t.Fatalf("investments = %+v", res.Investments)
	}
}

func TestPeriodicHoldingsAreBoundedToOncePerDay(t *testing.T) {
	h := newHoldingsFixture(t)
	h.snapshot(hold("XEQT", "Equity ETF", "etf", "10", "30", "2026-11-17", 29000))
	h.enable()
	base := h.bank.HoldingsCalls
	for i := 0; i < 3; i++ { // transaction syncs happen every 6 h, holdings do not
		h.advance(connections.SyncInterval + time.Minute)
		ok[struct{}](t)(struct{}{}, h.svc.SyncAll(ctx))
	}
	if h.bank.HoldingsCalls != base {
		t.Fatalf("calls within a day = %d", h.bank.HoldingsCalls-base)
	}
	h.advance(connections.SyncInterval)
	ok[struct{}](t)(struct{}{}, h.svc.SyncAll(ctx))
	if h.bank.HoldingsCalls != base+1 {
		t.Fatalf("calls after a day = %d", h.bank.HoldingsCalls-base)
	}
}

func TestNoInvestmentAccountMappedMeansNoProviderCall(t *testing.T) {
	f := newFixture(t)
	box, _ := secretbox.New(key(1))
	pf := portfolio.New(f.st, f.led, portfolio.Options{Now: f.clock})
	f.svc = connections.New(f.st, f.led, f.bank, box, connections.Options{Now: f.clock, Holdings: pf})
	c := f.connect("ann", "item-1", f.account("ann", "", "Chequing").ID)
	f.advance(2 * time.Minute)
	ok[connections.Connection](t)(f.svc.EnableInvestments(ctx, "ann", c.ID))
	ok[connections.SyncResult](t)(f.sync("ann", c.ID))
	if f.bank.HoldingsCalls != 0 {
		t.Fatalf("calls = %d", f.bank.HoldingsCalls)
	}
}

func TestFedHoldingsArePrivateToTheAccountOwner(t *testing.T) {
	h := newHoldingsFixture(t)
	h.snapshot(hold("XEQT", "Equity ETF", "etf", "10", "30", "2026-11-17", 29000))
	h.enable()
	if _, err := h.valuation("bob"); !errors.Is(err, ledger.ErrNotFound) {
		t.Fatalf("bob reads ann's account: %v", err)
	}
	pb := ok[portfolio.Portfolio](t)(h.pf.Portfolio(ctx, "bob", "", "", "CAD"))
	if len(pb.Accounts) != 0 || pb.Value.Minor() != 0 {
		t.Fatalf("bob's portfolio = %+v", pb)
	}
	sec := h.positions("ann")["XEQT"].Security
	if _, err := h.pf.PriceHistory(ctx, "bob", sec.ID, "", ""); !errors.Is(err, ledger.ErrNotFound) {
		t.Fatalf("bob reads the price history of ann's holding: %v", err)
	}
	if ps := ok[[]portfolio.Price](t)(h.pf.PriceHistory(ctx, "ann", sec.ID, "", "")); len(ps) != 1 || ps[0].Source != "connector" {
		t.Fatalf("ann's prices = %+v", ps)
	}
	// ann's connection is invisible to bob: he can neither ask for its consent nor opt it in
	if _, err := h.svc.UpdateLinkToken(ctx, "bob", h.conn.ID, true); !errors.Is(err, ledger.ErrNotFound) {
		t.Fatalf("bob's update link: %v", err)
	}
	if _, err := h.svc.EnableInvestments(ctx, "bob", h.conn.ID); !errors.Is(err, ledger.ErrNotFound) {
		t.Fatalf("bob enables investments: %v", err)
	}
	nw := ok[portfolio.NetWorth](t)(h.pf.NetWorth(ctx, "ann", "", "", "CAD"))
	if nw.Investments.Minor() != 30000 || len(nw.Incomplete) != 0 {
		t.Fatalf("ann's net worth = %+v", nw)
	}
	// a snapshot older than a week is not trusted as complete
	h.advance(portfolio.StaleFeedAfter + time.Hour)
	nw = ok[portfolio.NetWorth](t)(h.pf.NetWorth(ctx, "ann", "", "", "CAD"))
	if len(nw.Incomplete) != 1 || nw.Incomplete[0] != h.acct {
		t.Fatalf("stale snapshot net worth = %+v", nw)
	}
}

func TestUnlinkingReleasesTheFeedAtomically(t *testing.T) {
	h := newHoldingsFixture(t)
	h.snapshot(hold("XEQT", "Equity ETF", "etf", "10", "30", "2026-11-17", 29000))
	h.enable()
	if err := h.svc.Delete(ctx, "ann", h.conn.ID); err != nil {
		t.Fatal(err)
	}
	if v := ok[portfolio.Valuation](t)(h.valuation("ann")); v.Source != portfolio.PositionsFromOperations || len(v.Positions) != 0 {
		t.Fatalf("after unlink = %+v", v)
	}
	sec := ok[portfolio.Security](t)(h.pf.CreateSecurity(ctx, "ann", portfolio.SecurityInput{Symbol: "ZAG", Name: "Bonds", Currency: "CAD", Kind: "etf"}))
	ok[portfolio.Operation](t)(h.pf.RecordOperation(ctx, "ann", h.acct, portfolio.OperationInput{Kind: portfolio.Buy, Date: "2026-11-01",
		SecurityID: sec.ID, Quantity: "1", Price: "14"}))
}

// A snapshot that was fetched before the connection was unlinked, or the bank account remapped, writes nothing.
func TestASnapshotAppliedAfterUnlinkOrRemapIsDropped(t *testing.T) {
	h := newHoldingsFixture(t)
	hs := []connector.Holding{hold("XEQT", "Equity ETF", "etf", "10", "30", "2026-11-17", 29000)}
	ok[connections.Connection](t)(h.svc.MapAccounts(ctx, "ann", h.conn.ID, []connections.Mapping{{ExternalID: "tfsa", Ignore: true}}))
	if _, err := h.pf.ApplyHoldings(ctx, "ann", h.conn.ID, h.acct, hs); !errors.Is(err, portfolio.ErrConnectionGone) {
		t.Fatalf("after remap: %v", err)
	}
	if err := h.svc.Delete(ctx, "ann", h.conn.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := h.pf.ApplyHoldings(ctx, "ann", h.conn.ID, h.acct, hs); !errors.Is(err, portfolio.ErrConnectionGone) {
		t.Fatalf("after unlink: %v", err)
	}
	if v := ok[portfolio.Valuation](t)(h.valuation("ann")); v.Source != portfolio.PositionsFromOperations || len(v.Positions) != 0 {
		t.Fatalf("valuation = %+v", v)
	}
}

func TestFeedsWhoseConnectionIsGoneAreSwept(t *testing.T) {
	h := newHoldingsFixture(t)
	orphan := ok[ledger.Account](t)(h.led.CreateAccount(ctx, "ann", ledger.AccountInput{Name: "Orphan", Type: ledger.Investment,
		InvestmentSubtype: ledger.NonRegistered, Currency: "CAD", OpeningBalance: cad(0)}))
	// an interrupted unlink: the feed outlived its connection
	err := h.st.LedgerWrite(ctx, func(l store.Ledger) error {
		return l.PutFeed(ctx, store.FeedRow{AccountID: orphan.ID, ConnectionID: "gone", AsOf: "2026-11-17", SyncedAt: 1, FedSince: "2026-11-17"})
	})
	if err != nil {
		t.Fatal(err)
	}
	ok[struct{}](t)(struct{}{}, h.svc.SyncAll(ctx))
	if _, err := h.st.LedgerRead().Feed(ctx, orphan.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("orphan feed survived: %v", err)
	}
}

func TestFeedsOfAConnectorThatIsNotRunningAreReleased(t *testing.T) {
	h := newHoldingsFixture(t)
	h.snapshot(hold("XEQT", "Equity ETF", "etf", "10", "30", "2026-11-17", 29000))
	h.enable()
	if n := ok[int](t)(h.pf.ReleaseFeedsExcept(ctx, "plaid")); n != 0 { // the running connector's feeds stay
		t.Fatalf("released %d feeds of the running connector", n)
	}
	if n := ok[int](t)(h.pf.ReleaseFeedsExcept(ctx, "")); n != 1 { // no connection service: every feed goes
		t.Fatalf("released = %d", n)
	}
	if v := ok[portfolio.Valuation](t)(h.valuation("ann")); v.Source != portfolio.PositionsFromOperations || len(v.Positions) != 0 {
		t.Fatalf("valuation = %+v", v)
	}
}

func TestInvestmentsUnavailableIsRecordedAsInvalidProduct(t *testing.T) {
	h := newHoldingsFixture(t)
	h.bank.GrantInvestments(h.item)
	h.bank.FailHoldings(h.item, connector.ErrInvestmentsUnavailable)
	h.advance(2 * time.Minute)
	c := ok[connections.Connection](t)(h.svc.EnableInvestments(ctx, "ann", h.conn.ID))
	if c.Investments.Status != connections.InvestmentsError || c.Investments.ErrorCode != "INVALID_PRODUCT" || c.Status != connections.StatusOK {
		t.Fatalf("investments = %+v", c.Investments)
	}
}

func moved(id, kind, date, ticker, currency, qty, price, amount string) connector.Movement {
	return connector.Movement{ID: id, Kind: kind, Date: date, Currency: currency, Quantity: qty, Price: price, Amount: amount, Fees: "0",
		Security: connector.Holding{AccountID: "tfsa", Ticker: ticker, Name: ticker, Type: "etf"}}
}

// What the bank says happened is listed, cannot be changed, never moves a Position, and tells the gain of the days before (ADR 0027).
func TestMovementsTellThePastOfAFedAccount(t *testing.T) {
	h := newHoldingsFixture(t)
	h.snapshot(hold("XEQT", "Equity ETF", "etf", "10", "30", "2026-11-17", 29000))
	h.bank.SetMovements(h.item,
		moved("m1", connector.MovementDividend, "2026-11-10", "XEQT", "CAD", "", "", "5"),
		moved("m2", connector.MovementBuy, "2026-11-12", "XEQT", "CAD", "1", "25", "25"),
		moved("m3", connector.MovementSell, "2026-11-14", "XEQT", "CAD", "2", "28", "56"))
	h.enable()
	for range 2 { // the second time, nothing new
		ops := ok[[]portfolio.Operation](t)(h.pf.Operations(ctx, "ann", h.acct, portfolio.OperationQuery{}))
		if len(ops) != 3 || ops[1].ExternalID != "m2" || ops[1].Amount.Minor() != 2500 {
			t.Fatalf("operations = %+v", ops)
		}
		if p := h.positions("ann")["XEQT"]; p.Quantity != "10" {
			t.Fatalf("a movement was counted: %+v", p)
		}
		if err := h.pf.DeleteOperation(ctx, "ann", h.acct, ops[0].ID); !errors.Is(err, portfolio.ErrConnectorPositions) {
			t.Fatalf("a reported Operation was deleted: %v", err)
		}
		h.advance(2 * time.Minute)
		ok[connections.SyncResult](t)(h.sync("ann", h.conn.ID))
	}
	sec := h.positions("ann")["XEQT"].Security
	if err := h.st.LedgerWrite(ctx, func(l store.Ledger) error {
		return l.PutConnectorPrices(ctx, []store.PriceRow{{SecurityID: sec.ID, Date: "2026-11-01", Price: "28"}})
	}); err != nil {
		t.Fatal(err)
	}
	hist := ok[[]portfolio.GainPoint](t)(h.pf.GainHistory(ctx, "ann", "", h.acct, "", "CAD"))
	if len(hist) == 0 || hist[0].Date != "2026-11-10" {
		t.Fatalf("history = %+v", hist)
	}
	// today 10 cost 290; before the sale of 2, 12 cost 348; before the buy at 25, 11 cost 323
	for _, w := range []struct {
		i           int
		value, cost int64
	}{{0, 30800, 32300}, {2, 33600, 34800}, {4, 28000, 29000}} {
		if p := hist[w.i]; p.Value.Minor() != w.value || p.Cost.Minor() != w.cost {
			t.Errorf("%s = %+v", p.Date, p)
		}
	}
	// the bank forgets its oldest movements: they stay
	h.bank.SetMovements(h.item, moved("m3", connector.MovementSell, "2026-11-14", "XEQT", "CAD", "2", "28", "56"))
	h.advance(2 * time.Minute)
	ok[connections.SyncResult](t)(h.sync("ann", h.conn.ID))
	if hist = ok[[]portfolio.GainPoint](t)(h.pf.GainHistory(ctx, "ann", "", h.acct, "", "CAD")); hist[0].Date != "2026-11-10" {
		t.Fatalf("history shrank to %s", hist[0].Date)
	}
	// a transfer of an unknown cost: nothing is told of the days up to it
	h.bank.SetMovements(h.item, moved("m4", connector.MovementOther, "2026-11-15", "XEQT", "CAD", "", "", "0"),
		moved("m3", connector.MovementSell, "2026-11-14", "XEQT", "CAD", "2", "28", "56"))
	h.advance(2 * time.Minute)
	ok[connections.SyncResult](t)(h.sync("ann", h.conn.ID))
	if hist = ok[[]portfolio.GainPoint](t)(h.pf.GainHistory(ctx, "ann", "", h.acct, "", "CAD")); hist[0].Date != "2026-11-16" {
		t.Fatalf("history starts on %s", hist[0].Date)
	}
	if err := h.svc.Delete(ctx, "ann", h.conn.ID); err != nil {
		t.Fatal(err)
	}
	if ops := ok[[]portfolio.Operation](t)(h.pf.Operations(ctx, "ann", h.acct, portfolio.OperationQuery{})); len(ops) != 0 {
		t.Fatalf("left after the unlink: %+v", ops)
	}
}

// A bank may label with one currency figures that are in the other: the Price of the day tells (ADR 0019).
func TestMovementLabelledWithTheWrongCurrency(t *testing.T) {
	h := newHoldingsFixture(t)
	h.snapshot(hold("ACME", "Acme", "equity", "10", "140", "2026-11-17", 100000))
	h.enable()
	sec := h.positions("ann")["ACME"].Security
	if err := h.st.LedgerWrite(ctx, func(l store.Ledger) error {
		if err := l.SetTradingCurrency(ctx, sec.ID, "USD"); err != nil {
			return err
		}
		return l.PutPrices(ctx, []store.PriceRow{{SecurityID: sec.ID, Date: "2026-11-01", Price: "140", TradingPrice: "100", Source: "yahoo"}})
	}); err != nil {
		t.Fatal(err)
	}
	h.bank.SetMovements(h.item, moved("m1", connector.MovementBuy, "2026-11-10", "ACME", "USD", "1", "141", "141"),
		moved("m2", connector.MovementDividend, "2026-11-11", "ACME", "USD", "", "", "2"))
	h.advance(2 * time.Minute)
	ok[connections.SyncResult](t)(h.sync("ann", h.conn.ID))
	ops := ok[[]portfolio.Operation](t)(h.pf.Operations(ctx, "ann", h.acct, portfolio.OperationQuery{}))
	if len(ops) != 2 || ops[0].Amount.Currency().Code() != "CAD" || ops[0].Amount.Minor() != 14100 || ops[1].Amount.Minor() != 200 {
		t.Fatalf("operations = %+v", ops)
	}
}
