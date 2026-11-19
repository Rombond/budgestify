package ledger_test

import (
	"errors"
	"testing"
	"time"

	"github.com/Rombond/budgestify/backend/internal/ledger"
	"github.com/Rombond/budgestify/backend/internal/money"
)

func ptrAmount(a money.Amount) *money.Amount { return &a }

func (f *fixture) newCategory(user, householdID, name string) string {
	f.t.Helper()
	return must[ledger.Category](f.t)(f.l.CreateCategory(ctx, user, ledger.CategoryInput{HouseholdID: householdID, Name: name})).ID
}

func (f *fixture) rule(user string, in ledger.RuleInput) ledger.Rule {
	f.t.Helper()
	return must[ledger.Rule](f.t)(f.l.CreateRule(ctx, user, in))
}

func TestARuleCategorisesNewLinesFirstMatchWinsAndNeverOverwritesACategory(t *testing.T) {
	f := newFixture(t)
	h := f.household()
	joint := f.account("ann", h.ID, "Joint", "EUR")
	food, other := f.newCategory("ann", h.ID, "Food"), f.newCategory("ann", h.ID, "Other")
	f.rule("bob", ledger.RuleInput{HouseholdID: h.ID, Name: "Bakery", Contains: "bakery", CategoryID: food})
	f.rule("ann", ledger.RuleInput{HouseholdID: h.ID, Name: "Shops", Contains: "bak", CategoryID: other})

	l := f.record("ann", ledger.TransactionInput{AccountID: joint.ID, Amount: eur(t, -450), Date: "2026-11-02", Description: "CORNER BAKERY"})
	if l.CategoryID != food {
		t.Fatalf("category = %q, want the first rule's", l.CategoryID)
	}
	// a category the user picked stays
	l = f.record("ann", ledger.TransactionInput{AccountID: joint.ID, Amount: eur(t, -450), Date: "2026-11-02", Description: "bakery", CategoryID: other})
	if l.CategoryID != other {
		t.Fatalf("a user's category was overwritten: %q", l.CategoryID)
	}
	// no match leaves it empty
	if l = f.record("ann", ledger.TransactionInput{AccountID: joint.ID, Amount: eur(t, -450), Date: "2026-11-02", Description: "garage"}); l.CategoryID != "" {
		t.Fatalf("category = %q", l.CategoryID)
	}
}

func TestRulesAreVisibleLikeCategoriesAndPersonalRulesStayPersonal(t *testing.T) {
	f := newFixture(t)
	h := f.household()
	food := f.newCategory("ann", h.ID, "Food")
	r := f.rule("ann", ledger.RuleInput{HouseholdID: h.ID, Name: "Bakery", Contains: "bakery", CategoryID: food})
	if got := must[[]ledger.Rule](t)(f.l.Rules(ctx, "bob", h.ID)); len(got) != 1 {
		t.Fatalf("bob sees %v", got)
	}
	if _, err := f.l.Rules(ctx, "cid", h.ID); !errors.Is(err, ledger.ErrNotFound) {
		t.Fatalf("cid lists: %v", err)
	}
	if _, err := f.l.CreateRule(ctx, "cid", ledger.RuleInput{HouseholdID: h.ID, Name: "x", Contains: "x", CategoryID: food}); !errors.Is(err, ledger.ErrNotFound) {
		t.Fatalf("cid creates: %v", err)
	}
	if err := f.l.DeleteRule(ctx, "cid", r.ID); !errors.Is(err, ledger.ErrNotFound) {
		t.Fatalf("cid deletes: %v", err)
	}
	// a personal rule cannot use a household category, and is invisible to others
	if _, err := f.l.CreateRule(ctx, "ann", ledger.RuleInput{Name: "x", Contains: "x", CategoryID: food}); !errors.Is(err, ledger.ErrInvalid) {
		t.Fatalf("personal rule with household category: %v", err)
	}
	mine := f.newCategory("ann", "", "Mine")
	pr := f.rule("ann", ledger.RuleInput{Name: "Gym", Contains: "gym", CategoryID: mine})
	for _, r := range must[[]ledger.Rule](t)(f.l.Rules(ctx, "bob", "")) {
		if r.OwnerUserID == "ann" {
			t.Fatalf("bob sees ann's personal rule: %v", r)
		}
	}
	if got := must[[]ledger.Rule](t)(f.l.Rules(ctx, "ann", "")); len(got) != 2 || got[0].ID != pr.ID {
		t.Fatalf("ann's list = %v", got)
	}
	// ann's personal rule does not touch a shared line, and bob's own line on his account is not ann's business
	joint := f.account("ann", h.ID, "Joint", "EUR")
	if l := f.record("ann", ledger.TransactionInput{AccountID: joint.ID, Amount: eur(t, -3000), Date: "2026-11-02", Description: "gym"}); l.CategoryID != "" {
		t.Fatalf("a personal rule categorised a shared line: %q", l.CategoryID)
	}
	own := f.account("ann", "", "Mine", "EUR")
	if l := f.record("ann", ledger.TransactionInput{AccountID: own.ID, Amount: eur(t, -3000), Date: "2026-11-02", Description: "Gym club"}); l.CategoryID != mine {
		t.Fatalf("personal line category = %q", l.CategoryID)
	}
}

