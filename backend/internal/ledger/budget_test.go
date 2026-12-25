package ledger_test

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/Rombond/budgestify/backend/internal/forecast"
	"github.com/Rombond/budgestify/backend/internal/ledger"
	"github.com/Rombond/budgestify/backend/internal/money"
	"github.com/Rombond/budgestify/backend/internal/reports"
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
			Name: c.name, Amount: cad(t, c.minor), AccountID: joint.ID, Rule: c.rule, SetAside: yes}))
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
	for c, x := range r.Totals {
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

// whatIfFixture is the EUR Household "Home" with three months of history (today is 2026-11-18): groceries
// 100/300/200 and a salary of 3000 in August, September and October, plus a 50/month gym charge in groceries, matched in August, September and October.
func (f *fixture) whatIf() (h ledger.Household, groceries, restaurants, salary string, gym ledger.RecurringCharge) {
	t := f.t
	h = f.household()
	cats := must[[]ledger.Category](t)(f.l.Categories(ctx, "ann", h.ID))
	groceries, restaurants, salary = seeded(cats, "groceries"), seeded(cats, "restaurants"), seeded(cats, "salary")
	joint := f.account("ann", h.ID, "Joint", "EUR")
	for _, m := range []struct {
		date  string
		spent int64
	}{{"2026-08-10", 10000}, {"2026-09-10", 30000}, {"2026-10-10", 20000}, {"2026-11-05", 7000}} {
		f.record("ann", ledger.TransactionInput{AccountID: joint.ID, Amount: eur(t, -m.spent), Date: ledger.Date(m.date), CategoryID: groceries})
		f.record("ann", ledger.TransactionInput{AccountID: joint.ID, Amount: eur(t, 300000), Date: ledger.Date(m.date[:8] + "28"), CategoryID: salary})
	}
	gym = must[ledger.RecurringCharge](t)(f.l.CreateRecurringCharge(ctx, "ann", ledger.RecurringChargeInput{HouseholdID: h.ID,
		Name: "gym", Amount: eur(t, -5000), AccountID: joint.ID, CategoryID: groceries, Rule: monthlyFrom(1)}))
	for _, month := range []string{"2026-08", "2026-09", "2026-10"} { // the gym was paid, and matched, each month
		paid := f.record("ann", ledger.TransactionInput{AccountID: joint.ID, Amount: eur(t, -5000), Date: ledger.Date(month + "-01"), CategoryID: groceries})
		must[ledger.DueItem](t)(f.l.MatchDueItem(ctx, "ann", gym.ID, ledger.Date(month+"-01"), paid.ID))
	}
	return
}

func rowOf(t *testing.T, c ledger.Comparison, kind forecast.Kind, category string) forecast.Row {
	t.Helper()
	for _, r := range c.Rows {
		if r.Key.Kind == kind && r.Key.Category == category {
			return r
		}
	}
	t.Fatalf("no row %v %q in %+v", kind, category, c.Rows)
	return forecast.Row{}
}

func TestCompareScenarioUsesActualsForPastAndCurrentMonthsAndMediansOrManualNumbersForFutureOnes(t *testing.T) {
	f := newFixture(t)
	h, groceries, restaurants, salary, gym := f.whatIf()
	s := must[ledger.Scenario](t)(f.l.CreateScenario(ctx, "ann", ledger.ScenarioInput{HouseholdID: h.ID, Name: "Less",
		RemoveChargeIDs: []string{gym.ID},
		Categories:      []ledger.CategoryOverride{{CategoryID: restaurants, Amount: eur(t, 15000)}}}))
	if len(s.Categories) != 1 || s.Categories[0].CategoryID != restaurants {
		t.Fatalf("categories not stored: %+v", s)
	}

	// past month: actuals, the gym's 50 paid in October comes off groceries (200 + 50)
	c := must[ledger.Comparison](t)(f.l.CompareScenario(ctx, "ann", s.ID, "2026-10", ledger.BaselineInput{Mode: ledger.BaselineManual}))
	if c.Basis != ledger.BasisActuals || c.Month != "2026-10" {
		t.Fatalf("basis = %q", c.Basis)
	}
	if r := rowOf(t, c, forecast.Charge, groceries); r.Baseline.Minor() != 25000 || r.Scenario.Minor() != 20000 {
		t.Errorf("groceries Oct = %+v", r)
	}
	if r := rowOf(t, c, forecast.Charge, restaurants); r.Baseline.Minor() != 0 || r.Scenario.Minor() != 15000 {
		t.Errorf("restaurants Oct = %+v", r)
	}
	if r := rowOf(t, c, forecast.Income, salary); r.Baseline.Minor() != 300000 || r.Delta.Minor() != 0 {
		t.Errorf("salary Oct = %+v", r)
	}
	tot := c.Totals["EUR"]
	if tot.Baseline.LeftOver.Minor() != 275000 || tot.Scenario.LeftOver.Minor() != 265000 || tot.Delta.LeftOver.Minor() != -10000 {
		t.Errorf("totals Oct = %+v", tot)
	}

	// current month: actuals so far, the gym's unpaid November due item counting at its planned 50
	c = must[ledger.Comparison](t)(f.l.CompareScenario(ctx, "ann", s.ID, "2026-11", ledger.BaselineInput{}))
	if r := rowOf(t, c, forecast.Charge, groceries); c.Basis != ledger.BasisActuals || r.Baseline.Minor() != 12000 || r.Scenario.Minor() != 7000 {
		t.Fatalf("current month = %+v", c)
	}
	// replacing the unpaid gym by 100 adds 50, not 100
	up := must[ledger.Scenario](t)(f.l.CreateScenario(ctx, "ann", ledger.ScenarioInput{HouseholdID: h.ID, Name: "Pricier",
		Lines: []ledger.ScenarioLine{{ChargeID: gym.ID, Name: "gym", Kind: ledger.LineCharge, Amount: eur(t, 10000), Rule: monthlyFrom(1)}}}))
	c = must[ledger.Comparison](t)(f.l.CompareScenario(ctx, "ann", up.ID, "2026-11", ledger.BaselineInput{}))
	if r := rowOf(t, c, forecast.Charge, groceries); r.Baseline.Minor() != 12000 || r.Scenario.Minor() != 17000 || r.Delta.Minor() != 5000 {
		t.Fatalf("replaced unpaid gym = %+v", r)
	}

	// future month: medians of the last 3 complete months (Aug-Oct): groceries 200 outside the gym, plus the gym's 50 of December
	c = must[ledger.Comparison](t)(f.l.CompareScenario(ctx, "ann", s.ID, "2026-12", ledger.BaselineInput{Mode: ledger.BaselineMedians, Months: 3}))
	if c.Basis != ledger.BasisMedians || c.MonthsUsed != 3 {
		t.Fatalf("basis = %q over %d", c.Basis, c.MonthsUsed)
	}
	if r := rowOf(t, c, forecast.Charge, groceries); r.Baseline.Minor() != 25000 || r.Scenario.Minor() != 20000 {
		t.Errorf("groceries Dec = %+v", r)
	}
	// default 6 months (May-Oct): groceries median of 0,0,0,100,200,300 -> 50, plus the gym's 50
	c = must[ledger.Comparison](t)(f.l.CompareScenario(ctx, "ann", s.ID, "2026-12", ledger.BaselineInput{}))
	if c.Basis != ledger.BasisMedians || c.MonthsUsed != 6 || rowOf(t, c, forecast.Charge, groceries).Baseline.Minor() != 10000 {
		t.Fatalf("default medians = %+v", c)
	}

	// future month, numbers entered by hand
	c = must[ledger.Comparison](t)(f.l.CompareScenario(ctx, "ann", s.ID, "2027-01", ledger.BaselineInput{Mode: ledger.BaselineManual,
		Entries: []ledger.BaselineEntry{{CategoryID: groceries, Kind: ledger.LineCharge, Amount: eur(t, 40000)},
			{CategoryID: salary, Kind: ledger.LineIncome, Amount: eur(t, 250000)}, {Kind: ledger.LineCharge, Amount: eur(t, 1000)}}}))
	if c.Basis != ledger.BasisManual {
		t.Fatalf("basis = %q", c.Basis)
	}
	if r := rowOf(t, c, forecast.Charge, groceries); r.Baseline.Minor() != 40000 || r.Scenario.Minor() != 35000 {
		t.Errorf("groceries Jan = %+v", r)
	}
	if rowOf(t, c, forecast.Charge, "").Baseline.Minor() != 1000 {
		t.Errorf("uncategorised row missing")
	}

	// refusals
	if _, err := f.l.CompareScenario(ctx, "cid", s.ID, "2026-12", ledger.BaselineInput{}); !errors.Is(err, ledger.ErrNotFound) {
		t.Errorf("outsider: %v", err)
	}
	for name, in := range map[string]ledger.BaselineInput{
		"months": {Mode: ledger.BaselineMedians, Months: 25},
		"mode":   {Mode: "nope"},
		"entry":  {Mode: ledger.BaselineManual, Entries: []ledger.BaselineEntry{{CategoryID: "nope", Kind: ledger.LineCharge, Amount: eur(t, 1)}}},
		"twice": {Mode: ledger.BaselineManual, Entries: []ledger.BaselineEntry{{Kind: ledger.LineCharge, Amount: eur(t, 1)},
			{Kind: ledger.LineCharge, Amount: eur(t, 2)}}},
	} {
		if _, err := f.l.CompareScenario(ctx, "ann", s.ID, "2026-12", in); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
	if _, err := f.l.CompareScenario(ctx, "ann", s.ID, "2026-13", ledger.BaselineInput{}); !errors.Is(err, ledger.ErrInvalid) {
		t.Errorf("bad month: %v", err)
	}
	// a category override must belong to the scenario's tree
	personal := must[[]ledger.Category](t)(f.l.Categories(ctx, "ann", ""))
	if _, err := f.l.CreateScenario(ctx, "ann", ledger.ScenarioInput{HouseholdID: h.ID, Name: "x",
		Categories: []ledger.CategoryOverride{{CategoryID: seeded(personal, "groceries"), Amount: eur(t, 1)}}}); !errors.Is(err, ledger.ErrInvalid) {
		t.Errorf("category of another tree: %v", err)
	}
}

func TestCategoryOverrideSetsTheSubtreeAndPersonalScenariosSeeHouseholdCategories(t *testing.T) {
	f := newFixture(t)
	h, groceries, _, _, _ := f.whatIf()
	cats := must[[]ledger.Category](t)(f.l.Categories(ctx, "ann", h.ID))
	food := seeded(cats, "food")
	s := must[ledger.Scenario](t)(f.l.CreateScenario(ctx, "ann", ledger.ScenarioInput{HouseholdID: h.ID, Name: "Food",
		Categories: []ledger.CategoryOverride{{CategoryID: food, Amount: eur(t, 30000)}}}))
	c := must[ledger.Comparison](t)(f.l.CompareScenario(ctx, "ann", s.ID, "2026-10", ledger.BaselineInput{}))
	if r := rowOf(t, c, forecast.Charge, groceries); r.Scenario.Minor() != 0 {
		t.Errorf("groceries = %+v, want zeroed by its parent's override", r)
	}
	if r := rowOf(t, c, forecast.Charge, food); r.Scenario.Minor() != 30000 || c.Currency != "EUR" {
		t.Errorf("food = %+v in %q", r, c.Currency)
	}

	// a personal scenario: its currency comes from the lines, its categories are the personal ones
	own := must[ledger.Account](t)(f.l.CreateAccount(ctx, "ann", ledger.AccountInput{Name: "Mine", Type: ledger.Checking,
		Currency: "EUR", OpeningBalance: eur(t, 0)}))
	mine := seeded(must[[]ledger.Category](t)(f.l.Categories(ctx, "ann", "")), "groceries")
	f.record("ann", ledger.TransactionInput{AccountID: own.ID, Amount: eur(t, -900), Date: "2026-10-12", CategoryID: mine})
	p := must[ledger.Scenario](t)(f.l.CreateScenario(ctx, "ann", ledger.ScenarioInput{Name: "Mine",
		Categories: []ledger.CategoryOverride{{CategoryID: mine, Amount: eur(t, 500)}}}))
	c = must[ledger.Comparison](t)(f.l.CompareScenario(ctx, "ann", p.ID, "2026-10", ledger.BaselineInput{}))
	if r := rowOf(t, c, forecast.Charge, mine); r.Baseline.Minor() != 900 || r.Scenario.Minor() != 500 || c.Currency != "EUR" {
		t.Errorf("personal = %+v in %q (ignored %v)", r, c.Currency, c.IgnoredCategories)
	}
}

// Planned Hydro 100 and Gym 50. What was really paid replaces the plan, in the month of the payment, and a skipped Due
// item costs nothing, in both views.
func TestLeftToLiveFollowsWhatDueItemsReallyCost(t *testing.T) {
	f := newFixture(t)
	h := f.household()
	joint := f.account("ann", h.ID, "Joint", "EUR")
	charge := func(name string, minor int64, day int) string {
		return must[ledger.RecurringCharge](t)(f.l.CreateRecurringCharge(ctx, "ann", ledger.RecurringChargeInput{Name: name,
			Amount: eur(t, minor), AccountID: joint.ID, Rule: monthly(day), SetAside: yes})).ID
	}
	hydro, gym := charge("Hydro", -10000, 5), charge("Gym", -5000, 6)
	left := func(m ledger.Month, smoothed, cash int64) {
		t.Helper()
		got := must[map[string]ledgerTotals](t)(leftToLive(f, "bob", h.ID, m))["EUR"]
		if got[3] != smoothed || got[6] != cash {
			t.Errorf("%s: left %d, cash %d, want %d and %d (%v)", m, got[3], got[6], smoothed, cash, got)
		}
	}
	left("2026-11", -15000, -15000)
	paid := f.record("ann", ledger.TransactionInput{AccountID: joint.ID, Amount: eur(t, -18000), Date: "2026-11-05"})
	must[ledger.DueItem](t)(f.l.MatchDueItem(ctx, "ann", hydro, "2026-11-05", paid.ID))
	left("2026-11", -23000, -23000)
	must[ledger.DueItem](t)(f.l.SkipDueItem(ctx, "ann", gym, "2026-11-06"))
	left("2026-11", -18000, -18000)

	// December's bill paid on November 30: the cash leaves December for November, the plan stays smooth
	early := f.record("ann", ledger.TransactionInput{AccountID: joint.ID, Amount: eur(t, -11000), Date: "2026-11-30"})
	must[ledger.DueItem](t)(f.l.MatchDueItem(ctx, "ann", hydro, "2026-12-05", early.ID))
	left("2026-11", -19000, -29000)
	left("2026-12", -15000, -5000)

	rep := must[reports.PlanReport](t)(f.l.PlannedVsActualReport(ctx, "ann", h.ID, "2026-11", "2026-11"))
	if got := fmt.Sprint(rep); strings.Contains(got, "15000") {
		t.Errorf("the skipped Due item is still planned: %s", got)
	}
}

func TestACapIsNearAtEightyPercentUnlessItsPlannedChargesFillIt(t *testing.T) {
	f := newFixture(t)
	h := f.household()
	cats := must[[]ledger.Category](t)(f.l.Categories(ctx, "ann", h.ID))
	food, groceries, housing, rent := seeded(cats, "food"), seeded(cats, "groceries"), seeded(cats, "housing"), seeded(cats, "rent")
	joint := f.account("ann", h.ID, "Joint", "EUR")
	must[ledger.Cap](t)(f.l.PutCap(ctx, "ann", food, eur(t, 10000)))
	must[ledger.Cap](t)(f.l.PutCap(ctx, "ann", housing, eur(t, 200000)))
	must[ledger.RecurringCharge](t)(f.l.CreateRecurringCharge(ctx, "ann", ledger.RecurringChargeInput{Name: "Rent", Amount: eur(t, -190000), AccountID: joint.ID, CategoryID: rent, Rule: monthly(1)}))
	f.record("ann", ledger.TransactionInput{AccountID: joint.ID, Amount: eur(t, -190000), Date: "2026-11-01", CategoryID: rent})
	spend := func(minor int64) []string {
		f.record("ann", ledger.TransactionInput{AccountID: joint.ID, Amount: eur(t, minor), Date: "2026-11-10", CategoryID: groceries})
		return must[ledger.CapReport](t)(f.l.CapStatus(ctx, "bob", h.ID, "2026-11")).Near
	}
	if got := spend(-7999); len(got) != 0 {
		t.Errorf("under 80%%: %v", got)
	}
	if got := spend(-1); !equal(got, []string{food}) {
		t.Errorf("at 80%%: %v", got)
	}
	if got := spend(-5000); len(got) != 0 {
		t.Errorf("over: %v", got)
	}
}

// A bill nobody planned costs the same every month: its Cap is no news. Groceries that move still are.
func TestACapOfACategoryThatCostsTheSameEveryMonthIsNotNear(t *testing.T) {
	f := newFixture(t) // 2026-11-18
	acc := f.account("ann", "", "Mine", "EUR")
	cats := must[[]ledger.Category](t)(f.l.Categories(ctx, "ann", ""))
	insurance, food := seeded(cats, "insurance"), seeded(cats, "food")
	spend := func(category string, day ledger.Date, minor int64) {
		f.record("ann", ledger.TransactionInput{AccountID: acc.ID, Amount: eur(t, minor), Date: day, CategoryID: category})
	}
	near := func() []string {
		return must[ledger.CapReport](t)(f.l.CapStatus(ctx, "ann", "", "2026-11")).Near
	}
	must[ledger.Cap](t)(f.l.PutCap(ctx, "ann", insurance, eur(t, 22183)))
	must[ledger.Cap](t)(f.l.PutCap(ctx, "ann", food, eur(t, 50000)))
	spend(insurance, "2026-11-10", -22183)
	spend(food, "2026-11-10", -45000)
	spend(insurance, "2026-09-10", -23334)
	spend(insurance, "2026-10-10", -23334)
	if got := near(); !slices.Contains(got, insurance) || !slices.Contains(got, food) {
		t.Errorf("two months are not enough to tell: %v", got)
	}
	spend(insurance, "2026-08-10", -23334)
	for day, minor := range map[ledger.Date]int64{"2026-08-10": -45000, "2026-09-10": -30000, "2026-10-10": -52000} {
		spend(food, day, minor)
	}
	if got := near(); !equal(got, []string{food}) {
		t.Errorf("near = %v, want food only", got)
	}
}

func TestABillThatChangesPriceIsSaid(t *testing.T) {
	f := newFixture(t)
	acc := f.account("ann", "", "Mine", "EUR")
	c := must[ledger.RecurringCharge](t)(f.l.CreateRecurringCharge(ctx, "ann", ledger.RecurringChargeInput{Name: "Netflix", Amount: eur(t, -1000), AccountID: acc.ID, Rule: monthly(5)}))
	pay := func(day ledger.Date, minor int64) *ledger.PriceChange {
		tx := f.record("ann", ledger.TransactionInput{AccountID: acc.ID, Amount: eur(t, minor), Date: day})
		must[ledger.DueItem](t)(f.l.MatchDueItem(ctx, "ann", c.ID, day, tx.ID))
		list := must[[]ledger.RecurringCharge](t)(f.l.RecurringCharges(ctx, "ann", "", false))
		return list[0].PriceChange
	}
	if got := pay("2026-09-05", -1010); got != nil {
		t.Errorf("1%% more: %+v", got)
	}
	if got := pay("2026-10-05", -1100); got != nil {
		t.Errorf("10%% more, once: %+v", got)
	}
	got := pay("2026-11-05", -1100)
	if got == nil || got.Amount.Minor() != -1100 || got.Since != "2026-10-05" || got.Yearly.Minor() != -1200 {
		t.Fatalf("twice: %+v", got)
	}
	if err := f.l.IgnorePriceChange(ctx, "ann", c.ID); err != nil {
		t.Fatal(err)
	}
	if got := must[ledger.RecurringCharge](t)(f.l.RecurringCharge(ctx, "ann", c.ID)); got.PriceChange != nil {
		t.Errorf("ignored: %+v", got.PriceChange)
	}
	if got := pay("2026-12-05", -1400); got == nil || got.Since != "2026-12-05" {
		t.Errorf("a jump, at once, after an ignored price: %+v", got)
	}
	varies := must[ledger.RecurringCharge](t)(f.l.UpdateRecurringCharge(ctx, "ann", c.ID, ledger.RecurringChargeInput{Name: "Netflix", Amount: eur(t, -1000), AccountID: acc.ID, Rule: c.Rule, AmountVaries: yes}))
	if got := must[ledger.RecurringCharge](t)(f.l.RecurringCharge(ctx, "ann", varies.ID)); got.PriceChange != nil {
		t.Errorf("a variable amount is flagged: %+v", got.PriceChange)
	}
}

func TestAPlannedRiseIsNoPriceChange(t *testing.T) {
	f := newFixture(t) // 2026-11-18
	acc := f.account("ann", "", "Mine", "EUR")
	in := ledger.RecurringChargeInput{Name: "Rent", Amount: eur(t, -100000), AccountID: acc.ID, Rule: monthly(5)}
	c := must[ledger.RecurringCharge](t)(f.l.CreateRecurringCharge(ctx, "ann", in))
	pay := func(day ledger.Date, minor int64) {
		tx := f.record("ann", ledger.TransactionInput{AccountID: acc.ID, Amount: eur(t, minor), Date: day})
		must[ledger.DueItem](t)(f.l.MatchDueItem(ctx, "ann", c.ID, day, tx.ID))
	}
	read := func() ledger.RecurringCharge {
		return must[ledger.RecurringCharge](t)(f.l.RecurringCharge(ctx, "ann", c.ID))
	}
	pay("2026-09-05", -100000)
	pay("2026-10-05", -100000)
	in.Amount, in.AmountFrom = eur(t, -105000), "2027-01-01"
	must[ledger.RecurringCharge](t)(f.l.UpdateRecurringCharge(ctx, "ann", c.ID, in))
	got := read()
	if got.PriceChange != nil || got.CurrentAmount.Minor() != -100000 || got.Amount.Minor() != -105000 {
		t.Fatalf("paid as planned, before the rise: %+v", got)
	}

	// another price before the rise: planning it keeps the rise
	pay("2026-11-05", -120000)
	if got = read(); got.PriceChange == nil || got.PriceChange.Yearly.Minor() != -240000 {
		t.Fatalf("a jump against the amount of today: %+v", got.PriceChange)
	}
	got = must[ledger.RecurringCharge](t)(f.l.AcceptPriceChange(ctx, "ann", c.ID))
	var hist []string
	for _, a := range got.Amounts {
		hist = append(hist, fmt.Sprint(a.From, a.Amount.Minor()))
	}
	if want := []string{"-100000", "2026-11-05-120000", "2027-01-01-105000"}; !equal(hist, want) {
		t.Errorf("history %q, want %q", hist, want)
	}
	if got = read(); got.PriceChange != nil || got.CurrentAmount.Minor() != -120000 {
		t.Errorf("once accepted: %+v", got)
	}
	if _, err := f.l.AcceptPriceChange(ctx, "ann", c.ID); !errors.Is(err, ledger.ErrConflict) {
		t.Errorf("nothing left to accept: %v", err)
	}
}

func TestARiseThatJustStartedIsNoPriceChange(t *testing.T) {
	f := newFixture(t) // 2026-11-18
	acc := f.account("ann", "", "Mine", "EUR")
	in := ledger.RecurringChargeInput{Name: "Rent", Amount: eur(t, -100000), AccountID: acc.ID, Rule: monthly(5)}
	c := must[ledger.RecurringCharge](t)(f.l.CreateRecurringCharge(ctx, "ann", in))
	for _, day := range []ledger.Date{"2026-10-05", "2026-11-05"} {
		tx := f.record("ann", ledger.TransactionInput{AccountID: acc.ID, Amount: eur(t, -100000), Date: day})
		must[ledger.DueItem](t)(f.l.MatchDueItem(ctx, "ann", c.ID, day, tx.ID))
	}
	in.Amount, in.AmountFrom = eur(t, -120000), "2026-11-10"
	must[ledger.RecurringCharge](t)(f.l.UpdateRecurringCharge(ctx, "ann", c.ID, in))
	if got := must[ledger.RecurringCharge](t)(f.l.RecurringCharge(ctx, "ann", c.ID)); got.PriceChange != nil || got.CurrentAmount.Minor() != -120000 {
		t.Errorf("no payment since the rise: %+v", got)
	}
}

func TestProjectedBalanceFindsTheGapBeforeThePay(t *testing.T) {
	f := newFixture(t) // 2026-11-18
	h := f.household()
	joint := f.account("ann", h.ID, "Joint", "EUR")
	f.record("ann", ledger.TransactionInput{AccountID: joint.ID, Amount: eur(t, 100000), Date: "2026-11-10"})
	charge := func(user, name string, minor int64, day int, acc string, shared *bool) {
		must[ledger.RecurringCharge](t)(f.l.CreateRecurringCharge(ctx, user, ledger.RecurringChargeInput{Name: name, Amount: eur(t, minor), AccountID: acc,
			HouseholdID: h.ID, Shared: shared, Rule: schedule.Rule{Every: 1, Unit: schedule.Months, Anchor: schedule.NewDate(2026, 11, day)}}))
	}
	charge("ann", "Rent", -120000, 20, joint.ID, nil)
	charge("ann", "Pay", 200000, 22, joint.ID, nil)
	charge("ann", "Phone", -5000, 15, joint.ID, nil) // due three days ago, still to be paid
	charge("ann", "Nowhere", -7000, 25, "", yes)
	charge("bob", "Secret", -9999, 21, "", no)
	p := must[ledger.Projection](t)(f.l.ProjectAccount(ctx, "ann", joint.ID, 10))
	if p.Points[0].Balance.Minor() != 95000 || p.Lowest.Date != "2026-11-20" || p.Lowest.Balance.Minor() != -25000 || len(p.Items) != 3 || p.NotIncluded != 1 {
		t.Errorf("projection = %+v", p)
	}
	if last := p.Points[len(p.Points)-1]; last.Balance.Minor() != 175000 {
		t.Errorf("ends at %+v", last)
	}
	if _, err := f.l.ProjectAccount(ctx, "cid", joint.ID, 10); !errors.Is(err, ledger.ErrNotFound) {
		t.Errorf("outsider: %v", err)
	}
}

// A raise entered after the pay counts for the month already paid (issue #155): smoothed, a Due item dated in the
// month is compared with the amount the Line carries and cash with the amount of its date. The raise starts with
// the next pay, so December takes it in both views.
func TestALateRaiseLeavesTheMonthAlreadyPaid(t *testing.T) {
	f := newFixture(t) // 2026-11-18
	h := f.household()
	joint := f.account("ann", h.ID, "Joint", "EUR")
	pay := must[ledger.RecurringCharge](t)(f.l.CreateRecurringCharge(ctx, "ann", ledger.RecurringChargeInput{
		Name: "Pay", Amount: eur(t, 300000), AccountID: joint.ID, Rule: monthly(5)})).ID
	paid := f.record("ann", ledger.TransactionInput{AccountID: joint.ID, Amount: eur(t, 300000), Date: "2026-11-05"})
	must[ledger.DueItem](t)(f.l.MatchDueItem(ctx, "ann", pay, "2026-11-05", paid.ID))
	left := func(m ledger.Month, smoothed, cash int64) {
		got := must[map[string]ledgerTotals](t)(leftToLive(f, "bob", h.ID, m))["EUR"]
		if got[3] != smoothed || got[6] != cash {
			t.Errorf("%s: left %d, cash %d, want %d and %d (%v)", m, got[3], got[6], smoothed, cash, got)
		}
	}
	left("2026-11", 300000, 300000)
	// the raise, kept "Today": from today, so November's pay is already at the old amount
	must[ledger.RecurringCharge](t)(f.l.UpdateRecurringCharge(ctx, "ann", pay, ledger.RecurringChargeInput{
		Name: "Pay", Amount: eur(t, 350000), AccountID: joint.ID, Rule: monthly(5)}))
	left("2026-11", 300000, 300000)
	left("2026-12", 350000, 350000)
}

// A weekly charge whose amount changes between two of its Due items: cash counts every Due item at the amount of
// its date, smoothed compares the ones dated in the month with the amount the Line carries (issue #155). The
// smoothed figure is the Monthly-equivalent of the amount in force on the 30th (600.00 x 365.2425/7/12) less the
// 100.00 the first payment came in under.
func TestAWeeklyChargeThatChangesBetweenTwoPayments(t *testing.T) {
	f := newFixture(t) // 2026-11-18
	h := f.household()
	joint := f.account("ann", h.ID, "Joint", "EUR")
	bus := must[ledger.RecurringCharge](t)(f.l.CreateRecurringCharge(ctx, "ann", ledger.RecurringChargeInput{
		Name: "Bus", Amount: eur(t, -5000), AccountID: joint.ID, SetAside: yes,
		Rule: schedule.Rule{Every: 1, Unit: schedule.Weeks, Anchor: schedule.NewDate(2026, 9, 4)}})).ID
	first := f.record("ann", ledger.TransactionInput{AccountID: joint.ID, Amount: eur(t, -5000), Date: "2026-11-06"})
	must[ledger.DueItem](t)(f.l.MatchDueItem(ctx, "ann", bus, "2026-11-06", first.ID))
	second := f.record("ann", ledger.TransactionInput{AccountID: joint.ID, Amount: eur(t, -6000), Date: "2026-11-13"})
	must[ledger.DueItem](t)(f.l.MatchDueItem(ctx, "ann", bus, "2026-11-13", second.ID))
	// November is paid on the 6th at 500.00 and on the 13th at 600.00; cash counts the four payments of the
	// month at the amount of their date, the two that were paid leaving their month to make room for them
	charges := func(m ledger.Month, smoothed, cash int64) {
		got := must[map[string]ledgerTotals](t)(leftToLive(f, "bob", h.ID, m))["EUR"]
		if got[1] != smoothed || got[5] != cash {
			t.Errorf("%s: charges %d, cash %d, want %d and %d (%v)", m, got[1], got[5], smoothed, cash, got)
		}
	}
	charges("2026-11", 22741, 21000)
	// the fare changes from today: the two payments already made keep what they were paid
	must[ledger.RecurringCharge](t)(f.l.UpdateRecurringCharge(ctx, "ann", bus, ledger.RecurringChargeInput{
		Name: "Bus", Amount: eur(t, -6000), AccountID: joint.ID,
		Rule: schedule.Rule{Every: 1, Unit: schedule.Weeks, Anchor: schedule.NewDate(2026, 9, 4)}}))
	charges("2026-11", 25089, 23000)
}

// A Due item skipped in a month where the charge changes gives back the amount the Line carries, not the one of
// its date (issue #155): the month costs nothing in both views, and the next one takes the new amount.
func TestASkipInTheMonthOfAChangeCostsNothing(t *testing.T) {
	f := newFixture(t) // 2026-11-18
	h := f.household()
	joint := f.account("ann", h.ID, "Joint", "EUR")
	gym := must[ledger.RecurringCharge](t)(f.l.CreateRecurringCharge(ctx, "ann", ledger.RecurringChargeInput{
		Name: "Gym", Amount: eur(t, -5000), AccountID: joint.ID, Rule: monthly(5)})).ID
	must[ledger.DueItem](t)(f.l.SkipDueItem(ctx, "ann", gym, "2026-11-05"))
	charges := func(m ledger.Month, smoothed, cash int64) {
		got := must[map[string]ledgerTotals](t)(leftToLive(f, "bob", h.ID, m))["EUR"]
		if got[1] != smoothed || got[5] != cash {
			t.Errorf("%s: charges %d, cash %d, want %d and %d (%v)", m, got[1], got[5], smoothed, cash, got)
		}
	}
	charges("2026-11", 0, 0)
	must[ledger.RecurringCharge](t)(f.l.UpdateRecurringCharge(ctx, "ann", gym, ledger.RecurringChargeInput{
		Name: "Gym", Amount: eur(t, -6000), AccountID: joint.ID, Rule: monthly(5)}))
	charges("2026-11", 0, 0)
	charges("2026-12", 6000, 6000)
}

// A Due item dated in another month keeps the amount of its date, in both views (issue #155): December's bill paid
// on November 30 leaves November at what it was planned at, and December takes the change from its own month.
func TestABillOfAnotherMonthPaidEarlyKeepsItsOwnAmount(t *testing.T) {
	f := newFixture(t) // 2026-11-18
	h := f.household()
	joint := f.account("ann", h.ID, "Joint", "EUR")
	rent := must[ledger.RecurringCharge](t)(f.l.CreateRecurringCharge(ctx, "ann", ledger.RecurringChargeInput{
		Name: "Rent", Amount: eur(t, -100000), AccountID: joint.ID, Rule: monthly(5), SetAside: yes})).ID
	early := f.record("ann", ledger.TransactionInput{AccountID: joint.ID, Amount: eur(t, -100000), Date: "2026-11-30"})
	must[ledger.DueItem](t)(f.l.MatchDueItem(ctx, "ann", rent, "2026-12-05", early.ID))
	charges := func(m ledger.Month, smoothed, cash int64) {
		got := must[map[string]ledgerTotals](t)(leftToLive(f, "bob", h.ID, m))["EUR"]
		if got[1] != smoothed || got[5] != cash {
			t.Errorf("%s: charges %d, cash %d, want %d and %d (%v)", m, got[1], got[5], smoothed, cash, got)
		}
	}
	charges("2026-11", 100000, 200000)
	charges("2026-12", 100000, 0)
	must[ledger.RecurringCharge](t)(f.l.UpdateRecurringCharge(ctx, "ann", rent, ledger.RecurringChargeInput{
		Name: "Rent", Amount: eur(t, -120000), AccountID: joint.ID, Rule: monthly(5)}))
	charges("2026-11", 100000, 200000)
	charges("2026-12", 120000, 0)
}

// A yearly bill weighs a twelfth in the smoothed view: a change after its payment takes back that twelfth of the
// difference, not the whole of it (issue #155).
func TestAYearlyBillThatChangesAfterItsPayment(t *testing.T) {
	for _, skip := range []bool{false, true} {
		f := newFixture(t) // 2026-11-18
		h := f.household()
		joint := f.account("ann", h.ID, "Joint", "EUR")
		in := ledger.RecurringChargeInput{Name: "Insurance", Amount: eur(t, -120000), AccountID: joint.ID, SetAside: yes,
			Rule: schedule.Rule{Every: 1, Unit: schedule.Years, Anchor: schedule.NewDate(2025, 11, 5)}}
		id := must[ledger.RecurringCharge](t)(f.l.CreateRecurringCharge(ctx, "ann", in)).ID
		want := int64(10000)
		if skip {
			must[ledger.DueItem](t)(f.l.SkipDueItem(ctx, "ann", id, "2026-11-05"))
			want -= 120000
		} else {
			paid := f.record("ann", ledger.TransactionInput{AccountID: joint.ID, Amount: eur(t, -120000), Date: "2026-11-05"})
			must[ledger.DueItem](t)(f.l.MatchDueItem(ctx, "ann", id, "2026-11-05", paid.ID))
		}
		check := func(when string) {
			if got := must[map[string]ledgerTotals](t)(leftToLive(f, "bob", h.ID, "2026-11"))["EUR"]; got[1] != want {
				t.Errorf("skip %v, %s: charges %d, want %d", skip, when, got[1], want)
			}
		}
		check("before")
		in.Amount = eur(t, -180000)
		must[ledger.RecurringCharge](t)(f.l.UpdateRecurringCharge(ctx, "ann", id, in))
		check("after")
	}
}

// A yearly bill counts whole in its month, and nothing in the others, unless it is set aside: then a twelfth every month.
func TestAYearlyBillIsSpreadOnlyWhenSetAside(t *testing.T) {
	f := newFixture(t) // 2026-11-18
	h := f.household()
	joint := f.account("ann", h.ID, "Joint", "EUR")
	in := ledger.RecurringChargeInput{Name: "Plates", Amount: eur(t, -120000), AccountID: joint.ID,
		Rule: schedule.Rule{Every: 1, Unit: schedule.Years, Anchor: schedule.NewDate(2025, 12, 5)}}
	c := must[ledger.RecurringCharge](t)(f.l.CreateRecurringCharge(ctx, "ann", in))
	charges := func(november, december int64) {
		t.Helper()
		for m, want := range map[ledger.Month]int64{"2026-11": november, "2026-12": december} {
			if got := must[map[string]ledgerTotals](t)(leftToLive(f, "bob", h.ID, m))["EUR"]; got[1] != want {
				t.Errorf("%s: charges %d, want %d", m, got[1], want)
			}
		}
	}
	charges(0, 120000)
	in.SetAside = yes
	c = must[ledger.RecurringCharge](t)(f.l.UpdateRecurringCharge(ctx, "ann", c.ID, in))
	charges(10000, 10000)
	if a, err := c.MonthlySetAside(); err != nil || a == nil || a.Minor() != -10000 {
		t.Errorf("to put aside every month = %v, %v", a, err)
	}
}
