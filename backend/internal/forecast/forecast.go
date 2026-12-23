// Package forecast computes the Left to live of a month from a plan of
// Recurring charges (incomes and charges) and real spending, and evaluates
// Scenarios against that plan. Pure: no DB, no HTTP, no currency conversion;
// every result is grouped by currency code.
//
// Monthly-equivalent amounts. An open-ended Line (no End, no Count) is
// averaged with schedule.PerMonth (a yearly 1200 is 100 every month from its
// start). A finite Line provisions each Due item evenly over the Every×Unit
// months ending with the item's month, never before the Line's first month
// (a clipped item is spread over the months left), with money.Split so each
// item is provisioned to the minor unit; Days and Weeks items are provisioned
// in their own month. A Line's optional ProvisionFrom moves the start of its
// first Due item's provisioning to that date's month (a one-off saved up for
// months ahead); later items keep the period rule. Months after the last Due item get nothing, so over a
// finite Line's life the smoothed total equals the cash total.
package forecast

import (
	"errors"
	"fmt"
	"time"

	"github.com/Rombond/budgestify/backend/internal/money"
	"github.com/Rombond/budgestify/backend/internal/schedule"
)

// Kind tells whether a Line brings money in or takes it out.
type Kind int

// Line kinds. The zero value is invalid so a forgotten Kind is caught.
const (
	Income Kind = iota + 1
	Charge
)

// Line is one Recurring charge of the plan: a non-negative amount per Due
// item and its periodicity. ID is unique within a Plan.
type Line struct {
	ID     string
	Kind   Kind
	Amount money.Amount
	Rule   schedule.Rule
	// ProvisionFrom, when set on a finite Line, is the date from which its
	// first Due item is provisioned evenly up to its own month; it must lie in
	// 1900-2200 and not after that Due item. Ignored by open-ended Lines.
	ProvisionFrom *schedule.Date
	// Adjust is what the month's Due items really came to, against the plan. A Scenario's replacement has none.
	Adjust Adjustment
	// Whole counts the Line where it falls due, never spread over the months: its smoothed amount is its cash one.
	Whole bool
}

// Adjustment corrects a Line's month once its Due items are settled or skipped: what is added (negative: taken off)
// to its Monthly-equivalent and cash amounts. Both are in the Line's currency; the zero value changes nothing.
type Adjustment struct{ Smoothed, Cash money.Amount }

// Plan is the base plan for a month: its Lines and the real spending so far
// outside Recurring charges (each non-negative).
type Plan struct {
	Lines               []Line
	SpentOutsideCharges []money.Amount
	// ReceivedOutsideCharges is the real income so far that no Line planned (each non-negative).
	ReceivedOutsideCharges []money.Amount
}

// Totals is the month for one currency. Income includes what was received outside the Lines. Income, Charges and LeftToLive use
// Monthly-equivalent amounts (the cash one of a Whole Line), each Line rounded on its own (half-even) before
// summing; the Cash fields count the Due items that actually fall in the
// month. Both Left to live subtract SpentOutsideCharges.
type Totals struct {
	Income, Charges, SpentOutsideCharges, LeftToLive money.Amount
	CashIncome, CashCharges, CashLeftToLive          money.Amount
}

// Result maps a currency code to its Totals. A currency appears only when a
// Line is active in the month or spending exists in it.
type Result map[string]Totals

// Scenario changes the plan's assumptions: Remove drops Lines by ID; Set
// replaces the Line with the same ID, or adds it when no Line has that ID.
// An ID may appear once across Remove and Set.
type Scenario struct {
	Remove []string
	Set    []Line
}

// ScenarioResult is a Scenario's Totals and their difference from the base
// (scenario − base) for every currency in either.
type ScenarioResult struct {
	Totals Result
	Delta  Result
}

// Option tunes Evaluate and EvaluateScenario.
type Option func(*options)

type options struct{ sched []schedule.Option }

// WithCalendar passes a holiday calendar to the schedule (LastBusinessDay).
func WithCalendar(c schedule.Calendar) Option {
	return func(o *options) { o.sched = append(o.sched, schedule.WithCalendar(c)) }
}

