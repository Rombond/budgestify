// Package split computes Member balances from Shared expenses and the
// Settlements that clear them. Pure: no DB, no HTTP, one currency, int64 minor units.
package split

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
)

// TODO(#7): Split rules (equal, income-proportional, fixed shares, exact
// amounts) will compute SharedExpense.Shares with money.Split; for now callers
// pass the shares already computed.

// ErrSharesMismatch is returned when a SharedExpense's shares do not sum to its total.
var ErrSharesMismatch = errors.New("split: shares do not sum to total")

// MemberID identifies a Member. Opaque to this package except for ordering,
// which is used to break ties deterministically.
type MemberID string

// SharedExpense is one Shared expense: who paid, the total, and each
// beneficiary's share, already computed in minor units.
type SharedExpense struct {
	Payer  MemberID
	Total  int64
	Shares map[MemberID]int64
}

// Balances returns each Member balance: positive means the Member is owed
// money, negative means they owe. The balances always sum to 0.
func Balances(expenses []SharedExpense) (map[MemberID]int64, error) {
	balances := make(map[MemberID]int64)
	for i, e := range expenses {
		var sum int64
		for _, share := range e.Shares {
			sum += share
		}
		if sum != e.Total {
			return nil, fmt.Errorf("shared expense %d: shares sum to %d, total is %d: %w", i, sum, e.Total, ErrSharesMismatch)
		}
		balances[e.Payer] += e.Total
		for m, share := range e.Shares {
			balances[m] -= share
		}
	}
	return balances, nil
}

// Settlement is a payment of Amount from the debtor From to the creditor To.
type Settlement struct {
	From   MemberID
	To     MemberID
	Amount int64
}

// Settle returns Settlements that clear balances (which must sum to 0), using
// greedy matching: repeatedly the largest debtor pays the largest creditor
// min(debt, credit). Zero balances are ignored; at most n-1 Settlements result
// for n non-zero balances.
//
// Deterministic: when two debtors (or two creditors) owe (or are owed) the same
// amount, the smaller MemberID goes first. The result is then sorted by
// (From, To), so the list does not depend on matching order. In the worked
// example (Alice +50, Bob -40, Charlie -40, David +30) this gives
// Bob->Alice 40, Charlie->Alice 10, Charlie->David 30.
func Settle(balances map[MemberID]int64) []Settlement {
	var debtors, creditors []party
	for m, b := range balances {
		switch {
		case b < 0:
			debtors = append(debtors, party{m, -b})
		case b > 0:
			creditors = append(creditors, party{m, b})
		}
	}
	var out []Settlement
	for len(debtors) > 0 && len(creditors) > 0 {
		d, c := largest(debtors), largest(creditors)
		amount := min(debtors[d].amount, creditors[c].amount)
		out = append(out, Settlement{From: debtors[d].id, To: creditors[c].id, Amount: amount})
		debtors[d].amount -= amount
		creditors[c].amount -= amount
		if debtors[d].amount == 0 {
			debtors = slices.Delete(debtors, d, d+1)
		}
		if creditors[c].amount == 0 {
			creditors = slices.Delete(creditors, c, c+1)
		}
	}
	slices.SortFunc(out, func(a, b Settlement) int {
		if c := cmp.Compare(a.From, b.From); c != 0 {
			return c
		}
		return cmp.Compare(a.To, b.To)
	})
	return out
}

type party struct {
	id     MemberID
	amount int64
}

// largest returns the index of the party with the largest amount, smallest
// MemberID on ties.
func largest(ps []party) int {
	best := 0
	for i, p := range ps[1:] {
		if p.amount > ps[best].amount || (p.amount == ps[best].amount && p.id < ps[best].id) {
			best = i + 1
		}
	}
	return best
}
