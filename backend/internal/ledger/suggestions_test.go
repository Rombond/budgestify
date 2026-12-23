package ledger_test

import (
	"errors"
	"testing"

	"github.com/Rombond/budgestify/backend/internal/ledger"
)

func (f *fixture) seedID(user, householdID, key string) string {
	f.t.Helper()
	var walk func([]ledger.Category) string
	walk = func(cs []ledger.Category) string {
		for _, c := range cs {
			if c.SeedKey == key {
				return c.ID
			}
			if id := walk(c.Children); id != "" {
				return id
			}
		}
		return ""
	}
	if id := walk(must[[]ledger.Category](f.t)(f.l.Categories(ctx, user, householdID))); id != "" {
		return id
	}
	f.t.Fatalf("no seed %q", key)
	return ""
}

func (f *fixture) group(res ledger.Suggestions, key string) (ledger.SuggestionGroup, bool) {
	for _, g := range res.Groups {
		if g.MerchantKey == key {
			return g, true
		}
	}
	return ledger.SuggestionGroup{}, false
}

func TestSuggestionsGroupUncategorisedLinesByMerchantAndLearnFromTheUsersChoices(t *testing.T) {
	f := newFixture(t)
	acc := f.account("ann", "", "Mine", "EUR")
	food := f.seedID("ann", "", "restaurants")
	line := func(desc string, minor int64, cat string) ledger.Transaction {
		return f.record("ann", ledger.TransactionInput{AccountID: acc.ID, Amount: eur(t, minor), Date: "2026-11-02", Description: desc, CategoryID: cat})
	}
	for i := 0; i < 3; i++ { // history: the user put CAFE OLIMPICO in restaurants
		line("CAFE OLIMPICO #12", -450, food)
	}
	line("CAFE OLIMPICO 99", -500, "")
	line("Cafe Olimpico", -700, "")
	line("IGA EXTRA 8421", -2000, "")
	line("SALARY ACME", 250000, "")
	line("", -100, "") // no Merchant: not in a group, so not to review either
	res := must[ledger.Suggestions](t)(f.l.Suggestions(ctx, "ann", ""))
	if res.Uncategorised != 4 {
		t.Fatalf("uncategorised = %d", res.Uncategorised)
	}
	g, ok := f.group(res, "CAFE OLIMPICO")
	if !ok || g.Count != 2 || g.Sign != "out" || g.Merchant != "Cafe Olimpico" || len(g.Samples) != 2 || len(g.Totals) != 1 || g.Totals[0].Minor() != -1200 {
		t.Fatalf("group = %+v", g)
	}
	if g.Suggestion == nil || g.Suggestion.CategoryID != food || g.Suggestion.Source != "learned" {
		t.Fatalf("suggestion = %+v", g.Suggestion)
	}
	if iga, _ := f.group(res, "IGA EXTRA"); iga.Suggestion == nil || iga.Suggestion.CategoryID != f.seedID("ann", "", "groceries") || iga.Suggestion.Source != "builtin" {
		t.Fatalf("iga = %+v", iga.Suggestion)
	}
	if sal, _ := f.group(res, "SALARY ACME"); sal.Sign != "in" || sal.Suggestion == nil || sal.Suggestion.CategoryID != f.seedID("ann", "", "salary") {
		t.Fatalf("salary = %+v", sal)
	}
	if res.Groups[0].MerchantKey != "CAFE OLIMPICO" {
		t.Fatalf("largest group first, got %q", res.Groups[0].MerchantKey)
	}
	// nothing was applied
	if p := must[ledger.Page](t)(f.l.Transactions(ctx, "ann", ledger.Filter{Uncategorised: true})); len(p.Transactions) != 5 {
		t.Fatalf("lines changed: %d uncategorised", len(p.Transactions))
	}
	// lines the User categorised by hand since do not count against a user's source: a rule-made category is evidence, a learned one is not
	one := line("TEA SHOP", -300, "")
	if _, err := f.l.Update(ctx, "ann", one.ID, ledger.TransactionInput{AccountID: acc.ID, Amount: eur(t, -300), Date: "2026-11-02", Description: "TEA SHOP", CategoryID: food}); err != nil {
		t.Fatal(err)
	}
	if g, _ := f.group(must[ledger.Suggestions](t)(f.l.Suggestions(ctx, "ann", "")), "TEA SHOP"); g.Count != 0 {
		t.Fatalf("a categorised line is listed: %+v", g)
	}
}