func TestRuleInputsAreChecked(t *testing.T) {
	f := newFixture(t)
	h := f.household()
	food := f.newCategory("ann", h.ID, "Food")
	usd, err := money.New(100, "USD")
	if err != nil {
		t.Fatal(err)
	}
	for name, in := range map[string]ledger.RuleInput{
		"no condition": {HouseholdID: h.ID, Name: "x", CategoryID: food},
		"no name":      {HouseholdID: h.ID, Name: " ", Contains: "x", CategoryID: food},
		"no category":  {HouseholdID: h.ID, Name: "x", Contains: "x"},
		"bad sign":     {HouseholdID: h.ID, Name: "x", Contains: "x", CategoryID: food, Sign: "up"},
		"negative":     {HouseholdID: h.ID, Name: "x", CategoryID: food, AmountMin: ptrAmount(eur(t, -1))},
		"mixed ccy":    {HouseholdID: h.ID, Name: "x", CategoryID: food, AmountMin: ptrAmount(eur(t, 1)), AmountMax: &usd},
		"min > max":    {HouseholdID: h.ID, Name: "x", CategoryID: food, AmountMin: ptrAmount(eur(t, 5)), AmountMax: ptrAmount(eur(t, 1))},
	} {
		if _, err := f.l.CreateRule(ctx, "ann", in); !errors.Is(err, ledger.ErrInvalid) {
			t.Errorf("%s: err = %v, want ErrInvalid", name, err)
		}
	}
}

func TestRulesAreReorderedAndApplyToUncategorisedLinesOnDemand(t *testing.T) {
	f := newFixture(t)
	h := f.household()
	joint := f.account("ann", h.ID, "Joint", "EUR")
	food, other := f.newCategory("ann", h.ID, "Food"), f.newCategory("ann", h.ID, "Other")
	l1 := f.record("ann", ledger.TransactionInput{AccountID: joint.ID, Amount: eur(t, -450), Date: "2026-11-02", Description: "CORNER BAKERY"})
	l2 := f.record("ann", ledger.TransactionInput{AccountID: joint.ID, Amount: eur(t, -450), Date: "2026-11-03", Description: "bakery 2", CategoryID: other})
	f.record("ann", ledger.TransactionInput{AccountID: joint.ID, Amount: eur(t, -450), Date: "2026-11-04", Description: "garage"})
	a := f.rule("ann", ledger.RuleInput{HouseholdID: h.ID, Name: "A", Contains: "bakery", CategoryID: food})
	b := f.rule("ann", ledger.RuleInput{HouseholdID: h.ID, Name: "B", Contains: "bakery", CategoryID: other})
	if _, err := f.l.ReorderRules(ctx, "ann", h.ID, []string{b.ID}); !errors.Is(err, ledger.ErrInvalid) {
		t.Fatalf("partial reorder: %v", err)
	}
	got := must[[]ledger.Rule](t)(f.l.ReorderRules(ctx, "bob", h.ID, []string{b.ID, a.ID}))
	if got[0].ID != b.ID || got[1].Position != 1 {
		t.Fatalf("reordered = %+v", got)
	}
	res := must[ledger.ApplyResult](t)(f.l.ApplyRules(ctx, "ann"))
	if res.Categorised != 1 {
		t.Fatalf("applied = %+v, want 1", res)
	}
	if c := must[ledger.Transaction](t)(f.l.Transaction(ctx, "ann", l1.ID)).CategoryID; c != other {
		t.Fatalf("line 1 category = %q, want B's (priority)", c)
	}
	if c := must[ledger.Transaction](t)(f.l.Transaction(ctx, "ann", l2.ID)).CategoryID; c != other {
		t.Fatalf("line 2 was touched: %q", c)
	}
	if again := must[ledger.ApplyResult](t)(f.l.ApplyRules(ctx, "ann")); again.Categorised != 0 {
		t.Fatalf("second apply = %+v", again)
	}
	hist := must[[]ledger.AuditEntry](t)(f.l.TransactionHistory(ctx, "ann", l1.ID))
	if len(hist) != 2 || hist[0].Action != "update" {
		t.Fatalf("history = %d entries", len(hist))
	}
}

