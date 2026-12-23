package ledger_test

import (
	"errors"
	"testing"
	"time"

	"github.com/Rombond/budgestify/backend/internal/ledger"
	"github.com/Rombond/budgestify/backend/internal/store"
)

func (f *fixture) line(id string, user string) ledger.Transaction {
	f.t.Helper()
	return must[ledger.Transaction](f.t)(f.l.Transaction(ctx, user, id))
}

func (f *fixture) rec(user, account, desc string, minor int64, cat string) ledger.Transaction {
	f.t.Helper()
	return f.record(user, ledger.TransactionInput{AccountID: account, Amount: eur(f.t, minor), Date: "2026-11-02", Description: desc, CategoryID: cat})
}

func TestRunNeverTouchesUserLinesUnlessAMultiSelectSaysSo(t *testing.T) {
	f := newFixture(t)
	acc := f.account("ann", "", "Mine", "EUR")
	food, other := f.seedID("ann", "", "groceries"), f.seedID("ann", "", "restaurants")
	byUser := f.rec("ann", acc.ID, "IGA 1", -100, other)
	// an automatic line: a rule categorised it, then the rule went away
	r := f.rule("ann", ledger.RuleInput{Name: "iga", Contains: "iga", CategoryID: other})
	byRule := f.rec("ann", acc.ID, "IGA 2", -100, "")
	if byRule.CategorySource != "rule" {
		t.Fatalf("source = %q", byRule.CategorySource)
	}
	if err := f.l.DeleteRule(ctx, "ann", r.ID); err != nil {
		t.Fatal(err)
	}
	empty := f.rec("ann", acc.ID, "IGA 3", -100, "")
	group := ledger.RunGroupInput{MerchantKey: "IGA", Sign: "out", CategoryID: food}

	// groups only fill: user and automatic lines stay, the flags are refused
	res := must[ledger.RunResult](t)(f.l.Run(ctx, "ann", ledger.RunInput{Mode: ledger.RunGroups, Groups: []ledger.RunGroupInput{group}}))
	if res.Categorised != 1 || res.RunID == "" {
		t.Fatalf("run = %+v", res)
	}
	if got := f.line(empty.ID, "ann"); got.CategoryID != food || got.CategorySource != "user" {
		t.Fatalf("accepted line = %+v, want source user", got)
	}
	if got := f.line(byRule.ID, "ann"); got.CategoryID != other || got.CategorySource != "rule" {
		t.Fatalf("automatic line replaced by a groups run: %+v", got)
	}
	for _, in := range []ledger.RunInput{
		{Mode: ledger.RunGroups, Groups: []ledger.RunGroupInput{group}, ReplaceAutomatic: true},
		{Mode: ledger.RunSuggestions, ReplaceUser: true},
		{Mode: ledger.RunRules, ReplaceAutomatic: true},
	} {
		if _, err := f.l.Run(ctx, "ann", in); !errors.Is(err, ledger.ErrInvalid) {
			t.Fatalf("%+v: %v, want ErrInvalid", in, err)
		}
	}

	// lines mode: automatic only with replaceAutomatic, a User's own only with replaceUser
	f.now = f.now.Add(time.Minute)
	ids := []string{byRule.ID, byUser.ID}
	res = must[ledger.RunResult](t)(f.l.Run(ctx, "ann", ledger.RunInput{Mode: ledger.RunLines, CategoryID: food, TransactionIDs: ids}))
	if res.Categorised != 0 || res.Skipped != 2 || res.RunID != "" {
		t.Fatalf("plain lines run = %+v", res)
	}
	res2 := must[ledger.RunResult](t)(f.l.Run(ctx, "ann", ledger.RunInput{Mode: ledger.RunLines, CategoryID: food, TransactionIDs: ids, ReplaceAutomatic: true}))
	if res2.Categorised != 1 || res2.Skipped != 1 {
		t.Fatalf("replaceAutomatic run = %+v", res2)
	}
	if got := f.line(byRule.ID, "ann"); got.CategoryID != food || got.CategorySource != "user" {
		t.Fatalf("automatic line = %+v", got)
	}
	if got := f.line(byUser.ID, "ann"); got.CategoryID != other {
		t.Fatalf("a user's line was touched without replaceUser: %+v", got)
	}
	f.now = f.now.Add(time.Minute)
	res3 := must[ledger.RunResult](t)(f.l.Run(ctx, "ann", ledger.RunInput{Mode: ledger.RunLines, CategoryID: food, TransactionIDs: []string{byUser.ID}, ReplaceUser: true}))
	if res3.Categorised != 1 {
		t.Fatalf("replaceUser run = %+v", res3)
	}
	if got := f.line(byUser.ID, "ann"); got.CategoryID != food || got.CategorySource != "user" {
		t.Fatalf("user line = %+v", got)
	}
	// undoing restores the previous category and source, a user's included
	must[ledger.UndoResult](t)(f.l.UndoRun(ctx, "ann", res3.RunID))
	if got := f.line(byUser.ID, "ann"); got.CategoryID != other || got.CategorySource != "user" {
		t.Fatalf("after undo = %+v", got)
	}
	must[ledger.UndoResult](t)(f.l.UndoRun(ctx, "ann", res2.RunID))
	if got := f.line(byRule.ID, "ann"); got.CategoryID != other || got.CategorySource != "rule" {
		t.Fatalf("after undo = %+v", got)
	}
}

