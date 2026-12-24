package ledger_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Rombond/budgestify/backend/internal/ledger"
	"github.com/Rombond/budgestify/backend/internal/money"
	"github.com/Rombond/budgestify/backend/internal/store"
)

var ctx = context.Background()

var yes, no = func() (*bool, *bool) { t, f := true, false; return &t, &f }()

type fixture struct {
	t   *testing.T
	st  *store.Store
	l   *ledger.Service
	now time.Time
}

// newFixture is a ledger on a real temp SQLite store with users ann, bob and cid.
func newFixture(t *testing.T) *fixture {
	t.Helper()
	st, err := store.Open(ctx, "sqlite:"+filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	f := &fixture{t: t, st: st, now: time.Date(2026, 11, 18, 12, 0, 0, 0, time.UTC)}
	for _, login := range []string{"ann", "bob", "cid"} {
		_, err := st.CreateUser(ctx, store.NewUser{User: store.User{ID: login, Login: login, DisplayName: login,
			Locale: "en", CreatedAt: 1, UpdatedAt: 1}, SkipInvitation: true,
			OnCreate: ledger.SeedPersonalCategories})
		if err != nil {
			t.Fatal(err)
		}
	}
	f.l = ledger.New(st, ledger.Options{Now: func() time.Time { return f.now }})
	return f
}

func must[T any](t *testing.T) func(T, error) T {
	return func(v T, err error) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
}

func eur(t *testing.T, minor int64) money.Amount {
	t.Helper()
	a, err := money.New(minor, "EUR")
	if err != nil {
		t.Fatal(err)
	}
	return a
}

// household is ann's Household "Home" with bob as a member.
func (f *fixture) household() ledger.Household {
	t := f.t
	t.Helper()
	h := must[ledger.Household](t)(f.l.CreateHousehold(ctx, "ann", ledger.HouseholdInput{Name: "Home", ReferenceCurrency: "EUR"}))
	if err := f.l.InviteMember(ctx, "ann", h.ID, "BOB", ledger.RoleMember, ""); err != nil {
		t.Fatal(err)
	}
	inv := must[[]ledger.HouseholdInvitation](t)(f.l.HouseholdInvitations(ctx, "bob"))
	must[ledger.Household](t)(f.l.AcceptHouseholdInvitation(ctx, "bob", inv[0].ID))
	return h
}

// forgive has creditor forgive what debtor owes in Household h, so debtor may leave.
func (f *fixture) forgive(h ledger.Household, creditor, debtor string) {
	t := f.t
	t.Helper()
	b := must[ledger.Balances](t)(f.l.Balances(ctx, creditor, h.ID))
	for _, m := range b.Members {
		if m.ID == debtor && m.Net.Minor() < 0 {
			amt, _ := money.New(-m.Net.Minor(), "EUR")
			must[ledger.Settlement](t)(f.l.CreateSettlement(ctx, creditor, h.ID, ledger.SettlementInput{From: debtor, To: creditor, Amount: amt}))
		}
	}
}

func (f *fixture) account(user, householdID, name, ccy string) ledger.Account {
	f.t.Helper()
	return must[ledger.Account](f.t)(f.l.CreateAccount(ctx, user, ledger.AccountInput{HouseholdID: householdID, Name: name,
		Type: ledger.Checking, Currency: ccy, OpeningBalance: eur(f.t, 0)}))
}

func names(as []ledger.Account) []string {
	var out []string
	for _, a := range as {
		out = append(out, a.Name)
	}
	return out
}

func TestPersonalAccountsArePrivateJointAccountsAreSharedWithMembers(t *testing.T) {
	f := newFixture(t)
	h := f.household()
	f.account("ann", "", "Ann checking", "EUR")
	f.account("bob", "", "Bob checking", "EUR")
	joint := f.account("ann", h.ID, "Joint", "EUR")

	if got := names(must[[]ledger.Account](t)(f.l.Accounts(ctx, "ann"))); !equal(got, []string{"Ann checking", "Joint"}) {
		t.Errorf("ann sees %v", got)
	}
	if got := names(must[[]ledger.Account](t)(f.l.Accounts(ctx, "bob"))); !equal(got, []string{"Bob checking", "Joint"}) {
		t.Errorf("bob sees %v", got)
	}
	if got := names(must[[]ledger.Account](t)(f.l.Accounts(ctx, "cid"))); len(got) != 0 {
		t.Errorf("cid sees %v", got)
	}
	if _, err := f.l.Account(ctx, "cid", joint.ID); !errors.Is(err, ledger.ErrNotFound) {
		t.Errorf("non-member reading a joint account: %v, want ErrNotFound", err)
	}
	if _, err := f.l.Members(ctx, "cid", h.ID); !errors.Is(err, ledger.ErrNotFound) {
		t.Errorf("non-member listing members: %v, want ErrNotFound", err)
	}
}

func equal(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestMovingACategoryUnderItsOwnDescendantIsRefused(t *testing.T) {
	f := newFixture(t)
	h := f.household()
	food := must[ledger.Category](t)(f.l.CreateCategory(ctx, "ann", ledger.CategoryInput{HouseholdID: h.ID, Name: "Food"}))
	out := must[ledger.Category](t)(f.l.CreateCategory(ctx, "bob", ledger.CategoryInput{HouseholdID: h.ID, ParentID: food.ID, Name: "Eating out"}))
	pizza := must[ledger.Category](t)(f.l.CreateCategory(ctx, "ann", ledger.CategoryInput{HouseholdID: h.ID, ParentID: out.ID, Name: "Pizza"}))

	for _, parent := range []string{pizza.ID, food.ID} {
		_, err := f.l.UpdateCategory(ctx, "ann", food.ID, ledger.CategoryInput{ParentID: parent, Name: "Food"})
		if !errors.Is(err, ledger.ErrConflict) {
			t.Errorf("moving Food under %s: %v, want ErrConflict", parent, err)
		}
	}
	// a legal move: Pizza to the top level
	must[ledger.Category](t)(f.l.UpdateCategory(ctx, "ann", pizza.ID, ledger.CategoryInput{Name: "Pizza"}))

	tree := must[[]ledger.Category](t)(f.l.Categories(ctx, "bob", h.ID))
	var got []string
	var walk func(cs []ledger.Category, prefix string)
	walk = func(cs []ledger.Category, prefix string) {
		for _, c := range cs {
			if c.SeedKey == "" {
				got = append(got, prefix+c.Name)
			}
			walk(c.Children, prefix+c.Name+"/")
		}
	}
	walk(tree, "")
	if !equal(got, []string{"Food", "Food/Eating out", "Pizza"}) {
		t.Errorf("tree = %v", got)
	}
	if _, err := f.l.Categories(ctx, "cid", h.ID); !errors.Is(err, ledger.ErrNotFound) {
		t.Errorf("non-member listing categories: %v, want ErrNotFound", err)
	}
}

func TestHouseholdAndPersonalCategoriesAreSeededInTheUsersLocale(t *testing.T) {
	f := newFixture(t)
	h := f.household()
	tree := must[[]ledger.Category](t)(f.l.Categories(ctx, "ann", h.ID))
	if len(tree) == 0 || tree[0].SeedKey == "" {
		t.Fatalf("no seeded categories: %+v", tree)
	}
	byKey := map[string]string{}
	for _, c := range tree {
		byKey[c.SeedKey] = c.Name
		for _, k := range c.Children {
			byKey[k.SeedKey] = k.Name
		}
	}
	if byKey["groceries"] != "Groceries" || byKey["housing"] != "Housing" {
		t.Errorf("household seeds = %v", byKey)
	}
	personal := must[[]ledger.Category](t)(f.l.Categories(ctx, "cid", ""))
	if len(personal) != len(tree) {
		t.Errorf("personal seeds: %d top-level, want %d", len(personal), len(tree))
	}
}

func (f *fixture) record(user string, in ledger.TransactionInput) ledger.Transaction {
	f.t.Helper()
	return must[ledger.Transaction](f.t)(f.l.Record(ctx, user, in))
}

func descriptions(p ledger.Page) []string {
	var out []string
	for _, tx := range p.Transactions {
		out = append(out, tx.Description)
	}
	return out
}

func TestMembersSeeSharedLinesButNotEachOthersOwnLines(t *testing.T) {
	f := newFixture(t)
	h := f.household()
	annAcc := f.account("ann", "", "Ann checking", "EUR")
	joint := f.account("ann", h.ID, "Joint", "EUR")
	f.record("ann", ledger.TransactionInput{AccountID: annAcc.ID, Amount: eur(t, -1000), Date: "2026-11-01", Description: "ann personal"})
	f.record("ann", ledger.TransactionInput{AccountID: annAcc.ID, Amount: eur(t, -2000), Date: "2026-11-02", Description: "ann own in home", HouseholdID: h.ID})
	shared := f.record("ann", ledger.TransactionInput{AccountID: joint.ID, Amount: eur(t, -3000), Date: "2026-11-03", Description: "groceries", Shared: yes})
	f.record("bob", ledger.TransactionInput{AccountID: joint.ID, Amount: eur(t, -4000), Date: "2026-11-04", Description: "bob on joint"})

	if shared.HouseholdID != h.ID || shared.OwnerUserID != "" {
		t.Errorf("shared line: household %q owner %q, want %q and Shared", shared.HouseholdID, shared.OwnerUserID, h.ID)
	}
	cases := map[string][]string{
		"ann": {"bob on joint", "groceries", "ann own in home", "ann personal"},
		"bob": {"bob on joint", "groceries"},
		"cid": nil,
	}
	for user, want := range cases {
		got := descriptions(must[ledger.Page](t)(f.l.Transactions(ctx, user, ledger.Filter{})))
		if !equal(got, want) {
			t.Errorf("%s sees %v, want %v", user, got, want)
		}
	}
	if got := descriptions(must[ledger.Page](t)(f.l.Transactions(ctx, "bob", ledger.Filter{AccountID: joint.ID}))); !equal(got, []string{"bob on joint", "groceries"}) {
		t.Errorf("bob on the joint account sees %v", got)
	}
	if _, err := f.l.Transactions(ctx, "cid", ledger.Filter{HouseholdID: h.ID}); !errors.Is(err, ledger.ErrNotFound) {
		t.Errorf("non-member filtering on the household: %v, want ErrNotFound", err)
	}
	if _, err := f.l.Transaction(ctx, "cid", shared.ID); !errors.Is(err, ledger.ErrNotFound) {
		t.Errorf("non-member reading a shared line: %v, want ErrNotFound", err)
	}
	if _, err := f.l.Record(ctx, "cid", ledger.TransactionInput{AccountID: joint.ID, Amount: eur(t, -1), Date: "2026-11-05", Description: "x"}); !errors.Is(err, ledger.ErrNotFound) {
		t.Errorf("non-member recording on a joint account: %v, want ErrNotFound", err)
	}
	if _, err := f.l.Update(ctx, "bob", shared.ID, ledger.TransactionInput{AccountID: joint.ID, Amount: eur(t, -3100), Date: "2026-11-03", Description: "groceries", Shared: yes}); err != nil {
		t.Errorf("a member updating a shared line: %v", err)
	}
}

func TestPagesFollowTheCursorNewestFirst(t *testing.T) {
	f := newFixture(t)
	acc := f.account("ann", "", "Ann checking", "EUR")
	for _, d := range []string{"2026-11-01", "2026-11-03", "2026-11-02", "2026-11-03", "2026-10-31"} {
		f.record("ann", ledger.TransactionInput{AccountID: acc.ID, Amount: eur(t, -1), Date: ledger.Date(d), Description: d})
	}
	var got []string
	cursor := ""
	for range 5 {
		p := must[ledger.Page](t)(f.l.Transactions(ctx, "ann", ledger.Filter{From: "2026-11-01", Limit: 2, Cursor: cursor}))
		got = append(got, descriptions(p)...)
		if cursor = p.NextCursor; cursor == "" {
			break
		}
	}
	if !equal(got, []string{"2026-11-03", "2026-11-03", "2026-11-02", "2026-11-01"}) {
		t.Errorf("pages = %v", got)
	}
}

func amountIn(t *testing.T, raw []byte) string {
	t.Helper()
	var v struct {
		Amount    struct{ Minor string }
		DeletedAt *int64
	}
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatal(err)
	}
	if v.DeletedAt != nil {
		return v.Amount.Minor + " deleted"
	}
	return v.Amount.Minor
}

func TestSoftDeleteHidesTheLineButKeepsItsHistory(t *testing.T) {
	f := newFixture(t)
	h := f.household()
	joint := f.account("ann", h.ID, "Joint", "EUR")
	tx := f.record("ann", ledger.TransactionInput{AccountID: joint.ID, Amount: eur(t, -1000), Date: "2026-11-01", Description: "rent", Shared: yes})
	f.now = f.now.Add(time.Minute)
	must[ledger.Transaction](t)(f.l.Update(ctx, "bob", tx.ID, ledger.TransactionInput{AccountID: joint.ID, Amount: eur(t, -1200), Date: "2026-11-01", Description: "rent", Shared: yes}))
	f.now = f.now.Add(time.Minute)
	if err := f.l.Delete(ctx, "ann", tx.ID); err != nil {
		t.Fatal(err)
	}

	if _, err := f.l.Transaction(ctx, "ann", tx.ID); !errors.Is(err, ledger.ErrNotFound) {
		t.Errorf("reading a deleted line: %v, want ErrNotFound", err)
	}
	if got := descriptions(must[ledger.Page](t)(f.l.Transactions(ctx, "ann", ledger.Filter{}))); len(got) != 0 {
		t.Errorf("list after delete = %v", got)
	}
	hist := must[[]ledger.AuditEntry](t)(f.l.TransactionHistory(ctx, "bob", tx.ID))
	var got []string
	for _, e := range hist {
		before := "-"
		if e.Before != nil {
			before = amountIn(t, e.Before)
		}
		got = append(got, e.Action+" by "+e.ActorID+" at "+e.At.Format("15:04")+": "+before+" -> "+amountIn(t, e.After))
	}
	want := []string{
		"delete by ann at 12:02: -1200 -> -1200 deleted",
		"update by bob at 12:01: -1000 -> -1200",
		"create by ann at 12:00: - -> -1000",
	}
	if !equal(got, want) {
		t.Errorf("history =\n%v\nwant\n%v", got, want)
	}
	if _, err := f.l.TransactionHistory(ctx, "cid", tx.ID); !errors.Is(err, ledger.ErrNotFound) {
		t.Errorf("non-member reading history: %v, want ErrNotFound", err)
	}
	if acc := must[[]ledger.AuditEntry](t)(f.l.AccountHistory(ctx, "bob", joint.ID)); len(acc) != 1 || acc[0].Action != "create" || acc[0].EntityType != "account" {
		t.Errorf("account history = %+v", acc)
	}
}

func TestCurrencyMustMatchTheAccountUnlessATransferLegHasARate(t *testing.T) {
	f := newFixture(t)
	euros := f.account("ann", "", "Euros", "EUR")
	dollars := must[ledger.Account](t)(f.l.CreateAccount(ctx, "ann", ledger.AccountInput{Name: "Dollars", Type: ledger.Savings,
		Currency: "USD", OpeningBalance: must[money.Amount](t)(money.New(0, "USD"))}))
	usd := must[money.Amount](t)(money.New(-500, "USD"))
	if _, err := f.l.Record(ctx, "ann", ledger.TransactionInput{AccountID: euros.ID, Amount: usd, Date: "2026-11-01", Description: "x"}); !errors.Is(err, ledger.ErrCurrencyMismatch) {
		t.Errorf("USD line on a EUR account: %v, want ErrCurrencyMismatch", err)
	}
	in := ledger.TransferInput{FromAccountID: euros.ID, ToAccountID: dollars.ID, Amount: eur(t, 10000), Date: "2026-11-02", Description: "fx"}
	if _, err := f.l.Transfer(ctx, "ann", in); !errors.Is(err, ledger.ErrCurrencyMismatch) {
		t.Errorf("EUR to USD transfer without a rate: %v, want ErrCurrencyMismatch", err)
	}
	in.Rate = "1.10"
	tr := must[ledger.Transfer](t)(f.l.Transfer(ctx, "ann", in))
	if got := tr.Out.Amount.String() + " / " + tr.In.Amount.String(); got != "-100.00 EUR / 110.00 USD" {
		t.Errorf("legs = %s", got)
	}
	if tr.Out.TransferID != tr.ID || tr.In.TransferID != tr.ID || tr.In.Rate != "1.1" {
		t.Errorf("legs not linked: %+v", tr)
	}
}

func TestATransferHasTwoLegsAndDeletingOneDeletesBoth(t *testing.T) {
	f := newFixture(t)
	h := f.household()
	mine := f.account("ann", "", "Ann checking", "EUR")
	joint := f.account("ann", h.ID, "Joint", "EUR")
	f.record("ann", ledger.TransactionInput{AccountID: joint.ID, Amount: eur(t, -3000), Date: "2026-11-03", Description: "groceries", Shared: yes})
	tr := must[ledger.Transfer](t)(f.l.Transfer(ctx, "ann", ledger.TransferInput{FromAccountID: mine.ID, ToAccountID: joint.ID,
		Amount: eur(t, 50000), Date: "2026-11-01", Description: "monthly top-up"}))

	if got := descriptions(must[ledger.Page](t)(f.l.Transactions(ctx, "ann", ledger.Filter{}))); !equal(got, []string{"groceries", "monthly top-up", "monthly top-up"}) {
		t.Errorf("ann sees %v", got)
	}
	// the incoming leg is on the joint account and Shared, so bob sees it; the outgoing one is ann's own
	if got := descriptions(must[ledger.Page](t)(f.l.Transactions(ctx, "bob", ledger.Filter{}))); !equal(got, []string{"groceries", "monthly top-up"}) {
		t.Errorf("bob sees %v", got)
	}
	spending := must[map[string]money.Amount](t)(f.l.Spending(ctx, "ann", ledger.Filter{}))
	if spending["EUR"].Minor() != 3000 || len(spending) != 1 {
		t.Errorf("spending = %v, want EUR 3000 (the transfer is neither income nor spending)", spending)
	}
	if _, err := f.l.Update(ctx, "ann", tr.Out.ID, ledger.TransactionInput{AccountID: mine.ID, Amount: eur(t, -1), Date: "2026-11-01"}); !errors.Is(err, ledger.ErrConflict) {
		t.Errorf("editing a transfer leg: %v, want ErrConflict", err)
	}
	if err := f.l.Delete(ctx, "ann", tr.In.ID); err != nil {
		t.Fatal(err)
	}
	if got := descriptions(must[ledger.Page](t)(f.l.Transactions(ctx, "ann", ledger.Filter{}))); !equal(got, []string{"groceries"}) {
		t.Errorf("after deleting one leg ann sees %v", got)
	}
	if h := must[[]ledger.AuditEntry](t)(f.l.TransactionHistory(ctx, "ann", tr.Out.ID)); h[0].Action != "delete" || h[0].ActorID != "ann" {
		t.Errorf("out leg history = %+v", h[0])
	}
}

// second is a second Household, "Trip", of ann alone.
func (f *fixture) second() ledger.Household {
	f.t.Helper()
	return must[ledger.Household](f.t)(f.l.CreateHousehold(ctx, "ann", ledger.HouseholdInput{Name: "Trip", ReferenceCurrency: "EUR"}))
}

func TestEveryLineOnAJointAccountIsVisibleToEveryMember(t *testing.T) {
	f := newFixture(t)
	h := f.household()
	joint := f.account("ann", h.ID, "Joint", "EUR")
	tx := f.record("ann", ledger.TransactionInput{AccountID: joint.ID, Amount: eur(t, -700), Date: "2026-11-01", Description: "fuel"})
	if tx.OwnerUserID != "" || tx.HouseholdID != h.ID {
		t.Errorf("joint line owner %q household %q, want Shared in %q", tx.OwnerUserID, tx.HouseholdID, h.ID)
	}
	if got := descriptions(must[ledger.Page](t)(f.l.Transactions(ctx, "bob", ledger.Filter{}))); !equal(got, []string{"fuel"}) {
		t.Errorf("bob sees %v", got)
	}
	must[ledger.Transaction](t)(f.l.Transaction(ctx, "bob", tx.ID))
	if _, err := f.l.Transaction(ctx, "cid", tx.ID); !errors.Is(err, ledger.ErrNotFound) {
		t.Errorf("non-member: %v, want ErrNotFound", err)
	}
}

func TestAMembersOwnLineOnTheirPersonalAccountIsHiddenFromOtherMembers(t *testing.T) { // M01
	f := newFixture(t)
	h := f.household()
	bobAcc := f.account("bob", "", "Bob checking", "EUR")
	own := f.record("bob", ledger.TransactionInput{AccountID: bobAcc.ID, Amount: eur(t, -100), Date: "2026-11-01", Description: "bob own", HouseholdID: h.ID})
	if _, err := f.l.Transaction(ctx, "ann", own.ID); !errors.Is(err, ledger.ErrNotFound) {
		t.Errorf("read: %v, want ErrNotFound", err)
	}
	if _, err := f.l.Update(ctx, "ann", own.ID, ledger.TransactionInput{AccountID: bobAcc.ID, Amount: eur(t, -1), Date: "2026-11-01"}); !errors.Is(err, ledger.ErrNotFound) {
		t.Errorf("update: %v, want ErrNotFound", err)
	}
	if err := f.l.Delete(ctx, "ann", own.ID); !errors.Is(err, ledger.ErrNotFound) {
		t.Errorf("delete: %v, want ErrNotFound", err)
	}
	if _, err := f.l.TransactionHistory(ctx, "ann", own.ID); !errors.Is(err, ledger.ErrNotFound) {
		t.Errorf("history: %v, want ErrNotFound", err)
	}
}

func TestDeletingATransferLegNeedsEveryLegVisible(t *testing.T) { // B1
	f := newFixture(t)
	h := f.household()
	mine := f.account("ann", "", "Ann checking", "EUR")
	joint := f.account("ann", h.ID, "Joint", "EUR")
	tr := must[ledger.Transfer](t)(f.l.Transfer(ctx, "ann", ledger.TransferInput{FromAccountID: mine.ID, ToAccountID: joint.ID,
		Amount: eur(t, 100), Date: "2026-11-01", Description: "top-up"}))
	if err := f.l.Delete(ctx, "bob", tr.In.ID); !errors.Is(err, ledger.ErrForbidden) {
		t.Errorf("bob deleting a transfer whose other leg is ann's own: %v, want ErrForbidden", err)
	}
	if got := descriptions(must[ledger.Page](t)(f.l.Transactions(ctx, "ann", ledger.Filter{}))); len(got) != 2 {
		t.Errorf("legs left = %v, want both", got)
	}
}

func TestATransferRefusesAZeroConvertedAmountAndStoresTheNormalisedRate(t *testing.T) { // S3, M21
	f := newFixture(t)
	euros := f.account("ann", "", "Euros", "EUR")
	yen := must[ledger.Account](t)(f.l.CreateAccount(ctx, "ann", ledger.AccountInput{Name: "Yen", Type: ledger.Cash,
		Currency: "JPY", OpeningBalance: must[money.Amount](t)(money.New(0, "JPY"))}))
	in := ledger.TransferInput{FromAccountID: euros.ID, ToAccountID: yen.ID, Amount: eur(t, 1), Rate: "0.4", Date: "2026-11-01"}
	if _, err := f.l.Transfer(ctx, "ann", in); !errors.Is(err, ledger.ErrInvalid) {
		t.Errorf("0.01 EUR at 0.4 is 0 JPY: %v, want ErrInvalid", err)
	}
	in.Amount, in.Rate = eur(t, 1000), "162.50"
	tr := must[ledger.Transfer](t)(f.l.Transfer(ctx, "ann", in))
	if tr.In.Rate != "162.5" || tr.Out.Rate != "162.5" || tr.In.Amount.String() != "1625 JPY" {
		t.Errorf("rate %q/%q, in %s", tr.Out.Rate, tr.In.Rate, tr.In.Amount)
	}
	in.Amount = must[money.Amount](t)(money.New(100, "JPY"))
	if _, err := f.l.Transfer(ctx, "ann", in); !errors.Is(err, ledger.ErrCurrencyMismatch) {
		t.Errorf("amount not in the From currency: %v, want ErrCurrencyMismatch", err)
	}
}

func TestAFullLastPageHasNoCursor(t *testing.T) { // N2
	f := newFixture(t)
	acc := f.account("ann", "", "Ann checking", "EUR")
	for _, d := range []ledger.Date{"2026-11-01", "2026-11-02", "2026-11-03", "2026-11-04"} {
		f.record("ann", ledger.TransactionInput{AccountID: acc.ID, Amount: eur(t, -1), Date: d, Description: string(d)})
	}
	p := must[ledger.Page](t)(f.l.Transactions(ctx, "ann", ledger.Filter{Limit: 2}))
	p = must[ledger.Page](t)(f.l.Transactions(ctx, "ann", ledger.Filter{Limit: 2, Cursor: p.NextCursor}))
	if got := descriptions(p); !equal(got, []string{"2026-11-02", "2026-11-01"}) || p.NextCursor != "" {
		t.Errorf("last page %v, cursor %q", got, p.NextCursor)
	}
}

func TestArchivedAccountsAndZeroAmountsRefuseNewLines(t *testing.T) { // N7
	f := newFixture(t)
	acc := f.account("ann", "", "Old", "EUR")
	if _, err := f.l.Record(ctx, "ann", ledger.TransactionInput{AccountID: acc.ID, Amount: eur(t, 0), Date: "2026-11-01"}); !errors.Is(err, ledger.ErrInvalid) {
		t.Errorf("zero amount: %v, want ErrInvalid", err)
	}
	must[ledger.Account](t)(f.l.UpdateAccount(ctx, "ann", acc.ID, ledger.AccountInput{Name: "Old", Type: ledger.Checking, OpeningBalance: eur(t, 0), Archived: true}))
	if _, err := f.l.Record(ctx, "ann", ledger.TransactionInput{AccountID: acc.ID, Amount: eur(t, -1), Date: "2026-11-01"}); !errors.Is(err, ledger.ErrConflict) {
		t.Errorf("archived account: %v, want ErrConflict", err)
	}
}

func TestAHouseholdKeepsAnAdminAndPlainMembersCannotRemoveOthers(t *testing.T) { // M07, M22
	f := newFixture(t)
	h := f.household()
	if err := f.l.RemoveMember(ctx, "ann", h.ID, "ann"); !errors.Is(err, ledger.ErrConflict) {
		t.Errorf("last admin leaving: %v, want ErrConflict", err)
	}
	if _, err := f.l.SetMemberRole(ctx, "ann", h.ID, "ann", ledger.RoleMember); !errors.Is(err, ledger.ErrConflict) {
		t.Errorf("last admin demoted: %v, want ErrConflict", err)
	}
	if err := f.l.RemoveMember(ctx, "bob", h.ID, "ann"); !errors.Is(err, ledger.ErrForbidden) {
		t.Errorf("plain member removing ann: %v, want ErrForbidden", err)
	}
	if err := f.l.RemoveMember(ctx, "bob", h.ID, "bob"); err != nil {
		t.Errorf("bob leaving: %v", err)
	}
}

func TestRelationsToInvisibleRowsAre404AndToTheWrongScope400(t *testing.T) { // N1, M09, M10b, M11, M12, M14
	f := newFixture(t)
	h := f.household()
	trip := f.second()
	cidHome := must[ledger.Household](t)(f.l.CreateHousehold(ctx, "cid", ledger.HouseholdInput{Name: "Cid", ReferenceCurrency: "EUR"}))
	tripCat := must[ledger.Category](t)(f.l.CreateCategory(ctx, "ann", ledger.CategoryInput{HouseholdID: trip.ID, Name: "Hotels"}))
	cidCat := must[ledger.Category](t)(f.l.CreateCategory(ctx, "cid", ledger.CategoryInput{HouseholdID: cidHome.ID, Name: "Cid's"}))
	cidPersonal := must[ledger.Category](t)(f.l.CreateCategory(ctx, "cid", ledger.CategoryInput{Name: "Cid personal"}))
	joint := f.account("ann", h.ID, "Joint", "EUR")
	mine := f.account("ann", "", "Ann checking", "EUR")

	check := func(name string, err, want error) {
		t.Helper()
		if !errors.Is(err, want) {
			t.Errorf("%s: %v, want %v", name, err, want)
		}
	}
	_, err := f.l.CreateCategory(ctx, "ann", ledger.CategoryInput{HouseholdID: h.ID, ParentID: tripCat.ID, Name: "x"})
	check("parent in another of my households", err, ledger.ErrInvalid)
	_, err = f.l.CreateCategory(ctx, "ann", ledger.CategoryInput{HouseholdID: h.ID, ParentID: cidCat.ID, Name: "x"})
	check("parent in a household I'm not in", err, ledger.ErrNotFound)
	line := ledger.TransactionInput{AccountID: joint.ID, Amount: eur(t, -1), Date: "2026-11-01"}
	line.CategoryID = tripCat.ID
	_, err = f.l.Record(ctx, "ann", line)
	check("category of another of my households", err, ledger.ErrInvalid)
	line.CategoryID = cidPersonal.ID
	_, err = f.l.Record(ctx, "ann", line)
	check("another user's personal category", err, ledger.ErrNotFound)
	line.CategoryID = ""
	line.HouseholdID = trip.ID
	_, err = f.l.Record(ctx, "ann", line)
	check("joint line claiming another household", err, ledger.ErrInvalid)
	_, err = f.l.Record(ctx, "ann", ledger.TransactionInput{AccountID: mine.ID, Amount: eur(t, -1), Date: "2026-11-01", HouseholdID: cidHome.ID})
	check("recording into a household I'm not in", err, ledger.ErrNotFound)
}

func TestDeletingADeletedLineIsNotFound(t *testing.T) { // M20
	f := newFixture(t)
	acc := f.account("ann", "", "Ann checking", "EUR")
	tx := f.record("ann", ledger.TransactionInput{AccountID: acc.ID, Amount: eur(t, -1), Date: "2026-11-01"})
	if err := f.l.Delete(ctx, "ann", tx.ID); err != nil {
		t.Fatal(err)
	}
	if err := f.l.Delete(ctx, "ann", tx.ID); !errors.Is(err, ledger.ErrNotFound) {
		t.Errorf("second delete: %v, want ErrNotFound", err)
	}
}

func TestJoiningAHouseholdNeedsTheInviteesConsent(t *testing.T) {
	f := newFixture(t)
	h := must[ledger.Household](t)(f.l.CreateHousehold(ctx, "ann", ledger.HouseholdInput{Name: "Home", ReferenceCurrency: "EUR"}))
	for _, login := range []string{"bob", "nobody", "ann"} { // unknown logins and members answer the same
		if err := f.l.InviteMember(ctx, "ann", h.ID, login, ledger.RoleMember, ""); err != nil {
			t.Errorf("invite %s: %v", login, err)
		}
	}
	if err := f.l.InviteMember(ctx, "bob", h.ID, "cid", ledger.RoleMember, ""); !errors.Is(err, ledger.ErrNotFound) {
		t.Errorf("non-member inviting: %v, want ErrNotFound", err)
	}
	if _, err := f.l.Members(ctx, "bob", h.ID); !errors.Is(err, ledger.ErrNotFound) {
		t.Errorf("bob is a member before accepting: %v", err)
	}
	inv := must[[]ledger.HouseholdInvitation](t)(f.l.HouseholdInvitations(ctx, "bob"))
	if len(inv) != 1 || inv[0].HouseholdName != "Home" || inv[0].InvitedByName != "ann" {
		t.Fatalf("bob's invitations = %+v", inv)
	}
	if _, err := f.l.AcceptHouseholdInvitation(ctx, "cid", inv[0].ID); !errors.Is(err, ledger.ErrNotFound) {
		t.Errorf("someone else accepting: %v, want ErrNotFound", err)
	}
	must[ledger.Household](t)(f.l.AcceptHouseholdInvitation(ctx, "bob", inv[0].ID))
	if ms := must[[]ledger.Member](t)(f.l.Members(ctx, "bob", h.ID)); len(ms) != 2 || ms[1].UserID != "bob" || ms[1].Role != ledger.RoleMember {
		t.Errorf("members = %+v", ms)
	}
	if _, err := f.l.AcceptHouseholdInvitation(ctx, "bob", inv[0].ID); !errors.Is(err, ledger.ErrNotFound) {
		t.Errorf("accepting twice: %v, want ErrNotFound", err)
	}
	must[ledger.Member](t)(f.l.SetMemberRole(ctx, "ann", h.ID, "bob", ledger.RoleAdmin))
	if err := f.l.InviteMember(ctx, "bob", h.ID, "cid", ledger.RoleMember, ""); err != nil {
		t.Fatal(err)
	}
	inv = must[[]ledger.HouseholdInvitation](t)(f.l.HouseholdInvitations(ctx, "cid"))
	if err := f.l.DeclineHouseholdInvitation(ctx, "cid", inv[0].ID); err != nil {
		t.Fatal(err)
	}
	if got := must[[]ledger.HouseholdInvitation](t)(f.l.HouseholdInvitations(ctx, "cid")); len(got) != 0 {
		t.Errorf("after declining: %+v", got)
	}
	if _, err := f.l.Members(ctx, "cid", h.ID); !errors.Is(err, ledger.ErrNotFound) {
		t.Errorf("cid is a member after declining: %v", err)
	}
}

func TestAJointLineCanBeAPersonalChargeOfAMember(t *testing.T) {
	f := newFixture(t)
	h := f.household()
	joint := f.account("ann", h.ID, "Joint", "EUR")
	mine := f.account("ann", "", "Ann checking", "EUR")
	tx := f.record("ann", ledger.TransactionInput{AccountID: joint.ID, Amount: eur(t, -1500), Date: "2026-11-01", Description: "bob's shoes", PersonalChargeUserID: ptrTo("bob")})
	if got := must[ledger.Transaction](t)(f.l.Transaction(ctx, "bob", tx.ID)); got.PersonalChargeUserID != "bob" || got.OwnerUserID != "" {
		t.Errorf("charge %q owner %q", got.PersonalChargeUserID, got.OwnerUserID)
	}
	if _, err := f.l.Record(ctx, "ann", ledger.TransactionInput{AccountID: joint.ID, Amount: eur(t, -1), Date: "2026-11-01", PersonalChargeUserID: ptrTo("cid")}); !errors.Is(err, ledger.ErrInvalid) {
		t.Errorf("charge to a non-member: %v, want ErrInvalid", err)
	}
	if _, err := f.l.Record(ctx, "ann", ledger.TransactionInput{AccountID: mine.ID, Amount: eur(t, -1), Date: "2026-11-01", HouseholdID: h.ID, PersonalChargeUserID: ptrTo("bob")}); !errors.Is(err, ledger.ErrInvalid) {
		t.Errorf("charge on a personal account: %v, want ErrInvalid", err)
	}
	if _, err := f.l.Record(ctx, "ann", ledger.TransactionInput{AccountID: joint.ID, Amount: eur(t, -1), Date: "2026-11-01", Shared: no}); !errors.Is(err, ledger.ErrInvalid) {
		t.Errorf("a joint line that is not Shared: %v, want ErrInvalid", err)
	}
}

func TestOnlyTheLinesOwnerChangesWhoOwnsIt(t *testing.T) { // B2
	f := newFixture(t)
	h := f.household()
	trip := f.second()
	mine := f.account("ann", "", "Ann checking", "EUR")
	joint := f.account("ann", h.ID, "Joint", "EUR")
	line := ledger.TransactionInput{AccountID: mine.ID, Amount: eur(t, -800), Date: "2026-11-01", Description: "dinner", HouseholdID: h.ID, Shared: yes}
	tx := f.record("ann", line)

	edit := line
	edit.Shared = no
	_, err := f.l.Update(ctx, "bob", tx.ID, edit)
	if !errors.Is(err, ledger.ErrForbidden) {
		t.Errorf("bob making ann's Shared line private: %v, want ErrForbidden", err)
	}
	edit = line
	edit.AccountID = joint.ID
	if _, err := f.l.Update(ctx, "bob", tx.ID, edit); !errors.Is(err, ledger.ErrForbidden) {
		t.Errorf("bob moving it to another account: %v, want ErrForbidden", err)
	}
	edit = line
	edit.Shared, edit.Description = nil, "dinner out"
	got := must[ledger.Transaction](t)(f.l.Update(ctx, "bob", tx.ID, edit))
	if got.OwnerUserID != "" || got.Description != "dinner out" {
		t.Errorf("omitting shared changed the owner to %q", got.OwnerUserID)
	}
	// the owner may move it, but History never shows the other Household's snapshots to bob
	edit = line
	edit.HouseholdID = trip.ID
	must[ledger.Transaction](t)(f.l.Update(ctx, "ann", tx.ID, edit))
	edit.HouseholdID = h.ID
	must[ledger.Transaction](t)(f.l.Update(ctx, "ann", tx.ID, edit))
	var seen []string
	for _, e := range must[[]ledger.AuditEntry](t)(f.l.TransactionHistory(ctx, "bob", tx.ID)) {
		seen = append(seen, e.Action+fmt.Sprintf(" before=%t after=%t", e.Before != nil, e.After != nil))
	}
	want := []string{"update before=false after=true", "update before=true after=false", "update before=true after=true", "create before=false after=true"}
	if !equal(seen, want) {
		t.Errorf("bob's history = %v, want %v", seen, want)
	}
}

func TestAMemberWhoLeavesLosesHouseholdLinesButTheirSharedLinesStay(t *testing.T) { // S1, S4
	f := newFixture(t)
	h := f.household()
	bobAcc := f.account("bob", "", "Bob checking", "EUR")
	joint := f.account("ann", h.ID, "Joint", "EUR")
	shared := f.record("bob", ledger.TransactionInput{AccountID: bobAcc.ID, Amount: eur(t, -600), Date: "2026-11-01", Description: "pizza", HouseholdID: h.ID, Shared: yes})
	f.record("ann", ledger.TransactionInput{AccountID: joint.ID, Amount: eur(t, -100), Date: "2026-11-02", Description: "joint"})
	// ann cannot see bob's account, but may edit the Shared line on it as long as the account stays
	must[ledger.Transaction](t)(f.l.Update(ctx, "ann", shared.ID, ledger.TransactionInput{AccountID: bobAcc.ID, Amount: eur(t, -650), Date: "2026-11-01", Description: "pizza"}))
	f.forgive(h, "bob", "ann") // ann owes bob half the pizza: bob forgives it, then leaves
	if err := f.l.RemoveMember(ctx, "bob", h.ID, "bob"); err != nil {
		t.Fatal(err)
	}
	if got := descriptions(must[ledger.Page](t)(f.l.Transactions(ctx, "ann", ledger.Filter{}))); !equal(got, []string{"joint", "pizza"}) {
		t.Errorf("ann sees %v", got)
	}
	if got := descriptions(must[ledger.Page](t)(f.l.Transactions(ctx, "bob", ledger.Filter{}))); len(got) != 0 {
		t.Errorf("bob still sees %v", got)
	}
}

func TestSpendingNetsRefundsPerCategoryAndIgnoresIncomeAndTransfers(t *testing.T) { // N6
	f := newFixture(t)
	acc := f.account("ann", "", "Ann checking", "EUR")
	savings := f.account("ann", "", "Ann savings", "EUR")
	cats := map[string]string{}
	for _, c := range must[[]ledger.Category](t)(f.l.Categories(ctx, "ann", "")) {
		for _, k := range c.Children {
			cats[k.SeedKey] = k.ID
		}
	}
	for _, l := range []struct {
		minor int64
		cat   string
	}{{-3000, "groceries"}, {500, "groceries"}, {-1000, "restaurants"}, {250000, "salary"}, {-200, ""}} {
		f.record("ann", ledger.TransactionInput{AccountID: acc.ID, Amount: eur(t, l.minor), Date: "2026-11-01", CategoryID: cats[l.cat]})
	}
	must[ledger.Transfer](t)(f.l.Transfer(ctx, "ann", ledger.TransferInput{FromAccountID: acc.ID, ToAccountID: savings.ID, Amount: eur(t, 9999), Date: "2026-11-02"}))
	if got := must[map[string]money.Amount](t)(f.l.Spending(ctx, "ann", ledger.Filter{})); got["EUR"].Minor() != 3700 || len(got) != 1 {
		t.Errorf("spending = %v, want 37.00 EUR (2500 groceries + 1000 restaurants + 200 uncategorised)", got)
	}
}

func TestDeletingACategoryUncategorisesItsLinesWithHistory(t *testing.T) { // N5
	f := newFixture(t)
	acc := f.account("ann", "", "Ann checking", "EUR")
	c := must[ledger.Category](t)(f.l.CreateCategory(ctx, "ann", ledger.CategoryInput{Name: "Gifts"}))
	tx := f.record("ann", ledger.TransactionInput{AccountID: acc.ID, Amount: eur(t, -100), Date: "2026-11-01", CategoryID: c.ID})
	f.now = f.now.Add(time.Hour)
	if err := f.l.DeleteCategory(ctx, "ann", c.ID); err != nil {
		t.Fatal(err)
	}
	got := must[ledger.Transaction](t)(f.l.Transaction(ctx, "ann", tx.ID))
	if got.CategoryID != "" || !got.UpdatedAt.Equal(f.now) {
		t.Errorf("line after delete: category %q updated %v", got.CategoryID, got.UpdatedAt)
	}
	if h := must[[]ledger.AuditEntry](t)(f.l.TransactionHistory(ctx, "ann", tx.ID)); len(h) != 2 || h[0].Action != "update" {
		t.Errorf("history = %+v", h)
	}
}

func TestAccountHistorySurvivesTheDeleteAndIsSeparateFromTransactions(t *testing.T) { // N3, N4
	f := newFixture(t)
	acc := f.account("ann", "", "Spare", "EUR")
	if err := f.l.DeleteAccount(ctx, "ann", acc.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.l.Account(ctx, "ann", acc.ID); !errors.Is(err, ledger.ErrNotFound) {
		t.Errorf("deleted account: %v", err)
	}
	h := must[[]ledger.AuditEntry](t)(f.l.AccountHistory(ctx, "ann", acc.ID))
	if len(h) != 2 || h[0].Action != "delete" || !strings.Contains(string(h[0].After), `"deletedAt":`) || !strings.HasPrefix(string(h[0].After), `{"v":1,`) {
		t.Errorf("history = %v / %s", len(h), h[0].After)
	}
	if _, err := f.l.TransactionHistory(ctx, "ann", acc.ID); !errors.Is(err, ledger.ErrNotFound) {
		t.Errorf("transaction history of an account id: %v, want ErrNotFound", err)
	}
	if _, err := f.l.AccountHistory(ctx, "bob", acc.ID); !errors.Is(err, ledger.ErrNotFound) {
		t.Errorf("someone else's account history: %v, want ErrNotFound", err)
	}
}

// A seeded category follows the UI language until a User renames it: NameCustom says whether the name is theirs.
func TestSeededCategoryNameCustomisedOnlyByARealRename(t *testing.T) {
	f := newFixture(t)
	h := f.household()
	find := func(key string) ledger.Category {
		for _, c := range must[[]ledger.Category](t)(f.l.Categories(ctx, "ann", h.ID)) {
			for _, k := range append([]ledger.Category{c}, c.Children...) {
				if k.SeedKey == key {
					return k
				}
			}
		}
		t.Fatalf("no seed %s", key)
		return ledger.Category{}
	}
	g := find("groceries")
	if g.NameCustom {
		t.Fatal("a fresh seed is not custom")
	}
	// the form sends back a localised default (French), possibly with a move: still not custom
	got := must[ledger.Category](t)(f.l.UpdateCategory(ctx, "ann", g.ID, ledger.CategoryInput{Name: "Courses", ParentID: g.ParentID}))
	if got.NameCustom || find("groceries").NameCustom {
		t.Error("re-sending a seed default must not customise the name")
	}
	got = must[ledger.Category](t)(f.l.UpdateCategory(ctx, "ann", g.ID, ledger.CategoryInput{Name: "Supermarket", ParentID: g.ParentID}))
	if !got.NameCustom || !find("groceries").NameCustom {
		t.Error("a real rename must customise the name")
	}
	got = must[ledger.Category](t)(f.l.UpdateCategory(ctx, "ann", g.ID, ledger.CategoryInput{Name: "Groceries", ParentID: g.ParentID}))
	if got.NameCustom || find("groceries").NameCustom {
		t.Error("renaming back to a seed default must follow the UI language again")
	}
	own := must[ledger.Category](t)(f.l.CreateCategory(ctx, "ann", ledger.CategoryInput{HouseholdID: h.ID, Name: "Mine"}))
	if own.NameCustom {
		t.Error("a User-made category has no seed to follow")
	}
}

func TestFilteringOnACategoryCoversItsSubcategories(t *testing.T) {
	f := newFixture(t)
	h := f.household()
	cats := must[[]ledger.Category](t)(f.l.Categories(ctx, "ann", h.ID))
	food, groceries, salary := seeded(cats, "food"), seeded(cats, "groceries"), seeded(cats, "salary")
	deep := must[ledger.Category](t)(f.l.CreateCategory(ctx, "ann", ledger.CategoryInput{HouseholdID: h.ID, ParentID: groceries, Name: "Market"}))
	joint := f.account("ann", h.ID, "Joint", "EUR")
	for _, l := range []struct{ cat, name string }{{food, "direct"}, {groceries, "child"}, {deep.ID, "grandchild"}, {salary, "other"}, {"", "none"}} {
		f.record("ann", ledger.TransactionInput{AccountID: joint.ID, Amount: eur(t, -100), Date: "2026-11-03", CategoryID: l.cat, Description: l.name})
	}
	for cat, want := range map[string]int{food: 3, groceries: 2, deep.ID: 1} {
		got := descriptions(must[ledger.Page](t)(f.l.Transactions(ctx, "ann", ledger.Filter{CategoryID: cat})))
		if len(got) != want {
			t.Errorf("category %s lists %v, want %d lines", cat, got, want)
		}
	}
}

func TestCategoryUsageCountsWhatADeleteChanges(t *testing.T) {
	f := newFixture(t)
	h := f.household()
	cats := must[[]ledger.Category](t)(f.l.Categories(ctx, "ann", h.ID))
	rent := seeded(cats, "rent")
	joint, own := f.account("ann", h.ID, "Joint", "EUR"), f.account("bob", "", "Bob", "EUR")
	f.record("ann", ledger.TransactionInput{AccountID: joint.ID, Amount: eur(t, -100), Date: "2026-11-03", CategoryID: rent})
	f.record("bob", ledger.TransactionInput{AccountID: own.ID, Amount: eur(t, -100), Date: "2026-11-03", CategoryID: rent, HouseholdID: h.ID})
	must[ledger.RecurringCharge](t)(f.l.CreateRecurringCharge(ctx, "ann", ledger.RecurringChargeInput{Name: "Rent", Amount: eur(t, -100),
		AccountID: joint.ID, CategoryID: rent, Rule: monthly(1)}))
	must[ledger.Cap](t)(f.l.PutCap(ctx, "ann", rent, eur(t, 1000)))
	if u := must[ledger.CategoryUsage](t)(f.l.CategoryUsage(ctx, "ann", rent)); u != (ledger.CategoryUsage{Transactions: 1, Charges: 1, Capped: true}) {
		t.Errorf("ann sees %+v (bob's private line must not be counted)", u)
	}
	must[ledger.Rule](t)(f.l.CreateRule(ctx, "bob", ledger.RuleInput{Name: "Mine", Contains: "loyer", CategoryID: rent, ShareWith: h.ID}))
	must[ledger.Rule](t)(f.l.CreateRule(ctx, "ann", ledger.RuleInput{HouseholdID: h.ID, Name: "Ours", Contains: "rent", CategoryID: rent}))
	for user, want := range map[string]int{"ann": 1, "bob": 2} { // bob's personal rule stays private
		if u := must[ledger.CategoryUsage](t)(f.l.CategoryUsage(ctx, user, rent)); u.Rules != want {
			t.Errorf("%s sees %d rules, want %d", user, u.Rules, want)
		}
	}
	if _, err := f.l.CategoryUsage(ctx, "cid", rent); !errors.Is(err, ledger.ErrNotFound) {
		t.Errorf("outsider: %v", err)
	}
}
