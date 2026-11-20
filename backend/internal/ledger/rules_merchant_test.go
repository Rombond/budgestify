package ledger_test

import (
	"errors"
	"fmt"
	"testing"

	"github.com/Rombond/budgestify/backend/internal/ledger"
	"github.com/Rombond/budgestify/backend/internal/store"
)

func TestAMerchantRuleMatchesTheKeyExactlyAndNormalisesWhatIsTyped(t *testing.T) {
	f := newFixture(t)
	acc := f.account("ann", "", "Mine", "EUR")
	food := f.newCategory("ann", "", "Food")
	r := f.rule("ann", ledger.RuleInput{Name: "iga", MerchantKey: "  iga ", CategoryID: food})
	if r.MerchantKey != "IGA" {
		t.Fatalf("stored key = %q", r.MerchantKey)
	}
	if got := f.rec("ann", acc.ID, "IGA #1234", -100, ""); got.CategoryID != food || got.CategorySource != "rule" {
		t.Fatalf("same merchant not categorised: %+v", got)
	}
	if got := f.rec("ann", acc.ID, "IGAD STORE", -100, ""); got.CategoryID != "" {
		t.Fatalf("another merchant categorised: %+v", got)
	}
	if _, err := f.l.CreateRule(ctx, "ann", ledger.RuleInput{Name: "x", MerchantKey: "1234", CategoryID: food}); !errors.Is(err, ledger.ErrInvalid) {
		t.Fatalf("a key with no letter: %v", err)
	}
}

func TestRulesFollowTheNormaliserWhenItsVersionChanges(t *testing.T) {
	f := newFixture(t)
	food := f.newCategory("ann", "", "Food")
	r := f.rule("ann", ledger.RuleInput{Name: "bottle", MerchantKey: "BLUE BOTTLE", CategoryID: food})
	// a key written by an older normaliser, as stored before a version bump
	err := f.st.LedgerWrite(ctx, func(l store.Ledger) error {
		if err := l.SetRuleMerchantKey(ctx, r.ID, "SQ BLUE BOTTLE"); err != nil {
			return err
		}
		return l.SetDerivedVersion(ctx, "merchant", 0, 1)
	})
	if err != nil {
		t.Fatal(err)
	}
	must[int](t)(f.l.RekeyMerchants(ctx))
	if got := must[[]ledger.Rule](t)(f.l.Rules(ctx, "ann", ""))[0].MerchantKey; got != "BLUE BOTTLE" {
		t.Fatalf("rule key after re-key = %q", got)
	}
}

func TestPreviewCountsTheRulesOwnSetOnly(t *testing.T) {
	f := newFixture(t)
	h := f.household()
	own, bobOwn := f.account("ann", "", "Ann", "EUR"), f.account("bob", "", "Bob", "EUR")
	joint := f.account("ann", h.ID, "Joint", "EUR")
	food := f.newCategory("ann", "", "Food")
	f.rec("ann", own.ID, "CLUB X 1", -100, food)
	f.rec("ann", own.ID, "CLUB X 2", -100, "")
	f.rec("ann", own.ID, "CLUB X 3", 500, "") // an inflow
	f.rec("bob", bobOwn.ID, "CLUB X 4", -100, "")
	f.record("ann", ledger.TransactionInput{AccountID: joint.ID, Amount: eur(t, -100), Date: "2026-11-02", Description: "CLUB X 5", Shared: yes})

	p := must[ledger.RulePreview](t)(f.l.PreviewRule(ctx, "ann", ledger.RuleInput{MerchantKey: "CLUB X", Sign: ledger.SignOut}))
	if p.Matches != 2 || p.Uncategorised != 1 || len(p.Samples) != 2 {
		t.Fatalf("personal preview = %+v", p)
	}
	p = must[ledger.RulePreview](t)(f.l.PreviewRule(ctx, "ann", ledger.RuleInput{HouseholdID: h.ID, MerchantKey: "CLUB X"}))
	if p.Matches != 1 || p.Uncategorised != 1 {
		t.Fatalf("household preview = %+v", p)
	}
	if _, err := f.l.PreviewRule(ctx, "cid", ledger.RuleInput{HouseholdID: h.ID, MerchantKey: "CLUB X"}); !errors.Is(err, ledger.ErrNotFound) {
		t.Fatalf("non-member: %v", err)
	}
	if _, err := f.l.PreviewRule(ctx, "ann", ledger.RuleInput{}); !errors.Is(err, ledger.ErrInvalid) {
		t.Fatalf("no condition: %v", err)
	}
}