func TestUndoSkipsLinesEditedSinceAndIsOneShotAndPrivate(t *testing.T) {
	f := newFixture(t)
	acc := f.account("ann", "", "Mine", "EUR")
	food, other := f.seedID("ann", "", "groceries"), f.seedID("ann", "", "restaurants")
	var ids []string
	for _, d := range []string{"A", "B", "C"} {
		ids = append(ids, f.rec("ann", acc.ID, "SHOP "+d, -100, "").ID)
	}
	res := must[ledger.RunResult](t)(f.l.Run(ctx, "ann", ledger.RunInput{Mode: ledger.RunLines, CategoryID: food, TransactionIDs: ids}))
	if res.Categorised != 3 {
		t.Fatalf("run = %+v", res)
	}
	f.now = f.now.Add(time.Hour)
	edited := f.line(ids[0], "ann")
	must[ledger.Transaction](t)(f.l.Update(ctx, "ann", ids[0], ledger.TransactionInput{AccountID: acc.ID, Amount: edited.Amount, Date: edited.Date,
		Description: edited.Description, CategoryID: other}))
	if _, err := f.l.UndoRun(ctx, "bob", res.RunID); !errors.Is(err, ledger.ErrNotFound) {
		t.Fatalf("another user's undo: %v", err)
	}
	un := must[ledger.UndoResult](t)(f.l.UndoRun(ctx, "ann", res.RunID))
	if un.Reverted != 2 || un.KeptChanged != 1 {
		t.Fatalf("undo = %+v", un)
	}
	if got := f.line(ids[0], "ann"); got.CategoryID != other || got.CategorySource != "user" {
		t.Fatalf("edited line was reverted: %+v", got)
	}
	if got := f.line(ids[1], "ann"); got.CategoryID != "" || got.CategorySource != "" {
		t.Fatalf("line not put back: %+v", got)
	}
	if _, err := f.l.UndoRun(ctx, "ann", res.RunID); !errors.Is(err, ledger.ErrConflict) {
		t.Fatalf("second undo: %v", err)
	}
	runs := must[[]ledger.Run](t)(f.l.ListRuns(ctx, "ann"))
	if len(runs) != 1 || runs[0].UndoneAt == nil || runs[0].Categorised != 3 {
		t.Fatalf("runs = %+v", runs)
	}
	if bob := must[[]ledger.Run](t)(f.l.ListRuns(ctx, "bob")); len(bob) != 0 {
		t.Fatalf("bob lists ann's runs: %+v", bob)
	}
	// history: the run and its undo are audited
	if h := must[[]ledger.AuditEntry](t)(f.l.TransactionHistory(ctx, "ann", ids[1])); len(h) != 3 {
		t.Fatalf("history = %d entries, want create, run, undo", len(h))
	}
}

