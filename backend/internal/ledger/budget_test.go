package ledger_test

import (
	"errors"
	"testing"

	"github.com/Rombond/budgestify/backend/internal/ledger"
	"github.com/Rombond/budgestify/backend/internal/money"
	"github.com/Rombond/budgestify/backend/internal/schedule"
)

// seeded finds a seeded category by key in a tree.
func seeded(cs []ledger.Category, key string) string {
	for _, c := range cs {
		if c.SeedKey == key {
			return c.ID
		}
		if id := seeded(c.Children, key); id != "" {
			return id
		}
	}
	return ""
}

func cad(t *testing.T, minor int64) money.Amount {
	t.Helper()
	return must[money.Amount](t)(money.New(minor, "CAD"))
}

func TestHouseholdCapsAreSetByAdminsReadByMembersAndCheckedInTheReferenceCurrency(t *testing.T) {
	f := newFixture(t)
	h := f.household() // EUR
	cats := must[[]ledger.Category](t)(f.l.Categories(ctx, "ann", h.ID))
	food, groceries, salary := seeded(cats, "food"), seeded(cats, "groceries"), seeded(cats, "salary")

	if _, err := f.l.PutCap(ctx, "bob", food, eur(t, 50000)); !errors.Is(err, ledger.ErrForbidden) {
		t.Fatalf("member sets a cap: %v", err)
	}
	if _, err := f.l.PutCap(ctx, "cid", food, eur(t, 50000)); !errors.Is(err, ledger.ErrNotFound) {
		t.Fatalf("outsider sets a cap: %v", err)
	}
	if _, err := f.l.PutCap(ctx, "ann", salary, eur(t, 1)); !errors.Is(err, ledger.ErrInvalid) {
		t.Fatalf("income cap: %v", err)
	}
	if _, err := f.l.PutCap(ctx, "ann", food, cad(t, 1)); !errors.Is(err, ledger.ErrInvalid) {
		t.Fatalf("cap outside the reference currency: %v", err)
	}
	must[ledger.Cap](t)(f.l.PutCap(ctx, "ann", food, eur(t, 40000)))
	must[ledger.Cap](t)(f.l.PutCap(ctx, "ann", groceries, eur(t, 45000))) // more than its parent: Coherence alert

	joint := f.account("ann", h.ID, "Joint", "EUR")
	f.record("bob", ledger.TransactionInput{AccountID: joint.ID, Amount: eur(t, -42000), Date: "2026-11-03", CategoryID: groceries})
	f.record("bob", ledger.TransactionInput{AccountID: joint.ID, Amount: eur(t, -9000), Date: "2026-10-30", CategoryID: groceries})
	usd := must[ledger.Account](t)(f.l.CreateAccount(ctx, "ann", ledger.AccountInput{HouseholdID: h.ID, Name: "Card",
		Type: ledger.Checking, Currency: "USD", OpeningBalance: must[money.Amount](t)(money.New(0, "USD"))}))
	f.record("ann", ledger.TransactionInput{AccountID: usd.ID, Amount: must[money.Amount](t)(money.New(-700, "USD")),
		Date: "2026-11-04", CategoryID: groceries})

	r := must[ledger.CapReport](t)(f.l.CapStatus(ctx, "bob", h.ID, "2026-11"))
	if r.Currency != "EUR" || len(r.Statuses) != 2 || len(r.Alerts) != 1 || r.Alerts[0].Category != food {
		t.Fatalf("report = %+v", r)
	}
	for _, s := range r.Statuses {
		if s.Spent.Minor() != 42000 {
			t.Errorf("%s spent %d, want 42000 (October and USD left out)", s.Category, s.Spent.Minor())
		}
		if s.Category == food && (!s.Over || s.Remaining.Minor() != -2000) {
			t.Errorf("food status = %+v", s)
		}
	}
	if len(r.Unconverted) != 1 || r.Unconverted[0].CategoryID != groceries || r.Unconverted[0].Amount.Minor() != 700 {
		t.Fatalf("unconverted = %+v", r.Unconverted)
	}
	if _, err := f.l.CapStatus(ctx, "cid", h.ID, "2026-11"); !errors.Is(err, ledger.ErrNotFound) {
		t.Fatalf("outsider reads caps: %v", err)
	}

	if err := f.l.DeleteCap(ctx, "bob", groceries); !errors.Is(err, ledger.ErrForbidden) {
		t.Fatalf("member deletes a cap: %v", err)
	}
	if err := f.l.DeleteCap(ctx, "ann", groceries); err != nil {
		t.Fatal(err)
	}
	if err := f.l.DeleteCap(ctx, "ann", groceries); !errors.Is(err, ledger.ErrNotFound) {
		t.Fatalf("deleting a missing cap: %v", err)
	}
	hist := must[[]ledger.AuditEntry](t)(f.l.CapHistory(ctx, "bob", groceries))
	if len(hist) != 2 || hist[0].Action != "delete" || hist[1].Action != "create" || hist[0].EntityType != "cap" {
		t.Fatalf("history = %+v", hist)
	}
}

