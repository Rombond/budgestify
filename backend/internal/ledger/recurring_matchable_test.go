package ledger_test

import (
	"errors"
	"testing"

	"github.com/Rombond/budgestify/backend/internal/ledger"
	"github.com/Rombond/budgestify/backend/internal/money"
	"github.com/Rombond/budgestify/backend/internal/schedule"
)

func (f *fixture) due(user string, flt ledger.DueFilter) []ledger.DueItem {
	f.t.Helper()
	return must[[]ledger.DueItem](f.t)(f.l.DueItems(ctx, user, flt))
}

func one(t *testing.T, items []ledger.DueItem) ledger.DueItem {
	t.Helper()
	if len(items) != 1 {
		t.Fatalf("due items = %+v, want one", items)
	}
	return items[0]
}

func rentInput(c ledger.RecurringCharge) ledger.RecurringChargeInput {
	return ledger.RecurringChargeInput{Name: c.Name, Amount: c.Amount, AccountID: c.AccountID, Rule: c.Rule}
}

func TestAMatchWhoseLineNoLongerFitsStopsCountingWithoutLeakingIt(t *testing.T) {
	f := newFixture(t)
	h, _, c := f.rent()
	own := f.account("ann", "", "Mine", "EUR")
	line := ledger.TransactionInput{AccountID: own.ID, Amount: eur(t, -90000), Date: "2026-11-05", HouseholdID: h.ID, Shared: yes}
	paid := f.record("ann", line)
	must[ledger.DueItem](t)(f.l.MatchDueItem(ctx, "ann", c.ID, "2026-11-05", paid.ID))

	line.Shared = no // ann takes the line back: bob must not learn of it
	must[ledger.Transaction](t)(f.l.Update(ctx, "ann", paid.ID, line))
	nov := ledger.DueFilter{From: "2026-11-05", To: "2026-11-05", ChargeID: c.ID}
	if it := one(t, f.due("bob", nov)); it.State != ledger.Overdue || it.TransactionID != "" {
		t.Fatalf("after the line went private: %+v", it)
	}
	if _, err := f.l.UnmatchDueItem(ctx, "bob", c.ID, "2026-11-05"); !errors.Is(err, ledger.ErrConflict) {
		t.Errorf("unmatch a match that no longer counts: %v", err)
	}
	if got := must[[]ledger.Suggestion](t)(f.l.DueItemSuggestions(ctx, "bob", c.ID, "2026-11-05")); len(got) != 0 {
		t.Errorf("a private line suggested: %+v", got)
	}
	line.Shared = yes
	must[ledger.Transaction](t)(f.l.Update(ctx, "ann", paid.ID, line))
	if it := one(t, f.due("bob", nov)); it.State != ledger.Matched {
		t.Errorf("shared again: %+v", it)
	}

	// changing the charge's sign drops the match, audited with the charge as it was
	in := rentInput(c)
	in.Amount = eur(t, 90000)
	must[ledger.RecurringCharge](t)(f.l.UpdateRecurringCharge(ctx, "bob", c.ID, in))
	if it := one(t, f.due("bob", nov)); it.State != ledger.Overdue {
		t.Errorf("after a sign change: %+v", it)
	}
	hist := must[[]ledger.AuditEntry](t)(f.l.RecurringChargeHistory(ctx, "bob", c.ID))
	if hist[0].Action != "unmatch" || hist[0].Before == nil {
		t.Errorf("history head = %s %s", hist[0].Action, hist[0].Before)
	}
	if _, err := f.l.RecurringChargeHistory(ctx, "cid", c.ID); !errors.Is(err, ledger.ErrNotFound) {
		t.Errorf("outsider history: %v", err)
	}
}

