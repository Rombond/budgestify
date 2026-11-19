package forecast_test

import (
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Rombond/budgestify/backend/internal/forecast"
	"github.com/Rombond/budgestify/backend/internal/money"
	"github.com/Rombond/budgestify/backend/internal/schedule"
)

func amt(t *testing.T, minor int64, ccy string) money.Amount {
	t.Helper()
	a, err := money.New(minor, ccy)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func monthly(day int) schedule.Rule {
	return schedule.Rule{Every: 1, Unit: schedule.Months, Anchor: schedule.NewDate(2026, 1, day)}
}

func yearly(month, day int) schedule.Rule {
	return schedule.Rule{Every: 1, Unit: schedule.Years, Anchor: schedule.NewDate(2026, month, day)}
}

// equityPlan is a sample Household budget, in CAD.
func equityPlan(t *testing.T) forecast.Plan {
	cad := func(m int64) money.Amount { return amt(t, m, "CAD") }
	return forecast.Plan{
		Lines: []forecast.Line{
			{ID: "salary-a", Kind: forecast.Income, Amount: cad(400000), Rule: monthly(28)},
			{ID: "salary-b", Kind: forecast.Income, Amount: cad(300000), Rule: monthly(28)},
			{ID: "rent", Kind: forecast.Charge, Amount: cad(240000), Rule: monthly(1)},
			{ID: "insurance", Kind: forecast.Charge, Amount: cad(30000), Rule: monthly(5)},
			{ID: "food", Kind: forecast.Charge, Amount: cad(70000), Rule: monthly(1)},
			{ID: "hosting", Kind: forecast.Charge, Amount: cad(2995), Rule: yearly(3, 15)}, // 29.95/year
			{ID: "plates", Kind: forecast.Charge, Amount: cad(36000), Rule: yearly(11, 10)},
		},
		SpentOutsideCharges: []money.Amount{cad(12000)},
	}
}

func assertTotals(t *testing.T, got forecast.Totals, want [6]int64) {
	t.Helper()
	g := [6]int64{got.Income.Minor(), got.Charges.Minor(), got.LeftToLive.Minor(),
		got.CashIncome.Minor(), got.CashCharges.Minor(), got.CashLeftToLive.Minor()}
	if g != want {
		t.Fatalf("income, charges, left, cash income, cash charges, cash left = %v, want %v", g, want)
	}
}

func TestEvaluateSmoothsAndKeepsCashView(t *testing.T) {
	r, err := forecast.Evaluate(equityPlan(t), 2026, time.November)
	if err != nil {
		t.Fatal(err)
	}
	if len(r) != 1 {
		t.Fatalf("currencies = %d, want 1", len(r))
	}
	// Smoothed charges: 2400 + 300 + 700 + 29.95/12 (2.50) + 360/12 (30) = 3432.50.
	// Left to live: 7000 − 3432.50 − 120 spent = 3447.50.
	// Cash in November: the yearly 360 falls this month, the 29.95 does not.
	assertTotals(t, r["CAD"], [6]int64{700000, 343250, 344750, 700000, 376000, 312000})
}

func TestYearlyChargeIsExactlyOneTwelfth(t *testing.T) {
	p := forecast.Plan{Lines: []forecast.Line{
		{ID: "x", Kind: forecast.Charge, Amount: amt(t, 120000, "EUR"), Rule: yearly(6, 1)},
	}}
	r, err := forecast.Evaluate(p, 2026, time.July)
	if err != nil {
		t.Fatal(err)
	}
	assertTotals(t, r["EUR"], [6]int64{0, 10000, -10000, 0, 0, 0})
}

func TestEvaluateGroupsByCurrencyWithoutConverting(t *testing.T) {
	p := forecast.Plan{
		Lines: []forecast.Line{
			{ID: "a", Kind: forecast.Income, Amount: amt(t, 300000, "EUR"), Rule: monthly(1)},
			{ID: "b", Kind: forecast.Charge, Amount: amt(t, 100000, "CAD"), Rule: monthly(1)},
		},
		SpentOutsideCharges: []money.Amount{amt(t, 5000, "EUR")},
	}
	r, err := forecast.Evaluate(p, 2026, time.March)
	if err != nil {
		t.Fatal(err)
	}
	assertTotals(t, r["EUR"], [6]int64{300000, 0, 295000, 300000, 0, 295000})
	assertTotals(t, r["CAD"], [6]int64{0, 100000, -100000, 0, 100000, -100000})
}

func TestEvaluateScenarioOneSalary(t *testing.T) {
	// A sample Scenario: one salary gone, food down to 500, pharmacy 40 added.
	s := forecast.Scenario{
		Remove: []string{"salary-b"},
		Set: []forecast.Line{
			{ID: "food", Kind: forecast.Charge, Amount: amt(t, 50000, "CAD"), Rule: monthly(1)},
			{ID: "pharmacy", Kind: forecast.Charge, Amount: amt(t, 4000, "CAD"), Rule: monthly(1)},
		},
	}
	r, err := forecast.EvaluateScenario(equityPlan(t), s, 2026, time.November)
	if err != nil {
		t.Fatal(err)
	}
	assertTotals(t, r.Totals["CAD"], [6]int64{400000, 327250, 60750, 400000, 360000, 28000})
	assertTotals(t, r.Delta["CAD"], [6]int64{-300000, -16000, -284000, -300000, -16000, -284000})
}

func TestDeltaCoversCurrencyOnlyInScenario(t *testing.T) {
	s := forecast.Scenario{Set: []forecast.Line{
		{ID: "trip", Kind: forecast.Charge, Amount: amt(t, 50000, "USD"), Rule: monthly(1)},
	}}
	r, err := forecast.EvaluateScenario(equityPlan(t), s, 2026, time.November)
	if err != nil {
		t.Fatal(err)
	}
	assertTotals(t, r.Delta["CAD"], [6]int64{})
	assertTotals(t, r.Delta["USD"], [6]int64{0, 50000, -50000, 0, 50000, -50000})
}

func TestScenarioRejectsUnknownRemove(t *testing.T) {
	_, err := forecast.EvaluateScenario(equityPlan(t), forecast.Scenario{Remove: []string{"nope"}}, 2026, time.November)
	if err == nil {
		t.Fatal("want error")
	}
}

func TestEvaluateRejectsBadInput(t *testing.T) {
	cases := map[string]forecast.Plan{
		"negative amount": {Lines: []forecast.Line{{ID: "x", Kind: forecast.Charge, Amount: amt(t, -1, "EUR"), Rule: monthly(1)}}},
		"duplicate id": {Lines: []forecast.Line{
			{ID: "x", Kind: forecast.Charge, Amount: amt(t, 1, "EUR"), Rule: monthly(1)},
			{ID: "x", Kind: forecast.Income, Amount: amt(t, 1, "EUR"), Rule: monthly(1)},
		}},
		"invalid rule": {Lines: []forecast.Line{{ID: "x", Kind: forecast.Charge, Amount: amt(t, 1, "EUR")}}},
		"no kind":      {Lines: []forecast.Line{{ID: "x", Amount: amt(t, 1, "EUR"), Rule: monthly(1)}}},
	}
	for name, p := range cases {
		if _, err := forecast.Evaluate(p, 2026, time.March); err == nil {
			t.Errorf("%s: want error", name)
		}
	}
}

func eurLine(t *testing.T, id string, kind forecast.Kind, minor int64, r schedule.Rule) forecast.Line {
	return forecast.Line{ID: id, Kind: kind, Amount: amt(t, minor, "EUR"), Rule: r}
}

// months evaluates a one-line plan from Jan 2026 for n months and returns
// the smoothed and cash charges per month (0 when the currency is absent).
func months(t *testing.T, l forecast.Line, n int, opts ...forecast.Option) (smooth, cash []int64) {
	t.Helper()
	for i := range n {
		y, m := 2026+i/12, time.Month(i%12+1)
		r, err := forecast.Evaluate(forecast.Plan{Lines: []forecast.Line{l}}, y, m, opts...)
		if err != nil {
			t.Fatal(err)
		}
		tot, ok := r["EUR"]
		if ok && tot.Charges.Minor() == 0 && tot.CashCharges.Minor() == 0 && l.Amount.Minor() > 100 {
			t.Fatalf("%d-%02d: zero entry for an inactive line", y, m)
		}
		smooth = append(smooth, tot.Charges.Minor())
		cash = append(cash, tot.CashCharges.Minor())
	}
	return smooth, cash
}

func sum(xs []int64) (s int64) {
	for _, x := range xs {
		s += x
	}
	return s
}

func TestFiniteChargeEndingMidMonthGetsNothingAfterLastDueItem(t *testing.T) {
	end := schedule.NewDate(2026, 6, 10)
	r := schedule.Rule{Every: 1, Unit: schedule.Months, Anchor: schedule.NewDate(2026, 1, 15), End: &end}
	smooth, cash := months(t, eurLine(t, "x", forecast.Charge, 10000, r), 12)
	want := []int64{10000, 10000, 10000, 10000, 10000, 0, 0, 0, 0, 0, 0, 0}
	if !slices.Equal(smooth, want) || !slices.Equal(cash, want) {
		t.Fatalf("smooth %v cash %v, want %v", smooth, cash, want)
	}
}

func TestFiniteQuarterlyIsProvisionedBeforeEachDueItem(t *testing.T) {
	r := schedule.Rule{Every: 3, Unit: schedule.Months, Anchor: schedule.NewDate(2026, 1, 1), Count: 4}
	smooth, cash := months(t, eurLine(t, "x", forecast.Charge, 30000, r), 24)
	// First Due item has no earlier month to borrow from (clipped at the start).
	want := []int64{30000, 10000, 10000, 10000, 10000, 10000, 10000, 10000, 10000, 10000}
	if !slices.Equal(smooth[:10], want) || sum(smooth) != 120000 || sum(cash) != 120000 {
		t.Fatalf("smooth %v (sum %d), cash sum %d", smooth, sum(smooth), sum(cash))
	}
}

func TestFiniteYearlyOneOffAndTwoPayments(t *testing.T) {
	one := schedule.Rule{Every: 1, Unit: schedule.Years, Anchor: schedule.NewDate(2026, 6, 1), Count: 1}
	smooth, _ := months(t, eurLine(t, "x", forecast.Charge, 120000, one), 24)
	if smooth[5] != 120000 || sum(smooth) != 120000 {
		t.Fatalf("one-off: %v", smooth)
	}
	two := one
	two.Count = 2
	smooth, cash := months(t, eurLine(t, "x", forecast.Charge, 120000, two), 36)
	if smooth[5] != 120000 || smooth[6] != 10000 || smooth[17] != 10000 || smooth[18] != 0 ||
		sum(smooth) != 240000 || sum(cash) != 240000 {
		t.Fatalf("two payments: %v", smooth)
	}
}

func TestFiniteSplitKeepsEveryMinorUnit(t *testing.T) {
	r := schedule.Rule{Every: 3, Unit: schedule.Months, Anchor: schedule.NewDate(2026, 1, 1), Count: 3}
	smooth, _ := months(t, eurLine(t, "x", forecast.Charge, 10000, r), 12)
	if sum(smooth) != 30000 || smooth[1]+smooth[2]+smooth[3] != 10000 {
		t.Fatalf("smooth %v", smooth)
	}
}

func TestFiniteWeeklyMatchesCash(t *testing.T) {
	r := schedule.Rule{Every: 1, Unit: schedule.Weeks, Anchor: schedule.NewDate(2026, 1, 26), Count: 6}
	smooth, cash := months(t, eurLine(t, "x", forecast.Charge, 1000, r), 12)
	if sum(smooth) != 6000 || !slices.Equal(smooth, cash) || smooth[3] != 0 {
		t.Fatalf("smooth %v cash %v", smooth, cash)
	}
}

func TestOpenEndedWeeklyAveragesOverTheYear(t *testing.T) {
	r := schedule.Rule{Every: 1, Unit: schedule.Weeks, Anchor: schedule.NewDate(2026, 1, 5)}
	smooth, cash := months(t, eurLine(t, "x", forecast.Charge, 1000, r), 3)
	// 1000 × 146097/33600 = 4348.125 → 4348.
	if smooth[1] != 4348 || cash[1] != 4000 {
		t.Fatalf("smooth %v cash %v", smooth, cash)
	}
}

func TestSmoothingRoundsHalfEven(t *testing.T) {
	for minor, want := range map[int64]int64{6: 0, 18: 2, 30: 2} { // 0.5, 1.5, 2.5 a month
		smooth, _ := months(t, eurLine(t, "x", forecast.Charge, minor, yearly(1, 1)), 2)
		if smooth[1] != want {
			t.Errorf("%d/12 = %d, want %d", minor, smooth[1], want)
		}
	}
}

func TestCalendarIsPassedToOccurrences(t *testing.T) {
	// Last business day of Nov 2026 is Mon 30, after End; a holiday moves it to Fri 27.
	end := schedule.NewDate(2026, 11, 28)
	r := schedule.Rule{Every: 1, Unit: schedule.Months, Anchor: schedule.NewDate(2026, 10, 1), DayMode: schedule.LastBusinessDay, End: &end}
	l := eurLine(t, "x", forecast.Charge, 5000, r)
	_, cash := months(t, l, 11)
	if cash[10] != 0 {
		t.Fatalf("without calendar: %v", cash)
	}
	holiday := func(d schedule.Date) bool { return d == schedule.NewDate(2026, 11, 30) }
	_, cash = months(t, l, 11, forecast.WithCalendar(holiday))
	if cash[10] != 5000 {
		t.Fatalf("with calendar: %v", cash)
	}
}

func TestScenarioSetCanChangeCurrencyAndKind(t *testing.T) {
	s := forecast.Scenario{Set: []forecast.Line{
		{ID: "salary-b", Kind: forecast.Charge, Amount: amt(t, 10000, "USD"), Rule: monthly(1)},
	}}
	r, err := forecast.EvaluateScenario(equityPlan(t), s, 2026, time.November)
	if err != nil {
		t.Fatal(err)
	}
	if r.Delta["CAD"].Income.Minor() != -300000 || r.Totals["USD"].Charges.Minor() != 10000 || r.Totals["USD"].Income.Minor() != 0 {
		t.Fatalf("%+v", r)
	}
}

func TestScenarioRejectsAmbiguousChanges(t *testing.T) {
	line := forecast.Line{ID: "food", Kind: forecast.Charge, Amount: amt(t, 1, "CAD"), Rule: monthly(1)}
	for name, s := range map[string]forecast.Scenario{
		"duplicate set":     {Set: []forecast.Line{line, line}},
		"removed and set":   {Remove: []string{"food"}, Set: []forecast.Line{line}},
		"invalid set line":  {Set: []forecast.Line{{ID: "food", Kind: forecast.Charge, Rule: monthly(1)}}},
		"unknown remove id": {Remove: []string{"nope"}},
	} {
		_, err := forecast.EvaluateScenario(equityPlan(t), s, 2026, time.November)
		if err == nil || !strings.Contains(err.Error(), "scenario:") || !strings.Contains(err.Error(), `"`) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}

func TestEvaluateRejectsMoreBadInput(t *testing.T) {
	big := amt(t, math.MaxInt64, "EUR")
	cases := map[string]forecast.Plan{
		"zero amount":    {Lines: []forecast.Line{{ID: "x", Kind: forecast.Charge, Rule: monthly(1)}}},
		"negative spent": {SpentOutsideCharges: []money.Amount{amt(t, -1, "EUR")}},
		"zero spent":     {SpentOutsideCharges: []money.Amount{{}}},
		"overflow": {Lines: []forecast.Line{
			{ID: "x", Kind: forecast.Charge, Amount: big, Rule: monthly(1)},
			{ID: "y", Kind: forecast.Charge, Amount: big, Rule: monthly(1)},
		}},
	}
	for name, p := range cases {
		if _, err := forecast.Evaluate(p, 2026, time.March); err == nil {
			t.Errorf("%s: want error", name)
		}
	}
	if _, err := forecast.Evaluate(equityPlan(t), 2026, 13); err == nil {
		t.Error("invalid month: want error")
	}
	_, err := forecast.Evaluate(forecast.Plan{Lines: []forecast.Line{{ID: "x", Kind: forecast.Charge, Rule: monthly(1)}}}, 2026, time.March)
	if err == nil || !strings.Contains(err.Error(), `"x"`) {
		t.Errorf("zero amount error should name the line: %v", err)
	}
}

func TestProvisionFromSpreadsTheFirstDueItemOverEarlierMonths(t *testing.T) {
	from := schedule.NewDate(2026, 2, 15)
	one := schedule.Rule{Every: 1, Unit: schedule.Years, Anchor: schedule.NewDate(2026, 6, 1), Count: 1}
	l := eurLine(t, "x", forecast.Charge, 120000, one)
	l.ProvisionFrom = &from
	smooth, cash := months(t, l, 12)
	want := []int64{0, 24000, 24000, 24000, 24000, 24000, 0, 0, 0, 0, 0, 0}
	if !slices.Equal(smooth, want) {
		t.Fatalf("smooth %v, want %v", smooth, want)
	}
	if cash[5] != 120000 || sum(cash) != 120000 {
		t.Fatalf("cash %v: provisioning must not move the cash view", cash)
	}
	// exact totals when the amount does not divide: 100000 over Mar..Jun
	from = schedule.NewDate(2026, 3, 31)
	l = eurLine(t, "x", forecast.Charge, 100001, one)
	l.ProvisionFrom = &from
	smooth, _ = months(t, l, 12)
	if sum(smooth) != 100001 || smooth[1] != 0 || smooth[2] == 0 {
		t.Fatalf("smooth %v, want 100001 spread from March", smooth)
	}
}

func TestProvisionFromOnlyChangesTheFirstDueItem(t *testing.T) {
	from := schedule.NewDate(2025, 10, 1)
	r := schedule.Rule{Every: 3, Unit: schedule.Months, Anchor: schedule.NewDate(2026, 1, 1), Count: 2}
	l := eurLine(t, "x", forecast.Charge, 30000, r)
	l.ProvisionFrom = &from
	smooth, cash := months(t, l, 12)
	// the first item (Jan) is provisioned over Oct..Jan, 7500 a month, only Jan being in this window; the
	// second (Apr) keeps the quarter rule: Feb..Apr
	want := []int64{7500, 10000, 10000, 10000, 0, 0, 0, 0, 0, 0, 0, 0}
	if !slices.Equal(smooth, want) || cash[0] != 30000 || cash[3] != 30000 {
		t.Fatalf("smooth %v cash %v, want smooth %v", smooth, cash, want)
	}
}

func TestProvisionFromRejectsADateAfterTheFirstDueItem(t *testing.T) {
	one := schedule.Rule{Every: 1, Unit: schedule.Years, Anchor: schedule.NewDate(2026, 6, 1), Count: 1}
	for _, from := range []schedule.Date{schedule.NewDate(2026, 6, 2), schedule.NewDate(1899, 1, 1), schedule.NewDate(2026, 2, 30)} {
		l := eurLine(t, "x", forecast.Charge, 1000, one)
		l.ProvisionFrom = &from
		if _, err := forecast.Evaluate(forecast.Plan{Lines: []forecast.Line{l}}, 2026, time.June); err == nil {
			t.Errorf("provisionFrom %v accepted", from)
		}
	}
}

func TestProvisionFromIsCheckedAgainstTheRealFirstDueItem(t *testing.T) {
	end := schedule.NewDate(2026, 12, 31)
	r := schedule.Rule{Every: 1, Unit: schedule.Months, Anchor: schedule.NewDate(2026, 5, 31), DayMode: schedule.LastBusinessDay, End: &end}
	for from, ok := range map[schedule.Date]bool{schedule.NewDate(2026, 6, 30): true, schedule.NewDate(2026, 7, 1): false} {
		l := eurLine(t, "x", forecast.Charge, 1000, r)
		l.ProvisionFrom = &from
		_, err := forecast.Evaluate(forecast.Plan{Lines: []forecast.Line{l}}, 2026, time.June)
		if (err == nil) != ok {
			t.Errorf("provisionFrom %v: err = %v, want accepted = %v", from, err, ok)
		}
	}
}