func TestARuleCanSettleTheNearestOpenDueItem(t *testing.T) {
	f := newFixture(t)
	h, joint, rent := f.rent() // due on the 5th each month from 2026-09, grace 3 days
	housing := f.newCategory("ann", h.ID, "Housing")
	f.rule("ann", ledger.RuleInput{HouseholdID: h.ID, Name: "Landlord", Contains: "landlord", Sign: ledger.SignOut,
		CategoryID: housing, ChargeID: rent.ID})
	l := f.record("bob", ledger.TransactionInput{AccountID: joint.ID, Amount: eur(t, -90000), Date: "2026-11-06", Description: "LANDLORD SARL"})
	if l.CategoryID != housing {
		t.Fatalf("category = %q", l.CategoryID)
	}
	var matched string
	for _, it := range f.due("ann", ledger.DueFilter{From: "2026-11-01", To: "2026-11-30"}) {
		if it.State == ledger.Matched {
			matched = string(it.Date) + ":" + it.TransactionID
		}
	}
	if matched != "2026-11-05:"+l.ID {
		t.Fatalf("matched = %q", matched)
	}
	// the same Due item is not taken twice: a second payment is categorised but settles nothing
	l2 := f.record("bob", ledger.TransactionInput{AccountID: joint.ID, Amount: eur(t, -90000), Date: "2026-11-07", Description: "LANDLORD SARL"})
	if l2.CategoryID != housing {
		t.Fatalf("second category = %q", l2.CategoryID)
	}
	for _, it := range f.due("ann", ledger.DueFilter{From: "2026-11-01", To: "2026-11-30"}) {
		if it.TransactionID == l2.ID {
			t.Fatalf("second payment settled %v", it)
		}
	}
}

func TestDeletingACategoryDeletesItsRules(t *testing.T) {
	f := newFixture(t)
	h := f.household()
	food := f.newCategory("ann", h.ID, "Food")
	f.rule("ann", ledger.RuleInput{HouseholdID: h.ID, Name: "A", Contains: "x", CategoryID: food})
	if err := f.l.DeleteCategory(ctx, "ann", food); err != nil {
		t.Fatal(err)
	}
	if got := must[[]ledger.Rule](t)(f.l.Rules(ctx, "ann", h.ID)); len(got) != 0 {
		t.Fatalf("rules = %v", got)
	}
}

