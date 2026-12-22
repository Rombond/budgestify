package connections_test

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/Rombond/budgestify/backend/internal/connections"
	"github.com/Rombond/budgestify/backend/internal/connector"
	"github.com/Rombond/budgestify/backend/internal/ledger"
	"github.com/Rombond/budgestify/backend/internal/money"
	"github.com/Rombond/budgestify/backend/internal/store"
)

// Bank balance, anchoring and Drift (ADR 0018). Synthetic data only.

func bal(minor int64) *connector.Balance { return &connector.Balance{Current: cad(minor)} }

// connectWith links a bank account of the given Plaid type reporting balance b, mapped to accountID.
func (f *fixture) connectWith(user, item, typ string, b *connector.Balance, accountID string) connections.Connection {
	f.t.Helper()
	f.bank.AddItem("public-"+item, item, "Example Credit Union",
		connector.Account{ID: "chq", Name: "Everyday", Type: typ, Currency: "CAD", Balance: b})
	c := ok[connections.Connection](f.t)(f.svc.Create(ctx, user, "public-"+item))
	return ok[connections.Connection](f.t)(f.svc.MapAccounts(ctx, user, c.ID, []connections.Mapping{{ExternalID: "chq", AccountID: accountID}}))
}

func (f *fixture) acct(user, id string) ledger.Account {
	return ok[ledger.Account](f.t)(f.led.AccountWithBalance(ctx, user, id))
}

type snapshot struct {
	OpeningBalance money.Amount `json:"openingBalance"`
	Source         string       `json:"source"`
}

// updates are the opening-balance changes in the Account's History, newest first.
func (f *fixture) updates(user, id string) (actors []string, snaps []snapshot) {
	for _, e := range ok[[]ledger.AuditEntry](f.t)(f.led.AccountHistory(ctx, user, id)) {
		if e.Action != "update" {
			continue
		}
		var s snapshot
		if err := json.Unmarshal(e.After, &s); err != nil {
			f.t.Fatal(err)
		}
		actors, snaps = append(actors, e.ActorID), append(snaps, s)
	}
	return
}

func TestFirstSyncAnchorsTheOpeningBalanceOnTheBankBalance(t *testing.T) {
	f := newFixture(t)
	acc := f.account("ann", "", "Everyday")
	ok[ledger.Transaction](t)(f.led.Record(ctx, "ann", ledger.TransactionInput{AccountID: acc.ID, Amount: cad(-10000),
		Date: "2026-11-09", Description: "typed by hand"}))
	c := f.connectWith("ann", "item-1", "depository", bal(100000), acc.ID)
	f.bank.Added("item-1", tx("a1", "chq", -1234, "2026-11-01", "CORNER BAKERY"), tx("a2", "chq", 5000, "2026-11-02", "REFUND"))
	ok[connections.SyncResult](t)(f.sync("ann", c.ID))
	// the first sync only stores the balance and notes the opening balance it would set: anchoring needs the same
	// figure at two consecutive syncs
	if got := f.acct("ann", acc.ID); got.OpeningBalance.Minor() != 0 || got.Bank == nil || got.Bank.AlignOpening.Minor() != 106234 {
		t.Fatalf("after first sync: %+v %+v", got.OpeningBalance, got.Bank)
	}
	ok[connections.SyncResult](t)(f.sync("ann", c.ID))

	got := f.acct("ann", acc.ID)
	// 1000.00 at the bank = opening + (-100.00 - 12.34 + 50.00)
	if got.OpeningBalance.Minor() != 106234 || got.Balance.Minor() != 100000 {
		t.Fatalf("opening %d balance %d", got.OpeningBalance.Minor(), got.Balance.Minor())
	}
	if got.Bank == nil || got.Bank.Balance.Minor() != 100000 || got.Bank.Drift.Minor() != 0 || got.Bank.Persistent || got.Bank.AsOf.IsZero() {
		t.Fatalf("bank = %+v", got.Bank)
	}
	actors, snaps := f.updates("ann", acc.ID)
	if len(snaps) != 1 || actors[0] != ledger.ConnectorActor || snaps[0].Source != ledger.SourceAnchor || snaps[0].OpeningBalance.Minor() != 106234 {
		t.Fatalf("history = %v %+v", actors, snaps)
	}

	// idempotent: syncing again with nothing new changes nothing and writes no History
	ok[connections.SyncResult](t)(f.sync("ann", c.ID))
	ok[connections.SyncResult](t)(f.sync("ann", c.ID))
	if after := f.acct("ann", acc.ID); after.OpeningBalance.Minor() != 106234 {
		t.Fatalf("opening after second sync = %d", after.OpeningBalance.Minor())
	}
	if _, snaps := f.updates("ann", acc.ID); len(snaps) != 1 {
		t.Fatalf("history entries = %d", len(snaps))
	}
}