func TestPersonalCapsShareOneCurrencyAndStayPrivate(t *testing.T) {
	f := newFixture(t)
	cats := must[[]ledger.Category](t)(f.l.Categories(ctx, "bob", ""))
	food, leisure := seeded(cats, "food"), seeded(cats, "leisure")
	must[ledger.Cap](t)(f.l.PutCap(ctx, "bob", food, cad(t, 30000)))
	if _, err := f.l.PutCap(ctx, "bob", leisure, eur(t, 1)); !errors.Is(err, ledger.ErrInvalid) {
		t.Fatalf("second personal currency: %v", err)
	}
	must[ledger.Cap](t)(f.l.PutCap(ctx, "bob", food, cad(t, 35000))) // replacing the only cap keeps its currency rule
	if _, err := f.l.PutCap(ctx, "ann", food, cad(t, 1)); !errors.Is(err, ledger.ErrNotFound) {
		t.Fatalf("another user's personal category: %v", err)
	}
	r := must[ledger.CapReport](t)(f.l.CapStatus(ctx, "bob", "", "2026-11"))
	if r.Currency != "CAD" || len(r.Statuses) != 1 || r.Statuses[0].Cap.Minor() != 35000 {
		t.Fatalf("report = %+v", r)
	}
	if r := must[ledger.CapReport](t)(f.l.CapStatus(ctx, "ann", "", "2026-11")); len(r.Statuses) != 0 {
		t.Fatalf("ann sees bob's caps: %+v", r)
	}
}

func monthlyFrom(day int) schedule.Rule {
	return schedule.Rule{Every: 1, Unit: schedule.Months, Anchor: schedule.NewDate(2026, 1, day)}
}

// equity is a sample Household budget as a CAD Household's Shared charges (see forecast's equityPlan).
func (f *fixture) equity() (ledger.Household, ledger.Account, map[string]ledger.RecurringCharge) {
	t := f.t
	h := must[ledger.Household](t)(f.l.CreateHousehold(ctx, "ann", ledger.HouseholdInput{Name: "Sample", ReferenceCurrency: "CAD"}))
	joint := must[ledger.Account](t)(f.l.CreateAccount(ctx, "ann", ledger.AccountInput{HouseholdID: h.ID, Name: "Joint",
		Type: ledger.Checking, Currency: "CAD", OpeningBalance: cad(t, 0)}))
	out := map[string]ledger.RecurringCharge{}
	for _, c := range []struct {
		name  string
		minor int64
		rule  schedule.Rule
	}{
		{"salary-a", 400000, monthlyFrom(28)}, {"salary-b", 300000, monthlyFrom(28)},
		{"rent", -240000, monthlyFrom(1)}, {"insurance", -30000, monthlyFrom(5)}, {"food", -70000, monthlyFrom(1)},
		{"hosting", -2995, schedule.Rule{Every: 1, Unit: schedule.Years, Anchor: schedule.NewDate(2026, 3, 15)}},
		{"plates", -36000, schedule.Rule{Every: 1, Unit: schedule.Years, Anchor: schedule.NewDate(2026, 11, 10)}},
	} {
		out[c.name] = must[ledger.RecurringCharge](t)(f.l.CreateRecurringCharge(ctx, "ann", ledger.RecurringChargeInput{
			Name: c.name, Amount: cad(t, c.minor), AccountID: joint.ID, Rule: c.rule}))
	}
	return h, joint, out
}

