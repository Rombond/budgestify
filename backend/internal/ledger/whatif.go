package ledger

import (
	"context"
	"strings"
	"time"

	"github.com/Rombond/budgestify/backend/internal/forecast"
	"github.com/Rombond/budgestify/backend/internal/money"
	"github.com/Rombond/budgestify/backend/internal/store"
)

// What-if comparison of a Scenario (ADR 0010): a Baseline per category and income for a month, the Scenario
// applied on top, compared, all in cash (what is paid or falls due in the month, unlike Left to live which
// smooths). Past and current months use actuals; a future month uses the per-category medians of the last
// complete months, or numbers entered by hand. The baseline is the spending outside Recurring charges plus, per
// charge, what it contributed that month, so removing or replacing a charge takes out exactly that.

// Limits.
const (
	DefaultMedianMonths = 6
	MaxMedianMonths     = 24
	MaxBaselineEntries  = 500
)

// BaselineMode picks the baseline of a future month.
type BaselineMode string

// Baseline modes.
const (
	BaselineMedians BaselineMode = "medians" // the default
	BaselineManual  BaselineMode = "manual"
)

// Basis says where a comparison's baseline came from.
type Basis string

// Comparison bases: actuals for a past or the current month.
const (
	BasisActuals Basis = "actuals"
	BasisMedians Basis = "medians"
	BasisManual  Basis = "manual"
)

// BaselineEntry is one number entered by hand: a category's spending (LineCharge) or income (LineIncome) for
// the month. CategoryID "" is uncategorised.
type BaselineEntry struct {
	CategoryID string
	Kind       LineKind
	Amount     money.Amount
}

// BaselineInput chooses a future month's baseline; it is ignored for a past or the current month. Months is
// the number of complete months a median spans (default 6, at most 24); Entries is read in manual mode only.
type BaselineInput struct {
	Mode    BaselineMode
	Months  int
	Entries []BaselineEntry
}

// Comparison is a Scenario's what-if result for a month. MonthsUsed is the number of months behind a median
// baseline (0 otherwise). Ignored lists the charge ids, and IgnoredCategories the category ids, that the
// Scenario refers to but that are no longer in the plan or the tree: they are left out.
type Comparison struct {
	forecast.Comparison
	Currency          string // the tree's: the Reference currency, or the most used one of a personal tree
	Month             Month
	Basis             Basis
	MonthsUsed        int
	Ignored           []string
	IgnoredCategories []string
}

func (m Month) shift(by int) Month {
	y, mo, _ := m.parse()
	return Month(time.Date(y, mo+time.Month(by), 1, 0, 0, 0, 0, time.UTC).Format("2006-01"))
}

// monthSplit is a real month split into what Recurring charges settled and the rest.
type monthSplit struct {
	outside forecast.Baseline       // spending per category and income, without the settling Transactions
	paid    map[string]money.Amount // charge id -> what its matched payments came to (positive)
	settled map[string]int64        // charge id -> number of Due items they settled
}

// splitMonth reads the tree's month: Spending per category (the Spending rule) and income, leaving out the
// Transactions that settle a Due item of an active charge through a match that counts (they are in paid).
// Income is the net per income category (never below zero) and the uncategorised inflows; Transfers never count.
func splitMonth(ctx context.Context, sc scope, t tree, m Month, info planInfo) (monthSplit, error) {
	out := monthSplit{outside: forecast.Baseline{}, paid: map[string]money.Amount{}, settled: map[string]int64{}}
	from, to := m.bounds()
	stored, err := sc.l.DueItemsSettledBetween(ctx, treeChargeFilter(sc, t), from, to)
	if err != nil {
		return out, err
	}
	skip := map[string]bool{}
	for i := range stored {
		c, ok := info.charges[stored[i].ChargeID]
		if !ok || !matched(&stored[i], c) {
			continue
		}
		skip[stored[i].TransactionID] = true
		amt, err := money.New(stored[i].Tx.AmountMinor, stored[i].Tx.Currency)
		if err != nil {
			return out, err
		}
		if amt.Minor() < 0 {
			if amt, err = money.MulRatio(amt, -1, 1); err != nil {
				return out, err
			}
		}
		if sum, ok := out.paid[c.ID]; ok {
			if amt, err = sum.Add(amt); err != nil {
				return out, err
			}
		}
		out.paid[c.ID] = amt
		out.settled[c.ID]++
	}
	f := store.TransactionFilter{OwnerUserID: sc.actor, From: from, To: to}
	if t.householdID != "" {
		f.SharedHouseholdIDs, f.HouseholdID = []string{t.householdID}, t.householdID
	}
	rows, err := sc.l.SpendingRows(ctx, f)
	if err != nil {
		return out, err
	}
	kept := rows[:0]
	for _, r := range rows {
		if t.ownsLine(r.OwnerUserID, r.HouseholdID) && !skip[r.ID] {
			kept = append(kept, r)
		}
	}
	spent, err := netByCategory(kept)
	if err != nil {
		return out, err
	}
	for k, a := range spent {
		out.outside[forecast.Key{Kind: forecast.Charge, Category: k.category, Currency: k.currency}] = a
	}
	inc, err := netIncomeByCategory(kept)
	if err != nil {
		return out, err
	}
	for k, a := range inc {
		out.outside[forecast.Key{Kind: forecast.Income, Category: k.category, Currency: k.currency}] = a
	}
	return out, nil
}

