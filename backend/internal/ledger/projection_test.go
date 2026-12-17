package ledger_test

import (
	"testing"

	"github.com/Rombond/budgestify/backend/internal/ledger"
	"github.com/Rombond/budgestify/backend/internal/schedule"
)

// TestProjectionCountsAPaidBillOnce is #145: rent paid on Oct 5 and Nov 5 but not matched. The bank lines are in
// the balance already; the open Due items must not take the amount off a second time.
func TestProjectionCountsAPaidBillOnce(t *testing.T) {
	f := newFixture(t) // 2026-11-18
	acc := f.account("ann", "", "Chequing", "EUR")
	f.record("ann", ledger.TransactionInput{AccountID: acc.ID, Amount: eur(t, 350000), Date: "2026-10-01"})
	must[ledger.RecurringCharge](t)(f.l.CreateRecurringCharge(ctx, "ann", ledger.RecurringChargeInput{
		Name: "Rent", Amount: eur(t, -100000), AccountID: acc.ID, Rule: monthly(5)})) // Sep 5, Oct 5, Nov 5, Dec 5
	f.record("ann", ledger.TransactionInput{AccountID: acc.ID, Amount: eur(t, -100000), Date: "2026-10-05"})
	f.record("ann", ledger.TransactionInput{AccountID: acc.ID, Amount: eur(t, -100000), Date: "2026-11-05"})
	p := must[ledger.Projection](t)(f.l.ProjectAccount(ctx, "ann", acc.ID, 45))
	// 3500 − 1000 − 1000 in the balance; the two past rents are settled by their lines, only Dec 5 is still to come.
	if p.Points[0].Balance.Minor() != 150000 {
		t.Errorf("today = %+v", p.Points[0])
	}
	if p.Lowest.Date != "2026-12-05" || p.Lowest.Balance.Minor() != 50000 {
		t.Errorf("lowest = %+v", p.Lowest)
	}
	if len(p.Items) != 1 || p.Items[0].Date != "2026-12-05" {
		t.Errorf("items = %+v", p.Items)
	}
	if p.Overdue != 0 || p.NotIncluded != 0 {
		t.Errorf("counts: overdue %d, notIncluded %d", p.Overdue, p.NotIncluded)
	}
}

// TestProjectionLeavesOutALateUnpaidBill is #145's other half: a bill past its Grace period with no line that
// could settle it is left out of the figure, and counted apart.
func TestProjectionLeavesOutALateUnpaidBill(t *testing.T) {
	f := newFixture(t) // 2026-11-18
	acc := f.account("ann", "", "Chequing", "EUR")
	f.record("ann", ledger.TransactionInput{AccountID: acc.ID, Amount: eur(t, 50000), Date: "2026-10-01"})
	must[ledger.RecurringCharge](t)(f.l.CreateRecurringCharge(ctx, "ann", ledger.RecurringChargeInput{
		Name: "Rent", Amount: eur(t, -100000), AccountID: acc.ID, Rule: monthly(5)}))
	p := must[ledger.Projection](t)(f.l.ProjectAccount(ctx, "ann", acc.ID, 45))
	// Oct 5 and Nov 5 are overdue and unpaid: left out, counted apart. Dec 5 is still to come.
	if p.Points[0].Balance.Minor() != 50000 {
		t.Errorf("today = %+v", p.Points[0])
	}
	if p.Lowest.Date != "2026-12-05" || p.Lowest.Balance.Minor() != -50000 {
		t.Errorf("lowest = %+v", p.Lowest)
	}
	if len(p.Items) != 1 || p.Items[0].Date != "2026-12-05" {
		t.Errorf("items = %+v", p.Items)
	}
	if p.Overdue != 2 {
		t.Errorf("overdue = %d", p.Overdue)
	}
}

// TestProjectionCountsLinesDatedToCome is #156: a Transaction dated after today is not in the balance yet, but
// the projection knows about it — with or without a match, and whatever the charges say.
func TestProjectionCountsLinesDatedToCome(t *testing.T) {
	f := newFixture(t) // 2026-11-18
	acc := f.account("ann", "", "Chequing", "EUR")
	f.record("ann", ledger.TransactionInput{AccountID: acc.ID, Amount: eur(t, 50000), Date: "2026-11-18"})
	c := must[ledger.RecurringCharge](t)(f.l.CreateRecurringCharge(ctx, "ann", ledger.RecurringChargeInput{
		Name: "Rent", Amount: eur(t, -100000), AccountID: acc.ID,
		Rule: schedule.Rule{Every: 1, Unit: schedule.Months, Anchor: schedule.NewDate(2026, 11, 25)}}))
	// The Due item alone: 500 today, −500 on Nov 25.
	p := must[ledger.Projection](t)(f.l.ProjectAccount(ctx, "ann", acc.ID, 20))
	if p.Lowest.Date != "2026-11-25" || p.Lowest.Balance.Minor() != -50000 {
		t.Errorf("item alone: %+v", p.Lowest)
	}
	// The line dated to come, unmatched: counted at its own date, the item is not taken off again.
	paid := f.record("ann", ledger.TransactionInput{AccountID: acc.ID, Amount: eur(t, -100000), Date: "2026-11-25"})
	p = must[ledger.Projection](t)(f.l.ProjectAccount(ctx, "ann", acc.ID, 20))
	if p.Lowest.Date != "2026-11-25" || p.Lowest.Balance.Minor() != -50000 {
		t.Errorf("unmatched line: %+v", p.Lowest)
	}
	// Matched: the item drops out, the line is counted once.
	must[ledger.DueItem](t)(f.l.MatchDueItem(ctx, "ann", c.ID, "2026-11-25", paid.ID))
	p = must[ledger.Projection](t)(f.l.ProjectAccount(ctx, "ann", acc.ID, 20))
	if p.Lowest.Date != "2026-11-25" || p.Lowest.Balance.Minor() != -50000 {
		t.Errorf("matched: %+v", p.Lowest)
	}
	// A line to come with no charge of its own joins the projection too.
	f.record("ann", ledger.TransactionInput{AccountID: acc.ID, Amount: eur(t, 350000), Date: "2026-12-01"})
	p = must[ledger.Projection](t)(f.l.ProjectAccount(ctx, "ann", acc.ID, 20))
	if last := p.Points[len(p.Points)-1]; last.Date != "2026-12-01" || last.Balance.Minor() != 300000 {
		t.Errorf("income line: %+v", last)
	}
}
