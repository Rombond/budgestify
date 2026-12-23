package ledger_test

import (
	"errors"
	"testing"

	"github.com/Rombond/budgestify/backend/internal/ledger"
)

func TestSubcategoryIsProposedThenCreatedWithItsLinesAndLaterOnesFollow(t *testing.T) {
	f := newFixture(t)
	acc := f.account("ann", "", "Ann", "EUR")
	restaurants := f.seedID("ann", "", "restaurants")
	line := func(desc, cat string) ledger.Transaction {
		return f.record("ann", ledger.TransactionInput{AccountID: acc.ID, Amount: eur(t, -500), Date: "2026-11-02", Description: desc, CategoryID: cat})
	}
	var coffees []ledger.Transaction
	for range ledger.MinSubcategoryLines - 1 {
		coffees = append(coffees, line("Tim Hortons #12", restaurants))
	}
	line("PIZZERIA NAPOLI", restaurants)
	if got := must[[]ledger.SubcategorySuggestion](t)(f.l.SubcategorySuggestions(ctx, "ann", "")); len(got) != 0 {
		t.Fatalf("proposed too early: %+v", got)
	}
	coffees = append(coffees, line("Tim Hortons #12", restaurants))
	got := must[[]ledger.SubcategorySuggestion](t)(f.l.SubcategorySuggestions(ctx, "ann", ""))
	if len(got) != 1 || got[0].Key != "restaurants/cafe" || got[0].ParentID != restaurants || got[0].Count != len(coffees) ||
		len(got[0].Totals) != 1 || got[0].Totals[0].Minor() != -2500 || len(got[0].Merchants) != 1 {
		t.Fatalf("proposed %+v", got)
	}
	if other := must[[]ledger.SubcategorySuggestion](t)(f.l.SubcategorySuggestions(ctx, "bob", "")); len(other) != 0 {
		t.Fatalf("bob is offered ann's: %+v", other)
	}
	cat, res, err := f.l.AcceptSubcategory(ctx, "ann", "", "restaurants/cafe")
	if err != nil || cat.ParentID != restaurants || res.Categorised != len(coffees) {
		t.Fatalf("accept = %+v, %+v, %v", cat, res, err)
	}
	if now := must[ledger.Transaction](t)(f.l.Transaction(ctx, "ann", coffees[0].ID)); now.CategoryID != cat.ID {
		t.Fatalf("line = %+v", now)
	}
	if _, _, err := f.l.AcceptSubcategory(ctx, "ann", "", "restaurants/cafe"); !errors.Is(err, ledger.ErrConflict) {
		t.Fatalf("accepted twice: %v", err)
	}
	next := line("Starbucks Coffee", "")
	must[ledger.SortResult](t)(f.l.Sort(ctx, "ann"))
	if now := must[ledger.Transaction](t)(f.l.Transaction(ctx, "ann", next.ID)); now.CategoryID != cat.ID || now.CategorySource != "builtin" {
		t.Fatalf("a new coffee = %+v", now)
	}
	undo := must[ledger.UndoResult](t)(f.l.UndoRun(ctx, "ann", res.RunID))
	if undo.Reverted != len(coffees) {
		t.Fatalf("undo = %+v", undo)
	}
}

func TestDeclinedSubcategoryIsNotProposedAgain(t *testing.T) {
	f := newFixture(t)
	acc := f.account("ann", "", "Ann", "EUR")
	for i := range 2 * ledger.MinSubcategoryLines {
		desc := "Tim Hortons #12"
		if i%2 == 0 {
			desc = "PIZZERIA NAPOLI"
		}
		f.record("ann", ledger.TransactionInput{AccountID: acc.ID, Amount: eur(t, -500), Date: "2026-11-02", Description: desc, CategoryID: f.seedID("ann", "", "restaurants")})
	}
	if err := f.l.DismissSubcategory(ctx, "ann", "", "restaurants/cafe"); err != nil {
		t.Fatal(err)
	}
	if err := f.l.DismissSubcategory(ctx, "ann", "", "restaurants"); !errors.Is(err, ledger.ErrInvalid) {
		t.Fatalf("declined a default category: %v", err)
	}
	if got := must[[]ledger.SubcategorySuggestion](t)(f.l.SubcategorySuggestions(ctx, "ann", "")); len(got) != 0 {
		t.Fatalf("still proposed: %+v", got)
	}
}

func TestSavingALineConfirmsItsAutomaticCategory(t *testing.T) {
	f := newFixture(t)
	acc := f.account("ann", "", "Ann", "EUR")
	in := ledger.TransactionInput{AccountID: acc.ID, Amount: eur(t, -500), Date: "2026-11-02", Description: "RETRAIT DAB PARIS"}
	tx := f.record("ann", in)
	must[ledger.SortResult](t)(f.l.Sort(ctx, "ann"))
	now := must[ledger.Transaction](t)(f.l.Transaction(ctx, "ann", tx.ID))
	if now.CategoryID != f.seedID("ann", "", "cash") || now.CategorySource != "builtin" {
		t.Fatalf("cash machine = %+v", now)
	}
	in.CategoryID = now.CategoryID
	if now = must[ledger.Transaction](t)(f.l.Update(ctx, "ann", tx.ID, in)); now.CategorySource != "user" {
		t.Fatalf("saved = %+v", now)
	}
}
