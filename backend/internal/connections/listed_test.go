package connections_test

import (
	"context"
	"errors"
	"net/url"
	"slices"
	"testing"
	"time"

	"github.com/Rombond/budgestify/backend/internal/connections"
	"github.com/Rombond/budgestify/backend/internal/connector"
	"github.com/Rombond/budgestify/backend/internal/ledger"
	"github.com/Rombond/budgestify/backend/internal/secretbox"
)

// What a Connector that lists periods and limits its reads needs of the service (ADR 0029). Synthetic data only.

// listingBank records what Sync is asked and can fail it alone.
type listingBank struct {
	*connector.FakeRedirect
	skips [][]string
	fail  error
}

func (b *listingBank) Sync(ctx context.Context, accessToken, cursor string, skip []string) (connector.SyncPage, error) {
	b.skips = append(b.skips, skip)
	if b.fail != nil {
		return connector.SyncPage{}, b.fail
	}
	return b.FakeRedirect.Sync(ctx, accessToken, cursor, skip)
}

func (f *fixture) listing(accounts ...connector.Account) (*listingBank, *connections.Service) {
	f.t.Helper()
	f.bank.AddItem("public-x", "bank-a", "Banque A", accounts...)
	b := &listingBank{FakeRedirect: connector.NewFakeRedirect(f.bank, "FR", connector.Bank{ID: "bank-a", Name: "Banque A"})}
	box, err := secretbox.New(key(1))
	if err != nil {
		f.t.Fatal(err)
	}
	return b, connections.New(f.st, f.led, connector.Set{{Info: connector.Info{ID: "red", Name: "Red", Countries: []string{"FR"},
		SyncInterval: 8 * time.Hour}, Connector: b}}, box, connections.Options{Now: f.clock})
}

func (f *fixture) login(svc *connections.Service, start func() (string, error)) connections.Connection {
	f.t.Helper()
	u := ok[*url.URL](f.t)(url.Parse(ok[string](f.t)(start())))
	return *ok[connections.HostedOutcome](f.t)(svc.FinishLogin(ctx, "ann", u.Query())).Connection
}

func (f *fixture) firstLogin(svc *connections.Service) connections.Connection {
	return f.login(svc, func() (string, error) { return svc.StartLogin(ctx, "ann", "red", "bank-a", "https://b.test") })
}

func chequing(id string) connector.Account {
	return connector.Account{ID: id, Name: id, Type: "depository", Currency: "CAD"}
}

func TestIgnoredAccountsAreNotAskedAndAFailedReplayWaitsForTheConnectorsInterval(t *testing.T) {
	f := newFixture(t)
	b, svc := f.listing(chequing("chq"), chequing("sav"))
	c := f.firstLogin(svc)
	ok[connections.Connection](t)(svc.MapAccounts(ctx, "ann", c.ID, []connections.Mapping{
		{ExternalID: "chq", AccountID: f.account("ann", "", "Everyday").ID}, {ExternalID: "sav", Ignore: true}}))
	ok[connections.SyncResult](t)(svc.Sync(ctx, "ann", c.ID))
	if len(b.skips) != 1 || !slices.Equal(b.skips[0], []string{"sav"}) {
		t.Fatalf("skipped = %v", b.skips)
	}

	if err := svc.Refresh(ctx, "ann", c.ID); err != nil {
		t.Fatal(err)
	}
	b.fail, b.skips = &connector.Error{Code: "ASPSP_ERROR"}, nil
	tick := func(want int) {
		t.Helper()
		f.advance(15 * time.Minute)
		if err := svc.SyncAll(ctx); err != nil || len(b.skips) != want {
			t.Fatalf("reads = %d, want %d (%v)", len(b.skips), want, err)
		}
	}
	tick(1)
	tick(1)
	tick(1)
	if err := svc.Refresh(ctx, "ann", c.ID); err != nil { // asked again: a new one starts at once
		t.Fatal(err)
	}
	tick(2)
	tick(2)
}

