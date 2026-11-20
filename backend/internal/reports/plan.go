package reports

import (
	"fmt"
	"sort"

	"github.com/Rombond/budgestify/backend/internal/money"
)

// Planned is what Recurring charges expect in a month for a category: the sum of their Due items falling in it,
// positive, in the charge's own currency.
type Planned struct {
	Month      string
	CategoryID string // "" when the charge has none
	Income     bool
	Amount     money.Amount
}

// PlanRow compares one category's plan with what happened in a month.
//
// PlannedOwn is what the category's own charges expect; Planned is the plan of its whole subtree, at least its
// charges and, where it has a Cap, at least the Cap (a Cap covers the whole subtree). ActualOwn and Actual are
// the Spending rule's amounts, own and subtree. Income categories have no Cap.
type PlanRow struct {
	CategoryID          string
	Kind                Kind
	PlannedOwn, Planned money.Amount
	Cap                 *money.Amount
	ActualOwn, Actual   money.Amount
}

// PlanMonth is one month planned against actual.
type PlanMonth struct {
	Month                           string
	PlannedIncome, ActualIncome     money.Amount
	PlannedExpenses, ActualExpenses money.Amount
	Rows                            []PlanRow // income first, then expense; ordered like Spending's categories
}

// PlanReport is planned against actual, month by month.
type PlanReport struct {
	Currency    string
	Months      []PlanMonth
	Unconverted []Skipped
}