func TestChangingTheOwnerOrCurrencyOfAChargeReleasesItsMatches(t *testing.T) {
	f := newFixture(t)
	h := f.household()
	own := f.account("ann", "", "Mine", "EUR")
	c := must[ledger.RecurringCharge](t)(f.l.CreateRecurringCharge(ctx, "ann", ledger.RecurringChargeInput{
		Name: "Phone", Amount: eur(t, -2000), Rule: monthly(5)}))
	paid := f.record("ann", ledger.TransactionInput{AccountID: own.ID, Amount: eur(t, -2000), Date: "2026-11-05"})
	must[ledger.DueItem](t)(f.l.MatchDueItem(ctx, "ann", c.ID, "2026-11-05", paid.ID))

	usd := must[money.Amount](t)(money.New(-2000, "USD"))
	must[ledger.RecurringCharge](t)(f.l.UpdateRecurringCharge(ctx, "ann", c.ID, ledger.RecurringChargeInput{
		Name: "Phone", Amount: usd, Rule: monthly(5)}))
	if it := one(t, f.due("ann", ledger.DueFilter{From: "2026-11-05", To: "2026-11-05", ChargeID: c.ID})); it.State != ledger.Overdue {
		t.Fatalf("after a currency change: %+v", it)
	}

	other := must[ledger.RecurringCharge](t)(f.l.CreateRecurringCharge(ctx, "ann", ledger.RecurringChargeInput{
		Name: "Internet", Amount: eur(t, -2000), Rule: monthly(5)}))
	must[ledger.DueItem](t)(f.l.MatchDueItem(ctx, "ann", other.ID, "2026-11-05", paid.ID)) // released
	must[ledger.RecurringCharge](t)(f.l.UpdateRecurringCharge(ctx, "ann", other.ID, ledger.RecurringChargeInput{
		Name: "Internet", Amount: eur(t, -2000), Rule: monthly(5), HouseholdID: h.ID, Shared: yes}))
	if it := one(t, f.due("bob", ledger.DueFilter{From: "2026-11-05", To: "2026-11-05", ChargeID: other.ID})); it.State != ledger.Overdue || it.TransactionID != "" {
		t.Fatalf("after sharing the charge, bob sees %+v", it)
	}
	hist := must[[]ledger.AuditEntry](t)(f.l.RecurringChargeHistory(ctx, "bob", other.ID))
	for _, e := range hist {
		if e.Action == "unmatch" || e.Action == "match" {
			t.Errorf("bob sees the private match in history: %+v", e)
		}
	}
}

func TestAPrivateChargeTakesItsOwnersLinesWhateverTheirHousehold(t *testing.T) {
	f := newFixture(t)
	h := f.household()
	own := f.account("ann", "", "Mine", "EUR")
	c := must[ledger.RecurringCharge](t)(f.l.CreateRecurringCharge(ctx, "ann", ledger.RecurringChargeInput{
		Name: "Gym", Amount: eur(t, -3000), HouseholdID: h.ID, Rule: monthly(5)}))
	if c.OwnerUserID != "ann" || c.HouseholdID != h.ID {
		t.Fatalf("charge = %+v", c)
	}
	mine := f.record("ann", ledger.TransactionInput{AccountID: own.ID, Amount: eur(t, -3000), Date: "2026-11-05"})
	shared := f.record("ann", ledger.TransactionInput{AccountID: own.ID, Amount: eur(t, -3000), Date: "2026-11-05", HouseholdID: h.ID, Shared: yes})
	if _, err := f.l.MatchDueItem(ctx, "ann", c.ID, "2026-11-05", shared.ID); !errors.Is(err, ledger.ErrInvalid) {
		t.Errorf("a Shared line for a private charge: %v", err)
	}
	got := must[[]ledger.Suggestion](t)(f.l.DueItemSuggestions(ctx, "ann", c.ID, "2026-11-05"))
	if len(got) != 1 || got[0].Transaction.ID != mine.ID {
		t.Errorf("suggestions = %+v", got)
	}
	must[ledger.DueItem](t)(f.l.MatchDueItem(ctx, "ann", c.ID, "2026-11-05", mine.ID))
}