func TestANewRuleGoesAfterTheLastEvenAfterADelete(t *testing.T) {
	f := newFixture(t)
	h := f.household()
	food := f.newCategory("ann", h.ID, "Food")
	var ids []string
	for _, n := range []string{"a", "b", "c"} {
		ids = append(ids, f.rule("ann", ledger.RuleInput{HouseholdID: h.ID, Name: n, Contains: n, CategoryID: food}).ID)
	}
	if err := f.l.DeleteRule(ctx, "ann", ids[0]); err != nil {
		t.Fatal(err)
	}
	d := f.rule("ann", ledger.RuleInput{HouseholdID: h.ID, Name: "d", Contains: "d", CategoryID: food})
	if d.Position <= must[[]ledger.Rule](t)(f.l.Rules(ctx, "ann", h.ID))[1].Position {
		t.Fatalf("new rule at %d is not last", d.Position)
	}
	got := must[[]ledger.Rule](t)(f.l.Rules(ctx, "ann", h.ID))
	if got[len(got)-1].ID != d.ID {
		t.Fatalf("order = %v", got)
	}
}

func TestApplyRulesPagesPastLinesNoRuleMatches(t *testing.T) {
	defer ledger.SetApplyPage(3)()
	f := newFixture(t)
	h := f.household()
	joint := f.account("ann", h.ID, "Joint", "EUR")
	food := f.newCategory("ann", h.ID, "Food")
	old := f.record("ann", ledger.TransactionInput{AccountID: joint.ID, Amount: eur(t, -100), Date: "2026-01-01", Description: "bakery"})
	for i := 0; i < 7; i++ { // newer lines no rule matches fill several pages
		f.record("ann", ledger.TransactionInput{AccountID: joint.ID, Amount: eur(t, -100), Date: "2026-06-01", Description: "garage"})
	}
	f.rule("ann", ledger.RuleInput{HouseholdID: h.ID, Name: "B", Contains: "bakery", CategoryID: food})
	if res := must[ledger.ApplyResult](t)(f.l.ApplyRules(ctx, "ann")); res.Categorised != 1 {
		t.Fatalf("applied = %+v", res)
	}
	if c := must[ledger.Transaction](t)(f.l.Transaction(ctx, "ann", old.ID)).CategoryID; c != food {
		t.Fatalf("the oldest line was starved: %q", c)
	}
}

func TestARuleNeverReachesAnotherMembersPrivateLinesOrAccounts(t *testing.T) {
	f := newFixture(t)
	h := f.household()
	food := f.newCategory("ann", h.ID, "Food")
	bobOwn := f.account("bob", "", "Bob own", "EUR")
	joint := f.account("ann", h.ID, "Joint", "EUR")
	priv := f.record("bob", ledger.TransactionInput{AccountID: bobOwn.ID, HouseholdID: h.ID, Amount: eur(t, -100), Date: "2026-11-02", Description: "bakery"})
	// a Household rule cannot name another Member's personal Account, nor a personal one a joint Account
	if _, err := f.l.CreateRule(ctx, "bob", ledger.RuleInput{HouseholdID: h.ID, Name: "x", AccountID: bobOwn.ID, CategoryID: food}); !errors.Is(err, ledger.ErrInvalid) {
		t.Fatalf("household rule on a personal account: %v", err)
	}
	mine := f.newCategory("ann", "", "Mine")
	if _, err := f.l.CreateRule(ctx, "ann", ledger.RuleInput{Name: "x", AccountID: joint.ID, CategoryID: mine}); !errors.Is(err, ledger.ErrInvalid) {
		t.Fatalf("personal rule on a joint account: %v", err)
	}
	if _, err := f.l.CreateRule(ctx, "ann", ledger.RuleInput{HouseholdID: h.ID, Name: "x", AccountID: bobOwn.ID, CategoryID: food}); !errors.Is(err, ledger.ErrNotFound) {
		t.Fatalf("ann naming bob's account: %v", err)
	}
	// a Household charge must be Shared
	bobCharge := must[ledger.RecurringCharge](t)(f.l.CreateRecurringCharge(ctx, "bob", ledger.RecurringChargeInput{Name: "Gym", Amount: eur(t, -3000), HouseholdID: h.ID, Rule: monthly(1)}))
	if _, err := f.l.CreateRule(ctx, "bob", ledger.RuleInput{HouseholdID: h.ID, Name: "x", Contains: "x", CategoryID: food, ChargeID: bobCharge.ID}); !errors.Is(err, ledger.ErrInvalid) {
		t.Fatalf("household rule with a private charge: %v", err)
	}
	f.rule("ann", ledger.RuleInput{HouseholdID: h.ID, Name: "B", Contains: "bakery", CategoryID: food})
	if res := must[ledger.ApplyResult](t)(f.l.ApplyRules(ctx, "ann")); res.Categorised != 0 {
		t.Fatalf("ann's apply touched bob's private line: %+v", res)
	}
	if c := must[ledger.Transaction](t)(f.l.Transaction(ctx, "bob", priv.ID)).CategoryID; c != "" {
		t.Fatalf("category = %q", c)
	}
	if res := must[ledger.ApplyResult](t)(f.l.ApplyRules(ctx, "bob")); res.Categorised != 1 {
		t.Fatalf("bob's apply = %+v", res)
	}
}

