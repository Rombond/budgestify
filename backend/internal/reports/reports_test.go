package reports_test

import (
	"errors"
	"testing"

	"github.com/shopspring/decimal"

	"github.com/Rombond/budgestify/backend/internal/money"
	"github.com/Rombond/budgestify/backend/internal/reports"
)

func amt(t *testing.T, minor int64, ccy string) money.Amount {
	t.Helper()
	a, err := money.New(minor, ccy)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

// rates: 1 USD = 0.9 EUR; no other currency has a rate.
func rates(a money.Amount, _ string) (money.Amount, bool, error) {
	if a.Currency().Code() != "USD" {
		return a, false, nil
	}
	out, err := a.Convert(decimal.RequireFromString("0.9"), "EUR")
	return out, err == nil, err
}

var tree = []reports.Category{
	{ID: "food", Kind: reports.Expense},
	{ID: "groceries", Parent: "food", Kind: reports.Expense},
	{ID: "dining", Parent: "food", Kind: reports.Expense},
	{ID: "rent", Kind: reports.Expense},
	{ID: "salary", Kind: reports.Income},
}

func line(t *testing.T, id, date, cat string, minor int64, ccy string) reports.Line {
	t.Helper()
	return reports.Line{ID: id, Date: date, CategoryID: cat, Amount: amt(t, minor, ccy)}
}

func TestSpendingByCategoryRollsUpConvertsAndExcludesTransfers(t *testing.T) {
	transfer := line(t, "tr", "2026-11-03", "rent", -500000, "EUR")
	transfer.Transfer = true
	private := line(t, "p", "2026-11-04", "dining", -77777, "EUR")
	private.Personal = true
	in := reports.Input{Currency: "EUR", From: "2026-10", To: "2026-11", Categories: tree, Convert: rates, Lines: []reports.Line{
		line(t, "oct", "2026-10-30", "groceries", -1000, "EUR"),
		line(t, "l1", "2026-11-01", "salary", 300000, "EUR"),
		line(t, "l2", "2026-11-02", "groceries", -40000, "EUR"),
		line(t, "l3", "2026-11-02", "dining", -10000, "EUR"),
		line(t, "l4", "2026-11-09", "groceries", 5000, "EUR"), // refund nets inside its category
		line(t, "l5", "2026-11-10", "rent", -90000, "USD"),    // 81000 EUR
		transfer,
		line(t, "l7", "2026-11-11", "", -250, "EUR"),
		line(t, "l8", "2026-11-12", "", 600, "EUR"),         // uncategorised inflow is income
		line(t, "l9", "2026-11-13", "dining", -1000, "GBP"), // no rate
		line(t, "l10", "2026-12-01", "rent", -1, "EUR"),     // outside the range
		private, // never in the Household's numbers
	}}
	got, err := reports.SpendingByCategory(in)
	if err != nil {
		t.Fatal(err)
	}
	if got.Currency != "EUR" || len(got.Months) != 2 {
		t.Fatalf("report = %+v", got)
	}
	oct := got.Months[0]
	if oct.Month != "2026-10" || oct.Expenses.Minor() != 1000 || oct.Income.Minor() != 0 {
		t.Fatalf("oct = %+v", oct)
	}
	nov := got.Months[1]
	if nov.Income.Minor() != 300600 || nov.Expenses.Minor() != 126250 {
		t.Fatalf("nov totals = %v %v", nov.Income, nov.Expenses)
	}
	type row struct {
		cat        string
		kind       reports.Kind
		own, total int64
	}
	want := []row{
		{"salary", reports.Income, 300000, 300000},
		{"", reports.Income, 600, 600},
		{"rent", reports.Expense, 81000, 81000},
		{"food", reports.Expense, 0, 45000},
		{"groceries", reports.Expense, 35000, 35000},
		{"dining", reports.Expense, 10000, 10000},
		{"", reports.Expense, 250, 250},
	}
	if len(nov.Categories) != len(want) {
		t.Fatalf("categories = %+v", nov.Categories)
	}
	for i, w := range want {
		g := nov.Categories[i]
		if g.CategoryID != w.cat || g.Kind != w.kind || g.Own.Minor() != w.own || g.Total.Minor() != w.total {
			t.Errorf("row %d = %+v, want %+v", i, g, w)
		}
	}
	if len(got.Unconverted) != 1 || got.Unconverted[0].Month != "2026-11" || got.Unconverted[0].CategoryID != "dining" ||
		got.Unconverted[0].Amount.Minor() != -1000 || got.Unconverted[0].Amount.Currency().Code() != "GBP" {
		t.Fatalf("unconverted = %+v", got.Unconverted)
	}
}

func TestSpendingRuleFloorsRefundsAndIncomeAtZero(t *testing.T) {
	in := reports.Input{Currency: "EUR", From: "2026-11", To: "2026-11", Categories: tree, Lines: []reports.Line{
		line(t, "a", "2026-11-01", "dining", 700, "EUR"),  // a category netting to a refund counts for nothing
		line(t, "b", "2026-11-01", "salary", -100, "EUR"), // an income category netting negative too
	}}
	got, err := reports.SpendingByCategory(in)
	if err != nil {
		t.Fatal(err)
	}
	if m := got.Months[0]; m.Income.Minor() != 0 || m.Expenses.Minor() != 0 || len(m.Categories) != 0 {
		t.Fatalf("month = %+v", m)
	}
}

func TestInvalidRanges(t *testing.T) {
	for _, r := range [][2]string{{"2026-12", "2026-11"}, {"x", "2026-11"}, {"2020-01", "2026-11"}} {
		_, err := reports.SpendingByCategory(reports.Input{Currency: "EUR", From: r[0], To: r[1]})
		if !errors.Is(err, reports.ErrInvalid) {
			t.Errorf("range %v: err = %v", r, err)
		}
	}
}

func TestPlannedVsActualUsesChargesAndCaps(t *testing.T) {
	planned := []reports.Planned{
		{Month: "2026-11", CategoryID: "rent", Amount: amt(t, 90000, "EUR")},
		{Month: "2026-11", CategoryID: "groceries", Amount: amt(t, 40000, "EUR")},
		{Month: "2026-11", CategoryID: "dining", Amount: amt(t, 1000, "USD")}, // 900 EUR
		{Month: "2026-11", CategoryID: "salary", Income: true, Amount: amt(t, 300000, "EUR")},
		{Month: "2026-11", CategoryID: "rent", Amount: amt(t, 500, "GBP")}, // no rate
		{Month: "2026-12", CategoryID: "rent", Amount: amt(t, 99, "EUR")},  // outside the range
	}
	food := amt(t, 70000, "EUR")
	in := reports.Input{Currency: "EUR", From: "2026-11", To: "2026-11", Categories: tree, Convert: rates, Lines: []reports.Line{
		line(t, "1", "2026-11-01", "rent", -92000, "EUR"),
		line(t, "2", "2026-11-02", "groceries", -45000, "EUR"),
		line(t, "3", "2026-11-03", "dining", -5000, "EUR"),
		line(t, "4", "2026-11-28", "salary", 310000, "EUR"),
	}}
	got, err := reports.PlannedVsActual(in, planned, map[string]money.Amount{"food": food})
	if err != nil {
		t.Fatal(err)
	}
	m := got.Months[0]
	if m.PlannedIncome.Minor() != 300000 || m.ActualIncome.Minor() != 310000 ||
		m.PlannedExpenses.Minor() != 160000 || m.ActualExpenses.Minor() != 142000 {
		t.Fatalf("month = %+v", m)
	}
	type row struct {
		cat                                    string
		plannedOwn, planned, actualOwn, actual int64
		cap                                    int64 // 0: none
	}
	want := []row{
		{"salary", 300000, 300000, 310000, 310000, 0},
		{"rent", 90000, 90000, 92000, 92000, 0},
		{"food", 0, 70000, 0, 50000, 70000}, // the Cap lifts the plan above its children's 40900
		{"groceries", 40000, 40000, 45000, 45000, 0},
		{"dining", 900, 900, 5000, 5000, 0},
	}
	if len(m.Rows) != len(want) {
		t.Fatalf("rows = %+v", m.Rows)
	}
	for i, w := range want {
		g := m.Rows[i]
		capOK := (g.Cap == nil && w.cap == 0) || (g.Cap != nil && g.Cap.Minor() == w.cap)
		if g.CategoryID != w.cat || g.PlannedOwn.Minor() != w.plannedOwn || g.Planned.Minor() != w.planned ||
			g.ActualOwn.Minor() != w.actualOwn || g.Actual.Minor() != w.actual || !capOK {
			t.Errorf("row %d = %+v, want %+v", i, g, w)
		}
	}
	if len(got.Unconverted) != 1 || !got.Unconverted[0].Planned || got.Unconverted[0].CategoryID != "rent" {
		t.Fatalf("unconverted = %+v", got.Unconverted)
	}
}

func TestPlanNeverFallsBelowItsChildrenWhenTheCapIsLower(t *testing.T) {
	planned := []reports.Planned{{Month: "2026-11", CategoryID: "groceries", Amount: amt(t, 40000, "EUR")}}
	in := reports.Input{Currency: "EUR", From: "2026-11", To: "2026-11", Categories: tree}
	got, err := reports.PlannedVsActual(in, planned, map[string]money.Amount{"food": amt(t, 10000, "EUR")})
	if err != nil {
		t.Fatal(err)
	}
	if got.Months[0].PlannedExpenses.Minor() != 40000 {
		t.Fatalf("planned = %v", got.Months[0].PlannedExpenses)
	}
}

func weights(w map[string]int64) map[string]int64 { return w }

func TestSavingsPerMemberFollowsSharesAndKeepsPrivateLinesPrivate(t *testing.T) {
	shared := func(l reports.Line, w map[string]int64) reports.Line { l.Weights = w; return l }
	personal := func(l reports.Line) reports.Line { l.Personal = true; return l }
	transfer := line(t, "tr", "2026-11-03", "rent", -500000, "EUR")
	transfer.Transfer = true
	in := reports.Input{Currency: "EUR", From: "2026-11", To: "2026-11", Categories: tree, Convert: rates, Viewer: "ann",
		Members: []reports.Member{{ID: "ann", Name: "Ann", Keep: true}, {ID: "bob", Name: "Bob", Keep: true}, {ID: "zed", Name: "Zed"}},
		Lines: []reports.Line{
			shared(line(t, "sal", "2026-11-01", "salary", 300000, "EUR"), weights(map[string]int64{"ann": 2, "bob": 1})),
			shared(line(t, "rent", "2026-11-02", "rent", -100000, "USD"), weights(map[string]int64{"ann": 1, "bob": 1})), // 90000 EUR
			shared(line(t, "odd", "2026-11-03", "dining", -10001, "EUR"), weights(map[string]int64{"ann": 1, "bob": 1})),
			line(t, "orphan", "2026-11-04", "dining", -3000, "EUR"), // shared, nobody's share computable
			shared(transfer, weights(map[string]int64{"ann": 1})),
			shared(line(t, "gbp", "2026-11-05", "dining", -100, "GBP"), weights(map[string]int64{"ann": 1})), // no rate
			personal(line(t, "bonus", "2026-11-06", "salary", 50000, "EUR")),
			personal(line(t, "snack", "2026-11-07", "dining", -2000, "EUR")),
		}}
	got, err := reports.Savings(in)
	if err != nil {
		t.Fatal(err)
	}
	m := got.Months[0]
	check := func(name string, f reports.Flow, inc, exp, sav int64, rate string) {
		t.Helper()
		if f.Income.Minor() != inc || f.Expenses.Minor() != exp || f.Savings.Minor() != sav {
			t.Errorf("%s = %v/%v/%v, want %d/%d/%d", name, f.Income, f.Expenses, f.Savings, inc, exp, sav)
		}
		switch {
		case rate == "" && f.Rate != nil:
			t.Errorf("%s rate = %v, want none", name, f.Rate)
		case rate != "" && (f.Rate == nil || f.Rate.String() != rate):
			t.Errorf("%s rate = %v, want %s", name, f.Rate, rate)
		}
	}
	check("household", m.Household, 300000, 103001, 196999, "0.6567")
	if len(m.Members) != 2 || m.Members[0].MemberID != "ann" || m.Members[1].MemberID != "bob" {
		t.Fatalf("members = %+v", m.Members)
	}
	ann, bob := m.Members[0], m.Members[1]
	check("ann shared", ann.Shared, 200000, 50001, 149999, "0.75")
	if ann.Personal == nil {
		t.Fatal("the viewer sees their personal flow")
	}
	check("ann personal", *ann.Personal, 50000, 2000, 48000, "0.96")
	check("ann total", ann.Total, 250000, 52001, 197999, "0.792")
	check("bob shared", bob.Shared, 100000, 50000, 50000, "0.5")
	if bob.Personal != nil {
		t.Fatal("another Member's personal lines are never reported")
	}
	check("bob total", bob.Total, 100000, 50000, 50000, "0.5")
	if len(got.Unattributed) != 1 || got.Unattributed[0] != "orphan" {
		t.Fatalf("unattributed = %v", got.Unattributed)
	}
	if len(got.Unconverted) != 1 || got.Unconverted[0].Amount.Currency().Code() != "GBP" {
		t.Fatalf("unconverted = %+v", got.Unconverted)
	}
}

func TestSavingsRateIsEmptyWithoutIncomeAndNegativeWhenOverspending(t *testing.T) {
	in := reports.Input{Currency: "EUR", From: "2026-10", To: "2026-12", Categories: tree, Lines: []reports.Line{
		line(t, "a", "2026-10-01", "rent", -1000, "EUR"),
		line(t, "b", "2026-11-01", "salary", 1000, "EUR"),
		line(t, "c", "2026-11-02", "rent", -1500, "EUR"),
	}}
	got, err := reports.Savings(in)
	if err != nil {
		t.Fatal(err)
	}
	if got.Months[0].Household.Rate != nil || got.Months[0].Household.Savings.Minor() != -1000 {
		t.Fatalf("oct = %+v", got.Months[0].Household)
	}
	if r := got.Months[1].Household.Rate; r == nil || r.String() != "-0.5" {
		t.Fatalf("nov rate = %v", r)
	}
	if got.Months[2].Household.Income.Minor() != 0 || got.Months[2].Household.Rate != nil {
		t.Fatalf("dec = %+v", got.Months[2].Household)
	}
}

func TestCapsInOtherCurrenciesAreConvertedOrListedAsUnconverted(t *testing.T) {
	in := reports.Input{Currency: "EUR", From: "2026-11", To: "2026-11", Categories: tree, Convert: rates}
	got, err := reports.PlannedVsActual(in, nil, map[string]money.Amount{
		"food": amt(t, 10000, "USD"), // 9000 EUR
		"rent": amt(t, 5000, "GBP"),  // no rate
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.Months[0].PlannedExpenses.Minor() != 9000 {
		t.Fatalf("planned = %v", got.Months[0].PlannedExpenses)
	}
	if len(got.Unconverted) != 1 || got.Unconverted[0].CategoryID != "rent" || !got.Unconverted[0].Planned ||
		got.Unconverted[0].Amount.Minor() != 5000 {
		t.Fatalf("unconverted = %+v", got.Unconverted)
	}
}
