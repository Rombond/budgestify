package ledger_test

import (
	"errors"
	"testing"
	"time"

	"github.com/Rombond/budgestify/backend/internal/ledger"
	"github.com/Rombond/budgestify/backend/internal/money"
	"github.com/Rombond/budgestify/backend/internal/schedule"
)

func monthly(day int) schedule.Rule {
	return schedule.Rule{Every: 1, Unit: schedule.Months, Anchor: schedule.NewDate(2026, 9, day)}
}

// rent is a Shared monthly charge on the joint Account of ann's Household (bob is a Member), due on the 5th.
func (f *fixture) rent() (ledger.Household, ledger.Account, ledger.RecurringCharge) {
	t := f.t
	t.Helper()
	h := f.household()
	joint := f.account("ann", h.ID, "Joint", "EUR")
	c := must[ledger.RecurringCharge](t)(f.l.CreateRecurringCharge(ctx, "ann", ledger.RecurringChargeInput{
		Name: "Rent", Amount: eur(t, -90000), AccountID: joint.ID, Rule: monthly(5)}))
	return h, joint, c
}

func states(items []ledger.DueItem) string {
	s := ""
	for _, it := range items {
		s += string(it.Date) + ":" + string(it.State) + " "
	}
	return s
}

func TestAChargeOnAJointAccountIsSharedAndVisibleToEveryMemberOnly(t *testing.T) {
	f := newFixture(t)
	h, _, c := f.rent()
	if c.OwnerUserID != "" || c.HouseholdID != h.ID || c.GraceDays != ledger.DefaultGraceDays {
		t.Fatalf("charge = %+v", c)
	}
	must[ledger.RecurringCharge](t)(f.l.RecurringCharge(ctx, "bob", c.ID))
	if _, err := f.l.RecurringCharge(ctx, "cid", c.ID); !errors.Is(err, ledger.ErrNotFound) {
		t.Fatalf("cid sees the charge: %v", err)
	}
	if list := must[[]ledger.RecurringCharge](t)(f.l.RecurringCharges(ctx, "cid", "", false)); len(list) != 0 {
		t.Fatalf("cid lists %v", list)
	}
	personal := must[ledger.RecurringCharge](t)(f.l.CreateRecurringCharge(ctx, "bob", ledger.RecurringChargeInput{
		Name: "Gym", Amount: eur(t, -3000), Rule: monthly(1)}))
	if _, err := f.l.RecurringCharge(ctx, "ann", personal.ID); !errors.Is(err, ledger.ErrNotFound) {
		t.Fatalf("ann sees bob's personal charge: %v", err)
	}
}

func TestChargeInputsAreChecked(t *testing.T) {
	f := newFixture(t)
	h, joint, _ := f.rent()
	zero := must[money.Amount](t)(money.New(0, "USD"))
	usd := must[ledger.Account](t)(f.l.CreateAccount(ctx, "ann", ledger.AccountInput{Name: "Dollars", Type: ledger.Checking,
		Currency: "USD", OpeningBalance: zero}))
	for name, c := range map[string]struct {
		in   ledger.RecurringChargeInput
		want error
	}{
		"zero":             {ledger.RecurringChargeInput{Name: "x", Amount: eur(t, 0), Rule: monthly(1)}, ledger.ErrInvalid},
		"no name":          {ledger.RecurringChargeInput{Name: " ", Amount: eur(t, -1), Rule: monthly(1)}, ledger.ErrInvalid},
		"bad rule":         {ledger.RecurringChargeInput{Name: "x", Amount: eur(t, -1), Rule: schedule.Rule{Every: 0, Unit: schedule.Months, Anchor: schedule.NewDate(2026, 1, 1)}}, ledger.ErrInvalid},
		"grace":            {ledger.RecurringChargeInput{Name: "x", Amount: eur(t, -1), Rule: monthly(1), GraceDays: new(int(91))}, ledger.ErrInvalid},
		"currency":         {ledger.RecurringChargeInput{Name: "x", Amount: eur(t, -1), AccountID: usd.ID, Rule: monthly(1)}, ledger.ErrCurrencyMismatch},
		"unseen account":   {ledger.RecurringChargeInput{Name: "x", Amount: eur(t, -1), AccountID: usd.ID, Rule: monthly(1)}, ledger.ErrNotFound},
		"unseen household": {ledger.RecurringChargeInput{Name: "x", Amount: eur(t, -1), HouseholdID: h.ID, Rule: monthly(1)}, ledger.ErrNotFound},
		"joint not shared": {ledger.RecurringChargeInput{Name: "x", Amount: eur(t, -1), AccountID: joint.ID, Shared: no, Rule: monthly(1)}, ledger.ErrInvalid},
	} {
		actor := "ann"
		if name == "unseen account" || name == "unseen household" {
			actor = "cid"
		}
		if _, err := f.l.CreateRecurringCharge(ctx, actor, c.in); !errors.Is(err, c.want) {
			t.Errorf("%s: err = %v, want %v", name, err, c.want)
		}
	}
}