func TestMatchRefusesOtherCurrenciesSignsAndTransferLegs(t *testing.T) {
	f := newFixture(t)
	own := f.account("ann", "", "Mine", "EUR")
	savings := f.account("ann", "", "Savings", "EUR")
	zero := must[money.Amount](t)(money.New(0, "USD"))
	dollars := must[ledger.Account](t)(f.l.CreateAccount(ctx, "ann", ledger.AccountInput{Name: "Dollars", Type: ledger.Checking,
		Currency: "USD", OpeningBalance: zero}))
	c := must[ledger.RecurringCharge](t)(f.l.CreateRecurringCharge(ctx, "ann", ledger.RecurringChargeInput{
		Name: "Phone", Amount: eur(t, -2000), Rule: monthly(5)}))
	usd := f.record("ann", ledger.TransactionInput{AccountID: dollars.ID, Amount: must[money.Amount](t)(money.New(-2000, "USD")), Date: "2026-11-05"})
	if _, err := f.l.MatchDueItem(ctx, "ann", c.ID, "2026-11-05", usd.ID); !errors.Is(err, ledger.ErrCurrencyMismatch) {
		t.Errorf("other currency: %v", err)
	}
	income := f.record("ann", ledger.TransactionInput{AccountID: own.ID, Amount: eur(t, 2000), Date: "2026-11-05"})
	if _, err := f.l.MatchDueItem(ctx, "ann", c.ID, "2026-11-05", income.ID); !errors.Is(err, ledger.ErrInvalid) {
		t.Errorf("other sign: %v", err)
	}
	tr := must[ledger.Transfer](t)(f.l.Transfer(ctx, "ann", ledger.TransferInput{FromAccountID: own.ID, ToAccountID: savings.ID,
		Amount: eur(t, 2000), Date: "2026-11-05"}))
	if _, err := f.l.MatchDueItem(ctx, "ann", c.ID, "2026-11-05", tr.Out.ID); !errors.Is(err, ledger.ErrInvalid) {
		t.Errorf("transfer leg: %v", err)
	}
	if got := must[[]ledger.Suggestion](t)(f.l.DueItemSuggestions(ctx, "ann", c.ID, "2026-11-05")); len(got) != 0 {
		t.Errorf("suggestions = %+v", got)
	}
}

func TestArchivedChargesLeaveListsAndKeepTheirFlag(t *testing.T) {
	f := newFixture(t)
	_, _, c := f.rent()
	in := rentInput(c)
	in.Archived = yes
	must[ledger.RecurringCharge](t)(f.l.UpdateRecurringCharge(ctx, "ann", c.ID, in))
	in.Archived, in.Name = nil, "Rent (old)"
	if got := must[ledger.RecurringCharge](t)(f.l.UpdateRecurringCharge(ctx, "ann", c.ID, in)); !got.Archived {
		t.Fatal("omitted archived cleared it")
	}
	if got := must[[]ledger.RecurringCharge](t)(f.l.RecurringCharges(ctx, "ann", "", false)); len(got) != 0 {
		t.Errorf("listed: %+v", got)
	}
	if got := must[[]ledger.RecurringCharge](t)(f.l.RecurringCharges(ctx, "ann", "", true)); len(got) != 1 {
		t.Errorf("with archived: %+v", got)
	}
	nov := ledger.DueFilter{From: "2026-11-01", To: "2026-11-30"}
	if got := f.due("ann", nov); len(got) != 0 {
		t.Errorf("due items of an archived charge: %+v", got)
	}
	nov.ChargeID = c.ID
	one(t, f.due("ann", nov))
}

func TestDueItemFiltersCheckTheirHouseholdAndCharge(t *testing.T) {
	f := newFixture(t)
	h, _, _ := f.rent()
	gym := must[ledger.RecurringCharge](t)(f.l.CreateRecurringCharge(ctx, "ann", ledger.RecurringChargeInput{
		Name: "Gym", Amount: eur(t, -3000), Rule: monthly(5)}))
	nov := ledger.DueFilter{From: "2026-11-01", To: "2026-11-30", HouseholdID: h.ID}
	if _, err := f.l.DueItems(ctx, "cid", nov); !errors.Is(err, ledger.ErrNotFound) {
		t.Errorf("not a Member: %v", err)
	}
	if got := f.due("ann", nov); len(got) != 1 || got[0].ChargeName != "Rent" {
		t.Errorf("household filter = %+v", got)
	}
	nov.ChargeID = gym.ID
	if _, err := f.l.DueItems(ctx, "ann", nov); !errors.Is(err, ledger.ErrInvalid) {
		t.Errorf("charge outside the household: %v", err)
	}
	if _, err := f.l.RecurringCharges(ctx, "cid", h.ID, false); !errors.Is(err, ledger.ErrNotFound) {
		t.Errorf("list by a foreign household: %v", err)
	}
}

