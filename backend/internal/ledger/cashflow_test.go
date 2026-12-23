package ledger_test

import (
	"errors"
	"sort"
	"testing"

	"github.com/Rombond/budgestify/backend/internal/ledger"
	"github.com/Rombond/budgestify/backend/internal/money"
	"github.com/Rombond/budgestify/backend/internal/reports"
	"github.com/Rombond/budgestify/backend/internal/store"
)

func line(cat, kind string, minor int64, ccy string) store.SpendingRow {
	return store.SpendingRow{TransactionRow: store.TransactionRow{CategoryID: cat, AmountMinor: minor, Currency: ccy}, CategoryKind: kind}
}

type flow struct {
	src, dst string
	minor    int64
}

func flows(c ledger.Cashflow) []flow {
	var out []flow
	for _, l := range c.Links {
		out = append(out, flow{l.Source, l.Target, l.Amount.Minor()})
	}
	return out
}

func sameFlows(t *testing.T, got []flow, want ...flow) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("links = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("links = %v, want %v", got, want)
		}
	}
}

func TestCashflowRollsCategoriesUpToTheirRootAndSavesTheRest(t *testing.T) {
	parents := map[string]string{"groceries": "food", "dining": "food", "salary": "", "food": "", "rent": ""}
	rows := []store.SpendingRow{
		line("salary", "income", 300000, "EUR"),
		line("groceries", "expense", -40000, "EUR"),
		line("dining", "expense", -10000, "EUR"),
		line("rent", "expense", -90000, "EUR"),
		{TransactionRow: store.TransactionRow{CategoryID: "rent", AmountMinor: -500000, Currency: "EUR", TransferID: "tr"}, CategoryKind: "expense"},
	}
	c, err := ledger.BuildCashflow(rows, parents, "EUR", 8, false)
	if err != nil {
		t.Fatal(err)
	}
	if c.Income.Minor() != 300000 || c.Expenses.Minor() != 140000 || c.Currency != "EUR" {
		t.Fatalf("totals = %v %v %s", c.Income, c.Expenses, c.Currency)
	}
	sameFlows(t, flows(c),
		flow{"income:salary", "budget", 300000},
		flow{"budget", "expense:rent", 90000},
		flow{"budget", "expense:food", 50000},
		flow{"budget", "savings", 160000})
	if len(c.Nodes) != 5 || c.Nodes[0].Kind != ledger.NodeIncome || c.Nodes[1].Kind != ledger.NodeBudget || c.Nodes[4].Kind != ledger.NodeSavings {
		t.Fatalf("nodes = %+v", c.Nodes)
	}
}

func TestCashflowGroupsTheSmallestExpensesAsOtherAndShowsADeficit(t *testing.T) {
	rows := []store.SpendingRow{
		line("job", "income", 1000, "EUR"),
		line("a", "expense", -900, "EUR"), line("b", "expense", -500, "EUR"),
		line("c", "expense", -300, "EUR"), line("d", "expense", -200, "EUR"),
	}
	c, err := ledger.BuildCashflow(rows, nil, "EUR", 2, false)
	if err != nil {
		t.Fatal(err)
	}
	sameFlows(t, flows(c),
		flow{"income:job", "budget", 1000},
		flow{"deficit", "budget", 900},
		flow{"budget", "expense:a", 900},
		flow{"budget", "expense:b", 500},
		flow{"budget", "expense:other", 500})
	if c.Expenses.Minor() != 1900 {
		t.Fatalf("expenses = %v", c.Expenses)
	}
}