func TestSuggestionsNeverLearnFromAnotherMembersPrivateLines(t *testing.T) {
	f := newFixture(t)
	h := f.household()
	annOwn := f.account("ann", "", "Ann own", "EUR")
	bobOwn := f.account("bob", "", "Bob own", "EUR")
	joint := f.account("ann", h.ID, "Joint", "EUR")
	annCat := f.newCategory("ann", h.ID, "Ann private")
	shop := f.newCategory("ann", h.ID, "Shared habit")
	bobCat := f.newCategory("bob", h.ID, "x") // keep a second Household category around
	_ = bobCat
	rec := func(user, account, desc, cat string, shared bool) {
		in := ledger.TransactionInput{AccountID: account, Amount: eur(t, -1000), Date: "2026-11-02", Description: desc, CategoryID: cat, HouseholdID: h.ID}
		if shared {
			in.Shared = yes
		}
		f.record(user, in)
	}
	// ann's private lines in the Household (owner ann, not Shared) with a category
	for i := 0; i < 4; i++ {
		rec("ann", annOwn.ID, "SECRET CLUB", annCat, false)
	}
	// Shared lines everyone sees with a category
	for i := 0; i < 3; i++ {
		rec("ann", joint.ID, "FAMILY BAKERY", shop, true)
	}
	// bob has uncategorised lines for both merchants in the same Household
	rec("bob", bobOwn.ID, "SECRET CLUB", "", false)
	rec("bob", bobOwn.ID, "SECRET CLUB", "", false)
	rec("bob", joint.ID, "FAMILY BAKERY", "", true)

	bob := must[ledger.Suggestions](t)(f.l.Suggestions(ctx, "bob", ""))
	if g, ok := f.group(bob, "SECRET CLUB"); !ok || g.Suggestion != nil && g.Suggestion.Source == "learned" || len(g.Alternatives) != 0 {
		t.Fatalf("bob learned from ann's private lines: %+v", g)
	}
	if g, ok := f.group(bob, "FAMILY BAKERY"); !ok || g.Suggestion == nil || g.Suggestion.CategoryID != shop {
		t.Fatalf("bob does not learn from Shared lines: %+v", g)
	}
	for _, g := range bob.Groups {
		for _, s := range g.Samples {
			if s.OwnerUserID == "ann" {
				t.Fatalf("bob sees ann's line %+v", s)
			}
		}
	}
	// the single-line endpoint has the same boundary
	r := must[ledger.SuggestionResult](t)(f.l.Suggest(ctx, "bob", ledger.SuggestInput{Description: "SECRET CLUB", AccountID: joint.ID, Minor: -500}))
	if r.Suggestion != nil && r.Suggestion.Source == "learned" || len(r.Alternatives) != 0 {
		t.Fatalf("suggest leaked: %+v", r)
	}
	// a Household's set learns from Shared lines only, ann's own included: her private lines teach nobody
	r = must[ledger.SuggestionResult](t)(f.l.Suggest(ctx, "ann", ledger.SuggestInput{Description: "SECRET CLUB", AccountID: annOwn.ID, Minor: -500, HouseholdID: h.ID}))
	if r.Suggestion != nil && r.Suggestion.Source == "learned" {
		t.Fatalf("ann's private lines in the Household taught its set: %+v", r)
	}
	// a non-Member cannot ask for the Household, nor use its Account
	if _, err := f.l.Suggestions(ctx, "cid", h.ID); !errors.Is(err, ledger.ErrNotFound) {
		t.Fatalf("cid: %v", err)
	}
	if _, err := f.l.Suggest(ctx, "cid", ledger.SuggestInput{Description: "x", AccountID: joint.ID}); !errors.Is(err, ledger.ErrNotFound) {
		t.Fatalf("cid suggest: %v", err)
	}
}