func TestCountEndGraceZeroAndTheGraceWindowShapeTheList(t *testing.T) {
	f := newFixture(t) // today is 2026-11-18
	end := schedule.NewDate(2026, 11, 30)
	zero := 0
	for name, r := range map[string]schedule.Rule{
		"Count": {Every: 1, Unit: schedule.Weeks, Anchor: schedule.NewDate(2026, 11, 3), Count: 2},
		"End":   {Every: 1, Unit: schedule.Weeks, Anchor: schedule.NewDate(2026, 11, 20), End: &end},
	} {
		must[ledger.RecurringCharge](t)(f.l.CreateRecurringCharge(ctx, "ann", ledger.RecurringChargeInput{
			Name: name, Amount: eur(t, -100), Rule: r, GraceDays: &zero}))
	}
	got := states(f.due("ann", ledger.DueFilter{From: "2026-11-01", To: "2026-12-31"}))
	if want := "2026-11-03:overdue 2026-11-10:overdue 2026-11-20:upcoming 2026-11-27:upcoming "; got != want {
		t.Errorf("states = %s, want %s", got, want)
	}
	today := must[ledger.RecurringCharge](t)(f.l.CreateRecurringCharge(ctx, "ann", ledger.RecurringChargeInput{
		Name: "Daily", Amount: eur(t, -100), GraceDays: &zero,
		Rule: schedule.Rule{Every: 1, Unit: schedule.Days, Anchor: schedule.NewDate(2026, 11, 17)}}))
	got = states(f.due("ann", ledger.DueFilter{From: "2026-11-17", To: "2026-11-18", ChargeID: today.ID}))
	if want := "2026-11-17:overdue 2026-11-18:due "; got != want {
		t.Errorf("grace 0 = %s, want %s", got, want)
	}

	// a Due item whose grace period reaches into the window is listed
	_, _, rent := f.rent()
	if it := one(t, f.due("ann", ledger.DueFilter{From: "2026-11-07", To: "2026-11-30", ChargeID: rent.ID})); it.Date != "2026-11-05" {
		t.Errorf("grace overlap = %+v", it)
	}
	far := must[ledger.RecurringCharge](t)(f.l.CreateRecurringCharge(ctx, "ann", ledger.RecurringChargeInput{
		Name: "Old", Amount: eur(t, -100), Rule: schedule.Rule{Every: 1, Unit: schedule.Months, Anchor: schedule.NewDate(1900, 1, 1)}}))
	if it := one(t, f.due("ann", ledger.DueFilter{From: "2026-11-01", To: "2026-11-28", ChargeID: far.ID})); it.Date != "2026-11-01" {
		t.Errorf("far-past start = %+v", it)
	}
	bad := ledger.RecurringChargeInput{Name: "x", Amount: eur(t, -1), Rule: schedule.Rule{Every: 1, Unit: schedule.Months, Anchor: schedule.NewDate(1899, 1, 1)}}
	if _, err := f.l.CreateRecurringCharge(ctx, "ann", bad); !errors.Is(err, ledger.ErrInvalid) {
		t.Errorf("start before 1900: %v", err)
	}
}