func TestLeftToLiveUsesChargesAndSpendingOutsideMatchedDueItems(t *testing.T) {
	f := newFixture(t)
	h, joint, cs := f.equity()
	paid := f.record("ann", ledger.TransactionInput{AccountID: joint.ID, Amount: cad(t, -240000), Date: "2026-11-01"})
	must[ledger.DueItem](t)(f.l.MatchDueItem(ctx, "ann", cs["rent"].ID, "2026-11-01", paid.ID))
	f.record("ann", ledger.TransactionInput{AccountID: joint.ID, Amount: cad(t, -12000), Date: "2026-11-12"})
	// an archived charge leaves the plan; ann's own line does not count for the Household
	must[ledger.RecurringCharge](t)(f.l.CreateRecurringCharge(ctx, "ann", ledger.RecurringChargeInput{Name: "old",
		Amount: cad(t, -100), AccountID: joint.ID, Rule: monthlyFrom(1), Archived: yes}))
	own := must[ledger.Account](t)(f.l.CreateAccount(ctx, "ann", ledger.AccountInput{Name: "Mine", Type: ledger.Checking,
		Currency: "CAD", OpeningBalance: cad(t, 0)}))
	f.record("ann", ledger.TransactionInput{AccountID: own.ID, Amount: cad(t, -5000), Date: "2026-11-02"})

	r := must[map[string]ledgerTotals](t)(leftToLive(f, "ann", h.ID, "2026-11"))
	got := r["CAD"]
	want := ledgerTotals{700000, 343250, 12000, 344750, 700000, 376000, 312000}
	if got != want {
		t.Fatalf("totals = %v, want %v", got, want)
	}
	if _, err := f.l.LeftToLive(ctx, "cid", h.ID, "2026-11"); !errors.Is(err, ledger.ErrNotFound) {
		t.Fatalf("outsider: %v", err)
	}
	personal := must[map[string]ledgerTotals](t)(leftToLive(f, "ann", "", "2026-11"))
	if personal["CAD"] != (ledgerTotals{0, 0, 5000, -5000, 0, 0, -5000}) {
		t.Fatalf("personal = %v", personal)
	}
}

// ledgerTotals is forecast.Totals in minor units: income, charges, spent, left, cash income, cash charges, cash left.
type ledgerTotals [7]int64

func leftToLive(f *fixture, actor, household string, m ledger.Month) (map[string]ledgerTotals, error) {
	r, err := f.l.LeftToLive(ctx, actor, household, m)
	out := map[string]ledgerTotals{}
	for c, x := range r {
		out[c] = ledgerTotals{x.Income.Minor(), x.Charges.Minor(), x.SpentOutsideCharges.Minor(), x.LeftToLive.Minor(),
			x.CashIncome.Minor(), x.CashCharges.Minor(), x.CashLeftToLive.Minor()}
	}
	return out, err
}