func TestRunsStayInTheirCategorySetAndNeverReachAnotherMembersLines(t *testing.T) {
	f := newFixture(t)
	h := f.household()
	annOwn := f.account("ann", "", "Ann", "EUR")
	bobOwn := f.account("bob", "", "Bob", "EUR")
	joint := f.account("ann", h.ID, "Joint", "EUR")
	annCat, shared := f.newCategory("ann", "", "Mine"), f.newCategory("ann", h.ID, "Ours")
	personal := f.rec("ann", annOwn.ID, "CLUB X", -100, "")
	theirs := f.rec("bob", bobOwn.ID, "CLUB X", -100, "")
	jointLine := f.record("ann", ledger.TransactionInput{AccountID: joint.ID, Amount: eur(t, -100), Date: "2026-11-02", Description: "CLUB X", Shared: yes})

	// a household run cannot write a personal category
	_, err := f.l.Run(ctx, "ann", ledger.RunInput{HouseholdID: h.ID, Mode: ledger.RunGroups,
		Groups: []ledger.RunGroupInput{{MerchantKey: "CLUB X", Sign: "out", CategoryID: annCat}}})
	if !errors.Is(err, ledger.ErrInvalid) {
		t.Fatalf("household run with a personal category: %v", err)
	}
	// nor can a non-member run on it, nor use its categories
	if _, err := f.l.Run(ctx, "cid", ledger.RunInput{HouseholdID: h.ID, Mode: ledger.RunRules}); !errors.Is(err, ledger.ErrNotFound) {
		t.Fatalf("non-member: %v", err)
	}
	if _, err := f.l.Run(ctx, "cid", ledger.RunInput{Mode: ledger.RunLines, CategoryID: shared, TransactionIDs: []string{jointLine.ID}}); !errors.Is(err, ledger.ErrNotFound) {
		t.Fatalf("non-member using a household category: %v", err)
	}
	// a household category in a group run reaches the household's lines only: neither ann's personal line nor bob's
	res := must[ledger.RunResult](t)(f.l.Run(ctx, "ann", ledger.RunInput{Mode: ledger.RunGroups,
		Groups: []ledger.RunGroupInput{{MerchantKey: "CLUB X", Sign: "out", CategoryID: shared}}}))
	if res.Categorised != 1 || f.line(jointLine.ID, "ann").CategoryID != shared || f.line(personal.ID, "ann").CategoryID != "" {
		t.Fatalf("household group run = %+v", res)
	}
	// a personal category in a group run reaches the actor's personal lines only
	res = must[ledger.RunResult](t)(f.l.Run(ctx, "ann", ledger.RunInput{Mode: ledger.RunGroups,
		Groups: []ledger.RunGroupInput{{MerchantKey: "CLUB X", Sign: "out", CategoryID: annCat}}}))
	if res.Categorised != 1 || f.line(personal.ID, "ann").CategoryID != annCat {
		t.Fatalf("personal group run = %+v", res)
	}
	if got := f.line(theirs.ID, "bob"); got.CategoryID != "" {
		t.Fatalf("ann's run reached bob's private line: %+v", got)
	}
	// lines mode: explicit ids of another set, or another member's line, are skipped, never written
	other := f.rec("ann", annOwn.ID, "CLUB Y", -100, "")
	res = must[ledger.RunResult](t)(f.l.Run(ctx, "ann", ledger.RunInput{Mode: ledger.RunLines, CategoryID: shared,
		TransactionIDs: []string{other.ID, theirs.ID}}))
	if res.Categorised != 0 || res.Skipped != 2 {
		t.Fatalf("lines run across sets = %+v", res)
	}
	if f.line(other.ID, "ann").CategoryID != "" || f.line(theirs.ID, "bob").CategoryID != "" {
		t.Fatal("a line outside the category's set was written")
	}
	res = must[ledger.RunResult](t)(f.l.Run(ctx, "ann", ledger.RunInput{HouseholdID: h.ID, Mode: ledger.RunLines, CategoryID: shared,
		TransactionIDs: []string{other.ID}}))
	if res.Categorised != 0 || res.Skipped != 1 {
		t.Fatalf("household-confined lines run over a personal line = %+v", res)
	}
}