func TestACreditCardAnchorsOnItsDebtBelowZero(t *testing.T) {
	f := newFixture(t)
	card := ok[ledger.Account](t)(f.led.CreateAccount(ctx, "ann", ledger.AccountInput{Name: "Card", Type: ledger.CreditCard,
		Currency: "CAD", OpeningBalance: cad(0)}))
	// the adapter hands over Plaid's "current" already negated for a credit account: owing 499.75 is -49975
	c := f.connectWith("ann", "item-1", "credit", bal(-49975), card.ID)
	f.bank.Added("item-1", tx("c1", "chq", -2000, "2026-11-01", "GROCERIES"))
	ok[connections.SyncResult](t)(f.sync("ann", c.ID))
	ok[connections.SyncResult](t)(f.sync("ann", c.ID))
	got := f.acct("ann", card.ID)
	if got.Balance.Minor() != -49975 || got.OpeningBalance.Minor() != -47975 || got.Bank.Drift.Minor() != 0 {
		t.Fatalf("card = opening %d balance %d bank %+v", got.OpeningBalance.Minor(), got.Balance.Minor(), got.Bank)
	}
}

func TestAHandSetOpeningBalanceIsNeverRewrittenAutomaticallyButDriftCanBeAligned(t *testing.T) {
	f := newFixture(t)
	acc := ok[ledger.Account](t)(f.led.CreateAccount(ctx, "ann", ledger.AccountInput{Name: "Everyday", Type: ledger.Checking,
		Currency: "CAD", OpeningBalance: cad(30000)}))
	c := f.connectWith("ann", "item-1", "depository", bal(100000), acc.ID)
	f.bank.Added("item-1", tx("a1", "chq", -1000, "2026-11-01", "ONE"))
	ok[connections.SyncResult](t)(f.sync("ann", c.ID))
	got := f.acct("ann", acc.ID)
	if got.OpeningBalance.Minor() != 30000 || got.Bank.Drift.Minor() != 30000-1000-100000 || got.Bank.Persistent {
		t.Fatalf("after first sync: opening %d drift %+v", got.OpeningBalance.Minor(), got.Bank)
	}
	// the drift is flagged only once it has lasted two syncs and a day
	ok[connections.SyncResult](t)(f.sync("ann", c.ID))
	if f.acct("ann", acc.ID).Bank.Persistent {
		t.Fatal("drift over two syncs but under a day is not persistent yet")
	}
	f.advance(25 * time.Hour)
	ok[connections.SyncResult](t)(f.sync("ann", c.ID))
	if !f.acct("ann", acc.ID).Bank.Persistent {
		t.Fatal("drift over two syncs and a day should be persistent")
	}
	if _, snaps := f.updates("ann", acc.ID); len(snaps) != 0 {
		t.Fatalf("syncs rewrote the opening balance: %+v", snaps)
	}

	if err := f.led.AlignBalance(ctx, "ann", acc.ID); err != nil {
		t.Fatal(err)
	}
	got = f.acct("ann", acc.ID)
	if got.OpeningBalance.Minor() != 101000 || got.Balance.Minor() != 100000 || got.Bank.Drift.Minor() != 0 || got.Bank.Persistent {
		t.Fatalf("after align: opening %d balance %d bank %+v", got.OpeningBalance.Minor(), got.Balance.Minor(), got.Bank)
	}
	actors, snaps := f.updates("ann", acc.ID)
	if len(snaps) != 1 || actors[0] != "ann" || snaps[0].Source != ledger.SourceAlign {
		t.Fatalf("history = %v %+v", actors, snaps)
	}
	// idempotent
	if err := f.led.AlignBalance(ctx, "ann", acc.ID); err != nil {
		t.Fatal(err)
	}
	if _, snaps := f.updates("ann", acc.ID); len(snaps) != 1 {
		t.Fatalf("second align wrote History: %d", len(snaps))
	}

	// the bank balance moves, a later sync shows the new drift and the user's hand edit stays untouched
	f.bank.SetBalance("item-1", "chq", bal(90000))
	ok[connections.SyncResult](t)(f.sync("ann", c.ID))
	got = f.acct("ann", acc.ID)
	if got.OpeningBalance.Minor() != 101000 || got.Bank.Drift.Minor() != 10000 || got.Bank.Persistent {
		t.Fatalf("after bank change: opening %d bank %+v", got.OpeningBalance.Minor(), got.Bank)
	}
}