func TestScenarioOverridesRefChargesOfItsTreeAndEvaluateAgainstTheBasePlan(t *testing.T) {
	f := newFixture(t)
	h, joint, cs := f.equity()
	f.record("ann", ledger.TransactionInput{AccountID: joint.ID, Amount: cad(t, -12000), Date: "2026-11-12"})
	// "One salary": one salary gone, food down to 500, pharmacy 40 added
	in := ledger.ScenarioInput{HouseholdID: h.ID, Name: "One salary", RemoveChargeIDs: []string{cs["salary-b"].ID},
		Lines: []ledger.ScenarioLine{
			{ChargeID: cs["food"].ID, Name: "food", Kind: ledger.LineCharge, Amount: cad(t, 50000), Rule: monthlyFrom(1)},
			{Name: "pharmacy", Kind: ledger.LineCharge, Amount: cad(t, 4000), Rule: monthlyFrom(1)},
		}}
	s := must[ledger.Scenario](t)(f.l.CreateScenario(ctx, "ann", in))
	if len(s.Lines) != 2 || s.Lines[0].ID != cs["food"].ID || s.Lines[1].ID == "" {
		t.Fatalf("scenario = %+v", s)
	}
	ev := must[ledger.ScenarioEvaluation](t)(f.l.EvaluateScenario(ctx, "ann", s.ID, "2026-11"))
	tot, d := ev.Totals["CAD"], ev.Delta["CAD"]
	if tot.LeftToLive.Minor() != 60750 || tot.CashLeftToLive.Minor() != 28000 || d.LeftToLive.Minor() != -284000 || len(ev.Ignored) != 0 {
		t.Fatalf("evaluation = %+v", ev)
	}

	personal := must[ledger.RecurringCharge](t)(f.l.CreateRecurringCharge(ctx, "ann", ledger.RecurringChargeInput{
		Name: "gym", Amount: cad(t, -3000), Rule: monthlyFrom(1)}))
	bad := in
	bad.RemoveChargeIDs = []string{personal.ID}
	if _, err := f.l.UpdateScenario(ctx, "ann", s.ID, bad); !errors.Is(err, ledger.ErrInvalid) {
		t.Fatalf("charge of another tree: %v", err)
	}
	bad.RemoveChargeIDs = []string{"nope"}
	if _, err := f.l.UpdateScenario(ctx, "ann", s.ID, bad); !errors.Is(err, ledger.ErrNotFound) {
		t.Fatalf("unknown charge: %v", err)
	}
	bad.RemoveChargeIDs = []string{cs["food"].ID}
	if _, err := f.l.UpdateScenario(ctx, "ann", s.ID, bad); !errors.Is(err, ledger.ErrInvalid) {
		t.Fatalf("charge removed and set: %v", err)
	}
	if _, err := f.l.GetScenario(ctx, "cid", s.ID); !errors.Is(err, ledger.ErrNotFound) {
		t.Fatalf("outsider reads a scenario: %v", err)
	}

	// a charge deleted since is ignored, not an error
	if err := f.l.DeleteRecurringCharge(ctx, "ann", cs["salary-b"].ID); err != nil {
		t.Fatal(err)
	}
	ev = must[ledger.ScenarioEvaluation](t)(f.l.EvaluateScenario(ctx, "ann", s.ID, "2026-11"))
	if len(ev.Ignored) != 1 || ev.Ignored[0] != cs["salary-b"].ID {
		t.Fatalf("ignored = %v", ev.Ignored)
	}
	if err := f.l.DeleteScenario(ctx, "ann", s.ID); err != nil {
		t.Fatal(err)
	}
	if list := must[[]ledger.Scenario](t)(f.l.Scenarios(ctx, "ann", h.ID)); len(list) != 0 {
		t.Fatalf("list after delete = %v", list)
	}
	if hist := must[[]ledger.AuditEntry](t)(f.l.ScenarioHistory(ctx, "ann", s.ID)); len(hist) != 2 {
		t.Fatalf("history = %+v", hist)
	}
}

func TestTheReferenceCurrencyCannotChangeWhileHouseholdCapsExist(t *testing.T) { // review 1
	f := newFixture(t)
	h := f.household()
	food := seeded(must[[]ledger.Category](t)(f.l.Categories(ctx, "ann", h.ID)), "food")
	must[ledger.Cap](t)(f.l.PutCap(ctx, "ann", food, eur(t, 100)))
	if _, err := f.l.UpdateHousehold(ctx, "ann", h.ID, ledger.HouseholdInput{Name: "Home", ReferenceCurrency: "CAD"}); !errors.Is(err, ledger.ErrCapsExist) {
		t.Fatalf("currency change with caps: %v", err)
	}
	must[ledger.Household](t)(f.l.UpdateHousehold(ctx, "ann", h.ID, ledger.HouseholdInput{Name: "Renamed", ReferenceCurrency: "EUR"}))
	if err := f.l.DeleteCap(ctx, "ann", food); err != nil {
		t.Fatal(err)
	}
	must[ledger.Household](t)(f.l.UpdateHousehold(ctx, "ann", h.ID, ledger.HouseholdInput{Name: "Home", ReferenceCurrency: "CAD"}))
}