func TestSuggestedRulesNeedFiveLinesNinetyPercentAgreementAndNoRule(t *testing.T) {
	f := newFixture(t)
	acc := f.account("ann", "", "Mine", "EUR")
	food, other := f.newCategory("ann", "", "Food"), f.newCategory("ann", "", "Other")
	for i := 0; i < 5; i++ {
		f.rec("ann", acc.ID, "IGA", -100, food) // 5 of 5
		f.rec("ann", acc.ID, "BAKERY", -100, food)
	}
	f.rec("ann", acc.ID, "BAKERY", -100, other) // 5 of 6: under 90%
	for i := 0; i < 4; i++ {
		f.rec("ann", acc.ID, "KIOSK", -100, food) // only 4
	}
	f.rec("ann", acc.ID, "IGA", -100, "") // waiting
	got := must[[]ledger.SuggestedRule](t)(f.l.SuggestedRules(ctx, "ann", ""))
	if len(got) != 1 || got[0].MerchantKey != "IGA" || got[0].CategoryID != food || got[0].Count != 5 || got[0].Agreement != 100 ||
		got[0].Uncategorised != 1 || got[0].Sign != "out" {
		t.Fatalf("suggested = %+v", got)
	}
	f.rule("ann", ledger.RuleInput{Name: "iga", MerchantKey: "IGA", CategoryID: food})
	if got := must[[]ledger.SuggestedRule](t)(f.l.SuggestedRules(ctx, "ann", "")); len(got) != 0 {
		t.Fatalf("a covered merchant is still suggested: %+v", got)
	}
	// another member sees none of ann's lines
	if got := must[[]ledger.SuggestedRule](t)(f.l.SuggestedRules(ctx, "bob", "")); len(got) != 0 {
		t.Fatalf("bob learns from ann: %+v", got)
	}
}

func TestAlwaysCreatesTheMerchantRuleInTheCategorysSetOnce(t *testing.T) {
	f := newFixture(t)
	h := f.household()
	own := f.account("ann", "", "Ann", "EUR")
	joint := f.account("ann", h.ID, "Joint", "EUR")
	mine, ours := f.newCategory("ann", "", "Mine"), f.newCategory("ann", h.ID, "Ours")
	f.rec("ann", own.ID, "CLUB X", -100, "")
	f.record("ann", ledger.TransactionInput{AccountID: joint.ID, Amount: eur(t, -100), Date: "2026-11-02", Description: "CLUB X", Shared: yes})

	g := ledger.RunGroupInput{MerchantKey: "CLUB X", Sign: "out", CategoryID: ours, CreateRule: true}
	res := must[ledger.RunResult](t)(f.l.Run(ctx, "ann", ledger.RunInput{Mode: ledger.RunGroups, Groups: []ledger.RunGroupInput{g}}))
	if res.Categorised != 1 || res.RulesCreated != 1 {
		t.Fatalf("run = %+v", res)
	}
	rules := must[[]ledger.Rule](t)(f.l.Rules(ctx, "bob", h.ID))
	if len(rules) != 1 || rules[0].MerchantKey != "CLUB X" || rules[0].Sign != ledger.SignOut || rules[0].CategoryID != ours || rules[0].Name != "Club X" {
		t.Fatalf("household rules = %+v", rules)
	}
	if got := must[[]ledger.Rule](t)(f.l.Rules(ctx, "bob", "")); len(got) != 1 || got[0].OwnerUserID != "" {
		t.Fatalf("a personal rule of ann reached bob: %+v", got)
	}
	// asking again changes no line and creates nothing more
	res = must[ledger.RunResult](t)(f.l.Run(ctx, "ann", ledger.RunInput{Mode: ledger.RunGroups, Groups: []ledger.RunGroupInput{g}}))
	if res.RulesCreated != 0 {
		t.Fatalf("second run = %+v", res)
	}
	// the personal set gets its own rule, and a group without the flag creates none
	g = ledger.RunGroupInput{MerchantKey: "CLUB X", Sign: "out", CategoryID: mine, CreateRule: true}
	if res = must[ledger.RunResult](t)(f.l.Run(ctx, "ann", ledger.RunInput{Mode: ledger.RunGroups, Groups: []ledger.RunGroupInput{g}})); res.RulesCreated != 1 {
		t.Fatalf("personal run = %+v", res)
	}
	if got := must[[]ledger.Rule](t)(f.l.Rules(ctx, "ann", "")); len(got) != 2 || got[0].CategoryID != mine || got[0].OwnerUserID != "ann" {
		t.Fatalf("personal rules = %+v", got)
	}
}