func TestDueItemStatesFollowTodayAndTheGracePeriod(t *testing.T) {
	f := newFixture(t) // today is 2026-11-18
	_, _, c := f.rent()
	c.Rule = schedule.Rule{Every: 1, Unit: schedule.Weeks, Anchor: schedule.NewDate(2026, 11, 4)}
	must[ledger.RecurringCharge](t)(f.l.UpdateRecurringCharge(ctx, "bob", c.ID, ledger.RecurringChargeInput{
		Name: c.Name, Amount: c.Amount, AccountID: c.AccountID, Rule: c.Rule}))
	items := must[[]ledger.DueItem](t)(f.l.DueItems(ctx, "bob", ledger.DueFilter{From: "2026-11-01", To: "2026-11-30"}))
	want := "2026-11-04:overdue 2026-11-11:overdue 2026-11-18:due 2026-11-25:upcoming "
	if got := states(items); got != want {
		t.Fatalf("states = %s, want %s", got, want)
	}
	if items[2].GraceEnd != "2026-11-21" {
		t.Errorf("grace end = %s", items[2].GraceEnd)
	}
	f.now = time.Date(2026, 11, 14, 23, 0, 0, 0, time.UTC) // last day of the 11th's grace period
	items = must[[]ledger.DueItem](t)(f.l.DueItems(ctx, "bob", ledger.DueFilter{From: "2026-11-11", To: "2026-11-11"}))
	if items[0].State != ledger.Due {
		t.Errorf("on the last grace day: %s", items[0].State)
	}
	if _, err := f.l.DueItems(ctx, "bob", ledger.DueFilter{From: "2026-01-01", To: "2027-12-31"}); !errors.Is(err, ledger.ErrInvalid) {
		t.Errorf("too wide a window: %v", err)
	}
}

