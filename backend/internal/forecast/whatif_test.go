package forecast_test

import (
	"testing"
	"time"

	"github.com/Rombond/budgestify/backend/internal/forecast"
	"github.com/Rombond/budgestify/backend/internal/money"
)

func TestMedianBaselineZeroFillsMonthsWithoutSpendingAndRoundsEvenCountsDown(t *testing.T) {
	groc := forecast.Key{Kind: forecast.Charge, Category: "groceries", Currency: "EUR"}
	gym := forecast.Key{Kind: forecast.Charge, Category: "gym", Currency: "EUR"}
	pay := forecast.Key{Kind: forecast.Income, Category: "salary", Currency: "EUR"}
	months := []forecast.Baseline{
		{groc: amt(t, 100, "EUR"), gym: amt(t, 500, "EUR"), pay: amt(t, 3000, "EUR")},
		{groc: amt(t, 300, "EUR"), pay: amt(t, 3000, "EUR")},
		{groc: amt(t, 200, "EUR"), pay: amt(t, 3100, "EUR")},
		{groc: amt(t, 400, "EUR"), pay: amt(t, 3100, "EUR")},
	}
	got, err := forecast.MedianBaseline(months)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[groc].Minor() != 250 || got[pay].Minor() != 3050 {
		t.Fatalf("median = %v (gym is in one month of four: median 0, left out)", got)
	}

	odd, err := forecast.MedianBaseline(months[:3])
	if err != nil {
		t.Fatal(err)
	}
	if odd[groc].Minor() != 200 || odd[gym].Minor() != 0 {
		t.Fatalf("odd median = %v", odd)
	}

	if got, err := forecast.MedianBaseline(nil); err != nil || len(got) != 0 {
		t.Fatalf("no months = %v, %v", got, err)
	}
	neg := []forecast.Baseline{{groc: amt(t, -1, "EUR")}}
	if _, err := forecast.MedianBaseline(neg); err == nil {
		t.Fatal("negative amount accepted")
	}
}

func TestCompareAppliesChargeChangesThenCategoryOverridesOnTheBaseline(t *testing.T) {
	cad := func(m int64) money.Amount { return amt(t, m, "CAD") }
	key := func(k forecast.Kind, cat string) forecast.Key {
		return forecast.Key{Kind: k, Category: cat, Currency: "CAD"}
	}
	base := forecast.Baseline{
		key(forecast.Income, "salary"):    cad(400000),
		key(forecast.Charge, "housing"):   cad(100000),
		key(forecast.Charge, "groceries"): cad(60000),
		key(forecast.Charge, "leisure"):   cad(10000),
	}
	w := forecast.WhatIf{
		Plan: []forecast.Line{
			{ID: "salary", Kind: forecast.Income, Amount: cad(400000), Rule: monthly(28)},
			{ID: "rent", Kind: forecast.Charge, Amount: cad(100000), Rule: monthly(1)},
			{ID: "food", Kind: forecast.Charge, Amount: cad(55000), Rule: monthly(1)},
			{ID: "hosting", Kind: forecast.Charge, Amount: cad(3000), Rule: yearly(3, 15)}, // not due in November
		},
		LineCategory: map[string]string{"salary": "salary", "rent": "housing", "food": "groceries", "hosting": "leisure"},
		Scenario: forecast.Scenario{
			Remove: []string{"rent", "hosting"},
			Set: []forecast.Line{
				{ID: "food", Kind: forecast.Charge, Amount: cad(50000), Rule: monthly(1)}, // 55000 -> 50000
				{ID: "pharmacy", Kind: forecast.Charge, Amount: cad(4200), Rule: monthly(1)},
			},
		},
		Overrides: []forecast.CategoryOverride{{Kind: forecast.Charge, Category: "leisure", Amount: cad(25000)}},
	}
	got, err := forecast.Compare(base, w, 2026, time.November)
	if err != nil {
		t.Fatal(err)
	}
	want := map[forecast.Key][2]int64{ // baseline, scenario
		key(forecast.Income, "salary"):    {400000, 400000},
		key(forecast.Charge, "housing"):   {100000, 0},
		key(forecast.Charge, "groceries"): {60000, 55000},
		key(forecast.Charge, ""):          {0, 4200}, // a new line is uncategorised
		key(forecast.Charge, "leisure"):   {10000, 25000},
	}
	if len(got.Rows) != len(want) {
		t.Fatalf("rows = %+v", got.Rows)
	}
	for _, r := range got.Rows {
		w, ok := want[r.Key]
		if !ok || r.Baseline.Minor() != w[0] || r.Scenario.Minor() != w[1] || r.Delta.Minor() != w[1]-w[0] {
			t.Errorf("row %+v, want %v", r, w)
		}
	}
	c := got.Totals["CAD"]
	if c.Baseline.Income.Minor() != 400000 || c.Baseline.Spending.Minor() != 170000 || c.Baseline.LeftOver.Minor() != 230000 ||
		c.Scenario.Spending.Minor() != 84200 || c.Scenario.LeftOver.Minor() != 315800 || c.Delta.LeftOver.Minor() != 85800 ||
		c.Delta.Spending.Minor() != -85800 || c.Delta.Income.Minor() != 0 {
		t.Fatalf("totals = %+v", c)
	}
	if base[key(forecast.Charge, "housing")].Minor() != 100000 {
		t.Fatal("baseline mutated")
	}
}

