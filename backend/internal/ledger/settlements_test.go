package ledger_test

import (
	"errors"
	"testing"

	"github.com/Rombond/budgestify/backend/internal/ledger"
)

// findSettlement reads one Settlement of a Household from its listing.
func findSettlement(t *testing.T, f *fixture, householdID, id string) ledger.Settlement {
	t.Helper()
	list := must[[]ledger.Settlement](t)(f.l.Settlements(ctx, "ann", householdID))
	for _, s := range list {
		if s.ID == id {
			return s
		}
	}
	t.Fatalf("settlement %s not found", id)
	return ledger.Settlement{}
}

// The bank line linked to a Settlement can be unlinked (#150): it goes back to income and spending, the Settlement
// keeps its status, and another line of the same amount can prove it instead. Each side unlinks its own line.
func TestUnlinkingASettlementLineFreesIt(t *testing.T) {
	f := newFixture(t)
	h := f.household()
	annAcc, bobAcc := f.account("ann", "", "Ann", "EUR"), f.account("bob", "", "Bob", "EUR")
	got := f.record("ann", ledger.TransactionInput{AccountID: annAcc.ID, Amount: eur(t, 5000), Date: "2026-11-18"})
	sent := f.record("bob", ledger.TransactionInput{AccountID: bobAcc.ID, Amount: eur(t, -5000), Date: "2026-11-17"})
	st := must[ledger.Settlement](t)(f.l.CreateSettlement(ctx, "bob", h.ID, ledger.SettlementInput{To: "ann", Amount: eur(t, 5000), Date: "2026-11-18"}))
	flow := func(user string, income, expenses int64) {
		t.Helper()
		c := must[ledger.Cashflow](t)(f.l.Cashflow(ctx, user, "", "2026-11", false))
		if c.Income.Minor() != income || c.Expenses.Minor() != expenses {
			t.Errorf("%s: %v / %v, want %d / %d", user, c.Income, c.Expenses, income, expenses)
		}
	}
	// nothing to unlink yet
	if _, err := f.l.UnlinkSettlement(ctx, "bob", st.ID); !errors.Is(err, ledger.ErrConflict) {
		t.Errorf("unlinking an empty side: %v", err)
	}
	must[ledger.Settlement](t)(f.l.MatchSettlement(ctx, "bob", st.ID, sent.ID))
	flow("ann", 5000, 0) // ann's inflow is not linked yet
	flow("bob", 0, 0)    // the debtor's outflow is linked: it stopped counting
	// the debtor picked the wrong line: unlinking frees it, the Settlement stays paid
	s := must[ledger.Settlement](t)(f.l.UnlinkSettlement(ctx, "bob", st.ID))
	if s.PaidTransactionID != "" || s.Status != ledger.SettlementPaid {
		t.Errorf("unlinked = %+v", s)
	}
	flow("bob", 0, 5000) // the outflow counts again
	// another line of the same amount can now prove it: no conflict any more, while the unlinked one still counts
	other := f.record("bob", ledger.TransactionInput{AccountID: bobAcc.ID, Amount: eur(t, -5000), Date: "2026-11-17"})
	if s2 := must[ledger.Settlement](t)(f.l.MatchSettlement(ctx, "bob", st.ID, other.ID)); s2.PaidTransactionID != other.ID {
		t.Errorf("relinked = %+v", s2)
	}
	flow("bob", 0, 5000)
	// the creditor unlinks their own proof: the Settlement stays confirmed
	if s3 := must[ledger.Settlement](t)(f.l.MatchSettlement(ctx, "ann", st.ID, got.ID)); s3.Status != ledger.SettlementConfirmed {
		t.Fatalf("confirmed = %+v", s3)
	}
	if s4 := must[ledger.Settlement](t)(f.l.UnlinkSettlement(ctx, "ann", st.ID)); s4.TransactionID != "" || s4.Status != ledger.SettlementConfirmed {
		t.Errorf("unlinked creditor = %+v", s4)
	}
	flow("ann", 5000, 0)
}

