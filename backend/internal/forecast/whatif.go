package forecast

import (
	"errors"
	"fmt"
	"slices"
	"sort"
	"time"

	"github.com/Rombond/budgestify/backend/internal/money"
)

// What-if comparison: a Baseline of a month (real numbers, medians or entered by hand) per category, changed
// by a Scenario, compared row by row. Pure, like the rest of the package.

// Key is one row of a Baseline: a category's income (Kind Income) or spending (Kind Charge) in one currency.
// Category "" is uncategorised.
type Key struct {
	Kind     Kind
	Category string
	Currency string
}

// Baseline is a month's starting numbers per Key; amounts are non-negative.
type Baseline map[Key]money.Amount

// MedianBaseline is the per-Key median of the given months (the complete months before a future one). A month
// where a Key is absent counts as zero; an even count averages the two middle values, rounded down; Keys whose
// median is zero are left out.
func MedianBaseline(months []Baseline) (Baseline, error) {
	out := Baseline{}
	if len(months) == 0 {
		return out, nil
	}
	keys := map[Key]bool{}
	for _, m := range months {
		for k, a := range m {
			if a.Minor() < 0 {
				return nil, fmt.Errorf("forecast: negative baseline amount for %+v", k)
			}
			keys[k] = true
		}
	}
	for k := range keys {
		vals := make([]int64, len(months))
		for i, m := range months {
			if a, ok := m[k]; ok {
				vals[i] = a.Minor()
			}
		}
		slices.Sort(vals)
		mid := len(vals) / 2
		med := vals[mid]
		if len(vals)%2 == 0 {
			med = vals[mid-1] + (vals[mid]-vals[mid-1])/2
		}
		if med == 0 {
			continue
		}
		a, err := money.New(med, k.Currency)
		if err != nil {
			return nil, err
		}
		out[k] = a
	}
	return out, nil
}

// CategoryOverride sets a Key's scenario amount outright (after the charge changes): "groceries 500 whatever
// happens". Amount is non-negative.
type CategoryOverride struct {
	Kind     Kind
	Category string
	Amount   money.Amount
}

// WhatIf is what changes a Baseline. Plan is the real plan's Lines and LineCategory the category of each (""
// when none); Scenario removes or replaces Lines, as in EvaluateScenario; Overrides then set categories.
//
// Contribution, when not nil, is what each Line of the Plan amounts to in the baseline month (cash: what was or
// will be paid or received; a Line missing from it contributes nothing). It is added to the Baseline under the
// Line's kind and category, so the Baseline passed to Compare holds only what is outside the Lines, and removing
// or replacing a Line takes out exactly what it contributed. With a nil Contribution the Baseline already holds
// everything (numbers entered by hand) and a Line's cash in the month is taken from its row, never below zero.
//
// Parent maps a category to its parent (absent or "" for a root), so an override sets a category's whole subtree.
type WhatIf struct {
	Plan         []Line
	LineCategory map[string]string
	Contribution map[string]money.Amount
	Parent       map[string]string
	Scenario     Scenario
	Overrides    []CategoryOverride
}

// LineCash is what a Line cashes in the month: its Due items there times its amount.
func LineCash(l Line, year int, month time.Month, opts ...Option) (money.Amount, error) {
	var o options
	for _, f := range opts {
		f(&o)
	}
	_, c, _, err := lineMonth(l, year, month, o.sched)
	if err != nil {
		return c, fmt.Errorf("forecast: line %q: %w", l.ID, err)
	}
	return c, nil
}

// Row compares one Key: Delta is Scenario − Baseline.
type Row struct {
	Key                       Key
	Baseline, Scenario, Delta money.Amount
}

// Summary is a currency's income, spending and what is left over (income − spending).
type Summary struct{ Income, Spending, LeftOver money.Amount }

// CurrencySummary compares the Summaries of one currency.
type CurrencySummary struct{ Baseline, Scenario, Delta Summary }

// Comparison is the result of Compare: Rows sorted by kind (income first), category then currency, and the
// Totals per currency code.
type Comparison struct {
	Rows   []Row
	Totals map[string]CurrencySummary
}