// contributions is what each Line of the plan amounts to in a month, in cash. With a split (actuals) it is what
// its matched payments came to, plus, in the current month, its Due items still unsettled at their planned
// amount; without one (a future month) it is the Line's Due items at their planned amount. Skipped Due items count
// for nothing.
func contributions(p forecast.Plan, info planInfo, y int, m time.Month, split *monthSplit, current bool) (map[string]money.Amount, error) {
	out := map[string]money.Amount{}
	for _, l := range p.Lines {
		c, err := forecast.LineCash(l, y, m)
		if err != nil {
			return nil, err
		}
		skipped := info.skipped[l.ID]
		if split == nil && skipped > 0 {
			off, err := money.MulRatio(l.Amount, skipped, 1)
			if err != nil {
				return nil, err
			}
			if c, err = c.Sub(off); err != nil {
				return nil, err
			}
		}
		if split != nil {
			paid, ok := split.paid[l.ID]
			if !ok {
				paid, _ = money.New(0, l.Amount.Currency().Code())
			}
			c = paid
			if current && l.Amount.Minor() > 0 {
				planned, _ := forecast.LineCash(l, y, m)
				if left := planned.Minor()/l.Amount.Minor() - split.settled[l.ID] - skipped; left > 0 {
					extra, err := money.MulRatio(l.Amount, left, 1)
					if err != nil {
						return nil, err
					}
					if c, err = c.Add(extra); err != nil {
						return nil, err
					}
				}
			}
		}
		if c.Minor() != 0 {
			out[l.ID] = c
		}
	}
	return out, nil
}

// visibleCategories are the categories whose lines a tree can hold: its own, and for a personal tree also the
// ones of the actor's Households (their own lines may use them).
func visibleCategories(ctx context.Context, sc scope, t tree) ([]store.CategoryRow, error) {
	rows, err := sc.l.Categories(ctx, t.householdID, t.owner)
	if err != nil || t.householdID != "" {
		return rows, err
	}
	for _, h := range sc.householdIDs() {
		more, err := sc.l.Categories(ctx, h, "")
		if err != nil {
			return nil, err
		}
		rows = append(rows, more...)
	}
	return rows, nil
}

// treeCurrency is a Household's Reference currency, or a personal tree's: its Caps' currency, else the most
// used one in the comparison.
func treeCurrency(ctx context.Context, sc scope, t tree, rows []forecast.Row) (string, error) {
	if t.householdID != "" {
		h, err := sc.l.Household(ctx, t.householdID)
		return h.ReferenceCurrency, err
	}
	if c, err := personalCurrency(ctx, sc, t.owner, ""); c != "" || err != nil {
		return c, err
	}
	n := map[string]int{}
	best := ""
	for _, r := range rows {
		c := r.Key.Currency
		n[c]++
		if best == "" || n[c] > n[best] || (n[c] == n[best] && c < best) {
			best = c
		}
	}
	return best, nil
}

// baselineOf reads the entries of a manual baseline: categories of the tree, one entry per category, kind and
// currency.
func baselineOf(ctx context.Context, sc scope, t tree, in []BaselineEntry) (forecast.Baseline, error) {
	if len(in) > MaxBaselineEntries {
		return nil, invalid("baseline.entries: at most %d", MaxBaselineEntries)
	}
	out := forecast.Baseline{}
	for i, e := range in {
		kind := forecast.Charge
		switch e.Kind {
		case LineIncome:
			kind = forecast.Income
		case LineCharge:
		default:
			return nil, invalid("baseline.entries[%d].kind", i)
		}
		if e.Amount == (money.Amount{}) || e.Amount.Minor() < 0 || e.Amount.Minor() > MaxLineMinor {
			return nil, invalid("baseline.entries[%d].amount: at most %d minor units, not negative", i, int64(MaxLineMinor))
		}
		if e.CategoryID != "" {
			c, err := sc.category(ctx, e.CategoryID)
			if err != nil {
				return nil, err
			}
			if t.householdID != "" && !t.ownsCategory(c) {
				return nil, invalid("baseline.entries[%d]: category is not of this scenario's household (or personal plan)", i)
			}
		}
		k := forecast.Key{Kind: kind, Category: e.CategoryID, Currency: e.Amount.Currency().Code()}
		if _, dup := out[k]; dup {
			return nil, invalid("baseline.entries[%d]: category %q appears twice", i, e.CategoryID)
		}
		out[k] = e.Amount
	}
	return out, nil
}