func TestCashflowFollowsTheSpendingRule(t *testing.T) {
	rows := []store.SpendingRow{
		line("food", "expense", -1000, "EUR"),
		line("food", "expense", 400, "EUR"),   // a refund nets inside its category
		line("fun", "expense", 700, "EUR"),    // more refunded than spent: money in
		line("", "", -250, "EUR"),             // uncategorised outflow
		line("", "", 600, "EUR"),              // uncategorised inflow is income
		line("job", "income", -100, "EUR"),    // an income category netting negative counts for nothing
		line("food", "expense", -5000, "USD"), // another currency is reported, not counted
		line("bonus", "income", 900, "USD"),
	}
	c, err := ledger.BuildCashflow(rows, nil, "EUR", 8, false)
	if err != nil {
		t.Fatal(err)
	}
	sameFlows(t, flows(c),
		flow{"income:fun", "budget", 700},
		flow{"income:uncategorised", "budget", 600},
		flow{"budget", "expense:food", 600},
		flow{"budget", "expense:uncategorised", 250},
		flow{"budget", "savings", 450})
	if len(c.Unconverted) != 2 || c.Unconverted[0].Kind != ledger.NodeExpense || c.Unconverted[0].Amount.Minor() != 5000 ||
		c.Unconverted[1].Kind != ledger.NodeIncome || c.Unconverted[1].CategoryID != "bonus" {
		t.Fatalf("unconverted = %+v", c.Unconverted)
	}
}

func TestCashflowWithoutCurrencyUsesTheMostUsedOne(t *testing.T) {
	rows := []store.SpendingRow{line("a", "expense", -10, "USD"), line("b", "expense", -20, "EUR"), line("c", "expense", -30, "EUR")}
	c, err := ledger.BuildCashflow(rows, nil, "", 8, false)
	if err != nil || c.Currency != "EUR" || c.Expenses.Minor() != 50 || len(c.Unconverted) != 1 {
		t.Fatalf("cashflow = %+v, %v", c, err)
	}
	empty, err := ledger.BuildCashflow(nil, nil, "", 8, false)
	if err != nil || len(empty.Nodes) != 0 || len(empty.Links) != 0 {
		t.Fatalf("empty = %+v, %v", empty, err)
	}
}

func TestCashflowOfAHouseholdIsTheSameForEveryMemberAndRefusesOutsiders(t *testing.T) {
	f := newFixture(t)
	h := f.household() // EUR
	cats := must[[]ledger.Category](t)(f.l.Categories(ctx, "ann", h.ID))
	salary, groceries := seeded(cats, "salary"), seeded(cats, "groceries")
	joint := f.account("ann", h.ID, "Joint", "EUR")
	f.record("ann", ledger.TransactionInput{AccountID: joint.ID, Amount: eur(t, 250000), Date: "2026-11-02", CategoryID: salary})
	f.record("bob", ledger.TransactionInput{AccountID: joint.ID, Amount: eur(t, -42000), Date: "2026-11-03", CategoryID: groceries})
	f.record("bob", ledger.TransactionInput{AccountID: joint.ID, Amount: eur(t, -9000), Date: "2026-10-30", CategoryID: groceries})
	// a personal line of ann outside the Household never shows in it
	own := f.account("ann", "", "Mine", "EUR")
	f.record("ann", ledger.TransactionInput{AccountID: own.ID, Amount: eur(t, -777), Date: "2026-11-04"})

	for _, user := range []string{"ann", "bob"} {
		c := must[ledger.Cashflow](t)(f.l.Cashflow(ctx, user, h.ID, "2026-11", false))
		if c.Income.Minor() != 250000 || c.Expenses.Minor() != 42000 {
			t.Errorf("%s sees %v / %v", user, c.Income, c.Expenses)
		}
	}
	if _, err := f.l.Cashflow(ctx, "cid", h.ID, "2026-11", false); !errors.Is(err, ledger.ErrNotFound) {
		t.Fatalf("outsider: %v", err)
	}
	if _, err := f.l.Cashflow(ctx, "ann", h.ID, "2026-13", false); !errors.Is(err, ledger.ErrInvalid) {
		t.Fatalf("bad month: %v", err)
	}
	personal := must[ledger.Cashflow](t)(f.l.Cashflow(ctx, "ann", "", "2026-11", false))
	if personal.Expenses.Minor() != 777 {
		t.Fatalf("personal = %+v", personal)
	}
}

func TestCashflowRefusesASumOutOfRange(t *testing.T) {
	rows := []store.SpendingRow{line("a", "expense", -(1 << 62), "EUR"), line("b", "expense", -(1 << 62), "EUR"),
		line("c", "expense", -(1 << 62), "EUR")}
	if _, err := ledger.BuildCashflow(rows, nil, "EUR", 8, false); !errors.Is(err, money.ErrOverflow) {
		t.Fatalf("err = %v", err)
	}
}