func TestAlignBalancePermissionsAndPreconditions(t *testing.T) {
	f := newFixture(t)
	h := ok[ledger.Household](t)(f.led.CreateHousehold(ctx, "ann", ledger.HouseholdInput{Name: "Home", ReferenceCurrency: "CAD"}))
	if err := f.led.InviteMember(ctx, "ann", h.ID, "bob", ledger.RoleMember, ""); err != nil {
		t.Fatal(err)
	}
	inv := ok[[]ledger.HouseholdInvitation](t)(f.led.HouseholdInvitations(ctx, "bob"))
	ok[ledger.Household](t)(f.led.AcceptHouseholdInvitation(ctx, "bob", inv[0].ID))
	joint, mine := f.account("ann", h.ID, "Joint"), f.account("ann", "", "Mine")

	// no bank mapping yet: nothing to align on
	if err := f.led.AlignBalance(ctx, "ann", joint.ID); !errors.Is(err, ledger.ErrConflict) {
		t.Fatalf("unlinked align = %v", err)
	}
	c := f.connectWith("ann", "item-1", "depository", bal(250000), joint.ID)
	if err := f.led.AlignBalance(ctx, "ann", joint.ID); !errors.Is(err, ledger.ErrConflict) {
		t.Fatalf("align before any sync = %v", err)
	}
	ok[connections.SyncResult](t)(f.sync("ann", c.ID))

	// a plain Member sees the joint Account but neither the bank balance nor the action; a stranger sees nothing
	if got := f.acct("bob", joint.ID); got.Bank != nil {
		t.Fatalf("member sees the bank balance: %+v", got.Bank)
	}
	if err := f.led.AlignBalance(ctx, "bob", joint.ID); !errors.Is(err, ledger.ErrForbidden) {
		t.Fatalf("member align = %v", err)
	}
	if err := f.led.AlignBalance(ctx, "bob", mine.ID); !errors.Is(err, ledger.ErrNotFound) {
		t.Fatalf("stranger align = %v", err)
	}
	for _, a := range ok[[]ledger.Account](t)(f.led.AccountsWithBalance(ctx, "bob")) {
		if a.Bank != nil {
			t.Fatalf("list shows %s's bank balance to a member", a.Name)
		}
	}
	if f.acct("ann", joint.ID).Bank == nil {
		t.Fatal("the admin should see it")
	}

	// unlinking the connection removes the bank balance
	if err := f.svc.Delete(ctx, "ann", c.ID); err != nil {
		t.Fatal(err)
	}
	if got := f.acct("ann", joint.ID); got.Bank != nil {
		t.Fatalf("bank balance after unlink: %+v", got.Bank)
	}
	if err := f.led.AlignBalance(ctx, "ann", joint.ID); !errors.Is(err, ledger.ErrConflict) {
		t.Fatalf("align after unlink = %v", err)
	}
}

func TestInvestmentAccountsHaveNoBankBalance(t *testing.T) {
	f := newFixture(t)
	inv := ok[ledger.Account](t)(f.led.CreateAccount(ctx, "ann", ledger.AccountInput{Name: "TFSA", Type: ledger.Investment,
		InvestmentSubtype: ledger.TFSA, Currency: "CAD", OpeningBalance: cad(0)}))
	c := f.connectWith("ann", "item-1", "investment", bal(500000), inv.ID)
	ok[connections.SyncResult](t)(f.sync("ann", c.ID))
	if got := f.acct("ann", inv.ID); got.Bank != nil || got.OpeningBalance.Minor() != 0 {
		t.Fatalf("investment account anchored: %+v", got)
	}
	if err := f.led.AlignBalance(ctx, "ann", inv.ID); !errors.Is(err, ledger.ErrInvalid) {
		t.Fatalf("investment align = %v", err)
	}
}