func TestPaymentsOfAnArchivedChargeCountAsSpending(t *testing.T) { // review 2
	f := newFixture(t)
	h, joint, cs := f.equity()
	paid := f.record("ann", ledger.TransactionInput{AccountID: joint.ID, Amount: cad(t, -240000), Date: "2026-11-01"})
	must[ledger.DueItem](t)(f.l.MatchDueItem(ctx, "ann", cs["rent"].ID, "2026-11-01", paid.ID))
	rent := cs["rent"]
	must[ledger.RecurringCharge](t)(f.l.UpdateRecurringCharge(ctx, "ann", rent.ID, ledger.RecurringChargeInput{
		Name: rent.Name, Amount: rent.Amount, AccountID: joint.ID, Rule: rent.Rule, Archived: yes}))
	r := must[map[string]ledgerTotals](t)(leftToLive(f, "ann", h.ID, "2026-11"))
	if r["CAD"][2] != 240000 {
		t.Fatalf("spent outside charges = %d, want the archived rent's payment", r["CAD"][2])
	}
}

func TestMatchesAreCountedByTheTransactionsMonth(t *testing.T) { // review tests: due item matched in another month
	f := newFixture(t)
	h, joint, cs := f.equity()
	paid := f.record("ann", ledger.TransactionInput{AccountID: joint.ID, Amount: cad(t, -240000), Date: "2026-10-31"})
	must[ledger.DueItem](t)(f.l.MatchDueItem(ctx, "ann", cs["rent"].ID, "2026-11-01", paid.ID))
	for m, want := range map[ledger.Month]int64{"2026-10": 0, "2026-11": 0} {
		if got := must[map[string]ledgerTotals](t)(leftToLive(f, "ann", h.ID, m))["CAD"][2]; got != want {
			t.Errorf("%s spent = %d, want %d", m, got, want)
		}
	}
}

func TestOnlyAdminsDeleteOrRekindACappedHouseholdCategory(t *testing.T) { // review 3
	f := newFixture(t)
	h := f.household()
	cats := must[[]ledger.Category](t)(f.l.Categories(ctx, "ann", h.ID))
	food, groceries, other := seeded(cats, "food"), seeded(cats, "groceries"), seeded(cats, "other")
	must[ledger.Cap](t)(f.l.PutCap(ctx, "ann", groceries, eur(t, 100)))
	if err := f.l.DeleteCategory(ctx, "bob", groceries); !errors.Is(err, ledger.ErrForbidden) {
		t.Fatalf("member deletes a capped category: %v", err)
	}
	if _, err := f.l.UpdateCategory(ctx, "bob", food, ledger.CategoryInput{Name: "Food", Kind: ledger.KindIncome}); !errors.Is(err, ledger.ErrForbidden) {
		t.Fatalf("member re-kinds a capped subtree: %v", err)
	}
	must[ledger.Category](t)(f.l.UpdateCategory(ctx, "bob", food, ledger.CategoryInput{Name: "Meals"}))
	if err := f.l.DeleteCategory(ctx, "bob", other); err != nil {
		t.Fatalf("member deletes an uncapped category: %v", err)
	}
	if err := f.l.DeleteCategory(ctx, "ann", groceries); err != nil {
		t.Fatal(err)
	}
}

