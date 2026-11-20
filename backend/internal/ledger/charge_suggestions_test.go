package ledger_test

import (
	"errors"
	"testing"

	"github.com/Rombond/budgestify/backend/internal/ledger"
	"github.com/Rombond/budgestify/backend/internal/schedule"
)

func (f *fixture) monthly(user, account, desc string, minor int64, cat string, dates ...string) []ledger.Transaction {
	var out []ledger.Transaction
	for _, d := range dates {
		out = append(out, f.record(user, ledger.TransactionInput{AccountID: account, Amount: eur(f.t, minor), Date: ledger.Date(d), Description: desc, CategoryID: cat}))
	}
	return out
}

var netflixDates = []string{"2026-07-05", "2026-08-05", "2026-09-06", "2026-10-05", "2026-11-05"}

func TestChargeSuggestionsAreScopedAndDismissable(t *testing.T) {
	f := newFixture(t)
	acc := f.account("ann", "", "Mine", "EUR")
	subs := f.newCategory("ann", "", "Subs")
	f.monthly("ann", acc.ID, "NETFLIX.COM 123", -1699, subs, netflixDates...)

	got := must[[]ledger.ChargeSuggestion](t)(f.l.ChargeSuggestions(ctx, "ann", ""))
	if len(got) != 1 {
		t.Fatalf("suggestions = %+v", got)
	}
	s := got[0]
	if s.MerchantKey != "NETFLIX COM" || s.Merchant == "" || s.Amount.Minor() != -1699 || !s.Fixed || s.CategoryID != subs ||
		s.AccountID != acc.ID || s.Rule.Unit != schedule.Months || s.PastLines != 5 || s.HouseholdID != "" || s.Shared {
		t.Fatalf("suggestion = %+v", s)
	}
	if other := must[[]ledger.ChargeSuggestion](t)(f.l.ChargeSuggestions(ctx, "bob", "")); len(other) != 0 {
		t.Fatalf("bob sees ann's lines: %+v", other)
	}
	if _, err := f.l.ChargeSuggestions(ctx, "cid", f.household().ID); !errors.Is(err, ledger.ErrNotFound) {
		t.Fatalf("non-member: %v", err)
	}
	if err := f.l.DismissChargeSuggestion(ctx, "bob", s.Scope, s.MerchantKey, s.Sign, acc.ID); !errors.Is(err, ledger.ErrNotFound) {
		t.Fatalf("bob dismisses ann's account: %v", err)
	}
	if err := f.l.DismissChargeSuggestion(ctx, "ann", s.Scope, s.MerchantKey, s.Sign, acc.ID); err != nil {
		t.Fatal(err)
	}
	if err := f.l.DismissChargeSuggestion(ctx, "ann", s.Scope, s.MerchantKey, s.Sign, acc.ID); err != nil {
		t.Fatalf("dismissing twice: %v", err)
	}
	if got := must[[]ledger.ChargeSuggestion](t)(f.l.ChargeSuggestions(ctx, "ann", "")); len(got) != 0 {
		t.Fatalf("dismissed suggestion came back: %+v", got)
	}
}

func TestSharedAndPrivateLinesOfAHouseholdAreNeverMixed(t *testing.T) {
	f := newFixture(t)
	h := f.household()
	joint := f.account("ann", h.ID, "Joint", "EUR")
	for _, d := range netflixDates {
		f.record("ann", ledger.TransactionInput{AccountID: joint.ID, Amount: eur(t, -1699), Date: ledger.Date(d), Description: "NETFLIX", Shared: yes})
	}
	got := must[[]ledger.ChargeSuggestion](t)(f.l.ChargeSuggestions(ctx, "bob", h.ID))
	if len(got) != 1 || !got[0].Shared || got[0].HouseholdID != h.ID {
		t.Fatalf("household suggestions = %+v", got)
	}
}

