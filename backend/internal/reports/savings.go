package reports

import (
	"github.com/shopspring/decimal"

	"github.com/Rombond/budgestify/backend/internal/money"
)

// Flow is a month's income, spending and what is left over (Savings, negative when spending is higher). Rate is
// Savings over Income to four decimals, nil when Income is zero.
type Flow struct {
	Income, Expenses, Savings money.Amount
	Rate                      *decimal.Decimal
}

// MemberFlow is one Member's month. Shared is their share of the Household's Shared lines (Weights); Personal is
// their own private lines and exists only for the Viewer: nobody else's private lines are ever included, so the
// other Members' Total is their Shared share only. Total is Shared plus Personal.
type MemberFlow struct {
	MemberID, Name string
	Shared         Flow
	Personal       *Flow
	Total          Flow
}

// SavingsMonth is one month for the Household (its Shared lines) and for each Member.
type SavingsMonth struct {
	Month     string
	Household Flow
	Members   []MemberFlow
}

// SavingsReport is Savings and Savings rate, month by month.
type SavingsReport struct {
	Currency string
	Months   []SavingsMonth
	// Unattributed lists the Shared lines no Member's share could be computed for (their split rule cannot be
	// resolved): they count in the Household's numbers but in no Member's.
	Unattributed []string
	Unconverted  []Skipped
}

func (p *prepared) flow(c cells, month string) (inc, exp int64, err error) {
	for k, e := range c {
		if k.month != month {
			continue
		}
		i, x := p.both(k.cat, e)
		if inc, err = addMinor(inc, i); err != nil {
			return
		}
		if exp, err = addMinor(exp, x); err != nil {
			return
		}
	}
	return
}

func (p *prepared) makeFlow(inc, exp int64) (Flow, error) {
	sav, err := addMinor(inc, -exp)
	if err != nil {
		return Flow{}, err
	}
	f := Flow{Income: p.money(inc), Expenses: p.money(exp), Savings: p.money(sav)}
	if inc > 0 {
		r := decimal.NewFromInt(sav).Div(decimal.NewFromInt(inc)).Round(4)
		f.Rate = &r
	}
	return f, nil
}

func sumFlows(p *prepared, a, b [2]int64) (Flow, error) {
	inc, err := addMinor(a[0], b[0])
	if err != nil {
		return Flow{}, err
	}
	exp, err := addMinor(a[1], b[1])
	if err != nil {
		return Flow{}, err
	}
	return p.makeFlow(inc, exp)
}

// Savings reports, per month, the Household's income minus spending on its Shared lines, and each Member's:
// their share of the Shared lines by the lines' Weights (income too) plus, for the Viewer, their own private
// lines. Transfers are excluded; the Spending rule applies per category at each level.
func Savings(in Input) (SavingsReport, error) {
	p, err := prepare(in)
	if err != nil {
		return SavingsReport{}, err
	}
	out := SavingsReport{Currency: in.Currency, Months: []SavingsMonth{}, Unattributed: p.unattributed()}
	var members []Member
	for _, m := range in.Members {
		if m.Keep || p.given[m.ID] || m.ID == in.Viewer {
			members = append(members, m)
		}
	}
	for _, month := range p.months {
		sm := SavingsMonth{Month: month, Members: []MemberFlow{}}
		inc, exp, err := p.flow(p.house, month)
		if err != nil {
			return out, err
		}
		if sm.Household, err = p.makeFlow(inc, exp); err != nil {
			return out, err
		}
		pi, px, err := p.flow(p.own, month)
		if err != nil {
			return out, err
		}
		for _, m := range members {
			si, sx, err := p.flow(p.shared[m.ID], month)
			if err != nil {
				return out, err
			}
			mf := MemberFlow{MemberID: m.ID, Name: m.Name}
			if mf.Shared, err = p.makeFlow(si, sx); err != nil {
				return out, err
			}
			personal := [2]int64{}
			if m.ID == in.Viewer {
				personal = [2]int64{pi, px}
				pf, err := p.makeFlow(pi, px)
				if err != nil {
					return out, err
				}
				mf.Personal = &pf
			}
			if mf.Total, err = sumFlows(p, [2]int64{si, sx}, personal); err != nil {
				return out, err
			}
			sm.Members = append(sm.Members, mf)
		}
		out.Months = append(out.Months, sm)
	}
	out.Unconverted, err = p.skippedList()
	return out, err
}