// Anchoring waits for the provider's whole history, then for the same opening balance twice in a row.
func TestAnchoringWaitsForTheCompleteHistoryAndAStableOpeningBalance(t *testing.T) {
	f := newFixture(t)
	acc := f.account("ann", "", "Everyday")
	c := f.connectWith("ann", "item-1", "depository", bal(100000), acc.ID)
	f.bank.SetHistoryPending("item-1", true)
	f.bank.Added("item-1", tx("a1", "chq", -1234, "2026-11-01", "RECENT"))
	for range 3 {
		ok[connections.SyncResult](t)(f.sync("ann", c.ID))
	}
	if got := f.acct("ann", acc.ID); got.OpeningBalance.Minor() != 0 || got.Bank == nil || got.Bank.Balance.Minor() != 100000 {
		t.Fatalf("anchored on an incomplete history: opening %d bank %+v", got.OpeningBalance.Minor(), got.Bank)
	}

	// the older history arrives and the provider says it is complete: one sync notes the figure ...
	f.bank.Added("item-1", tx("old", "chq", 20000, "2025-12-01", "OLD PAY"))
	f.bank.SetHistoryPending("item-1", false)
	ok[connections.SyncResult](t)(f.sync("ann", c.ID))
	if f.acct("ann", acc.ID).OpeningBalance.Minor() != 0 {
		t.Fatal("anchored at the first complete sync")
	}
	// ... a line that moves it (the bank balance did not) delays anchoring by one sync
	f.bank.Added("item-1", tx("a2", "chq", -500, "2026-11-02", "ANOTHER"))
	ok[connections.SyncResult](t)(f.sync("ann", c.ID))
	if f.acct("ann", acc.ID).OpeningBalance.Minor() != 0 {
		t.Fatal("anchored on a figure that changed")
	}
	ok[connections.SyncResult](t)(f.sync("ann", c.ID))
	got := f.acct("ann", acc.ID)
	// 1000.00 = opening + (-12.34 + 200.00 - 5.00)
	if got.OpeningBalance.Minor() != 81734 || got.Balance.Minor() != 100000 || got.Bank.Drift.Minor() != 0 {
		t.Fatalf("opening %d balance %d bank %+v", got.OpeningBalance.Minor(), got.Balance.Minor(), got.Bank)
	}
}

// A line typed by hand in the last days may not be posted by the bank yet: it is not baked into the opening balance.
func TestRecentHandTypedLinesAreLeftOutOfAnAnchoring(t *testing.T) {
	f := newFixture(t)
	acc := f.account("ann", "", "Everyday")
	ok[ledger.Transaction](t)(f.led.Record(ctx, "ann", ledger.TransactionInput{AccountID: acc.ID, Amount: cad(-3000),
		Date: "2026-11-17", Description: "Hardware store"}))
	c := f.connectWith("ann", "item-1", "depository", bal(100000), acc.ID)
	ok[connections.SyncResult](t)(f.sync("ann", c.ID))
	ok[connections.SyncResult](t)(f.sync("ann", c.ID))
	got := f.acct("ann", acc.ID)
	if got.OpeningBalance.Minor() != 100000 || got.Balance.Minor() != 97000 || got.Bank.Drift.Minor() != -3000 || got.Bank.Persistent {
		t.Fatalf("opening %d balance %d bank %+v", got.OpeningBalance.Minor(), got.Balance.Minor(), got.Bank)
	}
	// the bank posts it: the typed line is adopted and the drift is gone, the opening balance never moved
	f.bank.Added("item-1", tx("a1", "chq", -3000, "2026-11-17", "HARDWARE STORE 42"))
	f.bank.SetBalance("item-1", "chq", bal(97000))
	r := ok[connections.SyncResult](t)(f.sync("ann", c.ID))
	got = f.acct("ann", acc.ID)
	if r.Adopted != 1 || got.OpeningBalance.Minor() != 100000 || got.Bank.Drift.Minor() != 0 {
		t.Fatalf("adopted %d opening %d bank %+v", r.Adopted, got.OpeningBalance.Minor(), got.Bank)
	}
}