// CompareScenario evaluates a Scenario against a month's Baseline: actuals for a past or the current month,
// otherwise the medians of the last complete months or the numbers in b. The Scenario's removed and replaced
// charges come off their categories by what they cash in that month, new lines go to the uncategorised row,
// and its category overrides set the rest (forecast.Compare).
func (s *Service) CompareScenario(ctx context.Context, actor, id string, month Month, b BaselineInput) (Comparison, error) {
	out := Comparison{Month: month, Ignored: []string{}, IgnoredCategories: []string{}}
	y, m, err := month.parse()
	if err != nil {
		return out, err
	}
	err = s.readTx(ctx, actor, func(sc scope) error {
		row, err := sc.scenario(ctx, id)
		if err != nil {
			return err
		}
		cur := Month(sc.clock.in(row.HouseholdID)[:len("2006-01")])
		future := month > cur
		if future {
			switch b.Mode {
			case "", BaselineMedians:
				if b.Months == 0 {
					b.Months = DefaultMedianMonths
				}
				if b.Months < 1 || b.Months > MaxMedianMonths {
					return invalid("baseline.months: 1 to %d", MaxMedianMonths)
				}
			case BaselineManual:
			default:
				return invalid("baseline.mode")
			}
		}
		t := tree{householdID: row.HouseholdID, owner: row.OwnerUserID}
		p, info, err := plan(ctx, sc, t, month)
		if err != nil {
			return err
		}
		w := forecast.WhatIf{Plan: p.Lines, LineCategory: info.cats}
		var base forecast.Baseline
		switch {
		case !future:
			out.Basis = BasisActuals
			var split monthSplit
			if split, err = splitMonth(ctx, sc, t, month, info); err == nil {
				base = split.outside
				w.Contribution, err = contributions(p, info, y, m, &split, month == cur)
			}
		case b.Mode == BaselineManual:
			out.Basis = BasisManual
			base, err = baselineOf(ctx, sc, t, b.Entries)
		default:
			out.Basis, out.MonthsUsed = BasisMedians, b.Months
			var history []forecast.Baseline
			for i := 1; i <= b.Months && err == nil; i++ {
				var split monthSplit
				if split, err = splitMonth(ctx, sc, t, cur.shift(-i), info); err == nil {
					history = append(history, split.outside)
				}
			}
			if err == nil {
				base, err = forecast.MedianBaseline(history)
			}
			if err == nil {
				w.Contribution, err = contributions(p, info, y, m, nil, false)
			}
		}
		if err != nil {
			return err
		}
		inPlan := map[string]bool{}
		for _, l := range p.Lines {
			inPlan[l.ID] = true
		}
		scen, err := scenarioOf(row)
		if err != nil {
			return err
		}
		for _, id := range scen.RemoveChargeIDs {
			if !inPlan[id] {
				out.Ignored = append(out.Ignored, id)
				continue
			}
			w.Scenario.Remove = append(w.Scenario.Remove, id)
		}
		for _, l := range scen.Lines {
			if l.ChargeID != "" && !inPlan[l.ChargeID] {
				out.Ignored = append(out.Ignored, l.ChargeID)
				continue
			}
			kind := forecast.Income
			if l.Kind == LineCharge {
				kind = forecast.Charge
			}
			w.Scenario.Set = append(w.Scenario.Set, forecast.Line{ID: l.ID, Kind: kind, Amount: l.Amount, Rule: l.Rule})
		}
		rows, err := visibleCategories(ctx, sc, t)
		if err != nil {
			return err
		}
		kinds := map[string]string{}
		w.Parent = map[string]string{}
		for _, c := range rows {
			kinds[c.ID] = c.Kind
			w.Parent[c.ID] = c.ParentID
		}
		for _, c := range scen.Categories {
			kind, ok := kinds[c.CategoryID]
			if !ok {
				out.IgnoredCategories = append(out.IgnoredCategories, c.CategoryID)
				continue
			}
			k := forecast.Charge
			if strings.EqualFold(kind, string(KindIncome)) {
				k = forecast.Income
			}
			w.Overrides = append(w.Overrides, forecast.CategoryOverride{Kind: k, Category: c.CategoryID, Amount: c.Amount})
		}
		if out.Comparison, err = forecast.Compare(base, w, y, m); err != nil {
			return forecastError(err)
		}
		out.Currency, err = treeCurrency(ctx, sc, t, out.Rows)
		return err
	})
	return out, err
}