func TestCompareClampsAtZeroAndRefusesUnknownOrDuplicateTargets(t *testing.T) {
	cad := func(m int64) money.Amount { return amt(t, m, "CAD") }
	k := forecast.Key{Kind: forecast.Charge, Category: "housing", Currency: "CAD"}
	w := forecast.WhatIf{
		Plan:         []forecast.Line{{ID: "rent", Kind: forecast.Charge, Amount: cad(100000), Rule: monthly(1)}},
		LineCategory: map[string]string{"rent": "housing"},
		Scenario:     forecast.Scenario{Remove: []string{"rent"}},
	}
	got, err := forecast.Compare(forecast.Baseline{k: cad(30000)}, w, 2026, time.November)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Rows) != 1 || got.Rows[0].Scenario.Minor() != 0 || got.Rows[0].Delta.Minor() != -30000 {
		t.Fatalf("clamp: %+v", got.Rows)
	}
	w.Scenario = forecast.Scenario{Remove: []string{"nope"}}
	if _, err := forecast.Compare(nil, w, 2026, time.November); err == nil {
		t.Fatal("unknown line accepted")
	}
	w.Scenario = forecast.Scenario{}
	w.Overrides = []forecast.CategoryOverride{
		{Kind: forecast.Charge, Category: "housing", Amount: cad(1)}, {Kind: forecast.Charge, Category: "housing", Amount: cad(2)}}
	if _, err := forecast.Compare(nil, w, 2026, time.November); err == nil {
		t.Fatal("duplicate override accepted")
	}
}

func TestCompareWithContributionsTakesOutExactlyWhatEachChargeContributed(t *testing.T) {
	cad := func(m int64) money.Amount { return amt(t, m, "CAD") }
	key := func(cat string) forecast.Key {
		return forecast.Key{Kind: forecast.Charge, Category: cat, Currency: "CAD"}
	}
	w := forecast.WhatIf{
		Plan: []forecast.Line{
			{ID: "rent", Kind: forecast.Charge, Amount: cad(100000), Rule: monthly(1)},
			{ID: "plates", Kind: forecast.Charge, Amount: cad(40000), Rule: yearly(11, 10)},
		},
		LineCategory: map[string]string{"rent": "housing", "plates": "car"},
		// the rent is unpaid so far and the plates were paid for 380: only the other 1000 of housing is real spending
		Contribution: map[string]money.Amount{"rent": cad(100000), "plates": cad(38000)},
		Scenario: forecast.Scenario{
			Set:    []forecast.Line{{ID: "rent", Kind: forecast.Charge, Amount: cad(110000), Rule: monthly(1)}},
			Remove: []string{"plates"},
		},
	}
	got, err := forecast.Compare(forecast.Baseline{key("housing"): cad(1000), key("food"): cad(5000)}, w, 2026, time.November)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string][2]int64{"housing": {101000, 111000}, "car": {38000, 0}, "food": {5000, 5000}}
	for _, r := range got.Rows {
		if w := want[r.Key.Category]; r.Baseline.Minor() != w[0] || r.Scenario.Minor() != w[1] {
			t.Errorf("%s = %d -> %d, want %v", r.Key.Category, r.Baseline.Minor(), r.Scenario.Minor(), w)
		}
	}
	if len(got.Rows) != 3 {
		t.Fatalf("rows = %+v", got.Rows)
	}
}

func TestCompareOverrideSetsTheWholeSubtree(t *testing.T) {
	cad := func(m int64) money.Amount { return amt(t, m, "CAD") }
	key := func(cat string) forecast.Key {
		return forecast.Key{Kind: forecast.Charge, Category: cat, Currency: "CAD"}
	}
	base := forecast.Baseline{key("food"): cad(1000), key("groceries"): cad(40000), key("restaurants"): cad(10000), key("fuel"): cad(7000)}
	w := forecast.WhatIf{
		Parent: map[string]string{"groceries": "food", "restaurants": "food", "fuel": "transport"},
		Overrides: []forecast.CategoryOverride{
			{Kind: forecast.Charge, Category: "restaurants", Amount: cad(2000)}, // refines its parent's
			{Kind: forecast.Charge, Category: "food", Amount: cad(30000)},
		},
	}
	got, err := forecast.Compare(base, w, 2026, time.November)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]int64{"food": 30000, "groceries": 0, "restaurants": 2000, "fuel": 7000}
	for _, r := range got.Rows {
		if r.Scenario.Minor() != want[r.Key.Category] {
			t.Errorf("%s = %d, want %d", r.Key.Category, r.Scenario.Minor(), want[r.Key.Category])
		}
	}
}