func TestAcceptingCreatesTheChargeTheRuleAndAnUndoableMatchOfPastLines(t *testing.T) {
	f := newFixture(t)
	acc := f.account("ann", "", "Mine", "EUR")
	subs := f.newCategory("ann", "", "Subs")
	lines := f.monthly("ann", acc.ID, "NETFLIX", -1699, subs, netflixDates...)
	s := must[[]ledger.ChargeSuggestion](t)(f.l.ChargeSuggestions(ctx, "ann", ""))[0]

	// the User edits the name; a rule needs a category
	in := ledger.AcceptChargeInput{Scope: s.Scope, MerchantKey: s.MerchantKey, Sign: s.Sign, AccountID: s.AccountID, MatchPast: true, CreateRule: true,
		Charge: ledger.RecurringChargeInput{Name: "Streaming", Amount: s.Amount, AccountID: s.AccountID, Rule: s.Rule, GraceDays: &s.GraceDays}}
	if _, err := f.l.AcceptChargeSuggestion(ctx, "ann", in); !errors.Is(err, ledger.ErrInvalid) {
		t.Fatalf("rule without category: %v", err)
	}
	in.Charge.CategoryID = s.CategoryID
	res := must[ledger.AcceptChargeResult](t)(f.l.AcceptChargeSuggestion(ctx, "ann", in))
	if res.Charge.Name != "Streaming" || !res.RuleCreated || res.Matched != 5 || res.RunID == "" {
		t.Fatalf("result = %+v", res)
	}
	rules := must[[]ledger.Rule](t)(f.l.Rules(ctx, "ann", ""))
	if len(rules) != 1 || rules[0].ChargeID != res.Charge.ID || rules[0].MerchantKey != s.MerchantKey || rules[0].CategoryID != subs {
		t.Fatalf("rules = %+v", rules)
	}
	due := must[[]ledger.DueItem](t)(f.l.DueItems(ctx, "ann", ledger.DueFilter{From: "2026-07-01", To: "2026-11-30", ChargeID: res.Charge.ID}))
	matched := 0
	for _, d := range due {
		if d.State == ledger.Matched {
			matched++
		}
	}
	if matched != 5 {
		t.Fatalf("matched due items = %d of %+v", matched, due)
	}
	// settled lines are no evidence any more
	if got := must[[]ledger.ChargeSuggestion](t)(f.l.ChargeSuggestions(ctx, "ann", "")); len(got) != 0 {
		t.Fatalf("suggested again: %+v", got)
	}
	// undo unmatches them and keeps the categories
	u := must[ledger.UndoResult](t)(f.l.UndoRun(ctx, "ann", res.RunID))
	if u.Reverted != 5 || u.KeptChanged != 0 {
		t.Fatalf("undo = %+v", u)
	}
	due = must[[]ledger.DueItem](t)(f.l.DueItems(ctx, "ann", ledger.DueFilter{From: "2026-07-01", To: "2026-11-30", ChargeID: res.Charge.ID}))
	for _, d := range due {
		if d.State == ledger.Matched {
			t.Fatalf("still matched after undo: %+v", d)
		}
	}
	if got := f.line(lines[0].ID, "ann"); got.CategoryID != subs {
		t.Fatalf("undo changed the category: %+v", got)
	}
}

func TestAcceptingWithoutOptionsOnlyCreatesTheCharge(t *testing.T) {
	f := newFixture(t)
	acc := f.account("ann", "", "Mine", "EUR")
	f.monthly("ann", acc.ID, "NETFLIX", -1699, "", netflixDates...)
	s := must[[]ledger.ChargeSuggestion](t)(f.l.ChargeSuggestions(ctx, "ann", ""))[0]
	res := must[ledger.AcceptChargeResult](t)(f.l.AcceptChargeSuggestion(ctx, "ann", ledger.AcceptChargeInput{Scope: s.Scope, MerchantKey: s.MerchantKey,
		Sign: s.Sign, AccountID: s.AccountID, Charge: ledger.RecurringChargeInput{Name: "Streaming", Amount: s.Amount, AccountID: s.AccountID, Rule: s.Rule}}))
	if res.Matched != 0 || res.RunID != "" || res.RuleCreated || res.Charge.ID == "" {
		t.Fatalf("result = %+v", res)
	}
}

func TestAnAcceptedSuggestionStaysHiddenWhileItsChargeLives(t *testing.T) {
	f := newFixture(t)
	acc := f.account("ann", "", "Mine", "EUR")
	f.monthly("ann", acc.ID, "NETFLIX", -1699, "", netflixDates...)
	s := must[[]ledger.ChargeSuggestion](t)(f.l.ChargeSuggestions(ctx, "ann", ""))[0]
	// without matching the past, the lines still settle nothing: only the accepted mark hides the group
	res := must[ledger.AcceptChargeResult](t)(f.l.AcceptChargeSuggestion(ctx, "ann", ledger.AcceptChargeInput{Scope: s.Scope,
		MerchantKey: s.MerchantKey, Sign: s.Sign, AccountID: s.AccountID,
		Charge: ledger.RecurringChargeInput{Name: "Streaming", Amount: s.Amount, AccountID: s.AccountID, Rule: s.Rule}}))
	if got := must[[]ledger.ChargeSuggestion](t)(f.l.ChargeSuggestions(ctx, "ann", "")); len(got) != 0 {
		t.Fatalf("accepted suggestion came back: %+v", got)
	}
	if err := f.l.DeleteRecurringCharge(ctx, "ann", res.Charge.ID); err != nil {
		t.Fatal(err)
	}
	if got := must[[]ledger.ChargeSuggestion](t)(f.l.ChargeSuggestions(ctx, "ann", "")); len(got) != 1 {
		t.Fatalf("after deleting the charge: %+v", got)
	}
}