func TestUnlinkTransferNeedsBothLegsVisibleAndClearsTheRate(t *testing.T) {
	f := newFixture(t)
	h := f.household()
	a, b := f.account("ann", "", "A", "EUR"), f.account("ann", "", "B", "EUR")
	joint := f.account("ann", h.ID, "Joint", "EUR")
	tr := must[ledger.Transfer](t)(f.l.Transfer(ctx, "ann", ledger.TransferInput{FromAccountID: a.ID, ToAccountID: b.ID, Amount: eur(t, 1000), Date: "2026-11-02"}))
	if err := f.l.UnlinkTransfer(ctx, "bob", tr.Out.ID); !errors.Is(err, ledger.ErrNotFound) {
		t.Fatalf("bob: %v", err)
	}
	mixed := must[ledger.Transfer](t)(f.l.Transfer(ctx, "ann", ledger.TransferInput{FromAccountID: a.ID, ToAccountID: joint.ID, Amount: eur(t, 500), Date: "2026-11-02"}))
	if err := f.l.UnlinkTransfer(ctx, "bob", mixed.In.ID); !errors.Is(err, ledger.ErrForbidden) {
		t.Fatalf("bob sees one leg only: %v", err)
	}
	if err := f.l.UnlinkTransfer(ctx, "ann", f.record("ann", ledger.TransactionInput{AccountID: a.ID, Amount: eur(t, -5), Date: "2026-11-02"}).ID); !errors.Is(err, ledger.ErrConflict) {
		t.Fatalf("not a leg: %v", err)
	}
	usd := must[ledger.Account](t)(f.l.CreateAccount(ctx, "ann", ledger.AccountInput{Name: "USD", Type: ledger.Checking, Currency: "USD", OpeningBalance: must[money.Amount](t)(money.New(0, "USD"))}))
	fx := must[ledger.Transfer](t)(f.l.Transfer(ctx, "ann", ledger.TransferInput{FromAccountID: a.ID, ToAccountID: usd.ID, Amount: eur(t, 1000), Rate: "1.1", Date: "2026-11-02"}))
	if fx.In.Rate == "" {
		t.Fatal("no rate stored")
	}
	if err := f.l.UnlinkTransfer(ctx, "ann", fx.In.ID); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{fx.In.ID, fx.Out.ID} {
		if l := must[ledger.Transaction](t)(f.l.Transaction(ctx, "ann", id)); l.TransferID != "" || l.Rate != "" {
			t.Fatalf("leg = %+v", l)
		}
	}
}

func TestApplyRulesIsRateLimitedPerUser(t *testing.T) {
	f := newFixture(t)
	for i := 0; i < 5; i++ {
		must[ledger.ApplyResult](t)(f.l.ApplyRules(ctx, "ann"))
	}
	if _, err := f.l.ApplyRules(ctx, "ann"); !errors.Is(err, ledger.ErrRateLimited) {
		t.Fatalf("6th call: %v", err)
	}
	must[ledger.ApplyResult](t)(f.l.ApplyRules(ctx, "bob"))
	f.now = f.now.Add(2 * time.Minute)
	must[ledger.ApplyResult](t)(f.l.ApplyRules(ctx, "ann"))
}