func TestScenarioLimitsAndHousehold(t *testing.T) { // review 6, 9
	f := newFixture(t)
	h, _, cs := f.equity()
	huge := cad(t, 10_000_000_000_001)
	in := ledger.ScenarioInput{HouseholdID: h.ID, Name: "x", Lines: []ledger.ScenarioLine{{Name: "big", Kind: ledger.LineIncome, Amount: huge, Rule: monthlyFrom(1)}}}
	if _, err := f.l.CreateScenario(ctx, "ann", in); !errors.Is(err, ledger.ErrInvalid) {
		t.Fatalf("huge amount: %v", err)
	}
	s := must[ledger.Scenario](t)(f.l.CreateScenario(ctx, "ann", ledger.ScenarioInput{HouseholdID: h.ID, Name: "x"}))
	if _, err := f.l.UpdateScenario(ctx, "ann", s.ID, ledger.ScenarioInput{Name: "y", HouseholdID: f.second().ID}); !errors.Is(err, ledger.ErrInvalid) {
		t.Fatalf("other household on update: %v", err)
	}
	must[ledger.Scenario](t)(f.l.UpdateScenario(ctx, "ann", s.ID, ledger.ScenarioInput{Name: "y", HouseholdID: h.ID}))
	// personal Scenario: private, and refuses Shared charges
	p := must[ledger.Scenario](t)(f.l.CreateScenario(ctx, "ann", ledger.ScenarioInput{Name: "mine"}))
	if _, err := f.l.GetScenario(ctx, "bob", p.ID); !errors.Is(err, ledger.ErrNotFound) {
		t.Fatalf("bob reads ann's personal scenario: %v", err)
	}
	if _, err := f.l.UpdateScenario(ctx, "ann", p.ID, ledger.ScenarioInput{Name: "mine", RemoveChargeIDs: []string{cs["rent"].ID}}); !errors.Is(err, ledger.ErrInvalid) {
		t.Fatalf("personal scenario on a Shared charge: %v", err)
	}
	// deleted Scenarios count toward the total limit
	for i := 0; i < ledger.MaxScenariosTotal-1; i++ {
		x := must[ledger.Scenario](t)(f.l.CreateScenario(ctx, "ann", ledger.ScenarioInput{Name: "tmp"}))
		if err := f.l.DeleteScenario(ctx, "ann", x.ID); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := f.l.CreateScenario(ctx, "ann", ledger.ScenarioInput{Name: "one too many"}); !errors.Is(err, ledger.ErrConflict) {
		t.Fatalf("over the total limit: %v", err)
	}
}

func TestAMembersOwnLineInsideTheHouseholdStaysOutOfItsBudget(t *testing.T) {
	f := newFixture(t)
	h := f.household()
	cats := must[[]ledger.Category](t)(f.l.Categories(ctx, "ann", h.ID))
	groceries := seeded(cats, "groceries")
	must[ledger.Cap](t)(f.l.PutCap(ctx, "ann", groceries, eur(t, 10000)))
	own := f.account("ann", "", "Mine", "EUR")
	f.record("ann", ledger.TransactionInput{AccountID: own.ID, HouseholdID: h.ID, Amount: eur(t, -5000), Date: "2026-11-02", CategoryID: groceries})
	charge := must[ledger.RecurringCharge](t)(f.l.CreateRecurringCharge(ctx, "ann", ledger.RecurringChargeInput{
		Name: "gym", HouseholdID: h.ID, Amount: eur(t, -3000), Rule: monthlyFrom(1)}))
	joint := f.account("ann", h.ID, "Joint", "EUR")
	f.record("bob", ledger.TransactionInput{AccountID: joint.ID, Amount: eur(t, -4000), Date: "2026-11-03", CategoryID: groceries})
	f.record("bob", ledger.TransactionInput{AccountID: joint.ID, Amount: eur(t, 1000), Date: "2026-11-04", CategoryID: groceries}) // refund

	for _, who := range []string{"ann", "bob"} {
		r := must[ledger.CapReport](t)(f.l.CapStatus(ctx, who, h.ID, "2026-11"))
		if r.Statuses[0].Spent.Minor() != 3000 {
			t.Errorf("%s: cap spent = %d, want 3000 (own line out, refund netted)", who, r.Statuses[0].Spent.Minor())
		}
		if got := must[map[string]ledgerTotals](t)(leftToLive(f, who, h.ID, "2026-11"))["EUR"]; got != (ledgerTotals{0, 0, 3000, -3000, 0, 0, -3000}) {
			t.Errorf("%s: left to live = %v", who, got)
		}
	}
	if _, err := f.l.CreateScenario(ctx, "ann", ledger.ScenarioInput{HouseholdID: h.ID, Name: "x", RemoveChargeIDs: []string{charge.ID}}); !errors.Is(err, ledger.ErrInvalid) {
		t.Fatalf("household scenario on a member's own charge: %v", err)
	}
}