func TestSuggestionsRunHonoursConfidenceSkipsPossibleTransfersAndWritesUser(t *testing.T) {
	f := newFixture(t)
	acc := f.account("ann", "", "Mine", "EUR")
	iga := f.rec("ann", acc.ID, "IGA EXTRA 8421", -2000, "") // built-in: groceries, confidence 60
	mv := f.rec("ann", acc.ID, "VIREMENT AMI", -5000, "")
	err := f.st.LedgerWrite(ctx, func(l store.Ledger) error {
		return l.UpsertTransactionDetails(ctx, store.TransactionDetailsRow{TransactionID: mv.ID, CategoryPrimary: "TRANSFER_OUT",
			CategoryDetailed: "TRANSFER_OUT_ACCOUNT_TRANSFER", CategoryConfidence: "VERY_HIGH", UpdatedAt: 1})
	})
	if err != nil {
		t.Fatal(err)
	}
	if g, _ := f.group(must[ledger.Suggestions](t)(f.l.Suggestions(ctx, "ann", "")), "VIREMENT AMI"); !g.PossibleTransfer {
		t.Fatalf("group = %+v", g)
	}
	res := must[ledger.RunResult](t)(f.l.Run(ctx, "ann", ledger.RunInput{Mode: ledger.RunSuggestions, MinConfidence: 80}))
	if res.Categorised != 0 || res.RunID != "" {
		t.Fatalf("below the threshold: %+v", res)
	}
	res = must[ledger.RunResult](t)(f.l.Run(ctx, "ann", ledger.RunInput{Mode: ledger.RunSuggestions, MinConfidence: 0}))
	if res.Categorised != 1 {
		t.Fatalf("run = %+v", res)
	}
	if got := f.line(iga.ID, "ann"); got.CategoryID != f.seedID("ann", "", "groceries") || got.CategorySource != "user" {
		t.Fatalf("accepted suggestion = %+v", got)
	}
	if got := f.line(mv.ID, "ann"); got.CategoryID != "" {
		t.Fatalf("possible transfer categorised: %+v", got)
	}
	if _, err := f.l.Run(ctx, "ann", ledger.RunInput{Mode: ledger.RunSuggestions, MinConfidence: 101}); !errors.Is(err, ledger.ErrInvalid) {
		t.Fatalf("minConfidence 101: %v", err)
	}
}

func TestApplyRulesIsARunWhoseUndoUnmatchesTheDueItemsItSettled(t *testing.T) {
	f := newFixture(t)
	h, joint, rent := f.rent()
	housing := f.newCategory("ann", h.ID, "Housing")
	l := f.record("bob", ledger.TransactionInput{AccountID: joint.ID, Amount: eur(t, -93000), Date: "2026-11-06", Description: "LANDLORD SARL", Shared: yes})
	f.rule("ann", ledger.RuleInput{HouseholdID: h.ID, Name: "Landlord", Contains: "landlord", Sign: ledger.SignOut, CategoryID: housing, ChargeID: rent.ID})
	defer ledger.SetApplyPage(2)()
	for i := 0; i < 4; i++ { // more lines than a page
		f.record("bob", ledger.TransactionInput{AccountID: joint.ID, Amount: eur(t, -100), Date: "2026-11-03", Description: "OTHER", Shared: yes})
	}
	res := must[ledger.ApplyResult](t)(f.l.ApplyRules(ctx, "ann"))
	if res.Categorised != 1 || res.Settled != 1 || res.RunID == "" {
		t.Fatalf("apply = %+v", res)
	}
	un := must[ledger.UndoResult](t)(f.l.UndoRun(ctx, "ann", res.RunID))
	if un.Reverted != 1 {
		t.Fatalf("undo = %+v", un)
	}
	if got := f.line(l.ID, "ann"); got.CategoryID != "" {
		t.Fatalf("line = %+v", got)
	}
	for _, it := range f.due("ann", ledger.DueFilter{From: "2026-11-01", To: "2026-11-30"}) {
		if it.State == ledger.Matched {
			t.Fatalf("due item still matched: %+v", it)
		}
	}
	if again := must[ledger.ApplyResult](t)(f.l.ApplyRules(ctx, "ann")); again.Categorised != 1 {
		t.Fatalf("rules run after undo = %+v", again)
	}
}