// Two bank accounts into one Account have no single bank balance, even when one was stored before the second joined.
func TestAnAccountWithTwoMappingsHasNoBankBalance(t *testing.T) {
	f := newFixture(t)
	acc := f.account("ann", "", "Everyday")
	f.bank.AddItem("public-1", "item-1", "Example Credit Union",
		connector.Account{ID: "chq", Name: "Everyday", Type: "depository", Currency: "CAD", Balance: bal(100000)},
		connector.Account{ID: "sav", Name: "Savings", Type: "depository", Currency: "CAD", Balance: bal(5000)})
	c := ok[connections.Connection](t)(f.svc.Create(ctx, "ann", "public-1"))
	ok[connections.Connection](t)(f.svc.MapAccounts(ctx, "ann", c.ID, []connections.Mapping{
		{ExternalID: "chq", AccountID: acc.ID}, {ExternalID: "sav", Ignore: true}}))
	ok[connections.SyncResult](t)(f.sync("ann", c.ID))
	if f.acct("ann", acc.ID).Bank == nil {
		t.Fatal("one mapping should have a bank balance")
	}
	ok[connections.Connection](t)(f.svc.MapAccounts(ctx, "ann", c.ID, []connections.Mapping{
		{ExternalID: "chq", AccountID: acc.ID}, {ExternalID: "sav", AccountID: acc.ID}}))
	if got := f.acct("ann", acc.ID); got.Bank != nil {
		t.Fatalf("shared account shows a bank balance: %+v", got.Bank)
	}
	if err := f.led.AlignBalance(ctx, "ann", acc.ID); !errors.Is(err, ledger.ErrConflict) {
		t.Fatalf("align on a shared account = %v", err)
	}
	ok[connections.SyncResult](t)(f.sync("ann", c.ID))
	if f.acct("ann", acc.ID).Bank != nil {
		t.Fatal("a sync gave a shared account a bank balance")
	}
}

func TestABankAccountThatReportsNoBalanceClearsTheStoredOne(t *testing.T) {
	f := newFixture(t)
	acc := f.account("ann", "", "Everyday")
	c := f.connectWith("ann", "item-1", "depository", bal(100000), acc.ID)
	ok[connections.SyncResult](t)(f.sync("ann", c.ID))
	if f.acct("ann", acc.ID).Bank == nil {
		t.Fatal("no bank balance")
	}
	f.bank.SetBalance("item-1", "chq", nil)
	ok[connections.SyncResult](t)(f.sync("ann", c.ID))
	if got := f.acct("ann", acc.ID); got.Bank != nil {
		t.Fatalf("stale bank balance kept: %+v", got.Bank)
	}
	if err := f.led.AlignBalance(ctx, "ann", acc.ID); !errors.Is(err, ledger.ErrConflict) {
		t.Fatalf("align without a balance = %v", err)
	}
}

// A loan is never anchored automatically and never flagged: its balance does not follow its lines (interest).
func TestALoanIsNeverAnchoredOrFlaggedButCanBeAligned(t *testing.T) {
	f := newFixture(t)
	loan := ok[ledger.Account](t)(f.led.CreateAccount(ctx, "ann", ledger.AccountInput{Name: "Loan", Type: ledger.Loan,
		Currency: "CAD", OpeningBalance: cad(0)}))
	c := f.connectWith("ann", "item-1", "loan", bal(-900000), loan.ID)
	for range 3 {
		ok[connections.SyncResult](t)(f.sync("ann", c.ID))
		f.advance(25 * time.Hour)
	}
	got := f.acct("ann", loan.ID)
	if got.OpeningBalance.Minor() != 0 || got.Bank == nil || got.Bank.Drift.Minor() != 900000 || got.Bank.Persistent {
		t.Fatalf("loan: opening %d bank %+v", got.OpeningBalance.Minor(), got.Bank)
	}
	if err := f.led.AlignBalance(ctx, "ann", loan.ID); err != nil {
		t.Fatal(err)
	}
	if got := f.acct("ann", loan.ID); got.Balance.Minor() != -900000 || got.Bank.Drift.Minor() != 0 {
		t.Fatalf("aligned loan: %+v %+v", got.Balance, got.Bank)
	}
}