// PlannedVsActual compares what Recurring charges (their Due items) and Caps plan with the Household's Shared
// lines, per month and category. caps are monthly limits (the same every month: Caps
// have no history); planned amounts in another currency are converted at the rate of the month's last day.
func PlannedVsActual(in Input, planned []Planned, caps map[string]money.Amount) (PlanReport, error) {
	p, err := prepare(in)
	if err != nil {
		return PlanReport{}, err
	}
	actual, err := p.spending()
	if err != nil {
		return PlanReport{}, err
	}
	inRange := map[string]bool{}
	for _, m := range p.months {
		inRange[m] = true
	}
	type pk struct {
		month, cat string
		income     bool
	}
	plan := map[pk]int64{}
	for _, pl := range planned {
		if !inRange[pl.Month] || pl.Amount.Minor() <= 0 {
			continue
		}
		cat := pl.CategoryID
		if _, known := p.kind[cat]; !known {
			cat = ""
		}
		conv, ok, err := p.in.convert(pl.Amount, lastDay(pl.Month))
		if err != nil {
			return PlanReport{}, err
		}
		if !ok {
			k := skipKey{month: pl.Month, cat: cat, ccy: pl.Amount.Currency().Code(), planned: true}
			if p.skipped[k], err = addMinor(p.skipped[k], pl.Amount.Minor()); err != nil {
				return PlanReport{}, err
			}
			continue
		}
		k := pk{pl.Month, cat, pl.Income}
		if plan[k], err = addMinor(plan[k], conv.Minor()); err != nil {
			return PlanReport{}, err
		}
	}
	children := map[string][]string{}
	var roots []string
	for _, c := range in.Categories {
		if c.Kind != Expense {
			continue
		}
		if _, known := p.kind[c.Parent]; c.Parent != "" && known {
			children[c.Parent] = append(children[c.Parent], c.ID)
		} else {
			roots = append(roots, c.ID)
		}
	}
	sort.Strings(roots)

	out := PlanReport{Currency: in.Currency, Months: []PlanMonth{}}
	capCats := make([]string, 0, len(caps))
	for cat := range caps {
		capCats = append(capCats, cat)
	}
	sort.Strings(capCats)
	for i, m := range p.months {
		// Caps are monthly limits; one in another currency is converted at the month's last day, or listed
		// as unconverted when there is no rate
		limit := map[string]int64{}
		for _, cat := range capCats {
			a := caps[cat]
			if p.kind[cat] != Expense || a.Minor() <= 0 {
				continue
			}
			conv, ok, err := p.in.convert(a, lastDay(m))
			if err != nil {
				return out, err
			}
			if !ok {
				p.skipped[skipKey{month: m, cat: cat, ccy: a.Currency().Code(), planned: true}] = a.Minor()
				continue
			}
			limit[cat] = conv.Minor()
		}
		am := actual.Months[i]
		actOwn, actTotal := map[catKey]int64{}, map[catKey]int64{}
		for _, c := range am.Categories {
			k := catKey{c.CategoryID, c.Kind}
			actOwn[k], actTotal[k] = c.Own.Minor(), c.Total.Minor()
		}
		// expense plan: own charges, rolled up, never below a Cap
		eff := map[string]int64{}
		var effOf func(cat string, depth int) (int64, error)
		effOf = func(cat string, depth int) (int64, error) {
			if v, ok := eff[cat]; ok {
				return v, nil
			}
			if depth > len(in.Categories) {
				return 0, fmt.Errorf("%w: category cycle at %q", ErrInvalid, cat)
			}
			sum := plan[pk{m, cat, false}]
			for _, ch := range children[cat] {
				v, err := effOf(ch, depth+1)
				if err != nil {
					return 0, err
				}
				if sum, err = addMinor(sum, v); err != nil {
					return 0, err
				}
			}
			sum = max(sum, limit[cat])
			eff[cat] = sum
			return sum, nil
		}
		var plannedExp int64
		for _, r := range roots {
			v, err := effOf(r, 0)
			if err != nil {
				return out, err
			}
			if plannedExp, err = addMinor(plannedExp, v); err != nil {
				return out, err
			}
		}
		uncatPlan := plan[pk{m, "", false}]
		if plannedExp, err = addMinor(plannedExp, uncatPlan); err != nil {
			return out, err
		}
		// income plan: own charges rolled up the tree
		incOwn, incTotal := map[string]int64{}, map[string]int64{}
		var plannedInc int64
		for k, v := range plan {
			if k.month != m || !k.income {
				continue
			}
			incOwn[k.cat] = v
			incTotal[k.cat] += v
			if plannedInc, err = addMinor(plannedInc, v); err != nil {
				return out, err
			}
			if k.cat != "" {
				for _, anc := range p.ancestors(k.cat) {
					incTotal[anc] += v
				}
			}
		}

		rows := map[catKey]PlanRow{}
		put := func(k catKey, ownPlan, totalPlan int64, cap *int64) {
			r := PlanRow{CategoryID: k.cat, Kind: k.kind, PlannedOwn: p.money(ownPlan), Planned: p.money(totalPlan),
				ActualOwn: p.money(actOwn[k]), Actual: p.money(actTotal[k])}
			if cap != nil {
				c := p.money(*cap)
				r.Cap = &c
			}
			rows[k] = r
		}
		for _, c := range in.Categories {
			switch c.Kind {
			case Expense:
				k := catKey{c.ID, Expense}
				v, err := effOf(c.ID, 0)
				if err != nil {
					return out, err
				}
				var cp *int64
				if l, ok := limit[c.ID]; ok {
					cp = &l
				}
				if v != 0 || actTotal[k] != 0 || cp != nil {
					put(k, plan[pk{m, c.ID, false}], v, cp)
				}
			case Income:
				k := catKey{c.ID, Income}
				if incTotal[c.ID] != 0 || actTotal[k] != 0 {
					put(k, incOwn[c.ID], incTotal[c.ID], nil)
				}
			}
		}
		if uncatPlan != 0 || actTotal[catKey{"", Expense}] != 0 {
			put(catKey{"", Expense}, uncatPlan, uncatPlan, nil)
		}
		if incOwn[""] != 0 || actTotal[catKey{"", Income}] != 0 {
			put(catKey{"", Income}, incOwn[""], incOwn[""], nil)
		}
		pm := PlanMonth{Month: m, PlannedIncome: p.money(plannedInc), ActualIncome: am.Income,
			PlannedExpenses: p.money(plannedExp), ActualExpenses: am.Expenses, Rows: []PlanRow{}}
		for _, r := range rows {
			pm.Rows = append(pm.Rows, r)
		}
		sort.Slice(pm.Rows, func(i, j int) bool {
			a, b := pm.Rows[i], pm.Rows[j]
			switch {
			case a.Kind != b.Kind:
				return a.Kind == Income
			case a.Planned.Minor() != b.Planned.Minor():
				return a.Planned.Minor() > b.Planned.Minor()
			case a.Actual.Minor() != b.Actual.Minor():
				return a.Actual.Minor() > b.Actual.Minor()
			}
			return a.CategoryID < b.CategoryID
		})
		out.Months = append(out.Months, pm)
	}
	out.Unconverted, err = p.skippedList()
	return out, err
}