func TestRunsPageThroughEveryLineAndOnlyScansAreTightlyRateLimited(t *testing.T) {
	f := newFixture(t)
	acc := f.account("ann", "", "Mine", "EUR")
	food := f.seedID("ann", "", "groceries")
	defer ledger.SetApplyPage(2)()
	for i := 0; i < 5; i++ {
		f.rec("ann", acc.ID, "METRO PLUS", -100, "")
	}
	group := ledger.RunGroupInput{MerchantKey: "METRO PLUS", Sign: "out", CategoryID: food}
	res := must[ledger.RunResult](t)(f.l.Run(ctx, "ann", ledger.RunInput{Mode: ledger.RunGroups, Groups: []ledger.RunGroupInput{group}}))
	if res.Categorised != 5 || res.Truncated {
		t.Fatalf("run = %+v", res)
	}
	if un := must[ledger.UndoResult](t)(f.l.UndoRun(ctx, "ann", res.RunID)); un.Reverted != 5 {
		t.Fatalf("undo = %+v", un)
	}
	// ordinary review clicks are not held back by the scans' limit
	for i := 0; i < 8; i++ {
		must[ledger.RunResult](t)(f.l.Run(ctx, "ann", ledger.RunInput{Mode: ledger.RunGroups, Groups: []ledger.RunGroupInput{group}}))
	}
	for i := 0; i < 5; i++ {
		must[ledger.RunResult](t)(f.l.Run(ctx, "ann", ledger.RunInput{Mode: ledger.RunRules}))
	}
	if _, err := f.l.Run(ctx, "ann", ledger.RunInput{Mode: ledger.RunRules}); !errors.Is(err, ledger.ErrRateLimited) {
		t.Fatalf("sixth scan: %v", err)
	}
	if _, err := f.l.Run(ctx, "ann", ledger.RunInput{Mode: ledger.RunSuggestions}); !errors.Is(err, ledger.ErrRateLimited) {
		t.Fatalf("suggestions share the scans' limit: %v", err)
	}
}

func TestARunStopsAtItsBoundAndSaysSoButManySmallGroupsDoNot(t *testing.T) {
	f := newFixture(t)
	acc := f.account("ann", "", "Mine", "EUR")
	food := f.seedID("ann", "", "groceries")
	defer ledger.SetApplyPage(2)()
	defer ledger.SetApplyMaxPages(1)()
	var groups []ledger.RunGroupInput
	for _, m := range []string{"ALPHA", "BRAVO", "CHARLIE", "DELTA"} { // one line each: partial pages cost nothing
		f.rec("ann", acc.ID, m+" SHOP", -100, "")
		groups = append(groups, ledger.RunGroupInput{MerchantKey: m + " SHOP", Sign: "out", CategoryID: food})
	}
	res := must[ledger.RunResult](t)(f.l.Run(ctx, "ann", ledger.RunInput{Mode: ledger.RunGroups, Groups: groups}))
	if res.Categorised != 4 || res.Truncated {
		t.Fatalf("small groups = %+v", res)
	}
	for i := 0; i < 5; i++ {
		f.rec("ann", acc.ID, "BIG SHOP", -100, "")
	}
	res = must[ledger.RunResult](t)(f.l.Run(ctx, "ann", ledger.RunInput{Mode: ledger.RunGroups,
		Groups: []ledger.RunGroupInput{{MerchantKey: "BIG SHOP", Sign: "out", CategoryID: food}}}))
	if !res.Truncated || res.Categorised != 2 {
		t.Fatalf("big group = %+v, want 2 lines and truncated", res)
	}
	res = must[ledger.RunResult](t)(f.l.Run(ctx, "ann", ledger.RunInput{Mode: ledger.RunGroups,
		Groups: []ledger.RunGroupInput{{MerchantKey: "BIG SHOP", Sign: "out", CategoryID: food}}}))
	if res.Categorised != 2 || !res.Truncated {
		t.Fatalf("second pass = %+v", res)
	}
}