// An Account linked before ADR 0018 (legacy) keeps its opening balance through syncs: only the action changes it.
func TestALegacyAccountIsOnlyChangedByTheExplicitAction(t *testing.T) {
	f := newFixture(t)
	acc := f.account("ann", "", "Everyday")
	if err := f.st.LedgerWrite(ctx, func(l store.Ledger) error {
		if err := l.PutBankBalance(ctx, store.BankBalanceRow{AccountID: acc.ID, Currency: "CAD"}); err != nil {
			return err
		}
		return l.SetAnchor(ctx, acc.ID, store.AnchorLegacy, 1)
	}); err != nil {
		t.Fatal(err)
	}
	c := f.connectWith("ann", "item-1", "depository", bal(100000), acc.ID)
	f.bank.Added("item-1", tx("a1", "chq", -1234, "2026-11-01", "ONE"))
	for range 3 {
		ok[connections.SyncResult](t)(f.sync("ann", c.ID))
	}
	got := f.acct("ann", acc.ID)
	if got.OpeningBalance.Minor() != 0 || got.Bank == nil || got.Bank.Drift.Minor() != -101234 {
		t.Fatalf("legacy account changed by syncs: opening %d bank %+v", got.OpeningBalance.Minor(), got.Bank)
	}
	if err := f.led.AlignBalance(ctx, "ann", acc.ID); err != nil {
		t.Fatal(err)
	}
	if got := f.acct("ann", acc.ID); got.OpeningBalance.Minor() != 101234 || got.Bank.Drift.Minor() != 0 {
		t.Fatalf("after align: %d %+v", got.OpeningBalance.Minor(), got.Bank)
	}
}

// A full re-sync (DetailsOnly) never stores nor anchors a balance.
func TestADetailsOnlyImportLeavesBalancesUntouched(t *testing.T) {
	f := newFixture(t)
	acc := f.account("ann", "", "Everyday")
	c := f.connectWith("ann", "item-1", "depository", bal(100000), acc.ID)
	ok[connections.SyncResult](t)(f.sync("ann", c.ID))
	_, err := f.led.Import(ctx, ledger.ImportBatch{Owner: "ann", ConnectionID: c.ID, Targets: []string{acc.ID}, DetailsOnly: true,
		HistoryComplete: true, Balances: []ledger.ImportedBalance{{AccountID: acc.ID, ConnectionID: c.ID, ExternalID: "chq", Current: cad(5)}}})
	if err != nil {
		t.Fatal(err)
	}
	got := f.acct("ann", acc.ID)
	if got.Bank == nil || got.Bank.Balance.Minor() != 100000 || got.OpeningBalance.Minor() != 0 {
		t.Fatalf("details-only import changed balances: %+v opening %d", got.Bank, got.OpeningBalance.Minor())
	}
}

// While the provider still loads the history nothing is flagged and align is refused.
func TestWhileTheHistoryLoadsNoDriftIsFlaggedAndAlignIsRefused(t *testing.T) {
	f := newFixture(t)
	acc := ok[ledger.Account](t)(f.led.CreateAccount(ctx, "ann", ledger.AccountInput{Name: "Everyday", Type: ledger.Checking,
		Currency: "CAD", OpeningBalance: cad(30000)}))
	c := f.connectWith("ann", "item-1", "depository", bal(100000), acc.ID)
	f.bank.SetHistoryPending("item-1", true)
	ok[connections.SyncResult](t)(f.sync("ann", c.ID))
	f.advance(25 * time.Hour)
	ok[connections.SyncResult](t)(f.sync("ann", c.ID))
	got := f.acct("ann", acc.ID)
	if got.Bank == nil || !got.Bank.HistoryLoading || got.Bank.Persistent || got.Bank.Drift.Minor() == 0 {
		t.Fatalf("bank = %+v", got.Bank)
	}
	if err := f.led.AlignBalance(ctx, "ann", acc.ID); !errors.Is(err, ledger.ErrConflict) {
		t.Fatalf("align while loading = %v", err)
	}
	f.bank.SetHistoryPending("item-1", false)
	ok[connections.SyncResult](t)(f.sync("ann", c.ID))
	if got := f.acct("ann", acc.ID); got.Bank.HistoryLoading || !got.Bank.Persistent {
		t.Fatalf("after history completes: %+v", got.Bank)
	}
	if err := f.led.AlignBalance(ctx, "ann", acc.ID); err != nil {
		t.Fatal(err)
	}
}
