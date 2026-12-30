package connections_test

import (
	"bytes"
	"context"
	"errors"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/Rombond/budgestify/backend/internal/connections"
	"github.com/Rombond/budgestify/backend/internal/connector"
	"github.com/Rombond/budgestify/backend/internal/ledger"
	"github.com/Rombond/budgestify/backend/internal/money"
	"github.com/Rombond/budgestify/backend/internal/secretbox"
	"github.com/Rombond/budgestify/backend/internal/store"
)

// Synthetic bank data only (invented names and amounts).

var ctx = context.Background()

type fixture struct {
	t    *testing.T
	st   *store.Store
	led  *ledger.Service
	bank *connector.Fake
	svc  *connections.Service
	now  time.Time
	mu   sync.Mutex
}

func (f *fixture) clock() time.Time { f.mu.Lock(); defer f.mu.Unlock(); return f.now }
func (f *fixture) advance(d time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.now = f.now.Add(d)
}

func key(b byte) []byte { return bytes.Repeat([]byte{b}, 32) }

func newFixture(t *testing.T) *fixture {
	t.Helper()
	st, err := store.Open(ctx, "sqlite:"+filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	for _, login := range []string{"ann", "bob"} {
		if _, err := st.CreateUser(ctx, store.NewUser{User: store.User{ID: login, Login: login, DisplayName: login,
			Locale: "en", CreatedAt: 1, UpdatedAt: 1}, SkipInvitation: true}); err != nil {
			t.Fatal(err)
		}
	}
	f := &fixture{t: t, st: st, bank: connector.NewFake(), now: time.Date(2026, 11, 18, 12, 0, 0, 0, time.UTC)}
	f.led = ledger.New(st, ledger.Options{Now: f.clock})
	f.svc = f.service(f.bank, key(1))
	return f
}

func (f *fixture) service(c connector.Connector, k []byte, previous ...[]byte) *connections.Service {
	box, err := secretbox.New(k, previous...)
	if err != nil {
		f.t.Fatal(err)
	}
	return connections.New(f.st, f.led, connector.Set{{Info: connector.Info{ID: "plaid", Name: "Plaid"}, Connector: c}}, box, connections.Options{Now: f.clock})
}

func ok[T any](t *testing.T) func(T, error) T {
	return func(v T, err error) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
}

func cad(minor int64) money.Amount { a, _ := money.New(minor, "CAD"); return a }

func tx(id, account string, minor int64, date, desc string) connector.Transaction {
	return connector.Transaction{ID: id, AccountID: account, Amount: cad(minor), Date: date, Description: desc}
}

func (f *fixture) account(user, household, name string) ledger.Account {
	return ok[ledger.Account](f.t)(f.led.CreateAccount(ctx, user, ledger.AccountInput{HouseholdID: household, Name: name,
		Type: ledger.Checking, Currency: "CAD", OpeningBalance: cad(0)}))
}

// connect links item for user, mapping bank account "chq" to accountID.
func (f *fixture) connect(user, item, accountID string) connections.Connection {
	f.t.Helper()
	f.bank.AddItem("public-"+item, item, "Example Credit Union",
		connector.Account{ID: "chq", Name: "Everyday", Type: "depository", Currency: "CAD"})
	c := ok[connections.Connection](f.t)(f.svc.Create(ctx, user, "", "public-"+item))
	return ok[connections.Connection](f.t)(f.svc.MapAccounts(ctx, user, c.ID, []connections.Mapping{{ExternalID: "chq", AccountID: accountID}}))
}

func (f *fixture) sync(user, id string) (connections.SyncResult, error) {
	f.advance(2 * time.Minute) // under the manual rate limit
	return f.svc.Sync(ctx, user, id)
}

// lines are the non-deleted Transactions user sees on an Account, by description.
func (f *fixture) lines(user, accountID string) []ledger.Transaction {
	p := ok[ledger.Page](f.t)(f.led.Transactions(ctx, user, ledger.Filter{AccountID: accountID, Limit: 200}))
	return p.Transactions
}

func TestRelinkingABankAdoptsItsLinesInsteadOfImportingThemAgain(t *testing.T) {
	f := newFixture(t)
	acc := f.account("ann", "", "Everyday")
	typed := ok[ledger.Transaction](t)(f.led.Record(ctx, "ann", ledger.TransactionInput{AccountID: acc.ID, Amount: cad(-4200),
		Date: "2026-11-09", Description: "Hardware store"}))
	c := f.connect("ann", "item-1", acc.ID)
	f.bank.Added("item-1",
		tx("a1", "chq", -1234, "2026-11-01", "CORNER BAKERY #12"),
		tx("a2", "chq", -500, "2026-11-02", "BUS FARE"),
		tx("a3", "chq", -500, "2026-11-02", "BUS FARE"), // a twin: two real fares
		tx("a4", "chq", -999, "2026-11-03", "STREAMING"),
		tx("a5", "chq", -4200, "2026-11-10", "HARDWARE STORE 0042")) // the line ann typed by hand
	r := ok[connections.SyncResult](t)(f.sync("ann", c.ID))
	if r.Added != 4 || r.Adopted != 1 {
		t.Fatalf("first sync = %+v", r.ImportResult)
	}
	if n := len(f.lines("ann", acc.ID)); n != 5 {
		t.Fatalf("lines = %d, want 5 (the twins stay two, the typed line is adopted)", n)
	}
	// ann deletes one, categorises nothing else; then unlinks and links the same bank again
	var streaming string
	for _, l := range f.lines("ann", acc.ID) {
		if l.Description == "STREAMING" {
			streaming = l.ID
		}
	}
	if err := f.led.Delete(ctx, "ann", streaming); err != nil {
		t.Fatal(err)
	}
	before := f.lines("ann", acc.ID)
	if err := f.svc.Delete(ctx, "ann", c.ID); err != nil {
		t.Fatal(err)
	}

	// the new Item has new ids, a date shifted by a day, slightly different descriptions, and twins again
	c2 := f.connect("ann", "item-2", acc.ID)
	f.bank.Added("item-2",
		tx("b1", "chq", -1234, "2026-11-02", "Corner Bakery"),
		tx("b2", "chq", -500, "2026-11-02", "BUS FARE"),
		tx("b3", "chq", -500, "2026-11-02", "BUS FARE"),
		tx("b4", "chq", -999, "2026-11-03", "STREAMING"),
		tx("b5", "chq", -4200, "2026-11-10", "HARDWARE STORE 0042"),
		tx("b6", "chq", -500, "2026-11-02", "BUS FARE"), // a third fare that day: genuinely new
		tx("b7", "chq", -1234, "2026-11-08", "CORNER BAKERY"))
	r = ok[connections.SyncResult](t)(f.sync("ann", c2.ID))
	if r.Added != 2 || r.Adopted != 4 || r.ImportResult.Skipped[ledger.SkipAdoptedGone] != 1 {
		t.Fatalf("relink sync = %+v", r.ImportResult)
	}
	after := f.lines("ann", acc.ID)
	if len(after) != len(before)+2 {
		t.Fatalf("lines after relink = %d, want %d", len(after), len(before)+2)
	}
	kept := map[string]ledger.Transaction{}
	for _, l := range after {
		kept[l.ID] = l
	}
	for _, l := range before {
		if k, ok := kept[l.ID]; !ok || k.Description != l.Description || k.Date != l.Date || k.Amount != l.Amount {
			t.Fatalf("line %s changed by the relink: %+v → %+v", l.ID, l, k)
		}
	}
	if _, ok := kept[typed.ID]; !ok {
		t.Fatal("the typed line was replaced")
	}
	// syncing again is idempotent
	r = ok[connections.SyncResult](t)(f.sync("ann", c2.ID))
	if r.Added != 0 || r.Adopted != 0 || r.Updated != 0 {
		t.Fatalf("second relink sync = %+v", r.ImportResult)
	}
}

func TestTwinsStayTwoLinesAndAnAccountTakesOneLiveConnection(t *testing.T) {
	f := newFixture(t)
	acc := f.account("ann", "", "Everyday")
	c1 := f.connect("ann", "item-1", acc.ID)
	f.bank.Added("item-1", tx("a1", "chq", -500, "2026-11-02", "BUS FARE"), tx("a2", "chq", -500, "2026-11-02", "BUS FARE"),
		connector.Transaction{ID: "a3", AccountID: "chq", Date: "2026-11-02", Description: "COINS", Unsupported: connector.SkipNoCurrency})
	r := ok[connections.SyncResult](t)(f.sync("ann", c1.ID))
	if r.Added != 2 || r.ImportResult.Skipped[connector.SkipNoCurrency] != 1 {
		t.Fatalf("sync = %+v", r.ImportResult)
	}
	if got := ok[connections.Connection](t)(f.svc.Connection(ctx, "ann", c1.ID)); got.Skipped != 1 || got.SkipReason != connector.SkipNoCurrency {
		t.Fatalf("connection skip count = %+v", got)
	}
	// one absurd amount is skipped, the rest of the sync goes on (issue #209)
	f.bank.Added("item-1", tx("a4", "chq", 9_000_000_000_000_000_000, "2026-11-02", "GLITCH"), tx("a5", "chq", -100, "2026-11-02", "TEA"))
	r = ok[connections.SyncResult](t)(f.sync("ann", c1.ID))
	if r.Added != 1 || r.ImportResult.Skipped[ledger.SkipTooLarge] != 1 {
		t.Fatalf("sync with an absurd amount = %+v", r.ImportResult)
	}
	f.bank.RemovedTx("item-1", "a5")
	ok[connections.SyncResult](t)(f.sync("ann", c1.ID))
	// a second live connection onto the same Account would import every line twice: refused
	f.bank.AddItem("public-item-2", "item-2", "Other", connector.Account{ID: "chq", Name: "Everyday", Type: "depository", Currency: "CAD"})
	c2 := ok[connections.Connection](t)(f.svc.Create(ctx, "ann", "", "public-item-2"))
	if _, err := f.svc.MapAccounts(ctx, "ann", c2.ID, []connections.Mapping{{ExternalID: "chq", AccountID: acc.ID}}); !errors.Is(err, connections.ErrAlreadyLinked) {
		t.Fatalf("second link onto the account = %v", err)
	}
	// remapping the first connection elsewhere: its known lines on the old Account are no longer touched
	other := f.account("ann", "", "Other")
	ok[connections.Connection](t)(f.svc.MapAccounts(ctx, "ann", c1.ID, []connections.Mapping{{ExternalID: "chq", AccountID: other.ID}}))
	f.bank.Modified("item-1", tx("a1", "chq", -600, "2026-11-02", "BUS FARE"))
	f.bank.RemovedTx("item-1", "a2")
	r = ok[connections.SyncResult](t)(f.sync("ann", c1.ID))
	if r.Updated != 0 || r.Removed != 0 || r.ImportResult.Skipped[ledger.SkipForeign] != 2 || len(f.lines("ann", acc.ID)) != 2 {
		t.Fatalf("after remap = %+v", r.ImportResult)
	}
}

func TestATargetTheUserMayNoLongerWriteToBlocksTheSyncAndBecomesUnmapped(t *testing.T) {
	f := newFixture(t)
	h := ok[ledger.Household](t)(f.led.CreateHousehold(ctx, "ann", ledger.HouseholdInput{Name: "Home", ReferenceCurrency: "CAD"}))
	if err := f.led.InviteMember(ctx, "ann", h.ID, "bob", ledger.RoleAdmin, ""); err != nil {
		t.Fatal(err)
	}
	inv := ok[[]ledger.HouseholdInvitation](t)(f.led.HouseholdInvitations(ctx, "bob"))
	ok[ledger.Household](t)(f.led.AcceptHouseholdInvitation(ctx, "bob", inv[0].ID))
	joint := f.account("ann", h.ID, "Joint")
	c := f.connect("bob", "item-1", joint.ID)
	f.bank.Added("item-1", tx("a1", "chq", -100, "2026-11-01", "ONE"))
	ok[connections.SyncResult](t)(f.sync("bob", c.ID))

	if err := f.led.RemoveMember(ctx, "ann", h.ID, "bob"); err != nil {
		t.Fatal(err)
	}
	f.bank.Added("item-1", tx("a2", "chq", -200, "2026-11-02", "TWO"))
	if _, err := f.sync("bob", c.ID); !errors.Is(err, ledger.ErrConflict) {
		t.Fatalf("sync after removal = %v", err)
	}
	if n := len(f.lines("ann", joint.ID)); n != 1 {
		t.Fatalf("joint lines = %d, want 1", n)
	}
	got := ok[connections.Connection](t)(f.svc.Connection(ctx, "bob", c.ID))
	if got.Accounts[0].AccountID != "" || got.Accounts[0].Ignored {
		t.Fatalf("mapping kept: %+v", got.Accounts[0])
	}
	// the cursor did not move: mapped again to his own Account, TWO arrives
	mine := f.account("bob", "", "Bob")
	ok[connections.Connection](t)(f.svc.MapAccounts(ctx, "bob", c.ID, []connections.Mapping{{ExternalID: "chq", AccountID: mine.ID}}))
	r := ok[connections.SyncResult](t)(f.sync("bob", c.ID))
	if r.Added != 1 || len(f.lines("bob", mine.ID)) != 1 {
		t.Fatalf("after remap = %+v", r.ImportResult)
	}

	// an archived target too (a new bank account appears meanwhile)
	f.bank.AddAccount("item-1", connector.Account{ID: "sav", Name: "Savings", Type: "depository", Currency: "CAD"})
	if _, err := f.led.UpdateAccount(ctx, "bob", mine.ID, ledger.AccountInput{Name: "Bob", Type: ledger.Checking,
		OpeningBalance: cad(0), Archived: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.sync("bob", c.ID); !errors.Is(err, ledger.ErrConflict) {
		t.Fatalf("sync into archived = %v", err)
	}
	// and mapping onto an archived Account is refused, atomically (the new Account of the same call is not kept)
	before := len(ok[[]ledger.Account](t)(f.led.Accounts(ctx, "bob")))
	_, err := f.svc.MapAccounts(ctx, "bob", c.ID, []connections.Mapping{{ExternalID: "chq", New: &connections.NewAccount{}},
		{ExternalID: "sav", AccountID: mine.ID}})
	if !errors.Is(err, ledger.ErrConflict) && !errors.Is(err, ledger.ErrInvalid) {
		t.Fatalf("map onto archived = %v", err)
	}
	if after := len(ok[[]ledger.Account](t)(f.led.Accounts(ctx, "bob"))); after != before {
		t.Fatalf("accounts %d → %d: mapping not atomic", before, after)
	}
}

// slowBank blocks Sync until released.
type slowBank struct {
	*connector.Fake
	entered, release chan struct{}
}

func (b slowBank) Sync(c context.Context, tok, cursor string, skip []string) (connector.SyncPage, error) {
	b.entered <- struct{}{}
	<-b.release
	return b.Fake.Sync(c, tok, cursor, skip)
}

func TestOneSyncPerConnectionAndManualSyncsAreRateLimited(t *testing.T) {
	f := newFixture(t)
	acc := f.account("ann", "", "Everyday")
	c := f.connect("ann", "item-1", acc.ID)
	slow := slowBank{Fake: f.bank, entered: make(chan struct{}), release: make(chan struct{})}
	svc := f.service(slow, key(1))
	done := make(chan error)
	go func() { _, err := svc.Sync(ctx, "ann", c.ID); done <- err }()
	<-slow.entered
	if _, err := svc.Sync(ctx, "ann", c.ID); !errors.Is(err, connections.ErrBusy) {
		t.Fatalf("concurrent sync = %v", err)
	}
	close(slow.release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	for i := range connections.SyncsPerWindow {
		if _, err := f.svc.Sync(ctx, "ann", c.ID); err != nil {
			t.Fatalf("sync %d: %v", i, err)
		}
	}
	if _, err := f.svc.Sync(ctx, "ann", c.ID); !errors.Is(err, connections.ErrThrottled) {
		t.Fatalf("over the limit = %v", err)
	}
	for range connections.LinksPerWindow {
		ok[connections.LinkFlow](t)(f.svc.LinkToken(ctx, "bob", ""))
	}
	if _, err := f.svc.LinkToken(ctx, "bob", ""); !errors.Is(err, connections.ErrThrottled) {
		t.Fatalf("link tokens over the limit = %v", err)
	}
	f.advance(connections.RateWindow)
	ok[connections.SyncResult](t)(f.svc.Sync(ctx, "ann", c.ID))
}

func TestKeyRotationAndUnreadableTokens(t *testing.T) {
	f := newFixture(t)
	acc := f.account("ann", "", "Everyday")
	c := f.connect("ann", "item-1", acc.ID) // sealed under key 1

	// a server with a new key and no previous one: marked, skipped by the periodic sync, still deletable
	lost := f.service(f.bank, key(2))
	if _, err := lost.Sync(ctx, "ann", c.ID); !errors.Is(err, connections.ErrRelinkRequired) {
		t.Fatalf("sync with lost key = %v", err)
	}
	if _, err := lost.UpdateLinkToken(ctx, "ann", c.ID, false); !errors.Is(err, connections.ErrRelinkRequired) {
		t.Fatalf("update link token with lost key = %v", err)
	}
	got := ok[connections.Connection](t)(lost.Connection(ctx, "ann", c.ID))
	if got.Status != connections.StatusError || got.ErrorCode != connections.TokenUnreadable {
		t.Fatalf("status = %+v", got)
	}

	// the periodic sync leaves it alone for a day, then tries again (a key may have come back)
	f.bank.Added("item-1", tx("a0", "chq", -50, "2026-10-30", "ZERO"))
	f.advance(connections.SyncInterval)
	_ = f.svc.SyncAll(ctx)
	if len(f.lines("ann", acc.ID)) != 0 {
		t.Fatal("unreadable connection retried before a day")
	}
	f.advance(24 * time.Hour)
	_ = f.svc.SyncAll(ctx) // f.svc has key 1: it opens again
	if len(f.lines("ann", acc.ID)) != 1 {
		t.Fatal("unreadable connection not retried after a day")
	}

	// rotation: key 2 with key 1 as previous opens and re-seals; then key 2 alone works
	rotated := f.service(f.bank, key(2), key(1))
	f.bank.Added("item-1", tx("a1", "chq", -100, "2026-11-01", "ONE"))
	f.advance(time.Minute)
	ok[connections.SyncResult](t)(rotated.Sync(ctx, "ann", c.ID))
	f.advance(time.Minute)
	ok[connections.SyncResult](t)(lost.Sync(ctx, "ann", c.ID))

	// a token nothing opens: Delete removes the connection here (the Item cannot be revoked)
	stranger := f.service(f.bank, key(3))
	if err := stranger.Delete(ctx, "ann", c.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Connection(ctx, "ann", c.ID); !errors.Is(err, ledger.ErrNotFound) {
		t.Fatalf("after delete = %v", err)
	}
	if len(f.bank.Removed) != 0 {
		t.Fatal("removed at the provider without a token")
	}
}

func TestPeriodicSyncRunsDueConnectionsAndSanitisesProviderCodes(t *testing.T) {
	f := newFixture(t)
	acc := f.account("ann", "", "Everyday")
	c := f.connect("ann", "item-1", acc.ID)
	f.bank.Added("item-1", tx("a1", "chq", -100, "2026-11-01", "ONE"))
	if err := f.svc.SyncAll(ctx); err != nil {
		t.Fatal(err)
	}
	f.bank.Added("item-1", tx("a2", "chq", -200, "2026-11-02", "TWO"))
	_ = f.svc.SyncAll(ctx) // not due yet
	if n := len(f.lines("ann", acc.ID)); n != 1 {
		t.Fatalf("lines = %d after a sync that was not due", n)
	}
	f.advance(connections.SyncInterval)
	_ = f.svc.SyncAll(ctx)
	if n := len(f.lines("ann", acc.ID)); n != 2 {
		t.Fatalf("lines = %d after a due sync", n)
	}

	f.bank.Fail("item-1", &connector.Error{Code: "weird code; DROP <b>" + string(bytes.Repeat([]byte("X"), 100))})
	f.advance(connections.SyncInterval)
	_ = f.svc.SyncAll(ctx)
	got := ok[connections.Connection](t)(f.svc.Connection(ctx, "ann", c.ID))
	if got.Status != connections.StatusError || len(got.ErrorCode) != 64 || got.ErrorCode[:16] != "WEIRDCODEDROPBXX" {
		t.Fatalf("code = %q", got.ErrorCode)
	}
}

// stuckBank never answers Sync before the deadline.
type stuckBank struct{ *connector.Fake }

func (b stuckBank) Sync(c context.Context, _, _ string, _ []string) (connector.SyncPage, error) {
	<-c.Done()
	return connector.SyncPage{}, c.Err()
}

func TestAManualSyncOutOfTimeRecordsNothingAndDeleteSurvivesAProviderFailure(t *testing.T) {
	f := newFixture(t)
	acc := f.account("ann", "", "Everyday")
	c := f.connect("ann", "item-1", acc.ID)
	stuck := f.service(stuckBank{f.bank}, key(1))
	short, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
	defer cancel()
	if _, err := stuck.Sync(short, "ann", c.ID); !errors.Is(err, connections.ErrSyncTimeout) {
		t.Fatalf("timed-out sync = %v", err)
	}
	rows := ok[[]store.BankConnectionRow](t)(f.st.BankConnectionsOf(ctx, "ann"))
	if rows[0].LastAttemptAt != 0 || rows[0].Status != connections.StatusOK {
		t.Fatalf("attempt recorded: %+v", rows[0])
	}

	// the provider fails to remove the login: deleted here anyway, and the Account is free for a new link
	f.bank.Fail("item-1", &connector.Error{Code: "INTERNAL_SERVER_ERROR"})
	if err := f.svc.Delete(ctx, "ann", c.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Connection(ctx, "ann", c.ID); !errors.Is(err, ledger.ErrNotFound) {
		t.Fatalf("after delete = %v", err)
	}
	f.connect("ann", "item-2", acc.ID)
}

func TestSyncCategorisesNewLinesWithRulesAndNeverOverwritesAUsersCategory(t *testing.T) {
	f := newFixture(t)
	acc := f.account("ann", "", "Everyday")
	food := ok[ledger.Category](t)(f.led.CreateCategory(ctx, "ann", ledger.CategoryInput{Name: "Food"})).ID
	mine := ok[ledger.Category](t)(f.led.CreateCategory(ctx, "ann", ledger.CategoryInput{Name: "Mine"})).ID
	ok[ledger.Rule](t)(f.led.CreateRule(ctx, "ann", ledger.RuleInput{Name: "Bakery", Contains: "bakery", Sign: ledger.SignOut, CategoryID: food}))
	c := f.connect("ann", "item-r", acc.ID)
	f.bank.Added("item-r", tx("r1", "chq", -1234, "2026-11-01", "CORNER BAKERY #12"), tx("r2", "chq", -500, "2026-11-02", "BUS FARE"))
	r := ok[connections.SyncResult](t)(f.sync("ann", c.ID))
	if r.Added != 2 || r.Categorised != 1 {
		t.Fatalf("sync = %+v", r.ImportResult)
	}
	cats := map[string]string{}
	var bakery ledger.Transaction
	for _, l := range f.lines("ann", acc.ID) {
		cats[l.Description] = l.CategoryID
		if l.CategoryID == food {
			bakery = l
		}
	}
	if cats["CORNER BAKERY #12"] != food || cats["BUS FARE"] != "" {
		t.Fatalf("categories = %v", cats)
	}
	// the user recategorises; a later provider update (new description) must not undo it, nor re-run the rules
	if _, err := f.led.Update(ctx, "ann", bakery.ID, ledger.TransactionInput{AccountID: acc.ID, Amount: bakery.Amount,
		Date: bakery.Date, Description: bakery.Description, CategoryID: mine}); err != nil {
		t.Fatal(err)
	}
	f.bank.Modified("item-r", tx("r1", "chq", -1234, "2026-11-01", "CORNER BAKERY #12 PARIS"))
	r = ok[connections.SyncResult](t)(f.sync("ann", c.ID))
	if r.Updated != 1 || r.Categorised != 0 {
		t.Fatalf("resync = %+v", r.ImportResult)
	}
	for _, l := range f.lines("ann", acc.ID) {
		if l.ID == bakery.ID && l.CategoryID != mine {
			t.Fatalf("category overwritten: %q", l.CategoryID)
		}
	}
	// importing the same lines again adds nothing (deduplication by provider id)
	f.bank.Added("item-r", tx("r1", "chq", -1234, "2026-11-01", "CORNER BAKERY #12 PARIS"))
	if r = ok[connections.SyncResult](t)(f.sync("ann", c.ID)); r.Added != 0 || len(f.lines("ann", acc.ID)) != 2 {
		t.Fatalf("duplicate import = %+v, %d lines", r.ImportResult, len(f.lines("ann", acc.ID)))
	}
}

func TestSyncLinksTheTwoLegsOfATransferBetweenTwoOfTheUsersAccounts(t *testing.T) {
	f := newFixture(t)
	chq, sav := f.account("ann", "", "Everyday"), f.account("ann", "", "Savings")
	food := ok[ledger.Category](t)(f.led.CreateCategory(ctx, "ann", ledger.CategoryInput{Name: "Food"})).ID
	ok[ledger.Rule](t)(f.led.CreateRule(ctx, "ann", ledger.RuleInput{Name: "Any", Sign: ledger.SignOut, CategoryID: food}))
	typed := ok[ledger.Transaction](t)(f.led.Record(ctx, "ann", ledger.TransactionInput{AccountID: sav.ID, Amount: cad(50000),
		Date: "2026-11-02", Description: "Top-up"}))
	c := f.connect("ann", "item-t", chq.ID)
	f.bank.Added("item-t", tx("t1", "chq", -50000, "2026-11-01", "VIREMENT EPARGNE"), tx("t2", "chq", -700, "2026-11-01", "COFFEE"))
	r := ok[connections.SyncResult](t)(f.sync("ann", c.ID))
	if r.Added != 2 || r.Transfers != 1 || r.Categorised != 1 {
		t.Fatalf("sync = %+v", r.ImportResult)
	}
	line := ok[ledger.Transaction](t)(f.led.Transaction(ctx, "ann", typed.ID))
	if line.TransferID == "" {
		t.Fatal("the typed leg was not linked")
	}
	for _, l := range f.lines("ann", chq.ID) {
		if l.Description == "VIREMENT EPARGNE" && (l.TransferID != line.TransferID || l.CategoryID != "") {
			t.Fatalf("imported leg = %+v", l)
		}
		if l.Description == "COFFEE" && (l.TransferID != "" || l.CategoryID != food) {
			t.Fatalf("coffee = %+v", l)
		}
	}
	// a wrong guess can be undone
	if err := f.led.UnlinkTransfer(ctx, "ann", typed.ID); err != nil {
		t.Fatal(err)
	}
	if l := ok[ledger.Transaction](t)(f.led.Transaction(ctx, "ann", typed.ID)); l.TransferID != "" {
		t.Fatal("still linked")
	}
}

func TestSyncDoesNotGuessATransferWhenTwoLinesCouldBeThePartner(t *testing.T) {
	f := newFixture(t)
	chq, sav := f.account("ann", "", "Everyday"), f.account("ann", "", "Savings")
	for _, d := range []string{"2026-11-01", "2026-11-02"} {
		ok[ledger.Transaction](t)(f.led.Record(ctx, "ann", ledger.TransactionInput{AccountID: sav.ID, Amount: cad(2000), Date: ledger.Date(d), Description: "in"}))
	}
	c := f.connect("ann", "item-a", chq.ID)
	f.bank.Added("item-a", tx("a1", "chq", -2000, "2026-11-01", "TRANSFER"))
	if r := ok[connections.SyncResult](t)(f.sync("ann", c.ID)); r.Transfers != 0 {
		t.Fatalf("sync = %+v", r.ImportResult)
	}
	// another user's account is never a partner
	bob := f.account("bob", "", "Bob")
	ok[ledger.Transaction](t)(f.led.Record(ctx, "bob", ledger.TransactionInput{AccountID: bob.ID, Amount: cad(700), Date: "2026-11-03", Description: "friend"}))
	f.bank.Added("item-a", tx("a2", "chq", -700, "2026-11-03", "FRIEND"))
	if r := ok[connections.SyncResult](t)(f.sync("ann", c.ID)); r.Transfers != 0 {
		t.Fatalf("sync = %+v", r.ImportResult)
	}
}

// detected is a Transfer found at import: a typed +minor on sav and the bank's -minor (external id extID) on chq.
func (f *fixture) detected(item, extID string, chq, sav ledger.Account, minor int64) (typed ledger.Transaction, c connections.Connection) {
	f.t.Helper()
	typed = ok[ledger.Transaction](f.t)(f.led.Record(ctx, "ann", ledger.TransactionInput{AccountID: sav.ID, Amount: cad(minor),
		Date: "2026-11-02", Description: "Top-up"}))
	c = f.connect("ann", item, chq.ID)
	f.bank.Added(item, tx(extID, "chq", -minor, "2026-11-01", "VIREMENT"))
	if r := ok[connections.SyncResult](f.t)(f.sync("ann", c.ID)); r.Transfers != 1 {
		f.t.Fatalf("no transfer detected: %+v", r.ImportResult)
	}
	return typed, c
}

func (f *fixture) get(id string) ledger.Transaction {
	return ok[ledger.Transaction](f.t)(f.led.Transaction(ctx, "ann", id))
}

func TestRelinkingAfterTransferDetectionAdoptsTheLegsInsteadOfImportingThemAgain(t *testing.T) {
	f := newFixture(t)
	chq, sav := f.account("ann", "", "Everyday"), f.account("ann", "", "Savings")
	_, c := f.detected("item-1", "t1", chq, sav, 500)
	if err := f.svc.Delete(ctx, "ann", c.ID); err != nil {
		t.Fatal(err)
	}
	c2 := f.connect("ann", "item-2", chq.ID)
	f.bank.Added("item-2", tx("u1", "chq", -500, "2026-11-01", "VIREMENT"))
	r := ok[connections.SyncResult](t)(f.sync("ann", c2.ID))
	lines := f.lines("ann", chq.ID)
	if r.Added != 0 || r.Adopted != 1 || len(lines) != 1 || lines[0].TransferID == "" {
		t.Fatalf("relink = %+v, lines %+v", r.ImportResult, lines)
	}
}

func TestAProviderChangeOrRemovalOfATransferLegUnlinksTheTransfer(t *testing.T) {
	f := newFixture(t)
	chq, sav := f.account("ann", "", "Everyday"), f.account("ann", "", "Savings")
	typed, c := f.detected("item-1", "t1", chq, sav, 500)
	leg := f.lines("ann", chq.ID)[0]
	f.bank.Modified("item-1", tx("t1", "chq", -600, "2026-11-01", "VIREMENT"))
	if r := ok[connections.SyncResult](t)(f.sync("ann", c.ID)); r.Updated != 1 {
		t.Fatalf("sync = %+v", r.ImportResult)
	}
	if f.get(leg.ID).TransferID != "" || f.get(typed.ID).TransferID != "" || f.get(leg.ID).Amount.Minor() != -600 {
		t.Fatal("the legs stayed linked after the amount changed")
	}
	// a removal leaves the other leg as an ordinary, live line
	chq2, sav2 := f.account("ann", "", "Everyday 2"), f.account("ann", "", "Savings 2")
	typed2, c2 := f.detected("item-2", "t2", chq2, sav2, 700)
	f.bank.RemovedTx("item-2", "t2")
	if r := ok[connections.SyncResult](t)(f.sync("ann", c2.ID)); r.Removed != 1 {
		t.Fatalf("sync = %+v", r.ImportResult)
	}
	if got := f.get(typed2.ID); got.TransferID != "" {
		t.Fatalf("the other leg is still a transfer leg: %+v", got)
	}
	if n := len(f.lines("ann", chq2.ID)); n != 0 {
		t.Fatalf("removed leg still listed: %d", n)
	}
}

func TestTransferCandidatesAreOnlyTheUsersOwnLines(t *testing.T) {
	f := newFixture(t)
	h := ok[ledger.Household](t)(f.led.CreateHousehold(ctx, "ann", ledger.HouseholdInput{Name: "Home", ReferenceCurrency: "CAD"}))
	chq, sav := f.account("ann", "", "Everyday"), f.account("ann", "", "Savings")
	joint := f.account("ann", h.ID, "Joint")
	yes := true
	// a Shared line on a personal Account, and a Personal charge on a joint one: neither is ann's own movement
	ok[ledger.Transaction](t)(f.led.Record(ctx, "ann", ledger.TransactionInput{AccountID: sav.ID, HouseholdID: h.ID, Shared: &yes,
		Amount: cad(700), Date: "2026-11-01", Description: "shared"}))
	who := "ann"
	ok[ledger.Transaction](t)(f.led.Record(ctx, "ann", ledger.TransactionInput{AccountID: joint.ID, PersonalChargeUserID: &who,
		Amount: cad(800), Date: "2026-11-01", Description: "charged"}))
	c := f.connect("ann", "item-s", chq.ID)
	f.bank.Added("item-s", tx("s1", "chq", -700, "2026-11-01", "A"), tx("s2", "chq", -800, "2026-11-01", "B"))
	if r := ok[connections.SyncResult](t)(f.sync("ann", c.ID)); r.Transfers != 0 {
		t.Fatalf("sync = %+v", r.ImportResult)
	}
	// a plain Shared line on a joint Account is a candidate
	ok[ledger.Transaction](t)(f.led.Record(ctx, "ann", ledger.TransactionInput{AccountID: joint.ID, Amount: cad(900), Date: "2026-11-01", Description: "joint in"}))
	f.bank.Added("item-s", tx("s3", "chq", -900, "2026-11-01", "C"))
	if r := ok[connections.SyncResult](t)(f.sync("ann", c.ID)); r.Transfers != 1 {
		t.Fatalf("joint sync = %+v", r.ImportResult)
	}
}

func TestTransferDetectionChecksTheCandidatesOwnWindowAndClearsTheirCategories(t *testing.T) {
	f := newFixture(t)
	chq, sav, cash := f.account("ann", "", "Everyday"), f.account("ann", "", "Savings"), f.account("ann", "", "Cash")
	// other (+2000 on the 3rd) has a twin partner (-2000 on the 1st) that only its own window sees
	ok[ledger.Transaction](t)(f.led.Record(ctx, "ann", ledger.TransactionInput{AccountID: sav.ID, Amount: cad(2000), Date: "2026-11-03", Description: "in"}))
	ok[ledger.Transaction](t)(f.led.Record(ctx, "ann", ledger.TransactionInput{AccountID: cash.ID, Amount: cad(-2000), Date: "2026-11-01", Description: "out"}))
	c := f.connect("ann", "item-w", chq.ID)
	f.bank.Added("item-w", tx("w1", "chq", -2000, "2026-11-05", "VIREMENT"))
	if r := ok[connections.SyncResult](t)(f.sync("ann", c.ID)); r.Transfers != 0 {
		t.Fatalf("ambiguous pair linked: %+v", r.ImportResult)
	}

	// a user's category on the other leg is cleared (audited); a rule's count is taken back when a later line
	// of the same import turns it into a leg
	food := ok[ledger.Category](t)(f.led.CreateCategory(ctx, "ann", ledger.CategoryInput{Name: "Food"})).ID
	ok[ledger.Rule](t)(f.led.CreateRule(ctx, "ann", ledger.RuleInput{Name: "Out", Sign: ledger.SignOut, CategoryID: food}))
	userCat := ok[ledger.Transaction](t)(f.led.Record(ctx, "ann", ledger.TransactionInput{AccountID: cash.ID, Amount: cad(300),
		Date: "2026-11-09", Description: "in", CategoryID: food}))
	f.bank.Added("item-w", tx("w2", "chq", -300, "2026-11-09", "VIREMENT 2"))
	r := ok[connections.SyncResult](t)(f.sync("ann", c.ID))
	if r.Transfers != 1 || r.Categorised != 0 || f.get(userCat.ID).CategoryID != "" || f.get(userCat.ID).TransferID == "" {
		t.Fatalf("sync = %+v, other = %+v", r.ImportResult, f.get(userCat.ID))
	}

	// two target accounts in one import: the earlier line is categorised, then linked by the later one
	c2 := ok[connections.Connection](t)(func() (connections.Connection, error) {
		f.bank.AddItem("public-two", "item-two", "Example Credit Union",
			connector.Account{ID: "a", Name: "A", Type: "depository", Currency: "CAD"},
			connector.Account{ID: "b", Name: "B", Type: "depository", Currency: "CAD"})
		c, err := f.svc.Create(ctx, "ann", "", "public-two")
		if err != nil {
			return c, err
		}
		return f.svc.MapAccounts(ctx, "ann", c.ID, []connections.Mapping{{ExternalID: "a", AccountID: f.account("ann", "", "A").ID},
			{ExternalID: "b", AccountID: f.account("ann", "", "B").ID}})
	}())
	f.bank.Added("item-two", tx("k1", "a", -450, "2026-11-12", "OUT"), tx("k2", "b", 450, "2026-11-12", "IN"))
	r = ok[connections.SyncResult](t)(f.sync("ann", c2.ID))
	if r.Added != 2 || r.Transfers != 1 || r.Categorised != 0 {
		t.Fatalf("two-account sync = %+v", r.ImportResult)
	}
}

func TestAProviderDateChangeKeepsTheTransferOnlyWithinTheDetectionWindow(t *testing.T) {
	f := newFixture(t)
	chq, sav := f.account("ann", "", "Everyday"), f.account("ann", "", "Savings")
	typed, c := f.detected("item-1", "t1", chq, sav, 500) // typed on the 2nd, imported on the 1st
	leg := f.lines("ann", chq.ID)[0]
	f.bank.Modified("item-1", tx("t1", "chq", -500, "2026-11-03", "VIREMENT"))
	ok[connections.SyncResult](t)(f.sync("ann", c.ID))
	if g := f.get(leg.ID); g.Date != "2026-11-03" || g.TransferID == "" || f.get(typed.ID).TransferID == "" {
		t.Fatalf("a one-day move broke the transfer: %+v", g)
	}
	f.bank.Modified("item-1", tx("t1", "chq", -500, "2026-11-20", "VIREMENT"))
	ok[connections.SyncResult](t)(f.sync("ann", c.ID))
	if f.get(leg.ID).TransferID != "" || f.get(typed.ID).TransferID != "" {
		t.Fatal("a far date kept the legs linked")
	}
}

func TestUnlinkingRestoresTheCategoriesLinkingCleared(t *testing.T) {
	f := newFixture(t)
	chq, sav := f.account("ann", "", "Everyday"), f.account("ann", "", "Savings")
	food := ok[ledger.Category](t)(f.led.CreateCategory(ctx, "ann", ledger.CategoryInput{Name: "Food"})).ID
	gift := ok[ledger.Category](t)(f.led.CreateCategory(ctx, "ann", ledger.CategoryInput{Name: "Gifts"})).ID
	ok[ledger.Rule](t)(f.led.CreateRule(ctx, "ann", ledger.RuleInput{Name: "Out", Sign: ledger.SignOut, CategoryID: food}))
	typed := ok[ledger.Transaction](t)(f.led.Record(ctx, "ann", ledger.TransactionInput{AccountID: sav.ID, Amount: cad(500),
		Date: "2026-11-02", Description: "Top-up", CategoryID: gift}))
	c := f.connect("ann", "item-1", chq.ID)
	f.bank.Added("item-1", tx("t1", "chq", -500, "2026-11-01", "VIREMENT"))
	if r := ok[connections.SyncResult](t)(f.sync("ann", c.ID)); r.Transfers != 1 {
		t.Fatalf("sync = %+v", r.ImportResult)
	}
	leg := f.lines("ann", chq.ID)[0]
	if f.get(typed.ID).CategoryID != "" || f.get(leg.ID).CategoryID != "" {
		t.Fatal("linking kept a category")
	}
	if err := f.led.UnlinkTransfer(ctx, "ann", typed.ID); err != nil {
		t.Fatal(err)
	}
	if got := f.get(typed.ID).CategoryID; got != gift {
		t.Fatalf("typed leg category = %q, want the user's", got)
	}
	if got := f.get(leg.ID).CategoryID; got != food {
		t.Fatalf("imported leg category = %q, want the rule's", got)
	}
	if got := f.get(typed.ID).CategorySource; got != "user" {
		t.Fatalf("typed leg source = %q, want user", got)
	}
	if got := f.get(leg.ID).CategorySource; got != "rule" {
		t.Fatalf("imported leg source = %q, want rule", got)
	}
}

func TestImportedLinesCategorisedByARuleHaveSourceRuleAndNoSourceWithoutCategory(t *testing.T) {
	f := newFixture(t)
	chq := f.account("ann", "", "Everyday")
	food := ok[ledger.Category](t)(f.led.CreateCategory(ctx, "ann", ledger.CategoryInput{Name: "Food"})).ID
	ok[ledger.Rule](t)(f.led.CreateRule(ctx, "ann", ledger.RuleInput{Name: "Coffee", Contains: "coffee", CategoryID: food}))
	c := f.connect("ann", "item-s", chq.ID)
	f.bank.Added("item-s", tx("s1", "chq", -700, "2026-11-01", "COFFEE"), tx("s2", "chq", -900, "2026-11-01", "GARAGE"))
	ok[connections.SyncResult](t)(f.sync("ann", c.ID))
	for _, l := range f.lines("ann", chq.ID) {
		switch l.Description {
		case "COFFEE":
			if l.CategorySource != "rule" {
				t.Fatalf("coffee source = %q", l.CategorySource)
			}
		case "GARAGE":
			if l.CategoryID != "" || l.CategorySource != "" {
				t.Fatalf("garage = %+v", l)
			}
		}
	}
}

// A row made by another connector (the server was switched) is left alone: no sync, map, delete or update link.
func TestOtherConnectorRowsAreUntouched(t *testing.T) {
	f := newFixture(t)
	acc := f.account("ann", "", "Chequing")
	c := f.connect("ann", "item-1", acc.ID)
	box, err := secretbox.New(key(1))
	if err != nil {
		t.Fatal(err)
	}
	other := connections.New(f.st, f.led, connector.Set{{Info: connector.Info{ID: "fake", Name: "Fake"}, Connector: connector.NewFake()}}, box, connections.Options{Now: f.clock})
	f.advance(2 * time.Minute)
	if _, err := other.Sync(ctx, "ann", c.ID); !errors.Is(err, connections.ErrWrongConnector) {
		t.Fatalf("sync: %v", err)
	}
	if _, err := other.UpdateLinkToken(ctx, "ann", c.ID, false); !errors.Is(err, connections.ErrWrongConnector) {
		t.Fatalf("link token: %v", err)
	}
	if _, err := other.MapAccounts(ctx, "ann", c.ID, []connections.Mapping{{ExternalID: "chq", Ignore: true}}); !errors.Is(err, connections.ErrWrongConnector) {
		t.Fatalf("map: %v", err)
	}
	if err := other.Delete(ctx, "ann", c.ID); !errors.Is(err, connections.ErrWrongConnector) {
		t.Fatalf("delete: %v", err)
	}
	// reading still works, the periodic sync skips it, and the original service still owns it
	if _, err := other.Connection(ctx, "ann", c.ID); err != nil {
		t.Fatal(err)
	}
	f.advance(7 * time.Hour)
	if err := other.SyncAll(ctx); err != nil {
		t.Fatal(err)
	}
	if got := ok[connections.Connection](t)(f.svc.Connection(ctx, "ann", c.ID)); !got.LastSyncAt.IsZero() {
		t.Fatalf("the other connector synced it: %v", got.LastSyncAt)
	}
	if err := f.svc.Delete(ctx, "ann", c.ID); err != nil {
		t.Fatal(err)
	}
}

func TestImportedLinesGetAMerchantKeyAndAModifiedDescriptionUpdatesIt(t *testing.T) {
	f := newFixture(t)
	chq := f.account("ann", "", "Everyday")
	c := f.connect("ann", "item-m", chq.ID)
	f.bank.Added("item-m", tx("m1", "chq", -700, "2026-11-01", "SQ *BLUE BOTTLE COFFEE #12"))
	ok[connections.SyncResult](t)(f.sync("ann", c.ID))
	if got := f.lines("ann", chq.ID)[0].MerchantKey; got != "BLUE BOTTLE COFFEE" {
		t.Fatalf("key = %q", got)
	}
	f.advance(2 * time.Minute)
	f.bank.Modified("item-m", tx("m1", "chq", -700, "2026-11-01", "TST* LA PETITE BOUCHERIE"))
	ok[connections.SyncResult](t)(f.sync("ann", c.ID))
	if got := f.lines("ann", chq.ID)[0].MerchantKey; got != "LA PETITE BOUCHERIE" {
		t.Fatalf("key after modify = %q", got)
	}
}

func TestABankUpdateKeepsTheDescriptionAUserTyped(t *testing.T) {
	f := newFixture(t)
	chq := f.account("ann", "", "Everyday")
	c := f.connect("ann", "item-k", chq.ID)
	f.bank.Added("item-k", tx("k1", "chq", -700, "2026-11-01", "INTERAC 1234"))
	ok[connections.SyncResult](t)(f.sync("ann", c.ID))
	l := f.lines("ann", chq.ID)[0]
	ok[ledger.Transaction](t)(f.led.Update(ctx, "ann", l.ID, ledger.TransactionInput{AccountID: chq.ID, Amount: cad(-700),
		Date: "2026-11-01", Description: "Gift for Mum"}))
	for _, again := range []connector.Transaction{tx("k1", "chq", -700, "2026-11-01", "INTERAC 1234"), tx("k1", "chq", -750, "2026-11-02", "INTERAC E-TFR 1234")} {
		f.advance(2 * time.Minute)
		f.bank.Modified("item-k", again)
		ok[connections.SyncResult](t)(f.sync("ann", c.ID))
		if got := f.get(l.ID); got.Description != "Gift for Mum" || got.Amount.Minor() != again.Amount.Minor() || string(got.Date) != again.Date {
			t.Fatalf("after the bank said %+v: %+v", again, got)
		}
	}
}

func TestALineThatComesBackUnderANewIDKeepsWhatItsUserAdded(t *testing.T) {
	f := newFixture(t)
	chq := f.account("ann", "", "Everyday")
	c := f.connect("ann", "item-r", chq.ID)
	f.bank.Added("item-r", tx("a1", "chq", -700, "2026-11-01", "HYDRO QUEBEC"))
	ok[connections.SyncResult](t)(f.sync("ann", c.ID))
	l := f.lines("ann", chq.ID)[0]
	ok[ledger.Transaction](t)(f.led.Update(ctx, "ann", l.ID, ledger.TransactionInput{AccountID: chq.ID, Amount: cad(-700),
		Date: "2026-11-01", Description: "Electricity", Note: "november", Tags: []string{"home"}}))
	f.advance(2 * time.Minute)
	f.bank.Added("item-r", tx("a1b", "chq", -700, "2026-11-02", "HYDRO QUEBEC"))
	f.bank.RemovedTx("item-r", "a1")
	res := ok[connections.SyncResult](t)(f.sync("ann", c.ID))
	got := f.lines("ann", chq.ID)
	if len(got) != 1 || got[0].ID != l.ID || got[0].Note != "november" || got[0].Description != "Electricity" || res.Adopted != 1 || res.Removed != 0 {
		t.Fatalf("lines = %+v, result = %+v", got, res)
	}
}

// The second account was ignored at first: mapping it later brings its past, and only its own.
func TestMappingAnAccountLaterImportsItsPast(t *testing.T) {
	f := newFixture(t)
	chq, sav := f.account("ann", "", "Everyday"), f.account("ann", "", "Savings")
	f.bank.AddItem("public-h", "item-h", "Bank", connector.Account{ID: "chq", Name: "Everyday", Type: "depository", Currency: "CAD"},
		connector.Account{ID: "sav", Name: "Savings", Type: "depository", Currency: "CAD"})
	c := ok[connections.Connection](t)(f.svc.Create(ctx, "ann", "", "public-h"))
	ok[connections.Connection](t)(f.svc.MapAccounts(ctx, "ann", c.ID, []connections.Mapping{{ExternalID: "chq", AccountID: chq.ID}, {ExternalID: "sav", Ignore: true}}))
	f.bank.Added("item-h", tx("h1", "chq", -700, "2026-11-01", "SHOP"), tx("h2", "sav", 5000, "2026-11-01", "DEPOSIT"))
	ok[connections.SyncResult](t)(f.sync("ann", c.ID))
	first := f.lines("ann", chq.ID)[0]
	if n := len(f.lines("ann", sav.ID)); n != 0 {
		t.Fatalf("an ignored account has %d lines", n)
	}
	got := ok[connections.Connection](t)(f.svc.MapAccounts(ctx, "ann", c.ID, []connections.Mapping{{ExternalID: "chq", AccountID: chq.ID}, {ExternalID: "sav", AccountID: sav.ID}}))
	if !got.Resyncing {
		t.Fatal("no history import was scheduled")
	}
	for i := 0; i < 5 && ok[connections.Connection](t)(f.svc.Connection(ctx, "ann", c.ID)).Resyncing; i++ {
		f.advance(time.Minute)
		if err := f.svc.SyncAll(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if l := f.lines("ann", sav.ID); len(l) != 1 || l[0].Amount.Minor() != 5000 {
		t.Errorf("savings = %+v", l)
	}
	if l := f.lines("ann", chq.ID); len(l) != 1 || !l[0].UpdatedAt.Equal(first.UpdatedAt) {
		t.Errorf("the other account changed: %+v", l)
	}
}

// mapDuringSync is a Fake whose first Sync call runs fn once: an Account mapped from inside a re-sync step,
// the way a User deciding a new account mid-replay arrives in production.
type mapDuringSync struct {
	*connector.Fake
	fn func()
}

func (b *mapDuringSync) Sync(ctx context.Context, accessToken, cursor string, skip []string) (connector.SyncPage, error) {
	if b.fn != nil {
		fn := b.fn
		b.fn = nil
		fn()
	}
	return b.Fake.Sync(ctx, accessToken, cursor, skip)
}

// An Account mapped while a full re-sync of the connection is running gets its past: the step under way read
// the mapping before the new Account, so it must not end the re-sync nor clear the Account's "history still to
// import" mark when it finishes; the next tick restarts from the first cursor and the Account gets its past (#141).
func TestAnAccountMappedWhileAReplayRunsKeepsItsPast(t *testing.T) {
	f := newFixture(t)
	chq, sav, inv := f.account("ann", "", "Everyday"), f.account("ann", "", "Savings"), f.account("ann", "", "Card")
	f.bank.AddItem("public-h", "item-h", "Bank",
		connector.Account{ID: "chq", Name: "Everyday", Type: "depository", Currency: "CAD"},
		connector.Account{ID: "sav", Name: "Savings", Type: "depository", Currency: "CAD"},
		connector.Account{ID: "inv", Name: "Card", Type: "credit card", Currency: "CAD"})
	c := ok[connections.Connection](t)(f.svc.Create(ctx, "ann", "", "public-h"))
	ok[connections.Connection](t)(f.svc.MapAccounts(ctx, "ann", c.ID, []connections.Mapping{
		{ExternalID: "chq", AccountID: chq.ID}, {ExternalID: "sav", Ignore: true}, {ExternalID: "inv", Ignore: true}}))
	f.bank.Added("item-h", tx("h1", "chq", -700, "2026-11-01", "SHOP"), tx("h2", "sav", 5000, "2026-11-01", "DEPOSIT"),
		tx("h3", "inv", -900, "2026-11-01", "COFFEE"))
	ok[connections.SyncResult](t)(f.sync("ann", c.ID))
	// the savings is mapped: its past is scheduled, and the replay starts…
	ok[connections.Connection](t)(f.svc.MapAccounts(ctx, "ann", c.ID, []connections.Mapping{
		{ExternalID: "chq", AccountID: chq.ID}, {ExternalID: "sav", AccountID: sav.ID}, {ExternalID: "inv", Ignore: true}}))
	// …and mid-step, the card is mapped too
	f.svc = f.service(&mapDuringSync{Fake: f.bank, fn: func() {
		ok[connections.Connection](t)(f.svc.MapAccounts(ctx, "ann", c.ID, []connections.Mapping{
			{ExternalID: "chq", AccountID: chq.ID}, {ExternalID: "sav", AccountID: sav.ID}, {ExternalID: "inv", AccountID: inv.ID}}))
	}}, key(1))
	f.advance(time.Minute)
	if err := f.svc.SyncAll(ctx); err != nil {
		t.Fatal(err)
	}
	if conn := ok[connections.Connection](t)(f.svc.Connection(ctx, "ann", c.ID)); !conn.Resyncing {
		t.Fatal("the replay ended over the account mapped mid-step")
	}
	for i := 0; i < 5 && ok[connections.Connection](t)(f.svc.Connection(ctx, "ann", c.ID)).Resyncing; i++ {
		f.advance(time.Minute)
		if err := f.svc.SyncAll(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if l := f.lines("ann", inv.ID); len(l) != 1 || l[0].Amount.Minor() != -900 {
		t.Errorf("the card mapped mid-step has %d lines: %+v", len(l), l)
	}
	if l := f.lines("ann", sav.ID); len(l) != 1 || l[0].Amount.Minor() != 5000 {
		t.Errorf("savings = %+v", l)
	}
	if l := f.lines("ann", chq.ID); len(l) != 1 {
		t.Errorf("everyday was imported twice: %+v", l)
	}
}

// A new account at the bank waits for its User without stopping the others, and is said to; a login that expired or two
// days without a sync are too.
func TestAConnectionSaysWhenItNeedsItsUser(t *testing.T) {
	f := newFixture(t)
	chq := f.account("ann", "", "Everyday")
	c := f.connect("ann", "item-z", chq.ID)
	want := func(a connections.Attention) {
		t.Helper()
		if got := ok[connections.Connection](t)(f.svc.Connection(ctx, "ann", c.ID)); got.Attention != a {
			t.Errorf("attention = %q, want %q", got.Attention, a)
		}
	}
	f.bank.Added("item-z", tx("z1", "chq", -700, "2026-11-01", "SHOP"))
	ok[connections.SyncResult](t)(f.sync("ann", c.ID))
	want("")
	f.advance(49 * time.Hour)
	want(connections.AttentionStale)
	f.bank.AddAccount("item-z", connector.Account{ID: "new", Name: "New", Type: "depository", Currency: "CAD"})
	f.bank.Added("item-z", tx("z2", "chq", -800, "2026-11-02", "SHOP"), tx("z3", "new", -900, "2026-11-02", "SHOP"))
	ok[connections.SyncResult](t)(f.sync("ann", c.ID))
	want(connections.AttentionMap)
	if n := len(f.lines("ann", chq.ID)); n != 2 {
		t.Errorf("the mapped account has %d lines", n)
	}
	accs := ok[[]ledger.Account](t)(f.led.AccountsWithBalance(ctx, "ann"))
	if accs[0].BankUpdatedAt.IsZero() {
		t.Error("the Account does not say when its bank last synced")
	}
}

func TestPendingPurchasesAreShownApartUntilPosted(t *testing.T) {
	f := newFixture(t)
	f.advance(0)
	day := f.clock().Format("2006-01-02")
	chq := f.account("ann", "", "Everyday")
	c := f.connect("ann", "item-p", chq.ID)
	pend := func(id string, minor int64, date string) connector.Transaction {
		p := tx(id, "chq", minor, date, "RESTAURANT")
		p.Pending = true
		return p
	}
	f.bank.Added("item-p", pend("p1", -5000, day), pend("p2", -700, day), pend("old", -100, "2020-01-01"))
	ok[connections.SyncResult](t)(f.sync("ann", c.ID))
	list := func(user string) []ledger.PendingLine {
		return ok[[]ledger.PendingLine](t)(f.led.Pending(ctx, user, "", ""))
	}
	if got := list("ann"); len(got) != 2 || len(f.lines("ann", chq.ID)) != 0 {
		t.Fatalf("pending = %+v", got)
	}
	if got := list("bob"); len(got) != 0 {
		t.Errorf("bob sees ann's: %+v", got)
	}
	// posted with the tip, under another id; the other one under its own
	f.advance(2 * time.Minute)
	f.bank.Added("item-p", tx("posted", "chq", -5900, day, "RESTAURANT"))
	f.bank.RemovedTx("item-p", "p1")
	f.bank.Modified("item-p", tx("p2", "chq", -700, day, "RESTAURANT"))
	ok[connections.SyncResult](t)(f.sync("ann", c.ID))
	if got := list("ann"); len(got) != 0 || len(f.lines("ann", chq.ID)) != 2 {
		t.Errorf("once posted: pending %+v, %d lines", got, len(f.lines("ann", chq.ID)))
	}
}

// A bank update that means the line no longer proves its Settlement drops the link, like an edit (#150).
func TestAProviderAmountChangeUnlinksTheSettlement(t *testing.T) {
	f := newFixture(t)
	h := ok[ledger.Household](t)(f.led.CreateHousehold(ctx, "ann", ledger.HouseholdInput{Name: "Home", ReferenceCurrency: "CAD"}))
	if err := f.led.InviteMember(ctx, "ann", h.ID, "bob", ledger.RoleMember, ""); err != nil {
		t.Fatal(err)
	}
	inv := ok[[]ledger.HouseholdInvitation](t)(f.led.HouseholdInvitations(ctx, "bob"))
	ok[ledger.Household](t)(f.led.AcceptHouseholdInvitation(ctx, "bob", inv[0].ID))
	chq := f.account("ann", "", "Everyday")
	c := f.connect("ann", "item-1", chq.ID)
	f.bank.Added("item-1", tx("s1", "chq", -5000, "2026-11-10", "E-TRANSFER"))
	ok[connections.SyncResult](t)(f.sync("ann", c.ID))
	st := ok[ledger.Settlement](t)(f.led.CreateSettlement(ctx, "ann", h.ID, ledger.SettlementInput{To: "bob", Amount: cad(5000), Date: "2026-11-10"}))
	line := f.lines("ann", chq.ID)[0].ID
	ok[ledger.Settlement](t)(f.led.MatchSettlement(ctx, "ann", st.ID, line))
	linked := func() string {
		return ok[[]ledger.Settlement](t)(f.led.Settlements(ctx, "ann", h.ID))[0].PaidTransactionID
	}
	f.bank.Modified("item-1", tx("s1", "chq", -5000, "2026-11-11", "E-TRANSFER"))
	ok[connections.SyncResult](t)(f.sync("ann", c.ID))
	if linked() != line {
		t.Fatal("a one-day move dropped the link")
	}
	f.bank.Modified("item-1", tx("s1", "chq", -90000, "2026-11-11", "E-TRANSFER"))
	ok[connections.SyncResult](t)(f.sync("ann", c.ID))
	if linked() != "" {
		t.Fatal("another amount kept the link")
	}
}