// A link whose Transaction was deleted can be replaced (#150): deleting the hand-typed duplicate and linking the
// bank's line works, while a line that is still linked keeps its slot.
func TestASettlementReplacesADeletedLine(t *testing.T) {
	f := newFixture(t)
	h := f.household()
	annAcc, bobAcc := f.account("ann", "", "Ann", "EUR"), f.account("bob", "", "Bob", "EUR")
	got := f.record("ann", ledger.TransactionInput{AccountID: annAcc.ID, Amount: eur(t, 5000), Date: "2026-11-18"})
	sent := f.record("bob", ledger.TransactionInput{AccountID: bobAcc.ID, Amount: eur(t, -5000), Date: "2026-11-17"})
	st := must[ledger.Settlement](t)(f.l.CreateSettlement(ctx, "bob", h.ID, ledger.SettlementInput{To: "ann", Amount: eur(t, 5000), Date: "2026-11-18"}))
	must[ledger.Settlement](t)(f.l.MatchSettlement(ctx, "bob", st.ID, sent.ID))
	must[ledger.Settlement](t)(f.l.MatchSettlement(ctx, "ann", st.ID, got.ID))
	// the debtor deletes the line they typed by hand and wants the bank's one
	if err := f.l.Delete(ctx, "bob", sent.ID); err != nil {
		t.Fatalf("delete: %v", err)
	}
	bank := f.record("bob", ledger.TransactionInput{AccountID: bobAcc.ID, Amount: eur(t, -5000), Date: "2026-11-16"})
	if s := must[ledger.Settlement](t)(f.l.MatchSettlement(ctx, "bob", st.ID, bank.ID)); s.PaidTransactionID != bank.ID {
		t.Errorf("replaced = %+v", s)
	}
	// a line that is still linked keeps its slot: a third one is refused
	third := f.record("bob", ledger.TransactionInput{AccountID: bobAcc.ID, Amount: eur(t, -5000), Date: "2026-11-16"})
	if _, err := f.l.MatchSettlement(ctx, "bob", st.ID, third.ID); !errors.Is(err, ledger.ErrConflict) {
		t.Errorf("linking a third line: %v", err)
	}
	// the creditor replaces a deleted proof the same way
	if err := f.l.Delete(ctx, "ann", got.ID); err != nil {
		t.Fatalf("delete: %v", err)
	}
	bankIn := f.record("ann", ledger.TransactionInput{AccountID: annAcc.ID, Amount: eur(t, 5000), Date: "2026-11-18"})
	if s := must[ledger.Settlement](t)(f.l.MatchSettlement(ctx, "ann", st.ID, bankIn.ID)); s.TransactionID != bankIn.ID || s.Status != ledger.SettlementConfirmed {
		t.Errorf("creditor replaced = %+v", s)
	}
}

// Cancelling a Settlement frees its lines (#150): they count again as income and spending, and they can be linked
// to the Settlement recorded instead, or become the leg of a Transfer.
func TestCancellingASettlementFreesItsLines(t *testing.T) {
	f := newFixture(t)
	h := f.household()
	annAcc, bobAcc := f.account("ann", "", "Ann", "EUR"), f.account("bob", "", "Bob", "EUR")
	got := f.record("ann", ledger.TransactionInput{AccountID: annAcc.ID, Amount: eur(t, 5000), Date: "2026-11-18"})
	sent := f.record("bob", ledger.TransactionInput{AccountID: bobAcc.ID, Amount: eur(t, -5000), Date: "2026-11-17"})
	st := must[ledger.Settlement](t)(f.l.CreateSettlement(ctx, "bob", h.ID, ledger.SettlementInput{To: "ann", Amount: eur(t, 5000), Date: "2026-11-18"}))
	must[ledger.Settlement](t)(f.l.MatchSettlement(ctx, "bob", st.ID, sent.ID))
	must[ledger.Settlement](t)(f.l.MatchSettlement(ctx, "ann", st.ID, got.ID))
	s := must[ledger.Settlement](t)(f.l.CancelSettlement(ctx, "ann", st.ID))
	if s.TransactionID != "" || s.PaidTransactionID != "" || s.Status != ledger.SettlementCancelled {
		t.Errorf("cancelled = %+v", s)
	}
	if c := must[ledger.Cashflow](t)(f.l.Cashflow(ctx, "ann", "", "2026-11", false)); c.Income.Minor() != 5000 {
		t.Errorf("ann income = %v, want the freed inflow", c.Income)
	}
	if c := must[ledger.Cashflow](t)(f.l.Cashflow(ctx, "bob", "", "2026-11", false)); c.Expenses.Minor() != 5000 {
		t.Errorf("bob expenses = %v, want the freed outflow", c.Expenses)
	}
	// the debtor's line proves the Settlement recorded instead
	sent2 := f.record("bob", ledger.TransactionInput{AccountID: bobAcc.ID, Amount: eur(t, -5000), Date: "2026-11-17"})
	st2 := must[ledger.Settlement](t)(f.l.CreateSettlement(ctx, "bob", h.ID, ledger.SettlementInput{To: "ann", Amount: eur(t, 5000), Date: "2026-11-18"}))
	if s2 := must[ledger.Settlement](t)(f.l.MatchSettlement(ctx, "bob", st2.ID, sent2.ID)); s2.PaidTransactionID != sent2.ID {
		t.Errorf("relinked = %+v", s2)
	}
	// or the freed line becomes the leg of a Transfer: it settled nothing any more
	if err := f.l.LinkTransfer(ctx, "bob", sent.ID, ""); err != nil {
		t.Errorf("transfer of a freed line: %v", err)
	}
}

