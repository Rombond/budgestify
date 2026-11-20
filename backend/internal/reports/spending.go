package reports

import (
	"sort"

	"github.com/Rombond/budgestify/backend/internal/money"
)

// CategoryAmount is one category in one month. Own is what its lines amount to under the Spending rule; Total
// adds its whole subtree. A category with nothing of its own but a busy subtree is listed with Own zero.
type CategoryAmount struct {
	CategoryID string // "" when uncategorised
	Kind       Kind
	Own, Total money.Amount
}

// SpendingMonth is one month: its income, its spending and the categories behind them.
type SpendingMonth struct {
	Month            string
	Income, Expenses money.Amount
	Categories       []CategoryAmount // income first, then expense; biggest Total first, ties by id
}

// Spending is the Household's spending and income by category, month by month.
type Spending struct {
	Currency    string
	Months      []SpendingMonth
	Unconverted []Skipped
}

type catKey struct {
	cat  string
	kind Kind
}

// rolled is a month's own and subtree amounts per category and kind.
func (p *prepared) rolled(c cells, month string) (own, total map[catKey]int64, err error) {
	own, total = map[catKey]int64{}, map[catKey]int64{}
	bump := func(m map[catKey]int64, k catKey, a int64) (err error) {
		m[k], err = addMinor(m[k], a)
		return err
	}
	for k, e := range c {
		if k.month != month {
			continue
		}
		inc, exp := p.both(k.cat, e)
		for _, x := range []struct {
			kind Kind
			a    int64
		}{{Income, inc}, {Expense, exp}} {
			if x.a == 0 {
				continue
			}
			ck := catKey{k.cat, x.kind}
			if err := bump(own, ck, x.a); err != nil {
				return nil, nil, err
			}
			if err := bump(total, ck, x.a); err != nil {
				return nil, nil, err
			}
			if k.cat == "" {
				continue
			}
			for _, anc := range p.ancestors(k.cat) {
				if err := bump(total, catKey{anc, x.kind}, x.a); err != nil {
					return nil, nil, err
				}
			}
		}
	}
	return own, total, nil
}

// SpendingByCategory reports the Household's Shared lines per month and category (Transfers excluded, in the
// Reference currency), with each category's subtree rolled up.
func SpendingByCategory(in Input) (Spending, error) {
	p, err := prepare(in)
	if err != nil {
		return Spending{}, err
	}
	return p.spending()
}

func (p *prepared) spending() (Spending, error) {
	out := Spending{Currency: p.in.Currency, Months: []SpendingMonth{}}
	var err error
	for _, m := range p.months {
		own, total, err := p.rolled(p.house, m)
		if err != nil {
			return out, err
		}
		sm := SpendingMonth{Month: m, Income: p.money(0), Expenses: p.money(0), Categories: []CategoryAmount{}}
		var inc, exp int64
		keys := make([]catKey, 0, len(total))
		for k := range total {
			keys = append(keys, k)
			switch k.kind {
			case Income:
				if inc, err = addMinor(inc, own[k]); err != nil {
					return out, err
				}
			default:
				if exp, err = addMinor(exp, own[k]); err != nil {
					return out, err
				}
			}
		}
		sort.Slice(keys, func(i, j int) bool {
			a, b := keys[i], keys[j]
			switch {
			case a.kind != b.kind:
				return a.kind == Income
			case total[a] != total[b]:
				return total[a] > total[b]
			}
			return a.cat < b.cat
		})
		for _, k := range keys {
			sm.Categories = append(sm.Categories, CategoryAmount{CategoryID: k.cat, Kind: k.kind,
				Own: p.money(own[k]), Total: p.money(total[k])})
		}
		sm.Income, sm.Expenses = p.money(inc), p.money(exp)
		out.Months = append(out.Months, sm)
	}
	out.Unconverted, err = p.skippedList()
	return out, err
}