// Evaluate computes the plan's Totals for the given month.
func Evaluate(p Plan, year int, month time.Month, opts ...Option) (Result, error) {
	var o options
	for _, f := range opts {
		f(&o)
	}
	if month < time.January || month > time.December {
		return nil, errors.New("forecast: invalid month")
	}
	if err := validate(p.Lines, o.sched); err != nil {
		return nil, err
	}
	acc := map[string]*Totals{}
	get := func(code string) *Totals {
		if acc[code] == nil {
			acc[code] = &Totals{}
		}
		return acc[code]
	}
	for _, l := range p.Lines {
		smooth, cash, active, err := lineMonth(l, year, month, o.sched)
		if err != nil {
			return nil, fmt.Errorf("forecast: line %q: %w", l.ID, err)
		}
		if l.Adjust != (Adjustment{}) {
			active = true
			for _, x := range []struct {
				to  *money.Amount
				add money.Amount
			}{{&smooth, l.Adjust.Smoothed}, {&cash, l.Adjust.Cash}} {
				if x.add == (money.Amount{}) {
					continue // only the other view changes
				}
				if err := add(x.to, x.add); err != nil {
					return nil, fmt.Errorf("forecast: line %q: %w", l.ID, err)
				}
			}
		}
		if l.Whole {
			smooth = cash
		}
		if !active {
			continue
		}
		t := get(l.Amount.Currency().Code())
		s, c := &t.Income, &t.CashIncome
		if l.Kind == Charge {
			s, c = &t.Charges, &t.CashCharges
		}
		if err := add(s, smooth); err != nil {
			return nil, fmt.Errorf("forecast: line %q: %w", l.ID, err)
		}
		if err := add(c, cash); err != nil {
			return nil, fmt.Errorf("forecast: line %q: %w", l.ID, err)
		}
	}
	for i, s := range p.SpentOutsideCharges {
		switch {
		case s == (money.Amount{}):
			return nil, fmt.Errorf("forecast: spending #%d has no currency", i)
		case s.Minor() < 0:
			return nil, fmt.Errorf("forecast: spending #%d is negative", i)
		}
		if err := add(&get(s.Currency().Code()).SpentOutsideCharges, s); err != nil {
			return nil, fmt.Errorf("forecast: spending #%d: %w", i, err)
		}
	}
	for i, r := range p.ReceivedOutsideCharges {
		if r == (money.Amount{}) || r.Minor() < 0 {
			return nil, fmt.Errorf("forecast: income #%d has no currency or is negative", i)
		}
		t := get(r.Currency().Code())
		for _, to := range []*money.Amount{&t.Income, &t.CashIncome} {
			if err := add(to, r); err != nil {
				return nil, fmt.Errorf("forecast: income #%d: %w", i, err)
			}
		}
	}
	out := Result{}
	for code, t := range acc {
		if err := finish(code, t); err != nil {
			return nil, fmt.Errorf("forecast: %s: %w", code, err)
		}
		out[code] = *t
	}
	return out, nil
}

// EvaluateScenario applies s to p, evaluates it and compares it with p.
func EvaluateScenario(p Plan, s Scenario, year int, month time.Month, opts ...Option) (ScenarioResult, error) {
	base, err := Evaluate(p, year, month, opts...)
	if err != nil {
		return ScenarioResult{}, err
	}
	lines, err := apply(p.Lines, s)
	if err != nil {
		return ScenarioResult{}, fmt.Errorf("forecast: scenario: %w", err)
	}
	scen, err := Evaluate(Plan{Lines: lines, SpentOutsideCharges: p.SpentOutsideCharges, ReceivedOutsideCharges: p.ReceivedOutsideCharges}, year, month, opts...)
	if err != nil {
		return ScenarioResult{}, fmt.Errorf("forecast: scenario: %w", err)
	}
	delta := Result{}
	for _, r := range []Result{base, scen} {
		for c := range r {
			if _, done := delta[c]; done {
				continue
			}
			d, err := diff(c, scen[c], base[c])
			if err != nil {
				return ScenarioResult{}, fmt.Errorf("forecast: scenario: %s: %w", c, err)
			}
			delta[c] = d
		}
	}
	return ScenarioResult{Totals: scen, Delta: delta}, nil
}