// Editing a line linked to a Settlement (#150): an edit that still shows the payment keeps the link; one that no
// longer does (another amount, another Account, a date outside the grace period) drops it, with a History entry,
// and the line counts again as income or spending.
func TestEditingASettlementLineUnlinksIt(t *testing.T) {
	f := newFixture(t)
	h := f.household()
	annAcc, bobAcc := f.account("ann", "", "Ann", "EUR"), f.account("bob", "", "Bob", "EUR")
	got := f.record("ann", ledger.TransactionInput{AccountID: annAcc.ID, Amount: eur(t, 5000), Date: "2026-11-18"})
	sent := f.record("bob", ledger.TransactionInput{AccountID: bobAcc.ID, Amount: eur(t, -5000), Date: "2026-11-17"})
	st := must[ledger.Settlement](t)(f.l.CreateSettlement(ctx, "bob", h.ID, ledger.SettlementInput{To: "ann", Amount: eur(t, 5000), Date: "2026-11-18"}))
	must[ledger.Settlement](t)(f.l.MatchSettlement(ctx, "bob", st.ID, sent.ID))
	must[ledger.Settlement](t)(f.l.MatchSettlement(ctx, "ann", st.ID, got.ID))
	// an edit that still proves the payment keeps the link: a date inside the grace period
	if _, err := f.l.Update(ctx, "bob", sent.ID, ledger.TransactionInput{AccountID: bobAcc.ID, Amount: eur(t, -5000), Date: "2026-11-16", Description: "e-transfer"}); err != nil {
		t.Fatalf("update: %v", err)
	}
	if s := findSettlement(t, f, h.ID, st.ID); s.PaidTransactionID != sent.ID {
		t.Errorf("link dropped on a harmless edit: %+v", s)
	}
	// the amount changes: the line no longer proves the payment, the link goes and the line counts again
	if _, err := f.l.Update(ctx, "bob", sent.ID, ledger.TransactionInput{AccountID: bobAcc.ID, Amount: eur(t, -90000), Date: "2026-11-17", Description: "e-transfer"}); err != nil {
		t.Fatalf("update: %v", err)
	}
	if s := findSettlement(t, f, h.ID, st.ID); s.PaidTransactionID != "" {
		t.Errorf("stale link kept: %+v", s)
	} else if s.TransactionID != got.ID {
		t.Errorf("the creditor's link went with the debtor's: %+v", s)
	}
	if c := must[ledger.Cashflow](t)(f.l.Cashflow(ctx, "bob", "", "2026-11", false)); c.Expenses.Minor() != 90000 {
		t.Errorf("bob expenses = %v, want 900.00", c.Expenses)
	}
	// the creditor's proof unlinks the same way
	if _, err := f.l.Update(ctx, "ann", got.ID, ledger.TransactionInput{AccountID: annAcc.ID, Amount: eur(t, 90000), Date: "2026-11-18", Description: "salary"}); err != nil {
		t.Fatalf("update: %v", err)
	}
	if s := findSettlement(t, f, h.ID, st.ID); s.TransactionID != "" {
		t.Errorf("creditor link kept: %+v", s)
	}
}