// Compare applies w to base for the given month and compares them (see WhatIf for what base holds). A removed
// or replaced Line takes out what it contributed to the baseline, a replacing or new Line adds what it cashes in
// in that month (a new Line to the uncategorised row), then overrides set their category's whole subtree.
// base is not modified.
func Compare(base Baseline, w WhatIf, year int, month time.Month, opts ...Option) (Comparison, error) {
	var o options
	for _, f := range opts {
		f(&o)
	}
	if month < time.January || month > time.December {
		return Comparison{}, errors.New("forecast: invalid month")
	}
	if err := validate(w.Plan, o.sched); err != nil {
		return Comparison{}, err
	}
	if _, err := apply(w.Plan, w.Scenario); err != nil {
		return Comparison{}, fmt.Errorf("forecast: scenario: %w", err)
	}
	byID := map[string]Line{}
	for _, l := range w.Plan {
		byID[l.ID] = l
	}
	contrib := func(l Line) (money.Amount, error) {
		if w.Contribution == nil {
			return LineCash(l, year, month, opts...)
		}
		return w.Contribution[l.ID], nil // zero Amount: nothing
	}
	keyOf := func(l Line, c money.Amount) Key { return Key{l.Kind, w.LineCategory[l.ID], c.Currency().Code()} }
	put := func(b Baseline, k Key, c money.Amount) error {
		if cur, ok := b[k]; ok {
			var err error
			if c, err = cur.Add(c); err != nil {
				return err
			}
		}
		b[k] = c
		return nil
	}
	whole := Baseline{}
	for k, a := range base {
		whole[k] = a
	}
	if w.Contribution != nil {
		for _, l := range w.Plan {
			c, _ := contrib(l)
			if c == (money.Amount{}) {
				continue
			}
			if err := put(whole, keyOf(l, c), c); err != nil {
				return Comparison{}, err
			}
		}
	}
	scen := Baseline{}
	for k, a := range whole {
		scen[k] = a
	}
	take := func(l Line) error {
		c, err := contrib(l)
		if err != nil {
			return err
		}
		if c == (money.Amount{}) {
			return nil
		}
		k := keyOf(l, c)
		cur, ok := scen[k]
		if !ok {
			return nil
		}
		left, err := cur.Sub(c)
		if err != nil {
			return err
		}
		if left.Minor() < 0 {
			left, err = money.New(0, k.Currency)
			if err != nil {
				return err
			}
		}
		scen[k] = left
		return nil
	}
	give := func(l Line, category string) error {
		c, err := LineCash(l, year, month, opts...)
		if err != nil {
			return err
		}
		return put(scen, Key{l.Kind, category, l.Amount.Currency().Code()}, c)
	}
	for _, id := range w.Scenario.Remove {
		if err := take(byID[id]); err != nil {
			return Comparison{}, err
		}
	}
	for _, l := range w.Scenario.Set {
		old, replaces := byID[l.ID]
		category := ""
		if replaces {
			if err := take(old); err != nil {
				return Comparison{}, err
			}
			category = w.LineCategory[l.ID]
		}
		if err := give(l, category); err != nil {
			return Comparison{}, err
		}
	}
	depth := func(c string) int {
		n := 0
		for p := w.Parent[c]; p != "" && n < 1000; p = w.Parent[p] {
			n++
		}
		return n
	}
	under := func(c, anc string) bool {
		n := 0
		for p := w.Parent[c]; p != "" && n < 1000; p = w.Parent[p] {
			if p == anc {
				return true
			}
			n++
		}
		return false
	}
	seen := map[Key]bool{}
	for i, ov := range w.Overrides {
		k := Key{ov.Kind, ov.Category, ov.Amount.Currency().Code()}
		switch {
		case ov.Kind != Income && ov.Kind != Charge:
			return Comparison{}, fmt.Errorf("forecast: override #%d has no kind", i)
		case ov.Amount == (money.Amount{}) || ov.Amount.Minor() < 0:
			return Comparison{}, fmt.Errorf("forecast: override #%d: amount must not be negative", i)
		case seen[k]:
			return Comparison{}, fmt.Errorf("forecast: override #%d: category %q set twice", i, ov.Category)
		}
		seen[k] = true
	}
	// parents first, so an override of a subcategory refines its parent's
	ovs := slices.Clone(w.Overrides)
	sort.SliceStable(ovs, func(i, j int) bool { return depth(ovs[i].Category) < depth(ovs[j].Category) })
	for _, ov := range ovs {
		for k := range scen {
			if k.Kind == ov.Kind && k.Currency == ov.Amount.Currency().Code() && under(k.Category, ov.Category) {
				zero, err := money.New(0, k.Currency)
				if err != nil {
					return Comparison{}, err
				}
				scen[k] = zero
			}
		}
		scen[Key{ov.Kind, ov.Category, ov.Amount.Currency().Code()}] = ov.Amount
	}
	return compare(whole, scen)
}
func compare(base, scen Baseline) (Comparison, error) {
	out := Comparison{Totals: map[string]CurrencySummary{}}
	keys := map[Key]bool{}
	for _, b := range []Baseline{base, scen} {
		for k := range b {
			keys[k] = true
		}
	}
	for k := range keys {
		zero, err := money.New(0, k.Currency)
		if err != nil {
			return out, err
		}
		r := Row{Key: k, Baseline: zero, Scenario: zero}
		if a, ok := base[k]; ok {
			r.Baseline = a
		}
		if a, ok := scen[k]; ok {
			r.Scenario = a
		}
		if r.Baseline.Minor() == 0 && r.Scenario.Minor() == 0 {
			continue
		}
		if r.Delta, err = r.Scenario.Sub(r.Baseline); err != nil {
			return out, err
		}
		out.Rows = append(out.Rows, r)
	}
	sort.Slice(out.Rows, func(i, j int) bool {
		a, b := out.Rows[i].Key, out.Rows[j].Key
		if a.Kind != b.Kind {
			return a.Kind < b.Kind
		}
		if a.Category != b.Category {
			return a.Category < b.Category
		}
		return a.Currency < b.Currency
	})
	sum := func(code string, rows func(Row) money.Amount) (Summary, error) {
		zero, err := money.New(0, code)
		if err != nil {
			return Summary{}, err
		}
		s := Summary{Income: zero, Spending: zero}
		for _, r := range out.Rows {
			if r.Key.Currency != code {
				continue
			}
			tot := &s.Spending
			if r.Key.Kind == Income {
				tot = &s.Income
			}
			if *tot, err = tot.Add(rows(r)); err != nil {
				return s, err
			}
		}
		s.LeftOver, err = s.Income.Sub(s.Spending)
		return s, err
	}
	for _, r := range out.Rows {
		code := r.Key.Currency
		if _, done := out.Totals[code]; done {
			continue
		}
		var cs CurrencySummary
		var err error
		if cs.Baseline, err = sum(code, func(r Row) money.Amount { return r.Baseline }); err != nil {
			return out, err
		}
		if cs.Scenario, err = sum(code, func(r Row) money.Amount { return r.Scenario }); err != nil {
			return out, err
		}
		if cs.Delta, err = sum(code, func(r Row) money.Amount { return r.Delta }); err != nil {
			return out, err
		}
		out.Totals[code] = cs
	}
	return out, nil
}