func TestALoginTheProviderForgotIsRepairedByANewOne(t *testing.T) {
	f := newFixture(t)
	b, svc := f.listing(chequing("chq"))
	c := f.firstLogin(svc)
	acc := f.account("ann", "", "Everyday")
	ok[connections.Connection](t)(svc.MapAccounts(ctx, "ann", c.ID, []connections.Mapping{{ExternalID: "chq", AccountID: acc.ID}}))
	b.fail = connector.ErrItemGone
	if _, err := svc.Sync(ctx, "ann", c.ID); !errors.Is(err, connections.ErrLoginRequired) {
		t.Fatalf("sync = %v", err)
	}
	if got := ok[connections.Connection](t)(svc.Connection(ctx, "ann", c.ID)); got.Status != connections.StatusLoginRequired {
		t.Fatalf("status = %s", got.Status)
	}
	b.fail = nil
	again := f.login(svc, func() (string, error) { return svc.StartRelogin(ctx, "ann", c.ID, "https://b.test") })
	if again.ID != c.ID || again.Accounts[0].AccountID != acc.ID {
		t.Fatalf("renewed = %+v", again)
	}
	ok[connections.SyncResult](t)(svc.Sync(ctx, "ann", c.ID))
}

func TestLinesOfABankLinkedAgainToAnotherAccountAreToldSkipped(t *testing.T) {
	f := newFixture(t)
	_, svc := f.listing(chequing("chq"))
	f.bank.Added("bank-a", tx("a1", "chq", -1234, "2026-11-01", "CORNER BAKERY"))
	link := func(name string) (connections.Connection, connections.SyncResult) {
		c := f.firstLogin(svc)
		ok[connections.Connection](t)(svc.MapAccounts(ctx, "ann", c.ID, []connections.Mapping{{ExternalID: "chq", AccountID: f.account("ann", "", name).ID}}))
		return c, ok[connections.SyncResult](t)(svc.Sync(ctx, "ann", c.ID))
	}
	c, r := link("Everyday")
	if r.Added != 1 {
		t.Fatalf("first = %+v", r.ImportResult)
	}
	if err := svc.Delete(ctx, "ann", c.ID); err != nil {
		t.Fatal(err)
	}
	if _, r = link("Other"); r.Added != 0 || r.ImportResult.Skipped[ledger.SkipForeign] != 1 || r.SkipReason != ledger.SkipForeign {
		t.Fatalf("second = %+v", r)
	}
}

func TestABalanceClosedYesterdayIsComparedWithoutTodaysLines(t *testing.T) {
	f := newFixture(t) // today is 2026-11-18
	acc := f.account("ann", "", "Everyday")
	b := bal(100000)
	b.ClosedOn, b.AsOf = "2026-11-17", time.Date(2026, 11, 17, 0, 0, 0, 0, time.UTC)
	c := f.connectWith("ann", "item-1", "depository", b, acc.ID)
	f.bank.Added("item-1", tx("a1", "chq", -1000, "2026-11-17", "CORNER BAKERY"), tx("a2", "chq", -5000, "2026-11-18", "GROCERIES"))
	ok[connections.SyncResult](t)(f.sync("ann", c.ID))
	ok[connections.SyncResult](t)(f.sync("ann", c.ID))
	check := func() {
		t.Helper()
		got := f.acct("ann", acc.ID)
		if got.OpeningBalance.Minor() != 101000 || got.Balance.Minor() != 95000 || got.Bank.Drift.Minor() != 0 || got.Bank.AlignOpening.Minor() != 101000 {
			t.Fatalf("opening %d balance %d bank %+v", got.OpeningBalance.Minor(), got.Balance.Minor(), got.Bank)
		}
	}
	check()
	if err := f.led.AlignBalance(ctx, "ann", acc.ID); err != nil {
		t.Fatal(err)
	}
	check()
}
