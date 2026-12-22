package ledger_test

import (
	"errors"
	"testing"

	"github.com/Rombond/budgestify/backend/internal/ledger"
)

func TestTakingMoneyBackFromTheJointAccountClearsWhatTheHouseholdOwes(t *testing.T) {
	f := newFixture(t)
	h, yes := f.household(), true
	joint := f.account("ann", h.ID, "Joint", "EUR")
	mine, bobs := f.account("ann", "", "Mine", "EUR"), f.account("bob", "", "Bob's", "EUR")
	net := func(want int64) {
		t.Helper()
		got := map[string]int64{}
		for _, m := range must[ledger.Balances](t)(f.l.Balances(ctx, "bob", h.ID)).Members {
			got[m.ID] = m.Net.Minor()
		}
		if got["ann"] != want || got["bob"] != -want {
			t.Fatalf("balances %v, want ann %d", got, want)
		}
	}
	move := func(actor, from, to string, minor int64) ledger.Transfer {
		t.Helper()
		return must[ledger.Transfer](t)(f.l.Transfer(ctx, actor, ledger.TransferInput{FromAccountID: from, ToAccountID: to, Amount: eur(t, minor), Date: "2026-11-20"}))
	}
	move("ann", mine.ID, joint.ID, 50000) // each one's part of the month: no balance
	net(0)
	f.record("ann", ledger.TransactionInput{AccountID: mine.ID, Amount: eur(t, -10000), Date: "2026-11-18", HouseholdID: h.ID, Shared: &yes})
	net(5000)
	back := move("ann", joint.ID, mine.ID, 10000)
	net(0)
	if a := must[ledger.Cashflow](t)(f.l.Cashflow(ctx, "ann", h.ID, "2026-11", false)).Expenses; a.Minor() != 10000 {
		t.Errorf("spending %v, want the shared line only", a)
	}

	// the Accounts cannot change owner while that would bring the debt back
	var blocked *ledger.MoveBlockedError
	if _, err := f.l.MoveAccount(ctx, "ann", joint.ID, ""); !errors.As(err, &blocked) || blocked.Reason != ledger.MoveReimbursements {
		t.Errorf("moving the joint account out: %v", err)
	}
	net(0)
	if err := f.l.UnlinkTransfer(ctx, "ann", back.Out.ID); err != nil {
		t.Fatal(err)
	}
	net(5000)

	// bob, a plain Member, links his own line to the joint one the bank recorded
	out := f.record("ann", ledger.TransactionInput{AccountID: joint.ID, Amount: eur(t, -3000), Date: "2026-11-20"})
	in := f.record("bob", ledger.TransactionInput{AccountID: bobs.ID, Amount: eur(t, 3000), Date: "2026-11-20"})
	if err := f.l.LinkTransfer(ctx, "bob", in.ID, out.ID); err != nil {
		t.Fatal(err)
	}
	net(6500)
}