func TestPersonalCashflowRollsHouseholdCategoriesUpToTheirRoot(t *testing.T) {
	f := newFixture(t)
	h := f.household()
	cats := must[[]ledger.Category](t)(f.l.Categories(ctx, "ann", h.ID))
	groceries, food := seeded(cats, "groceries"), seeded(cats, "food")
	own := f.account("ann", "", "Mine", "EUR")
	f.record("ann", ledger.TransactionInput{AccountID: own.ID, Amount: eur(t, -3000), Date: "2026-11-04", HouseholdID: h.ID, Shared: no, CategoryID: groceries})
	c := must[ledger.Cashflow](t)(f.l.Cashflow(ctx, "ann", "", "2026-11", false))
	if len(c.Nodes) < 3 || c.Nodes[2].CategoryID != food {
		t.Fatalf("nodes = %+v, want the household root %s", c.Nodes, food)
	}
}

func TestCashflowNamesEveryLevelOfTheTree(t *testing.T) {
	parents := map[string]string{"groceries": "food", "market": "groceries", "dining": "food", "bonus": "salary"}
	rows := []store.SpendingRow{
		line("salary", "income", 9000, "EUR"), line("bonus", "income", 1000, "EUR"),
		line("food", "expense", -100, "EUR"), // its own line: part of food, of no subcategory
		line("groceries", "expense", -300, "EUR"), line("market", "expense", -200, "EUR"),
		line("dining", "expense", -400, "EUR"), line("rent", "expense", -5000, "EUR"),
	}
	c, err := ledger.BuildCashflow(rows, parents, "EUR", 1, true)
	if err != nil {
		t.Fatal(err)
	}
	sameFlows(t, flows(c),
		flow{"income:salary", "budget", 10000},
		flow{"income:bonus", "income:salary", 1000},
		flow{"budget", "expense:rent", 5000},
		flow{"budget", "expense:food", 1000},
		flow{"expense:food", "expense:groceries", 500},
		flow{"expense:groceries", "expense:market", 200},
		flow{"expense:food", "expense:dining", 400},
		flow{"budget", "savings", 4000})
	if c.Income.Minor() != 10000 || c.Expenses.Minor() != 6000 {
		t.Fatalf("totals = %v / %v", c.Income, c.Expenses)
	}
}

// Bob buys a bike with the joint card and marks it as his: the Household's Cap, Left to live and Cashflow do not move,
// his personal view has it, and the Savings report gives it to him alone.
func TestAPersonalChargeIsNotTheHouseholdsSpending(t *testing.T) {
	f := newFixture(t)
	h := f.household()
	shopping := seeded(must[[]ledger.Category](t)(f.l.Categories(ctx, "ann", h.ID)), "shopping")
	must[ledger.Cap](t)(f.l.PutCap(ctx, "ann", shopping, eur(t, 20000)))
	joint := f.account("ann", h.ID, "Joint", "EUR")
	f.record("bob", ledger.TransactionInput{AccountID: joint.ID, Amount: eur(t, -80000), Date: "2026-11-20", CategoryID: shopping, PersonalChargeUserID: ptrTo("bob")})
	f.record("bob", ledger.TransactionInput{AccountID: joint.ID, Amount: eur(t, -1000), Date: "2026-11-20", CategoryID: shopping})

	c := must[ledger.Cashflow](t)(f.l.Cashflow(ctx, "ann", h.ID, "2026-11", false))
	if c.Expenses.Minor() != 1000 || c.PersonalCharges.Minor() != 80000 {
		t.Errorf("cashflow: expenses %v, personal charges %v", c.Expenses, c.PersonalCharges)
	}
	if got := must[map[string]ledgerTotals](t)(leftToLive(f, "ann", h.ID, "2026-11"))["EUR"]; got[2] != 1000 {
		t.Errorf("left to live spent = %d", got[2])
	}
	if rep := must[ledger.CapReport](t)(f.l.CapStatus(ctx, "ann", h.ID, "2026-11")); len(rep.Statuses) != 1 || rep.Statuses[0].Over {
		t.Errorf("cap = %+v", rep.Statuses)
	}
	for user, want := range map[string]int64{"bob": 80000, "ann": 0} {
		got := must[map[string]ledgerTotals](t)(leftToLive(f, user, "", "2026-11"))["EUR"]
		if got[2] != want {
			t.Errorf("%s's personal spending = %d, want %d", user, got[2], want)
		}
	}
	rep := must[reports.SavingsReport](t)(f.l.SavingsReport(ctx, "ann", h.ID, "2026-11", "2026-11"))
	if e := rep.Months[0].Household.Expenses; e.Minor() != 1000 {
		t.Errorf("the report's household expenses = %v", e)
	}
	for _, m := range rep.Months[0].Members {
		if want := map[string]int64{"ann": 500, "bob": 80500}[m.MemberID]; m.Total.Expenses.Minor() != want {
			t.Errorf("%s's expenses = %v, want %d", m.Name, m.Total.Expenses, want)
		}
	}
}

