package ledger_test

import (
	"testing"
	"time"

	"github.com/Rombond/budgestify/backend/internal/ledger"
	"github.com/Rombond/budgestify/backend/internal/schedule"
	"github.com/Rombond/budgestify/backend/internal/store"
)

func TestReceivedIncomeCountsOnceWhetherPlannedOrNot(t *testing.T) {
	f := newFixture(t)
	acc := f.account("ann", "", "Ann", "EUR")
	salary := f.seedID("ann", "", "salary")
	pay := func(day ledger.Date, minor int64) ledger.Transaction {
		return f.record("ann", ledger.TransactionInput{AccountID: acc.ID, Amount: eur(t, minor), Date: day, Description: "PAYROLL ACME", CategoryID: salary})
	}
	income := func() int64 {
		return must[map[string]ledgerTotals](t)(leftToLive(f, "ann", "", "2026-11"))["EUR"][0]
	}
	first := pay("2026-11-05", 200000)
	if got := income(); got != 200000 {
		t.Fatalf("received, not planned: income = %d", got)
	}
	c := must[ledger.RecurringCharge](t)(f.l.CreateRecurringCharge(ctx, "ann", ledger.RecurringChargeInput{Name: "Salary", Amount: eur(t, 200000),
		AccountID: acc.ID, CategoryID: salary, Rule: schedule.Rule{Every: 2, Unit: schedule.Weeks, Anchor: schedule.Date{Year: 2026, Month: 11, Day: 5}}}))
	if got := income(); got != 400000 {
		t.Fatalf("one pay received, one to come: income = %d", got)
	}
	second := pay("2026-11-19", 210000) // another amount, from the same payer
	if got := income(); got != 410000 {
		t.Fatalf("both received: income = %d", got)
	}
	due := f.due("ann", ledger.DueFilter{From: "2026-11-01", To: "2026-11-30", ChargeID: c.ID})
	if len(due) != 2 || due[0].TransactionID != first.ID || due[1].TransactionID != second.ID {
		t.Fatalf("due = %+v", due)
	}

	// the User's word is final
	must[ledger.DueItem](t)(f.l.UnmatchDueItem(ctx, "ann", c.ID, "2026-11-05"))
	must[ledger.SortResult](t)(f.l.Sort(ctx, "ann"))
	if due = f.due("ann", ledger.DueFilter{From: "2026-11-01", To: "2026-11-30", ChargeID: c.ID}); due[0].TransactionID != "" {
		t.Fatalf("matched again: %+v", due[0])
	}
}

func TestAPaymentThatCouldSettleTwoChargesIsLeftToTheUser(t *testing.T) {
	f := newFixture(t)
	acc := f.account("ann", "", "Ann", "EUR")
	for _, name := range []string{"Phone", "Gym"} {
		must[ledger.RecurringCharge](t)(f.l.CreateRecurringCharge(ctx, "ann", ledger.RecurringChargeInput{Name: name, Amount: eur(t, -3000),
			AccountID: acc.ID, Rule: monthlyFrom(1)}))
	}
	f.record("ann", ledger.TransactionInput{AccountID: acc.ID, Amount: eur(t, -3000), Date: "2026-11-01", Description: "PREAUTHORIZED 889"})
	for _, d := range f.due("ann", ledger.DueFilter{From: "2026-11-01", To: "2026-11-30"}) {
		if d.TransactionID != "" {
			t.Fatalf("settled %+v", d)
		}
	}
	named := f.record("ann", ledger.TransactionInput{AccountID: acc.ID, Amount: eur(t, -3100), Date: "2026-11-02", Description: "PHONE CO 12"})
	settled := 0
	for _, d := range f.due("ann", ledger.DueFilter{From: "2026-11-01", To: "2026-11-30"}) {
		if d.TransactionID == named.ID && d.ChargeName == "Phone" {
			settled++
		}
	}
	if settled != 1 {
		t.Fatal("the named payment did not settle its charge")
	}
}

func TestAnUnmatchedPaymentStaysUnmatchedOnceCategorised(t *testing.T) {
	f := newFixture(t)
	acc := f.account("ann", "", "Ann", "EUR")
	c := must[ledger.RecurringCharge](t)(f.l.CreateRecurringCharge(ctx, "ann", ledger.RecurringChargeInput{Name: "Phone", Amount: eur(t, -3000),
		AccountID: acc.ID, Rule: monthlyFrom(1)}))
	in := ledger.TransactionInput{AccountID: acc.ID, Amount: eur(t, -3000), Date: "2026-11-01", Description: "PHONE CO"}
	line := f.record("ann", in)
	must[ledger.DueItem](t)(f.l.UnmatchDueItem(ctx, "ann", c.ID, "2026-11-01"))
	in.CategoryID = f.seedID("ann", "", "leisure")
	must[ledger.Transaction](t)(f.l.Update(ctx, "ann", line.ID, in))
	must[ledger.SortResult](t)(f.l.Sort(ctx, "ann"))
	if d := f.due("ann", ledger.DueFilter{From: "2026-11-01", To: "2026-11-30", ChargeID: c.ID}); d[0].TransactionID != "" {
		t.Fatalf("matched again: %+v", d[0])
	}
}

// A matched line takes its charge's Split rule: once the Members settled up, that would reopen their balance.
func TestSettlingOnItsOwnNeverReopensASettledBalance(t *testing.T) {
	f := newFixture(t)
	f.now = time.Date(2026, 9, 1, 12, 0, 0, 0, time.UTC)
	h, shared := f.household(), true
	acc := f.account("ann", "", "Ann", "EUR")
	f.now = time.Date(2026, 11, 18, 12, 0, 0, 0, time.UTC)
	c := must[ledger.RecurringCharge](t)(f.l.CreateRecurringCharge(ctx, "ann", ledger.RecurringChargeInput{Name: "Internet", Amount: eur(t, -6000),
		HouseholdID: h.ID, Shared: &shared, AccountID: acc.ID, Rule: monthlyFrom(5)}))
	must[ledger.SplitRule](t)(f.l.SetChargeSplitRule(ctx, "ann", c.ID, ledger.SplitRule{Kind: "equal", MemberIDs: []string{"ann"}}))
	f.record("ann", ledger.TransactionInput{AccountID: acc.ID, HouseholdID: h.ID, Shared: &shared, Amount: eur(t, -6000), Date: "2026-11-05", Description: "INTERNET CO"})
	// as in a database from before payments settled on their own
	if err := f.st.LedgerWrite(ctx, func(l store.Ledger) error { return l.DeleteDueItem(ctx, c.ID, "2026-11-05") }); err != nil {
		t.Fatal(err)
	}
	f.forgive(h, "ann", "bob")
	must[ledger.SortResult](t)(f.l.Sort(ctx, "ann"))
	for _, m := range must[ledger.Balances](t)(f.l.Balances(ctx, "ann", h.ID)).Members {
		if m.Net.Minor() != 0 {
			t.Fatalf("%s: %v", m.ID, m.Net)
		}
	}
}