// MonthlyEquivalent is what a Line counts for in a month's smoothed view, its Adjust left out.
func MonthlyEquivalent(l Line, year int, month time.Month) (money.Amount, error) {
	smooth, _, _, err := lineMonth(l, year, month, nil)
	return smooth, err
}

// lineMonth returns a Line's Monthly-equivalent and cash amounts for a month;
// active is false when the Line contributes nothing that month.
func lineMonth(l Line, year int, month time.Month, sched []schedule.Option) (smooth, cash money.Amount, active bool, err error) {
	first := schedule.NewDate(year, int(month), 1)
	last := schedule.NewDate(year, int(month), daysIn(year, month))
	dates, err := schedule.Occurrences(l.Rule, first, last, sched...)
	if err != nil {
		return smooth, cash, false, err
	}
	if cash, err = money.MulRatio(l.Amount, int64(len(dates)), 1); err != nil {
		return smooth, cash, false, err
	}
	if l.Rule.End == nil && l.Rule.Count == 0 {
		num, den, err := schedule.PerMonth(l.Rule, year, month)
		if err != nil {
			return smooth, cash, false, err
		}
		smooth, err = money.MulRatio(l.Amount, num, den)
		return smooth, cash, num > 0 || len(dates) > 0, err
	}
	smooth, active, err = provision(l, year, month, sched)
	return smooth, cash, active || len(dates) > 0, err
}

// provision is the finite-Line Monthly-equivalent amount: the share of every
// Due item whose provisioning window covers the month.
func provision(l Line, year int, month time.Month, sched []schedule.Option) (money.Amount, bool, error) {
	span := 1
	switch l.Rule.Unit {
	case schedule.Months:
		span = l.Rule.Every
	case schedule.Years:
		span = 12 * l.Rule.Every
	}
	idx := monthIndex(year, month)
	start := monthIndex(l.Rule.Anchor.Year, l.Rule.Anchor.Month)
	ly, lm := fromIndex(idx + span - 1)
	dates, err := schedule.Occurrences(l.Rule, schedule.NewDate(year, int(month), 1), schedule.NewDate(ly, int(lm), daysIn(ly, lm)), sched...)
	total, _ := money.New(0, l.Amount.Currency().Code())
	if err != nil {
		return total, false, err
	}
	active := false
	share := func(due, from int) error {
		if idx < from || idx > due {
			return nil
		}
		parts, err := money.Split(l.Amount, make1s(due-from+1))
		if err != nil {
			return err
		}
		if total, err = total.Add(parts[idx-from]); err != nil {
			return err
		}
		active = true
		return nil
	}
	first, hasFirst := schedule.Date{}, false
	if l.ProvisionFrom != nil {
		if first, hasFirst, err = schedule.First(l.Rule, sched...); err != nil {
			return total, false, err
		}
	}
	for _, d := range dates {
		if hasFirst && d == first {
			continue // handled below: it may start provisioning before this window
		}
		due := monthIndex(d.Year, d.Month)
		if err := share(due, max(due-span+1, start)); err != nil {
			return total, false, err
		}
	}
	if hasFirst {
		due := monthIndex(first.Year, first.Month)
		from := min(monthIndex(l.ProvisionFrom.Year, l.ProvisionFrom.Month), due)
		if err := share(due, from); err != nil {
			return total, false, err
		}
	}
	return total, active, nil
}

func make1s(n int) []int64 {
	w := make([]int64, n)
	for i := range w {
		w[i] = 1
	}
	return w
}

func apply(lines []Line, s Scenario) ([]Line, error) {
	known := map[string]bool{}
	for _, l := range lines {
		known[l.ID] = true
	}
	removed := map[string]bool{}
	for _, id := range s.Remove {
		if !known[id] {
			return nil, fmt.Errorf("removes unknown line %q", id)
		}
		if removed[id] {
			return nil, fmt.Errorf("removes line %q twice", id)
		}
		removed[id] = true
	}
	set := map[string]Line{}
	for _, l := range s.Set {
		if _, dup := set[l.ID]; dup {
			return nil, fmt.Errorf("sets line %q twice", l.ID)
		}
		if removed[l.ID] {
			return nil, fmt.Errorf("both removes and sets line %q", l.ID)
		}
		set[l.ID] = l
	}
	var out []Line
	for _, l := range lines {
		if removed[l.ID] {
			continue
		}
		if r, ok := set[l.ID]; ok {
			l = r
		}
		out = append(out, l)
	}
	for _, l := range s.Set { // added Lines keep the Scenario's order
		if !known[l.ID] {
			out = append(out, l)
		}
	}
	return out, nil
}