// A salary on a personal Account belongs to no Household: it is still the caller's savings, in their own row only.
func TestSavingsCountTheCallersPrivateLines(t *testing.T) {
	f := newFixture(t)
	h := f.household()
	other := must[ledger.Household](t)(f.l.CreateHousehold(ctx, "ann", ledger.HouseholdInput{Name: "Other", ReferenceCurrency: "EUR"}))
	mine := must[[]ledger.Category](t)(f.l.Categories(ctx, "ann", ""))
	own, joint := f.account("ann", "", "Mine", "EUR"), f.account("ann", h.ID, "Joint", "EUR")
	for _, l := range []ledger.TransactionInput{
		{AccountID: own.ID, Amount: eur(t, 400000), CategoryID: seeded(mine, "salary")},
		{AccountID: own.ID, Amount: eur(t, -50000), CategoryID: seeded(mine, "shopping")},
		{AccountID: own.ID, Amount: eur(t, -777), HouseholdID: other.ID}, // another Household's business
		{AccountID: joint.ID, Amount: eur(t, -200000)},
	} {
		l.Date = "2026-11-19"
		f.record("ann", l)
	}
	row := func(caller, member string) reports.Flow {
		rep := must[reports.SavingsReport](t)(f.l.SavingsReport(ctx, caller, h.ID, "2026-11", "2026-11"))
		for _, m := range rep.Months[0].Members {
			if m.MemberID == member {
				return m.Total
			}
		}
		t.Fatal("no row")
		return reports.Flow{}
	}
	if got := row("ann", "ann"); got.Income.Minor() != 400000 || got.Expenses.Minor() != 150000 || got.Savings.Minor() != 250000 {
		t.Errorf("ann's own row = %+v", got)
	}
	if got := row("bob", "ann"); got.Income.Minor() != 0 || got.Expenses.Minor() != 100000 {
		t.Errorf("bob must not see ann's private lines: %+v", got)
	}
}

// Bob pays back what he owes by e-transfer: each links their own line, and neither is income nor spending.
func TestASettlementPaymentIsNeitherIncomeNorSpending(t *testing.T) {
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
	flow("ann", 5000, 0)
	flow("bob", 0, 5000)
	if _, err := f.l.MatchSettlement(ctx, "bob", st.ID, got.ID); !errors.Is(err, ledger.ErrNotFound) {
		t.Errorf("bob linking ann's line: %v", err)
	}
	if s := must[ledger.Settlement](t)(f.l.MatchSettlement(ctx, "bob", st.ID, sent.ID)); s.Status != ledger.SettlementPaid || s.PaidTransactionID != sent.ID {
		t.Errorf("the debtor's link = %+v", s)
	}
	if s := must[ledger.Settlement](t)(f.l.MatchSettlement(ctx, "ann", st.ID, got.ID)); s.Status != ledger.SettlementConfirmed {
		t.Errorf("the creditor's link = %+v", s)
	}
	flow("ann", 0, 0)
	flow("bob", 0, 0)
	must[ledger.Settlement](t)(f.l.CancelSettlement(ctx, "ann", st.ID))
	flow("ann", 5000, 0)
}