func TestMatchingLinksOneTransactionToOneDueItem(t *testing.T) {
	f := newFixture(t)
	h, joint, c := f.rent()
	paid := f.record("bob", ledger.TransactionInput{AccountID: joint.ID, Amount: eur(t, -90000), Date: "2026-11-06"})
	it := must[ledger.DueItem](t)(f.l.MatchDueItem(ctx, "bob", c.ID, "2026-11-05", paid.ID))
	if it.State != ledger.Matched || it.TransactionID != paid.ID {
		t.Fatalf("matched = %+v", it)
	}
	must[ledger.DueItem](t)(f.l.MatchDueItem(ctx, "bob", c.ID, "2026-11-05", paid.ID)) // again: no change
	if _, err := f.l.MatchDueItem(ctx, "ann", c.ID, "2026-10-05", paid.ID); !errors.Is(err, ledger.ErrConflict) {
		t.Errorf("second due item for one transaction: %v", err)
	}
	other := f.record("ann", ledger.TransactionInput{AccountID: joint.ID, Amount: eur(t, -1000), Date: "2026-11-05"})
	if _, err := f.l.MatchDueItem(ctx, "ann", c.ID, "2026-11-05", other.ID); !errors.Is(err, ledger.ErrConflict) {
		t.Errorf("second transaction for one due item: %v", err)
	}
	if _, err := f.l.MatchDueItem(ctx, "ann", c.ID, "2026-11-04", other.ID); !errors.Is(err, ledger.ErrNotFound) {
		t.Errorf("not an occurrence: %v", err)
	}
	if _, err := f.l.MatchDueItem(ctx, "cid", c.ID, "2026-10-05", other.ID); !errors.Is(err, ledger.ErrNotFound) {
		t.Errorf("outsider: %v", err)
	}
	own := f.account("ann", "", "Mine", "EUR")
	private := f.record("ann", ledger.TransactionInput{AccountID: own.ID, Amount: eur(t, -90000), Date: "2026-10-05"})
	if _, err := f.l.MatchDueItem(ctx, "ann", c.ID, "2026-10-05", private.ID); !errors.Is(err, ledger.ErrInvalid) {
		t.Errorf("a private line for a Shared charge: %v", err)
	}
	sharedFromOwn := f.record("ann", ledger.TransactionInput{AccountID: own.ID, Amount: eur(t, -90000), Date: "2026-10-05", HouseholdID: h.ID, Shared: yes})
	must[ledger.DueItem](t)(f.l.MatchDueItem(ctx, "ann", c.ID, "2026-10-05", sharedFromOwn.ID))

	if _, err := f.l.SkipDueItem(ctx, "ann", c.ID, "2026-11-05"); !errors.Is(err, ledger.ErrConflict) {
		t.Errorf("skip a matched item: %v", err)
	}
	it = must[ledger.DueItem](t)(f.l.UnmatchDueItem(ctx, "ann", c.ID, "2026-11-05"))
	if it.State != ledger.Overdue {
		t.Errorf("after unmatch: %s", it.State)
	}
	it = must[ledger.DueItem](t)(f.l.SkipDueItem(ctx, "ann", c.ID, "2026-11-05"))
	if it.State != ledger.Skipped {
		t.Errorf("after skip: %s", it.State)
	}
	if _, err := f.l.MatchDueItem(ctx, "ann", c.ID, "2026-11-05", paid.ID); !errors.Is(err, ledger.ErrConflict) {
		t.Errorf("match a skipped item: %v", err)
	}
	must[ledger.DueItem](t)(f.l.UnskipDueItem(ctx, "ann", c.ID, "2026-11-05"))
	must[ledger.DueItem](t)(f.l.MatchDueItem(ctx, "ann", c.ID, "2026-11-05", paid.ID))

	// deleting the Transaction undoes the match
	if err := f.l.Delete(ctx, "ann", paid.ID); err != nil {
		t.Fatal(err)
	}
	items := must[[]ledger.DueItem](t)(f.l.DueItems(ctx, "ann", ledger.DueFilter{From: "2026-10-01", To: "2026-11-30", ChargeID: c.ID}))
	if got, want := states(items), "2026-10-05:matched 2026-11-05:overdue "; got != want {
		t.Errorf("states = %s, want %s", got, want)
	}
	hist := must[[]ledger.AuditEntry](t)(f.l.RecurringChargeHistory(ctx, "bob", c.ID))
	if len(hist) < 6 || hist[0].Action != "match" || hist[len(hist)-1].Action != "create" {
		t.Errorf("history = %d entries, first %s", len(hist), hist[0].Action)
	}
}

