package ledger_test

import (
	"errors"
	"testing"

	"github.com/Rombond/budgestify/backend/internal/ledger"
	"github.com/Rombond/budgestify/backend/internal/money"
)

func TestLinkTwoExistingLinesAsATransfer(t *testing.T) {
	f := newFixture(t)
	h := f.household()
	bank, card, usd := f.account("ann", "", "Bank", "EUR"), f.account("ann", "", "Card", "EUR"), must[ledger.Account](t)(
		f.l.CreateAccount(ctx, "ann", ledger.AccountInput{Name: "US", Type: ledger.Checking, Currency: "USD", OpeningBalance: mustMoney(t, 0, "USD")}))
	cats := must[[]ledger.Category](t)(f.l.Categories(ctx, "ann", ""))
	rec := func(acc string, a money.Amount, d ledger.Date, in ledger.TransactionInput) ledger.Transaction {
		in.AccountID, in.Amount, in.Date = acc, a, d
		return f.record("ann", in)
	}
	out := rec(bank.ID, eur(t, -20000), "2026-11-01", ledger.TransactionInput{CategoryID: seeded(cats, "shopping")})
	in := rec(card.ID, eur(t, 20000), "2026-11-06", ledger.TransactionInput{})
	late := rec(card.ID, eur(t, 20000), "2026-11-09", ledger.TransactionInput{})
	foreign := rec(usd.ID, mustMoney(t, 21700, "USD"), "2026-11-03", ledger.TransactionInput{})
	rec(card.ID, eur(t, 19999), "2026-11-02", ledger.TransactionInput{}) // another amount: no candidate

	var ids []string
	for _, c := range must[[]ledger.Transaction](t)(f.l.TransferCandidates(ctx, "ann", out.ID)) {
		ids = append(ids, c.ID)
	}
	if !equal(ids, []string{in.ID, late.ID, foreign.ID}) {
		t.Fatalf("candidates = %v", ids)
	}
	link := func(a, b string) error { return f.l.LinkTransfer(ctx, "ann", a, b) }
	if err := link(out.ID, in.ID); err != nil {
		t.Fatal(err)
	}
	spent := must[map[string]money.Amount](t)(f.l.Spending(ctx, "ann", ledger.Filter{}))
	if a := spent["EUR"]; a.Minor() != 0 {
		t.Errorf("a transfer counts as spending: %v", a)
	}
	if got := must[ledger.Transaction](t)(f.l.Transaction(ctx, "ann", out.ID)); got.TransferID == "" || got.CategoryID != "" {
		t.Errorf("leg = %+v", got)
	}
	if err := link(out.ID, late.ID); !errors.Is(err, ledger.ErrConflict) {
		t.Errorf("a leg linked twice: %v", err)
	}
	if err := f.l.UnlinkTransfer(ctx, "ann", in.ID); err != nil {
		t.Fatal(err)
	}
	if got := must[ledger.Transaction](t)(f.l.Transaction(ctx, "ann", out.ID)); got.TransferID != "" || got.CategoryID == "" {
		t.Errorf("after unlinking = %+v", got)
	}

	// two currencies: the rate is the one the amounts imply
	if err := link(foreign.ID, out.ID); err != nil {
		t.Fatal(err)
	}
	if got := must[ledger.Transaction](t)(f.l.Transaction(ctx, "ann", out.ID)); got.Rate != "1.085" {
		t.Errorf("rate = %q", got.Rate)
	}
	// the other leg is not followed here
	if err := link(late.ID, ""); err != nil {
		t.Fatal(err)
	}
	if err := f.l.UnlinkTransfer(ctx, "ann", late.ID); err != nil {
		t.Errorf("unlink a lone leg: %v", err)
	}

	if err := link(in.ID, late.ID); !errors.Is(err, ledger.ErrInvalid) {
		t.Errorf("same account: %v", err)
	}
	shared := rec(bank.ID, eur(t, -20000), "2026-11-05", ledger.TransactionInput{HouseholdID: h.ID, Shared: yes})
	if err := link(shared.ID, in.ID); !errors.Is(err, ledger.ErrConflict) {
		t.Errorf("a shared expense on a personal account: %v", err)
	}
	if err := f.l.LinkTransfer(ctx, "bob", in.ID, ""); !errors.Is(err, ledger.ErrNotFound) {
		t.Errorf("someone else's line: %v", err)
	}
}

func mustMoney(t *testing.T, minor int64, ccy string) money.Amount {
	t.Helper()
	return must[money.Amount](t)(money.New(minor, ccy))
}