func TestShareLinesInBulkAndUndo(t *testing.T) {
	f := newFixture(t)
	h := f.household()
	mine, theirs := must[[]ledger.Category](t)(f.l.Categories(ctx, "ann", "")), must[[]ledger.Category](t)(f.l.Categories(ctx, "ann", h.ID))
	card, joint := f.account("ann", "", "Card", "EUR"), f.account("ann", h.ID, "Joint", "EUR")
	a := f.record("ann", ledger.TransactionInput{AccountID: card.ID, Amount: eur(t, -1000), Date: "2026-11-18", CategoryID: seeded(mine, "groceries")})
	b := f.record("ann", ledger.TransactionInput{AccountID: joint.ID, Amount: eur(t, -1000), Date: "2026-11-18"})
	res := must[ledger.RunResult](t)(f.l.Run(ctx, "ann", ledger.RunInput{Mode: ledger.RunShare, TransactionIDs: []string{a.ID, b.ID}, ShareWith: h.ID}))
	if res.Categorised != 1 || res.Skipped != 1 {
		t.Fatalf("result = %+v", res)
	}
	got := must[ledger.Transaction](t)(f.l.Transaction(ctx, "bob", a.ID)) // bob sees it now
	if got.OwnerUserID != "" || got.HouseholdID != h.ID || got.CategoryID != seeded(theirs, "groceries") {
		t.Errorf("shared = %+v", got)
	}
	if _, err := f.l.Run(ctx, "bob", ledger.RunInput{Mode: ledger.RunShare, TransactionIDs: []string{a.ID}}); err != nil {
		t.Fatal(err)
	}
	if got := must[ledger.Transaction](t)(f.l.Transaction(ctx, "ann", a.ID)); got.OwnerUserID != "" {
		t.Error("bob took back a line of ann's")
	}
	must[ledger.UndoResult](t)(f.l.UndoRun(ctx, "ann", res.RunID))
	if got := must[ledger.Transaction](t)(f.l.Transaction(ctx, "ann", a.ID)); got.OwnerUserID != "ann" || got.HouseholdID != "" || got.CategoryID != seeded(mine, "groceries") {
		t.Errorf("undone = %+v", got)
	}
	if _, err := f.l.Transaction(ctx, "bob", a.ID); !errors.Is(err, ledger.ErrNotFound) {
		t.Errorf("bob still sees it: %v", err)
	}
}

func TestAPersonalRuleSharesNewLines(t *testing.T) {
	f := newFixture(t)
	h := f.household()
	groceries := seeded(must[[]ledger.Category](t)(f.l.Categories(ctx, "ann", h.ID)), "groceries")
	card := f.account("ann", "", "Card", "EUR")
	past := f.record("ann", ledger.TransactionInput{AccountID: card.ID, Amount: eur(t, -900), Date: "2026-11-18", Description: "SUPER U"})
	in := ledger.RuleInput{Name: "Groceries", Contains: "super u", CategoryID: groceries, ShareWith: h.ID}
	must[ledger.Rule](t)(f.l.CreateRule(ctx, "ann", in))
	bad := in
	bad.HouseholdID = h.ID
	if _, err := f.l.CreateRule(ctx, "bob", bad); !errors.Is(err, ledger.ErrInvalid) {
		t.Errorf("a household rule that shares: %v", err)
	}
	line := func() ledger.Transaction {
		return f.record("ann", ledger.TransactionInput{AccountID: card.ID, Amount: eur(t, -1000), Date: "2026-11-19", Description: "Super U 12"})
	}
	if got := line(); got.OwnerUserID != "" || got.HouseholdID != h.ID || got.CategoryID != groceries {
		t.Errorf("a new line = %+v", got)
	}
	// a line the User typed as private is not shared by the rule, even when it matches (issue #148)
	no := false
	private := f.record("ann", ledger.TransactionInput{AccountID: card.ID, Amount: eur(t, -1000), Date: "2026-11-20",
		Description: "Super U gift for Bob", Shared: &no})
	if private.OwnerUserID != "ann" || private.HouseholdID != "" || private.CategoryID != "" {
		t.Errorf("a private line = %+v", private)
	}
	// the next matching rule, which does not share, still categorises it
	mine := seeded(must[[]ledger.Category](t)(f.l.Categories(ctx, "ann", "")), "groceries")
	must[ledger.Rule](t)(f.l.CreateRule(ctx, "ann", ledger.RuleInput{Name: "Mine", Contains: "super u", CategoryID: mine}))
	private = f.record("ann", ledger.TransactionInput{AccountID: card.ID, Amount: eur(t, -1000), Date: "2026-11-21",
		Description: "Super U gift for Bob", Shared: &no})
	if private.OwnerUserID != "ann" || private.HouseholdID != "" || private.CategoryID != mine {
		t.Errorf("a private line with a second rule = %+v", private)
	}
	if got := must[ledger.Transaction](t)(f.l.Transaction(ctx, "ann", past.ID)); got.OwnerUserID != "ann" {
		t.Error("a past line was shared without asking")
	}
	run := must[ledger.RunResult](t)(f.l.ApplyRules(ctx, "ann"))
	if got := must[ledger.Transaction](t)(f.l.Transaction(ctx, "ann", past.ID)); got.OwnerUserID != "" || run.RunID == "" {
		t.Errorf("applied by hand = %+v", got)
	}
	f.forgive(h, "ann", "bob")
	if err := f.l.RemoveMember(ctx, "bob", h.ID, "bob"); err != nil {
		t.Fatal(err)
	}
}