func TestAPrivateChargeInAHouseholdRefusesARuleAndWritesNothing(t *testing.T) {
	f := newFixture(t)
	h := f.household()
	cat := f.newCategory("ann", h.ID, "Subs")
	acc := f.account("ann", "", "Mine", "EUR")
	f.monthly("ann", acc.ID, "NETFLIX", -1699, "", netflixDates...)
	s := must[[]ledger.ChargeSuggestion](t)(f.l.ChargeSuggestions(ctx, "ann", ""))[0]
	no := false
	_, err := f.l.AcceptChargeSuggestion(ctx, "ann", ledger.AcceptChargeInput{Scope: s.Scope, MerchantKey: s.MerchantKey, Sign: s.Sign,
		AccountID: s.AccountID, CreateRule: true, Charge: ledger.RecurringChargeInput{HouseholdID: h.ID, Shared: &no, Name: "Streaming",
			Amount: s.Amount, AccountID: s.AccountID, Rule: s.Rule, CategoryID: cat}})
	if !errors.Is(err, ledger.ErrInvalid) {
		t.Fatalf("err = %v", err)
	}
	if got := must[[]ledger.RecurringCharge](t)(f.l.RecurringCharges(ctx, "ann", "", false)); len(got) != 0 {
		t.Fatalf("a charge was written: %+v", got)
	}
	if got := must[[]ledger.ChargeSuggestion](t)(f.l.ChargeSuggestions(ctx, "ann", "")); len(got) != 1 {
		t.Fatalf("the suggestion was marked: %+v", got)
	}
}

func TestSuggestionsSkipSharedLinesOnAnotherMembersPersonalAccount(t *testing.T) {
	f := newFixture(t)
	h := f.household()
	bobs := f.account("bob", "", "Bob", "EUR")
	for _, d := range netflixDates {
		f.record("bob", ledger.TransactionInput{AccountID: bobs.ID, HouseholdID: h.ID, Amount: eur(t, -1699), Date: ledger.Date(d), Description: "NETFLIX", Shared: yes})
	}
	if got := must[[]ledger.ChargeSuggestion](t)(f.l.ChargeSuggestions(ctx, "bob", "")); len(got) != 1 {
		t.Fatalf("bob sees %d", len(got))
	}
	if got := must[[]ledger.ChargeSuggestion](t)(f.l.ChargeSuggestions(ctx, "ann", "")); len(got) != 0 {
		t.Fatalf("ann sees a line on bob's personal account: %+v", got)
	}
}

func TestUndoingAPastMatchRunOnlyUnmatchesAndIsLabelled(t *testing.T) {
	f := newFixture(t)
	acc := f.account("ann", "", "Mine", "EUR")
	subs := f.newCategory("ann", "", "Subs")
	lines := f.monthly("ann", acc.ID, "NETFLIX", -1699, subs, netflixDates...)
	s := must[[]ledger.ChargeSuggestion](t)(f.l.ChargeSuggestions(ctx, "ann", ""))[0]
	res := must[ledger.AcceptChargeResult](t)(f.l.AcceptChargeSuggestion(ctx, "ann", ledger.AcceptChargeInput{Scope: s.Scope, MerchantKey: s.MerchantKey,
		Sign: s.Sign, AccountID: s.AccountID, MatchPast: true, Charge: ledger.RecurringChargeInput{Name: "S", Amount: s.Amount, AccountID: s.AccountID,
			Rule: s.Rule, CategoryID: subs}}))
	if res.MatchFailed || res.Matched != 5 {
		t.Fatalf("result = %+v", res)
	}
	runs := must[[]ledger.Run](t)(f.l.ListRuns(ctx, "ann"))
	if len(runs) != 1 || runs[0].Kind != ledger.RunKindMatchPast || runs[0].Settled != 5 {
		t.Fatalf("runs = %+v", runs)
	}
	before := len(must[[]ledger.AuditEntry](t)(f.l.TransactionHistory(ctx, "ann", lines[0].ID)))
	must[ledger.UndoResult](t)(f.l.UndoRun(ctx, "ann", res.RunID))
	if after := len(must[[]ledger.AuditEntry](t)(f.l.TransactionHistory(ctx, "ann", lines[0].ID))); after != before {
		t.Fatalf("undo wrote on the line: %d -> %d history entries", before, after)
	}
}

func TestAccountsOfOtherMembersCannotBeNamedInAnAccept(t *testing.T) {
	f := newFixture(t)
	f.household()
	bobs := f.account("bob", "", "Bob", "EUR")
	_, err := f.l.AcceptChargeSuggestion(ctx, "ann", ledger.AcceptChargeInput{Scope: "personal", MerchantKey: "X", Sign: "out", AccountID: bobs.ID,
		Charge: ledger.RecurringChargeInput{Name: "x", Amount: eur(t, -100), Rule: schedule.Rule{Every: 1, Unit: schedule.Months, Anchor: schedule.NewDate(2026, 1, 1)}}})
	if !errors.Is(err, ledger.ErrNotFound) {
		t.Fatalf("err = %v", err)
	}
}