func validate(lines []Line, sched []schedule.Option) error {
	seen := map[string]bool{}
	for _, l := range lines {
		switch {
		case l.ID == "" || seen[l.ID]:
			return fmt.Errorf("forecast: empty or duplicate line id %q", l.ID)
		case l.Kind != Income && l.Kind != Charge:
			return fmt.Errorf("forecast: line %q has no kind", l.ID)
		case l.Amount == (money.Amount{}):
			return fmt.Errorf("forecast: line %q has no amount", l.ID)
		case l.Amount.Minor() < 0:
			return fmt.Errorf("forecast: line %q has a negative amount", l.ID)
		}
		if err := schedule.Validate(l.Rule); err != nil {
			return fmt.Errorf("forecast: line %q: %w", l.ID, err)
		}
		if l.ProvisionFrom != nil {
			pf := *l.ProvisionFrom
			if !pf.Valid() || pf.Year < schedule.MinYear || pf.Year > schedule.MaxYear {
				return fmt.Errorf("forecast: line %q: invalid provisionFrom (years 1900 to 2200)", l.ID)
			}
			if first, ok, err := schedule.First(l.Rule, sched...); err != nil {
				return fmt.Errorf("forecast: line %q: %w", l.ID, err)
			} else if ok && first.Before(pf) {
				return fmt.Errorf("forecast: line %q: provisionFrom after the first Due item", l.ID)
			}
		}
		seen[l.ID] = true
	}
	return nil
}

// add adds a to *total, treating an unset total as zero.
func add(total *money.Amount, a money.Amount) error {
	if *total == (money.Amount{}) {
		*total = a
		return nil
	}
	sum, err := total.Add(a)
	if err != nil {
		return err
	}
	*total = sum
	return nil
}

// finish fills unset fields with zero and computes both Left to live.
func finish(code string, t *Totals) error {
	zero, err := money.New(0, code)
	if err != nil {
		return err
	}
	for _, f := range []*money.Amount{&t.Income, &t.Charges, &t.SpentOutsideCharges, &t.CashIncome, &t.CashCharges} {
		if *f == (money.Amount{}) {
			*f = zero
		}
	}
	if t.LeftToLive, err = left(t.Income, t.Charges, t.SpentOutsideCharges); err != nil {
		return err
	}
	t.CashLeftToLive, err = left(t.CashIncome, t.CashCharges, t.SpentOutsideCharges)
	return err
}

func left(income, charges, spent money.Amount) (money.Amount, error) {
	l, err := income.Sub(charges)
	if err != nil {
		return money.Amount{}, err
	}
	return l.Sub(spent)
}

// diff returns scen − base field by field; a missing side counts as zero.
func diff(code string, scen, base Totals) (Totals, error) {
	zero, err := money.New(0, code)
	if err != nil {
		return Totals{}, err
	}
	var out Totals
	fs := func(t *Totals) []*money.Amount {
		return []*money.Amount{&t.Income, &t.Charges, &t.SpentOutsideCharges, &t.LeftToLive, &t.CashIncome, &t.CashCharges, &t.CashLeftToLive}
	}
	sf, bf, of := fs(&scen), fs(&base), fs(&out)
	for i := range of {
		x, y := *sf[i], *bf[i]
		if x == (money.Amount{}) {
			x = zero
		}
		if y == (money.Amount{}) {
			y = zero
		}
		if *of[i], err = x.Sub(y); err != nil {
			return Totals{}, err
		}
	}
	return out, nil
}

func monthIndex(y int, m time.Month) int { return y*12 + int(m) - 1 }

func fromIndex(i int) (int, time.Month) { return i / 12, time.Month(i%12 + 1) }

func daysIn(y int, m time.Month) int { return time.Date(y, m+1, 0, 0, 0, 0, 0, time.UTC).Day() }