func TestRekeyFollowsWhatTheLinesGotNotWhatTheOldKeyBecomes(t *testing.T) {
	f := newFixture(t)
	acc := f.account("ann", "", "Mine", "EUR")
	food := f.newCategory("ann", "", "Food")
	// lines keyed by an older normaliser ("FOO"); the current one reads their description as "BAR SHOP"
	err := f.st.LedgerWrite(ctx, func(l store.Ledger) error {
		for i := 0; i < 3; i++ {
			row := store.TransactionRow{ID: fmt.Sprintf("t%d", i), AccountID: acc.ID, AmountMinor: -100, Currency: "EUR", Date: "2026-11-02",
				Description: "BAR SHOP #12", MerchantKey: "FOO", OwnerUserID: "ann", Tags: []string{}, CreatedAt: 1, UpdatedAt: 1}
			if err := l.InsertTransaction(ctx, row); err != nil {
				return err
			}
		}
		return l.SetDerivedVersion(ctx, "merchant", 0, 1)
	})
	if err != nil {
		t.Fatal(err)
	}
	r := f.rule("ann", ledger.RuleInput{Name: "foo", MerchantKey: "FOO", CategoryID: food})
	if err := f.l.DismissChargeSuggestion(ctx, "ann", "personal", "FOO", "out", acc.ID); err != nil {
		t.Fatal(err)
	}
	must[int](t)(f.l.RekeyMerchants(ctx))
	if got := must[[]ledger.Rule](t)(f.l.Rules(ctx, "ann", ""))[0]; got.ID != r.ID || got.MerchantKey != "BAR SHOP" {
		t.Fatalf("rule key = %q", got.MerchantKey)
	}
	marks := must[[]store.ChargeMark](t)(f.st.LedgerRead().AllChargeMarks(ctx))
	if len(marks) != 1 || marks[0].MerchantKey != "BAR SHOP" {
		t.Fatalf("marks = %+v", marks)
	}
}

func TestAHouseholdLearnsFromSharedLinesOnlyAndASignedRuleCoversOneSign(t *testing.T) {
	f := newFixture(t)
	h := f.household()
	joint := f.account("ann", h.ID, "Joint", "EUR")
	food := f.newCategory("ann", h.ID, "Food")
	own := f.account("ann", "", "Ann", "EUR")
	for i := 0; i < 5; i++ { // ann's own lines recorded in the Household: not evidence for it
		f.record("ann", ledger.TransactionInput{AccountID: own.ID, HouseholdID: h.ID, Amount: eur(t, -100), Date: "2026-11-02", Description: "DELI", CategoryID: food})
	}
	if got := must[[]ledger.SuggestedRule](t)(f.l.SuggestedRules(ctx, "ann", h.ID)); len(got) != 0 {
		t.Fatalf("private lines taught the household: %+v", got)
	}
	for i := 0; i < 5; i++ {
		f.record("ann", ledger.TransactionInput{AccountID: joint.ID, Amount: eur(t, -100), Date: "2026-11-02", Description: "DELI", CategoryID: food, Shared: yes})
	}
	got := must[[]ledger.SuggestedRule](t)(f.l.SuggestedRules(ctx, "bob", h.ID))
	if len(got) != 1 || got[0].Count != 5 {
		t.Fatalf("shared lines: %+v", got)
	}
	// a rule for inflows only does not cover the purchases
	f.rule("ann", ledger.RuleInput{HouseholdID: h.ID, Name: "in", MerchantKey: "DELI", Sign: ledger.SignIn, CategoryID: food})
	if got := must[[]ledger.SuggestedRule](t)(f.l.SuggestedRules(ctx, "bob", h.ID)); len(got) != 1 {
		t.Fatalf("an inflow rule hid the outflow suggestion: %+v", got)
	}
}

func TestPreviewsAreRateLimited(t *testing.T) {
	f := newFixture(t)
	in := ledger.RuleInput{MerchantKey: "X"}
	for i := 0; i < 30; i++ {
		must[ledger.RulePreview](t)(f.l.PreviewRule(ctx, "ann", in))
	}
	if _, err := f.l.PreviewRule(ctx, "ann", in); !errors.Is(err, ledger.ErrRateLimited) {
		t.Fatalf("31st preview: %v", err)
	}
	must[ledger.RulePreview](t)(f.l.PreviewRule(ctx, "bob", in))
}

func TestAlwaysDoesNotDuplicateARuleKeyedByTheNormalisedMerchant(t *testing.T) {
	f := newFixture(t)
	acc := f.account("ann", "", "Mine", "EUR")
	food := f.newCategory("ann", "", "Food")
	f.rule("ann", ledger.RuleInput{Name: "iga", MerchantKey: "iga", Sign: ledger.SignOut, CategoryID: food})
	f.rec("ann", acc.ID, "IGA", -100, "")
	res := must[ledger.RunResult](t)(f.l.Run(ctx, "ann", ledger.RunInput{Mode: ledger.RunGroups,
		Groups: []ledger.RunGroupInput{{MerchantKey: "IGA", Sign: "out", CategoryID: food, CreateRule: true}}}))
	if res.RulesCreated != 0 || len(must[[]ledger.Rule](t)(f.l.Rules(ctx, "ann", ""))) != 1 {
		t.Fatalf("run = %+v", res)
	}
}