func TestSuggestionsRankVisibleUnmatchedLinesWithinTheGracePeriod(t *testing.T) {
	f := newFixture(t)
	_, joint, c := f.rent()
	// amounts too far from the plan to settle it without asking
	exact := f.record("bob", ledger.TransactionInput{AccountID: joint.ID, Amount: eur(t, -93000), Date: "2026-11-05"})
	near := f.record("bob", ledger.TransactionInput{AccountID: joint.ID, Amount: eur(t, -86000), Date: "2026-11-07"})
	f.record("bob", ledger.TransactionInput{AccountID: joint.ID, Amount: eur(t, -90000), Date: "2026-11-09"}) // past grace
	f.record("bob", ledger.TransactionInput{AccountID: joint.ID, Amount: eur(t, 90000), Date: "2026-11-05"})  // income
	taken := f.record("bob", ledger.TransactionInput{AccountID: joint.ID, Amount: eur(t, -80000), Date: "2026-11-04"})
	must[ledger.DueItem](t)(f.l.MatchDueItem(ctx, "bob", c.ID, "2026-10-05", taken.ID)) // a match outside its window is allowed
	got := must[[]ledger.Suggestion](t)(f.l.DueItemSuggestions(ctx, "ann", c.ID, "2026-11-05"))
	if len(got) != 2 || got[0].Transaction.ID != exact.ID || got[1].Transaction.ID != near.ID || got[0].Score <= got[1].Score {
		t.Fatalf("suggestions = %+v", got)
	}
	must[ledger.DueItem](t)(f.l.MatchDueItem(ctx, "ann", c.ID, "2026-11-05", exact.ID))
	if got := must[[]ledger.Suggestion](t)(f.l.DueItemSuggestions(ctx, "ann", c.ID, "2026-11-05")); len(got) != 0 {
		t.Errorf("a matched due item has suggestions: %v", got)
	}
}

func TestChangingTheScheduleDropsStoredDueItemsThatNoLongerOccur(t *testing.T) {
	f := newFixture(t)
	_, joint, c := f.rent()
	paid := f.record("ann", ledger.TransactionInput{AccountID: joint.ID, Amount: eur(t, -90000), Date: "2026-11-05"})
	must[ledger.DueItem](t)(f.l.MatchDueItem(ctx, "ann", c.ID, "2026-11-05", paid.ID))
	must[ledger.RecurringCharge](t)(f.l.UpdateRecurringCharge(ctx, "ann", c.ID, ledger.RecurringChargeInput{
		Name: c.Name, Amount: c.Amount, AccountID: c.AccountID, Rule: monthly(6)}))
	// the Transaction is free again
	must[ledger.DueItem](t)(f.l.MatchDueItem(ctx, "ann", c.ID, "2026-11-06", paid.ID))
	if err := f.l.DeleteRecurringCharge(ctx, "bob", c.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.l.RecurringCharge(ctx, "ann", c.ID); !errors.Is(err, ledger.ErrNotFound) {
		t.Errorf("deleted charge: %v", err)
	}
	if hist := must[[]ledger.AuditEntry](t)(f.l.RecurringChargeHistory(ctx, "ann", c.ID)); hist[0].Action != "delete" {
		t.Errorf("history head = %s", hist[0].Action)
	}
}

func TestOnlyTheOwnerOrCreatorMovesASharedCharge(t *testing.T) {
	f := newFixture(t)
	h := f.household()
	own := f.account("ann", "", "Mine", "EUR")
	c := must[ledger.RecurringCharge](t)(f.l.CreateRecurringCharge(ctx, "ann", ledger.RecurringChargeInput{
		Name: "Netflix", Amount: eur(t, -1500), AccountID: own.ID, HouseholdID: h.ID, Shared: yes, Rule: monthly(1)}))
	in := ledger.RecurringChargeInput{Name: "Streaming", Amount: eur(t, -1500), AccountID: own.ID, Rule: monthly(1)}
	must[ledger.RecurringCharge](t)(f.l.UpdateRecurringCharge(ctx, "bob", c.ID, in)) // a Member may edit it
	in.Shared = no
	if _, err := f.l.UpdateRecurringCharge(ctx, "bob", c.ID, in); !errors.Is(err, ledger.ErrForbidden) {
		t.Fatalf("bob unshares ann's charge: %v", err)
	}
	got := must[ledger.RecurringCharge](t)(f.l.UpdateRecurringCharge(ctx, "ann", c.ID, in))
	if got.OwnerUserID != "ann" {
		t.Errorf("owner = %q", got.OwnerUserID)
	}
}
