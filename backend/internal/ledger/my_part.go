package ledger

import (
	"context"
	"errors"
	"sort"

	"github.com/Rombond/budgestify/backend/internal/forecast"
	"github.com/Rombond/budgestify/backend/internal/money"
	"github.com/Rombond/budgestify/backend/internal/split"
	"github.com/Rombond/budgestify/backend/internal/store"
)

// HouseholdPart is the actor's part of a Household's month: their share of each Shared charge and income, and of the
// Shared spending outside charges (ADR 0006 addendum). Unresolved counts the charges and lines whose Split rule cannot
// be computed, or that have no exchange rate: they are left out, never guessed.
type HouseholdPart struct {
	HouseholdID string
	Totals      forecast.Result
	Unresolved  int
}

// PersonalLeft is a User's month: their own (Own), their part of each of their Households (Parts) and both together.
type PersonalLeft struct {
	Own, Together forecast.Result
	Parts         []HouseholdPart
}

// PersonalLeftToLive is what is left for the actor once their part of the Shared costs is counted. A Shared line counts
// by who bears it, not by who paid it: Member balances settle the difference.
func (s *Service) PersonalLeftToLive(ctx context.Context, actor string, month Month) (PersonalLeft, error) {
	out := PersonalLeft{Parts: []HouseholdPart{}}
	y, m, err := month.parse()
	if err != nil {
		return out, err
	}
	err = s.readTx(ctx, actor, func(sc scope) error {
		p, _, err := plan(ctx, sc, tree{owner: sc.actor}, month)
		if err != nil {
			return err
		}
		if out.Own, err = forecast.Evaluate(p, y, m); err != nil {
			return forecastError(err)
		}
		sum := totalsSum{}
		if err := sum.add(out.Own); err != nil {
			return err
		}
		for _, h := range sc.householdIDs() {
			part, err := sc.householdPart(ctx, h, month)
			if err != nil {
				return err
			}
			if len(part.Totals) == 0 && part.Unresolved == 0 {
				continue
			}
			out.Parts = append(out.Parts, part)
			if err := sum.add(part.Totals); err != nil {
				return err
			}
		}
		out.Together, err = sum.result()
		return err
	})
	return out, err
}

func (sc scope) householdPart(ctx context.Context, householdID string, month Month) (HouseholdPart, error) {
	out := HouseholdPart{HouseholdID: householdID}
	y, m, err := month.parse()
	if err != nil {
		return out, err
	}
	t, err := sc.tree(ctx, householdID)
	if err != nil {
		return out, err
	}
	p, info, err := plan(ctx, sc, t, month)
	if err != nil {
		return out, err
	}
	people, err := sc.people(ctx, householdID, true)
	if err != nil {
		return out, err
	}
	byID, guests := map[string]person{}, map[string]bool{}
	for _, x := range people {
		byID[x.ID], guests[x.ID] = x, x.Guest
	}
	versions, err := sc.l.SplitVersions(ctx, householdID)
	if err != nil {
		return out, err
	}
	conv := sc.converter(ctx, t)
	inc := &incomes{sc: sc, conv: conv, ref: conv.ref, cache: map[[2]string]money.Amount{}, err: map[[2]string]error{}}
	// the rule in force at the end of the month, today at most: who is a Member then shares the month's charges
	_, day := month.bounds()
	day = min(day, sc.clock.in(householdID))
	if first, _ := month.bounds(); day < first {
		day = first // a future month is shared as today's Members would
	}
	def, err := defaultAt(versions, day)
	if err != nil {
		return out, err
	}
	sum := totalsSum{}
	for _, l := range p.Lines {
		res, err := forecast.Evaluate(forecast.Plan{Lines: []forecast.Line{l}}, y, m)
		if err != nil {
			return out, forecastError(err)
		}
		if len(res) == 0 {
			continue
		}
		override, err := sc.l.SplitRule(ctx, "charge", l.ID)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return out, err
		}
		rule, ps, err := inc.lineRule(ctx, store.SharingLineRow{ID: l.ID, Date: day, ChargeRuleJSON: override, ChangedAt: sc.clock.now.Unix()},
			def, people, byID, guests, "")
		if err != nil || l.Amount.Currency().Code() != t.currency {
			out.Unresolved++ // (an amount with no rate keeps its own currency)
			continue
		}
		mine := forecast.Result{}
		for code, tot := range res {
			for _, f := range totalsFields(&tot) {
				if *f, err = myShare(rule, ps, *f, sc.actor); err != nil {
					break
				}
			}
			mine[code] = tot
		}
		if err != nil {
			out.Unresolved++
			continue
		}
		if err := sum.add(mine); err != nil {
			return out, err
		}
	}

	rows, _, err := treeLines(ctx, sc, t, month)
	if err != nil {
		return out, err
	}
	only, kept := map[string]bool{}, rows[:0]
	for _, r := range rows {
		if r.TransferID == "" && !info.settled[r.ID] {
			only[r.ID] = true
			kept = append(kept, r)
		}
	}
	if err := conv.convertRows(kept); err != nil {
		return out, err
	}
	weights, _, err := sc.shareWeights(ctx, householdID, conv, only)
	if err != nil {
		return out, err
	}
	var own []store.SpendingRow
	for _, r := range kept {
		w := weights[r.ID]
		if len(w) == 0 || r.Currency != t.currency {
			out.Unresolved++
			continue
		}
		if r.AmountMinor, err = weighted(r, w, sc.actor); err != nil {
			return out, err
		}
		own = append(own, r)
	}
	net, err := netByCategory(own)
	if err != nil {
		return out, err
	}
	spent := forecast.Plan{}
	for _, a := range net {
		spent.SpentOutsideCharges = append(spent.SpentOutsideCharges, a)
	}
	res, err := forecast.Evaluate(spent, y, m)
	if err != nil {
		return out, forecastError(err)
	}
	if err := sum.add(res); err != nil {
		return out, err
	}
	out.Totals, err = sum.result()
	return out, err
}