// What a Cashflow node opens is what it counted: the lines of its tree, of its sign, without Transfers.
func TestTheFilterOfACashflowNodeListsWhatItCounts(t *testing.T) {
	f := newFixture(t)
	h := f.household()
	own, own2, joint := f.account("ann", "", "Mine", "EUR"), f.account("ann", "", "Savings", "EUR"), f.account("ann", h.ID, "Joint", "EUR")
	rec := func(acc string, minor int64, name string, charged *string) {
		f.record("ann", ledger.TransactionInput{AccountID: acc, Amount: eur(t, minor), Date: "2026-11-18", Description: name, PersonalChargeUserID: charged})
	}
	rec(own.ID, -1000, "mine", nil)
	rec(own.ID, 3000, "inflow", nil)
	rec(joint.ID, -90000, "shared", nil)
	rec(joint.ID, -500, "my charge", ptrTo("ann"))
	must[ledger.Transfer](t)(f.l.Transfer(ctx, "ann", ledger.TransferInput{FromAccountID: own.ID, ToAccountID: own2.ID, Amount: eur(t, 100), Date: "2026-11-18", Description: "move"}))
	list := func(q ledger.Filter) []string {
		q.ExcludeTransfers = true
		got := descriptions(must[ledger.Page](t)(f.l.Transactions(ctx, "ann", q)))
		sort.Strings(got)
		return got
	}
	if got := list(ledger.Filter{Owner: ledger.OwnerMine, Sign: ledger.SignOut}); !equal(got, []string{"mine", "my charge"}) {
		t.Errorf("personal spending lists %v", got)
	}
	if got := list(ledger.Filter{Owner: ledger.OwnerShared, HouseholdID: h.ID}); !equal(got, []string{"shared"}) {
		t.Errorf("the household's lists %v", got)
	}
}

func TestSearchFindsWordsTagsAndAmountsAmongVisibleLines(t *testing.T) {
	f := newFixture(t)
	h := f.household()
	own, joint := f.account("ann", "", "Mine", "EUR"), f.account("ann", h.ID, "Joint", "EUR")
	rec := func(acc string, minor int64, desc, note string, tags ...string) {
		f.record("ann", ledger.TransactionInput{AccountID: acc, Amount: eur(t, minor), Date: "2026-11-18", Description: desc, Note: note, Tags: tags})
	}
	rec(own.ID, -8420, "Plombier Rénov'Express", "fuite sous l'évier", "réno")
	rec(joint.ID, -5000, "Peinture 100%", "", "réno", "cuisine")
	rec(joint.ID, -8420, "Épicerie", "")
	find := func(user string, q ledger.Filter) []string {
		got := descriptions(must[ledger.Page](t)(f.l.Transactions(ctx, user, q)))
		sort.Strings(got)
		return got
	}
	for _, c := range []struct {
		user string
		q    ledger.Filter
		want []string
	}{
		{"ann", ledger.Filter{Search: "evier plombier"}, []string{"Plombier Rénov'Express"}},
		{"ann", ledger.Filter{Search: "100%"}, []string{"Peinture 100%"}},
		{"ann", ledger.Filter{Search: "84,20"}, []string{"Plombier Rénov'Express", "Épicerie"}},
		{"ann", ledger.Filter{Search: "RENO"}, []string{"Peinture 100%", "Plombier Rénov'Express"}},
		{"ann", ledger.Filter{Tag: "réno"}, []string{"Peinture 100%", "Plombier Rénov'Express"}},
		{"bob", ledger.Filter{Search: "reno"}, []string{"Peinture 100%"}},
		{"ann", ledger.Filter{Search: "nothing"}, nil},
	} {
		if got := find(c.user, c.q); !equal(got, c.want) {
			t.Errorf("%s, %+v: %v, want %v", c.user, c.q, got, c.want)
		}
	}
	if got := must[[]string](t)(f.l.Tags(ctx, "ann", "")); !equal(got, []string{"réno", "cuisine"}) {
		t.Errorf("ann's tags = %v", got)
	}
}