func TestADeletedLineFreesItsDueItemForAnotherMatch(t *testing.T) {
	f := newFixture(t)
	_, joint, c := f.rent()
	paid := f.record("ann", ledger.TransactionInput{AccountID: joint.ID, Amount: eur(t, -90000), Date: "2026-11-05"})
	must[ledger.DueItem](t)(f.l.MatchDueItem(ctx, "ann", c.ID, "2026-11-05", paid.ID))
	if err := f.l.Delete(ctx, "ann", paid.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.l.UnmatchDueItem(ctx, "ann", c.ID, "2026-11-05"); !errors.Is(err, ledger.ErrConflict) {
		t.Errorf("unmatch after the line was deleted: %v", err)
	}
	again := f.record("ann", ledger.TransactionInput{AccountID: joint.ID, Amount: eur(t, -90000), Date: "2026-11-06"})
	if it := must[ledger.DueItem](t)(f.l.MatchDueItem(ctx, "bob", c.ID, "2026-11-05", again.ID)); it.TransactionID != again.ID {
		t.Errorf("rematch = %+v", it)
	}
}

func TestSuggestionsLeaveOutOtherMembersPrivateLinesAndOtherHouseholds(t *testing.T) {
	f := newFixture(t)
	_, joint, c := f.rent()
	trip := f.second()
	bobs := f.account("bob", "", "Bob's", "EUR")
	tripJoint := f.account("ann", trip.ID, "Trip joint", "EUR")
	f.record("bob", ledger.TransactionInput{AccountID: bobs.ID, Amount: eur(t, -90000), Date: "2026-11-05"})
	f.record("ann", ledger.TransactionInput{AccountID: tripJoint.ID, Amount: eur(t, -90000), Date: "2026-11-05"})
	ok := f.record("bob", ledger.TransactionInput{AccountID: joint.ID, Amount: eur(t, -90000), Date: "2026-11-05"})
	got := must[[]ledger.Suggestion](t)(f.l.DueItemSuggestions(ctx, "ann", c.ID, "2026-11-05"))
	if len(got) != 1 || got[0].Transaction.ID != ok.ID {
		t.Fatalf("suggestions = %+v", got)
	}
}

func TestDeletingAChargeOrCategoryIsAudited(t *testing.T) {
	f := newFixture(t)
	h, joint, c := f.rent()
	cat := must[ledger.Category](t)(f.l.CreateCategory(ctx, "ann", ledger.CategoryInput{HouseholdID: h.ID, Name: "Housing"}))
	in := rentInput(c)
	in.CategoryID = cat.ID
	must[ledger.RecurringCharge](t)(f.l.UpdateRecurringCharge(ctx, "ann", c.ID, in))
	if err := f.l.DeleteCategory(ctx, "ann", cat.ID); err != nil {
		t.Fatal(err)
	}
	if got := must[ledger.RecurringCharge](t)(f.l.RecurringCharge(ctx, "ann", c.ID)); got.CategoryID != "" {
		t.Errorf("category kept: %+v", got)
	}
	hist := must[[]ledger.AuditEntry](t)(f.l.RecurringChargeHistory(ctx, "ann", c.ID))
	if hist[0].Action != "update" {
		t.Errorf("history head = %s", hist[0].Action)
	}

	paid := f.record("ann", ledger.TransactionInput{AccountID: joint.ID, Amount: eur(t, -90000), Date: "2026-11-05"})
	must[ledger.DueItem](t)(f.l.MatchDueItem(ctx, "ann", c.ID, "2026-11-05", paid.ID))
	must[ledger.DueItem](t)(f.l.SkipDueItem(ctx, "ann", c.ID, "2026-10-05"))
	if err := f.l.DeleteRecurringCharge(ctx, "ann", c.ID); err != nil {
		t.Fatal(err)
	}
	hist = must[[]ledger.AuditEntry](t)(f.l.RecurringChargeHistory(ctx, "ann", c.ID))
	if hist[0].Action != "delete" || hist[1].Action != "unmatch" && hist[1].Action != "unskip" || hist[2].Action != "unmatch" && hist[2].Action != "unskip" {
		t.Errorf("history = %s %s %s", hist[0].Action, hist[1].Action, hist[2].Action)
	}
}

func TestMatchingALineReleasesItsStaleLinkSilentlyAndSuggestsTheClosestDateFirst(t *testing.T) {
	f := newFixture(t)
	h, _, rent := f.rent()
	own := f.account("ann", "", "Mine", "EUR")
	line := ledger.TransactionInput{AccountID: own.ID, Amount: eur(t, -90000), Date: "2026-11-05", HouseholdID: h.ID, Shared: yes}
	paid := f.record("ann", line)
	must[ledger.DueItem](t)(f.l.MatchDueItem(ctx, "ann", rent.ID, "2026-11-05", paid.ID))
	line.Shared = no
	must[ledger.Transaction](t)(f.l.Update(ctx, "ann", paid.ID, line))
	before := len(must[[]ledger.AuditEntry](t)(f.l.RecurringChargeHistory(ctx, "bob", rent.ID)))

	mine := must[ledger.RecurringCharge](t)(f.l.CreateRecurringCharge(ctx, "ann", ledger.RecurringChargeInput{
		Name: "Mine", Amount: eur(t, -90000), Rule: monthly(5)}))
	far := f.record("ann", ledger.TransactionInput{AccountID: own.ID, Amount: eur(t, -90000), Date: "2026-11-02"})
	near := f.record("ann", ledger.TransactionInput{AccountID: own.ID, Amount: eur(t, -90000), Date: "2026-11-06"})
	got := must[[]ledger.Suggestion](t)(f.l.DueItemSuggestions(ctx, "ann", mine.ID, "2026-11-05"))
	if len(got) != 3 || got[0].Transaction.ID != paid.ID || got[1].Transaction.ID != near.ID || got[2].Transaction.ID != far.ID {
		t.Fatalf("suggestions = %+v", got)
	}
	must[ledger.DueItem](t)(f.l.MatchDueItem(ctx, "ann", mine.ID, "2026-11-05", paid.ID))
	if after := len(must[[]ledger.AuditEntry](t)(f.l.RecurringChargeHistory(ctx, "bob", rent.ID))); after != before {
		t.Errorf("the release wrote into the Shared charge's history: %d -> %d", before, after)
	}
	if it := one(t, f.due("bob", ledger.DueFilter{From: "2026-11-05", To: "2026-11-05", ChargeID: rent.ID})); it.State != ledger.Overdue {
		t.Errorf("rent after release = %+v", it)
	}
}