func TestPersonalAndHouseholdCategorySetsLearnApart(t *testing.T) {
	f := newFixture(t)
	h := f.household()
	own := f.account("ann", "", "Mine", "EUR")
	joint := f.account("ann", h.ID, "Joint", "EUR")
	mine, ours := f.newCategory("ann", "", "Mine"), f.newCategory("ann", h.ID, "Ours")
	for i := 0; i < 3; i++ {
		f.record("ann", ledger.TransactionInput{AccountID: own.ID, Amount: eur(t, -100), Date: "2026-11-02", Description: "GYM CLUB", CategoryID: mine})
	}
	f.record("ann", ledger.TransactionInput{AccountID: joint.ID, Amount: eur(t, -100), Date: "2026-11-02", Description: "GYM CLUB"})
	res := must[ledger.Suggestions](t)(f.l.Suggestions(ctx, "ann", ""))
	g, ok := f.group(res, "GYM CLUB")
	if !ok || g.HouseholdID != h.ID || g.Suggestion != nil && g.Suggestion.Source == "learned" {
		t.Fatalf("the Household set used a personal category: %+v", g)
	}
	_ = ours
	r := must[ledger.SuggestionResult](t)(f.l.Suggest(ctx, "ann", ledger.SuggestInput{Description: "gym club", AccountID: own.ID, Minor: -1}))
	if r.Suggestion == nil || r.Suggestion.CategoryID != mine {
		t.Fatalf("personal = %+v", r)
	}
}

func TestLearningIsPerSign(t *testing.T) {
	f := newFixture(t)
	acc := f.account("ann", "", "Mine", "EUR")
	income := f.newCategory("ann", "", "Refunds")
	for i := 0; i < 3; i++ {
		f.record("ann", ledger.TransactionInput{AccountID: acc.ID, Amount: eur(t, 500), Date: "2026-11-02", Description: "ACME", CategoryID: income})
	}
	f.record("ann", ledger.TransactionInput{AccountID: acc.ID, Amount: eur(t, -900), Date: "2026-11-03", Description: "ACME"})
	g, ok := f.group(must[ledger.Suggestions](t)(f.l.Suggestions(ctx, "ann", "")), "ACME")
	if !ok || g.Sign != "out" || g.Suggestion != nil || len(g.Alternatives) != 0 {
		t.Fatalf("an outflow learned from income lines: %+v", g)
	}
}

func TestAnIgnoredMerchantLeavesTheReviewUntilBroughtBack(t *testing.T) {
	f := newFixture(t)
	acc := f.account("ann", "", "Mine", "EUR")
	line := func(desc string) {
		f.record("ann", ledger.TransactionInput{AccountID: acc.ID, Amount: eur(t, -500), Date: "2026-11-02", Description: desc})
	}
	for range 3 {
		line("IGA EXTRA 8421")
	}
	line("CAFE OLIMPICO")
	line("CAFE OLIMPICO")
	iga := []ledger.IgnoreInput{{MerchantKey: "IGA EXTRA", Sign: "out"}}
	check := func(count int, ignored bool) {
		t.Helper()
		res := must[ledger.Suggestions](t)(f.l.Suggestions(ctx, "ann", ""))
		badge := must[ledger.Suggestions](t)(f.l.UncategorisedCount(ctx, "ann", ""))
		if g, _ := f.group(res, "IGA EXTRA"); g.Ignored != ignored || res.Uncategorised != count || badge.Uncategorised != count {
			t.Fatalf("ignored %v, count %d, badge %d; want %v and %d", g.Ignored, res.Uncategorised, badge.Uncategorised, ignored, count)
		}
	}
	if err := f.l.IgnoreMerchants(ctx, "ann", iga, true); err != nil {
		t.Fatal(err)
	}
	line("IGA EXTRA 9") // those to come too
	check(2, true)
	run := must[ledger.RunResult](t)(f.l.Run(ctx, "ann", ledger.RunInput{Mode: ledger.RunSuggestions}))
	if g, _ := f.group(must[ledger.Suggestions](t)(f.l.Suggestions(ctx, "ann", "")), "IGA EXTRA"); g.Count != 4 {
		t.Fatalf("a suggestions run took an ignored Merchant: %+v", run)
	}
	if err := f.l.IgnoreMerchants(ctx, "ann", iga, false); err != nil {
		t.Fatal(err)
	}
	if g, _ := f.group(must[ledger.Suggestions](t)(f.l.Suggestions(ctx, "ann", "")), "IGA EXTRA"); g.Ignored {
		t.Fatal("still ignored")
	}
	if err := f.l.IgnoreMerchants(ctx, "ann", []ledger.IgnoreInput{{HouseholdID: "nope", MerchantKey: "X", Sign: "out"}}, true); !errors.Is(err, ledger.ErrNotFound) {
		t.Fatalf("another Household: %v", err)
	}
}
