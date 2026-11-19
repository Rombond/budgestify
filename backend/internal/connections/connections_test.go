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
	return connections.New(f.st, f.led, c, box, connections.Options{Now: f.clock})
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
	c := ok[connections.Connection](f.t)(f.svc.Create(ctx, user, "public-"+item))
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
	// a second live connection onto the same Account would import every line twice: refused
	f.bank.AddItem("public-item-2", "item-2", "Other", connector.Account{ID: "chq", Name: "Everyday", Type: "depository", Currency: "CAD"})
	c2 := ok[connections.Connection](t)(f.svc.Create(ctx, "ann", "public-item-2"))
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
	if err := f.led.InviteMember(ctx, "ann", h.ID, "bob", ledger.RoleAdmin); err != nil {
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

func (b slowBank) Sync(c context.Context, tok, cursor string) (connector.SyncPage, error) {
	b.entered <- struct{}{}
	<-b.release
	return b.Fake.Sync(c, tok, cursor)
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
		ok[string](t)(f.svc.LinkToken(ctx, "bob"))
	}
	if _, err := f.svc.LinkToken(ctx, "bob"); !errors.Is(err, connections.ErrThrottled) {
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
	if _, err := lost.UpdateLinkToken(ctx, "ann", c.ID); !errors.Is(err, connections.ErrRelinkRequired) {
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

func (b stuckBank) Sync(c context.Context, _, _ string) (connector.SyncPage, error) {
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
