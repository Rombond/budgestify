package ledger_test

import (
	"testing"

	"github.com/Rombond/budgestify/backend/internal/ledger"
)

func TestCategorySourceFollowsEveryWritePath(t *testing.T) {
	f := newFixture(t)
	h := f.household()
	joint := f.account("ann", h.ID, "Joint", "EUR")
	food, other := f.newCategory("ann", h.ID, "Food"), f.newCategory("ann", h.ID, "Other")
	f.rule("ann", ledger.RuleInput{HouseholdID: h.ID, Name: "Bakery", Contains: "bakery", CategoryID: food})
	in := func(desc, cat string) ledger.TransactionInput {
		return ledger.TransactionInput{AccountID: joint.ID, Amount: eur(t, -450), Date: "2026-11-02", Description: desc, CategoryID: cat}
	}

	// Record: a typed category is the user's, a rule's is 'rule', none has no source
	typed := f.record("ann", in("shop", other))
	ruled := f.record("ann", in("CORNER BAKERY", ""))
	none := f.record("ann", in("garage", ""))
	if typed.CategorySource != "user" || ruled.CategorySource != "rule" || none.CategorySource != "" {
		t.Fatalf("record sources = %q %q %q", typed.CategorySource, ruled.CategorySource, none.CategorySource)
	}

	// Update: unchanged category keeps its source, a changed one becomes the user's, cleared has none
	u := must[ledger.Transaction](t)(f.l.Update(ctx, "ann", ruled.ID, in("CORNER BAKERY", food)))
	if u.CategorySource != "rule" {
		t.Fatalf("unchanged update source = %q, want rule", u.CategorySource)
	}
	u = must[ledger.Transaction](t)(f.l.Update(ctx, "ann", ruled.ID, in("CORNER BAKERY", other)))
	if u.CategorySource != "user" {
		t.Fatalf("changed update source = %q, want user", u.CategorySource)
	}
	u = must[ledger.Transaction](t)(f.l.Update(ctx, "ann", ruled.ID, in("CORNER BAKERY", "")))
	if u.CategoryID != "" || u.CategorySource != "" {
		t.Fatalf("cleared update = %+v", u)
	}
	u = must[ledger.Transaction](t)(f.l.Update(ctx, "ann", none.ID, in("garage", food)))
	if u.CategorySource != "user" {
		t.Fatalf("categorising update source = %q, want user", u.CategorySource)
	}

	// ApplyRules writes 'rule' on uncategorised lines only; the user's source stays
	// make an uncategorised line by clearing a ruled one, so apply has work
	cleared := must[ledger.Transaction](t)(f.l.Update(ctx, "ann", ruled.ID, in("CORNER BAKERY", "")))
	if res := must[ledger.ApplyResult](t)(f.l.ApplyRules(ctx, "ann")); res.Categorised == 0 {
		t.Fatalf("apply = %+v", res)
	}
	if got := must[ledger.Transaction](t)(f.l.Transaction(ctx, "ann", cleared.ID)); got.CategorySource != "rule" || got.CategoryID != food {
		t.Fatalf("applied line = %+v", got)
	}
	if got := must[ledger.Transaction](t)(f.l.Transaction(ctx, "ann", typed.ID)); got.CategorySource != "user" || got.CategoryID != other {
		t.Fatalf("automatic path touched a user line: %+v", got)
	}
}

func TestDeletingACategoryClearsTheSource(t *testing.T) {
	f := newFixture(t)
	h := f.household()
	joint := f.account("ann", h.ID, "Joint", "EUR")
	cat := f.newCategory("ann", h.ID, "Food")
	l := f.record("ann", ledger.TransactionInput{AccountID: joint.ID, Amount: eur(t, -450), Date: "2026-11-02", CategoryID: cat})
	if l.CategorySource != "user" {
		t.Fatalf("source = %q", l.CategorySource)
	}
	if err := f.l.DeleteCategory(ctx, "ann", cat); err != nil {
		t.Fatal(err)
	}
	if got := must[ledger.Transaction](t)(f.l.Transaction(ctx, "ann", l.ID)); got.CategoryID != "" || got.CategorySource != "" {
		t.Fatalf("line = %+v", got)
	}
}

func TestMovingAnAccountKeepsTheSourceOfMappedCategoriesAndClearsTheRest(t *testing.T) {
	f := newFixture(t)
	h := f.household()
	acc := f.account("ann", "", "Mine", "EUR")
	mine := f.newCategory("ann", "", "Mine")
	l := f.record("ann", ledger.TransactionInput{AccountID: acc.ID, Amount: eur(t, -450), Date: "2026-11-02", CategoryID: mine})
	if _, err := f.l.MoveAccount(ctx, "ann", acc.ID, h.ID); err != nil {
		t.Fatal(err)
	}
	got := must[ledger.Transaction](t)(f.l.Transaction(ctx, "ann", l.ID))
	if got.CategoryID == "" && got.CategorySource != "" {
		t.Fatalf("a cleared category kept a source: %+v", got)
	}
	if got.CategoryID != "" && got.CategorySource != "user" {
		t.Fatalf("source = %q", got.CategorySource)
	}
}