// weighted is one Member's part of a line's amount, divided by weights as the reports do.
func weighted(r store.SpendingRow, weights map[string]int64, member string) (int64, error) {
	ids := make([]string, 0, len(weights))
	for id := range weights {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	ws := make([]int64, len(ids))
	for i, id := range ids {
		ws[i] = weights[id]
	}
	a, err := money.New(r.AmountMinor, r.Currency)
	if err != nil {
		return 0, err
	}
	parts, err := money.Split(a, ws)
	if err != nil {
		return 0, forecastError(err)
	}
	for i, id := range ids {
		if id == member {
			return parts[i].Minor(), nil
		}
	}
	return 0, nil
}

// myShare is member's share of an amount of either sign.
func myShare(rule split.Rule, ps []string, a money.Amount, member string) (money.Amount, error) {
	if a.Minor() == 0 {
		return a, nil
	}
	abs, err := absAmount(a.Minor(), a.Currency().Code())
	if err != nil {
		return a, err
	}
	shares, err := split.Shares(rule, abs, memberIDs(ps))
	if err != nil {
		return a, err
	}
	mine, ok := shares[split.MemberID(member)]
	if !ok {
		return money.New(0, a.Currency().Code())
	}
	if a.Minor() < 0 {
		return money.MulRatio(mine, -1, 1)
	}
	return mine, nil
}

// totalsFields are the figures of t the two Left to live are computed from.
func totalsFields(t *forecast.Totals) []*money.Amount {
	return []*money.Amount{&t.Income, &t.Charges, &t.SpentOutsideCharges, &t.CashIncome, &t.CashCharges}
}

// totalsSum adds Results field by field.
type totalsSum map[string]*forecast.Totals

func (s totalsSum) add(r forecast.Result) error {
	for code, x := range r {
		if s[code] == nil {
			c := x
			s[code] = &c
			continue
		}
		to, from := totalsFields(s[code]), totalsFields(&x)
		for i := range to {
			sum, err := to[i].Add(*from[i])
			if err != nil {
				return forecastError(err)
			}
			*to[i] = sum
		}
	}
	return nil
}

func (s totalsSum) result() (forecast.Result, error) {
	out := forecast.Result{}
	for code, t := range s {
		for _, x := range []struct {
			to              *money.Amount
			income, charges money.Amount
		}{{&t.LeftToLive, t.Income, t.Charges}, {&t.CashLeftToLive, t.CashIncome, t.CashCharges}} {
			left, err := x.income.Sub(x.charges)
			if err == nil {
				left, err = left.Sub(t.SpentOutsideCharges)
			}
			if err != nil {
				return nil, forecastError(err)
			}
			*x.to = left
		}
		out[code] = *t
	}
	return out, nil
}
